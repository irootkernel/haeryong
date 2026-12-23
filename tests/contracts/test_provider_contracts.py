"""Closed job resume intent; runtime fencing is tested in the Go persistence suite."""
import pytest
import contract as c
from copy import deepcopy
import json
from pathlib import Path

pytestmark = pytest.mark.integration


def maintenance_fixture():
    return json.loads((Path(__file__).parents[1] / 'fixtures/maintenance/workflow.json').read_text())


def test_task06_measured_and_legacy_snapshot_contracts():
    f = maintenance_fixture()
    c.validate('scan_report', f['legacy_report'])  # Old omission stays supported.
    c.validate('scan_snapshot_basis', f['legacy_basis'])
    c.validate('scan_report', {**f['legacy_report'], 'snapshot_basis': f['legacy_basis']})
    for kind in ('progress', 'terminal'):
        basis = {**f['maintenance_report']['snapshot_basis'], 'kind': kind}
        c.validate('scan_report', {**f['legacy_report'], 'snapshot_basis': basis})
    for basis in (None, {**f['legacy_basis'], 'kind': 'unknown'},
                  {**f['legacy_basis'], 'run_revision': True},
                  {**f['legacy_basis'], 'as_of': '2026-11-11T00:00:00Z'},
                  {**f['legacy_basis'], 'metric_known': {'drafts': True}},
                  {**f['legacy_basis'], 'metric_known': {'drafts': 0}},
                  {**f['legacy_basis'], 'kind': 'terminal'},
                  {**f['legacy_basis'], 'private_owner_basis': {}}):
        with pytest.raises(c.ContractError):
            c.validate('scan_report', {**f['legacy_report'], 'snapshot_basis': basis})
    for value in (-1, True, {'count': 0}):
        with pytest.raises(c.ContractError):
            c.validate('scan_report', {**f['legacy_report'], 'provider_attempts': value})


def test_task06_report_pages_preserve_current_snapshot_and_masked_denominators():
    f = maintenance_fixture()
    report = f['maintenance_report']
    c.validate('maintenance_report', report)
    assert report['run_snapshot']['drafts'] == 0 and report['current']['drafts'] == 1
    for shape, item in (('scan_members_page', f['masked_member']), ('scan_items_page', f['masked_item'])):
        c.validate(shape, {'items': [item], 'next_cursor': 'opaque-next', 'etag': '"page"'})
        with pytest.raises(c.ContractError):
            c.validate(shape, {'items': [item], 'next_cursor': None})
    for shape, item, field, value in (
        ('scan_member', f['masked_member'], 'version_id', report['job_id']),
        ('scan_member', f['masked_member'], 'required_units', -1),
        ('scan_member', f['masked_member'], 'coverage', {}),
        ('scan_item_view', f['masked_item'], 'reason', 'hidden private reason'),
        ('scan_item_view', f['masked_item'], 'ordinal', True),
    ):
        with pytest.raises(c.ContractError):
            c.validate(shape, {**item, field: value})
    for current in ({**report['current'], 'usage': {'tokens': 0}},
                    {**report['current'], 'provider_attempts': {'count': 0}},
                    {**report['current'], 'automatic_attempts': -1}):
        with pytest.raises(c.ContractError):
            c.validate('maintenance_report', {**report, 'current': current})
    with pytest.raises(c.ContractError):
        c.validate('maintenance_report', {**report, 'snapshot_basis': f['legacy_basis']})
    member = {**f['masked_member'], 'availability': 'available', 'project_id': report['job_id'],
              'version_id': report['job_id'], 'enumeration_state': 'complete',
              'coverage': {'coverage_set_id': report['job_id'], 'unit_kind': 'version', 'eligible': 1,
                           'assessed': 1, 'complete': True, 'units_url': '/coverage?scan_job_id=exact'},
              'reviewed_impact': [{'kind': 'admitted_new_version', 'finding_id': 'fnd-origin',
                                   'assessment_id': None, 'draft_id': report['job_id'],
                                   'review_revision': 2, 'reviewed_at': None}]}
    c.validate('scan_member', member)
    with pytest.raises(c.ContractError):
        c.validate('scan_member', {**member, 'reviewed_impact': [{**member['reviewed_impact'][0], 'review_revision': True}]})


