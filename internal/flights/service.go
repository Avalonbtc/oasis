package flights

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/oasis-ops/oasis/internal/domain"
)

// Service manages coins, wallets, flight sheets, full compile-time validation,
// and triggers canary rollout hooks when bound flight sheets are updated.
type Service struct {
	repo               Repository
	now                func() time.Time
	OnBoundSheetUpdate func(ctx context.Context, actor string, sheet FlightSheetDTO, machineIDs []uuid.UUID) string
}

// NewService constructs a flights Service.
func NewService(repo Repository) *Service {
	return &Service{
		repo: repo,
		now:  func() time.Time { return time.Now().UTC() },
	}
}

// CreateCoin inserts a new coin (symbol normalized to uppercase).
func (s *Service) CreateCoin(ctx context.Context, name, symbol string) (CoinDTO, error) {
	name = strings.TrimSpace(name)
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	if name == "" || symbol == "" || len(symbol) > 24 {
		return CoinDTO{}, domain.NewError(domain.ErrValidation, "name and uppercase symbol (1-24 chars) are required")
	}
	c, err := s.repo.CreateCoin(ctx, uuid.New(), name, symbol)
	if err != nil {
		return CoinDTO{}, mapFlightsDBErr(err, "coin symbol already exists")
	}
	return c, nil
}

func (s *Service) ListCoins(ctx context.Context) ([]CoinDTO, error) {
	items, err := s.repo.ListCoins(ctx)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "list coins", err)
	}
	return items, nil
}

func (s *Service) UpdateCoin(ctx context.Context, idStr string, revision int, name, symbol string) (CoinDTO, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return CoinDTO{}, domain.NewError(domain.ErrNotFound, "coin not found")
	}
	name = strings.TrimSpace(name)
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	if name == "" || symbol == "" || len(symbol) > 24 {
		return CoinDTO{}, domain.NewError(domain.ErrValidation, "name and symbol (1-24 chars) are required")
	}
	c, err := s.repo.UpdateCoin(ctx, id, revision, name, symbol)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return CoinDTO{}, domain.NewError(domain.ErrConflict, "coin not found or revision conflict")
		}
		return CoinDTO{}, mapFlightsDBErr(err, "coin symbol already exists")
	}
	return c, nil
}

func (s *Service) DeleteCoin(ctx context.Context, idStr string) error {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "coin not found")
	}
	rows, err := s.repo.DeleteCoin(ctx, id)
	if err != nil {
		return mapFlightsDBErr(err, "coin is referenced by wallets")
	}
	if rows == 0 {
		return domain.NewError(domain.ErrNotFound, "coin not found")
	}
	return nil
}

// ResolveOrCreateCoin resolves a coin by ID or uppercase symbol, auto-creating it when only coinSymbol is given.
func (s *Service) ResolveOrCreateCoin(ctx context.Context, coinIDStr, coinSymbol string) (CoinDTO, error) {
	coinIDStr = strings.TrimSpace(coinIDStr)
	coinSymbol = strings.ToUpper(strings.TrimSpace(coinSymbol))
	if coinIDStr != "" {
		id, err := uuid.Parse(coinIDStr)
		if err != nil {
			return CoinDTO{}, domain.NewError(domain.ErrValidation, "invalid coin_id")
		}
		c, err := s.repo.GetCoinByID(ctx, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return CoinDTO{}, domain.NewError(domain.ErrNotFound, "coin not found")
			}
			return CoinDTO{}, domain.WrapError(domain.ErrInternal, "load coin", err)
		}
		return c, nil
	}
	if coinSymbol == "" || len(coinSymbol) > 24 {
		return CoinDTO{}, domain.NewError(domain.ErrValidation, "coin_id or coin_symbol (1-24 chars) is required")
	}
	c, err := s.repo.GetCoinBySymbol(ctx, coinSymbol)
	if err == nil {
		return c, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return CoinDTO{}, domain.WrapError(domain.ErrInternal, "lookup coin by symbol", err)
	}
	created, err := s.repo.CreateCoin(ctx, uuid.New(), coinSymbol, coinSymbol)
	if err != nil {
		// Handle concurrent creation race cleanly by re-reading by symbol.
		if existing, rerr := s.repo.GetCoinBySymbol(ctx, coinSymbol); rerr == nil {
			return existing, nil
		}
		return CoinDTO{}, mapFlightsDBErr(err, "coin symbol already exists")
	}
	return created, nil
}

func (s *Service) CreateWallet(ctx context.Context, name, coinIDStr, address string, extra map[string]any) (WalletDTO, error) {
	return s.CreateWalletWithSymbol(ctx, name, coinIDStr, "", address, extra)
}

