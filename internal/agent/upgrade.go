package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

const maxUpgradeBinaryBytes int64 = 256 * 1024 * 1024 // 256 MiB

// PerformSelfUpgrade downloads the new agent binary to a unique temp file, verifies its SHA-256,
// atomically renames it over binPath, and returns nil so caller can acknowledge op.result
// and gracefully exit (systemd restarts within ~1s while KillMode=process keeps miners alive).
func PerformSelfUpgrade(ctx context.Context, binPath string, payload protocol.UpgradeAgentPayload, httpClients ...*http.Client) error {
	if strings.TrimSpace(payload.URL) == "" {
		return fmt.Errorf("upgrade url is required")
	}
	wantSHA := strings.ToLower(strings.TrimSpace(payload.SHA256))
	if !isValidSHA256(wantSHA) {
		return fmt.Errorf("valid upgrade sha256 is required")
	}

	dlCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	client := http.DefaultClient
	if len(httpClients) > 0 && httpClients[0] != nil {
		client = httpClients[0]
	}

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, payload.URL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download agent binary: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download agent binary: HTTP %d", resp.StatusCode)
	}

	if err := os.MkdirAll(filepath.Dir(binPath), 0o755); err != nil {
		return err
	}
	if err := checkDiskSpace(filepath.Dir(binPath), uint64(maxUpgradeBinaryBytes)); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(binPath), filepath.Base(binPath)+".next-*")
	if err != nil {
		return err
	}
	nextPath := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(nextPath)
		}
	}()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, maxUpgradeBinaryBytes+1))
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("write agent binary: %w", err)
	}
	if written > maxUpgradeBinaryBytes {
		_ = f.Close()
		return fmt.Errorf("agent binary exceeds max size (%d bytes)", maxUpgradeBinaryBytes)
	}
	if err := f.Chmod(0o755); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if gotSHA != wantSHA {
		return fmt.Errorf("agent binary sha256 mismatch: got %s, want %s", gotSHA, wantSHA)
	}
	if err := os.Rename(nextPath, binPath); err != nil {
		return fmt.Errorf("atomic replace agent binary: %w", err)
	}
	cleanup = false
	return nil
}
