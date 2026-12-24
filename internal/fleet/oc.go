package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/store/db"
	"github.com/oasis-ops/oasis/internal/vault"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

// OCTemplateView represents a reusable farm-scoped GPU/CPU overclocking template.
type OCTemplateView struct {
	ID          string          `json:"id"`
	FarmID      string          `json:"farm_id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Config      json.RawMessage `json:"config"`
	Version     int             `json:"version"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// CreateOCTemplateInput defines parameters for creating an OC template.
type CreateOCTemplateInput struct {
	FarmID      string             `json:"farm_id,omitempty"`
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Config      protocol.OCProfile `json:"config"`
}

// UpdateOCTemplateInput defines optimistic-locked updates for an OC template.
type UpdateOCTemplateInput struct {
	Version     int                `json:"version"`
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Config      protocol.OCProfile `json:"config"`
}

func (s *PGStore) ListOCTemplates(ctx context.Context, farmID *uuid.UUID) ([]db.OcTemplate, error) {
	return s.q.ListOCTemplates(ctx, farmID)
}

func (s *PGStore) GetOCTemplateByID(ctx context.Context, id uuid.UUID) (db.OcTemplate, error) {
	row, err := s.q.GetOCTemplateByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.OcTemplate{}, ErrNotFound
	}
	return row, err
}

func (s *PGStore) CreateOCTemplate(ctx context.Context, id, farmID uuid.UUID, name, desc string, cfg json.RawMessage, now time.Time) (db.OcTemplate, error) {
	return s.q.CreateOCTemplate(ctx, db.CreateOCTemplateParams{
		ID:          id,
		FarmID:      farmID,
		Name:        name,
		Description: desc,
		Config:      cfg,
		CreatedAt:   now,
	})
}

func (s *PGStore) UpdateOCTemplate(ctx context.Context, id uuid.UUID, version int, name, desc string, cfg json.RawMessage, now time.Time) (db.OcTemplate, error) {
	row, err := s.q.UpdateOCTemplate(ctx, db.UpdateOCTemplateParams{
		ID:          id,
		Version:     int32(version),
		Name:        name,
		Description: desc,
		Config:      cfg,
		UpdatedAt:   now,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.OcTemplate{}, ErrNotFound
	}
	return row, err
}

func (s *PGStore) DeleteOCTemplate(ctx context.Context, id uuid.UUID) (int64, error) {
	return s.q.DeleteOCTemplate(ctx, id)
}

func toOCTemplateView(t db.OcTemplate) OCTemplateView {
	cfg := t.Config
	if len(cfg) == 0 {
		cfg = json.RawMessage(`{}`)
	}
	return OCTemplateView{
		ID:          t.ID.String(),
		FarmID:      t.FarmID.String(),
		Name:        t.Name,
		Description: t.Description,
		Config:      cfg,
		Version:     int(t.Version),
		CreatedAt:   t.CreatedAt,
		UpdatedAt:   t.UpdatedAt,
	}
}

// ListOCTemplates lists OC templates, optionally filtered by farm_id.
func (s *Service) ListOCTemplates(ctx context.Context, farmIDStr string) ([]OCTemplateView, error) {
	hr, err := s.hiveRepo()
	if err != nil {
		return nil, err
	}
	var farmID *uuid.UUID
	if strings.TrimSpace(farmIDStr) != "" {
		id, err := uuid.Parse(strings.TrimSpace(farmIDStr))
		if err != nil {
			return nil, domain.NewError(domain.ErrValidation, "invalid farm_id")
		}
		farmID = &id
	}
	rows, err := hr.ListOCTemplates(ctx, farmID)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "list oc templates", err)
	}
	out := make([]OCTemplateView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toOCTemplateView(r))
	}
	return out, nil
}

// CreateOCTemplate creates a reusable OC template.
func (s *Service) CreateOCTemplate(ctx context.Context, actor string, in CreateOCTemplateInput) (OCTemplateView, error) {
	hr, err := s.hiveRepo()
	if err != nil {
		return OCTemplateView{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return OCTemplateView{}, domain.NewError(domain.ErrValidation, "template name is required")
	}
	farmID := DefaultFarmID
	if strings.TrimSpace(in.FarmID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(in.FarmID))
		if err != nil {
			return OCTemplateView{}, domain.NewError(domain.ErrValidation, "invalid farm_id")
		}
		farmID = parsed
	}
	cfgJSON, err := json.Marshal(in.Config)
	if err != nil {
		return OCTemplateView{}, domain.WrapError(domain.ErrValidation, "marshal oc config", err)
	}
	id := uuid.New()
	row, err := hr.CreateOCTemplate(ctx, id, farmID, name, strings.TrimSpace(in.Description), cfgJSON, s.now())
	if err != nil {
		return OCTemplateView{}, mapDBError(err, "oc template name already exists in this farm")
	}
	_ = s.repo.InsertAuditEvent(ctx, actor, "oc_template.create", id.String(), map[string]any{"name": name})
	return toOCTemplateView(row), nil
}

