package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

func TestDownloaderRangeResume(t *testing.T) {
	full := []byte(strings.Repeat("oasis-range-resume-payload-", 40))
	sum := sha256.Sum256(full)
	wantSHA := hex.EncodeToString(sum[:])

	var sawRange bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rng := r.Header.Get("Range")
		if strings.HasPrefix(rng, "bytes=") {
			sawRange = true
			startStr := strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-")
			start, _ := strconv.Atoi(startStr)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(full)-1, len(full)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(full[start:])
			return
		}
		_, _ = w.Write(full)
	}))
	defer srv.Close()

	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	dl, err := NewDownloader(cacheDir)
	if err != nil {
		t.Fatal(err)
	}

	rawURL := srv.URL + "/miner.tar"
	urlSum := sha256.Sum256([]byte(rawURL))
	partPath := filepath.Join(cacheDir, ".download."+hex.EncodeToString(urlSum[:8])+".part")
	if err := os.WriteFile(partPath, full[:123], 0o600); err != nil {
		t.Fatal(err)
	}

	path, gotSHA, err := dl.Download(context.Background(), rawURL, wantSHA)
	if err != nil {
		t.Fatalf("resumed download failed: %v", err)
	}
	if !sawRange || gotSHA != wantSHA {
		t.Fatalf("expected Range resume and sha=%s, sawRange=%v gotSHA=%s", wantSHA, sawRange, gotSHA)
	}
	gotBytes, err := os.ReadFile(path)
	if err != nil || string(gotBytes) != string(full) {
		t.Fatalf("resumed file content mismatch")
	}
}

func TestGCLRUQuotaAndCleanup(t *testing.T) {
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	verDir := filepath.Join(dir, "instances", "cpu", "versions")
	opsOld := filepath.Join(dir, "operations", "op-old")
	_ = os.MkdirAll(cacheDir, 0o700)
	_ = os.MkdirAll(filepath.Join(verDir, "unpack-stale"), 0o700)
	_ = os.MkdirAll(filepath.Join(verDir, "v1"), 0o700)
	_ = os.MkdirAll(opsOld, 0o700)

	now := time.Now()
	oldest := filepath.Join(cacheDir, "oldest.tar")
	newer := filepath.Join(cacheDir, "newer.tar")
	active := filepath.Join(cacheDir, "active.tar")
	_ = os.WriteFile(oldest, make([]byte, 100), 0o600)
	_ = os.WriteFile(newer, make([]byte, 100), 0o600)
	_ = os.WriteFile(active, make([]byte, 100), 0o600)
	_ = os.Chtimes(oldest, now.Add(-3*time.Hour), now.Add(-3*time.Hour))
	_ = os.Chtimes(newer, now.Add(-2*time.Hour), now.Add(-2*time.Hour))
	_ = os.Chtimes(active, now.Add(-4*time.Hour), now.Add(-4*time.Hour))

	_ = os.Chtimes(filepath.Join(verDir, "unpack-stale"), now.Add(-3*time.Hour), now.Add(-3*time.Hour))
	_ = os.WriteFile(filepath.Join(opsOld, "output.log"), []byte("log"), 0o600)
	_ = os.Chtimes(opsOld, now.Add(-31*24*time.Hour), now.Add(-31*24*time.Hour))

	// Quota of 200 bytes forces evicting oldest unreferenced tar while keeping active and newer.
	RunGCWithQuota(dir, map[string]struct{}{"active": {}}, map[string]map[string]struct{}{"cpu": {"v1": {}}}, now, 200)

	if _, err := os.Stat(oldest); !os.IsNotExist(err) {
		t.Fatal("expected oldest unreferenced tar evicted by LRU quota")
	}
	if _, err := os.Stat(newer); err != nil {
		t.Fatal("expected newer tar kept within quota")
	}
	if _, err := os.Stat(active); err != nil {
		t.Fatal("expected active tar protected even though oldest")
	}
	if _, err := os.Stat(filepath.Join(verDir, "unpack-stale")); !os.IsNotExist(err) {
		t.Fatal("expected stale unpack-* dir removed")
	}
	if _, err := os.Stat(opsOld); !os.IsNotExist(err) {
		t.Fatal("expected empty old operation directory pruned")
	}
}

func TestSlimTelemetryGPUs(t *testing.T) {
	temp := 61.0
	vram := 24576
	slim := slimTelemetryGPUs([]protocol.GPUMetrics{{
		ID:      "nv-0",
		BusID:   "01:00.0",
		Vendor:  "NVIDIA",
		Model:   "RTX 4090",
		VRAMMB:  &vram,
		VBIOS:   "95.02",
		MemType: "GDDR6X",
		TempC:   &temp,
	}})
	if len(slim) != 1 || slim[0].ID != "nv-0" || slim[0].TempC == nil || *slim[0].TempC != 61.0 {
		t.Fatalf("unexpected slim GPU dynamic fields: %+v", slim)
	}
	if slim[0].Model != "" || slim[0].Vendor != "" || slim[0].VRAMMB != nil || slim[0].VBIOS != "" {
		t.Fatalf("expected static fields stripped, got %+v", slim[0])
	}
}
