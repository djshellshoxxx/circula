// Circula Static Site & Interactive WASM Verifier UI.
// Zero inline scripts, zero innerHTML with dynamic data (always textContent / createElement).

import { evalCircula, loadCirculaWasm } from "./wasm-loader.js";

const THEME_KEY = "circula-site-theme";

// Deterministic public sample vectors matching sdk/rust/crates/circula-wasm/tests/wasm_node_smoke.mjs
// and cmd/circula/auditanchor.go / cmd/circula/backupcrypt.go.
const SAMPLE_MANIFEST_KEY = ["manifest", "version", "regression", "key", "0123456789"].join("-");

const SAMPLES = {
  parse_amount: {
    text: "25.50",
    decimals: "2",
  },
  format_amount: {
    amount: "-9223372036854775808",
    decimals: "4",
  },
  audit_hash: {
    prev_hash: "previous-hash",
    id: "event-legacy",
    network_id: "network-legacy",
    seq: 17,
    occurred_at_unix_ms: 1700000000123,
    actor_type: "network_administrator",
    actor_id: "member-admin",
    action: "transaction.completed",
    target_type: "transaction",
    target_id: "transaction-legacy",
    request_id: "request-legacy",
    idem_ref: "idem-legacy",
    summary_before: '{"status":"proposed"}',
    summary_after: '{"amount":2500,"status":"completed"}',
    reason: "fixed audit fixture",
    subject_ids: ["member-z", "member-a"],
  },
  verify_audit_chain: {
    events: [
      {
        prev_hash: "",
        id: "aud-001",
        network_id: "net-1",
        seq: 1,
        occurred_at_unix_ms: 1700000001000,
        actor_type: "network_administrator",
        actor_id: "mem-admin",
        action: "network.created",
        target_type: "network",
        target_id: "net-1",
        request_id: "req-001",
        idem_ref: "",
        summary_before: "",
        summary_after: '{"status":"setup"}',
        reason: "initial network setup",
        subject_ids: ["mem-admin"],
        hash: "39abfbcb54ec10c2dde61f0b41228ed367053efde0187230a74ca20d05627d5e",
      },
    ],
    head: {
      seq: 1,
      hash: "39abfbcb54ec10c2dde61f0b41228ed367053efde0187230a74ca20d05627d5e",
    },
  },
  verify_manifest_v2: {
    mode: "key_utf8",
    key: SAMPLE_MANIFEST_KEY,
    manifest: {
      format: 1,
      created_at: "2026-01-02T03:04:05Z",
      reason: "manual",
      app_version: "v1.0",
      schema_version: 23,
      file: "renamed-backup.db",
      bytes: 123,
      sha256: "abcdef",
      integrity_check: "ok",
      ledger_verification: {
        status: "ok",
        networks: 2,
        failing_networks: 0,
        platform_audit: "ok",
      },
      encrypted: true,
      cipher: "AES-256-GCM",
      plaintext_bytes: 100,
      plaintext_sha256: "012345",
      hmac_version: 2,
      hmac_sha256: "d9d85c5b6ef8313a065dac0eb0e75022b15e1123dad6cf8a57e7652a378b2463",
    },
  },
  verify_checkpoint_ed25519: {
    public_key_hex: "2152f8d19b791d24453242e15f2eab6cb7cffa7b6a5ed30097960e069881db12",
    expected_signer_id: "operator-alpha",
    checkpoint: {
      payload: {
        network_id: "net-1",
        audit_seq: 42,
        audit_hash: "39abfbcb54ec10c2dde61f0b41228ed367053efde0187230a74ca20d05627d5e",
        ledger_seq: 100,
        backup_seq: 7,
        created_at_ms: 1765954595000,
      },
      signer_id: "operator-alpha",
      signature_hex:
        "ce5bb489e1f3cdf08854ddd0e784f20c864d0e74877c557901526b37ec8c5545ba452f1fd36ffeb6aea1b42f20e97c972cc7514e50be2ca0b833f4480a5d490d",
    },
  },
  controller_step: {
    policy: {
      version: "1",
      tuning: {
        step_cap_bp: 500,
        deadband_bp: 200,
        alpha_num: 2,
        alpha_den: 15,
        min_windows: 1,
        min_cohort: 20,
      },
      categories: [
        {
          id: "participation",
          target_bp: 7000,
          direction: 1,
          gain_bp: 2000,
          lower_bp: 5000,
          upper_bp: 20000,
          guardrails: ["budget", "disputes"],
        },
      ],
    },
    prior: {
      policy_version: "1",
      categories: {
        participation: {
          weight_bp: 10000,
          prev_error_bp: 0,
          has_prev: false,
          windows: 0,
        },
      },
    },
    snapshot: {
      window_end: "2026-12-01",
      paused: false,
      observed: {
        participation: { value_bp: 4000, cohort: 50 },
      },
      breached: {},
    },
  },
  inspect_circbk1_header: {
    header_hex:
      "43495243424b31010001000000112233445566778899aabbccddeeff0102030405060708",
  },
  verify_anchor_v2: {
    key_hex: "",
    anchor: {
      version: 2,
      created_at: "2026-12-01T00:00:00Z",
      db_id: "0123456789abcdef",
      networks: [
        {
          network_id: "net-1",
          slug: "community",
          seq: 1,
          hash: "39abfbcb54ec10c2dde61f0b41228ed367053efde0187230a74ca20d05627d5e",
        },
      ],
      platform: {
        seq: 0,
        hash: "",
      },
    },
  },
};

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

