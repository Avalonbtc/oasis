package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/vault"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

const (
	// MaxBatchMachines limits batch creation size (supports >=256 as specified in Section 6.1/9).
	MaxBatchMachines = 512

	oasisAgentServiceUnit = `[Unit]
Description=Oasis Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/opt/oasis/bin/oasis-agent run
Restart=always
RestartSec=2
KillMode=process
OOMScoreAdjust=-500

[Install]
WantedBy=multi-user.target
`
)

// AgentDispatcher is the narrow contract satisfied by *agenthub.Hub.
type AgentDispatcher interface {
	IsConnected(machineID uuid.UUID) bool
	DispatchOp(ctx context.Context, machineID uuid.UUID, op protocol.OpDispatch, onProgress func(protocol.OpProgress)) (protocol.OpResult, error)
}

type policySyncSender interface {
	SendPolicySync(ctx context.Context, machineID uuid.UUID, payload protocol.PolicySyncPayload) error
}

// MachineView is the safe external representation of a machine and its first-class status.
// Secret ciphertexts are never exposed.
type MachineView struct {
	ID            string            `json:"id"`
	FarmID        string            `json:"farm_id,omitempty"`
	Name          string            `json:"name"`
	Host          string            `json:"host"`
	Port          int               `json:"port"`
	Username      string            `json:"username"`
	HostKey       string            `json:"host_key"`
	GroupName     string            `json:"group_name"`
	Tags          []string          `json:"tags"`
	IsController  bool              `json:"is_controller"`
	BMCConfig     json.RawMessage   `json:"bmc_config,omitempty"`
	Policy        json.RawMessage   `json:"policy"`
	OCTemplateID  *string           `json:"oc_template_id,omitempty"`
	OCProfile     json.RawMessage   `json:"oc_profile,omitempty"`
	Autofan       json.RawMessage   `json:"autofan,omitempty"`
	HasAgentToken bool              `json:"has_agent_token"`
	HasSSHSecret  bool              `json:"has_ssh_secret"`
	HasBMCSecret  bool              `json:"has_bmc_secret"`
	Version       int               `json:"version"`
	CreatedAt     time.Time         `json:"created_at"`
	Status        MachineStatusView `json:"status"`
}

// MachineStatusView separates connection state from the last known hardware/telemetry snapshots.
type MachineStatusView struct {
	Online            bool            `json:"online"`
	LastOnlineAt      *time.Time      `json:"last_online_at,omitempty"`
	OfflineSince      *time.Time      `json:"offline_since,omitempty"`
	OfflineReason     string          `json:"offline_reason,omitempty"`
	LastHeartbeatAt   *time.Time      `json:"last_heartbeat_at,omitempty"`
	AgentVersion      *string         `json:"agent_version,omitempty"`
	BootID            *string         `json:"boot_id,omitempty"`
	LastEventSeq      int64           `json:"last_event_seq"`
	Hardware          json.RawMessage `json:"hardware,omitempty"`
	System            json.RawMessage `json:"system,omitempty"`
	Mining            json.RawMessage `json:"mining,omitempty"`
	Power             json.RawMessage `json:"power,omitempty"`
	Sensors           json.RawMessage `json:"sensors,omitempty"`
	SensorCount       int             `json:"sensor_count"`
	SystemObservedAt  *time.Time      `json:"system_observed_at,omitempty"`
	MiningObservedAt  *time.Time      `json:"mining_observed_at,omitempty"`
	PowerObservedAt   *time.Time      `json:"power_observed_at,omitempty"`
	SensorsObservedAt *time.Time      `json:"sensors_observed_at,omitempty"`
	LastError         *string         `json:"last_error,omitempty"`
	LastErrorAt       *time.Time      `json:"last_error_at,omitempty"`
	UpdatedAt         *time.Time      `json:"updated_at,omitempty"`
}