func (s *Service) CreateWalletWithSymbol(ctx context.Context, name, coinIDStr, coinSymbol, address string, extra map[string]any) (WalletDTO, error) {
	name = strings.TrimSpace(name)
	address = strings.TrimSpace(address)
	if name == "" || address == "" {
		return WalletDTO{}, domain.NewError(domain.ErrValidation, "name and address are required")
	}
	coin, err := s.ResolveOrCreateCoin(ctx, coinIDStr, coinSymbol)
	if err != nil {
		return WalletDTO{}, err
	}
	coinID, _ := uuid.Parse(coin.ID)
	w, err := s.repo.CreateWallet(ctx, uuid.New(), coinID, name, address, extra)
	if err != nil {
		return WalletDTO{}, mapFlightsDBErr(err, "invalid coin reference")
	}
	w.CoinSymbol = coin.Symbol
	return w, nil
}

func (s *Service) ListWallets(ctx context.Context) ([]WalletDTO, error) {
	items, err := s.repo.ListWallets(ctx)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "list wallets", err)
	}
	coins, _ := s.repo.ListCoins(ctx)
	symByID := make(map[string]string, len(coins))
	for _, c := range coins {
		symByID[c.ID] = c.Symbol
	}
	for i := range items {
		if items[i].CoinSymbol == "" {
			items[i].CoinSymbol = symByID[items[i].CoinID]
		}
	}
	return items, nil
}

func (s *Service) UpdateWallet(ctx context.Context, idStr string, revision int, name, coinIDStr, address string, extra map[string]any) (WalletDTO, error) {
	return s.UpdateWalletWithSymbol(ctx, idStr, revision, name, coinIDStr, "", address, extra)
}

func (s *Service) UpdateWalletWithSymbol(ctx context.Context, idStr string, revision int, name, coinIDStr, coinSymbol, address string, extra map[string]any) (WalletDTO, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return WalletDTO{}, domain.NewError(domain.ErrNotFound, "wallet not found")
	}
	name = strings.TrimSpace(name)
	address = strings.TrimSpace(address)
	if name == "" || address == "" {
		return WalletDTO{}, domain.NewError(domain.ErrValidation, "name and address are required")
	}
	coin, err := s.ResolveOrCreateCoin(ctx, coinIDStr, coinSymbol)
	if err != nil {
		return WalletDTO{}, err
	}
	coinID, _ := uuid.Parse(coin.ID)
	w, err := s.repo.UpdateWallet(ctx, id, revision, coinID, name, address, extra)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return WalletDTO{}, domain.NewError(domain.ErrConflict, "wallet not found or revision conflict")
		}
		return WalletDTO{}, mapFlightsDBErr(err, "invalid coin reference")
	}
	w.CoinSymbol = coin.Symbol
	return w, nil
}

func (s *Service) DeleteWallet(ctx context.Context, idStr string) error {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "wallet not found")
	}
	rows, err := s.repo.DeleteWallet(ctx, id)
	if err != nil {
		return mapFlightsDBErr(err, "wallet is referenced by flight sheets")
	}
	if rows == 0 {
		return domain.NewError(domain.ErrNotFound, "wallet not found")
	}
	return nil
}

// CreateFlightSheet ALWAYS runs full compile validation even when no machines are bound.
func (s *Service) CreateFlightSheet(ctx context.Context, name string, tasks []FlightTaskInput) (FlightSheetDTO, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return FlightSheetDTO{}, domain.NewError(domain.ErrValidation, "flight sheet name is required")
	}
	if err := s.validateTasks(ctx, tasks); err != nil {
		return FlightSheetDTO{}, err
	}
	sh, err := s.repo.CreateFlightSheet(ctx, uuid.New(), name, tasks, s.now())
	if err != nil {
		return FlightSheetDTO{}, mapFlightsDBErr(err, "flight sheet name already exists")
	}
	return sh, nil
}

func (s *Service) GetFlightSheet(ctx context.Context, idStr string) (FlightSheetDTO, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return FlightSheetDTO{}, domain.NewError(domain.ErrNotFound, "flight sheet not found")
	}
	sh, err := s.repo.GetFlightSheetByID(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return FlightSheetDTO{}, domain.NewError(domain.ErrNotFound, "flight sheet not found")
		}
		return FlightSheetDTO{}, domain.WrapError(domain.ErrInternal, "get flight sheet", err)
	}
	return sh, nil
}

func (s *Service) ListFlightSheets(ctx context.Context) ([]FlightSheetDTO, error) {
	items, err := s.repo.ListFlightSheets(ctx)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "list flight sheets", err)
	}
	return items, nil
}

