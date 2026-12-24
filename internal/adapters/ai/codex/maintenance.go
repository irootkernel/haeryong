package codex

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"haeryong.local/haeryong/internal/domain"
)

func (d *Driver) prepareMaintenance(a domain.ProviderAttempt, inv *domain.ProviderInvocation) (bool, error) {
	if inv.Maintenance == nil {
		return false, nil
	}
	if inv.Generation != nil || inv.Question != nil || inv.PromptRef != nil || strings.TrimSpace(inv.Prompt) == "" || len(inv.Maintenance.Explanations) == 0 {
		return false, domain.ErrInvalidTarget
	}
	if inv.Maintenance.Mode != "" && inv.Maintenance.Mode != domain.MaintenanceModeSemanticNomination && inv.Maintenance.Mode != domain.MaintenanceModeFreshness {
		return false, domain.ErrInvalidTarget
	}
	if inv.Maintenance.Mode == domain.MaintenanceModeSemanticNomination {
		if len(inv.Maintenance.Explanations) > 64 || inv.Maintenance.CardPayloadDigest == "" || len(inv.Maintenance.ReadBindings) > 0 {
			return false, domain.ErrInvalidTarget
		}
	}
	cwd, e := d.attemptCWD(a, "maintenance-")
	if e != nil {
		return false, e
	}
	if e = d.fsys().Mkdir(cwd, 0700); e != nil {
		return false, e
	}
	inv.CWD = cwd
	return true, nil
}

func (d *Driver) maintenanceNominationFrame(w io.Writer, m domain.MaintenanceInvocation) error {
	schemaSpec := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"nominations"},
		"properties": map[string]any{
			"nominations": map[string]any{
				"type":     "array",
				"minItems": len(m.Explanations),
				"maxItems": len(m.Explanations),
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"focal_unit_id", "abstained", "candidates"},
					"properties": map[string]any{
						"focal_unit_id":  map[string]any{"type": "string", "minLength": 1},
						"abstained":      map[string]any{"type": "boolean"},
						"abstain_reason": map[string]any{"type": "string"},
						"candidates": map[string]any{
							"type":     "array",
							"maxItems": 6,
							"items": map[string]any{
								"type":                 "object",
								"additionalProperties": false,
								"required":             []string{"candidate_unit_id", "rationale"},
								"properties": map[string]any{
									"candidate_unit_id": map[string]any{"type": "string", "minLength": 1},
									"rationale":         map[string]any{"type": "string", "minLength": 1},
								},
							},
						},
					},
				},
			},
		},
	}
	schemaBytes, _ := json.Marshal(schemaSpec)
	return appendQuestionText(w, strings.NewReader(strings.Join([]string{
		"You are executing Stage 1 (semantic candidate nomination) of a Haeryong knowledge-maintenance scan over the compact unit cards supplied in the preceding JSON payload.",
		"Do not write, modify, or delete any files, do not run shell commands, and do not access external repositories or unprovided inputs.",
		"Return ONLY a single valid JSON object matching the closed output schema below (no markdown fences, no commentary outside JSON):",
		string(schemaBytes),
		"Stage-1 semantic nomination rules:",
		"- Return exactly one entry in `nominations` for every supplied focal unit card (`focal_unit_id` covering every `unit_id` in the batch with no omissions or duplicates), nominating up to 6 distinct candidate unit cards (`candidate_unit_id` from the same batch) that share a genuine architectural, protocol, operational, source, or conceptual connection worth deeper Stage-2 inspection.",
		"- Look across vocabulary differences (paraphrased mechanisms, complementary failure/recovery roles, shared protocols, or cross-project equivalents) rather than requiring identical surface words.",
		"- Never nominate a unit for itself (`candidate_unit_id != focal_unit_id`), never repeat a `candidate_unit_id` within the same focal unit's `candidates`, and never invent unit IDs outside the supplied batch.",
		"- When a focal unit has no meaningful semantic or structural candidates in this batch, set `abstained: true`, provide a required non-blank `abstain_reason`, and set `candidates: []`.",
		"- When `abstained: false`, `candidates` must be non-empty (`1..6` items) with a concrete `rationale` grounded in the two unit cards, and `abstain_reason` must be omitted or `\"\"`.",
	}, "\n")))
}

func (d *Driver) maintenanceFrame(ctx context.Context, w io.Writer, a domain.ProviderAttempt, m domain.MaintenanceInvocation) error {
	if m.Mode == domain.MaintenanceModeSemanticNomination {
		return d.maintenanceNominationFrame(w, m)
	}
	if m.Mode == domain.MaintenanceModeFreshness {
		return d.freshnessFrame(ctx, w, a, m)
	}
	shape := domain.DefaultMaintenanceSchema()
	rules := domain.DefaultMaintenanceRules()
	if e := appendQuestionText(w, strings.NewReader(rules)); e != nil {
		return e
	}
	if e := appendQuestionText(w, strings.NewReader(string(shape))); e != nil {
		return e
	}
	header, _ := json.Marshal(map[string]any{
		"consumer":    "managed-maintenance",
		"unit_kind":   m.UnitKind,
		"project_id":  m.ProjectID,
		"document_id": m.DocumentID,
		"version_id":  m.VersionID,
		"page_path":   m.PagePath,
		"region_id":   m.RegionID,
		"source_mode": m.SourceMode,
	})
	if e := appendQuestionText(w, strings.NewReader(string(header))); e != nil {
		return e
	}
	emittedObjects := map[string]bool{}
	for _, exp := range m.Explanations {
		meta, _ := json.Marshal(map[string]any{
			"basis":                  "explanation_context",
			"role":                   exp.Role,
			"project_id":             exp.ProjectID,
			"document_id":            exp.DocumentID,
			"version_id":             exp.VersionID,
			"page_path":              exp.PagePath,
			"region_id":              exp.RegionID,
			"title":                  exp.Title,
			"supplied_object_sha256": exp.ObjectHash,
			"byte_size":              exp.Size,
			"authority":              "Explanation context is not project-source evidence or management authority.",
		})
		if e := appendQuestionText(w, strings.NewReader(string(meta))); e != nil {
			return e
		}
		if exp.ObjectHash != "" && emittedObjects[exp.ObjectHash] {
			continue
		}
		if exp.ObjectHash != "" {
			emittedObjects[exp.ObjectHash] = true
		}
		if exp.PagePath == nil {
			if e := d.questionObject(ctx, w, a, exp.ObjectHash, exp.Size); e != nil {
				return e
			}
		} else {
			if e := d.questionFile(ctx, w, a, domain.Entry{Path: *exp.PagePath, Kind: "file", Hash: exp.ObjectHash, Size: exp.Size}); e != nil {
				return e
			}
		}
	}
	return nil
}
