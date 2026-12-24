package vault

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("s3cr3t-oasis-password")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$") {
		t.Fatalf("unexpected hash prefix: %q", hash)
	}

	ok, err := VerifyPassword("s3cr3t-oasis-password", hash)
	if err != nil || !ok {
		t.Fatalf("expected password verification to succeed, ok=%v err=%v", ok, err)
	}

	ok, err = VerifyPassword("wrong-password", hash)
	if err != nil || ok {
		t.Fatalf("expected wrong password to fail, ok=%v err=%v", ok, err)
	}

	if _, err := VerifyPassword("anything", "not-a-phc-hash"); err == nil {
		t.Fatal("expected invalid hash format to return error")
	}

	if _, err := HashPassword(""); err == nil {
		t.Fatal("expected empty password to return error")
	}

	// Ensure DummyVerify runs cleanly without panicking.
	DummyVerify("unknown-user-password")
}

func TestCipherEncryptDecryptAndAAD(t *testing.T) {
	keyHex, err := GenerateMasterKeyHex()
	if err != nil {
		t.Fatalf("GenerateMasterKeyHex failed: %v", err)
	}
	if len(keyHex) != 64 {
		t.Fatalf("expected 64 hex chars, got %d", len(keyHex))
	}

	c, err := NewCipher(keyHex)
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}

	machineID := uuid.New()
	aad := MachineSecretAAD(machineID, "ssh")
	ct, err := c.Encrypt("my-ssh-private-key", aad)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if !strings.HasPrefix(ct, "v1:") {
		t.Fatalf("expected v1: prefix, got %q", ct)
	}

	pt, err := c.Decrypt(ct, aad)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if pt != "my-ssh-private-key" {
		t.Fatalf("got %q, want %q", pt, "my-ssh-private-key")
	}

	// Wrong AAD must fail.
	if _, err := c.Decrypt(ct, MachineSecretAAD(machineID, "bmc")); err == nil {
		t.Fatal("expected decryption with wrong AAD to fail")
	}

	// Tampered ciphertext must fail.
	parts := strings.SplitN(ct, ":", 2)
	raw, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode ciphertext: %v", err)
	}
	raw[len(raw)-1] ^= 0xff
	tampered := parts[0] + ":" + base64.StdEncoding.EncodeToString(raw)
	if _, err := c.Decrypt(tampered, aad); err == nil {
		t.Fatal("expected decryption of tampered ciphertext to fail")
	}
}

func TestCipherKeyRotation(t *testing.T) {
	k1Hex, err := GenerateMasterKeyHex()
	if err != nil {
		t.Fatal(err)
	}
	k2Hex, err := GenerateMasterKeyHex()
	if err != nil {
		t.Fatal(err)
	}
	k1, _ := hex.DecodeString(k1Hex)
	k2, _ := hex.DecodeString(k2Hex)

	c1, err := NewKeyRing("v1", map[string][]byte{"v1": k1})
	if err != nil {
		t.Fatal(err)
	}
	oldCT, err := c1.Encrypt("legacy-secret", "aad-1")
	if err != nil {
		t.Fatal(err)
	}

	c2, err := NewKeyRing("v2", map[string][]byte{"v1": k1, "v2": k2})
	if err != nil {
		t.Fatal(err)
	}
	newCT, err := c2.Encrypt("fresh-secret", "aad-2")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(newCT, "v2:") {
		t.Fatalf("expected v2: prefix, got %q", newCT)
	}

	if got, err := c2.Decrypt(oldCT, "aad-1"); err != nil || got != "legacy-secret" {
		t.Fatalf("failed to decrypt v1 secret with v2 ring: got=%q err=%v", got, err)
	}
	if got, err := c2.Decrypt(newCT, "aad-2"); err != nil || got != "fresh-secret" {
		t.Fatalf("failed to decrypt v2 secret with v2 ring: got=%q err=%v", got, err)
	}
	if bytes.Equal(c2.DeriveSubkey("jwt"), c2.DeriveSubkey("other")) {
		t.Fatal("expected distinct subkeys per purpose")
	}
}

func TestTokenHelpers(t *testing.T) {
	t1, err := GenerateToken("oat_", 32)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	t2, err := GenerateToken("oat_", 32)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	if !strings.HasPrefix(t1, "oat_") || t1 == t2 {
		t.Fatalf("unexpected tokens: %q, %q", t1, t2)
	}
	if HashToken(t1) == HashToken(t2) || len(HashToken(t1)) != 64 {
		t.Fatal("unexpected hash output")
	}
	if !EqualConstantTime(t1, t1) || EqualConstantTime(t1, t2) {
		t.Fatal("unexpected EqualConstantTime behavior")
	}
}
