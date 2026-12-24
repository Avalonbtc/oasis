package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/oasis-ops/oasis/internal/flights"
)

type listCoinsOutput struct {
	Body struct {
		Coins []flights.CoinDTO `json:"coins"`
	}
}
type coinInput struct {
	CSRFToken string `header:"X-CSRF-Token"`
	Body      struct {
		Name     string `json:"name" minLength:"1"`
		Symbol   string `json:"symbol" minLength:"1" maxLength:"24"`
		Revision int    `json:"revision,omitempty"`
	}
}
type coinUpdateInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
	Body      struct {
		Name     string `json:"name" minLength:"1"`
		Symbol   string `json:"symbol" minLength:"1" maxLength:"24"`
		Revision int    `json:"revision" minimum:"1"`
	}
}
type coinOutput struct{ Body flights.CoinDTO }

type listWalletsOutput struct {
	Body struct {
		Wallets []flights.WalletDTO `json:"wallets"`
	}
}
type walletInput struct {
	CSRFToken string `header:"X-CSRF-Token"`
	Body      struct {
		Name       string         `json:"name" minLength:"1"`
		CoinID     string         `json:"coin_id,omitempty"`
		CoinSymbol string         `json:"coin_symbol,omitempty"`
		Address    string         `json:"address" minLength:"1"`
		Extra      map[string]any `json:"extra,omitempty"`
	}
}
type walletUpdateInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
	Body      struct {
		Revision   int            `json:"revision" minimum:"1"`
		Name       string         `json:"name" minLength:"1"`
		CoinID     string         `json:"coin_id,omitempty"`
		CoinSymbol string         `json:"coin_symbol,omitempty"`
		Address    string         `json:"address" minLength:"1"`
		Extra      map[string]any `json:"extra,omitempty"`
	}
}
type walletOutput struct{ Body flights.WalletDTO }

type listFlightSheetsOutput struct {
	Body struct {
		FlightSheets []flights.FlightSheetDTO `json:"flight_sheets"`
	}
}
type flightSheetCreateInput struct {
	CSRFToken string `header:"X-CSRF-Token"`
	Body      struct {
		Name  string                    `json:"name" minLength:"1"`
		Tasks []flights.FlightTaskInput `json:"tasks" minItems:"1"`
	}
}
type flightSheetUpdateInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
	Body      struct {
		Version int                       `json:"version" minimum:"1"`
		Name    string                    `json:"name" minLength:"1"`
		Tasks   []flights.FlightTaskInput `json:"tasks" minItems:"1"`
	}
}
type flightSheetOutput struct{ Body flights.FlightSheetDTO }

type listAdaptersOutput struct {
	Body struct {
		Adapters []flights.AdapterInfo `json:"adapters"`
	}
}

type listPoolsInput struct {
	Coin string `query:"coin"`
}

type listPoolsOutput struct {
	Body struct {
		Pools []flights.PoolPreset `json:"pools"`
	}
}

