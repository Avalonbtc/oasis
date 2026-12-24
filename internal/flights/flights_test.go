package flights

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/domain"
)

func TestSinglePassTemplateExpansionAndIPv6PoolURL(t *testing.T) {
	// %WAL% contains literal "%WORKER_NAME%" — must NOT be double-expanded!
	got := ExpandTemplate("%WAL%.%WORKER_NAME% (%COIN%)", map[string]string{
		"WAL":         "0x%WORKER_NAME%",
		"WORKER_NAME": "rig01",
		"COIN":        "XMR",
	})
	want := "0x%WORKER_NAME%.rig01 (XMR)"
	if got != want {
		t.Fatalf("double expansion detected: got %q, want %q", got, want)
	}

	// IPv6 + scheme + path.
	h, p, err := ParsePoolURL("stratum+ssl://[2001:db8::1]:3333/worker")
	if err != nil || h != "2001:db8::1" || p != "3333" {
		t.Fatalf("IPv6 parse failed: host=%q port=%q err=%v", h, p, err)
	}
	h2, p2, err := ParsePoolURL("pool.example.com:4444")
	if err != nil || h2 != "pool.example.com" || p2 != "4444" {
		t.Fatalf("host:port parse failed: host=%q port=%q err=%v", h2, p2, err)
	}
}

