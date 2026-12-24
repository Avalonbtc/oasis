package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/oasis-ops/oasis/internal/domain"
)

// ApplyPayload mirrors the JSON output of flights.CompileSheetForMachine.
type ApplyPayload struct {
	SheetID   string          `json:"sheet_id"`
	SheetName string          `json:"sheet_name"`
	Version   int             `json:"version"`
	Tasks     []ApplyTaskSpec `json:"tasks"`
}

// ApplyTaskSpec describes one compiled miner instance inside an ApplyPayload.
type ApplyTaskSpec struct {
	Instance       string            `json:"instance"`
	Adapter        string            `json:"adapter"`
	Executable     string            `json:"executable"`
	Args           []string          `json:"args"`
	Env            []string          `json:"env,omitempty"`
	APIPort        int               `json:"api_port,omitempty"`
	PoolURLs       []string          `json:"pool_urls"`
	MountNamespace bool              `json:"mount_namespace,omitempty"`
	StatsScript    string            `json:"stats_script,omitempty"`
	Miner          ApplyMinerSpec    `json:"miner"`
	Config         ApplyTaskConfig   `json:"config"`
	TemplateVars   map[string]string `json:"template_vars,omitempty"`
}

// ApplyMinerSpec holds package download and identity fields for an apply task.
type ApplyMinerSpec struct {
	Adapter    string `json:"adapter"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	URL        string `json:"url"`
	SHA256     string `json:"sha256,omitempty"`
	Executable string `json:"executable,omitempty"`
}

// ApplyTaskConfig holds algorithm and verification window settings.
type ApplyTaskConfig struct {
	Algorithm           string `json:"algorithm,omitempty"`
	WarmupSeconds       int    `json:"warmup_seconds,omitempty"`
	VerificationSeconds int    `json:"verification_seconds,omitempty"`
}

// AdoptPayload adopts an already-running miner process into Agent supervision without restarting it.
type AdoptPayload struct {
	Instance       string   `json:"instance"`
	PID            int      `json:"pid"`
	PGID           int      `json:"pgid,omitempty"`
	StartTimeTicks int64    `json:"start_time_ticks,omitempty"`
	Adapter        string   `json:"adapter,omitempty"`
	APIPort        int      `json:"api_port,omitempty"`
	SheetID        string   `json:"sheet_id,omitempty"`
	SheetName      string   `json:"sheet_name,omitempty"`
	MinerName      string   `json:"miner_name,omitempty"`
	PackageVersion string   `json:"package_version,omitempty"`
	ConfiguredCoin string   `json:"configured_coin,omitempty"`
	ConfiguredAlgo string   `json:"configured_algo,omitempty"`
	Pool           string   `json:"pool,omitempty"`
	Command        string   `json:"command,omitempty"`
	Args           []string `json:"args,omitempty"`
	WorkDir        string   `json:"work_dir,omitempty"`
}

// ApplyDeployment validates target-set conflicts, downloads/extracts packages safely,
// switches each instance with a verification window, and automatically rolls back on failure.
func (s *Supervisor) ApplyDeployment(ctx context.Context, payload ApplyPayload) error {
	if len(payload.Tasks) == 0 {
		return fmt.Errorf("apply payload must contain at least one task")
	}

	// Validate conflicts strictly across the TARGET deployment set (never old instances being replaced).
	seenPorts := make(map[int]string)
	hiveOwner := ""
	targetSet := make(map[string]struct{}, len(payload.Tasks))
	for _, t := range payload.Tasks {
		if !isValidInstanceName(t.Instance) {
			return fmt.Errorf("invalid task instance name %q", t.Instance)
		}
		if t.Miner.Version != "" && !isValidVersionName(t.Miner.Version) {
			return fmt.Errorf("invalid miner version %q for instance %q", t.Miner.Version, t.Instance)
		}
		if sha := strings.ToLower(strings.TrimSpace(t.Miner.SHA256)); sha != "" && !isValidSHA256(sha) {
			return fmt.Errorf("invalid miner sha256 for instance %q", t.Instance)
		}
		if _, dup := targetSet[t.Instance]; dup {
			return fmt.Errorf("duplicate instance %q in apply payload", t.Instance)
		}
		targetSet[t.Instance] = struct{}{}

		if t.APIPort > 0 {
			if prev, exists := seenPorts[t.APIPort]; exists {
				return fmt.Errorf("api_port %d conflict between %q and %q", t.APIPort, prev, t.Instance)
			}
			seenPorts[t.APIPort] = t.Instance
		}
		if t.Adapter == "hive-custom" {
			if hiveOwner != "" {
				return fmt.Errorf("hive-custom conflict between %q and %q", hiveOwner, t.Instance)
			}
			hiveOwner = t.Instance
		}
	}

	// Stop instances removed from the target deployment set.
	s.mu.RLock()
	var toStop []string
	for name := range s.instances {
		if _, keep := targetSet[name]; !keep {
			toStop = append(toStop, name)
		}
	}
	s.mu.RUnlock()
	for _, name := range toStop {
		_ = s.StopInstance(ctx, name)
	}

	// Apply each target task independently with automatic rollback on failure.
	for _, task := range payload.Tasks {
		if err := s.applyOne(ctx, payload, task); err != nil {
			return err
		}
	}
	return nil
}

func (s *Supervisor) applyOne(ctx context.Context, payload ApplyPayload, task ApplyTaskSpec) error {
	instanceDir := filepath.Join(s.dataDir, "instances", task.Instance)
	workDir := instanceDir
	pkgSHA := strings.ToLower(strings.TrimSpace(task.Miner.SHA256))
	execPath := task.Executable
	launchArgs := append([]string(nil), task.Args...)
	launchEnv := append([]string(nil), task.Env...)
	statsScript := task.StatsScript
	minerName := task.Miner.Name
	pkgVer := task.Miner.Version
	apiPort := task.APIPort

	// Pin SHA against concurrent GC during download & unpack.
	if pkgSHA != "" {
		s.pinSHA(pkgSHA)
		defer s.unpinSHA(pkgSHA)
	}

	if strings.TrimSpace(task.Miner.URL) != "" && s.downloader != nil {
		cachePath, gotSHA, err := s.downloader.Download(ctx, task.Miner.URL, pkgSHA)
		if err != nil {
			return fmt.Errorf("download package for %s: %w", task.Instance, err)
		}
		if pkgSHA == "" {
			pkgSHA = gotSHA
			s.pinSHA(pkgSHA)
			defer s.unpinSHA(pkgSHA)
		}
		verName := task.Miner.Version
		if verName == "" {
			if len(gotSHA) < 12 {
				return fmt.Errorf("invalid package sha256 for %s", task.Instance)
			}
			verName = gotSHA[:12]
		}
		if !isValidVersionName(verName) {
			return fmt.Errorf("invalid package version %q for %s", verName, task.Instance)
		}
		pkgVer = verName
		verDir, err := ensurePathWithin(filepath.Join(instanceDir, "versions"), filepath.Join(instanceDir, "versions", verName))
		if err != nil {
			return fmt.Errorf("unsafe package version dir for %s: %w", task.Instance, err)
		}
		if err := ExtractTarSafe(cachePath, verDir); err != nil {
			return fmt.Errorf("extract package for %s: %w", task.Instance, err)
		}
		workDir = verDir
		if execPath != "" && !filepath.IsAbs(execPath) && task.Adapter != "hive-custom" {
			candidate, err := ensurePathWithin(verDir, filepath.Join(verDir, execPath))
			if err != nil {
				return fmt.Errorf("unsafe executable path for %s: %w", task.Instance, err)
			}
			if _, err := os.Stat(candidate); err == nil {
				execPath = candidate
			}
		}
	}

	if task.Adapter == "hive-custom" {
		pkgDir := workDir
		if strings.TrimSpace(task.Miner.URL) != "" {
			located, err := LocateHiveCustomRoot(workDir)
			if err != nil {
				return fmt.Errorf("invalid hive-custom package for %s: %w", task.Instance, err)
			}
			pkgDir = located
		}
		_, hasManifest := os.Stat(filepath.Join(pkgDir, "h-manifest.conf"))
		_, hasRun := os.Stat(filepath.Join(pkgDir, "h-run.sh"))
		if hasManifest == nil || hasRun == nil || strings.TrimSpace(task.Miner.URL) != "" {
			if err := NormalizeHiveScripts(pkgDir); err != nil {
				return fmt.Errorf("normalize hive-custom scripts for %s: %w", task.Instance, err)
			}
			rt, err := PrepareHiveCustomEnv(instanceDir, pkgDir, task, s.runHiveDir(task.Instance))
			if err != nil {
				return fmt.Errorf("prepare hive-custom env for %s: %w", task.Instance, err)
			}
			workDir = rt.PkgDir
			execPath = "/bin/bash"
			launchArgs = []string{rt.LauncherScript}
			launchEnv = rt.Env
			statsScript = rt.StatsScript
			if minerName == "" && rt.Manifest.Name != "" {
				minerName = rt.Manifest.Name
			}
			if pkgVer == "" && rt.Manifest.Version != "" {
				pkgVer = rt.Manifest.Version
			}
			if apiPort == 0 && rt.Manifest.APIPort > 0 {
				apiPort = rt.Manifest.APIPort
			}
		}
	}

	inst := s.ensureInstance(task.Instance)
	locked := true
	inst.mu.Lock()
	defer func() {
		if locked {
			inst.mu.Unlock()
		}
	}()

	hadPrev := inst.state.Command != ""
	inst.state.SnapshotPrev()
	inst.state.Desired = domain.InstanceDesiredRunning
	inst.state.Switching = true
	inst.state.SupervisorStart = time.Now().Unix()
	if inst.state.Phase == domain.InstancePhaseRunning {
		_ = inst.state.Transition(domain.InstancePhaseSwitching)
	} else {
		inst.state.Phase = domain.InstancePhaseSwitching
	}
	_ = inst.state.Save(s.dataDir)

	// Stop existing process group cleanly before switching.
	if inst.handle != nil {
		_ = s.runner.Stop(ctx, inst.handle)
		inst.handle = nil
	}
	inst.state.PID = 0
	inst.state.PGID = 0
	inst.state.StartTimeTicks = 0

	// Populate new launch config.
	inst.state.SheetID = payload.SheetID
	inst.state.SheetName = payload.SheetName
	inst.state.MinerName = minerName
	inst.state.PackageVersion = pkgVer
	inst.state.PackageSHA256 = pkgSHA
	inst.state.Adapter = task.Adapter
	inst.state.APIPort = apiPort
	inst.state.ConfiguredCoin = task.TemplateVars["COIN"]
	inst.state.ConfiguredAlgo = task.Config.Algorithm
	if len(task.PoolURLs) > 0 {
		inst.state.Pool = task.PoolURLs[0]
	}
	inst.state.StatsScript = statsScript
	inst.state.Command = execPath
	inst.state.Args = launchArgs
	inst.state.WorkDir = workDir
	inst.state.Env = launchEnv
	inst.state.LastError = ""
	if err := inst.state.Save(s.dataDir); err != nil {
		return s.rollbackLocked(ctx, inst, hadPrev, err)
	}

	h, err := s.runner.Start(ctx, LaunchSpec{
		Command: inst.state.Command,
		Args:    inst.state.Args,
		WorkDir: inst.state.WorkDir,
		Env:     inst.state.Env,
		Stdout:  inst.log,
	})
	if err != nil {
		return s.rollbackLocked(ctx, inst, hadPrev, fmt.Errorf("start new version: %w", err))
	}
	inst.handle = h
	inst.state.PID = h.PID()
	inst.state.PGID = h.PGID()
	inst.state.StartTimeTicks = h.StartTimeTicks()
	inst.state.ChildStart = time.Now().Unix()
	_ = inst.state.Save(s.dataDir)

	// Release inst.mu during verification wait so telemetry, watchdog, and local CLI never freeze.
	verifyDur := time.Duration(task.Config.VerificationSeconds) * time.Second
	if verifyDur <= 0 {
		verifyDur = 500 * time.Millisecond
	}
	locked = false
	inst.mu.Unlock()

	timer := time.NewTimer(verifyDur)
	var verifyExitErr error
	var verifyCanceled bool
	select {
	case exitErr := <-h.Done():
		verifyExitErr = exitErr
		if verifyExitErr == nil {
			verifyExitErr = fmt.Errorf("process exited prematurely during verification")
		}
	case <-ctx.Done():
		verifyCanceled = true
	case <-timer.C:
	}
	timer.Stop()

	inst.mu.Lock()
	locked = true

	if inst.handle != h {
		// Another operation superseded this handle while we waited.
		if verifyCanceled || verifyExitErr != nil {
			return fmt.Errorf("apply superseded during verification")
		}
		return fmt.Errorf("apply superseded during verification")
	}

	if verifyExitErr != nil {
		inst.handle = nil
		inst.state.PID = 0
		inst.state.PGID = 0
		inst.state.StartTimeTicks = 0
		s.invalidateMetricsCache()
		return s.rollbackLocked(ctx, inst, hadPrev, verifyExitErr)
	}
	if verifyCanceled {
		_ = s.runner.Stop(context.Background(), h)
		inst.handle = nil
		s.invalidateMetricsCache()
		return s.rollbackLocked(context.Background(), inst, hadPrev, ctx.Err())
	}

	// Success: always clear transient switching bookkeeping via ClearSwitching().
	inst.state.ClearSwitching()
	_ = inst.state.Transition(domain.InstancePhaseRunning)
	if err := inst.state.Save(s.dataDir); err != nil {
		return err
	}
	s.invalidateMetricsCache()
	s.watchdog.NotifyStart(inst.state.Instance)
	s.emit("success", "miner.applied", inst.state.Instance, map[string]any{
		"sheet_id": payload.SheetID,
		"version":  task.Miner.Version,
		"pid":      h.PID(),
	})
	go s.watchExit(inst, h)
	return nil
}

// rollbackLocked restores the previous version (if available) or transitions to Stopped,
// ALWAYS clearing switching bookkeeping via ClearSwitching().
func (s *Supervisor) rollbackLocked(ctx context.Context, inst *managedInstance, hadPrev bool, cause error) error {
	inst.state.LastError = cause.Error()
	inst.state.PID = 0
	inst.state.PGID = 0
	inst.state.StartTimeTicks = 0
	inst.state.ClearSwitching()

	if hadPrev && inst.state.RestorePrev() {
		h, err := s.runner.Start(ctx, LaunchSpec{
			Command: inst.state.Command,
			Args:    inst.state.Args,
			WorkDir: inst.state.WorkDir,
			Env:     inst.state.Env,
			Stdout:  inst.log,
		})
		if err == nil {
			inst.handle = h
			inst.state.PID = h.PID()
			inst.state.PGID = h.PGID()
			inst.state.StartTimeTicks = h.StartTimeTicks()
			inst.state.Phase = domain.InstancePhaseRunning
			_ = inst.state.Save(s.dataDir)
			s.watchdog.NotifyStart(inst.state.Instance)
			s.emit("warning", "miner.rollback_succeeded", inst.state.Instance, map[string]any{"error": cause.Error()})
			go s.watchExit(inst, h)
			return fmt.Errorf("apply failed (rolled back to previous version): %w", cause)
		}
	}

	inst.state.Phase = domain.InstancePhaseStopped
	_ = inst.state.Save(s.dataDir)
	s.emit("error", "miner.apply_failed", inst.state.Instance, map[string]any{"error": cause.Error()})
	return fmt.Errorf("apply failed: %w", cause)
}

// AdoptInstance verifies an existing PID via ProcessRunner.Adopt and brings it under supervision
// without restarting it.
func (s *Supervisor) AdoptInstance(_ context.Context, p AdoptPayload) error {
	if !isValidInstanceName(p.Instance) || p.PID <= 0 {
		return fmt.Errorf("adopt requires valid instance name and positive pid")
	}
	h, ok := s.runner.Adopt(p.PID, p.PGID, p.StartTimeTicks)
	if !ok {
		return fmt.Errorf("process pid %d not alive or start time mismatch", p.PID)
	}
	inst := s.ensureInstance(p.Instance)
	inst.mu.Lock()
	defer inst.mu.Unlock()

	inst.handle = h
	inst.state.Desired = domain.InstanceDesiredRunning
	inst.state.Phase = domain.InstancePhaseRunning
	inst.state.PID = h.PID()
	inst.state.PGID = h.PGID()
	inst.state.StartTimeTicks = h.StartTimeTicks()
	if p.Adapter != "" {
		inst.state.Adapter = p.Adapter
	}
	if p.APIPort > 0 {
		inst.state.APIPort = p.APIPort
	}
	if p.SheetID != "" {
		inst.state.SheetID = p.SheetID
	}
	if p.SheetName != "" {
		inst.state.SheetName = p.SheetName
	}
	if p.MinerName != "" {
		inst.state.MinerName = p.MinerName
	}
	if p.PackageVersion != "" {
		inst.state.PackageVersion = p.PackageVersion
	}
	if p.ConfiguredCoin != "" {
		inst.state.ConfiguredCoin = p.ConfiguredCoin
	}
	if p.ConfiguredAlgo != "" {
		inst.state.ConfiguredAlgo = p.ConfiguredAlgo
	}
	if p.Pool != "" {
		inst.state.Pool = p.Pool
	}
	if p.Command != "" {
		inst.state.Command = p.Command
	}
	if len(p.Args) > 0 {
		inst.state.Args = append([]string(nil), p.Args...)
	}
	if p.WorkDir != "" {
		inst.state.WorkDir = p.WorkDir
	}
	inst.state.ClearSwitching()
	if err := inst.state.Save(s.dataDir); err != nil {
		return err
	}
	s.watchdog.NotifyStart(inst.state.Instance)
	s.emit("info", "miner.adopted", inst.state.Instance, map[string]any{"pid": h.PID()})
	go s.watchExit(inst, h)
	return nil
}

func (s *Supervisor) pinSHA(sha string) {
	s.mu.Lock()
	s.activeApplySHAs[sha]++
	s.mu.Unlock()
}

func (s *Supervisor) unpinSHA(sha string) {
	s.mu.Lock()
	if s.activeApplySHAs[sha] <= 1 {
		delete(s.activeApplySHAs, sha)
	} else {
		s.activeApplySHAs[sha]--
	}
	s.mu.Unlock()
}
