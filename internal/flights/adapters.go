package flights

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

const (
	AdapterXMRig        = "xmrig"
	AdapterSRBMiner     = "srbminer"
	AdapterCPUMinerOpt  = "cpuminer-opt"
	AdapterLolMiner     = "lolminer"
	AdapterRigel        = "rigel"
	AdapterGMiner       = "gminer"
	AdapterTeamRedMiner = "teamredminer"
	AdapterBZMiner      = "bzminer"
	AdapterHiveCustom   = "hive-custom"
)

// MinerRelease describes an official pre-built Linux miner release download.
type MinerRelease struct {
	Version    string `json:"version"`
	URL        string `json:"url"`
	Executable string `json:"executable"`
	SHA256     string `json:"sha256,omitempty"`
}

// AdapterInfo describes a built-in miner adapter returned by GET /api/v1/adapters.
type AdapterInfo struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	SchemaVersion  int            `json:"schema_version"`
	SupportsMulti  bool           `json:"supports_multi_pool"`
	Capabilities   []string       `json:"capabilities"`
	StatsTransport string         `json:"stats_transport"`
	MountNamespace bool           `json:"mount_namespace"`
	Parameters     map[string]any `json:"parameters,omitempty"`
	Releases       []MinerRelease `json:"releases,omitempty"`
}

func defaultAdapterParameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"algorithm":       map[string]any{"type": "string", "title": "算法"},
			"threads":         map[string]any{"type": "integer", "minimum": 1, "title": "线程数"},
			"cpus":            map[string]any{"type": "string", "title": "CPU 绑核"},
			"api_port":        map[string]any{"type": "integer", "minimum": 1024, "maximum": 65535, "title": "本地 API 端口"},
			"wallet_template": map[string]any{"type": "string", "default": "%WAL%.%WORKER_NAME%", "title": "钱包与 Worker 模板"},
			"password":        map[string]any{"type": "string", "default": "x", "title": "矿池密码"},
			"extra_args":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "title": "额外命令参数"},
			"custom_user_config": map[string]any{"type": "string", "title": "HiveOS 自定义配置参数"},
			"user_config":        map[string]any{"type": "object", "title": "自定义配置"},
		},
	}
}

func officialReleases(adapter string) []MinerRelease {
	switch adapter {
	case AdapterXMRig:
		versions := []string{"6.26.0", "6.25.0", "6.24.0"}
		out := make([]MinerRelease, 0, len(versions))
		for _, v := range versions {
			out = append(out, MinerRelease{
				Version:    v,
				URL:        fmt.Sprintf("https://github.com/xmrig/xmrig/releases/download/v%s/xmrig-%s-linux-static-x64.tar.gz", v, v),
				Executable: "xmrig",
			})
		}
		return out
	case AdapterSRBMiner:
		versions := []string{"3.4.6", "3.4.5", "3.4.4"}
		out := make([]MinerRelease, 0, len(versions))
		for _, v := range versions {
			dashed := strings.ReplaceAll(v, ".", "-")
			out = append(out, MinerRelease{
				Version:    v,
				URL:        fmt.Sprintf("https://github.com/doktor83/SRBMiner-Multi/releases/download/%s/SRBMiner-Multi-%s-Linux.tar.gz", v, dashed),
				Executable: "SRBMiner-MULTI",
			})
		}
		return out
	case AdapterLolMiner:
		versions := []string{"1.94", "1.93", "1.92"}
		out := make([]MinerRelease, 0, len(versions))
		for _, v := range versions {
			out = append(out, MinerRelease{
				Version:    v,
				URL:        fmt.Sprintf("https://github.com/Lolliedieb/lolMiner-releases/releases/download/%s/lolMiner_v%s_Lin64.tar.gz", v, v),
				Executable: "lolMiner",
			})
		}
		return out
	case AdapterRigel:
		versions := []string{"1.21.2", "1.20.1", "1.19.1"}
		out := make([]MinerRelease, 0, len(versions))
		for _, v := range versions {
			out = append(out, MinerRelease{
				Version:    v,
				URL:        fmt.Sprintf("https://github.com/rigelminer/rigel/releases/download/%s/rigel-%s-linux.tar.gz", v, v),
				Executable: "rigel",
			})
		}
		return out
	case AdapterGMiner:
		versions := []string{"3.44", "3.43"}
		out := make([]MinerRelease, 0, len(versions))
		for _, v := range versions {
			us := strings.ReplaceAll(v, ".", "_")
			out = append(out, MinerRelease{
				Version:    v,
				URL:        fmt.Sprintf("https://github.com/develsoftware/GMinerRelease/releases/download/%s/gminer_%s_linux64.tar.xz", v, us),
				Executable: "miner",
			})
		}
		return out
	case AdapterTeamRedMiner:
		versions := []string{"0.10.21", "0.10.20"}
		out := make([]MinerRelease, 0, len(versions))
		for _, v := range versions {
			out = append(out, MinerRelease{
				Version:    v,
				URL:        fmt.Sprintf("https://github.com/todxx/teamredminer/releases/download/v%s/teamredminer-v%s-linux.tgz", v, v),
				Executable: "teamredminer",
			})
		}
		return out
	case AdapterBZMiner:
		versions := []string{"23.0.2", "22.0.0"}
		out := make([]MinerRelease, 0, len(versions))
		for _, v := range versions {
			out = append(out, MinerRelease{
				Version:    v,
				URL:        fmt.Sprintf("https://github.com/bzminer/bzminer/releases/download/v%s/bzminer_v%s_linux.tar.gz", v, v),
				Executable: "bzminer",
			})
		}
		return out
	default:
		return nil
	}
}

