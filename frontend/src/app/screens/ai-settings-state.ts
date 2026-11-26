// Pure state helpers, provider-probe controller, and revision-bound
// configuration flow for /settings/ai. Zero React or DOM dependencies so Node
// tests can verify zero-probe gating, concurrent probe cancellation, legacy
// config fallback, pending-restart mismatch detection, degraded intent safety,
// owner authority checks, and plan/commit/recover/restart transitions directly.
import type { DispatchAuthority, ShellController, ShellState } from "../../client/controller.ts";
import { invalidateProviderReadinessOnResync } from "../../client/provider-status.ts";
import { PendingSourceWriteError, reconcileSourceWrite } from "../../client/source-operations.ts";
import { resolveWriteIntent } from "../../client/source-write-intents.ts";
import type { ConfigurationIntent, SourceWriteIntents } from "../../client/source-write-intents.ts";
import { ApiError, NetworkError, StaleResponseError, UncertainResponseError } from "../../client/types.ts";
import type {
  CapabilitiesFeatures,
  ConfigurationCommitView,
  ConfigurationPlanImpact,
  ConfigurationPlanView,
  ConfigurationView,
  HaeryongClient,
  ProviderStatus,
} from "../../client/types.ts";
import { featureEnabled } from "./library-data.ts";
import { aiFeatureEnabled } from "./viewer-visibility.ts";

const AI_INTENT_KEY = "ai";

export interface ProviderProbeGateInput {
  verified: boolean;
  features: CapabilitiesFeatures | undefined;
  explicitRefresh: boolean;
  sawDegraded: boolean;
  authorityChanged: boolean;
}

export interface ProviderProbeSnapshot {
  status: ProviderStatus | null;
  error: string | null;
  loading: boolean;
  staleAfterResync: boolean;
}

export interface ProviderProbeSyncInput {
  verified: boolean;
  phase: ShellState["phase"];
  authority: string;
  aiEnabled: boolean;
  providerAvailable: boolean;
  explicitRefresh?: boolean;
}

export interface AiRuntimeMismatch {
  configuredEnabled: boolean;
  liveEnabled: boolean;
  pendingRestart: boolean;
}

export function aiEnabledFromConfig(view: ConfigurationView | null | undefined): boolean {
  const ai = view?.configuration?.ai;
  return typeof ai === "object" && ai !== null && ai.enabled === true;
}

export function shouldAutoProbeProvider(input: ProviderProbeGateInput): boolean {
  if (!input.verified) return false;
  if (!aiFeatureEnabled(input.features) || !featureEnabled(input.features, "provider")) {
    return false;
  }
  if (input.explicitRefresh) return true;
  return !input.sawDegraded && input.authorityChanged;
}

/**
 * Pure controller owning GET /api/v1/providers dispatch, superseding-run
 * cancellation, and passive-resync invalidation. Routine same-authority
 * capability refreshes never abort an in-flight probe.
 */
export class ProviderProbeController {
  #state: ProviderProbeSnapshot;
  #busy = false;
  #sawDegraded: boolean;
  #probedAuthority: string | null = null;
  #run = 0;
  #disposed = false;
  #listeners = new Set<() => void>();
  readonly client: Pick<HaeryongClient, "providerStatus">;

