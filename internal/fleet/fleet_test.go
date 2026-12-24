package fleet

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/vault"
)

type memFleetRepo struct {
	mu         sync.Mutex
	machines   map[uuid.UUID]MachineRecord
	deleted    map[uuid.UUID]time.Time
	activeJobs map[uuid.UUID]bool
	audits     []string
}

func newMemFleetRepo() *memFleetRepo {
	return &memFleetRepo{
		machines:   make(map[uuid.UUID]MachineRecord),
		deleted:    make(map[uuid.UUID]time.Time),
		activeJobs: make(map[uuid.UUID]bool),
	}
}

func (m *memFleetRepo) CreateMachine(_ context.Context, rec MachineRecord, now time.Time) (MachineRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, existing := range m.machines {
		if _, del := m.deleted[id]; del {
			continue
		}
		if existing.Name == rec.Name {
			return MachineRecord{}, domain.NewError(domain.ErrConflict, "duplicate name")
		}
		if existing.IsController && rec.IsController {
			return MachineRecord{}, domain.NewError(domain.ErrConflict, "single controller")
		}
	}
	rec.Version = 1
	rec.CreatedAt = now
	m.machines[rec.ID] = rec
	return rec, nil
}

func (m *memFleetRepo) GetMachineByID(_ context.Context, id uuid.UUID) (MachineRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, del := m.deleted[id]; del {
		return MachineRecord{}, ErrNotFound
	}
	rec, ok := m.machines[id]
	if !ok {
		return MachineRecord{}, ErrNotFound
	}
	return rec, nil
}

func (m *memFleetRepo) ListMachinesWithStatus(_ context.Context) ([]MachineWithStatusRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []MachineWithStatusRecord
	for id, r := range m.machines {
		if _, del := m.deleted[id]; del {
			continue
		}
		out = append(out, m.toWithStatus(r))
	}
	return out, nil
}

func (m *memFleetRepo) GetMachineWithStatus(_ context.Context, id uuid.UUID) (MachineWithStatusRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, del := m.deleted[id]; del {
		return MachineWithStatusRecord{}, ErrNotFound
	}
	r, ok := m.machines[id]
	if !ok {
		return MachineWithStatusRecord{}, ErrNotFound
	}
	return m.toWithStatus(r), nil
}

func (m *memFleetRepo) toWithStatus(r MachineRecord) MachineWithStatusRecord {
	return MachineWithStatusRecord{
		ID:            r.ID,
		Name:          r.Name,
		Host:          r.Host,
		Port:          r.Port,
		Username:      r.Username,
		HostKey:       r.HostKey,
		GroupName:     r.GroupName,
		Tags:          r.Tags,
		IsController:  r.IsController,
		BMCConfig:     r.BMCConfig,
		Policy:        r.Policy,
		HasAgentToken: r.AgentTokenHash != nil,
		HasSSHSecret:  r.SSHSecretEnc != nil,
		HasBMCSecret:  r.BMCSecretEnc != nil,
		Version:       r.Version,
		CreatedAt:     r.CreatedAt,
		OfflineReason: string(domain.OfflineReasonNeverConnected),
	}
}

func (m *memFleetRepo) UpdateMachine(_ context.Context, rec MachineRecord) (MachineRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, del := m.deleted[rec.ID]; del {
		return MachineRecord{}, ErrNotFound
	}
	existing, ok := m.machines[rec.ID]
	if !ok || existing.Version != rec.Version {
		return MachineRecord{}, ErrNotFound
	}
	for id, other := range m.machines {
		if id == rec.ID {
			continue
		}
		if _, del := m.deleted[id]; del {
			continue
		}
		if other.Name == rec.Name || (other.IsController && rec.IsController) {
			return MachineRecord{}, domain.NewError(domain.ErrConflict, "conflict")
		}
	}
	rec.Version++
	rec.CreatedAt = existing.CreatedAt
	rec.AgentTokenHash = existing.AgentTokenHash
	m.machines[rec.ID] = rec
	return rec, nil
}

func (m *memFleetRepo) UpdateMachineAgentToken(_ context.Context, id uuid.UUID, tokenHash string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, del := m.deleted[id]; del {
		return 0, nil
	}
	rec, ok := m.machines[id]
	if !ok {
		return 0, nil
	}
	rec.AgentTokenHash = &tokenHash
	m.machines[id] = rec
	return 1, nil
}

