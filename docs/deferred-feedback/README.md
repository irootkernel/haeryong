# Deferred feedback

This is the canonical owner for independent remaining work: findings that do
not block current correctness or acceptance and that no ordered Task owns yet.
Current Task corrections stay with their Task, and Epic-sized work becomes a
TODO candidate or roadmap unit instead. A Task that adopts an entry moves it
into its own scope; the change that resolves an entry removes it here.

## Open entries

Recorded at the [EPIC-004](../epics/EPIC-004.md) closeout.

### DF-01 Driver first-attempt diagnostics

During the TASK-004-03 regression round, two manual drivers each failed once
and passed on identical-input reruns; the cause is unknown. The Chrome evidence
driver (`internal/adapters/http/auth/browser/check_reader_evidence.py`) calls
the in-frame `select` before the page channel reports ready. The native search
probe in `spikes/viewer/check_reader_native.py` raises the same timeout message
for each of its 30-second waits, so the failing wait could not be identified.
Wait for channel readiness before selecting and label each native wait.

### DF-02 Read pins after a crash

Ordinary read pins have no startup reclaim. A process crash during a pinned
read leaves the durable pin row in place with no automatic release, so its
objects stay protected from collection. This is storage retention, not data
loss, and it predates EPIC-004 in the EPIC-002 foundation. A reclaim must never
remove backup or job pins. [TASK-005-05](../tasks/EPIC-005/TASK-005-05.md)
deliberately defers automatic read-pin reclamation: crash-leaked pins remain
conservative retaining owners. Coherent capture/resume/abandon does not reclaim
read, backup or job ownership by age or presumed process death. This entry stays
open; DF-03's synchronous release and renderer drain remain unchanged.

### DF-03 Cancellation during a read-pin release

`foundation.Store.Read` releases its pin with a deferred write under
`context.Background()`, so a cancelled or expired request returns only after
the store gate frees ([recorded limit](../testing/pinned-references.md)).
Writers are bounded, so nothing leaks or blocks indefinitely. One reviewer
holds that cancellation propagation is a behavioral contract separate from
elapsed time; that disagreement is preserved. A fix must keep the renderer
drain guarantee that shutdown returns only after active reads release their
durable pins, which an earlier background-release attempt broke.

### DF-05 Versions comparison keeps one batch on screen

The Versions view shows file differences one bounded batch at a time and does
not keep earlier batches on screen. This is a usability refinement, not a
defect.

### DF-07 Provider executable path replacement

The personal trusted-host adapter verifies the selected installed Codex binary
version/hash before use, but does not atomically bind that pathname across an
owner-controlled replacement between verification and spawn. Existing supported
pin checks remain required. If mutable upgrade/replacement reentry becomes a
supported deployment feature, or an actual concurrent replacement is observed,
evaluate a proportionate platform-supported mitigation then. No installation/copy supervisor, OS jail or atomic containment
claim is part of this Task. This optional R1 Low hardening does not defer the
current effective-route, permission, identity or output correctness fixes.

### DF-08 Repeated provider status probes

Independent status reads currently perform their own bounded host-local probe.
Coalescing concurrent equivalent status reads may reduce local process work when
future public consumers create repeated demand. Any future implementation must
preserve current owner/epoch/runtime/CWD authority, unknown quota semantics and
freshness, and must not cache account entitlement. This independent refinement
adds no cache or new scheduler now; M07's separate scheduling/coalescing/budget
obligations retain their ordered EPIC-009 owners (TASK-009-02/03).

### DF-09 Large-scan nomination prephase query and write coalescing

During the Stage-1 global semantic nomination prephase (`TASK-008-02`, `NS-02`),
`stepGlobalNominationPrephase` and `collectEligibleSemanticItems` re-verify live
unit/document/version authority and write `job_items.detail` per covered item
inside the SQLite writer transaction. This executes repeated per-item read
queries and row updates on each prephase turn while enforcing the required
per-card live authority checks (`N1`). If measured SQLite writer latency or
multi-hundred-unit deep-semantic scans create contention, coalesce read-only
metadata lookups and batch `job_items.detail` updates while preserving exact
all-card live authority and lifecycle fences.

### DF-10 Reader keeps the previous page's fault notice

The sealed RC.5 Wails Reader reported an authored script fault, then the
normal return link brought back the exact readable first page and its working
framework. The previous page's fault notice stayed visible in the recovered
window. [Installed Reader qualification](../testing/installed-reader-qualification.md)
records the observation and its scope. The Reader notice is shared across
clients. Reproduce on each affected client before changing it. Bind clearance
to the replacement page or channel and preserve unrelated operation notices.
Carry the observed native limitation into the Task05 release limitations.


### DF-11 Reader evidence smoke checks should identify warning behavior

- **Owner:** [Reader evidence presentation](../testing/evidence-presentation.md).
- **Observation:** The standalone browser evidence smoke checks for previous banner text when
  excluding spurious metadata warnings. The shipped Reader now uses separate messages for
  unavailable metadata, invalid integrity or format, and an interrupted stream.
- **Impact:** A future regression in the manual smoke could pass its absence check when a
  different metadata warning is visible. The separate [DF-06 release checks](../testing/macos-distribution.md)
  exercised actual absence and unavailable/generic 404 and verified the visible distinction.
- **Re-entry:** When maintaining the standalone evidence smoke, assert the absence of the
  metadata warning or retry action by its behavior, independent of the individual copy, and
  verify a forced warning produces the expected negative result.
