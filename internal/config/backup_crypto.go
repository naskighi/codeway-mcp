package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const (
	backupFormatV1   = "codeway-mcp-backup-v1"
	backupKDF        = "pbkdf2-sha256"
	backupIterations = 600000
	minKDFReqs       = 100000
)

// EncryptedBackup represents a password-encrypted configuration backup envelope.
type EncryptedBackup struct {
	Encrypted  bool   `json:"encrypted"`
	Format     string `json:"format"`
	KDF        string `json:"kdf"`
	Iterations int    `json:"iterations"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// IsEncryptedBackup reports whether raw JSON appears to be an encrypted backup envelope.
func IsEncryptedBackup(raw []byte) bool {
	var probe struct {
		Encrypted bool   `json:"encrypted"`
		Format    string `json:"format"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return false
	}
	return probe.Encrypted && probe.Format == backupFormatV1
}

// EncryptBackup encrypts plaintext JSON bytes using PBKDF2-SHA256 + AES-256-GCM.
func EncryptBackup(plaintext []byte, password string) ([]byte, error) {
	if strings.TrimSpace(password) == "" {
		return nil, fmt.Errorf("password is required to encrypt backup")
	}

	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}

	key, err := pbkdf2.Key(sha256.New, password, salt, backupIterations, 32)
	if err != nil {
		return nil, fmt.Errorf("derive key: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	sealed := gcm.Seal(nil, nonce, plaintext, []byte(backupFormatV1))
	env := EncryptedBackup{
		Encrypted:  true,
		Format:     backupFormatV1,
		KDF:        backupKDF,
		Iterations: backupIterations,
		Salt:       base64.StdEncoding.EncodeToString(salt),
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed),
	}
	return json.MarshalIndent(env, "", "  ")
}

// DecryptBackup decrypts an EncryptedBackup JSON envelope using the provided password.
func DecryptBackup(raw []byte, password string) ([]byte, error) {
	if strings.TrimSpace(password) == "" {
		return nil, fmt.Errorf("password is required to decrypt backup")
	}

	var env EncryptedBackup
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("invalid encrypted backup JSON: %w", err)
	}
	if !env.Encrypted || env.Format != backupFormatV1 {
		return nil, fmt.Errorf("unsupported encrypted backup format %q", env.Format)
	}
	if env.KDF != backupKDF {
		return nil, fmt.Errorf("unsupported KDF %q", env.KDF)
	}
	if env.Iterations < minKDFReqs {
		return nil, fmt.Errorf("unsafe KDF iteration count %d", env.Iterations)
	}

	salt, err := base64.StdEncoding.DecodeString(env.Salt)
	if err != nil || len(salt) < 8 {
		return nil, fmt.Errorf("invalid salt")
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return nil, fmt.Errorf("invalid nonce")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("invalid ciphertext")
	}

	key, err := pbkdf2.Key(sha256.New, password, salt, env.Iterations, 32)
	if err != nil {
		return nil, fmt.Errorf("derive key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, fmt.Errorf("invalid nonce length")
	}

	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(backupFormatV1))
	if err != nil {
		return nil, fmt.Errorf("decryption failed: invalid password or corrupted backup")
	}
	return plain, nil
}
