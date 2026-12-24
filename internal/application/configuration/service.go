package configuration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	auth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"time"
)

var ErrStalePlan = errors.New("STALE_PLAN")

type Paths interface {
	Canonical(string, bool) (string, error)
}
type Service struct {
	AIEnabled                  bool
	ProviderTransportAvailable bool
	GenerationAvailable        bool
	QuestionsAvailable         bool
	ScansAvailable             bool
	SchedulerAvailable         bool
	Store                      app.Store
	Auth                       *auth.Service
	Paths                      Paths
	Now                        func() time.Time
	Restart                    func()
	RuntimeEndpoint            string
	OriginRecords              func() ([]origins.Record, error)
	OriginBindingMatch         func([]byte) error
	Cockpit                    func() domain.CockpitStatus
	ListenerOverride           bool
	RestoreReviewID            string
	RestoreCleanupJobs         []string
	Backup                     func(context.Context) (domain.BackupStatus, error)
	SyncSchedules              func(context.Context) error
	RetentionStatus            func(context.Context) (domain.RetentionStatusSummary, error)
	RetentionEligibility       func(context.Context) (domain.RetentionEligibilityReport, error)
	RetentionAudit             func(context.Context, string, string, string, int) (domain.RetentionAuditPage, error)
	RetentionReconcileClock    func(context.Context, string, string, int64, bool) (domain.Response, error)
}

func New(store app.Store, a *auth.Service, paths Paths) *Service {
	return &Service{Store: store, Auth: a, Paths: paths, Now: time.Now}
}

type Scope struct {
	Kind      string `json:"kind"`
	ProjectID string `json:"project_id,omitempty"`
}
type PlanRequest struct {
	Scope            Scope          `json:"scope"`
	ExpectedRevision int64          `json:"expected_config_revision"`
	Changes          map[string]any `json:"changes"`
}
type CommitRequest struct {
	ExpectedRevision int64 `json:"expected_config_revision"`
	Confirmed        bool  `json:"confirmed"`
}
type View struct {
	ConfigRevision int64           `json:"config_revision"`
	ETag           string          `json:"etag"`
	Value          json.RawMessage `json:"configuration"`
}

func tag(b []byte) string {
	h := sha256.Sum256(b)
	return `"configuration-` + hex.EncodeToString(h[:]) + `"`
}

// validateEffectiveEndpoint rejects external or renderer endpoints whose Host
// collides with the effective local management Host. The candidate's own listener
// and external fields are compared within the same value, never a mixed
// state. Without a CLI listener override the candidate configuration's
// listener port names its normal restart destination; with ListenerOverride
// the trusted RuntimeEndpoint (the actual Product(origin) endpoint,
// reflecting the actual --port) applies instead, so an older persisted plan
// that collides only under today's override fails commit with no revision,
// effects or restart. Host equality is rejected regardless of http/https
// scheme because the request Host header carries no scheme.
func (s *Service) validateEffectiveEndpoint(candidate map[string]any) error {
	network, ok := candidate["network"].(map[string]any)
	if !ok {
		return nil
	}
	localEndpoint := ""
	if s.ListenerOverride && s.RuntimeEndpoint != "" {
		localEndpoint = s.RuntimeEndpoint
	} else if listener, ok := network["listener"].(map[string]any); ok {
		localEndpoint = "http://127.0.0.1:" + fmt.Sprint(listener["port"])
	}
	local, err := url.Parse(localEndpoint)
	if err != nil || local.Host == "" {
		return nil
	}
	localHost := originAuthority(local)
	if network["remote_enabled"] == true {
		external, _ := network["external_base_url"].(string)
		remote, err := url.Parse(external)
		if err == nil && remote.Host != "" && originAuthority(remote) == localHost {
			return invalid("/network/external_base_url", "external host must differ from the effective local management host")
		}
	}
	for _, mapping := range RendererMappings(candidate) {
		for _, endpoint := range []string{mapping.Origin, mapping.Upstream} {
			parsed, err := url.Parse(endpoint)
			if err == nil && parsed.Host != "" && originAuthority(parsed) == localHost {
				return invalid("/network/renderer_mappings", "renderer origin and upstream must differ from the effective local management host")
			}
		}
	}
	return nil
}
func encoded(v any) []byte { b, _ := json.Marshal(v); return b }
func (s *Service) owner(ctx context.Context, tx app.WriteTx, token string) (domain.Session, error) {
	r, e := s.Auth.AuthenticateWrite(ctx, tx, token)
	if e != nil {
		return r, e
	}
	if r.Scope.Kind != "owner" {
		return r, domain.ErrDenied
	}
	return r, nil
}
func (s *Service) Read(ctx context.Context, token string) (View, error) {
	if auth.IsPassiveRead(ctx) {
		actor, e := s.Auth.AuthenticatePassive(ctx, token)
		if e != nil {
			return View{}, e
		}
		if actor.Scope.Kind != "owner" {
			return View{}, domain.ErrDenied
		}
		c, e := s.Store.Configuration(ctx)
		if e != nil {
			return View{}, e
		}
		out := View{ConfigRevision: c.Revision, Value: c.Value}
		out.ETag = tag(encoded(out))
		return out, nil
	}
	var out View
	e := s.Store.Write(ctx, func(tx app.WriteTx) error {
		if _, e := s.owner(ctx, tx, token); e != nil {
			return e
		}
		c, e := tx.Configuration()
		if e != nil {
			return e
		}
		out = View{ConfigRevision: c.Revision, Value: c.Value}
		out.ETag = tag(encoded(out))
		return nil
	})
	return out, e
}

