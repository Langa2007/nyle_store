package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var resetEmailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

func (s *Service) userPasswordReset(w http.ResponseWriter, r *http.Request) {
	s.handlePasswordReset(w, r, "user")
}

func (s *Service) vendorPasswordReset(w http.ResponseWriter, r *http.Request) {
	s.handlePasswordReset(w, r, "vendor")
}

func (s *Service) handlePasswordReset(w http.ResponseWriter, r *http.Request, userType string) {
	switch r.URL.Path {
	case "/api/password-reset/auth/forgot-password",
		"/api/password-reset/vendor/auth/forgot-password",
		"/api/user/password-reset/auth/forgot-password",
		"/api/vendor/auth/forgot-password":
		s.forgotPassword(w, r, userType)
	case "/api/password-reset/auth/verify-reset-code",
		"/api/password-reset/vendor/auth/verify-reset-code",
		"/api/vendor/auth/verify-reset-code":
		s.verifyResetCode(w, r, userType)
	case "/api/password-reset/auth/reset-password",
		"/api/password-reset/vendor/auth/reset-password",
		"/api/user/password-reset/auth/reset-password",
		"/api/vendor/auth/reset-password":
		s.resetPassword(w, r, userType)
	case "/api/password-reset/auth/resend-reset-code",
		"/api/password-reset/vendor/auth/resend-reset-code",
		"/api/vendor/auth/resend-reset-code":
		s.resendResetCode(w, r, userType)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
	}
}

func (s *Service) forgotPassword(w http.ResponseWriter, r *http.Request, userType string) {
	var input struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if !validEmail(email) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid email address is required"})
		return
	}
	id, _, name, exists, err := s.lookupResetAccountByEmail(r.Context(), email, userType)
	if err != nil {
		log.Printf("password reset account lookup failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "An error occurred while processing your request"})
		return
	}
	if !exists {
		writeJSON(w, http.StatusOK, map[string]any{
			"success":   true,
			"message":   "If an account exists with this email, you will receive a verification code shortly.",
			"code_sent": true,
		})
		return
	}
	if _, err := s.db.ExecContext(r.Context(),
		"DELETE FROM password_reset_tokens WHERE user_id = $1 AND user_type = $2", fmt.Sprint(id), userType,
	); err != nil {
		log.Printf("delete existing password reset tokens failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "An error occurred while processing your request"})
		return
	}
	code, err := generateVerificationCode()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "An error occurred while processing your request"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `INSERT INTO password_reset_tokens
		(user_id, token, expires_at, user_type) VALUES ($1, $2, $3, $4)`,
		fmt.Sprint(id), hashToken(code), s.now().Add(15*time.Minute).UnixMilli(), userType,
	); err != nil {
		log.Printf("store password reset token failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "An error occurred while processing your request"})
		return
	}
	if err := s.sendResetCode(r.Context(), email, name, code, userType, false); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to send verification code. Please try again later."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "message": "Verification code sent to your email.",
		"code_sent": true, "expires_in": "15 minutes",
	})
}