// UpdateFlightSheet strictly uses optimistic UPDATE (never upserts/resurrects deleted sheets),
// runs full compile validation unconditionally, and notifies OnBoundSheetUpdate if bound rigs exist.
func (s *Service) UpdateFlightSheet(ctx context.Context, actor, idStr string, version int, name string, tasks []FlightTaskInput) (FlightSheetDTO, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return FlightSheetDTO{}, domain.NewError(domain.ErrNotFound, "flight sheet not found")
	}
	name = strings.TrimSpace(name)
	if name == "" || version < 1 {
		return FlightSheetDTO{}, domain.NewError(domain.ErrValidation, "name and version >= 1 are required")
	}
	if err := s.validateTasks(ctx, tasks); err != nil {
		return FlightSheetDTO{}, err
	}

	// Ensure missing/deleted sheet returns 404 (not conflict or resurrection).
	existing, err := s.repo.GetFlightSheetByID(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return FlightSheetDTO{}, domain.NewError(domain.ErrNotFound, "flight sheet not found")
		}
		return FlightSheetDTO{}, domain.WrapError(domain.ErrInternal, "load flight sheet", err)
	}
	if existing.Version != version {
		return FlightSheetDTO{}, domain.NewError(domain.ErrConflict, "flight sheet version conflict; refresh and retry")
	}

	sh, err := s.repo.UpdateFlightSheet(ctx, id, version, name, tasks, s.now())
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return FlightSheetDTO{}, domain.NewError(domain.ErrConflict, "flight sheet version conflict or deleted")
		}
		return FlightSheetDTO{}, mapFlightsDBErr(err, "flight sheet name already exists")
	}

	if s.OnBoundSheetUpdate != nil {
		if machineIDs, err := s.repo.ListMachineIDsBoundToSheet(ctx, id); err == nil && len(machineIDs) > 0 {
			if jobID := s.OnBoundSheetUpdate(ctx, actor, sh, machineIDs); jobID != "" {
				sh.ApplyJobID = jobID
			}
		}
	}
	return sh, nil
}

func (s *Service) DeleteFlightSheet(ctx context.Context, idStr string) error {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "flight sheet not found")
	}
	rows, err := s.repo.DeleteFlightSheet(ctx, id)
	if err != nil {
		return domain.WrapError(domain.ErrInternal, "delete flight sheet", err)
	}
	if rows == 0 {
		return domain.NewError(domain.ErrNotFound, "flight sheet not found")
	}
	return nil
}

// CompileSheetForMachine loads and compiles a flight sheet for a specific worker name,
// returning a JSON payload ready to be dispatched to an agent's `apply` handler.
func (s *Service) CompileSheetForMachine(ctx context.Context, sheetIDStr, workerName string) (json.RawMessage, error) {
	sh, err := s.GetFlightSheet(ctx, sheetIDStr)
	if err != nil {
		return nil, err
	}
	coinList, err := s.repo.ListCoins(ctx)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "load coins", err)
	}
	walletList, err := s.repo.ListWallets(ctx)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "load wallets", err)
	}
	coins := make(map[string]CoinDTO, len(coinList))
	for _, c := range coinList {
		coins[c.ID] = c
	}
	wallets := make(map[string]WalletDTO, len(walletList))
	for _, w := range walletList {
		wallets[w.ID] = w
	}
	tasks, err := CompileFlightSheet(sh.Tasks, wallets, coins, workerName)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(map[string]any{
		"sheet_id":   sh.ID,
		"sheet_name": sh.Name,
		"version":    sh.Version,
		"tasks":      tasks,
	})
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "marshal compiled flight sheet", err)
	}
	return raw, nil
}

func (s *Service) validateTasks(ctx context.Context, tasks []FlightTaskInput) error {
	coinList, err := s.repo.ListCoins(ctx)
	if err != nil {
		return domain.WrapError(domain.ErrInternal, "load coins", err)
	}
	walletList, err := s.repo.ListWallets(ctx)
	if err != nil {
		return domain.WrapError(domain.ErrInternal, "load wallets", err)
	}
	coins := make(map[string]CoinDTO, len(coinList))
	for _, c := range coinList {
		coins[c.ID] = c
	}
	wallets := make(map[string]WalletDTO, len(walletList))
	for _, w := range walletList {
		wallets[w.ID] = w
	}
	_, err = CompileFlightSheet(tasks, wallets, coins, "validation-worker")
	return err
}

func mapFlightsDBErr(err error, conflictMsg string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505", "23503":
			return domain.NewError(domain.ErrConflict, conflictMsg)
		}
	}
	if domain.IsCode(err, domain.ErrConflict) {
		return err
	}
	return domain.WrapError(domain.ErrInternal, "database error", err)
}