// ListAdapters returns all supported miner adapters with official release catalogs.
func ListAdapters() []AdapterInfo {
	params := defaultAdapterParameters()
	return []AdapterInfo{
		{
			ID:             AdapterXMRig,
			Name:           "XMRig",
			SchemaVersion:  1,
			SupportsMulti:  true,
			Capabilities:   []string{"cpu", "failover", "multi_instance"},
			StatsTransport: "HTTP /2/summary",
			Parameters:     params,
			Releases:       officialReleases(AdapterXMRig),
		},
		{
			ID:             AdapterSRBMiner,
			Name:           "SRBMiner-Multi",
			SchemaVersion:  1,
			SupportsMulti:  true,
			Capabilities:   []string{"cpu", "gpu", "failover", "multi_instance"},
			StatsTransport: "HTTP /",
			Parameters:     params,
			Releases:       officialReleases(AdapterSRBMiner),
		},
		{
			ID:             AdapterLolMiner,
			Name:           "lolMiner",
			SchemaVersion:  1,
			SupportsMulti:  true,
			Capabilities:   []string{"gpu", "nvidia", "amd", "failover"},
			StatsTransport: "HTTP /summary",
			Parameters:     params,
			Releases:       officialReleases(AdapterLolMiner),
		},
		{
			ID:             AdapterRigel,
			Name:           "Rigel",
			SchemaVersion:  1,
			SupportsMulti:  true,
			Capabilities:   []string{"gpu", "nvidia", "failover"},
			StatsTransport: "HTTP /",
			Parameters:     params,
			Releases:       officialReleases(AdapterRigel),
		},
		{
			ID:             AdapterGMiner,
			Name:           "GMiner",
			SchemaVersion:  1,
			SupportsMulti:  true,
			Capabilities:   []string{"gpu", "nvidia", "amd", "failover"},
			StatsTransport: "HTTP /stat",
			Parameters:     params,
			Releases:       officialReleases(AdapterGMiner),
		},
		{
			ID:             AdapterTeamRedMiner,
			Name:           "TeamRedMiner",
			SchemaVersion:  1,
			SupportsMulti:  true,
			Capabilities:   []string{"gpu", "amd", "failover"},
			StatsTransport: "TCP summary",
			Parameters:     params,
			Releases:       officialReleases(AdapterTeamRedMiner),
		},
		{
			ID:             AdapterBZMiner,
			Name:           "BZMiner",
			SchemaVersion:  1,
			SupportsMulti:  true,
			Capabilities:   []string{"gpu", "nvidia", "amd", "failover"},
			StatsTransport: "HTTP /status",
			Parameters:     params,
			Releases:       officialReleases(AdapterBZMiner),
		},
		{
			ID:             AdapterCPUMinerOpt,
			Name:           "cpuminer-opt",
			SchemaVersion:  1,
			SupportsMulti:  true,
			Capabilities:   []string{"cpu", "failover", "multi_instance"},
			StatsTransport: "TCP summary",
			Parameters:     params,
		},
		{
			ID:             AdapterHiveCustom,
			Name:           "HiveOS Custom",
			SchemaVersion:  1,
			SupportsMulti:  true,
			Capabilities:   []string{"cpu", "gpu", "failover"},
			StatsTransport: "h-stats.sh",
			MountNamespace: true,
			Parameters:     params,
		},
	}
}

