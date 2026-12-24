package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/bmc"
	"github.com/oasis-ops/oasis/internal/store/db"
)

// pgDeployRecorder adapts sqlc db.Querier to jobs.DeploymentRecorder.
type pgDeployRecorder struct {
	q db.Querier
}

func (r pgDeployRecorder) RecordDeployment(ctx context.Context, jobID, machineID uuid.UUID, sheetID *uuid.UUID, snapshot json.RawMessage) error {
	return r.q.InsertDeploymentVersion(ctx, db.InsertDeploymentVersionParams{
		ID:        uuid.New(),
		JobID:     jobID,
		MachineID: machineID,
		SheetID:   sheetID,
		Snapshot:  snapshot,
	})
}

// pgBIOSStore adapts sqlc db.Querier to jobs.BIOSSnapshotStore.
type pgBIOSStore struct {
	q db.Querier
}

func (s pgBIOSStore) GetBIOSSettings(ctx context.Context, machineID uuid.UUID) ([]bmc.BIOSSetting, error) {
	row, err := s.q.GetBIOSSnapshot(ctx, machineID)
	if err != nil {
		return []bmc.BIOSSetting{}, nil
	}
	var settings []bmc.BIOSSetting
	_ = json.Unmarshal(row.Settings, &settings)
	return settings, nil
}

func (s pgBIOSStore) GetBIOSRevision(ctx context.Context, machineID uuid.UUID) (string, error) {
	row, err := s.q.GetBIOSSnapshot(ctx, machineID)
	if err != nil || row.Revision == nil {
		return "", nil
	}
	return *row.Revision, nil
}

func (s pgBIOSStore) GetBIOSPending(ctx context.Context, machineID uuid.UUID) (map[string]string, error) {
	row, err := s.q.GetBIOSSnapshot(ctx, machineID)
	if err != nil || len(row.Pending) == 0 {
		return map[string]string{}, nil
	}
	out := make(map[string]string)
	_ = json.Unmarshal(row.Pending, &out)
	return out, nil
}

func (s pgBIOSStore) SaveBIOSSnapshot(ctx context.Context, machineID uuid.UUID, revision *string, licenses []string, settings []bmc.BIOSSetting, pending map[string]string, opID *uuid.UUID, at time.Time) error {
	settingsRaw, _ := json.Marshal(settings)
	pendingRaw, _ := json.Marshal(pending)
	if licenses == nil {
		licenses = []string{}
	}
	return s.q.UpsertBIOSSnapshot(ctx, db.UpsertBIOSSnapshotParams{
		MachineID:       machineID,
		Revision:        revision,
		Licenses:        licenses,
		Settings:        settingsRaw,
		Pending:         pendingRaw,
		ObservedAt:      &at,
		LastOperationID: opID,
	})
}
