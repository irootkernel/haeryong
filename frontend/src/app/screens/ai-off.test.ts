// Pure-Node regressions for Slice S3 (MOD-10..MOD-13):
// - AI-OFF sidebar, Settings Hub, other-settings nav, legacy/undefined features fallback, and Home guidance
// - Library AI cleanup, non-AI Drafts entry, and DraftControl write vs retry separation
// - Reader Ask tab + live-withdrawal draft retention, ManagementLinks, SourcePanel
//   historical vs empty assessments, Versions semantic block, SourceSettings provider fields
// - /settings/ai ProviderProbeController real call counts + cancellation, legacy ai config
//   fallback, pending-restart mismatch, degraded lazy intents, owner guard, and AiToggleFlow
//   commit/recover/controlled-restart (same runtime_generation) transitions
import assert from "node:assert/strict";
import test from "node:test";

import { PendingSourceWriteError } from "../../client/source-operations.ts";
import { SourceWriteIntents } from "../../client/source-write-intents.ts";
import { ApiError, DispatchBlockedError } from "../../client/types.ts";
import type {
  CapabilitiesFeatures,
  ConfigurationCommitRequest,
  ConfigurationPlanRequest,
  ConfigurationPlanView,
  ConfigurationView,
  HaeryongClient,
  OperationView,
  ProviderStatus,
} from "../../client/types.ts";
import { readSchedulerStatus } from "./action-policy-state.ts";
import {
  AiToggleFlow,
  ProviderProbeController,
  aiEnabledFromConfig,
  aiRuntimeMismatch,
  aiSettingsAuthorityKey,
  shouldAutoProbeProvider,
} from "./ai-settings-state.ts";
import type { AiToggleAuthority } from "./ai-settings-state.ts";
import { QuestionHistory } from "./question-history.ts";
import {
  aiFeatureEnabled,
  draftCapabilities,
  homeSectionGuidance,
  libraryCapabilities,
  otherSettingsLinks,
  primaryNavItems,
  readerContextTabs,
  settingsAiStatusLabel,
  settingsHubItems,
  showManagementLinks,
  showSourceAssessmentBlock,
  showSourceProviderSettings,
  showVersionSemanticAssessment,
} from "./viewer-visibility.ts";

const AI_OFF_FEATURES: CapabilitiesFeatures = {
  ai: false,
  drafts: true,
  provider: false,
  generation: false,
  questions: false,
  scans: false,
  scheduler: false,
  management_overlays: false,
  document_purpose: true,
  purpose_discovery: true,
  search: true,
  references: true,
  backlinks: true,
  review: true,
  annotations: true,
  backup: true,
};

const AI_ON_FEATURES: CapabilitiesFeatures = {
  ...AI_OFF_FEATURES,
  ai: true,
  provider: true,
  generation: true,
  questions: true,
  scans: true,
  scheduler: true,
  management_overlays: true,
};

function sampleProviderStatus(model = "gpt-5-codex"): ProviderStatus {
  return {
    provider_id: "codex",
    state: "ready",
    authentication_mode: "chatgpt",
    model,
    ordinary_usage_allowed: true,
    read_only: true,
    lookup_supported: true,
    cancellation_supported: true,
    input_formats: ["text/plain"],
    output_format: "directory",
    native_input_telemetry: true,
    models: [model],
    catalog_proves_access: false,
  };
}

