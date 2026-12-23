package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	cipherVersion     byte = 1
	maxPlaintextBytes      = 1 << 20 // 1 MiB cap; SecretBox is for small credentials/configs.
)

var (
	ErrInvalidKey        = errors.New("secret key must be 32 bytes (64 hex chars or 44-char base64)")
	ErrInvalidCiphertext = errors.New("invalid or corrupted ciphertext")
	ErrPlaintextTooLarge = errors.New("plaintext exceeds maximum secret size")
)

// SecretBox encrypts and decrypts DB-stored third-party credentials using AES-256-GCM.
type SecretBox struct {
	aead cipher.AEAD
}

// ParseKey decodes a 32-byte secret key from hex (64 chars) or standard/URL base64.
func ParseKey(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if len(s) == 64 {
		if b, err := hex.DecodeString(s); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	return nil, ErrInvalidKey
}

// GenerateKeyHex generates a cryptographically random 32-byte hex key.
func GenerateKeyHex() (string, error) {
	b := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", fmt.Errorf("generate key: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// NewSecretBox constructs a SecretBox from a 32-byte key.
func NewSecretBox(key []byte) (*SecretBox, error) {
	if len(key) != 32 {
		return nil, ErrInvalidKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("gcm: %w", err)
	}
	return &SecretBox{aead: aead}, nil
}

// Encrypt encrypts plaintext into: [version(1B) || nonce(12B) || ciphertext+tag].
func (b *SecretBox) Encrypt(plaintext []byte) ([]byte, error) {
	if len(plaintext) > maxPlaintextBytes {
		return nil, ErrPlaintextTooLarge
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("read nonce: %w", err)
	}
	out := make([]byte, 0, 1+len(nonce)+len(plaintext)+b.aead.Overhead())
	out = append(out, cipherVersion)
	out = append(out, nonce...)
	out = b.aead.Seal(out, nonce, plaintext, []byte{cipherVersion})
	return out, nil
}

// Decrypt authenticates and decrypts ciphertext created by Encrypt.
func (b *SecretBox) Decrypt(ciphertext []byte) ([]byte, error) {
	minLen := 1 + b.aead.NonceSize() + b.aead.Overhead()
	if len(ciphertext) < minLen {
		return nil, ErrInvalidCiphertext
	}
	if ciphertext[0] != cipherVersion {
		return nil, ErrInvalidCiphertext
	}
	nonceEnd := 1 + b.aead.NonceSize()
	nonce := ciphertext[1:nonceEnd]
	sealed := ciphertext[nonceEnd:]
	plain, err := b.aead.Open(nil, nonce, sealed, []byte{cipherVersion})
	if err != nil {
		return nil, ErrInvalidCiphertext
	}
	return plain, nil
}
