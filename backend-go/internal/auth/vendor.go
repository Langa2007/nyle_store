package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type vendorSignupInput struct {
	LegalName     string `json:"legal_name"`
	CompanyName   string `json:"company_name"`
	ContactPerson string `json:"contact_person"`
	Email         string `json:"email"`
	Phone         string `json:"phone"`
	Address       string `json:"address"`
	Country       string `json:"country"`
	BusinessType  string `json:"business_type"`
	Password      string `json:"password"`
}

func (s *Service) vendorSignup(w http.ResponseWriter, r *http.Request) {
	var input vendorSignupInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.LegalName == "" || input.CompanyName == "" || input.Email == "" || input.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Missing required fields"})
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	var existing any
	err := s.db.QueryRowContext(r.Context(), "SELECT id FROM vendors WHERE email = $1 LIMIT 1", email).Scan(&existing)
	if err == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Vendor already exists"})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during signup"})
		return
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(input.Password), 10)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during signup"})
		return
	}
	var vendorID any
	err = s.db.QueryRowContext(r.Context(), `INSERT INTO vendors (
		legal_name, company_name, contact_person, email, phone, address,
		country, business_type, password, status, is_verified
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending',false) RETURNING id, email`,
		input.LegalName, input.CompanyName, nullableString(input.ContactPerson), email,
		nullableString(input.Phone), nullableString(input.Address), nullableString(input.Country),
		nullableString(input.BusinessType), string(passwordHash),
	).Scan(&vendorID, new(string))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during signup"})
		return
	}
	code, err := generateVerificationCode()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during signup"})
		return
	}
	expires := s.now().Add(s.cfg.VendorVerificationTTL)
	if _, err := s.db.ExecContext(r.Context(),
		"UPDATE vendors SET verification_token = $1, verification_expires = $2 WHERE id = $3",
		code, expires, vendorID,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during signup"})
		return
	}
	if err := s.sendVendorVerification(r.Context(), email, code); err != nil {
		log.Printf("vendor verification email failed: %v", err)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"message":  "Signup successful. Check your email for a verification code.",
		"vendorId": vendorID,
	})
}

func (s *Service) verifyVendorCode(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Email == "" || input.Code == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Email and code are required"})
		return
	}
	var vendorID any
	var expires sql.NullTime
	err := s.db.QueryRowContext(r.Context(),
		"SELECT id, verification_expires FROM vendors WHERE email = $1 AND verification_token = $2",
		input.Email, input.Code,
	).Scan(&vendorID, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid code or email"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	if !expires.Valid || s.now().After(expires.Time) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Code expired"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(),
		"UPDATE vendors SET is_verified = true, verification_token = NULL, verification_expires = NULL WHERE id = $1",
		vendorID,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	magicToken, err := s.signAccess(jwt.MapClaims{"vendor_id": vendorID, "purpose": "magic"}, s.cfg.VendorMagicLinkTTL)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	if err := s.sendMagicLink(r.Context(), input.Email, magicToken); err != nil {
		log.Printf("vendor magic login email failed: %v", err)
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Code verified. A login link has been sent to your email."})
}

func (s *Service) vendorLogin(w http.ResponseWriter, r *http.Request) {
	var input credentials
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Email == "" || input.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Email and password are required"})
		return
	}
	vendor, err := s.findVendorForLogin(r.Context(), strings.ToLower(strings.TrimSpace(input.Email)))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Vendor not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during login"})
		return
	}
	if !vendor.verified {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Email not verified"})
		return
	}
	if vendor.status != "approved" {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Account awaiting admin approval"})
		return
	}
	if !vendor.password.Valid || bcrypt.CompareHashAndPassword([]byte(vendor.password.String), []byte(input.Password)) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Incorrect password"})
		return
	}
	code, err := generateVerificationCode()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during login"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(),
		"UPDATE vendors SET login_otp = $1, login_otp_expires = $2 WHERE id = $3",
		code, s.now().Add(s.cfg.VendorLoginOTPTTL), vendor.id,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during login"})
		return
	}
	if err := s.sendVendorLoginOTP(r.Context(), vendor.email, code); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Unable to send login code. Please try again."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message":     "Login code sent to your email.",
		"otpRequired": true,
		"email":       vendor.email,
	})
}