test("MOD-10: primary nav, settings hub, other-settings links, legacy/unknown features fallback, and home guidance", () => {
  assert.deepEqual(
    primaryNavItems(AI_OFF_FEATURES).map((item) => item.path),
    ["/", "/library", "/projects"],
  );
  assert.deepEqual(
    primaryNavItems(AI_ON_FEATURES).map((item) => item.path),
    ["/", "/library", "/projects", "/maintenance"],
  );

  // Undefined features shows "확인 중" (not falsely "꺼짐"); legacy server without explicit `ai` infers from AI sub-features.
  assert.equal(settingsAiStatusLabel(undefined), "확인 중");
  assert.equal(aiFeatureEnabled(undefined), false);
  assert.equal(settingsHubItems(undefined).find((item) => item.path === "/settings/ai")?.status, "확인 중");
  assert.equal(aiFeatureEnabled({ provider: true }), true);
  assert.equal(settingsAiStatusLabel({ provider: true }), "켜짐");
  assert.equal(aiFeatureEnabled({ ai: false, provider: true }), false);
  assert.equal(settingsAiStatusLabel({ ai: false, provider: true }), "꺼짐");

  const hubOff = settingsHubItems(AI_OFF_FEATURES);
  assert.deepEqual(
    hubOff.map((item) => item.path),
    [
      "/settings/backup",
      "/settings/storage",
      "/settings/projects",
      "/settings/sessions",
      "/settings/retention",
      "/connect",
      "/settings/ai",
    ],
  );
  assert.equal(hubOff.find((item) => item.path === "/settings/ai")?.status, "꺼짐");
  assert.equal(hubOff.find((item) => item.path === "/settings/storage")?.label, "저장 공간");
  assert.ok(!hubOff.some((item) => item.path === "/settings/sources" || item.path === "/settings/general"));

  const hubOn = settingsHubItems(AI_ON_FEATURES);
  assert.equal(hubOn.find((item) => item.path === "/settings/ai")?.status, "켜짐");
  assert.ok(hubOn.some((item) => item.path === "/settings/maintenance"));

  const linksOff = otherSettingsLinks(AI_OFF_FEATURES, "/settings/ai");
  assert.ok(linksOff.some((item) => item.path === "/settings" && item.label === "설정 홈"));
  assert.ok(linksOff.some((item) => item.path === "/connect" && item.label === "연결 및 장치"));
  assert.ok(linksOff.some((item) => item.path === "/settings/projects" && item.label === "프로젝트 및 소스"));
  assert.ok(!linksOff.some((item) => item.path === "/settings/maintenance"));
  assert.ok(!linksOff.some((item) => item.path === "/settings/general"));
  assert.ok(!linksOff.some((item) => item.path === "/settings/ai"));

  const linksOn = otherSettingsLinks(AI_ON_FEATURES, "/settings/sessions");
  assert.ok(linksOn.some((item) => item.path === "/settings/maintenance"));
  assert.ok(linksOn.some((item) => item.path === "/settings/ai" && item.label === "AI 기능 설정"));
  assert.ok(!linksOn.some((item) => item.path === "/settings/sessions"));

  assert.equal(homeSectionGuidance(AI_OFF_FEATURES).includes("의미 평가"), false);
  assert.equal(homeSectionGuidance(AI_ON_FEATURES).includes("의미 평가"), true);
});

test("MOD-11: library buttons, freshness visibility, and DraftControl write vs retry decoupling", () => {
  const libOff = libraryCapabilities(AI_OFF_FEATURES);
  assert.equal(libOff.showGeneration, false);
  assert.equal(libOff.showDrafts, true);
  assert.equal(libOff.showFreshness(false), false);
  assert.equal(libOff.showFreshness(true), true);

  const libOn = libraryCapabilities(AI_ON_FEATURES);
  assert.equal(libOn.showGeneration, true);
  assert.equal(libOn.showDrafts, true);
  assert.equal(libOn.showFreshness(false), true);
  assert.equal(libOn.showFreshness(true), true);

  assert.equal(libraryCapabilities({ generation: true }).showDrafts, true);
  assert.equal(libraryCapabilities({}).showDrafts, false);

  assert.deepEqual(draftCapabilities("verified", "owner", AI_OFF_FEATURES), {
    canWrite: true,
    canRetryGeneration: false,
  });
  assert.deepEqual(draftCapabilities("verified", "owner", AI_ON_FEATURES), {
    canWrite: true,
    canRetryGeneration: true,
  });
  assert.deepEqual(draftCapabilities("degraded", "owner", AI_OFF_FEATURES), {
    canWrite: false,
    canRetryGeneration: false,
  });
  assert.deepEqual(draftCapabilities("verified", "device", AI_OFF_FEATURES), {
    canWrite: false,
    canRetryGeneration: false,
  });
  assert.deepEqual(draftCapabilities("verified", "owner", { drafts: false, generation: false }), {
    canWrite: false,
    canRetryGeneration: false,
  });
});

