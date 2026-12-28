package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/domain"
)

var hhmmRE = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)

// EngineConfig configures the anti-storm alert pipeline and push channel senders.
type EngineConfig struct {
	AggregationWindow  time.Duration
	APNSSender         PushSender
	FCMSender          PushSender
	ProxyConfigured    bool
	OnAlert            func(userID uuid.UUID, deliveryID, code string, machineIDs []string, msg PushMessage)
	IsUserInForeground func(userID uuid.UUID) bool
	Now                func() time.Time
	Logger             *slog.Logger
}

// EventKindForCode maps backend event codes to canonical mobile alert kinds.
func EventKindForCode(code string) string {
	switch code {
	case "machine.offline":
		return "offline"
	case "machine.online":
		return "recovered"
	case "gpu.overheat", "gpu.critical_temp":
		return "overheat"
	case "miner.faulted":
		return "fault"
	default:
		return "info"
	}
}

type debounceKey struct {
	userID    uuid.UUID
	machineID uuid.UUID
}

type aggKey struct {
	userID uuid.UUID
	code   string
	group  string
}

type aggBucket struct {
	rule   AlertRule
	events []AlertEvent
	timer  *time.Timer
}

type cooldownKey struct {
	userID    uuid.UUID
	code      string
	machineID uuid.UUID
}

// Engine implements debounce (default 20s), batch aggregation (default 8s),
// cooldown/quiet-hours/foreground filtering, APNs/FCM dispatch, and delivery auditing.
type Engine struct {
	repo   Repository
	cfg    EngineConfig
	logger *slog.Logger

	mu             sync.Mutex
	debounceTimers map[debounceKey]*time.Timer
	notifiedOff    map[debounceKey]time.Time
	aggBuckets     map[aggKey]*aggBucket
	cooldowns      map[cooldownKey]time.Time
	rulesCache     []AlertRule
	rulesCachedAt  time.Time
	closed         bool
}

// NewEngine constructs an alert Engine.
func NewEngine(repo Repository, cfg EngineConfig) *Engine {
	if cfg.AggregationWindow <= 0 {
		cfg.AggregationWindow = 8 * time.Second
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Engine{
		repo:           repo,
		cfg:            cfg,
		logger:         logger,
		debounceTimers: make(map[debounceKey]*time.Timer),
		notifiedOff:    make(map[debounceKey]time.Time),
		aggBuckets:     make(map[aggKey]*aggBucket),
		cooldowns:      make(map[cooldownKey]time.Time),
	}
}

// Close cancels all pending debounce and aggregation timers cleanly.
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	for k, t := range e.debounceTimers {
		t.Stop()
		delete(e.debounceTimers, k)
	}
	for k, b := range e.aggBuckets {
		b.timer.Stop()
		delete(e.aggBuckets, k)
	}
}

const alertRulesCacheTTL = 30 * time.Second

func (e *Engine) getEnabledRules(ctx context.Context) ([]AlertRule, error) {
	now := e.cfg.Now()
	e.mu.Lock()
	if !e.rulesCachedAt.IsZero() && now.Sub(e.rulesCachedAt) < alertRulesCacheTTL {
		rules := e.rulesCache
		e.mu.Unlock()
		return rules, nil
	}
	e.mu.Unlock()

	rules, err := e.repo.ListEnabledAlertRules(ctx)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	e.rulesCache = rules
	e.rulesCachedAt = now
	e.mu.Unlock()
	return rules, nil
}

// HandleEvent evaluates an incoming alert event against all enabled user alert rules.
func (e *Engine) HandleEvent(ctx context.Context, ev AlertEvent) {
	rules, err := e.getEnabledRules(ctx)
	if err != nil {
		e.logger.Warn("list enabled alert rules failed", "err", err)
		return
	}
	for _, rule := range rules {
		uid, err := uuid.Parse(rule.UserID)
		if err != nil {
			continue
		}
		e.handleForRule(uid, rule, ev)
	}
}