  constructor(
    client: Pick<HaeryongClient, "providerStatus">,
    initial: { initialProbeAllowed: boolean; verified: boolean; phase: ShellState["phase"]; probeCapable: boolean },
  ) {
    this.client = client;
    this.#sawDegraded = !initial.initialProbeAllowed || (!initial.verified && initial.phase !== "checking");
    this.#state = {
      status: null,
      error: null,
      loading: initial.verified && initial.probeCapable && !this.#sawDegraded,
      staleAfterResync: false,
    };
  }

  snapshot = (): ProviderProbeSnapshot => this.#state;

  get busy(): boolean {
    return this.#busy;
  }

  subscribe = (listener: () => void): (() => void) => {
    this.#disposed = false;
    this.#listeners.add(listener);
    return () => {
      this.#listeners.delete(listener);
    };
  };

  #apply(patch: Partial<ProviderProbeSnapshot>): void {
    if (this.#disposed) return;
    this.#state = { ...this.#state, ...patch };
    for (const listener of this.#listeners) listener();
  }

  dispose(): void {
    this.#disposed = true;
    this.#run += 1;
    this.#busy = false;
    this.#probedAuthority = null;
    this.#listeners.clear();
  }

  cancelInFlight(): void {
    this.#run += 1;
    this.#busy = false;
    if (this.#state.loading) {
      this.#apply({ loading: false });
    }
  }

  sync(input: ProviderProbeSyncInput): Promise<void> {
    if (!input.verified) {
      if (input.phase !== "checking") {
        this.#sawDegraded = true;
      }
      this.#run += 1;
      this.#busy = false;
      this.#apply({ status: null, error: null, loading: false, staleAfterResync: false });
      return Promise.resolve();
    }
    const probeCapable = input.aiEnabled && input.providerAvailable;
    if (!probeCapable) {
      this.#run += 1;
      this.#busy = false;
      this.#probedAuthority = null;
      this.#apply({ status: null, error: null, loading: false, staleAfterResync: false });
      return Promise.resolve();
    }
    const explicitRefresh = input.explicitRefresh === true;
    const authorityChanged = this.#probedAuthority !== input.authority;
    if (
      !shouldAutoProbeProvider({
        verified: input.verified,
        features: { ai: input.aiEnabled, provider: input.providerAvailable },
        explicitRefresh,
        sawDegraded: this.#sawDegraded,
        authorityChanged,
      })
    ) {
      if (!this.#busy && this.#state.loading) {
        this.#apply({ loading: false });
      }
      return Promise.resolve();
    }
    return this.#dispatch(input.authority);
  }

  refresh(input: Omit<ProviderProbeSyncInput, "explicitRefresh">): Promise<void> {
    if (!input.verified || !input.aiEnabled || !input.providerAvailable || this.#busy) {
      return Promise.resolve();
    }
    return this.sync({ ...input, explicitRefresh: true });
  }

  handleResync(verified: boolean, resyncReason?: string): void {
    const invalidated = invalidateProviderReadinessOnResync(
      {
        verified,
        busy: this.#busy,
        status: this.#state.status,
        error: this.#state.error,
        sawDegraded: this.#sawDegraded,
      },
      resyncReason,
    );
    if (!invalidated) return;
    this.#sawDegraded = invalidated.sawDegraded;
    this.#apply({
      status: invalidated.status,
      error: invalidated.error,
      staleAfterResync: invalidated.staleAfterResync,
    });
  }

  async #dispatch(authority: string): Promise<void> {
    const run = ++this.#run;
    this.#sawDegraded = false;
    this.#probedAuthority = authority;
    this.#busy = true;
    this.#apply({ loading: true, status: null, error: null, staleAfterResync: false });
    try {
      const value = await this.client.providerStatus();
      if (this.#disposed || run !== this.#run) return;
      this.#busy = false;
      this.#apply({ status: value, error: null, loading: false, staleAfterResync: false });
    } catch (cause) {
      if (this.#disposed || run !== this.#run) return;
      this.#busy = false;
      this.#apply({
        status: null,
        error: cause instanceof Error ? cause.message : String(cause),
        loading: false,
        staleAfterResync: false,
      });
    }
  }
}

export function aiRuntimeMismatch(
  configuration: ConfigurationView | null,
  features: CapabilitiesFeatures | undefined,
): AiRuntimeMismatch | null {
  if (!configuration) return null;
  const configuredEnabled = aiEnabledFromConfig(configuration);
  const liveEnabled = aiFeatureEnabled(features);
  return {
    configuredEnabled,
    liveEnabled,
    pendingRestart: configuredEnabled !== liveEnabled,
  };
}

export function aiSettingsAuthorityKey(
  state: Pick<ShellState, "capabilities" | "session">,
): string {
  return `${state.capabilities?.library_id ?? ""}:${state.session?.principal_id ?? ""}`;
}

export type AiToggleAuthority = Pick<
  ShellController,
  "captureDispatchAuthority" | "requireVerifiedDispatch" | "sourceWriteIntents"
> & {
  state?: Pick<ShellState, "phase" | "session" | "capabilities">;
  isCurrentDispatchAuthority?: (captured: DispatchAuthority | null) => boolean;
};