test("MOD-12: reader ask tab with withdrawal retention, QuestionHistory.cancel, overlays, assessments, versions, and source provider hiding", async () => {
  assert.deepEqual(readerContextTabs(AI_OFF_FEATURES, "evidence"), ["evidence", "notes", "links"]);
  // Live capability withdrawal keeps an already-open Ask tab mounted so the draft is retained.
  assert.deepEqual(readerContextTabs(AI_OFF_FEATURES, "ask"), ["evidence", "notes", "ask", "links"]);
  assert.deepEqual(readerContextTabs(AI_ON_FEATURES, "evidence"), ["evidence", "notes", "ask", "links"]);

  // QuestionHistory.cancel() preserves already-loaded Q&A rows (ready AND in-flight more=true) while dropping late replies.
  let calls = 0;
  let releasePending!: (value: { items: never[]; next_cursor: null }) => void;
  const history = new QuestionHistory({
    questionList: async () => {
      calls += 1;
      if (calls === 1) return { items: [{ question_id: "q-1", version_id: "v1" }] as never, next_cursor: "cur-2" };
      return new Promise((resolve) => { releasePending = resolve; });
    },
  } as unknown as HaeryongClient);
  await history.load("v1", () => {});
  assert.equal(history.state.phase, "ready");
  assert.equal(history.state.items.length, 1);
  history.cancel();
  assert.equal(history.state.phase, "ready");
  assert.equal(history.state.items.length, 1);
  const inFlightMore = history.load("v1", () => {}, true);
  history.cancel();
  releasePending({ items: [{ question_id: "q-late", version_id: "v1" }] as never, next_cursor: null });
  await inFlightMore;
  assert.equal(history.state.phase, "idle");
  assert.equal(history.state.items.length, 1);
  assert.equal(history.state.items[0]?.question_id, "q-1");

  assert.equal(showManagementLinks(AI_OFF_FEATURES), false);
  assert.equal(showManagementLinks(AI_ON_FEATURES), true);

  assert.equal(showSourceAssessmentBlock(AI_OFF_FEATURES, false), false);
  assert.equal(showSourceAssessmentBlock(AI_OFF_FEATURES, true), true);
  assert.equal(showSourceAssessmentBlock(AI_ON_FEATURES, false), true);

  assert.equal(showVersionSemanticAssessment(AI_OFF_FEATURES), false);
  assert.equal(showVersionSemanticAssessment(AI_ON_FEATURES), true);

  assert.equal(showSourceProviderSettings(AI_OFF_FEATURES), false);
  assert.equal(showSourceProviderSettings(AI_ON_FEATURES), true);
  assert.equal(showSourceProviderSettings({ provider: true }), true);
});

test("MOD-13: shouldAutoProbeProvider enforces zero-probe under AI OFF or missing provider transport", () => {
  assert.equal(
    shouldAutoProbeProvider({
      verified: true,
      features: AI_OFF_FEATURES,
      explicitRefresh: false,
      sawDegraded: false,
      authorityChanged: true,
    }),
    false,
  );
  assert.equal(
    shouldAutoProbeProvider({
      verified: true,
      features: AI_OFF_FEATURES,
      explicitRefresh: true,
      sawDegraded: false,
      authorityChanged: false,
    }),
    false,
  );
  assert.equal(
    shouldAutoProbeProvider({
      verified: true,
      features: { ai: true, provider: false },
      explicitRefresh: true,
      sawDegraded: false,
      authorityChanged: true,
    }),
    false,
  );
  assert.equal(
    shouldAutoProbeProvider({
      verified: false,
      features: AI_ON_FEATURES,
      explicitRefresh: true,
      sawDegraded: false,
      authorityChanged: true,
    }),
    false,
  );
  assert.equal(
    shouldAutoProbeProvider({
      verified: true,
      features: AI_ON_FEATURES,
      explicitRefresh: false,
      sawDegraded: true,
      authorityChanged: true,
    }),
    false,
  );
  assert.equal(
    shouldAutoProbeProvider({
      verified: true,
      features: AI_ON_FEATURES,
      explicitRefresh: false,
      sawDegraded: false,
      authorityChanged: true,
    }),
    true,
  );
  assert.equal(
    shouldAutoProbeProvider({
      verified: true,
      features: AI_ON_FEATURES,
      explicitRefresh: true,
      sawDegraded: true,
      authorityChanged: false,
    }),
    true,
  );
  // Legacy server without explicit `ai` key still probes when `provider: true`.
  assert.equal(
    shouldAutoProbeProvider({
      verified: true,
      features: { provider: true },
      explicitRefresh: false,
      sawDegraded: false,
      authorityChanged: true,
    }),
    true,
  );
});

