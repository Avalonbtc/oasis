package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

var statsHTTPClient = &http.Client{
	Timeout: 2 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     60 * time.Second,
		DisableCompression:  true,
	},
}

// PollInstanceStats queries a running miner instance's local API/script and returns
// strongly typed, NaN/Inf-scrubbed statistics. Keeps zero dependency on internal/flights.
func PollInstanceStats(ctx context.Context, st InstanceState) (*protocol.MinerStats, error) {
	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	switch st.Adapter {
	case "xmrig":
		if st.APIPort <= 0 {
			return nil, nil
		}
		return pollXMRig(pctx, fmt.Sprintf("http://127.0.0.1:%d/2/summary", st.APIPort))

	case "srbminer":
		if st.APIPort <= 0 {
			return nil, nil
		}
		return pollSRBMiner(pctx, fmt.Sprintf("http://127.0.0.1:%d/", st.APIPort))

	case "lolminer":
		if st.APIPort <= 0 {
			return nil, nil
		}
		return pollLolMiner(pctx, fmt.Sprintf("http://127.0.0.1:%d/summary", st.APIPort))

	case "rigel":
		if st.APIPort <= 0 {
			return nil, nil
		}
		return pollRigel(pctx, fmt.Sprintf("http://127.0.0.1:%d/", st.APIPort))

	case "gminer":
		if st.APIPort <= 0 {
			return nil, nil
		}
		return pollGMiner(pctx, fmt.Sprintf("http://127.0.0.1:%d/stat", st.APIPort))

	case "teamredminer":
		if st.APIPort <= 0 {
			return nil, nil
		}
		return pollTeamRedMiner(pctx, fmt.Sprintf("127.0.0.1:%d", st.APIPort))

	case "bzminer":
		if st.APIPort <= 0 {
			return nil, nil
		}
		return pollBZMiner(pctx, fmt.Sprintf("http://127.0.0.1:%d/status", st.APIPort))

	case "cpuminer-opt":
		if st.APIPort <= 0 {
			return nil, nil
		}
		return pollCPUMinerOpt(pctx, fmt.Sprintf("127.0.0.1:%d", st.APIPort))

	case "hive-custom":
		if st.WorkDir == "" && st.StatsScript == "" {
			return nil, nil
		}
		return pollHiveCustom(pctx, st)

	default:
		return nil, nil
	}
}

