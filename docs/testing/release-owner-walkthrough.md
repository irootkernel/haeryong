# TASK-010-05 release owner walkthrough

- **Task:** [TASK-010-05](../tasks/EPIC-010/TASK-010-05.md)
- **Implementation status:** Verification and operator documentation complete
- **Evidence status:** `pass` for the recorded scoped walkthrough and affected checks
- **Release source:** `aa635ff53bfac8f172f5312d81ddf74d071d6e8e`
- **Environment:** macOS ARM64 27.0.1 (26A434), matching headless/Companion `0.1.0-rc.5`,
  Chrome 158.0.8127.37, same-host private Tailscale Serve. The Serve executable version was unrecorded.
- **Roles:** Coordinator and Task Operator acquired the scoped observations. An independent Evaluator
  compared the two saved outputs with their original pinned source. Raw evidence and captures remain private.

The [operator guide](../user/operator-guide.md) and [known limitations](../operations/known-limitations.md)
cover the qualified scope and record the remaining deployment and usability limits.

## Installed release observations

The clean RC.5 distribution is the matching daemon and companion built from
`aa635ff53bfac8f172f5312d81ddf74d071d6e8e`. The [archived checksums and toolchain](release-recovery-qualification.md#actual-outcome)
identify the macOS ARM64 release. The headless archive SHA-256 is
`a7a532b2a741b5f662951d058d2bebe8cd12204db6f3431f4c4514bd5f915a0c`.
The Companion archive is `cf7beb99306226bbc26576d6aa0549e421b03bc1eb6a07d686b6092500378d3e`.
The daemon is `c0a98f6c8a33d650c58e2f0d9eb462f1dc98c8c03ff92affef4011ec5a70fcd9`
and the native executable is `86fc7d26ee1013870691584a4ad50884e4a32811845c628794c776802452eb47`.
The scoped walkthrough uses the same installed package, profile-bound
per-user LaunchAgent and exact separately verified Codex 0.164.0 binary. The first authenticated
`providers status` read completed with exit 0 and returned `ready`, `chatgpt`, `ordinary_usage_allowed=true`
and `read_only=true` before any live dispatch. The observed model was `gpt-6.2-sol` with `high` effort.
Native input telemetry and catalog-backed proof of model access were unavailable in that status response.
Provider usage, actual input observation and semantic answer support require their own evidence.
Two earlier preflight wrapper failures were in response parsing. Their separate disposable LaunchAgents
were uninstalled. The successful status capture used a fresh bound installation.

| Flow | Expected evidence on the installed selected package | Current observation |
| --- | --- | --- |
| Connect and pin | Exact LaunchAgent and package identity. Authenticated zero-model `providers status` before any live product call. | `pass` on the scoped installed daemon. |
| Read two projects | Open exact Mulgae and Gaori versions. Check cross-project reference, backlink, interactive page and distinct evidence states. | Private Chrome and the controlled archived Wails client passed the pinned round trip. Private Chrome and a separate macOS WebKit view of the installed web Reader reproduced both authored interactions. |
| Keep personal state | Keep Review for the whole version and Notes for the exact page and region. Check purpose-filtered results. | CLI and API verified Review. The installed API, private web Reader and controlled Wails read the exact stored G12 Note. Wails also verified the Library purpose filter. The original Review survived Trash/Restore and the new version remained unreviewed. |
| Generate or revise | Verify a saved owned-skill generation draft and its purpose. Exercise profile-local authoring and explicit publication as a separate authorized action. | The corrected live attempt saved a ready `explanation` draft after the original failure. A separate offline local-authoring operation published a new immutable version explicitly. |
| Ask | Submit one exact cited Ask. Inspect the saved answer, supplied source and material claim support separately. | The original attempt failed. The corrected live attempt saved one cited final answer on the exact pinned page and region. Independent source assessment passed for its claims. Private Chrome, controlled Wails and the separate WebKit view reopened the saved answer and citation without resubmission. |
| Maintain | Inspect manual and scheduled work, exact occurrence outcomes and retention status. | One manual scan and one real schedule occurrence passed with zero additional provider attempts. The fixture returned to manual mode. |
| Reconnect privately | Verify trusted private HTTPS management, remembered session and mapped Reader return on the selected browser. | Private Connect, remembered Chrome reload and two exact mapped Reader opens passed. The earlier unmapped version returned its typed fallback. |
| Copy and recover | Trash and Restore exact document state, verify a host-local backup and export complete selected content. | Actual Trash/Restore, verified coherent backup and exact four-file ZIP export passed. Task02 supplies the separate protected backup-restore trial. |

## Installed offline work

Both release-pinned source projects had their original four-file results imported into the same installed
library with `purpose=explanation`. The Gaori `gaori/lifecycle.html` G12 reference resolved to the exact
Mulgae `recovery/compose.html` M11 version and region. An inverse backlink returned the same edge. An
owner Note on G12 retained its exact anchor. The CLI and HTTP readbacks checked both admitted versions,
retained source verification, Review and files. Fourteen installed command selections passed, covering
headless and companion versions, owner status, purpose filters, file lists, references, Review and retention.
Package validation and the actual imports were recorded separately. The first command-parity acquisitions
failed in the driver's bundle path lookup, response-envelope parsing and directory-entry handling. The
corrected driver completed the selected 14 commands.

The native local-authoring CLI opened its owned profile-local work root for a separate Gaori document,
saved a complete draft without a provider attempt and published the revision explicitly. Both versions
retained exact file digests. Trash stopped reads while the document was hidden. Restore recovered both
immutable versions and preserved Reviewed on the original. The new version stayed Unreviewed.
The subsequent host-local backup and its verifier completed. The Mulgae ZIP retained all four original
file SHA-256 digests. [Release recovery qualification](release-recovery-qualification.md) records the separate
protected restore and directory-export checks.

A manual structural scan and one actual 60-second interval occurrence completed on the installed
service. They created no provider attempt. The scheduler returned to manual with no next due occurrence;
retention reported indefinite periods and automatic purge disabled. The approved provider-disclosure
settings used by the live smoke were removed before restoring this maintenance posture.

One temporary Tailscale Serve HTTPS route reached the installed management API. It required private owner
pairing, returned 401 before pairing, and retained the same remembered Chrome session through reload.
The selected version reported `renderer_remote_ingress` without creating a renderer. The first configuration
preview was refused because the configured loopback listener and runtime port differed. A plan binding the
actual listener passed, and the same library returned ready after restart. The fixture device session was
revoked, its private browser closed, the temporary Serve route removed and the prior configuration restored.

The matching sealed companion reports the exact release version. The console was locked during the
initial acquisition. That acquisition reached neither a Wails Library nor a Reader session and created
zero renderer reservations.

After the bounded verification, the exact fixture daemon stopped and its LaunchAgent uninstalled. The
owned listener was released and Serve returned to its verified baseline. The private test library remains
stopped for resumption.

After the subsequent approval, the same fixture library was reinstalled with two exact private renderer
mappings. Chrome 158.0.8127.37 reached the two selected Reader versions, loaded their separate CSS
assets and reproduced their authored JavaScript interactions. It also verified that the renderer lacked
trusted host DOM, native bridge and owner bearer access. Pairing and remembered reload passed. Each
of the two approved immutable versions acquired its own permanent test-origin reservation when its first
mapped Reader open succeeded. No additional version acquired one.

In the same approved private Reader pair, a second Chrome session opened the saved Mulgae Ask from
history and read the original question and final body. The final body matched its recorded SHA-256. The
Reader showed the exact README path, digest and `daemon_supplied` provenance. The retained-source
action was disabled for the reference-only source. Gaori G12 displayed its exact Reviewed state and
anchored Note. The authored forward link opened Mulgae M11, and the trusted backlink returned to
Gaori G12. That browser session submitted zero provider calls. It was revoked and closed afterwards.

The console recheck still found a locked screen during the private Chrome acquisition, so that run did not start the
sealed Wails Reader. Cleanup explicitly closed all eight ephemeral renderer deliveries, removed the
three temporary Serve routes and recovered the exact prior route baseline. The owned LaunchAgent and
its listeners were removed. The stopped private profile preserves the two approved immutable origin
bindings for the remaining Wails check.

After Master unlocked the console, the same profile restarted with the Serve routes off. The sealed
Wails app displayed the exact Gaori and Mulgae version headers and requested page paths, using its
archived native assets. Gaori displayed the seeded Reviewed state. A scoped scroll in Mulgae did not
bring the authored frame into view. No further provider call or origin reservation was made.

The Wails runs used verified remembered access. Earlier [Task03](installed-reader-qualification.md#companion-and-cleanup)
proved protected native pairing through the production typed path and ordinary remembered attach.
Ordinary first-device pairing through the Wails UI remains `unverified` in this walkthrough.

Master assigned the remaining walkthrough to the agent. During the subsequent locked-console run, the
agent exercised the archived Wails executable on the same installed service with byte-identical shipped
JavaScript and CSS. The isolated test entry added control and observation for the trusted UI. Both exact
native Reader opens loaded their authored child, located the requested region and preserved host/child DOM
separation. The controlled Library selected `explanation` and returned both corpus documents. Selecting
`plan` returned no documents. Gaori displayed the exact stored Reviewed state and G12 Note, including the
Note body and anchor. The first attempts to select saved Ask and Links did not complete during the
controlled run. A focused follow-up opened the visible Ask and Links tabs and completed those checks.
Wails read the saved exact final answer and showed its source path, digest, provenance and unavailable
retained-source action. Gaori G12 opened Mulgae M11 from its authored reference, and the backlink
returned to the exact Gaori anchor.

A separate macOS WebKit view (build `22625.1.29.11.28`) opened the installed web Reader at the exact two
versions. The agent changed the authored controls in each isolated frame. Mulgae M11 changed to the
expected `status_required` illustration and Gaori G12 changed to the expected cancellation illustration.
Both loaded their authored CSS and denied access to the trusted host DOM and owner bearer. The native
bridge was absent from both frames. These authored-control observations apply to the WebKit web Reader.
The two ordinary Wails opens and the controlled native observations have their separate scope above.

In the same installed WebKit client the agent opened the exact completed Mulgae Ask, read its final
answer, checked the disclosed citation path and SHA-256, and verified that the unavailable retained
source action stayed disabled. The Gaori Review and G12 Note opened with the stored values. The
trusted Links controls followed the resolved reference to Mulgae M11 and returned by backlink to
Gaori G12. The `explanation` and empty `plan` Library filters passed. These two WebKit runs made zero
provider dispatches and allocated no additional permanent renderer origin.

Cleanup closed all 17 scoped local render deliveries with HTTP 204. The owned Wails process exited,
the fixture LaunchAgent was stopped and uninstalled, and its management, companion and two renderer
listeners were released. The Serve route baseline was unchanged. All four provider transports remained
closed, with zero pending reconciliation or orphan records. The private test library remains stopped.
The 17 local closes cover the controlled Wails and separate WebKit phase. The earlier mapped private
Chrome phase closed eight deliveries. The initial route trial removed one managed origin, and the
separate mapped test removed three routes. Each phase independently restored its pre-test route baseline.

## Live smoke outcome

The original Mulgae Ask used the exact pinned `recovery/compose.html` M11 and predeclared README evidence.
It authenticated, returned a durable 202 and saved the exact question. The CLI then exited 5 and the job
paused as `provider_failed`. One native attempt was recorded as dispatched and terminal failed. Reading
back the original key and question produced zero saved answers and citations, with no new execution.
The daemon supplied the selected pinned source file. The provider reported no native input telemetry.

The separate Gaori generation selected one exact pinned integration-guide source file and an `explanation`
draft. Its original operation also returned 202 and consumed one attempt, which terminated with `provider_failed`
and CLI exit 5. The draft remained preparing with no saved result or publication. The two accepted native
requests have definitive failed attempt dispositions. Admission and provider status established the installed
route and account scope. Neither attempt supplied the positive saved result required for this smoke.

The adapter's normalized error was `provider_failed`. The initial diagnostic found no matching thread log.
A later read of the exact retained `task_complete` error for each failed turn identified HTTP 400
`model_not_found`. Codex rejected `gpt-6.2-sol` for this ChatGPT-account route. The installed status and
catalog had established route readiness without establishing model access on that account.

Under the [bounded retest amendment](../decisions.md#owner-amendment-2026-11-25-bounded-epic-010-installed-smoke-retest),
Master approved up to two additional live requests, one Ask and one generation, and two
permanent test renderer reservations for the exact fixture versions. The two original attempts remain
part of the accounting. The retest keeps the same Codex 0.164.0 binary and ChatGPT account, uses new
operation IDs and explicitly selects `gpt-6.1-sol` / `high`. Before each corrected request, an authenticated zero-model `providers status` read returned ready.
The exact reinstalled LaunchAgent instance and Codex binary digest matched the scoped selection.
The attempt counts before the Ask and generation were two and three respectively. Each read left its
count unchanged, and subsequent execution remained within the same bound ChatGPT account route.
The CLI request JSON set `model` and `effort` explicitly. Catalog listing was observed separately.
The selected model had previously been used with the [same pinned application transport](mobile-reader-workflows.md#actual-approved-application-ask).

Both corrected operations completed. Each recorded one `result_saved` attempt and drained its
host-local provider process. The Mulgae question reopened with one final answer and one path-level
citation at the exact approved README commit. Independent comparison with the original README and M11
supported the exact-retry, accepted-role retention and uncertain-publication claims. The citation had
`daemon_supplied` provenance and reported `unavailable/not_retained` for retained delivery. Independent
source comparison and native input telemetry are separate. The Gaori operation saved one ready
`explanation` draft. The installed service returned its complete 6,063-byte `index.html`, matching
its recorded SHA-256. Independent comparison with the pinned guide supported the operational claims
about server binding, await, cancellation and disconnect. The page identifies its exact source and
has no managed source metadata. The draft remained unpublished. The two historical failures and the two corrected
successes make four dispatched attempts. Readback made zero further executions. Both temporary
provider-disclosure grants were restored to their prior empty scope.

## Owner UAT disposition

Master directed the agent to perform the remaining tests. The observed scope covers core reading, pinned
navigation, version Review, anchored Notes, purpose-filtered search and saved Ask inspection on the
surfaces recorded above. The agent inspected the original saved answer and citation without resubmission.
Master accepted the recorded agent walkthrough on 2026-11-26. The accepted mode is
`fallback-unmeasured`, with `owner usability: unmeasured`. Overall Epic acceptance follows the
assembled gate.

## Earlier evidence and current comparison

The [G-VALUE experiment](knowledge-value-spike.md#evaluation-method-and-current-findings) compared four
agent-performed HTML reader tasks against the same source questions in Markdown/ADR. R1 originally
lacked a selectable mismatched-cleanup-receipt branch. R3 lacked a selectable standalone-summarize
and extraction-error branch. The repaired experiment passed those bounded checks. The current agent reused the
distinct R2 and R4 explanation paths and exercised their exact M11/G12 interaction and reference round
trip on the installed Reader. Those checks build on [two-project navigation](two-project-knowledge.md),
[owner records](owner-records.md) and the [Stage A Reader evidence](stage-a-gate.md).
The accepted [AI](epic-006-ai-gate.md), [maintenance](epic-008-maintenance-gate.md) and
[authoring](epic-011-authoring-gate.md) gates retain their distinct corpus and candidate results. The actual
[Task04](release-performance-qualification.md) Korean/code and purpose regression contributes to this release.
The installed offline workflow reproduced the earlier exact Gaori-to-Mulgae evidence path, and its
ordinary Library filters and portable outputs reused the imported results. The [knowledge-quality worksheet](knowledge-quality.md) defines the source and material-claim distinctions. The earlier prototype comparison
required separate source and interaction checks. The original failed provider requests supplied no answer or
new explanation. The two corrected requests supplied the exact saved answer and draft assessed above. The
walkthrough provides no matched effort, reuse-rate or time-saving estimate.

## Case evidence and review handoff

| Case | Fixture | Expected observable | Procedure | Actual result | Evidence |
| --- | --- | --- | --- | --- | --- |
| T-010-05-01 / C01 / C04 / M19 | Installed Mulgae and Gaori with exact pinned inputs | Runnable commands, saved cited answer and owned-skill draft | Installed CLI parity and scoped provider smoke | `pass` for the recorded scope, with path-level source support and limited input observation | [Offline work](#installed-offline-work) and [live smoke](#live-smoke-outcome) |
| T-010-05-01 / C03 / C05 / M15 | Two immutable Reader versions | Isolated useful authored controls and exact pinned navigation | Ordinary and controlled Wails, installed WebKit and private Chrome | `pass` for the stated selected-client scope. Physical and mobile combinations are outside 1-A. | [Installed observations](#installed-release-observations) |
| T-010-05-01 / C08 / C09 / M18 | Original version and its successor | Review and Notes stay anchored after lifecycle operations | Exact Review/Note readback, remembered reconnect and Trash/Restore | `pass` for this contribution. Separate evidence covers stale-revision conflicts and reconnect without duplicate effects. | [Offline work](#installed-offline-work), [recovery](release-recovery-qualification.md) and [multi-device evidence](multi-device-reconciliation.md) |
| T-010-05-02 | Scoped staged example and evidence paths | No protected fixture fields | Check exact document scope and scan the selected protected values | `pass` with zero matching protected fields | [Current verification](#verification-and-handoff) |
| T-010-05-03 | Current deployment and provider behavior | Document observed limits and their recovery | Compare operator documentation with selected installed results | `pass` for the selected disclosure and commands | [Known limitations](../operations/known-limitations.md) |

### Verification and handoff

The accepted Canonical Common executed 1,679 Go and 381 Python cases, including 120 E2E, on the same
product, package and test inputs (input tree `548a8a067dbd1b654f922e0462f5f16e7186f6d5`). From that Common input through the four member commits ending at `4122e557`, and through this
candidate, the product, packaging and executable test paths match. The current document integrity run
verified 230 manifest entries with zero issues. All 13 scoped document cases passed. The exact staged
privacy and whitespace checks passed. These changes clarify written contracts. The product schemas,
behavior, migrations, package inputs and existing installation authority remain unchanged.
The first Herdr review recovered adverse documentation observations but left two required review roles
partially covered. It did not consume a completed technical assessment ordinal. The subsequent complete
Herdr review identified bounded documentation corrections. Their exact local verification and the
independent final Goal passed. The bounded member was accepted under the Epic delegation.
Task06 owns assembly and release qualification.