test("MOD-13: ProviderProbeController enforces zero calls when AI/provider OFF, single call when ON, and drops superseded responses", async () => {
  let calls = 0;
  const resolvers: Array<(value: ProviderStatus) => void> = [];
  const client: Pick<HaeryongClient, "providerStatus"> = {
    providerStatus: () => {
      calls += 1;
      return new Promise<ProviderStatus>((resolve) => {
        resolvers.push(resolve);
      });
    },
  };

  // Case 1: ai=false -> 0 calls on sync AND explicit refresh.
  const probeOff = new ProviderProbeController(client, {
    initialProbeAllowed: true,
    verified: true,
    phase: "verified",
    probeCapable: false,
  });
  await probeOff.sync({ verified: true, phase: "verified", authority: "L:G:P", aiEnabled: false, providerAvailable: false });
  await probeOff.refresh({ verified: true, phase: "verified", authority: "L:G:P", aiEnabled: false, providerAvailable: false });
  assert.equal(calls, 0);
  assert.equal(probeOff.snapshot().status, null);
  assert.equal(probeOff.snapshot().loading, false);

  // Case 2: ai=true, provider=false -> 0 calls on sync AND explicit refresh.
  await probeOff.sync({ verified: true, phase: "verified", authority: "L:G:P", aiEnabled: true, providerAvailable: false });
  await probeOff.refresh({ verified: true, phase: "verified", authority: "L:G:P", aiEnabled: true, providerAvailable: false });
  assert.equal(calls, 0);

  // Case 3: ai=true, provider=true -> 1 call; routine same-authority re-sync during flight does NOT cancel or duplicate it.
  const probeOn = new ProviderProbeController(client, {
    initialProbeAllowed: true,
    verified: true,
    phase: "verified",
    probeCapable: true,
  });
  const firstRun = probeOn.sync({ verified: true, phase: "verified", authority: "L:G:P", aiEnabled: true, providerAvailable: true });
  assert.equal(calls, 1);
  assert.equal(probeOn.busy, true);
  // Simulate 4s recheck(true) re-calling sync with identical authority & booleans while probe is in flight.
  await probeOn.sync({ verified: true, phase: "verified", authority: "L:G:P", aiEnabled: true, providerAvailable: true });
  assert.equal(calls, 1);
  assert.equal(probeOn.busy, true);
  resolvers[0]!(sampleProviderStatus("codex-first"));
  await firstRun;
  assert.equal(probeOn.busy, false);
  assert.equal(probeOn.snapshot().status?.model, "codex-first");

  // Case 4: Concurrent authority change / cancellation drops superseded response cleanly.
  const supersededRun = probeOn.refresh({ verified: true, phase: "verified", authority: "L:G:P", aiEnabled: true, providerAvailable: true });
  assert.equal(calls, 2);
  const replacementRun = probeOn.sync({ verified: true, phase: "verified", authority: "L:G2:P", aiEnabled: true, providerAvailable: true });
  assert.equal(calls, 3);
  // Resolve the OLD call after the new one started: must be ignored!
  resolvers[1]!(sampleProviderStatus("codex-stale"));
  await supersededRun;
  assert.equal(probeOn.snapshot().status, null);
  assert.equal(probeOn.snapshot().loading, true);
  // Resolve the NEW call: applied cleanly!
  resolvers[2]!(sampleProviderStatus("codex-fresh"));
  await replacementRun;
  assert.equal(probeOn.snapshot().status?.model, "codex-fresh");
  assert.equal(probeOn.snapshot().loading, false);

  // Case 5: Dropping aiEnabled to false during an in-flight probe cancels and ignores the late response.
  const cancelledRun = probeOn.refresh({ verified: true, phase: "verified", authority: "L:G2:P", aiEnabled: true, providerAvailable: true });
  assert.equal(calls, 4);
  await probeOn.sync({ verified: true, phase: "verified", authority: "L:G2:P", aiEnabled: false, providerAvailable: false });
  resolvers[3]!(sampleProviderStatus("codex-after-off"));
  await cancelledRun;
  assert.equal(probeOn.snapshot().status, null);
  assert.equal(probeOn.snapshot().loading, false);

  // Case 6: Dev StrictMode dispose() + subscribe() + sync() resets #probedAuthority so mount 2 re-probes cleanly.
  const strictProbe = new ProviderProbeController(client, {
    initialProbeAllowed: true,
    verified: true,
    phase: "verified",
    probeCapable: true,
  });
  const unsub1 = strictProbe.subscribe(() => {});
  const mount1 = strictProbe.sync({ verified: true, phase: "verified", authority: "L:G3:P", aiEnabled: true, providerAvailable: true });
  assert.equal(calls, 5);
  unsub1();
  strictProbe.dispose();
  const unsub2 = strictProbe.subscribe(() => {});
  const mount2 = strictProbe.sync({ verified: true, phase: "verified", authority: "L:G3:P", aiEnabled: true, providerAvailable: true });
  assert.equal(calls, 6);
  resolvers[4]!(sampleProviderStatus("codex-aborted-mount1"));
  await mount1;
  assert.equal(strictProbe.snapshot().status, null);
  resolvers[5]!(sampleProviderStatus("codex-remount"));
  await mount2;
  assert.equal(strictProbe.snapshot().status?.model, "codex-remount");
  assert.equal(strictProbe.snapshot().loading, false);
  unsub2();
});

