package agent

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

// CPUStatSample holds cumulative jiffies from /proc/stat line 1.
type CPUStatSample struct {
	BootID string
	Idle   uint64
	Total  uint64
}

// ParseProcStat parses the aggregate "cpu ..." line from /proc/stat.
func ParseProcStat(content, bootID string) (CPUStatSample, bool) {
	for _, line := range strings.Split(content, "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return CPUStatSample{}, false
		}
		var total, idle uint64
		for i := 1; i < len(fields); i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				continue
			}
			total += v
			if i == 4 || i == 5 { // idle + iowait
				idle += v
			}
		}
		return CPUStatSample{BootID: bootID, Idle: idle, Total: total}, true
	}
	return CPUStatSample{}, false
}

// ComputeCPUPercent computes CPU usage in [0, 100], resetting baseline across boot_id changes.
func ComputeCPUPercent(prev, cur CPUStatSample) *float64 {
	if prev.Total == 0 || prev.BootID != cur.BootID || cur.Total <= prev.Total {
		return nil
	}
	dTotal := float64(cur.Total - prev.Total)
	dIdle := float64(cur.Idle - prev.Idle)
	if dIdle < 0 {
		dIdle = 0
	}
	pct := (1.0 - dIdle/dTotal) * 100.0
	if math.IsNaN(pct) || math.IsInf(pct, 0) {
		return nil
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return &pct
}

// ParseMemInfo parses /proc/meminfo into (totalBytes, usedBytes).
func ParseMemInfo(content string) (totalB, usedB *uint64) {
	var totalKB, availKB uint64
	var hasTotal, hasAvail bool
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalKB = val
			hasTotal = true
		case "MemAvailable:":
			availKB = val
			hasAvail = true
		}
	}
	if !hasTotal {
		return nil, nil
	}
	t := totalKB * 1024
	totalB = &t
	if hasAvail && totalKB >= availKB {
		u := (totalKB - availKB) * 1024
		usedB = &u
	}
	return totalB, usedB
}

// ParseLoadAvg parses /proc/loadavg (1m, 5m, 15m).
func ParseLoadAvg(content string) []float64 {
	fields := strings.Fields(content)
	if len(fields) < 3 {
		return nil
	}
	out := make([]float64, 0, 3)
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			out = append(out, v)
		}
	}
	return out
}

// NormalizePCIBusID strips a leading all-zero PCI domain while preserving non-zero domains.
// Example: "00000000:01:00.0" -> "01:00.0", "0001:01:00.0" -> "0001:01:00.0".
func NormalizePCIBusID(busID string) string {
	s := strings.TrimSpace(busID)
	if s == "" {
		return ""
	}
	parts := strings.Split(s, ":")
	if len(parts) == 3 {
		domain := strings.ToLower(parts[0])
		isZero := true
		for _, r := range domain {
			if r != '0' {
				isZero = false
				break
			}
		}
		if isZero {
			return strings.ToLower(parts[1] + ":" + parts[2])
		}
		return strings.ToLower(s)
	}
	return strings.ToLower(s)
}

var pciSubVendorNames = map[string]string{
	"10de": "NVIDIA",
	"1002": "AMD",
	"1043": "ASUS",
	"1462": "MSI",
	"1458": "Gigabyte",
	"3842": "EVGA",
	"19da": "Zotac",
	"1569": "Palit",
	"196e": "PNY",
	"1b4c": "Galax",
	"10b0": "Gainward",
	"7377": "Colorful",
	"1da2": "Sapphire",
	"1682": "XFX",
	"148c": "PowerColor",
	"1849": "ASRock",
	"1028": "Dell",
	"103c": "HP",
	"17aa": "Lenovo",
	"15d9": "Supermicro",
}

// LookupPCISubVendor maps a 16-bit sysfs subsystem_vendor ("0x10de") or 32-bit
// nvidia-smi pci.sub_device_id ("0x120B7377") to a human-readable vendor name.
func LookupPCISubVendor(rawHex string) string {
	s := strings.TrimSpace(strings.ToLower(rawHex))
	if s == "" || s == "n/a" || s == "[n/a]" || s == "[not supported]" {
		return ""
	}
	s = strings.TrimPrefix(s, "0x")
	if len(s) > 4 {
		s = s[len(s)-4:]
	}
	if len(s) < 4 {
		s = strings.Repeat("0", 4-len(s)) + s
	}
	return pciSubVendorNames[s]
}