func (e *Engine) handleForRule(userID uuid.UUID, rule AlertRule, ev AlertEvent) {
	dk := debounceKey{userID: userID, machineID: ev.MachineID}

	switch ev.Code {
	case "machine.offline":
		debounceDur := time.Duration(rule.MachineOfflineSec) * time.Second
		if debounceDur <= 0 {
			debounceDur = 20 * time.Second
		}
		e.mu.Lock()
		if e.closed {
			e.mu.Unlock()
			return
		}
		if old, ok := e.debounceTimers[dk]; ok {
			old.Stop()
		}
		evCopy := ev
		var timer *time.Timer
		timer = time.AfterFunc(debounceDur, func() {
			e.mu.Lock()
			if cur, ok := e.debounceTimers[dk]; !ok || cur != timer {
				e.mu.Unlock()
				return
			}
			delete(e.debounceTimers, dk)
			e.notifiedOff[dk] = e.cfg.Now()
			e.mu.Unlock()
			e.enqueueAggregate(userID, rule, evCopy)
		})
		e.debounceTimers[dk] = timer
		e.mu.Unlock()

	case "machine.online":
		e.mu.Lock()
		// Transient blip: cancel pending offline debounce -> ZERO notifications!
		if t, pending := e.debounceTimers[dk]; pending {
			t.Stop()
			delete(e.debounceTimers, dk)
			e.mu.Unlock()
			return
		}
		_, wasNotified := e.notifiedOff[dk]
		delete(e.notifiedOff, dk)
		e.mu.Unlock()
		if wasNotified && rule.NotifyOnlineRecover {
			e.enqueueAggregate(userID, rule, ev)
		}

	case "miner.faulted":
		if rule.MinerFaultEnabled {
			e.enqueueAggregate(userID, rule, ev)
		}

	case "gpu.overheat", "gpu.critical_temp":
		if ev.GPUTempC >= float64(rule.GPUTempLimitC) {
			e.enqueueAggregate(userID, rule, ev)
		}
	}
}

func (e *Engine) enqueueAggregate(userID uuid.UUID, rule AlertRule, ev AlertEvent) {
	ak := aggKey{userID: userID, code: ev.Code, group: ev.GroupName}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	b, ok := e.aggBuckets[ak]
	if !ok {
		b = &aggBucket{rule: rule}
		b.timer = time.AfterFunc(e.cfg.AggregationWindow, func() {
			e.flushBucket(ak)
		})
		e.aggBuckets[ak] = b
	}
	b.events = append(b.events, ev)
	e.mu.Unlock()
}

func (e *Engine) flushBucket(ak aggKey) {
	e.mu.Lock()
	b, ok := e.aggBuckets[ak]
	if !ok {
		e.mu.Unlock()
		return
	}
	delete(e.aggBuckets, ak)
	events := b.events
	rule := b.rule
	e.mu.Unlock()

	if len(events) == 0 {
		return
	}

	now := e.cfg.Now()

	// Check cooldown eligibility without mutating cooldowns yet so suppressed alerts
	// (quiet hours / foreground) do not consume cooldown time.
	filtered := make([]AlertEvent, 0, len(events))
	var cd time.Duration
	if ak.code == "machine.online" || rule.CooldownSec <= 0 {
		filtered = events
	} else {
		cd = time.Duration(rule.CooldownSec) * time.Second
		e.mu.Lock()
		for _, ev := range events {
			ck := cooldownKey{userID: ak.userID, code: ak.code, machineID: ev.MachineID}
			if last, seen := e.cooldowns[ck]; seen && now.Sub(last) < cd {
				continue
			}
			filtered = append(filtered, ev)
		}
		e.mu.Unlock()
	}
	if len(filtered) == 0 {
		return
	}

	msg, machineIDs := buildPushMessage(ak.code, ak.group, filtered)

	// Quiet hours & foreground suppression record audited 'suppressed' entries without burning cooldown.
	if inQuietHours(rule, now) {
		e.recordDelivery(context.Background(), "", ak.userID, "all", ak.code, machineIDs, msg, "suppressed", "quiet_hours")
		return
	}
	if e.cfg.IsUserInForeground != nil && e.cfg.IsUserInForeground(ak.userID) {
		e.recordDelivery(context.Background(), "", ak.userID, "all", ak.code, machineIDs, msg, "suppressed", "foreground")
		return
	}

	// Commit cooldown timestamps only when dispatching, and bound map growth.
	if cd > 0 {
		e.mu.Lock()
		for _, ev := range filtered {
			ck := cooldownKey{userID: ak.userID, code: ak.code, machineID: ev.MachineID}
			e.cooldowns[ck] = now
		}
		if len(e.cooldowns) > 512 {
			maxAge := cd
			if maxAge < time.Hour {
				maxAge = time.Hour
			}
			for k, ts := range e.cooldowns {
				if now.Sub(ts) > maxAge {
					delete(e.cooldowns, k)
				}
			}
		}
		if len(e.notifiedOff) > 512 {
			for k, ts := range e.notifiedOff {
				if now.Sub(ts) > 7*24*time.Hour {
					delete(e.notifiedOff, k)
				}
			}
		}
		e.mu.Unlock()
	}

	e.dispatch(context.Background(), ak.userID, ak.code, machineIDs, msg)
}

