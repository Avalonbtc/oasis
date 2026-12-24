package agent

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/pkg/protocol"
	"golang.org/x/sync/errgroup"
)

// SysCollector abstracts OS telemetry collection for cross-platform builds and testing.
type SysCollector interface {
	BootID() string
	UptimeSec() float64
	Hardware() *protocol.HardwareInfo
	Collect() protocol.SystemMetrics
}

type managedInstance struct {
	mu     sync.Mutex
	state  InstanceState
	handle ProcessHandle
	log    *RingLog
}

// Supervisor manages all miner instances with per-instance mutexes (never persisting maintenance=true),
// crash-safe boot recovery, and per-instance panic isolation.
type Supervisor struct {
	dataDir    string
	runDir     string
	runner     ProcessRunner
	downloader *Downloader
	events     *EventLog
	watchdog   *Watchdog
	bootID     string
	logger     *slog.Logger
	mu         sync.RWMutex
	instances  map[string]*managedInstance
	// activeApplySHAs holds package hashes pinned by in-flight memory-locked operations (protects GC).
	activeApplySHAs map[string]int

	metricsMu       sync.Mutex
	cachedMetrics   []protocol.MinerInstanceMetrics
	cachedMetricsAt time.Time
}

// SetRunDir configures the ephemeral tmpfs directory (e.g. /run/oasis) used for hive-custom gpu-stats.json.
func (s *Supervisor) SetRunDir(dir string) {
	s.mu.Lock()
	s.runDir = dir
	s.mu.Unlock()
}

func (s *Supervisor) runHiveDir(instance string) string {
	s.mu.RLock()
	rd := s.runDir
	s.mu.RUnlock()
	if rd != "" {
		return filepath.Join(rd, "hive", instance)
	}
	return filepath.Join(s.dataDir, "instances", instance, "hive-root", "run-hive")
}

func (s *Supervisor) invalidateMetricsCache() {
	s.metricsMu.Lock()
	s.cachedMetricsAt = time.Time{}
	s.metricsMu.Unlock()
}

// SetDownloader attaches a pure-Go package downloader used by ApplyDeployment.
func (s *Supervisor) SetDownloader(dl *Downloader) {
	s.mu.Lock()
	s.downloader = dl
	s.mu.Unlock()
}

// NewSupervisor constructs a Supervisor.
func NewSupervisor(dataDir, bootID string, runner ProcessRunner, events *EventLog, watchdog *Watchdog, logger *slog.Logger) *Supervisor {
	if logger == nil {
		logger = slog.Default()
	}
	if watchdog != nil && dataDir != "" {
		watchdog.SetRebootStatePath(filepath.Join(dataDir, "last_host_reboot"))
	}
	return &Supervisor{
		dataDir:         dataDir,
		runner:          runner,
		events:          events,
		watchdog:        watchdog,
		bootID:          bootID,
		logger:          logger,
		instances:       make(map[string]*managedInstance),
		activeApplySHAs: make(map[string]int),
	}
}

// Recover runs crash-safe boot recovery across all instances, isolating errors/panics per instance.
func (s *Supervisor) Recover(ctx context.Context) {
	// 1. Clean leftover .part files in cache directory.
	cacheDir := filepath.Join(s.dataDir, "cache")
	if entries, err := os.ReadDir(cacheDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".part") {
				_ = os.Remove(filepath.Join(cacheDir, e.Name()))
			}
		}
	}

	// 2. Recover each instance independently.
	instRoot := filepath.Join(s.dataDir, "instances")
	entries, err := os.ReadDir(instRoot)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		// Clean leftover unpack-* temp directories left behind by power loss mid-extract.
		verDir := filepath.Join(instRoot, name, "versions")
		if vers, verr := os.ReadDir(verDir); verr == nil {
			for _, v := range vers {
				if v.IsDir() && strings.HasPrefix(v.Name(), "unpack-") {
					_ = os.RemoveAll(filepath.Join(verDir, v.Name()))
				}
			}
		}
		s.recoverOne(ctx, name)
	}
}

