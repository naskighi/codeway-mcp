package config

import (
	"strings"
	"testing"
)

func TestHashAndVerifyPassword(t *testing.T) {
	h, err := HashPassword("s3cur3-admin-pw")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword("s3cur3-admin-pw", h) {
		t.Fatalf("expected password verification to succeed")
	}
	if VerifyPassword("wrong-pw", h) {
		t.Fatalf("expected wrong password to fail")
	}
	if VerifyPassword("s3cur3-admin-pw", "invalid-format") {
		t.Fatalf("expected malformed hash to fail")
	}
}

func TestGenerateAndVerifyProfileToken(t *testing.T) {
	tok, hash, err := GenerateProfileToken()
	if err != nil {
		t.Fatalf("GenerateProfileToken failed: %v", err)
	}
	if !strings.HasPrefix(tok, "cw_") || len(hash) != 64 {
		t.Fatalf("unexpected token/hash format: %q / %q", tok, hash)
	}
	if !VerifyTokenHash(tok, hash) {
		t.Fatalf("expected token verification to succeed")
	}
	if VerifyTokenHash(tok+"x", hash) {
		t.Fatalf("expected modified token to fail")
	}
}
