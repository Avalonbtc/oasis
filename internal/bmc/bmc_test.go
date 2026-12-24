package bmc

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRedfishTLSFixtureConcurrencyAndSensorCount(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redfish/v1/Chassis":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Members": []map[string]string{{"@odata.id": "/redfish/v1/Chassis/1"}},
			})
		case "/redfish/v1/Chassis/1/Power":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"PowerControl": []map[string]any{{"Name": "Server Power", "PowerConsumedWatts": 325.5}},
			})
		case "/redfish/v1/Chassis/1/Thermal":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Temperatures": []map[string]any{{"Name": "CPU1 Temp", "ReadingCelsius": 55.0, "Status": map[string]string{"Health": "OK"}}},
				"Fans":         []map[string]any{{"Name": "FAN1", "Reading": 4200, "ReadingUnits": "RPM", "Status": map[string]string{"Health": "OK"}}},
			})
		case "/redfish/v1/Systems":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Members": []map[string]string{{"@odata.id": "/redfish/v1/Systems/1"}},
			})
		case "/redfish/v1/Systems/1/Actions/ComputerSystem.Reset":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	caPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	cache := NewTLSClientCache(4)
	cfg := Config{Provider: "redfish", URL: srv.URL, Username: "ADMIN", Password: "secret", CAPEM: caPEM}

	res, err := CollectRedfish(context.Background(), cache, cfg)
	if err != nil {
		t.Fatalf("CollectRedfish failed: %v", err)
	}
	if res.Power.Watts == nil || *res.Power.Watts != 325.5 || res.SensorCount != 3 {
		t.Fatalf("unexpected redfish telemetry: %+v", res)
	}
	if err := RedfishPowerAction(context.Background(), cache, cfg, "ForceRestart"); err != nil {
		t.Fatalf("RedfishPowerAction failed: %v", err)
	}
	// Cache reused for same CA PEM.
	if cache.Len() != 1 {
		t.Fatalf("expected 1 cached TLS client, got %d", cache.Len())
	}
}

func TestIPMIValidationAndDCMIPower(t *testing.T) {
	if err := ValidateIPMIArgs("-badhost", "admin"); err == nil {
		t.Fatal("expected flag-injection host rejected")
	}
	if err := ValidateIPMIArgs("10.0.0.5", "-baduser"); err == nil {
		t.Fatal("expected flag-injection username rejected")
	}
	if err := ValidateIPMIArgs("10.0.0.5", "admin"); err != nil {
		t.Fatalf("expected valid args accepted: %v", err)
	}
	if ParseDCMIPowerReading("Instantaneous power reading: 0 Watts") != nil {
		t.Fatal("expected 0 Watts ignored")
	}
	w := ParseDCMIPowerReading("Instantaneous power reading: 245.5 Watts")
	if w == nil || *w != 245.5 {
		t.Fatalf("expected 245.5 Watts, got %v", w)
	}
}

