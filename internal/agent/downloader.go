package agent

import (
	"archive/tar"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	minFreeDiskBytes  uint64 = 1024 * 1024 * 1024 // 1 GiB
	maxDownloadBytes  int64  = 1 << 30            // 1 GiB
	maxExtractedBytes int64  = 2 << 30            // 2 GiB
	maxExtractedFiles        = 10000
)

type urlIndexEntry struct {
	SHA256       string `json:"sha256"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
}

// Downloader downloads, verifies, caches, and safely unpacks miner archives in pure Go
// with context cancellation, ETag negotiation, disk pre-check, and Zip-Slip protection.
type Downloader struct {
	cacheDir   string
	indexPath  string
	httpClient *http.Client
	mu         sync.Mutex
	index      map[string]urlIndexEntry
}

// NewDownloader creates a Downloader rooted at cacheDir.
func NewDownloader(cacheDir string) (*Downloader, error) {
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return nil, err
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 30 * time.Second
	d := &Downloader{
		cacheDir:  cacheDir,
		indexPath: filepath.Join(cacheDir, "url-index.json"),
		httpClient: &http.Client{
			Transport: tr,
			Timeout:   5 * time.Minute,
		},
		index: make(map[string]urlIndexEntry),
	}
	if idx, ok, _ := ReadJSONSafe[map[string]urlIndexEntry](d.indexPath); ok && idx != nil {
		d.index = idx
	}
	return d, nil
}

func buildDownloadCandidates(rawURL string) []string {
	mirror := strings.TrimRight(strings.TrimSpace(os.Getenv("OASIS_MIRROR_BASE_URL")), "/")
	if mirror == "" {
		return []string{rawURL}
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Path == "" {
		return []string{rawURL}
	}
	cand := mirror + u.Path
	if u.RawQuery != "" {
		cand += "?" + u.RawQuery
	}
	if cand == rawURL {
		return []string{rawURL}
	}
	return []string{cand, rawURL}
}

func (d *Downloader) downloadFromURL(ctx context.Context, fetchURL, indexURL, expectedSHA string) (cachePath, shaHex string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fetchURL, nil)
	if err != nil {
		return "", "", err
	}

	var prev urlIndexEntry
	if expectedSHA == "" {
		d.mu.Lock()
		prev = d.index[indexURL]
		d.mu.Unlock()
		if prev.SHA256 != "" {
			if _, statErr := os.Stat(filepath.Join(d.cacheDir, prev.SHA256+".tar")); statErr == nil {
				if prev.ETag != "" {
					req.Header.Set("If-None-Match", prev.ETag)
				}
				if prev.LastModified != "" {
					req.Header.Set("If-Modified-Since", prev.LastModified)
				}
			}
		}
	}

	urlSum := sha256.Sum256([]byte(fetchURL))
	partPath := filepath.Join(d.cacheDir, ".download."+hex.EncodeToString(urlSum[:8])+".part")
	var existingSize int64
	if info, statErr := os.Stat(partPath); statErr == nil && info.Size() > 0 && info.Size() < maxDownloadBytes {
		existingSize = info.Size()
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existingSize))
	}

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("download %s: %w", fetchURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified && prev.SHA256 != "" {
		p := filepath.Join(d.cacheDir, prev.SHA256+".tar")
		now := time.Now()
		_ = os.Chtimes(p, now, now)
		return p, prev.SHA256, nil
	}
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		// Stale/oversized partial file; clear and treat as error so caller can fall back or retry fresh.
		_ = os.Remove(partPath)
		return "", "", fmt.Errorf("download %s: HTTP 416 range not satisfiable", fetchURL)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("download %s: unexpected HTTP %d", fetchURL, resp.StatusCode)
	}

	resuming := resp.StatusCode == http.StatusPartialContent && existingSize > 0
	need := minFreeDiskBytes
	if resp.ContentLength > 0 {
		totalLen := resp.ContentLength
		if resuming {
			totalLen += existingSize
		}
		if triple := uint64(totalLen) * 3; triple > need {
			need = triple
		}
	}
	if err := checkDiskSpace(d.cacheDir, need); err != nil {
		return "", "", err
	}

	hasher := sha256.New()
	var partFile *os.File
	var alreadyWritten int64
	if resuming {
		rf, rerr := os.Open(partPath)
		if rerr != nil {
			resuming = false
		} else {
			if n, cerr := io.Copy(hasher, rf); cerr == nil && n == existingSize {
				alreadyWritten = n
			} else {
				resuming = false
				hasher.Reset()
			}
			_ = rf.Close()
		}
	}
	if resuming {
		partFile, err = os.OpenFile(partPath, os.O_APPEND|os.O_WRONLY, 0o600)
	} else {
		partFile, err = os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	}
	if err != nil {
		return "", "", err
	}

	removePart := false
	defer func() {
		if partFile != nil {
			_ = partFile.Close()
		}
		if removePart {
			_ = os.Remove(partPath)
		}
	}()

	remLimit := maxDownloadBytes - alreadyWritten
	written, err := io.Copy(io.MultiWriter(partFile, hasher), io.LimitReader(resp.Body, remLimit+1))
	if err != nil {
		// Keep .part on transient network/context interruption so next retry can Range-resume.
		return "", "", fmt.Errorf("stream download %s: %w", fetchURL, err)
	}
	if alreadyWritten+written > maxDownloadBytes {
		removePart = true
		return "", "", fmt.Errorf("download %s exceeds max allowed size (%d bytes)", fetchURL, maxDownloadBytes)
	}
	if err := partFile.Sync(); err != nil {
		removePart = true
		return "", "", fmt.Errorf("fsync download %s: %w", partPath, err)
	}
	if err := partFile.Close(); err != nil {
		removePart = true
		return "", "", err
	}
	partFile = nil

	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA != "" && gotSHA != expectedSHA {
		removePart = true
		return "", "", fmt.Errorf("sha256 mismatch for %s: got %s, want %s", fetchURL, gotSHA, expectedSHA)
	}

	finalPath := filepath.Join(d.cacheDir, gotSHA+".tar")
	if err := os.Rename(partPath, finalPath); err != nil {
		removePart = true
		return "", "", fmt.Errorf("commit cache file: %w", err)
	}
	now := time.Now()
	_ = os.Chtimes(finalPath, now, now)

	d.mu.Lock()
	d.index[indexURL] = urlIndexEntry{
		SHA256:       gotSHA,
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
	}
	rawIdx, _ := json.MarshalIndent(d.index, "", "  ")
	_ = WriteFileAtomic(d.indexPath, rawIdx, 0o600)
	d.mu.Unlock()

	return finalPath, gotSHA, nil
}

// Download fetches rawURL into cache/<sha256>.tar with optional LAN mirror fallback,
// HTTP Range resume, streaming SHA-256 verification, and ETag/If-Modified-Since negotiation.
func (d *Downloader) Download(ctx context.Context, rawURL, expectedSHA string) (cachePath, shaHex string, err error) {
	expectedSHA = strings.ToLower(strings.TrimSpace(expectedSHA))
	if expectedSHA != "" && !isValidSHA256(expectedSHA) {
		return "", "", fmt.Errorf("invalid expected sha256 %q", expectedSHA)
	}

	// Fast path: pinned SHA-256 already cached.
	if expectedSHA != "" {
		p := filepath.Join(d.cacheDir, expectedSHA+".tar")
		if _, statErr := os.Stat(p); statErr == nil {
			now := time.Now()
			_ = os.Chtimes(p, now, now) // prevent concurrent GC eviction
			return p, expectedSHA, nil
		}
	}

	var lastErr error
	for _, cand := range buildDownloadCandidates(rawURL) {
		p, sha, derr := d.downloadFromURL(ctx, cand, rawURL, expectedSHA)
		if derr == nil {
			return p, sha, nil
		}
		lastErr = derr
		if ctx.Err() != nil {
			break
		}
	}
	return "", "", lastErr
}

// ExtractTarSafe extracts a tar or tar.gz archive into destDir with strict Zip-Slip protection,
// rejecting path traversal, absolute paths, symlinks, and device nodes.
// Temporary unpack directories are removed immediately upon completion or failure.
func ExtractTarSafe(archivePath, destDir string) error {
	parent := filepath.Dir(destDir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	tmpDir := filepath.Join(parent, "unpack-"+uuid.NewString())
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	var r io.Reader = f
	var xzCmd *exec.Cmd
	var magic [6]byte
	n, _ := io.ReadFull(f, magic[:])
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	switch {
	case n >= 2 && magic[0] == 0x1f && magic[1] == 0x8b:
		gz, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer gz.Close()
		r = gz
	case n >= 3 && magic[0] == 0x42 && magic[1] == 0x5a && magic[2] == 0x68:
		r = bzip2.NewReader(f)
	case n >= 6 && magic[0] == 0xfd && magic[1] == 0x37 && magic[2] == 0x7a && magic[3] == 0x58 && magic[4] == 0x5a && magic[5] == 0x00:
		xzBin, err := exec.LookPath("xz")
		if err != nil {
			return fmt.Errorf("extract .tar.xz requires xz utility: %w", err)
		}
		xzCmd = exec.Command(xzBin, "-dc", archivePath)
		stdout, err := xzCmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err := xzCmd.Start(); err != nil {
			return fmt.Errorf("start xz decoder: %w", err)
		}
		r = stdout
		defer func() {
			if xzCmd != nil && xzCmd.Process != nil {
				_ = xzCmd.Process.Kill()
				_ = xzCmd.Wait()
			}
		}()
	}

	tr := tar.NewReader(r)
	cleanTmp := filepath.Clean(tmpDir)
	var totalExtracted int64
	var fileCount int
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar entry: %w", err)
		}
		fileCount++
		if fileCount > maxExtractedFiles {
			return fmt.Errorf("tar archive exceeds max entry count (%d)", maxExtractedFiles)
		}

		name := strings.ReplaceAll(hdr.Name, "\\", "/")
		if name == "" || name == "." || name == "./" {
			continue
		}
		if strings.HasPrefix(name, "/") {
			return fmt.Errorf("unsafe tar entry (absolute path): %q", hdr.Name)
		}
		for _, part := range strings.Split(name, "/") {
			if part == ".." {
				return fmt.Errorf("unsafe tar entry (path traversal): %q", hdr.Name)
			}
		}

		target := filepath.Join(cleanTmp, filepath.FromSlash(name))
		rel, err := filepath.Rel(cleanTmp, target)
		if err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("unsafe tar entry escapes dest: %q", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, (os.FileMode(hdr.Mode)&0o777)|0o700); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, (os.FileMode(hdr.Mode)&0o777)|0o600)
			if err != nil {
				return err
			}
			rem := maxExtractedBytes - totalExtracted
			if rem < 0 {
				_ = out.Close()
				return fmt.Errorf("tar archive exceeds max extracted size (%d bytes)", maxExtractedBytes)
			}
			written, err := io.Copy(out, io.LimitReader(tr, rem+1))
			if err != nil {
				_ = out.Close()
				return err
			}
			totalExtracted += written
			if totalExtracted > maxExtractedBytes {
				_ = out.Close()
				return fmt.Errorf("tar archive exceeds max extracted size (%d bytes)", maxExtractedBytes)
			}
			_ = out.Close()
		case tar.TypeSymlink, tar.TypeLink, tar.TypeBlock, tar.TypeChar, tar.TypeFifo:
			return fmt.Errorf("unsafe tar entry type %d: %q", hdr.Typeflag, hdr.Name)
		}
	}

	if xzCmd != nil {
		waitErr := xzCmd.Wait()
		xzCmd = nil
		if waitErr != nil {
			return fmt.Errorf("xz decoder failed: %w", waitErr)
		}
	}

	_ = os.RemoveAll(destDir)
	return os.Rename(tmpDir, destDir)
}
