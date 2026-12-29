// Circula Static Site & Interactive WASM Verifier UI.
// Zero inline scripts, zero innerHTML with dynamic data (always textContent / createElement).

import { verifyCheckpointQuorum } from "./quorum.js";
import { SAMPLES } from "./samples.js";
import {
  classifyOpResult,
  parseJsonObjectField,
  validateCanonicalInt64,
} from "./status.js";
import { evalCircula, loadCirculaWasm } from "./wasm-loader.js";

const THEME_KEY = "circula-site-theme";

function readStoredTheme() {
  try {
    const value = window.localStorage.getItem(THEME_KEY);
    return value === "dark" || value === "light" ? value : null;
  } catch {
    return null;
  }
}

function saveTheme(theme) {
  try {
    window.localStorage.setItem(THEME_KEY, theme);
  } catch {
    // Ignore storage restrictions.
  }
}

function effectiveTheme() {
  const attr = document.documentElement.getAttribute("data-theme");
  if (attr === "dark" || attr === "light") {
    return attr;
  }
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

function applyTheme(theme) {
  const toggleBtn = document.getElementById("theme-toggle");
  const toggleLabel = document.getElementById("theme-toggle-label");
  document.documentElement.setAttribute("data-theme", theme);
  if (toggleBtn) {
    toggleBtn.setAttribute("aria-pressed", String(theme === "dark"));
    toggleBtn.setAttribute(
      "aria-label",
      theme === "dark" ? "Switch to light theme" : "Switch to dark theme"
    );
  }
  if (toggleLabel) {
    toggleLabel.textContent = theme === "dark" ? "Light mode" : "Dark mode";
  }
}

function initTheme() {
  const stored = readStoredTheme();
  applyTheme(stored || effectiveTheme());

  const toggleBtn = document.getElementById("theme-toggle");
  if (toggleBtn) {
    toggleBtn.addEventListener("click", () => {
      const next = effectiveTheme() === "dark" ? "light" : "dark";
      saveTheme(next);
      applyTheme(next);
    });
  }
}

function initTabs() {
  const tabs = Array.from(document.querySelectorAll('[role="tab"]'));
  const panels = Array.from(document.querySelectorAll('[role="tabpanel"]'));

  function activateTab(tab, focusTab) {
    const targetId = tab.getAttribute("aria-controls");
    for (const t of tabs) {
      const isSelected = t === tab;
      t.setAttribute("aria-selected", String(isSelected));
      t.tabIndex = isSelected ? 0 : -1;
    }
    for (const p of panels) {
      p.hidden = p.id !== targetId;
    }
    if (focusTab) {
      tab.focus();
    }
  }

  for (let i = 0; i < tabs.length; i += 1) {
    const tab = tabs[i];
    tab.addEventListener("click", () => activateTab(tab, false));
    tab.addEventListener("keydown", (ev) => {
      let nextIndex = -1;
      if (ev.key === "ArrowRight") {
        nextIndex = (i + 1) % tabs.length;
      } else if (ev.key === "ArrowLeft") {
        nextIndex = (i - 1 + tabs.length) % tabs.length;
      } else if (ev.key === "Home") {
        nextIndex = 0;
      } else if (ev.key === "End") {
        nextIndex = tabs.length - 1;
      }
      if (nextIndex !== -1) {
        ev.preventDefault();
        activateTab(tabs[nextIndex], true);
      }
    });
  }
}

function clearElement(el) {
  while (el.firstChild) {
    el.removeChild(el.firstChild);
  }
}

function renderResult(container, { tone, ok, label, data }) {
  clearElement(container);
  container.classList.remove("result-ok", "result-warn", "result-err");
  const resolvedTone = tone || (ok ? "ok" : "error");
  if (resolvedTone === "ok") {
    container.classList.add("result-ok");
  } else if (resolvedTone === "warn") {
    container.classList.add("result-warn");
  } else {
    container.classList.add("result-err");
  }

  const meta = document.createElement("div");
  meta.className = "result-meta";

  const statusSpan = document.createElement("span");
  statusSpan.textContent =
    label || (resolvedTone === "ok" ? "OK" : resolvedTone === "warn" ? "Warning" : "Error");
  meta.appendChild(statusSpan);

  const pre = document.createElement("pre");
  pre.className = "result-pre";
  pre.textContent = typeof data === "string" ? data : JSON.stringify(data, null, 2);

  container.appendChild(meta);
  container.appendChild(pre);
}

function resetResultBox(container, placeholderText) {
  if (!container) {
    return;
  }
  clearElement(container);
  container.classList.remove("result-ok", "result-warn", "result-err");
  const p = document.createElement("p");
  p.className = "result-placeholder";
  p.textContent = placeholderText || "Cleared. Load a sample or enter input and submit.";
  container.appendChild(p);
}

function renderClientError(container, message) {
  renderResult(container, {
    tone: "error",
    label: "Input / Runtime Error",
    data: { ok: false, error: { message } },
  });
}

function parseJsonField(raw, fieldName) {
  const trimmed = raw.trim();
  if (!trimmed) {
    throw new Error(`${fieldName} must not be empty.`);
  }
  try {
    return JSON.parse(trimmed);
  } catch (err) {
    throw new Error(`Invalid JSON in ${fieldName}: ${err.message}`);
  }
}

async function runOp(container, requestObj, defaultOkLabel) {
  try {
    const resp = await evalCircula(requestObj);
    const classified = classifyOpResult(requestObj.op, resp, defaultOkLabel);
    renderResult(container, {
      tone: classified.tone,
      label: classified.label,
      data: resp,
    });
  } catch (err) {
    renderClientError(container, err instanceof Error ? err.message : String(err));
  }
}

function setStatusPill(state, text, detail) {
  const pill = document.getElementById("wasm-status-pill");
  const pillText = document.getElementById("wasm-status-text");
  const banner = document.getElementById("wasm-error-banner");
  const detailEl = document.getElementById("wasm-error-detail");

  if (pill) {
    pill.classList.remove("status-loading", "status-ready", "status-error");
    pill.classList.add(
      state === "ready" ? "status-ready" : state === "error" ? "status-error" : "status-loading"
    );
  }
  if (pillText) {
    pillText.textContent = text;
  }
  if (banner && detailEl) {
    if (state === "error" && detail) {
      detailEl.textContent = ` ${detail} Run the Pages build step to copy circula_wasm.wasm into site/pkg/circula_wasm.wasm.`;
      banner.hidden = false;
    } else {
      banner.hidden = true;
      detailEl.textContent = "";
    }
  }
}

function setVal(id, value) {
  const el = document.getElementById(id);
  if (el) {
    el.value = value;
  }
}

function loadSampleByName(name) {
  switch (name) {
    case "parse_amount":
      setVal("parse-text", SAMPLES.parse_amount.text);
      setVal("parse-decimals", SAMPLES.parse_amount.decimals);
      break;
    case "format_amount":
      setVal("format-amount", SAMPLES.format_amount.amount);
      setVal("format-decimals", SAMPLES.format_amount.decimals);
      break;
    case "add_bounded":
      setVal("bounded-balance", SAMPLES.add_bounded.balance);
      setVal("bounded-delta", SAMPLES.add_bounded.delta);
      break;
    case "sum_saturating":
      setVal("sum-values-json", JSON.stringify(SAMPLES.sum_saturating.values, null, 2));
      break;
    case "next_tx_status":
      setVal("tx-from", SAMPLES.next_tx_status.from);
      setVal("tx-command", SAMPLES.next_tx_status.command);
      break;
    case "next_dispute_status":
      setVal("dispute-from", SAMPLES.next_dispute_status.from);
      setVal("dispute-command", SAMPLES.next_dispute_status.command);
      break;
    case "check_member_transition":
      setVal("member-from", SAMPLES.check_member_transition.from);
      setVal("member-to", SAMPLES.check_member_transition.to);
      break;
    case "evaluate_capacity":
      setVal("capacity-json", JSON.stringify(SAMPLES.evaluate_capacity, null, 2));
      break;
    case "dual_control_preflight":
      setVal("dual-control-json", JSON.stringify(SAMPLES.dual_control_preflight, null, 2));
      break;
    case "dispute_preflight":
      setVal("dispute-preflight-json", JSON.stringify(SAMPLES.dispute_preflight, null, 2));
      break;
    case "export_preflight":
      setVal("export-preflight-json", JSON.stringify(SAMPLES.export_preflight, null, 2));
      break;
    case "network_access_preflight":
      setVal("network-access-json", JSON.stringify(SAMPLES.network_access_preflight, null, 2));
      break;
    case "audit_hash":
      setVal("audit-event-json", JSON.stringify(SAMPLES.audit_hash, null, 2));
      break;
    case "verify_audit_chain":
      setVal("audit-chain-json", JSON.stringify(SAMPLES.verify_audit_chain, null, 2));
      break;
    case "verify_manifest_v2":
      setVal("manifest-json", JSON.stringify(SAMPLES.verify_manifest_v2.manifest, null, 2));
      setVal("manifest-key-mode", SAMPLES.verify_manifest_v2.mode);
      setVal("manifest-key", SAMPLES.verify_manifest_v2.key);
      break;
    case "verify_checkpoint_ed25519":
      setVal("cp-pubkey-hex", SAMPLES.verify_checkpoint_ed25519.public_key_hex);
      setVal("cp-expected-signer", SAMPLES.verify_checkpoint_ed25519.expected_signer_id);
      setVal("cp-json", JSON.stringify(SAMPLES.verify_checkpoint_ed25519.checkpoint, null, 2));
      break;
    case "verify_checkpoint_quorum":
      setVal("quorum-threshold", String(SAMPLES.verify_checkpoint_quorum.threshold));
      setVal(
        "quorum-trusted-json",
        JSON.stringify(SAMPLES.verify_checkpoint_quorum.trusted_signers, null, 2)
      );
      setVal(
        "quorum-checkpoint-json",
        JSON.stringify(SAMPLES.verify_checkpoint_quorum.checkpoint, null, 2)
      );
      break;
    case "inspect_circbk1_header":
      setVal("circbk1-hex", SAMPLES.inspect_circbk1_header.header_hex);
      break;
    case "verify_anchor_v2":
      setVal("anchor-json", JSON.stringify(SAMPLES.verify_anchor_v2.anchor, null, 2));
      setVal("anchor-key-hex", SAMPLES.verify_anchor_v2.key_hex);
      break;
    case "controller_step":
      setVal("controller-json", JSON.stringify(SAMPLES.controller_step, null, 2));
      break;
    case "calculate_reward":
      setVal("reward-json", JSON.stringify(SAMPLES.calculate_reward, null, 2));
      break;
    case "score_activity":
      setVal("activity-json", JSON.stringify(SAMPLES.score_activity, null, 2));
      break;
    default:
      break;
  }
}

function clearFormById(formId) {
  const form = document.getElementById(formId);
  if (!form) {
    return;
  }
  for (const field of form.querySelectorAll("input, textarea, select")) {
    if (field.tagName === "SELECT") {
      field.selectedIndex = 0;
    } else {
      field.value = "";
    }
  }
  const out = form.querySelector(".result-box");
  resetResultBox(out);
}

function wireSampleAndClearButtons() {
  for (const btn of document.querySelectorAll("[data-sample]")) {
    btn.addEventListener("click", () => {
      const sampleName = btn.getAttribute("data-sample");
      if (sampleName) {
        loadSampleByName(sampleName);
      }
    });
  }
  for (const btn of document.querySelectorAll("[data-clear]")) {
    btn.addEventListener("click", () => {
      const formId = btn.getAttribute("data-clear");
      if (formId) {
        clearFormById(formId);
      }
    });
  }
}

function parseDecimalsField(raw) {
  const trimmed = raw.trim();
  if (!trimmed) {
    throw new Error("Decimals must not be empty (expected integer 0–4).");
  }
  const value = Number(trimmed);
  if (!Number.isInteger(value) || value < 0 || value > 4) {
    throw new Error("Decimals must be an integer between 0 and 4.");
  }
  return value;
}

function requireCanonicalInt64(raw, fieldName) {
  const check = validateCanonicalInt64(raw, fieldName);
  if (!check.valid) {
    throw new Error(check.message);
  }
  return check.value;
}

function wireForms() {
  // 1a. parse_amount
  document.getElementById("form-parse-amount")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-parse-amount");
    try {
      const text = document.getElementById("parse-text").value;
      const decimals = parseDecimalsField(document.getElementById("parse-decimals").value);
      await runOp(out, { op: "parse_amount", text, decimals }, "Parsed");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 1b. format_amount (with D13 canonical minor-unit integer validation)
  document.getElementById("form-format-amount")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-format-amount");
    try {
      const amount = requireCanonicalInt64(
        document.getElementById("format-amount").value,
        "amount"
      );
      const decimals = parseDecimalsField(document.getElementById("format-decimals").value);
      await runOp(out, { op: "format_amount", amount, decimals }, "Formatted");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 1c. add_bounded
  document.getElementById("form-add-bounded")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-add-bounded");
    try {
      const balance = requireCanonicalInt64(
        document.getElementById("bounded-balance").value,
        "balance"
      );
      const delta = requireCanonicalInt64(
        document.getElementById("bounded-delta").value,
        "delta"
      );
      await runOp(out, { op: "add_bounded", balance, delta }, "Within Bounds");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 1d. sum_saturating
  document.getElementById("form-sum-saturating")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-sum-saturating");
    try {
      const values = parseJsonField(
        document.getElementById("sum-values-json").value,
        "values JSON array"
      );
      if (!Array.isArray(values)) {
        throw new Error("values must be a JSON array of canonical signed 64-bit integer strings.");
      }
      const checked = values.map((item, idx) =>
        typeof item === "string"
          ? requireCanonicalInt64(item, `values[${idx}]`)
          : item
      );
      await runOp(out, { op: "sum_saturating", values: checked }, "Summed");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 2a. next_tx_status
  document.getElementById("form-next-tx-status")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-next-tx-status");
    const from = document.getElementById("tx-from").value;
    const command = document.getElementById("tx-command").value;
    await runOp(out, { op: "next_tx_status", from, command }, "Transition Allowed");
  });

  // 2b. next_dispute_status
  document.getElementById("form-next-dispute-status")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-next-dispute-status");
    const from = document.getElementById("dispute-from").value;
    const command = document.getElementById("dispute-command").value;
    await runOp(out, { op: "next_dispute_status", from, command }, "Transition Allowed");
  });

  // 2c. check_member_transition
  document.getElementById("form-member-transition")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-member-transition");
    const from = document.getElementById("member-from").value;
    const to = document.getElementById("member-to").value;
    await runOp(out, { op: "check_member_transition", from, to }, "Transition Allowed");
  });

  // 2d. evaluate_capacity
  document.getElementById("form-evaluate-capacity")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-evaluate-capacity");
    try {
      const req = parseJsonObjectField(
        document.getElementById("capacity-json").value,
        "capacity profile JSON",
        "evaluate_capacity"
      );
      await runOp(out, req, "Capacity Allowed");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 3a. dual_control_preflight
  document.getElementById("form-dual-control")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-dual-control");
    try {
      const req = parseJsonObjectField(
        document.getElementById("dual-control-json").value,
        "dual-control JSON",
        "dual_control_preflight"
      );
      await runOp(out, req, "Dual Control: Pass");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 3b. dispute_preflight
  document.getElementById("form-dispute-preflight")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-dispute-preflight");
    try {
      const req = parseJsonObjectField(
        document.getElementById("dispute-preflight-json").value,
        "dispute preflight JSON",
        "dispute_preflight"
      );
      await runOp(out, req, "Dispute Decision Allowed");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 3c. export_preflight
  document.getElementById("form-export-preflight")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-export-preflight");
    try {
      const req = parseJsonObjectField(
        document.getElementById("export-preflight-json").value,
        "export preflight JSON",
        "export_preflight"
      );
      await runOp(out, req, "Export Allowed");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 3d. network_access_preflight
  document.getElementById("form-network-access")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-network-access");
    try {
      const req = parseJsonObjectField(
        document.getElementById("network-access-json").value,
        "network access preflight JSON",
        "network_access_preflight"
      );
      await runOp(out, req, "Access Permitted");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 4a. audit_hash
  document.getElementById("form-audit-hash")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-audit-hash");
    try {
      const event = parseJsonObjectField(
        document.getElementById("audit-event-json").value,
        "audit event JSON"
      );
      await runOp(out, { op: "audit_hash", event }, "Hash Computed");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 4b. verify_audit_chain
  document.getElementById("form-verify-chain")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-verify-chain");
    try {
      const payload = parseJsonObjectField(
        document.getElementById("audit-chain-json").value,
        "audit chain JSON"
      );
      const req = { op: "verify_audit_chain", events: payload.events };
      if (payload.head !== undefined && payload.head !== null) {
        req.head = payload.head;
      }
      await runOp(out, req, "Audit Chain Verified");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 5. verify_manifest_v2
  document.getElementById("form-manifest-v2")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-manifest-v2");
    try {
      const manifest = parseJsonObjectField(
        document.getElementById("manifest-json").value,
        "manifest JSON"
      );
      const mode = document.getElementById("manifest-key-mode").value;
      const key = document.getElementById("manifest-key").value;
      const req = { op: "verify_manifest_v2", manifest };
      if (mode === "key_hex") {
        req.key_hex = key.trim();
      } else {
        req.key_utf8 = key;
      }
      await runOp(out, req, "Manifest Authenticated (HMAC-v2)");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 6a. verify_checkpoint_ed25519
  document.getElementById("form-checkpoint")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-checkpoint");
    try {
      const public_key_hex = document.getElementById("cp-pubkey-hex").value.trim();
      const expectedSigner = document.getElementById("cp-expected-signer").value.trim();
      const checkpoint = parseJsonObjectField(
        document.getElementById("cp-json").value,
        "checkpoint JSON"
      );
      const req = { op: "verify_checkpoint_ed25519", public_key_hex, checkpoint };
      if (expectedSigner) {
        req.expected_signer_id = expectedSigner;
      }
      await runOp(out, req, "Signature Verified");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 6b. M-of-N Quorum Checkpoint (composed over verify_checkpoint_ed25519)
  document.getElementById("form-checkpoint-quorum")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-checkpoint-quorum");
    try {
      const thresholdRaw = document.getElementById("quorum-threshold").value.trim();
      if (!thresholdRaw) {
        throw new Error("Quorum threshold must not be empty.");
      }
      const threshold = Number(thresholdRaw);
      const trusted_signers = parseJsonField(
        document.getElementById("quorum-trusted-json").value,
        "trusted signers JSON"
      );
      const checkpoint = parseJsonObjectField(
        document.getElementById("quorum-checkpoint-json").value,
        "quorum checkpoint JSON"
      );
      const resp = await verifyCheckpointQuorum(
        { trusted_signers, threshold, checkpoint },
        evalCircula
      );
      const classified = classifyOpResult("verify_checkpoint_quorum", resp, "Quorum Verified");
      renderResult(out, {
        tone: classified.tone,
        label: classified.label,
        data: resp,
      });
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 7a. inspect_circbk1_header
  document.getElementById("form-circbk1")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-circbk1");
    const header_hex = document.getElementById("circbk1-hex").value.trim();
    await runOp(out, { op: "inspect_circbk1_header", header_hex }, "Header Parsed");
  });

  // 7b. verify_anchor_v2 (strict honest auth_status classification)
  document.getElementById("form-anchor-v2")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-anchor-v2");
    try {
      const anchor = document.getElementById("anchor-json").value.trim();
      if (!anchor) {
        throw new Error("audit anchor JSON must not be empty.");
      }
      const keyHex = document.getElementById("anchor-key-hex").value.trim();
      const req = { op: "verify_anchor_v2", anchor };
      if (keyHex) {
        req.key_hex = keyHex;
      }
      await runOp(out, req);
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 8a. controller_step (Pure / Unwired)
  document.getElementById("form-controller")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-controller");
    try {
      const body = parseJsonObjectField(
        document.getElementById("controller-json").value,
        "controller JSON",
        "controller_step"
      );
      const req = {
        op: "controller_step",
        policy: body.policy,
        prior: body.prior,
        snapshot: body.snapshot,
      };
      await runOp(out, req, "Step Evaluated (Pure / Unwired)");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 8b. calculate_reward (Pure / Unwired)
  document.getElementById("form-calculate-reward")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-calculate-reward");
    try {
      const req = parseJsonObjectField(
        document.getElementById("reward-json").value,
        "reward JSON",
        "calculate_reward"
      );
      await runOp(out, req, "Reward Calculated (Pure / Unwired)");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 8c. score_activity (Pure / Unwired)
  document.getElementById("form-score-activity")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-score-activity");
    try {
      const req = parseJsonObjectField(
        document.getElementById("activity-json").value,
        "activity JSON",
        "score_activity"
      );
      await runOp(out, req, "Activity Scored (Pure / Unwired)");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });
}

function preloadDefaultSamples() {
  for (const key of Object.keys(SAMPLES)) {
    loadSampleByName(key);
  }
}

async function boot() {
  initTheme();
  initTabs();
  wireSampleAndClearButtons();
  wireForms();
  preloadDefaultSamples();

  try {
    await loadCirculaWasm();
    setStatusPill("ready", "WASM ready", "");
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    setStatusPill("error", "WASM unavailable", message);
  }
}

boot();
