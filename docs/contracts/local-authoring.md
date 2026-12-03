# Profile-local authoring (TASK-011-02)

This contract describes the implemented trusted local consumer of the existing
complete-directory draft/publication engine. It does not authorize starting a
service, bootstrapping an owner, invoking a provider or publishing a candidate.
The [verification record](../testing/local-authoring.md) separates offline
mechanical proof from the actual-host/owned-guidance work of TASK-011-04/05.

## Identity and physical location

A ready initialized writer issues exactly:

```text
<selected canonical profile>/storage/provider-spool/<stable project ID>/<work ID>/
```

Payload files and nested assets live directly there. No attempt ID, result
subdirectory, author manifest or new data root is introduced. Work IDs belong to
Haeryong, are independent of provider attempts/Aquarium Tasks, and survive
revisions of one logical document. Immutable objects remain under
`storage/objects/<hash>`. Private managed attempts, result directories and
owned-skill scaffolding retain their existing separate writable roots.

A new work binding has null document/base and is absent from Library, Trash and
canonical references. Its first save uses one null-document allocation in the
original receipt and a private allocated draft ID. First explicit Publish
atomically creates the document/version and associates that same work. Existing
documents bind lazily; Unfiled uses the library's normal project ID. Exact
document/work IDs or issuance/save/generation operation receipts rediscover the
binding. Titles, paths and latest search hits never choose identity. Ready
resubmission replaces the existing candidate and preserves its original
allocation/base/history. After a proven rejected/failed nonpublication, a new
save may allocate another private candidate in the same pending work.

The launcher captures its actual physical caller checkout internally (Git root
when available, otherwise the established standalone CWD). The service verifies
the selected profile, storage and each existing workspace prefix, then excludes
the verified current caller checkout, any still-existing retained original
checkout and every configured project source root. A disappeared historical
checkout does not prevent exact saved-binding recovery from a verified current
invocation; an existing but unverifiable historical alias still refuses.
Physical ancestor identity comparison detects symlink and case aliases.
Unavailable/unverifiable current callers or configured source roots refuse;
no-source/Unfiled projects still require current caller context. Git itself
confirms recognized repository context, including bare layouts; a fatal Git
configuration/discovery error is never treated as proof of standalone CWD. No checkout fallback, profile relocation or host
permission change occurs. An unavailable selected profile is never recreated
by this workflow.

## Trusted local interface and path disclosure exception

`POST /local/v1/authoring` carries the signed local invocation
`{request, invocation_checkout, generation?}`. It reuses protected profile
ControlKey access, exact Library/Profile/API/daemon-instance verification,
owner authentication and body/token/operation-bound HMAC proofs. It permits only
the exact loopback listener with no Origin, forwarding/proxy identity or redirect.
It is not peer-UID IPC or an OS sandbox. The verified authoring call is
context-cancellable and clears the ordinary short control-request deadline;
complete payload capture/install has no five-second content limit.

**Trusted-local-launcher path exception:** only this verified local-control/CLI
response may include `absolute_path`. Generic operation receipts, jobs, events,
product/browser/remote responses and generated pages receive no absolute path.
Open receipts are saved without it; local replay revalidates the selected
physical profile and appends it only to that local response. A work ID, path,
lease or editable bytes grants no product/source/publication authority. Remote
browser/Tailscale/CLI consumers retain byte-stream/generation routes.

Mutation actions accept an explicit stable `--operation-id UUID`. When omitted,
the CLI protects one generated owning ID in its existing pending-command store
before dispatch. An uncertain delivery retains that ID and the immutable request;
the same invocation reconciles it before rereading mutable input/tree bytes.
Acknowledged output or an emitted definitive refusal releases only its pending
index; original journals and receipt history remain. Responses identify the
owning operation, including release; exact original binding receipts remain
rediscoverable. Show is read-only and does not create a mutation journal.
Use `--profile default` (which resolves the default client directory and
remembered `credential.json`) for a standard installed profile, or
`--profile NAME --data-dir PROFILE --client-dir CLIENT --credential FILE` for an
isolated or customized profile and remembered owner. `--endpoint` is refused.
Commands are:

