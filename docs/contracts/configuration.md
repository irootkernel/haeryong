# Configuration and policy contract

**Selected schema v1, documentation baseline 1.6.2; bounded production authority is implemented by TASK-002-05.** The selected machine field authority and strict executable fixtures are [tests/contracts](../../tests/contracts/README.md). One daemon-owned validated effective configuration is stored as a revisioned record. Human-readable import/export uses strict YAML; HTTP uses JSON. Repository/package files cannot override it. Reject unknown fields, duplicate keys, unsafe YAML tags and expansion features. Shared enums are in the [wire registry](schema-registry.md).

## Headless configuration amendment (TASK-015-02)

[TASK-015-02](../testing/trusted-ui-retirement.md) retires the five browser-only and `EPIC-017` Tailscale management exposure keys at SQLite schema revision `36`: `network.remote_enabled`, `network.external_base_url`, `network.allowed_origins`, `security.remember_device_default`, and `security.pairing_expiry_seconds`. They are removed from `internal/application/storage/defaults.json`, `tests/contracts/config-default.json`, and `internal/application/configuration/schema.json`, and any new plan or validation supplying them fails with `400 INVALID_REQUEST` and an exact JSON Pointer `field` + `reason`. Existing rev-35 profiles containing any of the five keys are migrated atomically into a new `config_revisions` row (preserving all other settings and carrying forward active owner `retention_policy_confirmations` & owner `actor` in the same transaction) and record a visible `config_migration_notice` surfaced in startup logs, `GET /api/v1/status` (`listener.migration_notices`), and `haeryong doctor` (`retired_keys_migrated`). `network.listener.port`, permanent historical origin-ledger reservations (`9271`, `9272-9273`, `origin-state/ledger.json`), `renderer_pool`/`renderer_mappings` conflict checks, and the Gul `shell_origins` registry remain preserved.

## Proposed initial configuration

Values below are proposed operational defaults to validate, not content-size limits. Haeryong is a personal developer tool: owner choices are remembered and reused, and ordinary work does not require repeated permission prompts.

```yaml
schema_version: "1.0"
network:
  listener:
    bind: "127.0.0.1"
    port: 9270
  remote_enabled: false
  external_base_url: null
  allowed_origins: ["http://127.0.0.1:9270"]
security:
  remember_device_default: true
  session_idle_seconds: null
  session_absolute_seconds: null
  pairing_expiry_seconds: 300
maintenance:
  schedule:
    mode: "manual"
    interval_seconds: null
    cron: null
    timezone: "Asia/Seoul"
  scope: "selected_projects"
  project_ids: []
  depth: "change_focused"
  missed_runs: "coalesce_one"
  max_concurrent_ai_jobs: 1
  max_provider_attempts_per_run: 20
  max_run_seconds: 1800
  auto_apply:
    backlink_index_repair: "auto"
    related_explanation: "propose"
    topic_assignment: "propose"
    freshness_assessment: "propose"
  content_generation: "propose"
retention:
  trash: "indefinite"
  backups: "indefinite"
  completed_job_detail: "indefinite"
  diagnostic_data: "indefinite"
  auto_purge_enabled: false
source:
  default_retention: "reference_only"
ai:
  enabled: false
projects: {}
```

Asia/Seoul is an initial display/schedule timezone, not timestamp storage. Retention values are indefinite or positive unit-bearing strings such as 30d; zero is invalid. Indefinite means no automatic expiry eligibility, while owner-confirmed manual purge remains possible. There are no Haeryong limits on HTML bytes, result-directory bytes, file/page count, directory depth or output size. Large input is streamed/staged, inventories are cursor-listed and the viewer loads selected pages/assets on demand. Actual disk, memory, filesystem, browser and provider constraints are reported for the affected operation; they are not converted into blanket package rejection rules.

## Listener, origin and remembered sessions

