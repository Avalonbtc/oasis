package agent

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

// WSClientConfig configures the agent's outbound WSS connection to the control plane.
type WSClientConfig struct {
	ServerURL         string
	AgentToken        string
	TLSPinSHA256      string
	CAPEM             string
	AgentVersion      string
	HeartbeatInterval time.Duration
	TelemetryInterval time.Duration
	MinBackoff        time.Duration
	MaxBackoff        time.Duration
	Logger            *slog.Logger
	OnUpgradeExit     func()
}

// Client manages the persistent WSS connection, heartbeats, telemetry, event replay,
// log streams, and dispatched operations.
type Client struct {
	cfg      WSClientConfig
	sup      *Supervisor
	sys      SysCollector
	events   *EventLog
	watchdog *Watchdog
	ocExec   *OCExecutor
	autofan  *AutofanController
	binPath  string
	logger   *slog.Logger

	opMu     sync.Mutex
	opCancel map[string]context.CancelFunc

	logMu      sync.Mutex
	logCancels map[string]context.CancelFunc

	termMu sync.Mutex
	terms  map[string]*termSession

	policyDigestMu sync.Mutex
	policyDigest   string
}

func loadPersistedPolicySync(dataDir string) (protocol.PolicySyncPayload, bool) {
	if dataDir == "" {
		return protocol.PolicySyncPayload{}, false
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "policy.json"))
	if err != nil {
		return protocol.PolicySyncPayload{}, false
	}
	var ps protocol.PolicySyncPayload
	if err := json.Unmarshal(raw, &ps); err != nil {
		return protocol.PolicySyncPayload{}, false
	}
	return ps, true
}

func savePersistedPolicySync(dataDir string, ps protocol.PolicySyncPayload) {
	if dataDir == "" {
		return
	}
	raw, err := json.Marshal(ps)
	if err != nil {
		return
	}
	_ = WriteFileAtomic(filepath.Join(dataDir, "policy.json"), raw, 0o600)
}

func (c *Client) loadPolicyDigest() string {
	c.policyDigestMu.Lock()
	defer c.policyDigestMu.Unlock()
	if c.policyDigest != "" {
		return c.policyDigest
	}
	if c.sup != nil && c.sup.dataDir != "" {
		// Only advertise a saved digest when policy.json is present on disk so the
		// server re-syncs watchdog/autofan policy after upgrades or cleared state.
		if ps, ok := loadPersistedPolicySync(c.sup.dataDir); ok {
			if ps.Digest != "" {
				c.policyDigest = ps.Digest
				return c.policyDigest
			}
			if raw, err := os.ReadFile(filepath.Join(c.sup.dataDir, "policy_digest")); err == nil {
				c.policyDigest = strings.TrimSpace(string(raw))
			}
		}
	}
	return c.policyDigest
}

func (c *Client) savePolicySync(ps protocol.PolicySyncPayload) {
	if ps.Digest != "" {
		c.policyDigestMu.Lock()
		c.policyDigest = ps.Digest
		c.policyDigestMu.Unlock()
	}
	if c.sup != nil && c.sup.dataDir != "" {
		savePersistedPolicySync(c.sup.dataDir, ps)
		if ps.Digest != "" {
			_ = WriteFileAtomic(filepath.Join(c.sup.dataDir, "policy_digest"), []byte(ps.Digest+"\n"), 0o600)
		}
	}
}

func slimTelemetryGPUs(gpus []protocol.GPUMetrics) []protocol.GPUMetrics {
	if len(gpus) == 0 {
		return nil
	}
	out := make([]protocol.GPUMetrics, len(gpus))
	for i, g := range gpus {
		out[i] = protocol.GPUMetrics{
			ID:          g.ID,
			Bus:         g.Bus,
			BusID:       g.BusID,
			TempC:       g.TempC,
			MemTempC:    g.MemTempC,
			FanPct:      g.FanPct,
			PowerW:      g.PowerW,
			PowerLimitW: g.PowerLimitW,
			UtilPct:     g.UtilPct,
			CoreMHz:     g.CoreMHz,
			MemMHz:      g.MemMHz,
			CoreMV:      g.CoreMV,
		}
	}
	return out
}