test("MOD-13: legacy ai config fallback, pending-restart mismatch, and scheduler ai_disabled", () => {
  const legacyView: ConfigurationView = {
    config_revision: 3,
    etag: "\"3\"",
    configuration: { projects: {} },
  };
  assert.equal(aiEnabledFromConfig(legacyView), false);
  assert.equal(aiEnabledFromConfig(null), false);
  assert.equal(aiEnabledFromConfig({ ...legacyView, configuration: { projects: {}, ai: { enabled: true } } }), true);

  const mismatch = aiRuntimeMismatch(
    { ...legacyView, configuration: { projects: {}, ai: { enabled: true } } },
    AI_OFF_FEATURES,
  );
  assert.deepEqual(mismatch, { configuredEnabled: true, liveEnabled: false, pendingRestart: true });
  assert.deepEqual(aiRuntimeMismatch(legacyView, AI_OFF_FEATURES), {
    configuredEnabled: false,
    liveEnabled: false,
    pendingRestart: false,
  });

  const sched = readSchedulerStatus({
    scheduler: {
      available: false,
      paused: false,
      reason: "ai_disabled",
      last_checked_at: null,
      next_due_at: null,
      schedules: [],
      recent_coalesced: [],
      unchecked_windows: [],
    },
  });
  assert.equal(sched.available, false);
  assert.equal(sched.paused, false);
  assert.equal(sched.reason, "ai_disabled");

  assert.notEqual(
    aiSettingsAuthorityKey({ capabilities: { library_id: "lib-a" } as never, session: { principal_id: "p1" } as never }),
    aiSettingsAuthorityKey({ capabilities: { library_id: "lib-b" } as never, session: { principal_id: "p1" } as never }),
  );
});