func (s *Service) resendResetCode(w http.ResponseWriter, r *http.Request, userType string) {
	var input struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if !validEmail(email) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid email address is required"})
		return
	}
	id, _, name, exists, err := s.lookupResetAccountByEmail(r.Context(), email, userType)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to resend verification code"})
		return
	}
	if !exists {
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true, "message": "If an account exists with this email, you will receive a new verification code shortly.",
		})
		return
	}
	if _, err := s.db.ExecContext(r.Context(),
		"DELETE FROM password_reset_tokens WHERE user_id = $1 AND user_type = $2", fmt.Sprint(id), userType,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to resend verification code"})
		return
	}
	code, err := generateVerificationCode()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to resend verification code"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `INSERT INTO password_reset_tokens
		(user_id, token, expires_at, user_type) VALUES ($1, $2, $3, $4)`,
		fmt.Sprint(id), hashToken(code), s.now().Add(15*time.Minute).UnixMilli(), userType,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to resend verification code"})
		return
	}
	if err := s.sendResetCode(r.Context(), email, name, code, userType, true); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to send new verification code"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "message": "New verification code sent to your email.", "expires_in": "15 minutes",
	})
}

func (s *Service) verifyResetCode(w http.ResponseWriter, r *http.Request, userType string) {
	var input struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if email == "" || input.Code == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Email and verification code are required"})
		return
	}
	if !validEmail(email) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Email and verification code are required"})
		return
	}
	query := `SELECT prt.id FROM password_reset_tokens prt
		WHERE prt.token = $1 AND prt.expires_at > $2 AND prt.user_type = $3
		AND EXISTS (SELECT 1 FROM ` + resetTable(userType) + ` account
			WHERE account.id::text = prt.user_id AND account.email = $4)`
	var tokenID int64
	err := s.db.QueryRowContext(r.Context(), query,
		hashToken(input.Code), s.now().UnixMilli(), userType, email,
	).Scan(&tokenID)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid or expired verification code"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to verify code"})
		return
	}
	resetToken, err := randomHex(32)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to verify code"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(),
		"UPDATE password_reset_tokens SET token = $1, expires_at = $2 WHERE id = $3",
		hashToken(resetToken), s.now().Add(10*time.Minute).UnixMilli(), tokenID,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to verify code"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "message": "Verification code accepted. You can now reset your password.",
		"reset_token": resetToken, "user_type": userType, "expires_in": "10 minutes",
	})
}

func (s *Service) resetPassword(w http.ResponseWriter, r *http.Request, userType string) {
	var input struct {
		ResetToken  string `json:"reset_token"`
		NewPassword string `json:"newPassword"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.ResetToken == "" || input.NewPassword == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Reset token and new password are required"})
		return
	}
	if !validResetPassword(input.NewPassword) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Password must be at least 8 characters, contain letters, numbers, and one special character (@$!%*?&)"})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to reset password"})
		return
	}
	defer tx.Rollback()

	var userID string
	err = tx.QueryRowContext(r.Context(), `SELECT user_id FROM password_reset_tokens
		WHERE token = $1 AND expires_at > $2 AND user_type = $3 FOR UPDATE`,
		hashToken(input.ResetToken), s.now().UnixMilli(), userType,
	).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid or expired reset token"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to reset password"})
		return
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(input.NewPassword), 10)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to reset password"})
		return
	}
	table := resetTable(userType)
	if _, err := tx.ExecContext(r.Context(),
		"UPDATE "+table+" SET password = $1, updated_at = NOW() WHERE id::text = $2",
		string(passwordHash), userID,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to reset password"})
		return
	}
	if userType == "user" {
		if _, err := tx.ExecContext(r.Context(),
			"UPDATE users SET refresh_token = NULL WHERE id::text = $1", userID,
		); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to reset password"})
			return
		}
	}
	if _, err := tx.ExecContext(r.Context(),
		"DELETE FROM password_reset_tokens WHERE user_id = $1 AND user_type = $2", userID, userType,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to reset password"})
		return
	}
	sessionTable, sessionID := "user_sessions", "user_id"
	if userType == "vendor" {
		sessionTable, sessionID = "vendor_sessions", "vendor_id"
	}
	if _, err := tx.ExecContext(r.Context(),
		"DELETE FROM "+sessionTable+" WHERE "+sessionID+"::text = $1", userID,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to reset password"})
		return
	}
	if err := tx.Commit(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to reset password"})
		return
	}

	email, name, found, err := s.lookupResetAccountByID(r.Context(), userID, userType)
	if err != nil {
		log.Printf("password reset confirmation account lookup failed: %v", err)
	} else if found {
		if err := s.sendResetConfirmation(r.Context(), email, name, userType); err != nil {
			log.Printf("password reset confirmation email failed: %v", err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "message": "Password reset successful. You can now login with your new password.",
		"user_type": userType,
	})
}