func (e *Engine) dispatch(ctx context.Context, userID uuid.UUID, code string, machineIDs []string, msg PushMessage) {
	deliveryID := uuid.NewString()
	msg.Data.Event = EventKindForCode(code)
	msg.Data.DeliveryID = deliveryID
	if e.cfg.OnAlert != nil {
		e.cfg.OnAlert(userID, deliveryID, code, machineIDs, msg)
	}
	targets, err := e.repo.ListActivePushTokensByUser(ctx, userID)
	if err != nil {
		e.logger.Warn("list active push tokens failed", "user_id", userID, "err", err)
		return
	}
	if len(targets) == 0 {
		if e.cfg.OnAlert != nil {
			e.recordDelivery(ctx, deliveryID, userID, "stream", code, machineIDs, msg, "sent", "")
		} else {
			e.recordDelivery(ctx, deliveryID, userID, "none", code, machineIDs, msg, "suppressed", "no_active_push_tokens")
		}
		return
	}
	for i, t := range targets {
		var sender PushSender
		switch t.Platform {
		case "ios":
			sender = e.cfg.APNSSender
		case "android":
			sender = e.cfg.FCMSender
		}
		rowID := deliveryID
		if i > 0 {
			rowID = uuid.NewString()
		}
		if sender == nil {
			e.recordDelivery(ctx, rowID, userID, t.Platform, code, machineIDs, msg, "suppressed", "sender_not_configured")
			continue
		}
		sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := sender.Send(sctx, t, msg)
		cancel()
		if err != nil {
			e.recordDelivery(ctx, rowID, userID, t.Platform, code, machineIDs, msg, "failed", err.Error())
			if errors.Is(err, ErrInvalidPushToken) {
				e.logger.Warn("disabling invalid push token",
					"user_id", userID,
					"device_session_id", t.DeviceSessionID,
					"platform", t.Platform,
					"err", err,
				)
				if dErr := e.repo.DisablePushToken(ctx, t.DeviceSessionID, t.PushToken); dErr != nil {
					e.logger.Warn("disable invalid push token failed", "err", dErr)
				}
			}
		} else {
			e.recordDelivery(ctx, rowID, userID, t.Platform, code, machineIDs, msg, "sent", "")
		}
	}
}

