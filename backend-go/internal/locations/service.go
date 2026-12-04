package locations

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
)

type Service struct {
	db           *sql.DB
	authenticate auth.Middleware
}

type Location struct {
	ID        int64     `json:"id"`
	UserID    any       `json:"user_id"`
	Name      *string   `json:"name"`
	Address   string    `json:"address"`
	Latitude  *string   `json:"latitude"`
	Longitude *string   `json:"longitude"`
	IsDefault bool      `json:"is_default"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type saveLocationInput struct {
	UserID    any             `json:"user_id"`
	Name      *string         `json:"name"`
	Address   *string         `json:"address"`
	Latitude  json.RawMessage `json:"latitude"`
	Longitude json.RawMessage `json:"longitude"`
	IsDefault bool            `json:"is_default"`
}

func NewService(db *sql.DB, authenticate auth.Middleware) (*Service, error) {
	if db == nil {
		return nil, fmt.Errorf("locations database is required")
	}
	if authenticate == nil {
		return nil, fmt.Errorf("locations authentication middleware is required")
	}
	return &Service{db: db, authenticate: authenticate}, nil
}

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/location", s.authenticate(http.HandlerFunc(s.saveLocation)))
	mux.Handle("GET /api/location", s.authenticate(http.HandlerFunc(s.getLocations)))
	mux.Handle("DELETE /api/location/{id}", s.authenticate(http.HandlerFunc(s.deleteLocation)))
}

func (s *Service) saveLocation(w http.ResponseWriter, r *http.Request) {
	var input saveLocationInput
	if !decodeJSON(w, r, &input, false) {
		return
	}
	userID, ok := requestUserID(r, input.UserID)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "User identification required"})
		return
	}
	if input.Address == nil || *input.Address == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Address is required"})
		return
	}

	name := input.Name
	if name == nil || *name == "" {
		defaultName := "Default"
		name = &defaultName
	}
	latitude, err := decimalParameter(input.Latitude)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save location"})
		return
	}
	longitude, err := decimalParameter(input.Longitude)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save location"})
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save location"})
		return
	}
	defer tx.Rollback()

	if input.IsDefault {
		if _, err := tx.ExecContext(r.Context(),
			"UPDATE user_locations SET is_default = false WHERE user_id = $1", userID,
		); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save location"})
			return
		}
	}

	location, err := scanLocation(tx.QueryRowContext(r.Context(),
		`INSERT INTO user_locations (user_id, name, address, latitude, longitude, is_default)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 RETURNING id, user_id, name, address, latitude::text, longitude::text, is_default, created_at, updated_at`,
		userID, name, input.Address, latitude, longitude, input.IsDefault,
	))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save location"})
		return
	}
	if err := tx.Commit(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save location"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"message":  "Location saved successfully",
		"location": location,
	})
}

func (s *Service) getLocations(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromRequest(r)
	if !ok {
		userID, ok = usableID(r.URL.Query().Get("user_id"))
	}
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "User identification required"})
		return
	}

	rows, err := s.db.QueryContext(r.Context(),
		`SELECT id, user_id, name, address, latitude::text, longitude::text, is_default, created_at, updated_at
		 FROM user_locations
		 WHERE user_id = $1
		 ORDER BY is_default DESC, updated_at DESC`,
		userID,
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch locations"})
		return
	}
	defer rows.Close()

	locations := make([]Location, 0)
	for rows.Next() {
		location, err := scanLocation(rows)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch locations"})
			return
		}
		locations = append(locations, location)
	}
	if err := rows.Err(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch locations"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"locations": locations})
}

func (s *Service) deleteLocation(w http.ResponseWriter, r *http.Request) {
	var input struct {
		UserID any `json:"user_id"`
	}
	if !decodeJSON(w, r, &input, true) {
		return
	}
	userID, ok := requestUserID(r, input.UserID)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "User identification required"})
		return
	}

	var deletedID int64
	err := s.db.QueryRowContext(r.Context(),
		"DELETE FROM user_locations WHERE id = $1 AND user_id = $2 RETURNING id",
		r.PathValue("id"), userID,
	).Scan(&deletedID)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Location not found or not owned by user"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to delete location"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Location deleted successfully"})
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanLocation(row rowScanner) (Location, error) {
	var (
		location  Location
		name      sql.NullString
		latitude  sql.NullString
		longitude sql.NullString
	)
	err := row.Scan(
		&location.ID, &location.UserID, &name, &location.Address,
		&latitude, &longitude, &location.IsDefault, &location.CreatedAt, &location.UpdatedAt,
	)
	if err != nil {
		return Location{}, err
	}
	if name.Valid {
		location.Name = &name.String
	}
	if latitude.Valid {
		location.Latitude = &latitude.String
	}
	if longitude.Valid {
		location.Longitude = &longitude.String
	}
	return location, nil
}

func requestUserID(r *http.Request, fallback any) (any, bool) {
	if userID, ok := auth.UserIDFromRequest(r); ok {
		return userID, true
	}
	return usableID(fallback)
}

func usableID(value any) (any, bool) {
	switch typed := value.(type) {
	case nil:
		return nil, false
	case string:
		typed = strings.TrimSpace(typed)
		if typed == "" {
			return nil, false
		}
		return typed, true
	case float64:
		if typed == 0 {
			return nil, false
		}
		return int64(typed), true
	case int64:
		return typed, typed != 0
	case int:
		return typed, typed != 0
	default:
		return value, true
	}
}

func decimalParameter(raw json.RawMessage) (any, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	switch typed := value.(type) {
	case json.Number:
		if _, err := typed.Float64(); err != nil {
			return nil, err
		}
		return typed.String(), nil
	case string:
		return typed, nil
	default:
		return nil, fmt.Errorf("coordinate must be a number or string")
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any, optional bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(target); err != nil {
		if optional && errors.Is(err, io.EOF) {
			return true
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
