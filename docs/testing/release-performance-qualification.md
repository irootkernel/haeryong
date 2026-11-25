# TASK-010-04 release performance, retrieval and resource qualification

**Task:** [TASK-010-04](../tasks/EPIC-010/TASK-010-04.md)
**Evidence:** Executed macOS ARM64 RC.5 qualification. See the results table for the binary and scope of each check.
**Packaged source:** `aa635ff53bfac8f172f5312d81ddf74d071d6e8e`, Go 1.27.1, SQLite 3.53.4
**Headless archive SHA-256:** `a7a532b2a741b5f662951d058d2bebe8cd12204db6f3431f4c4514bd5f915a0c`
**Packaged daemon SHA-256:** `c0a98f6c8a33d650c58e2f0d9eb462f1dc98c8c03ff92affef4011ec5a70fcd9`
**Browser:** Chrome 158.0.8127.37 on macOS 27.0.1 (`26A434`) ARM64
**Live product-provider calls:** zero

The selected [release baseline](../decisions.md#owner-amendment-2026-11-24-selected-macos-arm64-release-baseline-for-epic-010)
and [initial workload decisions](contract-freeze.md) govern these checks. The exact clean archive pair is indexed
by [the previous release qualification](installed-reader-qualification.md). The current product, canonical test
and package inputs match the selected archive and the accepted Common tree
`548a8a067dbd1b654f922e0462f5f16e7186f6d5`. The native Common passed 1,679 Go and 381 Python checks, including
120 E2E. This task uses the applicable original case outputs and runs separate release-specific checks. The
new local fixtures made no live product-provider calls and did not reserve shared renderer origins.

## Executed results

| Selection | Binary and procedure | Actual result |
| --- | --- | --- |
| Metadata and search timings, calibration40, X09, real samples and purpose | Exact RC.5 archive, authenticated loopback HTTP and selected CLI parity. Recomputed raw timings and privacy predicates. | Qualification readback exited 0. The earlier worker-admission and final reporting failures are recorded below. |
| Daemon idle and no observed resident model process | Exact RC.5 archive, two idle RSS/CPU process cohorts before and after authenticated reads. | Corrected acquisition exited 0. |
| X18 F12 archive, resume, bytes and output | Source-equivalent race build, accepted Common `tests/e2e/test_f12.py` and `test_canonical_f12_export_streams_complete_inventory_without_old_limits`. Task02 repeats both portable export forms on the exact untagged archive with its smaller F11 mix. | Common E2E exit 0; all three selected cases passed. The current Chrome first-page and protected read, exact browser deep link and Files link, and same-size control passed. The original selected-link retries are retained below. |
| X20 F14 Reader transfer | Chrome with the production Go/embedded frontend inputs at `c5774718bd91fb14c02e87fa8e162853760ac614`, rebuilt with `haeryong_test_state` using private renderer state. The original binary digest was not retained. Original recorded Go/embed input fingerprint `5e5b25b4eb86fc35bc39281e403cfa368e58eb6ae3654e1bdbab4f923e6f0725`. | Actual 18,000,037-byte staging, structured-shape staging and focused Node suites exited 0. The structured run records its binary digest below. |
| Physical disk exhaustion and storage-I/O retry | RC.5 archive on the private disk image. Separate same-source Common race E2E `test_purge_daemon_live_io_retry_then_upload_release_terminal_restart`. | Corrected disk acquisition exited 0, including the expected 503s. The E2E selection passed. |
| M07/M11 budgets and configuration | `test_maintenance_T00903_budget_quota_and_daemon_reconcile` on the controlled test launcher (`haeryong_controlled_ui,haeryong_test_state`); `test_maintenance_T00901_schedule_policy_retention_reset_and_cli_roundtrip` on the same-source release routes. | Both selected accepted Common E2E cases passed. |
| X15 retained verification, attribution and freshness | Actual archived retained-source checks from Task03, accepted Common SCAP19 and `observation runs` persistence rows below. | The applicable current original receipts passed. |
| Authored page, actual browser resource failure and app restart | Same-archive Chrome/Wails Task03 checks. Source-equivalent `haeryong_test_state` Go 1.27.1 daemon for the current controlled Chrome fault and recovery. | Task03 controls passed in scope. Current authored stall and real restricted-heap renderer failure recovered in the same Chrome context. |

## Selected metadata and Korean/code retrieval

The exact archived RC.5 daemon ran on a Mac17,9 (18 CPU cores, 64 GiB RAM) with macOS 27.0.1
(`26A434`), SQLite 3.53.4 in WAL mode with `synchronous=2`, and a synthetic 62,410,752-byte
SQLite database before timing. The controlled seed populated the product's persistence and indexing
ports with 1,000 documents, 5,000 versions, 5,000 completed search indexes and 10,000 distinct
version-scope reference edges. It established 893 eligible documents, 58 explicit deny controls and
52 Trash controls, with overlap accounted for. The timing fixture did not perform 5,000 public imports.

Measurements use loopback HTTP request and response-body completion, excluding decode, provider, upload
and indexing setup time. Percentiles use nearest rank. Each restart-start cohort contains one first request
followed by warm requests, with OS cache state uncontrolled. First post-restart HTTP metadata took 12.752 ms
and the first search, Q01, took 167.940 ms. Resident memory under benchmark load was not sampled. The
separate idle check measures CPU and RSS. Three distinct authenticated owner clients and one independently
observed background indexing worker ran during all 200 concurrent metadata samples. The initial concurrent
runner expected a single admitted job and stopped after the actual daemon admitted its intended search and
reference pair. The targeted rerun reused the exact corpus and resumed the configured real search
worker with the paired reference job still queued. The search job had been interrupted. All 200 requests overlapped both another client request and the observed running window. It did not repeat the unaffected original
benchmark cohorts. Independent receipt readback recalculated the
quantiles, worker overlap and cleanup. An end-of-run reporter exited with a missing diagnostic key
after those assertions passed. The verified result retains that wrapper failure separately.

| HTTP selection | Samples | p50 (ms) | p95 (ms) | Interpretation |
| --- | ---: | ---: | ---: | --- |
| First 50 active documents, one post-restart and 99 subsequent reads in the original benchmark | 100 | 13.004 | 21.140 | Below the original 300 ms metadata API target. |
| Same metadata with three clients and observed indexing in the targeted rerun | 200 | 49.784 | 55.406 | Below the same original API target. |
| First five search results, one pass of the 40 frozen queries after restart in the original benchmark | 40 | 115.292 | 167.940 | Recorded search diagnostic. |
| First five search results, five warm passes of the same 40 queries in the original benchmark | 200 | 112.825 | 185.718 | Recorded search diagnostic. The largest observation was 315.051 ms. |

The earlier TASK-001-06 metadata SQL+scan calibration reported cold/warm p95 14.832/15.918 ms and
search SQL+top-five p95 35.941/34.365 ms. It used a fresh SQLite connection per cold observation
and excluded connection setup from each SQL sample. Current end-to-end HTTP includes server and
transport work. [Proposed quality targets](../requirements.md#proposed-quality-targets) supply the original
metadata API comparison. [Contract freeze](contract-freeze.md#predeclared-calibration-and-target-disposition)
retains the separate adopted SQL-only threshold. Search latency remains diagnostic.
These figures describe the named fixture and host. Neither the workload nor the initial threshold defines
an application cap or a general service-level commitment.

The frozen `calibration40` run passed 40/40 against its predeclared minimum of 36. Every expected first
relevant result ranked first. The scoped caller saw zero false positives and no forbidden or trashed rows.
The separately authorized owner could read the six selected deny-positive controls. The scoped direct access
returned 404 and an unauthenticated search returned 401. The denominator was fixed before HTTP observation.
A separate exact archived X09 run imported all eight public fixture results, completed their indexes and
passed all 18 predeclared observations, including denied/Trash controls and two expected literal nonmatches.

The [real-sample worksheet](search-relevance-worksheet.md) used the canonical Mulgae and Gaori source
revisions, complete selected result trees and 14 predeclared project/page/region query targets. No required
miss appeared in this archive's 50 HTTP/CLI parity reads: 14 initial, 14 after service restart, 14 warm,
three unfiltered cross-project queries, four exact page paths and one attachment. All matched their expected
identity and rank with complete index coverage. The worst relevant rank was 4. The earlier worksheet's
four 14-query phases and its full SC19 matrix retain their own recorded denominators. A separate
`document_purpose` workflow exercised six selectors and unclassified, current/published immutable history,
HTTP/CLI and cursor parity, scope and lifecycle filtering, unpublished draft exclusion, Review/Revisit,
typed invalid input, project rename identity and exact historical reads after restart. Nine held-out successful
HTTP reads per endpoint on the small purpose fixture returned p50/p95 of 1.202/1.320 ms for documents and
2.782/3.328 ms for search. With nine observations, nearest-rank p95 is the maximum. These samples are separate from the large calibrated corpus.

## Packaged daemon idle resources

The unmodified archived daemon ran in a separate empty disposable profile. Two cohorts of 11 one-second
process samples measured RSS and cumulative CPU before any client request and after three distinct
verified owner sessions each read capabilities eight times. The same daemon served both cohorts. Its jobs
list remained empty. Each CPU figure divides a single 0.26-second cumulative delta by the actual interval
and normalizes to one core. The figures include ordinary ready-state housekeeping.

| Idle cohort | Interval (s) | CPU as percent of one core | RSS min / median / max (KiB) | Observed descendants |
| --- | ---: | ---: | ---: | ---: |
| Ready without client traffic | 10.097 | 2.58% | 33696 / 35840 / 37296 | 0 |
| Idle after 24 authenticated reads | 10.099 | 2.57% | 38720 / 38864 / 39984 | 0 |

No persistent model process appeared in the sampled daemon descendants. These are bounded process
observations with no provider calls. The initial acquisition captured ready-state metrics and then received
HTTP 429 from public pairing. A second attempt reached the repeated-client cohort and failed in the driver
when a local variable shadowed the numeric rounding function. The successful rerun seeded three disposable sessions
through the product's typed authentication ports while the service was stopped; the running archived daemon
then authenticated their actual HTTP reads. The owned daemon stopped normally and its credentials and
profile were removed. These observations establish neither a global system process inventory nor an idle SLA.

## Directory transfer, on-demand Reader and full captured context

The canonical F12 input held 1,027 regular files and 1,031 represented entries. The exact archive measured
12,768,177 bytes compressed and 55,050,821 bytes expanded. Both the actual CLI and public HTTP cohorts from
the accepted Common validated every file inventory entry and SHA-256. The CLI cohort exercised lost
acknowledgement, preserved ranges through discovery under a second owner session, cursor enumeration, exact
range reassembly, full download and restart. The public HTTP cohort sent verified chunks, retained the
checkpoint through a real daemon restart, sealed/published once and compared the full inventory after restart.
Their captured inventories are identical. The third Common case verified a backup after restart, then
exported a ZIP with the exact original file sizes/digests and the represented empty directory. The
[Task02 portable checks](release-recovery-qualification.md#portable-output) independently used the exact
archive for both output forms and reimport. These cases retain their respective input and binary scopes.

The original Chrome F12 run used the same production inputs at `c5774718bd91fb14c02e87fa8e162853760ac614`
with the `haeryong_test_state` build tag and a private state namespace. Its binary digest was not retained.
It imported the exact canonical F12 archive and opened its 69-byte selected `first.html` on an actual isolated
renderer. The observation saw 31 responses through readiness, including application and metadata requests.
It saw no fetch of `large.html`, the opaque attachment or the directory package during first-page loading.
Browser-monotonic navigation to the observed ready screen measured 217.90 ms. The trusted host control
accepted focus after the child was ready, with a 16 ms focus round trip in the same sample. A separate protected request then returned
all 41,943,040 bytes of `large.html` with the canonical digest. The page selection test observes on-demand loading
and visible host responsiveness. It is one scoped browser sample, while the release metadata benchmark supplies
its recorded sampling and percentile policy. The first driver run reached the exact imported Reader and failed
on a runner-only URL constructor. A corrected run repeated the intended browser check and passed.

The actual selected Chrome Reader with a private state namespace exercised the F14 context transfer. It ran
authored click/module/worker/CDN behavior and transferred 18,000,037 serialized UTF-8 bytes through the
normal author-state and trusted-host staging flow. The resulting receipt digest was
`52e9b2b01754f332951d8f70dfbd58953a36630b23f055c952f2ab82b7fd5932`. The browser journal and the verified
adoption receipt matched the complete source bytes and exact `first.html` binding. This controlled authoring
input had two fields and no collection. Its text contained 5,400,000 Unicode code points and exceeded
previous string and serialized context sizes. A separate structured fixture covers the field and collection thresholds. No Ask was submitted. The test
also exercised distinct navigation and host isolation in the same compiled client. Focused Node
context-transfer and channel suites passed on the identical product source, including interruption,
replayed/stale inputs and exact context ownership. The controlled namespace
kept all temporary renderer allocations out of the live shared account registry.

A separate focused Chrome acquisition staged 2,301,067 exact serialized UTF-8 bytes from 23 fields,
including a 690,000-code-point string and a 64-value collection. The trusted host's staged receipt matched
SHA-256 `b849e09db8aebeb71e3e3f2da260b67e892f5df778455bebcc6b2c7c4db65417` and the exact `first.html`
binding. No Ask request was observed. The same tagged source fingerprint above applies to this scoped
rebuild. The tested binary SHA-256 was `68f8d55405b5adf7c52a7a8d419faaf427c7c28a62fe005065e707340997641f`.
External network requests were disabled for this targeted shape check. Browser and daemon closed, and the
owned runtime and renderer state were removed.

## Resource failure and job budgets

| Scenario | Actual selected evidence |
| --- | --- |
| Real disk-space exhaustion | The exact untagged RC.5 daemon staged an owned ZIP on a private 96 MiB HFS+ disk image. A same-volume control write observed OS `ENOSPC` with 393,216 bytes remaining. The next 1 MiB chunk returned HTTP 503 `RESOURCE_EXHAUSTED` and `retryable=true`. While the volume remained full, detail returned 503 `SERVICE_RECOVERING`. The upload detail read goes through authenticated writer transactions and the generic 503 fallback covers errors without a more specific mapping. The fixture did not identify the inner storage or authentication error, or establish which other reads were available while full. Removing only the owned filler restored the read of the earlier successful 256 KiB range and showed no published document. The failed 1 MiB chunk had started at that accepted offset. The same chunk resumed, all 3,145,995 archive bytes survived an actual daemon restart, and the final attachment SHA-256 matched after seal/import. The first acquisition exposed the same failure and stopped before checking recovery because its read was attempted while full. Both owned images were detached and removed. |
| Real storage I/O refusal | The same-source accepted E2E `test_purge_daemon_live_io_retry_then_upload_release_terminal_restart` removed write permission from its actual owned object directory. The running daemon reached `paused` with `io_retry`, reported positive remaining work, and preserved stage and `metadata_removed` across restart. The test restored directory permissions before restarting and replayed the same decision with one lifecycle job. The job finished with zero remaining after the independent upload pin was explicitly released. The separate targeted persistence fixture for `ENOSPC` and `EIO` uses controlled storage-boundary faults. It verifies the typed transfer error and no acknowledged undurable range. |
| Actual constrained Chrome memory failure | A disposable Chrome renderer ran the same bounded authored allocation with an explicit 128 MiB heap, then a 32 MiB heap. The 128 MiB control completed. The 32 MiB process logged V8 heap exhaustion before the authored completion marker, and its owned process group was stopped when it did not exit by the deadline. A new ordinary Chrome instance opened a healthy page with the wider observed heap setting. This fixture had no library credential and no product/server input. It records a genuine client heap failure and reopen, alongside the separate verified application recovery. |
| Configured provider-job budgets | The exact source E2E `test_maintenance_T00903_budget_quota_and_daemon_reconcile` exercised real daemon scan states with a controlled offline provider peer. Its `haeryong_controlled_ui,haeryong_test_state` launcher exercises real scan state and honest incomplete coverage with an offline provider peer. E1–E4 respectively cover overlap and the per-run attempt ceiling, pre-dispatch auth pause and retry, truthful quota and deadline disposition, and actual termination with bounded reconcile-only settling after restart. See [scan AI budget evidence](scan-ai-budgets.md). No live service quota was probed. |

The host had adequate storage for the canonical dataset in its normal configuration. The low-space and low-heap
limits were isolated test conditions. They establish the recorded disk retry and isolated client V8 failure in their respective fixtures, alongside
current successful transfer above the former limits. Daemon process memory exhaustion was not induced. They do not establish a new author-size allowance.

## Authored page recovery and source observation

The unchanged installed Reader qualification already exercised real host **다시 열기** and **화면 전체 새로고침**
after a controlled open failure, normal in-frame recovery after an authored exception and an independently
observed Wails restart into the expected page with the same daemon. [The current release Reader record](installed-reader-qualification.md)
contains the operational recovery path. Task03 did not force a hang or use the tray Quit action. The stale prior-page status remains the independent
[DF-10](../deferred-feedback/README.md#df-10-reader-keeps-the-previous-pages-fault-notice) observation, with readable
content restored. The F14 and successful F12 tests above verify that finite transfer, processing and browser budgets do not
become artifact admission limits.

A separate actual Reader run imported owned fault pages into the same production inputs at `c5774718bd91fb14c02e87fa8e162853760ac614` rebuilt
with `haeryong_test_state` and Go 1.27.1, binary SHA-256
`07d7543aa2aaaec8cd57986a0bfd9b8a148cc1bfcfbec539b14c9935848c6d28`. It used Chrome with a per-process V8 heap cap of 32 MiB. An authored handler started allocating in
its actual isolated frame, Chrome reported renderer heap exhaustion and Playwright observed a page crash.
The allocation never reported completion. The driver closed the failed tab and reopened a healthy Reader
on the same daemon and in the same browser context. A separate authored 8.5-second blocking handler
started in an actual isolated frame and a child probe did not respond within 800 ms. Another healthy Reader
tab answered. The driver closed the stuck tab before the bounded authored handler could finish and reopened
the healthy Reader on the same daemon and browser context. This actual stall evidence composes with
Task03's trusted Retry/Reload and Wails restart. It did not force a Wails/WebKit context hang or exercise
system-wide memory pressure. The initial browser setup failed on a Unix-socket path limit before coverage.
A later acquisition lacked a positive current product OOM observation. The completed fault cohort retained
both real failures and recovery with owned cleanup.

## Requirement applicability

- **R09/X09:** The selected HTTP metadata comparison and Korean/text/code cases above apply on the named host and corpus. The release remains bounded to that practical workload.
- **R29/C03 and M15:** Task03 supplies actual Wails and selected Chrome Reader navigation and recovery. The selected Chrome first-page readiness and host focus checks above supply the current desktop observation. [Responsive Reader evidence](mobile-reader-workflows.md) records earlier actual Chrome compact-layout and keyboard behavior on its named source. Physical secondary devices, mobile browsers, Linux and AMD64 runtimes are outside the selected 1-A release scope.
- **R35/R37, M07/M11 and X18/X20:** F12/F14 and actual disk/I/O probes verify transfer and resource-state behavior. M07 composes the selected E1–E4 budget states above. Same-source T00901 verifies invalid-plan refusal, unchanged configuration after rejection, configuration/CLI parity and restart persistence. [Scheduled configuration](scheduled-configuration.md) owns the UI and manual/indefinite operating evidence. The provider-input-limit continuation clause of X20 is not applicable to this offline member.
- **R39:** The exact package lineage, platform and per-check verification limits are above. Current docs and technical review evidence are recorded independently of the reused executable results.
- **X15:** Task03's archived retained-source and authored evidence reads plus same-source Common SCAP19 keep capture/attempt input distinct from later exact verification. Unavailable source retained its typed outcome and unit evidence. The [source observation specs](../../internal/application/source/observation_test.go) passed in the current Common persistence gate. The direct-change spec asserts scoped `reassessment_required`. The indirect spec verifies that an unrelated commit does not mark the result outdated. The [two-project source checks](two-project-knowledge.md) retain the earlier real-source scope. No semantic provider call was used.

## F12 selected-page follow-up

Three initial Chrome attempts did not recover complete in-app original-page render proof through the
Files link. One saw the selected HTTP response and hit the 5-second locator limit. Direct-frame readiness
and a separate DevTools-based readback also timed out within their own harness bounds. The earlier
first-page and exact protected byte reads remain positive. An independent Chrome control rendered the
exact original 40 MiB HTML on a plain loopback server and produced a complete DOM and screenshot.
A same-length paragraph control loaded there too. The plain server used no Haeryong process or authority.

A new exact product check used the documented pinned Reader URL as first navigation with the isolated
same-source Chrome daemon identified above. The browser completed the `200` selected renderer document
with 41,943,426 response-body bytes including the loader. Its exact child frame advanced from loading to
complete with 41,942,999 authored text code units and produced a viewport capture. Complete child
state appeared at 3.407 seconds in that one observation. A separate authorized direct stream from the
actual same-source renderer returned all original bytes around the single loader splice in 0.641 seconds,
with exact original SHA-256 `14250e021b6dae1e1fee6322515416ca1ac68c910f42e4f42b3b6b2587154e03`.
The direct stream needed the normal same-origin delivery context after the first incomplete diagnostic.
No origin or credential was retained. No broad latency inference follows from these probes.

The companion shape control retained every other F12 entry unchanged and replaced only `large.html`
with a 40 MiB file of 4,096 paragraphs. The normal Files link opened the actual isolated document, with
its first and final landmarks and 41,823,886 authored paragraph-text bytes present. Chrome received all
41,943,426 response-body bytes and reached the observed completed DOM in 916 ms. The original first page
still opened with 31 responses and no eager fetch of the large page or attachment. An initial control read
began before the final landmark attached. The corrected selector waited for it and passed with the same bytes.
This separate shape documents capable in-app rendering at the same size while keeping its input and scope
separate from canonical F12.

A final focused check then opened the original small F12 page and activated the real Files link using
Chrome mouse input. It independently observed all 41,943,426 selected response-body bytes and the same
41,942,999 text code units in the complete isolated DOM. Complete child state occurred 15.428 seconds
from the start of the fresh navigation in that single run. This acquisition verified byte and DOM completion.
Its optional screenshot readback did not complete, while the first-navigation cohort produced a viewport
capture. The earlier harness timeouts remain as separate observations.

## Review and cleanup

The first selected Herdr review requested narrower per-check provenance, coverage mapping and direct
Reader proof. Its original result remains recorded. The post-review candidate adds the specific original
byte, browser transfer, context and fault observations above. The applicable full Common on unchanged
product inputs is reused with the selected E2E and persistence case readback and current documentation
integrity. Each current namespace, private profile, listener and renderer session was restricted to the owned
fixture and removed or stopped after verification. No live product-provider call or shared origin allocation
was made.
