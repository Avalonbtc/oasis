package flights

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/oasis-ops/oasis/internal/store/db"
)

// ErrNotFound indicates a missing coin, wallet, or flight sheet.
var ErrNotFound = errors.New("not found")

// Repository defines the narrow storage contract required by flights.Service.
type Repository interface {
	CreateCoin(ctx context.Context, id uuid.UUID, name, symbol string) (CoinDTO, error)
	GetCoinByID(ctx context.Context, id uuid.UUID) (CoinDTO, error)
	GetCoinBySymbol(ctx context.Context, symbol string) (CoinDTO, error)
	ListCoins(ctx context.Context) ([]CoinDTO, error)
	UpdateCoin(ctx context.Context, id uuid.UUID, revision int, name, symbol string) (CoinDTO, error)
	DeleteCoin(ctx context.Context, id uuid.UUID) (int64, error)

	CreateWallet(ctx context.Context, id, coinID uuid.UUID, name, address string, extra map[string]any) (WalletDTO, error)
	GetWalletByID(ctx context.Context, id uuid.UUID) (WalletDTO, error)
	ListWallets(ctx context.Context) ([]WalletDTO, error)
	UpdateWallet(ctx context.Context, id uuid.UUID, revision int, coinID uuid.UUID, name, address string, extra map[string]any) (WalletDTO, error)
	DeleteWallet(ctx context.Context, id uuid.UUID) (int64, error)

	CreateFlightSheet(ctx context.Context, id uuid.UUID, name string, tasks []FlightTaskInput, now time.Time) (FlightSheetDTO, error)
	GetFlightSheetByID(ctx context.Context, id uuid.UUID) (FlightSheetDTO, error)
	ListFlightSheets(ctx context.Context) ([]FlightSheetDTO, error)
	UpdateFlightSheet(ctx context.Context, id uuid.UUID, version int, name string, tasks []FlightTaskInput, now time.Time) (FlightSheetDTO, error)
	DeleteFlightSheet(ctx context.Context, id uuid.UUID) (int64, error)
	ListMachineIDsBoundToSheet(ctx context.Context, sheetID uuid.UUID) ([]uuid.UUID, error)
}

// TxBeginner abstracts pgxpool.Pool.Begin for atomic multi-statement updates.
type TxBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PGStore adapts sqlc-generated db.Querier to Repository.
type PGStore struct {
	q  db.Querier
	tx TxBeginner
}

// NewPGStore constructs a PostgreSQL-backed flights Repository.
func NewPGStore(q db.Querier, tx ...TxBeginner) *PGStore {
	var beginner TxBeginner
	if len(tx) > 0 {
		beginner = tx[0]
	}
	return &PGStore{q: q, tx: beginner}
}

func (s *PGStore) withTx(ctx context.Context, fn func(q db.Querier) error) error {
	base, ok := s.q.(*db.Queries)
	if s.tx == nil || !ok {
		return fn(s.q)
	}
	tx, err := s.tx.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(base.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PGStore) CreateCoin(ctx context.Context, id uuid.UUID, name, symbol string) (CoinDTO, error) {
	r, err := s.q.CreateCoin(ctx, db.CreateCoinParams{ID: id, Name: name, Symbol: symbol})
	if err != nil {
		return CoinDTO{}, err
	}
	return CoinDTO{ID: r.ID.String(), Name: r.Name, Symbol: r.Symbol, Revision: int(r.Revision)}, nil
}

func (s *PGStore) GetCoinByID(ctx context.Context, id uuid.UUID) (CoinDTO, error) {
	r, err := s.q.GetCoinByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CoinDTO{}, ErrNotFound
		}
		return CoinDTO{}, err
	}
	return CoinDTO{ID: r.ID.String(), Name: r.Name, Symbol: r.Symbol, Revision: int(r.Revision)}, nil
}

func (s *PGStore) GetCoinBySymbol(ctx context.Context, symbol string) (CoinDTO, error) {
	r, err := s.q.GetCoinBySymbol(ctx, symbol)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CoinDTO{}, ErrNotFound
		}
		return CoinDTO{}, err
	}
	return CoinDTO{ID: r.ID.String(), Name: r.Name, Symbol: r.Symbol, Revision: int(r.Revision)}, nil
}

