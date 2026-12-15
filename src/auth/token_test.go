package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestTokenValidation(t *testing.T) {
	key := strings.Repeat("a", 32)
	tokens, err := NewTokens(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := tokens.Issue(42)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := tokens.UserID(raw); err != nil || id != 42 {
		t.Fatalf("unexpected user ID %d, error %v", id, err)
	}
	if _, err := NewTokens("short"); err == nil {
		t.Fatal("accepted short signing key")
	}

	future := jwt.NewNumericDate(time.Now().Add(time.Hour))
	past := jwt.NewNumericDate(time.Now().Add(-time.Hour))
	for _, tc := range []struct {
		name   string
		method jwt.SigningMethod
		expiry *jwt.NumericDate
		secret string
	}{
		{"expired", jwt.SigningMethodHS256, past, key},
		{"missing expiry", jwt.SigningMethodHS256, nil, key},
		{"wrong algorithm", jwt.SigningMethodHS512, future, key},
		{"wrong signature", jwt.SigningMethodHS256, future, strings.Repeat("b", 32)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := jwt.RegisteredClaims{Issuer: issuer, Subject: "42", ExpiresAt: tc.expiry}
			raw, err := jwt.NewWithClaims(tc.method, claims).SignedString([]byte(tc.secret))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tokens.UserID(raw); err == nil {
				t.Fatal("accepted invalid token")
			}
		})
	}
}
