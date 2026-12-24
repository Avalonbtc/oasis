package bmc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var (
	sumLicenseRE = regexp.MustCompile(`\b(SFT-OOB-LIC|SFT-DCMS-SINGLE)\b`)
	ansiRE       = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	secretNameRE = regexp.MustCompile(`(?i)(password|secret|key enrollment)`)
	digitsOnlyRE = regexp.MustCompile(`^[0-9]+$`)

	sumLocksMu sync.Mutex
	sumLocks   = make(map[string]*sync.Mutex)
)

const maxBIOSXMLBytes = 16 * 1024 * 1024

func machineSUMLock(machineID string) *sync.Mutex {
	sumLocksMu.Lock()
	defer sumLocksMu.Unlock()
	m, ok := sumLocks[machineID]
	if !ok {
		m = &sync.Mutex{}
		sumLocks[machineID] = m
	}
	return m
}

// BIOSSetting represents a single Supermicro SUM BIOS XML setting preserving raw vendor values
// (including hexadecimal and out-of-range defaults). Supports both legacy simple XML and
// Supermicro SUM 2.15.0 rich XML (type=Option|Numeric with Information metadata).
type BIOSSetting struct {
	ID        string   `xml:"-" json:"id,omitempty"`
	MenuPath  string   `xml:"-" json:"menu_path,omitempty"`
	Group     string   `xml:"-" json:"group,omitempty"`
	Menus     []string `xml:"-" json:"menus,omitempty"`
	Name      string   `xml:"name,attr" json:"name"`
	Kind      string   `xml:"-" json:"kind,omitempty"`
	Value     string   `xml:",chardata" json:"value"`
	Options   []string `xml:"-" json:"options,omitempty"`
	Minimum   *int64   `xml:"-" json:"minimum,omitempty"`
	Maximum   *int64   `xml:"-" json:"maximum,omitempty"`
	Step      *int64   `xml:"-" json:"step,omitempty"`
	Help      string   `xml:"-" json:"help,omitempty"`
	Condition string   `xml:"-" json:"condition,omitempty"`
	License   string   `xml:"-" json:"license,omitempty"`
}

// ParseSUMLicenses extracts Supermicro licenses BEFORE any password redaction is applied.
func ParseSUMLicenses(rawOutput string) []string {
	matches := sumLicenseRE.FindAllString(rawOutput, -1)
	seen := make(map[string]struct{}, len(matches))
	var out []string
	for _, m := range matches {
		if _, dup := seen[m]; dup {
			continue
		}
		seen[m] = struct{}{}
		out = append(out, m)
	}
	return out
}

// RedactSecret replaces non-empty secret occurrences with [REDACTED].
// Empty secrets are skipped to avoid corrupting output text.
func RedactSecret(text, secret string) string {
	if secret == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "[REDACTED]")
}

type xmlBiosCfg struct {
	XMLName  xml.Name     `xml:"BiosCfg"`
	Settings []xmlSetting `xml:"Setting"`
}

type xmlSetting struct {
	Name  string `xml:"name,attr"`
	Value string `xml:",chardata"`
}

type sumSettingInfo struct {
	Options []string
	Min     *int64
	Max     *int64
	Step    *int64
	Help    string
	WorkIf  string
	License string
}

func parseOptionalInt(raw string) *int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	v, err := strconv.ParseInt(raw, 0, 64)
	if err != nil {
		return nil
	}
	return &v
}

func menuKey(menus []string) string {
	b, _ := json.Marshal(menus)
	return string(b)
}

func settingID(menus []string, name string) string {
	path := make([]string, len(menus)+1)
	copy(path, menus)
	path[len(menus)] = name
	b, _ := json.Marshal(path)
	return string(b)
}

