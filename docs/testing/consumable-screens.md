# TASK-014-04 consumable screens evidence

Writer candidate based on `6d302d2fcede314998305dbbcfda9a28f430df4a`,
implementing the approved plan-r2
`sha256:35dba55274ff8416651e59dc25586238de09586a314e2bd26ac102e603d8ac53`.
The task is in review.

## K2 artifact

| Field | Value |
|---|---|
| Repository artifact | [frontend/consumable/](../../frontend/consumable/) |
| Version | `1.0.0` |
| `build_sha256` | `sha256:c299906fed2f448ed40a9fbd5bdfc72de2d1f58e35a22b815caf55327fca5a03` |
| `interface_sha256` | `sha256:3290fd084e869ff19dfd7843b3ddbd830de1a249957c45783c6bab9ad676a736` |
| `renderer/loader.js` SHA-256, base and candidate | `aae630c9dec2a2a839d6ef9324580c0f53a28276fd4da0c22e59750950eaca0b` |

The [manifest](../../frontend/consumable/manifest.json) records the SHA-256 of
each file. The build digest applies SHA-256 to the concatenation of
`<relative POSIX path>\0<lowercase file SHA-256 hex>\n` records in path order,
excluding `manifest.json`. Encode records as UTF-8 with a NUL separator and
a final LF per record. The manifest prefixes the result with `sha256:`.

Vite emits a single ESM containing React and ReactDOM with both mount exports.
Its scoped CSS targets the mount container, including the Notes confirmation
portal. The [ABI ledger](../../frontend/screens-interface-lock.json) pins the
exact bytes of [host-contract.d.ts](../../frontend/src/client/host-contract.d.ts)
and the emitted [index.d.ts](../../frontend/consumable/index.d.ts). Preserve
historical entries on each version bump. Python verification and regeneration
check the ledger. The Go asset test checks the declaration, lock, complete
artifact inventory, bundle markers and both manifest digests without Node.

## C1 Chrome finding and correction

The Coordinator reported that C1 passed both reproducible builds and loader
parity. The live cockpit Chrome run reached the query-form Reader, listed
both HTML files, and saved whole-version reading state with no renderer Open.
The imported fixture had two HTML files and omitted `content.default_page`.
The [package contract](../contracts/package.md) selects the directory listing
in that case when there is also no personal preference or root `index.html`.

The corrected fixture publishes `first.html` as the immutable default and
checks the real socket bootstrap before Chrome opens the page-less Library
link. The shared Reader selection test covers the published default, personal
preference, an explicit page, and the service listing through the query-form
route. URL inspection in the Chrome driver runs in the page or in Python,
where the relevant URL parser is available.

## Writer sandbox checks for FIX1

| Check | Writer result |
|---|---|
| `(cd frontend && npm test)` | Exit 0. 622 passed and 0 failed with the prepared dependencies. |
| `python3 -B frontend/check_build.py --regenerate` | Exit 0. Regenerated the browser, loader and consumable assets. |
| `python3 -B frontend/check_build.py` | Exit 0. Fresh browser, native and consumable builds checked. |
| `go test -race -count=1 ./internal/webassets` | Exit 0. Node-free committed asset and ABI gate. |
| Renderer loader and theme | Exact loader bytes match the base commit. The theme source is byte-identical to the base. |
| Python fixture compilation, documentation validation and `git diff --check` | Exit 0. |

C1's separate ABI drift check rejected a changed declaration at version 1.0.0
in both Python modes. The declaration and lock are byte-identical in the
correction.

## Coordinator unsandboxed verification (2026-12-03, Darwin ARM64)

Before freezing `t04-c1`, Coordinator unsandboxed runs caught three test-driver
setup gaps in `check_cockpit_screens.py` (fixed with no frontend/consumable
asset changes): building the disposable daemon with `-tags haeryong_test_state`
and an isolated `HAERYONG_TEST_STATE_DIR`, clearing the dirty Notes 412 draft
before navigating in `check_routes`, and pre-granting Chromium's
`file_system_write_guard` on a disposable profile for the remote HTTPS
attachment download.

Executed unsandboxed on Darwin ARM64 with Go 1.27.1, Python 3.14.6, Chrome via
`playwright-cli`, and a physical `0700` temporary root (all exit 0):

| Check | Result |
|---|---|
| Dual reproducible `frontend/check_build.py --prepared-output-dir` + `diff -r build-a/consumable build-b/consumable` | Exit 0; `consumable 1.0.0` (`sha256:2c261abc753a2f8ca517c018bc93cb8c3fcaa78647f6f8dbf41407c06423bc01`), 0-byte diff between independent builds; `renderer/loader.js` SHA-256 `aae630c9dec2a2a839d6ef9324580c0f53a28276fd4da0c22e59750950eaca0b` matches base `6d302d2f`. |
| `check_cockpit_screens.py` (live Chrome over real cockpit Unix socket, test-only host fixture) | Exit 0 (`passed: true`, `provider_calls: 0`): verified `T-014-04-02` (Library, Review, Notes, reading position, reload, peer SSE, 0 bearer/storage/pairing requests), `T-014-04-03` (dropped Review commit -> 1 write, receipt -> fresh GET; Notes 412 local-vs-server comparison + scoped dialog styling; real protected restore `resync.required` epoch change, barrier blocking cursor, late real Review response discarded), `T-014-04-04` (AI-off parity with own shell, 0 `/connect` or `/settings/sessions` links), and `T-014-04-06` (non-default `routeBase`, query alias + path shell + standalone `mountHaeryongViewer`, popup & registered redirect return, copy link, `unmount()` cleanup with host CSS unchanged, remote unmapped `[]` and Open `[503]` fallback with exact attachment download bytes). |
| `check_reader.py --cockpit-compatibility-only` (legacy Haeryong shell) | Exit 0 (`complete: true`, 1 case). |
| `spikes/viewer/check_reader_native.py --stages cockpit-compatibility` (frozen Companion with prepared `dist-native`) | Exit 0 (`complete: true`, 1 case, `selfcheck_rows: 0`). |
| `go test -race -count=1 ./internal/webassets` (Node-free canonical gate) | Exit 0 (`2.242s`). |
| `make test-prepare KEEP_GOING=1` (gofmt, docs, modules, vet, deps, 4 cross-builds) | Exit 0. |
| `python3 -B docs/testing/validate_docs.py` & `git diff --check` | Exit 0 (`issues: []`). |

