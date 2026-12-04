package auth

import (
	"database/sql"
	"net/http"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestVendorSignupVerificationMagicLoginAndOTPFlow(t *testing.T) {
	env := newAuthTestEnvironment(t)

	signup := postAuthJSON(t, env.server.URL, "/api/vendor/auth/signup", map[string]string{
		"legal_name": "Test Vendor Ltd", "company_name": "Test Goods",
		"contact_person": "Vendor Contact", "email": "vendor@example.test",
		"password": "Vendorpass1!",
	})
	requireStatus(t, signup, http.StatusCreated)
	code := verificationCode(t, env.email.lastEmail(t).HTML)

	verifyCode := postAuthJSON(t, env.server.URL, "/api/vendor/auth/verify-token", map[string]string{
		"email": "vendor@example.test", "code": code,
	})
	requireStatus(t, verifyCode, http.StatusOK)
	verifyCode.Body.Close()
	magicToken := magicLinkToken(t, env.email.lastEmail(t).HTML)
	if magicToken == "" {
		t.Fatal("vendor verification email contained an empty magic token")
	}

	var vendorID int64
	if err := env.db.QueryRow("SELECT id FROM vendors WHERE email = $1", "vendor@example.test").Scan(&vendorID); err != nil {
		t.Fatalf("read persisted vendor: %v", err)
	}
	if _, err := env.db.Exec("UPDATE vendors SET status = 'approved' WHERE id = $1", vendorID); err != nil {
		t.Fatalf("approve test vendor: %v", err)
	}

	magicLogin := postAuthJSON(t, env.server.URL, "/api/vendor/auth/magic-login", map[string]string{
		"token": magicToken,
	})
	vendorCookie := responseCookie(t, magicLogin, "vendorToken")
	requireStatus(t, magicLogin, http.StatusOK)
	magicLogin.Body.Close()

	session := getAuth(t, env.server.URL, "/api/vendor/auth/verify-session", vendorCookie)
	var sessionResponse struct {
		Vendor map[string]any `json:"vendor"`
	}
	decodeAuthResponse(t, session, &sessionResponse)
	if session.StatusCode != http.StatusOK || sessionResponse.Vendor["email"] != "vendor@example.test" {
		t.Fatalf("vendor session response: status=%d vendor=%v", session.StatusCode, sessionResponse.Vendor)
	}

	login := postAuthJSON(t, env.server.URL, "/api/vendor/auth/login", map[string]string{
		"email": "vendor@example.test", "password": "Vendorpass1!",
	})
	requireStatus(t, login, http.StatusOK)
	login.Body.Close()
	otp := verificationCode(t, env.email.lastEmail(t).HTML)

	verifyOTP := postAuthJSON(t, env.server.URL, "/api/vendor/auth/login/verify-otp", map[string]string{
		"email": "vendor@example.test", "code": otp,
	})
	otpCookie := responseCookie(t, verifyOTP, "vendorToken")
	var otpResponse struct {
		Vendor map[string]any `json:"vendor"`
	}
	decodeAuthResponse(t, verifyOTP, &otpResponse)
	if verifyOTP.StatusCode != http.StatusOK || otpResponse.Vendor["id"] == nil {
		t.Fatalf("vendor OTP response: status=%d vendor=%v", verifyOTP.StatusCode, otpResponse.Vendor)
	}
	if !otpCookie.HttpOnly || !otpCookie.Secure {
		t.Fatal("vendor login cookie must be HttpOnly and Secure")
	}
	var clearedOTP *string
	if err := env.db.QueryRow("SELECT login_otp FROM vendors WHERE id = $1", vendorID).Scan(&clearedOTP); err != nil {
		t.Fatalf("read consumed vendor OTP: %v", err)
	}
	if clearedOTP != nil {
		t.Fatal("vendor OTP was not consumed after successful login")
	}

	notifications := getAuth(t, env.server.URL, "/api/vendor/auth/notification-summary", otpCookie)
	var notificationResponse map[string]any
	decodeAuthResponse(t, notifications, &notificationResponse)
	if notifications.StatusCode != http.StatusOK || notificationResponse["summary"] == nil {
		t.Fatalf("vendor notification summary: status=%d body=%v", notifications.StatusCode, notificationResponse)
	}

	if _, err := env.db.Exec(`INSERT INTO vendor_sessions (vendor_id, session_token, expires_at)
		VALUES ($1, 'test-session-token', NOW() + INTERVAL '1 day')`, vendorID); err != nil {
		t.Fatalf("seed vendor session for reset: %v", err)
	}
	forgot := postAuthJSON(t, env.server.URL, "/api/vendor/auth/forgot-password", map[string]string{
		"email": "vendor@example.test",
	})
	requireStatus(t, forgot, http.StatusOK)
	forgot.Body.Close()
	resetCode := verificationCode(t, env.email.lastEmail(t).HTML)
	verifyReset := postAuthJSON(t, env.server.URL, "/api/vendor/auth/verify-reset-code", map[string]string{
		"email": "vendor@example.test", "code": resetCode,
	})
	var resetTokenResponse struct {
		ResetToken string `json:"reset_token"`
	}
	decodeAuthResponse(t, verifyReset, &resetTokenResponse)
	if verifyReset.StatusCode != http.StatusOK || resetTokenResponse.ResetToken == "" {
		t.Fatalf("vendor reset verification: status=%d token-present=%v", verifyReset.StatusCode, resetTokenResponse.ResetToken != "")
	}
	reset := postAuthJSON(t, env.server.URL, "/api/vendor/auth/reset-password", map[string]string{
		"reset_token": resetTokenResponse.ResetToken, "newPassword": "Vendornew2!",
	})
	requireStatus(t, reset, http.StatusOK)
	var storedPassword string
	if err := env.db.QueryRow("SELECT password FROM vendors WHERE id = $1", vendorID).Scan(&storedPassword); err != nil {
		t.Fatalf("read reset vendor password: %v", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(storedPassword), []byte("Vendornew2!")) != nil {
		t.Fatal("vendor password reset was not persisted")
	}
	var sessionCount int
	if err := env.db.QueryRow("SELECT COUNT(*) FROM vendor_sessions WHERE vendor_id = $1", vendorID).Scan(&sessionCount); err != nil {
		t.Fatalf("verify vendor session invalidation: %v", err)
	}
	if sessionCount != 0 {
		t.Fatalf("vendor sessions after reset = %d, want 0", sessionCount)
	}
}

func TestExpiredVendorLoginOTPIsRejected(t *testing.T) {
	env := newAuthTestEnvironment(t)
	password, err := bcrypt.GenerateFromPassword([]byte("Vendorpass1!"), 10)
	if err != nil {
		t.Fatalf("hash vendor password: %v", err)
	}
	var vendorID int64
	err = env.db.QueryRow(`INSERT INTO vendors (
		legal_name, company_name, email, password, status, is_verified, login_otp, login_otp_expires
	) VALUES ('Test Vendor', 'Test Goods', 'vendor@example.test', $1, 'approved', true, '123456', NOW() - INTERVAL '1 minute')
	RETURNING id`, string(password)).Scan(&vendorID)
	if err != nil {
		t.Fatalf("seed vendor OTP: %v", err)
	}

	response := postAuthJSON(t, env.server.URL, "/api/vendor/auth/login/verify-otp", map[string]string{
		"email": "vendor@example.test", "code": "123456",
	})
	var body map[string]any
	decodeAuthResponse(t, response, &body)
	if response.StatusCode != http.StatusBadRequest || body["message"] != "Code expired" {
		t.Fatalf("expired OTP response: status=%d body=%v", response.StatusCode, body)
	}
	var otp sql.NullString
	if err := env.db.QueryRow("SELECT login_otp FROM vendors WHERE id = $1", vendorID).Scan(&otp); err != nil {
		t.Fatalf("verify expired OTP cleanup: %v", err)
	}
	if otp.Valid {
		t.Fatal("expired OTP was not cleared")
	}
}
