package bmc

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const dcmiNegCacheTTL = 24 * time.Hour

var (
	dcmiWattsRE          = regexp.MustCompile(`(?i)Instantaneous power reading:\s*([0-9]+(?:\.[0-9]+)?)\s*Watts`)
	dcmiNegMu            sync.RWMutex
	dcmiUnsupportedUntil = make(map[string]time.Time)
)

func isDCMISkipped(host string, now time.Time) bool {
	dcmiNegMu.RLock()
	until, ok := dcmiUnsupportedUntil[host]
	dcmiNegMu.RUnlock()
	return ok && now.Before(until)
}

func markDCMIUnsupported(host string, now time.Time) {
	dcmiNegMu.Lock()
	dcmiUnsupportedUntil[host] = now.Add(dcmiNegCacheTTL)
	dcmiNegMu.Unlock()
}

func resetDCMINegCache() {
	dcmiNegMu.Lock()
	clear(dcmiUnsupportedUntil)
	dcmiNegMu.Unlock()
}

// resolveIPMIHost returns cfg.Host when set, or extracts the hostname/IP from cfg.URL
// (stripping http(s)://, path, and port).
func resolveIPMIHost(cfg Config) string {
	if h := strings.TrimSpace(cfg.Host); h != "" {
		return h
	}
	raw := strings.TrimSpace(cfg.URL)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") {
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			return u.Hostname()
		}
	}
	if h, _, err := net.SplitHostPort(raw); err == nil && h != "" {
		return h
	}
	if idx := strings.IndexByte(raw, '/'); idx > 0 {
		raw = raw[:idx]
	}
	return strings.TrimSpace(raw)
}

// ValidateIPMIArgs strictly rejects host/username values starting with '-' or containing control chars.
func ValidateIPMIArgs(host, username string) error {
	host = strings.TrimSpace(host)
	username = strings.TrimSpace(username)
	if host == "" {
		return fmt.Errorf("IPMI host is required")
	}
	if strings.HasPrefix(host, "-") || strings.ContainsAny(host, "\r\n\x00") {
		return fmt.Errorf("invalid IPMI host %q", host)
	}
	if strings.HasPrefix(username, "-") || strings.ContainsAny(username, "\r\n\x00") {
		return fmt.Errorf("invalid IPMI username %q", username)
	}
	return nil
}

