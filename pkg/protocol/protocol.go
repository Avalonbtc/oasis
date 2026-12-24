package protocol

import (
	"encoding/json"
	"fmt"
	"math"
)

// MsgType identifies the type of message frame on the server <-> agent WebSocket.
type MsgType string

const (
	// Agent -> Server
	MsgHello      MsgType = "hello"
	MsgHeartbeat  MsgType = "heartbeat"
	MsgTelemetry  MsgType = "telemetry"
	MsgEvents     MsgType = "events"
	MsgOpProgress MsgType = "op.progress"
	MsgOpResult   MsgType = "op.result"
	MsgLogChunk   MsgType = "log.chunk"
	MsgTermOut    MsgType = "term.out"

	// Server -> Agent
	MsgHelloAck   MsgType = "hello.ack"
	MsgOpDispatch MsgType = "op.dispatch"
	MsgOpCancel   MsgType = "op.cancel"
	MsgPolicySync MsgType = "policy.sync"
	MsgLogStart   MsgType = "log.start"
	MsgLogStop    MsgType = "log.stop"
	MsgTermOpen   MsgType = "term.open"
	MsgTermIn     MsgType = "term.in"
	MsgTermResize MsgType = "term.resize"
	MsgTermClose  MsgType = "term.close"
)

// Envelope is the outer wire frame exchanged over WSS.
type Envelope struct {
	Version int             `json:"v"`
	Type    MsgType         `json:"t"`
	ID      string          `json:"id,omitempty"`
	Payload json.RawMessage `json:"p,omitempty"`
}

