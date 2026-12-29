// Deterministic public sample vectors for all 21 compiled circula_wasm.wasm
// operations plus the 2-of-3 Ed25519 quorum checkpoint verifier.
// Vectors match sdk/rust/crates/circula-wasm/tests/wasm_node_smoke.mjs,
// sdk/rust/crates/circula-wasm/src/eval.rs, and docs/protocols/*.json.

function asciiToHex(text) {
  let out = "";
  for (let i = 0; i < text.length; i += 1) {
    out += text.charCodeAt(i).toString(16).padStart(2, "0");
  }
  return out;
}

const SAMPLE_MANIFEST_KEY = ["manifest", "version", "regression", "key", "0123456789"].join("-");
const SAMPLE_ANCHOR_KEY_HEX = asciiToHex(
  ["audit", "anchor", "parity", "test", "key", "v2"].join("-")
);

const CHECKPOINT_PAYLOAD = {
  network_id: "net-1",
  audit_seq: 42,
  audit_hash: "39abfbcb54ec10c2dde61f0b41228ed367053efde0187230a74ca20d05627d5e",
  ledger_seq: 100,
  backup_seq: 7,
  created_at_ms: 1765954595000,
};

export const WASM_OPERATIONS = Object.freeze([
  "parse_amount",
  "format_amount",
  "add_bounded",
  "sum_saturating",
  "next_tx_status",
  "next_dispute_status",
  "check_member_transition",
  "evaluate_capacity",
  "dual_control_preflight",
  "dispute_preflight",
  "export_preflight",
  "network_access_preflight",
  "audit_hash",
  "verify_audit_chain",
  "verify_manifest_v2",
  "verify_checkpoint_ed25519",
  "inspect_circbk1_header",
  "verify_anchor_v2",
  "controller_step",
  "calculate_reward",
  "score_activity",
]);

