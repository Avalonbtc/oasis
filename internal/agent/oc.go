package agent

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

var allowedCPUGovernors = map[string]struct{}{
	"performance":  {},
	"powersave":    {},
	"schedutil":    {},
	"ondemand":     {},
	"conservative": {},
}

// OCExecutor applies NVIDIA, AMD, and CPU tuning profiles on Ubuntu hosts.
// Hooks can be overridden in tests for deterministic verification without real GPUs.
type OCExecutor struct {
	runCmd    func(ctx context.Context, name string, args ...string) (string, error)
	writeFile func(path string, data []byte) error
	readFile  func(path string) ([]byte, error)
	glob      func(pattern string) ([]string, error)
}

// NewOCExecutor constructs a platform OCExecutor.
func NewOCExecutor() *OCExecutor {
	return &OCExecutor{
		runCmd:    defaultOCRunCmd,
		writeFile: defaultOCWriteFile,
		readFile:  os.ReadFile,
		glob:      filepath.Glob,
	}
}

func defaultOCWriteFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}

// Apply executes an OCProfile across detected NVIDIA GPUs, AMD GPUs, and CPU settings.
func (e *OCExecutor) Apply(ctx context.Context, profile protocol.OCProfile, gpus []protocol.GPUMetrics) (string, error) {
	if !profile.Enabled {
		return "oc profile disabled; no changes applied", nil
	}

	var notes []string
	var errs []string

	// 1. CPU tuning
	if profile.CPU != nil {
		n, err := e.applyCPU(*profile.CPU)
		notes = append(notes, n...)
		if err != nil {
			errs = append(errs, err.Error())
		}
	}

	// Partition detected GPUs by vendor
	var nvIdx []int
	var amdIdx []int
	for i, g := range gpus {
		v := strings.ToLower(g.Vendor)
		switch {
		case strings.Contains(v, "nvidia"):
			nvIdx = append(nvIdx, i)
		case strings.Contains(v, "amd"):
			amdIdx = append(amdIdx, i)
		}
	}

	// Also honor explicit per-GPU keys even if telemetry hasn't tagged vendor yet.
	if profile.NVIDIA != nil || hasPrefixedKey(profile.PerGPU, "nvidia:") {
		if len(nvIdx) == 0 && profile.NVIDIA != nil {
			// Default attempt on GPU 0 only when no GPUs reported; cleanly skip if nvidia-smi absent.
			if len(gpus) == 0 {
				notes = append(notes, "nvidia: no NVIDIA GPUs detected; skipped")
			}
		}
		for pos, gIdx := range nvIdx {
			cfg := mergeNVIDIAOC(profile.NVIDIA, profile.PerGPU, gIdx, pos)
			n, err := e.applyNVIDIA(ctx, pos, cfg)
			notes = append(notes, n...)
			if err != nil {
				errs = append(errs, fmt.Sprintf("nvidia:%d: %v", pos, err))
			}
		}
	}

	if profile.AMD != nil || hasPrefixedKey(profile.PerGPU, "amd:") {
		if len(amdIdx) == 0 && profile.AMD != nil && len(gpus) == 0 {
			notes = append(notes, "amd: no AMD GPUs detected; skipped")
		}
		for pos, gIdx := range amdIdx {
			cfg := mergeAMDOC(profile.AMD, profile.PerGPU, gIdx, pos)
			n, err := e.applyAMD(pos, gpus[gIdx], cfg)
			notes = append(notes, n...)
			if err != nil {
				errs = append(errs, fmt.Sprintf("amd:%d: %v", pos, err))
			}
		}
	}

	if len(notes) == 0 && len(errs) == 0 {
		notes = append(notes, "oc profile applied (no applicable targets)")
	}
	summary := strings.Join(notes, "; ")
	if len(errs) > 0 {
		if summary != "" {
			summary += "; "
		}
		summary += "errors: " + strings.Join(errs, " | ")
		return summary, fmt.Errorf("oc apply completed with %d error(s)", len(errs))
	}
	return summary, nil
}

