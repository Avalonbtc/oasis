package fleet

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/sync/singleflight"

	"github.com/oasis-ops/oasis/internal/vault"
)

// SSHCredentials holds sensitive SSH auth material encrypted inside machines.ssh_secret_enc.
type SSHCredentials struct {
	Password     string `json:"password,omitempty"`
	PrivateKey   string `json:"private_key,omitempty"`
	SudoPassword string `json:"sudo_password,omitempty"`
}

// SSHConnTarget identifies a remote host and expected host key for pooled SSH execution.
type SSHConnTarget struct {
	MachineID string
	Host      string
	Port      int
	Username  string
	HostKey   string
	Creds     SSHCredentials
}

func (t SSHConnTarget) poolKey() string {
	credRaw, _ := json.Marshal(t.Creds)
	return fmt.Sprintf("%s|%s|%d|%s|%s|%s",
		t.MachineID,
		t.Host,
		t.Port,
		t.Username,
		strings.TrimSpace(t.HostKey),
		vault.HashToken(string(credRaw)),
	)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// SSHPool maintains reusable SSH clients with single-flight dialing and full context timeouts.
// Any transport/session error immediately evicts and closes the client.
type SSHPool struct {
	mu      sync.Mutex
	clients map[string]*ssh.Client
	byHost  map[string]string
	sf      singleflight.Group
}

// NewSSHPool creates an empty SSHPool.
func NewSSHPool() *SSHPool {
	return &SSHPool{
		clients: make(map[string]*ssh.Client),
		byHost:  make(map[string]string),
	}
}

// Close closes and evicts all cached SSH clients.
func (p *SSHPool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, c := range p.clients {
		_ = c.Close()
		delete(p.clients, k)
	}
	clear(p.byHost)
}

// Exec runs cmd on target under ctx deadline, sending optional stdin bytes and returning stdout/stderr.
func (p *SSHPool) Exec(ctx context.Context, target SSHConnTarget, cmd string, stdin []byte) (stdout, stderr string, err error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}

	key := target.poolKey()
	client, err := p.getOrDial(ctx, key, target)
	if err != nil {
		return "", "", err
	}

	sess, err := openSessionWithContext(ctx, client)
	if err != nil {
		p.evict(key, client)
		return "", "", fmt.Errorf("open ssh session: %w", err)
	}
	defer sess.Close()

	var outBuf, errBuf syncBuffer
	sess.Stdout = &outBuf
	sess.Stderr = &errBuf
	if len(stdin) > 0 {
		sess.Stdin = bytes.NewReader(stdin)
	}

	done := make(chan error, 1)
	go func() {
		done <- sess.Run(cmd)
	}()

	select {
	case runErr := <-done:
		if runErr != nil {
			var exitErr *ssh.ExitError
			if !errors.As(runErr, &exitErr) {
				// Transport failure: evict connection so next attempt redials cleanly.
				p.evict(key, client)
			}
			return outBuf.String(), errBuf.String(), runErr
		}
		return outBuf.String(), errBuf.String(), nil
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		p.evict(key, client)
		return outBuf.String(), errBuf.String(), ctx.Err()
	}
}