## Bounded C2 correction (`t04-corr-01`) and Coordinator C2 verification

After independent C1 review (TE and EE passed with `0` blockers; Rev1 and Rev2
identified five surgical defects), `t04-corr-01` corrected:

1. `navigation.ts`: canonical paths such as `navigate("/library")` under
   `routeBase="/library"` now resolve to `/library/library` instead of Home.
2. `controller.ts` (and screen caches): changing host `scope` or
   `journalScopeId` for the same owner clears in-memory host journals/caches
   and advances authority generation.
3. `consumable.tsx` / `isolated-viewer.tsx`: `mountHaeryongViewer` `unmount()`
   cancels/disposes pending personal-state reading-position flushes so zero
   requests fire after unmount (server render sessions expire on lease).
4. `vite.screens.config.ts` / `frontend/consumable/screens.json`: aligned
   standalone `viewer` optional flags honestly (omitted `references`, retained
   on full `reader`).
5. `frontend/check_build.py` & `internal/webassets/webassets_test.go`: verify
   that `frontend/consumable/index.mjs` exports both `mountHaeryongScreens`
   and `mountHaeryongViewer`.

Re-executed on Darwin ARM64 on `t04-c2` (all exit 0):

- `(cd frontend && npm test)`: **625 passed, 0 failed**.
- Dual reproducible `frontend/check_build.py --prepared-output-dir` + `diff -r`:
  **0-byte diff**, `consumable 1.0.0`,
  `build_sha256: sha256:c299906fed2f448ed40a9fbd5bdfc72de2d1f58e35a22b815caf55327fca5a03`,
  `interface_sha256: sha256:3290fd084e869ff19dfd7843b3ddbd830de1a249957c45783c6bab9ad676a736`
  (unchanged), `renderer/loader.js` SHA-256 `aae630c9...` byte-identical to
  base `6d302d2f`.
- Live Chrome `check_cockpit_screens.py` (real cockpit UDS): exit 0
  (`passed: true`, `provider_calls: 0`).
- Legacy Haeryong shell `check_reader.py --cockpit-compatibility-only`: exit 0
  (`complete: true`).
- Frozen Companion `spikes/viewer/check_reader_native.py --stages
  cockpit-compatibility` (fresh `dist-native`): exit 0 (`complete: true`,
  `selfcheck_rows: 0`).
- Node-free `go test -race -count=1 ./internal/webassets` (`2.296s`),
  `make test-prepare KEEP_GOING=1`, `python3 -B docs/testing/validate_docs.py`
  (`issues: []`), and `git diff --check`: all exit 0.

### Qualification limits

- `check_cockpit_screens.py` and `cockpit_screens_host.mjs` are test-only
  offline fixtures, never bundled into browser or consumable assets; real Gul
  consumption belongs to Gul E21 (`Gate K2`) and `TASK-015-05`.
- Because `T-014-04-02` forbids writing to browser storage (`localStorage` /
  `sessionStorage`), host-mode recovery journals live in memory for the life of
  a mount and do not persist across full page reload or remount.
- Host authority ownership: when switching socket/principal authority, the host
  must call `unmount()` on the prior mount or reject in-flight requests from
  the superseded transport instance before attaching new authority.
- Full canonical `make test KEEP_GOING=1` remains owned by `TASK-014-05`.

### Independent review and delegated member acceptance

- Independent C2 affected assessment: both the Task Evaluator and the
  continuous Epic Evaluator passed `t04-c2` with `0` blockers and confirmed
  all six criteria `T-014-04-01`..`T-014-04-06` met. Independent review also
  reproduced the `1.0.0` `build_sha256` and `renderer/loader.js` byte parity
  and confirmed all five `t04-corr-01` fixes; its host-authority switch
  contract note is recorded above without altering the verified `1.0.0` ABI.
- Factual closeout documentation updates (`docs/tasks/EPIC-014/TASK-014-04.md`,
  `docs/epics/EPIC-014.md`, `docs/testing/consumable-screens.md`,
  `docs/MANIFEST.md`) preserve all `t04-c2` frontend, consumable, Go, and
  driver inputs unchanged; prior `t04-c2` receipts are reused with
  `validate_docs.py` (`issues: []`) and `git diff --check` re-verified on the
  final tree.
- Delegated member acceptance is recorded for `TASK-014-04` under the approved
  `EPIC-014` Execution Envelope; overall Epic acceptance remains with Master
  after `TASK-014-05` and assembled integration validation.
