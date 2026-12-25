package api

import (
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/oasis-ops/oasis/internal/auth"
	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/vault"
)

const (
	// SessionCookieName is the HttpOnly cookie carrying web session tokens.
	SessionCookieName = "oasis_session"
	// CSRFHeaderName is the required header for mutating cookie-authenticated requests.
	CSRFHeaderName = "X-CSRF-Token"
	// ServerTimeHeader carries the server's UTC clock for client offset calibration.
	ServerTimeHeader = "X-Oasis-Time"
)

type ctxKey int

const (
	authCtxKey ctxKey = iota
	clientIPCtxKey
)

// AuthContext holds the resolved caller identity for a request.
type AuthContext struct {
	Principal    domain.Principal
	CSRFToken    string
	SessionToken string
	Authenticated bool
	AuthError    error
}

// GetAuthContext retrieves the AuthContext attached by AuthMiddleware.
func GetAuthContext(ctx context.Context) AuthContext {
	ac, _ := ctx.Value(authCtxKey).(AuthContext)
	return ac
}

// ClientIP retrieves the client source IP captured by RequestLoggerMiddleware.
func ClientIP(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPCtxKey).(string)
	return ip
}

// ServerClockMiddleware adds X-Oasis-Time (UTC RFC3339Nano) to every HTTP response.
func ServerClockMiddleware(nowFn func() time.Time) func(http.Handler) http.Handler {
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(ServerTimeHeader, nowFn().UTC().Format(time.RFC3339Nano))
			next.ServeHTTP(w, r)
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

// RequestLoggerMiddleware captures source IP, recovers panics, and emits structured slog access logs.
func RequestLoggerMiddleware(logger *slog.Logger, trustProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ip := extractClientIP(r, trustProxy)
			ctx := context.WithValue(r.Context(), clientIPCtxKey, ip)
			sr := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

			defer func() {
				if rec := recover(); rec != nil {
					if logger != nil {
						logger.Error("http handler panic", "method", r.Method, "path", r.URL.Path, "panic", rec)
					}
					http.Error(sr, `{"title":"Internal Server Error","status":500,"detail":"internal server error"}`, http.StatusInternalServerError)
				}
				if logger != nil {
					durMS := time.Since(start).Milliseconds()
					isHighFreqPoll := r.Method == http.MethodGet && sr.status < 400 && durMS < 500 &&
						(r.URL.Path == "/api/v1/telemetry" || r.URL.Path == "/api/v1/machines" || r.URL.Path == "/api/v1/bootstrap")
					if isHighFreqPoll {
						logger.Debug("http request",
							"method", r.Method,
							"path", r.URL.Path,
							"status", sr.status,
							"duration_ms", durMS,
							"remote_ip", ip,
						)
					} else {
						logger.Info("http request",
							"method", r.Method,
							"path", r.URL.Path,
							"status", sr.status,
							"duration_ms", durMS,
							"remote_ip", ip,
						)
					}
				}
			}()

			next.ServeHTTP(sr, r.WithContext(ctx))
		})
	}
}

// AuthMiddleware inspects Authorization Bearer tokens or the oasis_session cookie
// and attaches AuthContext without rejecting unauthenticated public requests.
func AuthMiddleware(authSvc *auth.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authSvc == nil {
				next.ServeHTTP(w, r)
				return
			}

			var ac AuthContext
			if hdr := strings.TrimSpace(r.Header.Get("Authorization")); hdr != "" {
				if scheme, token, ok := strings.Cut(hdr, " "); ok && strings.EqualFold(scheme, "Bearer") {
					token = strings.TrimSpace(token)
					var (
						p   domain.Principal
						err error
					)
					if strings.HasPrefix(token, auth.APITokenPrefix) {
						p, err = authSvc.AuthenticateAPIToken(r.Context(), token)
					} else {
						p, err = authSvc.AuthenticateAccessToken(r.Context(), token)
					}
					if err != nil {
						ac.AuthError = err
					} else {
						ac.Principal = p
						ac.Authenticated = true
					}
				} else {
					ac.AuthError = domain.NewError(domain.ErrUnauthorized, "invalid authorization header")
				}
			} else if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
				p, csrf, err := authSvc.AuthenticateWeb(r.Context(), c.Value)
				if err != nil {
					ac.AuthError = err
				} else {
					ac.Principal = p
					ac.CSRFToken = csrf
					ac.SessionToken = c.Value
					ac.Authenticated = true
				}
			}

			ctx := context.WithValue(r.Context(), authCtxKey, ac)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func requireAuth(ctx context.Context) (AuthContext, error) {
	ac := GetAuthContext(ctx)
	if !ac.Authenticated {
		if ac.AuthError != nil {
			return AuthContext{}, ac.AuthError
		}
		return AuthContext{}, domain.NewError(domain.ErrUnauthorized, "authentication required")
	}
	return ac, nil
}

