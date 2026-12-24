package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/jobs"
)

type listJobsInput struct {
	Limit  int `query:"limit" default:"50" maximum:"200"`
	Offset int `query:"offset" default:"0" minimum:"0"`
}

type listJobsOutput struct {
	Body struct {
		Jobs []jobs.JobView `json:"jobs"`
	}
}

type createJobInput struct {
	CSRFToken string `header:"X-CSRF-Token"`
	Body      jobs.EnqueueRequest
}

type jobOutput struct {
	Body jobs.JobView
}

type cancelJobInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
}

type resolveTargetInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
	Body      struct {
		Status domain.TargetStatus `json:"status" enum:"succeeded,failed,cancelled,reconcile"`
		Note   string              `json:"note,omitempty"`
	}
}

func (s *server) registerJobRoutes(api huma.API) {
	sec := []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "list-jobs",
		Method:      http.MethodGet,
		Path:        "/api/v1/jobs",
		Summary:     "List recent jobs",
		Tags:        []string{"jobs"},
		Security:    sec,
	}, func(ctx context.Context, in *listJobsInput) (*listJobsOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		items, err := s.jobs.ListJobs(ctx, in.Limit, in.Offset)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &listJobsOutput{}
		out.Body.Jobs = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-job",
		Method:        http.MethodPost,
		Path:          "/api/v1/jobs",
		Summary:       "Enqueue an async fleet job (supports up to 512 targets)",
		Tags:          []string{"jobs"},
		DefaultStatus: http.StatusAccepted,
		Security:      sec,
	}, func(ctx context.Context, in *createJobInput) (*jobOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		req := in.Body
		req.ActorID = ac.Principal.UserID
		req.ActorName = ac.Principal.Username
		jv, _, err := s.jobs.Enqueue(ctx, req)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &jobOutput{Body: jv}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-job",
		Method:      http.MethodGet,
		Path:        "/api/v1/jobs/{id}",
		Summary:     "Get job details and per-machine targets",
		Tags:        []string{"jobs"},
		Security:    sec,
	}, func(ctx context.Context, in *machineIDInput) (*jobOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		jv, err := s.jobs.GetJob(ctx, in.ID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &jobOutput{Body: jv}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "cancel-job",
		Method:        http.MethodPost,
		Path:          "/api/v1/jobs/{id}/cancel",
		Summary:       "Request single-shot cancellation of a queued or running job",
		Tags:          []string{"jobs"},
		DefaultStatus: http.StatusAccepted,
		Security:      sec,
	}, func(ctx context.Context, in *cancelJobInput) (*jobOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		jv, err := s.jobs.CancelJob(ctx, in.ID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &jobOutput{Body: jv}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "resolve-job-target",
		Method:        http.MethodPost,
		Path:          "/api/v1/job-targets/{id}/resolve",
		Summary:       "Resolve an unknown/reconciling job target (unblocks canary targets if ordinal 0 succeeded)",
		Tags:          []string{"jobs"},
		DefaultStatus: http.StatusNoContent,
		Security:      sec,
	}, func(ctx context.Context, in *resolveTargetInput) (*struct{}, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := s.jobs.ResolveTarget(ctx, in.ID, in.Body.Status, in.Body.Note); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})
}