// CreateMachineInput defines parameters for registering a new machine.
type CreateMachineInput struct {
	FarmID        string          `json:"farm_id,omitempty"`
	Name          string          `json:"name"`
	Host          string          `json:"host"`
	Port          int             `json:"port"`
	Username      string          `json:"username"`
	HostKey       string          `json:"host_key"`
	GroupName     string          `json:"group_name"`
	Tags          []string        `json:"tags"`
	IsController  bool            `json:"is_controller"`
	BMCConfig     json.RawMessage `json:"bmc_config,omitempty"`
	Policy        json.RawMessage `json:"policy,omitempty"`
	SSHPassword   string          `json:"ssh_password,omitempty"`
	SSHPrivateKey string          `json:"ssh_private_key,omitempty"`
	SudoPassword  string          `json:"sudo_password,omitempty"`
	BMCSecret     string          `json:"bmc_secret,omitempty"`
}

// UpdateMachineInput defines optimistic-locked updates for an existing machine.
type UpdateMachineInput struct {
	Version          int             `json:"version"`
	FarmID           string          `json:"farm_id,omitempty"`
	Name             string          `json:"name"`
	Host             string          `json:"host"`
	Port             int             `json:"port"`
	Username         string          `json:"username"`
	HostKey          string          `json:"host_key"`
	GroupName        string          `json:"group_name"`
	Tags             []string        `json:"tags"`
	IsController     bool            `json:"is_controller"`
	BMCConfig        json.RawMessage `json:"bmc_config,omitempty"`
	RemoveBMC        bool            `json:"remove_bmc,omitempty"`
	Policy           json.RawMessage `json:"policy,omitempty"`
	SSHPassword      *string         `json:"ssh_password,omitempty"`
	SSHPrivateKey    *string         `json:"ssh_private_key,omitempty"`
	SudoPassword     *string         `json:"sudo_password,omitempty"`
	ClearSSHPassword bool            `json:"clear_ssh_password,omitempty"`
	ClearSSHSecret   bool            `json:"clear_ssh_secret,omitempty"`
	BMCSecret        *string         `json:"bmc_secret,omitempty"`
}

// ConnectionTestResult reports agent WSS and SSH connectivity checks.
type ConnectionTestResult struct {
	AgentConnected bool   `json:"agent_connected"`
	SSHOK          bool   `json:"ssh_ok"`
	Arch           string `json:"arch,omitempty"`
	Error          string `json:"error,omitempty"`
}

// BootstrapInput specifies how a newly bootstrapped agent connects back to the control plane.
type BootstrapInput struct {
	ServerURL    string `json:"server_url"`
	DownloadBase string `json:"download_base"`
	TLSPinSHA256 string `json:"tls_pin_sha256,omitempty"`
}

// BootstrapResult summarizes SSH bootstrap deployment.
type BootstrapResult struct {
	MachineID string `json:"machine_id"`
	Arch      string `json:"arch"`
	Output    string `json:"output"`
}

// Service implements fleet management, optimistic locking, SSH pooling, and agent bootstrap/upgrade.
type Service struct {
	repo   Repository
	cipher *vault.Cipher
	ssh    *SSHPool
	hub    AgentDispatcher
	now    func() time.Time
}

