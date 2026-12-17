# Purpose-aware Haeryong authoring examples

The one active [owned guidance](../../skills/use-haeryong/SKILL.md) is version
**1.4.1** (`metadata.companion_skills: "stack-diagram"`). Its embedded descriptor, portable archive copy (bundled byte-identically
into both macOS ARM64 release archives without modifying `~/.agents/skills/`),
optional AI-ON private SHA-addressed materialization, and `haeryong version --json`
identify the same exact bytes. Under the default AI-OFF release baseline
(`features.ai == false`), external local non-AI drafting (`features.drafts`) and
explicit direct `import --metadata` are primary, while `managed-generation` and
`authoring generate` require `features.ai == true && features.generation == true`
(`authoring materialize` runs no provider and has no AI-OFF gate of its own,
operating only on a previously admitted, positively drained candidate from
`authoring generate`).
These examples explain the
[AI adapter contract](../contracts/ai-adapter.md#purpose-aware-owned-guidance-and-host-contract-task-011-04);
they are not another skill, an installation, a receipt or proof of a host
invocation. [Verification](../testing/purpose-guidance.md) separates offline
behavior, actual named hosts and semantic assessment for historical v1.1.0
observations, and historical v1.0.0 provider observations retain their original
[generation evidence](../testing/generation-workflow.md).

## Realistic purpose requests

Use an actual selected project and inspected exact references. The example
requests below intentionally contain no invented product IDs or successful
receipts. Choose the layout and interactions that serve the reader.

| Purpose | Example request | Useful result and honesty check |
| --- | --- | --- |
| `plan` | “Propose the next source-index recovery change. Compare a full rebuild with replay from retained records, order the dependencies and show how we will verify recovery.” | State the goal, alternatives, recommendation, dependency/order, risks and exact success checks. Proposed changes and unexecuted checks stay proposed. |
| `result_report` | “Report the approved recovery patch against the exact saved plan. Explain what changed, why the implementation deviated and what the actual restart checks established.” | Link the exact plan as a separate document; report actual changes/reasons/deviations/check outcomes/failures/limits. An unrun check stays unrun; the report does not grant owner acceptance. |
| `decision_request` | “The chosen host refuses artifact writes in this mode. Explain the blocker, compare a permitted execution-mode route with waiting for a supported consumer, recommend the next action and state the choice needed.” | Make the blocker/options/consequences/recommendation/question concrete, including independent work that can proceed. Do not describe the choice as answered or implementation as completed. |
| `investigation` | “Investigate a lost Submit acknowledgement. Use the original receipt and saved tree to distinguish a committed candidate from a failed dispatch; identify the next check.” | Separate observations, demonstrated causes, hypotheses, unavailable evidence and the next discriminating action. Unknown delivery is not proof of failure or permission for a new operation. |
| `explanation` | “Explain why saved-result continuation can finish without another Execute. Walk through the exact retained output and its consumer guards, with an illustrative branch comparison.” | Answer that concrete understanding question, cite inspected source, label inference and illustration, and show actual limits. An illustration is not a measured trace. |

All five share source/evidence/inference/illustration boundaries, complete
directory preservation, immutable references and credential separation.
Unavailable source is an honest limitation, not a verified empty target set.
An imported directory remains useful without source metadata. Personal Review,
publication, Aquarium acceptance and factual verification remain separate.

## Exact request and revision selection

The caller supplies the purpose, selected project, explicit new-document or
revision intent, exact document/base when revising and candidate/publication
intent. For local authoring it also retains the trusted issued work/profile/root
and complete precondition privately. These context facts do not require a payload
manifest or compulsory source metadata.

Search eligible library material before creating duplicates. Read the exact
selected prior version and all relevant supporting files before a revision.
Preserve valid content, historical citations and pinned/rejected owner decisions;
incorporate the requested changes in a complete next candidate for the same
logical document. Missing or stale authority/base refuses without falling back
to a new document.

For example, a plan revision retains that plan's work/document identity and
captured base. A new result report gets a different work/document binding and an
inspected canonical reference to the exact plan version. A later report revision
retains the report's own identity/base. Never change a historical reference to
latest or transfer the old version's Reviewed state. Canonical optional
references use actual document/version/page/region identities under the
[package contract](../contracts/package.md#source-evidence-references-and-export);
ordinary relative links within the payload need no service metadata. Captured-byte hashes belong only to their distinct explanation-context/source consumers; supplied canonical reference declarations do not gain a hash field.

## Compatible local Aquarium and standalone sequence

Under default AI OFF (`features.ai == false`), this external local sequence is
the primary workflow: it requires `features.drafts` (not `features.generation`),
needs no Codex binary, and performs zero provider calls. First inspect the
actual host/version/mode/tools and selected binary's current help/capabilities.
Load the same owned skill bytes explicitly in the selected Aquarium handler and
separately in the standalone host (both macOS ARM64 release archives bundle
byte-identical `skills/use-haeryong/SKILL.md` verified against `skill_sha256`).
A global installation (`~/.agents/skills/`) and handler changes are not assumed.
A managed app-server observation cannot certify either external host.

Review the artifact plan in Plan Mode, obtain explicit artifact-work approval,
then observe the host in a mode that permits execution. Revalidate writable
physical roots, local-control/socket/loopback access, selected initialized
profile, ready daemon and remembered owner authentication. Approval alone
changes none of these. Strict Plan Mode remains read-only; a persistence tool's
`readOnlyHint:true` does not authorize writes. Unknown or unsupported authority
blocks the affected assertion and Epic completion.

The [local authoring contract](../contracts/local-authoring.md) owns actual
syntax and the trusted-local-only absolute-path exception. Use `--profile
default` (or `--profile NAME`) for a standard installed profile with a
remembered `haeryong auth connect` owner credential, or `--profile NAME
--data-dir PROFILE --client-dir CLIENT --credential FILE` for a custom/isolated
profile; `--endpoint` is forbidden on `authoring`. Values below stand for real
selections, not commands to run against an arbitrary profile.

1. New material uses `authoring open --project PROJECT --operation-id UUID`;
   a revision additionally selects `--document DOCUMENT`. Exact `--work` or
   `--receipt` recovers a known binding. Read the returned project/document/base,
   root and complete lease/precondition. Save the JSON response's `data`
   selection in a private file outside the payload.
2. Write the intended complete tree directly in the issued
   `<profile>/storage/provider-spool/<project>/<work ID>/` root. The trusted
   launcher excludes the actual caller checkout and configured source roots,
   including physical aliases. Refusal permits no source-project fallback or
   profile relocation.
3. Use `authoring submit --input saved-open.json --name TITLE
   --document-purpose PURPOSE --operation-id UUID` for the requested explicit
   classification (`plan`, `result_report`, `decision_request`, `investigation`,
   or `explanation`). Omit the optional purpose for a genuinely omitted value;
   normal revisions inherit the selected base. Preserve the original operation
   key through response loss and reconcile before rereading altered bytes.
4. Read the exact receipt and ordinary saved draft inventory/files. Save the
   returned `work` selection privately. A root on disk is not a saved candidate;
   ready candidate saving does not publish. Positively release the cooperating
   writer with `authoring release --input saved-selection.json --operation-id UUID`.
5. If canonical enrichment is requested, use the existing normal
   `drafts replace DRAFT --input COMPLETE_TREE --metadata FILE --if-match ETAG
   --operation-id UUID` consumer with the exact current candidate, complete tree
   and separate metadata. Inspect and explicitly retain valid old reference
   declarations; plain Submit has no separate metadata input and does not inherit
   them. An HTML href alone does not register a canonical reference/backlink.
   Re-read the updated candidate and explicitly refresh/reconcile the authoring
   selection before further work. Never invent `authoring submit --metadata`
   or require metadata for ordinary files.
6. Return exact receipt-backed handoff details: for an unpublished draft, give
   the canonical `draft_id` and `document_purpose` (when set), and direct the
   user to their configured UI surface (the Gul cockpit Library/Draft view as
   the primary unified Aquarium UI, or the profile's local Haeryong endpoint
   prior to `EPIC-015` retirement) for remote-eligible isolated draft preview,
   explicit `POST /api/v1/drafts/{id}/publish`, or `POST /api/v1/drafts/{id}/reject`
   (while `drafts replace` / `PATCH /api/v1/drafts/{id}` and direct `import`
   remain Mac-local-only operations). Only a separate explicit Publish action
   may create the immutable public version and first document association;
   return the canonical `document_id`, `version_id`, and `document_purpose`
   (when set), directing the user to their configured UI surface (the Gul
   cockpit Reader, or the profile's local Haeryong Reader endpoint prior to
   `EPIC-015` retirement) after verified publication. No personal Review or
   owner acceptance is implied.

No new provider Execute occurs for this external direct-tree Submit. Stale
lease/base/tree/profile generation or unavailable authority retains the exact
tree/candidate for reconciliation. Takeover/reopen are explicit recovery
actions, not expiry-based assumptions that a writer stopped. Unsaved mutable
bytes are outside coherent backup; protected restore invalidates old handles.

## Managed and remote distinctions

Remote and browser callers never receive or reinterpret a daemon-local editable
path: remote-eligible draft actions cover isolated draft preview (`/rd/{token}/...`
render sessions), `POST /api/v1/drafts/{id}/publish`, and
`POST /api/v1/drafts/{id}/reject`, whereas `drafts replace` /
`PATCH /api/v1/drafts/{id}` and byte-stream `import` remain Mac-local-only.
Ordinary external direct publication, only when expressly requested on the local
host (never for a draft-only request), uses `haeryong import
DIRECTORY --project PROJECT --new-document --metadata FILE --operation-id UUID`,
or the exact `--document DOCUMENT --base-version VERSION` revision form, where
the optional private JSON `--metadata FILE` sets `{"document":{"purpose":"plan"}}`
using one of the five canonical purpose values (omit `--metadata` for an
unclassified new document, or to inherit the base version's purpose on a
revision). The CLI preserves separate upload/seal preparation keys
automatically; do not substitute a new final operation after uncertain delivery.

Opt-in managed AI workflows (`consumer: managed-generation` and `authoring
generate`) are strictly gated behind `features.ai == true && features.generation == true`.
Under default AI OFF (`features.ai == false`), `/api/v1` generation routes
return `503 FEATURE_NOT_READY` (`details.reason: "ai_disabled"`) and
local-control `authoring generate` returns `503 FEATURE_NOT_READY`; artifact
authority never enables AI or installs a provider. (`authoring materialize` runs
no provider and has no AI-OFF gate of its own, operating only on a previously
admitted, positively drained candidate from `authoring generate`.)

When `features.ai == true && features.generation == true` and the host supplies
`consumer: managed-generation`, the supplied private output directory is
the only candidate destination. Write the complete result there and return its
useful page paths. The host verifies native skill discovery/input and positive
owned drain, stores the complete ZIP, then applies the existing draft/import
engine. Do not also run import, write a stable workspace directly or publish
through another channel.

When `features.ai == true && features.generation == true`, a released issued work
can separately use `authoring generate --input saved-selection.json
--request-file generation.json` with its exact captured request. Explicit
`authoring materialize` later requires the current saved selection and exact
draft/revision after positive drain. This neither repeats Execute nor publishes.

## Files, evidence and recovery

Use ordinary multi-page HTML/CSS/JavaScript, nested assets and attachments.
Choose useful interactions without decorative animation or an identical layout
for every purpose. Preserve exact paths/bytes, represented empty directories
and links. There is no compulsory `index.html`, author manifest, SDK,
extension allowlist or artificial byte/count/depth cap. Optional metadata is
separate; an arbitrary payload `manifest.json` remains an ordinary file.

For architecture-heavy `plan` or `result_report` directories, an external
authoring host with `caru-ini/stack-diagram` installed can generate a
self-contained `diagrams/architecture.html` (inlining fonts and logos so it
renders reliably without external CDN dependence) and link or embed it from the
main page via a relative `<iframe>` (`<iframe src="diagrams/architecture.html">`),
optionally keeping rendered PNGs beside it. Keep temporary icon-fetch caches
and scratch directories outside the submitted result tree, label diagram claims
locally as `proposed`, `observed`, `qualified inference` or `conceptual
illustration`, and fall back to ordinary HTML, inline SVG or structured prose
with an explicit note when `stack-diagram` is unavailable. Haeryong neither
installs `stack-diagram` nor modifies `~/.agents/skills/`.

A project-source claim needs inspected exact support. Prior explanations are
context; later exact checking is `posthoc_verified`, never backdated original
input observation. Do not invent `observed_input`, native read telemetry,
attempt IDs, read receipts or successful saved records. Keep credentials,
private account material and hidden reasoning out of files and prompts.

Report actual saved/imported/published state from exact receipts and readback,
plus source basis, dependencies, failures and unverified portions. Keep useful
files when a consumer is unavailable. Reconcile an uncertain operation; consume
an already saved complete result without another Execute. Upgrading guidance
never rewrites older admitted version/SHA/path identity, fills missing
historical purpose/source facts or converts same-key replay into fresh work.

The skill does not authorize service/auth setup, global installation,
source/handler/host-policy changes, exposure, account/billing switches, device
approval, purge, personal Review or Aquarium acceptance. Maintenance uses its
existing typed scoped consumer and is not a scheduler or a second draft engine.
