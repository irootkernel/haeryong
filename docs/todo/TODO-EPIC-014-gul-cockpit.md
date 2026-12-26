# Gul cockpit execution dossier

## Purpose and authority

This temporary execution SOT links the requirements for two consumers,
[EPIC-014](../epics/EPIC-014.md) and [EPIC-015](../epics/EPIC-015.md). It owns
no product requirements, identifiers, lifecycle state or evidence verdicts.
[The roadmap](../roadmap.md) and Epic/Task frontmatter remain authoritative.
Follow the [execution protocol](../execution-protocol.md), the
[owner direction](../decisions.md#owner-amendment-2026-11-29-gul-cockpit-service-profile-and-trusted-ui-retirement)
and the [requirements](../requirements.md#planned-gul-cockpit-service-profile-and-trusted-ui-retirement).

[EPIC-014](../epics/EPIC-014.md#canonical-outcomes) is completed (`93391df`) and its durable outcomes are promoted; this dossier stays retained for [EPIC-015](../epics/EPIC-015.md), which is `in_progress` (all five member Tasks delivered; Epic closeout awaits Whole-Epic Validation and Master acceptance) with [TASK-015-05](../tasks/EPIC-015/TASK-015-05.md) verified against rebuilt Gul E32-T3 (`5624be70`; see [cockpit-real-gul-gate.md](../testing/cockpit-real-gul-gate.md)), [TASK-015-01](../tasks/EPIC-015/TASK-015-01.md) completed under Master's `2026-12-26` parity disposition (see [gul-parity-record.md](../testing/gul-parity-record.md) and [verification-migration.md](../testing/verification-migration.md)), [TASK-015-02](../tasks/EPIC-015/TASK-015-02.md) completed (see [trusted-ui-retirement.md](../testing/trusted-ui-retirement.md)), [TASK-015-03](../tasks/EPIC-015/TASK-015-03.md) completed (see [companion-screen-retirement.md](../testing/companion-screen-retirement.md)), and [TASK-015-04](../tasks/EPIC-015/TASK-015-04.md) completed (see [epic-015-headless-retirement-gate.md](../testing/epic-015-headless-retirement-gate.md)). [EPIC-010 Canonical Outcomes](../epics/EPIC-010.md#canonical-outcomes)
retain their original qualifications. Execution rechecks each predecessor at
its committed revision.

## Scope origin

The scope comes from Master's cross-tool decisions of 2026-11-28 and
2026-11-29 on making Gul the Aquarium cockpit. Appendix A of the shared
specification cited in [EPIC-014](../epics/EPIC-014.md#shared-specification)
is their record, and the decision numbers below refer to it. The Gul
coordinator relayed the final scope on 2026-11-29, and Master approved every
recommendation in Haeryong's feedback on the direction (D18). The durable
records are the owner amendment linked above and that specification. Message
broker records are not tracked evidence.

Decisions that shape these Epics:

| Decision | Effect on Haeryong |
| --- | --- |
| D6 | The interface text lives in the Gul repository. Haeryong cites its path, version and commit. |
| D7 | Haeryong keeps its v1 envelope and declares it. No `/api/v2`. |
| D8 | Error metadata is a static per-code table. Error responses keep their shape. |
| D9 | Client-context headers are advisory and recorded for audit. Gul alone enforces origin and step-up. |
| D10 through D13, D25 | Context ref merge order, bounds, identity rules, the project ref and the ambient-variable rule. An unparseable ambient variable is ignored as a whole, and each invalid ambient ref is dropped individually with one diagnostic. |
| D14 | Gul registers one Haeryong instance by explicit socket and a pinned identity. |
| D15 | The additive service profile comes first. Retirement is a separate later Epic gated on Gul parity. The Companion is frozen now and retired there. |
| D16 | Haeryong exposes the remote set it proposed. Destructive operations need Gul's step-up. |
| D17 | Registration follows this repository's rules, in one commit, with no push. |
| D18 | Haeryong's own recommendations are approved, including the Epic order. |
| D21 | The Epic order lives in the roadmap. It reached EPIC-012 when this registration was rebased onto the EPIC-013 registration: EPIC-012 now depends on EPIC-014. |
| D31 | The independent review of the registrations was applied by amending this registration. Items for first Tasks are listed in [Review items for first Tasks](#review-items-for-first-tasks). |
| D33 | Gul manages no Haeryong process. It may forward a user-confirmed, stepped-up configuration plan and commit from the Mac, which Haeryong carries out itself. |
| D39, D45 | The assembled run against a real Gul shell is TASK-015-05, the first Task of EPIC-015. Under D45 it runs against the Gul release that Gul's E32-T3 produces, and Gul verifies the delivered EPIC-014 in its own E21. EPIC-014 closes on TASK-014-01 through TASK-014-05, so EPIC-012 does not wait for Gul. |

Approved answers to Haeryong's questions:

| Question | Approved answer |
| --- | --- |
| Authority Gul holds | A peer-authenticated cockpit principal on the socket, acting as the owner under a class ceiling. A paired owner bearer is the interim path for Gul's first read-only Library. |
| Step-up | Gul alone enforces it. Haeryong keeps plan-and-confirm and records the declared strength. D-08 stays. |
| Remote rendered content | Per-version mappings with Gul's shell as parent, the inert fallback for unmapped versions, and a Gul-published origin family deferred. |
| Companion | Frozen now, retired in EPIC-015. |
| UI code | A published screen build now, ownership transfer when EPIC-015 closes. *(Superseded 2026-12-17: Gul owns all Aquarium UIs natively under its own design system; no React screen-source handover occurs in `EPIC-015`, and Haeryong retires its own screens in `TASK-015-03`.)* |
| First remote write scope | As listed in [EPIC-014](../epics/EPIC-014.md#remote-scope). |
| Order | EPIC-013, then EPIC-014, then EPIC-016, then EPIC-017, then EPIC-018, then EPIC-019, then EPIC-012, then EPIC-015. |
| Envelope | The v1 envelope as it is. |

## Ordered ownership and acceptance

The dependency chain is EPIC-010 -> EPIC-013 -> EPIC-014 -> EPIC-016 -> EPIC-017 -> EPIC-018 -> EPIC-019 -> EPIC-012, and
EPIC-015 depends on EPIC-014 and EPIC-012. Within each
Epic, execute the Tasks in dependency order: numeric order in EPIC-014, and
TASK-015-05 first in EPIC-015, then TASK-015-01 through TASK-015-04.
Each linked Task owns its complete original observable assertion set; this map
adds no second acceptance engine.

| Owner | Required outcome and canonical handoff | Original assertions |
| --- | --- | --- |
| [TASK-014-01](../tasks/EPIC-014/TASK-014-01.md) | ADR-010, contract amendments, the operation manifest and error table with their check; [authentication](../contracts/authentication.md), [HTTP](../contracts/http-api.md), [schemas](../contracts/schema-registry.md) | T-014-01-01 through T-014-01-05 |
| [TASK-014-02](../tasks/EPIC-014/TASK-014-02.md) | Socket listener, peer check, cockpit principal, discovery routes, client-context audit; [authentication](../contracts/authentication.md), [jobs and events](../contracts/jobs-events.md), [data model](../data-model.md), [security](../operations/security.md) | T-014-02-01 through T-014-02-08 |
| [TASK-014-03](../tasks/EPIC-014/TASK-014-03.md) | Shell-origin registry, handoff and redirect, `content_origins`, principal-ended close; [viewer protocol](../contracts/viewer-protocol.md), [configuration](../contracts/configuration.md), [deployment](../operations/deployment.md) | T-014-03-01 through T-014-03-09 |
| [TASK-014-04](../tasks/EPIC-014/TASK-014-04.md) | Host transport seam and the consumable screen and viewer build; [UI contract](../ui/README.md), [screens](../ui/screens.md), [architecture](../architecture.md) | T-014-04-01 through T-014-04-06 |
| [TASK-014-05](../tasks/EPIC-014/TASK-014-05.md) | Context refs on imports, versions and jobs, CLI and skill inputs, and the Epic's assembled offline evidence, gate record and producer delivery record; [CLI](../contracts/cli.md), [import workflow](../contracts/import-workflow.md), [schemas](../contracts/schema-registry.md), [data model](../data-model.md), [common test contract](../../TESTING.md) | T-014-05-01 through T-014-05-09 |
| [EPIC-014 exit](../epics/EPIC-014.md#exit-gate) | Complete member assertions and integration seams, independent original-goal assessment, actual Master overall acceptance before closeout | Epic assembled goal and exit |
| [TASK-015-05](../tasks/EPIC-015/TASK-015-05.md) | First EPIC-015 Task (done; [cockpit-real-gul-gate.md](../testing/cockpit-real-gul-gate.md)): real Gul shell observation against cleanly rebuilt Gul E32-T3 (`5624be70`), boundary checks, regression set, gate record; [testing profile](../testing/epic-019-verification-profile.md), [common test contract](../../TESTING.md) | T-015-05-01 through T-015-05-06 |
| [TASK-015-01](../tasks/EPIC-015/TASK-015-01.md) | Inventory and move of browser-driven checks, `R2-04` parity-for-retirement record, restated common test contract (done; [verification-migration.md](../testing/verification-migration.md), [gul-parity-record.md](../testing/gul-parity-record.md)); [common test contract](../../TESTING.md) | T-015-01-01 through T-015-01-05 |
| [TASK-015-02](../tasks/EPIC-015/TASK-015-02.md) | Removal of shell serving, browser pairing, browser-only configuration, and `EPIC-017` Tailscale switch retirement, with schema rev `35 -> 36` migration and HMAC loopback `POST /local/v1/owner-sessions` (done; [trusted-ui-retirement.md](../testing/trusted-ui-retirement.md); Option A contract pins preserved for Gul `E32-T3` `5624be70` until post-cutover `E33-T1`); [requirements](../requirements.md), [authentication](../contracts/authentication.md), [HTTP](../contracts/http-api.md), [configuration](../contracts/configuration.md) | T-015-02-01 through T-015-02-08 |
| [TASK-015-03](../tasks/EPIC-015/TASK-015-03.md) | Companion (`desktop/`), native facade, Companion origin allowances, Haeryong web screen sources, `frontend/consumable/`, and 33 legacy browser drivers retired after Gul `5624be70` parity (no screen handover under D53), headless-only packaging, retained `haeryong-loader-v3` (`/__haeryong/loader.js`) verified with `-race` fixture and real Gul `5624be70` (done; [companion-screen-retirement.md](../testing/companion-screen-retirement.md)); [deployment](../operations/deployment.md), [release checklist](../operations/release-checklist.md), [operator guide](../user/operator-guide.md) | T-015-03-01 through T-015-03-05 |
| [TASK-015-04](../tasks/EPIC-015/TASK-015-04.md) | Migrated-profile proof across all three predecessors (`v0.1.0` rev `29` rebuilt from tag `4677c3e0`, `k10-haeryong-epic018` rev `31`, and `haeryong-epic012` rev `35` -> rev `36`), real Gul `5624be70` walkthrough, service-side + protected-restore + fault sets, release/operator/limitation docs, sequential `make test` + `make test-deploy`, assembled Epic gate record (done; [epic-015-headless-retirement-gate.md](../testing/epic-015-headless-retirement-gate.md)); [backup and recovery](../operations/backup-recovery.md), [known limitations](../operations/known-limitations.md) | T-015-04-01 through T-015-04-05 |
| [EPIC-015 exit](../epics/EPIC-015.md#exit-gate) | Complete member assertions and integration seams, independent original-goal assessment, actual Master overall acceptance before closeout | Epic assembled goal and exit |

## Cross-task entry and safety boundaries

EPIC-014 is additive. Until EPIC-015 delivers, every Task must leave the
trusted web UI, Browser Connect pairing, the CLI, the owned skill and the
Companion working as accepted. A Task that cannot do so stops and records the
conflict.

TASK-014-01 through TASK-014-05 start no Gul process and are verified offline.
A fixture shell used in TASK-014-03 proves the renderer boundary only. It is
not a Gul observation, and the accepted G-AUTH and G-VIEW evidence does not
transfer to any other shell.

EPIC-014 closes on its own five members, and TASK-014-05 records the producer
delivery with the Epic gate record. Gul's gate K2 opens when EPIC-014 is
delivered, and Gul integrates and verifies that recorded delivery in its own
E21, so EPIC-012 does not wait for Gul. TASK-015-05, the first EPIC-015 Task,
later runs against the Gul release that Gul's E32-T3 produces. Gul's E32,
opened by its gate K8 when EPIC-012 is complete, also supplies the parity
preflight that the EPIC-015 removal Tasks require.

TASK-015-05 and the EPIC-015 removal Tasks each start only after their recorded
external preflight passes. A preflight reads Gul's published documents and version
output; it installs and starts nothing. A missing item is a failed preflight,
not a reason to weaken a boundary or remove a surface early.

The socket peer rule is the single exception to the rule that a local peer is
not a principal. Loopback TCP without a credential, a missing Origin and a
forwarded header keep granting nothing. Client-context headers never change an
authorization result.

Renderer origins are never reassigned, never equal a shell or management
origin, and no credential enters a frame. The owner registers shell origins
through a local configuration plan on Haeryong's own local path; no client
registers itself. The cockpit socket refuses to create, commit or replay a
plan that changes a shell origin or its route template.

Remote eligibility is set per operation, never from a class. Session revoke
and every `admin_config` operation stay on the local origin. The shared
specification's first-release remote scope was a ceiling that a manifest
alone could not widen; under the [2026-12-17 owner amendment](../decisions.md#owner-amendment-2026-12-17-gul-single-ui-ownership-single-external-gateway-and-narrowed-epic-018-readiness),
Master explicitly promoted remote Gul Draft Preview (`/rd/`), Draft Publish,
and `POST /api/v1/drafts/{id}/reject` while waiving a pre-`TASK-018-01` Gul
shared-specification commit during Gul `INIT-06` and enforcing generic
`!op.Remote` `403 FORBIDDEN` denial server-side on `Aquarium-Origin: remote`.

Context refs never enter an identity, a digest, an idempotency key or a prompt,
and the daemon never reads the ambient variable.

Nothing is removed in EPIC-015 before TASK-015-01 has given its check a new
home and Gul parity is recorded. Historical evidence for the trusted web UI and
the Companion keeps its original scope.

Keep bearers, principal references and private bodies out of logs, events and
committed evidence. A Gul installation, service
startup, a network or proxy change and a release each need their own scoped
authorization. This dossier grants none of them, and it grants no product
implementation, staging, commit or publication.

## External dependency and open design decisions

Gul's repository owns the shared specification, the shell, the router and its
schedule. Haeryong's needs from Gul are a fixed local shell origin, a fixed
private shell origin, a streaming proxy without body caps, an implementation of
the viewer protocol and a principal-ended call. A change to the cited interface
version needs an owner decision and a matching update in the Epic.

These decisions are deliberately left to the owning Task, with the reason
recorded when made:

| Decision | Owner |
| --- | --- |
| The socket path inside the profile and the stale-socket rule | TASK-014-02 |
| How the cockpit ceiling is represented in the scope model | TASK-014-02 |
| The audit record shape for client context and its retention | TASK-014-02 |
| The settings shape of the shell-origin registry and its route template | TASK-014-03 |
| The wire shape of the principal-ended call | TASK-014-03 |
| The package format, versioning and digest of the consumable screen build | TASK-014-04 |
| Which records beyond imports, versions and jobs carry refs | TASK-014-05 |
| How existing browser device sessions end at migration | TASK-015-02 |
| What happens to an installed Companion and its stored credential | TASK-015-03 |

Not established at registration:

- The schema revisions these Epics add. EPIC-012 may also add revisions, so no
  number is reserved.
- Whether Gul's shell can frame local renderer origins from its desktop shell
  without a fixed loopback origin of its own.
- Whether remote reading of arbitrary versions is needed often enough to
  justify a Gul-published origin family. Inherited direction D-10 does not
  authorize a custom domain or a wildcard certificate.
- The release that carries each Epic. EPIC-015 is a breaking change to the
  released primary path.
- Any observation of Gul's actual behavior. The Gul repository reported its
  design; Haeryong has verified none of it.

## Review items for first Tasks

An independent review of the cockpit registrations ran on 2026-11-29, and
Master decided to apply it by amending the registration (D31). The corrections
that could be made in the plan are made in the Epics and Tasks. The items below
are real gaps that the owning Task settles. Each statement is the review's, as
its verifiers confirmed it; the owning Task rechecks it against the source
before acting. An open Master question is recorded and not decided here.

| Review ID | Statement | Owning Task | Open Master question |
| --- | --- | --- | --- |
| R1-01 | Gul's session cookie is host-only, so the browser also sends it to a renderer port on the same Tailnet host. A distinct origin alone does not keep the credential out of renderer requests. | TASK-014-03, with Gul's E20-T2 | Give the shell or the renderer a distinct hostname, or accept the residual risk with strict Origin and Sec-Fetch checks in Gul |
| R1-17 | `content_origins` is one flat set. Publish typed local, upstream and remote bindings, so a shell builds its frame and form policy from the delivery origin of the session, and state how a mapping change invalidates a selection. | TASK-014-03 | None |
| R1-18, R2-18, R3-07 | Renewal sets a fresh deadline without checking the old one, and stream progress extends the lease, so a delivery can outlive a principal whose end signal was lost. Define the deadline check on renewal, retrieval and streaming, renewal only by the principal that opened the session, and the order against an in-flight open. | TASK-014-03 | None |
| R1-19 | The contract digest has no byte rule for a machine contract made of several files, and does not say whether the manifest and the error table are covered by the pinned identity. | TASK-014-01 | None |
| R2-07 | `ai.enabled` is not the permission for remote AI spending, and neither plan says where that permission is recorded. | TASK-014-01, with Gul's E21-T1 | Answered by Spec item 13, see below |
| R3-09, R1-32 | A successful owner read can carry a host path, for example in the configuration view. Publish field sensitivity for successful responses so that Gul keeps such fields on the Mac. | TASK-014-01 | None |
| R3-10 | `SERVICE_RECOVERING` is returned both as retryable and as not retryable today. One static table row cannot equal both bodies while no existing response changes. Inventory the code, status and retry combinations by branch and reconcile them before publishing the table. | TASK-014-01 | None |
| R3-15, R2-12, R1-10 | The interim paired bearer is a full owner credential. Nothing records its revocation and local removal when Gul moves to the socket, or forbids falling back to it after a socket failure. | TASK-014-02, with Gul's E21-T1 | None |
| R1-26, R1-28 | Sixteen refs of 256 bytes exceed the 4,096-byte carrier bound, and the precedence between the client-context header and the request field is unstated. Follow the shared specification's rule once it is fixed, and test both cases. | TASK-014-05 | None |
| R2-04 | Parity for retirement needs one record tied to the Gul release, the screen build digest and the capabilities observed. Gul's E32-T2 parity preflight and the TASK-015-05 record are inputs to it, not that record. *(Amended 2026-12-17: ties to the verified Gul-native UI release and post-`EPIC-018`/`EPIC-012` Haeryong API/manifest digests rather than a Haeryong screen build digest. Resolved 2026-12-26 in [gul-parity-record.md](../testing/gul-parity-record.md) under Master's [2026-12-26 Owner amendment](../decisions.md#owner-amendment-2026-12-26-gul-e32-t2-parity-disposition-and-adopted-e32-t3-release-for-epic-015-cutover).)* | TASK-015-01 (resolved) | None |
| R3-22 | Remote renderer delivery is gated today by `network.remote_enabled` and `network.external_base_url`, which are private-proxy settings that EPIC-015 removes. Name the setting that authorizes remote delivery afterwards, preserve the owner's exposure choice in migration, and observe a mapped remote render with renewal and an unmapped fallback on the migrated profile. *(Resolved 2026-12-16/17: `EPIC-017` removed per-version `renderer_mappings` and made remote Gul delivery independent of `network.remote_enabled`, authorized solely by registered remote `shell_origins` under Gul's single external gateway; `TASK-015-02` retires `EPIC-017`'s Tailscale switch while preserving `shell_origins`.)* | TASK-015-02 and TASK-015-04; TASK-014-03 adds no new dependency on those settings | None |
| R2-05, R3-05 | TASK-015-03 hands the screen source to a receiving Gul revision, and no Gul Task owns receiving it. *(Resolved 2026-12-17: screen-source handover retired under Master's single-UI-owner decision; Gul owns its native UI independently and `TASK-015-03` retires Haeryong screens directly after Gul parity.)* | TASK-015-03 (closed by 2026-12-17 amendment) | Resolved |

### TASK-014-01 resolutions

- R1-19 uses the [single-file schema byte rule and separate manifest pin](../contracts/schema-registry.md#aquarium-native-envelope-and-digest).
- R2-07 uses [Master's Mac-local default-off permission](../decisions.md#owner-amendment-2026-12-03-gul-interface-revision-and-cockpit-policy)
  and the provider cost/capability markers. The [Gul E21 handoff](../epics/EPIC-014.md#gul-e21-router-handoff) owns enforcement.
- R3-09 and R1-32 use [explicit operation-level sensitivity allowlists](../testing/cockpit-operation-contract.md#response-sensitivity).
- R3-10 uses the [native error branch audit and one conservative static row per code](../contracts/schema-registry.md#r3-10-error-branch-audit).

### TASK-014-02 resolutions

- R1-10 and R2-12 keep the interim Gul bearer scoped by operator use to the
  registered loopback Library read. The credential itself holds full Haeryong
  owner authority. At Gul E21-T1 cutover, revoke the exact paired device session
  and remove the local bearer from Gul.
- R3-15 displays `unavailable` after a socket failure. The socket cutover has
  no credential fallback. The [transition procedure](../operations/security.md#cockpit-socket-and-gul-transition)
  records the operator boundary. Gul owns its E21-T1 client behavior.

### TASK-014-03 resolutions

- **R1-17:** Publish both the flat sorted origins and typed local, upstream and
  remote bindings. Re-read Describe on policy or ledger invalidation, on
  resync, on reconnect and before Open.
- **R3 cookie and redirect:** Distinct external slots keep independent browser
  contexts isolated. An authorized handoff can evict a known ended or expired
  slot after login. Ambiguous top-level navigation ends in plain-text 403.
  Only the Reader destination changes. The existing page, query and fragment
  encoding remains aligned with Gul `057ea9ca`.
- **R3 authority and evidence:** Principal End is socket-only and retains a
  35-minute tombstone, with a regression for TCP bearer rejection. The
  registry is local-only through plan, commit and stored receipt replay.
  Current exact contract pins and the offline fixture-shell scope are linked
  from [the C1 evidence record](../testing/cockpit-renderer.md).

### TASK-015-01 resolutions

- **R2-04:** [gul-parity-record.md](../testing/gul-parity-record.md) binds rebuilt
  Gul E32-T3 (`5624be70`, `Gul.app/Contents/MacOS/gul` `c32a0c7a...`,
  `package-manifest.json` `45458495...`, `"Aquarium interface set v1"` Rev
  `1.7.0`), the verified `efee198..5624be70` Gul commit lineage, post-`EPIC-018`/
  `EPIC-012` Haeryong contract digests (`777ff85`), Master's `2026-12-26`
  6-item CLI/API disposition and `EPIC-012` `d480e563` live-AI satisfaction,
  and all preserved unexercised/`Indeterminate` disclosures.
- **Verification migration & downstream handoff:**
  [verification-migration.md](../testing/verification-migration.md) inventories
  all shell, pairing, `EPIC-017` exposure, Companion, and `EPIC-012` checks with
  one classification per row, delivers UI-free moved checks (`M-01`–`M-07`) with
  10 individual deliberate-break proofs (`DB-01`–`DB-10`), restates
  [TESTING.md](../../TESTING.md#epic-015-restated-common-test-contract-task-015-01),
  hands off headless local-control CLI owner token issuance and `check_purpose.py`
  unit-test coupling to `TASK-015-02`, and defers top-level `/r/` fallback
  (`renderer/handler.go:400-414`) to `TASK-015-03` (preserving `TASK-015-02`'s
  no-renderer-change scope).

### TASK-015-03 resolutions

- **Companion disposition & removal:** Deleted `desktop/` completely, removed
  `Haeryong-Companion-Origin` and former Companion origin (`http://127.0.0.1:9271`,
  `wails://`, `wails.localhost`) handoff/framing allowances while keeping port
  `9271` permanently reserved, converted unconfigured-shell top-level `/r/`
  deflection to inert `403 text/plain`, moved `packaging/build_macos.py` to
  headless-only archives (zero Wails/Xcode/Node), removed `desktop/readerfacade`
  from `deploy-e2e-ui`, and documented manual macOS Companion bundle and
  `~/Library/Application Support/Haeryong/desktop/credential-<16hex>.json`
  removal (noting Companion used neither macOS Keychain nor `--client-dir`)
  in [operator-guide.md](../user/operator-guide.md#removing-a-previously-installed-haeryong-companionapp)
  (Haeryong deletes nothing outside its own profile).
- **Web screen retirement (D53) & retained loader:** Deleted Haeryong web screen
  sources, `frontend/consumable/`, React dependencies, and 33 legacy browser
  drivers without screen-source handover to Gul; retained reproducible
  `haeryong-loader-v3` (`/__haeryong/loader.js`, SHA-256 `d310fd58b634...`) with
  Node-free drift verification (`test_repo_drift_contracts.py`), `-race`
  `check_cockpit_renderer.py`, and real-Gul `5624be70` multi-page render proof
  in [companion-screen-retirement.md](../testing/companion-screen-retirement.md).

## Verification and downstream handoff

Map every original assertion to production behavior, focused checks and
canonical documents. Required common checks use the current common contract
until TASK-015-01 restates it. Offline socket checks, fixture-shell checks and
real Gul observations keep their separate scope, and none substitutes for
another. No route, setting, schema or removal is advertised before its
implementing delivery.

No later Epic is registered. Physical second-device, mobile and sleep and wake
qualification are not part of either Epic and need their own adopted owner.

## Closeout lifecycle

Keep this dossier current during member delivery. At EPIC-014 closeout, promote
that Epic's durable integration and handoff information to its canonical owners
and replace its Detailed SOT link with Canonical Outcomes; the dossier stays for
EPIC-015. At EPIC-015 closeout, do the same for that Epic. Inventory all
canonical consumer references before deletion. Retain the dossier while either
consumer remains non-terminal or still references it; last-consumer deletion and
TODO-index removal require the approved closeout deletion envelope and actual
Master overall acceptance. This design delivery does not retire the dossier.
