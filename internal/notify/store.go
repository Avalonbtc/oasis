package notify

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/oasis-ops/oasis/internal/store/db"
)

// ErrNotFound indicates a missing alert rule.
var ErrNotFound = errors.New("not found")

// Repository defines the narrow storage contract required by Engine.
type Repository interface {
	GetAlertRuleByUser(ctx context.Context, userID uuid.UUID) (AlertRule, error)
	ListEnabledAlertRules(ctx context.Context) ([]AlertRule, error)
	SaveAlertRule(ctx context.Context, userID uuid.UUID, rule AlertRule) (AlertRule, error)
	ListActivePushTokensByUser(ctx context.Context, userID uuid.UUID) ([]PushTarget, error)
	DisablePushToken(ctx context.Context, deviceSessionID uuid.UUID, pushToken string) error
	InsertAlertDelivery(ctx context.Context, d AlertDelivery) error
	ListAlertDeliveriesByUser(ctx context.Context, userID uuid.UUID, limit, offset int) ([]AlertDelivery, error)
}

// PGStore adapts sqlc-generated db.Querier to Repository.
type PGStore struct {
	q db.Querier
}

// NewPGStore constructs a PostgreSQL-backed notify Repository.
func NewPGStore(q db.Querier) *PGStore {
	return &PGStore{q: q}
}

func (s *PGStore) GetAlertRuleByUser(ctx context.Context, userID uuid.UUID) (AlertRule, error) {
	r, err := s.q.GetAlertRuleByUser(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AlertRule{}, ErrNotFound
		}
		return AlertRule{}, err
	}
	return toAlertRule(r), nil
}

func (s *PGStore) ListEnabledAlertRules(ctx context.Context) ([]AlertRule, error) {
	rows, err := s.q.ListEnabledAlertRules(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AlertRule, 0, len(rows))
	for _, r := range rows {
		out = append(out, toAlertRule(r))
	}
	return out, nil
}

func (s *PGStore) SaveAlertRule(ctx context.Context, userID uuid.UUID, rule AlertRule) (AlertRule, error) {
	existing, err := s.q.GetAlertRuleByUser(ctx, userID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return AlertRule{}, err
		}
		created, err := s.q.CreateAlertRule(ctx, db.CreateAlertRuleParams{
			ID:                  uuid.New(),
			UserID:              userID,
			MachineOfflineSec:   int32(rule.MachineOfflineSec),
			NotifyOnlineRecover: rule.NotifyOnlineRecover,
			GpuTempLimitC:       int32(rule.GPUTempLimitC),
			MinerFaultEnabled:   rule.MinerFaultEnabled,
			CooldownSec:         int32(rule.CooldownSec),
			QuietHoursStart:     rule.QuietHoursStart,
			QuietHoursEnd:       rule.QuietHoursEnd,
			Timezone:            rule.Timezone,
			Enabled:             rule.Enabled,
		})
		if err != nil {
			return AlertRule{}, err
		}
		return toAlertRule(created), nil
	}

	updated, err := s.q.UpdateAlertRule(ctx, db.UpdateAlertRuleParams{
		ID:                  existing.ID,
		UserID:              userID,
		MachineOfflineSec:   int32(rule.MachineOfflineSec),
		NotifyOnlineRecover: rule.NotifyOnlineRecover,
		GpuTempLimitC:       int32(rule.GPUTempLimitC),
		MinerFaultEnabled:   rule.MinerFaultEnabled,
		CooldownSec:         int32(rule.CooldownSec),
		QuietHoursStart:     rule.QuietHoursStart,
		QuietHoursEnd:       rule.QuietHoursEnd,
		Timezone:            rule.Timezone,
		Enabled:             rule.Enabled,
	})
	if err != nil {
		return AlertRule{}, err
	}
	return toAlertRule(updated), nil
}

func (s *PGStore) ListActivePushTokensByUser(ctx context.Context, userID uuid.UUID) ([]PushTarget, error) {
	rows, err := s.q.ListActivePushTokensByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]PushTarget, 0, len(rows))
	for _, r := range rows {
		out = append(out, PushTarget{
			DeviceSessionID: r.DeviceSessionID,
			UserID:          r.UserID,
			Platform:        r.Platform,
			PushToken:       r.PushToken,
			APNSSandbox:     r.ApnsSandbox,
		})
	}
	return out, nil
}

func (s *PGStore) DisablePushToken(ctx context.Context, deviceSessionID uuid.UUID, pushToken string) error {
	_, err := s.q.DisableDevicePushToken(ctx, db.DisableDevicePushTokenParams{
		DeviceSessionID: deviceSessionID,
		PushToken:       pushToken,
		UpdatedAt:       time.Now().UTC(),
	})
	return err
}

func (s *PGStore) InsertAlertDelivery(ctx context.Context, d AlertDelivery) error {
	id, err := uuid.Parse(d.ID)
	if err != nil {
		id = uuid.New()
	}
	uid, err := uuid.Parse(d.UserID)
	if err != nil {
		return err
	}
	mids := make([]uuid.UUID, 0, len(d.MachineIDs))
	for _, ms := range d.MachineIDs {
		if mid, err := uuid.Parse(ms); err == nil {
			mids = append(mids, mid)
		}
	}
	payload := d.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	_, err = s.q.InsertAlertDelivery(ctx, db.InsertAlertDeliveryParams{
		ID:         id,
		UserID:     uid,
		Platform:   d.Platform,
		Code:       d.Code,
		MachineIds: mids,
		Payload:    payload,
		Status:     d.Status,
		Error:      d.Error,
		CreatedAt:  d.CreatedAt,
	})
	return err
}

func (s *PGStore) ListAlertDeliveriesByUser(ctx context.Context, userID uuid.UUID, limit, offset int) ([]AlertDelivery, error) {
	rows, err := s.q.ListAlertDeliveriesByUser(ctx, db.ListAlertDeliveriesByUserParams{
		UserID: userID,
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		return nil, err
	}
	out := make([]AlertDelivery, 0, len(rows))
	for _, r := range rows {
		mids := make([]string, 0, len(r.MachineIds))
		for _, mid := range r.MachineIds {
			mids = append(mids, mid.String())
		}
		out = append(out, AlertDelivery{
			ID:         r.ID.String(),
			UserID:     r.UserID.String(),
			Platform:   r.Platform,
			Code:       r.Code,
			MachineIDs: mids,
			Payload:    r.Payload,
			Status:     r.Status,
			Error:      r.Error,
			CreatedAt:  r.CreatedAt,
		})
	}
	return out, nil
}

func toAlertRule(r db.AlertRule) AlertRule {
	return AlertRule{
		ID:                  r.ID.String(),
		UserID:              r.UserID.String(),
		MachineOfflineSec:   int(r.MachineOfflineSec),
		NotifyOnlineRecover: r.NotifyOnlineRecover,
		GPUTempLimitC:       int(r.GpuTempLimitC),
		MinerFaultEnabled:   r.MinerFaultEnabled,
		CooldownSec:         int(r.CooldownSec),
		QuietHoursStart:     r.QuietHoursStart,
		QuietHoursEnd:       r.QuietHoursEnd,
		Timezone:            r.Timezone,
		Enabled:             r.Enabled,
	}
}
