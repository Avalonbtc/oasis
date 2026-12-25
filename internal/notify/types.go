package notify

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// ErrInvalidPushToken indicates the remote push gateway rejected the device token permanently.
var ErrInvalidPushToken = errors.New("invalid push token")

// AlertRule mirrors the alert_rules table and defines debounce, cooldown, and quiet hours.
type AlertRule struct {
	ID                  string  `json:"id"`
	UserID              string  `json:"user_id"`
	MachineOfflineSec   int     `json:"machine_offline_sec"`
	NotifyOnlineRecover bool    `json:"notify_online_recover"`
	GPUTempLimitC       int     `json:"gpu_temp_limit_c"`
	MinerFaultEnabled   bool    `json:"miner_fault_enabled"`
	CooldownSec         int     `json:"cooldown_sec"`
	QuietHoursStart     *string `json:"quiet_hours_start,omitempty"`
	QuietHoursEnd       *string `json:"quiet_hours_end,omitempty"`
	Timezone            string  `json:"timezone"`
	Enabled             bool    `json:"enabled"`
}

// DefaultAlertRule returns the baseline rule for a user before explicit customization.
func DefaultAlertRule(userID string) AlertRule {
	return AlertRule{
		UserID:              userID,
		MachineOfflineSec:   20,
		NotifyOnlineRecover: true,
		GPUTempLimitC:       85,
		MinerFaultEnabled:   true,
		CooldownSec:         300,
		Timezone:            "Asia/Shanghai",
		Enabled:             true,
	}
}

// AlertDelivery mirrors the alert_deliveries audit table.
type AlertDelivery struct {
	ID         string          `json:"id"`
	UserID     string          `json:"user_id"`
	Platform   string          `json:"platform"`
	Code       string          `json:"code"`
	MachineIDs []string        `json:"machine_ids"`
	Payload    json.RawMessage `json:"payload"`
	Status     string          `json:"status"` // "sent" | "failed" | "suppressed"
	Error      *string         `json:"error,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}

// PushTarget identifies a single mobile device push endpoint.
type PushTarget struct {
	DeviceSessionID uuid.UUID
	UserID          uuid.UUID
	Platform        string // "ios" | "android"
	PushToken       string
	APNSSandbox     bool
}

// PushPayloadData matches the exact deep-link payload format from architecture Section 7.3.
type PushPayloadData struct {
	Type         string `json:"type"`
	Event        string `json:"event,omitempty"`
	DeliveryID   string `json:"delivery_id,omitempty"`
	Count        int    `json:"count"`
	MachineID    string `json:"machine_id,omitempty"`
	Group        string `json:"group,omitempty"`
	OfflineSince string `json:"offline_since,omitempty"`
	Route        string `json:"route"`
}

// RegisteredPushDevice summarizes an active mobile push token for diagnostics (masked).
type RegisteredPushDevice struct {
	Platform    string `json:"platform"`
	APNSSandbox bool   `json:"apns_sandbox"`
	TokenPrefix string `json:"token_prefix"`
}

// ChannelStatus reports server-side APNs/FCM configuration and active devices for a user.
type ChannelStatus struct {
	APNSConfigured    bool                   `json:"apns_configured"`
	APNSBundleID      string                 `json:"apns_bundle_id,omitempty"`
	FCMConfigured     bool                   `json:"fcm_configured"`
	FCMProjectID      string                 `json:"fcm_project_id,omitempty"`
	ProxyConfigured   bool                   `json:"proxy_configured"`
	RelayConfigured   bool                   `json:"relay_configured,omitempty"`
	RegisteredDevices []RegisteredPushDevice `json:"registered_devices"`
}

// PushMessage is the transport-agnostic push notification delivered to APNs or FCM.
type PushMessage struct {
	Title             string
	Body              string
	InterruptionLevel string // e.g. "time-sensitive" | "active"
	Priority          string // e.g. "HIGH" | "NORMAL"
	Data              PushPayloadData
}

// PushSender abstracts APNs, FCM, or a future stateless Push Relay.
type PushSender interface {
	Send(ctx context.Context, target PushTarget, msg PushMessage) error
}

// AlertEvent is an internal event fed into Engine from AgentHub or telemetry checks.
type AlertEvent struct {
	Code               string // "machine.offline" | "machine.online" | "miner.faulted" | "gpu.overheat"
	MachineID          uuid.UUID
	MachineName        string
	GroupName          string
	At                 time.Time
	OfflineSince       *time.Time
	OfflineDurationSec int64
	GPUTempC           float64
	Instance           string
}