func (m *memFleetRepo) HasActiveJobTargets(_ context.Context, machineID uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeJobs[machineID], nil
}

func (m *memFleetRepo) SoftDeleteMachine(_ context.Context, id uuid.UUID, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, del := m.deleted[id]; del {
		return 0, nil
	}
	rec, ok := m.machines[id]
	if !ok {
		return 0, nil
	}
	rec.AgentTokenHash = nil
	m.machines[id] = rec
	m.deleted[id] = now
	return 1, nil
}

func (m *memFleetRepo) InsertAuditEvent(_ context.Context, _, action, _ string, _ map[string]any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audits = append(m.audits, action)
	return nil
}

func TestFleetCRUDOptimisticLockAndSecretHygiene(t *testing.T) {
	keyHex, _ := vault.GenerateMasterKeyHex()
	cipher, err := vault.NewCipher(keyHex)
	if err != nil {
		t.Fatal(err)
	}
	repo := newMemFleetRepo()
	svc := NewService(repo, cipher, NewSSHPool(), nil)
	ctx := context.Background()

	// Reject sudo_password with newline.
	if _, err := svc.CreateMachine(ctx, "admin", CreateMachineInput{
		Name:         "bad",
		Host:         "10.0.0.1",
		HostKey:      "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMockKey",
		SudoPassword: "pass\nreboot",
	}); !domain.IsCode(err, domain.ErrValidation) {
		t.Fatalf("expected validation error for newline in sudo_password, got %v", err)
	}

	// Create controller machine with BMC secret.
	m1, err := svc.CreateMachine(ctx, "admin", CreateMachineInput{
		Name:         "ctrl-01",
		Host:         "10.0.0.1",
		HostKey:      "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMockKey",
		IsController: true,
		BMCConfig:    json.RawMessage(`{"provider":"redfish","url":"https://10.0.1.1"}`),
		BMCSecret:    "bmc-pass",
		SSHPassword:  "ssh-pass",
	})
	if err != nil {
		t.Fatalf("CreateMachine failed: %v", err)
	}
	if !m1.HasBMCSecret || !m1.HasSSHSecret || m1.Version != 1 {
		t.Fatalf("unexpected created machine view: %+v", m1)
	}

	// Second controller is rejected (409).
	if _, err := svc.CreateMachine(ctx, "admin", CreateMachineInput{
		Name:         "ctrl-02",
		Host:         "10.0.0.2",
		HostKey:      "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMockKey",
		IsController: true,
	}); !domain.IsCode(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for second controller, got %v", err)
	}

	// Optimistic lock mismatch returns ErrConflict.
	if _, err := svc.UpdateMachine(ctx, "admin", m1.ID, UpdateMachineInput{
		Version: 99,
		Name:    "ctrl-01",
		Host:    "10.0.0.1",
		HostKey: m1.HostKey,
	}); !domain.IsCode(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on stale version, got %v", err)
	}

	// Removing BMC MUST clear bmc_secret_enc to NULL.
	m1Updated, err := svc.UpdateMachine(ctx, "admin", m1.ID, UpdateMachineInput{
		Version:   1,
		Name:      "ctrl-01",
		Host:      "10.0.0.1",
		HostKey:   m1.HostKey,
		RemoveBMC: true,
	})
	if err != nil {
		t.Fatalf("UpdateMachine failed: %v", err)
	}
	if m1Updated.HasBMCSecret || m1Updated.Version != 2 {
		t.Fatalf("expected BMC secret cleared and version=2, got hasBMC=%v ver=%d", m1Updated.HasBMCSecret, m1Updated.Version)
	}

	// Active job blocks deletion.
	uid, _ := uuid.Parse(m1.ID)
	repo.activeJobs[uid] = true
	if err := svc.DeleteMachine(ctx, "admin", m1.ID); !domain.IsCode(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict deleting machine with active jobs, got %v", err)
	}
	delete(repo.activeJobs, uid)

	// Soft-delete succeeds, cannot be resurrected via update, and name can be reused.
	if err := svc.DeleteMachine(ctx, "admin", m1.ID); err != nil {
		t.Fatalf("DeleteMachine failed: %v", err)
	}
	if _, err := svc.UpdateMachine(ctx, "admin", m1.ID, UpdateMachineInput{
		Version: 2,
		Name:    "ctrl-01",
		Host:    "10.0.0.1",
		HostKey: m1.HostKey,
	}); !domain.IsCode(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound updating deleted machine, got %v", err)
	}
	if _, err := svc.CreateMachine(ctx, "admin", CreateMachineInput{
		Name:    "ctrl-01",
		Host:    "10.0.0.10",
		HostKey: m1.HostKey,
	}); err != nil {
		t.Fatalf("expected soft-deleted name reuse to succeed, got %v", err)
	}
}