func requireCSRFIfWeb(ac AuthContext, csrfHeader string) error {
	if ac.Principal.Kind != domain.AuthKindWeb {
		return nil
	}
	if csrfHeader == "" || !vault.EqualConstantTime(csrfHeader, ac.CSRFToken) {
		return domain.NewError(domain.ErrCSRFInvalid, "invalid or missing CSRF token")
	}
	return nil
}

// ReadOnlyGuardMiddleware strictly blocks mutating operations, API tokens, MCP, and terminals
// for users with RoleViewer while keeping read-only monitoring and self-session lifecycle open.
func ReadOnlyGuardMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ac := GetAuthContext(r.Context())
			if !ac.Authenticated || !ac.Principal.Role.IsReadOnly() {
				next.ServeHTTP(w, r)
				return
			}

			path := r.URL.Path
			if path == "/api/v1/auth/tokens" ||
				strings.HasPrefix(path, "/api/v1/auth/tokens/") ||
				path == "/mcp" ||
				strings.HasPrefix(path, "/mcp/") ||
				strings.HasSuffix(path, "/terminal") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"title":"Forbidden","status":403,"detail":"read-only account cannot access this resource"}`))
				return
			}

			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}

			// Allow only self-session management for read-only accounts.
			if (r.Method == http.MethodPost && (path == "/api/v1/auth/logout" || path == "/api/v1/auth/device/logout" || path == "/api/v1/auth/device/refresh")) ||
				(r.Method == http.MethodPut && path == "/api/v1/auth/devices/current/push-token") ||
				(r.Method == http.MethodDelete && strings.HasPrefix(path, "/api/v1/auth/devices/") && !strings.Contains(strings.TrimPrefix(path, "/api/v1/auth/devices/"), "/")) {
				next.ServeHTTP(w, r)
				return
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"title":"Forbidden","status":403,"detail":"read-only account cannot perform write or control actions"}`))
		})
	}
}

// GzipMiddleware compresses eligible HTTP responses using a pooled BestSpeed gzip writer.
// Automatically skips SSE, WebSockets, downloads, HEAD, and already-encoded responses.
func GzipMiddleware(next http.Handler) http.Handler {
	pool := sync.Pool{
		New: func() any {
			zw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
			return zw
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead ||
			!strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			strings.EqualFold(r.Header.Get("Upgrade"), "websocket") ||
			r.URL.Path == "/api/v1/stream" ||
			r.URL.Path == "/api/v1/agent/connect" ||
			strings.HasSuffix(r.URL.Path, "/terminal") ||
			strings.HasPrefix(r.URL.Path, "/downloads/agent/") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		gzw := &gzipResponseWriter{ResponseWriter: w, pool: &pool}
		defer gzw.close()
		next.ServeHTTP(gzw, r)
	})
}

type gzipResponseWriter struct {
	http.ResponseWriter
	pool        *sync.Pool
	zw          *gzip.Writer
	wroteHeader bool
	skip        bool
}

func (g *gzipResponseWriter) initWriter(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	if code == http.StatusNoContent || code == http.StatusNotModified || g.Header().Get("Content-Encoding") != "" {
		g.skip = true
		g.ResponseWriter.WriteHeader(code)
		return
	}
	ct := g.Header().Get("Content-Type")
	if strings.HasPrefix(ct, "text/event-stream") ||
		strings.HasPrefix(ct, "image/") ||
		strings.HasPrefix(ct, "font/") ||
		strings.HasPrefix(ct, "video/") ||
		strings.HasPrefix(ct, "audio/") ||
		strings.HasPrefix(ct, "application/zip") ||
		strings.HasPrefix(ct, "application/gzip") ||
		strings.HasPrefix(ct, "application/octet-stream") {
		g.skip = true
		g.ResponseWriter.WriteHeader(code)
		return
	}
	g.Header().Del("Content-Length")
	g.Header().Set("Content-Encoding", "gzip")
	zw := g.pool.Get().(*gzip.Writer)
	zw.Reset(g.ResponseWriter)
	g.zw = zw
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	g.initWriter(code)
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.initWriter(http.StatusOK)
	}
	if g.skip || g.zw == nil {
		return g.ResponseWriter.Write(p)
	}
	return g.zw.Write(p)
}

func (g *gzipResponseWriter) Flush() {
	if g.zw != nil {
		_ = g.zw.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return g.ResponseWriter
}

func (g *gzipResponseWriter) close() {
	if g.zw != nil {
		_ = g.zw.Close()
		g.zw.Reset(io.Discard)
		g.pool.Put(g.zw)
		g.zw = nil
	}
}

func extractClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			// Take the rightmost non-empty IP appended by the trusted reverse proxy
			// rather than the spoofable leftmost client-supplied value.
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				if trimmed := strings.TrimSpace(parts[i]); trimmed != "" {
					return trimmed
				}
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