func (e *Engine) recordDelivery(ctx context.Context, deliveryID string, userID uuid.UUID, platform, code string, machineIDs []string, msg PushMessage, status, errMsg string) {
	if deliveryID == "" {
		deliveryID = uuid.NewString()
	}
	payload, _ := json.Marshal(map[string]any{
		"title":         msg.Title,
		"body":          msg.Body,
		"route":         msg.Data.Route,
		"type":          msg.Data.Type,
		"event":         msg.Data.Event,
		"delivery_id":   msg.Data.DeliveryID,
		"count":         msg.Data.Count,
		"machine_id":    msg.Data.MachineID,
		"group":         msg.Data.Group,
		"offline_since": msg.Data.OfflineSince,
	})
	var errPtr *string
	if errMsg != "" {
		errPtr = &errMsg
	}
	if err := e.repo.InsertAlertDelivery(ctx, AlertDelivery{
		ID:         deliveryID,
		UserID:     userID.String(),
		Platform:   platform,
		Code:       code,
		MachineIDs: machineIDs,
		Payload:    payload,
		Status:     status,
		Error:      errPtr,
		CreatedAt:  e.cfg.Now(),
	}); err != nil {
		e.logger.Warn("insert alert delivery failed", "err", err)
	}
}

// EnsureDefaultRule persists a default enabled alert rule when a user has none yet.
func (e *Engine) EnsureDefaultRule(ctx context.Context, userIDStr string) error {
	uid, err := uuid.Parse(userIDStr)
	if err != nil {
		return domain.NewError(domain.ErrValidation, "invalid user id")
	}
	_, err = e.repo.GetAlertRuleByUser(ctx, uid)
	if err == nil {
		return nil
	}
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	_, err = e.repo.SaveAlertRule(ctx, uid, DefaultAlertRule(userIDStr))
	return err
}

// ChannelStatus returns server-side APNs/FCM readiness and masked registered devices.
func (e *Engine) ChannelStatus(ctx context.Context, userIDStr string) (ChannelStatus, error) {
	uid, err := uuid.Parse(userIDStr)
	if err != nil {
		return ChannelStatus{}, domain.NewError(domain.ErrValidation, "invalid user id")
	}
	st := ChannelStatus{
		APNSConfigured:    e.cfg.APNSSender != nil,
		FCMConfigured:     e.cfg.FCMSender != nil,
		ProxyConfigured:   e.cfg.ProxyConfigured,
		RelayConfigured:   isRelaySender(e.cfg.APNSSender) || isRelaySender(e.cfg.FCMSender),
		RegisteredDevices: []RegisteredPushDevice{},
	}
	if s, ok := e.cfg.APNSSender.(*APNSSender); ok && s != nil {
		st.APNSBundleID = s.BundleID()
	}
	if s, ok := e.cfg.FCMSender.(*FCMSender); ok && s != nil {
		st.FCMProjectID = s.ProjectID()
	}
	targets, err := e.repo.ListActivePushTokensByUser(ctx, uid)
	if err != nil {
		return ChannelStatus{}, domain.WrapError(domain.ErrInternal, "list registered push devices", err)
	}
	for _, t := range targets {
		prefix := t.PushToken
		if len(prefix) > 8 {
			prefix = prefix[:8] + "..."
		}
		st.RegisteredDevices = append(st.RegisteredDevices, RegisteredPushDevice{
			Platform:    t.Platform,
			APNSSandbox: t.APNSSandbox,
			TokenPrefix: prefix,
		})
	}
	return st, nil
}

// GetRule returns the user's alert rule or DefaultAlertRule if none has been saved yet.
func (e *Engine) GetRule(ctx context.Context, userIDStr string) (AlertRule, error) {
	uid, err := uuid.Parse(userIDStr)
	if err != nil {
		return AlertRule{}, domain.NewError(domain.ErrValidation, "invalid user id")
	}
	rule, err := e.repo.GetAlertRuleByUser(ctx, uid)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return DefaultAlertRule(userIDStr), nil
		}
		return AlertRule{}, domain.WrapError(domain.ErrInternal, "load alert rule", err)
	}
	return rule, nil
}