func (s *Supervisor) recoverOne(ctx context.Context, name string) {
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("instance recovery panic isolated", "instance", name, "panic", r)
		}
	}()

	inst := s.ensureInstance(name)
	inst.mu.Lock()
	defer inst.mu.Unlock()

	// Roll back mid-switch crashes to the previous known-good version and clear switching bookkeeping.
	if inst.state.Phase == domain.InstancePhaseSwitching || inst.state.Switching {
		if inst.state.PrevCommand != "" {
			inst.state.RestorePrev()
		}
		inst.state.ClearSwitching()
		inst.state.Phase = domain.InstancePhaseStopped
		_ = inst.state.Save(s.dataDir)
	}

	// Try to adopt an already-alive miner process (e.g., after zero-downtime agent self-upgrade).
	if inst.state.PID > 0 {
		if h, ok := s.runner.Adopt(inst.state.PID, inst.state.PGID, inst.state.StartTimeTicks); ok {
			inst.handle = h
			if inst.state.Phase != domain.InstancePhaseRunning {
				inst.state.Phase = domain.InstancePhaseRunning
				_ = inst.state.Save(s.dataDir)
			}
			s.watchdog.NotifyStart(name)
			go s.watchExit(inst, h)
			s.logger.Info("adopted running miner instance", "instance", name, "pid", h.PID())
			return
		}
		inst.state.PID = 0
		inst.state.PGID = 0
		inst.state.StartTimeTicks = 0
		if inst.state.Phase == domain.InstancePhaseRunning || inst.state.Phase == domain.InstancePhaseStarting || inst.state.Phase == domain.InstancePhaseStopping {
			inst.state.Phase = domain.InstancePhaseStopped
		}
		_ = inst.state.Save(s.dataDir)
	}

	// Start Desired==running && Phase!=faulted instances.
	if inst.state.Desired == domain.InstanceDesiredRunning && inst.state.Phase != domain.InstancePhaseFaulted && inst.state.Command != "" {
		if err := s.startLocked(ctx, inst); err != nil {
			s.logger.Warn("failed to auto-start instance on recovery", "instance", name, "err", err)
		}
	}
}

func (s *Supervisor) ensureInstance(name string) *managedInstance {
	s.mu.Lock()
	defer s.mu.Unlock()
	if inst, ok := s.instances[name]; ok {
		return inst
	}
	st, _, _ := LoadInstanceState(s.dataDir, name)
	rl, _ := NewRingLog(filepath.Join(s.dataDir, "instances", name, "logs"), DefaultRingLogCap, DefaultLogRotateBytes)
	inst := &managedInstance{
		state: st,
		log:   rl,
	}
	s.instances[name] = inst
	return inst
}

// StartInstance sets Desired=running and launches the miner process under the per-instance mutex.
func (s *Supervisor) StartInstance(ctx context.Context, name string) error {
	inst := s.ensureInstance(name)
	inst.mu.Lock()
	defer inst.mu.Unlock()
	inst.state.Desired = domain.InstanceDesiredRunning
	return s.startLocked(ctx, inst)
}