func (s *PGStore) ListCoins(ctx context.Context) ([]CoinDTO, error) {
	rows, err := s.q.ListCoins(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CoinDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, CoinDTO{ID: r.ID.String(), Name: r.Name, Symbol: r.Symbol, Revision: int(r.Revision)})
	}
	return out, nil
}

func (s *PGStore) UpdateCoin(ctx context.Context, id uuid.UUID, revision int, name, symbol string) (CoinDTO, error) {
	r, err := s.q.UpdateCoin(ctx, db.UpdateCoinParams{ID: id, Revision: int32(revision), Name: name, Symbol: symbol})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CoinDTO{}, ErrNotFound
		}
		return CoinDTO{}, err
	}
	return CoinDTO{ID: r.ID.String(), Name: r.Name, Symbol: r.Symbol, Revision: int(r.Revision)}, nil
}

func (s *PGStore) DeleteCoin(ctx context.Context, id uuid.UUID) (int64, error) {
	return s.q.DeleteCoin(ctx, id)
}

func (s *PGStore) CreateWallet(ctx context.Context, id, coinID uuid.UUID, name, address string, extra map[string]any) (WalletDTO, error) {
	if extra == nil {
		extra = map[string]any{}
	}
	raw, _ := json.Marshal(extra)
	r, err := s.q.CreateWallet(ctx, db.CreateWalletParams{ID: id, Name: name, CoinID: coinID, Address: address, Extra: raw})
	if err != nil {
		return WalletDTO{}, err
	}
	return toWalletDTO(r), nil
}

func (s *PGStore) GetWalletByID(ctx context.Context, id uuid.UUID) (WalletDTO, error) {
	r, err := s.q.GetWalletByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return WalletDTO{}, ErrNotFound
		}
		return WalletDTO{}, err
	}
	return toWalletDTO(r), nil
}

func (s *PGStore) ListWallets(ctx context.Context) ([]WalletDTO, error) {
	rows, err := s.q.ListWallets(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WalletDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toWalletDTO(r))
	}
	return out, nil
}

func (s *PGStore) UpdateWallet(ctx context.Context, id uuid.UUID, revision int, coinID uuid.UUID, name, address string, extra map[string]any) (WalletDTO, error) {
	if extra == nil {
		extra = map[string]any{}
	}
	raw, _ := json.Marshal(extra)
	r, err := s.q.UpdateWallet(ctx, db.UpdateWalletParams{ID: id, Revision: int32(revision), Name: name, CoinID: coinID, Address: address, Extra: raw})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return WalletDTO{}, ErrNotFound
		}
		return WalletDTO{}, err
	}
	return toWalletDTO(r), nil
}

func (s *PGStore) DeleteWallet(ctx context.Context, id uuid.UUID) (int64, error) {
	return s.q.DeleteWallet(ctx, id)
}

