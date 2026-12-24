package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/oasis-ops/oasis/internal/notify"
)

type alertRuleOutput struct {
	Body notify.AlertRule
}

type updateAlertRuleInput struct {
	CSRFToken string `header:"X-CSRF-Token"`
	Body      notify.AlertRule
}

type listDeliveriesInput struct {
	Limit  int `query:"limit" default:"50" maximum:"200"`
	Offset int `query:"offset" default:"0" minimum:"0"`
}

type listDeliveriesOutput struct {
	Body struct {
		Deliveries []notify.AlertDelivery `json:"deliveries"`
	}
}

type testAlertOutput struct {
	Body struct {
		Status string `json:"status"`
	}
}

type channelStatusOutput struct {
	Body notify.ChannelStatus
}

func (s *server) registerAlertRoutes(api huma.API) {
	sec := []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "get-alert-rules",
		Method:      http.MethodGet,
		Path:        "/api/v1/alerts/rules",
		Summary:     "Get alert debounce, cooldown, and quiet-hours rule for the current user",
		Tags:        []string{"alerts"},
		Security:    sec,
	}, func(ctx context.Context, _ *struct{}) (*alertRuleOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if s.notify == nil {
			return &alertRuleOutput{Body: notify.DefaultAlertRule(ac.Principal.UserID)}, nil
		}
		_ = s.notify.EnsureDefaultRule(ctx, ac.Principal.UserID)
		rule, err := s.notify.GetRule(ctx, ac.Principal.UserID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &alertRuleOutput{Body: rule}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-alert-rules",
		Method:      http.MethodPut,
		Path:        "/api/v1/alerts/rules",
		Summary:     "Create or update alert rule for the current user",
		Tags:        []string{"alerts"},
		Security:    sec,
	}, func(ctx context.Context, in *updateAlertRuleInput) (*alertRuleOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		saved, err := s.notify.UpsertRule(ctx, ac.Principal.UserID, in.Body)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &alertRuleOutput{Body: saved}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-alert-deliveries",
		Method:      http.MethodGet,
		Path:        "/api/v1/alerts/deliveries",
		Summary:     "List push notification delivery audit log",
		Tags:        []string{"alerts"},
		Security:    sec,
	}, func(ctx context.Context, in *listDeliveriesInput) (*listDeliveriesOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &listDeliveriesOutput{}
		if s.notify == nil {
			out.Body.Deliveries = []notify.AlertDelivery{}
			return out, nil
		}
		items, err := s.notify.ListDeliveries(ctx, ac.Principal.UserID, in.Limit, in.Offset)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out.Body.Deliveries = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-alert-channels",
		Method:      http.MethodGet,
		Path:        "/api/v1/alerts/channels",
		Summary:     "Get APNs/FCM cloud push configuration status and registered devices",
		Tags:        []string{"alerts"},
		Security:    sec,
	}, func(ctx context.Context, _ *struct{}) (*channelStatusOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if s.notify == nil {
			return &channelStatusOutput{Body: notify.ChannelStatus{RegisteredDevices: []notify.RegisteredPushDevice{}}}, nil
		}
		st, err := s.notify.ChannelStatus(ctx, ac.Principal.UserID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &channelStatusOutput{Body: st}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "send-test-alert",
		Method:      http.MethodPost,
		Path:        "/api/v1/alerts/test",
		Summary:     "Send a test push notification verifying APNs / FCM connectivity",
		Tags:        []string{"alerts"},
		Security:    sec,
	}, func(ctx context.Context, in *csrfInput) (*testAlertOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := s.notify.SendTestPush(ctx, ac.Principal.UserID); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &testAlertOutput{}
		out.Body.Status = "dispatched"
		return out, nil
	})
}