// SetFanPct sets fan percentage for a single GPU (best-effort used by Autofan).
func (e *OCExecutor) SetFanPct(ctx context.Context, gpu protocol.GPUMetrics, index int, fanPct int) error {
	if fanPct < 0 {
		fanPct = 0
	}
	if fanPct > 100 {
		fanPct = 100
	}
	v := strings.ToLower(gpu.Vendor)
	switch {
	case strings.Contains(v, "amd"):
		return e.setAMDFan(index, gpu, fanPct)
	case strings.Contains(v, "nvidia"):
		// Headless nvidia-settings fallback when Xorg is present.
		_, err := e.runCmd(ctx, "nvidia-settings",
			"-a", fmt.Sprintf("[gpu:%d]/GPUFanControlState=1", index),
			"-a", fmt.Sprintf("[fan:%d]/GPUTargetFanSpeed=%d", index, fanPct),
		)
		return err
	default:
		return nil
	}
}

func (e *OCExecutor) applyCPU(cfg protocol.CPUOC) ([]string, error) {
	var notes []string
	var firstErr error

	if cfg.Governor != "" {
		gov := strings.ToLower(strings.TrimSpace(cfg.Governor))
		if _, ok := allowedCPUGovernors[gov]; !ok {
			return notes, fmt.Errorf("invalid cpu governor %q", cfg.Governor)
		}
		matches, err := e.glob("/sys/devices/system/cpu/cpu*/cpufreq/scaling_governor")
		if err != nil {
			firstErr = err
		} else if len(matches) == 0 {
			notes = append(notes, "cpu governor: cpufreq not exposed; skipped")
		} else {
			okCount := 0
			for _, p := range matches {
				if err := e.writeFile(p, []byte(gov+"\n")); err != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("write %s: %w", p, err)
					}
				} else {
					okCount++
				}
			}
			notes = append(notes, fmt.Sprintf("cpu governor=%s (%d/%d cores)", gov, okCount, len(matches)))
		}
	}

	if cfg.HugePages != nil && *cfg.HugePages > 0 {
		val := strconv.Itoa(*cfg.HugePages) + "\n"
		if err := e.writeFile("/proc/sys/vm/nr_hugepages", []byte(val)); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("write nr_hugepages: %w", err)
			}
		} else {
			notes = append(notes, fmt.Sprintf("cpu huge_pages=%d", *cfg.HugePages))
		}
	}

	if cfg.MSR {
		notes = append(notes, "cpu msr: enabled flag recorded (delegated to miner/hugepages)")
	}
	return notes, firstErr
}

func (e *OCExecutor) applyNVIDIA(ctx context.Context, idx int, cfg protocol.NVIDIAOC) ([]string, error) {
	var notes []string
	idxStr := strconv.Itoa(idx)

	if cfg.PowerLimitW != nil || cfg.LockCoreMHz != nil || cfg.LockMemMHz != nil {
		if _, err := e.runCmd(ctx, "nvidia-smi", "-i", idxStr, "-pm", "1"); err != nil {
			return notes, fmt.Errorf("nvidia-smi -pm 1: %w", err)
		}
	}

	if cfg.PowerLimitW != nil && *cfg.PowerLimitW > 0 {
		pl := strconv.Itoa(*cfg.PowerLimitW)
		if _, err := e.runCmd(ctx, "nvidia-smi", "-i", idxStr, "-pl", pl); err != nil {
			return notes, fmt.Errorf("nvidia-smi -pl %s: %w", pl, err)
		}
		notes = append(notes, fmt.Sprintf("nvidia:%d pl=%sW", idx, pl))
	}

	if cfg.LockCoreMHz != nil {
		if *cfg.LockCoreMHz == 0 {
			if _, err := e.runCmd(ctx, "nvidia-smi", "-i", idxStr, "-rgc"); err != nil {
				return notes, fmt.Errorf("nvidia-smi -rgc: %w", err)
			}
			notes = append(notes, fmt.Sprintf("nvidia:%d core=reset", idx))
		} else if *cfg.LockCoreMHz > 0 {
			mhz := strconv.Itoa(*cfg.LockCoreMHz)
			if _, err := e.runCmd(ctx, "nvidia-smi", "-i", idxStr, "-lgc", mhz); err != nil {
				return notes, fmt.Errorf("nvidia-smi -lgc %s: %w", mhz, err)
			}
			notes = append(notes, fmt.Sprintf("nvidia:%d lock_core=%sMHz", idx, mhz))
		}
	}

	if cfg.LockMemMHz != nil {
		if *cfg.LockMemMHz == 0 {
			if _, err := e.runCmd(ctx, "nvidia-smi", "-i", idxStr, "-rmc"); err != nil {
				return notes, fmt.Errorf("nvidia-smi -rmc: %w", err)
			}
			notes = append(notes, fmt.Sprintf("nvidia:%d mem=reset", idx))
		} else if *cfg.LockMemMHz > 0 {
			mhz := strconv.Itoa(*cfg.LockMemMHz)
			if _, err := e.runCmd(ctx, "nvidia-smi", "-i", idxStr, "-lmc", mhz); err != nil {
				return notes, fmt.Errorf("nvidia-smi -lmc %s: %w", mhz, err)
			}
			notes = append(notes, fmt.Sprintf("nvidia:%d lock_mem=%sMHz", idx, mhz))
		}
	}

	if cfg.FanPct != nil {
		pct := clampInt(*cfg.FanPct, 0, 100)
		_, _ = e.runCmd(ctx, "nvidia-settings",
			"-a", fmt.Sprintf("[gpu:%d]/GPUFanControlState=1", idx),
			"-a", fmt.Sprintf("[fan:%d]/GPUTargetFanSpeed=%d", idx, pct),
		)
		notes = append(notes, fmt.Sprintf("nvidia:%d fan=%d%%", idx, pct))
	}

	if cfg.CoreOffsetMHz != nil {
		_, _ = e.runCmd(ctx, "nvidia-settings", "-a", fmt.Sprintf("[gpu:%d]/GPUGraphicsClockOffsetAllPerformanceLevels=%d", idx, *cfg.CoreOffsetMHz))
		notes = append(notes, fmt.Sprintf("nvidia:%d core_offset=%d", idx, *cfg.CoreOffsetMHz))
	}
	if cfg.MemOffsetMHz != nil {
		_, _ = e.runCmd(ctx, "nvidia-settings", "-a", fmt.Sprintf("[gpu:%d]/GPUMemoryTransferRateOffsetAllPerformanceLevels=%d", idx, *cfg.MemOffsetMHz))
		notes = append(notes, fmt.Sprintf("nvidia:%d mem_offset=%d", idx, *cfg.MemOffsetMHz))
	}

	return notes, nil
}