func (s *server) registerFlightRoutes(api huma.API) {
	sec := []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}}

	// Adapters
	huma.Register(api, huma.Operation{
		OperationID: "list-adapters",
		Method:      http.MethodGet,
		Path:        "/api/v1/adapters",
		Summary:     "List supported miner adapters",
		Tags:        []string{"flights"},
		Security:    sec,
	}, func(ctx context.Context, _ *struct{}) (*listAdaptersOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &listAdaptersOutput{}
		out.Body.Adapters = flights.ListAdapters()
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-pools",
		Method:      http.MethodGet,
		Path:        "/api/v1/pools",
		Summary:     "List curated mining pool presets",
		Tags:        []string{"flights"},
		Security:    sec,
	}, func(ctx context.Context, in *listPoolsInput) (*listPoolsOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &listPoolsOutput{}
		out.Body.Pools = flights.ListPools(in.Coin)
		return out, nil
	})

	// Coins
	huma.Register(api, huma.Operation{
		OperationID: "list-coins", Method: http.MethodGet, Path: "/api/v1/coins",
		Summary: "List coins", Tags: []string{"flights"}, Security: sec,
	}, func(ctx context.Context, _ *struct{}) (*listCoinsOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		items, err := s.flights.ListCoins(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &listCoinsOutput{}
		out.Body.Coins = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-coin", Method: http.MethodPost, Path: "/api/v1/coins",
		Summary: "Create a coin", Tags: []string{"flights"}, DefaultStatus: http.StatusCreated, Security: sec,
	}, func(ctx context.Context, in *coinInput) (*coinOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		c, err := s.flights.CreateCoin(ctx, in.Body.Name, in.Body.Symbol)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &coinOutput{Body: c}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-coin", Method: http.MethodPut, Path: "/api/v1/coins/{id}",
		Summary: "Update a coin", Tags: []string{"flights"}, Security: sec,
	}, func(ctx context.Context, in *coinUpdateInput) (*coinOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		c, err := s.flights.UpdateCoin(ctx, in.ID, in.Body.Revision, in.Body.Name, in.Body.Symbol)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &coinOutput{Body: c}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-coin", Method: http.MethodDelete, Path: "/api/v1/coins/{id}",
		Summary: "Delete a coin", Tags: []string{"flights"}, DefaultStatus: http.StatusNoContent, Security: sec,
	}, func(ctx context.Context, in *deleteByIDInput) (*struct{}, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := s.flights.DeleteCoin(ctx, in.ID); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})

	// Wallets
	huma.Register(api, huma.Operation{
		OperationID: "list-wallets", Method: http.MethodGet, Path: "/api/v1/wallets",
		Summary: "List wallets", Tags: []string{"flights"}, Security: sec,
	}, func(ctx context.Context, _ *struct{}) (*listWalletsOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		items, err := s.flights.ListWallets(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &listWalletsOutput{}
		out.Body.Wallets = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-wallet", Method: http.MethodPost, Path: "/api/v1/wallets",
		Summary: "Create a wallet", Tags: []string{"flights"}, DefaultStatus: http.StatusCreated, Security: sec,
	}, func(ctx context.Context, in *walletInput) (*walletOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		w, err := s.flights.CreateWalletWithSymbol(ctx, in.Body.Name, in.Body.CoinID, in.Body.CoinSymbol, in.Body.Address, in.Body.Extra)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &walletOutput{Body: w}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-wallet", Method: http.MethodPut, Path: "/api/v1/wallets/{id}",
		Summary: "Update a wallet", Tags: []string{"flights"}, Security: sec,
	}, func(ctx context.Context, in *walletUpdateInput) (*walletOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		w, err := s.flights.UpdateWalletWithSymbol(ctx, in.ID, in.Body.Revision, in.Body.Name, in.Body.CoinID, in.Body.CoinSymbol, in.Body.Address, in.Body.Extra)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &walletOutput{Body: w}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-wallet", Method: http.MethodDelete, Path: "/api/v1/wallets/{id}",
		Summary: "Delete a wallet", Tags: []string{"flights"}, DefaultStatus: http.StatusNoContent, Security: sec,
	}, func(ctx context.Context, in *deleteByIDInput) (*struct{}, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := s.flights.DeleteWallet(ctx, in.ID); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})

	// Flight sheets
	huma.Register(api, huma.Operation{
		OperationID: "list-flight-sheets", Method: http.MethodGet, Path: "/api/v1/flight-sheets",
		Summary: "List flight sheets", Tags: []string{"flights"}, Security: sec,
	}, func(ctx context.Context, _ *struct{}) (*listFlightSheetsOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		items, err := s.flights.ListFlightSheets(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &listFlightSheetsOutput{}
		out.Body.FlightSheets = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-flight-sheet", Method: http.MethodGet, Path: "/api/v1/flight-sheets/{id}",
		Summary: "Get a flight sheet", Tags: []string{"flights"}, Security: sec,
	}, func(ctx context.Context, in *machineIDInput) (*flightSheetOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		sh, err := s.flights.GetFlightSheet(ctx, in.ID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &flightSheetOutput{Body: sh}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-flight-sheet", Method: http.MethodPost, Path: "/api/v1/flight-sheets",
		Summary: "Create a flight sheet (runs full compile validation)", Tags: []string{"flights"}, DefaultStatus: http.StatusCreated, Security: sec,
	}, func(ctx context.Context, in *flightSheetCreateInput) (*flightSheetOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		sh, err := s.flights.CreateFlightSheet(ctx, in.Body.Name, in.Body.Tasks)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &flightSheetOutput{Body: sh}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-flight-sheet", Method: http.MethodPut, Path: "/api/v1/flight-sheets/{id}",
		Summary: "Update a flight sheet (strict optimistic lock, never resurrects deleted sheets)", Tags: []string{"flights"}, Security: sec,
	}, func(ctx context.Context, in *flightSheetUpdateInput) (*flightSheetOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		sh, err := s.flights.UpdateFlightSheet(ctx, ac.Principal.Username, in.ID, in.Body.Version, in.Body.Name, in.Body.Tasks)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &flightSheetOutput{Body: sh}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-flight-sheet", Method: http.MethodDelete, Path: "/api/v1/flight-sheets/{id}",
		Summary: "Delete a flight sheet", Tags: []string{"flights"}, DefaultStatus: http.StatusNoContent, Security: sec,
	}, func(ctx context.Context, in *deleteByIDInput) (*struct{}, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := s.flights.DeleteFlightSheet(ctx, in.ID); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})
}