// UpsertRule validates and persists the user's alert rule.
func (e *Engine) UpsertRule(ctx context.Context, userIDStr string, rule AlertRule) (AlertRule, error) {
	uid, err := uuid.Parse(userIDStr)
	if err != nil {
		return AlertRule{}, domain.NewError(domain.ErrValidation, "invalid user id")
	}
	if rule.MachineOfflineSec < 5 || rule.MachineOfflineSec > 3600 {
		return AlertRule{}, domain.NewError(domain.ErrValidation, "machine_offline_sec must be between 5 and 3600")
	}
	if rule.GPUTempLimitC < 40 || rule.GPUTempLimitC > 120 {
		return AlertRule{}, domain.NewError(domain.ErrValidation, "gpu_temp_limit_c must be between 40 and 120")
	}
	if rule.CooldownSec < 0 || rule.CooldownSec > 86400 {
		return AlertRule{}, domain.NewError(domain.ErrValidation, "cooldown_sec must be between 0 and 86400")
	}
	if rule.Timezone == "" {
		rule.Timezone = "Asia/Shanghai"
	}
	if _, err := time.LoadLocation(rule.Timezone); err != nil {
		return AlertRule{}, domain.NewError(domain.ErrValidation, "invalid IANA timezone: "+rule.Timezone)
	}
	if rule.QuietHoursStart != nil && *rule.QuietHoursStart != "" && !hhmmRE.MatchString(*rule.QuietHoursStart) {
		return AlertRule{}, domain.NewError(domain.ErrValidation, "quiet_hours_start must use HH:MM format")
	}
	if rule.QuietHoursEnd != nil && *rule.QuietHoursEnd != "" && !hhmmRE.MatchString(*rule.QuietHoursEnd) {
		return AlertRule{}, domain.NewError(domain.ErrValidation, "quiet_hours_end must use HH:MM format")
	}
	saved, err := e.repo.SaveAlertRule(ctx, uid, rule)
	if err != nil {
		return AlertRule{}, domain.WrapError(domain.ErrInternal, "save alert rule", err)
	}
	e.mu.Lock()
	e.rulesCachedAt = time.Time{}
	e.mu.Unlock()
	return saved, nil
}

// ListDeliveries lists recent push delivery audit records for userID.
func (e *Engine) ListDeliveries(ctx context.Context, userIDStr string, limit, offset int) ([]AlertDelivery, error) {
	uid, err := uuid.Parse(userIDStr)
	if err != nil {
		return nil, domain.NewError(domain.ErrValidation, "invalid user id")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	items, err := e.repo.ListAlertDeliveriesByUser(ctx, uid, limit, offset)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "list alert deliveries", err)
	}
	return items, nil
}

// SendTestPush immediately dispatches a test notification bypassing debounce, cooldown, and quiet hours.
func (e *Engine) SendTestPush(ctx context.Context, userIDStr string) error {
	uid, err := uuid.Parse(userIDStr)
	if err != nil {
		return domain.NewError(domain.ErrValidation, "invalid user id")
	}
	msg := PushMessage{
		Title:             "Oasis 测试推送",
		Body:              "如果您看到此消息，说明 APNs / FCM 系统级推送链路已连通。",
		InterruptionLevel: "active",
		Priority:          "HIGH",
		Data: PushPayloadData{
			Type:  "test",
			Count: 1,
			Route: "/alerts",
		},
	}
	e.dispatch(ctx, uid, "alert.test", []string{}, msg)
	return nil
}