func (s *Service) lookupResetAccountByEmail(ctx context.Context, address, userType string) (any, string, string, bool, error) {
	var id any
	var email string
	var name sql.NullString
	query := "SELECT id, email, name FROM users WHERE email = $1"
	if userType == "vendor" {
		query = "SELECT id, email, legal_name FROM vendors WHERE email = $1"
	}
	err := s.db.QueryRowContext(ctx, query, address).Scan(&id, &email, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", "", false, nil
	}
	if err != nil {
		return nil, "", "", false, err
	}
	return id, email, name.String, true, nil
}

func (s *Service) lookupResetAccountByID(ctx context.Context, userID, userType string) (string, string, bool, error) {
	var email string
	var name sql.NullString
	query := "SELECT email, name FROM users WHERE id::text = $1"
	if userType == "vendor" {
		query = "SELECT email, legal_name FROM vendors WHERE id::text = $1"
	}
	err := s.db.QueryRowContext(ctx, query, userID).Scan(&email, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return email, name.String, true, nil
}

func (s *Service) sendResetCode(ctx context.Context, email, name, code, userType string, resent bool) error {
	portal := "Customer Account"
	subject := "Your Nyle Store Account Password Reset Code"
	if userType == "vendor" {
		portal = "Vendor Portal"
		subject = "Your Nyle Store Vendor Password Reset Code"
	}
	if resent {
		subject = "New Password Reset Code - Nyle Store"
		if userType == "vendor" {
			subject = "New Password Reset Code - Nyle Store Vendor"
		}
	}
	escapedName := htmlEscape(name)
	escapedCode := htmlEscape(code)
	return s.email.Send(ctx, Email{
		From: s.cfg.ResendFromEmail, To: email, Subject: subject,
		HTML: fmt.Sprintf("<h2>Password Reset Verification Code</h2><p>Hello <strong>%s</strong>,</p><p>Your %s verification code is:</p><h1>%s</h1><p>This code expires in 15 minutes. Do not share it.</p>", escapedName, htmlEscape(portal), escapedCode),
		Text: fmt.Sprintf("Hello %s,\n\nYour Nyle Store password reset verification code is: %s\n\nThis code expires in 15 minutes.", name, code),
	})
}

func (s *Service) sendResetConfirmation(ctx context.Context, email, name, userType string) error {
	portal := "Customer Account"
	if userType == "vendor" {
		portal = "Vendor Portal"
	}
	return s.email.Send(ctx, Email{
		From: s.cfg.ResendFromEmail, To: email, Subject: "Your Nyle Store Account Password Has Been Reset",
		HTML: fmt.Sprintf("<h2>Password Reset Successful</h2><p>Hello <strong>%s</strong>,</p><p>Your Nyle Store %s password has been reset. All existing sessions have been terminated.</p>", htmlEscape(name), htmlEscape(portal)),
	})
}

func resetTable(userType string) string {
	if userType == "vendor" {
		return "vendors"
	}
	return "users"
}

func validEmail(email string) bool {
	if !resetEmailPattern.MatchString(email) {
		return false
	}
	_, err := mail.ParseAddress(email)
	return err == nil
}

func validResetPassword(password string) bool {
	if len(password) < 8 {
		return false
	}
	hasLetter, hasNumber, hasSpecial := false, false, false
	for _, char := range password {
		switch {
		case char >= 'A' && char <= 'Z', char >= 'a' && char <= 'z':
			hasLetter = true
		case char >= '0' && char <= '9':
			hasNumber = true
		case strings.ContainsRune("@$!%*?&", char):
			hasSpecial = true
		default:
			return false
		}
	}
	return hasLetter && hasNumber && hasSpecial
}

func hashToken(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}

func randomHex(bytesCount int) (string, error) {
	value := make([]byte, bytesCount)
	if _, err := rand.Read(value); err != nil {
		return "", fmt.Errorf("generate reset token: %w", err)
	}
	return hex.EncodeToString(value), nil
}
