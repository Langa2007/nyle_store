package auth

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func parseJWTDuration(value string) (time.Duration, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("duration is empty")
	}
	if duration, err := time.ParseDuration(value); err == nil && duration > 0 {
		return duration, nil
	}
	for _, unit := range []struct {
		suffix     string
		multiplier time.Duration
	}{{"d", 24 * time.Hour}, {"w", 7 * 24 * time.Hour}} {
		if strings.HasSuffix(value, unit.suffix) {
			amount, err := strconv.ParseFloat(strings.TrimSuffix(value, unit.suffix), 64)
			if err != nil || amount <= 0 {
				break
			}
			duration := time.Duration(amount * float64(unit.multiplier))
			if duration > 0 {
				return duration, nil
			}
			break
		}
	}
	return 0, fmt.Errorf("unsupported duration %q", value)
}

func (s *Service) signToken(secret []byte, claims jwt.MapClaims, ttl time.Duration) (string, error) {
	now := s.now()
	claims["iat"] = now.Unix()
	claims["exp"] = now.Add(ttl).Unix()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(secret)
	if err != nil {
		return "", fmt.Errorf("sign authentication token: %w", err)
	}
	return signed, nil
}

func (s *Service) signAccess(claims jwt.MapClaims, ttl time.Duration) (string, error) {
	return s.signToken([]byte(s.cfg.JWTSecret), claims, ttl)
}

func (s *Service) signRefresh(claims jwt.MapClaims, ttl time.Duration) (string, error) {
	return s.signToken([]byte(s.cfg.JWTRefreshSecret), claims, ttl)
}

func parseToken(raw string, secret string) (jwt.MapClaims, error) {
	token, err := jwt.Parse(raw, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token")
	}
	return claims, nil
}

func numericClaim(claims jwt.MapClaims, name string) (float64, bool) {
	value, ok := claims[name].(float64)
	return value, ok
}

func tokenID(claims jwt.MapClaims) (any, bool) {
	id, ok := claims["id"]
	if !ok || id == nil {
		return nil, false
	}
	return id, true
}

func tokenAdmin(claims jwt.MapClaims) bool {
	isAdmin, ok := claims["is_admin"].(bool)
	return ok && isAdmin
}

func tokenRole(claims jwt.MapClaims) string {
	role, _ := claims["role"].(string)
	return role
}
