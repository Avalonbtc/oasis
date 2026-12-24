package flights

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/domain"
)

var instanceNameRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// CoinDTO represents a cryptocurrency definition.
type CoinDTO struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Symbol   string `json:"symbol"`
	Revision int    `json:"revision"`
}

// WalletDTO represents a payout wallet bound to a coin.
type WalletDTO struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	CoinID     string         `json:"coin_id"`
	CoinSymbol string         `json:"coin_symbol,omitempty"`
	Address    string         `json:"address"`
	Extra      map[string]any `json:"extra"`
	Revision   int            `json:"revision"`
}

// FlightTaskInput defines one miner instance entry inside a flight sheet.
type FlightTaskInput struct {
	Instance string     `json:"instance"`
	Ordinal  int        `json:"ordinal"`
	WalletID string     `json:"wallet_id"`
	Miner    MinerSpec  `json:"miner"`
	PoolURLs []string   `json:"pool_urls"`
	Config   TaskConfig `json:"config"`
}

// FlightSheetDTO represents a flight sheet and its ordered tasks.
type FlightSheetDTO struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Version    int               `json:"version"`
	Tasks      []FlightTaskInput `json:"tasks"`
	UpdatedAt  string            `json:"updated_at"`
	ApplyJobID string            `json:"apply_job_id,omitempty"`
}

// CompileFlightSheet validates every task and checks API port / hive-custom conflicts
// strictly against the target deployment set.
func CompileFlightSheet(tasks []FlightTaskInput, wallets map[string]WalletDTO, coins map[string]CoinDTO, workerName string) ([]CompiledTask, error) {
	if len(tasks) == 0 {
		return nil, domain.NewError(domain.ErrValidation, "flight sheet must include at least one task")
	}

	seenInstances := make(map[string]struct{}, len(tasks))
	seenPorts := make(map[int]string)
	hiveCustomOwners := make(map[string]string)
	compiled := make([]CompiledTask, 0, len(tasks))

	for _, t := range tasks {
		if !instanceNameRE.MatchString(t.Instance) {
			return nil, domain.NewError(domain.ErrValidation, fmt.Sprintf("invalid instance name %q", t.Instance))
		}
		if _, dup := seenInstances[t.Instance]; dup {
			return nil, domain.NewError(domain.ErrValidation, fmt.Sprintf("duplicate instance name %q", t.Instance))
		}
		seenInstances[t.Instance] = struct{}{}

		if len(t.PoolURLs) == 0 && t.Miner.Adapter != AdapterHiveCustom {
			return nil, domain.NewError(domain.ErrValidation, fmt.Sprintf("instance %q requires at least one pool_url", t.Instance))
		}
		for _, p := range t.PoolURLs {
			if _, _, err := ParsePoolURL(p); err != nil {
				return nil, domain.NewError(domain.ErrValidation, fmt.Sprintf("instance %q: %v", t.Instance, err))
			}
		}

		if t.Config.APIPort != 0 {
			if t.Config.APIPort < 1 || t.Config.APIPort > 65535 {
				return nil, domain.NewError(domain.ErrValidation, fmt.Sprintf("instance %q: invalid api_port %d", t.Instance, t.Config.APIPort))
			}
			if owner, taken := seenPorts[t.Config.APIPort]; taken {
				return nil, domain.NewError(domain.ErrConflict, fmt.Sprintf("api_port %d conflict between instances %q and %q", t.Config.APIPort, owner, t.Instance))
			}
			seenPorts[t.Config.APIPort] = t.Instance
		}

		if t.Miner.Adapter == AdapterHiveCustom {
			pkgKey := strings.ToLower(strings.TrimSpace(t.Miner.Name))
			if owner, taken := hiveCustomOwners[pkgKey]; taken {
				return nil, domain.NewError(domain.ErrConflict, fmt.Sprintf("hive-custom conflict between instances %q and %q in target deployment set", owner, t.Instance))
			}
			hiveCustomOwners[pkgKey] = t.Instance
		}

		wallet, ok := wallets[t.WalletID]
		if !ok {
			if _, err := uuid.Parse(t.WalletID); err != nil {
				return nil, domain.NewError(domain.ErrValidation, fmt.Sprintf("instance %q: invalid wallet_id %q", t.Instance, t.WalletID))
			}
			return nil, domain.NewError(domain.ErrNotFound, fmt.Sprintf("instance %q: wallet %q not found", t.Instance, t.WalletID))
		}
		coin, ok := coins[wallet.CoinID]
		if !ok {
			return nil, domain.NewError(domain.ErrNotFound, fmt.Sprintf("instance %q: coin %q not found", t.Instance, wallet.CoinID))
		}

		firstPool := ""
		host, port := "", ""
		if len(t.PoolURLs) > 0 {
			firstPool = t.PoolURLs[0]
			host, port, _ = ParsePoolURL(firstPool)
		}
		pw := t.Config.Password
		if pw == "" {
			pw = "x"
		}
		email := ""
		if wallet.Extra != nil {
			if e, ok := wallet.Extra["email"].(string); ok {
				email = e
			}
		}
		vars := map[string]string{
			"WAL":         wallet.Address,
			"EWAL":        wallet.Address,
			"ZWAL":        wallet.Address,
			"DWAL":        wallet.Address,
			"WORKER_NAME": workerName,
			"COIN":        coin.Symbol,
			"PASS":        pw,
			"EMAIL":       email,
			"URL":         firstPool,
			"POOL":        firstPool,
			"URL_HOST":    host,
			"URL_PORT":    port,
		}

		ct, err := CompileAdapterArgs(t.Instance, t.Miner, t.PoolURLs, t.Config, vars)
		if err != nil {
			return nil, domain.NewError(domain.ErrValidation, fmt.Sprintf("instance %q: %v", t.Instance, err))
		}
		compiled = append(compiled, ct)
	}
	return compiled, nil
}
