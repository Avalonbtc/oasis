//go:build linux

package agent

import (
	"bufio"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

type raplSample struct {
	energyUJ   uint64
	maxRangeUJ uint64
	at         time.Time
}

type raplDomainCache struct {
	dir        string
	index      int
	maxRangeUJ uint64
}

type amdCardCache struct {
	cardName        string
	devDir          string
	hwmonDir        string
	memTempFile     string
	busID           string
	subVendorRaw    string
	model           string
	vbios           string
	memVendorRaw    string
	memType         string
	vramTotalBRaw   string
	pwmMax          string
	powerCapMinRaw  string
	powerCapDefRaw  string
	powerCapMaxRaw  string
}

type linuxSysCollector struct {
	mu               sync.Mutex
	prevCPU          CPUStatSample
	prevRAPL         map[int]raplSample
	bootID           string
	staticLoaded     bool
	amdMemCache      map[string][2]string
	amdModelCache    map[string]string
	amdDriverVer     string
	amdCardsLoaded   bool
	amdCards         []amdCardCache
	cpuTempOnce      sync.Once
	cpuTempPath      string
	raplOnce         sync.Once
	raplDomains      []raplDomainCache
	nvidiaOnce       sync.Once
	nvidiaBin        string
	legacyNvidiaSMI  atomic.Bool
	stdbufOnce       sync.Once
	stdbufBin        string
	stopCh           chan struct{}
	stopOnce         sync.Once
	nvStreamMu       sync.Mutex
	nvStreamGPUs     []protocol.GPUMetrics
	nvStreamAt       time.Time
	nvStreamRunning  bool
	nvStreamFailAt   time.Time
	nvDriverVer      string
	nvDriverChecked  bool
	nvSubVendorByBus map[string]string
	nvStreamCmd      *exec.Cmd
	lastMetrics      protocol.SystemMetrics
	lastCollectAt    time.Time
	cachedSoftware   []protocol.SoftwareProcess
	lastProcScanAt   time.Time
	cachedAddrs      []string
	lastAddrScanAt   time.Time
}

func newSysCollector() SysCollector {
	bid := readBootID()
	return &linuxSysCollector{
		bootID:           bid,
		prevRAPL:         make(map[int]raplSample),
		amdMemCache:      make(map[string][2]string),
		amdModelCache:    make(map[string]string),
		stopCh:           make(chan struct{}),
		nvSubVendorByBus: make(map[string]string),
	}
}

func (c *linuxSysCollector) Close() {
	c.stopOnce.Do(func() {
		if c.stopCh != nil {
			close(c.stopCh)
		}
		c.nvStreamMu.Lock()
		cmd := c.nvStreamCmd
		c.nvStreamCmd = nil
		c.nvStreamMu.Unlock()
		if cmd != nil {
			killProcessGroup(cmd)
		}
	})
}

func (c *linuxSysCollector) cachedIPv4Addresses() []string {
	c.mu.Lock()
	if !c.lastAddrScanAt.IsZero() && time.Since(c.lastAddrScanAt) < 30*time.Second {
		addrs := c.cachedAddrs
		c.mu.Unlock()
		return addrs
	}
	c.mu.Unlock()

	addrs := localIPv4Addresses()
	c.mu.Lock()
	c.cachedAddrs = addrs
	c.lastAddrScanAt = time.Now()
	c.mu.Unlock()
	return addrs
}

func (c *linuxSysCollector) ensureStaticGPUCaches() {
	c.mu.Lock()
	if c.staticLoaded {
		c.mu.Unlock()
		return
	}
	c.staticLoaded = true
	c.mu.Unlock()

	drv := readTrimmed("/sys/module/amdgpu/version")
	if drv == "" {
		if bin, err := exec.LookPath("modinfo"); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if out, err := exec.CommandContext(ctx, bin, "-F", "version", "amdgpu").Output(); err == nil {
				drv = strings.TrimSpace(string(out))
			}
			cancel()
		}
	}

	memCache := make(map[string][2]string)
	if bin, err := exec.LookPath("amdmeminfo"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if out, err := exec.CommandContext(ctx, bin).Output(); err == nil {
			memCache = ParseAMDMemInfoOutput(string(out))
		}
		cancel()
	}

	c.mu.Lock()
	c.amdDriverVer = drv
	c.amdMemCache = memCache
	c.mu.Unlock()
}