func TestAdaptersMultiPoolAndSafeStatsParsing(t *testing.T) {
	vars := map[string]string{"WAL": "addr1", "WORKER_NAME": "rig1", "COIN": "XMR"}
	pools := []string{"stratum+tcp://p1:3333", "stratum+ssl://p2:4444"}

	// XMRig multi-pool args + null-safe summary.
	xm, err := CompileAdapterArgs("cpu", MinerSpec{Adapter: AdapterXMRig}, pools, TaskConfig{APIPort: 18081}, vars)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(strings.Join(xm.Args, " "), "--url") != 2 {
		t.Fatalf("expected 2 --url flags for xmrig failover, got %v", xm.Args)
	}
	xs, err := ParseXMRigSummary([]byte(`{"version":"6.22","hashrate":{"total":[null]},"results":null,"connection":null}`))
	if err != nil || xs.HashrateHS != nil || xs.Accepted != nil {
		t.Fatalf("xmrig null-safe parse failed: st=%+v err=%v", xs, err)
	}

	// SRBMiner multi-pool + null-safe summary.
	srb, err := CompileAdapterArgs("srb", MinerSpec{Adapter: AdapterSRBMiner}, pools, TaskConfig{APIPort: 18082}, vars)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(srb.Args, " "), "p1:3333!stratum+ssl://p2:4444") {
		t.Fatalf("expected failover pool join for srbminer, got %v", srb.Args)
	}
	ss, err := ParseSRBMinerSummary([]byte(`{"algorithms":[{"name":"randomx","shares":null,"pool":null}]}`))
	if err != nil || ss.Accepted != nil || ss.Connected != nil {
		t.Fatalf("srbminer null-safe parse failed: st=%+v err=%v", ss, err)
	}

	// cpuminer-opt failover + EOF read + strict parse.
	cpuM, err := CompileAdapterArgs("opt", MinerSpec{Adapter: AdapterCPUMinerOpt}, pools, TaskConfig{APIPort: 18083}, vars)
	if err != nil || !strings.Contains(strings.Join(cpuM.Args, " "), "--failover") {
		t.Fatalf("expected --failover for cpuminer-opt, got %v (err=%v)", cpuM.Args, err)
	}
	raw, _ := ReadCPUMinerSummary(strings.NewReader("ALGO=minotaurx;VER=5.0;KHS=12.5;ACC=4;REJ=1;UPTIME=120"))
	cs, err := ParseCPUMinerSummary(raw)
	if err != nil || cs.HashrateHS == nil || *cs.HashrateHS != 12500 || *cs.Accepted != 4 || *cs.Rejected != 1 {
		t.Fatalf("cpuminer parse failed: st=%+v err=%v", cs, err)
	}

	// hive-custom mount namespace, NO set -e, subshell stats, full CUSTOM_* env, NaN scrubbing.
	varsFull := map[string]string{
		"WAL": "addr1", "WORKER_NAME": "rig1", "COIN": "PRL",
		"URL": "stratum+ssl://pool.example.com:443", "URL_HOST": "pool.example.com", "URL_PORT": "443",
	}
	hc, err := CompileAdapterArgs("gpu", MinerSpec{Adapter: AdapterHiveCustom, Name: "srbminer_custom"}, []string{"stratum+ssl://pool.example.com:443", "stratum+tcp://p2:3333"}, TaskConfig{
		Algorithm:        "pyrinhash",
		APIPort:          21550,
		CustomUserConfig: "--gpu-boost 3 --pool %URL_HOST%:%URL_PORT% --wallet %WAL%.%WORKER_NAME%",
	}, varsFull)
	if err != nil || !hc.MountNamespace || strings.Contains(strings.Join(hc.Args, " "), "set -e") || !strings.HasPrefix(hc.StatsScript, "(") {
		t.Fatalf("unexpected hive-custom compilation: %+v err=%v", hc, err)
	}
	envStr := strings.Join(hc.Env, "\n")
	for _, want := range []string{
		"CUSTOM_NAME=srbminer_custom",
		"CUSTOM_ALGO=pyrinhash",
		"CUSTOM_TLS=1",
		"CUSTOM_API_PORT=21550",
		"CUSTOM_USER_CONFIG=--gpu-boost 3 --pool pool.example.com:443 --wallet addr1.rig1",
	} {
		if !strings.Contains(envStr, want) {
			t.Fatalf("missing %q in hive-custom env:\n%s", want, envStr)
		}
	}
	hs, err := ParseHiveCustomStats([]byte(`{"hs":[10.5, "20.5", NaN, Infinity],"hs_units":"kh/s","ar":[7,2,0,"0;1"],"uptime":"320","bus_numbers":["01:00.0", 130]}`))
	if err != nil || hs.HashrateHS == nil || *hs.HashrateHS != 31000 || *hs.Accepted != 7 || *hs.Rejected != 2 || hs.UptimeSec == nil || *hs.UptimeSec != 320 {
		t.Fatalf("hive-custom rich parse failed: st=%+v err=%v", hs, err)
	}
	if len(hs.GPUHS) != 2 || hs.GPUHS[0].Bus == nil || *hs.GPUHS[0].Bus != 1 || hs.GPUHS[1].Bus == nil || *hs.GPUHS[1].Bus != 130 {
		t.Fatalf("hive-custom bus_numbers parse failed: %+v", hs.GPUHS)
	}
	khsOnly, err := ParseHiveCustomStatsWithKHS(nil, "42.5")
	if err != nil || khsOnly.HashrateHS == nil || *khsOnly.HashrateHS != 42500 {
		t.Fatalf("hive-custom khs fallback failed: st=%+v err=%v", khsOnly, err)
	}
}

type memFlightsRepo struct {
	mu      sync.Mutex
	coins   map[uuid.UUID]CoinDTO
	wallets map[uuid.UUID]WalletDTO
	sheets  map[uuid.UUID]FlightSheetDTO
	bound   map[uuid.UUID][]uuid.UUID
}

