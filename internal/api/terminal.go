package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/oasis-ops/oasis/internal/auth"
	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

func isSameHostOrigin(origin, host string) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, host)
}

// handleTerminal proxies interactive PTY sessions over WebSocket, preferring AgentHub
// multiplexing over WSS. CSRF tokens in URL query parameters are strictly forbidden.
func (s *server) handleTerminal(w http.ResponseWriter, r *http.Request) {
	// Security rule: never accept CSRF tokens via query string.
	if r.URL.Query().Has("csrf") || r.URL.Query().Has("csrf_token") {
		http.Error(w, "csrf token must not be passed in URL query parameters", http.StatusBadRequest)
		return
	}

	machineIDStr := r.PathValue("id")
	machineID, err := uuid.Parse(machineIDStr)
	if err != nil {
		http.Error(w, "invalid machine id", http.StatusBadRequest)
		return
	}

	ac := GetAuthContext(r.Context())
	if !ac.Authenticated && ac.AuthError != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	// Enforce Origin checks to prevent Cross-Site WebSocket Hijacking (CSWSH) on cookie auth.
	origin := r.Header.Get("Origin")
	if ac.Authenticated && ac.Principal.Kind == domain.AuthKindWeb {
		if !isSameHostOrigin(origin, r.Host) {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
	} else if origin != "" && !isSameHostOrigin(origin, r.Host) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}

	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // Origin validated strictly above (allowing origin-less native clients)
	})
	if err != nil {
		return
	}
	defer ws.Close(websocket.StatusNormalClosure, "closed")

	// Support first-frame authentication when browser/mobile clients cannot set custom WS headers.
	principal := ac.Principal
	if !ac.Authenticated {
		if s.auth == nil {
			_ = ws.Close(websocket.StatusInternalError, "auth unavailable")
			return
		}
		authCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		_, raw, err := ws.Read(authCtx)
		cancel()
		if err != nil {
			_ = ws.Close(websocket.StatusPolicyViolation, "auth timeout")
			return
		}
		var first struct {
			Type  string `json:"type"`
			Token string `json:"token"`
		}
		if err := json.Unmarshal(raw, &first); err != nil || first.Type != "auth" || first.Token == "" {
			_ = ws.Close(websocket.StatusPolicyViolation, "unauthorized")
			return
		}
		if strings.HasPrefix(first.Token, auth.APITokenPrefix) {
			principal, err = s.auth.AuthenticateAPIToken(r.Context(), first.Token)
		} else {
			principal, err = s.auth.AuthenticateAccessToken(r.Context(), first.Token)
		}
		if err != nil {
			_ = ws.Close(websocket.StatusPolicyViolation, "unauthorized")
			return
		}
	}

	if principal.Role.IsReadOnly() {
		_ = ws.Close(websocket.StatusPolicyViolation, "read-only account cannot open terminal")
		return
	}

	mode := "agent"
	if r.URL.Query().Get("mode") == "ssh" {
		mode = "ssh"
	}
	if s.logger != nil {
		s.logger.Info("terminal.open", "user", principal.Username, "machine_id", machineID.String(), "mode", mode)
	}

	// Emergency SSH fallback mode (?mode=ssh).
	if mode == "ssh" {
		if s.fleet == nil {
			_ = ws.Write(r.Context(), websocket.MessageText, []byte("fleet SSH service unavailable\r\n"))
			return
		}
		sshTerm, err := s.fleet.OpenSSHTerminal(r.Context(), machineID, 120, 32)
		if err != nil {
			if s.logger != nil {
				s.logger.Warn("failed to open SSH terminal", "machine_id", machineID.String(), "err", err)
			}
			_ = ws.Write(r.Context(), websocket.MessageText, []byte("failed to open SSH terminal\r\n"))
			return
		}
		defer sshTerm.Close()

		g, gctx := errgroup.WithContext(r.Context())
		go func() {
			<-gctx.Done()
			_ = sshTerm.Close()
		}()
		g.Go(func() error {
			buf := make([]byte, 4096)
			for {
				n, err := sshTerm.Stdout.Read(buf)
				if n > 0 {
					if werr := ws.Write(gctx, websocket.MessageBinary, buf[:n]); werr != nil {
						return werr
					}
				}
				if err != nil {
					return err
				}
			}
		})
		g.Go(func() error {
			for {
				msgType, data, err := ws.Read(gctx)
				if err != nil {
					return err
				}
				if msgType == websocket.MessageText {
					var ctrl struct {
						Type string `json:"type"`
						Cols int    `json:"cols"`
						Rows int    `json:"rows"`
					}
					if json.Unmarshal(data, &ctrl) == nil && ctrl.Type == "resize" && ctrl.Cols > 0 && ctrl.Cols <= 500 && ctrl.Rows > 0 && ctrl.Rows <= 200 {
						_ = sshTerm.Resize(ctrl.Cols, ctrl.Rows)
						continue
					}
				}
				if _, err := sshTerm.Stdin.Write(data); err != nil {
					return err
				}
			}
		})
		_ = g.Wait()
		return
	}

	if s.hub == nil || !s.hub.IsConnected(machineID) {
		_ = ws.Write(r.Context(), websocket.MessageText, []byte("machine agent offline (use ?mode=ssh for emergency shell)\r\n"))
		return
	}

	termCtx, termCancel := context.WithCancel(r.Context())
	defer termCancel()

	streamID := uuid.NewString()
	outCh := make(chan []byte, 64)
	s.hub.RegisterTermStream(streamID, machineID, func(data []byte) {
		select {
		case outCh <- data:
		default:
		}
	}, termCancel)
	defer s.hub.UnregisterStream(streamID)

	if err := s.hub.SendFrame(termCtx, machineID, protocol.MsgTermOpen, streamID, protocol.TermOpenPayload{
		StreamID: streamID,
		Instance: r.URL.Query().Get("instance"),
		Cols:     120,
		Rows:     32,
	}); err != nil {
		_ = ws.Close(websocket.StatusInternalError, "failed to open remote pty")
		return
	}
	defer func() {
		_ = s.hub.SendFrame(context.Background(), machineID, protocol.MsgTermClose, streamID, protocol.TermClosePayload{StreamID: streamID})
	}()

	// Bound both read & write pumps with errgroup + context so zero goroutines leak.
	g, gctx := errgroup.WithContext(termCtx)
	g.Go(func() error {
		for {
			select {
			case <-gctx.Done():
				return nil
			case data := <-outCh:
				if err := ws.Write(gctx, websocket.MessageBinary, data); err != nil {
					return err
				}
			}
		}
	})
	g.Go(func() error {
		for {
			msgType, data, err := ws.Read(gctx)
			if err != nil {
				return err
			}
			if msgType == websocket.MessageText {
				var ctrl struct {
					Type string `json:"type"`
					Cols int    `json:"cols"`
					Rows int    `json:"rows"`
				}
				if json.Unmarshal(data, &ctrl) == nil && ctrl.Type == "resize" && ctrl.Cols > 0 && ctrl.Cols <= 500 && ctrl.Rows > 0 && ctrl.Rows <= 200 {
					_ = s.hub.SendFrame(gctx, machineID, protocol.MsgTermResize, streamID, protocol.TermResizePayload{
						StreamID: streamID,
						Cols:     ctrl.Cols,
						Rows:     ctrl.Rows,
					})
					continue
				}
			}
			if err := s.hub.SendBinaryTermIn(gctx, machineID, streamID, data); err != nil {
				return err
			}
		}
	})
	_ = g.Wait()
}
