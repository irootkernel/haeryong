# TASK-010-03 installed host and Reader qualification

**Task:** [TASK-010-03](../tasks/EPIC-010/TASK-010-03.md)
**Scope:** release-candidate verification on macOS ARM64
**Release source:** `aa635ff53bfac8f172f5312d81ddf74d071d6e8e`
**Product-provider calls:** zero

The installed daemon and companion came from the clean archive pair built from the accepted
Task01 commit, as recorded in [release recovery qualification](release-recovery-qualification.md).
The earlier [RC.5 packaging results](macos-distribution.md#rc-5-complete-checks) cover the
pre-commit build and disposable clean checkout. Those different build-source identities carry
their own archive hashes.
The headless archive SHA-256 was `a7a532b2a741b5f662951d058d2bebe8cd12204db6f3431f4c4514bd5f915a0c`.
The daemon SHA-256 was `c0a98f6c8a33d650c58e2f0d9eb462f1dc98c8c03ff92affef4011ec5a70fcd9`.
The companion archive SHA-256 was `cf7beb99306226bbc26576d6aa0549e421b03bc1eb6a07d686b6092500378d3e`.
The SHA-256 of the extracted companion executable was
`86fc7d26ee1013870691584a4ad50884e4a32811845c628794c776802452eb47`. It matched the
archive checksum inventory before each native acquisition.
The executable and user LaunchAgent were bound to one owned, disposable library at a time.
Companion observations use Wails v3.0.0-beta.28 with system WKWebView build `22625.1.29.11.28` on macOS 27.0.1 (`26A434`) ARM64.
The selected browser was installed Chrome 158.0.8127.37. The private route ran on Tailscale 1.104.4.
The [owner-selected runtime baseline](../decisions.md#owner-amendment-2026-11-24-selected-macos-arm64-release-baseline-for-epic-010)
sets applicability. Physical second devices, mobile browsers, Linux and AMD64 runtimes remain unverified and outside this release selection.

## Exact Chrome and private HTTPS Reader

Two immutable result directories each contained eight files. They supplied a styled page, a separate module
and worker, a root-relative data fetch, a nested Unicode path with an exact query and fragment, and a page that
throws during script execution. The authenticated original-file stream matched all 16 input SHA-256 digests.

An initial local open returned `renderer_pool_exhausted` twice under the same operation identity.
That result describes the existing account pool at the default range. The test did not inspect
individual shared registry entries. The scoped remote-first mappings succeeded afterwards. Both tuples then used the documented remote-first
setup with dedicated upstreams outside the dynamic pool. Unconfirmed apply was refused. Confirmed apply
restarted the same fixture library and profile, and the configuration commit left Serve unchanged. Only the
three required private HTTPS test routes were added. The owner approved the two retained sticky reservations
and aliases. Both versions first opened at their exact private HTTPS mapping and reopened at the corresponding
sticky loopback origin.

All four selected Chrome Reader combinations exercised the authored button, styling, packaged modules and
worker, and distinct root-relative data. The Preact CDN dependency rendered under ordinary browser policy.
Those network bytes remain outside the immutable payload digest. The renderer had no trusted DOM or storage
access, no native bridge, and no owner bearer. An unsupported child event produced no Review change.
The nested link, Back/Forward and reload preserved the exact version, `nested/둘째.html`, `scenario=2` and `part`.
A trusted note on version one preserved that same page, query and fragment after reopen on both routes.
Each version could leave the controlled throwing page by its normal return link. A fresh private browser returned
from normal Connect pairing to the exact link and reopened the saved note before and after reload. Two concurrent
private tabs each returned their distinct root-relative data and five exact asset SHA-256 digests from the isolated
render origins. That concurrency check paired after a prior browser-process reopening returned to Connect.
The controlled browser launcher did not establish that it retained the old origin storage. Browser-process
credential persistence remains unverified, distinct from observed remembered same-context reload. Owned Chrome sessions closed.

## Sessions, sources and attempts

Actual loopback and private Chrome Connect runs issued and redeemed first-pairing requests, remembered
credentials on reload and rejected duplicate redemption with 409. Private management rejected unauthenticated
requests with 401 and a foreign Origin with 403. A pending private pairing could not self-approve. On the installed
archive two concurrent redemption callers produced one token and 200/409. Concurrent approve and reject at the
same revision produced 200/412 and one matching terminal state.

Private SSE delivered a policy event before revocation and ended with no subsequent protected events. An existing
completed receipt and the revoked session were both denied with 401. Chrome returned to Connect and cleared
its credential. The selected-record portable export verified seven entries and no occurrences of the known fixture
bearer. The plain-payload ZIP returned `INVALID_INPUT` for the verification-record inspection because that format
contains no selected-record verification index. This format mismatch was discovered during the run. The original
aggregate remains failed and the selected-record retry is recorded separately.

The installed archive observed exact managed-source capture and retained reads, disclosure and revoked read
refusal, and an exact authored Git citation after working-tree change. The captured/matched/mismatch/unavailable
cases preserved pinned configuration and authored metadata. Selected same-source Go race cases exercised cancel,
late-result, policy and Trash fences, renderer digest/byte verification including corruption refusal, and source
capture custody. These offline checks provide no new live permission observation. The earlier [provider correction
record](provider-corrections.md) retains its permission and capability evidence scope.

## Companion and cleanup

The original sealed foreground Wails app drew Connect and verified the local daemon. Earlier foreground
interaction attempts produced no pending pairing, and one captured state kept pairing disabled while checking. The cause of the failed
ordinary native acquisition remains unestablished. The later typed pairing demonstrates the actual production
native path and leaves the ordinary first-pair UI recovery for the later owner walkthrough.
A later controlled trusted-main-frame run used the exact sealed executable and normal production Go pair, poll
and adoption operations to obtain a genuinely owner-approved Desktop session. The private 0600 credential
and same library/session were verified. The original sealed app then relaunched on the first exact Reader route.
Five further observations used scratch HTML instrumentation with the same shipped JavaScript, CSS, executable
and imported bytes. Those runs established remembered native attach/session/capabilities, exact version and
page bootstrap, the intended sticky loopback origin, isolated loader and page-ready MessagePort delivery.
They observed the pinned nested Unicode page/query/fragment, exact retained note and region, a throwing-page
script error followed by exact first-page recovery, and the second immutable version's independent page-ready
result. Trusted host access to the child document threw a cross-origin SecurityError.

The console relocked during the first controlled acquisition. Window capture and ordinary gestures were
unavailable in that acquisition. After the console was unlocked again, the same two retained tuples and exact
sealed companion were exercised in a foreground session. The packaged window showed the remembered session,
selected version, actual Preact output and a working authored counter (0→1). The authored link opened the exact
nested page, query and fragment in the host and isolated frame. Previously saved notes displayed and their
location reopened in the same window. The controlled script fault produced an `AUTHORED_SCRIPT_ERROR` notice.
The authored return link restored the original readable page and its Preact output. The immediately observed
recovered window still displayed the preceding page's fault notice. This is the shared Reader presentation
issue recorded as [DF-10](../deferred-feedback/README.md#df-10-reader-keeps-the-previous-pages-fault-notice).
Only the Wails reproduction was observed.

A separate controlled run used the same sealed executable, original compiled trusted JavaScript and CSS, and a
scratch trusted HTML entry with a test observer. Its child peer ran the approved fixture's exact authored module,
worker, CSS and data bytes under the same iframe sandbox flags on a private loopback HTTP origin. The module,
worker reply, distinct root data, Preact render and authored counter all passed. The peer had no access to the
trusted DOM or storage, no generated native bridge and no owner bearer. The trusted main frame's read-only discovery call succeeded. The controlled child dispatched the corresponding
read-only message through the available WebKit handler. The trusted observer wrapped the main-frame reply function before the positive control, preserved its normal forwarding,
and checked the subsequent child message identifier for 900 ms after the child observation. The positive
main call completed on that path, while the child call received no matching reply. The production package
keeps its native guard counters private. The child's native-scheme request did not succeed and its
unsupported host event preserved location and owner storage. This is direct WKWebView peer evidence on the
shipped binding and sandbox. The independently sealed foreground Reader exercise establishes normal generated
delivery and visible module behavior. The peer did not use an authenticated renderer delivery or create a
third sticky reservation.

The owned browser sessions and companion processes exited. The three owned Tailscale routes were removed,
and complete Serve status matched its pre-test value. The isolated daemon stopped and its LaunchAgent, listener,
owned device credentials and browser profiles were removed. The two owner-approved permanent renderer
bindings remain. The private disposable library was stopped between native acquisitions without changing
its exact two tuples.

## Applicable verification

The accepted Task01 Canonical Common tree `548a8a067dbd1b654f922e0462f5f16e7186f6d5` passed 1,679 Go
and 381 Python checks, including 120 E2E. Task02 changed documentation only. This qualification keeps the
archived implementation, test inputs and package inputs unchanged.

## Direct checks added after the technical review

The first static Herdr review used the pre-settlement documentation and returned `rework`. Four required evidence
parts were absent from that record. The following checks used the same assembled executable bytes. Their
outcomes supplement the review and keep the original result intact.

| Missing evidence | Current observed result |
| --- | --- |
| X02 and X07, host recovery | The installed Chrome bundle's first render-open call was deliberately blocked once from dispatch in each of two isolated runs. The trusted **다시 열기** control restored the selected Reader in the first run. The trusted **화면 전체 새로고침** control restored it in the second run. The actual selected app rendered the original first page after each control. The failed-open condition was induced in the browser; the recovered product route and content were real. The controlled browser began with a genuinely issued disposable credential set on the trusted origin. Independent Chrome runs already exercised ordinary pairing. |
| X02 and M08, malformed or repeated child controls | The actual loaded Chrome frame and established message port submitted eight bounded inputs: wrong document, version, page and render-instance identities, malformed region, repeated sequence, and unsupported Review and delete commands. The invalid region remained unselected and Review readback stayed identical. The observed Review, policy, Trash, note and upload write routes stayed idle during the bounded challenge. The current `frontend/src/viewer/channel.test.ts` suite separately passed its six focused checks, including exact frame/origin/immutable page, stale or malformed messages and no transfer dispatch. |
| X04, private files and downloads | A genuinely approved private bearer read the exact expected `assets/value.js` and downloaded the selected version package over the restored temporary management HTTPS route. Both returned 200. The absent, invalid and subsequently revoked bearer cases each returned 401 on both routes. The earlier private SSE termination and receipt revocation are independent observed evidence. |
| R38 and release log/export scope | The exact packaged daemon's scoped stdout and stderr, plus narrowly selected unified log records for the owned LaunchAgent job and PID, contained zero matches of the known disposable production bearers and pairing values. The daemon stdout/stderr were captured under direct launch of the same binary after the owned LaunchAgent stopped. Scoped native companion output captures also had zero matching fixture secrets. The selected-record ZIP check is separate from logs. The OS required root for `launchctl debug`, so that diagnostic was discontinued. |

A separate native run opened the faulty page and saw the original authored exception, ended that owned companion,
and relaunched the same executable on the expected healthy page. The remembered Desktop session, exact
first-page loader and daemon identity were verified across the distinct app processes. This provides the
application restart fallback when the UI of a generated page cannot respond. Try the trusted Reader's **다시 열기**
or **화면 전체 새로고침** when it is available. If the whole companion remains unresponsive, quit the companion
(or force-quit that app only), reopen it, and choose the original exact saved link or note. The independent daemon
continues to own the library and saved records. The foreground test separately exercised the authored return link
in the same native window. It did not force a production hang or observe a normal native tray Quit.

### Evidence matrix

| Due case | Selected result and limits |
| --- | --- |
| X02 / X07 / M08 / M14 | Pass in the composed selected scope: exact sealed native useful interaction and recovery, actual native sandbox sender/runtime control, actual Chrome child boundary and host recovery, plus current same-source contract checks. Same-source native facade race checks passed API/library mismatch rejection, liveness-only events, passive header and resync, exact supplied metadata stream and typed missing metadata. The exact bundled Wails visible Reader and browser outcomes stay separately identified. |
| X03 / X04 / M17 / M20 | Production local/private first pairing, single use, reload, invalid/revoked authority, SSE and receipt loss, exact file/package reads and post-revoke refusal passed. Wails typed first-pair adoption and verified remembered process reattach passed. The original ordinary Wails first-pair interaction remains unverified. Backup restore and prior revoked-session non-revival use Task02's recovery result. |
| X12 / M19 | The archived approved/revoked source capture and exact citations passed. Go 1.27.1 race at release source `aa635ff53bfac8f172f5312d81ddf74d071d6e8e` used the same executable inputs with four selected AI workflow cases (`AIWF03G`, `AIWF03Q`, `AIWF04S`, `AIWF04T`) and seven source cases. Source cases covered the four nonmutating outcomes, linkage/location unavailability, retained snapshot corrupt/missing distinction, receipt replay, crash intent/pin sweep, intervening access change, and unsealed/misbound expectations. New provider calls remained zero. |
| X16 / localized DF-06 | Sixteen authenticated original-file digests, ten concurrent private renderer asset digests and four same-source renderer race cases passed. Those cases cover corrupt HTML refusal, authored CSS/classic script encoding and original bytes, private stream stop on route loss, and mapped private lifecycle with browser normalization, receipts and revocation. The earlier [DF-06 qualification](macos-distribution.md#rc-4-isolated-verification) retains its tagged browser proof; this record adds the current typed native absence check and normal installed Reader use. |
| X19 / M15 / T-010-03-03 | Actual selected macOS ARM64 Wails, local Chrome and same-host private HTTPS page and Note scope passed. Physical second devices, mobile browsers, Linux and AMD64 runtime sub-obligations are `not_applicable` under 1-A and remain `unverified` as runtime observations. |

The reviewer also confirmed the stale shared Reader notice while usable content was restored. Its scope and
owner are explicit in DF-10. This issue leaves the observed recovery result intact. The initial acquisition and
bounded follow-up runs retain their stated device and source limits.
