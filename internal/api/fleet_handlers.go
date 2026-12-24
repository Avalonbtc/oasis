package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/oasis-ops/oasis/internal/fleet"
)

type listMachinesOutput struct {
	Body struct {
		Machines []fleet.MachineView `json:"machines"`
	}
}

type machineOutput struct {
	Body fleet.MachineView
}

type createMachineInput struct {
	CSRFToken string `header:"X-CSRF-Token" doc:"Required for cookie-authenticated mutating requests"`
	Body      fleet.CreateMachineInput
}

type batchCreateMachinesInput struct {
	CSRFToken string `header:"X-CSRF-Token" doc:"Required for cookie-authenticated mutating requests"`
	Body      struct {
		Machines []fleet.CreateMachineInput `json:"machines" minItems:"1" maxItems:"512"`
	}
}

type batchCreateMachinesOutput struct {
	Body struct {
		Machines []fleet.MachineView `json:"machines"`
	}
}

type machineIDInput struct {
	ID string `path:"id" doc:"Machine UUID"`
}

type updateMachineInput struct {
	ID        string `path:"id" doc:"Machine UUID"`
	CSRFToken string `header:"X-CSRF-Token" doc:"Required for cookie-authenticated mutating requests"`
	Body      fleet.UpdateMachineInput
}

type testMachineInput struct {
	ID        string `path:"id" doc:"Machine UUID"`
	CSRFToken string `header:"X-CSRF-Token" doc:"Required for cookie-authenticated mutating requests"`
}

type testMachineOutput struct {
	Body fleet.ConnectionTestResult
}

type bootstrapMachineInput struct {
	ID        string `path:"id" doc:"Machine UUID"`
	CSRFToken string `header:"X-CSRF-Token" doc:"Required for cookie-authenticated mutating requests"`
	Body      fleet.BootstrapInput
}

type bootstrapMachineOutput struct {
	Body fleet.BootstrapResult
}

type probeHostKeysInput struct {
	CSRFToken string `header:"X-CSRF-Token" doc:"Required for cookie-authenticated mutating requests"`
	Body      struct {
		Targets []fleet.HostKeyProbeTarget `json:"targets" minItems:"1" maxItems:"256"`
	}
}

type probeHostKeysOutput struct {
	Body struct {
		Results []fleet.HostKeyProbeResult `json:"results"`
	}
}

func (s *server) registerFleetRoutes(api huma.API) {
	sec := []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "list-machines",
		Method:      http.MethodGet,
		Path:        "/api/v1/machines",
		Summary:     "List machines with online/offline status and last known snapshots",
		Tags:        []string{"fleet"},
		Security:    sec,
	}, func(ctx context.Context, _ *struct{}) (*listMachinesOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		items, err := s.fleet.ListMachines(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		s.overlayLiveTelemetry(items)
		for i := range items {
			items[i].Status.Sensors = nil
		}
		out := &listMachinesOutput{}
		out.Body.Machines = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-machine",
		Method:        http.MethodPost,
		Path:          "/api/v1/machines",
		Summary:       "Register a machine",
		Tags:          []string{"fleet"},
		DefaultStatus: http.StatusCreated,
		Security:      sec,
	}, func(ctx context.Context, in *createMachineInput) (*machineOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		m, err := s.fleet.CreateMachine(ctx, ac.Principal.Username, in.Body)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &machineOutput{Body: m}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "batch-create-machines",
		Method:        http.MethodPost,
		Path:          "/api/v1/machines/batch",
		Summary:       "Batch register up to 512 machines",
		Tags:          []string{"fleet"},
		DefaultStatus: http.StatusCreated,
		Security:      sec,
	}, func(ctx context.Context, in *batchCreateMachinesInput) (*batchCreateMachinesOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		items, err := s.fleet.BatchCreateMachines(ctx, ac.Principal.Username, in.Body.Machines)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &batchCreateMachinesOutput{}
		out.Body.Machines = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-machine",
		Method:      http.MethodGet,
		Path:        "/api/v1/machines/{id}",
		Summary:     "Get a machine and its status",
		Tags:        []string{"fleet"},
		Security:    sec,
	}, func(ctx context.Context, in *machineIDInput) (*machineOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		m, err := s.fleet.GetMachineSummary(ctx, in.ID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		items := []fleet.MachineView{m}
		s.overlayLiveTelemetry(items)
		items[0].Status.Sensors = nil
		return &machineOutput{Body: items[0]}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-machine",
		Method:      http.MethodPut,
		Path:        "/api/v1/machines/{id}",
		Summary:     "Update a machine with optimistic locking",
		Tags:        []string{"fleet"},
		Security:    sec,
	}, func(ctx context.Context, in *updateMachineInput) (*machineOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		m, err := s.fleet.UpdateMachine(ctx, ac.Principal.Username, in.ID, in.Body)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &machineOutput{Body: m}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "delete-machine",
		Method:        http.MethodDelete,
		Path:          "/api/v1/machines/{id}",
		Summary:       "Soft-delete a machine (409 if active jobs exist)",
		Tags:          []string{"fleet"},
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
		if err := s.fleet.DeleteMachine(ctx, ac.Principal.Username, in.ID); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "test-machine",
		Method:      http.MethodPost,
		Path:        "/api/v1/machines/{id}/test",
		Summary:     "Test AgentHub WSS and SSH connectivity",
		Tags:        []string{"fleet"},
		Security:    sec,
	}, func(ctx context.Context, in *testMachineInput) (*testMachineOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		res, err := s.fleet.TestConnection(ctx, in.ID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &testMachineOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "bootstrap-machine",
		Method:      http.MethodPost,
		Path:        "/api/v1/machines/{id}/bootstrap",
		Summary:     "Deploy oasis-agent via SSH bootstrap",
		Tags:        []string{"fleet"},
		Security:    sec,
	}, func(ctx context.Context, in *bootstrapMachineInput) (*bootstrapMachineOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		res, err := s.fleet.BootstrapAgent(ctx, ac.Principal.Username, in.ID, in.Body)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &bootstrapMachineOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "probe-ssh-host-keys",
		Method:      http.MethodPost,
		Path:        "/api/v1/ssh/host-keys",
		Summary:     "Batch probe SSH server host keys and fingerprints",
		Tags:        []string{"fleet"},
		Security:    sec,
	}, func(ctx context.Context, in *probeHostKeysInput) (*probeHostKeysOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &probeHostKeysOutput{}
		out.Body.Results = fleet.ProbeHostKeys(ctx, in.Body.Targets)
		return out, nil
	})
}