func (s *PGStore) CreateFlightSheet(ctx context.Context, id uuid.UUID, name string, tasks []FlightTaskInput, now time.Time) (FlightSheetDTO, error) {
	var sh db.FlightSheet
	err := s.withTx(ctx, func(q db.Querier) error {
		var err error
		sh, err = q.CreateFlightSheet(ctx, db.CreateFlightSheetParams{ID: id, Name: name, UpdatedAt: now})
		if err != nil {
			return err
		}
		for _, t := range tasks {
			wid, err := uuid.Parse(t.WalletID)
			if err != nil {
				return err
			}
			minerRaw, _ := json.Marshal(t.Miner)
			cfgRaw, _ := json.Marshal(t.Config)
			if err := q.InsertFlightTask(ctx, db.InsertFlightTaskParams{
				SheetID:  id,
				Instance: t.Instance,
				Ordinal:  int32(t.Ordinal),
				WalletID: wid,
				Miner:    minerRaw,
				PoolUrls: t.PoolURLs,
				Config:   cfgRaw,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return FlightSheetDTO{}, err
	}
	return FlightSheetDTO{
		ID:        sh.ID.String(),
		Name:      sh.Name,
		Version:   int(sh.Version),
		Tasks:     tasks,
		UpdatedAt: sh.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}, nil
}

func (s *PGStore) GetFlightSheetByID(ctx context.Context, id uuid.UUID) (FlightSheetDTO, error) {
	sh, err := s.q.GetFlightSheetByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return FlightSheetDTO{}, ErrNotFound
		}
		return FlightSheetDTO{}, err
	}
	tRows, err := s.q.ListFlightTasksBySheet(ctx, id)
	if err != nil {
		return FlightSheetDTO{}, err
	}
	tasks := make([]FlightTaskInput, 0, len(tRows))
	for _, tr := range tRows {
		tasks = append(tasks, toTaskInput(tr))
	}
	return FlightSheetDTO{
		ID:        sh.ID.String(),
		Name:      sh.Name,
		Version:   int(sh.Version),
		Tasks:     tasks,
		UpdatedAt: sh.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}, nil
}

func (s *PGStore) ListFlightSheets(ctx context.Context) ([]FlightSheetDTO, error) {
	sheets, err := s.q.ListFlightSheets(ctx)
	if err != nil {
		return nil, err
	}
	allTasks, err := s.q.ListAllFlightTasks(ctx)
	if err != nil {
		return nil, err
	}
	bySheet := make(map[uuid.UUID][]FlightTaskInput)
	for _, tr := range allTasks {
		bySheet[tr.SheetID] = append(bySheet[tr.SheetID], toTaskInput(tr))
	}
	out := make([]FlightSheetDTO, 0, len(sheets))
	for _, sh := range sheets {
		tasks := bySheet[sh.ID]
		if tasks == nil {
			tasks = []FlightTaskInput{}
		}
		out = append(out, FlightSheetDTO{
			ID:        sh.ID.String(),
			Name:      sh.Name,
			Version:   int(sh.Version),
			Tasks:     tasks,
			UpdatedAt: sh.UpdatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	return out, nil
}

func (s *PGStore) UpdateFlightSheet(ctx context.Context, id uuid.UUID, version int, name string, tasks []FlightTaskInput, now time.Time) (FlightSheetDTO, error) {
	var sh db.FlightSheet
	err := s.withTx(ctx, func(q db.Querier) error {
		var err error
		sh, err = q.UpdateFlightSheet(ctx, db.UpdateFlightSheetParams{ID: id, Version: int32(version), Name: name, UpdatedAt: now})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if err := q.DeleteFlightTasksBySheet(ctx, id); err != nil {
			return err
		}
		for _, t := range tasks {
			wid, err := uuid.Parse(t.WalletID)
			if err != nil {
				return err
			}
			minerRaw, _ := json.Marshal(t.Miner)
			cfgRaw, _ := json.Marshal(t.Config)
			if err := q.InsertFlightTask(ctx, db.InsertFlightTaskParams{
				SheetID:  id,
				Instance: t.Instance,
				Ordinal:  int32(t.Ordinal),
				WalletID: wid,
				Miner:    minerRaw,
				PoolUrls: t.PoolURLs,
				Config:   cfgRaw,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return FlightSheetDTO{}, err
	}
	return FlightSheetDTO{
		ID:        sh.ID.String(),
		Name:      sh.Name,
		Version:   int(sh.Version),
		Tasks:     tasks,
		UpdatedAt: sh.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}, nil
}

func (s *PGStore) DeleteFlightSheet(ctx context.Context, id uuid.UUID) (int64, error) {
	return s.q.DeleteFlightSheet(ctx, id)
}

func (s *PGStore) ListMachineIDsBoundToSheet(ctx context.Context, sheetID uuid.UUID) ([]uuid.UUID, error) {
	return s.q.ListMachineIDsBoundToSheet(ctx, &sheetID)
}

func toWalletDTO(r db.Wallet) WalletDTO {
	var extra map[string]any
	_ = json.Unmarshal(r.Extra, &extra)
	if extra == nil {
		extra = map[string]any{}
	}
	return WalletDTO{
		ID:       r.ID.String(),
		Name:     r.Name,
		CoinID:   r.CoinID.String(),
		Address:  r.Address,
		Extra:    extra,
		Revision: int(r.Revision),
	}
}

func toTaskInput(r db.FlightTask) FlightTaskInput {
	var miner MinerSpec
	var cfg TaskConfig
	_ = json.Unmarshal(r.Miner, &miner)
	_ = json.Unmarshal(r.Config, &cfg)
	pools := r.PoolUrls
	if pools == nil {
		pools = []string{}
	}
	return FlightTaskInput{
		Instance: r.Instance,
		Ordinal:  int(r.Ordinal),
		WalletID: r.WalletID.String(),
		Miner:    miner,
		PoolURLs: pools,
		Config:   cfg,
	}
}
