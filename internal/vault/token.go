package vault

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

// GenerateToken generates a CSPRNG token encoded with base64url (no padding) and an optional prefix.
func GenerateToken(prefix string, randomBytes int) (string, error) {
	if randomBytes < 16 {
		return "", fmt.Errorf("randomBytes must be at least 16, got %d", randomBytes)
	}
	b := make([]byte, randomBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken returns the lowercase hex SHA-256 digest of a raw token or bucket key.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// EqualConstantTime compares two strings in constant time to prevent timing side channels.
func EqualConstantTime(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