func startInProcessSSHServer(t *testing.T) (host string, port int, hostKeyStr string, closeFn func()) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}

	cfg := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if string(pass) == "secret" {
				return nil, nil
			}
			return nil, errors.New("bad password")
		},
	}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					if nc.ChannelType() != "session" {
						_ = nc.Reject(ssh.UnknownChannelType, "unsupported")
						continue
					}
					ch, chReqs, err := nc.Accept()
					if err != nil {
						return
					}
					go func() {
						defer ch.Close()
						for req := range chReqs {
							if req.Type == "exec" {
								var payload struct{ Cmd string }
								_ = ssh.Unmarshal(req.Payload, &payload)
								if req.WantReply {
									_ = req.Reply(true, nil)
								}
								_, _ = ch.Write([]byte("x86_64\n"))
								_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
								return
							}
							if req.WantReply {
								_ = req.Reply(false, nil)
							}
						}
					}()
				}
			}(conn)
		}
	}()

	h, pStr, _ := net.SplitHostPort(ln.Addr().String())
	p, _ := strconv.Atoi(pStr)
	return h, p, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), func() { _ = ln.Close() }
}

func TestSSHProbeAndPoolReuseAndHostKeyMismatch(t *testing.T) {
	host, port, hostKey, closeFn := startInProcessSSHServer(t)
	defer closeFn()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Probe host key.
	probed := ProbeHostKeys(ctx, []HostKeyProbeTarget{{Host: host, Port: port}})
	if len(probed) != 1 || probed[0].Error != "" || probed[0].HostKey != hostKey {
		t.Fatalf("unexpected probe result: %+v (want %q)", probed, hostKey)
	}

	pool := NewSSHPool()
	defer pool.Close()

	// Valid exec succeeds and pools connection.
	out, _, err := pool.Exec(ctx, SSHConnTarget{
		MachineID: "m1",
		Host:      host,
		Port:      port,
		Username:  "root",
		HostKey:   hostKey,
		Creds:     SSHCredentials{Password: "secret"},
	}, "uname -m", nil)
	if err != nil || strings.TrimSpace(out) != "x86_64" {
		t.Fatalf("SSHPool.Exec failed: out=%q err=%v", out, err)
	}

	// Host key mismatch is rejected.
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	otherSigner, _ := ssh.NewSignerFromKey(otherPriv)
	wrongKey := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(otherSigner.PublicKey())))
	if _, _, err := pool.Exec(ctx, SSHConnTarget{
		MachineID: "m2",
		Host:      host,
		Port:      port,
		Username:  "root",
		HostKey:   wrongKey,
		Creds:     SSHCredentials{Password: "secret"},
	}, "uname -m", nil); err == nil {
		t.Fatal("expected host key mismatch error")
	}
}

func TestCountSensorsFormats(t *testing.T) {
	if got := countSensors(json.RawMessage(`{"items":[{"name":"a"},{"name":"b"}],"unsupported":["dcmi_power"]}`)); got != 2 {
		t.Fatalf("expected 2 from wrapped items, got %d", got)
	}
	if got := countSensors(json.RawMessage(`{"items":[],"unsupported":["dcmi_power"]}`)); got != 0 {
		t.Fatalf("expected 0 from empty wrapped items, got %d", got)
	}
	if got := countSensors(json.RawMessage(`[{"name":"a"}]`)); got != 1 {
		t.Fatalf("expected 1 from bare array, got %d", got)
	}
}