// InferGPUMemType provides an unambiguous memory technology fallback from a GPU model string.
// It never guesses memory vendor.
func InferGPUMemType(model string) string {
	up := strings.ToUpper(model)
	switch {
	case strings.Contains(up, "H100") || strings.Contains(up, "H200"):
		return "HBM3"
	case strings.Contains(up, "CMP 170HX") || strings.Contains(up, "A100") || strings.Contains(up, "V100") || strings.Contains(up, "MI100") || strings.Contains(up, "MI250"):
		return "HBM2"
	case strings.Contains(up, "RTX 50"):
		return "GDDR7"
	case strings.Contains(up, "RTX 3070 TI") || strings.Contains(up, "RTX 3080") || strings.Contains(up, "RTX 3090") ||
		strings.Contains(up, "RTX 4070") || strings.Contains(up, "RTX 4080") || strings.Contains(up, "RTX 4090"):
		return "GDDR6X"
	case strings.Contains(up, "RTX 20") || strings.Contains(up, "RTX 30") || strings.Contains(up, "RTX 40") ||
		strings.Contains(up, "RX 6") || strings.Contains(up, "RX 7") || strings.Contains(up, "RX 5"):
		return "GDDR6"
	default:
		return ""
	}
}

// NormalizeMemVendor normalizes vendor strings reported by sysfs or amdmeminfo.
func NormalizeMemVendor(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(low, "hynix"):
		return "Hynix"
	case strings.Contains(low, "samsung"):
		return "Samsung"
	case strings.Contains(low, "micron"):
		return "Micron"
	case strings.Contains(low, "elpida"):
		return "Elpida"
	default:
		return ""
	}
}

// ParseNvidiaSMICSV parses comma-separated nvidia-smi query output in either the
// legacy 11-column format or the rich 18-column format.
// Preserves legitimate 0.0 values while turning N/A or unparseable fields into nil.
func ParseNvidiaSMICSV(output string) []protocol.GPUMetrics {
	gpus, _ := ParseNvidiaSMICSVWithDriver(output)
	return gpus
}

// ParseNvidiaSMICSVWithDriver parses either 11-column legacy CSV or 18-column rich CSV:
// index,pci.bus_id,name,temperature.gpu,temperature.memory,fan.speed,power.draw,power.limit,
// utilization.gpu,clocks.gr,clocks.mem,memory.total,vbios_version,power.min_limit,
// power.default_limit,power.max_limit,driver_version,pci.sub_device_id
func ParseNvidiaSMICSVWithDriver(output string) ([]protocol.GPUMetrics, string) {
	var gpus []protocol.GPUMetrics
	var driverVer string
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		cols := strings.Split(line, ",")
		if len(cols) < 11 {
			continue
		}
		for i := range cols {
			cols[i] = strings.TrimSpace(cols[i])
		}
		if len(cols) >= 18 {
			vbios := cleanOptionalString(cols[12])
			drv := cleanOptionalString(cols[16])
			if driverVer == "" && drv != "" {
				driverVer = drv
			}
			gpus = append(gpus, protocol.GPUMetrics{
				ID:            "nv-" + cols[0],
				Bus:           parsePCIBus(cols[1]),
				BusID:         NormalizePCIBusID(cols[1]),
				Vendor:        "nvidia",
				SubVendor:     LookupPCISubVendor(cols[17]),
				Model:         cols[2],
				TempC:         parseOptionalFloat(cols[3]),
				MemTempC:      parseOptionalFloat(cols[4]),
				FanPct:        parseOptionalFloat(cols[5]),
				PowerW:        parseOptionalFloat(cols[6]),
				PowerLimitW:   parseOptionalFloat(cols[7]),
				UtilPct:       parseOptionalFloat(cols[8]),
				CoreMHz:       parseOptionalInt(cols[9]),
				MemMHz:        parseOptionalInt(cols[10]),
				VRAMMB:        parseOptionalInt(cols[11]),
				VBIOS:         vbios,
				MemType:       InferGPUMemType(cols[2]),
				PowerMinW:     parseOptionalFloat(cols[13]),
				PowerDefaultW: parseOptionalFloat(cols[14]),
				PowerMaxW:     parseOptionalFloat(cols[15]),
			})
			continue
		}
		gpus = append(gpus, protocol.GPUMetrics{
			ID:          "nv-" + cols[0],
			Bus:         parsePCIBus(cols[1]),
			BusID:       NormalizePCIBusID(cols[1]),
			Vendor:      "nvidia",
			Model:       cols[2],
			TempC:       parseOptionalFloat(cols[3]),
			FanPct:      parseOptionalFloat(cols[4]),
			PowerW:      parseOptionalFloat(cols[5]),
			PowerLimitW: parseOptionalFloat(cols[6]),
			UtilPct:     parseOptionalFloat(cols[7]),
			CoreMHz:     parseOptionalInt(cols[8]),
			MemMHz:      parseOptionalInt(cols[9]),
			VRAMMB:      parseOptionalInt(cols[10]),
			MemType:     InferGPUMemType(cols[2]),
		})
	}
	return gpus, driverVer
}

