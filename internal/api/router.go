package api

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/oasis-ops/oasis/internal/agenthub"
	"github.com/oasis-ops/oasis/internal/auth"
	"github.com/oasis-ops/oasis/internal/fleet"
	"github.com/oasis-ops/oasis/internal/flights"
	"github.com/oasis-ops/oasis/internal/jobs"
	"github.com/oasis-ops/oasis/internal/notify"
	"github.com/oasis-ops/oasis/internal/schedules"
	"github.com/oasis-ops/oasis/internal/stream"
)

// ServerConfig configures HTTP server middleware, agent downloads, and OpenAPI metadata.
type ServerConfig struct {
	Version        string
	InsecureCookie bool
	TrustProxy     bool
	AgentBinDir    string
	WebDistDir     string
	Now            func() time.Time
}

// Dependencies holds optional control-plane services wired into the HTTP router.
// Passing nil services is supported for exporting the OpenAPI schema.
type Dependencies struct {
	Auth                *auth.Service
	Fleet               *fleet.Service
	Flights             *flights.Service
	Jobs                *jobs.Scheduler
	Hub                 *agenthub.Hub
	Stream              *stream.Hub
	Notify              *notify.Engine
	PushRelay           http.Handler
	Schedules           *schedules.Service
	Telemetry           TelemetryReader
	TelemetryCacheEpoch *CacheEpoch
}

type server struct {
	cfg           ServerConfig
	auth          *auth.Service
	fleet         *fleet.Service
	flights       *flights.Service
	jobs          *jobs.Scheduler
	hub           *agenthub.Hub
	stream        *stream.Hub
	notify        *notify.Engine
	schedules     *schedules.Service
	telemetry     TelemetryReader
	enrollLimiter *enrollRateLimiter
	telCache       *telemetrySnapshotCache
	fleetHistCache *fleetHistoryCache
	logger         *slog.Logger
	now           func() time.Time
}

// NewServer constructs the HTTP handler and Huma v2 OpenAPI 3.1 API specification.
func NewServer(cfg ServerConfig, deps Dependencies, logger *slog.Logger) (http.Handler, huma.API) {
	if cfg.Version == "" {
		cfg.Version = "2.0.0"
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}

	mux := http.NewServeMux()

	humaCfg := huma.DefaultConfig("Oasis Control Plane API", cfg.Version)
	humaCfg.OpenAPI.OpenAPI = "3.1.0"
	humaCfg.Info.Description = "Self-hosted fleet management control plane for Linux CPU/GPU mining rigs."
	humaCfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"cookieAuth": {
			Type:        "apiKey",
			In:          "cookie",
			Name:        SessionCookieName,
			Description: "Web browser HttpOnly session cookie (requires X-CSRF-Token on mutating requests).",
		},
		"bearerAuth": {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT or oat_ API token",
			Description:  "Device access JWT (15m) or API token prefixed with oat_.",
		},
	}

	humaAPI := humago.New(mux, humaCfg)
	s := &server{
		cfg:       cfg,
		auth:      deps.Auth,
		fleet:     deps.Fleet,
		flights:   deps.Flights,
		jobs:      deps.Jobs,
		hub:       deps.Hub,
		stream:    deps.Stream,
		notify:    deps.Notify,
		schedules: deps.Schedules,
		telemetry:     deps.Telemetry,
		enrollLimiter: newEnrollRateLimiter(),
		telCache:       newTelemetrySnapshotCache(2*time.Second, deps.TelemetryCacheEpoch),
		fleetHistCache: newFleetHistoryCache(30 * time.Second),
		logger:         logger,
		now:           cfg.Now,
	}
	s.registerAuthRoutes(humaAPI)
	s.registerFarmRoutes(humaAPI)
	s.registerFleetRoutes(humaAPI)
	s.registerOCRoutes(humaAPI)
	s.registerFlightRoutes(humaAPI)
	s.registerJobRoutes(humaAPI)
	s.registerScheduleRoutes(humaAPI)
	s.registerTelemetryRoutes(humaAPI)
	s.registerAlertRoutes(humaAPI)

	// SSE real-time stream (authenticated).
	if deps.Stream != nil {
		mux.HandleFunc("GET /api/v1/stream", func(w http.ResponseWriter, r *http.Request) {
			ac, err := requireAuth(r.Context())
			if err != nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			deps.Stream.ServeHTTPForUser(w, r, ac.Principal.UserID)
		})
	}

	// Interactive WebSocket terminal (AgentHub multiplexed; forbids query-param CSRF).
	mux.HandleFunc("GET /api/v1/machines/{id}/terminal", s.handleTerminal)

	// Streamable HTTP MCP endpoint (Bearer auth required).
	mux.Handle("/mcp", s.buildMCPHandler())

	// Static agent binary downloads (strict whitelist, no directory traversal).
	mux.HandleFunc("GET /downloads/agent/{file}", s.handleAgentDownload)

	// Wrap REST middleware from innermost to outermost.
	var restHandler http.Handler = mux
	restHandler = s.telemetryCacheMiddleware(restHandler)
	restHandler = ReadOnlyGuardMiddleware()(restHandler)
	restHandler = AuthMiddleware(deps.Auth)(restHandler)
	restHandler = ServerClockMiddleware(cfg.Now)(restHandler)
	restHandler = GzipMiddleware(restHandler)
	restHandler = RequestLoggerMiddleware(logger, cfg.TrustProxy)(restHandler)

	// Agent WSS endpoint and zero-touch Ubuntu enrollment/installer bypass web Cookie/CSRF middleware.
	outer := http.NewServeMux()
	if deps.Hub != nil {
		outer.HandleFunc("GET /api/v1/agent/connect", deps.Hub.HandleConnect)
	}
	outer.HandleFunc("POST /api/v1/enroll", s.handleEnroll)
	outer.HandleFunc("GET /install.sh", s.handleInstallScript)
	if deps.PushRelay != nil {
		outer.Handle("POST /api/v1/push-relay/send", deps.PushRelay)
		outer.Handle("GET /api/v1/push-relay/health", deps.PushRelay)
	}
	if cfg.WebDistDir != "" {
		spaHandler := GzipMiddleware(newSPAHandler(cfg.WebDistDir))
		outer.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if (r.Method == http.MethodGet || r.Method == http.MethodHead) && !isBackendPath(r.URL.Path) {
				spaHandler.ServeHTTP(w, r)
				return
			}
			restHandler.ServeHTTP(w, r)
		})
	} else {
		outer.Handle("/", restHandler)
	}
	return outer, humaAPI
}