// NewService constructs a fleet Service.
func NewService(repo Repository, cipher *vault.Cipher, sshPool *SSHPool, hub AgentDispatcher) *Service {
	if sshPool == nil {
		sshPool = NewSSHPool()
	}
	return &Service{
		repo:   repo,
		cipher: cipher,
		ssh:    sshPool,
		hub:    hub,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

// CreateMachine validates, encrypts secrets with AAD = machine_id:column, and inserts a new machine.
func (s *Service) CreateMachine(ctx context.Context, actor string, in CreateMachineInput) (MachineView, error) {
	if err := validateCreateInput(&in); err != nil {
		return MachineView{}, err
	}
	id := uuid.New()

	sshEnc, err := s.encryptSSHIfPresent(id, SSHCredentials{
		Password:     in.SSHPassword,
		PrivateKey:   in.SSHPrivateKey,
		SudoPassword: in.SudoPassword,
	})
	if err != nil {
		return MachineView{}, err
	}
	var bmcEnc *string
	if in.BMCSecret != "" && len(in.BMCConfig) > 0 && string(in.BMCConfig) != "null" {
		enc, err := s.cipher.Encrypt(in.BMCSecret, vault.MachineSecretAAD(id, "bmc"))
		if err != nil {
			return MachineView{}, domain.WrapError(domain.ErrInternal, "encrypt bmc secret", err)
		}
		bmcEnc = &enc
	}

	var farmID *uuid.UUID
	if strings.TrimSpace(in.FarmID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(in.FarmID))
		if err != nil {
			return MachineView{}, domain.NewError(domain.ErrValidation, "invalid farm_id")
		}
		farmID = &parsed
	}

	now := s.now()
	rec, err := s.repo.CreateMachine(ctx, MachineRecord{
		ID:           id,
		FarmID:       farmID,
		Name:         in.Name,
		Host:         in.Host,
		Port:         in.Port,
		Username:     in.Username,
		HostKey:      in.HostKey,
		GroupName:    in.GroupName,
		Tags:         in.Tags,
		IsController: in.IsController,
		BMCConfig:    normalizeNullJSON(in.BMCConfig),
		Policy:       in.Policy,
		SSHSecretEnc: sshEnc,
		BMCSecretEnc: bmcEnc,
	}, now)
	if err != nil {
		return MachineView{}, mapDBError(err, "machine name or controller already exists")
	}

	_ = s.repo.InsertAuditEvent(ctx, actor, "machine.create", rec.ID.String(), map[string]any{"name": rec.Name, "host": rec.Host})
	return s.GetMachine(ctx, rec.ID.String())
}

// BatchCreateMachines creates up to MaxBatchMachines (512) machines.
func (s *Service) BatchCreateMachines(ctx context.Context, actor string, inputs []CreateMachineInput) ([]MachineView, error) {
	if len(inputs) == 0 {
		return nil, domain.NewError(domain.ErrValidation, "machines list must not be empty")
	}
	if len(inputs) > MaxBatchMachines {
		return nil, domain.NewError(domain.ErrValidation, fmt.Sprintf("batch size exceeds limit of %d", MaxBatchMachines))
	}
	created := make([]MachineView, 0, len(inputs))
	for i, in := range inputs {
		v, err := s.CreateMachine(ctx, actor, in)
		if err != nil {
			return created, domain.WrapError(errCodeOr(err, domain.ErrValidation), fmt.Sprintf("machine index %d (%s)", i, in.Name), err)
		}
		created = append(created, v)
	}
	return created, nil
}

// ListMachines returns all active machines paired with their first-class machine_status view.
func (s *Service) ListMachines(ctx context.Context) ([]MachineView, error) {
	rows, err := s.repo.ListMachinesWithStatus(ctx)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "list machines", err)
	}
	out := make([]MachineView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toMachineView(r))
	}
	return out, nil
}

// GetMachine returns a single active machine paired with its machine_status view.
func (s *Service) GetMachine(ctx context.Context, machineID string) (MachineView, error) {
	id, err := uuid.Parse(machineID)
	if err != nil {
		return MachineView{}, domain.NewError(domain.ErrNotFound, "machine not found")
	}
	row, err := s.repo.GetMachineWithStatus(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return MachineView{}, domain.NewError(domain.ErrNotFound, "machine not found")
		}
		return MachineView{}, domain.WrapError(domain.ErrInternal, "get machine", err)
	}
	return toMachineView(row), nil
}

// GetMachineSummary returns a single active machine without loading the bulky TOASTed sensors JSONB.
func (s *Service) GetMachineSummary(ctx context.Context, machineID string) (MachineView, error) {
	id, err := uuid.Parse(machineID)
	if err != nil {
		return MachineView{}, domain.NewError(domain.ErrNotFound, "machine not found")
	}
	var (
		row MachineWithStatusRecord
		err2 error
	)
	if sr, ok := s.repo.(SummaryRepository); ok {
		row, err2 = sr.GetMachineSummaryWithStatus(ctx, id)
	} else {
		row, err2 = s.repo.GetMachineWithStatus(ctx, id)
		row.Sensors = nil
	}
	if err2 != nil {
		if errors.Is(err2, ErrNotFound) {
			return MachineView{}, domain.NewError(domain.ErrNotFound, "machine not found")
		}
		return MachineView{}, domain.WrapError(domain.ErrInternal, "get machine summary", err2)
	}
	mv := toMachineView(row)
	mv.Status.Sensors = nil
	return mv, nil
}