func (s *Service) verifyLoginOTP(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Email == "" || input.Code == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Email and code are required"})
		return
	}
	vendor, err := s.findVendorByOTP(r.Context(), strings.ToLower(strings.TrimSpace(input.Email)), input.Code)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid code or email"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during OTP verification"})
		return
	}
	if !vendor.verified {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Email not verified"})
		return
	}
	if vendor.status != "approved" {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Account awaiting admin approval"})
		return
	}
	if vendor.otpExpires.Valid && s.now().After(vendor.otpExpires.Time) {
		if _, err := s.db.ExecContext(r.Context(),
			"UPDATE vendors SET login_otp = NULL, login_otp_expires = NULL WHERE id = $1", vendor.id,
		); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during OTP verification"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Code expired"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(),
		"UPDATE vendors SET login_otp = NULL, login_otp_expires = NULL WHERE id = $1", vendor.id,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during OTP verification"})
		return
	}
	token, err := s.signAccess(jwt.MapClaims{"vendor_id": vendor.id, "role": "vendor"}, 12*time.Hour)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during OTP verification"})
		return
	}
	s.setCookie(w, "vendorToken", token, 12*time.Hour)
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "Login successful",
		"vendor":  vendorSummary(vendor),
	})
}

func (s *Service) resendLoginOTP(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Email == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Email is required"})
		return
	}
	vendor, err := s.findVendorStatus(r.Context(), strings.ToLower(strings.TrimSpace(input.Email)))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Vendor not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error while resending login code"})
		return
	}
	if !vendor.verified {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Email not verified"})
		return
	}
	if vendor.status != "approved" {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Account awaiting admin approval"})
		return
	}
	code, err := generateVerificationCode()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error while resending login code"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(),
		"UPDATE vendors SET login_otp = $1, login_otp_expires = $2 WHERE id = $3",
		code, s.now().Add(s.cfg.VendorLoginOTPTTL), vendor.id,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error while resending login code"})
		return
	}
	if err := s.sendVendorLoginOTP(r.Context(), vendor.email, code); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Unable to send login code. Please try again."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Login code resent successfully."})
}