// ParseBIOSXML parses Supermicro SUM BIOS XML output without rewriting hex or out-of-range values.
// Handles both SUM 2.15.0 rich XML (type="Option"|"Numeric") and simple legacy <Setting> XML.
func ParseBIOSXML(data []byte) ([]BIOSSetting, error) {
	if len(data) > maxBIOSXMLBytes {
		return nil, fmt.Errorf("BIOS XML exceeds %d bytes", maxBIOSXMLBytes)
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.CharsetReader = latin1CharsetReader
	var (
		richSettings   []BIOSSetting
		legacySettings []BIOSSetting
		hasRich        bool
		menuStack      []string
		menuCounts     = make(map[string]int)
	)

	for {
		tok, err := dec.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			return nil, fmt.Errorf("parse BIOS XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "Menu":
				name := xmlAttr(t.Attr, "name")
				menuStack = append(menuStack, name)
				menuCounts[menuKey(menuStack)]++
			case "Setting":
				name := xmlAttr(t.Attr, "name")
				kind := xmlAttr(t.Attr, "type")
				menusCopy := make([]string, len(menuStack))
				copy(menusCopy, menuStack)

				if kind != "" {
					hasRich = true
					info, err := decodeSettingElement(dec)
					if err != nil {
						return nil, fmt.Errorf("parse BIOS setting %q: %w", name, err)
					}
					if (kind != "Option" && kind != "Numeric") || secretNameRE.MatchString(name) {
						continue
					}
					var val string
					var ok bool
					if kind == "Option" {
						val, ok = xmlAttrOK(t.Attr, "selectedOption")
					} else {
						val, ok = xmlAttrOK(t.Attr, "numericValue")
					}
					if !ok {
						continue
					}
					group := strings.Join(menusCopy, " / ")
					richSettings = append(richSettings, BIOSSetting{
						ID:        settingID(menusCopy, name),
						MenuPath:  strings.Join(menusCopy, " > "),
						Group:     group,
						Menus:     menusCopy,
						Name:      name,
						Kind:      kind,
						Value:     val,
						Options:   info.Options,
						Minimum:   info.Min,
						Maximum:   info.Max,
						Step:      info.Step,
						Help:      info.Help,
						Condition: info.WorkIf,
						License:   info.License,
					})
				} else {
					var val string
					_ = dec.DecodeElement(&val, &t)
					legacySettings = append(legacySettings, BIOSSetting{
						MenuPath: strings.Join(menusCopy, " > "),
						Group:    strings.Join(menusCopy, " / "),
						Menus:    menusCopy,
						Name:     name,
						Value:    strings.TrimSpace(val),
					})
				}
			}
		case xml.EndElement:
			if t.Name.Local == "Menu" && len(menuStack) > 0 {
				menuStack = menuStack[:len(menuStack)-1]
			}
		}
	}

	if !hasRich {
		return legacySettings, nil
	}

	// Filter out ambiguous duplicate setting IDs or menus (matching Supermicro SUM safety rules).
	idCounts := make(map[string]int, len(richSettings))
	for _, s := range richSettings {
		idCounts[s.ID]++
	}
	out := make([]BIOSSetting, 0, len(richSettings))
	for _, s := range richSettings {
		if idCounts[s.ID] != 1 {
			continue
		}
		ambiguousMenu := false
		for i := 1; i <= len(s.Menus); i++ {
			if menuCounts[menuKey(s.Menus[:i])] != 1 {
				ambiguousMenu = true
				break
			}
		}
		if ambiguousMenu {
			continue
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil, errors.New("no editable BIOS settings found in SUM XML")
	}
	return out, nil
}

func decodeSettingElement(dec *xml.Decoder) (sumSettingInfo, error) {
	var info sumSettingInfo
	depth := 1
	inInfo := false
	inAvailOpts := false
	var currentTag string
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return info, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Local == "Information" {
				inInfo = true
			} else if inInfo && t.Name.Local == "AvailableOptions" {
				inAvailOpts = true
			} else if inInfo {
				currentTag = t.Name.Local
			}
		case xml.CharData:
			if !inInfo {
				continue
			}
			text := string(t)
			switch {
			case inAvailOpts && currentTag == "Option":
				if trimmed := strings.TrimSpace(text); trimmed != "" {
					info.Options = append(info.Options, trimmed)
				}
			case currentTag == "MinValue":
				if v := parseOptionalInt(text); v != nil {
					info.Min = v
				}
			case currentTag == "MaxValue":
				if v := parseOptionalInt(text); v != nil {
					info.Max = v
				}
			case currentTag == "StepSize":
				if v := parseOptionalInt(text); v != nil {
					info.Step = v
				}
			case currentTag == "Help":
				info.Help += text
			case currentTag == "WorkIf":
				info.WorkIf += text
			case currentTag == "LicenseRequirement":
				info.License += text
			}
		case xml.EndElement:
			depth--
			if t.Name.Local == "Information" {
				inInfo = false
				inAvailOpts = false
				currentTag = ""
			} else if t.Name.Local == "AvailableOptions" {
				inAvailOpts = false
				currentTag = ""
			} else if currentTag == t.Name.Local {
				currentTag = ""
			}
		}
	}
	info.Help = strings.TrimSpace(info.Help)
	info.WorkIf = strings.TrimSpace(info.WorkIf)
	info.License = strings.TrimSpace(info.License)
	return info, nil
}

