package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/flights"
	"github.com/oasis-ops/oasis/internal/jobs"
)

type mcpEmptyArgs struct{}
type mcpMachineGetArgs struct {
	ID string `json:"id" jsonschema:"machine UUID"`
}
type mcpFlightSheetSaveArgs struct {
	ID      string                    `json:"id,omitempty" jsonschema:"existing flight sheet UUID to update"`
	Version int                       `json:"version,omitempty" jsonschema:"current version for optimistic locking when updating"`
	Name    string                    `json:"name" jsonschema:"flight sheet name"`
	Tasks   []flights.FlightTaskInput `json:"tasks" jsonschema:"ordered miner tasks"`
}
type mcpJobCreateArgs struct {
	Kind           domain.JobKind      `json:"kind" jsonschema:"job kind"`
	Action         json.RawMessage     `json:"action,omitempty" jsonschema:"job action payload"`
	IdempotencyKey string              `json:"idempotency_key" jsonschema:"unique idempotency key"`
	Canary         bool                `json:"canary" jsonschema:"enable canary gating"`
	Targets        []jobs.JobTargetRef `json:"targets" jsonschema:"target machines"`
}
type mcpJobIDArgs struct {
	ID string `json:"id" jsonschema:"job UUID"`
}

// buildMCPHandler mounts Streamable HTTP MCP at /mcp guarded by Bearer authentication.
// All tools share the same services, principal context, and sanitized errors as REST.
func (s *server) buildMCPHandler() http.Handler {
	mcpSrv := mcp.NewServer(&mcp.Implementation{
		Name:    "oasis-mcp",
		Version: s.cfg.Version,
	}, nil)

	mcp.AddTool(mcpSrv, &mcp.Tool{
		Name:        "fleet_list",
		Description: "List all Oasis machines with online/offline status and last known snapshots.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ mcpEmptyArgs) (*mcp.CallToolResult, any, error) {
		if s.fleet == nil {
			return mcpText("fleet service unavailable", true), nil, nil
		}
		items, err := s.fleet.ListMachines(ctx)
		if err != nil {
			return mcpErr(err, s.logger), nil, nil
		}
		return mcpJSON(items), nil, nil
	})

	mcp.AddTool(mcpSrv, &mcp.Tool{
		Name:        "machine_get",
		Description: "Get detailed status and last known snapshots for a single machine.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args mcpMachineGetArgs) (*mcp.CallToolResult, any, error) {
		if s.fleet == nil {
			return mcpText("fleet service unavailable", true), nil, nil
		}
		m, err := s.fleet.GetMachine(ctx, args.ID)
		if err != nil {
			return mcpErr(err, s.logger), nil, nil
		}
		return mcpJSON(m), nil, nil
	})

	mcp.AddTool(mcpSrv, &mcp.Tool{
		Name:        "flight_sheet_list",
		Description: "List all Oasis flight sheets.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ mcpEmptyArgs) (*mcp.CallToolResult, any, error) {
		if s.flights == nil {
			return mcpText("flights service unavailable", true), nil, nil
		}
		items, err := s.flights.ListFlightSheets(ctx)
		if err != nil {
			return mcpErr(err, s.logger), nil, nil
		}
		return mcpJSON(items), nil, nil
	})

	mcp.AddTool(mcpSrv, &mcp.Tool{
		Name:        "flight_sheet_save",
		Description: "保存飞行表。若飞行表已绑定运行中矿机，保存会自动触发灰度下发与矿工重启。",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args mcpFlightSheetSaveArgs) (*mcp.CallToolResult, any, error) {
		if s.flights == nil {
			return mcpText("flights service unavailable", true), nil, nil
		}
		ac := GetAuthContext(ctx)
		var (
			sh  flights.FlightSheetDTO
			err error
		)
		if args.ID == "" {
			sh, err = s.flights.CreateFlightSheet(ctx, args.Name, args.Tasks)
		} else {
			sh, err = s.flights.UpdateFlightSheet(ctx, ac.Principal.Username, args.ID, args.Version, args.Name, args.Tasks)
		}
		if err != nil {
			return mcpErr(err, s.logger), nil, nil
		}
		return mcpJSON(sh), nil, nil
	})

	mcp.AddTool(mcpSrv, &mcp.Tool{
		Name:        "job_create",
		Description: "Enqueue an async fleet job with idempotency protection.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args mcpJobCreateArgs) (*mcp.CallToolResult, any, error) {
		if s.jobs == nil {
			return mcpText("jobs service unavailable", true), nil, nil
		}
		ac := GetAuthContext(ctx)
		jv, _, err := s.jobs.Enqueue(ctx, jobs.EnqueueRequest{
			ActorID:        ac.Principal.UserID,
			ActorName:      ac.Principal.Username,
			Kind:           args.Kind,
			Action:         args.Action,
			IdempotencyKey: args.IdempotencyKey,
			Canary:         args.Canary,
			Targets:        args.Targets,
		})
		if err != nil {
			return mcpErr(err, s.logger), nil, nil
		}
		return mcpJSON(jv), nil, nil
	})

	mcp.AddTool(mcpSrv, &mcp.Tool{
		Name:        "job_get",
		Description: "Get job status and per-machine target outcomes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args mcpJobIDArgs) (*mcp.CallToolResult, any, error) {
		if s.jobs == nil {
			return mcpText("jobs service unavailable", true), nil, nil
		}
		jv, err := s.jobs.GetJob(ctx, args.ID)
		if err != nil {
			return mcpErr(err, s.logger), nil, nil
		}
		return mcpJSON(jv), nil, nil
	})

	mcp.AddTool(mcpSrv, &mcp.Tool{
		Name:        "job_cancel",
		Description: "Request single-shot cancellation of a queued or running job.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args mcpJobIDArgs) (*mcp.CallToolResult, any, error) {
		if s.jobs == nil {
			return mcpText("jobs service unavailable", true), nil, nil
		}
		jv, err := s.jobs.CancelJob(ctx, args.ID)
		if err != nil {
			return mcpErr(err, s.logger), nil, nil
		}
		return mcpJSON(jv), nil, nil
	})

	streamHandler := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return mcpSrv
	}, nil)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ac := GetAuthContext(r.Context())
		if !ac.Authenticated || ac.Principal.Kind == domain.AuthKindWeb {
			http.Error(w, "bearer token required", http.StatusUnauthorized)
			return
		}
		// Clear server-level WriteTimeout so long-lived Streamable HTTP MCP SSE streams stay open.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		streamHandler.ServeHTTP(w, r)
	})
}

func mcpJSON(v any) *mcp.CallToolResult {
	raw, err := json.Marshal(v)
	if err != nil {
		return mcpText("internal error", true)
	}
	return mcpText(string(raw), false)
}

func mcpText(text string, isErr bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
		IsError: isErr,
	}
}

func mcpErr(err error, logger interface{ Error(string, ...any) }) *mcp.CallToolResult {
	if de, ok := domain.AsError(err); ok && de.Code != domain.ErrInternal {
		return mcpText(string(de.Code)+": "+de.Message, true)
	}
	if logger != nil {
		logger.Error("mcp tool internal error", "err", err)
	}
	return mcpText("internal server error", true)
}