func cleanOptionalString(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "N/A") || strings.EqualFold(s, "[N/A]") || strings.EqualFold(s, "[Not Supported]") {
		return ""
	}
	return s
}

// ParseNvidiaProcDriverVersion extracts the driver version from /proc/driver/nvidia/version.
func ParseNvidiaProcDriverVersion(content string) string {
	for _, line := range strings.Split(content, "\n") {
		if !strings.Contains(line, "Kernel Module") {
			continue
		}
		fields := strings.Fields(line)
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "Module" && i+1 < len(fields) {
				cand := strings.TrimSpace(fields[i+1])
				if cand != "" && (cand[0] >= '0' && cand[0] <= '9') {
					return cand
				}
			}
		}
	}
	return ""
}

// ParseAMDDPMClockMHz extracts the active clock frequency (in MHz) from sysfs
// pp_dpm_sclk or pp_dpm_mclk output (the line ending with "*").
func ParseAMDDPMClockMHz(raw string) *int {
	for _, rawLine := range strings.Split(raw, "\n") {
		line := strings.TrimSpace(rawLine)
		if !strings.HasSuffix(line, "*") {
			continue
		}
		for _, tok := range strings.Fields(line) {
			low := strings.ToLower(tok)
			if strings.HasSuffix(low, "mhz") {
				numStr := strings.TrimSuffix(low, "mhz")
				if v, err := strconv.Atoi(numStr); err == nil {
					return &v
				}
			}
		}
	}
	return nil
}

// ParseAMDMemInfoOutput parses amdmeminfo output keyed by normalized PCI bus ID into [vendor, type].
func ParseAMDMemInfoOutput(output string) map[string][2]string {
	out := make(map[string][2]string)
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		// Typical format: "03:00.0: Samsung GDDR6 ..." or "GPU 0: 0000:03:00.0 ... Micron GDDR6"
		var busID string
		fields := strings.Fields(line)
		for _, f := range fields {
			cand := strings.TrimRight(f, ":,;")
			if strings.Count(cand, ":") >= 1 && strings.Contains(cand, ".") {
				busID = NormalizePCIBusID(cand)
				break
			}
		}
		if busID == "" {
			continue
		}
		vendor := NormalizeMemVendor(line)
		up := strings.ToUpper(line)
		var memType string
		switch {
		case strings.Contains(up, "HBM3"):
			memType = "HBM3"
		case strings.Contains(up, "HBM2E"):
			memType = "HBM2E"
		case strings.Contains(up, "HBM2"):
			memType = "HBM2"
		case strings.Contains(up, "GDDR6X"):
			memType = "GDDR6X"
		case strings.Contains(up, "GDDR6"):
			memType = "GDDR6"
		case strings.Contains(up, "GDDR5"):
			memType = "GDDR5"
		}
		if vendor != "" || memType != "" {
			out[busID] = [2]string{vendor, memType}
		}
	}
	return out
}

// BaseBlockDevice strips /dev/ and partition suffixes from a Linux block device path.
// Examples: /dev/nvme0n1p2 -> nvme0n1, /dev/sda1 -> sda, /dev/mmcblk0p1 -> mmcblk0.
func BaseBlockDevice(devPath string) string {
	s := strings.TrimPrefix(strings.TrimSpace(devPath), "/dev/")
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "nvme") || strings.HasPrefix(s, "mmcblk") || strings.HasPrefix(s, "loop") {
		if idx := strings.LastIndexByte(s, 'p'); idx > 0 {
			allDigits := true
			for i := idx + 1; i < len(s); i++ {
				if s[i] < '0' || s[i] > '9' {
					allDigits = false
					break
				}
			}
			if allDigits && idx+1 < len(s) {
				return s[:idx]
			}
		}
		return s
	}
	end := len(s)
	for end > 0 && s[end-1] >= '0' && s[end-1] <= '9' {
		end--
	}
	if end > 0 && end < len(s) {
		return s[:end]
	}
	return s
}