func amdCardName(gpu protocol.GPUMetrics, fallbackIdx int) string {
	if strings.HasPrefix(gpu.ID, "amd-card") {
		suffix := strings.TrimPrefix(gpu.ID, "amd-card")
		if len(suffix) > 0 {
			allDigits := true
			for i := 0; i < len(suffix); i++ {
				if suffix[i] < '0' || suffix[i] > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				return "card" + suffix
			}
		}
	}
	return fmt.Sprintf("card%d", fallbackIdx)
}

func (e *OCExecutor) applyAMD(idx int, gpu protocol.GPUMetrics, cfg protocol.AMDOC) ([]string, error) {
	var notes []string
	cardName := amdCardName(gpu, idx)
	base := path.Join("/sys/class/drm", cardName, "device")

	if cfg.PowerLimitW != nil && *cfg.PowerLimitW > 0 {
		hwmons, err := e.glob(path.Join(base, "hwmon", "hwmon*"))
		if err != nil || len(hwmons) == 0 {
			return notes, fmt.Errorf("amd hwmon not found for %s", cardName)
		}
		uw := int64(*cfg.PowerLimitW) * 1_000_000
		if err := e.writeFile(path.Join(hwmons[0], "power1_cap"), []byte(strconv.FormatInt(uw, 10)+"\n")); err != nil {
			return notes, fmt.Errorf("write power1_cap: %w", err)
		}
		notes = append(notes, fmt.Sprintf("amd:%d pl=%dW", idx, *cfg.PowerLimitW))
	}

	if cfg.FanPct != nil {
		pct := clampInt(*cfg.FanPct, 0, 100)
		if err := e.setAMDFan(idx, gpu, pct); err != nil {
			return notes, err
		}
		notes = append(notes, fmt.Sprintf("amd:%d fan=%d%%", idx, pct))
	}

	if cfg.CoreClockMHz != nil || cfg.CoreVDDMV != nil || cfg.MemClockMHz != nil || cfg.MemVDDMV != nil {
		odPath := path.Join(base, "pp_od_clk_voltage")
		if cfg.CoreClockMHz != nil && *cfg.CoreClockMHz > 0 {
			line := fmt.Sprintf("s 1 %d\n", *cfg.CoreClockMHz)
			if err := e.writeFile(odPath, []byte(line)); err != nil {
				return notes, fmt.Errorf("write pp_od_clk_voltage core: %w", err)
			}
		}
		if cfg.MemClockMHz != nil && *cfg.MemClockMHz > 0 {
			line := fmt.Sprintf("m 1 %d\n", *cfg.MemClockMHz)
			if err := e.writeFile(odPath, []byte(line)); err != nil {
				return notes, fmt.Errorf("write pp_od_clk_voltage mem: %w", err)
			}
		}
		if cfg.CoreVDDMV != nil && *cfg.CoreVDDMV > 0 {
			line := fmt.Sprintf("vc 2 %d %d\n", safeDeref(cfg.CoreClockMHz), *cfg.CoreVDDMV)
			if err := e.writeFile(odPath, []byte(line)); err != nil {
				return notes, fmt.Errorf("write pp_od_clk_voltage vdd: %w", err)
			}
		}
		if err := e.writeFile(odPath, []byte("c\n")); err != nil {
			return notes, fmt.Errorf("commit pp_od_clk_voltage: %w", err)
		}
		notes = append(notes, fmt.Sprintf("amd:%d clocks committed", idx))
	}

	return notes, nil
}

