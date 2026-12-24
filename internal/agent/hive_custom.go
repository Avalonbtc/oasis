package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

// HiveManifest holds parsed key/value fields from a HiveOS custom miner h-manifest.conf.
type HiveManifest struct {
	Name           string
	Version        string
	ConfigFilename string
	LogBasename    string
	APIPort        int
	Raw            map[string]string
}

// HiveRuntime describes the prepared per-instance virtual HiveOS environment on disk.
type HiveRuntime struct {
	CustomName     string
	Manifest       HiveManifest
	PkgDir         string
	HiveRoot       string
	LauncherScript string
	StatsScript    string
	Env            []string
}

var (
	hiveSafeNameRE = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	hiveVarRefRE   = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)
)

// ParseHiveManifest parses a HiveOS h-manifest.conf file, stripping UTF-8 BOM and CRLF,
// skipping comments/blanks, honoring quotes and optional `export `, and expanding prior
// `${VAR}` / `$VAR` references.
func ParseHiveManifest(content string) HiveManifest {
	s := strings.TrimPrefix(content, "\xef\xbb\xbf")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	raw := make(map[string]string)
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		val := parseShellValue(strings.TrimSpace(v))
		val = hiveVarRefRE.ReplaceAllStringFunc(val, func(m string) string {
			sub := hiveVarRefRE.FindStringSubmatch(m)
			ref := sub[1]
			if ref == "" {
				ref = sub[2]
			}
			if prev, exists := raw[ref]; exists {
				return prev
			}
			return m
		})
		raw[key] = val
	}

	m := HiveManifest{
		Name:           raw["CUSTOM_NAME"],
		Version:        raw["CUSTOM_VERSION"],
		ConfigFilename: raw["CUSTOM_CONFIG_FILENAME"],
		LogBasename:    raw["CUSTOM_LOG_BASENAME"],
		Raw:            raw,
	}
	if p := strings.TrimSpace(raw["CUSTOM_API_PORT"]); p != "" {
		if iv, err := strconv.Atoi(p); err == nil && iv > 0 && iv <= 65535 {
			m.APIPort = iv
		}
	}
	return m
}

func parseShellValue(s string) string {
	if s == "" {
		return ""
	}
	if s[0] == '\'' {
		if end := strings.IndexByte(s[1:], '\''); end >= 0 {
			return s[1 : 1+end]
		}
		return s[1:]
	}
	if s[0] == '"' {
		var b strings.Builder
		for i := 1; i < len(s); i++ {
			if s[i] == '\\' && i+1 < len(s) {
				i++
				b.WriteByte(s[i])
				continue
			}
			if s[i] == '"' {
				return b.String()
			}
			b.WriteByte(s[i])
		}
		return b.String()
	}
	// Unquoted: strip trailing inline comment preceded by whitespace.
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return strings.TrimSpace(s[:i])
		}
	}
	return strings.TrimSpace(s)
}

// LocateHiveCustomRoot locates the directory containing h-manifest.conf (falling back to h-run.sh)
// directly inside extractDir or up to 2 directory levels below it.
func LocateHiveCustomRoot(extractDir string) (string, error) {
	hasFile := func(dir, name string) bool {
		info, err := os.Stat(filepath.Join(dir, name))
		return err == nil && !info.IsDir()
	}
	if hasFile(extractDir, "h-manifest.conf") || hasFile(extractDir, "h-run.sh") {
		return extractDir, nil
	}

	var manifestMatches []string
	var runMatches []string
	var scan func(dir string, depth int)
	scan = func(dir string, depth int) {
		if depth > 2 {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			sub := filepath.Join(dir, e.Name())
			if hasFile(sub, "h-manifest.conf") {
				manifestMatches = append(manifestMatches, sub)
			} else if hasFile(sub, "h-run.sh") {
				runMatches = append(runMatches, sub)
			}
			scan(sub, depth+1)
		}
	}
	scan(extractDir, 1)

	pickShallowest := func(paths []string) string {
		sort.Slice(paths, func(i, j int) bool {
			di := strings.Count(paths[i], string(filepath.Separator))
			dj := strings.Count(paths[j], string(filepath.Separator))
			if di != dj {
				return di < dj
			}
			return paths[i] < paths[j]
		})
		return paths[0]
	}

	if len(manifestMatches) > 0 {
		return pickShallowest(manifestMatches), nil
	}
	if len(runMatches) > 0 {
		return pickShallowest(runMatches), nil
	}
	return "", fmt.Errorf("no h-manifest.conf or h-run.sh found in %s", extractDir)
}