func parseOptionalFloat(s string) *float64 {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "N/A") || strings.EqualFold(s, "[N/A]") || strings.EqualFold(s, "[Not Supported]") {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return protocol.SanitizeFloat(&v)
}

func parseOptionalInt(s string) *int {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "N/A") || strings.EqualFold(s, "[N/A]") || strings.EqualFold(s, "[Not Supported]") {
		return nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return nil
	}
	return &v
}

func parsePCIBus(busID string) *int {
	// e.g. "00000000:03:00.0" -> 0x03 = 3
	parts := strings.Split(busID, ":")
	if len(parts) < 2 {
		return nil
	}
	v, err := strconv.ParseInt(parts[len(parts)-2], 16, 32)
	if err != nil {
		return nil
	}
	iv := int(v)
	return &iv
}

// ComputeRAPLPowerW calculates average package watts from consecutive energy_uj readings,
// handling counter wraparound via maxRangeUJ. Returns nil on invalid elapsed duration.
func ComputeRAPLPowerW(prevUJ, curUJ, maxRangeUJ uint64, elapsed time.Duration) *float64 {
	sec := elapsed.Seconds()
	if sec <= 0 {
		return nil
	}
	var delta uint64
	if curUJ >= prevUJ {
		delta = curUJ - prevUJ
	} else if maxRangeUJ > prevUJ {
		delta = (maxRangeUJ - prevUJ) + curUJ
	} else {
		return nil
	}
	w := (float64(delta) / 1e6) / sec
	return protocol.SanitizeFloat(&w)
}

// ParseMillidegreeC converts sysfs millidegree Celsius text (e.g. "54000") into *float64,
// preserving legitimate 0.0°C readings.
func ParseMillidegreeC(raw string) *float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	c := v / 1000.0
	return protocol.SanitizeFloat(&c)
}

// ParseMicroWatts converts sysfs microwatt text (e.g. "125000000") into *float64 watts,
// preserving legitimate 0.0 W readings.
func ParseMicroWatts(raw string) *float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	w := v / 1e6
	return protocol.SanitizeFloat(&w)
}

// AMDGPUInput holds raw sysfs readings for a single AMD GPU card.
type AMDGPUInput struct {
	ID                 string
	BusID              string
	SubVendorRaw       string
	Model              string
	VBIOS              string
	MemVendorRaw       string
	MemType            string
	EdgeTempRaw        string
	MemTempRaw         string
	PWM                string
	PWMMax             string
	CoreClockRaw       string
	MemClockRaw        string
	PowerAvgRaw        string
	PowerCapRaw        string
	PowerCapMinRaw     string
	PowerCapDefaultRaw string
	PowerCapMaxRaw     string
	BusyPctRaw         string
	VRAMTotalBRaw      string
}

// ParseAMDGPUFromSysfs normalizes AMD sysfs readings into protocol.GPUMetrics.
func ParseAMDGPUFromSysfs(in AMDGPUInput) protocol.GPUMetrics {
	memType := strings.TrimSpace(in.MemType)
	if memType == "" {
		memType = InferGPUMemType(in.Model)
	}
	g := protocol.GPUMetrics{
		ID:            in.ID,
		Bus:           parsePCIBus(in.BusID),
		BusID:         NormalizePCIBusID(in.BusID),
		Vendor:        "amd",
		SubVendor:     LookupPCISubVendor(in.SubVendorRaw),
		Model:         in.Model,
		VBIOS:         strings.TrimSpace(in.VBIOS),
		MemVendor:     NormalizeMemVendor(in.MemVendorRaw),
		MemType:       memType,
		TempC:         ParseMillidegreeC(in.EdgeTempRaw),
		MemTempC:      ParseMillidegreeC(in.MemTempRaw),
		CoreMHz:       ParseAMDDPMClockMHz(in.CoreClockRaw),
		MemMHz:        ParseAMDDPMClockMHz(in.MemClockRaw),
		PowerW:        ParseMicroWatts(in.PowerAvgRaw),
		PowerLimitW:   ParseMicroWatts(in.PowerCapRaw),
		PowerMinW:     ParseMicroWatts(in.PowerCapMinRaw),
		PowerDefaultW: ParseMicroWatts(in.PowerCapDefaultRaw),
		PowerMaxW:     ParseMicroWatts(in.PowerCapMaxRaw),
		UtilPct:       parseOptionalFloat(in.BusyPctRaw),
	}
	if pwm := parseOptionalFloat(in.PWM); pwm != nil {
		maxPWM := 255.0
		if m := parseOptionalFloat(in.PWMMax); m != nil && *m > 0 {
			maxPWM = *m
		}
		pct := (*pwm / maxPWM) * 100.0
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		g.FanPct = protocol.SanitizeFloat(&pct)
	}
	if vb := strings.TrimSpace(in.VRAMTotalBRaw); vb != "" {
		if b, err := strconv.ParseUint(vb, 10, 64); err == nil {
			mb := int(b / (1024 * 1024))
			g.VRAMMB = &mb
		}
	}
	return g
}

