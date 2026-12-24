package agent

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/oasis-ops/oasis/internal/domain"
)

// InstanceState is persisted atomically at /var/lib/oasis/instances/<name>/state.json.
// Note: no maintenance=true trap is ever persisted to disk.
type InstanceState struct {
	Instance        string                 `json:"instance"`
	Desired         domain.InstanceDesired `json:"desired"`
	Phase           domain.InstancePhase   `json:"phase"`
	PID             int                    `json:"pid,omitempty"`
	PGID            int                    `json:"pgid,omitempty"`
	StartTimeTicks  int64                  `json:"start_time_ticks,omitempty"`
	SheetID         string                 `json:"sheet_id,omitempty"`
	SheetName       string                 `json:"sheet_name,omitempty"`
	MinerName       string                 `json:"miner_name,omitempty"`
	PackageVersion  string                 `json:"package_version,omitempty"`
	PackageSHA256   string                 `json:"package_sha256,omitempty"`
	PreviousVersion string                 `json:"previous_version,omitempty"`
	Adapter         string                 `json:"adapter,omitempty"`
	APIPort         int                    `json:"api_port,omitempty"`
	ConfiguredCoin  string                 `json:"configured_coin,omitempty"`
	ConfiguredAlgo  string                 `json:"configured_algo,omitempty"`
	Pool            string                 `json:"pool,omitempty"`
	StatsScript     string                 `json:"stats_script,omitempty"`
	Command         string                 `json:"command,omitempty"`
	Args            []string               `json:"args,omitempty"`
	WorkDir         string                 `json:"work_dir,omitempty"`
	Env             []string               `json:"env,omitempty"`

	// Rollback backup fields snapshotted before a version switch.
	PrevSheetID        string   `json:"prev_sheet_id,omitempty"`
	PrevSheetName      string   `json:"prev_sheet_name,omitempty"`
	PrevMinerName      string   `json:"prev_miner_name,omitempty"`
	PrevPackageVersion string   `json:"prev_package_version,omitempty"`
	PrevPackageSHA256  string   `json:"prev_package_sha256,omitempty"`
	PrevAdapter        string   `json:"prev_adapter,omitempty"`
	PrevAPIPort        int      `json:"prev_api_port,omitempty"`
	PrevConfiguredCoin string   `json:"prev_configured_coin,omitempty"`
	PrevConfiguredAlgo string   `json:"prev_configured_algo,omitempty"`
	PrevPool           string   `json:"prev_pool,omitempty"`
	PrevStatsScript    string   `json:"prev_stats_script,omitempty"`
	PrevCommand        string   `json:"prev_command,omitempty"`
	PrevArgs           []string `json:"prev_args,omitempty"`
	PrevWorkDir        string   `json:"prev_work_dir,omitempty"`
	PrevEnv            []string `json:"prev_env,omitempty"`

	// Temporary switching fields cleared strictly via ClearSwitching().
	Switching       bool   `json:"switching,omitempty"`
	SupervisorStart int64  `json:"supervisor_start,omitempty"`
	ChildStart      int64  `json:"child_start,omitempty"`
	LastError       string `json:"last_error,omitempty"`
}

func instanceStatePath(dataDir, name string) string {
	return filepath.Join(dataDir, "instances", name, "state.json")
}

// Transition validates the phase move through the explicit domain state machine.
func (s *InstanceState) Transition(to domain.InstancePhase) error {
	if s.Phase == "" {
		s.Phase = domain.InstancePhaseStopped
	}
	if !domain.CanTransitionInstancePhase(s.Phase, to) {
		return fmt.Errorf("invalid instance phase transition: %s -> %s", s.Phase, to)
	}
	s.Phase = to
	return nil
}

// SnapshotPrev captures the current launch specification for automatic rollback.
func (s *InstanceState) SnapshotPrev() {
	s.PrevSheetID = s.SheetID
	s.PrevSheetName = s.SheetName
	s.PrevMinerName = s.MinerName
	s.PrevPackageVersion = s.PackageVersion
	s.PrevPackageSHA256 = s.PackageSHA256
	s.PrevAdapter = s.Adapter
	s.PrevAPIPort = s.APIPort
	s.PrevConfiguredCoin = s.ConfiguredCoin
	s.PrevConfiguredAlgo = s.ConfiguredAlgo
	s.PrevPool = s.Pool
	s.PrevStatsScript = s.StatsScript
	s.PrevCommand = s.Command
	s.PrevArgs = append([]string(nil), s.Args...)
	s.PrevWorkDir = s.WorkDir
	s.PrevEnv = append([]string(nil), s.Env...)
	if s.PackageVersion != "" {
		s.PreviousVersion = s.PackageVersion
	}
}

// RestorePrev restores the previously snapshotted launch specification.
func (s *InstanceState) RestorePrev() bool {
	if s.PrevCommand == "" {
		return false
	}
	s.SheetID = s.PrevSheetID
	s.SheetName = s.PrevSheetName
	s.MinerName = s.PrevMinerName
	s.PackageVersion = s.PrevPackageVersion
	s.PackageSHA256 = s.PrevPackageSHA256
	s.Adapter = s.PrevAdapter
	s.APIPort = s.PrevAPIPort
	s.ConfiguredCoin = s.PrevConfiguredCoin
	s.ConfiguredAlgo = s.PrevConfiguredAlgo
	s.Pool = s.PrevPool
	s.StatsScript = s.PrevStatsScript
	s.Command = s.PrevCommand
	s.Args = append([]string(nil), s.PrevArgs...)
	s.WorkDir = s.PrevWorkDir
	s.Env = append([]string(nil), s.PrevEnv...)
	return true
}

// ClearSwitching clears all transient switching bookkeeping fields consistently.
func (s *InstanceState) ClearSwitching() {
	s.Switching = false
	s.SupervisorStart = 0
	s.ChildStart = 0
}

// Save atomically persists the instance state with fsync + rename.
func (s *InstanceState) Save(dataDir string) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return WriteFileAtomic(instanceStatePath(dataDir, s.Instance), raw, 0o600)
}

// LoadInstanceState safely loads state.json, returning a stopped default if missing/corrupt.
func LoadInstanceState(dataDir, name string) (InstanceState, bool, error) {
	st, ok, err := ReadJSONSafe[InstanceState](instanceStatePath(dataDir, name))
	if err != nil {
		return InstanceState{}, false, err
	}
	if !ok {
		return InstanceState{
			Instance: name,
			Desired:  domain.InstanceDesiredStopped,
			Phase:    domain.InstancePhaseStopped,
		}, false, nil
	}
	st.Instance = name
	if !st.Phase.Valid() {
		st.Phase = domain.InstancePhaseStopped
	}
	if !st.Desired.Valid() {
		st.Desired = domain.InstanceDesiredStopped
	}
	return st, true, nil
}