// NormalizeHiveScripts converts CRLF line endings to LF on standard HiveOS custom package files
// and ensures executable permissions on shell scripts.
func NormalizeHiveScripts(pkgDir string) error {
	files := []struct {
		name string
		exec bool
	}{
		{"h-manifest.conf", false},
		{"h-config.sh", true},
		{"h-run.sh", true},
		{"h-stats.sh", true},
	}
	for _, f := range files {
		p := filepath.Join(pkgDir, f.name)
		raw, err := os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		norm := strings.TrimPrefix(string(raw), "\xef\xbb\xbf")
		norm = strings.ReplaceAll(norm, "\r\n", "\n")
		norm = strings.ReplaceAll(norm, "\r", "\n")
		mode := os.FileMode(0o644)
		if f.exec {
			mode = 0o755
		}
		if err := os.WriteFile(p, []byte(norm), mode); err != nil {
			return err
		}
	}
	return nil
}

func sanitizeHiveCustomName(candidates ...string) string {
	for _, c := range candidates {
		s := strings.TrimSpace(c)
		if s == "" {
			continue
		}
		s = hiveSafeNameRE.ReplaceAllString(s, "_")
		s = strings.Trim(s, "._-")
		if s != "" {
			return s
		}
	}
	return "custom"
}

func bashSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func envSliceToMap(env []string) map[string]string {
	m := make(map[string]string, len(env))
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok {
			m[k] = v
		}
	}
	return m
}