func (c *linuxSysCollector) lookupAMDModel(busID string) string {
	norm := NormalizePCIBusID(busID)
	if norm == "" {
		return ""
	}
	c.mu.Lock()
	if model, ok := c.amdModelCache[norm]; ok {
		c.mu.Unlock()
		return model
	}
	c.mu.Unlock()

	var model string
	if bin, err := exec.LookPath("lspci"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if out, err := exec.CommandContext(ctx, bin, "-s", busID, "-mm").Output(); err == nil {
			model = parseLSPCIModelMM(string(out))
		}
		cancel()
	}

	c.mu.Lock()
	c.amdModelCache[norm] = model
	c.mu.Unlock()
	return model
}

func parseLSPCIModelMM(line string) string {
	// lspci -mm emits quoted fields: Slot "Class" "Vendor" "Device" ...
	var parts []string
	cur := strings.TrimSpace(line)
	for {
		start := strings.IndexByte(cur, '"')
		if start < 0 {
			break
		}
		rest := cur[start+1:]
		end := strings.IndexByte(rest, '"')
		if end < 0 {
			break
		}
		parts = append(parts, rest[:end])
		cur = rest[end+1:]
	}
	if len(parts) >= 3 && strings.TrimSpace(parts[2]) != "" {
		return strings.TrimSpace(parts[2])
	}
	return ""
}

func (c *linuxSysCollector) BootID() string { return c.bootID }

func (c *linuxSysCollector) UptimeSec() float64 {
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	return v
}

func (c *linuxSysCollector) Hardware() *protocol.HardwareInfo {
	hostname, _ := os.Hostname()
	var kernel string
	if raw, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		kernel = strings.TrimSpace(string(raw))
	}
	osName := runtime.GOOS
	if raw, err := os.ReadFile("/etc/os-release"); err == nil {
		if parsed := ParseOSRelease(string(raw)); parsed != "" {
			osName = parsed
		}
	}
	cpuInfo := protocol.CPUInfo{LogicalCPUs: runtime.NumCPU()}
	if raw, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		parsed := ParseCPUInfo(string(raw))
		if parsed.LogicalCPUs == 0 {
			parsed.LogicalCPUs = runtime.NumCPU()
		}
		cpuInfo = parsed
	}
	var memTotal *uint64
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		memTotal, _ = ParseMemInfo(string(raw))
	}
	board := strings.TrimSpace(readTrimmed("/sys/class/dmi/id/board_vendor") + " " + readTrimmed("/sys/class/dmi/id/board_name"))
	biosVer := readTrimmed("/sys/class/dmi/id/bios_version")
	biosDate := readTrimmed("/sys/class/dmi/id/bios_date")
	bios := strings.TrimSpace(biosVer)
	if bios != "" && biosDate != "" {
		bios = bios + " (" + biosDate + ")"
	}

	hw := &protocol.HardwareInfo{
		Hostname: hostname,
		OS:       osName,
		Kernel:   kernel,
		Arch:     runtime.GOARCH,
		Board:    board,
		BIOS:     bios,
		CPU:      &cpuInfo,
		MemoryB:  memTotal,
		NICs:     collectNICs(),
		Disks:    collectDisks(),
	}
	nvGPUs, nvDrv := c.collectNvidiaGPUs()
	amdGPUs, amdDrv := collectAMDGPUs(c)
	drivers := make(map[string]string)
	if nvDrv != "" {
		drivers["nvidia"] = nvDrv
	}
	if amdDrv != "" {
		drivers["amd"] = amdDrv
	}
	if len(drivers) > 0 {
		hw.GPUDrivers = drivers
	}
	for _, g := range append(nvGPUs, amdGPUs...) {
		hw.GPUs = append(hw.GPUs, protocol.GPUInfo{
			ID:            g.ID,
			Bus:           g.Bus,
			BusID:         g.BusID,
			Vendor:        g.Vendor,
			SubVendor:     g.SubVendor,
			Model:         g.Model,
			VRAMMB:        g.VRAMMB,
			VBIOS:         g.VBIOS,
			MemType:       g.MemType,
			MemVendor:     g.MemVendor,
			PowerMinW:     g.PowerMinW,
			PowerDefaultW: g.PowerDefaultW,
			PowerMaxW:     g.PowerMaxW,
		})
	}
	return hw
}