// NewClient constructs a Client bound to the local Supervisor, SysCollector, and EventLog.
func NewClient(cfg WSClientConfig, binPath string, sup *Supervisor, sys SysCollector, events *EventLog, watchdog *Watchdog) *Client {
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 5 * time.Second
	}
	if cfg.TelemetryInterval <= 0 {
		cfg.TelemetryInterval = 5 * time.Second
	}
	if cfg.MinBackoff <= 0 {
		cfg.MinBackoff = time.Second
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 30 * time.Second
	}
	if cfg.AgentVersion == "" {
		cfg.AgentVersion = "2.0.0"
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Client{
		cfg:        cfg,
		sup:        sup,
		sys:        sys,
		events:     events,
		watchdog:   watchdog,
		binPath:    binPath,
		logger:     logger,
		opCancel:   make(map[string]context.CancelFunc),
		logCancels: make(map[string]context.CancelFunc),
		terms:      make(map[string]*termSession),
	}
}

// SetHardwareControllers attaches optional OC and Autofan controllers for PolicySync and jobs.
func (c *Client) SetHardwareControllers(oc *OCExecutor, af *AutofanController) {
	c.ocExec = oc
	c.autofan = af
}

// Run maintains the WSS connection indefinitely with exponential backoff (1s -> 30s, ±20% jitter).
func (c *Client) Run(ctx context.Context) {
	backoff := c.cfg.MinBackoff
	for {
		if ctx.Err() != nil {
			return
		}
		connected, err := c.runOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if connected {
			backoff = c.cfg.MinBackoff
		}
		if err != nil {
			c.logger.Warn("agent wss disconnected; retrying", "err", err, "backoff", backoff)
		}

		// Apply anti-thundering-herd reconnect spread after an established session drops.
		wait := backoff
		if connected && c.cfg.MaxBackoff >= 2*time.Second {
			spreadMax := c.cfg.MaxBackoff
			if spreadMax > 8*time.Second {
				spreadMax = 8 * time.Second
			}
			if spreadMax > c.cfg.MinBackoff {
				wait = c.cfg.MinBackoff + time.Duration(rand.Int64N(int64(spreadMax-c.cfg.MinBackoff)))
			}
		} else {
			// ±20% jitter.
			jitter := 0.8 + rand.Float64()*0.4
			wait = time.Duration(float64(backoff) * jitter)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}

		backoff *= 2
		if backoff > c.cfg.MaxBackoff {
			backoff = c.cfg.MaxBackoff
		}
	}
}

func (c *Client) wsURL() string {
	u := strings.TrimRight(c.cfg.ServerURL, "/")
	switch {
	case strings.HasPrefix(u, "https://"):
		u = "wss://" + strings.TrimPrefix(u, "https://")
	case strings.HasPrefix(u, "http://"):
		u = "ws://" + strings.TrimPrefix(u, "http://")
	}
	if !strings.HasSuffix(u, "/api/v1/agent/connect") {
		u += "/api/v1/agent/connect"
	}
	return u
}

func (c *Client) buildHTTPClient() (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	pin := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(c.cfg.TLSPinSHA256), ":", ""))
	if c.cfg.CAPEM != "" || pin != "" {
		tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
		if c.cfg.CAPEM != "" {
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM([]byte(c.cfg.CAPEM)) {
				return nil, errors.New("invalid agent ca_pem")
			}
			tlsCfg.RootCAs = pool
		}
		if pin != "" {
			tlsCfg.InsecureSkipVerify = true
			rootPool := tlsCfg.RootCAs
			tlsCfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if len(rawCerts) == 0 {
					return errors.New("server presented no TLS certificate")
				}
				sum := sha256.Sum256(rawCerts[0])
				got := hex.EncodeToString(sum[:])
				if got != pin {
					return fmt.Errorf("TLS certificate pin mismatch: got %s, want %s", got, pin)
				}
				cert, err := x509.ParseCertificate(rawCerts[0])
				if err != nil {
					return fmt.Errorf("parse server TLS certificate: %w", err)
				}
				now := time.Now()
				if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
					return errors.New("server TLS certificate is expired or not yet valid")
				}
				if rootPool != nil {
					if _, err := cert.Verify(x509.VerifyOptions{Roots: rootPool, CurrentTime: now}); err != nil {
						return fmt.Errorf("verify server TLS certificate against ca_pem: %w", err)
					}
				}
				return nil
			}
		}
		tr.TLSClientConfig = tlsCfg
	}
	return &http.Client{Transport: tr}, nil
}