func pollXMRig(ctx context.Context, endpoint string) (*protocol.MinerStats, error) {
	body, err := httpGetLimited(ctx, endpoint, 256*1024)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Version  string   `json:"version"`
		Algo     string   `json:"algo"`
		Uptime   *float64 `json:"uptime"`
		Hashrate *struct {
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
	if err := json.Unmarshal(body, &raw); err != nil {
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
		c := raw.Connection.Pool != ""
		st.Connected = &c
	}
	return st, nil
}

func pollSRBMiner(ctx context.Context, endpoint string) (*protocol.MinerStats, error) {
	body, err := httpGetLimited(ctx, endpoint, 512*1024)
	if err != nil {
		return nil, err
	}
	return parseSRBMinerStats(body)
}

func parseSRBMinerStats(body []byte) (*protocol.MinerStats, error) {
	var raw struct {
		MinerVersion string   `json:"miner_version"`
		MiningTime   *float64 `json:"mining_time"`
		GPUDevices   []struct {
			ID    int    `json:"id"`
			BusID any    `json:"bus_id"`
		} `json:"gpu_devices"`
		Algorithms []struct {
			Name     string `json:"name"`
			Hashrate *struct {
				CPU *struct {
					Total *float64 `json:"total"`
				} `json:"cpu"`
				GPU map[string]*float64 `json:"gpu"`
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
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse srbminer summary: %w", err)
	}
	busByIdx := make(map[int]*int, len(raw.GPUDevices))
	for _, dev := range raw.GPUDevices {
		busByIdx[dev.ID] = parseAnyBus(dev.BusID)
	}
	st := &protocol.MinerStats{
		Version:   raw.MinerVersion,
		UptimeSec: protocol.SanitizeFloat(raw.MiningTime),
	}
	var hasCPU, hasGPU bool
	if len(raw.Algorithms) > 0 {
		a := raw.Algorithms[0]
		st.Algorithm = a.Name
		var total float64
		var hasTotal bool
		if a.Hashrate != nil {
			if a.Hashrate.CPU != nil {
				if cv := protocol.SanitizeFloat(a.Hashrate.CPU.Total); cv != nil && *cv >= 0 {
					total += *cv
					hasTotal = true
					if *cv > 0 {
						hasCPU = true
					}
				}
			}
			if len(a.Hashrate.GPU) > 0 {
				var gpuSum float64
				var gpuTotalFromField *float64
				for k, v := range a.Hashrate.GPU {
					sv := protocol.SanitizeFloat(v)
					if sv == nil {
						continue
					}
					if strings.EqualFold(k, "total") {
						gpuTotalFromField = sv
						continue
					}
					if strings.HasPrefix(strings.ToLower(k), "gpu") {
						idxStr := strings.TrimPrefix(strings.ToLower(k), "gpu")
						idx, err := strconv.Atoi(idxStr)
						if err == nil {
							st.GPUHS = append(st.GPUHS, protocol.GPURate{
								Bus: busByIdx[idx],
								HS:  *sv,
							})
							gpuSum += *sv
							hasGPU = true
						}
					}
				}
				if gpuTotalFromField != nil {
					total += *gpuTotalFromField
					hasTotal = true
					hasGPU = true
				} else if hasGPU {
					total += gpuSum
					hasTotal = true
				}
			}
		}
		if hasTotal {
			st.HashrateHS = protocol.SanitizeFloat(&total)
		}
		if a.Shares != nil {
			st.Accepted = a.Shares.Accepted
			st.Rejected = a.Shares.Rejected
		}
		if a.Pool != nil {
			st.Connected = a.Pool.Connected
		}
	}
	switch {
	case hasCPU && hasGPU:
		st.Device = "cpu+gpu"
	case hasGPU:
		st.Device = "gpu"
	default:
		st.Device = "cpu"
	}
	return st, nil
}

func parseAnyBus(v any) *int {
	switch t := v.(type) {
	case float64:
		iv := int(t)
		return &iv
	case int:
		iv := t
		return &iv
	case string:
		if strings.Contains(t, ":") {
			return parsePCIBus(t)
		}
		if iv, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return &iv
		}
	}
	return nil
}

func pollLolMiner(ctx context.Context, endpoint string) (*protocol.MinerStats, error) {
	body, err := httpGetLimited(ctx, endpoint, 512*1024)
	if err != nil {
		return nil, err
	}
	return parseLolMinerStats(body)
}

func parseLolMinerStats(body []byte) (*protocol.MinerStats, error) {
	var raw struct {
		Software string `json:"Software"`
		Session  *struct {
			Uptime *float64 `json:"Uptime"`
		} `json:"Session"`
		Workers []struct {
			Index       int    `json:"Index"`
			PCIEAddress string `json:"PCIE_Address"`
		} `json:"Workers"`
		Algorithms []struct {
			Algorithm         string     `json:"Algorithm"`
			PerformanceFactor *float64   `json:"Performance_Factor"`
			TotalPerformance  *float64   `json:"Total_Performance"`
			WorkerPerformance []*float64 `json:"Worker_Performance"`
			TotalAccepted     *int64     `json:"Total_Accepted"`
			TotalRejected     *int64     `json:"Total_Rejected"`
		} `json:"Algorithms"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse lolminer summary: %w", err)
	}
	st := &protocol.MinerStats{
		Version: raw.Software,
		Device:  "gpu",
	}
	if raw.Session != nil {
		st.UptimeSec = protocol.SanitizeFloat(raw.Session.Uptime)
	}
	if len(raw.Algorithms) > 0 {
		a := raw.Algorithms[0]
		st.Algorithm = a.Algorithm
		factor := 1.0
		if f := protocol.SanitizeFloat(a.PerformanceFactor); f != nil && *f > 0 {
			factor = *f
		}
		if tp := protocol.SanitizeFloat(a.TotalPerformance); tp != nil {
			hs := *tp * factor
			st.HashrateHS = protocol.SanitizeFloat(&hs)
		}
		for i, wp := range a.WorkerPerformance {
			sv := protocol.SanitizeFloat(wp)
			if sv == nil {
				continue
			}
			var bus *int
			if i < len(raw.Workers) {
				bus = parsePCIBus(raw.Workers[i].PCIEAddress)
			}
			st.GPUHS = append(st.GPUHS, protocol.GPURate{
				Bus: bus,
				HS:  *sv * factor,
			})
		}
		st.Accepted = a.TotalAccepted
		st.Rejected = a.TotalRejected
	}
	return st, nil
}

func pollRigel(ctx context.Context, endpoint string) (*protocol.MinerStats, error) {
	body, err := httpGetLimited(ctx, endpoint, 512*1024)
	if err != nil {
		return nil, err
	}
	return parseRigelStats(body)
}

func parseRigelStats(body []byte) (*protocol.MinerStats, error) {
	var raw struct {
		Version      string              `json:"version"`
		Uptime       *float64            `json:"uptime"`
		Algorithm    string              `json:"algorithm"`
		Hashrate     map[string]*float64 `json:"hashrate"`
		SolutionStat map[string]struct {
			Accepted *int64 `json:"accepted"`
			Rejected *int64 `json:"rejected"`
		} `json:"solution_stat"`
		Devices []struct {
			ID         int                 `json:"id"`
			PCIAddress string              `json:"pci_address"`
			Hashrate   map[string]*float64 `json:"hashrate"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse rigel summary: %w", err)
	}
	st := &protocol.MinerStats{
		Version:   raw.Version,
		Algorithm: raw.Algorithm,
		Device:    "gpu",
		UptimeSec: protocol.SanitizeFloat(raw.Uptime),
	}
	algoKey := raw.Algorithm
	if algoKey == "" {
		for k := range raw.Hashrate {
			algoKey = k
			break
		}
		st.Algorithm = algoKey
	}
	if hs, ok := raw.Hashrate[algoKey]; ok {
		st.HashrateHS = protocol.SanitizeFloat(hs)
	}
	if ss, ok := raw.SolutionStat[algoKey]; ok {
		st.Accepted = ss.Accepted
		st.Rejected = ss.Rejected
	}
	for _, dev := range raw.Devices {
		hsPtr := dev.Hashrate[algoKey]
		sv := protocol.SanitizeFloat(hsPtr)
		if sv == nil {
			continue
		}
		st.GPUHS = append(st.GPUHS, protocol.GPURate{
			Bus: parsePCIBus(dev.PCIAddress),
			HS:  *sv,
		})
	}
	return st, nil
}

func pollGMiner(ctx context.Context, endpoint string) (*protocol.MinerStats, error) {
	body, err := httpGetLimited(ctx, endpoint, 512*1024)
	if err != nil {
		return nil, err
	}
	return parseGMinerStats(body)
}

func parseGMinerStats(body []byte) (*protocol.MinerStats, error) {
	var raw struct {
		Miner               string   `json:"miner"`
		Uptime              *float64 `json:"uptime"`
		Algorithm           string   `json:"algorithm"`
		TotalAcceptedShares *int64   `json:"total_accepted_shares"`
		TotalRejectedShares *int64   `json:"total_rejected_shares"`
		Devices             []struct {
			GPUID int      `json:"gpu_id"`
			BusID string   `json:"bus_id"`
			Speed *float64 `json:"speed"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse gminer stat: %w", err)
	}
	st := &protocol.MinerStats{
		Version:   raw.Miner,
		Algorithm: raw.Algorithm,
		Device:    "gpu",
		UptimeSec: protocol.SanitizeFloat(raw.Uptime),
		Accepted:  raw.TotalAcceptedShares,
		Rejected:  raw.TotalRejectedShares,
	}
	var sum float64
	hasRate := false
	for _, dev := range raw.Devices {
		sv := protocol.SanitizeFloat(dev.Speed)
		if sv == nil {
			continue
		}
		sum += *sv
		hasRate = true
		st.GPUHS = append(st.GPUHS, protocol.GPURate{
			Bus: parsePCIBus(dev.BusID),
			HS:  *sv,
		})
	}
	if hasRate {
		st.HashrateHS = protocol.SanitizeFloat(&sum)
	}
	return st, nil
}

func pollTeamRedMiner(ctx context.Context, addr string) (*protocol.MinerStats, error) {
	summaryRaw, err := sgminerQuery(ctx, addr, `{"command":"summary"}`)
	if err != nil {
		return nil, err
	}
	devsRaw, _ := sgminerQuery(ctx, addr, `{"command":"devs"}`)
	return parseTeamRedMinerStats(summaryRaw, devsRaw)
}

func sgminerQuery(ctx context.Context, addr, cmd string) ([]byte, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write([]byte(cmd)); err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(conn, 256*1024))
	if err != nil {
		return nil, err
	}
	return []byte(strings.TrimRight(string(raw), "\x00 \r\n")), nil
}

func parseTeamRedMinerStats(summaryRaw, devsRaw []byte) (*protocol.MinerStats, error) {
	var sumResp struct {
		STATUS []struct {
			Description string `json:"Description"`
		} `json:"STATUS"`
		SUMMARY []struct {
			Elapsed  *float64 `json:"Elapsed"`
			MHS30s   *float64 `json:"MHS 30s"`
			MHSav    *float64 `json:"MHS av"`
			Accepted *int64   `json:"Accepted"`
			Rejected *int64   `json:"Rejected"`
		} `json:"SUMMARY"`
	}
	if err := json.Unmarshal(summaryRaw, &sumResp); err != nil {
		return nil, fmt.Errorf("parse teamredminer summary: %w", err)
	}
	st := &protocol.MinerStats{Device: "gpu"}
	if len(sumResp.STATUS) > 0 {
		st.Version = sumResp.STATUS[0].Description
	}
	if len(sumResp.SUMMARY) > 0 {
		s := sumResp.SUMMARY[0]
		st.UptimeSec = protocol.SanitizeFloat(s.Elapsed)
		st.Accepted = s.Accepted
		st.Rejected = s.Rejected
		mhs := protocol.SanitizeFloat(s.MHS30s)
		if mhs == nil {
			mhs = protocol.SanitizeFloat(s.MHSav)
		}
		if mhs != nil {
			hs := *mhs * 1e6
			st.HashrateHS = protocol.SanitizeFloat(&hs)
		}
	}
	if len(devsRaw) > 0 {
		var devResp struct {
			DEVS []struct {
				GPU    int      `json:"GPU"`
				Bus    any      `json:"Bus"`
				MHS30s *float64 `json:"MHS 30s"`
				MHSav  *float64 `json:"MHS av"`
			} `json:"DEVS"`
		}
		if err := json.Unmarshal(devsRaw, &devResp); err == nil {
			for _, dev := range devResp.DEVS {
				mhs := protocol.SanitizeFloat(dev.MHS30s)
				if mhs == nil {
					mhs = protocol.SanitizeFloat(dev.MHSav)
				}
				if mhs == nil {
					continue
				}
				st.GPUHS = append(st.GPUHS, protocol.GPURate{
					Bus: parseAnyBus(dev.Bus),
					HS:  *mhs * 1e6,
				})
			}
		}
	}
	return st, nil
}

func pollBZMiner(ctx context.Context, endpoint string) (*protocol.MinerStats, error) {
	body, err := httpGetLimited(ctx, endpoint, 512*1024)
	if err != nil {
		return nil, err
	}
	return parseBZMinerStats(body)
}

func parseBZMinerStats(body []byte) (*protocol.MinerStats, error) {
	var raw struct {
		Version string   `json:"bzminer_version"`
		UptimeS *float64 `json:"uptime_s"`
		Pools   []struct {
			Algorithm string `json:"algorithm"`
			Valid     *int64 `json:"valid_solutions"`
			Rejected  *int64 `json:"rejected_solutions"`
		} `json:"pools"`
		Devices []struct {
			PCIBusID any        `json:"pci_bus_id"`
			Hashrate []*float64 `json:"hashrate"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse bzminer status: %w", err)
	}
	st := &protocol.MinerStats{
		Version:   raw.Version,
		Device:    "gpu",
		UptimeSec: protocol.SanitizeFloat(raw.UptimeS),
	}
	if len(raw.Pools) > 0 {
		st.Algorithm = raw.Pools[0].Algorithm
		st.Accepted = raw.Pools[0].Valid
		st.Rejected = raw.Pools[0].Rejected
	}
	var sum float64
	hasRate := false
	for _, dev := range raw.Devices {
		if len(dev.Hashrate) == 0 {
			continue
		}
		sv := protocol.SanitizeFloat(dev.Hashrate[0])
		if sv == nil {
			continue
		}
		sum += *sv
		hasRate = true
		st.GPUHS = append(st.GPUHS, protocol.GPURate{
			Bus: parseAnyBus(dev.PCIBusID),
			HS:  *sv,
		})
	}
	if hasRate {
		st.HashrateHS = protocol.SanitizeFloat(&sum)
	}
	return st, nil
}

func pollCPUMinerOpt(ctx context.Context, addr string) (*protocol.MinerStats, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write([]byte("summary\n")); err != nil {
		return nil, err
	}
	// Read to EOF capped at 64 KiB to avoid single-recv truncation.
	raw, err := io.ReadAll(io.LimitReader(conn, 64*1024))
	if err != nil {
		return nil, err
	}
	kv := make(map[string]string)
	for _, part := range strings.Split(strings.TrimSpace(string(raw)), ";") {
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

const (
	hiveStatsKHSPrefix = "__OASIS_KHS__="
	hiveStatsBeginMark = "__OASIS_STATS_BEGIN__"
	hiveStatsEndMark   = "__OASIS_STATS_END__"
)

func pollHiveCustom(ctx context.Context, st InstanceState) (*protocol.MinerStats, error) {
	var cmd *exec.Cmd
	if st.StatsScript != "" {
		if info, err := os.Stat(st.StatsScript); err == nil && !info.IsDir() {
			cmd = exec.CommandContext(ctx, "/bin/bash", st.StatsScript)
			if st.WorkDir != "" {
				cmd.Dir = st.WorkDir
			}
			if len(st.Env) > 0 {
				cmd.Env = append(os.Environ(), st.Env...)
			}
		}
	}
	if cmd == nil {
		// Subshell execution with EXIT trap (writing to saved FD 3 so redirected stdout from
		// `. ./h-stats.sh >/dev/null` never swallows stats on `exit 0`) and WITHOUT `set -e`.
		script := `( exec 3>&1; khs=""; stats=""; trap 'printf "__OASIS_KHS__=%s\n__OASIS_STATS_BEGIN__\n%s\n__OASIS_STATS_END__\n" "${khs:-}" "${stats:-}" >&3' EXIT; . ./h-stats.sh >/dev/null )`
		cmd = exec.CommandContext(ctx, "/bin/bash", "-c", script)
		cmd.Dir = st.WorkDir
		if len(st.Env) > 0 {
			cmd.Env = append(os.Environ(), st.Env...)
		}
	}
	configureProcGroup(cmd)
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return nil, err
	}
	statsJSON, khsRaw := ParseHiveCustomFramedOutput(out)
	return parseHiveCustomStatsJSON(statsJSON, khsRaw)
}

// ParseHiveCustomFramedOutput extracts $stats JSON and $khs from the framed wrapper output.
// Falls back to treating raw as bare JSON if no markers are present.
func ParseHiveCustomFramedOutput(raw []byte) (statsJSON []byte, khsRaw string) {
	s := string(raw)
	beginIdx := strings.Index(s, hiveStatsBeginMark)
	endIdx := strings.Index(s, hiveStatsEndMark)
	if beginIdx < 0 || endIdx < 0 || endIdx < beginIdx {
		return raw, ""
	}
	for _, line := range strings.Split(s[:beginIdx], "\n") {
		if strings.HasPrefix(line, hiveStatsKHSPrefix) {
			khsRaw = strings.TrimSpace(strings.TrimPrefix(line, hiveStatsKHSPrefix))
		}
	}
	body := strings.TrimSpace(s[beginIdx+len(hiveStatsBeginMark) : endIdx])
	return []byte(body), khsRaw
}

func parseHiveCustomStatsJSON(raw []byte, khsRaw string) (*protocol.MinerStats, error) {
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
			return nil, err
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
		st.UptimeSec = parseFlexibleJSONFloat(parsed.Uptime)

		var sum float64
		hasRate := false
		for i, item := range parsed.HS {
			sv := parseFlexibleJSONFloat(item)
			if sv == nil {
				continue
			}
			rate := *sv * mul
			sum += rate
			hasRate = true
			gr := protocol.GPURate{HS: rate}
			if i < len(parsed.BusNums) {
				gr.Bus = parseFlexibleJSONBus(parsed.BusNums[i])
			}
			st.GPUHS = append(st.GPUHS, gr)
		}
		if hasRate {
			st.HashrateHS = &sum
		}
		if len(parsed.AR) >= 1 {
			st.Accepted = parseFlexibleJSONInt64(parsed.AR[0])
		}
		if len(parsed.AR) >= 2 {
			st.Rejected = parseFlexibleJSONInt64(parsed.AR[1])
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

func parseFlexibleJSONFloat(raw json.RawMessage) *float64 {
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

func parseFlexibleJSONInt64(raw json.RawMessage) *int64 {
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
		if v, err := strconv.ParseInt(strings.TrimSpace(str), 10, 64); err == nil {
			return &v
		}
	}
	return nil
}

func parseFlexibleJSONBus(raw json.RawMessage) *int {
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
			return parsePCIBus(str)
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

func httpGetLimited(ctx context.Context, url string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := statsHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("stats HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}