func (s *Supervisor) startLocked(ctx context.Context, inst *managedInstance) error {
	if inst.handle != nil {
		return nil
	}
	if inst.state.Command == "" {
		return fmt.Errorf("instance %s has no configured command", inst.state.Instance)
	}
	if inst.state.Phase == domain.InstancePhaseStopped || inst.state.Phase == domain.InstancePhaseFaulted {
		_ = inst.state.Transition(domain.InstancePhaseStarting)
	}
	inst.state.LastError = ""
	if err := inst.state.Save(s.dataDir); err != nil {
		return err
	}

	h, err := s.runner.Start(ctx, LaunchSpec{
		Command: inst.state.Command,
		Args:    inst.state.Args,
		WorkDir: inst.state.WorkDir,
		Env:     inst.state.Env,
		Stdout:  inst.log,
	})
	if err != nil {
		inst.state.LastError = err.Error()
		_ = inst.state.Transition(domain.InstancePhaseFaulted)
		_ = inst.state.Save(s.dataDir)
		s.emit("error", "miner.start_failed", inst.state.Instance, map[string]any{"error": err.Error()})
		return err
	}

	inst.handle = h
	inst.state.PID = h.PID()
	inst.state.PGID = h.PGID()
	inst.state.StartTimeTicks = h.StartTimeTicks()
	_ = inst.state.Transition(domain.InstancePhaseRunning)
	_ = inst.state.Save(s.dataDir)
	s.invalidateMetricsCache()
	s.watchdog.NotifyStart(inst.state.Instance)
	s.emit("success", "miner.started", inst.state.Instance, map[string]any{"pid": h.PID()})
	go s.watchExit(inst, h)
	return nil
}

// StopInstance persists Desired=stopped, synchronously stops the process group, and clears PID.
func (s *Supervisor) StopInstance(ctx context.Context, name string) error {
	inst := s.ensureInstance(name)
	inst.mu.Lock()
	defer inst.mu.Unlock()
	inst.state.Desired = domain.InstanceDesiredStopped
	return s.stopLocked(ctx, inst)
}

func (s *Supervisor) stopLocked(ctx context.Context, inst *managedInstance) error {
	if inst.state.Phase != domain.InstancePhaseStopped && inst.state.Phase != domain.InstancePhaseStopping {
		_ = inst.state.Transition(domain.InstancePhaseStopping)
		_ = inst.state.Save(s.dataDir)
	}
	h := inst.handle
	if h != nil {
		_ = s.runner.Stop(ctx, h)
		inst.handle = nil
	}
	inst.state.PID = 0
	inst.state.PGID = 0
	inst.state.StartTimeTicks = 0
	inst.state.ClearSwitching()
	_ = inst.state.Transition(domain.InstancePhaseStopped)
	if err := inst.state.Save(s.dataDir); err != nil {
		return err
	}
	s.invalidateMetricsCache()
	s.emit("info", "miner.stopped", inst.state.Instance, nil)
	return nil
}

// RestartInstance restarts an instance under the in-memory mutex ONLY (never persists maintenance=true).
func (s *Supervisor) RestartInstance(ctx context.Context, name string) error {
	inst := s.ensureInstance(name)
	inst.mu.Lock()
	defer inst.mu.Unlock()
	inst.state.Desired = domain.InstanceDesiredRunning
	if err := s.stopLocked(ctx, inst); err != nil {
		return err
	}
	return s.startLocked(ctx, inst)
}

func (s *Supervisor) watchExit(inst *managedInstance, h ProcessHandle) {
	err := <-h.Done()
	inst.mu.Lock()
	defer inst.mu.Unlock()
	if inst.handle != h {
		return
	}
	inst.handle = nil
	inst.state.PID = 0
	inst.state.PGID = 0
	inst.state.StartTimeTicks = 0
	if inst.state.Desired == domain.InstanceDesiredRunning && inst.state.Phase == domain.InstancePhaseRunning {
		if err != nil {
			inst.state.LastError = err.Error()
		}
		inst.state.Phase = domain.InstancePhaseStopped
		_ = inst.state.Save(s.dataDir)
		s.emit("warning", "miner.exited", inst.state.Instance, map[string]any{"unexpected": true})
	}
}