// MinerSpec is the strongly typed JSON stored in flight_tasks.miner.
type MinerSpec struct {
	Adapter      string   `json:"adapter"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	URL          string   `json:"url"`
	SHA256       string   `json:"sha256,omitempty"`
	Executable   string   `json:"executable,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// TaskConfig is the strongly typed JSON stored in flight_tasks.config.
type TaskConfig struct {
	Algorithm           string            `json:"algorithm,omitempty"`
	WalletTemplate      string            `json:"wallet_template,omitempty"`
	Password            string            `json:"password,omitempty"`
	Threads             *int              `json:"threads,omitempty"`
	CPUs                string            `json:"cpus,omitempty"`
	APIPort             int               `json:"api_port,omitempty"`
	ExtraArgs           []string          `json:"extra_args,omitempty"`
	CustomUserConfig    string            `json:"custom_user_config,omitempty"`
	UserConfig          map[string]any    `json:"user_config,omitempty"`
	WarmupSeconds       int               `json:"warmup_seconds,omitempty"`
	VerificationSeconds int               `json:"verification_seconds,omitempty"`
}

// CompiledTask is the launch specification compiled for a single miner instance.
type CompiledTask struct {
	Instance       string            `json:"instance"`
	Adapter        string            `json:"adapter"`
	Executable     string            `json:"executable"`
	Args           []string          `json:"args"`
	Env            []string          `json:"env,omitempty"`
	APIPort        int               `json:"api_port,omitempty"`
	PoolURLs       []string          `json:"pool_urls"`
	MountNamespace bool              `json:"mount_namespace,omitempty"`
	StatsScript    string            `json:"stats_script,omitempty"`
	Miner          MinerSpec         `json:"miner"`
	Config         TaskConfig        `json:"config"`
	TemplateVars   map[string]string `json:"template_vars"`
}

// CompileAdapterArgs builds CLI args/env supporting multi-pool failover for each adapter.
func CompileAdapterArgs(instance string, miner MinerSpec, pools []string, cfg TaskConfig, vars map[string]string) (CompiledTask, error) {
	pw := cfg.Password
	if pw == "" {
		pw = "x"
	}
	walletTmpl := cfg.WalletTemplate
	if walletTmpl == "" {
		walletTmpl = "%WAL%.%WORKER_NAME%"
	}
	user := ExpandTemplate(walletTmpl, vars)
	pwExpanded := ExpandTemplate(pw, vars)

	execBin := strings.TrimSpace(miner.Executable)
	ct := CompiledTask{
		Instance:     instance,
		Adapter:      miner.Adapter,
		PoolURLs:     pools,
		APIPort:      cfg.APIPort,
		Miner:        miner,
		Config:       cfg,
		TemplateVars: vars,
	}

	switch miner.Adapter {
	case AdapterXMRig:
		if execBin == "" {
			execBin = "xmrig"
		}
		var args []string
		for _, p := range pools {
			args = append(args, "--url", p, "--user", user, "--pass", pwExpanded)
		}
		if cfg.Algorithm != "" {
			args = append(args, "--algo", cfg.Algorithm)
		}
		if cfg.Threads != nil && *cfg.Threads > 0 {
			args = append(args, "--threads", strconv.Itoa(*cfg.Threads))
		}
		if cfg.APIPort > 0 {
			args = append(args, "--http-enabled", "--http-host=127.0.0.1", "--http-port="+strconv.Itoa(cfg.APIPort))
		}
		args = append(args, expandArgs(cfg.ExtraArgs, vars)...)
		ct.Executable = execBin
		ct.Args = args

	case AdapterSRBMiner:
		if execBin == "" {
			execBin = "SRBMiner-MULTI"
		}
		enableGPU := false
		if cfg.UserConfig != nil {
			if v, ok := cfg.UserConfig["enable_gpu"].(bool); ok && v {
				enableGPU = true
			}
		}
		args := make([]string, 0, 12)
		if !enableGPU {
			args = append(args, "--disable-gpu")
		}
		args = append(args, "--pool", strings.Join(pools, "!"), "--wallet", user, "--password", pwExpanded)
		if cfg.Algorithm != "" {
			args = append(args, "--algorithm", cfg.Algorithm)
		}
		if cfg.Threads != nil && *cfg.Threads > 0 {
			args = append(args, "--cpu-threads", strconv.Itoa(*cfg.Threads))
		}
		if cfg.APIPort > 0 {
			args = append(args, "--api-enable", "--api-port", strconv.Itoa(cfg.APIPort))
		}
		args = append(args, expandArgs(cfg.ExtraArgs, vars)...)
		ct.Executable = execBin
		ct.Args = args

	case AdapterLolMiner:
		if execBin == "" {
			execBin = "lolMiner"
		}
		var args []string
		if cfg.Algorithm != "" {
			args = append(args, "--algo", cfg.Algorithm)
		}
		for _, p := range pools {
			args = append(args, "--pool", p, "--user", user, "--pass", pwExpanded)
		}
		if cfg.APIPort > 0 {
			args = append(args, "--apiport", strconv.Itoa(cfg.APIPort))
		}
		args = append(args, expandArgs(cfg.ExtraArgs, vars)...)
		ct.Executable = execBin
		ct.Args = args

	case AdapterRigel:
		if execBin == "" {
			execBin = "rigel"
		}
		var args []string
		if cfg.Algorithm != "" {
			args = append(args, "-a", cfg.Algorithm)
		}
		for _, p := range pools {
			args = append(args, "-o", p)
		}
		args = append(args, "-u", user, "-p", pwExpanded)
		if cfg.APIPort > 0 {
			args = append(args, "--api-bind", "127.0.0.1:"+strconv.Itoa(cfg.APIPort))
		}
		args = append(args, expandArgs(cfg.ExtraArgs, vars)...)
		ct.Executable = execBin
		ct.Args = args

	case AdapterGMiner:
		if execBin == "" {
			execBin = "miner"
		}
		var args []string
		if cfg.Algorithm != "" {
			args = append(args, "--algo", cfg.Algorithm)
		}
		for _, p := range pools {
			args = append(args, "--server", p, "--user", user, "--pass", pwExpanded)
		}
		if cfg.APIPort > 0 {
			args = append(args, "--api", strconv.Itoa(cfg.APIPort))
		}
		args = append(args, expandArgs(cfg.ExtraArgs, vars)...)
		ct.Executable = execBin
		ct.Args = args

	case AdapterTeamRedMiner:
		if execBin == "" {
			execBin = "teamredminer"
		}
		var args []string
		if cfg.Algorithm != "" {
			args = append(args, "-a", cfg.Algorithm)
		}
		for _, p := range pools {
			args = append(args, "-o", p, "-u", user, "-p", pwExpanded)
		}
		if cfg.APIPort > 0 {
			args = append(args, "--api_listen=127.0.0.1:"+strconv.Itoa(cfg.APIPort))
		}
		args = append(args, expandArgs(cfg.ExtraArgs, vars)...)
		ct.Executable = execBin
		ct.Args = args

	case AdapterBZMiner:
		if execBin == "" {
			execBin = "bzminer"
		}
		var args []string
		if cfg.Algorithm != "" {
			args = append(args, "-a", cfg.Algorithm)
		}
		for _, p := range pools {
			args = append(args, "-p", p)
		}
		args = append(args, "-w", user)
		if cfg.APIPort > 0 {
			args = append(args, "--http_address", "127.0.0.1", "--http_port", strconv.Itoa(cfg.APIPort))
		}
		args = append(args, expandArgs(cfg.ExtraArgs, vars)...)
		ct.Executable = execBin
		ct.Args = args

	case AdapterCPUMinerOpt:
		if execBin == "" {
			execBin = "cpuminer"
		}
		args := []string{"-o", pools[0], "-u", user, "-p", pwExpanded}
		// Preserve all failover pools in order.
		for _, fb := range pools[1:] {
			args = append(args, "--failover", fb)
		}
		if cfg.Algorithm != "" {
			args = append(args, "-a", cfg.Algorithm)
		}
		if cfg.Threads != nil && *cfg.Threads > 0 {
			args = append(args, "-t", strconv.Itoa(*cfg.Threads))
		}
		if cfg.APIPort > 0 {
			args = append(args, "--api-bind=127.0.0.1:"+strconv.Itoa(cfg.APIPort))
		}
		args = append(args, expandArgs(cfg.ExtraArgs, vars)...)
		ct.Executable = execBin
		ct.Args = args

	case AdapterHiveCustom:
		if execBin == "" {
			execBin = "/bin/bash"
		}
		customName := strings.TrimSpace(miner.Name)
		if customName == "" {
			customName = instance
		}
		tlsFlag := "0"
		if len(pools) > 0 && isPoolTLS(pools[0]) {
			tlsFlag = "1"
		}
		customURL := ""
		if len(pools) > 0 {
			customURL = pools[0]
		}
		userCfg := resolveCustomUserConfig(cfg, vars)
		// Runs inside an isolated Linux mount namespace (CLONE_NEWNS) binding instance-private
		// /hive, /hive-config, /var/log/miner, and /run/hive. Never force `set -e` so third-party
		// scripts don't abort startup or telemetry.
		ct.MountNamespace = true
		ct.Executable = "unshare"
		ct.Args = []string{"-m", "--propagation", "private", "--", "/bin/bash", "-c", "mount --bind \"$OASIS_HIVE_DIR\" /hive && mount --bind \"$OASIS_LOG_DIR\" /var/log/miner && exec ./h-run.sh"}
		ct.Env = []string{
			"OASIS_INSTANCE=" + instance,
			"CUSTOM_MINER=" + customName,
			"CUSTOM_NAME=" + customName,
			"CUSTOM_URL=" + customURL,
			"CUSTOM_POOL_URLS=" + strings.Join(pools, "\n"),
			"CUSTOM_ALGO=" + cfg.Algorithm,
			"CUSTOM_TEMPLATE=" + user,
			"CUSTOM_PASS=" + pwExpanded,
			"CUSTOM_USER_CONFIG=" + userCfg,
			"CUSTOM_TLS=" + tlsFlag,
			"WORKER_NAME=" + vars["WORKER_NAME"],
			"WAL=" + vars["WAL"],
			"COIN=" + vars["COIN"],
			"URL=" + vars["URL"],
			"URL_HOST=" + vars["URL_HOST"],
			"URL_PORT=" + vars["URL_PORT"],
		}
		if cfg.APIPort > 0 {
			ct.Env = append(ct.Env, "CUSTOM_API_PORT="+strconv.Itoa(cfg.APIPort))
		}
		// Subshell isolation so `exit 0` inside h-stats.sh never terminates caller.
		ct.StatsScript = `( . ./h-stats.sh )`

	default:
		return CompiledTask{}, fmt.Errorf("unsupported miner adapter %q", miner.Adapter)
	}

	return ct, nil
}

func isPoolTLS(poolURL string) bool {
	low := strings.ToLower(strings.TrimSpace(poolURL))
	return strings.HasPrefix(low, "ssl://") ||
		strings.HasPrefix(low, "tls://") ||
		strings.Contains(low, "+ssl://") ||
		strings.Contains(low, "+tls://")
}

func resolveCustomUserConfig(cfg TaskConfig, vars map[string]string) string {
	var raw string
	switch {
	case strings.TrimSpace(cfg.CustomUserConfig) != "":
		raw = cfg.CustomUserConfig
	case cfg.UserConfig != nil:
		if s, ok := cfg.UserConfig["raw"].(string); ok && strings.TrimSpace(s) != "" {
			raw = s
		} else if len(cfg.UserConfig) > 0 {
			if b, err := json.Marshal(cfg.UserConfig); err == nil {
				raw = string(b)
			}
		}
	case len(cfg.ExtraArgs) > 0:
		raw = strings.Join(cfg.ExtraArgs, " ")
	}
	if raw == "" {
		return ""
	}
	return ExpandTemplate(raw, vars)
}

func expandArgs(args []string, vars map[string]string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = ExpandTemplate(a, vars)
	}
	return out
}

