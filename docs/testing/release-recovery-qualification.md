# TASK-010-02 release recovery qualification

**Task:** [TASK-010-02](../tasks/EPIC-010/TASK-010-02.md)
**Implementation status:** verification-only member
**Evidence status:** pass for executed release qualification
**Source revision:** `aa635ff53bfac8f172f5312d81ddf74d071d6e8e`
**Environment/toolchain:** selected macOS ARM64, Go 1.27.1, SQLite schema 29, Haeryong 0.1.0-rc.5
**Verification contributors:** Task Operator and Coordinator. Independent evidence and technical review are recorded in the handoff.

## Actual outcome

Qualification ran against the [verified Task01 member](macos-distribution.md),
including its clean macOS ARM64 headless archive. The archived executable
completed the named forward migrations, strict backup compatibility controls,
profile isolation and portable export/reimport. The same source's race-built
E2E and focused Go checks exercised coherent protected restore, restored
authority and protected trees. The fault overlay exercised migration's
precommit failure boundary. Product and test inputs
match the accepted member. The owner-amended [macOS ARM64 release baseline](../decisions.md#owner-amendment-2026-11-24-selected-macos-arm64-release-baseline-for-epic-010)
sets current applicability.

The clean packaged executable reported source commit
`aa635ff53bfac8f172f5312d81ddf74d071d6e8e`, schema 29 and product API 1.0.
The headless archive SHA-256 is
`a7a532b2a741b5f662951d058d2bebe8cd12204db6f3431f4c4514bd5f915a0c`.
Its daemon SHA-256 is
`c0a98f6c8a33d650c58e2f0d9eb462f1dc98c8c03ff92affef4011ec5a70fcd9`.
The accepted release source tree is `d8f9ab48dc90f3e472a6026bb86a76c0dbd7082b`.
The matching companion archive SHA-256 is
`cf7beb99306226bbc26576d6aa0549e421b03bc1eb6a07d686b6092500378d3e`.
The Task01 handoff verified both archives' outer and inner checksums, the
matching daemon and both SBOM inventories. The clean build used Go 1.27.1,
Wails v3.0.0-beta.28, Node v26.7.0 and Xcode 27.2. Task03 owns the installed Wails
and private Reader regression. These fixtures made zero live product-provider
calls.

## Named migration and backup matrix

| Fixture | Exact populated source | Executed transition | Actual result |
| --- | --- | --- | --- |
| Clean profile | Current packaged executable initialized a pending profile without a database. | Current packaged daemon started, authenticated and stopped. | `pass`. Revision 29, 29 migration history rows and stable profile/library identity. |
| Stage A representative | Revision 19 at `e1ace1121c022769f8e877938e0dda55d10cfe97`. | Actual historical executable established the profile and coherent backup, then the current packaged daemon upgraded it. | `pass`, 19→29. |
| Stage B representative | Revision 25 at `9c8d609a642a1f6fd42775afcd20ad3cea6daaa0`. | Same forward qualification against this distinct source executable and historical backup. | `pass`, 25→29. |
| Authoring representative | Revision 27 at `4959792206675b8d8b4fa3453f44ce420fe0e8e4`. | Same forward qualification against this distinct source executable and historical backup. | `pass`, 27→29. |
| Schedule representative | Revision 28 at `e46dd6ae4a4df70e2bd5e2a568a5509a6b9eb42c`. | Same forward qualification against this distinct source executable and historical backup. | `pass`, 28→29. |

Every populated fixture supplied four immutable entries and three file digests.
The four historical executables were built with Go 1.27.1. Actual authenticated
start and stop, remembered owner session, Review, document/version/content-set
identity, binary and page bytes, profile/library and runtime/auth/stream
identities, existing migration history and original backup bytes were verified
at each forward transition. The premigration DB and referenced immutable
objects were verified with the profile stopped. The original cohort's
canonical source directories stayed unchanged.

For the revision-28 commit fault, a test-only overlay invoked the native
SQLite `BeforeMigrationCommit` seam under actual service writer ownership.
The injected error occurred once. The original database, profile record,
declarations, digest and history reopened unchanged at revision 28.
No readiness callback, listener or discovery appeared. All four objects and
the retained premigration database digest matched. The ordinary current
packaged binary then reached revision 29 without deleting that recovery set.
The [migration routine](../../internal/adapters/sqlite/store.go) uses
one SQLite transaction for the full pending revision sequence and rolls it
back on failure. The fault was injected once at its common precommit
boundary on 28→29. Releases 19, 25 and 27 exercised clean multi-step upgrades.
They had no fixture-specific fault injection inside their individual SQL
steps.

The current `backup verify` rejected the four authentic prior backups with
`INVALID_INPUT` (exit 2), and `restore plan` refused them with
`UNAVAILABLE` (exit 5), with the destination unchanged and no recovery plan or
switch journal. Separate revision-29 wrong-format and older-fingerprint
controls also refused. A healthy revision-29 control still verified.
Forward migration and offline backup restore use distinct compatibility rules.

### Reproduction and fixture custody

Build each named historical commit with Go 1.27.1, run its ordinary
`init` and `daemon run` against a fresh isolated profile, pair the fixture
owner, import the same four-entry result and record its exact Review state.
Create the older backup with `backup create` and its explicit destination,
then verify it with `backup verify`. Check its
manifest, database, inventory and each referenced object before stopping
the old daemon. Reopen the same profile with the verified RC.5 executable
and check the migration rows, owner session, data and all immutable bytes.
The original fixture backups and complete per-file hash inventories are
retained privately.

| Source schema | Historical executable SHA-256 | Original backup manifest SHA-256 |
| --- | --- | --- |
| 19 | `7599654c6bbd0204df12edac48148e2dec8f88242c76cdc56c8c9b91a4fafdb4` | `629e9ba5feef569517fccafaa4850d7eaa934bdee29369bf7745ff51deafa128` |
| 25 | `89673825eaa94248fbaaa25278706a969ef79af530ff8b040f07a91192e021ad` | `25f3f9228ff2539b97e55e3ae786718bb35c19d1e033111a3af74e91a51ee34b` |
| 27 | `1e64f28c933a2f87372730933c34674a48c9390223e6ad51f6f53903ff22f053` | `6da4afb7d9729e05b678003133050af3148a6fc014b5eb2e1a96bbf417c9f12f` |
| 28 | `3af4ce2315cf1f5be6ef111cd1fea7601e14fb74c0393216ee04587e532bc8fa` | `5036a9870234e1ed157dcd2ff125d3d48378c7b8d6c8265a9c1d72bb288c6b71` |

The isolated migration driver SHA-256 is
`d01e7190cbf9c35a86df04d9d974fb467106293c0b9e3bdb287a355b8786264f`.
The temporary test overlay inserts only a test at
`cmd/haeryong/release_commit_fault_test.go`, SHA-256
`1d3a4bd4ef5240210a1d501867f6b553eb7e75c4984035367d5e6936bcc66f40`.
It runs `go test -overlay <overlay> -race -count=1 -v ./cmd/haeryong
-run '^TestEpic01002RealRev28MigrationCommitFault$'` on the stopped revision-28
fixture. The failure snapshot's SQLite SHA-256 is
`e4611e2ca1af5567068cb3de78ac88c561f706a67adcc2d857674c1ef8e565ec`.
The positive retry uses the original archive's daemon without the overlay.
The portable driver SHA-256 is
`edafea661ccce29eebc7dd0db6d2e590390254a16e20cfd56ae52ecf94629e6d`.
It uses the same archive and the ordinary `import`, `export plan`,
`export create` and `export verify` CLI plus authenticated inventory,
operation and annotation reads. Scratch scripts, raw fault records, paths
and fixture identities remain in private evidence custody.

## Case evidence

| Task-local / supplemental case | Fixture or exact source target | Expected observable | Command or procedure | Actual result | Evidence location |
| --- | --- | --- | --- | --- | --- |
| T-010-02-03, R39 | Five named forward sources and isolated rev28 failure | Preserve verified pre-upgrade state and no partial activation | Historical ordinary daemon/profile ownership, current packaged daemon and injected SQLite precommit boundary | `pass` | [Migration procedure and fixture custody](#reproduction-and-fixture-custody) |
| X01, R02/R03 | Current source and exact portable inventory | Decline tampered incomplete payload without partial publication; preserve exact recovered inventory | Retained manifest-prefix refusal and same-intent recovery, copied payload/hash verification | `pass` | [Headless production cases](../../tests/e2e/test_headless.py), [portable output](#portable-output) |
| T-010-02-01, R16/R17, C02/C09 and M09 recovery contributions | Current coherent backup and protected restore, corrupted and interrupted captures | Match referenced objects, source, records and typed refusal | Backup verify, protected restore; SQLite/fsync/rename fault boundaries, damaged storage reopen, interrupted backup and exact completion | `pass` | [Copy/recovery cases](../../tests/e2e/test_copies.py), [storage fault cases](../../internal/adapters/foundation/foundation_test.go) |
| X06, X13, T-010-02-02, R16/R17/R22/R32, M13/M20 recovery contributions | Older current-schema backup with later uncertain attempt and active owner/session/automation state | Rotate epochs, reject old grants, keep uncertain outcomes and hold exposure/schedules/retention until owner action | Exact protected restore and current Stage C regression with controlled provider; no live dispatch | `pass` | [Stage C case](../../tests/e2e/test_stage_c_unattended.py), [AIWF06R](../../tests/integration/ai-workflows/ai_workflows_test.go) |
| X08, M05 stale and repeated application contribution | Linked finding/overlay, owner revision and rejected topic | Prevent obsolete replay or rollback from resurrecting rejected intent | Current selected persistent T00805 rollback, linked pin/reject and coalescing/replay guards | `pass` | [Finding decision cases](../../internal/adapters/sqlite/finding_decision_guards_test.go) |
| X10, X14, R16/R17 | Active read, concurrent purge/GC, transitive backup and protected recovery trees | Preserve snapshot and transitive object pins before and after handoff | Current Common production capture/write barrier and backup/purge interleaving, plus AIWF06P, SCAP15 and interrupted backup/resume | `pass` | [Production copy/purge cases](../../internal/application/query/copies_test.go), [AIWF06P](../../tests/integration/ai-workflows/ai_workflows_test.go), [SCAP15](../../internal/application/query/source_copy_test.go), [protected trees](../../internal/adapters/foundation/copy_retention_test.go) |
| X11 | Lost acceptance, duplicate receipt/ETag/current authority, exact operation replay | Reuse committed receipt, preserve request identity and verify current authority | Selected review and backup replay, completed and failed restore controls | `pass` | [Review replay cases](../../tests/e2e/test_review.py), [copy cases](../../tests/e2e/test_copies.py) |
| X17 | Actual file/SQLite seams, data loss/damage and owned process interruption | Block publication until durability barriers succeed and preserve original intent | TestX17, actual process-kill claim/publication, guarded storage switch and health rollback | `pass` | [Storage fault cases](../../internal/adapters/foundation/foundation_test.go), [durable switch and rollback cases](../../internal/adapters/foundation/copy_restore_fault_test.go), [production crash cases](../../tests/integration/foundation/crash_test.go) |
| X18 | Archived headless F11-like file mix, current F12 above former sizes, owner and authoring records | Round-trip all selected bytes/types, version/page/region, optional metadata and source inclusions | Packaged directory/ZIP export and reimport, current source-built F12 and retained-source/authoring controls | `pass` | [Portable output](#portable-output), [purpose restore](../../tests/integration/ai-workflows/purpose_authoring_test.go) |

The current Common persistence results passed both production copy cases,
`Copies actual capture barrier permits library writes while purge cannot
collect the unpinned snapshot` and `Copies backup production snapshot
protects objects during actual purge and verifies full bytes`. One held the
backup at real snapshot capture, ran the purge worker and a concurrent
library write, and verified the completed backup. The other interleaved real
purge and copy work after membership/pin acquisition, verified the full
backup and then rejected a corrupted object. The direct AIWF06P result
separately covers active read pins, and SCAP15 covers retained-source
selection.

The C09 contribution is restored identity, original-source preservation
and shared object retention. The M05 contribution is stale/duplicate
operation and linked finding protection. The full timed application case
retains the original feature evidence. The M13 contribution is pin safety,
protected trees and the older-backup hold after actual enabled Trash
purge. Existing owner-record and retention cases cover restore/purge
competition, shared bytes and explicit retention enablement. The current
source-built Stage C case also revoked an active SSE peer after a real
policy event, delivered zero subsequent protected events and rejected
reuse. Release installation, same-host private route, live event/receipt
authority and disconnected client presentation retain their Task03
regression scope. Whole scenarios are composed at the release gate.

## Portable output

The actual archived executable imported a no-index fixture. The API
inventory and both directory and ZIP exports preserved these eight entries:

- HTML files `start.html` and `nested/notes.html`, joined by a relative
  HTML link.
- The opaque file `nested/한글 opaque.unknown`, the hidden file `.hidden`
  and the author-supplied payload file `ordinary.manifest.json`.
- The directories `nested` and `represented-empty`, plus the relative
  symlink `alias` to `start.html`.

Both export formats kept every file's exact bytes. Their generated manifests
matched the exact version manifest digest and carried `purpose=plan` and the
admission-time producing project name. The selected portable records kept
the original and current version/page/region anchors for two notes that
share the same region label on different pages. A reimport from the directory
payload created a distinct version with the same payload digest and left
the original directory unchanged. This was a separately owned packaged
fixture and shut down normally.

The selected F12 fixture contained 1,027 ordinary files, 55,050,821
expanded bytes and a 12,768,177-byte input ZIP. The actual current
source-built headless E2E restarted the service during backup, recovered the
original accepted job and verified the completed backup. Its portable ZIP
preserved the exact file set, each original size and SHA-256 digest, and
the explicitly represented empty directory.

SCAP15 verified the selected retained source bytes in a coherent backup and
its protected restore. The portable copy included that retained object only
under explicit owner selection. The reference-only source did not become a
portable retained snapshot. The release regression also checked optional
retained verification objects, original reader bytes and authoring
purpose/records on protected restore. Restored authoring refused the old precondition and required explicit
reopen under fresh runtime and lease authority. The work ID and path stayed
the same. Current protected open/conflicted roots,
installing/displaced journals, authoring-retained and restore-prior trees
remained `indefinite_protected` and survived the sweep.

## Contract, state and recovery effects

Schema 29 was the target. The upgrade kept ordinary runtime/session identity
under the existing profile. Protected backup restore separately rotates
`runtime_generation`, `auth_epoch` and `stream_epoch`, invalidates older
session and stream authority and places recovered exposure, schedules and
retention under the owner reconciliation path. Later uncertain external work
remains outcome-unknown without redispatch. Fixture source roots and backup
custody survive the tested operations. No production policies or profiles
were touched. Encrypted export remains outside the enabled local format.

The packaged daemon also ran two simultaneous scratch libraries representing
development and release. Their profile IDs, library IDs and listener ports
were distinct. In each direction, the other profile's bearer received HTTP
401 on a project mutation and the mismatched local profile selector received
exit 5 on `service stop`. Both original owners still read their same
project inventories and daemon instances. Both daemons then stopped normally
using their own selections. The current source-built owner-records
composition separately compared exact Notes, Review, reading context,
lifecycle and immutable bytes across ordinary restart and protected restore.
The earlier owner-record and finding-decision evidence retains its own scope.

## Executed direct selections

The nine Python E2E selectors ran against the current source-built race
daemon. The separately identified archived executable produced the package
observations above.

- [`test_local_backup_status_replay_corruption_and_protected_restore`](../../tests/e2e/test_copies.py)
- [`test_export_same_path_two_versions_directory_zip_and_plain_tree`](../../tests/e2e/test_copies.py)
- [`test_canonical_f12_export_streams_complete_inventory_without_old_limits`](../../tests/e2e/test_copies.py)
- [`test_local_lost_acceptance_reuses_exact_receipt_and_remote_path_is_refused`](../../tests/e2e/test_copies.py)
- [`test_retained_manifest_prefix_cannot_publish_and_original_snapshot_recovers`](../../tests/e2e/test_headless.py)
- [`test_authoring_backup_restore_old_directory_handle_and_explicit_reopen`](../../tests/e2e/test_authoring.py)
- [`test_owner_records_two_projects_successors_restart_recovery_and_portable_metadata`](../../tests/e2e/test_owner_records.py)
- [`test_review_X11_controls_replay_duplicates_and_lost_ack`](../../tests/e2e/test_review.py)
- [`test_stage_c_unattended_operation_and_older_backup_recovery`](../../tests/e2e/test_stage_c_unattended.py)

The sixteen unique Go race selectors were:

- TestX17FilesystemAndSQLiteCommitFaultsNeverPublishReadyMetadata
- CR1 G1 rollback direction survives every actual interrupted move and profile boundary
- T00905-P4 discovers all four protected authoring and recovery tree classes as indefinite_protected and preserves every byte across enabled retention sweep and GC
- Copies protected restore resumes each durable switch boundary and rolls back health failure with matched identity
- TestX17ReopenRejectsDamagedReferencedBytes
- CR2 G1 damaged prior health rollback terminalizes actual failure and admits a later healthy restore
- T00805 rollback includes every linked finding effect memory and receipt
- T00805 exact finding origin and revision survive coalescing replay and stale admission
- T00805 current pin and Topic rejection preserve legal linked history and obsolete classifications
- AIWF06P actual active source-read ownership survives concurrent GC and coherent backup then releases only its own read pin
- AIWF06R normal older protected restore rotates epochs preserves saved answers and remembered choices and retains a later uncertain attempt without redispatch
- T011WF02 protected restore keeps purpose-aware saved revision and nonempty old records while invalidating the old authoring identity
- TestPinLifecycleReadOutlivesRecoveredJobCancellationAndStaging
- TestProcessKillClaimAndAtomicPublicationRecoverOriginalIntentOnce
- Copies retained verification expectation objects are opt-in while ordinary payload source bytes stay unconditional
- SCAP15 production coherent backup/protected restore and opt-in export preserve selected source bytes while reference-only stays uncopied

## Review and handoff

The passing Task01 Common ran on tree
`548a8a067dbd1b654f922e0462f5f16e7186f6d5`. Its five stages recorded 1,679
Go and 381 Python passing cases, including 120 Python E2E. The exact tree
diff from that source through the clean package commit and this member is
documentation only. Common remains applicable to unchanged product,
runnable test and packaging inputs. The current documentation overlay has
its own validation.
The current member adds verification evidence. Its direct suites cover the
above selection and preserve their distinct execution scopes. The first
focused Go acquisition reported three fixture setup failures due to a
nonphysical temporary parent. AIWF06P, AIWF06R and T011WF02 passed with a
physical private parent.
The other eleven original race cases passed on their first acquisition.
Two separately acquired retained-source cases also passed (SCAP15 and
`Copies retained verification expectation objects are opt-in while ordinary
payload source bytes stay unconditional`), for sixteen unique passing race
cases. The first portable acquisition failed because the script incorrectly
read note anchors from the outer object and was corrected to use the exported
nested anchors. No product changes were made for either harness correction.

The selected current execution is nine direct Python E2E cases, sixteen
focused Go race cases across the recorded acquisitions and the distinct
actual package migration, backup compatibility and portable fixtures above.
The four-path candidate reviewed by Herdr passed documentation integrity
with zero issues and 225 manifest entries. The selected three-role review
requested corrections to that evidence record. Its original advisory and
limits are preserved. The corrected record uses the retained executions
and the additional exact-package isolation check. Its verification covers
the affected documentation and the equivalent product inputs. The
independent final assessment passed all six bounded Goal criteria. The
Coordinator accepted TASK-010-02 under the approved Epic delegation.
TASK-010-03 consumes the same Task01 package pair and owns installed
native and private verification.