function fakeAiFlowHarness(options: {
  phase?: "verified" | "degraded";
  scopeKind?: string | null;
  features?: CapabilitiesFeatures;
  throwIntents?: boolean;
  config?: ConfigurationView;
} = {}) {
  const intents = new SourceWriteIntents();
  let phase = options.phase ?? "verified";
  let scopeKind: string | null = options.scopeKind === undefined ? "owner" : options.scopeKind;
  let features: CapabilitiesFeatures = options.features ?? AI_OFF_FEATURES;
  let throwIntents = options.throwIntents ?? false;
  let configCalls = 0;
  let authNonce = 1;
  const planCalls: Array<{ request: ConfigurationPlanRequest; key: string }> = [];
  const commitCalls: Array<{ planId: string; request: ConfigurationCommitRequest; key: string }> = [];
  const operationCalls: string[] = [];

  let config: ConfigurationView = options.config ?? {
    config_revision: 5,
    etag: "\"5\"",
    configuration: { projects: {}, ai: { enabled: false } },
  };
  let nextPlan: ConfigurationPlanView = {
    plan_id: "plan-ai-1",
    base_config_revision: config.config_revision,
    expires_at: "2026-12-01T00:00:00Z",
    normalized_changes: { ai: { enabled: true } },
    affected_permissions_revisions: {},
    impact: {
      controlled_restart_required: true,
      requires_confirmation: true,
      ai: { enabled: true, changed: true },
    },
  };
  let planError: unknown = null;
  let commitError: unknown = null;
  let operationReply: OperationView | null = null;

  const client = {
    async configurationView(): Promise<ConfigurationView> {
      configCalls += 1;
      return structuredClone(config);
    },
    async configurationPlan(request: ConfigurationPlanRequest, key: string): Promise<ConfigurationPlanView> {
      planCalls.push({ request: structuredClone(request), key });
      if (planError) throw planError;
      return structuredClone(nextPlan);
    },
    async configurationPlanCommit(planId: string, request: ConfigurationCommitRequest, key: string) {
      commitCalls.push({ planId, request: structuredClone(request), key });
      if (commitError) throw commitError;
      const nextRev = request.expected_config_revision + 1;
      config = {
        ...config,
        config_revision: nextRev,
        configuration: {
          ...config.configuration,
          ai: { enabled: nextPlan.impact.ai?.enabled ?? false },
        },
      };
      return { plan_id: planId, config_revision: nextRev, impact: structuredClone(nextPlan.impact) };
    },
    async operation(id: string): Promise<OperationView> {
      operationCalls.push(id);
      if (!operationReply) throw new ApiError(404, "NOT_FOUND", false);
      return structuredClone(operationReply);
    },
  } as unknown as HaeryongClient;

  const authority: AiToggleAuthority = {
    get state() {
      return {
        phase,
        session: scopeKind === null ? null : ({ scope: { kind: scopeKind }, principal_id: "owner-1", library_id: "lib-1" } as never),
        capabilities: { library_id: "lib-1", runtime_generation: "gen-unchanged", features } as never,
      };
    },
    captureDispatchAuthority: () => (phase === "verified" ? { nonce: authNonce, libraryId: "lib-1", runtimeGeneration: "gen-unchanged" } : null),
    requireVerifiedDispatch: (captured) => {
      if (phase !== "verified" || !captured || captured.nonce !== authNonce) {
        throw new DispatchBlockedError();
      }
    },
    isCurrentDispatchAuthority: (captured) => phase === "verified" && captured !== null && captured.nonce === authNonce,
    sourceWriteIntents: () => {
      if (throwIntents) throw new DispatchBlockedError();
      return intents;
    },
  };

  return {
    client,
    authority,
    intents,
    get configCalls() { return configCalls; },
    planCalls,
    commitCalls,
    operationCalls,
    setPhase(next: "verified" | "degraded") { phase = next; },
    setScope(next: string | null) { scopeKind = next; },
    setFeatures(next: CapabilitiesFeatures) { features = next; },
    setThrowIntents(next: boolean) { throwIntents = next; },
    bumpAuthority() { authNonce += 1; },
    setPlan(plan: ConfigurationPlanView) { nextPlan = plan; },
    setPlanError(err: unknown) { planError = err; },
    setCommitError(err: unknown) { commitError = err; },
    setOperationReply(reply: OperationView | null) { operationReply = reply; },
  };
}

test("MOD-13: AiToggleFlow resolves intents lazily on degraded render and guards load on verified owner (including null session)", async () => {
  const harness = fakeAiFlowHarness({ phase: "degraded", throwIntents: true });
  const flow = new AiToggleFlow(harness.client, harness.authority);
  await flow.load();
  assert.equal(flow.snapshot().phase, "idle");
  assert.equal(harness.configCalls, 0);

  // Non-owner verified session and missing session both scrub to forbidden without loading config.
  harness.setPhase("verified");
  harness.setScope("device");
  harness.setThrowIntents(false);
  await flow.load();
  assert.equal(flow.snapshot().phase, "forbidden");
  assert.equal(flow.snapshot().configuration, null);
  assert.equal(harness.configCalls, 0);

  harness.setScope(null);
  await flow.load();
  assert.equal(flow.snapshot().phase, "forbidden");
  assert.equal(harness.configCalls, 0);
});

