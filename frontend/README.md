# Haeryong renderer loader (`haeryong-loader-v3`)

Haeryong's trusted web UI screens, `frontend/consumable/` screen bundle, and
frozen Wails Companion were retired in `TASK-015-03` (`EPIC-015`) under the
2026-12-17 owner amendment (Gul is the sole interactive UI owner; no React
screen source was handed over to Gul).

This workspace retains **only** the unprivileged page-integration loader
(`haeryong-loader-v3`, served at `/__haeryong/loader.js`) consumed by Gul's
single-port opaque-sandbox renderer:

- `src/viewer/loader.ts` — unprivileged page integration (`MessageChannel`
  handshake, `session_proof`, capability-token scrubbing, `reader.open_tab`,
  position restore, and N1 nested relative iframe hydration).
- `src/viewer/snapshot.ts` — immutable incremental JSON snapshot cursor with
  streaming SHA-256 verification.
- `src/viewer/loader.test.ts` and `src/viewer/snapshot.test.ts` — protocol unit
  tests executed via `node --test`.
- `vite.loader.config.ts` — builds the self-contained IIFE bundle at
  `../internal/webassets/dist/renderer/loader.js`.
- `check_build.py` — opt-in verification and `--regenerate` script.

## Canonical gates stay Node-free

`make test` and `make test-prepare` never require Node or npm:
- `internal/webassets/webassets_test.go` verifies the Go-embedded
  `dist/renderer/loader.js` exclusively in memory.
- `tests/contracts/test_repo_drift_contracts.py` recomputes the pure-Python
  `inputs_digest` over `frontend/` sources and verifies exact parity with
  `internal/webassets/dist/assets.manifest.json` and `dist/renderer/loader.js`.

## Opt-in loader verification and regeneration

One-time explicit dependency preparation (never run by tests):

```sh
cd frontend && npm ci --ignore-scripts
```

Verification and regeneration (no installs):

```sh
python3 -B frontend/check_build.py              # typecheck, unit tests, reproducible scratch build & SHA-256 check
python3 -B frontend/check_build.py --regenerate # rebuild committed dist/renderer/loader.js + assets.manifest.json
```