// ParseCPUInfo extracts CPU model, socket count, physical core count, and logical CPU count from /proc/cpuinfo.
func ParseCPUInfo(content string) protocol.CPUInfo {
	var info protocol.CPUInfo
	sockets := make(map[string]struct{})
	cores := make(map[string]struct{})
	curPhys := "0"
	curCore := ""
	logical := 0

	flushProc := func() {
		if curCore != "" {
			cores[curPhys+":"+curCore] = struct{}{}
			curCore = ""
		}
	}

	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			flushProc()
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		switch key {
		case "processor":
			logical++
		case "model name", "Model":
			if info.Model == "" && val != "" {
				info.Model = val
			}
		case "physical id":
			curPhys = val
			sockets[val] = struct{}{}
		case "core id":
			curCore = val
		case "flags", "Features":
			if !info.AES {
				for _, fl := range strings.Fields(strings.ToLower(val)) {
					if fl == "aes" || fl == "pmull" {
						info.AES = true
						break
					}
				}
			}
		}
	}
	flushProc()

	info.LogicalCPUs = logical
	if len(sockets) > 0 {
		info.Sockets = len(sockets)
	} else if logical > 0 {
		info.Sockets = 1
	}
	if len(cores) > 0 {
		info.Cores = len(cores)
	} else if logical > 0 {
		info.Cores = logical
	}
	return info
}

// ParseOSRelease extracts PRETTY_NAME (falling back to NAME) from /etc/os-release.
func ParseOSRelease(content string) string {
	var name string
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			return strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"'`)
		}
		if name == "" && strings.HasPrefix(line, "NAME=") {
			name = strings.Trim(strings.TrimPrefix(line, "NAME="), `"'`)
		}
	}
	return name
}

// ParseProcStatStartTime extracts field 22 (starttime in clock ticks) from /proc/<pid>/stat.
func ParseProcStatStartTime(content string) string {
	closeIdx := strings.LastIndexByte(content, ')')
	if closeIdx < 0 || closeIdx+2 >= len(content) {
		return ""
	}
	fields := strings.Fields(content[closeIdx+2:])
	// After "(comm)", fields[0] is state (field 3), so field 22 (starttime) is index 19.
	if len(fields) <= 19 {
		return ""
	}
	return fields[19]
}

var knownMinerNames = []string{
	"xmrig",
	"srbminer",
	"cpuminer",
	"lolminer",
	"gminer",
	"t-rex",
	"rigel",
	"bzminer",
	"nbminer",
	"teamredminer",
	"nanominer",
}

// IsKnownMinerBinary reports whether a process comm/executable name matches a known miner binary.
func IsKnownMinerBinary(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" {
		return false
	}
	for _, m := range knownMinerNames {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

// feedNvidiaStreamLine accumulates CSV lines from `nvidia-smi -l` into per-poll snapshots.
// When a new cycle begins (index "0" repeats) or expectedCount lines are collected,
// completed holds the finished snapshot and nextBatch holds any carried-over line.
func feedNvidiaStreamLine(batch []string, line string, expectedCount int) (completed []string, nextBatch []string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil, batch
	}
	idxStr, _, _ := strings.Cut(trimmed, ",")
	idxStr = strings.TrimSpace(idxStr)
	if len(batch) > 0 && idxStr == "0" {
		return batch, []string{trimmed}
	}
	batch = append(batch, trimmed)
	if expectedCount > 0 && len(batch) >= expectedCount {
		return batch, nil
	}
	return nil, batch
}
