package flights

import "strings"

// PoolServer describes a regional stratum endpoint for a mining pool preset.
type PoolServer struct {
	Region string `json:"region"`
	URL    string `json:"url"`
	SSL    bool   `json:"ssl"`
	Port   int    `json:"port"`
}

// PoolPreset describes a curated HiveOS-style pool entry for Flight Sheet creation.
type PoolPreset struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Coin      string       `json:"coin"`
	Algorithm string       `json:"algorithm"`
	Website   string       `json:"website"`
	Servers   []PoolServer `json:"servers"`
}

var curatedPools = []PoolPreset{
	{
		ID: "supportxmr-xmr", Name: "SupportXMR", Coin: "XMR", Algorithm: "rx/0", Website: "https://supportxmr.com",
		Servers: []PoolServer{
			{Region: "Global", URL: "pool.supportxmr.com:443", SSL: true, Port: 443},
			{Region: "Global TCP", URL: "pool.supportxmr.com:3333", SSL: false, Port: 3333},
		},
	},
	{
		ID: "hashvault-xmr", Name: "HashVault", Coin: "XMR", Algorithm: "rx/0", Website: "https://monero.hashvault.pro",
		Servers: []PoolServer{
			{Region: "Global SSL", URL: "pool.hashvault.pro:443", SSL: true, Port: 443},
			{Region: "Global TCP", URL: "pool.hashvault.pro:3333", SSL: false, Port: 3333},
		},
	},
	{
		ID: "nanopool-xmr", Name: "Nanopool", Coin: "XMR", Algorithm: "rx/0", Website: "https://xmr.nanopool.org",
		Servers: []PoolServer{
			{Region: "Asia", URL: "xmr-asia1.nanopool.org:10343", SSL: true, Port: 10343},
			{Region: "EU", URL: "xmr-eu1.nanopool.org:10343", SSL: true, Port: 10343},
			{Region: "US", URL: "xmr-us-east1.nanopool.org:10343", SSL: true, Port: 10343},
		},
	},
	{
		ID: "herominers-zeph", Name: "HeroMiners", Coin: "ZEPH", Algorithm: "rx/0", Website: "https://zephyr.herominers.com",
		Servers: []PoolServer{
			{Region: "Asia", URL: "hk.zephyr.herominers.com:1123", SSL: false, Port: 1123},
			{Region: "EU", URL: "de.zephyr.herominers.com:1123", SSL: false, Port: 1123},
			{Region: "US", URL: "us.zephyr.herominers.com:1123", SSL: false, Port: 1123},
		},
	},
	{
		ID: "2miners-rvn", Name: "2Miners", Coin: "RVN", Algorithm: "kawpow", Website: "https://rvn.2miners.com",
		Servers: []PoolServer{
			{Region: "Asia", URL: "asia-rvn.2miners.com:6060", SSL: false, Port: 6060},
			{Region: "EU", URL: "rvn.2miners.com:6060", SSL: false, Port: 6060},
			{Region: "US", URL: "us-rvn.2miners.com:6060", SSL: false, Port: 6060},
			{Region: "EU SSL", URL: "stratum+ssl://rvn.2miners.com:16060", SSL: true, Port: 16060},
		},
	},
	{
		ID: "2miners-etc", Name: "2Miners", Coin: "ETC", Algorithm: "etchash", Website: "https://etc.2miners.com",
		Servers: []PoolServer{
			{Region: "Asia", URL: "asia-etc.2miners.com:1010", SSL: false, Port: 1010},
			{Region: "EU", URL: "etc.2miners.com:1010", SSL: false, Port: 1010},
			{Region: "US", URL: "us-etc.2miners.com:1010", SSL: false, Port: 1010},
		},
	},
	{
		ID: "2miners-erg", Name: "2Miners", Coin: "ERG", Algorithm: "autolykos2", Website: "https://erg.2miners.com",
		Servers: []PoolServer{
			{Region: "Asia", URL: "asia-erg.2miners.com:8888", SSL: false, Port: 8888},
			{Region: "EU", URL: "erg.2miners.com:8888", SSL: false, Port: 8888},
			{Region: "US", URL: "us-erg.2miners.com:8888", SSL: false, Port: 8888},
		},
	},
	{
		ID: "woolypooly-kas", Name: "WoolyPooly", Coin: "KAS", Algorithm: "kheavyhash", Website: "https://woolypooly.com",
		Servers: []PoolServer{
			{Region: "Global", URL: "pool.woolypooly.com:3112", SSL: false, Port: 3112},
			{Region: "Asia", URL: "pool.sg.woolypooly.com:3112", SSL: false, Port: 3112},
			{Region: "EU", URL: "pool.eu.woolypooly.com:3112", SSL: false, Port: 3112},
		},
	},
	{
		ID: "kryptex-nexa", Name: "Kryptex", Coin: "NEXA", Algorithm: "nexapow", Website: "https://pool.kryptex.com/nexa",
		Servers: []PoolServer{
			{Region: "Global", URL: "nexa.kryptex.network:7777", SSL: false, Port: 7777},
			{Region: "Global SSL", URL: "stratum+ssl://nexa.kryptex.network:8888", SSL: true, Port: 8888},
		},
	},
	{
		ID: "herominers-alph", Name: "HeroMiners", Coin: "ALPH", Algorithm: "blake3", Website: "https://alephium.herominers.com",
		Servers: []PoolServer{
			{Region: "Asia", URL: "hk.alephium.herominers.com:1199", SSL: false, Port: 1199},
			{Region: "EU", URL: "de.alephium.herominers.com:1199", SSL: false, Port: 1199},
			{Region: "US", URL: "us.alephium.herominers.com:1199", SSL: false, Port: 1199},
		},
	},
	{
		ID: "f2pool-etc", Name: "F2Pool", Coin: "ETC", Algorithm: "etchash", Website: "https://www.f2pool.com",
		Servers: []PoolServer{
			{Region: "Global", URL: "etc.f2pool.com:8118", SSL: false, Port: 8118},
		},
	},
	{
		ID: "herominers-dnx", Name: "HeroMiners", Coin: "DNX", Algorithm: "dynexsolve", Website: "https://dynex.herominers.com",
		Servers: []PoolServer{
			{Region: "Asia", URL: "hk.dynex.herominers.com:1120", SSL: false, Port: 1120},
			{Region: "EU", URL: "de.dynex.herominers.com:1120", SSL: false, Port: 1120},
		},
	},
}

// ListPools returns curated pool presets, optionally filtered by coin symbol (case-insensitive).
func ListPools(coinFilter string) []PoolPreset {
	c := strings.ToUpper(strings.TrimSpace(coinFilter))
	if c == "" {
		out := make([]PoolPreset, len(curatedPools))
		copy(out, curatedPools)
		return out
	}
	out := make([]PoolPreset, 0)
	for _, p := range curatedPools {
		if p.Coin == c {
			out = append(out, p)
		}
	}
	return out
}
