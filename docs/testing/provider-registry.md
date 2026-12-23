# Provider registry and neutral attempt audit (`TASK-012-01`)

Implementation and offline verification record for `TASK-012-01` ("Make provider
identity and attempt audit provider-neutral") under `EPIC-012`.

## Design decisions

1. **Provider identifier scheme (open decision owned by `TASK-012-01`)**:
   - `provider_id` identifies the **final model provider** receiving disclosed
     bytes (lowercase ASCII slug matching `^[a-z][a-z0-9-]{0,63}$`, e.g.,
     `codex`, `claude`, `agy`). Per-source allow lists (`provider_ids`) and
     semantic request identities key strictly on `provider_id`.
   - `transport_id` identifies the **runtime transport/program** reaching that
     provider (e.g., `codex-app-server`; future `dolgorae` under `TASK-012-05`).
   - `ProviderRegistry.ResolveDisclosure` maps either `provider_id` or a unique
     `transport_id` to its final model provider ID. Unknown or ambiguous
     transport IDs fail closed.
2. **Schema revision 32 (`provider_attempts.provider_id`)**:
   - Adds `provider_id TEXT NOT NULL DEFAULT ''` to `provider_attempts` and
     backfills existing rows from `provider_transport.value`'s `$.provider`
     field. Historical pre-transport rows retain `''`.
   - Preserves immutable rev-15 migration bytes while validating the exact
     rev-32 DDL across `validateProviderDeclarations` and
     `validateProviderNeutralDeclarations`.
3. **Provider status list (`GET /api/v1/providers`, `haeryong providers status`)**:
   - Returns `data: { items: [<provider_status>, ...] }` in deterministic
     registration order (`$defs/provider_status` and
     `$defs/provider_status_list` in `tests/contracts/schema.json`).
   - `HEAD /api/v1/providers` stays bodyless with matching status/headers.
   - Under `ai.enabled: false`, no provider driver/process is constructed and
     both `GET`/`HEAD /api/v1/providers` keep returning `503 FEATURE_NOT_READY`
     with `details.reason: "ai_disabled"`.
4. **Credential exclusions**:
   - `ManagedFilesWithProviders` aggregates concrete configuration and
     credential paths declared by every registered provider via
     `ProviderDeclaration.CredentialPaths` without reading contents.
   - Static `ProviderDeclaration` metadata is registered even while AI is
     disabled so exclusions remain active without constructing any driver.

## Observable assertions mapping

| Assertion | Primary implementation | Focused tests |
| --- | --- | --- |
| `T-012-01-01` | `internal/adapters/sqlite/provider_neutral_schema.go`, `provider_schema_validate.go`, `provider.go`, `provider_transport.go`, `cmd/haeryong/daemon.go` | `internal/adapters/sqlite/provider_neutral_integration_test.go`, `migration_integration_test.go`, `tests/e2e/test_headless.py` |
| `T-012-01-02` | `internal/domain/provider_registry.go`, `internal/application/work/provider_registry.go`, `provider.go`, `internal/application/{generation,questions,scan,storage}` | `internal/application/work/provider_registry_test.go`, `internal/application/import/provider_neutral_test.go`, `internal/adapters/sqlite/provider_neutral_integration_test.go` |
| `T-012-01-03` | `domain.ProviderSemanticRequestSHA`, `internal/adapters/ai/codex/input.go`, `generation/service.go`, `questions/service.go` | `internal/domain/provider_registry_test.go`, `internal/application/import/provider_neutral_test.go` |
| `T-012-01-04` | `work.ProviderRegistry.StatusList`, `internal/application/query/service.go`, `cmd/haeryong/daemon.go`, `tests/contracts/schema.json` | `internal/application/work/provider_registry_test.go`, `internal/adapters/http/v1/provider_test.go`, `cmd/haeryong/provider_status_integration_test.go`, `tests/contracts/test_provider_contracts.py` |
| `T-012-01-05` | `domain.ProviderRegistry.ResolveDisclosure`, `internal/application/storage/source_policy.go`, `internal/adapters/source/reader.go` | `internal/domain/provider_registry_test.go`, `internal/application/work/provider_registry_test.go`, `internal/adapters/source/seams_unit_test.go` |

## Review fixes (`herdr-review` ordinal 1 & ordinal 2)

- **F1 (AI-ON `/settings/ai` and native `providerStatus` compatibility):**
  Updated `frontend/src/client/provider-status.ts`, `api-client.ts`, `native.ts`,
  and `types.ts` (`ProviderStatusList`, optional `transport_id`) to strictly
  unwrap `{ items: ProviderStatus[] }` (selecting `codex` when present, else
  `items[0]`; rejecting empty/bare-object/malformed envelopes). Updated
  `frontend/src/client/{http,native}.test.ts` and
  `desktop/readerfacade/reader_test.go`, and regenerated committed web assets
  via `.venv/bin/python -B frontend/check_build.py --regenerate` (`consumable`
  and `internal/webassets/dist`).
- **F2 (rev-31 target DB `RestoreOutstanding` compatibility):**
  Guarded `providerAttemptInventoryForDB` in
  `internal/adapters/sqlite/copy_restore.go` via `pragma_table_info('provider_attempts')`
  so pre-migration rev-31 target databases select `''` instead of failing on
  missing `provider_id`.
- **F3 (multi-provider nomination batch partitioning):**
  Updated `planScopedNominationBatches` in
  `internal/application/scan/nomination.go` to partition eligible cards by
  `provider_id` before batch planning (preserving exact existing batch IDs when
  all eligible cards share one provider).
- **F4 (pinned `BinarySHA` enforcement):**
  `ProviderDeclaration.ValidateTransport` now enforces `v.BinarySHA == d.BinarySHA`
  when `d.BinarySHA != ""`.
- **F5 (truthful version on unavailable/unverified binaries):**
  Removed hardcoded `Version` defaults in `codex.Driver.Status` and
  `work.ProviderRegistry.StatusList` so unverified/unavailable binaries omit
  `version`.
- **F6 (Codex `config.toml` exclusion):**
  Added `config.toml` alongside `auth.json` in `codex.CredentialPaths`.
- **Alignment:**
  `storage.ManagedSourcePolicy` now fails closed on unresolved/ambiguous
  transport identifiers instead of comparing raw unknown strings against
  `provider_ids`; `internal/application/import/provider_neutral_test.go` asserts
  positive `AuthorizeMaintenance == nil` for registered `"offline-second"`.
- **Ordinal 2 local-verified follow-ups (N1, N2, N3):**
  All F1–F6 and alignments were confirmed `FIXED` by `herdr-review` ordinal 2.
  Fixed `N1` (`tests/integration/application/importer/authoring_integration_test.go:352`
  uses `codex.Declaration().BinarySHA` with fallback), `N2` (`batchReplanGen` in
  `internal/application/scan/nomination.go` skips optional `prov:<pid>:` prefix),
  and `N3` (`cmd/haeryong/controlled_ui_launcher_test.go:1648` unwraps
  `data.items[0]`).

## Executed verification summary

- Initial candidate `make test`: `prepare` PASS, `unit` PASS, `int` PASS,
  `e2e-system` `29/29` PASS; `e2e-ui` failed 1 test due to stale `SCHEMA_PIN`
  (`tests/e2e/test_cockpit.py:29`). After updating `SCHEMA_PIN` and
  `tests/contracts/README.md` to `facc4fa5cafa98e97d836180e8aa297adaf1a2e183997fa76a409f20d699407e`,
  `make test-e2e-ui` passed `4/4`.
- Post-F1–F6 & N1–N3 verification:
  - `frontend/check_build.py --regenerate` PASS, `npm run typecheck` PASS,
    `npm test` (`661/661`) PASS, `go -C desktop test -race -count=1 ./readerfacade/...` PASS.
  - `make test-prepare` PASS, `make test-unit` PASS (`1159` Go unit + `266` pytest unit),
    `make test-int` PASS (`137` pytest contracts including committed webassets/consumable
    drift and provider status list contract, plus Go `integration` incl. `authoring_integration_test.go`),
    `make test-e2e-ui` PASS (`4/4` with rebuilt webassets).
  - `go test -race -p 1 ./internal/application/scan/...` PASS (`21.521s`) and
    `go test -race -c -tags haeryong_controlled_ui ./cmd/haeryong` PASS.
- `python3 -B docs/testing/validate_docs.py` PASS (`0` issues) and `git diff --check` PASS.

## Limits and handoff

- Offline verification only: no Dolgorae process or adapter, no second real
  provider, no provider selection setting, no manager tools, and no new Haeryong
  web or Companion UI screens were added.
- Default `ai.enabled: false` behavior is unchanged.
- `e2e-system` (`29/29`) was run before the F1–F6 follow-ups and not redundantly
  re-run because F1–F6 affected unit/int/frontend/companion/e2e-ui paths;
  `make test-deploy` runs at `TASK-012-07` and Whole-Epic Validation under `vp-8`.
