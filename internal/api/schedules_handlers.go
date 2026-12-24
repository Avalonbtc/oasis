package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/schedules"
)

type listSchedulesInput struct {
	FarmID string `query:"farm_id"`
}

type listSchedulesOutput struct {
	Body struct {
		Schedules []schedules.ScheduleView `json:"schedules"`
	}
}

type scheduleOutput struct {
	Body schedules.ScheduleView
}

type createScheduleInput struct {
	CSRFToken string `header:"X-CSRF-Token"`
	Body      schedules.ScheduleInput
}

type updateScheduleInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
	Body      schedules.ScheduleInput
}

type runScheduleInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
}

type runScheduleOutput struct {
	Body struct {
		Schedule schedules.ScheduleView `json:"schedule"`
		JobID    string                 `json:"job_id"`
	}
}

func (s *server) registerScheduleRoutes(api huma.API) {
	sec := []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "list-schedules",
		Method:      http.MethodGet,
		Path:        "/api/v1/schedules",
		Summary:     "List cron schedules",
		Tags:        []string{"schedules"},
		Security:    sec,
	}, func(ctx context.Context, in *listSchedulesInput) (*listSchedulesOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if s.schedules == nil {
			return nil, mapDomainError(domain.NewError(domain.ErrInternal, "schedules unavailable"), s.logger)
		}
		items, err := s.schedules.ListSchedules(ctx, in.FarmID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &listSchedulesOutput{}
		out.Body.Schedules = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-schedule",
		Method:        http.MethodPost,
		Path:          "/api/v1/schedules",
		Summary:       "Create a cron schedule",
		Tags:          []string{"schedules"},
		DefaultStatus: http.StatusCreated,
		Security:      sec,
	}, func(ctx context.Context, in *createScheduleInput) (*scheduleOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		item, err := s.schedules.CreateSchedule(ctx, in.Body)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &scheduleOutput{Body: item}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-schedule",
		Method:      http.MethodPut,
		Path:        "/api/v1/schedules/{id}",
		Summary:     "Update a cron schedule",
		Tags:        []string{"schedules"},
		Security:    sec,
	}, func(ctx context.Context, in *updateScheduleInput) (*scheduleOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		item, err := s.schedules.UpdateSchedule(ctx, in.ID, in.Body)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &scheduleOutput{Body: item}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "delete-schedule",
		Method:        http.MethodDelete,
		Path:          "/api/v1/schedules/{id}",
		Summary:       "Delete a cron schedule",
		Tags:          []string{"schedules"},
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
		if err := s.schedules.DeleteSchedule(ctx, in.ID); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "run-schedule-now",
		Method:        http.MethodPost,
		Path:          "/api/v1/schedules/{id}/run",
		Summary:       "Trigger a cron schedule immediately",
		Tags:          []string{"schedules"},
		DefaultStatus: http.StatusAccepted,
		Security:      sec,
	}, func(ctx context.Context, in *runScheduleInput) (*runScheduleOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		item, jobID, err := s.schedules.RunNow(ctx, ac.Principal.Username, in.ID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &runScheduleOutput{}
		out.Body.Schedule = item
		out.Body.JobID = jobID
		return out, nil
	})
}
