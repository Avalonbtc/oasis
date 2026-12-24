package agent

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	stalePartMaxAge      = 2 * time.Hour
	opOutputMaxAge       = 30 * 24 * time.Hour
	defaultMaxCacheBytes = int64(2 * 1024 * 1024 * 1024) // 2 GiB
)

type cacheFileMeta struct {
	path    string
	size    int64
	modTime time.Time
	active  bool
}

// RunGC performs non-blocking cache (with default 2 GiB LRU quota), stale .part,
// stale unpack-*, and old operation directory cleanup.
func RunGC(dataDir string, activeSHAs map[string]struct{}, activeVersions map[string]map[string]struct{}, now time.Time) {
	RunGCWithQuota(dataDir, activeSHAs, activeVersions, now, defaultMaxCacheBytes)
}

// RunGCWithQuota behaves like RunGC but enforces maxCacheBytes as an LRU quota
// over unreferenced .tar cache files (never evicting actively pinned packages).
func RunGCWithQuota(dataDir string, activeSHAs map[string]struct{}, activeVersions map[string]map[string]struct{}, now time.Time, maxCacheBytes int64) {
	// 1. Clean stale .part files, >24h unreferenced tarballs, and enforce LRU quota.
	cacheDir := filepath.Join(dataDir, "cache")
	if entries, err := os.ReadDir(cacheDir); err == nil {
		var remaining []cacheFileMeta
		var totalBytes int64
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			full := filepath.Join(cacheDir, name)
			info, err := e.Info()
			if err != nil {
				continue
			}
			if strings.HasSuffix(name, ".part") {
				if now.Sub(info.ModTime()) > stalePartMaxAge {
					_ = os.Remove(full)
				}
				continue
			}
			if strings.HasSuffix(name, ".tar") {
				sha := strings.TrimSuffix(name, ".tar")
				_, keep := activeSHAs[sha]
				if !keep && now.Sub(info.ModTime()) > 24*time.Hour {
					_ = os.Remove(full)
					continue
				}
				totalBytes += info.Size()
				remaining = append(remaining, cacheFileMeta{
					path:    full,
					size:    info.Size(),
					modTime: info.ModTime(),
					active:  keep,
				})
			}
		}

		if maxCacheBytes > 0 && totalBytes > maxCacheBytes {
			sort.Slice(remaining, func(i, j int) bool {
				return remaining[i].modTime.Before(remaining[j].modTime)
			})
			for _, cf := range remaining {
				if totalBytes <= maxCacheBytes {
					break
				}
				if cf.active {
					continue
				}
				if err := os.Remove(cf.path); err == nil {
					totalBytes -= cf.size
				}
			}
		}
	}

	// 2. Clean unused instance version directories & stale unpack-* temp dirs.
	instRoot := filepath.Join(dataDir, "instances")
	if insts, err := os.ReadDir(instRoot); err == nil {
		for _, inst := range insts {
			if !inst.IsDir() {
				continue
			}
			keepSet := activeVersions[inst.Name()]
			verDir := filepath.Join(instRoot, inst.Name(), "versions")
			vers, err := os.ReadDir(verDir)
			if err != nil {
				continue
			}
			for _, v := range vers {
				if !v.IsDir() {
					continue
				}
				vname := v.Name()
				if strings.HasPrefix(vname, "unpack-") {
					if info, ierr := v.Info(); ierr == nil && now.Sub(info.ModTime()) > stalePartMaxAge {
						_ = os.RemoveAll(filepath.Join(verDir, vname))
					}
					continue
				}
				if _, keep := keepSet[vname]; keep {
					continue
				}
				_ = os.RemoveAll(filepath.Join(verDir, vname))
			}
		}
	}

	// 3. Prune >30 day operation output logs and remove now-empty operation directories.
	opsDir := filepath.Join(dataDir, "operations")
	if ops, err := os.ReadDir(opsDir); err == nil {
		for _, op := range ops {
			if !op.IsDir() {
				continue
			}
			info, err := op.Info()
			if err != nil {
				continue
			}
			opPath := filepath.Join(opsDir, op.Name())
			if now.Sub(info.ModTime()) > opOutputMaxAge {
				_ = os.Remove(filepath.Join(opPath, "output.log"))
			}
			_ = os.Remove(opPath) // succeeds only if directory is empty
		}
	}
}
