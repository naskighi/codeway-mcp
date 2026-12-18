package config

import (
	"bytes"
	"strings"
	"testing"
)

func TestEncryptAndDecryptBackup(t *testing.T) {
	plain := []byte(`{"servers":[{"name":"db","env":{"SECRET":"top-secret"}}],"profiles":[],"settings":{}}`)
	enc, err := EncryptBackup(plain, "strong-pass-123")
	if err != nil {
		t.Fatalf("EncryptBackup failed: %v", err)
	}
	if !IsEncryptedBackup(enc) {
		t.Fatalf("expected IsEncryptedBackup=true")
	}
	if bytes.Contains(enc, []byte("top-secret")) {
		t.Fatalf("plaintext secret leaked in encrypted envelope")
	}

	dec, err := DecryptBackup(enc, "strong-pass-123")
	if err != nil {
		t.Fatalf("DecryptBackup failed: %v", err)
	}
	if !bytes.Equal(dec, plain) {
		t.Fatalf("decrypted mismatch: got %s", string(dec))
	}

	if _, err := DecryptBackup(enc, "wrong-password"); err == nil || !strings.Contains(err.Error(), "invalid password") {
		t.Fatalf("expected invalid password error, got: %v", err)
	}
	if _, err := EncryptBackup(plain, ""); err == nil {
		t.Fatalf("expected error for empty password")
	}
}
