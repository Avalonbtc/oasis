package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const (
	// DefaultKeyVersion is the prefix version used for newly encrypted secrets.
	DefaultKeyVersion = "v1"
	masterKeyBytes    = 32
	gcmNonceBytes     = 12
)

// Cipher encrypts and decrypts secrets at rest using AES-256-GCM with version prefixes,
// cached AEAD instances (avoiding per-call key expansion), and explicit AAD.
type Cipher struct {
	activeVersion string
	keys          map[string][masterKeyBytes]byte
	aeads         map[string]cipher.AEAD
}

// GenerateMasterKeyHex generates a cryptographically secure 256-bit master key encoded as hex.
func GenerateMasterKeyHex() (string, error) {
	b := make([]byte, masterKeyBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate master key: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// NewCipher constructs a single-version (v1) Cipher from a 64-character hex master key.
func NewCipher(masterKeyHex string) (*Cipher, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(masterKeyHex))
	if err != nil {
		return nil, fmt.Errorf("decode master key hex: %w", err)
	}
	if len(raw) != masterKeyBytes {
		return nil, fmt.Errorf("master key must be %d bytes (%d hex chars), got %d bytes", masterKeyBytes, masterKeyBytes*2, len(raw))
	}
	return NewKeyRing(DefaultKeyVersion, map[string][]byte{
		DefaultKeyVersion: raw,
	})
}

// NewKeyRing constructs a multi-version Cipher supporting key rotation.
// Encrypt always uses activeVersion; Decrypt dispatches on the stored version prefix.
func NewKeyRing(activeVersion string, keys map[string][]byte) (*Cipher, error) {
	if activeVersion == "" || strings.Contains(activeVersion, ":") {
		return nil, errors.New("invalid active key version")
	}
	if _, ok := keys[activeVersion]; !ok {
		return nil, fmt.Errorf("active key version %q missing from key ring", activeVersion)
	}
	copied := make(map[string][masterKeyBytes]byte, len(keys))
	aeads := make(map[string]cipher.AEAD, len(keys))
	for ver, raw := range keys {
		if ver == "" || strings.Contains(ver, ":") {
			return nil, fmt.Errorf("invalid key version %q", ver)
		}
		if len(raw) != masterKeyBytes {
			return nil, fmt.Errorf("key version %q must be %d bytes, got %d", ver, masterKeyBytes, len(raw))
		}
		var arr [masterKeyBytes]byte
		copy(arr[:], raw)
		copied[ver] = arr
		block, err := aes.NewCipher(arr[:])
		if err != nil {
			return nil, fmt.Errorf("init aes cipher for %q: %w", ver, err)
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("init gcm for %q: %w", ver, err)
		}
		aeads[ver] = gcm
	}
	return &Cipher{
		activeVersion: activeVersion,
		keys:          copied,
		aeads:         aeads,
	}, nil
}

// Encrypt encrypts plaintext with AES-256-GCM bound to aad, returning "<version>:<base64(nonce|ciphertext)>".
func (c *Cipher) Encrypt(plaintext, aad string) (string, error) {
	gcm := c.aeads[c.activeVersion]
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), []byte(aad))
	return c.activeVersion + ":" + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decodes and decrypts a version-prefixed AES-256-GCM secret verified against aad.
func (c *Cipher) Decrypt(encoded, aad string) (string, error) {
	ver, payload, ok := strings.Cut(encoded, ":")
	if !ok || ver == "" || payload == "" {
		return "", errors.New("invalid encrypted secret format")
	}
	gcm, exists := c.aeads[ver]
	if !exists {
		return "", fmt.Errorf("unknown secret key version %q", ver)
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", fmt.Errorf("decode encrypted secret payload: %w", err)
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize+gcm.Overhead() {
		return "", errors.New("encrypted secret payload too short")
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte(aad))
	if err != nil {
		return "", fmt.Errorf("decrypt secret: %w", err)
	}
	return string(plaintext), nil
}

// DeriveSubkey derives a deterministic 32-byte domain-separated subkey from the active master key.
func (c *Cipher) DeriveSubkey(purpose string) []byte {
	key := c.keys[c.activeVersion]
	return DeriveSubkey(key[:], purpose)
}

// DeriveSubkey derives a deterministic 32-byte subkey using HMAC-SHA256 domain separation.
func DeriveSubkey(masterKey []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, masterKey)
	mac.Write([]byte("oasis:"))
	mac.Write([]byte(purpose))
	return mac.Sum(nil)
}

// MachineSecretAAD returns the canonical AAD binding for encrypted machine credential columns.
func MachineSecretAAD(machineID uuid.UUID, column string) string {
	return machineID.String() + ":" + column
}