// UpdateMachine performs a strict optimistic-locked update (WHERE id=$1 AND version=$2 AND deleted_at IS NULL).
// Removing BMC explicitly clears bmc_secret_enc to NULL.
func (s *Service) UpdateMachine(ctx context.Context, actor, machineID string, in UpdateMachineInput) (MachineView, error) {
	id, err := uuid.Parse(machineID)
	if err != nil {
		return MachineView{}, domain.NewError(domain.ErrNotFound, "machine not found")
	}
	if in.Version < 1 {
		return MachineView{}, domain.NewError(domain.ErrValidation, "version must be >= 1")
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Host = strings.TrimSpace(in.Host)
	in.Username = strings.TrimSpace(in.Username)
	in.HostKey = strings.TrimSpace(in.HostKey)
	if in.Name == "" || in.Host == "" || in.HostKey == "" {
		return MachineView{}, domain.NewError(domain.ErrValidation, "name, host, and host_key are required")
	}
	if in.Port == 0 {
		in.Port = 22
	}
	if in.Port < 1 || in.Port > 65535 {
		return MachineView{}, domain.NewError(domain.ErrValidation, "port must be between 1 and 65535")
	}
	if in.Username == "" {
		in.Username = "root"
	}
	if in.SudoPassword != nil {
		if err := ValidateSudoPassword(*in.SudoPassword); err != nil {
			return MachineView{}, err
		}
	}

	existing, err := s.repo.GetMachineByID(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return MachineView{}, domain.NewError(domain.ErrNotFound, "machine not found")
		}
		return MachineView{}, domain.WrapError(domain.ErrInternal, "load machine for update", err)
	}
	if existing.Version != in.Version {
		return MachineView{}, domain.NewError(domain.ErrConflict, "machine version conflict; refresh and retry")
	}

	// Merge or clear SSH secrets.
	sshEnc := existing.SSHSecretEnc
	if in.ClearSSHSecret {
		sshEnc = nil
	} else if in.SSHPassword != nil || in.SSHPrivateKey != nil || in.SudoPassword != nil || in.ClearSSHPassword {
		creds, _ := s.decryptSSHCreds(id, existing.SSHSecretEnc)
		if in.ClearSSHPassword {
			creds.Password = ""
			creds.SudoPassword = ""
		}
		if in.SSHPassword != nil {
			creds.Password = *in.SSHPassword
		}
		if in.SSHPrivateKey != nil {
			creds.PrivateKey = *in.SSHPrivateKey
		}
		if in.SudoPassword != nil {
			creds.SudoPassword = *in.SudoPassword
		}
		sshEnc, err = s.encryptSSHIfPresent(id, creds)
		if err != nil {
			return MachineView{}, err
		}
	}

	// Handle BMC config & secret lifecycle: removing BMC MUST clear bmc_secret_enc = NULL.
	bmcCfg := normalizeNullJSON(in.BMCConfig)
	bmcEnc := existing.BMCSecretEnc
	if in.RemoveBMC || len(bmcCfg) == 0 {
		bmcCfg = nil
		bmcEnc = nil
	} else if in.BMCSecret != nil {
		if *in.BMCSecret == "" {
			bmcEnc = nil
		} else {
			enc, err := s.cipher.Encrypt(*in.BMCSecret, vault.MachineSecretAAD(id, "bmc"))
			if err != nil {
				return MachineView{}, domain.WrapError(domain.ErrInternal, "encrypt bmc secret", err)
			}
			bmcEnc = &enc
		}
	}

	policy := in.Policy
	if len(policy) == 0 {
		policy = existing.Policy
	}

	var farmID *uuid.UUID
	if strings.TrimSpace(in.FarmID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(in.FarmID))
		if err != nil {
			return MachineView{}, domain.NewError(domain.ErrValidation, "invalid farm_id")
		}
		farmID = &parsed
	}

	_, err = s.repo.UpdateMachine(ctx, MachineRecord{
		ID:           id,
		FarmID:       farmID,
		Version:      in.Version,
		Name:         in.Name,
		Host:         in.Host,
		Port:         in.Port,
		Username:     in.Username,
		HostKey:      in.HostKey,
		GroupName:    in.GroupName,
		Tags:         in.Tags,
		IsController: in.IsController,
		BMCConfig:    bmcCfg,
		Policy:       policy,
		SSHSecretEnc: sshEnc,
		BMCSecretEnc: bmcEnc,
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return MachineView{}, domain.NewError(domain.ErrConflict, "machine version conflict or deleted")
		}
		return MachineView{}, mapDBError(err, "machine name or controller already exists")
	}

	if len(in.Policy) > 0 {
		s.pushPolicySync(ctx, id, policy, existing.Autofan)
	}

	_ = s.repo.InsertAuditEvent(ctx, actor, "machine.update", id.String(), map[string]any{"name": in.Name, "version": in.Version + 1})
	return s.GetMachine(ctx, id.String())
}

