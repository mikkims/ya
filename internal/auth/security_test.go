package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestTokenRejectsWrongAlgorithmExpiredAndLegacyKey(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	for _, tc := range []struct {
		name    string
		method  jwt.SigningMethod
		key     []byte
		expires time.Time
	}{
		{"wrong algorithm", jwt.SigningMethodHS384, key, time.Now().Add(time.Hour)},
		{"expired", jwt.SigningMethodHS256, key, time.Now().Add(-time.Hour)},
		{"legacy key", jwt.SigningMethodHS256, []byte("shortener-cookie-signing-key"), time.Now().Add(time.Hour)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := jwt.NewWithClaims(tc.method, jwt.RegisteredClaims{Subject: "user", ExpiresAt: jwt.NewNumericDate(tc.expires)}).SignedString(tc.key)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := UserIDFromToken(key, value); ok {
				t.Fatal("invalid token accepted")
			}
		})
	}
}