def test_task06_full_generation_and_retry_requests_are_closed():
    f = maintenance_fixture(); request = f['generation_request']
    c.validate('generation_request', request)
    c.validate('draft_retry_request', request)
    unbound = {k: v for k, v in request.items() if k not in ('finding_id', 'expected_finding_revision')}
    c.validate('generation_request', {**unbound, 'intent': 'publish'})
    implicit_base = {k: v for k, v in unbound.items() if k != 'base_version_id'}
    implicit_base['document_id'] = request['project_id']
    c.validate('generation_request', implicit_base)  # Existing unbound admission captures latest.
    with pytest.raises(c.ContractError):
        c.validate('generation_request', {**implicit_base, 'base_version_id': None})
    body = {k: v for k, v in request.items() if k != 'prompt'}
    body['body_ref'] = {'object_id': request['project_id'], 'bytes_sha256': 'a'*64,
                        'byte_size': '12', 'media_type': 'text/plain'}
    c.validate('draft_retry_request', body)
    existing = {**request, 'document_id': request['project_id'], 'base_version_id': request['project_id']}
    c.validate('draft_retry_request', existing)
    invalid = [{k: v for k, v in request.items() if k != missing}
               for missing in ('prompt', 'finding_id', 'expected_finding_revision', 'base_version_id')]
    invalid += [{**request, 'intent': 'publish'}, {**request, 'prompt': '  '},
                {**body, 'prompt': 'second selector'}, {**request, 'expected_finding_revision': True},
                {**request, 'base_version_id': request['project_id']},
                {**request, 'etag': 'not a JSON body control'},
                {**request, 'source_selection': {'selections': [], 'version_id': request['project_id']}},
                {**request, 'explanation_references': [{'version_id': request['project_id'],
                   'page_path': None, 'region_id': 'requires-page', 'bytes_sha256': 'b'*64}]}]
    for value in invalid:
        with pytest.raises(c.ContractError):
            c.validate('draft_retry_request', value)
    with pytest.raises(c.ContractError):
        c.validate('generation_request', {**request, 'publish': True})


def test_task06_lineage_is_optional_for_legacy_and_retry_does_not_reset_predecessor():
    f = maintenance_fixture()
    c.validate('draft_view', f['draft'])
    legacy = {k: v for k, v in f['draft'].items() if k != 'generation_link'}
    c.validate('draft_view', legacy)
    for kind in ('scan_policy', 'owner_selected'):
        c.validate('draft_lineage', {**f['lineage'], 'admission_kind': kind, 'predecessor_draft_id': None})
    for link in ({**f['lineage'], 'finding_revision': 0},
                 {**f['lineage'], 'admission_kind': 'automatic_retry'},
                 {**f['lineage'], 'predecessor_draft_id': None},
                 {**f['lineage'], 'allocated_document_id': f['draft']['draft_id']}):
        with pytest.raises(c.ContractError):
            c.validate('draft_view', {**f['draft'], 'generation_link': link})
    predecessor = {**legacy, 'state': 'rejected', 'revision': 4}
    before = deepcopy(predecessor)
    c.validate('draft_view', predecessor)
    assert predecessor == before  # Schema validation is read-only, not a retry model.