export type AiTogglePhase =
  | "idle"
  | "loading"
  | "ready"
  | "previewing"
  | "preview"
  | "committing"
  | "restarting"
  | "done"
  | "stale"
  | "error"
  | "pending"
  | "forbidden";

export interface AiToggleState {
  phase: AiTogglePhase;
  configuration: ConfigurationView | null;
  configuredEnabled: boolean | null;
  targetEnabled: boolean | null;
  plan: ConfigurationPlanView | null;
  reason: string | null;
  pending: { kind: "preview" | "commit"; operationId: string } | null;
}

function isAmbiguousAiWriteError(error: unknown): boolean {
  if (
    error instanceof PendingSourceWriteError ||
    error instanceof StaleResponseError ||
    error instanceof NetworkError ||
    error instanceof UncertainResponseError
  ) {
    return true;
  }
  if (error instanceof ApiError) {
    return (
      error.status >= 500 ||
      error.retryable ||
      error.code === "SERVICE_RECOVERING" ||
      error.code === "OPERATION_RECONCILIATION_REQUIRED"
    );
  }
  return false;
}

function isStalePlanError(error: unknown): boolean {
  return (
    error instanceof ApiError &&
    (error.status === 412 ||
      error.code === "STALE_PLAN" ||
      error.code === "PRECONDITION_FAILED" ||
      error.code === "INVALID_TRANSITION" ||
      error.code === "OPERATION_CONFLICT")
  );
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function targetEnabledFromPlan(plan: ConfigurationPlanView, fallback: boolean | null): boolean | null {
  if (typeof plan.impact?.ai?.enabled === "boolean") {
    return plan.impact.ai.enabled;
  }
  const normalizedAi = plan.normalized_changes?.ai;
  if (normalizedAi && typeof normalizedAi === "object" && typeof (normalizedAi as { enabled?: unknown }).enabled === "boolean") {
    return (normalizedAi as { enabled: boolean }).enabled;
  }
  return fallback;
}

function applyCommittedConfiguration(
  current: ConfigurationView | null,
  commitView: ConfigurationCommitView | undefined,
  nextEnabled: boolean | null,
): ConfigurationView | null {
  if (!current) return null;
  const nextRevision =
    typeof commitView?.config_revision === "number"
      ? commitView.config_revision
      : current.config_revision;
  const enabled = nextEnabled ?? aiEnabledFromConfig(current);
  return {
    ...current,
    config_revision: nextRevision,
    configuration: {
      ...current.configuration,
      ai: { enabled },
    },
  };
}

/**
 * Revision-bound 2-step toggle flow for library `ai.enabled`.
 * Lazily resolves controller write intents inside try/catch so mounting during
 * degraded or unverified phases never throws.
 */
export class AiToggleFlow {
  #state: AiToggleState = {
    phase: "idle",
    configuration: null,
    configuredEnabled: null,
    targetEnabled: null,
    plan: null,
    reason: null,
    pending: null,
  };
  #epoch = 0;
  #previewIntent: ConfigurationIntent | null = null;
  #restartTarget: boolean | null = null;
  #listeners = new Set<() => void>();
  readonly client: HaeryongClient;
  readonly authority: AiToggleAuthority;

  constructor(client: HaeryongClient, authority: AiToggleAuthority) {
    this.client = client;
    this.authority = authority;
  }

  snapshot = (): AiToggleState => this.#state;

  subscribe = (listener: () => void): (() => void) => {
    this.#listeners.add(listener);
    return () => {
      this.#listeners.delete(listener);
    };
  };

  #apply(patch: Partial<AiToggleState>): void {
    this.#state = { ...this.#state, ...patch };
    for (const listener of this.#listeners) listener();
  }

  dispose(): void {
    this.#epoch += 1;
    this.#restartTarget = null;
    this.#listeners.clear();
  }

  #currentIntents(): SourceWriteIntents | null {
    try {
      return this.authority.sourceWriteIntents();
    } catch {
      return null;
    }
  }

  #clearIntent(intents: SourceWriteIntents | null, intent: ConfigurationIntent): void {
    if (this.#previewIntent === intent) this.#previewIntent = null;
    if (intents && intents.configurations.get(AI_INTENT_KEY) === intent) {
      intents.configurations.delete(AI_INTENT_KEY);
    }
  }

  #isSameAuthority(captured: DispatchAuthority | null): boolean {
    if (captured === null) return false;
    if (this.authority.isCurrentDispatchAuthority) {
      return this.authority.isCurrentDispatchAuthority(captured);
    }
    try {
      this.authority.requireVerifiedDispatch(captured);
      return true;
    } catch {
      return false;
    }
  }

  #checkOwnerVerified(): { ok: true; captured: DispatchAuthority } | { ok: false; kind: "unverified" | "non_owner" } {
    const state = this.authority.state;
    if (state) {
      if (state.phase !== "verified") return { ok: false, kind: "unverified" };
      if (state.session?.scope.kind !== "owner") return { ok: false, kind: "non_owner" };
    }
    const captured = this.authority.captureDispatchAuthority();
    if (captured === null) return { ok: false, kind: "unverified" };
    return { ok: true, captured };
  }

  #liveAiEnabled(): boolean | null {
    const capabilities = this.authority.state?.capabilities;
    if (!capabilities) return null;
    return aiFeatureEnabled(capabilities.features);
  }

  #acceptPlan(plan: ConfigurationPlanView, fallbackTarget: boolean | null): void {
    this.#apply({
      phase: "preview",
      plan,
      targetEnabled: targetEnabledFromPlan(plan, fallbackTarget),
      pending: null,
      reason: null,
    });
  }

  #showFailure(
    error: unknown,
    intents: SourceWriteIntents | null,
    intent: ConfigurationIntent,
    epoch: number,
    captured: DispatchAuthority | null,
  ): void {
    if (epoch !== this.#epoch) return;
    const sameAuthority = this.#isSameAuthority(captured);
    const uncertain = isAmbiguousAiWriteError(error);
    if (uncertain) {
      this.#apply({
        phase: "pending",
        reason: sameAuthority ? errorMessage(error) : null,
        pending: { kind: intent.kind, operationId: intent.operationId },
      });
      return;
    }
    if (intent.outcome.state === "failed") {
      this.#clearIntent(intents, intent);
    }
    if (!sameAuthority) {
      this.#apply({
        phase: "idle",
        configuration: null,
        configuredEnabled: null,
        targetEnabled: null,
        plan: null,
        pending: null,
        reason: null,
      });
      return;
    }
    this.#apply({
      phase: isStalePlanError(error) ? "stale" : "error",
      reason: errorMessage(error),
      pending: null,
    });
  }

  async load(options?: { afterRestart?: boolean }): Promise<void> {
    const gate = this.#checkOwnerVerified();
    if (!gate.ok) {
      this.#epoch += 1;
      if (gate.kind === "non_owner") {
        this.#restartTarget = null;
        this.#apply({
          phase: "forbidden",
          configuration: null,
          configuredEnabled: null,
          targetEnabled: null,
          plan: null,
          pending: null,
          reason: "AI 기능 설정은 소유자 세션에서만 변경할 수 있습니다.",
        });
      } else {
        this.#apply({
          phase: "idle",
          plan: null,
          pending: null,
          reason: null,
        });
      }
      return;
    }
    const wasRestarting = this.#state.phase === "restarting";
    const priorTarget = this.#state.targetEnabled ?? this.#restartTarget;
    if (options?.afterRestart === true && priorTarget !== null) {
      this.#restartTarget = priorTarget;
    }
    const epoch = ++this.#epoch;
    this.#apply({ phase: "loading", plan: null, pending: null, reason: null });
    try {
      const configuration = await this.client.configurationView();
      if (epoch !== this.#epoch || !this.#isSameAuthority(gate.captured)) return;
      const intents = this.#currentIntents();
      const pending = intents?.configurations.get(AI_INTENT_KEY) ?? null;
      this.#previewIntent = pending?.kind === "preview" ? pending : null;
      const configuredEnabled = aiEnabledFromConfig(configuration);
      const liveEnabled = this.#liveAiEnabled();
      const awaitedTarget = this.#restartTarget;
      const restartCompleted =
        !pending &&
        (options?.afterRestart === true ||
          (wasRestarting && priorTarget !== null && configuredEnabled === priorTarget) ||
          (awaitedTarget !== null && configuredEnabled === awaitedTarget)) &&
        (liveEnabled === null || liveEnabled === configuredEnabled);
      if (restartCompleted || pending) {
        this.#restartTarget = null;
      }
      this.#apply({
        phase: pending ? "pending" : restartCompleted ? "done" : "ready",
        configuration,
        configuredEnabled,
        targetEnabled: typeof pending?.draft === "boolean" ? pending.draft : restartCompleted ? configuredEnabled : null,
        pending: pending ? { kind: pending.kind, operationId: pending.operationId } : null,
        reason: null,
      });
    } catch (error) {
      if (epoch !== this.#epoch) return;
      if (!this.#isSameAuthority(gate.captured)) {
        this.#apply({ phase: "idle", plan: null, pending: null, reason: null });
        return;
      }
      if (error instanceof ApiError && error.status === 403) {
        this.#apply({
          phase: "forbidden",
          configuration: null,
          configuredEnabled: null,
          targetEnabled: null,
          plan: null,
          pending: null,
          reason: "AI 기능 설정은 소유자 세션에서만 변경할 수 있습니다.",
        });
        return;
      }
      this.#apply({
        phase: "error",
        reason: errorMessage(error),
        pending: null,
      });
    }
  }

  cancel(): void {
    const intents = this.#currentIntents();
    const current = intents?.configurations.get(AI_INTENT_KEY) ?? null;
    if (
      this.#state.phase === "committing" ||
      this.#state.phase === "restarting" ||
      this.#state.pending?.kind === "commit" ||
      current?.kind === "commit"
    ) {
      return;
    }
    if (this.#previewIntent) this.#clearIntent(intents, this.#previewIntent);
    this.#epoch += 1;
    this.#apply({
      phase: this.#state.configuration ? "ready" : "idle",
      plan: null,
      targetEnabled: null,
      reason: null,
      pending: null,
    });
  }

  async preview(nextEnabled: boolean): Promise<void> {
    const configuration = this.#state.configuration;
    const intents = this.#currentIntents();
    if (
      !configuration ||
      !intents ||
      intents.configurations.has(AI_INTENT_KEY) ||
      ["previewing", "committing", "pending", "restarting"].includes(this.#state.phase)
    ) {
      return;
    }
    const gate = this.#checkOwnerVerified();
    if (!gate.ok) return;
    this.authority.requireVerifiedDispatch(gate.captured);
    const epoch = ++this.#epoch;
    const operationId = crypto.randomUUID();
    const intent: ConfigurationIntent = {
      kind: "preview",
      operationId,
      draft: nextEnabled,
      outcome: { state: "pending" },
    };
    this.#previewIntent = intent;
    this.#restartTarget = null;
    intents.configurations.set(AI_INTENT_KEY, intent);
    this.#apply({ phase: "previewing", targetEnabled: nextEnabled, plan: null, reason: null });
    try {
      const plan = await resolveWriteIntent(
        intent,
        () => {
          this.authority.requireVerifiedDispatch(gate.captured);
          return this.client.configurationPlan(
            {
              scope: { kind: "library" },
              expected_config_revision: configuration.config_revision,
              changes: { ai: { enabled: nextEnabled } },
            },
            operationId,
          );
        },
        isAmbiguousAiWriteError,
      );
      if (epoch === this.#epoch && this.#isSameAuthority(gate.captured)) {
        this.#acceptPlan(plan as ConfigurationPlanView, nextEnabled);
        if (epoch === this.#epoch) this.#clearIntent(intents, intent);
      }
    } catch (error) {
      this.#showFailure(error, intents, intent, epoch, gate.captured);
    }
  }

  async commit(confirmed: boolean): Promise<void> {
    const plan = this.#state.plan;
    if (!plan || this.#state.phase !== "preview") return;
    const requiresConfirmation =
      plan.impact.requires_confirmation === true || plan.impact.controlled_restart_required === true;
    if (requiresConfirmation && !confirmed) {
      this.#apply({ reason: "데몬 제어 재시작 및 AI 설정 변경 영향을 확인해 주세요." });
      return;
    }
    const gate = this.#checkOwnerVerified();
    if (!gate.ok) return;
    this.authority.requireVerifiedDispatch(gate.captured);
    const intents = this.#currentIntents();
    if (!intents) return;
    const epoch = ++this.#epoch;
    const operationId = plan.plan_id;
    const intent: ConfigurationIntent = {
      kind: "commit",
      operationId,
      planId: plan.plan_id,
      baseRevision: plan.base_config_revision,
      draft: this.#state.targetEnabled,
      plan,
      outcome: { state: "pending" },
    };
    intents.configurations.set(AI_INTENT_KEY, intent);
    this.#apply({ phase: "committing", reason: null });
    try {
      const commitView = (await resolveWriteIntent(
        intent,
        () => {
          this.authority.requireVerifiedDispatch(gate.captured);
          return this.client.configurationPlanCommit(
            plan.plan_id,
            { expected_config_revision: plan.base_config_revision, confirmed: true },
            operationId,
          );
        },
        isAmbiguousAiWriteError,
      )) as ConfigurationCommitView | undefined;
      if (epoch === this.#epoch && this.#isSameAuthority(gate.captured)) {
        const restartRequired = plan.impact.controlled_restart_required === true;
        const nextEnabled = targetEnabledFromPlan(plan, this.#state.targetEnabled);
        const liveEnabled = this.#liveAiEnabled();
        const stillRestarting =
          restartRequired &&
          (nextEnabled === null || liveEnabled === null || liveEnabled !== nextEnabled);
        const updatedConfig = applyCommittedConfiguration(this.#state.configuration, commitView, nextEnabled);
        this.#restartTarget = stillRestarting ? nextEnabled : null;
        if (epoch === this.#epoch) this.#clearIntent(intents, intent);
        this.#apply({
          phase: stillRestarting ? "restarting" : "done",
          configuration: updatedConfig,
          configuredEnabled: nextEnabled ?? this.#state.configuredEnabled,
          targetEnabled: nextEnabled,
          plan: null,
          pending: null,
          reason: null,
        });
      }
    } catch (error) {
      this.#showFailure(error, intents, intent, epoch, gate.captured);
    }
  }

  async recover(): Promise<void> {
    const intents = this.#currentIntents();
    const pending = intents?.configurations.get(AI_INTENT_KEY) ?? null;
    if (!pending || this.#state.phase !== "pending") return;
    const gate = this.#checkOwnerVerified();
    if (!gate.ok) return;
    this.authority.requireVerifiedDispatch(gate.captured);
    const epoch = ++this.#epoch;
    this.#apply({ phase: pending.kind === "preview" ? "previewing" : "committing", reason: null });
    try {
      const result = await resolveWriteIntent(
        pending,
        () => reconcileSourceWrite<ConfigurationPlanView | ConfigurationCommitView>(pending.operationId, (id) => this.client.operation(id)),
        isAmbiguousAiWriteError,
      );
      if (epoch === this.#epoch && this.#isSameAuthority(gate.captured)) {
        if (pending.kind === "preview") {
          this.#acceptPlan(result as ConfigurationPlanView, typeof pending.draft === "boolean" ? pending.draft : null);
        } else {
          const commitView = result as ConfigurationCommitView | undefined;
          const impact = (commitView?.impact ?? pending.plan?.impact) as ConfigurationPlanImpact | undefined;
          const restartRequired = impact?.controlled_restart_required === true;
          const nextEnabled =
            typeof impact?.ai?.enabled === "boolean"
              ? impact.ai.enabled
              : typeof pending.draft === "boolean"
                ? pending.draft
                : this.#state.configuredEnabled;
          const liveEnabled = this.#liveAiEnabled();
          const stillRestarting =
            restartRequired &&
            (nextEnabled === null || liveEnabled === null || liveEnabled !== nextEnabled);
          const updatedConfig = applyCommittedConfiguration(this.#state.configuration, commitView, nextEnabled);
          this.#restartTarget = stillRestarting ? nextEnabled : null;
          this.#apply({
            phase: stillRestarting ? "restarting" : "done",
            configuration: updatedConfig,
            configuredEnabled: nextEnabled,
            targetEnabled: nextEnabled,
            plan: null,
            pending: null,
            reason: null,
          });
        }
        if (epoch === this.#epoch) this.#clearIntent(intents, pending);
      }
    } catch (error) {
      this.#showFailure(error, intents, pending, epoch, gate.captured);
    }
  }
}
