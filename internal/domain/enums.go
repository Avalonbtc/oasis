package domain

// OfflineReason explains why a machine transitioned to offline.
type OfflineReason string

const (
	OfflineReasonHeartbeatTimeout OfflineReason = "heartbeat_timeout"
	OfflineReasonConnectionClosed OfflineReason = "connection_closed"
	OfflineReasonNeverConnected   OfflineReason = "never_connected"
)

func (r OfflineReason) Valid() bool {
	switch r {
	case OfflineReasonHeartbeatTimeout, OfflineReasonConnectionClosed, OfflineReasonNeverConnected:
		return true
	default:
		return false
	}
}

// InstanceDesired is the persisted target state of a miner instance.
type InstanceDesired string

const (
	InstanceDesiredRunning InstanceDesired = "running"
	InstanceDesiredStopped InstanceDesired = "stopped"
)

func (d InstanceDesired) Valid() bool {
	return d == InstanceDesiredRunning || d == InstanceDesiredStopped
}

// InstancePhase represents the explicit miner instance lifecycle state machine.
type InstancePhase string

const (
	InstancePhaseStopped   InstancePhase = "stopped"
	InstancePhaseStarting  InstancePhase = "starting"
	InstancePhaseRunning   InstancePhase = "running"
	InstancePhaseStopping  InstancePhase = "stopping"
	InstancePhaseSwitching InstancePhase = "switching"
	InstancePhaseFaulted   InstancePhase = "faulted"
)

func (p InstancePhase) Valid() bool {
	switch p {
	case InstancePhaseStopped, InstancePhaseStarting, InstancePhaseRunning,
		InstancePhaseStopping, InstancePhaseSwitching, InstancePhaseFaulted:
		return true
	default:
		return false
	}
}

// CanTransitionInstancePhase enforces the explicit state diagram from architecture Section 5.2.
func CanTransitionInstancePhase(from, to InstancePhase) bool {
	if from == to && from.Valid() {
		return false
	}
	switch from {
	case InstancePhaseStopped:
		return to == InstancePhaseStarting
	case InstancePhaseStarting:
		return to == InstancePhaseRunning || to == InstancePhaseFaulted || to == InstancePhaseStopping
	case InstancePhaseRunning:
		return to == InstancePhaseStopping || to == InstancePhaseSwitching || to == InstancePhaseFaulted
	case InstancePhaseStopping:
		return to == InstancePhaseStopped
	case InstancePhaseSwitching:
		// Switching resolves to running (success or rollback to previous version) or stopped (rollback with no previous version).
		return to == InstancePhaseRunning || to == InstancePhaseStopped
	case InstancePhaseFaulted:
		return to == InstancePhaseStarting || to == InstancePhaseStopping
	default:
		return false
	}
}

// JobKind enumerates supported control-plane job kinds.
type JobKind string

const (
	JobKindBootstrap    JobKind = "bootstrap"
	JobKindUpgradeAgent JobKind = "upgrade_agent"
	JobKindApply        JobKind = "apply"
	JobKindMiner        JobKind = "miner"
	JobKindCommand      JobKind = "command"
	JobKindAdopt        JobKind = "adopt"
	JobKindPower        JobKind = "power"
	JobKindBIOSRead     JobKind = "bios_read"
	JobKindBIOSWrite    JobKind = "bios_write"
	JobKindOC           JobKind = "oc"
	JobKindAutofan      JobKind = "autofan"
)

func (k JobKind) Valid() bool {
	switch k {
	case JobKindBootstrap, JobKindUpgradeAgent, JobKindApply, JobKindMiner,
		JobKindCommand, JobKindAdopt, JobKindPower, JobKindBIOSRead, JobKindBIOSWrite,
		JobKindOC, JobKindAutofan:
		return true
	default:
		return false
	}
}

// JobStatus enumerates overall job statuses.
type JobStatus string

const (
	JobStatusQueued    JobStatus = "queued"
	JobStatusRunning   JobStatus = "running"
	JobStatusSucceeded JobStatus = "succeeded"
	JobStatusFailed    JobStatus = "failed"
	JobStatusUnknown   JobStatus = "unknown"
	JobStatusCancelled JobStatus = "cancelled"
)

func (s JobStatus) Terminal() bool {
	switch s {
	case JobStatusSucceeded, JobStatusFailed, JobStatusUnknown, JobStatusCancelled:
		return true
	default:
		return false
	}
}

// TargetStatus enumerates per-machine job target statuses.
type TargetStatus string

const (
	TargetStatusQueued      TargetStatus = "queued"
	TargetStatusRunning     TargetStatus = "running"
	TargetStatusReconciling TargetStatus = "reconciling"
	TargetStatusSucceeded   TargetStatus = "succeeded"
	TargetStatusFailed      TargetStatus = "failed"
	TargetStatusUnknown     TargetStatus = "unknown"
	TargetStatusBlocked     TargetStatus = "blocked"
	TargetStatusCancelled   TargetStatus = "cancelled"
)

func (s TargetStatus) Terminal() bool {
	switch s {
	case TargetStatusSucceeded, TargetStatusFailed, TargetStatusUnknown, TargetStatusCancelled:
		return true
	default:
		return false
	}
}

// EventLevel enumerates structured machine event severities.
type EventLevel string

const (
	EventLevelInfo    EventLevel = "info"
	EventLevelSuccess EventLevel = "success"
	EventLevelWarning EventLevel = "warning"
	EventLevelError   EventLevel = "error"
)

// EventSource enumerates structured machine event origins.
type EventSource string

const (
	EventSourceController EventSource = "controller"
	EventSourceAgent      EventSource = "agent"
	EventSourceJob        EventSource = "job"
	EventSourceAudit      EventSource = "audit"
)

// DevicePlatform enumerates supported mobile/client app session platforms.
type DevicePlatform string

const (
	DevicePlatformIOS     DevicePlatform = "ios"
	DevicePlatformAndroid DevicePlatform = "android"
	DevicePlatformPWA     DevicePlatform = "pwa"
)

func (p DevicePlatform) Valid() bool {
	switch p {
	case DevicePlatformIOS, DevicePlatformAndroid, DevicePlatformPWA:
		return true
	default:
		return false
	}
}

// PushPlatform enumerates supported native system push platforms (APNs / FCM).
type PushPlatform string

const (
	PushPlatformIOS     PushPlatform = "ios"
	PushPlatformAndroid PushPlatform = "android"
)

func (p PushPlatform) Valid() bool {
	switch p {
	case PushPlatformIOS, PushPlatformAndroid:
		return true
	default:
		return false
	}
}