func (c *Client) runOnce(parentCtx context.Context) (bool, error) {
	httpClient, err := c.buildHTTPClient()
	if err != nil {
		return false, err
	}
	defer httpClient.CloseIdleConnections()
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+c.cfg.AgentToken)

	dialCtx, dialCancel := context.WithTimeout(parentCtx, 15*time.Second)
	ws, _, err := websocket.Dial(dialCtx, c.wsURL(), &websocket.DialOptions{
		HTTPHeader:           hdr,
		HTTPClient:           httpClient,
		CompressionMode:      websocket.CompressionNoContextTakeover,
		CompressionThreshold: 256,
	})
	dialCancel()
	if err != nil {
		return false, fmt.Errorf("dial: %w", err)
	}
	defer ws.Close(websocket.StatusNormalClosure, "closing")
	ws.SetReadLimit(4 * 1024 * 1024)

	var writeMu sync.Mutex
	var lastOutboundNano atomic.Int64
	sendFrame := func(ctx context.Context, msgType protocol.MsgType, id string, payload any) error {
		frame, err := protocol.MarshalEnvelope(msgType, id, payload)
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		err = ws.Write(wctx, websocket.MessageText, frame)
		if err == nil {
			lastOutboundNano.Store(time.Now().UnixNano())
		}
		return err
	}
	sendBinary := func(ctx context.Context, frame []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		err := ws.Write(wctx, websocket.MessageBinary, frame)
		if err == nil {
			lastOutboundNano.Store(time.Now().UnixNano())
		}
		return err
	}

	// Send Hello and wait for HelloAck.
	hw := c.sys.Hardware()
	helloSentHardware := hw != nil
	helloSentGPUs := hw != nil && len(hw.GPUs) > 0
	hello := protocol.HelloPayload{
		AgentVersion: c.cfg.AgentVersion,
		BootID:       c.sys.BootID(),
		UptimeSec:    c.sys.UptimeSec(),
		PolicyDigest: c.loadPolicyDigest(),
		Hardware:     hw,
		Instances:    c.sup.InstanceStates(),
	}
	if err := sendFrame(parentCtx, protocol.MsgHello, "hello", hello); err != nil {
		return false, fmt.Errorf("send hello: %w", err)
	}

	ackCtx, ackCancel := context.WithTimeout(parentCtx, 10*time.Second)
	_, rawAck, err := ws.Read(ackCtx)
	ackCancel()
	if err != nil {
		return false, fmt.Errorf("read hello.ack: %w", err)
	}
	var ackEnv protocol.Envelope
	if err := json.Unmarshal(rawAck, &ackEnv); err != nil || ackEnv.Type != protocol.MsgHelloAck {
		return false, fmt.Errorf("unexpected handshake frame: %s", string(rawAck))
	}
	ack, err := protocol.UnmarshalPayload[protocol.HelloAckPayload](ackEnv)
	if err != nil {
		return false, err
	}

	// Replay buffered offline events strictly newer than server's last_event_seq cursor.
	lastSentSeq := ack.LastEventSeq
	var evSeqMu sync.Mutex
	flushEvents := func(ctx context.Context) {
		if c.events == nil {
			return
		}
		evSeqMu.Lock()
		since := lastSentSeq
		evSeqMu.Unlock()
		pending := c.events.PendingSince(since)
		if len(pending) == 0 {
			return
		}
		if err := sendFrame(ctx, protocol.MsgEvents, "", protocol.EventsPayload{Events: pending}); err == nil {
			maxSeq := since
			for _, ev := range pending {
				if ev.Seq > maxSeq {
					maxSeq = ev.Seq
				}
			}
			evSeqMu.Lock()
			if maxSeq > lastSentSeq {
				lastSentSeq = maxSeq
			}
			evSeqMu.Unlock()
		}
	}
	flushEvents(parentCtx)

	sessCtx, sessCancel := context.WithCancel(parentCtx)
	defer func() {
		sessCancel()
		c.cancelAllLogStreams()
		c.closeAllTerminals()
	}()

	// Live event forwarder: push newly emitted events immediately over WSS.
	if c.events != nil {
		evCh := c.events.NotifyCh()
		go func() {
			for {
				select {
				case <-sessCtx.Done():
					return
				case <-evCh:
					flushEvents(sessCtx)
				}
			}
		}()
	}

	// Periodic WS Ping liveness check to detect half-open connections.
	go func() {
		pingInterval := 3 * c.cfg.HeartbeatInterval
		if pingInterval < 15*time.Second {
			pingInterval = 15 * time.Second
		}
		t := time.NewTicker(pingInterval)
		defer t.Stop()
		for {
			select {
			case <-sessCtx.Done():
				return
			case <-t.C:
				pctx, pcancel := context.WithTimeout(sessCtx, 10*time.Second)
				err := ws.Ping(pctx)
				pcancel()
				if err != nil {
					c.logger.Warn("agent ws ping failed; closing session", "err", err)
					sessCancel()
					return
				}
			}
		}
	}()

	// Heartbeat loop (skipped when another outbound frame was already sent recently).
	go func() {
		t := time.NewTicker(c.cfg.HeartbeatInterval)
		defer t.Stop()
		consecutiveErrs := 0
		for {
			select {
			case <-sessCtx.Done():
				return
			case <-t.C:
				if last := lastOutboundNano.Load(); last > 0 && time.Since(time.Unix(0, last)) < c.cfg.HeartbeatInterval {
					continue
				}
				if err := sendFrame(sessCtx, protocol.MsgHeartbeat, "", protocol.HeartbeatPayload{UptimeSec: c.sys.UptimeSec()}); err != nil {
					consecutiveErrs++
					if consecutiveErrs >= 2 {
						sessCancel()
						return
					}
				} else {
					consecutiveErrs = 0
				}
			}
		}
	}()

	// Telemetry loop using Go's monotonic clock for sample_age_ms + GPU overheat events.
	go func() {
		var overheatMu sync.Mutex
		lastOverheat := make(map[string]time.Time)
		var lastSentAddresses []string

		sendTel := func() {
			sampledAt := time.Now()
			sysM := c.sys.Collect()
			c.sup.UpdateHiveGPUStats(sysM.GPUs)
			minM := c.sup.CollectMetrics(sessCtx)
			if len(sysM.Software) > 0 {
				managedByPID := make(map[int]string)
				for _, st := range c.sup.InstanceStates() {
					if st.PID > 0 {
						managedByPID[st.PID] = st.Instance
					}
				}
				managedByPGID := c.sup.ManagedProcessGroups()
				for i := range sysM.Software {
					if instName, ok := managedByPID[sysM.Software[i].PID]; ok {
						sysM.Software[i].ManagedInstance = instName
						sysM.Software[i].AdoptionRequired = false
					} else if pgid := processPGID(sysM.Software[i].PID); pgid > 0 {
						if instName, ok := managedByPGID[pgid]; ok {
							sysM.Software[i].ManagedInstance = instName
							sysM.Software[i].AdoptionRequired = false
						}
					}
				}
			}
			ageMS := time.Since(sampledAt).Milliseconds()
			if ageMS < 0 {
				ageMS = 0
			}
			wireSys := sysM
			if helloSentHardware {
				wireSys.GPUDrivers = nil
				wireSys.MemoryTotalB = nil
				wireSys.LogicalCPUs = 0
			}
			if helloSentGPUs && len(sysM.GPUs) > 0 {
				wireSys.GPUs = slimTelemetryGPUs(sysM.GPUs)
			}
			var nextSentAddresses []string
			if len(sysM.Addresses) > 0 {
				if slices.Equal(sysM.Addresses, lastSentAddresses) {
					wireSys.Addresses = nil
				} else {
					nextSentAddresses = slices.Clone(sysM.Addresses)
				}
			}
			tel := protocol.TelemetryPayload{
				BootID:      c.sys.BootID(),
				SampleAgeMS: ageMS,
				System:      wireSys,
				Mining:      minM,
			}
			if err := sendFrame(sessCtx, protocol.MsgTelemetry, "", tel); err != nil {
				if sessCtx.Err() == nil {
					c.logger.Warn("send telemetry frame failed", "err", err)
				}
			} else if nextSentAddresses != nil {
				lastSentAddresses = nextSentAddresses
			}

			if c.events != nil {
				for _, g := range sysM.GPUs {
					if g.TempC != nil && *g.TempC >= 85 {
						overheatMu.Lock()
						last, seen := lastOverheat[g.ID]
						shouldEmit := !seen || time.Since(last) > 5*time.Minute
						if shouldEmit {
							lastOverheat[g.ID] = time.Now()
						}
						overheatMu.Unlock()
						if shouldEmit {
							_, _ = c.events.Emit("warning", "gpu.overheat", "", map[string]any{
								"gpu_id": g.ID,
								"temp_c": *g.TempC,
							})
						}
					}
				}
			}
		}
		sendTel()
		t := time.NewTicker(c.cfg.TelemetryInterval)
		defer t.Stop()
		for {
			select {
			case <-sessCtx.Done():
				return
			case <-t.C:
				sendTel()
			}
		}
	}()

	// Inbound dispatch loop.
	for {
		msgType, raw, err := ws.Read(sessCtx)
		if err != nil {
			return true, err
		}
		if msgType == websocket.MessageBinary {
			if op, streamID, data, ok := protocol.DecodeBinaryTermFrame(raw); ok && op == protocol.BinOpTermIn {
				c.termMu.Lock()
				ts := c.terms[streamID]
				c.termMu.Unlock()
				if ts != nil {
					ts.write(data)
				}
			}
			continue
		}
		var env protocol.Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}
		switch env.Type {
		case protocol.MsgOpDispatch:
			op, err := protocol.UnmarshalPayload[protocol.OpDispatch](env)
			if err != nil {
				continue
			}
			go c.handleOp(sessCtx, op, sendFrame, httpClient)

		case protocol.MsgOpCancel:
			cancelMsg, err := protocol.UnmarshalPayload[protocol.OpCancel](env)
			if err != nil {
				continue
			}
			c.opMu.Lock()
			if fn, ok := c.opCancel[cancelMsg.OperationID]; ok {
				fn()
			}
			c.opMu.Unlock()

		case protocol.MsgPolicySync:
			ps, err := protocol.UnmarshalPayload[protocol.PolicySyncPayload](env)
			if err != nil {
				continue
			}
			prevDigest := c.loadPolicyDigest()
			c.savePolicySync(ps)
			if c.watchdog != nil {
				c.watchdog.UpdatePolicy(ps.Policy)
			}
			if c.autofan != nil && ps.Autofan != nil {
				c.autofan.UpdatePolicy(*ps.Autofan)
			}
			if c.ocExec != nil && ps.OC != nil && ps.OC.Enabled && (ps.Digest == "" || ps.Digest != prevDigest) {
				go func(profile protocol.OCProfile) {
					_, _ = c.ocExec.Apply(sessCtx, profile, c.sys.Collect().GPUs)
				}(*ps.OC)
			}

		case protocol.MsgLogStart:
			ls, err := protocol.UnmarshalPayload[protocol.LogStartPayload](env)
			if err != nil {
				continue
			}
			c.startLogStream(sessCtx, ls, sendFrame)

		case protocol.MsgLogStop:
			ls, err := protocol.UnmarshalPayload[protocol.LogStopPayload](env)
			if err != nil {
				continue
			}
			c.stopLogStream(ls.StreamID)

		case protocol.MsgTermOpen:
			req, err := protocol.UnmarshalPayload[protocol.TermOpenPayload](env)
			if err != nil {
				continue
			}
			c.openTerminal(sessCtx, req, sendFrame, sendBinary)

		case protocol.MsgTermIn:
			req, err := protocol.UnmarshalPayload[protocol.TermInPayload](env)
			if err != nil {
				continue
			}
			c.termMu.Lock()
			ts := c.terms[req.StreamID]
			c.termMu.Unlock()
			if ts != nil {
				ts.write(req.Data)
			}

		case protocol.MsgTermResize:
			req, err := protocol.UnmarshalPayload[protocol.TermResizePayload](env)
			if err != nil {
				continue
			}
			c.termMu.Lock()
			ts := c.terms[req.StreamID]
			c.termMu.Unlock()
			if ts != nil {
				ts.resize(req.Cols, req.Rows)
			}

		case protocol.MsgTermClose:
			req, err := protocol.UnmarshalPayload[protocol.TermClosePayload](env)
			if err != nil {
				continue
			}
			c.closeTerminal(req.StreamID)
		}
	}
}