// RollbackFromSwitching safely clears switching bookkeeping through the state machine helper.
func (s *Supervisor) RollbackFromSwitching(name string, hadPrevious bool) error {
	inst := s.ensureInstance(name)
	inst.mu.Lock()
	defer inst.mu.Unlock()
	inst.state.ClearSwitching()
	target := domain.InstancePhaseStopped
	if hadPrevious {
		target = domain.InstancePhaseRunning
	}
	if inst.state.Phase == domain.InstancePhaseSwitching {
		if err := inst.state.Transition(target); err != nil {
			return err
		}
	} else {
		inst.state.Phase = target
	}
	return inst.state.Save(s.dataDir)
}

// InstanceStates returns summaries for HelloPayload.
func (s *Supervisor) InstanceStates() []protocol.InstanceState {
	s.mu.RLock()
	insts := make([]*managedInstance, 0, len(s.instances))
	for _, i := range s.instances {
		insts = append(insts, i)
	}
	s.mu.RUnlock()

	out := make([]protocol.InstanceState, 0, len(insts))
	for _, inst := range insts {
		inst.mu.Lock()
		out = append(out, protocol.InstanceState{
			Instance:       inst.state.Instance,
			Desired:        string(inst.state.Desired),
			Phase:          string(inst.state.Phase),
			ProcessAlive:   inst.handle != nil,
			PID:            inst.state.PID,
			SheetID:        inst.state.SheetID,
			MinerName:      inst.state.MinerName,
			PackageVersion: inst.state.PackageVersion,
		})
		inst.mu.Unlock()
	}
	return out
}

// ManagedProcessGroups returns pgid -> instance name for all live managed instances.
func (s *Supervisor) ManagedProcessGroups() map[int]string {
	s.mu.RLock()
	insts := make([]*managedInstance, 0, len(s.instances))
	for _, i := range s.instances {
		insts = append(insts, i)
	}
	s.mu.RUnlock()

	out := make(map[int]string)
	for _, inst := range insts {
		inst.mu.Lock()
		if inst.handle != nil && inst.state.PGID > 0 {
			out[inst.state.PGID] = inst.state.Instance
		}
		inst.mu.Unlock()
	}
	return out
}

// UpdateHiveGPUStats writes /run/hive/gpu-stats.json inside every active hive-custom instance's
// virtual HiveOS directory so custom h-stats.sh scripts see fresh GPU temperatures, fans, power, and bus IDs.
func (s *Supervisor) UpdateHiveGPUStats(gpus []protocol.GPUMetrics) {
	s.mu.RLock()
	insts := make([]*managedInstance, 0, len(s.instances))
	for _, i := range s.instances {
		insts = append(insts, i)
	}
	s.mu.RUnlock()

	for _, inst := range insts {
		inst.mu.Lock()
		isHive := inst.state.Adapter == "hive-custom"
		name := inst.state.Instance
		inst.mu.Unlock()
		if !isHive {
			continue
		}
		path := filepath.Join(s.runHiveDir(name), "gpu-stats.json")
		if _, err := os.Stat(filepath.Dir(path)); err == nil {
			_ = WriteHiveGPUStatsFile(path, gpus)
		} else {
			// Fallback to legacy persistent path if an older instance didn't migrate yet.
			legacy := filepath.Join(s.dataDir, "instances", name, "hive-root", "run-hive", "gpu-stats.json")
			if _, lerr := os.Stat(filepath.Dir(legacy)); lerr == nil {
				_ = WriteHiveGPUStatsFile(legacy, gpus)
			}
		}
	}
}

