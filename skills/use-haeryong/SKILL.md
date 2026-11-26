---
name: use-haeryong
description: Author, save, update, and publish source-grounded Haeryong plans, result reports, decision requests, investigations, and explanations as complete multi-page HTML/CSS/JS result directories through local drafting/import or optional managed generation.
metadata:
  version: "1.2.0"
---

# Use Haeryong

Produce useful material for the reader's requested purpose, with complete files in the selected result directory. This is the one Haeryong-owned guidance source for compatible Aquarium, standalone and managed hosts. Discover the current host and Haeryong capabilities before choosing a workflow; capability availability and actual receipts govern what can be claimed. Default `features.ai == false` is the normal release configuration—no AI provider or Codex setup is required for local Plan/Report authoring, drafts, reading, review, or backup. Do not assume a global skill installation (`~/.agents/skills/`), an account, a CLI location, enabled AI, or a live daemon.

## Discover and bind the request

Read the actual host/version, effective mode and tools, supplied capabilities (`features.drafts`, `features.ai`, `features.generation`), current project/source/provider selection, operation identity, explicit new-document or revision intent, and publication or draft intent. Check **`features.drafts`** (not `features.generation`) for unpublished draft save, preview, replace, reject, and publish; check **`features.ai == true && features.generation == true`** before calling `managed-generation` or `authoring generate` (which fail closed with `503 FEATURE_NOT_READY`, `reason: "ai_disabled"` on `/api/v1` and `503 FEATURE_NOT_READY` on local control when AI is off). Confirm this guidance's version and SHA against the selected Haeryong binary's `version --json` identity. An older admitted job keeps its admitted guidance bytes/path/version/SHA; upgrading the package does not replace its request. A fresh operation discovers the current guidance. Search the eligible library and inspect exact prior versions before rebuilding material. Keep immutable document/version/page/region identities; a prior explanation is context, not independent source evidence.

Carry the selected `document.purpose` / `document_purpose` (`plan`, `result_report`, `decision_request`, `investigation`, or `explanation`; omitted remains unclassified), project ID, explicit new-document versus revision choice, exact document/base when revising, consumer and publication/draft intent. An external local author also carries the issued work ID, selected profile, direct root and complete lease/precondition from the trusted launcher. IDs, paths and titles grant no authority. If a selection is absent, use the host's current remembered-selection interface. A scoped workflow uses its authorized selected project; an owner-authenticated ordinary import may resolve an unselected new document through Unfiled. Never fall back to another target or create a duplicate to make a denied, stale or mismatched revision succeed.

## Choose the writing criteria

Use these criteria to answer the actual request; choose a readable layout and useful pages rather than copying one compulsory template.

| Purpose | What the reader needs |
| --- | --- |
| `plan` | The goal and success observable, viable alternatives and why one is proposed, dependency/order, material risks and verification. Distinguish proposed work from approved or executed work. |
| `result_report` | What actually changed and why, deviations from the exact plan, checks and their outcomes, failures, limits and remaining work. Identify the linked plan without rewriting its history; completed artifacts do not imply owner acceptance. |
| `decision_request` | The concrete blocker, options and consequences, a supported recommendation and the exact owner choice needed. State what can proceed independently. A requested decision is neither a saved answer nor completed implementation. |
| `investigation` | Observations and reproduction, evidence for plausible causes, what remains uncertain, and the next discriminating action. Separate a demonstrated cause from a hypothesis and unknown frequency from absence. |
| `explanation` | The reader's concrete understanding question, the relevant mechanism or decision, an evidence-supported walkthrough and useful limitations. Use an interaction only when it helps answer that question. |

Missing purpose remains unclassified in stored metadata; do not infer or backfill old classification. For a revision retain the selected base's purpose unless the request explicitly changes it. Keep a plan and its result report as separate logical documents/work bindings; revise each in place and connect relevant plans, reports and decision requests through inspected exact canonical references/backlinks.

## Choose the supported consumer

### Primary path: external local non-AI workflows (AI OFF & AI ON)

For external local Aquarium and standalone callers, prefer the existing trusted local CLI authoring route. It requires zero AI provider setup, performs zero provider calls, and is gated by `features.drafts` (available under default `features.ai == false` as well as `features.ai == true`). Aquarium supplies the request through its actual selected handler; this skill obtains the binding. Discover the installed CLI help, service capabilities (`features.drafts`, `features.ai`), and current authentication route before invocation. Do not invent commands, a handler change, a receipt, or support from a managed app-server observation. Both actual external hosts must load these same owned bytes; one host's success does not certify the other.

Before acquisition, revalidate actual host/version/mode/tools, writable physical roots, and local-control/socket/loopback access. The selected initialized daemon and remembered local owner authentication must already be ready. The trusted launcher captures the actual caller checkout and refuses a workspace inside it or any configured source root/alias. No source-project fallback, profile relocation, service startup, auth bootstrap, host-policy change, AI enablement, or global skill installation (`~/.agents/skills/`) follows from artifact authority.