func (c *Client) handleOp(sessCtx context.Context, op protocol.OpDispatch, sendFrame func(context.Context, protocol.MsgType, string, any) error, httpClients ...*http.Client) {
	opCtx, cancel := context.WithCancel(sessCtx)
	c.opMu.Lock()
	c.opCancel[op.OperationID] = cancel
	c.opMu.Unlock()
	defer func() {
		cancel()
		c.opMu.Lock()
		delete(c.opCancel, op.OperationID)
		c.opMu.Unlock()
	}()

	res := protocol.OpResult{OperationID: op.OperationID, Status: "succeeded"}
	switch op.Kind {
	case "apply":
		var p ApplyPayload
		if err := json.Unmarshal(op.Payload, &p); err != nil {
			res.Status = "failed"
			res.Error = err.Error()
		} else if err := c.sup.ApplyDeployment(opCtx, p); err != nil {
			res.Status = "failed"
			res.Error = err.Error()
		} else {
			res.Output = fmt.Sprintf("applied sheet %s (%d task(s))", p.SheetName, len(p.Tasks))
		}

	case "command":
		var p CommandPayload
		if err := json.Unmarshal(op.Payload, &p); err != nil {
			res.Status = "failed"
			res.Error = err.Error()
		} else {
			out, trunc, err := RunCommand(opCtx, p)
			res.Output = out
			res.Truncated = trunc
			if err != nil {
				if errors.Is(err, context.Canceled) {
					res.Status = "cancelled"
				} else {
					res.Status = "failed"
				}
				res.Error = err.Error()
			}
		}

	case "adopt":
		var p AdoptPayload
		if err := json.Unmarshal(op.Payload, &p); err != nil {
			res.Status = "failed"
			res.Error = err.Error()
		} else if err := c.sup.AdoptInstance(opCtx, p); err != nil {
			res.Status = "failed"
			res.Error = err.Error()
		} else {
			res.Output = fmt.Sprintf("adopted instance %s (pid %d)", p.Instance, p.PID)
		}

	case "miner":
		var p protocol.MinerOpPayload
		if err := json.Unmarshal(op.Payload, &p); err != nil {
			res.Status = "failed"
			res.Error = err.Error()
		} else {
			var err error
			switch p.Action {
			case "start":
				err = c.sup.StartInstance(opCtx, p.Instance)
			case "stop":
				err = c.sup.StopInstance(opCtx, p.Instance)
			case "restart":
				err = c.sup.RestartInstance(opCtx, p.Instance)
			default:
				err = fmt.Errorf("unknown miner action: %s", p.Action)
			}
			if err != nil {
				res.Status = "failed"
				res.Error = err.Error()
			}
		}

	case "oc":
		var p protocol.OCProfile
		if err := json.Unmarshal(op.Payload, &p); err != nil {
			res.Status = "failed"
			res.Error = err.Error()
		} else {
			exec := c.ocExec
			if exec == nil {
				exec = NewOCExecutor()
			}
			out, err := exec.Apply(opCtx, p, c.sys.Collect().GPUs)
			res.Output = out
			if err != nil {
				res.Status = "failed"
				res.Error = err.Error()
			}
		}

	case "autofan":
		var p protocol.AutofanPolicy
		if err := json.Unmarshal(op.Payload, &p); err != nil {
			res.Status = "failed"
			res.Error = err.Error()
		} else {
			if c.autofan != nil {
				c.autofan.UpdatePolicy(p)
				c.autofan.Step(opCtx, c.sys.Collect().GPUs)
			}
			res.Output = formatAutofanSummary(p)
		}

	case "upgrade_agent":
		var p protocol.UpgradeAgentPayload
		if err := json.Unmarshal(op.Payload, &p); err != nil {
			res.Status = "failed"
			res.Error = err.Error()
		} else if err := PerformSelfUpgrade(opCtx, c.binPath, p, httpClients...); err != nil {
			res.Status = "failed"
			res.Error = err.Error()
		} else {
			res.Output = "binary updated; restarting agent"
			_ = sendFrame(context.Background(), protocol.MsgOpResult, op.OperationID, res)
			if c.cfg.OnUpgradeExit != nil {
				go func() {
					time.Sleep(200 * time.Millisecond)
					c.cfg.OnUpgradeExit()
				}()
			}
			return
		}

	default:
		res.Status = "failed"
		res.Error = "unsupported operation kind: " + op.Kind
	}

	_ = sendFrame(context.Background(), protocol.MsgOpResult, op.OperationID, res)
}