// DeleteMachine soft-deletes a machine after verifying no active job targets exist.
func (s *Service) DeleteMachine(ctx context.Context, actor, machineID string) error {
	id, err := uuid.Parse(machineID)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "machine not found")
	}
	active, err := s.repo.HasActiveJobTargets(ctx, id)
	if err != nil {
		return domain.WrapError(domain.ErrInternal, "check active job targets", err)
	}
	if active {
		return domain.NewError(domain.ErrConflict, "cannot delete machine with active job targets")
	}
	rows, err := s.repo.SoftDeleteMachine(ctx, id, s.now())
	if err != nil {
		return domain.WrapError(domain.ErrInternal, "soft delete machine", err)
	}
	if rows == 0 {
		return domain.NewError(domain.ErrNotFound, "machine not found")
	}
	_ = s.repo.InsertAuditEvent(ctx, actor, "machine.delete", id.String(), nil)
	return nil
}

// TestConnection checks live AgentHub connectivity and probes SSH if credentials are configured.
func (s *Service) TestConnection(ctx context.Context, machineID string) (ConnectionTestResult, error) {
	id, err := uuid.Parse(machineID)
	if err != nil {
		return ConnectionTestResult{}, domain.NewError(domain.ErrNotFound, "machine not found")
	}
	m, err := s.repo.GetMachineByID(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ConnectionTestResult{}, domain.NewError(domain.ErrNotFound, "machine not found")
		}
		return ConnectionTestResult{}, domain.WrapError(domain.ErrInternal, "load machine", err)
	}

	res := ConnectionTestResult{}
	if s.hub != nil {
		res.AgentConnected = s.hub.IsConnected(id)
	}
	if m.SSHSecretEnc != nil {
		creds, err := s.decryptSSHCreds(id, m.SSHSecretEnc)
		if err != nil {
			res.Error = "failed to decrypt ssh credentials"
			return res, nil
		}
		stdout, _, execErr := s.ssh.Exec(ctx, SSHConnTarget{
			MachineID: m.ID.String(),
			Host:      m.Host,
			Port:      m.Port,
			Username:  m.Username,
			HostKey:   m.HostKey,
			Creds:     creds,
		}, "uname -m", nil)
		if execErr != nil {
			res.Error = execErr.Error()
		} else {
			res.SSHOK = true
			res.Arch = strings.TrimSpace(stdout)
		}
	}
	return res, nil
}