def test_task05_closed_owner_decisions_and_explicit_finding_bound_scan_shapes():
    for decision in ("approve", "reject"):
        c.validate("finding_decision_request", {"decision": decision})
    c.validate("overlay_undo_request", {})
    for pin, decision in ((True, "accepted"), (False, "accepted"), (False, "rejected")):
        c.validate("topic_assignment_change", {"pinned": pin, "decision": decision})
    for shape, value in (
        ("finding_decision_request", {"decision": "force"}),
        ("finding_decision_request", {"decision": "approve", "publish": True}),
        ("overlay_undo_request", {"restore_original": True}),
        ("topic_assignment_change", {"pinned": True, "decision": "rejected"}),
    ):
        with pytest.raises(c.ContractError):
            c.validate(shape, value)
    identifier = "11111111-1111-4111-8111-111111111111"
    request = {"finding_id": "fnd-opaque", "expected_finding_revision": 3,
               "document_id": identifier, "version_id": identifier,
               "depth": "full_scope", "source_mode": "pinned"}
    c.validate("scan_request", request)
    for missing in ("finding_id", "expected_finding_revision", "document_id",
                    "version_id", "depth", "source_mode"):
        with pytest.raises(c.ContractError):
            c.validate("scan_request", {k: v for k, v in request.items() if k != missing})
    c.validate("finding_action_result", {"operation_id": identifier, "state": "repair_pending",
               "finding": None, "effect": None, "job_id": identifier})
    with pytest.raises(c.ContractError):
        c.validate("finding_action_result", {"operation_id": identifier, "state": "published",
                   "finding": None, "effect": None, "job_id": None})


def test_provider_resume_requires_explicit_decision_and_generation():
    for decision in ("reconcile_only", "continue", "retry"):
        c.validate("job_resume", {"decision": decision, "expected_attempt_generation": 7})
    for invalid in ({"decision": "retry"},
                    {"decision": "automatic", "expected_attempt_generation": 1},
                    {"decision": "retry", "expected_attempt_generation": 0},
                    {"decision": "retry", "expected_attempt_generation": True},
                    {"decision": "retry", "expected_attempt_generation": 1, "clear_cancel": True}):
        with pytest.raises(c.ContractError):
            c.validate("job_resume", invalid)


def test_provider_status_list_contract_reports_per_provider_readiness_and_version():
    codex_entry = {
        "provider_id": "codex",
        "transport_id": "codex-app-server",
        "state": "ready",
        "version": "0.164.0",
        "authentication_mode": "chatgpt",
        "ordinary_usage_allowed": True,
        "read_only": True,
        "lookup_supported": True,
        "cancellation_supported": True,
        "models": ["gpt-5"],
        "catalog_proves_access": False,
        "input_formats": ["utf8_text"],
        "native_input_telemetry": False,
        "output_format": "public_final_text",
    }
    second_entry = {
        "provider_id": "offline-second",
        "transport_id": "broker-transport",
        "state": "auth_required",
        "reason": "login_required",
        "version": "2.1.0",
        "authentication_mode": "unknown",
        "ordinary_usage_allowed": None,
        "read_only": True,
        "lookup_supported": True,
        "cancellation_supported": True,
        "models": [],
        "catalog_proves_access": False,
        "input_formats": ["utf8_text"],
        "native_input_telemetry": False,
        "output_format": "public_final_text",
    }
    c.validate("provider_status_list", {"items": [codex_entry, second_entry]})
    c.validate("provider_status_list", {"items": []})
    for bad in (
        codex_entry,
        {"items": [{**codex_entry, "provider_id": "Bad_ID"}]},
        {"items": [{**codex_entry, "state": "unknown_state"}]},
        {"items": [{**codex_entry, "secret_token": "leak"}]},
        {"items": [codex_entry], "extra": True},
    ):
        with pytest.raises(c.ContractError):
            c.validate("provider_status_list", bad)


def test_provider_summary_accounts_older_uncertainty_without_native_identity():
    c.validate("provider_attempt_summary", {"count": 3, "unknown": 2,
               "latest_state": "result_saved", "reconciliation_pending": 2,
               "unknown_outcome_reason": "outcome_unknown"})
    c.validate("provider_attempt_summary", {"count": 0, "unknown": 0,
               "reconciliation_pending": 0})
    for invalid in ({"count": 1, "unknown": True, "reconciliation_pending": 0},
                    {"count": 1, "unknown": 1, "reconciliation_pending": -1},
                    {"count": 1, "unknown": 1, "reconciliation_pending": 0,
                     "provider_request_id": "must-stay-private"}):
        with pytest.raises(c.ContractError):
            c.validate("provider_attempt_summary", invalid)


