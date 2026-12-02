package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestTokenRoundTrip(t *testing.T) {
	token, err := NewToken([]byte("0123456789abcdef0123456789abcdef"), "user-42")
	if err != nil {
		t.Fatalf("NewToken() error = %v", err)
	}
	if strings.Count(token, ".") != 2 {
		t.Fatalf("token is not a JWT: %q", token)
	}
	userID, ok := UserIDFromToken([]byte("0123456789abcdef0123456789abcdef"), token)
	if !ok || userID != "user-42" {
		t.Fatalf("UserIDFromToken() = %q, %v", userID, ok)
	}
}

func TestTokenRejectsInvalidSignature(t *testing.T) {
	token, err := NewToken([]byte("0123456789abcdef0123456789abcdef"), "user-42")
	if err != nil {
		t.Fatalf("NewToken() error = %v", err)
	}
	signatureStart := strings.LastIndex(token, ".") + 1
	last := token[signatureStart]
	replacement := byte('a')
	if last == replacement {
		replacement = 'b'
	}
	token = token[:signatureStart] + string(replacement) + token[signatureStart+1:]
	if _, ok := UserIDFromToken([]byte("0123456789abcdef0123456789abcdef"), token); ok {
		t.Fatal("token with invalid signature was accepted")
	}
}

func TestKeysAndClaims(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	other := []byte("fedcba9876543210fedcba9876543210")
	value, err := NewToken(key, "user")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := UserIDFromToken(other, value); ok {
		t.Fatal("different key accepted")
	}
	claims := new(jwt.RegisteredClaims)
	token, err := jwt.ParseWithClaims(value, claims, func(token *jwt.Token) (any, error) { return key, nil })
	if err != nil || token.Method != jwt.SigningMethodHS256 || claims.ExpiresAt == nil || claims.IssuedAt == nil || claims.ExpiresAt.Sub(claims.IssuedAt.Time) != 24*time.Hour {
		t.Fatalf("invalid claims: %v", err)
	}
}