// BootstrapAgent mints a fresh 256-bit agent token, deploys oasis-agent via SSH,
// writes /etc/oasis/agent.json (0600) and oasis-agent.service (KillMode=process), and starts it.
func (s *Service) BootstrapAgent(ctx context.Context, actor, machineID string, in BootstrapInput) (BootstrapResult, error) {
	id, err := uuid.Parse(machineID)
	if err != nil {
		return BootstrapResult{}, domain.NewError(domain.ErrNotFound, "machine not found")
	}
	srvURL := strings.TrimRight(strings.TrimSpace(in.ServerURL), "/")
	dlBase := strings.TrimRight(strings.TrimSpace(in.DownloadBase), "/")
	if srvURL == "" || dlBase == "" {
		return BootstrapResult{}, domain.NewError(domain.ErrValidation, "server_url and download_base are required")
	}
	for _, raw := range []string{srvURL, dlBase} {
		u, uerr := url.Parse(raw)
		if uerr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.ContainsAny(raw, " \t\r\n'\"") {
			return BootstrapResult{}, domain.NewError(domain.ErrValidation, "server_url and download_base must be valid http/https URLs")
		}
	}

	m, err := s.repo.GetMachineByID(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return BootstrapResult{}, domain.NewError(domain.ErrNotFound, "machine not found")
		}
		return BootstrapResult{}, domain.WrapError(domain.ErrInternal, "load machine", err)
	}
	creds, err := s.decryptSSHCreds(id, m.SSHSecretEnc)
	if err != nil {
		return BootstrapResult{}, domain.NewError(domain.ErrValidation, "ssh credentials are required for bootstrap")
	}

	target := SSHConnTarget{
		MachineID: m.ID.String(),
		Host:      m.Host,
		Port:      m.Port,
		Username:  m.Username,
		HostKey:   m.HostKey,
		Creds:     creds,
	}

	useSudoStdin := m.Username != "root" && creds.SudoPassword != ""
	var stdin []byte
	if useSudoStdin {
		stdin = []byte(creds.SudoPassword + "\n")
	}

	archOut, _, err := s.ssh.Exec(ctx, target, "uname -m", nil)
	if err != nil {
		return BootstrapResult{}, domain.WrapError(domain.ErrInternal, "detect remote arch via ssh", err)
	}
	arch := mapLinuxArch(strings.TrimSpace(archOut))
	if arch == "" {
		return BootstrapResult{}, domain.NewError(domain.ErrValidation, "unsupported remote architecture: "+strings.TrimSpace(archOut))
	}

	rawToken, err := vault.GenerateToken("oag_", 32)
	if err != nil {
		return BootstrapResult{}, domain.WrapError(domain.ErrInternal, "generate agent token", err)
	}
	if _, err := s.repo.UpdateMachineAgentToken(ctx, id, vault.HashToken(rawToken)); err != nil {
		return BootstrapResult{}, domain.WrapError(domain.ErrInternal, "persist agent token hash", err)
	}

	cfgBytes, _ := json.MarshalIndent(map[string]any{
		"server_url":     srvURL,
		"agent_token":    rawToken,
		"tls_pin_sha256": strings.TrimSpace(in.TLSPinSHA256),
		"machine_id":     id.String(),
		"data_dir":       "/var/lib/oasis",
		"run_dir":        "/run/oasis",
		"bin_path":       "/opt/oasis/bin/oasis-agent",
	}, "", "  ")

	dlURL := dlBase + "/oasis-agent-linux-" + arch
	installScript := fmt.Sprintf(`set -e
mkdir -p /opt/oasis/bin /etc/oasis /var/lib/oasis /run/oasis
chmod 0700 /etc/oasis
curl -fsSL %s -o /opt/oasis/bin/oasis-agent.new
curl -fsSL %s -o /opt/oasis/bin/oasis-agent.sha256
EXPECTED_SHA="$(awk '{print $1}' /opt/oasis/bin/oasis-agent.sha256)"
ACTUAL_SHA="$(sha256sum /opt/oasis/bin/oasis-agent.new | awk '{print $1}')"
rm -f /opt/oasis/bin/oasis-agent.sha256
if [ -z "$EXPECTED_SHA" ] || [ "$EXPECTED_SHA" != "$ACTUAL_SHA" ]; then
  rm -f /opt/oasis/bin/oasis-agent.new
  echo "oasis-agent sha256 verification failed" >&2
  exit 1
fi
chmod 0755 /opt/oasis/bin/oasis-agent.new
mv -f /opt/oasis/bin/oasis-agent.new /opt/oasis/bin/oasis-agent
cat > /etc/oasis/agent.json <<'OASIS_CFG_EOF'
%s
OASIS_CFG_EOF
chmod 0600 /etc/oasis/agent.json
cat > /etc/systemd/system/oasis-agent.service <<'OASIS_SVC_EOF'
%sOASIS_SVC_EOF
systemctl daemon-reload
systemctl enable --now oasis-agent.service
systemctl restart oasis-agent.service
`, shellQuote(dlURL), shellQuote(dlURL+".sha256"), string(cfgBytes), oasisAgentServiceUnit)

	stdout, stderr, err := s.ssh.Exec(ctx, target, WrapSudoCommand(m.Username, installScript, useSudoStdin), stdin)
	if err != nil {
		return BootstrapResult{MachineID: id.String(), Arch: arch, Output: stdout + stderr}, domain.WrapError(domain.ErrInternal, "bootstrap agent via ssh failed", err)
	}

	_ = s.repo.InsertAuditEvent(ctx, actor, "machine.bootstrap", id.String(), map[string]any{"arch": arch})
	return BootstrapResult{
		MachineID: id.String(),
		Arch:      arch,
		Output:    stdout + stderr,
	}, nil
}