func (c *linuxSysCollector) Collect() protocol.SystemMetrics {
	c.mu.Lock()
	if !c.lastCollectAt.IsZero() && time.Since(c.lastCollectAt) < 2*time.Second {
		cached := c.lastMetrics
		c.mu.Unlock()
		return cached
	}
	c.mu.Unlock()

	up := c.UptimeSec()
	m := protocol.SystemMetrics{
		UptimeSec:   &up,
		LogicalCPUs: runtime.NumCPU(),
		Addresses:   c.cachedIPv4Addresses(),
		CPUTempC:    c.collectCPUTemp(),
	}

	if raw, err := os.ReadFile("/proc/stat"); err == nil {
		if sample, ok := ParseProcStat(string(raw), c.bootID); ok {
			c.mu.Lock()
			m.CPUPct = ComputeCPUPercent(c.prevCPU, sample)
			c.prevCPU = sample
			c.mu.Unlock()
		}
	}
	if pkgs, total := c.collectRAPLPower(); len(pkgs) > 0 {
		m.CPUPackages = pkgs
		m.CPUPowerW = total
	}
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		m.MemoryTotalB, m.MemoryUsedB = ParseMemInfo(string(raw))
	}
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		m.Load = ParseLoadAvg(string(raw))
	}

	nvGPUs, nvDrv := c.collectNvidiaGPUs()
	amdGPUs, amdDrv := collectAMDGPUs(c)
	var gpus []protocol.GPUMetrics
	gpus = append(gpus, nvGPUs...)
	gpus = append(gpus, amdGPUs...)
	if len(gpus) > 0 {
		m.GPUs = gpus
	}
	drivers := make(map[string]string)
	if nvDrv != "" {
		drivers["nvidia"] = nvDrv
	}
	if amdDrv != "" {
		drivers["amd"] = amdDrv
	}
	if len(drivers) > 0 {
		m.GPUDrivers = drivers
	}

	// Throttle expensive full /proc scan to every 30s.
	c.mu.Lock()
	needProcScan := c.lastProcScanAt.IsZero() || time.Since(c.lastProcScanAt) >= 30*time.Second
	sw := c.cachedSoftware
	c.mu.Unlock()
	if needProcScan {
		sw = discoverMinerProcesses()
		c.mu.Lock()
		c.cachedSoftware = sw
		c.lastProcScanAt = time.Now()
		c.mu.Unlock()
	}
	if len(sw) > 0 {
		m.Software = sw
	}

	c.mu.Lock()
	c.lastMetrics = m
	c.lastCollectAt = time.Now()
	c.mu.Unlock()
	return m
}

func (c *linuxSysCollector) ensureRAPLDomains() []raplDomainCache {
	c.raplOnce.Do(func() {
		entries, err := filepath.Glob("/sys/class/powercap/intel-rapl:*")
		if err != nil {
			return
		}
		for _, dir := range entries {
			base := filepath.Base(dir)
			// Only top-level package domains (e.g. intel-rapl:0), skip subdomains like intel-rapl:0:0.
			if strings.Count(base, ":") != 1 {
				continue
			}
			idxStr := strings.TrimPrefix(base, "intel-rapl:")
			idx, err := strconv.Atoi(idxStr)
			if err != nil {
				continue
			}
			var maxUJ uint64
			if maxRaw, err := os.ReadFile(filepath.Join(dir, "max_energy_range_uj")); err == nil {
				maxUJ, _ = strconv.ParseUint(strings.TrimSpace(string(maxRaw)), 10, 64)
			}
			c.raplDomains = append(c.raplDomains, raplDomainCache{
				dir:        dir,
				index:      idx,
				maxRangeUJ: maxUJ,
			})
		}
	})
	return c.raplDomains
}