// CollectMetrics returns current telemetry metrics (including live local miner stats)
// for all managed instances. Polls alive instances concurrently and caches briefly so
// the watchdog loop shares telemetry polls without double-forking stats scripts.
func (s *Supervisor) CollectMetrics(ctx context.Context) []protocol.MinerInstanceMetrics {
	s.metricsMu.Lock()
	if !s.cachedMetricsAt.IsZero() && time.Since(s.cachedMetricsAt) < 4*time.Second {
		cp := make([]protocol.MinerInstanceMetrics, len(s.cachedMetrics))
		copy(cp, s.cachedMetrics)
		s.metricsMu.Unlock()
		return cp
	}
	s.metricsMu.Unlock()

	s.mu.RLock()
	insts := make([]*managedInstance, 0, len(s.instances))
	for _, i := range s.instances {
		insts = append(insts, i)
	}
	s.mu.RUnlock()

	out := make([]protocol.MinerInstanceMetrics, len(insts))
	type job struct {
		idx   int
		st    InstanceState
		alive bool
	}
	jobs := make([]job, len(insts))
	for idx, inst := range insts {
		inst.mu.Lock()
		jobs[idx] = job{idx: idx, st: inst.state, alive: inst.handle != nil}
		inst.mu.Unlock()
	}

	pollOne := func(j job) {
		var stats *protocol.MinerStats
		var statErr string
		if j.alive && j.st.Adapter != "" {
			if polled, err := PollInstanceStats(ctx, j.st); err != nil {
				statErr = err.Error()
			} else {
				stats = polled
			}
		} else {
			statErr = j.st.LastError
		}
		out[j.idx] = protocol.MinerInstanceMetrics{
			Instance:       j.st.Instance,
			BootID:         s.bootID,
			SampleAgeMS:    0,
			Desired:        string(j.st.Desired),
			Phase:          string(j.st.Phase),
			ProcessAlive:   j.alive,
			SheetID:        j.st.SheetID,
			SheetName:      j.st.SheetName,
			MinerName:      j.st.MinerName,
			PackageVersion: j.st.PackageVersion,
			ConfiguredCoin: j.st.ConfiguredCoin,
			ConfiguredAlgo: j.st.ConfiguredAlgo,
			Pool:           j.st.Pool,
			Stats:          stats,
			Error:          statErr,
		}
	}

	if len(jobs) <= 1 {
		for _, j := range jobs {
			pollOne(j)
		}
	} else {
		g, _ := errgroup.WithContext(ctx)
		g.SetLimit(4)
		for _, j := range jobs {
			jj := j
			g.Go(func() error {
				pollOne(jj)
				return nil
			})
		}
		_ = g.Wait()
	}

	s.metricsMu.Lock()
	s.cachedMetrics = make([]protocol.MinerInstanceMetrics, len(out))
	copy(s.cachedMetrics, out)
	s.cachedMetricsAt = time.Now()
	s.metricsMu.Unlock()
	return out
}

// RunWatchdogLoop evaluates Watchdog policy periodically and executes restart, fault, or host reboot.
func (s *Supervisor) RunWatchdogLoop(ctx context.Context, interval time.Duration, rebootFn func()) {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.EvaluateWatchdogOnce(ctx, rebootFn)
		}
	}
}

// EvaluateWatchdogOnce runs one watchdog evaluation pass across all managed instances.
func (s *Supervisor) EvaluateWatchdogOnce(ctx context.Context, rebootFn func()) {
	if s.watchdog == nil {
		return
	}
	metrics := s.CollectMetrics(ctx)
	for _, m := range metrics {
		switch s.watchdog.Evaluate(m) {
		case WatchdogRestart:
			s.emit("warning", "miner.watchdog_restart", m.Instance, map[string]any{"phase": m.Phase})
			_ = s.RestartInstance(ctx, m.Instance)
		case WatchdogFault:
			inst := s.ensureInstance(m.Instance)
			inst.mu.Lock()
			if inst.state.Phase != domain.InstancePhaseFaulted {
				inst.state.Phase = domain.InstancePhaseFaulted
				inst.state.LastError = "watchdog exhausted restart budget"
				_ = inst.state.Save(s.dataDir)
			}
			inst.mu.Unlock()
			s.emit("error", "miner.faulted", m.Instance, map[string]any{"reason": "watchdog_exhausted"})
		case WatchdogHostReboot:
			s.emit("error", "host.watchdog_reboot", m.Instance, nil)
			if rebootFn != nil {
				rebootFn()
			}
		}
	}
}