| Command | Selection/input and result |
| --- | --- |
| `authoring open` | `--project ID` creates explicit new work; optional `--document ID` lazily binds an existing document. `--work ID` or `--receipt ID` recovers an exact selection. Returns direct root and a lease/precondition. |
| `authoring show` | Exact `--work ID`, `--document ID` or `--receipt ID`; returns the saved selection. An invalidated restored binding has no path until explicit reopen. |
| `authoring submit` | `--input saved-open.json`; optional `--name TITLE --document-purpose PURPOSE`. Captures the entire intentionally edited tree and saves a ready candidate with no provider Execute. Returns the exact receipt, pathless work selection and ordinary draft readback. |
| `authoring release` | `--input saved-selection.json`; positively releases this cooperating writer and returns the new precondition. Time passing never substitutes for release. |
| `authoring takeover` | Exact `--work ID`; explicitly supersedes the old lease, preserves/rebaselines current bytes and advances revision. It claims no old-process termination. |
| `authoring reopen` | Exact `--work ID`; recovers saved material after restore/missing tree/interrupted install. Existing ordinary trees require the released saved `--input` precondition and matching digest. |
| `authoring generate` | Released `--input saved-selection.json --request-file generation.json`. Normal typed generation admission captures the explicit existing-work update intent; it neither issues another binding nor permits the provider to write that root. Under default AI OFF (`ai.enabled: false`), local control rejects `action: "generate"` with `503 FEATURE_NOT_READY` before selection or receipt admission. |
| `authoring materialize` | Released `--input saved-selection.json --draft ID --expected-revision N`. Uses only the exact admitted complete saved generation candidate after positively recorded owned drain. It saves an operation receipt and never executes or publishes. |

The saved input is the authoring selection object from a local response
(`data` in JSON CLI output), including its `precondition`. A Submit response
contains this object in `work`. Client journals preserve the exact invocation
before send; same-key acknowledgement recovery precedes rereading mutable input
files/tree bytes. Changed explicit selectors with the same key conflict.
Each verb rejects flags it cannot consume, unknown verbs and absent required
input/request-file/candidate guards before journal dispatch. A fresh Generate
requires a readable request file; completed-key recovery does not reread it.
Explicit new-work allocation requires a project and no precondition. An
unresolved existing-work precondition never requests a new binding; it refuses
before root, binding or receipt allocation.
Every supplied work/project/document/receipt selector must identify the same
resolved binding as `precondition.work_id`. Mixed selections fail before release,
capture, generation callback or install, even for two released pending bindings
in the same project. This stable identity check does not reevaluate a completed
receipt's mutable lease/revision/digest before acknowledgement reconciliation.
Signed generation admits a queued job with a verified HTTP202 response; other
local authoring calls retain their HTTP200 response contract. Generation's
canonical semantic fingerprint, original work precondition and current-authority
receipt guard run before mutable workspace admission. Only a fresh request then
prepares/checks the physical tree outside the writer, followed by the existing
inside-writer authority/binding revalidation. Exact retries add no job or Execute;
changed semantic input cannot recover another request's receipt.
Allocation, submit and refresh require the live daemon; offline direct edits of
already issued roots remain unsaved until revalidation.

## Cooperating writers and complete-tree boundaries

A precondition contains `work_id`, `lease`, `profile_generation`,
`work_revision`, exact nullable `base_version_id`, optional exact `candidate_base_id`/`candidate_base_revision`, and `tree_sha256`.
The opening digest is a baseline, not a prohibition on intended author edits.
Ordinary candidate Replace/Reject/Publish does not silently refresh an outstanding workspace precondition. Explicit takeover/reopen captures the current candidate base; stale selections cannot allocate another document or overwrite an unseen revision. The material baseline captured for managed admission remains separate from the newly generated output candidate.

Submit additionally binds `submitted_tree_sha256`: the launcher computes it
from the intended edited tree, and the service independently streams/validates
the complete tree before saving it. Changed bytes during capture, stale
work/base/lease/config/permission state and cancellation refuse without changing
published content. Files removed from the root are absent from its next complete
candidate. Symlinks retain text without being followed for capture.

Release advances revision while retaining the released lease identity. It
validates that exact writer even if another publication advanced the document;
it neither saves bytes nor changes the old base. If a ready candidate still
belongs to the old base, explicit reopen returns VERSION_CONFLICT and retains
its exact content, original receipt and history. The owner can explicitly Reject
that candidate, then reopen the same released binding from the latest immutable
version. An already-published candidate needs no rejection. Changed extant bytes
must first be deliberately rebaselined through takeover and positively released;
there is no automatic rejection, merge, byte overwrite or candidate-base retarget.
The final lease transaction rechecks current scope/config/permissions/runtime
and the selected restored document base after complete installation.
Managed
admission consumes that exact released precondition, links the candidate/original
receipt and captures the resulting work revision. Reopening another external
writer supersedes it; a late result remains a saved candidate and cannot install
over the newer tree. Ordinary public/remote generation has no trusted work update
context and cannot materialize a root. Older admitted skill identities and saved
continuation keep their original identities and no-repeat behavior.