func buildPushMessage(code, group string, events []AlertEvent) (PushMessage, []string) {
	seen := make(map[uuid.UUID]struct{}, len(events))
	unique := make([]AlertEvent, 0, len(events))
	machineIDs := make([]string, 0, len(events))
	for _, ev := range events {
		if _, dup := seen[ev.MachineID]; dup {
			continue
		}
		seen[ev.MachineID] = struct{}{}
		unique = append(unique, ev)
		machineIDs = append(machineIDs, ev.MachineID.String())
	}

	payloadType := strings.ReplaceAll(code, ".", "_")
	count := len(unique)
	groupLabel := group
	if groupLabel == "" {
		groupLabel = "默认分组"
	}

	if count == 1 {
		ev := unique[0]
		name := ev.MachineName
		if name == "" {
			name = ev.MachineID.String()[:8]
		}
		var offlineSince string
		if ev.OfflineSince != nil {
			offlineSince = ev.OfflineSince.UTC().Format(time.RFC3339)
		}
		msg := PushMessage{
			InterruptionLevel: "time-sensitive",
			Priority:          "HIGH",
			Data: PushPayloadData{
				Type:         payloadType,
				Count:        1,
				MachineID:    ev.MachineID.String(),
				Group:        group,
				OfflineSince: offlineSince,
				Route:        "/machines/" + ev.MachineID.String(),
			},
		}
		switch code {
		case "machine.offline":
			msg.Title = fmt.Sprintf("矿机 %s 已离线", name)
			if ev.OfflineSince != nil {
				msg.Body = fmt.Sprintf("最后在线 %s · 点击查看详情", ev.OfflineSince.Format("15:04"))
			} else {
				msg.Body = "断联超过阈值，点击查看详情"
			}
		case "machine.online":
			msg.Title = fmt.Sprintf("矿机 %s 已恢复上线", name)
			msg.Body = fmt.Sprintf("本次共离线 %s", formatDurationCN(ev.OfflineDurationSec))
			msg.InterruptionLevel = "active"
		case "gpu.overheat", "gpu.critical_temp":
			msg.Title = fmt.Sprintf("矿机 %s GPU 过热", name)
			msg.Body = fmt.Sprintf("当前最高温度 %.0f°C，点击查看详情", ev.GPUTempC)
		default:
			msg.Title = fmt.Sprintf("矿机 %s 告警 (%s)", name, code)
			msg.Body = "点击查看矿机详情"
		}
		return msg, machineIDs
	}

	// Batch notification (anti-storm aggregation).
	first := unique[0].MachineName
	if first == "" {
		first = unique[0].MachineID.String()[:8]
	}
	second := unique[1].MachineName
	if second == "" {
		second = unique[1].MachineID.String()[:8]
	}
	route := "/fleet?filter=offline&group=" + url.QueryEscape(group)
	title := fmt.Sprintf("批量告警：%s 共 %d 台矿机", groupLabel, count)
	if code == "machine.offline" {
		title = fmt.Sprintf("批量离线告警：%s 共 %d 台矿机离线", groupLabel, count)
	} else if code == "machine.online" {
		title = fmt.Sprintf("批量恢复：%s 共 %d 台矿机上线", groupLabel, count)
	}
	return PushMessage{
		Title:             title,
		Body:              fmt.Sprintf("包含 %s、%s 等 %d 台，点击查看列表", first, second, count),
		InterruptionLevel: "time-sensitive",
		Priority:          "HIGH",
		Data: PushPayloadData{
			Type:  payloadType,
			Count: count,
			Group: group,
			Route: route,
		},
	}, machineIDs
}

func inQuietHours(rule AlertRule, now time.Time) bool {
	if rule.QuietHoursStart == nil || rule.QuietHoursEnd == nil {
		return false
	}
	sMin, ok1 := parseHHMM(*rule.QuietHoursStart)
	eMin, ok2 := parseHHMM(*rule.QuietHoursEnd)
	if !ok1 || !ok2 || sMin == eMin {
		return false
	}
	loc, err := time.LoadLocation(rule.Timezone)
	if err != nil {
		loc = time.UTC
	}
	local := now.In(loc)
	cur := local.Hour()*60 + local.Minute()
	if sMin < eMin {
		return cur >= sMin && cur < eMin
	}
	// Overnight span (e.g. 23:00 -> 08:00).
	return cur >= sMin || cur < eMin
}

func parseHHMM(s string) (int, bool) {
	m := hhmmRE.FindStringSubmatch(strings.TrimSpace(s))
	if len(m) != 3 {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	return h*60 + min, true
}

func formatDurationCN(sec int64) string {
	if sec < 60 {
		return fmt.Sprintf("%d 秒", sec)
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d 小时 %d 分 %d 秒", h, m, s)
	}
	return fmt.Sprintf("%d 分 %d 秒", m, s)
}