// ParseDCMIPowerReading extracts instantaneous power only when strictly > 0 Watts.
func ParseDCMIPowerReading(output string) *float64 {
	m := dcmiWattsRE.FindStringSubmatch(output)
	if len(m) < 2 {
		return nil
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || v <= 0 {
		return nil
	}
	return &v
}

// ParseChassisPowerStatus extracts normalized chassis power state ("On" / "Off") from ipmitool output.
func ParseChassisPowerStatus(output string) string {
	lower := strings.ToLower(output)
	switch {
	case strings.Contains(lower, "chassis power is on"):
		return "On"
	case strings.Contains(lower, "chassis power is off"):
		return "Off"
	default:
		return ""
	}
}

// ParseIPMISensorList parses pipe-delimited output of `ipmitool sensor list`,
// skipping missing ("na") or non-numeric discrete entries.
func ParseIPMISensorList(output string) []SensorReading {
	out := make([]SensorReading, 0)
	for _, line := range strings.Split(output, "\n") {
		parts := strings.Split(line, "|")
		if len(parts) < 4 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		valStr := strings.TrimSpace(parts[1])
		unitRaw := strings.TrimSpace(parts[2])
		statusRaw := strings.TrimSpace(parts[3])
		if name == "" || valStr == "" || strings.EqualFold(valStr, "na") {
			continue
		}
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil {
			continue
		}
		kind := "other"
		unit := unitRaw
		switch strings.ToLower(unitRaw) {
		case "degrees c", "c":
			kind = "temp"
			unit = "°C"
		case "rpm":
			kind = "fan"
			unit = "RPM"
		case "volts", "v":
			kind = "voltage"
			unit = "V"
		case "watts", "w":
			kind = "power"
			unit = "W"
		case "amps", "a":
			kind = "current"
			unit = "A"
		}
		health := statusRaw
		switch strings.ToLower(statusRaw) {
		case "ok":
			health = "OK"
		case "nc", "lnc", "unc":
			health = "Warning"
		case "cr", "lcr", "ucr", "nr", "lnr", "unr":
			health = "Critical"
		}
		v := val
		out = append(out, SensorReading{
			Name:    name,
			Kind:    kind,
			Reading: &v,
			Unit:    unit,
			Health:  health,
		})
	}
	return out
}

// CollectIPMI gathers chassis power state, sensor list, and optional DCMI power reading.
// Uses a single `ipmitool exec -` session for power status + sensor list (cutting forks & RMCP+ handshakes),
// and negative-caches unsupported DCMI power probes for 24h per host.
func CollectIPMI(ctx context.Context, cfg Config) (TelemetryResult, error) {
	var (
		powerState string
		sensors    = make([]SensorReading, 0)
		watts      *float64
		errs       []error
		succeeded  int
	)

	host := resolveIPMIHost(cfg)
	if out, err := RunIPMIBatch(ctx, cfg, []string{"chassis power status", "sensor list"}); err == nil {
		ps := ParseChassisPowerStatus(out)
		sns := ParseIPMISensorList(out)
		if ps != "" || len(sns) > 0 {
			powerState = ps
			sensors = sns
			succeeded++
		}
	}

	if succeeded == 0 {
		if out, err := RunIPMICommand(ctx, cfg, "chassis", "power", "status"); err != nil {
			errs = append(errs, err)
		} else {
			succeeded++
			powerState = ParseChassisPowerStatus(out)
		}

		if out, err := RunIPMICommand(ctx, cfg, "sensor", "list"); err != nil {
			errs = append(errs, err)
		} else {
			succeeded++
			sensors = ParseIPMISensorList(out)
		}
	}

	now := time.Now().UTC()
	if host != "" && !isDCMISkipped(host, now) {
		if out, err := RunIPMICommand(ctx, cfg, "dcmi", "power", "reading"); err != nil {
			markDCMIUnsupported(host, now)
			errs = append(errs, err)
		} else {
			succeeded++
			watts = ParseDCMIPowerReading(out)
			if watts == nil {
				markDCMIUnsupported(host, now)
			}
		}
	}

	if succeeded == 0 {
		return TelemetryResult{}, fmt.Errorf("ipmi collect failed: %v", errs)
	}

	if watts != nil {
		sensors = append(sensors, SensorReading{
			Name:    "DCMI Power",
			Kind:    "power",
			Reading: watts,
			Unit:    "W",
			Health:  "OK",
		})
	}

	return TelemetryResult{
		Power:       PowerSnapshot{State: powerState, Watts: watts},
		Sensors:     sensors,
		SensorCount: len(sensors),
	}, nil
}

// RunIPMIBatch runs multiple ipmitool sub-commands inside one RMCP+ session via `exec -`.
func RunIPMIBatch(ctx context.Context, cfg Config, commands []string) (string, error) {
	host := resolveIPMIHost(cfg)
	if err := ValidateIPMIArgs(host, cfg.Username); err != nil {
		return "", err
	}
	if len(commands) == 0 {
		return "", fmt.Errorf("at least one IPMI command is required")
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	args := []string{"-I", "lanplus", "-E", "-H", host}
	if cfg.Username != "" {
		args = append(args, "-U", cfg.Username)
	}
	args = append(args, "exec", "-")

	cmd := exec.CommandContext(ctx, "ipmitool", args...)
	cmd.Stdin = strings.NewReader(strings.Join(commands, "\n") + "\n")
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"LANG=C",
		"IPMI_PASSWORD=" + cfg.Password,
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("ipmitool exec: %w", err)
	}
	return string(out), nil
}

// RunIPMICommand executes ipmitool -I lanplus -E with IPMI_PASSWORD in env and strict arg validation.
func RunIPMICommand(ctx context.Context, cfg Config, subArgs ...string) (string, error) {
	host := resolveIPMIHost(cfg)
	if err := ValidateIPMIArgs(host, cfg.Username); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	args := []string{"-I", "lanplus", "-E", "-H", host}
	if cfg.Username != "" {
		args = append(args, "-U", cfg.Username)
	}
	args = append(args, subArgs...)

	cmd := exec.CommandContext(ctx, "ipmitool", args...)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"LANG=C",
		"IPMI_PASSWORD=" + cfg.Password,
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("ipmitool %v: %w", subArgs, err)
	}
	return string(out), nil
}

// RunIPMIPower executes chassis power actions ("on", "off", "cycle", "reset", "soft").
func RunIPMIPower(ctx context.Context, cfg Config, action string) (string, error) {
	switch action {
	case "on", "off", "cycle", "reset", "soft":
	default:
		return "", fmt.Errorf("unsupported IPMI power action %q", action)
	}
	return RunIPMICommand(ctx, cfg, "chassis", "power", action)
}
