package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/fleet"
	"github.com/oasis-ops/oasis/internal/jobs"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

type listOCTemplatesInput struct {
	FarmID string `query:"farm_id"`
}

type listOCTemplatesOutput struct {
	Body struct {
		Templates []fleet.OCTemplateView `json:"templates"`
	}
}

type ocTemplateOutput struct {
	Body fleet.OCTemplateView
}

type createOCTemplateInput struct {
	CSRFToken string `header:"X-CSRF-Token"`
	Body      fleet.CreateOCTemplateInput
}

type updateOCTemplateInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
	Body      fleet.UpdateOCTemplateInput
}

type updateMachineOCInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
	Body      struct {
		OCTemplateID *string            `json:"oc_template_id,omitempty"`
		Profile      protocol.OCProfile `json:"profile"`
		ApplyNow     bool               `json:"apply_now,omitempty"`
	}
}

type updateMachineOCOutput struct {
	Body struct {
		Machine fleet.MachineView `json:"machine"`
		JobID   string            `json:"job_id,omitempty"`
	}
}

type updateMachineAutofanInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
	Body      protocol.AutofanPolicy
}

func (s *server) registerOCRoutes(api huma.API) {
	sec := []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "list-oc-templates",
		Method:      http.MethodGet,
		Path:        "/api/v1/oc-templates",
		Summary:     "List reusable GPU/CPU overclocking templates",
		Tags:        []string{"overclock"},
		Security:    sec,
	}, func(ctx context.Context, in *listOCTemplatesInput) (*listOCTemplatesOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		items, err := s.fleet.ListOCTemplates(ctx, in.FarmID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &listOCTemplatesOutput{}
		out.Body.Templates = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-oc-template",
		Method:        http.MethodPost,
		Path:          "/api/v1/oc-templates",
		Summary:       "Create an overclocking template",
		Tags:          []string{"overclock"},
		DefaultStatus: http.StatusCreated,
		Security:      sec,
	}, func(ctx context.Context, in *createOCTemplateInput) (*ocTemplateOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		t, err := s.fleet.CreateOCTemplate(ctx, ac.Principal.Username, in.Body)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &ocTemplateOutput{Body: t}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-oc-template",
		Method:      http.MethodPut,
		Path:        "/api/v1/oc-templates/{id}",
		Summary:     "Update an overclocking template (optimistic locking)",
		Tags:        []string{"overclock"},
		Security:    sec,
	}, func(ctx context.Context, in *updateOCTemplateInput) (*ocTemplateOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		t, err := s.fleet.UpdateOCTemplate(ctx, ac.Principal.Username, in.ID, in.Body)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &ocTemplateOutput{Body: t}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "delete-oc-template",
		Method:        http.MethodDelete,
		Path:          "/api/v1/oc-templates/{id}",
		Summary:       "Delete an overclocking template",
		Tags:          []string{"overclock"},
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
		if err := s.fleet.DeleteOCTemplate(ctx, ac.Principal.Username, in.ID); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-machine-oc",
		Method:      http.MethodPut,
		Path:        "/api/v1/machines/{id}/oc",
		Summary:     "Save machine OC profile and optionally apply immediately via job",
		Tags:        []string{"overclock"},
		Security:    sec,
	}, func(ctx context.Context, in *updateMachineOCInput) (*updateMachineOCOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		mv, err := s.fleet.UpdateMachineOC(ctx, ac.Principal.Username, in.ID, in.Body.OCTemplateID, in.Body.Profile)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &updateMachineOCOutput{}
		out.Body.Machine = mv
		if in.Body.ApplyNow && s.jobs != nil {
			action, _ := json.Marshal(in.Body.Profile)
			jv, _, err := s.jobs.Enqueue(ctx, jobs.EnqueueRequest{
				ActorID:        ac.Principal.UserID,
				ActorName:      ac.Principal.Username,
				Kind:           domain.JobKindOC,
				Action:         action,
				Canary:         false,
				Concurrency:    1,
				IdempotencyKey: fmt.Sprintf("oc:%s:v%d", mv.ID, mv.Version),
				Targets:        []jobs.JobTargetRef{{MachineID: mv.ID, MachineName: mv.Name}},
			})
			if err == nil {
				out.Body.JobID = jv.ID
			}
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-machine-autofan",
		Method:      http.MethodPut,
		Path:        "/api/v1/machines/{id}/autofan",
		Summary:     "Save machine AutoFan closed-loop policy and sync live over WSS",
		Tags:        []string{"overclock"},
		Security:    sec,
	}, func(ctx context.Context, in *updateMachineAutofanInput) (*machineOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		mv, err := s.fleet.UpdateMachineAutofan(ctx, ac.Principal.Username, in.ID, in.Body)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &machineOutput{Body: mv}, nil
	})
}