func (c *Client) startLogStream(sessCtx context.Context, ls protocol.LogStartPayload, sendFrame func(context.Context, protocol.MsgType, string, any) error) {
	rl := c.sup.GetLog(ls.Instance)
	if rl == nil {
		return
	}
	c.stopLogStream(ls.StreamID)
	lctx, cancel := context.WithCancel(sessCtx)
	c.logMu.Lock()
	c.logCancels[ls.StreamID] = cancel
	c.logMu.Unlock()

	go func() {
		defer func() {
			cancel()
			c.logMu.Lock()
			delete(c.logCancels, ls.StreamID)
			c.logMu.Unlock()
		}()
		// Subscribe before snapshotting so no lines emitted in between are lost.
		ch, unsub := rl.Subscribe()
		defer unsub()
		tail := rl.TailLines(ls.TailLines)
		fallback := c.sup.InstanceLogFallback(lctx, ls.Instance, tail != "")
		initial := tail
		if fallback != "" {
			if initial != "" && !strings.HasSuffix(initial, "\n") {
				initial += "\n"
			}
			initial += fallback
		}
		if initial != "" {
			_ = sendFrame(lctx, protocol.MsgLogChunk, ls.StreamID, protocol.LogChunkPayload{
				StreamID: ls.StreamID,
				Instance: ls.Instance,
				Data:     initial,
			})
		}
		const (
			coalesceWindow = 40 * time.Millisecond
			coalesceMax    = 32 * 1024
		)
		var buf strings.Builder
		flushBuf := func() {
			if buf.Len() == 0 {
				return
			}
			_ = sendFrame(lctx, protocol.MsgLogChunk, ls.StreamID, protocol.LogChunkPayload{
				StreamID: ls.StreamID,
				Instance: ls.Instance,
				Data:     buf.String(),
			})
			buf.Reset()
		}
		var flushCh <-chan time.Time
		timer := time.NewTimer(coalesceWindow)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		defer timer.Stop()

		for {
			select {
			case <-lctx.Done():
				flushBuf()
				return
			case chunk, ok := <-ch:
				if !ok {
					flushBuf()
					return
				}
				buf.WriteString(chunk)
				if buf.Len() >= coalesceMax {
					flushBuf()
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					flushCh = nil
				} else if flushCh == nil {
					timer.Reset(coalesceWindow)
					flushCh = timer.C
				}
			case <-flushCh:
				flushBuf()
				flushCh = nil
			}
		}
	}()
}

func (c *Client) stopLogStream(streamID string) {
	c.logMu.Lock()
	if fn, ok := c.logCancels[streamID]; ok {
		fn()
		delete(c.logCancels, streamID)
	}
	c.logMu.Unlock()
}

func (c *Client) cancelAllLogStreams() {
	c.logMu.Lock()
	for id, fn := range c.logCancels {
		fn()
		delete(c.logCancels, id)
	}
	c.logMu.Unlock()
}

func (c *Client) closeTerminal(streamID string) {
	c.termMu.Lock()
	ts := c.terms[streamID]
	delete(c.terms, streamID)
	c.termMu.Unlock()
	if ts != nil {
		ts.close()
	}
}

func (c *Client) closeAllTerminals() {
	c.termMu.Lock()
	list := make([]*termSession, 0, len(c.terms))
	for id, ts := range c.terms {
		list = append(list, ts)
		delete(c.terms, id)
	}
	c.termMu.Unlock()
	for _, ts := range list {
		ts.close()
	}
}