The supported local drafting sequence uses the installed `authoring` verbs and their actual help:

1. Select the profile: for a standard installed profile with a remembered `haeryong auth connect` owner credential, pass `--profile default` (or `--profile NAME`); for a custom or isolated profile, pass `--profile NAME --data-dir PROFILE --client-dir CLIENT --credential FILE`. Never pass `--endpoint` on `authoring` (forbidden). Use protected credential files, never token values in argv, prompts, or output.
2. `authoring open --project PROJECT --operation-id UUID` issues new work. Add `--document DOCUMENT` for an exact existing document, or recover an exact `--work WORK` / `--receipt OPERATION`. Inspect the response's selected project/document/base and save its `data` selection, including the complete precondition, privately outside the payload. Only this trusted local response discloses the absolute path.
3. Read the exact prior immutable material before revising. Write the complete intended payload directly in the issued `<profile>/storage/provider-spool/<project>/<work ID>/` root, including nested files and removals. No public attempt-ID or `result/` layer is added. Do not edit final objects, the source checkout, or management/scaffolding files.
4. `authoring submit --input saved-open.json --name TITLE --document-purpose PURPOSE --operation-id UUID` captures that complete edited tree and saves a ready unpublished candidate under `features.drafts` with zero provider calls. Preserve the operation key through uncertain acknowledgement; reconcile the original receipt before rereading changed input or allocating work. Save the returned `work` selection privately.
5. Read back the exact receipt and ordinary draft/file inventory and bytes. A successful file write alone is not durable candidate saving. `authoring release --input saved-selection.json --operation-id UUID` positively releases this cooperating writer. Publish is a separate explicit guarded draft action, not an implication of saving or plan approval.

Plain `authoring submit` captures the tree without a separate metadata input. An HTML href alone does not register a canonical reference/backlink, and another plain Submit does not inherit previously supplied metadata. When requested, inspect and explicitly preserve the exact canonical declarations in a separate private metadata file, then use the existing complete-candidate consumer `drafts replace DRAFT --input COMPLETE_TREE --metadata FILE --if-match ETAG --operation-id UUID`. It retains the original draft/target lineage under current authority/base/ETag guards and replaces the entire candidate; it does not publish. Re-read the actual draft and explicitly refresh/reconcile the authoring selection before further work. Never invent `authoring submit --metadata`, silently drop required historical declarations, or make metadata compulsory for ordinary material.

If lease, base, tree, profile generation, or authority conflicts, retain the files and exact saved candidate for explicit reconciliation. Do not replace a captured base with latest, automatically take over another writer, overwrite displaced edits, or allocate another document. Explicit owner-authenticated takeover/reopen are recovery operations with their own actual preconditions; expiry does not prove a writer stopped. Unsaved workspace bytes are outside coherent backup. Protected restore invalidates old leases and physical handles; explicitly reopen authorized saved material.

