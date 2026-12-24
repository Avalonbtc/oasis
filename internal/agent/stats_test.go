package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

func TestParseSRBMinerDualCPUAndGPU(t *testing.T) {
	body := []byte(`{
		"miner_version": "3.4.6",
		"mining_time": 1200,
		"gpu_devices": [
			{"id": 0, "bus_id": 1},
			{"id": 1, "bus_id": 130}
		],
		"algorithms": [{
			"name": "pyrinhash",
			"hashrate": {
				"cpu": {"total": 2500},
				"gpu": {"gpu0": 10000000, "gpu1": 12000000, "total": 22000000}
			},
			"shares": {"accepted": 42, "rejected": 1},
			"pool": {"connected": true}
		}]
	}`)
	st, err := parseSRBMinerStats(body)
	if err != nil {
		t.Fatal(err)
	}
	if st.Device != "cpu+gpu" || st.HashrateHS == nil || *st.HashrateHS != 22002500 {
		t.Fatalf("unexpected srbminer totals: %+v", st)
	}
	if len(st.GPUHS) != 2 || st.Accepted == nil || *st.Accepted != 42 || st.Rejected == nil || *st.Rejected != 1 {
		t.Fatalf("unexpected srbminer gpu/shares: %+v", st)
	}
}

func TestParseLolMinerStats(t *testing.T) {
	body := []byte(`{
		"Software": "lolMiner 1.94",
		"Session": {"Uptime": 600},
		"Workers": [
			{"Index": 0, "PCIE_Address": "01:00.0"},
			{"Index": 1, "PCIE_Address": "02:00.0"}
		],
		"Algorithms": [{
			"Algorithm": "KarlsenHashV2",
			"Performance_Factor": 1000000,
			"Total_Performance": 105.5,
			"Worker_Performance": [50.2, 55.3],
			"Total_Accepted": 18,
			"Total_Rejected": 0
		}]
	}`)
	st, err := parseLolMinerStats(body)
	if err != nil {
		t.Fatal(err)
	}
	if st.Version != "lolMiner 1.94" || st.HashrateHS == nil || *st.HashrateHS != 105500000 {
		t.Fatalf("unexpected lolminer stats: %+v", st)
	}
	if len(st.GPUHS) != 2 || st.GPUHS[0].Bus == nil || *st.GPUHS[0].Bus != 1 || st.GPUHS[1].Bus == nil || *st.GPUHS[1].Bus != 2 {
		t.Fatalf("unexpected lolminer gpu_hs: %+v", st.GPUHS)
	}
}

func TestParseRigelGMinerTRMBZMiner(t *testing.T) {
	rigel, err := parseRigelStats([]byte(`{
		"version": "1.21.2",
		"uptime": 321,
		"algorithm": "autolykos2",
		"hashrate": {"autolykos2": 320000000},
		"solution_stat": {"autolykos2": {"accepted": 12, "rejected": 2}},
		"devices": [{"id": 0, "pci_address": "0000:82:00.0", "hashrate": {"autolykos2": 320000000}}]
	}`))
	if err != nil || rigel.HashrateHS == nil || *rigel.HashrateHS != 320000000 || len(rigel.GPUHS) != 1 || *rigel.GPUHS[0].Bus != 0x82 {
		t.Fatalf("unexpected rigel stats: err=%v st=%+v", err, rigel)
	}

	gminer, err := parseGMinerStats([]byte(`{
		"miner": "GMiner 3.44",
		"uptime": 500,
		"algorithm": "KawPow",
		"total_accepted_shares": 9,
		"total_rejected_shares": 0,
		"devices": [
			{"gpu_id": 0, "bus_id": "0000:01:00.0", "speed": 30000000},
			{"gpu_id": 1, "bus_id": "0000:03:00.0", "speed": 31000000}
		]
	}`))
	if err != nil || gminer.HashrateHS == nil || *gminer.HashrateHS != 61000000 || len(gminer.GPUHS) != 2 {
		t.Fatalf("unexpected gminer stats: err=%v st=%+v", err, gminer)
	}

	trm, err := parseTeamRedMinerStats(
		[]byte(`{"STATUS":[{"Description":"teamredminer 0.10.21"}],"SUMMARY":[{"Elapsed":420,"MHS 30s":120.5,"Accepted":7,"Rejected":1}]}`),
		[]byte(`{"DEVS":[{"GPU":0,"Bus":3,"MHS 30s":60.0},{"GPU":1,"Bus":4,"MHS av":60.5}]}`),
	)
	if err != nil || trm.HashrateHS == nil || *trm.HashrateHS != 120500000 || len(trm.GPUHS) != 2 || *trm.GPUHS[1].Bus != 4 {
		t.Fatalf("unexpected teamredminer stats: err=%v st=%+v", err, trm)
	}

	bz, err := parseBZMinerStats([]byte(`{
		"bzminer_version": "23.0.2",
		"uptime_s": 88,
		"pools": [{"algorithm": "karlsen", "valid_solutions": 15, "rejected_solutions": 1}],
		"devices": [{"pci_bus_id": "01:00.0", "hashrate": [125000000]}]
	}`))
	if err != nil || bz.HashrateHS == nil || *bz.HashrateHS != 125000000 || len(bz.GPUHS) != 1 || *bz.GPUHS[0].Bus != 1 {
		t.Fatalf("unexpected bzminer stats: err=%v st=%+v", err, bz)
	}
}

func TestPollInstanceStatsHTTPDispatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stat":
			_, _ = w.Write([]byte(`{"miner":"GMiner 3.44","uptime":10,"algorithm":"KawPow","devices":[{"gpu_id":0,"bus_id":"0000:01:00.0","speed":25000000}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	st, err := PollInstanceStats(context.Background(), InstanceState{
		Adapter: "gminer",
		APIPort: port,
	})
	if err != nil || st == nil || st.HashrateHS == nil || *st.HashrateHS != 25000000 {
		t.Fatalf("PollInstanceStats gminer failed: err=%v st=%+v", err, st)
	}
}