// ComputeBIOSRevision returns a deterministic revision hash over settings and pending changes.
func ComputeBIOSRevision(settings []BIOSSetting, pending map[string]string) string {
	if pending == nil {
		pending = map[string]string{}
	}
	raw, _ := json.Marshal([]any{settings, pending})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// BuildChangeAndRollbackXML builds minimal change XML and rollback XML preserving exact vendor values.
// Emits nested <Menu><Setting type="..." selectedOption|numericValue="..."/></Menu> for SUM 2.15.0
// rich settings, or flat <Setting name="...">val</Setting> for legacy settings.
func BuildChangeAndRollbackXML(current []BIOSSetting, desired map[string]string) (changeXML, rollbackXML []byte, err error) {
	byID := make(map[string]BIOSSetting, len(current))
	byName := make(map[string]BIOSSetting, len(current))
	hasRich := false
	for _, s := range current {
		if s.ID != "" {
			byID[s.ID] = s
		}
		if s.Name != "" {
			byName[s.Name] = s
		}
		if s.Kind != "" {
			hasRich = true
		}
	}

	keys := make([]string, 0, len(desired))
	for k := range desired {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	type changeItem struct {
		setting BIOSSetting
		want    string
	}
	var items []changeItem
	for _, k := range keys {
		want := desired[k]
		orig, ok := byID[k]
		if !ok {
			orig, ok = byName[k]
		}
		if !ok {
			return nil, nil, fmt.Errorf("unknown BIOS setting %q", k)
		}
		if orig.Kind == "Option" && len(orig.Options) > 0 {
			valid := false
			for _, opt := range orig.Options {
				if opt == want {
					valid = true
					break
				}
			}
			if !valid {
				return nil, nil, fmt.Errorf("%s: invalid option %q", orig.Name, want)
			}
		} else if orig.Kind == "Numeric" {
			if !digitsOnlyRE.MatchString(want) {
				return nil, nil, fmt.Errorf("%s: numeric value must be non-negative integer", orig.Name)
			}
			n, _ := strconv.ParseInt(want, 10, 64)
			if orig.Minimum != nil && n < *orig.Minimum {
				return nil, nil, fmt.Errorf("%s: value %d below min %d", orig.Name, n, *orig.Minimum)
			}
			if orig.Maximum != nil && n > *orig.Maximum {
				return nil, nil, fmt.Errorf("%s: value %d above max %d", orig.Name, n, *orig.Maximum)
			}
			if orig.Step != nil && *orig.Step > 0 {
				var base int64
				if orig.Minimum != nil {
					base = *orig.Minimum
				}
				if (n-base)%*orig.Step != 0 {
					return nil, nil, fmt.Errorf("%s: value %d does not match step %d", orig.Name, n, *orig.Step)
				}
			}
		}
		if orig.Value == want {
			continue
		}
		items = append(items, changeItem{setting: orig, want: want})
	}

	if !hasRich {
		var changes, rollbacks []xmlSetting
		for _, it := range items {
			changes = append(changes, xmlSetting{Name: it.setting.Name, Value: it.want})
			rollbacks = append(rollbacks, xmlSetting{Name: it.setting.Name, Value: it.setting.Value})
		}
		changeXML, err = xml.MarshalIndent(xmlBiosCfg{Settings: changes}, "", "  ")
		if err != nil {
			return nil, nil, err
		}
		rollbackXML, err = xml.MarshalIndent(xmlBiosCfg{Settings: rollbacks}, "", "  ")
		if err != nil {
			return nil, nil, err
		}
		changeXML = append([]byte(xml.Header), append(changeXML, '\n')...)
		rollbackXML = append([]byte(xml.Header), append(rollbackXML, '\n')...)
		return changeXML, rollbackXML, nil
	}

	chPairs := make([]sumSettingValue, len(items))
	rbPairs := make([]sumSettingValue, len(items))
	for i, it := range items {
		chPairs[i] = sumSettingValue{setting: it.setting, val: it.want}
		rbPairs[i] = sumSettingValue{setting: it.setting, val: it.setting.Value}
	}
	changeXML, err = encodeNestedBiosXML(chPairs)
	if err != nil {
		return nil, nil, err
	}
	rollbackXML, err = encodeNestedBiosXML(rbPairs)
	if err != nil {
		return nil, nil, err
	}
	return changeXML, rollbackXML, nil
}

type sumSettingValue struct {
	setting BIOSSetting
	val     string
}

type menuNode struct {
	name     string
	menus    []*menuNode
	menuByNm map[string]*menuNode
	settings []sumSettingValue
}

func encodeNestedBiosXML(items []sumSettingValue) ([]byte, error) {
	root := &menuNode{menuByNm: make(map[string]*menuNode)}
	for _, it := range items {
		cur := root
		for _, m := range it.setting.Menus {
			next, ok := cur.menuByNm[m]
			if !ok {
				next = &menuNode{name: m, menuByNm: make(map[string]*menuNode)}
				cur.menuByNm[m] = next
				cur.menus = append(cur.menus, next)
			}
			cur = next
		}
		cur.settings = append(cur.settings, it)
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.EncodeToken(xml.StartElement{Name: xml.Name{Local: "BiosCfg"}}); err != nil {
		return nil, err
	}
	if err := encodeMenuNode(enc, root); err != nil {
		return nil, err
	}
	if err := enc.EncodeToken(xml.EndElement{Name: xml.Name{Local: "BiosCfg"}}); err != nil {
		return nil, err
	}
	if err := enc.Flush(); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func encodeMenuNode(enc *xml.Encoder, node *menuNode) error {
	for _, s := range node.settings {
		attrName := "selectedOption"
		if s.setting.Kind == "Numeric" {
			attrName = "numericValue"
		}
		el := xml.StartElement{
			Name: xml.Name{Local: "Setting"},
			Attr: []xml.Attr{
				{Name: xml.Name{Local: "name"}, Value: s.setting.Name},
				{Name: xml.Name{Local: "type"}, Value: s.setting.Kind},
				{Name: xml.Name{Local: attrName}, Value: s.val},
			},
		}
		if err := enc.EncodeToken(el); err != nil {
			return err
		}
		if err := enc.EncodeToken(xml.EndElement{Name: el.Name}); err != nil {
			return err
		}
	}
	for _, child := range node.menus {
		el := xml.StartElement{
			Name: xml.Name{Local: "Menu"},
			Attr: []xml.Attr{{Name: xml.Name{Local: "name"}, Value: child.name}},
		}
		if err := enc.EncodeToken(el); err != nil {
			return err
		}
		if err := encodeMenuNode(enc, child); err != nil {
			return err
		}
		if err := enc.EncodeToken(xml.EndElement{Name: el.Name}); err != nil {
			return err
		}
	}
	return nil
}

// SUMReadResult holds live hardware BIOS inventory read from Supermicro SUM.
type SUMReadResult struct {
	Licenses []string
	Settings []BIOSSetting
	Output   string
}

// SUMWriteResult holds generated change/rollback XML and redacted SUM output.
type SUMWriteResult struct {
	Licenses    []string
	ChangeXML   []byte
	RollbackXML []byte
	Output      string
}

func runSUMCmd(ctx context.Context, sumPath, opDir, host, username, passFile, password, command, fileArg string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	args := []string{"-i", host, "-u", username, "-f", passFile, "-c", command}
	if fileArg != "" {
		args = append(args, "--file", fileArg)
	}
	cmd := exec.CommandContext(cctx, sumPath, args...)
	cmd.Dir = opDir
	outBytes, err := cmd.CombinedOutput()
	raw := string(outBytes)
	redacted := ansiRE.ReplaceAllString(RedactSecret(raw, password), "")
	_ = os.WriteFile(filepath.Join(opDir, command+".log"), []byte(redacted), 0o600)
	if err != nil {
		tail := redacted
		if len(tail) > 1800 {
			tail = tail[len(tail)-1800:]
		}
		return raw, fmt.Errorf("SUM %s failed: %w: %s", command, err, strings.TrimSpace(tail))
	}
	return raw, nil
}

func prepareSUMOp(sumPath, workDir, machineID, opID string, cfg Config) (host, opDir, passFile string, cleanup func(), err error) {
	if _, statErr := os.Stat(sumPath); statErr != nil {
		return "", "", "", nil, fmt.Errorf("SUM binary not accessible at %q: %w", sumPath, statErr)
	}
	host = resolveIPMIHost(cfg)
	if vErr := ValidateIPMIArgs(host, cfg.Username); vErr != nil {
		return "", "", "", nil, vErr
	}
	base := filepath.Join(workDir, machineID)
	_ = CleanupOldSUMDirs(base, time.Now().UTC())
	opDir = filepath.Join(base, opID)
	if mkErr := os.MkdirAll(opDir, 0o700); mkErr != nil {
		return "", "", "", nil, fmt.Errorf("create SUM op dir: %w", mkErr)
	}
	tmpPass, tmpErr := os.CreateTemp("", "oasis-sum-pass-*")
	if tmpErr != nil {
		return "", "", "", nil, fmt.Errorf("create temp password file: %w", tmpErr)
	}
	passFile = tmpPass.Name()
	if chErr := tmpPass.Chmod(0o600); chErr != nil {
		_ = tmpPass.Close()
		_ = os.Remove(passFile)
		return "", "", "", nil, chErr
	}
	if _, wErr := tmpPass.WriteString(cfg.Password + "\n"); wErr != nil {
		_ = tmpPass.Close()
		_ = os.Remove(passFile)
		return "", "", "", nil, wErr
	}
	_ = tmpPass.Close()
	cleanup = func() { _ = os.Remove(passFile) }
	return host, opDir, passFile, cleanup, nil
}

// RunSUMReadBIOS queries Supermicro OOB/DCMS licenses and reads the live BIOS configuration via SUM.
func RunSUMReadBIOS(ctx context.Context, sumPath, workDir, machineID, opID string, cfg Config) (SUMReadResult, error) {
	mu := machineSUMLock(machineID)
	mu.Lock()
	defer mu.Unlock()

	host, opDir, passFile, cleanup, err := prepareSUMOp(sumPath, workDir, machineID, opID, cfg)
	if err != nil {
		return SUMReadResult{}, err
	}
	defer cleanup()

	licRaw, err := runSUMCmd(ctx, sumPath, opDir, host, cfg.Username, passFile, cfg.Password, "QueryProductKey", "")
	if err != nil {
		return SUMReadResult{}, err
	}
	// IMPORTANT: parse license names BEFORE any secret redaction.
	licenses := ParseSUMLicenses(licRaw)
	if len(licenses) == 0 {
		return SUMReadResult{}, errors.New("BMC does not have SFT-OOB-LIC or SFT-DCMS-SINGLE license activated")
	}

	beforePath := filepath.Join(opDir, "before.xml")
	if _, err := runSUMCmd(ctx, sumPath, opDir, host, cfg.Username, passFile, cfg.Password, "GetCurrentBiosCfg", beforePath); err != nil {
		return SUMReadResult{}, err
	}
	xmlBytes, err := os.ReadFile(beforePath)
	if err != nil {
		return SUMReadResult{}, fmt.Errorf("read SUM before.xml: %w", err)
	}
	settings, err := ParseBIOSXML(xmlBytes)
	if err != nil {
		return SUMReadResult{}, err
	}
	return SUMReadResult{
		Licenses: licenses,
		Settings: settings,
		Output:   fmt.Sprintf("已通过 Supermicro SUM 读取 %d 项 BIOS 设置（授权：%s）", len(settings), strings.Join(licenses, ", ")),
	}, nil
}

// RunSUMWriteBIOS writes minimal BIOS changes via Supermicro SUM without rebooting the host.
// It always generates and persists rollback.xml alongside changes.xml in opDir.
func RunSUMWriteBIOS(ctx context.Context, sumPath, workDir, machineID, opID string, cfg Config, current []BIOSSetting, desired map[string]string) (SUMWriteResult, error) {
	mu := machineSUMLock(machineID)
	mu.Lock()
	defer mu.Unlock()

	changeXML, rollbackXML, err := BuildChangeAndRollbackXML(current, desired)
	if err != nil {
		return SUMWriteResult{}, err
	}

	host, opDir, passFile, cleanup, err := prepareSUMOp(sumPath, workDir, machineID, opID, cfg)
	if err != nil {
		return SUMWriteResult{}, err
	}
	defer cleanup()

	changesPath := filepath.Join(opDir, "changes.xml")
	rollbackPath := filepath.Join(opDir, "rollback.xml")
	if err := os.WriteFile(changesPath, changeXML, 0o600); err != nil {
		return SUMWriteResult{}, err
	}
	if err := os.WriteFile(rollbackPath, rollbackXML, 0o600); err != nil {
		return SUMWriteResult{}, err
	}

	licRaw, err := runSUMCmd(ctx, sumPath, opDir, host, cfg.Username, passFile, cfg.Password, "QueryProductKey", "")
	if err != nil {
		return SUMWriteResult{}, err
	}
	licenses := ParseSUMLicenses(licRaw)
	if len(licenses) == 0 {
		return SUMWriteResult{}, errors.New("BMC does not have SFT-OOB-LIC or SFT-DCMS-SINGLE license activated")
	}

	if _, err := runSUMCmd(ctx, sumPath, opDir, host, cfg.Username, passFile, cfg.Password, "ChangeBiosCfg", changesPath); err != nil {
		return SUMWriteResult{
			Licenses:    licenses,
			ChangeXML:   changeXML,
			RollbackXML: rollbackXML,
		}, err
	}
	return SUMWriteResult{
		Licenses:    licenses,
		ChangeXML:   changeXML,
		RollbackXML: rollbackXML,
		Output:      "SUM 已接受指定设置并保存回滚 XML。未重启机器；请安排重启后重新读取验证。",
	}, nil
}

// CleanupOldSUMDirs removes SUM operation directories older than 30 days.
func CleanupOldSUMDirs(baseDir string, now time.Time) error {
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	cutoff := 30 * 24 * time.Hour
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) > cutoff {
			_ = os.RemoveAll(filepath.Join(baseDir, e.Name()))
		}
	}
	return nil
}

func xmlAttr(attrs []xml.Attr, name string) string {
	v, _ := xmlAttrOK(attrs, name)
	return v
}

func xmlAttrOK(attrs []xml.Attr, name string) (string, bool) {
	for _, a := range attrs {
		if a.Name.Local == name {
			return a.Value, true
		}
	}
	return "", false
}

// latin1CharsetReader converts ISO-8859-1 / Latin-1 / US-ASCII XML byte streams to UTF-8
// (Supermicro SUM 2.15.0 emits <?xml version="1.0" encoding="ISO-8859-1"?>).
func latin1CharsetReader(charset string, input io.Reader) (io.Reader, error) {
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "iso-8859-1", "latin1", "latin-1", "us-ascii", "ascii":
		raw, err := io.ReadAll(input)
		if err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		buf.Grow(len(raw))
		var enc [utf8.UTFMax]byte
		for _, b := range raw {
			n := utf8.EncodeRune(enc[:], rune(b))
			buf.Write(enc[:n])
		}
		return &buf, nil
	default:
		return nil, fmt.Errorf("unsupported XML charset %q", charset)
	}
}