// UpgradeAgent dispatches a zero-downtime self-upgrade operation over the active WSS connection.
func (s *Service) UpgradeAgent(ctx context.Context, actor, machineID string, payload protocol.UpgradeAgentPayload) (protocol.OpResult, error) {
	id, err := uuid.Parse(machineID)
	if err != nil {
		return protocol.OpResult{}, domain.NewError(domain.ErrNotFound, "machine not found")
	}
	if s.hub == nil || !s.hub.IsConnected(id) {
		return protocol.OpResult{}, domain.NewError(domain.ErrConflict, "machine agent is offline")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return protocol.OpResult{}, domain.WrapError(domain.ErrInternal, "marshal upgrade payload", err)
	}
	op := protocol.OpDispatch{
		OperationID: uuid.NewString(),
		Kind:        string(domain.JobKindUpgradeAgent),
		Payload:     raw,
	}
	res, err := s.hub.DispatchOp(ctx, id, op, nil)
	if err != nil {
		return protocol.OpResult{}, domain.WrapError(domain.ErrInternal, "dispatch upgrade_agent", err)
	}
	_ = s.repo.InsertAuditEvent(ctx, actor, "machine.upgrade_agent", id.String(), map[string]any{"version": payload.Version, "status": res.Status})
	return res, nil
}

func (s *Service) encryptSSHIfPresent(machineID uuid.UUID, creds SSHCredentials) (*string, error) {
	if creds.Password == "" && creds.PrivateKey == "" && creds.SudoPassword == "" {
		return nil, nil
	}
	raw, err := json.Marshal(creds)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "marshal ssh credentials", err)
	}
	enc, err := s.cipher.Encrypt(string(raw), vault.MachineSecretAAD(machineID, "ssh"))
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "encrypt ssh credentials", err)
	}
	return &enc, nil
}

func (s *Service) decryptSSHCreds(machineID uuid.UUID, enc *string) (SSHCredentials, error) {
	if enc == nil || *enc == "" {
		return SSHCredentials{}, errors.New("ssh credentials not configured")
	}
	plain, err := s.cipher.Decrypt(*enc, vault.MachineSecretAAD(machineID, "ssh"))
	if err != nil {
		return SSHCredentials{}, err
	}
	var creds SSHCredentials
	if err := json.Unmarshal([]byte(plain), &creds); err != nil {
		return SSHCredentials{}, err
	}
	return creds, nil
}

