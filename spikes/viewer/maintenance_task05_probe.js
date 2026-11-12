(async () => {
  const C = /*__CONFIG__*/null;
  const rows = [];
  let stage = "bootstrap", pageError = false;
  const native = typeof window.haeryongNativeCall === "function";
  let task06FrameTarget = null;
  const currentFrame = () => document.querySelector((task06FrameTarget?.frame_scope ?? "section.reader-content") + " iframe.reader-frame");
  let frameObservation = null, announcedFrame = null, pageAnnouncement = null, readyChannel = null;
  const frameIdentity = value => value && typeof value === "object" ? Object.fromEntries(
    ["document_id", "version_id", "page_path", "render_instance_id"].filter(key => typeof value[key] === "string").map(key => [key, value[key]])) : null;
  const observedPost = MessagePort.prototype.postMessage;
  MessagePort.prototype.postMessage = function (value, ...rest) {
    if (value?.type === "reference.navigation") readyChannel = frameIdentity(value);
    return observedPost.call(this, value, ...rest);
  };
  addEventListener("message", event => {
    const frame = currentFrame();
    const frameOrigin = frame?.dataset.renderOrigin ?? (frame?.src ? new URL(frame.src, location.href).origin : null);
    if (event.source === frame?.contentWindow && event.data?.type === "viewer.loaded" &&
        (!C.task06_actions || frameOrigin !== location.origin && event.origin === frameOrigin)) {
      announcedFrame = event.source; pageAnnouncement = frameIdentity(event.data); readyChannel = null;
    }
  });
  const frameReady = target => {
    const viewer = document.querySelector(target.frame_scope ?? "section.reader-content"), frame = viewer?.querySelector("iframe.reader-frame");
    const route = target.kind === "draft" ? null : new URL(target.route, location.origin), parts = route?.pathname.split("/");
    const expected = target.kind === "draft" ? {document_id:target.draft_id,version_id:target.version_id,page_path:target.page_path}
      : {document_id:target.document_id ?? parts[2],version_id:target.version_id ?? parts[4],page_path:route.searchParams.get("page")};
    const rect = frame?.getBoundingClientRect();
    let visible = !!rect && rect.width > 0 && rect.height > 0;
    for (let node = frame; node; node = node.parentElement) {
      const style = getComputedStyle(node);
      if (style.display === "none" || style.visibility !== "visible" || Number(style.opacity) === 0) visible = false;
    }
    const current = !!frame && frame.isConnected && announcedFrame === frame.contentWindow;
    const matching = current && expected.page_path !== null && pageAnnouncement && readyChannel &&
      Object.entries(expected).every(([key, value]) => pageAnnouncement[key] === value && readyChannel[key] === value) &&
      typeof pageAnnouncement.render_instance_id === "string" && pageAnnouncement.render_instance_id.length > 0 &&
      typeof readyChannel.render_instance_id === "string" && readyChannel.render_instance_id.length > 0 &&
      pageAnnouncement.render_instance_id === readyChannel.render_instance_id;
    frameObservation = { iframe_connected: !!frame?.isConnected, iframe_DOM_visible: visible,
      requested_document_id: expected.document_id, requested_version_id: expected.version_id,
      requested_page: expected.page_path, selected_page: current ? readyChannel?.page_path ?? null : null,
      viewer_loaded: current ? pageAnnouncement : null, reference_navigation: readyChannel, exact_binding_matches: !!matching };
    // Keep the original frame/status/alert gate and strengthen it with the
    // adopted Task03 current-frame/channel identity check; no fallback.
    return !!frame && !viewer.querySelector('[role="status"],[role="alert"]') && visible && !!matching;
  };
  // Retain only the public route category and401 status, never headers/body.
  const authorityHTTP = [], observedFetch = window.fetch;
  window.fetch = async function(input, init) {
    const response = await observedFetch.call(this, input, init);
    const path = new URL(input instanceof Request ? input.url : String(input), location.href).pathname;
    if ((path === "/api/v1/session" || path === "/api/v1/capabilities") && response.status === 401) authorityHTTP.push({ path, status: 401 });
    return response;
  };
  const stable = value => value !== null && typeof value === "object" ? Array.isArray(value) ? value.map(stable) : Object.fromEntries(Object.keys(value).sort().map(key => [key, stable(value[key])])) : value;
  const same = (a, b) => JSON.stringify(stable(a)) === JSON.stringify(stable(b));
  const check = (condition, name) => { stage = name; if (!condition) throw new Error(name); };
  const log = name => rows.push({ name, status: "pass" });
  const nativeStage = async name => {
    if (!native || !C.task06_actions) return;
    await new Promise((resolve, reject) => {
      let finished = false;
      const fail = (kind, error) => {
        if (finished) return;
        finished = true;
        clearTimeout(timer);
        stage = `task06-native-report-${kind}:${name}`;
        reject(error ?? new Error(stage));
      };
      const timer = setTimeout(() => fail("timeout"), 45000);
      Promise.resolve().then(() => window.haeryongNativeCall(701101, [{Rows:[{name,status:"pending"}]}])).then(value => {
        if (finished) return;
        finished = true;
        clearTimeout(timer);
        resolve(value);
      }, error => fail("rejected", error));
    });
  };
  const settle = () => new Promise((resolve, reject) => {
    if (native && C.task06_actions) {
      // Actual DOM/action guards below own readiness, not compositor frames.
      let finished = false;
      const timer = setTimeout(() => {
        if (finished) return;
        finished = true;
        stage = "task06-native-event-loop-timeout";
        reject(new Error(stage));
      }, 45000);
      setTimeout(() => {
        if (finished) return;
        finished = true;
        clearTimeout(timer);
        resolve();
      }, 0);
      return;
    }
    requestAnimationFrame(() => requestAnimationFrame(resolve));
  });
  const wait = async predicate => { const end = Date.now() + 45000; while (Date.now() < end) { if (await predicate()) return; await new Promise(resolve => setTimeout(resolve, 100)); } throw new Error(stage); };
  const button = (name, root = document) => [...root.querySelectorAll("button")].find(node => node.textContent.trim() === name);
  const activate = async (name, root = document) => { const node = button(name, root); check(node && !node.disabled, `enabled:${name}`); node.focus(); node.click(); await settle(); };
  const navigate = async route => {
    history.pushState({ haeryongReaderContext: crypto.randomUUID() }, "", route); dispatchEvent(new PopStateEvent("popstate"));
    await nativeStage("task06.native.route-before-event-loop-turn");
    await settle();
    await nativeStage("task06.native.route-event-loop-turn-complete");
  };
  const control = async (action, value = {}) => { const response = await fetch(C.control_origin + "/__maintenance_probe", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action, ...value }) }); check(response.ok, "local-probe-control"); return response.json(); };

  const receiptRoot = operationId => {
    // Current receipt call sites explicitly recover on /maintenance. Inline
    // finding/effect views and another screen are not this recovery view.
    const views = [...document.querySelectorAll("section.maintenance-screen > [data-maintenance-recovery]")];
    check(views.length <= 1, "task05-unique-maintenance-recovery-view:" + views.length);
    const matches = views.length ? [...views[0].querySelectorAll(":scope > div")]
      .filter(node => [...node.querySelectorAll(":scope > p")].some(p => p.textContent === "작업 " + operationId)) : [];
    check(matches.length <= 1, "task05-unique-operation-receipt:" + matches.length);
    return matches[0] ?? null;
  };
  const retainedRequest = item => {
    const r = item.request;
    check(r.operation === "overlayUndo" || r.operation === "topicAssignmentSet", "task05-closed-stale-intent-kind");
    return { kind: r.operation === "overlayUndo" ? "undo" : "topic", id: r.target, etag: r.if_match,
      ...(r.operation === "topicAssignmentSet" ? { body: r.body } : {}) };
  };
  async function task05Actions() {
    const plan = C.task05_actions;
    check(plan.schema === "haeryong.task05-finite-actions/v1" && plan.preparation_only === false, "task05-exact-opt-in");
    check(plan.controlled_fixture === true && C.settings_read === false && C.settings_restriction === false, "task05-controlled-not-genuine-mutation");
    for (const item of plan.cases) {
      const ui = item.ui;
      check(ui && ui.route && ui.scope_selector && ui.button_label, "task05-adopted-hooks-required");
      await navigate(ui.route);
      stage = "task05-action:" + item.id;
      await wait(() => document.querySelector(ui.scope_selector));
      if (ui.reload_before) {
        check(ui.reload_before === true && typeof ui.reload_scope_selector === "string" &&
          ui.reload_label === "현재 상태 불러오기 · 입력 유지", "task05-explicit-current-reload-hook");
        await activate(ui.reload_label, document.querySelector(ui.reload_scope_selector));
        check(Array.isArray(ui.reload_expected_text) && ui.reload_expected_text.length > 0, "task05-current-reload-visible-revision-oracle");
        for (const text of ui.reload_expected_text) await wait(() => document.querySelector(ui.scope_selector)?.textContent.includes(text));
      }
      if (ui.acknowledge_before) {
        await activate("결과 확인 · 새 결정 준비", document.querySelector(ui.scope_selector));
      }
      await control("task05-arm", { case_id: item.id });
      await activate(ui.button_label, document.querySelector(ui.scope_selector));
      if (ui.dialog_label) {
        check(ui.dialog_selector, "task05-exact-dialog-hook");
        await wait(() => [...document.querySelectorAll(ui.dialog_selector)].some(node => node.getAttribute("aria-label") === ui.dialog_label));
        const dialog = [...document.querySelectorAll(ui.dialog_selector)].find(node => node.getAttribute("aria-label") === ui.dialog_label);
        for (const field of ui.fields ?? []) {
          const label = [...dialog.querySelectorAll("label")].find(node => [...node.childNodes].filter(child => child.nodeType === Node.TEXT_NODE).map(child => child.textContent).join("").trim() === field.label);
          const input = label?.control ?? label?.querySelector("input,select");
          check(input && !input.disabled, "task05-real-dialog-control:" + field.label);
          if (field.kind === "checkbox") {
            check(input instanceof HTMLInputElement && input.type === "checkbox" && typeof field.value === "boolean", "task05-real-checkbox");
            if (input.checked !== field.value) input.click();
            check(input.checked === field.value, "task05-confirmed-checkbox");
          } else {
            check(field.kind === "input" || field.kind === "select", "task05-closed-field-kind");
            const type = field.kind === "select" ? HTMLSelectElement : HTMLInputElement;
            check(input instanceof type, "task05-real-input-kind");
            Object.getOwnPropertyDescriptor(type.prototype, "value").set.call(input, field.value);
            input.dispatchEvent(new Event(field.kind === "select" ? "change" : "input", { bubbles: true }));
            check(input.value === field.value, "task05-confirmed-exact-scope-field");
          }
        }
        for (const text of ui.dialog_expected_text ?? []) check(dialog.textContent.includes(text), "task05-dialog-exact-captured-scope");
        check(ui.confirm_label, "task05-explicit-confirmation-hook");
        await activate(ui.confirm_label, dialog);
      }
      await wait(async () => (await control("task05-state")).responses >= 1);
      const observation = await control("task05-state");
      if (item.drop_ack_once) {
        check(item.required_deliveries === 1 && item.max_deliveries === 1 && item.require_receipt_get === true, "task05-get-only-recovery-slot");
        if (item.id === "B1-all-linked-undo-lostack") {
          await wait(async () => {
            const state = await control("task05-state");
            stage = "task05-B1-automatic-receipt-read-failed-before-recovery";
            return state.case_id === item.id && state.operation_id === observation.operation_id &&
              state.receipt_gate?.blocked === 1 && state.receipt_gate.released === false;
          });
          // Observe the original action's settled UNKNOWN before disposing it.
          // Its enabled recovery button is emitted after #run's finally clears busy.
          await wait(() => {
            const scopes = [...document.querySelectorAll(ui.scope_selector)];
            check(scopes.length <= 1, "task05-B1-unique-original-action:" + scopes.length);
            const scope = scopes[0], status = scope?.querySelector(':scope > [role="status"]');
            const recover = status?.querySelector('button[data-maintenance-action="recover"]');
            const retained = scope?.querySelector(":scope > [data-maintenance-intent] pre");
            stage = "task05-B1-original-action-settled-unknown";
            if (!scope?.querySelector(':scope > [role="alert"]') || !status?.textContent.includes(ui.pending_text) ||
                !recover || recover.disabled || !retained) return false;
            const intent = JSON.parse(retained.textContent);
            check(intent.operation_id === observation.operation_id && same(intent.request, retainedRequest(item)),
              "task05-B1-original-unknown-intent-preserved");
            return true;
          });
        }
        if (ui.recovery_route) await navigate(ui.recovery_route);
        check(ui.pending_text && ui.recover_label, "task05-unknown-and-same-receipt-hooks");
        await wait(() => {
          const receipt = receiptRoot(observation.operation_id);
          stage = "task05-same-operation-pending-visible";
          return receipt?.textContent.includes(ui.pending_text);
        });
        if (item.id === "B1-all-linked-undo-lostack") {
          await control("task05-receipt-recover", { case_id: item.id, operation_id: observation.operation_id });
        }
        await activate(ui.recover_label, receiptRoot(observation.operation_id));
      }
      await wait(async () => (await control("task05-state")).responses === item.required_deliveries);
      check(Array.isArray(ui.expected_text) && ui.expected_text.length > 0, "task05-actual-visible-result-oracle-required");
      for (const text of ui.expected_text) await wait(() => {
        const scope = ui.outcome_scope === "operation_receipt"
          ? receiptRoot(observation.operation_id) : document.querySelector(ui.scope_selector);
        stage = ui.outcome_scope === "operation_receipt"
          ? "task05-same-operation-completed-receipt-visible" : "task05-visible-action-result";
        return scope?.textContent.includes(text);
      });
      if (item.interleave) {
        check(item.expected_status === 412 && ui.verify_retained_request === true, "task05-real-stale-error-oracle");
        const scope = document.querySelector(ui.scope_selector);
        const retained = JSON.parse(scope.querySelector("[data-maintenance-intent] pre").textContent);
        check(retained.operation_id === observation.operation_id && same(retained.request, retainedRequest(item)), "task05-original-stale-intent-preserved");
        check(scope.querySelector('[role="alert"]')?.textContent.includes("412 PRECONDITION_FAILED") &&
          !scope.querySelector("[data-maintenance-outcome]"), "task05-error-not-success");
      }
      for (const label of ui.disabled_labels ?? []) {
        const scope = document.querySelector(ui.scope_selector);
        check(scope, "task05-visible-current-disabled-scope");
        const node = button(label, scope);
        check(!node || node.disabled, "task05-unavailable-control-not-enabled:" + label);
      }
      await control("task05-verify", { case_id: item.id });
      log("task05.actual-action-and-public-oracle:" + item.id);
    }
    const readers = C.task05_readers;
    check(Array.isArray(readers) && readers.length > 0, "task05-real-render-required");
    for (let i = 0; i < readers.length; i++) {
      await navigate(readers[i].route);
      stage = "task05-real-current-frame";
      await wait(() => frameReady(readers[i]));
      rows.push({ name: "task05.actual-current-frame", status: "pass", detail: { ...frameObservation } });
      // Native leaves only the last authorized page to the existing windowClose
      // owner. Browser closes EVERY real tuple before its separate no-open denial.
      if (!native || i < readers.length - 1) {
        await navigate("/maintenance");
        await wait(() => !document.querySelector("iframe.reader-frame"));
        await control("task05-render-closed");
      }
    }
    if (!native && C.task05_authority) {
      check(!document.querySelector("iframe.reader-frame"), "task05-no-open-before-authority-loss");
      const authority = C.task05_authority;
      await control("hold", { job_id: authority.job_id });
      await navigate(authority.route);
      await wait(async () => (await control("state")).held);
      await control("denied", { enabled: true });
      await wait(() => !document.querySelector('.service-state[data-state="verified"]'));
      await control("release");
      await wait(async () => (await control("state")).released);
      for (const selector of authority.cleared_selectors) check(!document.querySelector(selector), "task05-late-protected-response-cleared");
      check(authorityHTTP.length > 0 && !document.querySelector("iframe.reader-frame"), "task05-actual-401-no-dangling-render");
      log("task05.authority-era-late-response-with-zero-open");
      await control("denied", { enabled: false });
    }
  }

  async function task06Actions() {
    const plan = C.task06_actions;
    check(plan.schema === "haeryong.task06-finite-actions/v1" && plan.preparation_only === false, "task06-exact-opt-in");
    if (native) check(window.__haeryongNativeTransport === "HAEYONG_NATIVE_TRANSPORT_BOUND", "task06-actual-native-transport");
    window.__task06InputQueue = [];
    const input = async step => {
      if (native) {
        // A real native chooser callback is checked separately by the driver.
        // This activation is deliberately labelled programmatic, never keyboard/touch.
        check(["native_picker","activate","fill","select","check"].includes(step.kind), "task06-native-input-needs-actual-adapter");
        check(step.mode === "native_programmatic", "task06-no-synthetic-keyboard-claim");
        const node = document.querySelector(step.selector);
        check(node && !node.disabled, "task06-native-exact-control");
        if (step.kind==="fill" || step.kind==="select") {
          const type = node instanceof HTMLSelectElement ? HTMLSelectElement : node instanceof HTMLTextAreaElement ? HTMLTextAreaElement : HTMLInputElement;
          Object.getOwnPropertyDescriptor(type.prototype,"value").set.call(node,step.value);
          node.dispatchEvent(new Event(step.kind==="select"?"change":"input",{bubbles:true}));
          check(node.value===step.value,"task06-native-real-field-value");
        } else if (step.kind==="check") {
          check(node instanceof HTMLInputElement && node.type==="checkbox" && typeof step.value==="boolean","task06-native-real-checkbox");
          if(node.checked!==step.value)node.click();
          check(node.checked===step.value,"task06-native-real-checkbox-value");
        } else node.click();
        await settle();
        await control("task06-input", {receipt:{kind:step.kind,mode:step.mode,selector:step.selector,physical_input:false}});
      } else {
        await new Promise((resolve, reject) => {
          const id = crypto.randomUUID();
          window.__task06InputQueue.push({id, step, resolve, reject});
        });
      }
    };
    const bind = (value, values) => {
      if (Array.isArray(value)) return value.map(v=>bind(v,values));
      if (value && typeof value==="object") return Object.fromEntries(Object.entries(value).map(([k,v])=>[k,bind(v,values)]));
      if (typeof value==="string") {
        const full=value.match(/^\$\{([a-z][a-z0-9_]*)\}$/);
        if(full){check(Object.hasOwn(values,full[1]),"task06-binding-not-yet-observed");return values[full[1]];}
        return value.replace(/\$\{([a-z][a-z0-9_]*)\}/g,(_,k)=>{check(typeof values[k]==="string"||typeof values[k]==="number","task06-unresolved-identity");return String(values[k]);});
      }
      return value;
    };
    const observedBinding = async value => {
      const names = [...JSON.stringify(value).matchAll(/\$\{([a-z][a-z0-9_]*)\}/g)].map(m=>m[1]);
      let values = {};
      await wait(async()=>{values=(await control("task06-state")).bindings;return names.every(k=>Object.hasOwn(values,k));});
      return bind(value,values);
    };
    for (const item of plan.cases) {
      if (item.route) {
        await nativeStage("task06.native.before-route-bindings");
        const route = await observedBinding(item.route);
        await nativeStage("task06.native.route-bindings-ready");
        await navigate(route);
      }
      stage = "task06-case:" + item.id;
      await control("task06-arm", {case_id:item.id});
      for (const rawStep of item.ui_steps) {
        const step = await observedBinding(rawStep);
        stage = "task06:" + item.id + ":" + step.kind;
        if (step.kind === "frame_prepare") {
          task06FrameTarget = {...step.target};
          announcedFrame = pageAnnouncement = readyChannel = null;
        } else if (step.kind === "wait_text") {
          await wait(() => document.querySelector(step.selector)?.textContent.includes(step.text));
        } else if (step.kind === "frame") {
          const state = await control("task06-state");
          const target = {...step.target};
          if (target.kind === "draft") {
            check(target.draft_id === state.bindings.draft_id && target.revision === state.bindings.draft_revision,
                  "task06-exact-current-candidate");
            check(task06FrameTarget?.frame_scope === target.frame_scope, "task06-prepare-frame-observer-before-open");
            target.document_id = target.draft_id;
            target.version_id = state.bindings.candidate_channel_id;
            check(typeof target.version_id === "string" && target.version_id.length > 0, "task06-channel-is-opaque-not-reader-version");
          }
          task06FrameTarget = target;
          await wait(() => frameReady(target));
          rows.push({name:"task06.actual-current-frame",status:"pass",detail:{...frameObservation,kind:target.kind,draft_id:target.draft_id??null,revision:target.revision??null}});
        } else if (step.kind === "closed") {
          await wait(() => !document.querySelector(step.frame_scope + " iframe.reader-frame"));
          task06FrameTarget = null;
          await control("task06-render-closed");
        } else if (step.kind === "late_clear") {
          for (const selector of step.selectors) check(!document.querySelector(selector), "task06-retired-candidate-cleared");
          check(!document.querySelector(step.frame_scope + " iframe.reader-frame"), "task06-no-retired-frame");
        } else if (step.kind === "report_complete") {
          // Expected visible counts/exclusions originate in the bound fixture,
          // never a prefix of current rows used as its own oracle.
          for (const [selector, text] of step.visible) await wait(() => document.querySelector(selector)?.textContent.includes(text));
          check(Array.isArray(step.visible) && step.visible.length > 0, "task06-complete-report-visible-oracle");
        } else {
          const receipt = await input(step);
          if (receipt) await control("task06-input", {receipt});
        }
      }
      await wait(async () => (await control("task06-state")).requests_complete === true);
      await control("task06-verify", {case_id:item.id});
      log("task06.actual-finite-case:" + item.id + ":" + plan.evidence_class);
    }
  }

  window.addEventListener("error", () => { pageError = true; });
  window.addEventListener("unhandledrejection", () => { pageError = true; });
  try {
    await nativeStage("task06.native.guard-bridge-injected");
    await wait(() => document.querySelector('.service-state[data-state="verified"]'));
    await nativeStage("task06.native.service-verified");
    if (native) check(window.__haeryongNativeTransport === "HAEYONG_NATIVE_TRANSPORT_BOUND", "actual-native-transport");
    if (C.task06_actions) await task06Actions(); else await task05Actions();
  } catch {
    rows.push({ name: "task05.failure." + stage, status: "fail", detail: frameObservation });
  }
  rows.push({ name: "page.error", status: pageError ? "fail" : "pass" }, { name: "page.done", status: "pass" });
  if (native) await window.haeryongNativeCall(701101, [{ Rows: rows }]);
  return rows;
})()