func (c *linuxSysCollector) collectRAPLPower() ([]protocol.PackagePower, *float64) {
	domains := c.ensureRAPLDomains()
	if len(domains) == 0 {
		return nil, nil
	}
	now := time.Now()
	var pkgs []protocol.PackagePower
	var total float64
	hasTotal := false

	c.mu.Lock()
	defer c.mu.Unlock()

	for _, dom := range domains {
		energyRaw, err := os.ReadFile(filepath.Join(dom.dir, "energy_uj"))
		if err != nil {
			continue
		}
		curUJ, err := strconv.ParseUint(strings.TrimSpace(string(energyRaw)), 10, 64)
		if err != nil {
			continue
		}

		var pw *float64
		if prev, ok := c.prevRAPL[dom.index]; ok {
			pw = ComputeRAPLPowerW(prev.energyUJ, curUJ, dom.maxRangeUJ, now.Sub(prev.at))
		}
		c.prevRAPL[dom.index] = raplSample{energyUJ: curUJ, maxRangeUJ: dom.maxRangeUJ, at: now}
		pkgs = append(pkgs, protocol.PackagePower{Index: dom.index, PowerW: pw})
		if pw != nil {
			total += *pw
			hasTotal = true
		}
	}
	if !hasTotal {
		return pkgs, nil
	}
	return pkgs, &total
}

func findPreferredCPUTempPath() string {
	// Prefer coretemp / k10temp / zenpower hwmon sensors and match package/Tctl/Tdie labels.
	hwmons, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, dir := range hwmons {
		name := readTrimmed(filepath.Join(dir, "name"))
		if name != "coretemp" && name != "k10temp" && name != "zenpower" {
			continue
		}
		temps, _ := filepath.Glob(filepath.Join(dir, "temp*_input"))
		var first string
		for _, tf := range temps {
			if first == "" {
				first = tf
			}
			labelPath := strings.TrimSuffix(tf, "_input") + "_label"
			label := strings.ToLower(readTrimmed(labelPath))
			if strings.Contains(label, "package id 0") || label == "tctl" || label == "tdie" {
				return tf
			}
		}
		if first != "" {
			return first
		}
	}
	// Fallback to thermal_zone*.
	zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*/temp")
	if len(zones) > 0 {
		return zones[0]
	}
	return ""
}

func (c *linuxSysCollector) collectCPUTemp() *float64 {
	c.cpuTempOnce.Do(func() {
		c.cpuTempPath = findPreferredCPUTempPath()
	})
	if c.cpuTempPath == "" {
		return nil
	}
	raw, err := os.ReadFile(c.cpuTempPath)
	if err != nil {
		return nil
	}
	return ParseMillidegreeC(string(raw))
}