func (s *Service) magicLogin(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token string `json:"token"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Token required"})
		return
	}
	claims, err := parseToken(input.Token, s.cfg.JWTSecret)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid or expired token"})
		return
	}
	purpose, _ := claims["purpose"].(string)
	if purpose != "magic" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid token type"})
		return
	}
	vendorID, ok := claims["vendor_id"]
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Vendor not found"})
		return
	}
	vendor, err := s.findVendorByID(r.Context(), vendorID)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Vendor not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	if vendor.status != "approved" {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Account is awaiting admin approval."})
		return
	}
	authToken, err := s.signAccess(jwt.MapClaims{"vendor_id": vendor.id, "role": "vendor"}, 12*time.Hour)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	s.setCookie(w, "vendorToken", authToken, 12*time.Hour)
	writeJSON(w, http.StatusOK, map[string]any{"vendor": vendorSummary(vendor)})
}

func (s *Service) resendVendorCode(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Email == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Email is required"})
		return
	}
	var vendorID any
	err := s.db.QueryRowContext(r.Context(), "SELECT id FROM vendors WHERE email = $1", input.Email).Scan(&vendorID)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Vendor not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error while resending code"})
		return
	}
	code, err := generateVerificationCode()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error while resending code"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(),
		"UPDATE vendors SET verification_token = $1, verification_expires = $2 WHERE id = $3",
		code, s.now().Add(s.cfg.VendorVerificationTTL), vendorID,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error while resending code"})
		return
	}
	if err := s.sendVendorVerification(r.Context(), input.Email, code); err != nil {
		log.Printf("vendor verification email resend failed: %v", err)
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Verification code resent successfully."})
}

func (s *Service) vendorLogout(w http.ResponseWriter, _ *http.Request) {
	clearCookie(w, "vendorToken")
	writeJSON(w, http.StatusOK, map[string]string{"message": "Logged out successfully"})
}

func (s *Service) verifyVendorSession(w http.ResponseWriter, r *http.Request) {
	claims, _ := ClaimsFromRequest(r)
	vendorID, ok := claims["vendor_id"]
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	vendor, err := s.findVendorSession(r.Context(), vendorID)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Vendor not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"vendor": vendor})
}

type vendorRecord struct {
	id            any
	email         string
	password      sql.NullString
	verified      bool
	status        string
	companyName   any
	legalName     any
	contactPerson any
	otpExpires    sql.NullTime
}

func (s *Service) findVendorForLogin(ctx context.Context, email string) (vendorRecord, error) {
	var vendor vendorRecord
	err := s.db.QueryRowContext(ctx, `SELECT id, email, password, is_verified, status,
		company_name, legal_name, contact_person FROM vendors WHERE email = $1`, email,
	).Scan(&vendor.id, &vendor.email, &vendor.password, &vendor.verified, &vendor.status,
		&vendor.companyName, &vendor.legalName, &vendor.contactPerson)
	return vendor, err
}

func (s *Service) findVendorByOTP(ctx context.Context, email, code string) (vendorRecord, error) {
	var vendor vendorRecord
	err := s.db.QueryRowContext(ctx, `SELECT id, status, is_verified, company_name, legal_name,
		contact_person, login_otp_expires FROM vendors WHERE email = $1 AND login_otp = $2`,
		email, code,
	).Scan(&vendor.id, &vendor.status, &vendor.verified, &vendor.companyName, &vendor.legalName,
		&vendor.contactPerson, &vendor.otpExpires)
	return vendor, err
}

func (s *Service) findVendorStatus(ctx context.Context, email string) (vendorRecord, error) {
	var vendor vendorRecord
	err := s.db.QueryRowContext(ctx,
		"SELECT id, is_verified, status FROM vendors WHERE email = $1", email,
	).Scan(&vendor.id, &vendor.verified, &vendor.status)
	return vendor, err
}

func (s *Service) findVendorByID(ctx context.Context, id any) (vendorRecord, error) {
	var vendor vendorRecord
	err := s.db.QueryRowContext(ctx, `SELECT id, status, is_verified, company_name, legal_name,
		contact_person, email FROM vendors WHERE id = $1`, id,
	).Scan(&vendor.id, &vendor.status, &vendor.verified, &vendor.companyName,
		&vendor.legalName, &vendor.contactPerson, &vendor.email)
	return vendor, err
}

func (s *Service) findVendorSession(ctx context.Context, id any) (map[string]any, error) {
	var vendor map[string]any
	var (
		vendorID      any
		legalName     any
		companyName   any
		contactPerson any
		email         string
		status        string
		verified      bool
		businessType  any
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, legal_name, company_name, contact_person,
		email, status, is_verified, business_type FROM vendors WHERE id = $1`, id,
	).Scan(&vendorID, &legalName, &companyName, &contactPerson, &email, &status, &verified, &businessType)
	if err != nil {
		return nil, err
	}
	vendor = map[string]any{
		"id": vendorID, "legal_name": legalName, "company_name": companyName,
		"contact_person": contactPerson, "email": email, "status": status,
		"is_verified": verified, "business_type": businessType,
	}
	return vendor, nil
}

func vendorSummary(vendor vendorRecord) map[string]any {
	return map[string]any{
		"id": vendor.id, "status": vendor.status, "company_name": vendor.companyName,
		"legal_name": vendor.legalName, "contact_person": vendor.contactPerson,
	}
}

func (s *Service) sendVendorVerification(ctx context.Context, email, code string) error {
	escapedCode := htmlEscape(code)
	return s.email.Send(ctx, Email{
		From: "onboarding@resend.dev", To: email, Subject: "Your Nyle vendor verification code",
		HTML: fmt.Sprintf("<h2>Verify your Nyle vendor account</h2><p>Your 6-digit verification code:</p><h1>%s</h1><p>This code expires in %s.</p>", escapedCode, s.cfg.VendorVerificationTTL),
	})
}

func (s *Service) sendVendorLoginOTP(ctx context.Context, email, code string) error {
	return s.email.Send(ctx, Email{
		From: "onboarding@resend.dev", To: email, Subject: "Your Nyle vendor login code",
		HTML: fmt.Sprintf("<h2>Vendor login verification</h2><p>Your one-time login code:</p><h1>%s</h1><p>This code expires in %s.</p><p>If you did not attempt to sign in, please reset your password immediately.</p>", htmlEscape(code), s.cfg.VendorLoginOTPTTL),
	})
}

