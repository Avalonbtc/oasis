package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/fleet"
)

var validHostHeaderRe = regexp.MustCompile(`^[A-Za-z0-9.\-:\[\]]+$`)

type enrollRateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func newEnrollRateLimiter() *enrollRateLimiter {
	return &enrollRateLimiter{buckets: make(map[string][]time.Time)}
}

func (rl *enrollRateLimiter) Allow(ip string, now time.Time) bool {
	const (
		limit  = 20
		window = time.Minute
	)
	rl.mu.Lock()
	defer rl.mu.Unlock()
	cutoff := now.Add(-window)
	prev := rl.buckets[ip]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= limit {
		rl.buckets[ip] = kept
		return false
	}
	kept = append(kept, now)
	rl.buckets[ip] = kept
	if len(rl.buckets) > 4096 {
		for k, v := range rl.buckets {
			if len(v) == 0 || !v[len(v)-1].After(cutoff) {
				delete(rl.buckets, k)
			}
		}
	}
	return true
}

func (s *server) requestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	if s.cfg.TrustProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return "https"
	}
	return "http"
}

type listFarmsOutput struct {
	Body struct {
		Farms []fleet.FarmView `json:"farms"`
	}
}

type farmOutput struct {
	Body fleet.FarmView
}

type createFarmInput struct {
	CSRFToken string `header:"X-CSRF-Token"`
	Body      fleet.CreateFarmInput
}

type updateFarmInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
	Body      fleet.UpdateFarmInput
}

type farmActionInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
}

func (s *server) registerFarmRoutes(api huma.API) {
	sec := []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "list-farms",
		Method:      http.MethodGet,
		Path:        "/api/v1/farms",
		Summary:     "List farms with enrollment hash, timezone, and electricity price",
		Tags:        []string{"farms"},
		Security:    sec,
	}, func(ctx context.Context, _ *struct{}) (*listFarmsOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		items, err := s.fleet.ListFarms(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if ac.Principal.Role.IsReadOnly() {
			masked := make([]fleet.FarmView, len(items))
			copy(masked, items)
			for i := range masked {
				masked[i].FarmHash = ""
			}
			items = masked
		}
		out := &listFarmsOutput{}
		out.Body.Farms = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-farm",
		Method:        http.MethodPost,
		Path:          "/api/v1/farms",
		Summary:       "Create a farm with a generated FARM_HASH",
		Tags:          []string{"farms"},
		DefaultStatus: http.StatusCreated,
		Security:      sec,
	}, func(ctx context.Context, in *createFarmInput) (*farmOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		f, err := s.fleet.CreateFarm(ctx, ac.Principal.Username, in.Body)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &farmOutput{Body: f}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-farm",
		Method:      http.MethodPut,
		Path:        "/api/v1/farms/{id}",
		Summary:     "Update farm settings",
		Tags:        []string{"farms"},
		Security:    sec,
	}, func(ctx context.Context, in *updateFarmInput) (*farmOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		f, err := s.fleet.UpdateFarm(ctx, ac.Principal.Username, in.ID, in.Body)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &farmOutput{Body: f}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "rotate-farm-hash",
		Method:      http.MethodPost,
		Path:        "/api/v1/farms/{id}/rotate-hash",
		Summary:     "Rotate farm enrollment FARM_HASH",
		Tags:        []string{"farms"},
		Security:    sec,
	}, func(ctx context.Context, in *farmActionInput) (*farmOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		f, err := s.fleet.RotateFarmHash(ctx, ac.Principal.Username, in.ID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &farmOutput{Body: f}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "delete-farm",
		Method:        http.MethodDelete,
		Path:          "/api/v1/farms/{id}",
		Summary:       "Delete a non-default farm",
		Tags:          []string{"farms"},
		DefaultStatus: http.StatusNoContent,
		Security:      sec,
	}, func(ctx context.Context, in *deleteByIDInput) (*struct{}, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := s.fleet.DeleteFarm(ctx, ac.Principal.Username, in.ID); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})
}

func (s *server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	if s.fleet == nil {
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	ip := extractClientIP(r, s.cfg.TrustProxy)
	if s.enrollLimiter != nil && !s.enrollLimiter.Allow(ip, s.now()) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "too many enrollment attempts"})
		return
	}
	var in fleet.EnrollInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(in.Host) == "" && ip != "" {
		in.Host = ip
	}
	res, err := s.fleet.EnrollAgent(r.Context(), in)
	if err != nil {
		hErr := mapDomainError(err, s.logger)
		status := http.StatusInternalServerError
		msg := "internal server error"
		if se, ok := hErr.(interface{ GetStatus() int }); ok {
			status = se.GetStatus()
		}
		if status < http.StatusInternalServerError {
			if de, ok := domain.AsError(err); ok && de.Message != "" {
				msg = de.Message
			} else {
				msg = "request failed"
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
		return
	}

	scheme := s.requestScheme(r)
	host := r.Host
	if !validHostHeaderRe.MatchString(host) {
		host = "localhost"
	}
	serverURL := fmt.Sprintf("%s://%s", scheme, host)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"machine_id":   res.MachineID,
		"machine_name": res.MachineName,
		"farm_id":      res.FarmID,
		"agent_token":  res.AgentToken,
		"server_url":   serverURL,
	})
}

