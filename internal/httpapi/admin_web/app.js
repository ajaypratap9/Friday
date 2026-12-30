(() => {
  "use strict";

  const SESSION_KEY = "friday_admin_session_v1";
  const TABS = [
    { id: "overview", label: "Overview" },
    { id: "devices", label: "Devices" },
    { id: "tasks", label: "Tasks & Browser" },
    { id: "calls", label: "Calls & Relays" },
    { id: "team", label: "Team & Scopes" },
    { id: "memory", label: "Memory & Reminders" },
    { id: "ota", label: "Super Admin & OTA" },
  ];
  const SCOPE_FIELDS = [
    ["can_chat", "Chat"],
    ["can_call", "Voice Calls"],
    ["can_browser_task", "Browser Tasks"],
    ["can_desktop_control", "Desktop Control"],
    ["can_memory", "Memory Access"],
    ["can_devices", "Devices Access"],
    ["can_takeover", "Browser Takeover"],
    ["can_proactive_notify", "Proactive Calls/Alerts"],
  ];

  const state = {
    session: loadSession(),
    tab: "overview",
    selectedDeviceId: "",
    selectedTaskId: "",
    pollTimer: null,
    toastTimer: null,
  };

  function el(tag, attrs, text) {
    const node = document.createElement(tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v === undefined || v === null || v === false) continue;
        if (k === "class") node.className = v;
        else if (k === "checked") node.checked = Boolean(v);
        else if (k === "disabled") node.disabled = Boolean(v);
        else if (k.startsWith("on") && typeof v === "function") node.addEventListener(k.slice(2), v);
        else node.setAttribute(k, String(v));
      }
    }
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function wrap(tag, attrs, ...children) {
    const node = el(tag, attrs);
    for (const ch of children) {
      if (ch !== null && ch !== undefined && ch !== false) node.appendChild(ch);
    }
    return node;
  }

  function loadSession() {
    try {
      const raw = sessionStorage.getItem(SESSION_KEY);
      if (!raw) return null;
      const parsed = JSON.parse(raw);
      return parsed && parsed.access_token && parsed.role === "admin" ? parsed : null;
    } catch {
      return null;
    }
  }

  function saveSession(s) {
    state.session = s;
    try {
      if (s) sessionStorage.setItem(SESSION_KEY, JSON.stringify(s));
      else sessionStorage.removeItem(SESSION_KEY);
    } catch {
      // sessionStorage unavailable
    }
  }

  function setToast(msg, isError) {
    const bar = document.getElementById("toast-bar");
    bar.textContent = msg;
    bar.className = isError ? "toast-bar error" : "toast-bar";
    bar.hidden = false;
    clearTimeout(state.toastTimer);
    state.toastTimer = setTimeout(() => { bar.hidden = true; }, 4500);
  }

  function setSyncPill(label, cls) {
    const pill = document.getElementById("sync-status");
    pill.textContent = label;
    pill.className = "pill " + (cls || "pill-neutral");
  }

  function confirmAction(title, body) {
    const dlg = document.getElementById("confirm-dialog");
    document.getElementById("confirm-title").textContent = title;
    document.getElementById("confirm-body").textContent = body;
    return new Promise((resolve) => {
      const okBtn = document.getElementById("confirm-ok");
      const cancelBtn = document.getElementById("confirm-cancel");
      const finish = (val) => {
        okBtn.removeEventListener("click", onOk);
        cancelBtn.removeEventListener("click", onCancel);
        if (dlg.open) dlg.close();
        resolve(val);
      };
      const onOk = () => finish(true);
      const onCancel = () => finish(false);
      okBtn.addEventListener("click", onOk);
      cancelBtn.addEventListener("click", onCancel);
      dlg.showModal();
    });
  }

  async function api(method, path, body, extraHeaders) {
    const headers = Object.assign({}, extraHeaders || {});
    if (state.session && state.session.access_token) {
      headers.Authorization = "Bearer " + state.session.access_token;
    }
    if (body !== undefined) headers["Content-Type"] = "application/json";
    const res = await fetch(path, {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
      cache: "no-store",
    });
    if (res.status === 401 && path !== "/v1/auth/login") {
      logout("Session expired. Please sign in again.");
    }
    const text = await res.text();
    let data = {};
    if (text) {
      try { data = JSON.parse(text); } catch { data = { raw: text }; }
    }
    if (!res.ok) {
      const msg = (data && (data.message || data.error)) || ("HTTP " + res.status);
      const err = new Error(msg);
      err.status = res.status;
      throw err;
    }
    return data;
  }

  function fmtAgo(ms) {
    if (ms === undefined || ms === null || ms < 0) return "unknown";
    const sec = Math.floor(ms / 1000);
    if (sec < 10) return "just now";
    if (sec < 60) return sec + "s ago";
    const min = Math.floor(sec / 60);
    if (min < 60) return min + "m ago";
    return Math.floor(min / 60) + "h ago";
  }

  function fmtTime(ms) {
    if (!ms) return "-";
    try { return new Date(ms).toLocaleString(); } catch { return String(ms); }
  }

  function statusPill(status) {
    const s = String(status || "").toLowerCase();
    if (["connected", "online", "active", "succeeded", "accepted", "claimed", "ready"].includes(s)) {
      return el("span", { class: "pill pill-green" }, status || "ok");
    }
    if (["revoked", "failed", "cancelled", "expired", "offline", "missing", "none"].includes(s)) {
      return el("span", { class: "pill pill-red" }, status || "error");
    }
    if (["queued", "pending", "offered", "ringing", "running", "waiting_approval", "waiting_device", "dispatched"].includes(s)) {
      return el("span", { class: "pill pill-amber" }, status);
    }
    return el("span", { class: "pill pill-neutral" }, status || "unknown");
  }

  function buildTable(headers, rows) {
    const theadRow = wrap("tr", null, ...headers.map((h) => el("th", null, h)));
    const tbody = wrap("tbody", null, ...rows);
    const tbl = wrap("table", null, wrap("thead", null, theadRow), tbody);
    return wrap("div", { class: "table-wrap" }, tbl);
  }

  function logout(reason) {
    saveSession(null);
    stopPolling();
    document.getElementById("app-shell").hidden = true;
    document.getElementById("login-view").hidden = false;
    if (reason) {
      const err = document.getElementById("login-error");
      err.textContent = reason;
      err.hidden = false;
    }
  }

  function renderNav() {
    const nav = document.getElementById("nav-tabs");
    nav.replaceChildren();
    for (const t of TABS) {
      nav.appendChild(el("button", {
        type: "button",
        class: "nav-item" + (state.tab === t.id ? " active" : ""),
        onclick: () => {
          state.tab = t.id;
          document.getElementById("sidebar").classList.remove("open");
          renderNav();
          loadCurrentTab();
        },
      }, t.label));
    }
    const found = TABS.find((t) => t.id === state.tab);
    document.getElementById("page-title").textContent = found ? found.label : "Overview";
  }

  function drawLocationPlot(locationsMap) {
    const entries = Object.entries(locationsMap || {});
    if (!entries.length) return null;
    const canvas = el("canvas", { width: "640", height: "280", class: "location-canvas" });
    const ctx = canvas.getContext("2d");
    const first = entries[0][1];
    const pts = entries.map(([id, f]) => ({
      id,
      acc: Number(f.accuracy_m || 20),
      x: (((f.lon - first.lon + 540) % 360) - 180) * 111320 * Math.cos((first.lat * Math.PI) / 180),
      y: (first.lat - f.lat) * 111320,
    }));
    const scale = Math.max(1, ...pts.map((p) => Math.max(Math.abs(p.x) / 240, Math.abs(p.y) / 90)));
    ctx.fillStyle = "#fafbfc";
    ctx.fillRect(0, 0, 640, 280);
    ctx.strokeStyle = "#e4e7ec";
    for (let x = 40; x < 640; x += 60) { ctx.beginPath(); ctx.moveTo(x, 0); ctx.lineTo(x, 280); ctx.stroke(); }
    for (let y = 20; y < 280; y += 60) { ctx.beginPath(); ctx.moveTo(0, y); ctx.lineTo(640, y); ctx.stroke(); }
    ctx.fillStyle = "#5d6773";
    ctx.font = "12px sans-serif";
    ctx.fillText("N up  |  Grid ~ " + Math.round(scale * 60) + " m (local plot, no external map tiles)", 14, 20);
    pts.forEach((p, idx) => {
      const cx = 320 + p.x / scale;
      const cy = 140 + p.y / scale;
      ctx.beginPath();
      ctx.fillStyle = "rgba(198,40,40,0.14)";
      ctx.arc(cx, cy, Math.min(80, Math.max(14, p.acc / scale)), 0, Math.PI * 2);
      ctx.fill();
      ctx.beginPath();
      ctx.fillStyle = "#c62828";
      ctx.arc(cx, cy, 9, 0, Math.PI * 2);
      ctx.fill();
      ctx.fillStyle = "#ffffff";
      ctx.font = "bold 11px sans-serif";
      ctx.fillText(String(idx + 1), cx - 3.5, cy + 4);
    });
    return canvas;
  }

  async function renderOverview(root) {
    const [ov, modelsRes] = await Promise.all([
      api("GET", "/v1/desk/overview"),
      api("GET", "/v1/models/status").catch(() => ({ roles: [] })),
    ]);
    const devices = ov.devices || [];
    const onlineCount = devices.filter((d) => ["connected", "online"].includes(String(d.presence_status || "").toLowerCase())).length;
    const activeJobs = Object.values(ov.jobs || {}).reduce((a, b) => a + Number(b || 0), 0);
    const locs = ov.locations || {};

    const stats = el("div", { class: "stats-grid" });
    for (const [label, val] of [
      ["Total Devices", devices.length],
      ["Online Now", onlineCount],
      ["Active Jobs", activeJobs],
      ["Approvals Waiting", ov.approvals || 0],
      ["Active Location Shares", Object.keys(locs).length],
    ]) {
      stats.appendChild(wrap("div", { class: "stat-card" }, el("small", null, label), el("strong", null, val)));
    }
    root.appendChild(stats);

    const grid = el("div", { class: "grid-2" });

    const callList = ov.calls || [];
    const callsCard = wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, "Recent Calls")),
      callList.length
        ? buildTable(["Call ID", "State", "Accepted / Ring / Fail"], callList.map((c) => wrap("tr", null,
            el("td", null, c.id),
            wrap("td", null, statusPill(c.state)),
            el("td", null, `${c.accepted || 0} / ${c.ringing || 0} / ${c.failed || 0}`),
          )))
        : el("p", { class: "muted" }, "No recent calls."),
    );
    grid.appendChild(callsCard);

    const roles = modelsRes.roles || [];
    const modelCard = wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, "AI Router Status")),
      roles.length
        ? buildTable(["Role", "Provider / Model", "Status"], roles.map((r) => {
            const ok = r.configured !== false && r.status !== "missing_key";
            return wrap("tr", null,
              el("td", null, r.role || r.name || "-"),
              el("td", null, `${r.provider || "-"} / ${r.model || "-"}`),
              wrap("td", null, statusPill(ok ? "ready" : "missing")),
            );
          }))
        : el("p", { class: "muted" }, "Model router offline or unconfigured."),
    );
    grid.appendChild(modelCard);
    root.appendChild(grid);

    const canvas = drawLocationPlot(locs);
    const locCard = wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, "Active Shared Locations")),
    );
    if (!canvas) {
      locCard.appendChild(el("p", { class: "muted" }, "No device is currently sharing location."));
    } else {
      const list = el("div", { class: "actions" });
      Object.entries(locs).forEach(([devId, f], idx) => {
        const rem = Math.max(0, Math.floor(((f.expires_utc || 0) - (ov.now || Date.now())) / 1000));
        list.appendChild(el("span", { class: "pill pill-green" }, `${idx + 1}: ${devId} (+/-${Math.round(f.accuracy_m || 0)}m, ${rem}s left)`));
      });
      locCard.append(canvas, list);
    }
    root.appendChild(locCard);
  }

  async function renderDevices(root) {
    const data = await api("GET", "/v1/devices");
    const devices = data.devices || [];

    const card = wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, `Connected Devices (${devices.length})`)),
    );
    if (!devices.length) {
      card.appendChild(el("p", { class: "muted" }, "No devices enrolled yet."));
      root.appendChild(card);
      return;
    }

    const rows = devices.map((d) => {
      const acts = el("td", { class: "actions" });
      acts.appendChild(el("button", {
        type: "button", class: "btn btn-outline btn-sm",
        onclick: () => { state.selectedDeviceId = d.device_id; loadCurrentTab(); },
      }, "Inspect"));
      if (d.mode !== "revoked") {
        acts.appendChild(el("button", {
          type: "button", class: "btn btn-outline btn-sm",
          onclick: async () => {
            try {
              await api("POST", `/v1/devices/${encodeURIComponent(d.device_id)}/commands`, { command: "refresh_telemetry", args: {} });
              setToast(`Refresh command queued for ${d.display_name || d.device_id}`);
            } catch (e) { setToast(e.message, true); }
          },
        }, "Sync"));
        acts.appendChild(el("button", {
          type: "button", class: "btn btn-danger btn-sm",
          onclick: async () => {
            const ok = await confirmAction("Revoke Device", `Revoke "${d.display_name || d.device_id}"? It will immediately lose access.`);
            if (!ok) return;
            try {
              await api("DELETE", `/v1/devices/${encodeURIComponent(d.device_id)}`);
              setToast(`Revoked ${d.device_id}`);
              if (state.selectedDeviceId === d.device_id) state.selectedDeviceId = "";
              loadCurrentTab();
            } catch (e) { setToast(e.message, true); }
          },
        }, "Revoke"));
      }
      return wrap("tr", null,
        wrap("td", null, el("strong", null, d.display_name || d.device_id), el("div", { class: "muted" }, d.device_id)),
        el("td", null, d.platform || "-"),
        wrap("td", null, statusPill(d.mode === "revoked" ? "revoked" : d.presence_status)),
        el("td", null, fmtAgo(d.last_seen_ago_ms)),
        acts,
      );
    });
    card.appendChild(buildTable(["Device", "Platform", "Status", "Last Seen", "Actions"], rows));
    root.appendChild(card);

    if (state.selectedDeviceId) {
      const [detail, cmdsRes] = await Promise.all([
        api("GET", `/v1/devices/${encodeURIComponent(state.selectedDeviceId)}/telemetry`).catch(() => null),
        api("GET", `/v1/devices/${encodeURIComponent(state.selectedDeviceId)}/commands`).catch(() => ({ commands: [] })),
      ]);
      const quick = el("div", { class: "actions" });
      for (const [cmd, lbl] of [
        ["refresh_telemetry", "Refresh Telemetry"],
        ["location_ping", "Ping Location"],
        ["ring_alert", "Ring Ping"],
        ["wake_word_on", "Wake ON"],
        ["wake_word_off", "Wake OFF"],
      ]) {
        quick.appendChild(el("button", {
          type: "button", class: "btn btn-outline btn-sm",
          onclick: async () => {
            try {
              await api("POST", `/v1/devices/${encodeURIComponent(state.selectedDeviceId)}/commands`, { command: cmd, args: {} });
              setToast(`Sent ${cmd} to ${state.selectedDeviceId}`);
              loadCurrentTab();
            } catch (e) { setToast(e.message, true); }
          },
        }, lbl));
      }
      const detCard = wrap("section", { class: "card" },
        wrap("div", { class: "card-header" }, el("h3", null, `Device Inspector / ${state.selectedDeviceId}`), quick),
      );
      const telemetry = (detail && detail.telemetry) || [];
      if (!telemetry.length) {
        detCard.appendChild(el("p", { class: "muted" }, "No telemetry reported yet."));
      } else {
        for (const t of telemetry) {
          const p = typeof t.payload === "string" ? t.payload : JSON.stringify(t.payload || {}, null, 2);
          detCard.appendChild(wrap("div", { class: "card" },
            el("strong", null, `${t.category} (granted: ${t.granted ? "yes" : "no"})`),
            el("pre", { class: "muted" }, p),
          ));
        }
      }
      const cmds = cmdsRes.commands || [];
      if (cmds.length) {
        detCard.appendChild(el("h3", null, "Recent Commands"));
        detCard.appendChild(buildTable(["ID", "Command", "Status"], cmds.slice(0, 12).map((c) => wrap("tr", null,
          el("td", null, c.id),
          el("td", null, c.command),
          wrap("td", null, statusPill(c.status)),
        ))));
      }
      root.appendChild(detCard);
    }
  }

  async function renderTasks(root) {
    const data = await api("GET", "/v1/tasks?limit=40");
    const tasks = data.tasks || [];

    const promptIn = el("input", { type: "text", required: true, placeholder: "e.g., Open Brave and check BeUnwrapd homepage" });
    const targetSel = wrap("select", null,
      el("option", { value: "desktop-linux" }, "Linux Laptop (desktop-linux)"),
      el("option", { value: "cloud-browser" }, "Cloud Browser"),
    );
    const form = wrap("form", { class: "form-row" },
      wrap("label", { class: "field" }, el("span", null, "Prompt"), promptIn),
      wrap("label", { class: "field" }, el("span", null, "Target"), targetSel),
      el("button", { type: "submit", class: "btn btn-primary" }, "Run Task"),
    );
    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      const prompt = promptIn.value.trim();
      if (!prompt) return;
      const target = targetSel.value;
      const op = target === "cloud-browser" ? "browser.vision_agent" : "desktop.control";
      try {
        await api("POST", "/v1/tasks", { target, operation: op, payload: { prompt } }, { "Idempotency-Key": "web-" + Date.now() });
        promptIn.value = "";
        setToast("Task dispatched cleanly.");
        loadCurrentTab();
      } catch (err) { setToast(err.message, true); }
    });
    root.appendChild(wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, "Dispatch New Task")),
      form,
    ));

    const listCard = wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, `Tasks (${tasks.length})`)),
    );
    if (!tasks.length) {
      listCard.appendChild(el("p", { class: "muted" }, "No tasks recorded."));
    } else {
      listCard.appendChild(buildTable(["Task", "Target / Operation", "State", "Actions"], tasks.map((t) => {
        const tid = t.task_id || t.id;
        const acts = el("td", { class: "actions" });
        if (String(t.operation || "").startsWith("browser.")) {
          acts.appendChild(el("button", {
            type: "button", class: "btn btn-outline btn-sm",
            onclick: () => { state.selectedTaskId = tid; loadCurrentTab(); },
          }, "Preview"));
        }
        if (!["succeeded", "cancelled", "failed", "expired"].includes(String(t.state || "").toLowerCase())) {
          acts.appendChild(el("button", {
            type: "button", class: "btn btn-danger btn-sm",
            onclick: async () => {
              try {
                await api("POST", `/v1/tasks/${encodeURIComponent(tid)}/cancel`, { reason: "admin_web_cancel" });
                setToast(`Cancelled ${tid}`);
                loadCurrentTab();
              } catch (err) { setToast(err.message, true); }
            },
          }, "Cancel"));
        }
        return wrap("tr", null,
          el("td", null, tid),
          el("td", null, `${t.target || "-"} / ${t.operation || "-"}`),
          wrap("td", null, statusPill(t.state)),
          acts,
        );
      })));
    }
    root.appendChild(listCard);

    if (state.selectedTaskId) {
      const [to, frame] = await Promise.all([
        api("GET", `/v1/tasks/${encodeURIComponent(state.selectedTaskId)}/takeover`).catch(() => null),
        api("GET", `/v1/tasks/${encodeURIComponent(state.selectedTaskId)}/takeover/frame`).catch(() => null),
      ]);
      const pActs = el("div", { class: "actions" });
      for (const act of ["pause", "resume", "stop"]) {
        pActs.appendChild(el("button", {
          type: "button", class: "btn btn-outline btn-sm",
          onclick: async () => {
            try {
              await api("POST", `/v1/tasks/${encodeURIComponent(state.selectedTaskId)}/takeover/${act}`, {});
              setToast(`Takeover ${act} sent`);
              loadCurrentTab();
            } catch (err) { setToast(err.message, true); }
          },
        }, act.toUpperCase()));
      }
      const pvCard = wrap("section", { class: "card" },
        wrap("div", { class: "card-header" }, el("h3", null, `Live Browser Takeover / ${state.selectedTaskId}`), pActs),
      );
      if (to) pvCard.appendChild(el("p", { class: "muted" }, `State: ${to.state || "-"} | URL: ${to.origin_url || "-"}`));
      const b64 = frame && (frame.jpeg_base64 || frame.frame_base64 || frame.data);
      if (b64) {
        pvCard.appendChild(el("img", { src: `data:image/jpeg;base64,${b64}`, alt: "Live browser frame", class: "browser-frame" }));
      } else {
        pvCard.appendChild(el("p", { class: "muted" }, "No live frame available yet."));
      }
      root.appendChild(pvCard);
    }
  }

  async function renderCalls(root) {
    const [callsRes, relaysRes] = await Promise.all([
      api("GET", "/v1/calls"),
      api("GET", "/v1/relays").catch(() => ({ relays: [] })),
    ]);

    const targetUser = wrap("select", null,
      el("option", { value: "ajaypratap" }, "Ajay (Admin)"),
      el("option", { value: "devkumar" }, "Dev Kumar"),
      el("option", { value: "akshaypratap" }, "Akshay"),
    );
    const reasonIn = el("input", { type: "text", required: true, placeholder: "Reason or question to ask on pickup" });
    const form = wrap("form", { class: "form-row" },
      wrap("label", { class: "field" }, el("span", null, "Recipient"), targetUser),
      wrap("label", { class: "field" }, el("span", null, "Message / Question"), reasonIn),
      el("button", { type: "submit", class: "btn btn-primary" }, "Ring Phone"),
    );
    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        await api("POST", "/v1/proactive/trigger", {
          target_username: targetUser.value,
          initiate_call: true,
          message: reasonIn.value.trim(),
          call_reason: reasonIn.value.trim(),
        });
        setToast(`Call invite dispatched to ${targetUser.value}`);
        reasonIn.value = "";
        loadCurrentTab();
      } catch (err) { setToast(err.message, true); }
    });
    root.appendChild(wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, "Place Outbound FRIDAY Call")),
      form,
    ));

    const calls = callsRes.calls || [];
    root.appendChild(wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, `Call History (${calls.length})`)),
      calls.length
        ? buildTable(["Call ID", "State", "Claimed By", "Reason"], calls.map((c) => wrap("tr", null,
            el("td", null, c.call_id),
            wrap("td", null, statusPill(c.state)),
            el("td", null, c.claimed_by || "-"),
            el("td", null, c.reason || "-"),
          )))
        : el("p", { class: "muted" }, "No calls recorded."),
    ));

    const relays = relaysRes.relays || [];
    root.appendChild(wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, `Relay Missions (${relays.length})`)),
      relays.length
        ? buildTable(["Target", "Question", "State", "Answer"], relays.map((r) => wrap("tr", null,
            el("td", null, r.target_name || r.target_owner),
            el("td", null, r.question_text || "-"),
            wrap("td", null, statusPill(r.state)),
            el("td", null, r.answer_text || "-"),
          )))
        : el("p", { class: "muted" }, "No relay questions logged."),
    ));
  }

  async function renderTeam(root) {
    const res = await api("GET", "/v1/users/scopes");
    const users = res.users || [];

    for (const u of users) {
      const working = Object.assign({}, u.scopes || {});
      const grid = el("div", { class: "toggle-grid" });
      for (const [key, label] of SCOPE_FIELDS) {
        const cb = el("input", { type: "checkbox", checked: Boolean(working[key]) });
        cb.addEventListener("change", () => { working[key] = cb.checked; });
        grid.appendChild(wrap("label", { class: "toggle-item" }, cb, el("span", null, label)));
      }
      root.appendChild(wrap("section", { class: "card" },
        wrap("div", { class: "card-header" },
          wrap("div", null, el("h3", null, `${u.display_name || u.username} (${u.username})`), el("small", { class: "muted" }, u.owner)),
          statusPill(u.role),
        ),
        grid,
        wrap("div", { class: "actions" }, el("button", {
          type: "button", class: "btn btn-primary btn-sm",
          onclick: async () => {
            try {
              await api("PUT", "/v1/users/scopes", { username: u.username, scopes: working });
              setToast(`Updated permissions for ${u.username}`);
            } catch (err) { setToast(err.message, true); }
          },
        }, "Save Permissions")),
      ));
    }

    const nameIn = el("input", { type: "text", required: true, placeholder: "e.g., Office Laptop" });
    const outBox = el("p", { class: "muted" }, "");
    const form = wrap("form", { class: "form-row" },
      wrap("label", { class: "field" }, el("span", null, "Device Name"), nameIn),
      el("button", { type: "submit", class: "btn btn-outline" }, "Generate Challenge"),
    );
    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        const p = await api("POST", "/v1/pairings", { device_name: nameIn.value.trim() });
        outBox.textContent = `Pairing ID: ${p.pairing_id || p.id || "-"} | Challenge: ${p.challenge || "-"} | Short code: ${p.short_code || "-"}`;
        setToast("Pairing challenge created.");
      } catch (err) { setToast(err.message, true); }
    });
    root.appendChild(wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, "Create Device Pairing Challenge")),
      form,
      outBox,
    ));
  }

  async function renderMemory(root) {
    const [memRes, remRes] = await Promise.all([
      api("GET", "/v1/memory"),
      api("GET", "/v1/reminders").catch(() => ({ reminders: [] })),
    ]);

    const factIn = el("input", { type: "text", required: true, placeholder: "Fact or preference to remember" });
    const projIn = el("input", { type: "text", value: "personal", placeholder: "project" });
    const form = wrap("form", { class: "form-row" },
      wrap("label", { class: "field" }, el("span", null, "Fact"), factIn),
      wrap("label", { class: "field" }, el("span", null, "Project"), projIn),
      el("button", { type: "submit", class: "btn btn-primary" }, "Save"),
    );
    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        await api("POST", "/v1/memory", {
          record_type: "fact",
          project: projIn.value.trim() || "personal",
          sensitivity: "shared",
          content_text: factIn.value.trim(),
          source_ref: "admin-web",
        });
        factIn.value = "";
        setToast("Memory saved.");
        loadCurrentTab();
      } catch (err) { setToast(err.message, true); }
    });
    root.appendChild(wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, "Add Memory Fact")),
      form,
    ));

    const hits = memRes.hits || memRes.records || [];
    root.appendChild(wrap("section", { class: "card" },
      wrap("div", { class: "card-header" },
        el("h3", null, `Memory (${hits.length})`),
        el("button", {
          type: "button", class: "btn btn-outline btn-sm",
          onclick: async () => {
            try {
              const exported = await api("GET", "/v1/memory/export");
              const blob = new Blob([JSON.stringify(exported, null, 2)], { type: "application/json" });
              const url = URL.createObjectURL(blob);
              const a = el("a", { href: url, download: "friday-memory-export.json" });
              document.body.appendChild(a);
              a.click();
              a.remove();
              URL.revokeObjectURL(url);
              setToast("Memory export downloaded.");
            } catch (err) { setToast(err.message, true); }
          },
        }, "Export JSON"),
      ),
      hits.length
        ? buildTable(["Project", "Content", "Actions"], hits.map((m) => {
            const mid = m.memory_id || m.id;
            return wrap("tr", null,
              el("td", null, m.project || "-"),
              el("td", null, m.content_text || "-"),
              wrap("td", null, el("button", {
                type: "button", class: "btn btn-danger btn-sm",
                onclick: async () => {
                  const ok = await confirmAction("Delete Memory", "Remove this saved memory entry?");
                  if (!ok) return;
                  try {
                    await api("DELETE", `/v1/memory/${encodeURIComponent(mid)}`);
                    setToast("Memory deleted.");
                    loadCurrentTab();
                  } catch (err) { setToast(err.message, true); }
                },
              }, "Delete")),
            );
          }))
        : el("p", { class: "muted" }, "No memory facts stored."),
    ));

    const reminders = remRes.reminders || [];
    root.appendChild(wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, `Reminders (${reminders.length})`)),
      reminders.length
        ? buildTable(["Title", "Local Time", "State"], reminders.map((r) => wrap("tr", null,
            el("td", null, r.title || r.message_text || "-"),
            el("td", null, r.local_time || fmtTime(r.due_utc)),
            wrap("td", null, statusPill(r.state)),
          )))
        : el("p", { class: "muted" }, "No active reminders."),
    ));
  }

  async function renderOta(root) {
    const [adminApk, teamApk, runtime] = await Promise.all([
      api("GET", "/v1/updates/apk/latest?flavor=admin").catch(() => ({ available: false })),
      api("GET", "/v1/updates/apk/latest?flavor=teammate").catch(() => ({ available: false })),
      api("GET", "/v1/updates/runtime").catch(() => ({})),
    ]);

    root.appendChild(wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, "Android OTA Releases")),
      buildTable(["Flavor", "Available", "Version", "Notes"], [
        ["Admin (com.ajay.friday)", adminApk],
        ["Team (com.ajay.friday.teammate)", teamApk],
      ].map(([label, info]) => wrap("tr", null,
        el("td", null, label),
        wrap("td", null, statusPill(info.available ? "ready" : "none")),
        el("td", null, info.available ? `v${info.version_name} (code ${info.version_code})` : "-"),
        el("td", null, info.release_notes || "-"),
      ))),
    ));

    // Runtime Greeting & Banner Editor
    const greetIn = el("input", { type: "text", value: runtime.assistant_greeting || "How can I help you?" });
    const teamGreetIn = el("input", { type: "text", value: runtime.teammate_greeting || "" });
    const bannerIn = el("input", { type: "text", value: runtime.banner_text || "", placeholder: "Optional broadcast banner" });
    const rtForm = wrap("form", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, "Runtime Config & Greetings")),
      wrap("label", { class: "field" }, el("span", null, "Admin Greeting"), greetIn),
      wrap("label", { class: "field" }, el("span", null, "Teammate Greeting"), teamGreetIn),
      wrap("label", { class: "field" }, el("span", null, "Global Banner Text"), bannerIn),
      wrap("div", { class: "actions" }, el("button", { type: "submit", class: "btn btn-primary btn-sm" }, "Publish Runtime Update")),
    );
    rtForm.addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        await api("PUT", "/v1/updates/runtime", {
          assistant_greeting: greetIn.value.trim(),
          teammate_greeting: teamGreetIn.value.trim(),
          banner_text: bannerIn.value.trim(),
        });
        setToast("Runtime configuration published to all connected apps.");
      } catch (err) { setToast(err.message, true); }
    });
    root.appendChild(rtForm);

    // Super Admin System Controls
    const ctrlRow = wrap("div", { class: "actions" },
      el("button", {
        type: "button", class: "btn btn-outline btn-sm",
        onclick: async () => {
          try {
            await api("POST", "/v1/reminders/process", {});
            setToast("Due reminders processed.");
          } catch (err) { setToast(err.message, true); }
        },
      }, "Process Due Reminders"),
      el("button", {
        type: "button", class: "btn btn-outline btn-sm",
        onclick: async () => {
          try {
            await api("POST", "/v1/proactive/tick", {});
            setToast("Proactive daemon tick executed.");
          } catch (err) { setToast(err.message, true); }
        },
      }, "Run Proactive Tick"),
      el("button", {
        type: "button", class: "btn btn-danger btn-sm",
        onclick: async () => {
          const ok = await confirmAction("Wipe All Chats", "Erase all chats, call transcripts, and relay history? Accounts and enrolled devices stay intact.");
          if (!ok) return;
          try {
            await api("DELETE", "/v1/chats/wipe");
            setToast("All chat history wiped cleanly.");
          } catch (err) { setToast(err.message, true); }
        },
      }, "Wipe All Chats"),
    );
    root.appendChild(wrap("section", { class: "card" },
      wrap("div", { class: "card-header" }, el("h3", null, "Super Admin Controls")),
      el("p", { class: "muted" }, "Global operations enforced strictly by Admin authentication."),
      ctrlRow,
    ));
  }

  async function loadCurrentTab() {
    if (!state.session) return;
    const root = document.getElementById("content");
    setSyncPill("Syncing...", "pill-amber");
    try {
      const next = el("div", { class: "content-stack" });
      if (state.tab === "overview") await renderOverview(next);
      else if (state.tab === "devices") await renderDevices(next);
      else if (state.tab === "tasks") await renderTasks(next);
      else if (state.tab === "calls") await renderCalls(next);
      else if (state.tab === "team") await renderTeam(next);
      else if (state.tab === "memory") await renderMemory(next);
      else if (state.tab === "ota") await renderOta(next);
      root.replaceChildren(next);
      setSyncPill("Live", "pill-green");
    } catch (err) {
      setSyncPill("Offline", "pill-red");
      setToast(err.message || "Request failed", true);
    }
  }

  function startPolling() {
    stopPolling();
    state.pollTimer = setInterval(() => {
      if (!document.hidden && state.session) loadCurrentTab();
    }, 10000);
  }

  function stopPolling() {
    if (state.pollTimer) {
      clearInterval(state.pollTimer);
      state.pollTimer = null;
    }
  }

  function enterApp() {
    document.getElementById("login-view").hidden = true;
    document.getElementById("app-shell").hidden = false;
    document.getElementById("acct-name").textContent = state.session.display_name || state.session.username;
    document.getElementById("acct-user").textContent = `${state.session.username} | ADMIN`;
    renderNav();
    loadCurrentTab();
    startPolling();
  }

  document.getElementById("login-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const errEl = document.getElementById("login-error");
    errEl.hidden = true;
    const btn = document.getElementById("login-submit");
    btn.disabled = true;
    try {
      const username = document.getElementById("login-user").value.trim();
      const password = document.getElementById("login-pass").value;
      const res = await api("POST", "/v1/auth/login", { username, password });
      if (res.role !== "admin") {
        throw new Error("Admin account required. Teammate logins cannot access this console.");
      }
      saveSession({
        username: res.username,
        display_name: res.display_name,
        owner: res.owner,
        role: res.role,
        access_token: res.access_token,
      });
      document.getElementById("login-pass").value = "";
      enterApp();
    } catch (err) {
      errEl.textContent = err.message || "Sign in failed.";
      errEl.hidden = false;
    } finally {
      btn.disabled = false;
    }
  });

  document.getElementById("btn-logout").addEventListener("click", () => logout(""));
  document.getElementById("btn-refresh").addEventListener("click", () => loadCurrentTab());
  document.getElementById("btn-menu").addEventListener("click", () => {
    document.getElementById("sidebar").classList.toggle("open");
  });
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && state.session) loadCurrentTab();
  });

  if (state.session) enterApp();
})();