func validateCreateInput(in *CreateMachineInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Host = strings.TrimSpace(in.Host)
	in.Username = strings.TrimSpace(in.Username)
	in.HostKey = strings.TrimSpace(in.HostKey)
	if in.Name == "" || in.Host == "" || in.HostKey == "" {
		return domain.NewError(domain.ErrValidation, "name, host, and host_key are required")
	}
	if in.Port == 0 {
		in.Port = 22
	}
	if in.Port < 1 || in.Port > 65535 {
		return domain.NewError(domain.ErrValidation, "port must be between 1 and 65535")
	}
	if in.Username == "" {
		in.Username = "root"
	}
	return ValidateSudoPassword(in.SudoPassword)
}

func normalizeNullJSON(raw json.RawMessage) json.RawMessage {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	return raw
}

func countSensors(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err == nil {
		return len(arr)
	}
	var wrapped struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &wrapped); err == nil && wrapped.Items != nil {
		return len(wrapped.Items)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil {
		return len(obj)
	}
	return 0
}

func toMachineView(r MachineWithStatusRecord) MachineView {
	tags := r.Tags
	if tags == nil {
		tags = []string{}
	}
	policy := r.Policy
	if len(policy) == 0 {
		policy = json.RawMessage(`{}`)
	}
	var farmIDStr string
	if r.FarmID != nil {
		farmIDStr = r.FarmID.String()
	}
	var ocTplStr *string
	if r.OCTemplateID != nil {
		s := r.OCTemplateID.String()
		ocTplStr = &s
	}
	ocProfile := r.OCProfile
	if len(ocProfile) == 0 {
		ocProfile = json.RawMessage(`{}`)
	}
	autofan := r.Autofan
	if len(autofan) == 0 {
		autofan = json.RawMessage(`{}`)
	}
	return MachineView{
		ID:            r.ID.String(),
		FarmID:        farmIDStr,
		Name:          r.Name,
		Host:          r.Host,
		Port:          r.Port,
		Username:      r.Username,
		HostKey:       r.HostKey,
		GroupName:     r.GroupName,
		Tags:          tags,
		IsController:  r.IsController,
		BMCConfig:     r.BMCConfig,
		Policy:        policy,
		OCTemplateID:  ocTplStr,
		OCProfile:     ocProfile,
		Autofan:       autofan,
		HasAgentToken: r.HasAgentToken,
		HasSSHSecret:  r.HasSSHSecret,
		HasBMCSecret:  r.HasBMCSecret,
		Version:       r.Version,
		CreatedAt:     r.CreatedAt,
		Status: MachineStatusView{
			Online:            r.Online,
			LastOnlineAt:      r.LastOnlineAt,
			OfflineSince:      r.OfflineSince,
			OfflineReason:     r.OfflineReason,
			LastHeartbeatAt:   r.LastHeartbeatAt,
			AgentVersion:      r.AgentVersion,
			BootID:            r.BootID,
			LastEventSeq:      r.LastEventSeq,
			Hardware:          r.Hardware,
			System:            r.System,
			Mining:            r.Mining,
			Power:             r.Power,
			Sensors:           r.Sensors,
			SensorCount: func() int {
				if r.SensorCount > 0 {
					return r.SensorCount
				}
				return countSensors(r.Sensors)
			}(),
			SystemObservedAt:  r.SystemObservedAt,
			MiningObservedAt:  r.MiningObservedAt,
			PowerObservedAt:   r.PowerObservedAt,
			SensorsObservedAt: r.SensorsObservedAt,
			LastError:         r.LastError,
			LastErrorAt:       r.LastErrorAt,
			UpdatedAt:         r.StatusUpdatedAt,
		},
	}
}

func mapLinuxArch(unameM string) string {
	switch unameM {
	case "x86_64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	default:
		return ""
	}
}

func mapDBError(err error, conflictMsg string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return domain.NewError(domain.ErrConflict, conflictMsg)
	}
	if domain.IsCode(err, domain.ErrConflict) {
		return err
	}
	return domain.WrapError(domain.ErrInternal, "database operation failed", err)
}

func errCodeOr(err error, fallback domain.ErrorCode) domain.ErrorCode {
	if de, ok := domain.AsError(err); ok {
		return de.Code
	}
	return fallback
}