// MarshalEnvelope serializes a strongly typed payload into an Envelope JSON frame in a single pass.
func MarshalEnvelope(t MsgType, id string, payload any) ([]byte, error) {
	type outgoingEnvelope struct {
		Version int     `json:"v"`
		Type    MsgType `json:"t"`
		ID      string  `json:"id,omitempty"`
		Payload any     `json:"p,omitempty"`
	}
	b, err := json.Marshal(outgoingEnvelope{
		Version: ProtocolVersion,
		Type:    t,
		ID:      id,
		Payload: payload,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal envelope for %s: %w", t, err)
	}
	return b, nil
}

// Binary WebSocket frame opcodes for zero-overhead PTY streaming (no JSON/Base64 inflation).
const (
	BinOpTermOut byte = 0x01
	BinOpTermIn  byte = 0x02
)

// EncodeBinaryTermFrame packs [op:1][len(streamID):1][streamID][data...].
func EncodeBinaryTermFrame(op byte, streamID string, data []byte) ([]byte, error) {
	if len(streamID) == 0 || len(streamID) > 255 {
		return nil, fmt.Errorf("invalid streamID length: %d", len(streamID))
	}
	out := make([]byte, 2+len(streamID)+len(data))
	out[0] = op
	out[1] = byte(len(streamID))
	copy(out[2:], streamID)
	copy(out[2+len(streamID):], data)
	return out, nil
}

// DecodeBinaryTermFrame unpacks a binary PTY frame created by EncodeBinaryTermFrame.
func DecodeBinaryTermFrame(raw []byte) (op byte, streamID string, data []byte, ok bool) {
	if len(raw) < 2 {
		return 0, "", nil, false
	}
	idLen := int(raw[1])
	if idLen == 0 || len(raw) < 2+idLen {
		return 0, "", nil, false
	}
	return raw[0], string(raw[2 : 2+idLen]), raw[2+idLen:], true
}

// UnmarshalPayload decodes the payload of an Envelope into T.
func UnmarshalPayload[T any](env Envelope) (T, error) {
	var out T
	if len(env.Payload) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(env.Payload, &out); err != nil {
		return out, fmt.Errorf("unmarshal payload for %s: %w", env.Type, err)
	}
	return out, nil
}

// SanitizeFloat returns nil when v is nil, NaN, or ±Inf so encoded JSON stays valid.
// Legitimate 0.0 readings are preserved.
func SanitizeFloat(v *float64) *float64 {
	if v == nil {
		return nil
	}
	if math.IsNaN(*v) || math.IsInf(*v, 0) {
		return nil
	}
	val := *v
	return &val
}

// HelloPayload is the first frame sent by the agent after WSS upgrade.
type HelloPayload struct {
	AgentVersion string          `json:"agent_version"`
	BootID       string          `json:"boot_id"`
	UptimeSec    float64         `json:"uptime_sec"`
	PolicyDigest string          `json:"policy_digest"`
	Hardware     *HardwareInfo   `json:"hardware,omitempty"`
	Instances    []InstanceState `json:"instances,omitempty"`
}

// HardwareInfo captures static host hardware inventory reported during Hello.
type HardwareInfo struct {
	Hostname   string            `json:"hostname,omitempty"`
	OS         string            `json:"os,omitempty"`
	Kernel     string            `json:"kernel,omitempty"`
	Arch       string            `json:"arch,omitempty"`
	Board      string            `json:"board,omitempty"`
	BIOS       string            `json:"bios,omitempty"`
	CPU        *CPUInfo          `json:"cpu,omitempty"`
	MemoryB    *uint64           `json:"memory_b,omitempty"`
	GPUDrivers map[string]string `json:"gpu_drivers,omitempty"`
	GPUs       []GPUInfo         `json:"gpus,omitempty"`
	Disks      []DiskInfo        `json:"disks,omitempty"`
	NICs       []NICInfo         `json:"nics,omitempty"`
}

// DiskInfo captures mounted filesystem capacity for hardware inventory.
type DiskInfo struct {
	Name   string `json:"name"`
	Mount  string `json:"mount"`
	Model  string `json:"model,omitempty"`
	TotalB uint64 `json:"total_b"`
	UsedB  uint64 `json:"used_b"`
}

// NICInfo captures network interface metadata.
type NICInfo struct {
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
	MAC     string `json:"mac,omitempty"`
}

// SoftwareProcess describes a discovered running miner process (managed or unmanaged).
type SoftwareProcess struct {
	PID              int    `json:"pid"`
	Executable       string `json:"executable"`
	Cmdline          string `json:"cmdline,omitempty"`
	StartIdentity    string `json:"start_identity,omitempty"`
	ManagedInstance  string `json:"managed_instance,omitempty"`
	Coin             string `json:"coin,omitempty"`
	Algorithm        string `json:"algorithm,omitempty"`
	AdoptionRequired bool   `json:"adoption_required"`
}

// CPUInfo captures static CPU metadata.
type CPUInfo struct {
	Model       string `json:"model,omitempty"`
	Sockets     int    `json:"sockets,omitempty"`
	Cores       int    `json:"cores,omitempty"`
	LogicalCPUs int    `json:"logical_cpus,omitempty"`
	AES         bool   `json:"aes,omitempty"`
}

// GPUInfo captures static GPU inventory metadata.
type GPUInfo struct {
	ID            string   `json:"id"`
	Bus           *int     `json:"bus,omitempty"`
	BusID         string   `json:"bus_id,omitempty"`
	Vendor        string   `json:"vendor,omitempty"`
	SubVendor     string   `json:"sub_vendor,omitempty"`
	Model         string   `json:"model,omitempty"`
	VRAMMB        *int     `json:"vram_mb,omitempty"`
	VBIOS         string   `json:"vbios,omitempty"`
	MemType       string   `json:"mem_type,omitempty"`
	MemVendor     string   `json:"mem_vendor,omitempty"`
	PowerMinW     *float64 `json:"power_min_w,omitempty"`
	PowerDefaultW *float64 `json:"power_default_w,omitempty"`
	PowerMaxW     *float64 `json:"power_max_w,omitempty"`
}

// InstanceState summarizes a miner instance state on Hello.
type InstanceState struct {
	Instance       string `json:"instance"`
	Desired        string `json:"desired"`
	Phase          string `json:"phase"`
	ProcessAlive   bool   `json:"process_alive"`
	PID            int    `json:"pid,omitempty"`
	SheetID        string `json:"sheet_id,omitempty"`
	MinerName      string `json:"miner_name,omitempty"`
	PackageVersion string `json:"package_version,omitempty"`
}

// HelloAckPayload is sent by the server to confirm handshake and indicate the event replay cursor.
type HelloAckPayload struct {
	ServerTimeMS int64 `json:"server_time_ms"`
	LastEventSeq int64 `json:"last_event_seq"`
}

// HeartbeatPayload keeps the WSS session alive and reports host uptime.
type HeartbeatPayload struct {
	UptimeSec float64 `json:"uptime_sec"`
}

// TelemetryPayload carries system and miner metrics with monotonic sample age.
type TelemetryPayload struct {
	BootID      string                 `json:"boot_id"`
	SampleAgeMS int64                  `json:"sample_age_ms"`
	System      SystemMetrics          `json:"system"`
	Mining      []MinerInstanceMetrics `json:"mining"`
}

// SystemMetrics holds host-level telemetry. Optional readings use pointers to distinguish 0 from null.
type SystemMetrics struct {
	UptimeSec    *float64          `json:"uptime_sec,omitempty"`
	CPUPct       *float64          `json:"cpu_pct,omitempty"`
	CPUTempC     *float64          `json:"cpu_temp_c,omitempty"`
	CPUPowerW    *float64          `json:"cpu_power_w,omitempty"`
	CPUPackages  []PackagePower    `json:"cpu_packages,omitempty"`
	Load         []float64         `json:"load,omitempty"`
	MemoryTotalB *uint64           `json:"memory_total_b,omitempty"`
	MemoryUsedB  *uint64           `json:"memory_used_b,omitempty"`
	LogicalCPUs  int               `json:"logical_cpus"`
	Addresses    []string          `json:"addresses,omitempty"`
	GPUDrivers   map[string]string `json:"gpu_drivers,omitempty"`
	GPUs         []GPUMetrics      `json:"gpus,omitempty"`
	Software     []SoftwareProcess `json:"software,omitempty"`
}

// PackagePower reports RAPL package power in watts.
type PackagePower struct {
	Index  int      `json:"index"`
	PowerW *float64 `json:"power_w,omitempty"`
}

// GPUMetrics reports per-GPU telemetry.
type GPUMetrics struct {
	ID            string   `json:"id"`
	Bus           *int     `json:"bus,omitempty"`
	BusID         string   `json:"bus_id,omitempty"`
	Vendor        string   `json:"vendor,omitempty"`
	SubVendor     string   `json:"sub_vendor,omitempty"`
	Model         string   `json:"model,omitempty"`
	TempC         *float64 `json:"temp_c,omitempty"`
	MemTempC      *float64 `json:"mem_temp_c,omitempty"`
	FanPct        *float64 `json:"fan_pct,omitempty"`
	PowerW        *float64 `json:"power_w,omitempty"`
	PowerLimitW   *float64 `json:"power_limit_w,omitempty"`
	PowerMinW     *float64 `json:"power_min_w,omitempty"`
	PowerDefaultW *float64 `json:"power_default_w,omitempty"`
	PowerMaxW     *float64 `json:"power_max_w,omitempty"`
	UtilPct       *float64 `json:"util_pct,omitempty"`
	CoreMHz       *int     `json:"core_mhz,omitempty"`
	MemMHz        *int     `json:"mem_mhz,omitempty"`
	CoreMV        *int     `json:"core_mv,omitempty"`
	VRAMMB        *int     `json:"vram_mb,omitempty"`
	VBIOS         string   `json:"vbios,omitempty"`
	MemType       string   `json:"mem_type,omitempty"`
	MemVendor     string   `json:"mem_vendor,omitempty"`
}

// MinerInstanceMetrics holds state and normalized stats for one miner instance.
type MinerInstanceMetrics struct {
	Instance       string      `json:"instance"`
	BootID         string      `json:"boot_id"`
	SampleAgeMS    int64       `json:"sample_age_ms"`
	Desired        string      `json:"desired"`
	Phase          string      `json:"phase"`
	ProcessAlive   bool        `json:"process_alive"`
	SheetID        string      `json:"sheet_id,omitempty"`
	SheetName      string      `json:"sheet_name,omitempty"`
	MinerName      string      `json:"miner_name,omitempty"`
	PackageVersion string      `json:"package_version,omitempty"`
	ConfiguredCoin string      `json:"configured_coin,omitempty"`
	ConfiguredAlgo string      `json:"configured_algo,omitempty"`
	Pool           string      `json:"pool,omitempty"`
	Stats          *MinerStats `json:"stats,omitempty"`
	Error          string      `json:"error,omitempty"`
}

// MinerStats holds normalized mining statistics from an adapter.
type MinerStats struct {
	Version    string    `json:"version,omitempty"`
	Coin       string    `json:"coin,omitempty"`
	Algorithm  string    `json:"algorithm,omitempty"`
	Device     string    `json:"device,omitempty"`
	HashrateHS *float64  `json:"hashrate_hs,omitempty"`
	GPUHS      []GPURate `json:"gpu_hs,omitempty"`
	Accepted   *int64    `json:"accepted,omitempty"`
	Rejected   *int64    `json:"rejected,omitempty"`
	Connected  *bool     `json:"connected,omitempty"`
	UptimeSec  *float64  `json:"uptime_sec,omitempty"`
}

// GPURate associates a GPU PCI bus ID with its hashrate in H/s.
type GPURate struct {
	Bus *int    `json:"bus,omitempty"`
	HS  float64 `json:"hs"`
}

// EventRecord represents a structured event emitted by the agent with monotonic seq and age.
type EventRecord struct {
	ID       string         `json:"id"`
	Seq      int64          `json:"seq"`
	BootID   string         `json:"boot_id"`
	AgeMS    int64          `json:"age_ms"`
	Level    string         `json:"level"`
	Code     string         `json:"code"`
	Instance string         `json:"instance,omitempty"`
	Params   map[string]any `json:"params,omitempty"`
}

// EventsPayload wraps a batch of EventRecords for initial backfill or streaming.
type EventsPayload struct {
	Events []EventRecord `json:"events"`
}

// OpDispatch dispatches an operation from the server to the agent.
type OpDispatch struct {
	OperationID string          `json:"operation_id"`
	Kind        string          `json:"kind"`
	Payload     json.RawMessage `json:"payload"`
}

// OpProgress streams incremental progress/output for an in-flight operation.
type OpProgress struct {
	OperationID string `json:"operation_id"`
	Output      string `json:"output"`
	Phase       string `json:"phase,omitempty"`
}

// OpResult reports the terminal outcome of a dispatched operation.
type OpResult struct {
	OperationID string          `json:"operation_id"`
	Status      string          `json:"status"`
	Output      string          `json:"output"`
	Truncated   bool            `json:"truncated"`
	Result      json.RawMessage `json:"result,omitempty"`
	Error       string          `json:"error,omitempty"`
}

// OpCancel requests cancellation of an in-flight operation.
type OpCancel struct {
	OperationID string `json:"operation_id"`
}

// UpgradeAgentPayload specifies the binary download URL and expected SHA-256 for self-upgrade.
type UpgradeAgentPayload struct {
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Version string `json:"version,omitempty"`
}

// MinerOpPayload represents a start/stop/restart action on a miner instance.
type MinerOpPayload struct {
	Action   string `json:"action"` // "start" | "stop" | "restart"
	Instance string `json:"instance"`
}

// WatchdogPolicy defines monotonic-clock watchdog thresholds pushed from the server.
type WatchdogPolicy struct {
	Enabled              bool     `json:"enabled"`
	WarmupSec            int      `json:"warmup_sec"`
	BadTimeoutSec        int      `json:"bad_timeout_sec"`
	CooldownSec          int      `json:"cooldown_sec"`
	RestartWindowSec     int      `json:"restart_window_sec"`
	MaxRestartsInWindow  int      `json:"max_restarts_in_window"`
	MinHashrateHS        *float64 `json:"min_hashrate_hs,omitempty"`
	AllowHostReboot      bool     `json:"allow_host_reboot"`
	HostRebootCooldownS  int      `json:"host_reboot_cooldown_s"`
	AllowBMCRecovery     bool     `json:"allow_bmc_recovery,omitempty"`
	BMCRecoveryCooldownS int      `json:"bmc_recovery_cooldown_s,omitempty"`
}

// NVIDIAOC defines global NVIDIA GPU overclocking parameters.
type NVIDIAOC struct {
	CoreOffsetMHz *int `json:"core_offset_mhz,omitempty"`
	LockCoreMHz   *int `json:"lock_core_mhz,omitempty"`
	MemOffsetMHz  *int `json:"mem_offset_mhz,omitempty"`
	LockMemMHz    *int `json:"lock_mem_mhz,omitempty"`
	PowerLimitW   *int `json:"power_limit_w,omitempty"`
	FanPct        *int `json:"fan_pct,omitempty"`
}

// AMDOC defines global AMD GPU overclocking parameters.
type AMDOC struct {
	CoreClockMHz *int `json:"core_clock_mhz,omitempty"`
	CoreVDDMV    *int `json:"core_vdd_mv,omitempty"`
	MemClockMHz  *int `json:"mem_clock_mhz,omitempty"`
	MemVDDMV     *int `json:"mem_vdd_mv,omitempty"`
	PowerLimitW  *int `json:"power_limit_w,omitempty"`
	FanPct       *int `json:"fan_pct,omitempty"`
}

// CPUOC defines CPU tuning parameters for Ubuntu hosts.
type CPUOC struct {
	HugePages *int   `json:"huge_pages,omitempty"`
	Governor  string `json:"governor,omitempty"`
	MSR       bool   `json:"msr,omitempty"`
}

// GPUOCOverride defines per-GPU overclocking overrides keyed by e.g. "nvidia:0", "amd:0", or "0".
type GPUOCOverride struct {
	CoreOffsetMHz *int `json:"core_offset_mhz,omitempty"`
	LockCoreMHz   *int `json:"lock_core_mhz,omitempty"`
	MemOffsetMHz  *int `json:"mem_offset_mhz,omitempty"`
	LockMemMHz    *int `json:"lock_mem_mhz,omitempty"`
	CoreVDDMV     *int `json:"core_vdd_mv,omitempty"`
	MemVDDMV      *int `json:"mem_vdd_mv,omitempty"`
	PowerLimitW   *int `json:"power_limit_w,omitempty"`
	FanPct        *int `json:"fan_pct,omitempty"`
}

// OCProfile defines full GPU/CPU overclocking settings applied by oasis-agent.
type OCProfile struct {
	Enabled bool                     `json:"enabled"`
	NVIDIA  *NVIDIAOC                `json:"nvidia,omitempty"`
	AMD     *AMDOC                   `json:"amd,omitempty"`
	CPU     *CPUOC                   `json:"cpu,omitempty"`
	PerGPU  map[string]GPUOCOverride `json:"per_gpu,omitempty"`
}

// AutofanPolicy defines the closed-loop GPU thermal fan daemon configuration.
type AutofanPolicy struct {
	Enabled         bool   `json:"enabled"`
	TargetCoreTempC int    `json:"target_core_temp_c"`
	TargetMemTempC  int    `json:"target_mem_temp_c,omitempty"`
	MinFanPct       int    `json:"min_fan_pct"`
	MaxFanPct       int    `json:"max_fan_pct"`
	CriticalTempC   int    `json:"critical_temp_c,omitempty"`
	CriticalAction  string `json:"critical_action,omitempty"` // "" | "stop_miner" | "reboot"
	RebootOnError   bool   `json:"reboot_on_error,omitempty"`
}

// PolicySyncPayload synchronizes the machine's watchdog, autofan, and optional OC settings.
type PolicySyncPayload struct {
	Digest  string         `json:"digest"`
	Policy  WatchdogPolicy `json:"policy"`
	Autofan *AutofanPolicy `json:"autofan,omitempty"`
	OC      *OCProfile     `json:"oc,omitempty"`
}

// LogStartPayload starts streaming a miner instance's log to the server.
type LogStartPayload struct {
	StreamID  string `json:"stream_id"`
	Instance  string `json:"instance"`
	TailLines int    `json:"tail_lines,omitempty"`
}

// LogStopPayload stops an active log stream.
type LogStopPayload struct {
	StreamID string `json:"stream_id"`
}

// LogChunkPayload carries a chunk of log output for a stream.
type LogChunkPayload struct {
	StreamID string `json:"stream_id"`
	Instance string `json:"instance"`
	Data     string `json:"data"`
}

// TermOpenPayload opens a PTY terminal session on the agent.
type TermOpenPayload struct {
	StreamID string `json:"stream_id"`
	Instance string `json:"instance,omitempty"` // empty => shell
	Cols     int    `json:"cols,omitempty"`
	Rows     int    `json:"rows,omitempty"`
}

// TermInPayload sends raw input bytes (base64 or UTF-8 string) to a PTY session.
type TermInPayload struct {
	StreamID string `json:"stream_id"`
	Data     []byte `json:"data"`
}

// TermOutPayload sends raw output bytes from a PTY session.
type TermOutPayload struct {
	StreamID string `json:"stream_id"`
	Data     []byte `json:"data"`
}

// TermResizePayload resizes a PTY session window.
type TermResizePayload struct {
	StreamID string `json:"stream_id"`
	Cols     int    `json:"cols"`
	Rows     int    `json:"rows"`
}

// TermClosePayload closes an active PTY session.
type TermClosePayload struct {
	StreamID string `json:"stream_id"`
	Reason   string `json:"reason,omitempty"`
}
