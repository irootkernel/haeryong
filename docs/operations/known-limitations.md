# Known release limitations

| Area | Release classification | Current behavior and recovery |
| --- | --- | --- |
| Distribution | Declared release boundary | macOS ARM64 headless and matching Wails app, with selected Chrome and same-host private Tailscale verification. Physical second-device, iOS/iPadOS Safari, Android Chrome, Linux and AMD64 runtime remain outside the selected release qualification. Linux `systemd` service management is unavailable. Archive signing and notarization were not performed. |
| No-GUI operation | Direct release observation `not_run` | The headless package has no Wails requirement and the per-user LaunchAgent outlives the Companion. Actual native installation and service operation ran in an existing user GUI login domain. An injected domain test exercised the no-GUI guidance. Operation across a real non-graphical login or logout/login remains unqualified. |
| Private Reader | Declared release boundary | Each exact immutable version needs a manual `renderer_mappings` entry and matching private Serve origin. A confirmed configuration change restarts the daemon. Use the already assigned sticky upstream for a previously opened version. An unmapped version can remain available as files but reports `renderer_remote_ingress` for the remote renderer. |
| Provider | Declared release boundary | The supported host-local provider is Codex 0.164.0 Darwin ARM64, SHA-256 `d8990e3ee7acfbc26f91265b12a1a83f0fee40d0e0f8f1f40a37d4ec21f499cf`. Select the stable absolute executable at LaunchAgent install. An absent or mismatched pin leaves AI unavailable. Use `providers status` to inspect current availability and truthful unknown quota. |
| Subscription model access | Observed, with a verified alternative | The tested ChatGPT account rejected `gpt-6.2-sol` during execution after a ready provider status. Codex returned `model_not_found`; Haeryong exposed `provider_failed`. Explicit `gpt-6.1-sol` selection in CLI request JSON worked for both approved smoke requests on the same binary and account. CLI/API request fields provide model and effort overrides. The browser and Companion select the provider. The provider catalog does not establish model access. |
| Copies | Declared release boundary | Coherent backup is manual and host-local. Scheduled backup, encrypted export and `decisions` export records are unavailable. Directory and ZIP payload export support the explicitly listed record families. Protected restore verifies schema and the migration fingerprint before replacement. |
| Erasure and rollback | Declared release boundary | Confirmed purge removes eligible live data and respects pins. SSD traces, snapshots, backup/export copies and provider-side records can survive. Restoring a host or VM snapshot can rewind application identity and receipt history. Use Haeryong's protected restore and reconcile old external work before re-enabling access or automation. |
| DF-02 and DF-03 | Low, tracked for follow-up | Crash-retained read pins protect bytes from collection; during cancellation, synchronous pin release can wait for a bounded writer. Both behaviors retain storage safety and can delay reclamation or cancellation. |
| DF-05 | Low, tracked for follow-up | Versions comparison presents one bounded file-difference batch at a time. |
| DF-07 and DF-08 | Low, tracked for follow-up | Provider binary checks do not make a mutable path atomic across replacement and spawn. Standalone status reads make their own bounded local probe. Keep the selected pin stable. |
| DF-09 | Low, tracked for follow-up | Large semantic nomination can add SQLite writer work while it checks current per-item scope. It remains an open performance refinement. |
| DF-10 | Low, tracked for follow-up | The shared Reader notice can outlast the page that triggered it. The [installed Reader record](../testing/installed-reader-qualification.md#companion-and-cleanup) observes this in Wails after the exact readable page recovered. Other clients still need their own reproduction. |

## Observed walkthrough issues

The selected RC.5 CLI refuses `--records decisions` before dispatch. Its process exit is 2 and its
JSON envelope is `INVALID_INPUT` with `FEATURE_NOT_READY` as the message. This differs from the
generic HTTP unavailable mapping. For this local selection, use the observed exit and message when
classifying a refusal. It is a Medium automation-compatibility limitation. No export or job is
created. The [release X05 result](../testing/epic-010-release-gate.md#x05-capability-refusal-matrix)
records the exact behavior.

The severity labels indicate their impact on this selected release. The [walkthrough](../testing/release-owner-walkthrough.md) records the exact recovery boundaries.

| Observation | Severity and disposition | Acceptance condition and result |
| --- | --- | --- |
| First private exposure preview detected a listener/port mismatch | Low, recovered in the fixture | Match the running service's port, verify the same library ready after restart, then confirm private Connect. The corrected plan and reconnect passed. |
| Initial native scroll and controlled Ask/Links actions did not reach their selected content | Low, ordinary viewport gesture unresolved | A later controlled Wails run showed the saved answer and pinned navigation. The independent WebKit checks exercised both authored bodies. Ordinary native scroll in that viewport was not recovered. |
| Ordinary Wails first-device UI pairing | Medium qualification limit for first native enrollment | The ordinary Task03 gesture created no pending pairing. An ordinary first-device UI pass requires a visible request, exact approval and resumed authenticated Reader. The protected typed route and remembered Wails attach passed. If the ordinary Companion produces no matching request, use [Browser Connect](../user/operator-guide.md#connect-to-one-library) and protected local approval to continue in Chrome. |
| Installed provider status was ready before execution failed for the chosen model | Medium for that account/model, recovered within the authorized smoke | The alternate explicit model must save the cited Ask and generation with closed attempts. Both passed for the same pinned account. The application surfaces `provider_failed`; native terminal evidence located `model_not_found`. |

For the configuration and platform boundaries, the release gate must verify the selected macOS ARM64 paths and the documented unavailable responses. For the deferred items, the release gate still requires readable recovered state, exact immutable content, current delivery authority, and no loss of retained records. The workaround for the stale notice is to confirm the page identity and readable content after reopen. A remaining unloadable page, unexpected authority change or data loss would require a new assessment under the current release gate.

[Platform and provider selection](../decisions.md#owner-amendment-2026-11-24-selected-macos-arm64-release-baseline-for-epic-010) · [Bounded retest](../decisions.md#owner-amendment-2026-11-25-bounded-epic-010-installed-smoke-retest) · [Owner walkthrough scope](../testing/release-owner-walkthrough.md#owner-uat-disposition) · [Deployment](deployment.md) · [Deferred feedback and observed impacts](../deferred-feedback/README.md)