def test_scan_request_accepted_report_and_findings_page_shapes():
    # TASK-008-04 additive management read projection; approval actor is not origin.
    u = "11111111-1111-4111-8111-111111111111"
    effect = dict(availability="available",overlay_id=u,semantic_key="key",finding_id=u,job_id=u,
                  kind="related_explanation",origin="ai",evidence_basis="thematic_analogy",
                  evidence_fingerprint="fingerprint",rationale="Specific comparison",uncertainty="source_unverified",
                  decision_actor="owner",etag='"overlay-r2"',created_at="now",updated_at="now",
                  target_set_id=None,evidence=[],decision="accepted",pinned=False,
                  captured_config_revision=1,applied_config_revision=2,permissions_revision=1,revision=2,
                  relation_type="related",mechanism_key="mechanism",target=None)
    effect["from"] = dict(document_id=u,version_id=u,page_path="page.html",region_id=None)
    c.validate("management_page",dict(items=[effect],next_cursor=None))
    unavailable = {key:effect[key] for key in ("overlay_id","kind","from","origin","decision","revision","etag")}
    unavailable["availability"] = "unavailable"
    c.validate("management_page", dict(items=[unavailable], next_cursor=None))
    for key, value in (("target",effect["from"]),("rationale","private"),("evidence",[]),
                       ("finding_id",u),("job_id",u),("evidence_basis","source_verified"),
                       ("decision_actor","owner"),("semantic_key","private-digest")):
        with pytest.raises(c.ContractError):
            c.validate("management_effect", {**unavailable,key:value})
    for basis in ("explanation_text","source_verified","legacy_unknown"):
        c.validate("management_effect", {**effect,"kind":"topic_assignment","evidence_basis":basis})
    for invalid in ({**effect,"origin":"owner"},{**effect,"decision":"published"},{**effect,"revision":0}):
        with pytest.raises(c.ContractError):
            c.validate("management_effect",invalid)

    u1 = "11111111-1111-4111-8111-111111111111"
    u2 = "22222222-2222-4222-8222-222222222222"
    c.validate("scan_request", {"scope": "selected_projects", "project_ids": [u1],
               "depth": "change_focused", "source_mode": "pinned"})
    c.validate("scan_request", {"scope": "all_allowed_projects", "depth": "full-scope",
               "source_mode": "current", "target_set_id": u2})
    for invalid in ({"scope": "unknown"},
                    {"depth": "invalid"},
                    {"source_mode": "live"},
                    {"path_prefix": "../escape"},
                    {"extra_field": True}):
        with pytest.raises(c.ContractError):
            c.validate("scan_request", invalid)

    c.validate("scan_accepted", {"operation_id": u2, "job_id": u1,
               "job_url": "/api/v1/jobs/" + u1, "coalesced": False, "target_set_id": None})
    with pytest.raises(c.ContractError):
        c.validate("scan_accepted", {"operation_id": u2, "job_id": u1, "job_url": "/api/v1/jobs/" + u1})

    report = {
        "job_id": u1,
        "stage": "complete",
        "enumeration_complete": True,
        "config_revision": 1,
        "permissions_revisions": {u1: 1},
        "requested_scope": {"scope": "selected_projects", "project_ids": [u1], "depth": "change_focused"},
        "effective_policy": {"scope": "selected_projects", "project_ids": [u1], "depth": "change_focused"},
        "captured": {
            "projects": 1,
            "documents": 1,
            "versions": 1,
            "pages": 2,
            "regions": 1,
            "entries": 2,
            "sources": 1,
            "indexes": 1,
            "excluded_documents": 0,
            "total_units": 7,
        },
        "structural": {
            "checked": 7,
            "checked_index_items": 1,
            "repaired": 0,
            "failed": 0,
            "anomalies_reported": 0,
            "excluded": 0,
            "blocked": 0,
            "skipped": 0,
            "regionless_versions": 0,
            "metadata_less_versions": 0,
        },
        "semantic": {
            "eligible": 0,
            "assessed": 0,
            "skipped": 0,
            "unresolved": 0,
            "complete": False,
            "status": "not_assessed",
            "reason": "semantic_assessment_not_run",
        },
        "inspected_candidate_relations": 0,
        "overlays": {"applied": 0, "proposed": 0, "rejected": 0},
        "drafts": 0,
        "outdated_units": 0,
        "affected_reviewed_versions": 0,
        "provider_attempts": 0,
        "findings": {
            "total": 1,
            "proposed": 1,
            "applied": 0,
            "rejected": 0,
            "stale": 0,
            "blocked": 0,
            "undone": 0,
        },
    }
    for stage in ("inventory", "inspect", "repair", "complete"):
        c.validate("scan_report", {**report, "stage": stage, "enumeration_complete": stage != "inventory"})
    trig_window = {
        "schedule_key": "library",
        "from_at": "2026-11-18T00:00:00Z",
        "first_missed_due_at": "2026-11-18T00:01:00Z",
        "to_at": "2026-11-18T00:03:05Z",
        "missed_due_count": 3,
        "coalesced_missed_count": 2,
        "reason": "service_stopped",
    }
    trig_rep = {
        "occurrence_id": u1,
        "schedule_key": "library",
        "config_revision": 2,
        "scheduled_due_at": "2026-11-18T00:01:00Z",
        "triggered_at": "2026-11-18T00:03:05Z",
        "outcome": "triggered",
        "job_id": u2,
        "operation_id": u1,
        "coalesced_missed_count": 2,
        "missed_due_count": 3,
        "unchecked_window": trig_window,
    }
    coal_rep = {
        **trig_rep,
        "outcome": "coalesced_active",
        "target_job_state": "paused",
        "unchecked_window": None,
    }
    c.validate("scan_report", {**report, "schedule_trigger": trig_rep, "coalesced_triggers": [coal_rep]})
    policy_snap = {
        "schedule": {
            "mode": "interval",
            "interval_seconds": 60,
            "cron": None,
            "timezone": "UTC",
        },
        "schedule_overridden": False,
        "scope": "selected_projects",
        "project_ids": [u1],
        "depth": "deep_semantic",
        "missed_runs": "coalesce_one",
        "max_concurrent_ai_jobs": 2,
        "max_provider_attempts_per_run": 10,
        "max_run_seconds": 300,
        "auto_apply": {
            "backlink_index_repair": "auto",
            "related_explanation": "propose",
            "topic_assignment": "propose",
            "freshness_assessment": "propose",
        },
        "content_generation": "propose",
    }
    policy_audit = {
        "captured_config_revision": 1,
        "last_evaluated_config_revision": 2,
        "captured_permissions_revisions": {u1: 1},
        "last_evaluated_permissions_revisions": {u1: 2},
        "captured_policy": {**policy_snap, "content_generation": "draft"},
        "effective_policy": policy_snap,
        "project_modes": {
            u1: {
                "auto_apply": policy_snap["auto_apply"],
                "content_generation": "propose",
            }
        },
        "observations": [
            {
                "config_revision": 2,
                "permissions_revisions": {u1: 2},
                "trigger": "policy_draft_check",
                "project_id": u1,
                "auto_apply": policy_snap["auto_apply"],
                "content_generation": "propose",
            }
        ],
    }
    c.validate("scan_report", {**report, "effective_policy": policy_snap, "policy_audit": policy_audit})
    c.validate("scan_report", {**report, "effective_policy": {"depth": "deep_semantic"}, "policy_audit": policy_audit})
    with pytest.raises(c.ContractError):
        c.validate("scan_report", {**report, "policy_audit": {**policy_audit, "unknown_field": True}})
    with pytest.raises(c.ContractError):
        c.validate("scan_report", {**report, "policy_audit": {**policy_audit, "captured_config_revision": 0}})
    with pytest.raises(c.ContractError):
        c.validate("scan_report", {**report, "policy_audit": {**policy_audit, "effective_policy": {"depth": "deep_semantic"}}})
    with pytest.raises(c.ContractError):
        c.validate("scan_report", {**report, "policy_audit": {**policy_audit, "project_modes": {u1: {**policy_audit["project_modes"][u1], "unknown": True}}}})
    with pytest.raises(c.ContractError):
        c.validate("scan_report", {**report, "policy_audit": {**policy_audit, "observations": [{**policy_audit["observations"][0], "unknown": True}]}})
    c.validate("status_scheduler", {
        "available": True,
        "paused": False,
        "reason": None,
        "last_checked_at": "2026-11-18T00:03:05Z",
        "next_due_at": "2026-11-18T00:04:00Z",
        "schedules": [],
        "recent_coalesced": [trig_rep, coal_rep],
        "unchecked_windows": [trig_window],
    })
    c.validate("status_scheduler", {
        "available": True,
        "paused": True,
        "reason": "recovery_hold_pending_review",
        "last_checked_at": "2026-11-18T00:03:05Z",
        "next_due_at": None,
        "schedules": [],
        "recent_coalesced": [],
        "unchecked_windows": [],
    })
    for disabled_reason in ("ai_disabled", "feature_not_ready"):
        c.validate("status_scheduler", {
            "available": False,
            "paused": False,
            "reason": disabled_reason,
            "last_checked_at": None,
            "next_due_at": None,
            "schedules": [],
            "recent_coalesced": [],
            "unchecked_windows": [],
        })
    base_sched_off = {
        "available": False,
        "paused": False,
        "reason": "ai_disabled",
        "last_checked_at": None,
        "next_due_at": None,
        "schedules": [],
        "recent_coalesced": [],
        "unchecked_windows": [],
    }
    for bad_sched in (
        {**base_sched_off, "available": True, "reason": "ai_disabled"},
        {**base_sched_off, "available": True, "reason": "feature_not_ready"},
        {**base_sched_off, "available": False, "reason": None},
        {**base_sched_off, "available": False, "reason": "recovery_hold_pending_review"},
        {**base_sched_off, "available": False, "paused": True, "reason": "ai_disabled"},
        {**base_sched_off, "available": False, "reason": "unknown_reason"},
        {**base_sched_off, "available": "false", "reason": "ai_disabled"},
        {**base_sched_off, "last_checked_at": "2026-11-18T00:03:05Z"},
    ):
        with pytest.raises(c.ContractError):
            c.validate("status_scheduler", bad_sched)
    c.validate("maintenance_schedule_impact", {
        "effective_timing": "future_only_recompute",
        "scheduler_available": True,
        "reason": None,
    })
    c.validate("maintenance_schedule_impact", {
        "effective_timing": "preserves_existing_basis",
        "scheduler_available": True,
        "reason": None,
    })
    for disabled_reason in ("ai_disabled", "feature_not_ready"):
        for timing in ("future_only_recompute", "preserves_existing_basis"):
            c.validate("maintenance_schedule_impact", {
                "effective_timing": timing,
                "scheduler_available": False,
                "reason": disabled_reason,
            })
    for bad_sched_impact in (
        {
            "effective_timing": "future_only_recompute",
            "scheduler_available": True,
            "reason": "ai_disabled",
        },
        {
            "effective_timing": "future_only_recompute",
            "scheduler_available": True,
            "reason": "feature_not_ready",
        },
        {
            "effective_timing": "future_only_recompute",
            "scheduler_available": False,
            "reason": None,
        },
        {
            "effective_timing": "future_only_recompute",
            "scheduler_available": False,
            "reason": "unknown_reason",
        },
        {
            "effective_timing": "preserves_existing_basis",
            "scheduler_available": "false",
            "reason": "ai_disabled",
        },
    ):
        with pytest.raises(c.ContractError):
            c.validate("maintenance_schedule_impact", bad_sched_impact)
    for bad_stage in ("structural", "semantic", "unknown"):
        with pytest.raises(c.ContractError):
            c.validate("scan_report", {**report, "stage": bad_stage})
    with pytest.raises(c.ContractError):
        c.validate("scan_report", {**report, "captured": {"projects": 1}})

    finding = {
        "finding_id": u1,
        "job_id": u2,
        "kind": "backlink_index_repair",
        "origin": "deterministic",
        "project_id": u1,
        "document_id": u1,
        "version_id": u1,
        "page_path": "docs/index.html",
        "region_id": "sec-1",
        "target_set_id": None,
        "evidence": {"missing_edges": 1},
        "evidence_fingerprint": "fp-123",
        "rationale": "Reference index diverged from authored declarations.",
        "uncertainty": "low",
        "captured_config_revision": 1,
        "permissions_revision": 1,
        "proposal": {"action": "reindex_references", "version_id": u1},
        "status": "proposed",
        "approval_required": True,
        "reason": "index_divergence",
        "applied_ref": None,
        "revision": 1,
        "etag": '"finding-' + u1 + '-r1"',
        "created_at": "2026-11-08T00:00:00Z",
        "updated_at": "2026-11-08T00:00:00Z",
    }
    c.validate("finding_view", finding)
    c.validate("finding_page", {"items": [finding], "next_cursor": None})
    for bad in (
        {**finding, "origin": "semantic"},
        {**finding, "kind": "broken_reference"},
        {**finding, "status": "open"},
        {**finding, "private_path": "/secret"},
    ):
        with pytest.raises(c.ContractError):
            c.validate("finding_view", bad)