func (s *server) handleInstallScript(w http.ResponseWriter, r *http.Request) {
	if !validHostHeaderRe.MatchString(r.Host) {
		http.Error(w, "invalid Host header", http.StatusBadRequest)
		return
	}
	scheme := s.requestScheme(r)
	defaultServer := fmt.Sprintf("%s://%s", scheme, r.Host)
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, installScriptTemplate, defaultServer)
}

const installScriptTemplate = `#!/usr/bin/env bash
set -euo pipefail

OASIS_SERVER="${OASIS_SERVER:-%s}"
FARM_HASH="${FARM_HASH:-}"
OASIS_AGENT_BIN="${OASIS_AGENT_BIN:-/opt/oasis/bin/oasis-agent}"
OASIS_CFG_PATH="/etc/oasis/agent.json"
OASIS_DATA_DIR="/var/lib/oasis-agent"
OASIS_RUN_DIR="/run/oasis-agent"

if [[ -z "$FARM_HASH" ]]; then
  echo "error: FARM_HASH is required (e.g. curl -fsSL $OASIS_SERVER/install.sh | sudo FARM_HASH=... bash)" >&2
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "error: unsupported architecture: $ARCH_RAW" >&2; exit 1 ;;
esac

HOSTNAME_VAL="$(hostname -s || hostname)"
HOST_IP="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"

mkdir -p /opt/oasis/bin /etc/oasis "$OASIS_DATA_DIR" "$OASIS_RUN_DIR"
if [[ ! -e /etc/oasis/server.env ]]; then
  chmod 700 /etc/oasis
fi

if [[ ! -x "$OASIS_AGENT_BIN" ]]; then
  echo "Downloading oasis-agent-linux-${ARCH} from ${OASIS_SERVER}..."
  curl -fsSL "${OASIS_SERVER}/downloads/agent/oasis-agent-linux-${ARCH}" -o "${OASIS_AGENT_BIN}.tmp"
  curl -fsSL "${OASIS_SERVER}/downloads/agent/oasis-agent-linux-${ARCH}.sha256" -o "${OASIS_AGENT_BIN}.sha256"
  EXPECTED_SHA="$(awk '{print $1}' "${OASIS_AGENT_BIN}.sha256")"
  ACTUAL_SHA="$(sha256sum "${OASIS_AGENT_BIN}.tmp" | awk '{print $1}')"
  rm -f "${OASIS_AGENT_BIN}.sha256"
  if [[ -z "$EXPECTED_SHA" || "$EXPECTED_SHA" != "$ACTUAL_SHA" ]]; then
    rm -f "${OASIS_AGENT_BIN}.tmp"
    echo "error: agent binary sha256 verification failed" >&2
    exit 1
  fi
  chmod 755 "${OASIS_AGENT_BIN}.tmp"
  mv "${OASIS_AGENT_BIN}.tmp" "$OASIS_AGENT_BIN"
fi

echo "Enrolling host ${HOSTNAME_VAL} (${HOST_IP:-auto}) with ${OASIS_SERVER}..."
ENROLL_PAYLOAD="$(OASIS_FARM_HASH="$FARM_HASH" OASIS_HOSTNAME="$HOSTNAME_VAL" OASIS_HOST_IP="$HOST_IP" OASIS_ARCH="$ARCH" python3 -c 'import json,os; print(json.dumps({"farm_hash":os.environ["OASIS_FARM_HASH"],"hostname":os.environ["OASIS_HOSTNAME"],"host":os.environ["OASIS_HOST_IP"],"arch":os.environ["OASIS_ARCH"]}))')"
ENROLL_RESP="$(curl -fsSL -X POST -H 'Content-Type: application/json' -d "$ENROLL_PAYLOAD" "${OASIS_SERVER}/api/v1/enroll")"

AGENT_TOKEN="$(echo "$ENROLL_RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["agent_token"])')"
if [[ -z "$AGENT_TOKEN" ]]; then
  echo "error: enrollment did not return agent_token" >&2
  exit 1
fi

umask 077
OASIS_SERVER="$OASIS_SERVER" OASIS_TOKEN="$AGENT_TOKEN" OASIS_DATA_DIR="$OASIS_DATA_DIR" OASIS_RUN_DIR="$OASIS_RUN_DIR" OASIS_AGENT_BIN="$OASIS_AGENT_BIN" python3 -c 'import json,os; print(json.dumps({"server_url":os.environ["OASIS_SERVER"],"agent_token":os.environ["OASIS_TOKEN"],"data_dir":os.environ["OASIS_DATA_DIR"],"run_dir":os.environ["OASIS_RUN_DIR"],"bin_path":os.environ["OASIS_AGENT_BIN"]}, indent=2))' > "$OASIS_CFG_PATH"
chmod 600 "$OASIS_CFG_PATH"

cat > /etc/systemd/system/oasis-agent.service <<'EOF'
[Unit]
Description=Oasis Agent (Ubuntu Mining & Hardware Control)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/opt/oasis/bin/oasis-agent run -config /etc/oasis/agent.json
Restart=always
RestartSec=3
KillMode=process
OOMScoreAdjust=-500
LimitCORE=0
LimitNOFILE=65536
TasksMax=512

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now oasis-agent
echo "Oasis agent enrolled and started successfully."
`