func (p *SSHPool) getOrDial(ctx context.Context, key string, target SSHConnTarget) (*ssh.Client, error) {
	hostKey := fmt.Sprintf("%s:%d", target.Host, target.Port)
	p.mu.Lock()
	if c, ok := p.clients[key]; ok {
		p.mu.Unlock()
		return c, nil
	}
	p.mu.Unlock()

	v, err, _ := p.sf.Do(key, func() (any, error) {
		p.mu.Lock()
		if c, ok := p.clients[key]; ok {
			p.mu.Unlock()
			return c, nil
		}
		p.mu.Unlock()

		c, err := dialSSH(ctx, target)
		if err != nil {
			return nil, err
		}
		var stale *ssh.Client
		p.mu.Lock()
		if oldKey, ok := p.byHost[hostKey]; ok && oldKey != key {
			if oldClient, exists := p.clients[oldKey]; exists {
				stale = oldClient
				delete(p.clients, oldKey)
			}
		}
		p.clients[key] = c
		p.byHost[hostKey] = key
		p.mu.Unlock()
		if stale != nil {
			_ = stale.Close()
		}
		return c, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*ssh.Client), nil
}

func (p *SSHPool) evict(key string, client *ssh.Client) {
	p.mu.Lock()
	if cur, ok := p.clients[key]; ok && cur == client {
		delete(p.clients, key)
	}
	p.mu.Unlock()
	_ = client.Close()
}

func openSessionWithContext(ctx context.Context, client *ssh.Client) (*ssh.Session, error) {
	type res struct {
		sess *ssh.Session
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		s, err := client.NewSession()
		ch <- res{sess: s, err: err}
	}()
	select {
	case r := <-ch:
		return r.sess, r.err
	case <-ctx.Done():
		go func() {
			if r := <-ch; r.sess != nil {
				_ = r.sess.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

func dialSSH(ctx context.Context, target SSHConnTarget) (*ssh.Client, error) {
	authMethods, err := buildAuthMethods(target.Creds)
	if err != nil {
		return nil, err
	}
	hostKeyCB, err := strictHostKeyCallback(target.HostKey)
	if err != nil {
		return nil, err
	}

	port := target.Port
	if port <= 0 {
		port = 22
	}
	addr := net.JoinHostPort(target.Host, fmt.Sprintf("%d", port))
	dialer := net.Dialer{}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("ssh tcp dial %s: %w", addr, err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	cfg := &ssh.ClientConfig{
		User:            target.Username,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCB,
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ssh handshake %s: %w", addr, err)
	}
	_ = conn.SetDeadline(time.Time{}) // clear handshake deadline; per-exec ctx governs ops
	return ssh.NewClient(c, chans, reqs), nil
}

func buildAuthMethods(creds SSHCredentials) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if strings.TrimSpace(creds.PrivateKey) != "" {
		signer, err := ssh.ParsePrivateKey([]byte(creds.PrivateKey))
		if err != nil {
			return nil, fmt.Errorf("parse ssh private key: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if creds.Password != "" {
		methods = append(methods, ssh.Password(creds.Password))
	}
	if len(methods) == 0 {
		return nil, errors.New("no ssh credentials configured")
	}
	return methods, nil
}

func strictHostKeyCallback(expected string) (ssh.HostKeyCallback, error) {
	expected = strings.TrimSpace(expected)
	if expected == "" {
		return nil, errors.New("expected ssh host_key is required")
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(expected))
	if err != nil {
		return nil, fmt.Errorf("invalid stored ssh host_key: %w", err)
	}
	wantBytes := pub.Marshal()
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if !bytes.Equal(key.Marshal(), wantBytes) {
			return fmt.Errorf("ssh host key mismatch: got %s", FingerprintSHA256(key))
		}
		return nil
	}, nil
}

// FingerprintSHA256 returns the OpenSSH-style SHA256:<base64> fingerprint of a public key.
func FingerprintSHA256(key ssh.PublicKey) string {
	sum := sha256.Sum256(key.Marshal())
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// HostKeyProbeTarget describes a host to probe for its SSH host key.
type HostKeyProbeTarget struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

// HostKeyProbeResult holds the probed OpenSSH authorized-key string and fingerprint.
type HostKeyProbeResult struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	HostKey     string `json:"host_key,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Error       string `json:"error,omitempty"`
}

// ProbeHostKeys fetches SSH server host keys concurrently (bounded at 16).
func ProbeHostKeys(ctx context.Context, targets []HostKeyProbeTarget) []HostKeyProbeResult {
	results := make([]HostKeyProbeResult, len(targets))
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup

	for i, t := range targets {
		port := t.Port
		if port <= 0 {
			port = 22
		}
		results[i] = HostKeyProbeResult{Host: t.Host, Port: port}
		wg.Add(1)
		go func(idx int, host string, port int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx].Error = ctx.Err().Error()
				return
			}

			probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()

			addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
			dialer := net.Dialer{}
			conn, err := dialer.DialContext(probeCtx, "tcp", addr)
			if err != nil {
				results[idx].Error = err.Error()
				return
			}
			defer conn.Close()
			if dl, ok := probeCtx.Deadline(); ok {
				_ = conn.SetDeadline(dl)
			}

			var captured ssh.PublicKey
			cfg := &ssh.ClientConfig{
				User: "oasis-probe",
				Auth: []ssh.AuthMethod{ssh.Password("")},
				HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
					captured = key
					return errors.New("host key captured")
				},
			}
			_, _, _, _ = ssh.NewClientConn(conn, addr, cfg)
			if captured == nil {
				results[idx].Error = "failed to capture ssh host key"
				return
			}
			results[idx].HostKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(captured)))
			results[idx].Fingerprint = FingerprintSHA256(captured)
		}(i, t.Host, port)
	}
	wg.Wait()
	return results
}