test("MOD-13: AiToggleFlow updates configuration revision on commit and exits restarting cleanly to done when runtime_generation stays unchanged", async () => {
  const harness = fakeAiFlowHarness();
  const flow = new AiToggleFlow(harness.client, harness.authority);
  const authorityBefore = aiSettingsAuthorityKey(harness.authority.state!);
  await flow.load();
  assert.equal(flow.snapshot().phase, "ready");
  assert.equal(flow.snapshot().configuredEnabled, false);

  await flow.preview(true);
  assert.equal(flow.snapshot().phase, "preview");
  assert.equal(flow.snapshot().targetEnabled, true);
  assert.deepEqual(harness.planCalls[0]?.request, {
    scope: { kind: "library" },
    expected_config_revision: 5,
    changes: { ai: { enabled: true } },
  });

  // Cancel from preview resets to ready and clears preview intent.
  flow.cancel();
  assert.equal(flow.snapshot().phase, "ready");
  assert.equal(flow.snapshot().plan, null);
  assert.equal(harness.intents.configurations.has("ai"), false);

  // Preview again, verify unconfirmed commit is blocked, then confirm & commit -> restarting with updated config revision.
  await flow.preview(true);
  await flow.commit(false);
  assert.equal(flow.snapshot().phase, "preview");
  assert.equal(harness.commitCalls.length, 0);
  assert.ok(flow.snapshot().reason);

  await flow.commit(true);
  assert.equal(flow.snapshot().phase, "restarting");
  assert.equal(flow.snapshot().configuredEnabled, true);
  assert.equal(flow.snapshot().configuration?.config_revision, 6);
  assert.equal(flow.snapshot().configuration?.configuration.ai?.enabled, true);
  assert.equal(harness.commitCalls.length, 1);
  assert.deepEqual(harness.commitCalls[0], {
    planId: "plan-ai-1",
    request: { expected_config_revision: 5, confirmed: true },
    key: "plan-ai-1",
  });
  assert.equal(harness.intents.configurations.has("ai"), false);

  // Controlled restart completes with UNCHANGED runtime_generation (same authorityKey) while features.ai flips true:
  // Even if a concurrent plain load() races with load({ afterRestart: true }), #restartTarget preserves transition to "done"!
  harness.setFeatures(AI_ON_FEATURES);
  assert.equal(aiSettingsAuthorityKey(harness.authority.state!), authorityBefore);
  const restartLoad = flow.load({ afterRestart: true });
  const racingLoad = flow.load();
  await Promise.all([restartLoad, racingLoad]);
  assert.equal(flow.snapshot().phase, "done");
  assert.equal(flow.snapshot().configuredEnabled, true);
  assert.equal(flow.snapshot().configuration?.config_revision, 6);
  assert.equal(aiRuntimeMismatch(flow.snapshot().configuration, AI_ON_FEATURES)?.pendingRestart, false);

  // Stale authority during in-flight commit drops the success reply instead of mutating state under the new authority.
  const staleHarness = fakeAiFlowHarness();
  let releaseCommit!: () => void;
  const originalCommit = staleHarness.client.configurationPlanCommit.bind(staleHarness.client);
  staleHarness.client.configurationPlanCommit = async (planId, request, key) => {
    await new Promise<void>((resolve) => { releaseCommit = resolve; });
    return originalCommit(planId, request, key);
  };
  const staleFlow = new AiToggleFlow(staleHarness.client, staleHarness.authority);
  await staleFlow.load();
  await staleFlow.preview(true);
  const pendingCommit = staleFlow.commit(true);
  staleHarness.bumpAuthority();
  releaseCommit();
  await pendingCommit;
  assert.equal(staleFlow.snapshot().phase, "committing");
  assert.equal(staleFlow.snapshot().configuredEnabled, false);

  // No-restart commit updates configuration revision so a follow-up preview uses the fresh revision (no 412).
  const noRestart = fakeAiFlowHarness({
    config: { config_revision: 10, etag: "\"10\"", configuration: { projects: {}, ai: { enabled: false } } },
  });
  noRestart.setPlan({
    plan_id: "plan-noop",
    base_config_revision: 10,
    expires_at: "2026-12-01T00:00:00Z",
    normalized_changes: { ai: { enabled: false } },
    affected_permissions_revisions: {},
    impact: { controlled_restart_required: false, requires_confirmation: false, ai: { enabled: false, changed: false } },
  });
  const flow2 = new AiToggleFlow(noRestart.client, noRestart.authority);
  await flow2.load();
  await flow2.preview(false);
  await flow2.commit(false);
  assert.equal(flow2.snapshot().phase, "done");
  assert.equal(flow2.snapshot().configuration?.config_revision, 11);
  assert.equal(flow2.snapshot().configuration?.configuration.ai?.enabled, false);
  await flow2.preview(true);
  assert.equal(noRestart.planCalls[1]?.request.expected_config_revision, 11);
});

