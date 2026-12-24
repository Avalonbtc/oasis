package agent

import (
	"archive/tar"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

func TestParseHiveManifestAndLocateRoot(t *testing.T) {
	raw := "\xef\xbb\xbf# HiveOS custom manifest\r\n" +
		"export CUSTOM_NAME=demo_custom # miner name\r\n" +
		"CUSTOM_VERSION=\"1.2.3\"\r\n" +
		"CUSTOM_CONFIG_FILENAME=/hive/miners/custom/${CUSTOM_NAME}/miner.conf\r\n" +
		"CUSTOM_LOG_BASENAME='/var/log/miner/${CUSTOM_NAME}/${CUSTOM_NAME}'\r\n" +
		"CUSTOM_API_PORT=21550\r\n"

	m := ParseHiveManifest(raw)
	if m.Name != "demo_custom" || m.Version != "1.2.3" || m.APIPort != 21550 {
		t.Fatalf("unexpected manifest basics: %+v", m)
	}
	if m.ConfigFilename != "/hive/miners/custom/demo_custom/miner.conf" {
		t.Fatalf("unexpected expanded config path: %q", m.ConfigFilename)
	}
	if m.LogBasename != "/var/log/miner/demo_custom/demo_custom" {
		t.Fatalf("unexpected expanded log basename: %q", m.LogBasename)
	}

	root := t.TempDir()
	nested := filepath.Join(root, "demo_custom")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(nested, "h-manifest.conf"), []byte("CUSTOM_NAME=demo_custom\n"), 0o644)

	got, err := LocateHiveCustomRoot(root)
	if err != nil || got != nested {
		t.Fatalf("expected nested root %q, got %q (err=%v)", nested, got, err)
	}

	empty := t.TempDir()
	if _, err := LocateHiveCustomRoot(empty); err == nil {
		t.Fatal("expected error when no h-manifest.conf or h-run.sh exists")
	}
}

func TestParseHiveCustomFramedOutputAndRobustJSON(t *testing.T) {
	framed := []byte(
		"noise before\n" +
			"__OASIS_KHS__=88.5\n" +
			"__OASIS_STATS_BEGIN__\n" +
			`{"hs":["40.5", 48.0, NaN],"hs_units":"kh/s","ar":[18,1,0,"0;1"],"uptime":"600","ver":"1.0","algo":"demo","bus_numbers":["01:00.0",130]}` + "\n" +
			"__OASIS_STATS_END__\n",
	)
	statsJSON, khsRaw := ParseHiveCustomFramedOutput(framed)
	if khsRaw != "88.5" {
		t.Fatalf("expected khs=88.5, got %q", khsRaw)
	}
	st, err := parseHiveCustomStatsJSON(statsJSON, khsRaw)
	if err != nil {
		t.Fatal(err)
	}
	if st.HashrateHS == nil || *st.HashrateHS != 88500 || *st.Accepted != 18 || *st.Rejected != 1 || st.UptimeSec == nil || *st.UptimeSec != 600 {
		t.Fatalf("unexpected parsed stats: %+v", st)
	}
	if len(st.GPUHS) != 2 || st.GPUHS[0].Bus == nil || *st.GPUHS[0].Bus != 1 || st.GPUHS[1].Bus == nil || *st.GPUHS[1].Bus != 130 {
		t.Fatalf("unexpected GPUHS: %+v", st.GPUHS)
	}

	// Empty $stats falls back to $khs * 1000.
	onlyKHS := []byte("__OASIS_KHS__=12.5\n__OASIS_STATS_BEGIN__\n\n__OASIS_STATS_END__\n")
	sj, kr := ParseHiveCustomFramedOutput(onlyKHS)
	st2, err := parseHiveCustomStatsJSON(sj, kr)
	if err != nil || st2.HashrateHS == nil || *st2.HashrateHS != 12500 {
		t.Fatalf("expected khs fallback 12500, got %+v err=%v", st2, err)
	}
}

func TestHiveCustomEndToEndLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux-only end-to-end hive-custom runtime test")
	}

	archive := buildTarGz(t, []struct {
		name string
		body string
		kind byte
	}{
		{
			name: "demo_custom/h-manifest.conf",
			body: "CUSTOM_NAME=demo_custom\r\nCUSTOM_VERSION=2.1.0\r\nCUSTOM_CONFIG_FILENAME=/hive/miners/custom/${CUSTOM_NAME}/miner.conf\r\nCUSTOM_LOG_BASENAME=/var/log/miner/${CUSTOM_NAME}/${CUSTOM_NAME}\r\n",
			kind: tar.TypeReg,
		},
		{
			name: "demo_custom/h-config.sh",
			body: "#!/usr/bin/env bash\r\nprintf 'pool=%s\\nuser=%s\\nargs=%s\\n' \"$CUSTOM_URL\" \"$CUSTOM_TEMPLATE\" \"$CUSTOM_USER_CONFIG\" > \"$CUSTOM_CONFIG_FILENAME\"\r\n",
			kind: tar.TypeReg,
		},
		{
			name: "demo_custom/h-run.sh",
			body: "#!/usr/bin/env bash\r\nprintf 'started:%s\\n' \"$(cat \"$CUSTOM_CONFIG_FILENAME\")\" > \"${CUSTOM_LOG_BASENAME}.log\"\r\nsleep 30\r\n",
			kind: tar.TypeReg,
		},
		{
			name: "demo_custom/h-stats.sh",
			body: "#!/usr/bin/env bash\r\ngpu_cnt=$(grep -o '\"busids\"' \"$GPU_STATS_JSON\" | wc -l)\r\nkhs=\"150.5\"\r\nstats='{\"hs\":[\"70.0\",\"80.5\"],\"hs_units\":\"khs\",\"ar\":[21,2,0,\"0;1\"],\"uptime\":99,\"ver\":\"2.1.0\",\"algo\":\"demo\",\"bus_numbers\":[\"01:00.0\",130]}'\r\n# Intentionally call exit 0 like real third-party HiveOS scripts\r\n[ \"$gpu_cnt\" -ge 1 ] && exit 0\r\n",
			kind: tar.TypeReg,
		},
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	dl, err := NewDownloader(filepath.Join(dataDir, "cache"))
	if err != nil {
		t.Fatal(err)
	}
	ev, err := NewEventLog(dataDir, "boot-hive")
	if err != nil {
		t.Fatal(err)
	}
	sup := NewSupervisor(dataDir, "boot-hive", NewProcessRunner(), ev, NewWatchdog(DefaultWatchdogPolicy(), nil), nil)
	sup.SetDownloader(dl)
	defer sup.Close()

	ctx := context.Background()
	err = sup.ApplyDeployment(ctx, ApplyPayload{
		SheetID:   "sheet-1",
		SheetName: "Demo Custom",
		Version:   1,
		Tasks: []ApplyTaskSpec{{
			Instance: "gpu-custom",
			Adapter:  "hive-custom",
			PoolURLs: []string{"stratum+tcp://pool.example.com:3333"},
			Env: []string{
				"CUSTOM_TEMPLATE=wal1.rig01",
				"CUSTOM_USER_CONFIG=--boost 3",
				"CUSTOM_PASS=x",
				"CUSTOM_TLS=0",
			},
			Miner: ApplyMinerSpec{
				Adapter: "hive-custom",
				Name:    "demo_custom",
				Version: "2.1.0",
				URL:     srv.URL + "/demo_custom-2.1.0.tar.gz",
			},
			Config: ApplyTaskConfig{
				Algorithm:           "demo",
				VerificationSeconds: 1,
			},
		}},
	})
	if err != nil {
		t.Fatalf("ApplyDeployment failed: %v", err)
	}
	defer func() { _ = sup.StopInstance(ctx, "gpu-custom") }()

	// Verify h-config.sh wrote miner.conf and h-run.sh wrote log file.
	cfgPath := filepath.Join(dataDir, "instances", "gpu-custom", "versions", "2.1.0", "demo_custom", "miner.conf")
	cfgBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("expected miner.conf created by h-config.sh: %v", err)
	}
	cfgStr := string(cfgBytes)
	if !strings.Contains(cfgStr, "pool=stratum+tcp://pool.example.com:3333") ||
		!strings.Contains(cfgStr, "user=wal1.rig01") ||
		!strings.Contains(cfgStr, "args=--boost 3") {
		t.Fatalf("unexpected miner.conf content: %q", cfgStr)
	}

	// Update GPU stats file and collect live metrics from h-stats.sh (which calls exit 0).
	temp, fan, pwr, bus := 55.0, 60.0, 180.0, 1
	sup.UpdateHiveGPUStats([]protocol.GPUMetrics{{ID: "nv-0", Bus: &bus, BusID: "01:00.0", Vendor: "nvidia", TempC: &temp, FanPct: &fan, PowerW: &pwr}})

	metrics := sup.CollectMetrics(ctx)
	if len(metrics) != 1 || metrics[0].Stats == nil {
		t.Fatalf("expected 1 instance with live stats, got %+v", metrics)
	}
	st := metrics[0].Stats
	if st.HashrateHS == nil || *st.HashrateHS != 150500 || *st.Accepted != 21 || *st.Rejected != 2 || len(st.GPUHS) != 2 {
		t.Fatalf("unexpected hive-custom live stats: %+v", st)
	}
}