Candidate preparation runs outside the SQL writer. Complete prepared trees are
installed through a durable `Installing`/`Displaced` journal and guarded directory
renames, with current owner, project/permission/config, document/base, selected
candidate and managed finding/drain guards rechecked at the applicable commit.
Displaced trees remain under private `storage/authoring-retained/<work ID>/`,
outside payload depth. Explicit reopen reconciles either rename interruption
using authorized saved material, retains extant/displaced trees and clears the
journal. Normal open/takeover refuses an Installing journal or a missing
already-issued root with OPERATION_RECONCILIATION_REQUIRED, before creating a root
or granting a lease. A held writer can positively release its exact selection;
explicit reopen remains the saved-material recovery route. No file-by-file
overwrite, automatic merge or automatic Execute occurs.
A lazy existing-document binding with no issued lease remains unissued after a
preparation or lease-commit failure. Normal retry restores the complete immutable
prior before granting a lease, including after restart; it never issues an empty
replacement. Existing unissued trees must match the durable material baseline or
retain their edits through refusal/journal recovery.
The protocol coordinates cooperating writers and detects edits at guarded
boundaries; arbitrary owner processes are not fenced by an OS jail.

Canonical refusals retain their recovery classes: VERSION_CONFLICT is 409/CLI 4,
OPERATION_RECONCILIATION_REQUIRED is 409/CLI 6, PACKAGE_INVALID is 422/CLI 2 and
CONTENT_INTEGRITY_ERROR is 503/CLI 5. Actual storage/context unavailability remains
SERVICE_RECOVERING/CLI 5. The error code distinguishes stored-integrity failure
from daemon recovery despite their shared 503 status.

## Candidate provenance, publication and recovery

A new local candidate has explicit `local_authoring` job/intent provenance.
It has no GenerationIntent or provider attempt. Common Preview/Replace/Reject/
Publish consumers verify that typed provenance instead of treating a missing
generation intent as permission. Managed/finding-owned candidates retain their
original generation/lineage/owner/permission/lifecycle/base guards.
Optional draft `candidate_origin` reports `local_authoring` or
`owner_replacement` for those saved bytes; omitted historical values remain
unchanged. Publication is always the existing separate guarded draft action,
and never transfers personal Review or source/semantic acceptance.

SQLite bindings, original receipts, saved candidates/history and immutable
objects participate in coherent backup. **Unsaved mutable workspace bytes are
not backed up.** Protected restore physically retains the prior storage tree,
rotates runtime/auth/control identity and invalidates every old lease. Old open
directory handles remain on the retained prior tree. Explicit reopen constructs
only authorized saved material in the new profile; it never imports rollback
edits or retargets old handles. Arbitrary later owner writes by absolute pathname
remain outside the containment claim.

Failed/cancelled in-service immutable capture staging releases its temporary
pins and discards only unowned content sets through existing storage guards.
Exclusive startup recovers those dead in-service capture pins after a crash;
saved draft/history/version ownership prevents deletion. This is separate from
mutable open/conflicted roots and retained install trees, which are excluded
from existing top-level abandoned provider-spool cleanup. EPIC-009 owns their
future explicit guarded retention policy; this delivery adds no generic root
deletion or scheduling engine.


## Protected authoring and recovery trees under retention (TASK-009-05)

Automatic retention execution (`TASK-009-05`) classifies local authoring and
recovery trees under four explicit `indefinite_protected` classes—
`open_or_conflicted_authoring_roots`, `unresolved_install_journals`,
`retained_displaced_trees`, and `restore_prior_trees`—observed outside
`Store.mu` and reported pathlessly in `GET /api/v1/retention/eligibility` and
`GET /api/v1/status`. Retention sweeps never delete or truncate these trees;
reclamation remains explicit owner authoring or recovery cleanup. See
[retention execution evidence](../testing/retention-execution.md).

## Candidate correlation

A local Submit can carry `context_refs` under the
[shared contract](schema-registry.md#aquarium-correlation-refs). The candidate's
array is committed with its revision and history. After materializing a managed
draft, a new local Submit records the replacement candidate's refs. Publishing
that candidate uses its refs and the originating generation job retains its
original admission refs. Local Show reads the selection without sending refs.