func (c *linuxSysCollector) ensureAMDCards() ([]amdCardCache, string) {
	c.ensureStaticGPUCaches()
	c.mu.Lock()
	if c.amdCardsLoaded {
		cards := c.amdCards
		drv := c.amdDriverVer
		c.mu.Unlock()
		return cards, drv
	}
	drv := c.amdDriverVer
	memCache := c.amdMemCache
	c.mu.Unlock()

	cardPaths, _ := filepath.Glob("/sys/class/drm/card*/device")
	var discovered []amdCardCache
	for _, devDir := range cardPaths {
		vendorRaw, err := os.ReadFile(filepath.Join(devDir, "vendor"))
		if err != nil || strings.TrimSpace(strings.ToLower(string(vendorRaw))) != "0x1002" {
			continue
		}
		cardName := filepath.Base(filepath.Dir(devDir))
		var fullBusID string
		if resolved, err := filepath.EvalSymlinks(devDir); err == nil {
			fullBusID = filepath.Base(resolved)
		}
		model := readTrimmed(filepath.Join(devDir, "product_name"))
		if model == "" && fullBusID != "" {
			model = c.lookupAMDModel(fullBusID)
		}
		if model == "" {
			model = "AMD GPU"
		}
		memVendor := readTrimmed(filepath.Join(devDir, "mem_info_vram_vendor"))
		var memType string
		if fullBusID != "" {
			norm := NormalizePCIBusID(fullBusID)
			if info, ok := memCache[norm]; ok {
				if memVendor == "" {
					memVendor = info[0]
				}
				memType = info[1]
			}
		}
		card := amdCardCache{
			cardName:      cardName,
			devDir:        devDir,
			busID:         fullBusID,
			subVendorRaw:  readTrimmed(filepath.Join(devDir, "subsystem_vendor")),
			model:         model,
			vbios:         readTrimmed(filepath.Join(devDir, "vbios_version")),
			memVendorRaw:  memVendor,
			memType:       memType,
			vramTotalBRaw: readTrimmed(filepath.Join(devDir, "mem_info_vram_total")),
		}
		if hwmons, err := filepath.Glob(filepath.Join(devDir, "hwmon", "hwmon*")); err == nil && len(hwmons) > 0 {
			hw := hwmons[0]
			card.hwmonDir = hw
			card.pwmMax = readTrimmed(filepath.Join(hw, "pwm1_max"))
			card.powerCapMinRaw = readTrimmed(filepath.Join(hw, "power1_cap_min"))
			card.powerCapDefRaw = readTrimmed(filepath.Join(hw, "power1_cap_default"))
			card.powerCapMaxRaw = readTrimmed(filepath.Join(hw, "power1_cap_max"))
			// Resolve true VRAM memory temperature via temp*_label (never confuse junction/hotspot temp2_input with VRAM).
			temps, _ := filepath.Glob(filepath.Join(hw, "temp*_input"))
			for _, tf := range temps {
				label := strings.ToLower(readTrimmed(strings.TrimSuffix(tf, "_input") + "_label"))
				if strings.Contains(label, "mem") {
					card.memTempFile = tf
					break
				}
			}
			if card.memTempFile == "" {
				if _, err := os.Stat(filepath.Join(hw, "temp3_input")); err == nil {
					card.memTempFile = filepath.Join(hw, "temp3_input")
				}
			}
		}
		discovered = append(discovered, card)
	}

	c.mu.Lock()
	c.amdCards = discovered
	c.amdCardsLoaded = true
	c.mu.Unlock()
	return discovered, drv
}

func collectAMDGPUs(c *linuxSysCollector) ([]protocol.GPUMetrics, string) {
	if c == nil {
		return nil, ""
	}
	cards, amdDriver := c.ensureAMDCards()
	if len(cards) == 0 {
		return nil, amdDriver
	}
	out := make([]protocol.GPUMetrics, 0, len(cards))
	for _, card := range cards {
		in := AMDGPUInput{
			ID:                 "amd-" + card.cardName,
			BusID:              card.busID,
			SubVendorRaw:       card.subVendorRaw,
			Model:              card.model,
			VBIOS:              card.vbios,
			MemVendorRaw:       card.memVendorRaw,
			MemType:            card.memType,
			CoreClockRaw:       readTrimmed(filepath.Join(card.devDir, "pp_dpm_sclk")),
			MemClockRaw:        readTrimmed(filepath.Join(card.devDir, "pp_dpm_mclk")),
			BusyPctRaw:         readTrimmed(filepath.Join(card.devDir, "gpu_busy_percent")),
			VRAMTotalBRaw:      card.vramTotalBRaw,
			PWMMax:             card.pwmMax,
			PowerCapMinRaw:     card.powerCapMinRaw,
			PowerCapDefaultRaw: card.powerCapDefRaw,
			PowerCapMaxRaw:     card.powerCapMaxRaw,
		}
		if card.hwmonDir != "" {
			in.EdgeTempRaw = readTrimmed(filepath.Join(card.hwmonDir, "temp1_input"))
			if card.memTempFile != "" {
				in.MemTempRaw = readTrimmed(card.memTempFile)
			}
			in.PWM = readTrimmed(filepath.Join(card.hwmonDir, "pwm1"))
			in.PowerAvgRaw = readTrimmed(filepath.Join(card.hwmonDir, "power1_average"))
			if in.PowerAvgRaw == "" {
				in.PowerAvgRaw = readTrimmed(filepath.Join(card.hwmonDir, "power1_input"))
			}
			in.PowerCapRaw = readTrimmed(filepath.Join(card.hwmonDir, "power1_cap"))
		}
		out = append(out, ParseAMDGPUFromSysfs(in))
	}
	return out, amdDriver
}