Remote/browser/ordinary external imports retain byte-stream routes; they never reinterpret a daemon-local path. Only when explicit direct publication—not an unpublished draft—is requested, use `haeryong import DIRECTORY --project PROJECT --new-document --metadata FILE --operation-id UUID`, or `--document DOCUMENT --base-version VERSION` for the captured existing base. Supply an optional private JSON `--metadata FILE` such as `{"document":{"purpose":"plan"}}` using one of the 5 canonical `document.purpose` values (`plan`, `result_report`, `decision_request`, `investigation`, or `explanation`), or omit `--metadata` for an unclassified new document (or to inherit the base version's purpose on a revision). Confirm actual help/capabilities and authorized selections. A draft-only request must not use this publication command. If a required consumer is unavailable, preserve files and report the blocked step; do not silently publish or substitute another route.

### Opt-in AI path (`features.ai == true && features.generation == true`)

`consumer: managed-generation` and `authoring generate` are strictly gated behind `features.ai == true && features.generation == true`. Under default AI OFF (`features.ai == false`), `/api/v1` generation routes fail closed with `503 FEATURE_NOT_READY` (`details.reason: "ai_disabled"`, no `Retry-After`) and local-control `authoring generate` returns `503 FEATURE_NOT_READY`. (`authoring materialize` runs no provider and has no AI-OFF gate of its own; it operates only on a previously admitted, positively drained candidate from `authoring generate`.) Never enable `ai.enabled: true`, install a provider binary, or modify host configuration from artifact authority.

When `features.ai == true && features.generation == true` and the host supplies `consumer: managed-generation`, write the complete candidate only in its supplied private output directory. Return that directory and useful page paths. Each attempt owns a fresh private CWD/result tree and native skill copy. Never write an issued stable workspace directly, run a separate import, start another generation, or publish through another channel for the same request. The host owns positive process drain, saved-result capture, validation, guarded draft/publication, and any separately authorized workspace materialization.

When `features.ai == true && features.generation == true`, a released existing-work selection can separately use `authoring generate --input saved-selection.json --request-file generation.json` for normal managed admission. That request retains exact project/document/base and intent; only explicit later `authoring materialize` with its current saved selection, exact draft/revision, and positive owned drain may install that previously admitted saved candidate (performing zero provider calls). The provider still writes only its private result root. Neither step implicitly publishes.

## Planning and execution authority

Review the plan in Plan Mode and obtain explicit approval of the selected artifact work before execution in a host mode permitting writes. Approval alone does not switch the host's mode or override its restrictions. Strict Plan Mode remains read-only. Observe effective execution authority before issue/open/lease, direct writes, Submit and receipt/content readback. Persistence and stateful generation are writes, including a future MCP tool; `readOnlyHint:true` cannot authorize them.

Record the actual host/version/mode transition, approval, tools, local-channel access, selected profile/destination and source-project nonmutation boundary. Unsupported or unknown authority blocks the affected route; an app-server run, fixture or standalone-only invocation cannot certify actual Aquarium/interactive support. No permitted route means the assertion remains blocked, not waived. Keep strict Plan-mode refusal separate from successful execution-mode observations.

## Source and context

Reuse the owner's selected project, exact source revisions, disclosure scope and provider configuration. Read relevant supplied source; previous material is context, not independent source proof. Unchanged approved scope needs no repeated permission request. Report missing/denied inputs; an expanded source or billing scope needs the normal owner decision. Preserve normal owner tools, instructions, hooks and plugins without claiming application scope creates an OS sandbox.

Distinguish directly supported observations, qualified inference and conceptual illustration where each claim appears, including diagrams and JavaScript outcomes. Cite the exact repository/revision, path and relevant lines or supplied evidence identity. Quotes must match inspected bytes. Label assumptions and unavailable coverage locally; a hash change alone does not establish semantic outdatedness, and similar terminology does not prove a runtime dependency. Preserve the truth of material about a fixed historical release.

Describe source actually supplied or inspected. Host receipts establish whether exact bytes were accepted as provider input: do not invent `observed_input`, `native_observed`, attempt IDs or read receipts. A later exact-source check is `posthoc_verified`; it does not backdate original input observation or prove comprehension. Source absence may support an honest limitation, never a fabricated verified empty target set or an all-current verdict. Never include credentials, private account material or hidden reasoning in generated files.

## Complete files and exact revisions

Choose useful pages and interactions for the reader's purpose. Use ordinary HTML/CSS/JavaScript, relative or root-relative links, modules, workers, frameworks or CDN resources when appropriate. Meaningful controls should reveal a branch, comparison or limitation with evidence; label a simulation as illustration unless an actual trace supports it. Provide readable material alongside the interaction.

Write only the selected consumer's authorized result tree. Preserve nested assets and exact filenames. Do not flatten, silently omit, truncate or inline everything to fit an invented quota. No mandatory `index.html`, author manifest, hashes, source metadata, region declarations or author SDK is required. Optional enrichment is separate from original file bytes; an ordinary `manifest.json` remains payload. Report actual platform/provider limits and incomplete output explicitly.

For a revision, read the exact selected prior material, incorporate the requested changes and preserve useful valid content, exact historical citations, pinned/rejected owner decisions and complete supporting files. Produce a new complete candidate for the same logical document; never rewrite an immutable snapshot or silently duplicate it. Retain failed outcomes and distinguish historical facts from new assessments.

When useful, give page-local stable anchors and optional evidence links under the host's actual convention. Region identity includes its exact page. Preserve inspected immutable document/version/page/region targets and enough local context to explain their relevance. Never silently substitute latest, invent a missing target or present a cross-project analogy as an established caller relationship. Unavailable optional references stay unresolved while ordinary pages remain readable.

## Deliver and recover

Return the actual complete directory, receipt-backed handoff details, useful page/anchor paths, source basis, external dependencies, and incomplete/unverified portions. Claim a saved candidate, import, or publication only from its actual receipt and saved-content readback. Authored pages receive no management authority.

- For an unpublished draft, return the exact `draft_id`, `document_purpose` (when set), and the local browser preview/publish path `http://127.0.0.1:9270/library` (or the profile's configured endpoint) → **`초안`** (`DraftControl` isolated preview, replace, reject, or explicit publish).
- For a published version, return the exact `document_id`, `version_id`, `document_purpose` (when set), and the Reader URL `http://127.0.0.1:9270/documents/<document_id>/versions/<version_id>` (or the profile's configured endpoint).

Inspect current operations/jobs after an uncertain acknowledgement. Consume an already saved complete result without another Execute. An explicitly authorized new attempt uses a fresh private candidate destination, never an old partial tree. A stale base leaves the ready candidate available for explicit action; do not repair it by inventing a new key or latest base.

Authoring and generation grant only the requested output and explicit consumer. They do not authorize device approval, exposure, enabling `ai.enabled`, policy/account/billing changes, global skill installation (`~/.agents/skills/`), source edits, purge, personal Reviewed status, or Aquarium/member/Epic acceptance. Keep unavailable Notes, saved Q&A, maintenance, and second-device actions honest. Personal Review remains the owner's version-specific action and is never inferred from generation, saving, import, or publication.