// SourceSummary composes the /status source section from configuration plus
// recorded observations only (plan §3, M3 binding note 2): per configured
// (project_id, source_id) the latest per-source observation row of
// observation runs decides — no filesystem probe, no branch resolution; a
// configured source never observed (or none configured) is honest
// unavailability, not a healthy claim.
func (s *Service) SourceSummary(ctx context.Context) (map[string]any, error) {
	configuration, err := s.Store.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	var value struct {
		Projects map[string]struct {
			Sources []json.RawMessage `json:"sources"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(configuration.Value, &value); err != nil {
		return nil, err
	}
	type configuredKey struct{ project, source string }
	keys := []configuredKey{}
	for project, entry := range value.Projects {
		for _, raw := range entry.Sources {
			var source struct {
				SourceID string `json:"source_id"`
			}
			if json.Unmarshal(raw, &source) != nil || source.SourceID == "" {
				continue
			}
			keys = append(keys, configuredKey{project: project, source: source.SourceID})
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].project != keys[j].project {
			return keys[i].project < keys[j].project
		}
		return keys[i].source < keys[j].source
	})
	latest := map[configuredKey]domain.SourceStatus{}
	if reader, ok := s.Store.(app.SourceReadStore); ok {
		statuses, err := reader.SourceObservationSummaries(ctx)
		if err != nil {
			return nil, err
		}
		for _, status := range statuses {
			latest[configuredKey{project: status.ProjectID, source: status.SourceID}] = status
		}
	}
	// Reason precedence, strongest first (M3 binding note 2); not_observed
	// is the floor: a configured source never observed, or none configured.
	rank := map[string]int{"source_not_registered": 6, "missing_source": 5, "missing_retained_bytes": 4, "retained_bytes_corrupt": 3, "source_denied": 2, "not_observed": 1}
	reason := "not_observed"
	strongest := func(next string) {
		if reason == "" || rank[next] > rank[reason] {
			reason = next
		}
	}
	lastObserved := ""
	available := len(keys) > 0
	for _, key := range keys {
		status, ok := latest[key]
		if !ok {
			available = false
			strongest("not_observed")
			continue
		}
		if status.LastObservedAt > lastObserved {
			lastObserved = status.LastObservedAt
		}
		if status.LastAvailability != "available" {
			available = false
			next := status.LastReason
			if next == "" {
				next = "not_observed"
			}
			strongest(next)
		}
	}
	summary := map[string]any{"available": available, "reason": nil, "configured_source_count": len(keys), "last_observed_at": nil}
	if !available {
		summary["reason"] = reason
	}
	if lastObserved != "" {
		summary["last_observed_at"] = lastObserved
	}
	return summary, nil
}

func (s *Service) Staging(ctx context.Context, token string) (domain.StagingSummary, error) {
	var out domain.StagingSummary
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		if _, e := s.owner(ctx, tx, token); e != nil {
			return e
		}
		var e error
		out, e = tx.StagingSummary()
		return e
	})
	return out, err
}
func retentionDurationSeconds(raw string) (int64, bool) {
	if raw == "indefinite" {
		return 0, true
	}
	if len(raw) < 2 {
		return 0, false
	}
	n, err := strconv.ParseInt(raw[:len(raw)-1], 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	unit := map[byte]int64{'s': 1, 'm': 60, 'h': 3600, 'd': 86400, 'w': 604800}[raw[len(raw)-1]]
	if unit == 0 || n > (1<<63-1)/unit {
		return 0, false
	}
	return n * unit, false
}

func retentionImpact(old, next map[string]any, lastVerifiedBackupAt any) (map[string]any, bool) {
	oldRet, _ := old["retention"].(map[string]any)
	nextRet, _ := next["retention"].(map[string]any)
	oldPurge := oldRet["auto_purge_enabled"] == true
	nextPurge := nextRet["auto_purge_enabled"] == true
	purgeEnablementChanged := oldPurge != nextPurge
	durationReduced := false
	for _, key := range []string{"trash", "backups", "completed_job_detail", "diagnostic_data"} {
		oldStr, _ := oldRet[key].(string)
		nextStr, _ := nextRet[key].(string)
		if oldStr == "" || nextStr == "" || oldStr == nextStr {
			continue
		}
		oldSec, oldIndef := retentionDurationSeconds(oldStr)
		nextSec, nextIndef := retentionDurationSeconds(nextStr)
		if (oldIndef && !nextIndef) || (!oldIndef && !nextIndef && nextSec < oldSec) {
			durationReduced = true
		}
	}
	confirm := (nextPurge && !oldPurge) || durationReduced
	return map[string]any{
		"effective_timing":         "next_eligible_lifecycle_check",
		"auto_purge_enabled":       nextPurge,
		"duration_reduced":         durationReduced,
		"purge_enablement_changed": purgeEnablementChanged,
		"last_verified_backup_at":  lastVerifiedBackupAt,
	}, confirm
}

func validateRegisteredProjects(next, changes map[string]any, known map[string]bool) error {
	if changes != nil {
		if chProjects, ok := changes["projects"].(map[string]any); ok {
			for id := range chProjects {
				path := "/projects/" + pointer(id)
				if e := shape(definitions["id"].(map[string]any), id, path); e != nil {
					return e
				}
				if !known[id] {
					return invalid("/projects/"+id, "existing project required")
				}
			}
		}
	}
	projectsMap, _ := next["projects"].(map[string]any)
	for id := range projectsMap {
		if !known[id] {
			return invalid("/projects/"+id, "existing project required")
		}
	}
	if maint, ok := next["maintenance"].(map[string]any); ok {
		if list, ok := maint["project_ids"].([]any); ok {
			for i, rawID := range list {
				id, _ := rawID.(string)
				if !known[id] {
					return invalid("/maintenance/project_ids/"+strconv.Itoa(i), "existing project required")
				}
			}
		}
	}
	for pid, item := range projectsMap {
		settings, _ := item.(map[string]any)
		if override, ok := settings["maintenance"].(map[string]any); ok {
			if list, ok := override["project_ids"].([]any); ok {
				for i, rawID := range list {
					id, _ := rawID.(string)
					if !known[id] {
						return invalid("/projects/"+pointer(pid)+"/maintenance/project_ids/"+strconv.Itoa(i), "existing project required")
					}
				}
			}
		}
	}
	return nil
}

func (s *Service) normalizePaths(current, value map[string]any) error {
	oldProjects := current["projects"].(map[string]any)
	for id, v := range value["projects"].(map[string]any) {
		settings := v.(map[string]any)
		old, _ := oldProjects[id].(map[string]any)
		if path, ok := settings["output_destination"].(string); ok && !reflect.DeepEqual(settings["output_destination"], old["output_destination"]) {
			if s.Paths == nil {
				return invalid("/projects/"+id+"/output_destination", "host path validation unavailable")
			}
			canonical, e := s.Paths.Canonical(path, true)
			if e != nil {
				return e
			}
			settings["output_destination"] = canonical
		}
		if sources, ok := settings["sources"].([]any); ok {
			oldSources, _ := old["sources"].([]any)
			for _, v := range sources {
				source := v.(map[string]any)
				unchanged := false
				for _, o := range oldSources {
					item := o.(map[string]any)
					if item["source_id"] == source["source_id"] && item["root_path"] == source["root_path"] {
						unchanged = true
						break
					}
				}
				if !unchanged {
					if s.Paths == nil {
						return invalid("/projects/"+id+"/sources", "host path validation unavailable")
					}
					path, e := s.Paths.Canonical(source["root_path"].(string), false)
					if e != nil {
						return e
					}
					source["root_path"] = path
				}
			}
		}
	}
	return nil
}
func access(v map[string]any, id string) any {
	p, _ := v["projects"].(map[string]any)[id].(map[string]any)
	return []any{v["source"], p["sources"], p["output_destination"]}
}
func networkEndpointChanged(old, next map[string]any) bool {
	oldNet, ok1 := old["network"].(map[string]any)
	nextNet, ok2 := next["network"].(map[string]any)
	if !ok1 || !ok2 {
		return true
	}
	oldListener, _ := oldNet["listener"].(map[string]any)
	nextListener, _ := nextNet["listener"].(map[string]any)
	oldPort, _ := integerValue(oldListener["port"], "")
	nextPort, _ := integerValue(nextListener["port"], "")
	if oldPort != nextPort {
		return true
	}
	if (oldNet["remote_enabled"] == true) != (nextNet["remote_enabled"] == true) {
		return true
	}
	normExt := func(raw any) string {
		s, ok := raw.(string)
		if !ok || s == "" {
			return ""
		}
		if norm, _, _, ok := CanonicalOrigin(s); ok {
			return norm
		}
		return s
	}
	return normExt(oldNet["external_base_url"]) != normExt(nextNet["external_base_url"])
}

func (s *Service) Plan(ctx context.Context, token, key string, input PlanRequest) (domain.Response, error) {
	if key != "" && !uuid.MatchString(key) {
		return domain.Response{}, invalid("/Idempotency-Key", "one canonical lowercase UUID required")
	}

	original := encoded(input)
	record, e := s.Auth.Authenticate(ctx, token)
	if e != nil {
		return domain.Response{}, e
	}
	if record.Scope.Kind != "owner" {
		return domain.Response{}, domain.ErrDenied
	}
	request := domain.Request{Key: domain.OperationKey{PrincipalID: record.PrincipalID, OperationID: key}, Method: "POST", Target: "/api/v1/configuration/plans", Body: original}
	authority := registryPlanAuthority{s.Auth.Authority(token)}
	if key != "" {
		response, found, e := app.Replay(ctx, s.Store, authority, request)
		if e != nil || found {
			return response, e
		}
	}
	var actor domain.Session
	var current domain.Configuration
	var projects []domain.QueryProject
	e = s.Store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		actor, e = s.owner(ctx, tx, token)
		if e != nil {
			return e
		}
		current, e = tx.Configuration()
		if e != nil {
			return e
		}
		after, id := "", ""
		for {
			rows, e := tx.QueryProjects(domain.CredentialScope{Kind: "owner"}, after, id, 64)
			if e != nil {
				return e
			}
			projects = append(projects, rows...)
			if len(rows) < 64 {
				break
			}
			last := rows[len(rows)-1]
			after, id = last.UpdatedAt, last.ID
		}
		return nil
	})
	if e != nil {
		return domain.Response{}, e
	}
	if input.ExpectedRevision < 1 {
		return domain.Response{}, invalid("/expected_config_revision", "positive expected_config_revision required")
	}
	if input.Changes == nil {
		return domain.Response{}, invalid("/changes", "changes object required")
	}
	if input.Scope.Kind != "library" && input.Scope.Kind != "project" {
		return domain.Response{}, invalid("/scope/kind", "scope.kind must be library or project")
	}
	if input.Scope.Kind == "library" && input.Scope.ProjectID != "" {
		return domain.Response{}, invalid("/scope/project_id", "project_id is forbidden for library scope")
	}
	if input.Scope.Kind == "project" && !uuid.MatchString(input.Scope.ProjectID) {
		return domain.Response{}, invalid("/scope/project_id", "canonical project_id UUID required for project scope")
	}
	if current.Revision != input.ExpectedRevision {
		return domain.Response{}, domain.ErrPrecondition
	}
	old, e := Decode(bytes.NewReader(current.Value), "json")
	if e != nil {
		return domain.Response{}, e
	}
	changes := input.Changes
	if input.Scope.Kind == "project" {
		found := false
		for _, p := range projects {
			if p.ID == input.Scope.ProjectID {
				found = true
			}
		}
		if !found {
			return domain.Response{}, domain.ErrNotFound
		}
		changes = map[string]any{"projects": map[string]any{input.Scope.ProjectID: changes}}
	}
	next := Merge(old, changes)
	if e = Validate(next); e != nil {
		return domain.Response{}, e
	}
	if e = ValidateSinglePortAlignment(next, !networkEndpointChanged(old, next)); e != nil {
		return domain.Response{}, e
	}
	if e = s.validateRuntimeOriginChange(old, next); e != nil {
		return domain.Response{}, e
	}
	before, after := ShellOrigins(old), ShellOrigins(next)
	shellChanged := !slices.Equal(before, after)
	if shellChanged && auth.RestrictedConfigurationIngress(ctx) {
		return domain.Response{}, domain.ErrDenied
	}
	if e = normalizeShellOrigins(next); e != nil {
		return domain.Response{}, e
	}
	knownProjects := map[string]bool{}
	for _, p := range projects {
		knownProjects[p.ID] = true
	}
	if e = validateRegisteredProjects(next, changes, knownProjects); e != nil {
		return domain.Response{}, e
	}
	if e = s.normalizePaths(old, next); e != nil {
		return domain.Response{}, e
	}
	permissions := map[string]int64{}
	for _, p := range projects {
		if !reflect.DeepEqual(access(old, p.ID), access(next, p.ID)) {
			permissions[p.ID] = p.PermissionsRevision
		}
	}
	aiChanged := AIEnabled(old) != AIEnabled(next)
	dolgBinChanged := dolgoraeBinaryPathChanged(old, next)
	restart := !reflect.DeepEqual(old["network"], next["network"]) || aiChanged || dolgBinChanged
	impact := map[string]any{
		"controlled_restart_required": restart,
		"security":                    "immediate",
		"workflow_scope":              "new capture; current restrictions apply",
		"provider_execution":          "admission_not_ready",
		"ai": map[string]any{
			"enabled": AIEnabled(next),
			"changed": aiChanged,
		},
	}
	exposure := s.exposureImpact(old, next)
	if shellChanged {
		impact["shell_origins"] = map[string]any{"before": before, "after": after}
	}
	impact["exposure"] = exposure
	var lastVerifiedBackupAt any
	if s.Backup != nil {
		if status, err := s.Backup(ctx); err == nil && status.LastComplete != nil && status.LastComplete.CompletedAt != "" {
			lastVerifiedBackupAt = status.LastComplete.CompletedAt
		}
	}
	retImpact, retConfirm := retentionImpact(old, next, lastVerifiedBackupAt)
	dolgImpact, dolgConfirm := dolgoraeImpact(old, next)
	impact["maintenance_schedule"] = scheduleImpact(old, next, s.AIEnabled, s.SchedulerAvailable)
	impact["maintenance_policy"] = maintenancePolicyImpact(old, next)
	impact["retention"] = retImpact
	if dolgImpact != nil {
		impact["dolgorae"] = dolgImpact
	}
	impact["requires_confirmation"] = exposure.Changed || retConfirm || dolgConfirm || len(permissions) > 0 || aiChanged || shellChanged
	if old, next := networkPool(old), networkPool(next); old != next {
		// A pool fully inside 9000..9999 is preferred; any other valid
		// choice is accepted with an explicit preference note in the plan
		// impact.
		if next.base < 9000 || next.base+next.count-1 > 9999 {
			impact["renderer_pool"] = "valid; preferred range is 9000..9999"
		}
	}
	id, e := service.NewID()
	if e != nil {
		return domain.Response{}, e
	}
	plan := domain.ConfigurationPlan{ID: id, PrincipalID: actor.PrincipalID, BaseRevision: input.ExpectedRevision, ExpiresAt: s.Now().UTC().Add(15 * time.Minute).Format(time.RFC3339Nano), Scope: encoded(input.Scope), Changes: encoded(changes), Effective: Canonical(next), Permissions: permissions, Impact: encoded(impact)}

	apply := func(tx app.WriteTx, _ domain.Receipt) (domain.Response, error) {
		live, e := tx.Configuration()
		if e != nil {
			return domain.Response{}, e
		}
		if live.Revision != current.Revision || current.Revision != input.ExpectedRevision {
			return domain.Response{}, domain.ErrPrecondition
		}
		if e = s.validateRuntimeOriginChangeTx(tx, old, next); e != nil {
			return domain.Response{}, e
		}
		if e = tx.PutConfigurationPlan(plan); e != nil {
			return domain.Response{}, e
		}
		return domain.Response{Status: 200, Body: encoded(plan)}, nil
	}
	if key != "" {
		return app.Execute(ctx, s.Store, authority, request, nil, apply)
	}
	var response domain.Response
	e = s.Store.Write(ctx, func(tx app.WriteTx) error {
		if _, e := s.owner(ctx, tx, token); e != nil {
			return e
		}
		var e error
		response, e = apply(tx, domain.Receipt{})
		return e
	})
	return response, e
}
func (s *Service) Commit(ctx context.Context, token, id, alias string, input CommitRequest) (domain.Response, error) {
	if !uuid.MatchString(id) {
		return domain.Response{}, invalid("/plan_id", "canonical plan_id UUID required")
	}
	if alias != "" && !uuid.MatchString(alias) {
		return domain.Response{}, invalid("/Idempotency-Key", "one canonical lowercase UUID required")
	}
	if input.ExpectedRevision < 1 {
		return domain.Response{}, invalid("/expected_config_revision", "positive expected_config_revision required")
	}
	if !input.Confirmed {
		return domain.Response{}, invalid("/confirmed", "impact confirmation required")
	}
	var response domain.Response
	restart := false
	e := s.Store.Write(ctx, func(tx app.WriteTx) error {
		actor, e := s.owner(ctx, tx, token)
		if e != nil {
			return e
		}
		r := domain.Request{Key: domain.OperationKey{PrincipalID: actor.PrincipalID, OperationID: id}, Method: "POST", Target: "/api/v1/configuration/plans/" + id + "/commit", Body: encoded(input)}
		if auth.RestrictedConfigurationIngress(ctx) {
			plan, err := tx.ConfigurationPlan(id)
			if err != nil {
				return err
			}
			if plan.PrincipalID != actor.PrincipalID {
				return domain.ErrNotFound
			}
			if err := guardRegistryPlan(plan); err != nil {
				return err
			}
		}
		receipt, existing, e := tx.ReserveOperation(r, nil)
		if e != nil {
			return e
		}
		if existing {
			if receipt.State != "completed" && receipt.State != "failed" {
				return domain.ErrReconciliation
			}
			response = *receipt.Response
			app.NotifyReplayed(ctx, response)
		} else {
			plan, e := tx.ConfigurationPlan(id)
			if e != nil {
				return e
			}
			if plan.PrincipalID != actor.PrincipalID {
				return domain.ErrNotFound
			}
			expiry, e := time.Parse(time.RFC3339Nano, plan.ExpiresAt)
			if e != nil {
				return e
			}
			if !s.Now().Before(expiry) {
				return ErrStalePlan
			}
			current, e := tx.Configuration()
			if e != nil {
				return e
			}
			if plan.BaseRevision != input.ExpectedRevision || current.Revision != plan.BaseRevision {
				return ErrStalePlan
			}
			old, e := Decode(bytes.NewReader(current.Value), "json")
			if e != nil {
				return e
			}
			next, e := Decode(bytes.NewReader(plan.Effective), "json")
			if e != nil {
				return e
			}
			if e = Validate(next); e != nil {
				return e
			}
			// A legacy uncommitted exposure change must receive the current
			// explicit preview. Completed receipts above retain their exact
			// original response and never repeat this switch or its restart.
			if s.exposureImpact(old, next).Changed && !hasExposurePreview(plan.Impact) {
				return ErrStalePlan
			}
			if e = ValidateSinglePortAlignment(next, !networkEndpointChanged(old, next)); e != nil {
				return e
			}
			if e = s.validateRuntimeOriginChangeTx(tx, old, next); e != nil {
				return e
			}
			knownProjects := map[string]bool{}
			after, pid := "", ""
			for {
				rows, err := tx.QueryProjects(domain.CredentialScope{Kind: "owner"}, after, pid, 64)
				if err != nil {
					return err
				}
				for _, row := range rows {
					knownProjects[row.ID] = true
				}
				if len(rows) < 64 {
					break
				}
				last := rows[len(rows)-1]
				after, pid = last.UpdatedAt, last.ID
			}
			if e = validateRegisteredProjects(next, nil, knownProjects); e != nil {
				return e
			}

			for project, expected := range plan.Permissions {
				p, e := tx.Scope(project)
				if e != nil {
					return e
				}
				if p.Project.PermissionsRevision != expected {
					return domain.ErrPrecondition
				}
			}
			for project, setting := range next["projects"].(map[string]any) {
				v := setting.(map[string]any)
				p, e := tx.Scope(project)
				if e != nil {
					return e
				}
				name, _ := v["name"].(string)
				lifecycle, _ := v["lifecycle"].(string)
				_, change := plan.Permissions[project]
				if e = tx.ApplyProjectConfiguration(project, name, lifecycle, change, p.Project.PermissionsRevision); e != nil {
					return e
				}
			}
			// Global source policy can affect projects with no explicit override.
			for project, expected := range plan.Permissions {
				if _, included := next["projects"].(map[string]any)[project]; !included {
					if e = tx.ApplyProjectConfiguration(project, "", "", true, expected); e != nil {
						return e
					}
				}
			}
			// Complete current owner checks under the policy that authorizes this
			// switch. A shorter new expiry applies after the durable outcome commits.
			if _, e = s.owner(ctx, tx, token); e != nil {
				return e
			}
			hold, e := tx.RecoveryHold()
			if e != nil {
				return e
			}
			if hold != nil && hold.State != "reviewed" && hold.ID != s.RestoreReviewID {
				return domain.ErrReconciliation
			}
			if e = tx.SetConfiguration(domain.Configuration{Value: plan.Effective, Actor: actor.PrincipalID}, current.Revision); e != nil {
				return e
			}
			if e = AdvanceShellOriginGenerations(tx, ShellOrigins(old), ShellOrigins(next)); e != nil {
				return e
			}
			nowStamp := tx.WallNow().Format(time.RFC3339Nano)
			if e = tx.RecordRetentionConfirmation(domain.RetentionConfirmation{
				ConfigRevision:   current.Revision + 1,
				PlanID:           id,
				OwnerPrincipalID: actor.PrincipalID,
				ConfirmedAt:      nowStamp,
			}); e != nil {
				return e
			}
			oldRet, _ := old["retention"].(map[string]any)
			nextRet, _ := next["retention"].(map[string]any)
			oldAuto, _ := oldRet["auto_purge_enabled"].(bool)
			nextAuto, _ := nextRet["auto_purge_enabled"].(bool)
			if !oldAuto && nextAuto {
				if st, sErr := tx.RetentionState(); sErr == nil {
					st.LastObservedWallAt = nowStamp
					st.UpdatedAt = nowStamp
					if e = tx.SaveRetentionState(st); e != nil {
						return e
					}
				} else {
					return sErr
				}
			}
			if hold != nil && hold.State != "reviewed" {
				if e = tx.ReviewRecovery(hold.ID, s.RestoreCleanupJobs); e != nil {
					return e
				}
			}
			restart = !reflect.DeepEqual(old["network"], next["network"]) || AIEnabled(old) != AIEnabled(next) || dolgoraeBinaryPathChanged(old, next)
			response = domain.Response{Status: 200, Body: encoded(map[string]any{"plan_id": id, "config_revision": current.Revision + 1, "impact": json.RawMessage(plan.Impact)})}
			if e = tx.CompleteOperation(r.Key, response); e != nil {
				return e
			}
		}
		if alias != "" && alias != id {
			r.Key.OperationID = alias
			other, exists, e := tx.ReserveOperation(r, nil)
			if e != nil {
				return e
			}
			if exists {
				if other.Response == nil || !reflect.DeepEqual(*other.Response, response) {
					return domain.ErrConflict
				}
			} else if e = tx.CompleteOperation(r.Key, response); e != nil {
				return e
			}
		}
		return nil
	})
	if e != nil {
		return domain.Response{}, e
	}
	if s.SyncSchedules != nil {
		_ = s.SyncSchedules(ctx)
	}
	if restart && s.Restart != nil {
		defer s.Restart()
	}
	if e = s.Auth.Guard(ctx, token, func() error { return nil }); e != nil {
		return domain.Response{}, e
	}
	return response, nil
}

func extractScheduleSpec(cfg map[string]any) map[string]any {
	out := map[string]any{}
	if m, ok := cfg["maintenance"].(map[string]any); ok {
		out["schedule"] = m["schedule"]
		out["scope"] = m["scope"]
		out["project_ids"] = m["project_ids"]
		out["missed_runs"] = m["missed_runs"]
	}
	projSpecs := map[string]any{}
	if projs, ok := cfg["projects"].(map[string]any); ok {
		for pid, raw := range projs {
			if pm, ok := raw.(map[string]any); ok {
				if maint, ok := pm["maintenance"].(map[string]any); ok {
					if sched, exists := maint["schedule"]; exists && sched != nil {
						projSpecs[pid] = sched
					}
				}
			}
		}
	}
	out["projects"] = projSpecs
	return out
}

func scheduleImpact(old, next map[string]any, runtimeAIEnabled, runtimeSchedulerAvailable bool) map[string]any {
	timing := "future_only_recompute"
	if reflect.DeepEqual(extractScheduleSpec(old), extractScheduleSpec(next)) {
		timing = "preserves_existing_basis"
	}
	if !AIEnabled(next) {
		return map[string]any{
			"effective_timing":    timing,
			"scheduler_available": false,
			"reason":              "ai_disabled",
		}
	}
	if !runtimeAIEnabled || runtimeSchedulerAvailable {
		return map[string]any{
			"effective_timing":    timing,
			"scheduler_available": true,
			"reason":              nil,
		}
	}
	return map[string]any{
		"effective_timing":    timing,
		"scheduler_available": false,
		"reason":              "feature_not_ready",
	}
}

func (s *Service) SchedulerStatus(ctx context.Context) (domain.SchedulerStatus, error) {
	if !s.AIEnabled || !s.SchedulerAvailable {
		reason := "ai_disabled"
		if s.AIEnabled {
			reason = "feature_not_ready"
		}
		return domain.SchedulerStatus{
			Available:        false,
			Paused:           false,
			Reason:           &reason,
			LastCheckedAt:    nil,
			NextDueAt:        nil,
			Schedules:        []domain.MaintenanceScheduleState{},
			RecentCoalesced:  []domain.ScheduleTriggerReport{},
			UncheckedWindows: []domain.ScheduleUncheckedWindow{},
		}, nil
	}
	var out domain.SchedulerStatus
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		out, e = tx.SchedulerStatus()
		return e
	})
	return out, err
}

func maintenancePolicyImpact(old, next map[string]any) map[string]any {
	readMode := func(cfg map[string]any, section, key, def string) string {
		m, _ := cfg["maintenance"].(map[string]any)
		if section == "" {
			if s, ok := m[key].(string); ok && s != "" {
				return s
			}
			return def
		}
		sub, _ := m[section].(map[string]any)
		if s, ok := sub[key].(string); ok && s != "" {
			return s
		}
		return def
	}
	out := map[string]any{
		"effective_timing": "next_job_or_phase_boundary",
		"text_correction":  readMode(next, "", "text_correction", "propose"),
		"archive_proposal": readMode(next, "auto_apply", "archive_proposal", "propose"),
		"trash_proposal":   readMode(next, "auto_apply", "trash_proposal", "propose"),
	}
	if oldTC := readMode(old, "", "text_correction", "propose"); oldTC != out["text_correction"] {
		out["text_correction_changed"] = true
	}
	if oldAP := readMode(old, "auto_apply", "archive_proposal", "propose"); oldAP != out["archive_proposal"] {
		out["archive_proposal_changed"] = true
	}
	if oldTP := readMode(old, "auto_apply", "trash_proposal", "propose"); oldTP != out["trash_proposal"] {
		out["trash_proposal_changed"] = true
	}
	// TE L5: Surface project-scoped overrides for the new policy categories.
	projOverrides := map[string]any{}
	readProj := func(cfg map[string]any, pid, section, key string) (string, bool) {
		projs, _ := cfg["projects"].(map[string]any)
		p, _ := projs[pid].(map[string]any)
		m, _ := p["maintenance"].(map[string]any)
		if section == "" {
			s, ok := m[key].(string)
			return s, ok && s != ""
		}
		sub, _ := m[section].(map[string]any)
		s, ok := sub[key].(string)
		return s, ok && s != ""
	}
	seenPID := map[string]bool{}
	for _, cfgMap := range []map[string]any{old, next} {
		projs, _ := cfgMap["projects"].(map[string]any)
		for pid := range projs {
			seenPID[pid] = true
		}
	}
	for pid := range seenPID {
		entry := map[string]any{}
		for _, spec := range []struct{ section, key string }{
			{"", "text_correction"},
			{"auto_apply", "archive_proposal"},
			{"auto_apply", "trash_proposal"},
		} {
			ov, oOK := readProj(old, pid, spec.section, spec.key)
			nv, nOK := readProj(next, pid, spec.section, spec.key)
			if oOK || nOK {
				if nOK {
					entry[spec.key] = nv
				}
				if ov != nv || oOK != nOK {
					entry[spec.key+"_changed"] = true
				}
			}
		}
		if len(entry) > 0 {
			projOverrides[pid] = entry
		}
	}
	if len(projOverrides) > 0 {
		out["project_overrides"] = projOverrides
	}
	return out
}
