package config

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const passwordKDFPrefix = "pbkdf2-sha256"

// HashPassword hashes an admin password using PBKDF2-SHA256 with a random 16-byte salt.
func HashPassword(password string) (string, error) {
	if strings.TrimSpace(password) == "" {
		return "", fmt.Errorf("password cannot be empty")
	}
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return "", err
	}
	sum, err := pbkdf2.Key(sha256.New, password, salt, backupIterations, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s$%d$%s$%s",
		passwordKDFPrefix,
		backupIterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(sum),
	), nil
}

// VerifyPassword verifies a plaintext password against a stored PBKDF2-SHA256 hash.
func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != passwordKDFPrefix {
		return false
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters < minKDFReqs {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) < 8 {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(expected) != 32 {
		return false
	}
	actual, err := pbkdf2.Key(sha256.New, password, salt, iters, 32)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// GenerateProfileToken creates a new Bearer token ("cw_...") and its SHA-256 hex digest.
func GenerateProfileToken() (plaintext string, sha256Hex string, err error) {
	buf := make([]byte, 24)
	if _, err = io.ReadFull(rand.Reader, buf); err != nil {
		return "", "", err
	}
	plaintext = "cw_" + base64.RawURLEncoding.EncodeToString(buf)
	return plaintext, HashToken(plaintext), nil
}

// HashToken returns the lowercase SHA-256 hex digest of a Bearer token.
func HashToken(plaintext string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(plaintext)))
	return hex.EncodeToString(sum[:])
}

// VerifyTokenHash checks a plaintext Bearer token against a stored SHA-256 hex digest.
func VerifyTokenHash(plaintext, expectedHex string) bool {
	if strings.TrimSpace(plaintext) == "" || strings.TrimSpace(expectedHex) == "" {
		return false
	}
	actual := HashToken(plaintext)
	return subtle.ConstantTimeCompare([]byte(actual), []byte(strings.ToLower(strings.TrimSpace(expectedHex)))) == 1
}
