# Single-port opaque-sandbox contracts and pre-freeze probe evidence

**Task:** [TASK-017-01](../tasks/EPIC-017/TASK-017-01.md)
**Implementation status:** done
**Evidence status:** pass (bounded contract, schema, documentation, and Chrome 159 pre-freeze probe scope; Safari unobserved)
**Baseline:** [2026-12-16 owner amendment](../decisions.md#owner-amendment-2026-12-16-single-port-configurable-tailscale-runtime-actionable-diagnostics-and-complete-ui-redesign) and [2026-12-16 pre-freeze probe ratification](../decisions.md#owner-execution-direction-2026-12-16-epic-017-pre-freeze-probe-ratification-w1n1-and-local-verified-execution-scope)

## Actual outcome

`TASK-017-01` records the pre-freeze real-browser technical feasibility probe and
Master's W1/N1 ratification, amends [ADR-006](../adr/ADR-006.md#single-port-response-enforced-opaque-sandbox-amendment-2026-12-16)
and [ADR-010](../adr/ADR-010.md#single-port-opaque-sandbox-delivery-and-four-environment-boundary-2026-12-16),
updates the six normative contracts (`viewer-protocol.md`, `authentication.md`,
`http-api.md`, `configuration.md`, `cli.md`, `schema-registry.md`), and extends
the machine contract schema and fixtures (`tests/contracts/`) with
`"single_port_opaque_sandbox"` in `render_bootstrap.delivery`, permanent frozen
Companion (`9271`) and historical renderer-origin reservation (`9272..9273` and
prior `origin-state/ledger.json` entries, including commit-time revalidation),
automatic `allowed_origins` reconciliation in `merge_configuration`, strict
hostname validation/normalization and port-alignment checks, legacy profile
acceptance, and field-level validation error checks.

No Go production runtime delivery (`TASK-017-02`), CLI/LaunchAgent/host logging
runtime (`TASK-017-03`), frontend UI (`TASK-017-04`), or `EPIC-018` redesign code
is modified in this Task. `ai.enabled` remains `false`, `config-default.json`
remains byte-identical to `internal/application/storage/defaults.json`, and Gul's
`operation-manifest.json` and `response-sensitivity.json` ceilings remain
unchanged.

## Pre-freeze real-browser technical feasibility probe

- **Observed environment:** HeadlessChrome `159.0.0.0` on macOS ARM64 against
  local single-port `/r/{token}/` (published version) and `/rd/{token}/`
  (unpublished draft) capability routes served with
  `<iframe sandbox="allow-scripts allow-forms allow-popups">` (omitting
  `allow-same-origin` and `allow-popups-to-escape-sandbox`) and HTTP
  `Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self'`,
  `Access-Control-Allow-Origin: *`, `Cache-Control: no-store`,
  `X-Content-Type-Options: nosniff`, and `Referrer-Policy: no-referrer`.
- **Safari observation limit:** `safaridriver` returned HTTP `500`
  (`session not created`) because macOS Safari `Allow remote automation` was
  disabled. Standard W3C HTML and CSP3 rules apply equivalently; Safari is
  honestly recorded as `not_run` / unobserved, and Master accepted the Chrome 159
  empirical results on 2026-12-16.

| Probe case | Chrome 159 result | Notes and Master ratification (2026-12-16) |
| --- | --- | --- |
| Opaque isolation (`window.origin === "null"`, `parent.document`, `localStorage`, `document.cookie`, `/api/v1/*` `Origin: null`) | `pass` | Confirmed `"null"` origin; host DOM, storage, cookies, and management API blocked. |
| Relative ES modules (`<script type="module" src="./mod.js">` importing `./helper.js`), dynamic `import('./dyn.js')`, relative `fetch('./data.json')` | `pass` | Native execution confirmed under scoped read-only CORS. |
| Concurrent `/r/{token}/` + `/rd/{token}/` frames & `MessageChannel` handshake (`event.origin === "null"` + `event.source === iframe.contentWindow`) | `pass` | Concurrent version and draft frames stayed isolated with sender-bound handshakes. |
| Classic `Blob` Worker (`fetch('./classic-worker.js')` -> `Blob` URL + `importScripts(absUrl)`) | `pass` | Works natively under opaque `null` origin. |
| Direct-URL `new Worker('./classic-worker.js')`, Module `new Worker('./mod-worker.js', {type: 'module'})`, and `Blob` Module Worker | `fail` (W3C HTML standard) | `SecurityError` from opaque `null` origin. **W1 ratified:** explicitly added to accepted D-08 opaque-sandbox trade-offs; Classic `Blob` Worker + `importScripts` remains supported. |
| Direct nested `<iframe src="./diagrams/arch.html">` under HTTP `frame-ancestors 'self'` | `fail` (W3C CSP3 standard) | Blocked because outer frame has opaque `null` origin. **N1 ratified** below. |
| Nested `stack-diagram` `<iframe src="./diagrams/arch.html">` via N1 (`fetch` + `<base href="...">` + `srcdoc`) under 100% strict HTTP `frame-ancestors 'self'` | `pass` | Confirmed `origin === "null"`, SVG rendered, nested relative ES module and relative `fetch` both passed. **N1 ratified:** `derivative.go` / `/__haeryong/loader.js` transparently hydrate same-document relative nested iframes while keeping strict `frame-ancestors` on 100% of `/r/` and `/rd/` responses. |
| Safari (`safaridriver`) | `not_run` | macOS `Allow remote automation` disabled (HTTP 500 `session not created`); Chrome 159 empirical evidence accepted by Master. |

## Machine contract files and digest pins

| File | Bytes | SHA-256 | Change classification |
| --- | ---: | --- | --- |
| `tests/contracts/schema.json` | 288236 | `aaa00876e62eb5976b7f16b56ef58252f735ee29c0eef73708fafc04935cb9af` | Additive `render_bootstrap.delivery` enum `"single_port_opaque_sandbox"` (synced with `tests/e2e/test_cockpit.py` `SCHEMA_PIN`) |
| `internal/application/configuration/schema.json` | 181530 | `0e1c14e1f6347b3567ef3a84ce978db649efacae5912756d2fe9354c71044975` | Additive `render_bootstrap.delivery` enum `"single_port_opaque_sandbox"` (embedded Go config closure matching `tests/contracts/schema.json` `$defs`) |
| `tests/contracts/contract.py` | 62815 | `5fdbbf1c93411809cc3266f3643c9f64c52b51eab33b6c7fbb0a0f31679cc584` | Permanent `9271` Companion + `9272..9273` + IPv4/IPv6 ledger reservation (commit-time revalidation), strict hostname & shorthand-IPv4/bare-`0x`/`0X` rejection, canonical IPv6 compression, strict port-alignment (`allow_legacy_port_mismatch` scoped to unchanged legacy `:443`+`:9270` or `renderer_mappings` loads), non-dict `network` guard, and `merge_configuration` auto-reconciliation |
| `tests/contracts/test_contracts.py` | 93053 | `67f61141b113f59c63eb99014f2a1743564b4dff00024da8424b994421d8b55b` | `TASK-017-01` single-port, commit-path auto-reconciliation, legacy `:443`+`:9270` & `renderer_mappings` vs. mutation port-alignment, IPv4/IPv6 reservation (`9271`/`9272`/`9273`/ledger), shorthand-IPv4/bare-`0x`/hostname validation, non-dict `network`, field-error, and Gul-ceiling contract tests |
| `tests/contracts/config-default.json` / `internal/application/storage/defaults.json` | 1406 | `87f45319addad7a83fa634d6a0150a1b8f60448d167896ed5b0a70ee0022f58b` | Unchanged; exact byte parity preserved (`ai.enabled: false`) |
| `tests/contracts/operation-manifest.json` | 72079 | `cc9dfc8a3bbbeb0c784b2165828277b5689ad09e49fe97183bebbb92c9ba996c` | Unchanged; Gul remote permission ceiling preserved |
| `tests/contracts/response-sensitivity.json` | 34382 | `6d0a1bb716a40152ec3dca816e91cd6260c1a971b7ecfd624b170b82ee1e0a6c` | Unchanged; Gul remote `error.details` projection ceiling preserved |

## Self-check verification

| Command | Exit code | Result |
| --- | ---: | --- |
| `.venv/bin/python -B -m pytest tests/contracts/` | 0 | 137 passed in 0.34s |
| `.venv/bin/python -B -m pytest docs/testing/test_validate_docs.py` | 0 | 13 passed |
| `python3 -B docs/testing/validate_docs.py` | 0 | `"issues": []` (296 manifest entries, 4841 relative links, 778 heading links) |
| `make test-prepare` | 0 | `Stage prepare passed` (format, layers/AST/deps, docs, contract-manifest digests, vet, 4 cross-builds) |
| `go test -race -p 1 ./internal/application/configuration/... ./internal/application/storage/...` | 0 | `configuration`, `storage`, `storage/storagetest` all `ok` with `-race` |

## Review and handoff

- **Independent Herdr `codex` (`gpt-6.3-astra`, `high`) review (ordinals 1–4):**
  - Ordinal 1 identified findings `F1`–`F6`; ordinal 2 closed `F1`, `F2`, `F4`, `F5`, `F6` and added `F7`–`F8`; ordinal 3 closed `F3`, `F7`, `F8` (Requirements/Contracts `APPROVE`, 5/6 criteria `met`) and added `F9`–`F11`; ordinal 4 closed `F9` and `F11` with zero regressions and noted one residual bare-`0x`/`0X` final-label edge case on `F10` (`https://100.64.1.0x:9443` / `https://100.64.1.0X:9443`).
  - **Local-verified-fix settlement (`F10` residual):** Ordinal 4 predates the bounded 1-character `local-verified-fix` settlement delta (`0[xX][0-9a-fA-F]*` in `tests/contracts/contract.py` plus direct and `commit_config` regression assertions in `tests/contracts/test_contracts.py` against reserved `https://100.64.1.0:9443`). That final delta is verified directly by `.venv/bin/python -B -m pytest tests/contracts/`, `python3 -B docs/testing/validate_docs.py`, `make test-prepare`, and independent `TE` settlement assessment.
- **Next task:** [TASK-017-02](../tasks/EPIC-017/TASK-017-02.md) (Implement single-port opaque-sandbox renderer delivery for versions and drafts).