func (e *OCExecutor) setAMDFan(idx int, gpu protocol.GPUMetrics, pct int) error {
	cardName := amdCardName(gpu, idx)
	base := path.Join("/sys/class/drm", cardName, "device")
	hwmons, err := e.glob(path.Join(base, "hwmon", "hwmon*"))
	if err != nil || len(hwmons) == 0 {
		return fmt.Errorf("amd hwmon not found for %s", cardName)
	}
	hw := hwmons[0]
	if err := e.writeFile(path.Join(hw, "pwm1_enable"), []byte("1\n")); err != nil {
		return fmt.Errorf("write pwm1_enable: %w", err)
	}
	maxPWM := 255
	if e.readFile != nil {
		if raw, err := e.readFile(path.Join(hw, "pwm1_max")); err == nil {
			if parsed, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && parsed > 0 && parsed <= 65535 {
				maxPWM = parsed
			}
		}
	}
	pwm := pct * maxPWM / 100
	if err := e.writeFile(path.Join(hw, "pwm1"), []byte(strconv.Itoa(pwm)+"\n")); err != nil {
		return fmt.Errorf("write pwm1: %w", err)
	}
	return nil
}

func mergeNVIDIAOC(global *protocol.NVIDIAOC, perGPU map[string]protocol.GPUOCOverride, rawIdx, vendorIdx int) protocol.NVIDIAOC {
	var out protocol.NVIDIAOC
	if global != nil {
		out = *global
	}
	for _, key := range []string{fmt.Sprintf("nvidia:%d", vendorIdx), strconv.Itoa(rawIdx)} {
		ov, ok := perGPU[key]
		if !ok {
			continue
		}
		if ov.CoreOffsetMHz != nil {
			out.CoreOffsetMHz = ov.CoreOffsetMHz
		}
		if ov.LockCoreMHz != nil {
			out.LockCoreMHz = ov.LockCoreMHz
		}
		if ov.MemOffsetMHz != nil {
			out.MemOffsetMHz = ov.MemOffsetMHz
		}
		if ov.LockMemMHz != nil {
			out.LockMemMHz = ov.LockMemMHz
		}
		if ov.PowerLimitW != nil {
			out.PowerLimitW = ov.PowerLimitW
		}
		if ov.FanPct != nil {
			out.FanPct = ov.FanPct
		}
	}
	return out
}

func mergeAMDOC(global *protocol.AMDOC, perGPU map[string]protocol.GPUOCOverride, rawIdx, vendorIdx int) protocol.AMDOC {
	var out protocol.AMDOC
	if global != nil {
		out = *global
	}
	for _, key := range []string{fmt.Sprintf("amd:%d", vendorIdx), strconv.Itoa(rawIdx)} {
		ov, ok := perGPU[key]
		if !ok {
			continue
		}
		if ov.LockCoreMHz != nil {
			out.CoreClockMHz = ov.LockCoreMHz
		}
		if ov.CoreVDDMV != nil {
			out.CoreVDDMV = ov.CoreVDDMV
		}
		if ov.LockMemMHz != nil {
			out.MemClockMHz = ov.LockMemMHz
		}
		if ov.MemVDDMV != nil {
			out.MemVDDMV = ov.MemVDDMV
		}
		if ov.PowerLimitW != nil {
			out.PowerLimitW = ov.PowerLimitW
		}
		if ov.FanPct != nil {
			out.FanPct = ov.FanPct
		}
	}
	return out
}

func hasPrefixedKey(m map[string]protocol.GPUOCOverride, prefix string) bool {
	for k := range m {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func safeDeref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}