export const SAMPLES = {
  // --- CPS-001 Money ---
  parse_amount: {
    text: "25.50",
    decimals: "2",
  },
  format_amount: {
    amount: "-9223372036854775808",
    decimals: "4",
  },
  add_bounded: {
    balance: "4611686018427387903",
    delta: "1",
  },
  sum_saturating: {
    values: [
      "4611686018427387904",
      "4611686018427387904",
      "-4611686018427387904",
      "-4611686018427387904",
    ],
  },

  // --- CPS-003 State Machines & CPS-004 Capacity ---
  next_tx_status: {
    from: "proposed",
    command: "accept",
  },
  next_dispute_status: {
    from: "open",
    command: "start_review",
  },
  check_member_transition: {
    from: "pending",
    to: "active",
  },
  evaluate_capacity: {
    balance: "0",
    payee_balance: "0",
    default_limit: "5000",
    limit_override: "10000",
    expiry: "2000",
    now: "1000",
    reserved: "1500",
    amount: "2500",
    request_sum: "0",
    direction: "pay",
    system: false,
  },

  // --- CPS-011 / 012 / 014 / 015 Protocol Preflights ---
  dual_control_preflight: {
    command: "direct",
    operator: false,
    threshold: "100",
    amount: "40",
    active_admins: 2,
    history: [
      {
        kind: "credit",
        amount: "60",
        age_ms: 0,
        same_admin: true,
        same_network: true,
      },
    ],
  },
  dispute_preflight: {
    roles: ["reviewer"],
    active: true,
    mfa_satisfied: true,
    recovery_age_ms: null,
    participation: [],
    resetter_participation: [],
    rationale: "Verified delivery evidence for partial reversal.",
    remaining: "60",
    amount: "20",
    decision: {
      command: "resolve",
      status: "under_review",
      responded: true,
      response_due_ms: 0,
      waive_reason: null,
      outcome: "partially_upheld",
    },
  },
  export_preflight: {
    operation: "create",
    scope: "ledger",
    format: "json",
    facts: {
      actor: "active",
      read: true,
      network_visible: true,
      admin: true,
      mfa_missing: false,
      erased: false,
      report_conflict: false,
    },
    snapshot: null,
    hour_limit: 5,
    prior_exports: 1,
  },
  network_access_preflight: {
    scopes: ["read", "write"],
    must_change_password: false,
    binding: { only: "net-a" },
    network: "net-a",
    required: "write",
    member: true,
  },

  // --- CPS-013 Audit Chain ---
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

  // --- OPS-017 / SEC-028 Backup Manifest HMAC-v2 ---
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

  // --- CPS-013 §6 Ed25519 Signed Checkpoint (Single & 2-of-3 Quorum) ---
  verify_checkpoint_ed25519: {
    public_key_hex: "2152f8d19b791d24453242e15f2eab6cb7cffa7b6a5ed30097960e069881db12",
    expected_signer_id: "operator-alpha",
    checkpoint: {
      payload: CHECKPOINT_PAYLOAD,
      signer_id: "operator-alpha",
      signature_hex:
        "ce5bb489e1f3cdf08854ddd0e784f20c864d0e74877c557901526b37ec8c5545ba452f1fd36ffeb6aea1b42f20e97c972cc7514e50be2ca0b833f4480a5d490d",
    },
  },
  verify_checkpoint_quorum: {
    threshold: 2,
    trusted_signers: [
      {
        signer_id: "operator-alpha",
        public_key_hex: "2152f8d19b791d24453242e15f2eab6cb7cffa7b6a5ed30097960e069881db12",
      },
      {
        signer_id: "operator-beta",
        public_key_hex: "22fc297792f0b6ffc0bfcfdb7edb0c0aa14e025a365ec0e342e86e3829cb74b6",
      },
      {
        signer_id: "operator-gamma",
        public_key_hex: "d759793bbc13a2819a827c76adb6fba8a49aee007f49f2d0992d99b825ad2c48",
      },
    ],
    checkpoint: {
      payload: CHECKPOINT_PAYLOAD,
      attestations: [
        {
          signer_id: "operator-alpha",
          signature_hex:
            "ce5bb489e1f3cdf08854ddd0e784f20c864d0e74877c557901526b37ec8c5545ba452f1fd36ffeb6aea1b42f20e97c972cc7514e50be2ca0b833f4480a5d490d",
        },
        {
          signer_id: "operator-beta",
          signature_hex:
            "290756cec255b352f27ac8254b17f90b74326ce120bf38d32ac92a6eb07775e4046b4d8f418493356d4c9bc56fd8a15c0fc58c9edbc7a337dc0996278ce1bd01",
        },
      ],
    },
  },

  // --- CPS-013 / OPS-019 CIRCBK1 & Audit Anchor v2 ---
  inspect_circbk1_header: {
    header_hex:
      "43495243424b31010001000000112233445566778899aabbccddeeff0102030405060708",
  },
  verify_anchor_v2: {
    key_hex: SAMPLE_ANCHOR_KEY_HEX,
    anchor: {
      version: 2,
      created_at: "2026-12-19T05:00:00Z",
      db_id: "7e30d24087e4cf26",
      networks: [
        {
          network_id: "net-1",
          slug: "alpha",
          seq: 7,
          hash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
        },
      ],
      platform: {
        seq: 3,
        hash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      },
      mac: "8d35f97913cb5031abb6a02caf29f41ab28a61d7d69484bc26dc6a88faae2b3f",
    },
  },

  // --- Pure / Unwired Economics Calculators (CPS-005 / CPS-006 / CPS-007) ---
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
  calculate_reward: {
    base: "1000",
    weight_bp: 11000,
    privacy_bp: 12500,
    quality_bp: 8000,
    member_remaining: "5000",
    category_remaining: "5000",
    budget_remaining: "700",
  },
  score_activity: {
    policy: {
      version: "fixture",
      listing_weight: 1,
      trade_weight: 10,
      new_counterparty_bonus: 5,
      unique_item_bonus: 2,
      repeat_decay_num: 1,
      repeat_decay_den: 2,
      max_repeats_counted: 2,
      max_listings_counted: 5,
    },
    member: "mem-a",
    events: [
      { kind: "listing", member: "mem-a", counterparty: "", item: "item-x" },
      { kind: "purchase", member: "mem-a", counterparty: "mem-b", item: "item-y" },
      { kind: "sale", member: "mem-a", counterparty: "mem-b", item: "item-y" },
      { kind: "purchase", member: "mem-a", counterparty: "mem-c", item: "item-z" },
      { kind: "sale", member: "mem-a", counterparty: "mem-a", item: "item-x" },
      { kind: "sale", member: "mem-b", counterparty: "mem-a", item: "item-q" },
    ],
  },
};