func collectNICs() []protocol.NICInfo {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []protocol.NICInfo
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		var addr string
		if addrs, err := iface.Addrs(); err == nil {
			for _, a := range addrs {
				if ipNet, ok := a.(*net.IPNet); ok {
					if ip4 := ipNet.IP.To4(); ip4 != nil {
						addr = ip4.String()
						break
					}
				}
			}
		}
		if addr == "" && len(iface.HardwareAddr) == 0 {
			continue
		}
		out = append(out, protocol.NICInfo{
			Name:    iface.Name,
			Address: addr,
			MAC:     iface.HardwareAddr.String(),
		})
	}
	return out
}

func collectDisks() []protocol.DiskInfo {
	raw, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var out []protocol.DiskInfo
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		dev, mount, fstype := fields[0], fields[1], fields[2]
		if !strings.HasPrefix(dev, "/dev/") {
			continue
		}
		if fstype == "squashfs" || fstype == "tmpfs" || fstype == "devtmpfs" || fstype == "overlay" {
			continue
		}
		if _, dup := seen[mount]; dup {
			continue
		}
		var st syscall.Statfs_t
		if err := syscall.Statfs(mount, &st); err != nil {
			continue
		}
		total := st.Blocks * uint64(st.Bsize)
		if total == 0 {
			continue
		}
		free := st.Bavail * uint64(st.Bsize)
		used := uint64(0)
		if total > free {
			used = total - free
		}
		seen[mount] = struct{}{}
		var model string
		if base := BaseBlockDevice(dev); base != "" {
			model = readTrimmed(filepath.Join("/sys/block", base, "device", "model"))
		}
		out = append(out, protocol.DiskInfo{
			Name:   dev,
			Mount:  mount,
			Model:  model,
			TotalB: total,
			UsedB:  used,
		})
	}
	return out
}

func discoverMinerProcesses() []protocol.SoftwareProcess {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []protocol.SoftwareProcess
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		procDir := filepath.Join("/proc", e.Name())
		comm := readTrimmed(filepath.Join(procDir, "comm"))
		if !IsKnownMinerBinary(comm) {
			continue
		}
		cmdlineRaw, _ := os.ReadFile(filepath.Join(procDir, "cmdline"))
		cmdline := strings.TrimSpace(strings.ReplaceAll(string(cmdlineRaw), "\x00", " "))
		statRaw, _ := os.ReadFile(filepath.Join(procDir, "stat"))
		startID := ParseProcStatStartTime(string(statRaw))
		exePath, _ := os.Readlink(filepath.Join(procDir, "exe"))
		if exePath == "" {
			exePath = comm
		}
		out = append(out, protocol.SoftwareProcess{
			PID:              pid,
			Executable:       exePath,
			Cmdline:          cmdline,
			StartIdentity:    startID,
			AdoptionRequired: true,
		})
	}
	return out
}

func processPGID(pid int) int {
	if pid <= 0 {
		return 0
	}
	pgid, err := syscall.Getpgid(pid)
	if err != nil || pgid <= 0 {
		return 0
	}
	return pgid
}

func readTrimmed(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func readBootID() string {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(raw))
}