// PrepareHiveCustomEnv creates an isolated per-instance virtual HiveOS filesystem tree
// (hive/bin, hive/miners/custom/<name>, hive-config/wallet.conf, log/miner/<name>, run-hive/gpu-stats.json)
// along with bash launcher and stats wrapper scripts that use unshare mount namespaces when root
// and cleanly fall back to path rewriting when unprivileged.
// When runHiveDirs is provided (typically on tmpfs under /run/oasis), gpu-stats.json avoids persistent disk I/O.
func PrepareHiveCustomEnv(instanceDir, pkgDir string, task ApplyTaskSpec, runHiveDirs ...string) (HiveRuntime, error) {
	absInstance, err := filepath.Abs(instanceDir)
	if err != nil {
		return HiveRuntime{}, err
	}
	absPkg, err := filepath.Abs(pkgDir)
	if err != nil {
		return HiveRuntime{}, err
	}

	var manifest HiveManifest
	if raw, err := os.ReadFile(filepath.Join(absPkg, "h-manifest.conf")); err == nil {
		manifest = ParseHiveManifest(string(raw))
	} else {
		manifest.Raw = make(map[string]string)
	}

	customName := sanitizeHiveCustomName(manifest.Name, task.Miner.Name, task.Instance)
	hiveRoot := filepath.Join(absInstance, "hive-root")
	hiveDir := filepath.Join(hiveRoot, "hive")
	hiveBin := filepath.Join(hiveDir, "bin")
	customParent := filepath.Join(hiveDir, "miners", "custom")
	hiveCfgDir := filepath.Join(hiveRoot, "hive-config")
	logDir := filepath.Join(hiveRoot, "log", "miner")
	runHiveDir := filepath.Join(hiveRoot, "run-hive")
	if len(runHiveDirs) > 0 && strings.TrimSpace(runHiveDirs[0]) != "" {
		runHiveDir = runHiveDirs[0]
	}

	for _, d := range []string{hiveBin, customParent, hiveCfgDir, filepath.Join(logDir, customName), runHiveDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return HiveRuntime{}, err
		}
	}

	// Symlink package into /hive/miners/custom/<name>.
	linkPath := filepath.Join(customParent, customName)
	_ = os.RemoveAll(linkPath)
	if err := os.Symlink(absPkg, linkPath); err != nil {
		return HiveRuntime{}, err
	}

	// Write standard HiveOS color definitions & message helper stubs.
	const colorsStub = `RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
YELLOW=$'\033[0;33m'
BLUE=$'\033[0;34m'
PURPLE=$'\033[0;35m'
CYAN=$'\033[0;36m'
WHITE=$'\033[1;37m'
GRAY=$'\033[0;37m'
BRED=$'\033[1;31m'
BGREEN=$'\033[1;32m'
BYELLOW=$'\033[1;33m'
BCYAN=$'\033[1;36m'
NOCOLOR=$'\033[0m'
`
	if err := os.WriteFile(filepath.Join(hiveBin, "colors"), []byte(colorsStub), 0o644); err != nil {
		return HiveRuntime{}, err
	}
	const msgStub = `#!/usr/bin/env bash
printf '[hive-message] %s\n' "$*" >&2
`
	if err := os.WriteFile(filepath.Join(hiveBin, "message"), []byte(msgStub), 0o755); err != nil {
		return HiveRuntime{}, err
	}

	// Initialize empty gpu-stats.json if absent.
	gpuStatsPath := filepath.Join(runHiveDir, "gpu-stats.json")
	if _, err := os.Stat(gpuStatsPath); os.IsNotExist(err) {
		_ = WriteHiveGPUStatsFile(gpuStatsPath, nil)
	}

	// Merge task env defaults with manifest metadata for wallet.conf.
	em := envSliceToMap(task.Env)
	firstPool := ""
	if len(task.PoolURLs) > 0 {
		firstPool = task.PoolURLs[0]
	}
	setDefault := func(k, v string) {
		if _, exists := em[k]; !exists || em[k] == "" {
			em[k] = v
		}
	}
	setDefault("OASIS_INSTANCE", task.Instance)
	setDefault("CUSTOM_MINER", customName)
	setDefault("CUSTOM_NAME", customName)
	setDefault("CUSTOM_URL", firstPool)
	setDefault("CUSTOM_POOL_URLS", strings.Join(task.PoolURLs, "\n"))
	setDefault("CUSTOM_ALGO", task.Config.Algorithm)
	setDefault("CUSTOM_PASS", "x")
	setDefault("CUSTOM_TLS", "0")
	if manifest.ConfigFilename != "" {
		setDefault("CUSTOM_CONFIG_FILENAME", manifest.ConfigFilename)
	} else {
		setDefault("CUSTOM_CONFIG_FILENAME", "/hive/miners/custom/"+customName+"/miner.conf")
	}
	if manifest.LogBasename != "" {
		setDefault("CUSTOM_LOG_BASENAME", manifest.LogBasename)
	} else {
		setDefault("CUSTOM_LOG_BASENAME", "/var/log/miner/"+customName+"/"+customName)
	}
	if task.TemplateVars != nil {
		for _, k := range []string{"WORKER_NAME", "WAL", "COIN", "URL", "URL_HOST", "URL_PORT"} {
			if v := task.TemplateVars[k]; v != "" {
				setDefault(k, v)
			}
		}
	}

	// Build /hive-config/wallet.conf safely with bash single quoting.
	walletKeys := []string{
		"CUSTOM_MINER",
		"CUSTOM_NAME",
		"CUSTOM_URL",
		"CUSTOM_POOL_URLS",
		"CUSTOM_ALGO",
		"CUSTOM_TEMPLATE",
		"CUSTOM_PASS",
		"CUSTOM_USER_CONFIG",
		"CUSTOM_TLS",
		"CUSTOM_CONFIG_FILENAME",
		"CUSTOM_LOG_BASENAME",
		"WORKER_NAME",
		"WAL",
		"COIN",
	}
	var wb strings.Builder
	wb.WriteString("# Generated by Oasis Agent for HiveOS custom miner compatibility\n")
	for _, k := range walletKeys {
		wb.WriteString(k)
		wb.WriteByte('=')
		wb.WriteString(bashSingleQuote(em[k]))
		wb.WriteByte('\n')
	}
	if p := em["CUSTOM_API_PORT"]; p != "" {
		wb.WriteString("CUSTOM_API_PORT=")
		wb.WriteString(bashSingleQuote(p))
		wb.WriteByte('\n')
	}
	if err := WriteFileAtomic(filepath.Join(hiveCfgDir, "wallet.conf"), []byte(wb.String()), 0o600); err != nil {
		return HiveRuntime{}, err
	}

	// Write launcher script (NO `set -e` so third-party scripts don't abort unexpectedly).
	launcherPath := filepath.Join(absInstance, "oasis-hive-launcher.sh")
	const launcherScript = `#!/usr/bin/env bash
oasis_rewrite_paths() {
  local name="$1"
  local cfg="$2"
  local logb="$3"
  cfg="${cfg/#\/hive\/miners\/custom\/${name}\//${OASIS_PKG_DIR}/}"
  cfg="${cfg/#\/hive\//${OASIS_HIVE_DIR}/}"
  cfg="${cfg/#\/var\/log\/miner\//${OASIS_LOG_DIR}/}"
  logb="${logb/#\/hive\/miners\/custom\/${name}\//${OASIS_PKG_DIR}/}"
  logb="${logb/#\/hive\//${OASIS_HIVE_DIR}/}"
  logb="${logb/#\/var\/log\/miner\//${OASIS_LOG_DIR}/}"
  export CUSTOM_CONFIG_FILENAME="$cfg"
  export CUSTOM_LOG_BASENAME="$logb"
}

if [ "$(id -u)" -eq 0 ] && command -v unshare >/dev/null 2>&1; then
  if unshare -m --propagation private -- /bin/bash -c '
    mkdir -p /hive /hive-config /var/log/miner /run/hive 2>/dev/null || exit 99
    mount --bind "$OASIS_HIVE_DIR" /hive 2>/dev/null || exit 99
    mount --bind "$OASIS_HIVE_CONFIG_DIR" /hive-config 2>/dev/null || exit 99
    mount --bind "$OASIS_LOG_DIR" /var/log/miner 2>/dev/null || exit 99
    mount --bind "$OASIS_RUN_HIVE_DIR" /run/hive 2>/dev/null || exit 99
    export PATH="/hive/bin:$PATH"
    export GPU_STATS_JSON="/run/hive/gpu-stats.json"
    cd "/hive/miners/custom/$OASIS_CUSTOM_NAME" || exit 1
    [ -f /hive-config/wallet.conf ] && . /hive-config/wallet.conf
    [ -f ./h-manifest.conf ] && . ./h-manifest.conf
    [ -n "${CUSTOM_CONFIG_FILENAME:-}" ] && mkdir -p "$(dirname "$CUSTOM_CONFIG_FILENAME")" 2>/dev/null
    [ -n "${CUSTOM_LOG_BASENAME:-}" ] && mkdir -p "$(dirname "$CUSTOM_LOG_BASENAME")" 2>/dev/null
    if [ -f ./h-config.sh ]; then
      bash ./h-config.sh
      rc=$?
      [ $rc -ne 0 ] && exit $rc
    fi
    exec bash ./h-run.sh
  '; then
    exit 0
  else
    rc=$?
    [ $rc -ne 99 ] && exit $rc
  fi
fi

export PATH="$OASIS_HIVE_DIR/bin:$PATH"
export GPU_STATS_JSON="$OASIS_RUN_HIVE_DIR/gpu-stats.json"
cd "$OASIS_PKG_DIR" || exit 1
[ -f "$OASIS_HIVE_CONFIG_DIR/wallet.conf" ] && . "$OASIS_HIVE_CONFIG_DIR/wallet.conf"
[ -f ./h-manifest.conf ] && . ./h-manifest.conf
oasis_rewrite_paths "$OASIS_CUSTOM_NAME" "${CUSTOM_CONFIG_FILENAME:-}" "${CUSTOM_LOG_BASENAME:-}"
[ -n "${CUSTOM_CONFIG_FILENAME:-}" ] && mkdir -p "$(dirname "$CUSTOM_CONFIG_FILENAME")" 2>/dev/null
[ -n "${CUSTOM_LOG_BASENAME:-}" ] && mkdir -p "$(dirname "$CUSTOM_LOG_BASENAME")" 2>/dev/null
if [ -f ./h-config.sh ]; then
  bash ./h-config.sh
  rc=$?
  [ $rc -ne 0 ] && exit $rc
fi
exec bash ./h-run.sh
`
	if err := os.WriteFile(launcherPath, []byte(launcherScript), 0o755); err != nil {
		return HiveRuntime{}, err
	}

	// Write stats wrapper script (captures both $khs and $stats even if h-stats.sh calls `exit 0`).
	statsPath := filepath.Join(absInstance, "oasis-hive-stats.sh")
	const statsWrapper = `#!/usr/bin/env bash
oasis_emit_stats() {
  printf '__OASIS_KHS__=%s\n__OASIS_STATS_BEGIN__\n%s\n__OASIS_STATS_END__\n' "${khs:-}" "${stats:-}" >&3
}

oasis_rewrite_paths() {
  local name="$1"
  local cfg="$2"
  local logb="$3"
  cfg="${cfg/#\/hive\/miners\/custom\/${name}\//${OASIS_PKG_DIR}/}"
  cfg="${cfg/#\/hive\//${OASIS_HIVE_DIR}/}"
  cfg="${cfg/#\/var\/log\/miner\//${OASIS_LOG_DIR}/}"
  logb="${logb/#\/hive\/miners\/custom\/${name}\//${OASIS_PKG_DIR}/}"
  logb="${logb/#\/hive\//${OASIS_HIVE_DIR}/}"
  logb="${logb/#\/var\/log\/miner\//${OASIS_LOG_DIR}/}"
  export CUSTOM_CONFIG_FILENAME="$cfg"
  export CUSTOM_LOG_BASENAME="$logb"
}

if [ "$(id -u)" -eq 0 ] && command -v unshare >/dev/null 2>&1; then
  unshare -m --propagation private -- /bin/bash -c '
    mkdir -p /hive /hive-config /var/log/miner /run/hive 2>/dev/null || exit 99
    mount --bind "$OASIS_HIVE_DIR" /hive 2>/dev/null || exit 99
    mount --bind "$OASIS_HIVE_CONFIG_DIR" /hive-config 2>/dev/null || exit 99
    mount --bind "$OASIS_LOG_DIR" /var/log/miner 2>/dev/null || exit 99
    mount --bind "$OASIS_RUN_HIVE_DIR" /run/hive 2>/dev/null || exit 99
    export PATH="/hive/bin:$PATH"
    export GPU_STATS_JSON="/run/hive/gpu-stats.json"
    cd "/hive/miners/custom/$OASIS_CUSTOM_NAME" || exit 1
    [ -f /hive-config/wallet.conf ] && . /hive-config/wallet.conf
    [ -f ./h-manifest.conf ] && . ./h-manifest.conf
    (
      exec 3>&1
      khs=""
      stats=""
      trap '\''printf "__OASIS_KHS__=%s\n__OASIS_STATS_BEGIN__\n%s\n__OASIS_STATS_END__\n" "${khs:-}" "${stats:-}" >&3'\'' EXIT
      [ -f ./h-stats.sh ] && . ./h-stats.sh >/dev/null
    )
  '
  rc=$?
  [ $rc -ne 99 ] && exit 0
fi

export PATH="$OASIS_HIVE_DIR/bin:$PATH"
export GPU_STATS_JSON="$OASIS_RUN_HIVE_DIR/gpu-stats.json"
cd "$OASIS_PKG_DIR" || exit 1
[ -f "$OASIS_HIVE_CONFIG_DIR/wallet.conf" ] && . "$OASIS_HIVE_CONFIG_DIR/wallet.conf"
[ -f ./h-manifest.conf ] && . ./h-manifest.conf
oasis_rewrite_paths "$OASIS_CUSTOM_NAME" "${CUSTOM_CONFIG_FILENAME:-}" "${CUSTOM_LOG_BASENAME:-}"
(
  exec 3>&1
  khs=""
  stats=""
  trap oasis_emit_stats EXIT
  [ -f ./h-stats.sh ] && . ./h-stats.sh >/dev/null
)
exit 0
`
	if err := os.WriteFile(statsPath, []byte(statsWrapper), 0o755); err != nil {
		return HiveRuntime{}, err
	}

	// Build final environment slice.
	em["OASIS_CUSTOM_NAME"] = customName
	em["OASIS_PKG_DIR"] = absPkg
	em["OASIS_HIVE_DIR"] = hiveDir
	em["OASIS_HIVE_CONFIG_DIR"] = hiveCfgDir
	em["OASIS_LOG_DIR"] = logDir
	em["OASIS_RUN_HIVE_DIR"] = runHiveDir
	em["GPU_STATS_JSON"] = gpuStatsPath

	keys := make([]string, 0, len(em))
	for k := range em {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	finalEnv := make([]string, 0, len(keys))
	for _, k := range keys {
		finalEnv = append(finalEnv, k+"="+em[k])
	}

	return HiveRuntime{
		CustomName:     customName,
		Manifest:       manifest,
		PkgDir:         absPkg,
		HiveRoot:       hiveRoot,
		LauncherScript: launcherPath,
		StatsScript:    statsPath,
		Env:            finalEnv,
	}, nil
}