func isBackendPath(p string) bool {
	return p == "/api" || strings.HasPrefix(p, "/api/") ||
		p == "/downloads" || strings.HasPrefix(p, "/downloads/") ||
		p == "/mcp" || strings.HasPrefix(p, "/mcp/") ||
		p == "/install.sh" ||
		p == "/schemas" || strings.HasPrefix(p, "/schemas/") ||
		strings.HasPrefix(p, "/openapi") ||
		p == "/docs" || strings.HasPrefix(p, "/docs/")
}

func isStaticAssetPath(p string) bool {
	if strings.HasPrefix(p, "/assets/") {
		return true
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".js", ".mjs", ".css", ".map", ".svg", ".png", ".jpg", ".jpeg", ".webp", ".ico", ".woff", ".woff2", ".json":
		return true
	default:
		return false
	}
}

func newSPAHandler(distDir string) http.Handler {
	absRoot, err := filepath.Abs(distDir)
	if err != nil {
		absRoot = filepath.Clean(distDir)
	}
	rootPrefix := absRoot + string(filepath.Separator)
	indexPath := filepath.Join(absRoot, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		if clean == "." || clean == "" {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, indexPath)
			return
		}
		target := filepath.Join(absRoot, clean)
		if target == absRoot || strings.HasPrefix(target, rootPrefix) {
			if info, err := os.Stat(target); err == nil && !info.IsDir() {
				if strings.HasPrefix(r.URL.Path, "/assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else if base := filepath.Base(target); base == "sw.js" {
					w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
				} else if base == "index.html" {
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.ServeFile(w, r, target)
				return
			}
		}
		if isStaticAssetPath(r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, indexPath)
	})
}

var allowedAgentFiles = map[string]struct{}{
	"oasis-agent-linux-amd64":        {},
	"oasis-agent-linux-amd64.sha256": {},
	"oasis-agent-linux-arm64":        {},
	"oasis-agent-linux-arm64.sha256": {},
}

func (s *server) handleAgentDownload(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if _, ok := allowedAgentFiles[file]; !ok {
		http.NotFound(w, r)
		return
	}
	if s.cfg.AgentBinDir == "" {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, filepath.Join(s.cfg.AgentBinDir, file))
}