test("MOD-13: AiToggleFlow handles stale 412/STALE_PLAN and pending commit recovery for both still-restarting and already-restarted live states", async () => {
  const harness = fakeAiFlowHarness();
  const flow = new AiToggleFlow(harness.client, harness.authority);
  await flow.load();

  harness.setPlanError(new ApiError(412, "PRECONDITION_FAILED", false));
  await flow.preview(true);
  assert.equal(flow.snapshot().phase, "stale");
  assert.equal(harness.intents.configurations.has("ai"), false);

  // Path 1: Still restarting (live features.ai is still false while committed nextEnabled is true).
  harness.setPlanError(null);
  await flow.load();
  await flow.preview(true);
  harness.setCommitError(new PendingSourceWriteError("plan-ai-1"));
  await flow.commit(true);
  assert.equal(flow.snapshot().phase, "pending");
  assert.equal(flow.snapshot().pending?.kind, "commit");
  assert.equal(flow.snapshot().pending?.operationId, "plan-ai-1");

  // Cancel must be ignored during pending commit.
  flow.cancel();
  assert.equal(flow.snapshot().phase, "pending");
  assert.equal(harness.intents.configurations.get("ai")?.kind, "commit");

  harness.setOperationReply({
    operation_id: "plan-ai-1",
    state: "completed",
    original_status: 200,
    result_ref: null,
    job_id: null,
    result_metadata: {
      plan_id: "plan-ai-1",
      config_revision: 6,
      impact: { controlled_restart_required: true, ai: { enabled: true, changed: true } },
    },
  });
  await flow.recover();
  assert.equal(flow.snapshot().phase, "restarting");
  assert.equal(flow.snapshot().configuredEnabled, true);
  assert.equal(flow.snapshot().configuration?.config_revision, 6);
  assert.equal(flow.snapshot().configuration?.configuration.ai?.enabled, true);
  assert.deepEqual(harness.operationCalls, ["plan-ai-1"]);
  assert.equal(harness.commitCalls.length, 1);
  assert.equal(harness.intents.configurations.has("ai"), false);

  // Path 2: Daemon already finished restarting before recover() runs (live features.ai === true === nextEnabled) -> transitions cleanly to "done"!
  const restarted = fakeAiFlowHarness();
  const flowRestarted = new AiToggleFlow(restarted.client, restarted.authority);
  await flowRestarted.load();
  await flowRestarted.preview(true);
  restarted.setCommitError(new PendingSourceWriteError("plan-ai-1"));
  await flowRestarted.commit(true);
  assert.equal(flowRestarted.snapshot().phase, "pending");

  restarted.setFeatures(AI_ON_FEATURES);
  restarted.setOperationReply({
    operation_id: "plan-ai-1",
    state: "completed",
    original_status: 200,
    result_ref: null,
    job_id: null,
    result_metadata: {
      plan_id: "plan-ai-1",
      config_revision: 6,
      impact: { controlled_restart_required: true, ai: { enabled: true, changed: true } },
    },
  });
  await flowRestarted.recover();
  assert.equal(flowRestarted.snapshot().phase, "done");
  assert.equal(flowRestarted.snapshot().configuredEnabled, true);
  assert.equal(flowRestarted.snapshot().configuration?.config_revision, 6);
  assert.equal(flowRestarted.snapshot().configuration?.configuration.ai?.enabled, true);
  assert.equal(restarted.intents.configurations.has("ai"), false);
});