func newMemFlightsRepo() *memFlightsRepo {
	return &memFlightsRepo{
		coins:   make(map[uuid.UUID]CoinDTO),
		wallets: make(map[uuid.UUID]WalletDTO),
		sheets:  make(map[uuid.UUID]FlightSheetDTO),
		bound:   make(map[uuid.UUID][]uuid.UUID),
	}
}
func (m *memFlightsRepo) CreateCoin(_ context.Context, id uuid.UUID, name, symbol string) (CoinDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := CoinDTO{ID: id.String(), Name: name, Symbol: symbol, Revision: 1}
	m.coins[id] = c
	return c, nil
}
func (m *memFlightsRepo) GetCoinByID(_ context.Context, id uuid.UUID) (CoinDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.coins[id]
	if !ok {
		return CoinDTO{}, ErrNotFound
	}
	return c, nil
}
func (m *memFlightsRepo) GetCoinBySymbol(_ context.Context, symbol string) (CoinDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.coins {
		if strings.EqualFold(c.Symbol, symbol) {
			return c, nil
		}
	}
	return CoinDTO{}, ErrNotFound
}
func (m *memFlightsRepo) ListCoins(_ context.Context) ([]CoinDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []CoinDTO
	for _, c := range m.coins {
		out = append(out, c)
	}
	return out, nil
}
func (m *memFlightsRepo) UpdateCoin(_ context.Context, id uuid.UUID, rev int, name, symbol string) (CoinDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.coins[id]
	if !ok || c.Revision != rev {
		return CoinDTO{}, ErrNotFound
	}
	c.Name, c.Symbol, c.Revision = name, symbol, rev+1
	m.coins[id] = c
	return c, nil
}
func (m *memFlightsRepo) DeleteCoin(_ context.Context, id uuid.UUID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.coins[id]; !ok {
		return 0, nil
	}
	delete(m.coins, id)
	return 1, nil
}
func (m *memFlightsRepo) CreateWallet(_ context.Context, id, coinID uuid.UUID, name, address string, extra map[string]any) (WalletDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w := WalletDTO{ID: id.String(), CoinID: coinID.String(), Name: name, Address: address, Extra: extra, Revision: 1}
	m.wallets[id] = w
	return w, nil
}
func (m *memFlightsRepo) GetWalletByID(_ context.Context, id uuid.UUID) (WalletDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.wallets[id]
	if !ok {
		return WalletDTO{}, ErrNotFound
	}
	return w, nil
}
func (m *memFlightsRepo) ListWallets(_ context.Context) ([]WalletDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []WalletDTO
	for _, w := range m.wallets {
		out = append(out, w)
	}
	return out, nil
}
func (m *memFlightsRepo) UpdateWallet(_ context.Context, id uuid.UUID, rev int, coinID uuid.UUID, name, address string, extra map[string]any) (WalletDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.wallets[id]
	if !ok || w.Revision != rev {
		return WalletDTO{}, ErrNotFound
	}
	w.CoinID, w.Name, w.Address, w.Extra, w.Revision = coinID.String(), name, address, extra, rev+1
	m.wallets[id] = w
	return w, nil
}
func (m *memFlightsRepo) DeleteWallet(_ context.Context, id uuid.UUID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.wallets[id]; !ok {
		return 0, nil
	}
	delete(m.wallets, id)
	return 1, nil
}
func (m *memFlightsRepo) CreateFlightSheet(_ context.Context, id uuid.UUID, name string, tasks []FlightTaskInput, now time.Time) (FlightSheetDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sh := FlightSheetDTO{ID: id.String(), Name: name, Version: 1, Tasks: tasks, UpdatedAt: now.UTC().Format(time.RFC3339Nano)}
	m.sheets[id] = sh
	return sh, nil
}
func (m *memFlightsRepo) GetFlightSheetByID(_ context.Context, id uuid.UUID) (FlightSheetDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sh, ok := m.sheets[id]
	if !ok {
		return FlightSheetDTO{}, ErrNotFound
	}
	return sh, nil
}
func (m *memFlightsRepo) ListFlightSheets(_ context.Context) ([]FlightSheetDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []FlightSheetDTO
	for _, s := range m.sheets {
		out = append(out, s)
	}
	return out, nil
}
func (m *memFlightsRepo) UpdateFlightSheet(_ context.Context, id uuid.UUID, ver int, name string, tasks []FlightTaskInput, now time.Time) (FlightSheetDTO, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sh, ok := m.sheets[id]
	if !ok || sh.Version != ver {
		return FlightSheetDTO{}, ErrNotFound
	}
	sh.Name, sh.Tasks, sh.Version, sh.UpdatedAt = name, tasks, ver+1, now.UTC().Format(time.RFC3339Nano)
	m.sheets[id] = sh
	return sh, nil
}
func (m *memFlightsRepo) DeleteFlightSheet(_ context.Context, id uuid.UUID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sheets[id]; !ok {
		return 0, nil
	}
	delete(m.sheets, id)
	return 1, nil
}
func (m *memFlightsRepo) ListMachineIDsBoundToSheet(_ context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bound[id], nil
}