// WriteHiveGPUStatsFile writes the HiveOS-compatible /run/hive/gpu-stats.json file atomically.
func WriteHiveGPUStatsFile(path string, gpus []protocol.GPUMetrics) error {
	payload := struct {
		Temp   []int    `json:"temp"`
		Fan    []int    `json:"fan"`
		Power  []int    `json:"power"`
		BusIDs []string `json:"busids"`
		Brand  []string `json:"brand"`
	}{
		Temp:   make([]int, 0, len(gpus)),
		Fan:    make([]int, 0, len(gpus)),
		Power:  make([]int, 0, len(gpus)),
		BusIDs: make([]string, 0, len(gpus)),
		Brand:  make([]string, 0, len(gpus)),
	}
	for _, g := range gpus {
		t := 0
		if g.TempC != nil {
			t = int(*g.TempC)
		}
		f := 0
		if g.FanPct != nil {
			f = int(*g.FanPct)
		}
		p := 0
		if g.PowerW != nil {
			p = int(*g.PowerW)
		}
		busID := g.BusID
		if busID == "" && g.Bus != nil {
			busID = fmt.Sprintf("%02x:00.0", *g.Bus)
		}
		brand := g.Vendor
		if brand == "" {
			brand = "unknown"
		}
		payload.Temp = append(payload.Temp, t)
		payload.Fan = append(payload.Fan, f)
		payload.Power = append(payload.Power, p)
		payload.BusIDs = append(payload.BusIDs, busID)
		payload.Brand = append(payload.Brand, brand)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	// Non-fsync temp+rename: gpu-stats.json is ephemeral telemetry refreshed every 5s.
	return writeFileTempRename(path, data, 0o644)
}

func writeFileTempRename(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
