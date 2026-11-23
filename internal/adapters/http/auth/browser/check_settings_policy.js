async page => {
  const c = SETTINGS_POLICY_CONSTANTS;
  const pathFromUrl = raw => {
    if (typeof raw !== "string" || !raw.startsWith(c.base)) return "";
    return raw.slice(c.base.length).split(/[?#]/)[0] || "/";
  };
  const requestClassifier = req => {
    const headers = req.headers();
    const passiveRead = headers["haeryong-passive-read"] === "1";
    let framePathname = "";
    try {
      framePathname = pathFromUrl(req.frame()?.url() || "");
    } catch {
      framePathname = "";
    }
    return {
      frame_pathname: framePathname,
      passive_read: passiveRead,
      read_class: passiveRead ? "passive" : "active",
    };
  };
  const cases = [];
  const errors = [];
  const expectedConsoleNegatives = [];
  const httpLog = [];
  const configGetLog = [];
  const expectedNegatives = [];
  const unexpectedHttp = [];
  let currentStage = "init";
  let expectedNegative = null;
  let failedStage = null;
  let failureError = null;

  const matchesExpectedNegative = (spec, stage, method, reqPath, status) => {
    if (!spec || stage !== spec.stage) return false;
    if (method && spec.method !== method) return false;
    if (status !== undefined && spec.status !== status) return false;
    if (Array.isArray(spec.paths)) {
      return spec.paths.includes(reqPath);
    }
    return spec.path === reqPath;
  };

  page.on("pageerror", e => {
    errors.push({ stage: currentStage, kind: "pageerror", text: String(e) });
  });
  page.on("console", m => {
    if (m.type() !== "error") return;
    const locPath = pathFromUrl(m.location()?.url || "");
    if (
      expectedNegative &&
      currentStage === expectedNegative.stage &&
      (matchesExpectedNegative(expectedNegative, currentStage, null, locPath, undefined) ||
        (!locPath && m.text().includes("Failed to load resource"))) &&
      m.text().includes(String(expectedNegative.status))
    ) {
      expectedConsoleNegatives.push({
        stage: currentStage,
        path: locPath || expectedNegative.path || (expectedNegative.paths || []).join(","),
        text: m.text(),
      });
      return;
    }
    errors.push({ stage: currentStage, kind: "console", path: locPath, text: m.text() });
  });
  page.on("response", res => {
    const reqPath = pathFromUrl(res.url());
    if (!reqPath || res.status() < 400) return;
    const req = res.request();
    const entry = {
      stage: currentStage,
      method: req.method(),
      path: reqPath,
      status: res.status(),
      ...requestClassifier(req),
    };
    httpLog.push(entry);
    if (matchesExpectedNegative(expectedNegative, entry.stage, entry.method, entry.path, entry.status)) {
      expectedNegatives.push(entry);
    } else {
      unexpectedHttp.push(entry);
    }
  });

  const record = (name, ok, detail = {}) => {
    cases.push({ name, stage: currentStage, ok: Boolean(ok), detail });
    if (!ok) throw new Error(`Case failed at ${currentStage}: ${name} (${JSON.stringify(detail)})`);
  };

  try {
    // Seed remembered owner session in localStorage and exercise S07 initial load failure + Retry on /settings/maintenance
    currentStage = "maintenance.s07-load-failure";
    await page.evaluate(token => localStorage.setItem("haeryong.owner-session.v1", token), c.token);
    let configFaultTargetPath = "/settings/maintenance";
    let failNextConfigGet = true;
    const configFaultHandler = async route => {
      const req = route.request();
      if (req.method() === "GET") {
        const cls = requestClassifier(req);
        const shouldInject =
          failNextConfigGet &&
          !cls.passive_read &&
          cls.frame_pathname === configFaultTargetPath;
        if (
          currentStage === "maintenance.s07-load-failure" ||
          currentStage === "maintenance.s07-retry" ||
          currentStage === "retention.s07-load-failure" ||
          currentStage === "retention.s07-retry"
        ) {
          configGetLog.push({
            stage: currentStage,
            method: "GET",
            path: pathFromUrl(req.url()),
            ...cls,
            expected_pathname: configFaultTargetPath,
            fault_armed: failNextConfigGet,
            injected_503: shouldInject,
          });
        }
        if (shouldInject) {
          failNextConfigGet = false;
          await route.fulfill({
            status: 503,
            contentType: "application/json",
            body: JSON.stringify({
              error: {
                code: "SERVICE_UNAVAILABLE",
                message: "simulated initial configuration read failure",
                retryable: true,
                details: {},
              },
            }),
          });
          return;
        }
      }
      await route.continue();
    };
    await page.route("**/api/v1/configuration", configFaultHandler);
    expectedNegative = {
      stage: "maintenance.s07-load-failure",
      method: "GET",
      path: "/api/v1/configuration",
      status: 503,
    };
    try {
      await page.goto(c.base + "/settings/maintenance");
      await page.waitForFunction(
        () =>
          document.querySelector(".service-state")?.getAttribute("data-state") === "verified" &&
          document.querySelector('[data-testid="maintenance-unloaded-notice"]') !== null &&
          document.querySelector('[data-testid="maintenance-issue"]') !== null,
        null,
        { timeout: 25000 }
      );
    } finally {
      expectedNegative = null;
    }
    const maintFieldsetOnFail = await page.locator('[data-testid="schedule-settings-fieldset"]').count();
    record(
      "maintenance.s07-initial-read-failure-hides-controls",
      maintFieldsetOnFail === 0,
      { maintFieldsetOnFail }
    );

    currentStage = "maintenance.s07-retry";
    await page.locator('[data-testid="maintenance-reload-button"]').click();
    await page.waitForFunction(
      () =>
        document.querySelector('[data-testid="scheduler-status-banner"]') !== null &&
        document.querySelector('[data-testid="schedule-mode-select"]') !== null,
      null,
      { timeout: 15000 }
    );
    record("maintenance.s07-retry-recovers-form", true);

    // 1. Active scheduler banner with real post-restart recent_coalesced & unchecked_windows
    currentStage = "maintenance.banner";
    const bannerText = await page.locator('[data-testid="scheduler-status-banner"]').innerText();
    record(
      "maintenance.honest-scheduler-banner",
      bannerText.includes("available") &&
        bannerText.includes("service_stopped") &&
        bannerText.includes("coalesced_missed_count=2") &&
        bannerText.includes("수동 정비"),
      { bannerText }
    );

    // 2. Library schedule mode switch -> interval, depth -> full_scope, freshness_assessment -> auto
    currentStage = "maintenance.library-edit";
    await page.locator('[data-testid="schedule-mode-select"]').selectOption("interval");
    await page.locator('[data-testid="schedule-interval-seconds"]').fill("1800");
    await page.locator('[data-testid="maintenance-depth-select"]').selectOption("full_scope");
    await page.locator('select[aria-label="freshness_assessment"]').selectOption("auto");

    // Non-default-Enter: pressing Enter inside interval input does not auto-commit or create a commit without preview/confirm
    await page.locator('[data-testid="schedule-interval-seconds"]').press("Enter");
    const commitVisibleBeforePreview = await page.locator('[data-testid="maintenance-commit-button"]').count();
    record("maintenance.non-default-enter-no-commit", commitVisibleBeforePreview === 0);

    await page.locator('[data-testid="maintenance-preview-button"]').click();
    await page.locator('[data-testid="maintenance-preview-panel"]').waitFor({ timeout: 15000 });
    const schedImpactText = await page.locator('[data-testid="preview-schedule-impact"]').innerText();
    record(
      "maintenance.library-preview-impact",
      schedImpactText.includes("future_only_recompute") &&
        schedImpactText.includes("available"),
      { schedImpactText }
    );
    record(
      "maintenance.commit-disabled-before-confirm",
      await page.locator('[data-testid="maintenance-commit-button"]').isDisabled()
    );
    await page.locator('[data-testid="maintenance-confirm-checkbox"]').check();
    await page.locator('[data-testid="maintenance-commit-button"]').click();
    await page.waitForFunction(
      () => document.querySelector('[data-testid="maintenance-preview-panel"]') === null,
      null,
      { timeout: 15000 }
    );
    const revAfterLib = Number(await page.locator('[data-testid="maintenance-config-revision"]').innerText());
    record("maintenance.library-schedule-committed", revAfterLib >= 2, { revAfterLib });

    // 2b. C3: Uncertain write on /settings/maintenance preview + route remount + receipt recovery (zero repeat POST)
    currentStage = "maintenance.uncertain-preview-recover";
    await page.locator('[data-testid="schedule-interval-seconds"]').fill("2400");
    let maintPlanPostCount = 0;
    let maintCapturedOpId = null;
    let maintFirstOpPoll = true;
    const maintOpPolls = [];
    const maintUncertainPlanHandler = async route => {
      if (route.request().method() === "POST" && maintPlanPostCount === 0) {
        maintPlanPostCount++;
        maintCapturedOpId = route.request().headers()["idempotency-key"] || null;
        await route.fetch();
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: "{",
        });
        return;
      }
      if (route.request().method() === "POST") {
        maintPlanPostCount++;
      }
      await route.continue();
    };
    const maintUncertainOpHandler = async route => {
      const url = route.request().url();
      const opId = url.split("/api/v1/operations/")[1]?.split(/[?#]/)[0] || "";
      maintOpPolls.push(opId);
      if (maintFirstOpPoll && opId === maintCapturedOpId) {
        maintFirstOpPoll = false;
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            data: {
              operation_id: opId,
              state: "uncertain_network_drop",
            },
          }),
        });
        return;
      }
      await route.continue();
    };
    await page.route("**/api/v1/configuration/plans", maintUncertainPlanHandler);
    await page.route("**/api/v1/operations/*", maintUncertainOpHandler);
    try {
      await page.locator('[data-testid="maintenance-preview-button"]').click();
      await page.locator('[data-testid="maintenance-pending-panel"]').waitFor({ timeout: 15000 });
      const reloadDisabledWhilePending = await page.locator('[data-testid="maintenance-reload-button"]').isDisabled();
      record("maintenance.pending-disables-reload-button", reloadDisabledWhilePending);

      // Remount via SPA navigation to /settings/ai and back to /settings/maintenance
      await page.locator('a[href="/settings/ai"]').click();
      await page.waitForFunction(() => location.pathname === "/settings/ai", null, { timeout: 15000 });
      await page.locator('a[href="/settings/maintenance"]').click();
      await page.waitForFunction(
        () =>
          location.pathname === "/settings/maintenance" &&
          document.querySelector('[data-testid="maintenance-pending-panel"]') !== null &&
          document.querySelector('[data-testid="schedule-interval-seconds"]') !== null,
        null,
        { timeout: 15000 }
      );
      const draftIntervalAfterRemount = await page.locator('[data-testid="schedule-interval-seconds"]').inputValue();
      const reloadStillDisabledAfterRemount = await page.locator('[data-testid="maintenance-reload-button"]').isDisabled();
      record(
        "maintenance.remount-preserves-pending-and-draft",
        draftIntervalAfterRemount === "2400" && reloadStillDisabledAfterRemount,
        { draftIntervalAfterRemount, reloadStillDisabledAfterRemount }
      );

      // Recover via original operation receipt without repeating POST
      await page.locator('[data-testid="maintenance-recover-button"]').click();
      await page.locator('[data-testid="maintenance-preview-panel"]').waitFor({ timeout: 15000 });
      await page.locator('[data-testid="maintenance-cancel-button"]').click();
      await page.waitForFunction(
        () => document.querySelector('[data-testid="maintenance-preview-panel"]') === null,
        null,
        { timeout: 15000 }
      );
      const draftAfterCancelRecoveredPlan = await page.locator('[data-testid="schedule-interval-seconds"]').inputValue();
      record(
        "maintenance.recover-reconciles-original-receipt-once",
        maintPlanPostCount === 1 &&
          Boolean(maintCapturedOpId) &&
          maintOpPolls.filter(id => id === maintCapturedOpId).length >= 2 &&
          draftAfterCancelRecoveredPlan === "2400",
        { maintPlanPostCount, maintCapturedOpId, maintOpPolls, draftAfterCancelRecoveredPlan }
      );
      // Reset interval back to 1800 via reload(reset) or editing back to 1800
      await page.locator('[data-testid="schedule-interval-seconds"]').fill("1800");
    } finally {
      await page.unroute("**/api/v1/configuration/plans", maintUncertainPlanHandler);
      await page.unroute("**/api/v1/operations/*", maintUncertainOpHandler);
    }

    // 3. Switch to Project scope via scope selector -> /settings/maintenance?project=<id>
    currentStage = "maintenance.project-select";
    await page.locator('[data-testid="maintenance-scope-selector"]').selectOption(c.project);
    await page.waitForFunction(
      expectedProject =>
        new URL(location.href).searchParams.get("project") === expectedProject &&
        document.querySelector('[data-testid="project-effective-schedule"]') !== null,
      c.project,
      { timeout: 15000 }
    );
    const inheritedEffText = await page.locator('[data-testid="project-effective-schedule"]').innerText();
    const effScopeText = await page.locator('[data-testid="project-effective-scope"]').innerText();
    const effBudgetsText = await page.locator('[data-testid="project-effective-budgets"]').innerText();
    const effDepthInitial = await page.locator('[data-testid="project-effective-depth"]').innerText();
    record(
      "maintenance.project-initially-inherits-library-schedule-and-renders-scope-budgets",
      inheritedEffText.includes("서재 기본 일정 상속") &&
        inheritedEffText.includes("interval") &&
        inheritedEffText.includes("1800초") &&
        effScopeText.includes("selected_projects") &&
        effScopeText.includes("제외됨") &&
        effBudgetsText.includes("동시 AI 작업 1") &&
        effBudgetsText.includes("실행당 제공자 시도 20") &&
        effBudgetsText.includes("최대 실행 시간 1800초") &&
        effDepthInitial.includes("full_scope"),
      { inheritedEffText, effScopeText, effBudgetsText, effDepthInitial }
    );

    // 3b. C1 & C2: Unsaved project depth/budget override selection can be checked and cancelled before commit;
    // explicit depth override ("deep_semantic") is not clamped by library "full_scope"
    currentStage = "maintenance.project-unsaved-override-cancel";
    await page.locator('[data-testid="project-depth-override-checkbox"]').check();
    await page.locator('[data-testid="maintenance-depth-select"]').selectOption("deep_semantic");
    const effDepthWhenOverridden = await page.locator('[data-testid="project-effective-depth"]').innerText();
    await page.locator('[data-testid="project-depth-override-checkbox"]').uncheck();
    const effDepthAfterCancelUnsaved = await page.locator('[data-testid="project-effective-depth"]').innerText();
    record(
      "maintenance.project-unsaved-depth-override-cancellable-and-unclamped",
      effDepthWhenOverridden.includes("deep_semantic") && effDepthAfterCancelUnsaved.includes("full_scope"),
      { effDepthWhenOverridden, effDepthAfterCancelUnsaved }
    );

    // 3c. D1 (EE-T01-AF1 / TO2-R-F2 / TE-R1): Dirty local draft (content_generation="draft") reconciled
    // against competing owner commits adding persisted project depth/schedule (via passive refresh) and
    // persisted project budgets (via manual Reload), with no unchecked+disabled trap and no unrequested schedule:null
    currentStage = "maintenance.project-dirty-competing-override-reconcile";
    await page.locator('select[aria-label="content_generation"]').selectOption("draft");
    const bgProjCommit1 = await page.evaluate(async cfg => {
      const curRes = await fetch(cfg.base + "/api/v1/configuration", {
        headers: { Authorization: "Bearer " + cfg.token },
      });
      const cur = (await curRes.json()).data;
      const planKey = crypto.randomUUID();
      const planRes = await fetch(cfg.base + "/api/v1/configuration/plans", {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": planKey,
        },
        body: JSON.stringify({
          scope: { kind: "project", project_id: cfg.project },
          expected_config_revision: cur.config_revision,
          changes: {
            maintenance: {
              schedule: { mode: "calendar", cron: "15 5 * * *", timezone: "UTC" },
              depth: "change_focused",
            },
          },
        }),
      });
      const plan = (await planRes.json()).data;
      const commitRes = await fetch(cfg.base + `/api/v1/configuration/plans/${plan.plan_id}/commit`, {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": plan.plan_id,
        },
        body: JSON.stringify({
          expected_config_revision: plan.base_config_revision,
          confirmed: true,
        }),
      });
      const committed = (await commitRes.json()).data;
      return { commitStatus: commitRes.status, newRevision: committed.config_revision };
    }, c);
    // Wait for passive invalidation refresh to advance revision and reconcile the dirty draft
    await page.waitForFunction(
      expectedRev =>
        Number(document.querySelector('[data-testid="maintenance-config-revision"]')?.textContent) === expectedRev &&
        document.querySelector('[data-testid="project-depth-override-locked-note"]') !== null,
      bgProjCommit1.newRevision,
      { timeout: 15000 }
    );
    const passiveDepthChecked = await page.locator('[data-testid="project-depth-override-checkbox"]').isChecked();
    const passiveDepthDisabled = await page.locator('[data-testid="project-depth-override-checkbox"]').isDisabled();
    const passiveEffDepth = await page.locator('[data-testid="project-effective-depth"]').innerText();
    const passiveSchedChecked = await page.locator('[data-testid="project-schedule-override-checkbox"]').isChecked();
    const passiveEffSched = await page.locator('[data-testid="project-effective-schedule"]').innerText();
    const passiveDirtyContentGen = await page.locator('select[aria-label="content_generation"]').inputValue();
    record(
      "maintenance.project-dirty-passive-refresh-reconciles-new-depth-and-schedule-overrides",
      bgProjCommit1.commitStatus === 200 &&
        passiveDepthChecked &&
        passiveDepthDisabled &&
        passiveEffDepth.includes("change_focused") &&
        passiveSchedChecked &&
        passiveEffSched.includes("프로젝트 개별 일정 적용") &&
        passiveEffSched.includes("15 5 * * *") &&
        passiveDirtyContentGen === "draft",
      {
        bgProjCommit1,
        passiveDepthChecked,
        passiveDepthDisabled,
        passiveEffDepth,
        passiveSchedChecked,
        passiveEffSched,
        passiveDirtyContentGen,
      }
    );

    // Competing owner commits a project budget override; trigger manual Reload while draft is still dirty
    const bgProjCommit2 = await page.evaluate(async cfg => {
      const curRes = await fetch(cfg.base + "/api/v1/configuration", {
        headers: { Authorization: "Bearer " + cfg.token },
      });
      const cur = (await curRes.json()).data;
      const planKey = crypto.randomUUID();
      const planRes = await fetch(cfg.base + "/api/v1/configuration/plans", {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": planKey,
        },
        body: JSON.stringify({
          scope: { kind: "project", project_id: cfg.project },
          expected_config_revision: cur.config_revision,
          changes: {
            maintenance: {
              max_concurrent_ai_jobs: 1,
              max_provider_attempts_per_run: 12,
              max_run_seconds: 900,
            },
          },
        }),
      });
      const plan = (await planRes.json()).data;
      const commitRes = await fetch(cfg.base + `/api/v1/configuration/plans/${plan.plan_id}/commit`, {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": plan.plan_id,
        },
        body: JSON.stringify({
          expected_config_revision: plan.base_config_revision,
          confirmed: true,
        }),
      });
      const committed = (await commitRes.json()).data;
      return { commitStatus: commitRes.status, newRevision: committed.config_revision };
    }, c);
    await page.locator('[data-testid="maintenance-reload-button"]').click();
    await page.waitForFunction(
      expectedRev =>
        Number(document.querySelector('[data-testid="maintenance-config-revision"]')?.textContent) === expectedRev &&
        document.querySelector('[data-testid="project-budgets-override-locked-note"]') !== null,
      bgProjCommit2.newRevision,
      { timeout: 15000 }
    );
    const manualBudgetsChecked = await page.locator('[data-testid="project-budgets-override-checkbox"]').isChecked();
    const manualBudgetsDisabled = await page.locator('[data-testid="project-budgets-override-checkbox"]').isDisabled();
    const manualEffBudgets = await page.locator('[data-testid="project-effective-budgets"]').innerText();
    const manualDirtyContentGen = await page.locator('select[aria-label="content_generation"]').inputValue();
    await page.locator('[data-testid="maintenance-preview-button"]').click();
    await page.locator('[data-testid="maintenance-preview-panel"]').waitFor({ timeout: 15000 });
    const reconciledPreviewJson = await page.locator('[data-testid="maintenance-preview-panel"] pre').innerText();
    await page.locator('[data-testid="maintenance-cancel-button"]').click();
    await page.waitForFunction(
      () => document.querySelector('[data-testid="maintenance-preview-panel"]') === null,
      null,
      { timeout: 15000 }
    );
    record(
      "maintenance.project-dirty-manual-reload-reconciles-budgets-and-previews-without-schedule-null",
      bgProjCommit2.commitStatus === 200 &&
        manualBudgetsChecked &&
        manualBudgetsDisabled &&
        manualEffBudgets.includes("동시 AI 작업 1") &&
        manualEffBudgets.includes("실행당 제공자 시도 12") &&
        manualEffBudgets.includes("최대 실행 시간 900초") &&
        manualDirtyContentGen === "draft" &&
        !reconciledPreviewJson.includes('"schedule": null') &&
        reconciledPreviewJson.includes('"content_generation": "draft"'),
      {
        bgProjCommit2,
        manualBudgetsChecked,
        manualBudgetsDisabled,
        manualEffBudgets,
        manualDirtyContentGen,
      }
    );

    // 4. Edit persisted project schedule override (calendar mode), depth override (deep_semantic), and budgets override and commit
    currentStage = "maintenance.project-override";
    await page.locator('[data-testid="schedule-mode-select"]').selectOption("calendar");
    await page.locator('[data-testid="schedule-cron"]').fill("0 4 * * *");
    await page.locator('[data-testid="schedule-timezone"]').fill("UTC");
    await page.locator('[data-testid="maintenance-depth-select"]').selectOption("deep_semantic");
    await page.locator('[data-testid="budget-max-concurrent-ai-jobs"]').fill("4");
    await page.locator('[data-testid="maintenance-preview-button"]').click();
    await page.locator('[data-testid="maintenance-preview-panel"]').waitFor({ timeout: 15000 });
    await page.locator('[data-testid="maintenance-confirm-checkbox"]').check();
    await page.locator('[data-testid="maintenance-commit-button"]').click();
    await page.waitForFunction(
      () => document.querySelector('[data-testid="maintenance-preview-panel"]') === null,
      null,
      { timeout: 15000 }
    );
    const overriddenEffText = await page.locator('[data-testid="project-effective-schedule"]').innerText();
    const persistedDepthCheckboxDisabled = await page.locator('[data-testid="project-depth-override-checkbox"]').isDisabled();
    const persistedBudgetsCheckboxDisabled = await page.locator('[data-testid="project-budgets-override-checkbox"]').isDisabled();
    const lockedDepthNote = await page.locator('[data-testid="project-depth-override-locked-note"]').innerText();
    const lockedBudgetsNote = await page.locator('[data-testid="project-budgets-override-locked-note"]').innerText();
    const persistedEffDepthText = await page.locator('[data-testid="project-effective-depth"]').innerText();
    const persistedEffBudgetsText = await page.locator('[data-testid="project-effective-budgets"]').innerText();
    record(
      "maintenance.project-override-committed-and-persisted-depth-budgets-locked",
      overriddenEffText.includes("프로젝트 개별 일정 적용") &&
        overriddenEffText.includes("calendar") &&
        overriddenEffText.includes("0 4 * * *") &&
        persistedDepthCheckboxDisabled &&
        persistedBudgetsCheckboxDisabled &&
        lockedDepthNote.includes("이미 저장된 프로젝트 점검 깊이 재정의는 현재 병합 계약상 삭제(상속 복귀)할 수 없으며") &&
        lockedBudgetsNote.includes("이미 저장된 프로젝트 작업 예산 재정의는 현재 병합 계약상 삭제(상속 복귀)할 수 없으며") &&
        persistedEffDepthText.includes("deep_semantic") &&
        persistedEffBudgetsText.includes("동시 AI 작업 1"),
      {
        overriddenEffText,
        persistedDepthCheckboxDisabled,
        persistedBudgetsCheckboxDisabled,
        persistedEffDepthText,
        persistedEffBudgetsText,
      }
    );

    // 4b. D2 (TE-D1-R1): Existing persisted overrides (schedule/depth/budgets loaded with *Edited=false)
    //     follow remote modification and remote schedule removal under content-only dirty input
    //     across passive refresh and manual Reload without re-sending stale values in preview
    currentStage = "maintenance.project-existing-override-remote-modified-and-removed";
    await page.locator('select[aria-label="content_generation"]').selectOption("propose");
    const bgExistingMod = await page.evaluate(async cfg => {
      const curRes = await fetch(cfg.base + "/api/v1/configuration", {
        headers: { Authorization: "Bearer " + cfg.token },
      });
      const cur = (await curRes.json()).data;
      const planKey = crypto.randomUUID();
      const planRes = await fetch(cfg.base + "/api/v1/configuration/plans", {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": planKey,
        },
        body: JSON.stringify({
          scope: { kind: "project", project_id: cfg.project },
          expected_config_revision: cur.config_revision,
          changes: {
            maintenance: {
              schedule: { mode: "calendar", cron: "45 6 * * *", timezone: "UTC" },
              depth: "change_focused",
              max_concurrent_ai_jobs: 1,
              max_provider_attempts_per_run: 8,
              max_run_seconds: 900,
            },
          },
        }),
      });
      const plan = (await planRes.json()).data;
      const commitRes = await fetch(cfg.base + `/api/v1/configuration/plans/${plan.plan_id}/commit`, {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": plan.plan_id,
        },
        body: JSON.stringify({
          expected_config_revision: plan.base_config_revision,
          confirmed: true,
        }),
      });
      const committed = (await commitRes.json()).data;
      return { commitStatus: commitRes.status, newRevision: committed.config_revision };
    }, c);
    await page.waitForFunction(
      expectedRev =>
        Number(document.querySelector('[data-testid="maintenance-config-revision"]')?.textContent) === expectedRev &&
        document.querySelector('[data-testid="project-effective-schedule"]')?.textContent?.includes("45 6 * * *"),
      bgExistingMod.newRevision,
      { timeout: 15000 }
    );
    const d2PassiveSched = await page.locator('[data-testid="project-effective-schedule"]').innerText();
    const d2PassiveDepth = await page.locator('[data-testid="project-effective-depth"]').innerText();
    const d2PassiveBudgets = await page.locator('[data-testid="project-effective-budgets"]').innerText();
    const d2PassiveContentGen = await page.locator('select[aria-label="content_generation"]').inputValue();
    record(
      "maintenance.project-dirty-passive-refresh-follows-remote-modification-of-existing-overrides",
      bgExistingMod.commitStatus === 200 &&
        d2PassiveSched.includes("45 6 * * *") &&
        d2PassiveDepth.includes("change_focused") &&
        d2PassiveBudgets.includes("실행당 제공자 시도 8") &&
        d2PassiveContentGen === "propose",
      { bgExistingMod, d2PassiveSched, d2PassiveDepth, d2PassiveBudgets, d2PassiveContentGen }
    );

    // Peer removes the project's persisted schedule override (schedule: null) and updates depth to deep_semantic
    // while local draft still has only content_generation="propose" dirty; manual Reload adopts inheritance
    const bgExistingRemove = await page.evaluate(async cfg => {
      const curRes = await fetch(cfg.base + "/api/v1/configuration", {
        headers: { Authorization: "Bearer " + cfg.token },
      });
      const cur = (await curRes.json()).data;
      const planKey = crypto.randomUUID();
      const planRes = await fetch(cfg.base + "/api/v1/configuration/plans", {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": planKey,
        },
        body: JSON.stringify({
          scope: { kind: "project", project_id: cfg.project },
          expected_config_revision: cur.config_revision,
          changes: {
            maintenance: {
              schedule: null,
              depth: "deep_semantic",
            },
          },
        }),
      });
      const plan = (await planRes.json()).data;
      const commitRes = await fetch(cfg.base + `/api/v1/configuration/plans/${plan.plan_id}/commit`, {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": plan.plan_id,
        },
        body: JSON.stringify({
          expected_config_revision: plan.base_config_revision,
          confirmed: true,
        }),
      });
      const committed = (await commitRes.json()).data;
      return { commitStatus: commitRes.status, newRevision: committed.config_revision };
    }, c);
    await page.locator('[data-testid="maintenance-reload-button"]').click();
    await page.waitForFunction(
      expectedRev =>
        Number(document.querySelector('[data-testid="maintenance-config-revision"]')?.textContent) === expectedRev &&
        document.querySelector('[data-testid="project-effective-schedule"]')?.textContent?.includes("서재 기본 일정 상속"),
      bgExistingRemove.newRevision,
      { timeout: 15000 }
    );
    const d2ManualSchedChecked = await page.locator('[data-testid="project-schedule-override-checkbox"]').isChecked();
    const d2ManualEffSched = await page.locator('[data-testid="project-effective-schedule"]').innerText();
    const d2ManualEffDepth = await page.locator('[data-testid="project-effective-depth"]').innerText();
    const d2ManualContentGen = await page.locator('select[aria-label="content_generation"]').inputValue();
    await page.locator('[data-testid="maintenance-preview-button"]').click();
    await page.locator('[data-testid="maintenance-preview-panel"]').waitFor({ timeout: 15000 });
    const d2PreviewObj = JSON.parse(await page.locator('[data-testid="maintenance-preview-panel"] pre').innerText());
    const d2PreviewMaint = d2PreviewObj.normalized_changes?.projects?.[c.project]?.maintenance || {};
    await page.locator('[data-testid="maintenance-cancel-button"]').click();
    await page.waitForFunction(
      () => document.querySelector('[data-testid="maintenance-preview-panel"]') === null,
      null,
      { timeout: 15000 }
    );
    record(
      "maintenance.project-dirty-manual-reload-follows-remote-schedule-removal-and-avoids-stale-preview",
      bgExistingRemove.commitStatus === 200 &&
        !d2ManualSchedChecked &&
        d2ManualEffSched.includes("서재 기본 일정 상속") &&
        d2ManualEffSched.includes("interval") &&
        d2ManualEffDepth.includes("deep_semantic") &&
        d2ManualContentGen === "propose" &&
        !("schedule" in d2PreviewMaint) &&
        d2PreviewMaint.depth === "deep_semantic" &&
        d2PreviewMaint.max_provider_attempts_per_run === 8 &&
        d2PreviewMaint.content_generation === "propose",
      {
        bgExistingRemove,
        d2ManualSchedChecked,
        d2ManualEffSched,
        d2ManualEffDepth,
        d2ManualContentGen,
        d2PreviewMaint,
      }
    );

    // Re-establish a persisted project schedule override for Stage 4c (D3) and Stage 5
    await page.locator('[data-testid="project-schedule-override-checkbox"]').check();
    await page.locator('[data-testid="schedule-mode-select"]').selectOption("calendar");
    await page.locator('[data-testid="schedule-cron"]').fill("0 4 * * *");
    await page.locator('[data-testid="schedule-timezone"]').fill("UTC");
    await page.locator('[data-testid="maintenance-preview-button"]').click();
    await page.locator('[data-testid="maintenance-preview-panel"]').waitFor({ timeout: 15000 });
    await page.locator('[data-testid="maintenance-confirm-checkbox"]').check();
    await page.locator('[data-testid="maintenance-commit-button"]').click();
    await page.waitForFunction(
      () => document.querySelector('[data-testid="maintenance-preview-panel"]') === null,
      null,
      { timeout: 15000 }
    );

    // 4c. D3 (TE-D2-R1): Project uncertain preview -> SPA remount -> recover() (original op, one POST) ->
    //     peer removes schedule & changes depth -> stale commit 409 -> manual Reload -> preview payload not stale
    currentStage = "maintenance.project-uncertain-preview-recover-stale-409";
    await page.locator('select[aria-label="content_generation"]').selectOption("draft");
    let projPlanPostCount = 0;
    let projCapturedOpId = null;
    let projFirstOpPoll = true;
    const projOpPolls = [];
    const projUncertainPlanHandler = async route => {
      if (route.request().method() === "POST" && projPlanPostCount === 0) {
        projPlanPostCount++;
        projCapturedOpId = route.request().headers()["idempotency-key"] || null;
        await route.fetch();
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: "{",
        });
        return;
      }
      if (route.request().method() === "POST") {
        projPlanPostCount++;
      }
      await route.continue();
    };
    const projUncertainOpHandler = async route => {
      const url = route.request().url();
      const opId = url.split("/api/v1/operations/")[1]?.split(/[?#]/)[0] || "";
      projOpPolls.push(opId);
      if (projFirstOpPoll && opId === projCapturedOpId) {
        projFirstOpPoll = false;
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            data: {
              operation_id: opId,
              state: "uncertain_network_drop",
            },
          }),
        });
        return;
      }
      await route.continue();
    };
    await page.route("**/api/v1/configuration/plans", projUncertainPlanHandler);
    await page.route("**/api/v1/operations/*", projUncertainOpHandler);
    let recoveredProjPlanId = null;
    try {
      await page.locator('[data-testid="maintenance-preview-button"]').click();
      await page.locator('[data-testid="maintenance-pending-panel"]').waitFor({ timeout: 15000 });

      // SPA remount: navigate to /settings/ai, back to /settings/maintenance, and select project scope
      await page.locator('a[href="/settings/ai"]').click();
      await page.waitForFunction(() => location.pathname === "/settings/ai", null, { timeout: 15000 });
      await page.locator('a[href="/settings/maintenance"]').click();
      await page.waitForFunction(
        () =>
          location.pathname === "/settings/maintenance" &&
          document.querySelector('[data-testid="maintenance-scope-selector"]') !== null,
        null,
        { timeout: 15000 }
      );
      await page.locator('[data-testid="maintenance-scope-selector"]').selectOption(c.project);
      await page.waitForFunction(
        expectedProject =>
          new URL(location.href).searchParams.get("project") === expectedProject &&
          document.querySelector('[data-testid="maintenance-pending-panel"]') !== null,
        c.project,
        { timeout: 15000 }
      );

      // Recover preview plan via original operation receipt without repeating POST
      await page.locator('[data-testid="maintenance-recover-button"]').click();
      await page.locator('[data-testid="maintenance-preview-panel"]').waitFor({ timeout: 15000 });
      const recoveredProjPlanObj = JSON.parse(
        await page.locator('[data-testid="maintenance-preview-panel"] pre').innerText()
      );
      recoveredProjPlanId = recoveredProjPlanObj.plan_id;
    } finally {
      await page.unroute("**/api/v1/configuration/plans", projUncertainPlanHandler);
      await page.unroute("**/api/v1/operations/*", projUncertainOpHandler);
    }

    // Peer removes project schedule override (schedule: null) and modifies depth to change_focused
    await page.locator('[data-testid="maintenance-confirm-checkbox"]').check();
    const bgD3PeerChange = await page.evaluate(async cfg => {
      const curRes = await fetch(cfg.base + "/api/v1/configuration", {
        headers: { Authorization: "Bearer " + cfg.token },
      });
      const cur = (await curRes.json()).data;
      const planKey = crypto.randomUUID();
      const planRes = await fetch(cfg.base + "/api/v1/configuration/plans", {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": planKey,
        },
        body: JSON.stringify({
          scope: { kind: "project", project_id: cfg.project },
          expected_config_revision: cur.config_revision,
          changes: {
            maintenance: {
              schedule: null,
              depth: "change_focused",
            },
          },
        }),
      });
      const plan = (await planRes.json()).data;
      const commitRes = await fetch(cfg.base + `/api/v1/configuration/plans/${plan.plan_id}/commit`, {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": plan.plan_id,
        },
        body: JSON.stringify({
          expected_config_revision: plan.base_config_revision,
          confirmed: true,
        }),
      });
      const committed = (await commitRes.json()).data;
      return { commitStatus: commitRes.status, newRevision: committed.config_revision };
    }, c);

    expectedNegative = {
      stage: "maintenance.project-uncertain-preview-recover-stale-409",
      method: "POST",
      path: `/api/v1/configuration/plans/${recoveredProjPlanId}/commit`,
      status: 409,
    };
    try {
      await page.locator('[data-testid="maintenance-commit-button"]').click();
      await page.locator('[data-testid="maintenance-issue"]').waitFor({ timeout: 10000 });
    } finally {
      expectedNegative = null;
    }
    const d3PreviewCountAfter409 = await page.locator('[data-testid="maintenance-preview-panel"]').count();
    await page.locator('[data-testid="maintenance-reload-button"]').click();
    await page.waitForFunction(
      expectedRev =>
        Number(document.querySelector('[data-testid="maintenance-config-revision"]')?.textContent) === expectedRev &&
        document.querySelector('[data-testid="project-effective-schedule"]')?.textContent?.includes("서재 기본 일정 상속"),
      bgD3PeerChange.newRevision,
      { timeout: 15000 }
    );
    const d3ReloadSchedChecked = await page.locator('[data-testid="project-schedule-override-checkbox"]').isChecked();
    const d3ReloadEffSched = await page.locator('[data-testid="project-effective-schedule"]').innerText();
    const d3ReloadEffDepth = await page.locator('[data-testid="project-effective-depth"]').innerText();
    const d3ReloadContentGen = await page.locator('select[aria-label="content_generation"]').inputValue();
    await page.locator('[data-testid="maintenance-preview-button"]').click();
    await page.locator('[data-testid="maintenance-preview-panel"]').waitFor({ timeout: 15000 });
    const d3PreviewObj = JSON.parse(await page.locator('[data-testid="maintenance-preview-panel"] pre').innerText());
    const d3PreviewMaint = d3PreviewObj.normalized_changes?.projects?.[c.project]?.maintenance || {};
    await page.locator('[data-testid="maintenance-cancel-button"]').click();
    await page.waitForFunction(
      () => document.querySelector('[data-testid="maintenance-preview-panel"]') === null,
      null,
      { timeout: 15000 }
    );
    record(
      "maintenance.project-uncertain-preview-recover-preserves-untouched-flags-after-409-and-reload",
      projPlanPostCount === 1 &&
        Boolean(projCapturedOpId) &&
        projOpPolls.filter(id => id === projCapturedOpId).length >= 2 &&
        bgD3PeerChange.commitStatus === 200 &&
        d3PreviewCountAfter409 === 0 &&
        expectedNegatives.some(
          e =>
            e.stage === "maintenance.project-uncertain-preview-recover-stale-409" &&
            e.method === "POST" &&
            e.path === `/api/v1/configuration/plans/${recoveredProjPlanId}/commit` &&
            e.status === 409
        ) &&
        !d3ReloadSchedChecked &&
        d3ReloadEffSched.includes("서재 기본 일정 상속") &&
        d3ReloadEffDepth.includes("change_focused") &&
        d3ReloadContentGen === "draft" &&
        !("schedule" in d3PreviewMaint) &&
        d3PreviewMaint.depth === "change_focused" &&
        d3PreviewMaint.content_generation === "draft",
      {
        projPlanPostCount,
        projCapturedOpId,
        projOpPolls,
        bgD3PeerChange,
        d3PreviewCountAfter409,
        d3ReloadSchedChecked,
        d3ReloadEffSched,
        d3ReloadEffDepth,
        d3ReloadContentGen,
        d3PreviewMaint,
      }
    );

    // Re-establish a persisted project schedule override so Stage 5 tests explicit owner schedule reset
    await page.locator('[data-testid="project-schedule-override-checkbox"]').check();
    await page.locator('[data-testid="schedule-mode-select"]').selectOption("calendar");
    await page.locator('[data-testid="schedule-cron"]').fill("0 4 * * *");
    await page.locator('[data-testid="schedule-timezone"]').fill("UTC");
    await page.locator('[data-testid="maintenance-preview-button"]').click();
    await page.locator('[data-testid="maintenance-preview-panel"]').waitFor({ timeout: 15000 });
    await page.locator('[data-testid="maintenance-confirm-checkbox"]').check();
    await page.locator('[data-testid="maintenance-commit-button"]').click();
    await page.waitForFunction(
      () => document.querySelector('[data-testid="maintenance-preview-panel"]') === null,
      null,
      { timeout: 15000 }
    );

    // 5. Return project schedule override to library inheritance via reset button (EEP-T01-01),
    // including preserving explicit owner reset intent across a competing commit + dirty reload (D1)
    currentStage = "maintenance.project-reset";
    await page.locator('[data-testid="project-schedule-reset-inherit"]').click();
    const bgProjCommitReset = await page.evaluate(async cfg => {
      const curRes = await fetch(cfg.base + "/api/v1/configuration", {
        headers: { Authorization: "Bearer " + cfg.token },
      });
      const cur = (await curRes.json()).data;
      const planKey = crypto.randomUUID();
      const planRes = await fetch(cfg.base + "/api/v1/configuration/plans", {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": planKey,
        },
        body: JSON.stringify({
          scope: { kind: "project", project_id: cfg.project },
          expected_config_revision: cur.config_revision,
          changes: {
            maintenance: {
              auto_apply: { related_explanation: "propose" },
            },
          },
        }),
      });
      const plan = (await planRes.json()).data;
      const commitRes = await fetch(cfg.base + `/api/v1/configuration/plans/${plan.plan_id}/commit`, {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": plan.plan_id,
        },
        body: JSON.stringify({
          expected_config_revision: plan.base_config_revision,
          confirmed: true,
        }),
      });
      const committed = (await commitRes.json()).data;
      return { commitStatus: commitRes.status, newRevision: committed.config_revision };
    }, c);
    await page.locator('[data-testid="maintenance-reload-button"]').click();
    await page.waitForFunction(
      expectedRev =>
        Number(document.querySelector('[data-testid="maintenance-config-revision"]')?.textContent) === expectedRev,
      bgProjCommitReset.newRevision,
      { timeout: 15000 }
    );
    await page.locator('[data-testid="maintenance-preview-button"]').click();
    await page.locator('[data-testid="maintenance-preview-panel"]').waitFor({ timeout: 15000 });
    const resetPlanText = await page.locator('[data-testid="maintenance-preview-panel"] pre').innerText();
    record(
      "maintenance.project-reset-plan-emits-null",
      bgProjCommitReset.commitStatus === 200 && resetPlanText.includes('"schedule": null'),
      { bgProjCommitReset }
    );
    await page.locator('[data-testid="maintenance-confirm-checkbox"]').check();
    await page.locator('[data-testid="maintenance-commit-button"]').click();
    await page.waitForFunction(
      () => document.querySelector('[data-testid="maintenance-preview-panel"]') === null,
      null,
      { timeout: 15000 }
    );
    const resetEffText = await page.locator('[data-testid="project-effective-schedule"]').innerText();
    const resetDisableState = await page.locator('[data-testid="project-schedule-reset-inherit"]').isDisabled();
    record(
      "maintenance.project-reset-returned-to-inheritance",
      resetEffText.includes("서재 기본 일정 상속") &&
        resetEffText.includes("interval") &&
        resetDisableState,
      { resetEffText, resetDisableState }
    );

    // 6. Navigate to /settings/retention via cross-settings link with S07 initial load failure + Retry
    currentStage = "retention.s07-load-failure";
    configFaultTargetPath = "/settings/retention";
    failNextConfigGet = true;
    expectedNegative = {
      stage: "retention.s07-load-failure",
      method: "GET",
      path: "/api/v1/configuration",
      status: 503,
    };
    try {
      await page.locator('a[href="/settings/retention"]').click();
      await page.waitForFunction(
        () =>
          location.pathname === "/settings/retention" &&
          document.querySelector('[data-testid="retention-unloaded-notice"]') !== null &&
          document.querySelector('[data-testid="retention-issue"]') !== null,
        null,
        { timeout: 15000 }
      );
    } finally {
      expectedNegative = null;
    }
    const retFieldsetOnFail = await page.locator('[data-testid="retention-editor-fieldset"]').count();
    const retActive503 = expectedNegatives.some(
      e =>
        e.stage === "retention.s07-load-failure" &&
        e.method === "GET" &&
        e.path === "/api/v1/configuration" &&
        e.status === 503 &&
        e.read_class === "active" &&
        e.frame_pathname === "/settings/retention"
    );
    record("retention.s07-initial-read-failure-hides-controls", retFieldsetOnFail === 0 && retActive503, {
      retFieldsetOnFail,
      retActive503,
      retentionConfigGets: configGetLog.filter(e => e.stage === "retention.s07-load-failure"),
    });

    currentStage = "retention.s07-retry";
    await page.locator('[data-testid="retention-reload-button"]').click();
    await page.waitForFunction(
      () => document.querySelector('[data-testid="retention-input-backups"]') !== null,
      null,
      { timeout: 15000 }
    );
    await page.unroute("**/api/v1/configuration", configFaultHandler);
    record("retention.s07-retry-recovers-form", true);

    // 7. Invalid zero duration rejected client-side without losing draft or mutating revision
    currentStage = "retention.zero-validation";
    const revBeforeRet = Number(await page.locator('[data-testid="retention-config-revision"]').innerText());
    await page.locator('[data-testid="retention-input-backups"]').fill("0d");
    await page.locator('[data-testid="retention-preview-button"]').click();
    await page.locator('[data-testid="retention-issue"]').waitFor({ timeout: 10000 });
    const zeroIssue = await page.locator('[data-testid="retention-issue"]').innerText();
    record(
      "retention.zero-duration-rejected",
      zeroIssue.includes("유효하지 않은 보관 기간") && zeroIssue.includes("0"),
      { zeroIssue }
    );

    // 8. Valid retention duration reduction with auto_purge_enabled=false & keyboard confirmation
    currentStage = "retention.commit";
    await page.locator('[data-testid="retention-input-backups"]').fill("14d");
    await page.locator('[data-testid="retention-preview-button"]').focus();
    await page.keyboard.press("Enter");
    await page.locator('[data-testid="retention-preview-panel"]').waitFor({ timeout: 15000 });
    const timingText = await page.locator('[data-testid="retention-effective-timing"]').innerText();
    const autoPurgeText = await page.locator('[data-testid="retention-preview-auto-purge"]').innerText();
    const reducedText = await page.locator('[data-testid="retention-duration-reduced"]').innerText();
    const lastBackupText = await page.locator('[data-testid="retention-last-verified-backup"]').innerText();
    record(
      "retention.preview-impact-summary",
      timingText === "next_eligible_lifecycle_check" &&
        autoPurgeText.includes("비활성화됨") &&
        reducedText.includes("예") &&
        lastBackupText === "아직 생성되지 않음",
      { timingText, autoPurgeText, reducedText, lastBackupText }
    );
    await page.locator('[data-testid="retention-confirm-checkbox"]').focus();
    await page.keyboard.press("Space");
    await page.locator('[data-testid="retention-commit-button"]').focus();
    await page.keyboard.press("Enter");
    await page.waitForFunction(
      () => document.querySelector('[data-testid="retention-preview-panel"]') === null,
      null,
      { timeout: 15000 }
    );
    const revAfterRet = Number(await page.locator('[data-testid="retention-config-revision"]').innerText());
    record("retention.committed-revision-incremented", revAfterRet === revBeforeRet + 1, {
      revBeforeRet,
      revAfterRet,
    });

    // 8b. T00905: Verify live retention execution panel, 4-category eligibility table, 4 protected tree classes, and audit panel
    currentStage = "retention.t00905-execution-and-protected-trees";
    await page.locator('[data-testid="retention-execution-panel"]').waitFor({ timeout: 15000 });
    const execModeText = await page.locator('[data-testid="retention-execution-mode"]').innerText();
    const eligPanelText = await page.locator('[data-testid="retention-eligibility-panel"]').innerText();
    const treesPanelText = await page.locator('[data-testid="retention-protected-trees"]').innerText();
    const auditPanelVisible = (await page.locator('[data-testid="retention-audit-panel"]').count()) === 1;
    record(
      "retention.t00905-execution-eligibility-and-protected-trees",
      execModeText.includes("자동 영구 삭제 비활성화됨") &&
        eligPanelText.includes("trash") &&
        eligPanelText.includes("backups") &&
        eligPanelText.includes("completed_job_detail") &&
        eligPanelText.includes("diagnostic_data") &&
        treesPanelText.includes("open_or_conflicted_authoring_roots") &&
        treesPanelText.includes("unresolved_install_journals") &&
        treesPanelText.includes("retained_displaced_trees") &&
        treesPanelText.includes("restore_prior_trees") &&
        treesPanelText.includes("indefinite_protected") &&
        auditPanelVisible,
      { execModeText, eligPanelText, treesPanelText, auditPanelVisible }
    );

    // 9. 412 stale revision preserves local draft input
    currentStage = "retention.stale";
    await page.locator('[data-testid="retention-input-trash"]').fill("7d");
    // Advance config revision behind the scenes via authenticated fetch and verify all background steps succeed
    const bgResult = await page.evaluate(async cfg => {
      const curRes = await fetch(cfg.base + "/api/v1/configuration", {
        headers: { Authorization: "Bearer " + cfg.token },
      });
      if (!curRes.ok) throw new Error("bg GET configuration failed: " + curRes.status);
      const cur = (await curRes.json()).data;
      const planKey = crypto.randomUUID();
      const planRes = await fetch(cfg.base + "/api/v1/configuration/plans", {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": planKey,
        },
        body: JSON.stringify({
          scope: { kind: "library" },
          expected_config_revision: cur.config_revision,
          changes: { retention: { diagnostic_data: "14d" } },
        }),
      });
      if (!planRes.ok) throw new Error("bg POST configuration/plans failed: " + planRes.status);
      const plan = (await planRes.json()).data;
      const commitRes = await fetch(cfg.base + `/api/v1/configuration/plans/${plan.plan_id}/commit`, {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": plan.plan_id,
        },
        body: JSON.stringify({
          expected_config_revision: plan.base_config_revision,
          confirmed: true,
        }),
      });
      if (!commitRes.ok) throw new Error("bg POST configuration/plans/commit failed: " + commitRes.status);
      const committed = (await commitRes.json()).data;
      return {
        getStatus: curRes.status,
        planStatus: planRes.status,
        commitStatus: commitRes.status,
        newRevision: committed.config_revision,
      };
    }, c);
    record(
      "retention.background-competing-commit-succeeded",
      bgResult.getStatus === 200 &&
        bgResult.planStatus === 200 &&
        bgResult.commitStatus === 200 &&
        bgResult.newRevision === revAfterRet + 1,
      bgResult
    );

    expectedNegative = {
      stage: "retention.stale",
      method: "POST",
      path: "/api/v1/configuration/plans",
      status: 412,
    };
    try {
      await page.locator('[data-testid="retention-preview-button"]').click();
      await page.locator('[data-testid="retention-issue"]').waitFor({ timeout: 10000 });
    } finally {
      expectedNegative = null;
    }
    const staleIssue = await page.locator('[data-testid="retention-issue"]').innerText();
    const preservedTrash = await page.locator('[data-testid="retention-input-trash"]').inputValue();
    record(
      "retention.stale-revision-preserves-draft",
      staleIssue.includes("구성이 변경되었습니다. 로컬 입력은 유지됩니다.") && preservedTrash === "7d",
      { staleIssue, preservedTrash }
    );
    record(
      "retention.expected-412-and-zero-unexpected-http",
      expectedNegatives.some(
        e =>
          e.stage === "retention.stale" &&
          e.method === "POST" &&
          e.path === "/api/v1/configuration/plans" &&
          e.status === 412
      ) && unexpectedHttp.length === 0,
      { expectedNegatives, unexpectedHttp }
    );

    // 10. Reload preserves dirty draft, stale 409 on commit invalidates plan/confirmed, and uncertain commit recovers via receipt
    currentStage = "retention.reload-dirty";
    await page.locator('[data-testid="retention-reload-button"]').click();
    await page.waitForFunction(
      expected => Number(document.querySelector('[data-testid="retention-config-revision"]')?.textContent) > expected,
      revAfterRet,
      { timeout: 15000 }
    );
    const preservedAfterReload = await page.locator('[data-testid="retention-input-trash"]').inputValue();
    record("retention.reload-preserves-dirty-draft", preservedAfterReload === "7d", { preservedAfterReload });

    // 10b. TE-R2 / C3: Stale 409 on commit invalidates stale plan and confirmation while preserving local draft
    currentStage = "retention.stale-commit-409";
    await page.locator('[data-testid="retention-preview-button"]').click();
    await page.locator('[data-testid="retention-preview-panel"]').waitFor({ timeout: 15000 });
    const stalePlanJson = JSON.parse(await page.locator('[data-testid="retention-preview-panel"] pre').innerText());
    const stalePlanId = stalePlanJson.plan_id;
    await page.locator('[data-testid="retention-confirm-checkbox"]').check();
    const bgResult2 = await page.evaluate(async cfg => {
      const curRes = await fetch(cfg.base + "/api/v1/configuration", {
        headers: { Authorization: "Bearer " + cfg.token },
      });
      const cur = (await curRes.json()).data;
      const planKey = crypto.randomUUID();
      const planRes = await fetch(cfg.base + "/api/v1/configuration/plans", {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": planKey,
        },
        body: JSON.stringify({
          scope: { kind: "library" },
          expected_config_revision: cur.config_revision,
          changes: { retention: { diagnostic_data: "21d" } },
        }),
      });
      const plan = (await planRes.json()).data;
      const commitRes = await fetch(cfg.base + `/api/v1/configuration/plans/${plan.plan_id}/commit`, {
        method: "POST",
        headers: {
          Authorization: "Bearer " + cfg.token,
          "Content-Type": "application/json",
          "Idempotency-Key": plan.plan_id,
        },
        body: JSON.stringify({
          expected_config_revision: plan.base_config_revision,
          confirmed: true,
        }),
      });
      const committed = (await commitRes.json()).data;
      return { commitStatus: commitRes.status, newRevision: committed.config_revision };
    }, c);
    expectedNegative = {
      stage: "retention.stale-commit-409",
      method: "POST",
      path: `/api/v1/configuration/plans/${stalePlanId}/commit`,
      status: 409,
    };
    try {
      await page.locator('[data-testid="retention-commit-button"]').click();
      await page.locator('[data-testid="retention-issue"]').waitFor({ timeout: 10000 });
    } finally {
      expectedNegative = null;
    }
    const previewCountAfterStaleCommit = await page.locator('[data-testid="retention-preview-panel"]').count();
    const preservedTrashAfterStaleCommit = await page.locator('[data-testid="retention-input-trash"]').inputValue();
    record(
      "retention.stale-commit-409-invalidates-plan-and-preserves-draft",
      bgResult2.commitStatus === 200 &&
        previewCountAfterStaleCommit === 0 &&
        preservedTrashAfterStaleCommit === "7d" &&
        expectedNegatives.some(
          e =>
            e.stage === "retention.stale-commit-409" &&
            e.method === "POST" &&
            e.path === `/api/v1/configuration/plans/${stalePlanId}/commit` &&
            e.status === 409
        ),
      { bgResult2, previewCountAfterStaleCommit, preservedTrashAfterStaleCommit }
    );

    // 10c. C3: Uncertain write on /settings/retention commit + route remount + receipt recovery (one durable effect, zero repeat POST)
    currentStage = "retention.uncertain-commit-recover";
    await page.locator('[data-testid="retention-reload-button"]').click();
    await page.waitForFunction(
      expected => Number(document.querySelector('[data-testid="retention-config-revision"]')?.textContent) >= expected,
      bgResult2.newRevision,
      { timeout: 15000 }
    );
    await page.locator('[data-testid="retention-input-trash"]').fill("21d");
    await page.locator('[data-testid="retention-preview-button"]').click();
    await page.locator('[data-testid="retention-preview-panel"]').waitFor({ timeout: 15000 });
    const commitPlanJson = JSON.parse(await page.locator('[data-testid="retention-preview-panel"] pre').innerText());
    const commitPlanId = commitPlanJson.plan_id;
    await page.locator('[data-testid="retention-confirm-checkbox"]').check();

    let retCommitPostCount = 0;
    let retFirstOpPoll = true;
    const retCommitOpPolls = [];
    const retUncertainCommitHandler = async route => {
      if (route.request().method() === "POST" && retCommitPostCount === 0) {
        retCommitPostCount++;
        await route.fetch();
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: "{",
        });
        return;
      }
      if (route.request().method() === "POST") {
        retCommitPostCount++;
      }
      await route.continue();
    };
    const retUncertainOpHandler = async route => {
      const url = route.request().url();
      const opId = url.split("/api/v1/operations/")[1]?.split(/[?#]/)[0] || "";
      retCommitOpPolls.push(opId);
      if (retFirstOpPoll && opId === commitPlanId) {
        retFirstOpPoll = false;
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            data: {
              operation_id: opId,
              state: "uncertain_network_drop",
            },
          }),
        });
        return;
      }
      await route.continue();
    };
    await page.route(`**/api/v1/configuration/plans/${commitPlanId}/commit`, retUncertainCommitHandler);
    await page.route("**/api/v1/operations/*", retUncertainOpHandler);
    try {
      await page.locator('[data-testid="retention-commit-button"]').click();
      await page.locator('[data-testid="retention-pending-panel"]').waitFor({ timeout: 15000 });
      const retReloadDisabled = await page.locator('[data-testid="retention-reload-button"]').isDisabled();
      record("retention.pending-disables-reload-button", retReloadDisabled);

      // Remount via SPA navigation to /settings/ai and back to /settings/retention
      await page.locator('a[href="/settings/ai"]').click();
      await page.waitForFunction(() => location.pathname === "/settings/ai", null, { timeout: 15000 });
      await page.locator('a[href="/settings/retention"]').click();
      await page.waitForFunction(
        () =>
          location.pathname === "/settings/retention" &&
          document.querySelector('[data-testid="retention-pending-panel"]') !== null &&
          document.querySelector('[data-testid="retention-input-trash"]') !== null,
        null,
        { timeout: 15000 }
      );
      const retTrashAfterRemount = await page.locator('[data-testid="retention-input-trash"]').inputValue();
      const retReloadStillDisabled = await page.locator('[data-testid="retention-reload-button"]').isDisabled();
      record(
        "retention.remount-preserves-pending-and-draft",
        retTrashAfterRemount === "21d" && retReloadStillDisabled,
        { retTrashAfterRemount, retReloadStillDisabled }
      );

      await page.locator('[data-testid="retention-recover-button"]').click();
      await page.waitForFunction(
        expected =>
          document.querySelector('[data-testid="retention-pending-panel"]') === null &&
          Number(document.querySelector('[data-testid="retention-config-revision"]')?.textContent) === expected,
        bgResult2.newRevision + 1,
        { timeout: 15000 }
      );
      const revAfterRecover = Number(await page.locator('[data-testid="retention-config-revision"]').innerText());
      const trashAfterRecover = await page.locator('[data-testid="retention-input-trash"]').inputValue();
      record(
        "retention.recover-reconciles-original-receipt-with-one-durable-effect",
        retCommitPostCount === 1 &&
          retCommitOpPolls.filter(id => id === commitPlanId).length >= 2 &&
          revAfterRecover === bgResult2.newRevision + 1 &&
          trashAfterRecover === "21d",
        { retCommitPostCount, commitPlanId, retCommitOpPolls, revAfterRecover, trashAfterRecover }
      );
    } finally {
      await page.unroute(`**/api/v1/configuration/plans/${commitPlanId}/commit`, retUncertainCommitHandler);
      await page.unroute("**/api/v1/operations/*", retUncertainOpHandler);
    }

    // 10d. TASK-009-05 C2 (R4/R5): Fault-injected eligibility/audit read error surfacing (no silent swallow,
    //      verified config editor stays usable), plus controlled clock-anomaly pause, unavailable retirement,
    //      real non-zero protected trees, audit items, and uncertain reconcile-clock receipt recovery with real disposed_runs.
    currentStage = "retention.t00905-read-errors";
    let failEligOnce = true;
    let failAuditOnce = true;
    const retReadErrHandler = async route => {
      const reqPath = pathFromUrl(route.request().url());
      if (route.request().method() === "GET" && reqPath === "/api/v1/retention/eligibility" && failEligOnce) {
        failEligOnce = false;
        await route.fulfill({
          status: 503,
          contentType: "application/json",
          body: JSON.stringify({
            error: { code: "SERVICE_UNAVAILABLE", message: "simulated eligibility read failure", retryable: true, details: {} },
          }),
        });
        return;
      }
      if (route.request().method() === "GET" && reqPath === "/api/v1/retention/audit" && failAuditOnce) {
        failAuditOnce = false;
        await route.fulfill({
          status: 503,
          contentType: "application/json",
          body: JSON.stringify({
            error: { code: "SERVICE_UNAVAILABLE", message: "simulated audit read failure", retryable: true, details: {} },
          }),
        });
        return;
      }
      await route.continue();
    };
    await page.route("**/api/v1/retention/**", retReadErrHandler);
    expectedNegative = {
      stage: "retention.t00905-read-errors",
      method: "GET",
      paths: ["/api/v1/retention/eligibility", "/api/v1/retention/audit"],
      status: 503,
    };
    try {
      await page.locator('[data-testid="retention-reload-button"]').click();
      await page.waitForFunction(
        () =>
          document.querySelector('[data-testid="retention-eligibility-error"]') !== null &&
          document.querySelector('[data-testid="retention-audit-error"]') !== null,
        null,
        { timeout: 15000 }
      );
      const eligErrText = await page.locator('[data-testid="retention-eligibility-error"]').innerText();
      const auditErrText = await page.locator('[data-testid="retention-audit-error"]').innerText();
      const editorUsableOnReadErr = await page.locator('[data-testid="retention-input-trash"]').isEnabled();
      record(
        "retention.t00905-eligibility-and-audit-errors-surfaced-without-blocking-editor",
        eligErrText.includes("불러오지 못했습니다") &&
          auditErrText.includes("불러오지 못했습니다") &&
          editorUsableOnReadErr,
        { eligErrText, auditErrText, editorUsableOnReadErr }
      );
    } finally {
      expectedNegative = null;
      await page.unroute("**/api/v1/retention/**", retReadErrHandler);
    }

    currentStage = "retention.t00905-clock-reconcile-and-recovery";
    // Zero HTTP GET mocking: reload from the real daemon and verify real backend-held clock anomaly,
    // real paused retention run, real retirement_unavailable copy_set, real protected tree, and real audit row.
    // Inject ONLY transport failure on the first POST /api/v1/retention/reconcile-clock response and first op poll.
    let clockPostCount = 0;
    let clockCapturedOpId = null;
    let clockFirstOpPoll = true;
    const clockOpPolls = [];
    const clockTransportFaultHandler = async route => {
      const req = route.request();
      const reqPath = pathFromUrl(req.url());
      if (req.method() === "POST" && reqPath === "/api/v1/retention/reconcile-clock") {
        clockPostCount++;
        if (clockPostCount === 1) {
          clockCapturedOpId = req.headers()["idempotency-key"] || null;
          await route.fetch();
          await route.fulfill({ status: 200, contentType: "application/json", body: "{" });
          return;
        }
      }
      await route.continue();
    };
    const clockOpHandler = async route => {
      const url = route.request().url();
      const opId = url.split("/api/v1/operations/")[1]?.split(/[?#]/)[0] || "";
      clockOpPolls.push(opId);
      if (clockFirstOpPoll && opId === clockCapturedOpId) {
        clockFirstOpPoll = false;
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ data: { operation_id: opId, state: "uncertain_network_drop" } }),
        });
        return;
      }
      await route.continue();
    };
    await page.route("**/api/v1/retention/reconcile-clock", clockTransportFaultHandler);
    await page.route("**/api/v1/operations/*", clockOpHandler);
    try {
      await page.locator('[data-testid="retention-reload-button"]').click();
      await page.locator('[data-testid="retention-clock-anomaly-panel"]').waitFor({ timeout: 15000 });
      await page.waitForFunction(
        () =>
          document.querySelector('[data-testid="retention-eligibility-error"]') === null &&
          document.querySelector('[data-testid="retention-audit-error"]') === null,
        null,
        { timeout: 15000 }
      );
      const clockReasonText = await page.locator('[data-testid="retention-clock-anomaly-reason"]').innerText();
      const unavailText = await page.locator('[data-testid="retention-unavailable-retirements"]').innerText();
      const restorePriorTreeText = await page.locator('[data-testid="retention-protected-class-restore_prior_trees"]').innerText();
      const auditItemCount = await page.locator('[data-testid="retention-audit-item"]').count();
      const confirmUnchecked = !(await page.locator('[data-testid="retention-clock-reconcile-confirm"]').isChecked());
      const reconcileDisabledInitially = await page.locator('[data-testid="retention-clock-reconcile-button"]').isDisabled();
      record(
        "retention.t00905-real-backend-clock-pause-unavailable-protected-trees-and-audit",
        clockReasonText.includes("suspected_forward_clock_jump") &&
          unavailText.includes("target_identity_mismatch") &&
          unavailText.includes("reconciliation_required") &&
          restorePriorTreeText.includes("1개") &&
          auditItemCount >= 1 &&
          confirmUnchecked &&
          reconcileDisabledInitially,
        { clockReasonText, unavailText, restorePriorTreeText, auditItemCount, confirmUnchecked, reconcileDisabledInitially }
      );

      // Check confirm -> submit reconcile-clock -> uncertain network drop -> pending panel persists across SPA remount
      await page.locator('[data-testid="retention-clock-reconcile-confirm"]').check();
      await page.locator('[data-testid="retention-clock-reconcile-button"]').click();
      await page.locator('[data-testid="retention-clock-pending-panel"]').waitFor({ timeout: 15000 });

      await page.locator('a[href="/settings/ai"]').click();
      await page.waitForFunction(() => location.pathname === "/settings/ai", null, { timeout: 15000 });
      await page.locator('a[href="/settings/retention"]').click();
      await page.waitForFunction(
        () =>
          location.pathname === "/settings/retention" &&
          document.querySelector('[data-testid="retention-clock-pending-panel"]') !== null,
        null,
        { timeout: 15000 }
      );

      // Recover via original receipt without repeating POST -> real daemon disposed 1 paused retention_run
      await page.locator('[data-testid="retention-clock-recover-button"]').click();
      await page.waitForFunction(
        () =>
          document.querySelector('[data-testid="retention-clock-pending-panel"]') === null &&
          document.querySelector('[data-testid="retention-clock-reconcile-status"]') !== null &&
          document.querySelector('[data-testid="retention-clock-anomaly-panel"]') === null,
        null,
        { timeout: 15000 }
      );
      const clockStatusText = await page.locator('[data-testid="retention-clock-reconcile-status"]').innerText();
      const auditPanelAfterText = await page.locator('[data-testid="retention-audit-panel"]').innerText();
      const pausePanelGone = (await page.locator('[data-testid="retention-clock-anomaly-panel"]').count()) === 0;
      const reloadNotStuckBusy = !(await page.locator('[data-testid="retention-reload-button"]').isDisabled());
      record(
        "retention.t00905-clock-reconcile-receipt-recovery-renders-real-disposed-runs",
        clockPostCount === 1 &&
          Boolean(clockCapturedOpId) &&
          clockOpPolls.filter(id => id === clockCapturedOpId).length >= 2 &&
          clockStatusText.includes("정리된 일시 중지 작업: 1건") &&
          !clockStatusText.includes("undefined") &&
          auditPanelAfterText.includes("clock_reconciled") &&
          pausePanelGone &&
          reloadNotStuckBusy,
        { clockPostCount, clockCapturedOpId, clockOpPolls, clockStatusText, auditPanelAfterText, pausePanelGone, reloadNotStuckBusy }
      );
    } finally {
      await page.unroute("**/api/v1/retention/reconcile-clock", clockTransportFaultHandler);
      await page.unroute("**/api/v1/operations/*", clockOpHandler);
    }

    // 9. TASK-009-02 (EEP-T02-01): Real manual scan vs real post-restart coalesced scheduled scan on /maintenance & /maintenance/jobs/<id>,
    //    plus controlled page.route observations for paused-coalesced incomplete coverage, on-time unchecked_window=null, and recovery_hold_pending_review banner.
    currentStage = "maintenance.t00902-scheduled-and-manual-jobs";
    await page.goto(c.base + "/maintenance");
    await page.waitForFunction(
      () =>
        document.querySelector('[aria-label="관리 및 발견 항목"]') !== null &&
        Array.from(document.querySelectorAll("button")).some(b => b.textContent?.includes("수동 스캔 준비")),
      null,
      { timeout: 15000 }
    );
    const openScanBtn = page.locator("button", { hasText: "수동 스캔 준비" });
    await openScanBtn.focus();
    await openScanBtn.press("Enter");
    await page.locator('dialog[aria-labelledby="maintenance-scan-title"]').waitFor({ timeout: 15000 });
    const allProjCheckbox = page.locator('dialog[aria-labelledby="maintenance-scan-title"] input[type="checkbox"]').first();
    await allProjCheckbox.check();
    const submitScanBtn = page.locator('dialog[aria-labelledby="maintenance-scan-title"] button[type="submit"]');
    await page.waitForFunction(
      () => {
        const btn = document.querySelector('dialog[aria-labelledby="maintenance-scan-title"] button[type="submit"]');
        return btn && !btn.disabled;
      },
      null,
      { timeout: 15000 }
    );
    await submitScanBtn.focus();
    await submitScanBtn.press("Enter");
    await page.waitForFunction(
      () => document.querySelector('dialog[aria-labelledby="maintenance-scan-title"] [role="status"] button.link') !== null,
      null,
      { timeout: 15000 }
    );
    const manualJobLinkBtn = page.locator('dialog[aria-labelledby="maintenance-scan-title"] [role="status"] button.link');
    const manualJobId = (await manualJobLinkBtn.innerText()).trim();
    await manualJobLinkBtn.focus();
    await manualJobLinkBtn.press("Enter");
    await page.waitForFunction(
      jobId =>
        location.pathname === `/maintenance/jobs/${jobId}` &&
        document.querySelector('section[aria-label="실제 스캔 진행 및 캡처 정책"] [data-testid="scan-schedule-trigger"]') !== null &&
        document.querySelector('section[aria-label="전체 스캔 보고서"] [data-testid="scan-schedule-trigger"]') !== null,
      manualJobId,
      { timeout: 20000 }
    );
    const manualTriggerText = await page
      .locator('section[aria-label="실제 스캔 진행 및 캡처 정책"] [data-testid="scan-schedule-trigger"]')
      .innerText();
    const manualUncheckedCount = await page
      .locator('section[aria-label="실제 스캔 진행 및 캡처 정책"] [data-testid="scan-unchecked-window"]')
      .count();
    record(
      "maintenance.t00902-real-manual-scan-trigger-empty",
      manualTriggerText.includes("수동 스캔 (정기 일정 트리거 없음)") &&
        !manualTriggerText.includes("occurrence_id=") &&
        manualUncheckedCount === 0,
      { manualJobId, manualTriggerText, manualUncheckedCount }
    );

    // Navigate to real post-restart coalesced scheduled scan job via /maintenance list keyboard Enter
    await page.goto(c.base + "/maintenance");
    await page.waitForFunction(
      schedId => Array.from(document.querySelectorAll("button.link")).some(b => b.textContent?.trim() === schedId),
      c.scheduledJobId,
      { timeout: 15000 }
    );
    const schedJobLinkBtn = page.locator("button.link", { hasText: c.scheduledJobId });
    await schedJobLinkBtn.focus();
    await schedJobLinkBtn.press("Enter");
    await page.waitForFunction(
      schedId =>
        location.pathname === `/maintenance/jobs/${schedId}` &&
        document.querySelector('section[aria-label="실제 스캔 진행 및 캡처 정책"] [data-testid="scan-schedule-trigger"]') !== null &&
        document.querySelector('section[aria-label="전체 스캔 보고서"] [data-testid="scan-schedule-trigger"]') !== null,
      c.scheduledJobId,
      { timeout: 20000 }
    );
    const jobReportTriggerText = await page
      .locator('section[aria-label="실제 스캔 진행 및 캡처 정책"] [data-testid="scan-schedule-trigger"]')
      .innerText();
    const jobReportUncheckedText = await page
      .locator('section[aria-label="실제 스캔 진행 및 캡처 정책"] [data-testid="scan-unchecked-window"]')
      .innerText();
    const maintReportTriggerText = await page
      .locator('section[aria-label="전체 스캔 보고서"] [data-testid="scan-schedule-trigger"]')
      .innerText();
    const maintReportUncheckedText = await page
      .locator('section[aria-label="전체 스캔 보고서"] [data-testid="scan-unchecked-window"]')
      .innerText();
    record(
      "maintenance.t00902-real-post-restart-scheduled-scan-report",
      jobReportTriggerText.includes("schedule_key=library") &&
        jobReportTriggerText.includes("outcome=triggered") &&
        jobReportTriggerText.includes("coalesced_missed_count=2") &&
        jobReportTriggerText.includes("missed_due_count=3") &&
        jobReportUncheckedText.includes("reason=service_stopped") &&
        maintReportTriggerText.includes("coalesced_missed_count=2") &&
        maintReportUncheckedText.includes("reason=service_stopped"),
      { jobReportTriggerText, jobReportUncheckedText, maintReportTriggerText, maintReportUncheckedText }
    );

    // Controlled page.route fixture observations:
    // (a) Paused manual/scheduled job with coalesced_active and incomplete coverage (unobserved_poll_gap) vs on-time (unchecked_window=null),
    // (b) Paused recovery_hold_pending_review banner on /settings/maintenance with TE-T02P-F13 manual project override note.
    currentStage = "maintenance.t00902-controlled-fixtures";
    const pausedJobId = "99999999-9999-4999-8999-999999999991";
    const onTimeJobId = "99999999-9999-4999-8999-999999999992";
    let routeFixtureMode = "paused_coalesced";
    const controlledMaintRoute = async route => {
      const url = route.request().url();
      if (url.includes(`/api/v1/jobs/${pausedJobId}/maintenance-report`)) {
        const origResp = await page.request.get(`${c.base}/api/v1/jobs/${c.scheduledJobId}/maintenance-report`, {
          headers: { Authorization: `Bearer ${c.token}` },
        });
        const origBody = await origResp.json();
        origBody.data.job_id = pausedJobId;
        origBody.data.run_snapshot.job_id = pausedJobId;
        origBody.data.run_snapshot.stage = "inspect";
        origBody.data.run_snapshot.enumeration_complete = false;
        origBody.data.run_snapshot.semantic = {
          eligible: 4,
          assessed: 1,
          skipped: 0,
          unresolved: 3,
          complete: false,
          status: "not_assessed",
          reason: "semantic_assessment_not_run",
        };
        delete origBody.data.run_snapshot.schedule_trigger;
        origBody.data.run_snapshot.coalesced_triggers = [
          {
            occurrence_id: "88888888-8888-4888-8888-888888888881",
            schedule_key: "library",
            config_revision: 3,
            scheduled_due_at: "2026-11-18T02:00:00Z",
            triggered_at: "2026-11-18T02:00:25Z",
            outcome: "coalesced_active",
            job_id: pausedJobId,
            target_job_state: "paused",
            operation_id: "88888888-8888-4888-8888-888888888881",
            coalesced_missed_count: 0,
            missed_due_count: 1,
            unchecked_window: {
              schedule_key: "library",
              from_at: "2026-11-18T01:59:50Z",
              first_missed_due_at: "2026-11-18T02:00:00Z",
              to_at: "2026-11-18T02:00:25Z",
              missed_due_count: 1,
              coalesced_missed_count: 0,
              reason: "unobserved_poll_gap",
            },
          },
        ];
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(origBody) });
        return;
      }
      if (url.includes(`/api/v1/jobs/${pausedJobId}`) && !url.includes("/maintenance-report") && !url.includes("/findings") && !url.includes("/members") && !url.includes("/items")) {
        const origResp = await page.request.get(`${c.base}/api/v1/jobs/${c.scheduledJobId}`, {
          headers: { Authorization: `Bearer ${c.token}` },
        });
        const origBody = await origResp.json();
        origBody.data.job_id = pausedJobId;
        origBody.data.state = "paused";
        origBody.data.result.job_id = pausedJobId;
        origBody.data.result.stage = "inspect";
        origBody.data.result.enumeration_complete = false;
        origBody.data.result.semantic = {
          eligible: 4,
          assessed: 1,
          skipped: 0,
          unresolved: 3,
          complete: false,
          status: "not_assessed",
          reason: "semantic_assessment_not_run",
        };
        delete origBody.data.result.schedule_trigger;
        origBody.data.result.coalesced_triggers = [
          {
            occurrence_id: "88888888-8888-4888-8888-888888888881",
            schedule_key: "library",
            config_revision: 3,
            scheduled_due_at: "2026-11-18T02:00:00Z",
            triggered_at: "2026-11-18T02:00:25Z",
            outcome: "coalesced_active",
            job_id: pausedJobId,
            target_job_state: "paused",
            operation_id: "88888888-8888-4888-8888-888888888881",
            coalesced_missed_count: 0,
            missed_due_count: 1,
            unchecked_window: {
              schedule_key: "library",
              from_at: "2026-11-18T01:59:50Z",
              first_missed_due_at: "2026-11-18T02:00:00Z",
              to_at: "2026-11-18T02:00:25Z",
              missed_due_count: 1,
              coalesced_missed_count: 0,
              reason: "unobserved_poll_gap",
            },
          },
        ];
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(origBody) });
        return;
      }
      if (url.includes(`/api/v1/jobs/${onTimeJobId}/maintenance-report`)) {
        const origResp = await page.request.get(`${c.base}/api/v1/jobs/${c.scheduledJobId}/maintenance-report`, {
          headers: { Authorization: `Bearer ${c.token}` },
        });
        const origBody = await origResp.json();
        origBody.data.job_id = onTimeJobId;
        origBody.data.run_snapshot.job_id = onTimeJobId;
        origBody.data.run_snapshot.schedule_trigger = {
          occurrence_id: "88888888-8888-4888-8888-888888888882",
          schedule_key: "library",
          config_revision: 3,
          scheduled_due_at: "2026-11-18T03:00:00Z",
          triggered_at: "2026-11-18T03:00:01Z",
          outcome: "triggered",
          job_id: onTimeJobId,
          operation_id: "88888888-8888-4888-8888-888888888882",
          coalesced_missed_count: 0,
          missed_due_count: 1,
          unchecked_window: null,
        };
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(origBody) });
        return;
      }
      if (url.includes(`/api/v1/jobs/${onTimeJobId}`) && !url.includes("/maintenance-report") && !url.includes("/findings") && !url.includes("/members") && !url.includes("/items")) {
        const origResp = await page.request.get(`${c.base}/api/v1/jobs/${c.scheduledJobId}`, {
          headers: { Authorization: `Bearer ${c.token}` },
        });
        const origBody = await origResp.json();
        origBody.data.job_id = onTimeJobId;
        origBody.data.state = "completed";
        origBody.data.result.job_id = onTimeJobId;
        origBody.data.result.schedule_trigger = {
          occurrence_id: "88888888-8888-4888-8888-888888888882",
          schedule_key: "library",
          config_revision: 3,
          scheduled_due_at: "2026-11-18T03:00:00Z",
          triggered_at: "2026-11-18T03:00:01Z",
          outcome: "triggered",
          job_id: onTimeJobId,
          operation_id: "88888888-8888-4888-8888-888888888882",
          coalesced_missed_count: 0,
          missed_due_count: 1,
          unchecked_window: null,
        };
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(origBody) });
        return;
      }
      if ((url.includes("/findings") || url.includes("/api/v1/drafts")) && (url.includes(pausedJobId) || url.includes(onTimeJobId))) {
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [], next_cursor: null } }) });
        return;
      }
      if (routeFixtureMode === "recovery_hold" && url.endsWith("/api/v1/status")) {
        const origResp = await route.fetch();
        const origBody = await origResp.json();
        origBody.data.scheduler = {
          available: true,
          paused: true,
          reason: "recovery_hold_pending_review",
          last_checked_at: "2026-11-18T02:00:00Z",
          next_due_at: null,
          schedules: [],
          recent_coalesced: [
            {
              occurrence_id: "88888888-8888-4888-8888-888888888883",
              schedule_key: "library",
              config_revision: 3,
              scheduled_due_at: "2026-11-18T01:00:00Z",
              triggered_at: "2026-11-18T01:03:00Z",
              outcome: "skipped_empty_scope",
              operation_id: "88888888-8888-4888-8888-888888888883",
              coalesced_missed_count: 2,
              missed_due_count: 3,
              unchecked_window: {
                schedule_key: "library",
                from_at: "2026-11-18T00:59:00Z",
                first_missed_due_at: "2026-11-18T01:00:00Z",
                to_at: "2026-11-18T01:03:00Z",
                missed_due_count: 3,
                coalesced_missed_count: 2,
                reason: "service_stopped",
              },
            },
          ],
          unchecked_windows: [],
        };
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(origBody) });
        return;
      }
      await route.continue();
    };
    await page.route("**/api/v1/**", controlledMaintRoute);
    try {
      await page.goto(`${c.base}/maintenance/jobs/${pausedJobId}`);
      await page.waitForFunction(
        () =>
          document.querySelector('section[aria-label="실제 스캔 진행 및 캡처 정책"] [data-testid="scan-schedule-trigger"]') !== null &&
          document.querySelector('section[aria-label="실제 스캔 진행 및 캡처 정책"] [data-testid="scan-unchecked-window"]') !== null,
        null,
        { timeout: 15000 }
      );
      const pausedJobSectionText = await page.locator('section[aria-label="실제 스캔 진행 및 캡처 정책"]').innerText();
      record(
        "maintenance.t00902-controlled-paused-coalesced-incomplete-and-unobserved-poll-gap",
        pausedJobSectionText.includes("상태 paused") &&
          pausedJobSectionText.includes("원래 실행: 수동 스캔") &&
          pausedJobSectionText.includes("원래 실행 미점검 구간 없음(원래 수동/정시 시작)") &&
          pausedJobSectionText.includes("병합된 정기 일정 발생") &&
          pausedJobSectionText.includes("outcome=coalesced_active") &&
          pausedJobSectionText.includes("target_job_state=paused") &&
          pausedJobSectionText.includes("reason=unobserved_poll_gap") &&
          pausedJobSectionText.includes("false"),
        { pausedJobSectionText }
      );

      await page.goto(`${c.base}/maintenance/jobs/${onTimeJobId}`);
      await page.waitForFunction(
        () =>
          document.querySelector('section[aria-label="실제 스캔 진행 및 캡처 정책"] [data-testid="scan-unchecked-window"]') !== null,
        null,
        { timeout: 15000 }
      );
      const onTimeUncheckedText = await page
        .locator('section[aria-label="실제 스캔 진행 및 캡처 정책"] [data-testid="scan-unchecked-window"]')
        .innerText();
      record(
        "maintenance.t00902-controlled-ontime-unchecked-window-null",
        onTimeUncheckedText.includes("미점검 구간 없음 (unchecked_window: null)"),
        { onTimeUncheckedText }
      );

      routeFixtureMode = "recovery_hold";
      await page.goto(`${c.base}/settings/maintenance`);
      await page.waitForFunction(
        () =>
          document.querySelector('[data-testid="scheduler-status-banner"]')?.textContent?.includes("recovery_hold_pending_review"),
        null,
        { timeout: 15000 }
      );
      const holdBannerText = await page.locator('[data-testid="scheduler-status-banner"]').innerText();
      const holdRecentText = await page.locator('[data-testid="scheduler-recent-coalesced"]').innerText();
      const holdRecentJobLinks = await page.locator('[data-testid="scheduler-recent-coalesced"] button.link').count();
      record(
        "maintenance.t00902-controlled-recovery-hold-paused-banner-and-f13-note",
        holdBannerText.includes("paused") &&
          holdBannerText.includes("recovery_hold_pending_review") &&
          holdBannerText.includes("schedule: null") &&
          holdRecentText.includes("최근 병합 일정 경계(1건):") &&
          holdRecentText.includes("선택된 대상 프로젝트 없음으로 건너뜀 (작업 미생성, skipped_empty_scope)") &&
          holdRecentText.includes("outcome=skipped_empty_scope") &&
          holdRecentText.includes("coalesced_missed_count=2") &&
          holdRecentText.includes("missed_due_count=3") &&
          holdRecentText.includes("due=2026-11-18T01:00:00Z") &&
          holdRecentText.includes("unchecked_reason=service_stopped") &&
          holdRecentText.includes("대상 작업 없음(job 미생성)") &&
          !holdRecentText.includes("새 스캔 시작") &&
          holdRecentJobLinks === 0,
        { holdBannerText, holdRecentText, holdRecentJobLinks }
      );
    } finally {
      await page.unroute("**/api/v1/**", controlledMaintRoute);
    }

    currentStage = "touch.mobile-390x844";
    const touchContext = await page.context().browser().newContext({
      hasTouch: true,
      isMobile: true,
      viewport: { width: 390, height: 844 },
    });
    try {
      const phone = await touchContext.newPage();
      phone.on("pageerror", e => {
        errors.push({ stage: currentStage, kind: "pageerror", device: "touch", text: String(e) });
      });
      phone.on("console", m => {
        if (m.type() !== "error") return;
        const locPath = pathFromUrl(m.location()?.url || "");
        errors.push({ stage: currentStage, kind: "console", device: "touch", path: locPath, text: m.text() });
      });
      phone.on("response", res => {
        const reqPath = pathFromUrl(res.url());
        if (!reqPath || res.status() < 400) return;
        const entry = {
          stage: currentStage,
          device: "touch",
          method: res.request().method(),
          path: reqPath,
          status: res.status(),
        };
        httpLog.push(entry);
        unexpectedHttp.push(entry);
      });

      await phone.goto(c.base + "/health/live");
      await phone.evaluate(token => localStorage.setItem("haeryong.owner-session.v1", token), c.token);
      await phone.goto(c.base + "/settings/retention");
      await phone.waitForFunction(
        () =>
          document.querySelector(".service-state")?.getAttribute("data-state") === "verified" &&
          document.querySelector('[data-testid="retention-preview-button"]') !== null,
        null,
        { timeout: 25000 }
      );
      await phone.evaluate(() => {
        window.__trustedTouchStarts = 0;
        window.addEventListener(
          "touchstart",
          e => {
            if (e.isTrusted) window.__trustedTouchStarts++;
          },
          { capture: true }
        );
      });

      await phone.locator('[data-testid="retention-preview-button"]').tap();
      await phone.locator('[data-testid="retention-preview-panel"]').waitFor({ timeout: 15000 });
      await phone.locator('[data-testid="retention-cancel-button"]').tap();
      await phone.waitForFunction(
        () => document.querySelector('[data-testid="retention-preview-panel"]') === null,
        null,
        { timeout: 15000 }
      );
      const retentionTouchCount = await phone.evaluate(() => window.__trustedTouchStarts || 0);

      await phone.locator('a[href="/settings/maintenance"]').tap();
      await phone.waitForFunction(
        () =>
          location.pathname === "/settings/maintenance" &&
          document.querySelector('[data-testid="maintenance-preview-button"]') !== null,
        null,
        { timeout: 15000 }
      );
      await phone.locator('[data-testid="maintenance-preview-button"]').tap();
      await phone.locator('[data-testid="maintenance-preview-panel"]').waitFor({ timeout: 15000 });
      await phone.locator('[data-testid="maintenance-cancel-button"]').tap();
      await phone.waitForFunction(
        () => document.querySelector('[data-testid="maintenance-preview-panel"]') === null,
        null,
        { timeout: 15000 }
      );

      // Tap navigation to /maintenance -> /maintenance/jobs/<scheduledJobId> -> /settings/maintenance
      await phone.locator('a[href="/maintenance"]').tap();
      await phone.waitForFunction(
        schedId =>
          location.pathname === "/maintenance" &&
          Array.from(document.querySelectorAll("button.link")).some(b => b.textContent?.trim() === schedId),
        c.scheduledJobId,
        { timeout: 15000 }
      );
      await phone.locator("button.link", { hasText: c.scheduledJobId }).tap();
      await phone.waitForFunction(
        schedId =>
          location.pathname === `/maintenance/jobs/${schedId}` &&
          document.querySelector('[data-testid="scan-schedule-trigger"]') !== null &&
          document.querySelector('[data-testid="scan-unchecked-window"]') !== null,
        c.scheduledJobId,
        { timeout: 15000 }
      );
      await phone.locator("button", { hasText: "관리 정책 설정" }).tap();
      await phone.waitForFunction(
        () =>
          location.pathname === "/settings/maintenance" &&
          document.querySelector('[data-testid="scheduler-status-banner"]') !== null,
        null,
        { timeout: 15000 }
      );

      const totalTouchCount = await phone.evaluate(() => window.__trustedTouchStarts || 0);
      record(
        "touch.mobile-390x844-tap-preview-cancel-and-nav",
        retentionTouchCount >= 2 && totalTouchCount >= 7,
        { retentionTouchCount, totalTouchCount, viewport: "390x844", hasTouch: true }
      );
    } finally {
      await touchContext.close();
    }

    currentStage = "final.error-check";
    record("browser.zero-unexpected-console-and-page-errors", errors.length === 0 && unexpectedHttp.length === 0, {
      errors,
      unexpectedHttp,
      expectedConsoleNegatives,
    });
  } catch (err) {
    failedStage = currentStage;
    failureError = String((err && err.stack) || err);
  }

  return {
    cases,
    failed_stage: failedStage,
    error: failureError,
    page_url: page.url(),
    http_log: httpLog,
    config_get_log: configGetLog,
    expected_negatives: expectedNegatives,
    unexpected_http: unexpectedHttp,
    expected_console_negatives: expectedConsoleNegatives,
    unexpected_errors: errors,
  };
}
