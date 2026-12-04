package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type userRecord struct {
	id       any
	name     any
	email    string
	password sql.NullString
}

type credentials struct {
	Name     *string `json:"name"`
	Email    string  `json:"email"`
	Password string  `json:"password"`
}

func (s *Service) registerCookieUser(w http.ResponseWriter, r *http.Request) {
	var input credentials
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Email == "" || input.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Email and password are required."})
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if _, exists, err := s.findUserByEmail(r.Context(), email); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during registration."})
		return
	} else if exists {
		writeJSON(w, http.StatusConflict, map[string]string{"message": "Email already registered."})
		return
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(input.Password), 10)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during registration."})
		return
	}
	user, err := s.insertUser(r.Context(), input.Name, email, passwordHash)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during registration."})
		return
	}
	token, err := s.signAccess(userClaims(user, true), s.accessTTL)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during registration."})
		return
	}
	s.setCookie(w, "token", token, 2*time.Hour)
	writeJSON(w, http.StatusCreated, map[string]any{
		"message": "Account created",
		"user":    publicUser(user, true),
	})
}

func (s *Service) loginCookieUser(w http.ResponseWriter, r *http.Request) {
	var input credentials
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Email == "" || input.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Email and password required."})
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	user, exists, err := s.findUserByEmail(r.Context(), email)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during login."})
		return
	}
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "User not found."})
		return
	}
	matches := user.password.Valid && bcrypt.CompareHashAndPassword([]byte(user.password.String), []byte(input.Password)) == nil
	if !matches && user.password.Valid && len(user.password.String) <= 10 && user.password.String == input.Password {
		passwordHash, hashErr := bcrypt.GenerateFromPassword([]byte(input.Password), 10)
		if hashErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during login."})
			return
		}
		if _, err := s.db.ExecContext(r.Context(), "UPDATE users SET password = $1 WHERE id = $2", string(passwordHash), user.id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during login."})
			return
		}
		matches = true
	}
	if !matches {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Invalid password."})
		return
	}
	token, err := s.signAccess(userClaims(user, true), s.accessTTL)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during login."})
		return
	}
	s.setCookie(w, "token", token, 2*time.Hour)
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "Login successful",
		"user":    publicUser(user, true),
	})
}

func (s *Service) registerBodyUser(w http.ResponseWriter, r *http.Request) {
	var input credentials
	if !decodeJSON(w, r, &input) {
		return
	}
	_, exists, err := s.findUserByEmail(r.Context(), input.Email)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Server error"})
		return
	}
	if exists {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "User already exists"})
		return
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(input.Password), 10)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Server error"})
		return
	}
	user, err := s.insertUser(r.Context(), input.Name, input.Email, passwordHash)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Server error"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"message": "User registered",
		"user":    map[string]any{"id": user.id, "email": user.email},
	})
}

func (s *Service) loginBodyUser(w http.ResponseWriter, r *http.Request) {
	var input credentials
	if !decodeJSON(w, r, &input) {
		return
	}
	user, exists, err := s.findUserByEmail(r.Context(), input.Email)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Server error"})
		return
	}
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "User not found"})
		return
	}
	if !user.password.Valid || bcrypt.CompareHashAndPassword([]byte(user.password.String), []byte(input.Password)) != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Invalid credentials"})
		return
	}
	token, err := s.signAccess(jwt.MapClaims{"id": user.id, "email": user.email}, time.Hour)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Server error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Login successful", "token": token})
}

func (s *Service) registerLegacyUser(w http.ResponseWriter, r *http.Request) {
	var input credentials
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Email == "" || input.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "email and password required"})
		return
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(input.Password), 10)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to register"})
		return
	}
	user, err := s.insertUser(r.Context(), input.Name, input.Email, passwordHash)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to register"})
		return
	}
	writeJSON(w, http.StatusCreated, publicUser(user, true))
}

func (s *Service) getProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		id = r.URL.Query().Get("user_id")
		if id == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "user_id required"})
			return
		}
	}
	var (
		userID    any
		name      any
		email     string
		createdAt any
		phone     sql.NullString
	)
	err := s.db.QueryRowContext(r.Context(),
		"SELECT id, name, email, created_at, phone FROM users WHERE id::text = $1", id,
	).Scan(&userID, &name, &email, &createdAt, &phone)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to get profile"})
		return
	}
	var savedPhone any
	if phone.Valid {
		savedPhone = phone.String
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": userID, "name": name, "email": email, "created_at": createdAt, "phone": savedPhone,
	})
}

func (s *Service) updateProfile(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromRequest(r)
	if !ok || strings.TrimSpace(r.PathValue("id")) != strings.TrimSpace(fmt.Sprint(userID)) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "You can only update your own profile"})
		return
	}

	var input struct {
		Name  string `json:"name"`
		Phone string `json:"phone"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Phone = strings.TrimSpace(input.Phone)
	if input.Name == "" || len(input.Name) > 100 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Name is required and must be at most 100 characters"})
		return
	}
	if len(input.Phone) > 50 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Phone must be at most 50 characters"})
		return
	}

	var updatedID any
	var email string
	var phone sql.NullString
	err := s.db.QueryRowContext(r.Context(),
		`UPDATE users SET name = $1, phone = NULLIF($2, '')
		 WHERE id::text = $3
		 RETURNING id, name, email, phone`,
		input.Name, input.Phone, r.PathValue("id"),
	).Scan(&updatedID, &input.Name, &email, &phone)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update profile"})
		return
	}

	var savedPhone any
	if phone.Valid {
		savedPhone = phone.String
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": updatedID, "name": input.Name, "email": email, "phone": savedPhone,
	})
}

func (s *Service) updateCookiePreferences(w http.ResponseWriter, r *http.Request) {
	var input struct {
		UserID      any             `json:"user_id"`
		Preferences json.RawMessage `json:"preferences"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.UserID == nil || input.UserID == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication required"})
		return
	}
	var preferences any
	if len(input.Preferences) > 0 {
		preferences = input.Preferences
	}
	if _, err := s.db.ExecContext(r.Context(),
		"UPDATE users SET cookie_preferences = $1 WHERE id = $2", preferences, sqlID(input.UserID),
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update preferences"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Preferences updated"})
}

func (s *Service) findUserByEmail(ctx context.Context, email string) (userRecord, bool, error) {
	var user userRecord
	err := s.db.QueryRowContext(ctx,
		"SELECT id, name, email, password FROM users WHERE email = $1 LIMIT 1", email,
	).Scan(&user.id, &user.name, &user.email, &user.password)
	if errors.Is(err, sql.ErrNoRows) {
		return userRecord{}, false, nil
	}
	if err != nil {
		return userRecord{}, false, err
	}
	return user, true, nil
}

func (s *Service) insertUser(ctx context.Context, name *string, email string, password []byte) (userRecord, error) {
	var user userRecord
	err := s.db.QueryRowContext(ctx,
		"INSERT INTO users (name, email, password) VALUES ($1, $2, $3) RETURNING id, name, email",
		name, email, string(password),
	).Scan(&user.id, &user.name, &user.email)
	return user, err
}

func userClaims(user userRecord, withRole bool) jwt.MapClaims {
	claims := jwt.MapClaims{"id": user.id, "email": user.email}
	if withRole {
		claims["role"] = "user"
	}
	return claims
}

func publicUser(user userRecord, includeName bool) map[string]any {
	result := map[string]any{"id": user.id, "email": user.email}
	if includeName {
		result["name"] = user.name
	}
	return result
}