func findNvidiaSMI() string {
	if bin, err := exec.LookPath("nvidia-smi"); err == nil {
		return bin
	}
	for _, cand := range []string{"/usr/lib/wsl/lib/nvidia-smi", "/usr/bin/nvidia-smi"} {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return ""
}

func (c *linuxSysCollector) cachedNvidiaSMI() string {
	c.nvidiaOnce.Do(func() {
		c.nvidiaBin = findNvidiaSMI()
	})
	return c.nvidiaBin
}

func (c *linuxSysCollector) cachedStdbuf() string {
	c.stdbufOnce.Do(func() {
		if bin, err := exec.LookPath("stdbuf"); err == nil {
			c.stdbufBin = bin
		}
	})
	return c.stdbufBin
}

func (c *linuxSysCollector) hydrateNvidiaMetadata(gpus []protocol.GPUMetrics, parsedDrv string) string {
	c.nvStreamMu.Lock()
	if parsedDrv != "" {
		c.nvDriverVer = parsedDrv
		c.nvDriverChecked = true
	}
	drv := c.nvDriverVer
	needDrvProc := drv == "" && !c.nvDriverChecked
	if needDrvProc {
		c.nvDriverChecked = true
	}
	c.nvStreamMu.Unlock()

	if needDrvProc {
		if raw, err := os.ReadFile("/proc/driver/nvidia/version"); err == nil {
			if pdrv := ParseNvidiaProcDriverVersion(string(raw)); pdrv != "" {
				drv = pdrv
				c.nvStreamMu.Lock()
				c.nvDriverVer = drv
				c.nvStreamMu.Unlock()
			}
		}
	}

	for i := range gpus {
		busID := gpus[i].BusID
		if busID == "" {
			continue
		}
		if gpus[i].SubVendor != "" {
			c.nvStreamMu.Lock()
			c.nvSubVendorByBus[busID] = gpus[i].SubVendor
			c.nvStreamMu.Unlock()
			continue
		}
		c.nvStreamMu.Lock()
		sv, cached := c.nvSubVendorByBus[busID]
		c.nvStreamMu.Unlock()
		if !cached {
			sysBus := busID
			if strings.Count(sysBus, ":") == 1 {
				sysBus = "0000:" + sysBus
			}
			if rawSV := readTrimmed(filepath.Join("/sys/bus/pci/devices", sysBus, "subsystem_vendor")); rawSV != "" {
				sv = LookupPCISubVendor(rawSV)
			}
			c.nvStreamMu.Lock()
			c.nvSubVendorByBus[busID] = sv
			c.nvStreamMu.Unlock()
		}
		gpus[i].SubVendor = sv
	}
	return drv
}

func (c *linuxSysCollector) nvidiaQueryArg() string {
	if c.legacyNvidiaSMI.Load() {
		return "--query-gpu=index,pci.bus_id,name,temperature.gpu,fan.speed,power.draw,power.limit,utilization.gpu,clocks.gr,clocks.mem,memory.total"
	}
	return "--query-gpu=index,pci.bus_id,name,temperature.gpu,temperature.memory,fan.speed,power.draw,power.limit,utilization.gpu,clocks.gr,clocks.mem,memory.total,vbios_version,power.min_limit,power.default_limit,power.max_limit,driver_version,pci.sub_device_id"
}

func (c *linuxSysCollector) collectNvidiaGPUs() ([]protocol.GPUMetrics, string) {
	c.nvStreamMu.Lock()
	if len(c.nvStreamGPUs) > 0 && time.Since(c.nvStreamAt) < 15*time.Second {
		cp := make([]protocol.GPUMetrics, len(c.nvStreamGPUs))
		copy(cp, c.nvStreamGPUs)
		drv := c.nvDriverVer
		c.nvStreamMu.Unlock()
		return cp, drv
	}
	c.nvStreamMu.Unlock()

	gpus, drv := c.collectNvidiaGPUsOnce()
	if len(gpus) > 0 {
		c.maybeStartNvidiaStream(len(gpus))
	}
	return gpus, drv
}

func (c *linuxSysCollector) collectNvidiaGPUsOnce() ([]protocol.GPUMetrics, string) {
	bin := c.cachedNvidiaSMI()
	if bin == "" {
		return nil, ""
	}
	var out []byte
	var err error
	if !c.legacyNvidiaSMI.Load() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, err = exec.CommandContext(ctx, bin,
			"--query-gpu=index,pci.bus_id,name,temperature.gpu,temperature.memory,fan.speed,power.draw,power.limit,utilization.gpu,clocks.gr,clocks.mem,memory.total,vbios_version,power.min_limit,power.default_limit,power.max_limit,driver_version,pci.sub_device_id",
			"--format=csv,noheader,nounits",
		).Output()
		cancel()
		if err != nil {
			// Cache fallback so older drivers never incur double nvidia-smi forks.
			c.legacyNvidiaSMI.Store(true)
		}
	}
	if err != nil || (c.legacyNvidiaSMI.Load() && len(out) == 0) {
		ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
		out, err = exec.CommandContext(ctx2, bin,
			"--query-gpu=index,pci.bus_id,name,temperature.gpu,fan.speed,power.draw,power.limit,utilization.gpu,clocks.gr,clocks.mem,memory.total",
			"--format=csv,noheader,nounits",
		).Output()
		cancel2()
		if err != nil {
			return nil, ""
		}
	}
	gpus, drv := ParseNvidiaSMICSVWithDriver(string(out))
	drv = c.hydrateNvidiaMetadata(gpus, drv)
	return gpus, drv
}

