package vault

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemory       uint32 = 64 * 1024 // 64 MiB
	argonIterations   uint32 = 2
	argonParallelism  uint8  = 4
	argonSaltLen             = 16
	argonKeyLen       uint32 = 32
	maxPasswordBytes         = 1024
	maxConcurrentHash        = 4
)

var (
	argonSem          = make(chan struct{}, maxConcurrentHash)
	dummyHashOnce     sync.Once
	dummyPasswordHash string
)

func getDummyPasswordHash() string {
	dummyHashOnce.Do(func() {
		salt := []byte("oasis-dummy-salt")
		argonSem <- struct{}{}
		key := argon2.IDKey([]byte("oasis-dummy-password"), salt, argonIterations, argonMemory, argonParallelism, argonKeyLen)
		<-argonSem
		dummyPasswordHash = fmt.Sprintf(
			"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
			argon2.Version,
			argonMemory,
			argonIterations,
			argonParallelism,
			base64.RawStdEncoding.EncodeToString(salt),
			base64.RawStdEncoding.EncodeToString(key),
		)
	})
	return dummyPasswordHash
}

// HashPassword hashes a plaintext password using Argon2id and encodes it in PHC string format.
func HashPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("password must not be empty")
	}
	if len(password) > maxPasswordBytes {
		return "", errors.New("password too long")
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	argonSem <- struct{}{}
	hash := argon2.IDKey([]byte(password), salt, argonIterations, argonMemory, argonParallelism, argonKeyLen)
	<-argonSem
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonIterations,
		argonParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword verifies a plaintext password against a PHC-formatted Argon2id hash
// using constant-time comparison.
func VerifyPassword(password, encoded string) (bool, error) {
	if len(password) > maxPasswordBytes {
		return false, errors.New("password too long")
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false, errors.New("invalid argon2id hash format")
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("unsupported argon2id version")
	}

	var memory, iterations uint32
	var parallelism uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
		return false, errors.New("invalid argon2id parameters")
	}
	if memory == 0 || iterations == 0 || parallelism == 0 {
		return false, errors.New("argon2id parameters must be positive")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false, errors.New("invalid argon2id salt")
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) == 0 {
		return false, errors.New("invalid argon2id digest")
	}

	argonSem <- struct{}{}
	computed := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, uint32(len(expected)))
	<-argonSem
	return subtle.ConstantTimeCompare(computed, expected) == 1, nil
}

// DummyVerify runs an Argon2id verification against a fixed dummy hash so callers
// can mask user-existence timing differences on failed logins.
func DummyVerify(password string) {
	if len(password) > maxPasswordBytes {
		password = password[:maxPasswordBytes]
	}
	_, _ = VerifyPassword(password, getDummyPasswordHash())
}