/**
 * Converts a named default sample into the exact JSON request sent to
 * `circula_wasm.wasm`.
 *
 * @param {string} op
 * @returns {object}
 */
export function buildWasmRequestFromSample(op) {
  switch (op) {
    case "parse_amount":
      return {
        op,
        text: SAMPLES.parse_amount.text,
        decimals: Number(SAMPLES.parse_amount.decimals),
      };
    case "format_amount":
      return {
        op,
        amount: SAMPLES.format_amount.amount,
        decimals: Number(SAMPLES.format_amount.decimals),
      };
    case "add_bounded":
      return {
        op,
        balance: SAMPLES.add_bounded.balance,
        delta: SAMPLES.add_bounded.delta,
      };
    case "sum_saturating":
      return { op, values: [...SAMPLES.sum_saturating.values] };
    case "next_tx_status":
      return { op, ...SAMPLES.next_tx_status };
    case "next_dispute_status":
      return { op, ...SAMPLES.next_dispute_status };
    case "check_member_transition":
      return { op, ...SAMPLES.check_member_transition };
    case "evaluate_capacity":
      return { op, ...SAMPLES.evaluate_capacity };
    case "dual_control_preflight":
      return { op, ...SAMPLES.dual_control_preflight };
    case "dispute_preflight":
      return { op, ...SAMPLES.dispute_preflight };
    case "export_preflight":
      return { op, ...SAMPLES.export_preflight };
    case "network_access_preflight":
      return { op, ...SAMPLES.network_access_preflight };
    case "audit_hash":
      return { op, event: SAMPLES.audit_hash };
    case "verify_audit_chain":
      return {
        op,
        events: SAMPLES.verify_audit_chain.events,
        head: SAMPLES.verify_audit_chain.head,
      };
    case "verify_manifest_v2":
      return {
        op,
        manifest: SAMPLES.verify_manifest_v2.manifest,
        [SAMPLES.verify_manifest_v2.mode]: SAMPLES.verify_manifest_v2.key,
      };
    case "verify_checkpoint_ed25519":
      return {
        op,
        public_key_hex: SAMPLES.verify_checkpoint_ed25519.public_key_hex,
        expected_signer_id: SAMPLES.verify_checkpoint_ed25519.expected_signer_id,
        checkpoint: SAMPLES.verify_checkpoint_ed25519.checkpoint,
      };
    case "inspect_circbk1_header":
      return { op, header_hex: SAMPLES.inspect_circbk1_header.header_hex };
    case "verify_anchor_v2": {
      const req = {
        op,
        anchor: JSON.stringify(SAMPLES.verify_anchor_v2.anchor),
      };
      if (SAMPLES.verify_anchor_v2.key_hex) {
        req.key_hex = SAMPLES.verify_anchor_v2.key_hex;
      }
      return req;
    }
    case "controller_step":
      return {
        op,
        policy: SAMPLES.controller_step.policy,
        prior: SAMPLES.controller_step.prior,
        snapshot: SAMPLES.controller_step.snapshot,
      };
    case "calculate_reward":
      return { op, ...SAMPLES.calculate_reward };
    case "score_activity":
      return { op, ...SAMPLES.score_activity };
    default:
      throw new Error(`Unsupported sample operation: ${op}`);
  }
}