func (c *linuxSysCollector) maybeStartNvidiaStream(gpuCount int) {
	if gpuCount <= 0 {
		return
	}
	bin := c.cachedNvidiaSMI()
	stdbuf := c.cachedStdbuf()
	if bin == "" || stdbuf == "" {
		return
	}
	select {
	case <-c.stopCh:
		return
	default:
	}

	c.nvStreamMu.Lock()
	if c.nvStreamRunning || (!c.nvStreamFailAt.IsZero() && time.Since(c.nvStreamFailAt) < 30*time.Second) {
		c.nvStreamMu.Unlock()
		return
	}
	c.nvStreamRunning = true
	c.nvStreamMu.Unlock()

	go func() {
		defer func() {
			c.nvStreamMu.Lock()
			c.nvStreamCmd = nil
			c.nvStreamRunning = false
			c.nvStreamFailAt = time.Now()
			c.nvStreamMu.Unlock()
		}()

		cmd := exec.Command(stdbuf, "-oL", bin, c.nvidiaQueryArg(), "--format=csv,noheader,nounits", "-l", "5")
		configureProcGroup(cmd)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return
		}
		if err := cmd.Start(); err != nil {
			return
		}
		c.nvStreamMu.Lock()
		c.nvStreamCmd = cmd
		c.nvStreamMu.Unlock()

		done := make(chan struct{})
		defer close(done)
		go func() {
			select {
			case <-c.stopCh:
				killProcessGroup(cmd)
			case <-done:
			}
		}()

		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
		var batch []string
		for scanner.Scan() {
			select {
			case <-c.stopCh:
				return
			default:
			}
			completed, nextBatch := feedNvidiaStreamLine(batch, scanner.Text(), gpuCount)
			batch = nextBatch
			if len(completed) == 0 {
				continue
			}
			gpus, drv := ParseNvidiaSMICSVWithDriver(strings.Join(completed, "\n"))
			if len(gpus) == 0 {
				continue
			}
			drv = c.hydrateNvidiaMetadata(gpus, drv)
			c.nvStreamMu.Lock()
			c.nvStreamGPUs = gpus
			c.nvStreamAt = time.Now()
			if drv != "" {
				c.nvDriverVer = drv
			}
			c.nvStreamMu.Unlock()
		}
		_ = cmd.Wait()
	}()
}

func localIPv4Addresses() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() {
			continue
		}
		if ip4 := ipNet.IP.To4(); ip4 != nil {
			out = append(out, ip4.String())
		}
	}
	return out
}