func TestSUMBIOSLicenseBeforeRedactXMLAndCleanup(t *testing.T) {
	rawOut := "Activated: SFT-OOB-LIC and SFT-DCMS-SINGLE with secret=SFT-OOB-LIC"
	// Parse license FIRST before redacting secret!
	lics := ParseSUMLicenses(rawOut)
	if len(lics) != 2 || lics[0] != "SFT-OOB-LIC" || lics[1] != "SFT-DCMS-SINGLE" {
		t.Fatalf("unexpected licenses: %v", lics)
	}
	if RedactSecret("abc", "") != "abc" {
		t.Fatal("empty secret redaction must be a no-op")
	}
	if got := RedactSecret("pass=hunter2", "hunter2"); got != "pass=[REDACTED]" {
		t.Fatalf("unexpected redaction: %q", got)
	}

	sampleXML := []byte(`<?xml version="1.0"?>
<BiosCfg>
  <Menu name="Advanced">
    <Setting name="Above 4G Decoding">Disabled</Setting>
    <Setting name="CustomHex">0xFFFE</Setting>
  </Menu>
</BiosCfg>`)
	settings, err := ParseBIOSXML(sampleXML)
	if err != nil || len(settings) != 2 {
		t.Fatalf("ParseBIOSXML failed: len=%d err=%v", len(settings), err)
	}
	change, rollback, err := BuildChangeAndRollbackXML(settings, map[string]string{
		"Above 4G Decoding": "Enabled",
		"CustomHex":         "0x0001",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(change), "Enabled") || !strings.Contains(string(rollback), "0xFFFE") {
		t.Fatalf("expected minimal change and raw hex rollback;\nchange=%s\nrollback=%s", change, rollback)
	}

	// Verify >30d directory cleanup.
	base := t.TempDir()
	oldDir := filepath.Join(base, "op-old")
	newDir := filepath.Join(base, "op-new")
	_ = os.MkdirAll(oldDir, 0o700)
	_ = os.MkdirAll(newDir, 0o700)
	now := time.Now()
	_ = os.Chtimes(oldDir, now.Add(-31*24*time.Hour), now.Add(-31*24*time.Hour))
	if err := CleanupOldSUMDirs(base, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatal("expected old SUM dir removed")
	}
	if _, err := os.Stat(newDir); err != nil {
		t.Fatal("expected recent SUM dir kept")
	}
}

func TestIPMIParsingAndHostResolution(t *testing.T) {
	if got := resolveIPMIHost(Config{Host: "10.0.0.205", URL: "https://10.0.0.1:8443"}); got != "10.0.0.205" {
		t.Fatalf("expected Host priority, got %q", got)
	}
	if got := resolveIPMIHost(Config{URL: "https://10.0.0.201:443/redfish/v1"}); got != "10.0.0.201" {
		t.Fatalf("expected stripped URL host, got %q", got)
	}
	if got := resolveIPMIHost(Config{URL: "10.0.0.202:623"}); got != "10.0.0.202" {
		t.Fatalf("expected host without port, got %q", got)
	}
	if got := ParseChassisPowerStatus("Chassis Power is on\n"); got != "On" {
		t.Fatalf("expected On, got %q", got)
	}
	if got := ParseChassisPowerStatus("Chassis Power is off\n"); got != "Off" {
		t.Fatalf("expected Off, got %q", got)
	}

	raw := strings.Join([]string{
		"CPU1 Temp        | 58.000     | degrees C  | ok    | 5.000 | 5.000 | 10.000 | 90.000 | 95.000 | 95.000",
		"FAN1             | 2600.000   | RPM        | ok    | 300.0 | 500.0 | 700.0  | 25300  | 25400  | 25500",
		"FAN2             | na         |            | na    | na    | na    | na     | na     | na     | na",
		"P1_VDDCR         | 0.833      | Volts      | ok    | 0.392 | 0.500 | 0.608  | 1.571  | 1.733  | 1.805",
		"VRMCpu1 Temp     | 73.000     | degrees C  | nc    | 5.000 | 5.000 | 10.000 | 95.000 | 100.0  | 105.0",
		"Chassis Intru    | 0x0        | discrete   | 0x0000| na    | na    | na     | na     | na     | na",
	}, "\n")
	sensors := ParseIPMISensorList(raw)
	if len(sensors) != 4 {
		t.Fatalf("expected 4 numeric sensors, got %d: %+v", len(sensors), sensors)
	}
	if sensors[0].Name != "CPU1 Temp" || sensors[0].Kind != "temp" || sensors[0].Unit != "°C" || sensors[0].Health != "OK" || *sensors[0].Reading != 58 {
		t.Fatalf("unexpected CPU1 Temp sensor: %+v", sensors[0])
	}
	if sensors[1].Name != "FAN1" || sensors[1].Kind != "fan" || sensors[1].Unit != "RPM" || *sensors[1].Reading != 2600 {
		t.Fatalf("unexpected FAN1 sensor: %+v", sensors[1])
	}
	if sensors[2].Name != "P1_VDDCR" || sensors[2].Kind != "voltage" || sensors[2].Unit != "V" {
		t.Fatalf("unexpected voltage sensor: %+v", sensors[2])
	}
	if sensors[3].Health != "Warning" {
		t.Fatalf("expected nc -> Warning, got %+v", sensors[3])
	}
}

func TestIPMICombinedBatchParseAndDCMINegCache(t *testing.T) {
	combined := "Chassis Power is on\nCPU1 Temp        | 54.000     | degrees C  | ok    | 5 | 5 | 10 | 90 | 95 | 95\n"
	if got := ParseChassisPowerStatus(combined); got != "On" {
		t.Fatalf("expected On from combined output, got %q", got)
	}
	sns := ParseIPMISensorList(combined)
	if len(sns) != 1 || sns[0].Name != "CPU1 Temp" {
		t.Fatalf("expected 1 sensor from combined output, got %+v", sns)
	}

	resetDCMINegCache()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	if isDCMISkipped("10.0.0.201", now) {
		t.Fatal("expected clean neg cache")
	}
	markDCMIUnsupported("10.0.0.201", now)
	if !isDCMISkipped("10.0.0.201", now.Add(time.Hour)) {
		t.Fatal("expected host skipped within 24h")
	}
	if isDCMISkipped("10.0.0.201", now.Add(25*time.Hour)) {
		t.Fatal("expected host retried after 24h")
	}
}

func TestSUM215RichBIOSXMLParseValidateAndNestedChangeXML(t *testing.T) {
	richXML := []byte(`<?xml version="1.0" encoding="ISO-8859-1"?>
<BiosCfg>
  <Menu name="Advanced">
    <Menu name="CPU Configuration">
      <Setting name="NUMA nodes per socket" type="Option" selectedOption="NPS1">
        <Information>
          <AvailableOptions>
            <Option>NPS0</Option>
            <Option>NPS1</Option>
            <Option>NPS4</Option>
          </AvailableOptions>
          <Help>Select NUMA nodes per socket</Help>
        </Information>
      </Setting>
      <Setting name="cTDP Control" type="Numeric" numericValue="225">
        <Information>
          <MinValue>120</MinValue>
          <MaxValue>240</MaxValue>
          <StepSize>5</StepSize>
        </Information>
      </Setting>
      <Setting name="Admin Password" type="Password" />
    </Menu>
  </Menu>
</BiosCfg>`)

	settings, err := ParseBIOSXML(richXML)
	if err != nil {
		t.Fatalf("ParseBIOSXML rich failed: %v", err)
	}
	if len(settings) != 2 {
		t.Fatalf("expected 2 editable settings (password skipped), got %d: %+v", len(settings), settings)
	}
	if settings[0].Group != "Advanced / CPU Configuration" || len(settings[0].Options) != 3 || settings[0].Value != "NPS1" {
		t.Fatalf("unexpected option setting: %+v", settings[0])
	}
	if settings[1].Minimum == nil || *settings[1].Minimum != 120 || *settings[1].Maximum != 240 || *settings[1].Step != 5 {
		t.Fatalf("unexpected numeric bounds: %+v", settings[1])
	}

	// Reject invalid option and step mismatch.
	if _, _, err := BuildChangeAndRollbackXML(settings, map[string]string{settings[0].ID: "NPS9"}); err == nil {
		t.Fatal("expected invalid option error")
	}
	if _, _, err := BuildChangeAndRollbackXML(settings, map[string]string{settings[1].ID: "223"}); err == nil {
		t.Fatal("expected step mismatch error")
	}

	chXML, rbXML, err := BuildChangeAndRollbackXML(settings, map[string]string{
		settings[0].ID: "NPS4",
		settings[1].ID: "240",
	})
	if err != nil {
		t.Fatalf("BuildChangeAndRollbackXML failed: %v", err)
	}
	chStr, rbStr := string(chXML), string(rbXML)
	if !strings.Contains(chStr, `<Menu name="CPU Configuration">`) || !strings.Contains(chStr, `selectedOption="NPS4"`) || !strings.Contains(chStr, `numericValue="240"`) {
		t.Fatalf("unexpected nested change XML:\n%s", chStr)
	}
	if !strings.Contains(rbStr, `selectedOption="NPS1"`) || !strings.Contains(rbStr, `numericValue="225"`) {
		t.Fatalf("unexpected nested rollback XML:\n%s", rbStr)
	}
	rev := ComputeBIOSRevision(settings, nil)
	if len(rev) != 16 {
		t.Fatalf("expected 16-char revision hash, got %q", rev)
	}
}