// UpdateOCTemplate updates an existing OC template with optimistic locking.
func (s *Service) UpdateOCTemplate(ctx context.Context, actor, tplID string, in UpdateOCTemplateInput) (OCTemplateView, error) {
	hr, err := s.hiveRepo()
	if err != nil {
		return OCTemplateView{}, err
	}
	id, err := uuid.Parse(tplID)
	if err != nil {
		return OCTemplateView{}, domain.NewError(domain.ErrNotFound, "oc template not found")
	}
	if in.Version < 1 {
		return OCTemplateView{}, domain.NewError(domain.ErrValidation, "version must be >= 1")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return OCTemplateView{}, domain.NewError(domain.ErrValidation, "template name is required")
	}
	cfgJSON, err := json.Marshal(in.Config)
	if err != nil {
		return OCTemplateView{}, domain.WrapError(domain.ErrValidation, "marshal oc config", err)
	}
	row, err := hr.UpdateOCTemplate(ctx, id, in.Version, name, strings.TrimSpace(in.Description), cfgJSON, s.now())
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return OCTemplateView{}, domain.NewError(domain.ErrConflict, "oc template version conflict or not found")
		}
		return OCTemplateView{}, mapDBError(err, "oc template name already exists in this farm")
	}
	_ = s.repo.InsertAuditEvent(ctx, actor, "oc_template.update", id.String(), map[string]any{"name": name, "version": row.Version})
	return toOCTemplateView(row), nil
}

// DeleteOCTemplate deletes an OC template.
func (s *Service) DeleteOCTemplate(ctx context.Context, actor, tplID string) error {
	hr, err := s.hiveRepo()
	if err != nil {
		return err
	}
	id, err := uuid.Parse(tplID)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "oc template not found")
	}
	rows, err := hr.DeleteOCTemplate(ctx, id)
	if err != nil {
		return domain.WrapError(domain.ErrInternal, "delete oc template", err)
	}
	if rows == 0 {
		return domain.NewError(domain.ErrNotFound, "oc template not found")
	}
	_ = s.repo.InsertAuditEvent(ctx, actor, "oc_template.delete", id.String(), nil)
	return nil
}

// UpdateMachineOC persists a machine's OC template reference and inline profile.
func (s *Service) UpdateMachineOC(ctx context.Context, actor, machineID string, templateID *string, profile protocol.OCProfile) (MachineView, error) {
	hr, err := s.hiveRepo()
	if err != nil {
		return MachineView{}, err
	}
	id, err := uuid.Parse(machineID)
	if err != nil {
		return MachineView{}, domain.NewError(domain.ErrNotFound, "machine not found")
	}
	var tplUUID *uuid.UUID
	if templateID != nil && strings.TrimSpace(*templateID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*templateID))
		if err != nil {
			return MachineView{}, domain.NewError(domain.ErrValidation, "invalid oc_template_id")
		}
		tplUUID = &parsed
	}
	raw, err := json.Marshal(profile)
	if err != nil {
		return MachineView{}, domain.WrapError(domain.ErrValidation, "marshal oc_profile", err)
	}
	if _, err := hr.UpdateMachineOC(ctx, id, tplUUID, raw); err != nil {
		if errors.Is(err, ErrNotFound) {
			return MachineView{}, domain.NewError(domain.ErrNotFound, "machine not found")
		}
		return MachineView{}, domain.WrapError(domain.ErrInternal, "update machine oc", err)
	}
	_ = s.repo.InsertAuditEvent(ctx, actor, "machine.oc_update", id.String(), map[string]any{"enabled": profile.Enabled})
	return s.GetMachine(ctx, id.String())
}

// UpdateMachineAutofan persists autofan configuration and immediately pushes PolicySync when online.
func (s *Service) UpdateMachineAutofan(ctx context.Context, actor, machineID string, af protocol.AutofanPolicy) (MachineView, error) {
	hr, err := s.hiveRepo()
	if err != nil {
		return MachineView{}, err
	}
	id, err := uuid.Parse(machineID)
	if err != nil {
		return MachineView{}, domain.NewError(domain.ErrNotFound, "machine not found")
	}
	raw, err := json.Marshal(af)
	if err != nil {
		return MachineView{}, domain.WrapError(domain.ErrValidation, "marshal autofan", err)
	}
	rec, err := hr.UpdateMachineAutofan(ctx, id, raw)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return MachineView{}, domain.NewError(domain.ErrNotFound, "machine not found")
		}
		return MachineView{}, domain.WrapError(domain.ErrInternal, "update machine autofan", err)
	}
	s.pushPolicySync(ctx, id, rec.Policy, raw)
	_ = s.repo.InsertAuditEvent(ctx, actor, "machine.autofan_update", id.String(), map[string]any{
		"enabled": af.Enabled, "target_core_temp_c": af.TargetCoreTempC,
	})
	return s.GetMachine(ctx, id.String())
}

func (s *Service) pushPolicySync(ctx context.Context, machineID uuid.UUID, policyJSON, autofanJSON json.RawMessage) {
	sender, ok := s.hub.(policySyncSender)
	if !ok || s.hub == nil || !s.hub.IsConnected(machineID) {
		return
	}
	var pol protocol.WatchdogPolicy
	if len(policyJSON) > 0 && string(policyJSON) != "null" {
		_ = json.Unmarshal(policyJSON, &pol)
	}
	var af *protocol.AutofanPolicy
	if len(autofanJSON) > 0 && string(autofanJSON) != "{}" && string(autofanJSON) != "null" {
		var parsed protocol.AutofanPolicy
		if err := json.Unmarshal(autofanJSON, &parsed); err == nil {
			af = &parsed
		}
	}
	_ = sender.SendPolicySync(ctx, machineID, protocol.PolicySyncPayload{
		Digest:  vault.HashToken(string(policyJSON) + "|" + string(autofanJSON)),
		Policy:  pol,
		Autofan: af,
	})
}