func TestFlightSheetValidationNoResurrectionAndConflictChecks(t *testing.T) {
	ctx := context.Background()
	repo := newMemFlightsRepo()
	svc := NewService(repo)

	coin, err := svc.CreateCoin(ctx, "Monero", "xmr")
	if err != nil || coin.Symbol != "XMR" {
		t.Fatalf("CreateCoin failed: %+v err=%v", coin, err)
	}
	wallet, err := svc.CreateWallet(ctx, "main", coin.ID, "44abc", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Port conflict in target deployment set must fail even with no machines bound.
	_, err = svc.CreateFlightSheet(ctx, "bad-ports", []FlightTaskInput{
		{Instance: "a", WalletID: wallet.ID, Miner: MinerSpec{Adapter: AdapterXMRig}, PoolURLs: []string{"p1:3333"}, Config: TaskConfig{APIPort: 18080}},
		{Instance: "b", WalletID: wallet.ID, Miner: MinerSpec{Adapter: AdapterXMRig}, PoolURLs: []string{"p1:3333"}, Config: TaskConfig{APIPort: 18080}},
	})
	if !domain.IsCode(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for duplicate api_port, got %v", err)
	}

	// Valid sheet succeeds.
	sh, err := svc.CreateFlightSheet(ctx, "prod-xmr", []FlightTaskInput{
		{Instance: "cpu", WalletID: wallet.ID, Miner: MinerSpec{Adapter: AdapterXMRig}, PoolURLs: []string{"p1:3333", "p2:4444"}, Config: TaskConfig{APIPort: 18081}},
	})
	if err != nil {
		t.Fatalf("CreateFlightSheet failed: %v", err)
	}

	// Delete sheet, then attempt Update -> MUST return ErrNotFound (never resurrect!).
	if err := svc.DeleteFlightSheet(ctx, sh.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateFlightSheet(ctx, "admin", sh.ID, 1, "prod-xmr", sh.Tasks); !domain.IsCode(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound updating deleted flight sheet, got %v", err)
	}
}

func TestAdaptersOfficialReleasesAndWalletCoinAutoUpsert(t *testing.T) {
	adapters := ListAdapters()
	var foundXMRig, foundSRB bool
	for _, a := range adapters {
		if a.ID == AdapterXMRig && len(a.Releases) >= 3 && a.Releases[0].Version == "6.26.0" {
			foundXMRig = true
		}
		if a.ID == AdapterSRBMiner && len(a.Releases) >= 3 && a.Releases[0].Version == "3.4.6" {
			foundSRB = true
		}
	}
	if !foundXMRig || !foundSRB {
		t.Fatalf("expected official releases for xmrig and srbminer, got %+v", adapters)
	}

	ctx := context.Background()
	repo := newMemFlightsRepo()
	svc := NewService(repo)
	w, err := svc.CreateWalletWithSymbol(ctx, "auto-zeph", "", "zeph", "ZEPHaddr1", map[string]any{"source": "mexc"})
	if err != nil {
		t.Fatalf("CreateWalletWithSymbol failed: %v", err)
	}
	if w.CoinSymbol != "ZEPH" || w.CoinID == "" {
		t.Fatalf("expected auto-created ZEPH coin, got %+v", w)
	}
	// Second wallet reuses the existing ZEPH coin.
	w2, err := svc.CreateWalletWithSymbol(ctx, "auto-zeph-2", "", "ZEPH", "ZEPHaddr2", nil)
	if err != nil || w2.CoinID != w.CoinID {
		t.Fatalf("expected coin reuse for ZEPH: w1=%+v w2=%+v err=%v", w, w2, err)
	}
}