function renderResult(container, { ok, label, data }) {
  clearElement(container);
  container.classList.remove("result-ok", "result-err");
  container.classList.add(ok ? "result-ok" : "result-err");

  const meta = document.createElement("div");
  meta.className = "result-meta";

  const statusSpan = document.createElement("span");
  statusSpan.textContent = label || (ok ? "OK" : "Error");
  meta.appendChild(statusSpan);

  const pre = document.createElement("pre");
  pre.className = "result-pre";
  pre.textContent = typeof data === "string" ? data : JSON.stringify(data, null, 2);

  container.appendChild(meta);
  container.appendChild(pre);
}

function renderClientError(container, message) {
  renderResult(container, {
    ok: false,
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

async function runOp(container, requestObj, okLabel) {
  try {
    const resp = await evalCircula(requestObj);
    const isOk = Boolean(resp && resp.ok === true);
    renderResult(container, {
      ok: isOk,
      label: isOk ? okLabel : `Rejected (${resp?.error?.code || "error"})`,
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

function loadSampleByName(name) {
  switch (name) {
    case "parse_amount": {
      document.getElementById("parse-text").value = SAMPLES.parse_amount.text;
      document.getElementById("parse-decimals").value = SAMPLES.parse_amount.decimals;
      break;
    }
    case "format_amount": {
      document.getElementById("format-amount").value = SAMPLES.format_amount.amount;
      document.getElementById("format-decimals").value = SAMPLES.format_amount.decimals;
      break;
    }
    case "audit_hash": {
      document.getElementById("audit-event-json").value = JSON.stringify(
        SAMPLES.audit_hash,
        null,
        2
      );
      break;
    }
    case "verify_audit_chain": {
      document.getElementById("audit-chain-json").value = JSON.stringify(
        SAMPLES.verify_audit_chain,
        null,
        2
      );
      break;
    }
    case "verify_manifest_v2": {
      document.getElementById("manifest-json").value = JSON.stringify(
        SAMPLES.verify_manifest_v2.manifest,
        null,
        2
      );
      document.getElementById("manifest-key-mode").value = SAMPLES.verify_manifest_v2.mode;
      document.getElementById("manifest-key").value = SAMPLES.verify_manifest_v2.key;
      break;
    }
    case "verify_checkpoint_ed25519": {
      document.getElementById("cp-pubkey-hex").value =
        SAMPLES.verify_checkpoint_ed25519.public_key_hex;
      document.getElementById("cp-expected-signer").value =
        SAMPLES.verify_checkpoint_ed25519.expected_signer_id;
      document.getElementById("cp-json").value = JSON.stringify(
        SAMPLES.verify_checkpoint_ed25519.checkpoint,
        null,
        2
      );
      break;
    }
    case "controller_step": {
      document.getElementById("controller-json").value = JSON.stringify(
        SAMPLES.controller_step,
        null,
        2
      );
      break;
    }
    case "inspect_circbk1_header": {
      document.getElementById("circbk1-hex").value = SAMPLES.inspect_circbk1_header.header_hex;
      break;
    }
    case "verify_anchor_v2": {
      document.getElementById("anchor-json").value = JSON.stringify(
        SAMPLES.verify_anchor_v2.anchor,
        null,
        2
      );
      document.getElementById("anchor-key-hex").value = SAMPLES.verify_anchor_v2.key_hex;
      break;
    }
    default:
      break;
  }
}

function wireSampleButtons() {
  const buttons = document.querySelectorAll("[data-sample]");
  for (const btn of buttons) {
    btn.addEventListener("click", () => {
      const sampleName = btn.getAttribute("data-sample");
      if (sampleName) {
        loadSampleByName(sampleName);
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

  // 1b. format_amount
  document.getElementById("form-format-amount")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-format-amount");
    try {
      const amount = document.getElementById("format-amount").value.trim();
      const decimals = parseDecimalsField(document.getElementById("format-decimals").value);
      await runOp(out, { op: "format_amount", amount, decimals }, "Formatted");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 2a. audit_hash
  document.getElementById("form-audit-hash")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-audit-hash");
    try {
      const event = parseJsonField(
        document.getElementById("audit-event-json").value,
        "audit event JSON"
      );
      await runOp(out, { op: "audit_hash", event }, "Hash Computed");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 2b. verify_audit_chain
  document.getElementById("form-verify-chain")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-verify-chain");
    try {
      const payload = parseJsonField(
        document.getElementById("audit-chain-json").value,
        "audit chain JSON"
      );
      const req = { op: "verify_audit_chain", events: payload.events };
      if (payload.head !== undefined && payload.head !== null) {
        req.head = payload.head;
      }
      await runOp(out, req, "Chain Verified");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 3. verify_manifest_v2
  document.getElementById("form-manifest-v2")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-manifest-v2");
    try {
      const manifest = parseJsonField(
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
      await runOp(out, req, "Manifest Authenticated");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 4. verify_checkpoint_ed25519
  document.getElementById("form-checkpoint")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-checkpoint");
    try {
      const public_key_hex = document.getElementById("cp-pubkey-hex").value.trim();
      const expectedSigner = document.getElementById("cp-expected-signer").value.trim();
      const checkpoint = parseJsonField(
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

  // 5. controller_step
  document.getElementById("form-controller")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-controller");
    try {
      const body = parseJsonField(
        document.getElementById("controller-json").value,
        "controller JSON"
      );
      const req = {
        op: "controller_step",
        policy: body.policy,
        prior: body.prior,
        snapshot: body.snapshot,
      };
      await runOp(out, req, "Step Evaluated");
    } catch (err) {
      renderClientError(out, err.message);
    }
  });

  // 6a. inspect_circbk1_header
  document.getElementById("form-circbk1")?.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const out = document.getElementById("out-circbk1");
    const header_hex = document.getElementById("circbk1-hex").value.trim();
    await runOp(out, { op: "inspect_circbk1_header", header_hex }, "Header Parsed");
  });

  // 6b. verify_anchor_v2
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
      await runOp(out, req, "Anchor Verified");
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
  wireSampleButtons();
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