One loopback management listener serves the owner UI and API, default 127.0.0.1:9270. Private management HTTPS proxies to it. D-10 separately authorizes additional tailnet-only HTTPS renderer ports on the existing node name; start with the [same-daemon mapping experiment](../operations/deployment.md#approved-additional-port-renderer-experiment). This does not require a second management API, library or identity system. remote_enabled and external_base_url describe trusted ingress; selected renderer mappings are separate and must not be added to allowed_origins.

Validate local listener/upstream ports 1024..65535, with 9000..9999 preferred. External HTTPS origins accept ports 1..65535, including the implicit default 443. Other valid explicitly chosen ports receive a preference warning rather than an implicit ban. A collision fails visibly; no random fallback or listener takeover. The daemon bind remains loopback. An optional private proxy handles remote reachability and TLS.

Remote enablement requires a validated HTTPS external origin. A dedicated hostname is convenient but not required. The trusted UI/API base URLs reject embedded credentials, wildcard trust entries, arbitrary forwarded origins and unconfigured hosts. allowed_origins contains exact trusted browser origins; Host and Origin checks use the configured local/remote endpoints and validated proxy information. Renderer addresses belong to a separate delivery mapping and never become trusted UI/API origins merely by being reachable through the same listener. The first approved renderer candidate uses distinct private HTTPS ports with exact upstream mappings; any variable address is checked against its active version/delivery mapping. Choose unused ports after inspecting actual service impact, preserve unrelated routes and never enable Funnel/public exposure. A custom domain or wildcard certificate is not authorized by D-10. TASK-001-03 records trusted authentication/private ingress; TASK-001-04 records the actual renderer address, proxy, authority, revocation and safe reuse behavior. G-CONTRACT freezes the selected configuration shape only after those distinct closing checklists pass. No wildcard DNS/certificate, second API service or broad origin allowlist is required in advance. Listening on a port or possessing network access does not authenticate a caller.

An external base URL whose host equals the effective local management host is invalid at every acceptance point, because the request Host header carries no scheme and the two endpoints would be indistinguishable on the wire: the static validator rejects it against the configured listener host; configuration plan and commit compare it against the effective endpoint — the candidate's own listener port (its restart destination) without a CLI listener override, or the trusted actual runtime endpoint (`--port`) with one — so an older persisted plan that collides only under today's override fails commit with no revision, effects or restart; and product wiring refuses startup when it collides with the actually bound local endpoint, including externally modified persisted configuration. Recovery is an owner change of the external host or the listener/override, not a silent classification.

Remember device is on by default. A paired browser stores its revocable owner bearer in origin-scoped localStorage and reuses it after reload, new tab and browser restart while that storage remains available. Browser-cleared storage, private browsing or a changed origin may require pairing again; the application does not add a periodic reauthentication rule. A device can choose memory-only storage and pair again after that credential is lost. Owner/agent management bearers stay out of URLs, generated frames, logs and package content. Cookie authentication is not used for owner/agent management authority. A renderer-only scoped cookie or another content-delivery credential remains a candidate governed by the [authentication contract](authentication.md) and actual G-VIEW delivery evidence; it never carries management authority. That contract owns delivery renewal, termination and recreation. Ending or expiring delivery authority never proves that a staged upload was abandoned. Remote traffic uses HTTPS.

session_idle_seconds and session_absolute_seconds are null by default, meaning no automatic expiry before logout/revocation. A positive integer enables the chosen optional timeout. pairing_expiry_seconds is a positive lifetime for a pending one-time pairing request, independent of a remembered session's lifetime. First setup uses local bootstrap; an existing owner session can approve another device. All paired owner sessions have the same personal-library authority.

## Validation, enums and precedence

CLI startup selects a profile/data directory and listener settings through explicit validated configuration. Ephemeral overrides are shown in effective policy and cannot silently enable remote ingress. The DB is authoritative for ordinary policy; YAML is a snapshot. Import uses the same preview/commit validator as UI edits. There is no file-watcher/API race deciding the effective policy.

config_revision is the one effective configuration counter, exposed with the configuration resource's opaque ETag. Every committed effective library/project setting change advances it atomically with audit/outbox records. Jobs, assessments, findings and plans capture that counter; policy_revision is not a synonym. Each project also has permissions_revision, a distinct positive access generation initially 1. Changes to its selected roots, disclosure providers, retention permissions or permitted output destination advance that generation; presentation-only changes do not. Workflow credentials/jobs record the relevant project generations and captured scopes, and current policy is rechecked before new reads, submissions and application. A later expansion never enlarges an existing workflow. A validated listener/host change shows restart and reachability effects before owner confirmation, then uses a controlled restart with a recovery path. A previously collected provider accounting diagnostic does not prevent that restart when durable settlement and owned drain were positively verified. The daemon retains its first historical diagnostic until final stop; current/unknown cleanup and any unrelated joined endpoint, dependent, storage or output error still stop restart. Starting an OS service or configuring an external proxy may need local OS access; this is not a second Haeryong owner role.

Schedule mode is manual/interval/calendar. Manual has no active interval/cron. Interval requires interval_seconds and no cron; calendar requires a validated five-field cron plus IANA timezone and no interval_seconds. Proposed minimum interval is 60 seconds. Run once per unique scheduled instant, skip nonexistent local time, and do not duplicate a repeated wall time without an explicit defined policy. Missed runs use coalesce_one; a sleeping host does not invent completed checks.

Scope is selected_projects with explicit configured project_ids, or all_allowed_projects within the owner-approved workflow scope. Depth is change_focused, full_scope or deep_semantic. Full scope captures the permitted inventory, not a promise every item receives semantic analysis. Deep semantic still obeys budget/source bounds. CLI may accept hyphenated spelling but normalizes and reports the registry's underscore values.

The html_js_v1 profile supports normal HTML/JavaScript and ordinary browser capabilities. Host selection data is ordinary JSON without fixed field, string, enum or total-state maxima. Clients automatically stream large text/state into an immutable context_ref; finite control-message/chunk buffers do not impose a total input/output limit. API text, file inventories, notes and answers likewise use streamed objects/cursors where needed, rather than a hidden whole-body or render-envelope ceiling.

Backpressure, worker concurrency, recoverable idle timeouts and incremental disk use are implementation controls. They must not silently drop files, impose a total import deadline on a progressing transfer or count only a prefix as a completed directory. Expose progress, cancellation and resumable staging. Maintenance concurrency, attempt counts and run duration govern owner-configured automatic work/cost; they do not limit imported file size or truncate an AI-produced result. Provider context/output limits are reported as the selected provider's capability, with chunked inputs or explicit incomplete results where appropriate, not as a Haeryong storage limit.

## Automatic action semantics

| Setting | Disabled | Propose | Auto |
| --- | --- | --- | --- |
| backlink_index_repair | Report deterministic anomaly | Repair awaits explicit approval | Repair derived state with audit |
| related_explanation / topic_assignment | No semantic proposal of that category | Save evidence-backed suggestion | Apply reversible origin-labelled overlay |
| freshness_assessment | No semantic assessment of that category | Save candidate for approval | Publish scoped AI-labelled assessment with evidence and coverage |

Ordinary transactional edge/backlink consistency never depends on a scan setting. A relevant deterministic source-change observation within configured scope may set reassessment_required; it does not authorize an unconfigured provider call, publish an unapproved semantic finding or prove content outdated. Unapproved candidates remain findings and do not change applied freshness summaries.

content_generation is disabled/propose/draft. Disabled starts no maintenance generation. Propose stores a scope/reason/evidence finding for owner decision without creating a generation attempt. Draft may start generation within the captured approved source/provider/output scope and budget, and retains an unpublished candidate; it cannot publish it. Missing required authority or capability produces a visible blocked finding/job instead of automatic expansion. There is no maintenance auto-publish mode. Explicit owner generation/import is a separate operation. Automatic policy cannot write personal review or expand source disclosure or billing mode by itself. Auto freshness retains its configurable meaning, including scoped aligned assessments when policy permits them; it never implies owner Reviewed or global correctness.

The manual scan's existing dispatcher implements draft-mode children under the
captured policy and current stricter limits. Child settlement precedes parent
completion; no scheduler or automatic publication is added. Explicit owner
selected-finding generation and new-linked Retry are separate operations, including
when maintenance generation is disabled. A completed scan supplies provenance,
not a renewed automatic clock or attempt allowance. Current source/provider
authority still applies to every new request. An automatic admission refusal
remains inspectable without consuming an otherwise authorized explicit owner
Create. Workflow automatic generation requires the accepted issuer-selected
mutation project and generation action, restricted by the current workflow;
read-project unions and owner credentials cannot supply missing authority.

Project, source roots, provider and disclosure choices are selected once and reused within their configured scope. Routine source reads and already approved provider work do not trigger per-read approval. Project overrides can narrow scopes/budgets/action modes; a package or generated script cannot change owner settings. Managed workflow credentials carry only their configured publication/read/job scope and do not carry personal review or purge authority.

source.default_retention uses reference_only/selected_snapshot. A reference/digest is not retained bytes. Active job pins protect only permitted retained or execution-temporary objects that actually exist; they do not turn reference-only sources into permanent snapshots. If requested pinned/current bytes are unavailable, pause/fail or report unable_to_verify; explanation-only commentary cannot claim the requested source was checked. Execution-temporary capture is bounded to the job and cleaned once safe. Permanent selected snapshots follow the remembered owner retention choice.

## Remembered project settings and source mapping

The effective configuration contains a projects map keyed by existing project_id. An absent project override inherits the library defaults; it does not register an external source or permit provider disclosure. The stable owner Unfiled project used by ordinary import is a normal configurable project, initially without source/disclosure selection. Its name, source/provider choices and other project settings use the same owner configuration flow; v1 adds no document-move operation. Import association is separate client/profile/workflow context, normalized into explicit request IDs as described in [CLI](cli.md) and [package](package.md); a folder name, hash or imported path never creates a source mapping.

| Project setting | Shape and meaning |
| --- | --- |
| name / lifecycle | Project display name and project.lifecycle active/archived, edited through the same project-scoped configuration plan. Categorization has no document/source cascade. |
| source_mode_default | pinned or current; default pinned. Historical source intent stays pinned unless an explicit request selects another exact target. The registry selects the latest actually captured target for the same requested selection and exposes captured_at; an import declaration alone is no capture. No capture means not_assessed. Reading a list starts neither AI nor a source/branch lookup. |
| provider_id | Nullable configured provider identity used as the default for a new operation. Changing it does not copy credentials or silently change billing. Each source's permitted provider_ids must still include the selected provider before submission. |
| output_destination | Nullable owner-selected path on the service host for generated results. Validate and canonicalize the destination during the ordinary configuration plan; this does not expose a generic browser filesystem API or permit overwriting unrelated source files. |
| sources | Array of explicitly registered source selections. Each entry has source_id, kind (the source_mapping.kind enum: git or files), canonical host root_path, nullable repo_id (required for Git), retention_mode reference_only or selected_snapshot, and provider_ids. Captured files use source.kind snapshot; Git committed captures use git, while an explicit working-copy snapshot uses snapshot. An empty provider_ids list permits owner source viewing within the selected root but no provider disclosure. Preserve stable logical source/repository identity when explicitly remapping a moved checkout. |
| post_work_scan_enabled | Boolean, default false. A remembered selected-project workflow with this enabled automatically derives scan.request within that project and existing source/provider/budget bounds; it does not select all projects or authorize new disclosure. |
| maintenance | Optional overrides of the existing schedule/scope/depth/budget/action fields. Overrides may narrow the selected workflow; expansion uses the ordinary impact plan and affects only newly captured work. Persisted `projects.<id>.maintenance.schedule` is an object when overridden and omitted when inheriting the library schedule; submitting `schedule: null` in a project or library configuration plan deletes the project's `schedule` override key so the project returns to library schedule inheritance while preserving sibling project settings. No artifact byte/count/depth knob is introduced. |

The owner can select a local directory through the native chooser or configure a known service-host path through owner settings/CLI. The plan validates the selected location and shows source/disclosure/output effects once; subsequent unchanged reads reuse the choice. GET /projects/{id}/sources exposes source identities and availability to its scoped reader without host paths. GET /configuration may show configured paths only to the owner in the settings context, with all secrets redacted. A model-authored path, content-delivery credential or scoped source-view response cannot register or broaden these settings.

POST /configuration/plans accepts {scope, expected_config_revision, changes}. scope is {kind:library} or {kind:project, project_id}; project scope applies changes to that project's settings only. Omitted fields are unchanged, explicit arrays replace the selected array and null clears only nullable settings (including `projects.<id>.maintenance.schedule: null` as the reset-to-inherit patch operation, which removes the persisted project `schedule` key during merge; root `/maintenance/schedule: null` is invalid). Nested objects merge specified known fields, except that changing `schedule.mode` clears inherited opposite-mode fields (`interval_seconds` vs `cron`) while still rejecting explicit conflicting fields in the same request. Reject unknown fields, unregistered project IDs (in `projects`, root `maintenance.project_ids` and project `maintenance.project_ids`, while keeping empty `project_ids: []` valid) and invalid combinations without changing effective policy. The plan response returns the normalized changes, base config_revision, affected permissions_revision values and impact. Commit uses the existing configuration-plan route and atomic revision/precondition rules.

A remembered workflow stores a server-allocated workflow_binding_id and stable principal_id, independent of its current project/action choices and revocable credential. Credential issuance/rotation and revocation use the owner-authenticated local CLI/IPC route represented by auth grant create/revoke; a trusted workflow launcher may invoke it automatically. No remote issuance endpoint or per-invocation manual grant ceremony is required. Reusing that explicit binding preserves the principal and receipt namespace; a new remembered workflow allocates a new binding. Never derive identity from a hash of a scope/project set. Each issuance snapshots only the requested actions within current remembered selections and project access generations; changing a binding cannot widen an already issued credential. The workflow defaults to its selected project and cannot fall back to owner Unfiled or all projects without current authority. Persistent project/document choices and each operation's captured base follow the [package binding table](package.md#remembered-association-and-operation-base). The derived credential cannot add personal review, session management or purge rights, and does not restrict the external agent's other OS tools.

## Configuration plan and commit

1. Read config_revision and individual ETag.
2. Submit proposed changes for a validated plan with diff, affected jobs, retention candidates and exact current revision.
3. Show consequential effects such as remote exposure, expanded disclosure, billing-mode change, retention reduction or purge enablement, and ask the owner to confirm the intended changes in the normal UI/CLI flow.
4. Commit the exact unexpired plan with its plan_id, expected revision and confirmed: true. A plan describes the change; it is not a credential or a second authority tier. One plan is the natural idempotent commit identity and produces one retained result.
5. Recompute critical eligibility under the current owner session and configuration, atomically save config revision/audit/outbox, then report immediate, next-job or controlled-restart effects.

Current authentication checks precede replay of a committed plan; identical replay returns its safe original outcome before treating the old config revision as a new stale write. Changed plan input or a new stale plan conflicts. A paired owner can manage these settings locally or remotely. No separate administrative grant, per-plan capability or mandatory reauthentication ceremony is added.

Running jobs retain captured policy for audit and obey newly stricter current rules before new provider calls and result application. Later expansion never widens a captured run. Cancellation and revocation take precedence. These checks reuse configured choices without prompting for every read or attempt. Invalid changes leave the previous configuration effective.

## Retention and recovery

A retention period determines automatic eligibility. Auto purge is enabled through its normal impact plan; that owner-confirmed policy permits the daemon to execute subsequent eligible runs without a new per-run confirmation. The dedicated lifecycle job purges only eligible trash, never active content because an AI calls it outdated. Manual purge uses its own owner-confirmed exact plan. Preserve shared objects, job/staging/copy pins, unknown attempts/receipts, required recovery facts and published provenance.

Completed job-detail cleanup cannot remove saved answers/citations, personal review history, rejection decisions or minimal receipts needed to reconcile a mutation. Diagnostic cleanup cannot substitute for source redaction. Precise disposable-detail/audit minima are finalized with recovery evidence, not silently inherited from one generic log duration.

Backup retention applies to whole coherent sets and is separate from live document/source retention and portable export. Never expire the last complete set merely because an incomplete replacement exists. Coherence, checksums and verified restoration are the baseline; encryption is an optional owner setting. Follow [backup recovery](../operations/backup-recovery.md) and the CLI export contract for snapshot and integrity semantics.

Restore creates new runtime/auth/stream generations, invalidates restored sessions and workflow credentials, and pauses scheduled AI, timed purge and remote exposure for recovery reconciliation. The owner pairs once, reviews recovery status and re-enables the desired remembered configuration. `ProtectRestoredDatabase` resets both root `maintenance.schedule` and any per-project `projects.<id>.maintenance.schedule` overrides to explicit `mode: "manual"` (`cron: null`, `interval_seconds: null`) and resets persisted `maintenance_schedules` rows (`mode: "manual"`, `next_due_at: ""`, `unchecked_reason: "restored_paused"`). Because restored project overrides become explicit manual overrides, after the owner reviews the recovery hold and re-enables the library schedule, previously overridden projects remain in `manual` mode until the owner individually re-enables each project schedule or resets it to library inheritance (`schedule: null`). While an unreviewed `RecoveryHold` is active, `GET /api/v1/status` reports `scheduler: {available: true, paused: true, reason: "recovery_hold_pending_review", next_due_at: null, ...}` when `ai.enabled: true` and the scheduler is wired; under `ai.enabled: false`, `scheduler` is instead masked by `{available: false, paused: false, reason: "ai_disabled", last_checked_at: null, next_due_at: null, schedules: [], recent_coalesced: [], unchecked_windows: []}` (with zero SQLite scheduler queries) while `retention` continues to surface `paused: true, pause_reason: "recovery_hold_pending_review"` (`internal/application/retention/eligibility.go`). No scheduled scan is admitted while an unreviewed hold or AI-OFF state is active. Reconcile potentially newer external work before restarting jobs; an old backup's queued state does not prove a provider call never occurred.

## Current authority and runtime effects (TASK-002-05)

The production API/CLI share `internal/application/configuration` and the selected machine config definition. Strict JSON/YAML decode preserves integer semantics; fractional/exponent lexemes are not accepted as integers. Implicit standard YAML values are allowed, while explicit tags, anchors/aliases/merges, duplicate/unknown fields and multiple documents are rejected. Timezone Local is host-dependent and invalid; UTC and valid IANA zones remain accepted.

A plan is based on one captured current configuration revision; both initial and final serialized checks must match the requested revision. Path canonicalization happens outside the writer, with that captured revision rechecked before saving the plan. Natural commit and an optional canonical UUID alias retain one principal-wide original result; a supplied empty key is invalid, while absent optional keys remain valid. Current owner authority is checked under the authorizing policy immediately before the atomic switch. If the new optional session expiry expires that owner, the settings/receipts/outbox remain committed and the response/future requests use the new expiry. A fresh authorized owner device can read the original result without another commit.

TASK-003-03 adds optional `network.renderer_pool: {base_port, count}` with
defaults 9281/8 for both new and existing libraries. The range must fit the
non-privileged port space and exclude the management listener, configured
renderer-mapping upstreams and frozen fixture ports 9272–9273. Configuration
plans report its controlled-restart effect. Existing per-user tuple/origin
reservations remain sticky when the pool changes; expansion provides addresses
for new reservations rather than releasing or reassigning old ones. The actual
management port is excluded even under an ephemeral CLI listener override.
This is renderer address capacity, not a package/version admission limit;
imports and ordinary authenticated queries remain usable when it is exhausted.

Remember-device defaults and session/pairing expiry use DB-current policy. The trusted connect shell receives only the remember-default boolean; existing explicit storage choices remain unchanged. Listener/Host/Origin changes advertise controlled restart and use the same daemon/profile/library, with drained handlers/storage before lock release. Explicit local `--port` is shown as an ephemeral recovery override; no random port fallback or external ingress change is performed. Provider, scheduler, full backup/restore and future workflow-grant issuance remain explicitly unavailable. Source-path validation stores selected policy only; it does not read/disclose source bytes or invoke a provider. [Current evidence](../testing/query-cli-configuration.md) records the actual scope and limits.

## Project registration and source observation (TASK-004-01)

Additive delivery: owner POST /projects registers `{name}` with replay-stable
identity and returns the shared project projection, including its ETag. It does
not approve a host root or disclosure. Source editing uses the existing
project-scoped configuration plan/commit, base revision, impact preview and
confirmation rules. No configuration schema field/version changes are needed:
project sources, retention_mode, provider_ids and source_mode_default already
exist. `features.source_verification` is a capability response flag, not a new
configuration option; absent/false disables the UI action.

S09 displays logical source identities and recorded last_observed_* facts without
host paths. Registration and configuration intents survive route/runtime remounts
in the controller-owned store. Unknown outcomes reconcile their original receipt;
a stale plan is shown for reconciliation rather than silently recommitted.
Cancelling a preview discards only the originating flow's preview intent, and
cannot cancel an in-flight commit. Source changes advance project permissions
and emit source.scope_changed (resource source / project_id, nil body) together
with project.updated (resource project / project_id, nil body) via the existing
outbox. The owner receives the scope event while the project remains visible;
scoped source-event masking is unchanged. Public notifications omit stored
bodies and clients refetch the authorized project/source view.

## Restore reconciliation (TASK-005-05)

A pending restore hold retains original and known-current choices, installs a validated
safe loopback/manual/no-timed-purge configuration and blocks normal configuration commits.
The exclusive owner-authenticated `restore review` path supplies the exact hold identity
and choices through the existing validator/plan/commit; configuration and hold release
commit atomically. Only listed same-intent purge jobs are reconciled under current guards;
other old jobs remain held. Reviewing settings does not implement future ingress,
scheduler or provider workflows. At `TASK-005-05`, `retention.backups` was
originally enforced opportunistically after successful complete backup creation
(indefinite kept all, and whole-set deletion checked active verify/restore
ownership and a current verified fallback); `TASK-009-05` subsequently removed
opportunistic backup pruning from `ProcessCopy` so all backup retirement runs
exclusively through the dedicated daemon-owned retention lifecycle coordinator.

## Source defaults owner flow (TASK-006-02 implementation)

The normal shared Sources settings editor now submits source_mode_default and
nullable provider_id together with the existing complete source array through
configurationView/Plan/Commit. Server normalization is shown in the preview;
changing a non-null default provider requires the explicit visible impact
confirmation. Null clears the remembered default. This selection does not add
the provider to any source's provider_ids, copy credentials or change billing.
Cancel/stale/reentry/receipt recovery retain the existing revisioned behavior.
The browser and actual native App use the same flow and narrow existing named
configuration facade, without a new native filesystem or source-control API.

Source/disclosure expansion and a non-null default-provider change have
distinct preview reasons, combined into one confirmation when both apply.
Provider-only or provider-plus-source-narrowing changes do not claim source
expansion or an unchanged allow list. The preview shows the proposed source
mode and, when the provider changes, the old and new default provider, including
null. An initial configuration read failure hides editable defaults and offers the ordinary
Retry; it does not fabricate an editable configuration. Actual loaded drafts
and retained plan/commit identities keep their existing recovery behavior.

## Provider transport status (TASK-006-03 implementation)

The provider transport uses the existing logical provider/source disclosure
choices. No provider credential, binary path or new policy field is added to
schema-v1 effective configuration. An optional absolute --provider-binary on
local daemon startup selects an already installed verified executable only.
The normal Settings/AI screen reads the same owner provider status as CLI and
native clients. It does not expose login/account/billing mutation controls.

Service health reports transport_available separately from nullable current
availability and supplies status_url=/api/v1/providers. Pending generation and
question admission remain unavailable. Current native authentication/usage and
permission limitations are reported without modifying remembered source or
provider settings, inferring entitlement from catalog entries, or overriding
owner model/effort defaults. Existing current-policy and restore-hold fences
still govern every job payload and dispatch.

## Controlled private ingress (TASK-007-01)

The supported browser construction uses the configured HTTPS management origin
and distinct HTTPS renderer origins on the same hostname, each forwarded to its
own content-only `http://127.0.0.1:PORT` upstream. Configure
`network.renderer_mappings` entries with `version_id`, `origin`, `upstream` and
`reassignable: false`. One mapping per version, external origin and upstream is
required. Normalized URL origins compare case-insensitively by hostname, omit
default ports and normalize numeric ports; equivalent spellings cannot allocate
an origin twice. Management and content origins/Host authorities must remain
distinct, including under an explicit runtime listener override. Other HTTPS
host constructions remain unavailable for rendering rather than falling back to
local addresses. Configuration validation alone does not prove proxy reachability.

External origins and sticky loopback tuple reservations survive delivery close,
restart, mapping removal and pool changes. A remote-first Open claims its exact
configured upstream even when it is outside the current pool. A prior local
reservation for the same version must match that upstream. A fresh local-first
Open uses the dynamic pool outside all mapping upstreams; it does not claim a
configured remote mapping. Discover its actual sticky port through authenticated
local Open, close that ephemeral session, then map the returned port and shift or
expand the pool in the same plan as described in the
[setup runbook](../operations/deployment.md#current-controlled-private-browser-setup-task-007-01). Previously owned
origins/upstreams cannot be transferred to another version or library; a conflict
requires an unused mapping or pool expansion, never reassignment. Existing
seven-field origin-ledger records remain readable; permanent external-origin
aliases are an additive field, without a SQLite schema change.

Every new configuration plan includes `impact.exposure`: `changed`, `before`,
`after`, `private_proxy_action` and `proxy_configuration_changed_by_commit: false`.
Each snapshot contains `remote_enabled`, nullable `management_origin`,
`configured_local_endpoint`, `local_forwarding_endpoint` and sorted
`renderer_mappings` tuples. The forwarding endpoint includes an actual ephemeral
listener override separately from persisted intent. Apply requires the existing
explicit owner confirmation. A still-fresh pre-upgrade exposure-changing plan
without that preview must be replanned; completed natural/alias receipt replay
and non-exposure plans retain their existing semantics. Commit never executes
Tailscale or installs a certificate. Inspect, apply, verify and remove private
proxy routes separately under owner authority; preserve unrelated routes.

See [private ingress evidence](../testing/private-ingress.md) for executed scope
and the distinction between same-host web proof and physical-device qualification.

## Implemented freshness policy (TASK-008-03)

The existing `maintenance.auto_apply.freshness_assessment` policy selects the
freshness-only producer: `disabled` admits no freshness model work, `propose`
keeps a finding without publishing assessments, and `auto` publishes validated
exact-target contributions. It does not authorize content publication or source
edits. The captured policy and current effective project/library policy are
restricted together at admission and application; later relaxation cannot widen
an accepted run. Current provider/source permission and lifecycle fences still
apply to saved-result continuation. No new owner setting or author metadata is
required for ordinary imports.

## Task04 relation/topic policy application

The existing per-category disabled/propose/auto matrix now connects to separate
relation/topic effect repositories. Both captured and current library/project
restrictions apply before creating or reusing an effect. Relaxation cannot widen
an accepted run. Current owner-state/lifecycle/source guards still apply to reuse.
Shared Settings/Maintenance uses the existing revisioned impact plan and explicit
confirmation; conflicts preserve local inputs. Content remains disabled/propose/
draft without automatic publication; finding-to-draft production remains Task06.
No new setting, disclosure grant or scheduling engine is introduced.

## Task05 explicit owner application

Manual decisions retain the captured category policy and compare it with the
current effective policy. A disabled category refuses application; broadening
policy does not widen retained evidence or the captured target. Topic pin/reject
and durable Undo decisions remain independent owner constraints, consulted by
automatic producers and manual current-revision application. Reassessment is
new explicit scope/source work, not a force or Review bypass.

## Scheduled configuration and policy controls (TASK-009-01)

`TASK-009-01` completes validated scheduling, action-policy and retention
configuration across HTTP, CLI, shared browser and native Wails clients at the
existing SQLite schema revision (no schema migration):

- **Schedule merge, override and reset-to-inherit (`EEP-T01-01`):** Library and
  per-project `schedule` validate `manual`, `interval` (`interval_seconds >= 60`)
  and `calendar` (5-field `cron` plus valid IANA `timezone`, rejecting `Local`).
  Changing `schedule.mode` clears inherited opposite-mode fields during merge
  without requiring `null` for the old mode's field, while explicit conflicting
  fields in the same request fail with `400 INVALID_REQUEST`. Submitting
  `projects.<id>.maintenance.schedule: null` in a project or library plan
  deletes the project's `schedule` key on merge so persisted configuration omits
  `projects.<id>.maintenance.schedule` and dynamically inherits library schedule
  updates without creating empty project/maintenance maps or disturbing sibling
  project overrides. Unrelated project edits never freeze a copy of the library
  schedule onto the project.
- **Registered project validation and honest scheduler status:** Both `Plan` and
  `Commit` verify that every project ID referenced in `projects`,
  `maintenance.project_ids` and `projects.<id>.maintenance.project_ids` is a
  registered project; an empty `selected_projects` list (`[]`) remains valid and
  leaves manual scans usable. While the background scheduler engine (`TASK-009-02`)
  is not yet enabled, `GET /api/v1/status` reports
  `scheduler: {available: false, reason: "feature_not_ready"}`, and configuration
  plans populate `impact.maintenance_schedule`
  (`effective_timing: "saved_inactive_until_scheduler_enabled"`,
  `scheduler_available: false`, `reason: "feature_not_ready"`) and
  `impact.maintenance_policy` (`effective_timing: "next_job_or_phase_boundary"`).
- **Retention duration vs `auto_purge_enabled` separation:** Retention durations
  (`trash`, `backups`, `completed_job_detail`, `diagnostic_data`) require
  `indefinite` or positive integer units (`[1-9][0-9]*[smhdw]`), rejecting `0`,
  `0s`, `0d`, negative or unitless values. Plans populate `impact.retention`
  (`effective_timing: "next_eligible_lifecycle_check"`, `auto_purge_enabled`,
  `duration_reduced`, `purge_enablement_changed` and informational nullable
  `last_verified_backup_at` excluded from commit staleness) and require explicit
  confirmation when reducing a duration or enabling `auto_purge_enabled`.
  Historically at `TASK-009-01`, opportunistic backup pruning (`retainBackups`)
  checked both `retention.backups` and `retention.auto_purge_enabled`, never
  deleting completed backup sets while `auto_purge_enabled` was `false`;
  `TASK-009-05` removed opportunistic backup pruning from `ProcessCopy`,
  executing backup expiration exclusively through the dedicated daemon-owned
  retention coordinator. Retention settings remain independent of
  `network.remote_enabled`, and package/supplied metadata cannot modify
  configuration. See [scheduled configuration evidence](../testing/scheduled-configuration.md).

## Per-run AI budgets and uncertain-outcome accounting (TASK-009-03)

`TASK-009-03` binds the configured `max_concurrent_ai_jobs`,
`max_provider_attempts_per_run`, and `max_run_seconds` limits (library defaults
and stricter per-project overrides) to runtime scan and provider execution
without changing the configuration schema or SQLite schema revision 28:

- **Stricter captured-vs-current numeric bounds:** `ResolveCurrentNumericBounds`
  and `EffectiveScanNumericBounds` (`internal/application/storage/scan_budget.go`)
  resolve the stricter positive integer (`StricterPositiveInt`, with defaults
  `max_concurrent_ai_jobs = 1`, `max_provider_attempts_per_run = 20`,
  `max_run_seconds = 1800`) across the scan's captured policy snapshot, the
  current library configuration, and every eligible captured project's current
  configuration (`CapturedScanProjectIDs`). Lowering a numeric budget takes
  effect immediately at the next admission, `beforeSend`, `PollScanDeadlines`,
  or `Apply` check; raising a budget in live configuration never widens an
  already-captured scan run's effective ceiling.
- **Honest unknown usage and non-fallback stops:** When subscription quota/usage
  telemetry is not supplied by the host provider (`ordinary_usage_allowed: null`),
  `GET /api/v1/providers` reports `state: "quota_unavailable", reason: "quota_unknown"`
  and `GET /api/v1/jobs/{id}/maintenance-report` keeps `usage: null` and
  `snapshot_basis.metric_known.usage: false` (rendered in Korean as
  `연결은 확인했으나 사용량 정보가 없습니다` / `관측 사용량: 확인되지 않음`, never `0`, `100%`, or
  `무제한`). Pre-send `auth_required` and `provider_rate_limited` pause the child
  and parent scan (`may_have_dispatched = 0`) so the owner can re-authenticate
  and resume, whereas `quota_exhausted`, `provider_budget_exhausted`,
  `usage_not_allowed`, `provider_attempt_budget_exhausted`, and
  `run_budget_exhausted` stop remaining semantic AI admissions and complete the
  scan with `semantic.complete = false` and the specific stop reason preserved,
  with zero API-key, account, or billing fallback. See
  [scan AI budget evidence](../testing/scan-ai-budgets.md).


## Confirmed retention execution binding (TASK-009-05)

`TASK-009-05` binds ordinary owner configuration commits at SQLite schema
revision 29 to durable retention authorization without adding a second
authority tier:

- `configuration.Service.Commit` atomically records
  `retention_policy_confirmations(config_revision, plan_id, owner_principal_id, confirmed_at)`
  in the same writer transaction as `SetConfiguration` and `CompleteOperation`.
  When `retention.auto_purge_enabled` transitions `false -> true`, it
  re-baselines `retention_state.last_observed_wall_at` to the current UTC wall
  clock so prior idle time does not cause a false-positive clock-jump pause.
- Automatic retention executes only when `RecoveryHold` is absent or reviewed,
  the latest `config_revisions.actor` matches `auth_owner.principal_id`, a
  matching `retention_policy_confirmations` row exists, and
  `retention.auto_purge_enabled` is `true`. Unconfirmed or out-of-band revisions
  fail closed (`owner_confirmation_required`).
- Every destructive retention step rechecks live confirmed configuration,
  active sweep generation/cancellation, and wall/monotonic clock continuity
  inside its own writer transaction so disabling `auto_purge_enabled`,
  switching a category to `indefinite`, or lengthening a duration mid-run takes
  effect immediately (`category_indefinite` / `duration_lengthened_ineligible`).
  In-memory `(prevWall, prevMono)` baselines advance only after a normal
  non-anomaly transaction commits (never on anomaly detection, rollback, or
  receipt replay). Because Go's monotonic clock on host OSes can exclude host
  suspend/sleep duration, a host suspend/resume longer than the `15m` forward
  tolerance can conservatively appear as a forward wall-clock jump and pause
  automatic retention (`clock_anomaly_paused = 1`) until the owner explicitly
  verifies the host clock and confirms `POST /api/v1/retention/reconcile-clock`.
  See [retention execution evidence](../testing/retention-execution.md).

## Optional AI subsystem toggle (Owner amendment 2026-11-26)

Under the [2026-11-26 owner amendment](../decisions.md#owner-amendment-2026-11-26-release-first-planreport-viewer-baseline-and-default-ai-off),
schema-v1 configuration adds an optional top-level `ai` object without changing
SQLite schema revision `29` or removing persisted AI records:

- **Schema and legacy compatibility (`$defs.config.properties.ai`):** Closed
  object `{enabled: boolean}` (`additionalProperties: false`), defaulting to
  `{"enabled": false}` in `internal/application/storage/defaults.json` and
  `tests/contracts/config-default.json`. Existing/legacy configurations that
  omit `ai` remain valid in strict JSON and YAML and resolve to
  `AIEnabled(cfg) == false` without storage migration. `ai` is library-scoped
  only (not a per-project override). Submitting an empty patch `{ai: {}}`
  preserves the current `ai.enabled` value when `ai` is already present, while
  merging `{ai: {}}` onto a legacy configuration omitting `ai` fails
  validation (`400 INVALID_REQUEST`, `/ai/enabled`).
- **Toggle detection, confirmation and restart (`aiChanged`):**
  `configuration.Service.Plan` evaluates `aiChanged := AIEnabled(old) != AIEnabled(next)`.
  Committing explicit `ai.enabled: false` onto a legacy omitted configuration
  yields `aiChanged == false` and requires neither confirmation nor a daemon
  restart from AI. Toggling `ai.enabled` (`false -> true` or `true -> false`)
  sets `impact.controlled_restart_required: true` and
  `impact.requires_confirmation: true`.
- **Plan impact projections (`impact.ai` and `impact.maintenance_schedule`):**
  Every configuration plan populates `impact.ai: {enabled: boolean, changed: boolean}`
  (where `enabled` is `AIEnabled(next)`). `impact.maintenance_schedule` uses the
  closed two-branch `oneOf` shape (`tests/contracts/schema.json`):
  - When `AIEnabled(next) == false`, it projects
    `{effective_timing, scheduler_available: false, reason: "ai_disabled"}` even
    if runtime `SchedulerAvailable` is true.
  - When `AIEnabled(next) == true` and (`!runtimeAIEnabled || runtimeSchedulerAvailable`),
    it projects `{effective_timing, scheduler_available: true, reason: null}`
    (reflecting post-restart availability on `false -> true`).
  - When `AIEnabled(next) == true`, `runtimeAIEnabled == true`, and
    `!runtimeSchedulerAvailable`, it projects
    `{effective_timing, scheduler_available: false, reason: "feature_not_ready"}`.
- **`GET /api/v1/status` fail-closed precedence (`provider` and `scheduler`):**
  In `internal/adapters/http/configuration/handler.go` and
  `internal/application/configuration/service.go`:
  - When runtime `AIEnabled == false`, `status.provider` always reports
    `{enabled: false, available: false, reason: "ai_disabled", generation_available: false, question_available: false}`
    and `status.scheduler` always reports
    `{available: false, paused: false, reason: "ai_disabled", last_checked_at: null, next_due_at: null, schedules: [], recent_coalesced: [], unchecked_windows: []}`
    with zero host provider probes and zero SQLite scheduler queries—even if
    internal transport/generation/question/scheduler flags are set or an
    unreviewed `RecoveryHold` is active (`status.retention` continues to expose
    `paused: true, pause_reason: "recovery_hold_pending_review"`).
  - When runtime `AIEnabled == true` without wired transport or scheduler,
    `status.provider` reports
    `{enabled: true, available: false, reason: "feature_not_ready", generation_available: false, question_available: false}`
    and `status.scheduler` reports
    `{available: false, paused: false, reason: "feature_not_ready", ...}`
    (zero SQLite scheduler queries).
  - When runtime `AIEnabled == true` with wired transport, `status.provider`
    reports `{enabled: true, transport_available: true, available: null, reason: "status_not_observed", status_url: "/api/v1/providers", generation_available, question_available}`
    without probing host Codex; when `SchedulerAvailable == true`,
    `status.scheduler` delegates to SQLite and exposes
    `{available: true, paused, reason: "recovery_hold_pending_review" | null, ...}`.

## External renderer shell origins (TASK-014-03)

`/shell_origins` is an optional library-level array, with an effective default
of `[]`. Each closed entry requires `origin`, `scope` and
`reader_route_template`. A local origin is HTTP on `127.0.0.1` with an explicit
port. A remote origin is non-loopback HTTPS. The validator rejects userinfo,
wildcards, paths, queries and fragments in origins and duplicate normalized
origins. A Reader template is a same-origin absolute path with exactly one
`{version_id}` segment and at most one `{document_id}` segment. Encoded
separators, ambiguous paths and dot segments are refused.

Use Haeryong's local configuration Plan and Commit on the CLI or trusted local
web shell. The preview includes normalized `impact.shell_origins.before` and
`after`. The cockpit socket and remote management ingress refuse a registry
change before plan admission, before commit or receipt aliasing, at keyed
plan replay and at operation outcome lookup. A plan that includes a registry
change together with ordinary settings is refused in full. Ordinary settings
retain the existing authority and receipt paths. Conflicts with configured and
effective management endpoints (including a CLI port override), the Companion,
the renderer pool, mappings and permanent ledger ownership are checked against
the candidate configuration.

## Single-port configurable listener, Tailscale ON/OFF, and legacy origin reservation (TASK-017-01)

Under the [2026-12-16 owner amendment](../decisions.md#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign),
schema-v1 effective configuration supports configurable single-port local +
Tailscale delivery while preserving backward compatibility with legacy profiles
and permanently protecting historical renderer origins:

- **Single configurable listening port:** `network.listener.port` remains
  configurable across non-privileged TCP ports `1024..65535` (default `9270`,
  `9000..9999` preferred) and serves local (`http://127.0.0.1:<port>`) and
  Tailscale HTTPS (`https://<host>.ts.net:<port>`) traffic for management UI/API,
  published `/r/` rendering, and unpublished `/rd/` draft preview.
- **Tailscale ON/OFF, origin validation/normalization, port alignment, and
  automatic `allowed_origins` reconciliation:** Toggling `network.remote_enabled`
  (with validated HTTPS `network.external_base_url`) or updating
  `network.listener.port` automatically reconciles `network.allowed_origins` to
  `[http://127.0.0.1:<port>]` when `remote_enabled` is `false` or
  `[http://127.0.0.1:<port>, <normalized_external_base_url>]` when
  `remote_enabled` is `true` **before** impact preview (`POST /api/v1/configuration/plans`)
  and revalidates the reconciled set at commit (`POST /api/v1/configuration/plans/{id}/commit`).
  Owners no longer need manual duplicate `allowed_origins` edits; explicit foreign
  or wildcard origins remain rejected. `external_base_url` validation strictly
  rejects whitespace, control characters, and non-LDH hostname characters (e.g.,
  `https://mac bad.tailnet.ts.net:9443`), and normalizes valid origins (lowercase
  host, canonical port form). For new or modified single-port Tailscale
  configurations (`remote_enabled: true`), the `external_base_url` port MUST
  match `network.listener.port`; legacy `:443` + `:9270` profiles and profiles
  carrying legacy `network.renderer_mappings` remain explicitly admitted for
  safe opening and migration.
- **Legacy profile acceptance:** Existing profiles carrying legacy
  `network.renderer_mappings`, `network.renderer_pool`, external `:443` + `:9270`
  origins, stale mappings, open uncommitted plans, or restored profiles remain
  valid and open without startup failure or data loss. New single-port deliveries
  require neither `renderer_mappings` nor `renderer_pool` port bindings.
- **Permanent reservation of frozen Companion and historical renderer
  origins/ports:** Frozen local Companion port `9271` (`http://127.0.0.1:9271`,
  ensuring `'self'` never collides with the local-Companion-only
  `frame-ancestors` origin), frozen legacy fixture ports `9272..9273`, and all
  loopback/HTTPS origins previously recorded in `origin-state/ledger.json` are
  permanently reserved and prohibited from reuse as `network.listener.port`,
  `--port` overrides, `network.external_base_url` (`9272..9273` and ledger
  HTTPS origins), LaunchAgent overrides, configuration plans/commits (rechecked
  against current ledger at commit time), or restored profiles so no management
  endpoint inherits legacy authored browser storage, Service Workers, or
  Companion framing privileges. If `origin-state/ledger.json` is missing when
  historical reservations are expected or fails integrity/profile matching,
  startup and plan validation fail closed against unsafe reuse and guide the
  owner to recover the ledger or select an unreserved alternate non-privileged
  port.
- **Field-level `config plan` validation errors:** Invalid, conflicting, or
  permanently reserved ports and malformed Tailscale `external_base_url` endpoints
  fail with `400 INVALID_REQUEST` carrying exact JSON Pointer `error.details.field`
  (e.g., `/network/listener/port`, `/network/external_base_url`,
  `/network/renderer_pool`, `/network/allowed_origins`) and concrete non-sensitive
  `error.details.reason` consistently across HTTP and CLI.

## Owner personas (TASK-012-03)

Personas live inside the existing validated, revisioned effective configuration
(`config_revisions`) so edits reuse `configuration.Service.Plan`/`Commit`,
`expected_config_revision` stale-edit conflicts, strict JSON/YAML decode, and
atomic backup/restore snapshots without adding a second configuration store.

- Optional root `personas`: `{default_persona_id, items: {<persona_id>: {name, instructions, driver, model, effort}}}`.
  `persona_id` matches `^[a-z][a-z0-9_-]{0,63}$`; `name` and `instructions` are
  non-blank strings; `driver`, `model`, and `effort` are optional nullable
  strings (`driver` matches `^[a-z][a-z0-9-]{0,63}$`).
- Optional project keys `projects.<id>.persona_ids` (unique existing IDs) and
  `projects.<id>.default_persona_id` (nullable; when set, must appear in that
  project's `persona_ids`).
- Deleting a persona uses `personas.items.<id>: null` in a plan and fails
  validation if still referenced by `personas.default_persona_id` or any project
  `persona_ids` / `default_persona_id`.
- `config-default.json` and `internal/application/storage/defaults.json` omit
  `personas` and remain byte-identical.
- Resolution precedence: explicit run persona -> project default -> library
  default -> empty/none. Session instructions compose the embedded fixed role
  contract followed by the selected persona text; no MCP tool may mutate
  personas or role contracts.

## Manager policy categories and schedule kind (TASK-012-04)

- Optional `maintenance.text_correction` and `projects.<id>.maintenance.text_correction`:
  `disabled` | `propose` | `draft` (default `propose`). Automatic publication
  modes are rejected by schema validation. Under `draft`, eligible corrections
  build unpublished draft candidates only.
- Optional `maintenance.auto_apply.archive_proposal` (and per-project override):
  `disabled` | `propose` | `auto` (default `propose`).
- Optional `maintenance.auto_apply.trash_proposal` (and per-project override):
  `disabled` | `propose` only (default `propose`). `auto` is rejected by schema
  validation; Trash requires an owner decision.
- Optional `maintenance.schedule.run_kind` (and per-project override):
  `scan` | `manager` (default `scan`), reusing `maintenance_schedules` and
  `schedule_occurrences`.
- Configuration plans report effective `text_correction`, `archive_proposal`,
  and `trash_proposal` values and change flags in `impact.maintenance_policy`.
- `config-default.json` and `internal/application/storage/defaults.json` remain
  byte-identical and omit these optional keys.

## Owned Dolgorae runtime, provider selection, and gate approvals (TASK-012-05)

Optional fields inside top-level `ai` (keeping `enabled` required,
`additionalProperties: false`, and `config-default.json` / `defaults.json`
unchanged with `ai.enabled: false`):

- `ai.dolgorae.binary_path`: optional non-blank executable path pointing to a
  pinned local `dolgorae` repository commit build (or adopted binary path).
  Changing `binary_path` triggers `controlled_restart_required: true` and
  `requires_confirmation: true` in configuration plans.
- `ai.providers`: optional per-provider enablement booleans for `codex`,
  `claude`, and `agy` (all default to enabled when omitted). A disabled
  provider is refused at session resolution.
- `ai.defaults`: optional default provider (`codex`, `claude`, or `agy`) per
  session kind (`judgment`, `manager`, `workspace_writing`). A persona's
  `driver` overrides the session-kind default.
- `ai.gate_approvals`: optional per-provider arrays of owner-approvable gate
  items drawn exclusively from the 7-item closed enum (`read_scope`,
  `web_search_present`, `network_access`, `write_scope`, `tool_surface`,
  `config_isolation`, `caller_mcp_attach`). Schema and validator reject
  non-overridable items (`exit_proof`, `auth_mode`, `usage_billed`,
  `driver_binary`, `qualified`).
- **Standing Agy approval (2026-12-24)**: when `ai.gate_approvals.agy` is
  omitted, all 7 standing-approved Agy items apply automatically without
  requiring a new confirmation. Explicitly setting `ai.gate_approvals.agy`
  (including `[]`) overrides that standing set. Adding or removing any gate
  approval sets `requires_confirmation: true` and lists each item's exact
  consequence in `impact.dolgorae.gate_approval_changes`.
- **Standing Codex approval (2026-12-25)**: when `ai.gate_approvals.codex` is
  omitted, `read_scope` is standing-approved automatically. Explicitly setting
  `ai.gate_approvals.codex` (including `[]`) overrides and revokes that standing
  approval.