def test_task0905_retention_status_reconcile_and_audit_contracts():
    u1 = "11111111-1111-4111-8111-111111111111"
    status_ret = {
        "available": True,
        "auto_purge_enabled": False,
        "owner_confirmed": True,
        "confirmation_reason": "auto_purge_disabled",
        "config_revision": 2,
        "paused": False,
        "clock": {
            "paused": False,
            "last_observed_wall_at": "2026-11-23T00:00:00Z",
        },
        "active_job_id": None,
        "active_job_state": None,
        "last_run_job_id": None,
        "last_evaluated_at": "2026-11-23T00:00:00Z",
        "committed_retirements_pending": 0,
        "retirement_unavailable_count": 0,
        "protected_trees_count": 0,
        "categories": {
            "trash": "30d",
            "backups": "90d",
            "completed_job_detail": "90d",
            "diagnostic_data": "30d",
        },
    }
    c.validate("status_retention", status_ret)
    c.validate("retention_reconcile_clock_request", {"expected_config_revision": 2, "confirmed": True})
    for bad in (
        {"expected_config_revision": 2, "confirmed": False},
        {"expected_config_revision": 0, "confirmed": True},
        {"expected_config_revision": 2, "confirmed": True, "force": True},
    ):
        with pytest.raises(c.ContractError):
            c.validate("retention_reconcile_clock_request", bad)

    reconcile_result = {
        "reconciled": True,
        "was_paused": True,
        "config_revision": 2,
        "reconciled_at": "2026-11-23T00:00:00Z",
        "reconciled_by": u1,
        "clock_paused": False,
        "disposed_runs": 1,
        "operation_id": u1,
    }
    c.validate("retention_reconcile_clock_result", reconcile_result)
    for bad in (
        {k: v for k, v in reconcile_result.items() if k != "disposed_runs"},
        {**reconcile_result, "disposed_runs": -1},
        {**reconcile_result, "clock_paused": True},
        {**reconcile_result, "clock_reconciled": "2026-11-23T00:00:00Z"},
    ):
        with pytest.raises(c.ContractError):
            c.validate("retention_reconcile_clock_result", bad)

    entry = {
        "audit_id": "aud-1",
        "job_id": u1,
        "run_config_revision": 2,
        "category": "backups",
        "target_kind": "backup_set",
        "target_id": u1,
        "outcome": "protected",
        "reason": "last_verified_backup",
        "detail": {},
        "created_at": "2026-11-23T00:00:00Z",
    }
    c.validate("retention_audit_page", {"items": [entry], "next_cursor": None})
    with pytest.raises(c.ContractError):
        c.validate("retention_audit_entry", {**entry, "outcome": "deleted"})
    with pytest.raises(c.ContractError):
        c.validate("status_retention", {**status_ret, "host_path": "/private"})