// AttachInstance subscribes to an instance's live log ring buffer and exposes PTY stdin writing.
func (s *Supervisor) AttachInstance(name string) (snapshot string, ch <-chan string, unsub func(), writeFn func([]byte) error, err error) {
	s.mu.RLock()
	inst := s.instances[name]
	s.mu.RUnlock()
	if inst == nil {
		return "", nil, nil, nil, fmt.Errorf("instance %q not found", name)
	}
	inst.mu.Lock()
	rl := inst.log
	h := inst.handle
	inst.mu.Unlock()
	if rl != nil {
		snapshot = rl.Snapshot()
		ch, unsub = rl.Subscribe()
	}
	writeFn = func(data []byte) error {
		if h == nil {
			return fmt.Errorf("instance %q is not running", name)
		}
		return h.WriteInput(data)
	}
	return snapshot, ch, unsub, writeFn, nil
}

// GetLog returns the RingLog for an instance if managed.
func (s *Supervisor) GetLog(name string) *RingLog {
	s.mu.RLock()
	inst := s.instances[name]
	s.mu.RUnlock()
	if inst == nil {
		return nil
	}
	return inst.log
}

// InstanceLogFallback returns live telemetry status lines for adopted or detached-PTY
// instances so log views are never blank when stdout is unavailable after zero-downtime
// adoption or agent self-upgrade.
func (s *Supervisor) InstanceLogFallback(ctx context.Context, name string, hasRingOutput bool) string {
	s.mu.RLock()
	inst := s.instances[name]
	s.mu.RUnlock()
	if inst == nil {
		return ""
	}
	inst.mu.Lock()
	h := inst.handle
	stCopy := inst.state
	inst.mu.Unlock()
	if h == nil {
		return ""
	}
	detached := isDetachedHandle(h)
	if hasRingOutput && !detached {
		return ""
	}

	var stats *protocol.MinerStats
	if stCopy.Adapter != "" {
		if polled, err := PollInstanceStats(ctx, stCopy); err == nil {
			stats = polled
		}
	}

	var b strings.Builder
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	if !hasRingOutput {
		fmt.Fprintf(&b, "[%s]  oasis    实例 %s 为零停机纳管进程 (PID %d)，当前未挂载 PTY 标准输出。\n", nowStr, stCopy.Instance, stCopy.PID)
	} else {
		fmt.Fprintf(&b, "[%s]  oasis    Agent 热升级后进程持续运行 (PID %d)，以下为实时 API 采样状态：\n", nowStr, stCopy.PID)
	}
	minerLabel := stCopy.MinerName
	if minerLabel == "" {
		minerLabel = stCopy.Adapter
	}
	ver := ""
	algo := stCopy.ConfiguredAlgo
	hrText := "n/a"
	shares := "n/a"
	upText := "n/a"
	if stats != nil {
		if stats.Version != "" {
			ver = " " + stats.Version
		}
		if stats.Algorithm != "" {
			algo = stats.Algorithm
		}
		if stats.HashrateHS != nil {
			if *stats.HashrateHS >= 1_000_000 {
				hrText = fmt.Sprintf("%.2f MH/s", *stats.HashrateHS/1_000_000)
			} else if *stats.HashrateHS >= 1_000 {
				hrText = fmt.Sprintf("%.2f kH/s", *stats.HashrateHS/1_000)
			} else {
				hrText = fmt.Sprintf("%.1f H/s", *stats.HashrateHS)
			}
		}
		if stats.Accepted != nil || stats.Rejected != nil {
			var acc, rej int64
			if stats.Accepted != nil {
				acc = *stats.Accepted
			}
			if stats.Rejected != nil {
				rej = *stats.Rejected
			}
			shares = fmt.Sprintf("%d/%d", acc, rej)
		}
		if stats.UptimeSec != nil {
			sec := int64(*stats.UptimeSec)
			d := sec / 86400
			hh := (sec % 86400) / 3600
			mm := (sec % 3600) / 60
			if d > 0 {
				upText = fmt.Sprintf("%dd %dh %dm", d, hh, mm)
			} else if hh > 0 {
				upText = fmt.Sprintf("%dh %dm", hh, mm)
			} else {
				upText = fmt.Sprintf("%dm", mm)
			}
		}
	}
	pool := stCopy.Pool
	if pool == "" {
		pool = "-"
	}
	fmt.Fprintf(&b, "[%s]  miner    %s%s | algo %s | speed %s | shares %s | pool %s | uptime %s\n",
		nowStr, minerLabel, ver, algo, hrText, shares, pool, upText)
	if !hasRingOutput {
		fmt.Fprintf(&b, "[%s]  oasis    如需持续滚动原始 stdout 日志，请在「飞行表」重新应用一次飞行表（会重启该矿工实例）。\n", nowStr)
	}
	return b.String()
}