// ParseXMRigSummary parses XMRig GET /2/summary safely against null fields.
func ParseXMRigSummary(data []byte) (*protocol.MinerStats, error) {
	var raw struct {
		Version    string `json:"version"`
		Algo       string `json:"algo"`
		Uptime     *float64 `json:"uptime"`
		Hashrate   *struct {
			Total []*float64 `json:"total"`
		} `json:"hashrate"`
		Results *struct {
			SharesGood  *int64 `json:"shares_good"`
			SharesTotal *int64 `json:"shares_total"`
		} `json:"results"`
		Connection *struct {
			Pool string `json:"pool"`
		} `json:"connection"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse xmrig summary: %w", err)
	}
	st := &protocol.MinerStats{
		Version:   raw.Version,
		Algorithm: raw.Algo,
		Device:    "cpu",
		UptimeSec: protocol.SanitizeFloat(raw.Uptime),
	}
	if raw.Hashrate != nil && len(raw.Hashrate.Total) > 0 {
		st.HashrateHS = protocol.SanitizeFloat(raw.Hashrate.Total[0])
	}
	if raw.Results != nil {
		st.Accepted = raw.Results.SharesGood
		if raw.Results.SharesGood != nil && raw.Results.SharesTotal != nil {
			rej := *raw.Results.SharesTotal - *raw.Results.SharesGood
			if rej < 0 {
				rej = 0
			}
			st.Rejected = &rej
		}
	}
	if raw.Connection != nil {
		conn := raw.Connection.Pool != ""
		st.Connected = &conn
	}
	return st, nil
}

// ParseSRBMinerSummary parses SRBMiner GET / safely against null shares/pool/algorithms.
func ParseSRBMinerSummary(data []byte) (*protocol.MinerStats, error) {
	var raw struct {
		MinerVersion   string   `json:"miner_version"`
		MiningTime     *float64 `json:"mining_time"`
		Algorithms     []struct {
			Name     string `json:"name"`
			Hashrate *struct {
				CPU *struct {
					Total *float64 `json:"total"`
				} `json:"cpu"`
			} `json:"hashrate"`
			Shares *struct {
				Accepted *int64 `json:"accepted"`
				Rejected *int64 `json:"rejected"`
			} `json:"shares"`
			Pool *struct {
				Connected *bool `json:"connected"`
			} `json:"pool"`
		} `json:"algorithms"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse srbminer summary: %w", err)
	}
	st := &protocol.MinerStats{
		Version:   raw.MinerVersion,
		Device:    "cpu",
		UptimeSec: protocol.SanitizeFloat(raw.MiningTime),
	}
	if len(raw.Algorithms) > 0 {
		a := raw.Algorithms[0]
		st.Algorithm = a.Name
		if a.Hashrate != nil && a.Hashrate.CPU != nil {
			st.HashrateHS = protocol.SanitizeFloat(a.Hashrate.CPU.Total)
		}
		if a.Shares != nil {
			st.Accepted = a.Shares.Accepted
			st.Rejected = a.Shares.Rejected
		}
		if a.Pool != nil {
			st.Connected = a.Pool.Connected
		}
	}
	return st, nil
}

