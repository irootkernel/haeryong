package storagetest

import (
	"encoding/json"
	"maps"
	"strconv"
	"time"

	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// ConfigMemory holds versioned configuration, configuration plans, recovery holds,
// backup/scheduler status, and retention confirmation state.
type ConfigMemory struct {
	Current          domain.Configuration
	Plans            map[string]domain.ConfigurationPlan
	RecoveryHold     *domain.RecoveryHold
	BackupStatus     domain.BackupStatus
	SchedulerStatus  domain.SchedulerStatus
	RetentionConfirm map[string]domain.RetentionConfirmation
	RetentionState   domain.RetentionState
}

func newConfigMemory() ConfigMemory {
	return ConfigMemory{
		Current: domain.Configuration{
			Revision: 1,
			Value:    storage.DefaultConfiguration(),
			Actor:    "bootstrap",
		},
		Plans: map[string]domain.ConfigurationPlan{},
		BackupStatus: domain.BackupStatus{
			Available: false,
		},
		SchedulerStatus: domain.SchedulerStatus{
			Available:        true,
			Schedules:        []domain.MaintenanceScheduleState{},
			RecentCoalesced:  []domain.ScheduleTriggerReport{},
			UncheckedWindows: []domain.ScheduleUncheckedWindow{},
		},
		RetentionConfirm: map[string]domain.RetentionConfirmation{},
	}
}

func (c *ConfigMemory) clone() ConfigMemory {
	out := *c
	out.Current.Value = append([]byte(nil), c.Current.Value...)
	out.Plans = maps.Clone(c.Plans)
	if c.RecoveryHold != nil {
		cp := *c.RecoveryHold
		out.RecoveryHold = &cp
	}
	out.RetentionConfirm = maps.Clone(c.RetentionConfirm)
	return out
}

func (t *memoryTx) Configuration() (domain.Configuration, error) {
	c := t.s.Config.Current
	c.Value = append([]byte(nil), c.Value...)
	return c, nil
}

func (t *memoryTx) SetConfiguration(c domain.Configuration, expected int64) error {
	if t.s.Config.Current.Revision != expected {
		return domain.ErrPrecondition
	}
	var settings struct {
		Security domain.AuthSettings `json:"security"`
	}
	if err := json.Unmarshal(c.Value, &settings); err != nil {
		return err
	}
	nextRev := expected + 1
	t.s.Config.Current = domain.Configuration{
		Revision: nextRev,
		Value:    append([]byte(nil), c.Value...),
		Actor:    c.Actor,
	}
	if settings.Security.PairingExpirySeconds > 0 {
		limit := time.Duration(settings.Security.PairingExpirySeconds) * time.Second
		for id, p := range t.s.Auth.Pairings {
			if !p.Consumed && (p.State == "pending" || p.State == "approved") {
				maxExp := p.CreatedAt.Add(limit)
				if p.ExpiresAt.After(maxExp) {
					p.ExpiresAt = maxExp
					p.Revision++
					t.s.Auth.Pairings[id] = pairingWithETag(p)
				}
			}
		}
	}
	return t.AppendEvent("configuration", "library", "configuration.changed", nextRev, nil)
}

func (t *memoryTx) ConfigurationPlan(id string) (domain.ConfigurationPlan, error) {
	p, ok := t.s.Config.Plans[id]
	if !ok {
		return domain.ConfigurationPlan{}, domain.ErrNotFound
	}
	return p, nil
}

func (t *memoryTx) PutConfigurationPlan(p domain.ConfigurationPlan) error {
	t.s.Config.Plans[p.ID] = p
	return nil
}

func (t *memoryTx) ApplyProjectConfiguration(id, name, lifecycle string, permissions bool, expected int64) error {
	scope, err := t.Scope(id)
	if err != nil {
		return err
	}
	if scope.Project.PermissionsRevision != expected {
		return domain.ErrPrecondition
	}
	p := scope.Project
	if name == "" {
		name = p.Name
	}
	if lifecycle == "" {
		lifecycle = p.Lifecycle
	}
	if name == p.Name && lifecycle == p.Lifecycle && !permissions {
		return nil
	}
	p.Name = name
	p.Lifecycle = lifecycle
	p.Revision++
	if permissions {
		p.PermissionsRevision++
	}
	t.s.Query.Projects[id] = p
	if permissions {
		if err := t.AppendEvent("source", id, "source.scope_changed", p.PermissionsRevision, nil); err != nil {
			return err
		}
	}
	return t.AppendEvent("project", id, "project.updated", p.Revision, nil)
}

func (t *memoryTx) StagingSummary() (domain.StagingSummary, error) {
	pending := 0
	activeUploads := map[string]bool{}
	for id, u := range t.s.Imports.Uploads {
		if u.State == "open" || u.State == "sealing" || u.State == "sealed" {
			pending++
			activeUploads[id] = true
		}
	}
	seenHashes := map[string]bool{}
	var total int64
	for _, pin := range t.s.Ops.Pins {
		if pin.Kind == "upload" && activeUploads[pin.OwnerID] && !seenHashes[pin.Hash] {
			seenHashes[pin.Hash] = true
			if obj, ok := t.s.Ops.Objects[pin.Hash]; ok {
				total += obj.Size
			}
		}
	}
	return domain.StagingSummary{
		PendingUploads:    int64(pending),
		Bytes:             strconv.FormatInt(total, 10),
		PendingUploadsURL: "/api/v1/uploads",
	}, nil
}

func (t *memoryTx) RecoveryHold() (*domain.RecoveryHold, error) {
	if t.s.Config.RecoveryHold == nil {
		return nil, nil
	}
	cp := *t.s.Config.RecoveryHold
	return &cp, nil
}

func (t *memoryTx) CopyBackupStatus() (domain.BackupStatus, error) {
	return t.s.Config.BackupStatus, nil
}

func (t *memoryTx) SchedulerStatus() (domain.SchedulerStatus, error) {
	return t.s.Config.SchedulerStatus, nil
}

func (t *memoryTx) WallNow() time.Time {
	return time.Now().UTC()
}

func (t *memoryTx) RecordRetentionConfirmation(c domain.RetentionConfirmation) error {
	t.s.Config.RetentionConfirm[strconv.FormatInt(c.ConfigRevision, 10)+"\x00"+c.OwnerPrincipalID] = c
	return nil
}

func (t *memoryTx) RetentionConfirmation(configRevision int64, ownerID string) (domain.RetentionConfirmation, bool, error) {
	c, ok := t.s.Config.RetentionConfirm[strconv.FormatInt(configRevision, 10)+"\x00"+ownerID]
	return c, ok, nil
}

func (t *memoryTx) ConfirmedRetentionPolicy() (domain.ConfirmedRetentionEvaluation, error) {
	return domain.ConfirmedRetentionEvaluation{}, nil
}

func (t *memoryTx) RetentionState() (domain.RetentionState, error) {
	return t.s.Config.RetentionState, nil
}