// ActiveGCRefs collects active package SHAs and instance versions protected from GC.
func (s *Supervisor) ActiveGCRefs() (activeSHAs map[string]struct{}, activeVersions map[string]map[string]struct{}) {
	activeSHAs = make(map[string]struct{})
	activeVersions = make(map[string]map[string]struct{})

	s.mu.RLock()
	for sha, cnt := range s.activeApplySHAs {
		if cnt > 0 {
			activeSHAs[sha] = struct{}{}
		}
	}
	insts := make([]*managedInstance, 0, len(s.instances))
	for _, i := range s.instances {
		insts = append(insts, i)
	}
	s.mu.RUnlock()

	for _, inst := range insts {
		inst.mu.Lock()
		if inst.state.PackageSHA256 != "" {
			activeSHAs[strings.ToLower(inst.state.PackageSHA256)] = struct{}{}
		}
		if inst.state.PrevPackageSHA256 != "" {
			activeSHAs[strings.ToLower(inst.state.PrevPackageSHA256)] = struct{}{}
		}
		set := make(map[string]struct{})
		if inst.state.PackageVersion != "" {
			set[inst.state.PackageVersion] = struct{}{}
		}
		if inst.state.PreviousVersion != "" {
			set[inst.state.PreviousVersion] = struct{}{}
		}
		verPrefix := filepath.Clean(filepath.Join(s.dataDir, "instances", inst.state.Instance, "versions")) + string(filepath.Separator)
		if inst.state.WorkDir != "" {
			cleanWD := filepath.Clean(inst.state.WorkDir)
			if strings.HasPrefix(cleanWD, verPrefix) {
				rel := strings.TrimPrefix(cleanWD, verPrefix)
				if seg, _, _ := strings.Cut(rel, string(filepath.Separator)); seg != "" && seg != "." && seg != ".." {
					set[seg] = struct{}{}
				}
			}
		}
		activeVersions[inst.state.Instance] = set
		inst.mu.Unlock()
	}
	return activeSHAs, activeVersions
}

func (s *Supervisor) emit(level, code, instance string, params map[string]any) {
	if s.events == nil {
		return
	}
	_, _ = s.events.Emit(level, code, instance, params)
}

// Close closes all open instance RingLog files cleanly.
func (s *Supervisor) Close() {
	s.mu.RLock()
	insts := make([]*managedInstance, 0, len(s.instances))
	for _, i := range s.instances {
		insts = append(insts, i)
	}
	s.mu.RUnlock()
	for _, inst := range insts {
		inst.mu.Lock()
		if inst.log != nil {
			_ = inst.log.Close()
		}
		inst.mu.Unlock()
	}
}

// RunPeriodicGC runs non-blocking GC every hour until ctx is cancelled.
func (s *Supervisor) RunPeriodicGC(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			shas, vers := s.ActiveGCRefs()
			RunGC(s.dataDir, shas, vers, time.Now())
		}
	}
}
