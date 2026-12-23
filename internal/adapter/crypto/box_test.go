package crypto_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
)

func TestSecretBoxRoundTripAndTamperDetection(t *testing.T) {
	t.Parallel()

	hexKey, err := crypto.GenerateKeyHex()
	if err != nil {
		t.Fatalf("GenerateKeyHex: %v", err)
	}
	key, err := crypto.ParseKey(hexKey)
	if err != nil {
		t.Fatalf("ParseKey(hex): %v", err)
	}
	b64Key := base64.StdEncoding.EncodeToString(key)
	parsedB64, err := crypto.ParseKey(b64Key)
	if err != nil || !bytes.Equal(parsedB64, key) {
		t.Fatalf("ParseKey(base64) mismatch: err=%v", err)
	}

	box, err := crypto.NewSecretBox(key)
	if err != nil {
		t.Fatalf("NewSecretBox: %v", err)
	}

	secret := []byte("totp-secret-base32-value")
	ct1, err := box.Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt #1: %v", err)
	}
	ct2, err := box.Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt #2: %v", err)
	}
	if bytes.Equal(ct1, ct2) {
		t.Fatal("expected distinct nonces for identical plaintexts")
	}

	got, err := box.Decrypt(ct1)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if !bytes.Equal(got, secret) {
		t.Fatalf("got %q, want %q", got, secret)
	}

	// Tamper with ciphertext
	tampered := append([]byte(nil), ct1...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := box.Decrypt(tampered); err == nil {
		t.Fatal("expected error when decrypting tampered ciphertext")
	}

	// Wrong key
	otherHex, _ := crypto.GenerateKeyHex()
	otherKey, _ := crypto.ParseKey(otherHex)
	otherBox, _ := crypto.NewSecretBox(otherKey)
	if _, err := otherBox.Decrypt(ct1); err == nil {
		t.Fatal("expected error when decrypting with wrong key")
	}

	// Oversized plaintext rejected to prevent allocation overflow / abuse
	oversized := make([]byte, (1<<20)+1)
	if _, err := box.Encrypt(oversized); !errors.Is(err, crypto.ErrPlaintextTooLarge) {
		t.Fatalf("expected ErrPlaintextTooLarge, got %v", err)
	}
}