func (s *Service) sendMagicLink(ctx context.Context, email, token string) error {
	loginURL := s.cfg.FrontendURL + "/vendor/magic-login?token=" + url.QueryEscape(token)
	return s.email.Send(ctx, Email{
		From: "onboarding@resend.dev", To: email, Subject: "Your Nyle instant login link",
		HTML: fmt.Sprintf("<h2>Your Nyle login link</h2><p>This link is valid for %s.</p><p><a href=\"%s\">%s</a></p>",
			s.cfg.VendorMagicLinkTTL, htmlEscape(loginURL), htmlEscape(loginURL)),
	})
}

func (s *Service) vendorNotificationSummary(w http.ResponseWriter, r *http.Request) {
	claims, _ := ClaimsFromRequest(r)
	vendorID, ok := claims["vendor_id"]
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error fetching notifications"})
		return
	}
	rejected, err := s.db.QueryContext(r.Context(), `SELECT id, name, rejection_reason, updated_at
		FROM products WHERE vendor_id = $1 AND status = 'rejected' ORDER BY updated_at DESC`, vendorID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error fetching notifications"})
		return
	}
	defer rejected.Close()
	notifications := make([]map[string]any, 0)
	rejectedCount := 0
	for rejected.Next() {
		var id any
		var name string
		var reason sql.NullString
		var updatedAt time.Time
		if err := rejected.Scan(&id, &name, &reason, &updatedAt); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error fetching notifications"})
			return
		}
		rejectedCount++
		rejectionReason := "No reason provided."
		if reason.Valid && reason.String != "" {
			rejectionReason = reason.String
		}
		notifications = append(notifications, map[string]any{
			"id": fmt.Sprintf("rej-%v", id), "type": "rejection", "title": "Product Rejected",
			"message":   fmt.Sprintf("Your product %q was rejected. Reason: %s", name, rejectionReason),
			"timestamp": updatedAt, "severity": "high", "action_url": fmt.Sprintf("/vendor/products/edit/%v", id),
		})
	}
	if err := rejected.Err(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error fetching notifications"})
		return
	}
	var pendingCount int
	if err := s.db.QueryRowContext(r.Context(),
		"SELECT COUNT(*) FROM products WHERE vendor_id = $1 AND status = 'pending'", vendorID,
	).Scan(&pendingCount); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error fetching notifications"})
		return
	}
	if pendingCount > 0 {
		notifications = append(notifications, map[string]any{
			"id": "pending-summary", "type": "pending_summary", "title": "Products Pending Approval",
			"message":   fmt.Sprintf("You have %d products currently awaiting admin approval.", pendingCount),
			"timestamp": s.now(), "severity": "medium", "action_url": "/vendor/products",
		})
	}
	approved, err := s.db.QueryContext(r.Context(), `SELECT id, name, approved_at FROM products
		WHERE vendor_id = $1 AND status = 'approved' AND approved_at > NOW() - INTERVAL '7 days'
		ORDER BY approved_at DESC`, vendorID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error fetching notifications"})
		return
	}
	defer approved.Close()
	approvedCount := 0
	for approved.Next() {
		var id any
		var name string
		var approvedAt time.Time
		if err := approved.Scan(&id, &name, &approvedAt); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error fetching notifications"})
			return
		}
		approvedCount++
		notifications = append(notifications, map[string]any{
			"id": fmt.Sprintf("app-%v", id), "type": "approval", "title": "Product Approved",
			"message":   fmt.Sprintf("Great news! Your product %q has been approved and is now live.", name),
			"timestamp": approvedAt, "severity": "low", "action_url": "/vendor/products",
		})
	}
	if err := approved.Err(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error fetching notifications"})
		return
	}
	sort.Slice(notifications, func(i, j int) bool {
		return notificationTime(notifications[i]["timestamp"]).After(notificationTime(notifications[j]["timestamp"]))
	})
	count := len(notifications)
	if count > 10 {
		notifications = notifications[:10]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"count": count, "notifications": notifications,
		"summary": map[string]int{"rejected": rejectedCount, "pending": pendingCount, "approved_recent": approvedCount},
	})
}

func notificationTime(value any) time.Time {
	if timestamp, ok := value.(time.Time); ok {
		return timestamp
	}
	return time.Time{}
}

func generateVerificationCode() (string, error) {
	number, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "", fmt.Errorf("generate verification code: %w", err)
	}
	return fmt.Sprintf("%06d", number.Int64()+100000), nil
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
