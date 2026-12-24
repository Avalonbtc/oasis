package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/vault"
)

// MachineExecCredentials holds decrypted credentials strictly for server-side execution
// (BMC power/BIOS jobs, emergency SSH terminal). Never expose via HTTP JSON.
type MachineExecCredentials struct {
	ID           uuid.UUID
	Name         string
	Host         string
	Port         int
	Username     string
	HostKey      string
	IsController bool
	BMCConfig    json.RawMessage
	BMCSecret    string
	SSHCreds     SSHCredentials
}

// GetMachineExecCredentials loads a machine and decrypts its SSH and BMC secrets using bound AADs.
func (s *Service) GetMachineExecCredentials(ctx context.Context, machineID uuid.UUID) (MachineExecCredentials, error) {
	m, err := s.repo.GetMachineByID(ctx, machineID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return MachineExecCredentials{}, domain.NewError(domain.ErrNotFound, "machine not found")
		}
		return MachineExecCredentials{}, domain.WrapError(domain.ErrInternal, "load machine credentials", err)
	}

	out := MachineExecCredentials{
		ID:           m.ID,
		Name:         m.Name,
		Host:         m.Host,
		Port:         m.Port,
		Username:     m.Username,
		HostKey:      m.HostKey,
		IsController: m.IsController,
		BMCConfig:    m.BMCConfig,
	}
	if m.SSHSecretEnc != nil && *m.SSHSecretEnc != "" {
		if creds, err := s.decryptSSHCreds(m.ID, m.SSHSecretEnc); err == nil {
			out.SSHCreds = creds
		}
	}
	if m.BMCSecretEnc != nil && *m.BMCSecretEnc != "" {
		if plain, err := s.cipher.Decrypt(*m.BMCSecretEnc, vault.MachineSecretAAD(m.ID, "bmc")); err == nil {
			out.BMCSecret = plain
		}
	}
	return out, nil
}

// SSHTerminalSession wraps an interactive emergency SSH PTY shell.
type SSHTerminalSession struct {
	sess   *ssh.Session
	Stdin  io.WriteCloser
	Stdout io.Reader
}

// Resize sends an SSH window-change request to the remote PTY.
func (t *SSHTerminalSession) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return t.sess.WindowChange(rows, cols)
}

// Wait blocks until the remote shell exits.
func (t *SSHTerminalSession) Wait() error {
	return t.sess.Wait()
}

// Close closes stdin and the underlying SSH session.
func (t *SSHTerminalSession) Close() error {
	if t.Stdin != nil {
		_ = t.Stdin.Close()
	}
	return t.sess.Close()
}

// OpenSSHTerminal opens an emergency interactive PTY shell over the pooled SSH connection.
func (s *Service) OpenSSHTerminal(ctx context.Context, machineID uuid.UUID, cols, rows int) (*SSHTerminalSession, error) {
	creds, err := s.GetMachineExecCredentials(ctx, machineID)
	if err != nil {
		return nil, err
	}
	if creds.SSHCreds.Password == "" && creds.SSHCreds.PrivateKey == "" {
		return nil, domain.NewError(domain.ErrValidation, "ssh credentials are not configured for this machine")
	}

	target := SSHConnTarget{
		MachineID: creds.ID.String(),
		Host:      creds.Host,
		Port:      creds.Port,
		Username:  creds.Username,
		HostKey:   creds.HostKey,
		Creds:     creds.SSHCreds,
	}
	client, err := s.ssh.getOrDial(ctx, target.poolKey(), target)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "connect ssh for terminal", err)
	}
	sess, err := openSessionWithContext(ctx, client)
	if err != nil {
		s.ssh.evict(target.poolKey(), client)
		return nil, domain.WrapError(domain.ErrInternal, "open ssh session", err)
	}

	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 32
	}
	if err := sess.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}); err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("request ssh pty: %w", err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	sess.Stderr = sess.Stdout
	if err := sess.Shell(); err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("start ssh shell: %w", err)
	}

	return &SSHTerminalSession{
		sess:   sess,
		Stdin:  stdin,
		Stdout: stdout,
	}, nil
}