// ReadCPUMinerSummary reads up to 64 KiB until EOF to avoid single-recv truncation.
func ReadCPUMinerSummary(r io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(r, 64*1024))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ParseCPUMinerSummary parses semicolon-delimited key=value summary output strictly.
func ParseCPUMinerSummary(raw string) (*protocol.MinerStats, error) {
	kv := make(map[string]string)
	for _, part := range strings.Split(strings.TrimSpace(raw), ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		kv[strings.ToUpper(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	if len(kv) == 0 {
		return nil, fmt.Errorf("empty cpuminer summary")
	}
	st := &protocol.MinerStats{
		Version:   kv["VER"],
		Algorithm: kv["ALGO"],
		Device:    "cpu",
	}
	if khsStr, ok := kv["KHS"]; ok {
		if khs, err := strconv.ParseFloat(khsStr, 64); err == nil && !math.IsNaN(khs) && !math.IsInf(khs, 0) {
			hs := khs * 1000.0
			st.HashrateHS = &hs
		}
	}
	if accStr, ok := kv["ACC"]; ok {
		if acc, err := strconv.ParseInt(accStr, 10, 64); err == nil {
			st.Accepted = &acc
		}
	}
	if rejStr, ok := kv["REJ"]; ok {
		if rej, err := strconv.ParseInt(rejStr, 10, 64); err == nil {
			st.Rejected = &rej
		}
	}
	if upStr, ok := kv["UPTIME"]; ok {
		if up, err := strconv.ParseFloat(upStr, 64); err == nil && !math.IsNaN(up) && !math.IsInf(up, 0) {
			st.UptimeSec = &up
		}
	}
	return st, nil
}

// ParseHiveCustomStats parses HiveOS custom h-stats.sh JSON output, scrubbing NaN/Inf to nil.
func ParseHiveCustomStats(raw []byte) (*protocol.MinerStats, error) {
	return ParseHiveCustomStatsWithKHS(raw, "")
}

// ParseHiveCustomStatsWithKHS parses HiveOS custom h-stats.sh $stats JSON and optional $khs fallback.
// Tolerates string/number hs and uptime, 4-element ar arrays with trailing strings, integer or PCI hex
// bus_numbers, and bare NaN/Infinity tokens emitted by third-party scripts.
func ParseHiveCustomStatsWithKHS(raw []byte, khsRaw string) (*protocol.MinerStats, error) {
	trimmed := strings.TrimSpace(string(raw))
	st := &protocol.MinerStats{}

	if trimmed != "" {
		sanitized := strings.NewReplacer("NaN", "null", "-Infinity", "null", "Infinity", "null").Replace(trimmed)
		var parsed struct {
			HS      []json.RawMessage `json:"hs"`
			HSUnits string            `json:"hs_units"`
			AR      []json.RawMessage `json:"ar"`
			Uptime  json.RawMessage   `json:"uptime"`
			Ver     string            `json:"ver"`
			Algo    string            `json:"algo"`
			BusNums []json.RawMessage `json:"bus_numbers"`
		}
		if err := json.Unmarshal([]byte(sanitized), &parsed); err != nil {
			return nil, fmt.Errorf("parse hive-custom stats: %w", err)
		}
		mul := 1.0
		switch strings.ToLower(strings.TrimSpace(parsed.HSUnits)) {
		case "khs", "kh/s":
			mul = 1e3
		case "mhs", "mh/s":
			mul = 1e6
		case "ghs", "gh/s":
			mul = 1e9
		case "ths", "th/s":
			mul = 1e12
		}
		st.Version = parsed.Ver
		st.Algorithm = parsed.Algo
		st.UptimeSec = parseFlexibleFloat(parsed.Uptime)

		var sum float64
		hasRate := false
		for i, item := range parsed.HS {
			sv := parseFlexibleFloat(item)
			if sv == nil {
				continue
			}
			rate := *sv * mul
			sum += rate
			hasRate = true
			gr := protocol.GPURate{HS: rate}
			if i < len(parsed.BusNums) {
				gr.Bus = parseFlexibleBus(parsed.BusNums[i])
			}
			st.GPUHS = append(st.GPUHS, gr)
		}
		if hasRate {
			st.HashrateHS = protocol.SanitizeFloat(&sum)
		}
		if len(parsed.AR) >= 1 {
			st.Accepted = parseFlexibleInt64(parsed.AR[0])
		}
		if len(parsed.AR) >= 2 {
			st.Rejected = parseFlexibleInt64(parsed.AR[1])
		}
	}

	if st.HashrateHS == nil {
		if k := strings.TrimSpace(khsRaw); k != "" {
			if kv, err := strconv.ParseFloat(k, 64); err == nil && !math.IsNaN(kv) && !math.IsInf(kv, 0) {
				hs := kv * 1000.0
				st.HashrateHS = protocol.SanitizeFloat(&hs)
			}
		}
	}
	return st, nil
}

func parseFlexibleFloat(raw json.RawMessage) *float64 {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		return protocol.SanitizeFloat(&f)
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		str = strings.TrimSpace(str)
		if str == "" {
			return nil
		}
		if v, err := strconv.ParseFloat(str, 64); err == nil {
			return protocol.SanitizeFloat(&v)
		}
	}
	return nil
}

func parseFlexibleInt64(raw json.RawMessage) *int64 {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil
	}
	var iv int64
	if err := json.Unmarshal(raw, &iv); err == nil {
		return &iv
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		v := int64(f)
		return &v
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		str = strings.TrimSpace(str)
		if v, err := strconv.ParseInt(str, 10, 64); err == nil {
			return &v
		}
	}
	return nil
}

func parseFlexibleBus(raw json.RawMessage) *int {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil
	}
	var iv int
	if err := json.Unmarshal(raw, &iv); err == nil {
		return &iv
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		str = strings.TrimSpace(str)
		if str == "" {
			return nil
		}
		if strings.Contains(str, ":") {
			parts := strings.Split(str, ":")
			if len(parts) >= 2 {
				if v, err := strconv.ParseInt(parts[len(parts)-2], 16, 32); err == nil {
					bv := int(v)
					return &bv
				}
			}
		}
		if v, err := strconv.ParseInt(str, 16, 32); err == nil && (len(str) <= 2 && strings.ContainsAny(strings.ToLower(str), "abcdef")) {
			bv := int(v)
			return &bv
		}
		if v, err := strconv.Atoi(str); err == nil {
			return &v
		}
	}
	return nil
}
