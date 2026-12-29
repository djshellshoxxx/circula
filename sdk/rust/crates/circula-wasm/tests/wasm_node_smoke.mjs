#!/usr/bin/env node
// Real WebAssembly runtime smoke test for circula_wasm.wasm using built-in
// WebAssembly.instantiate (zero external dependencies, zero host imports).
import assert from "node:assert/strict";
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const defaultTargetDir = process.env.CARGO_TARGET_DIR
  ? path.resolve(process.env.CARGO_TARGET_DIR)
  : path.resolve(here, "../../../target");
const wasmPath = process.argv[2]
  ? path.resolve(process.argv[2])
  : path.join(defaultTargetDir, "wasm32-unknown-unknown/release/circula_wasm.wasm");

if (!fs.existsSync(wasmPath)) {
  console.error(`Missing compiled WASM binary at ${wasmPath}`);
  console.error(
    "Build it first with: cargo build --locked --release --target wasm32-unknown-unknown -p circula-wasm"
  );
  process.exit(1);
}

const wasmBytes = fs.readFileSync(wasmPath);
const { module: mod, instance } = await WebAssembly.instantiate(wasmBytes, {});
const {
  memory,
  circula_alloc,
  circula_dealloc,
  circula_eval_json,
  circula_last_len,
} = instance.exports;

assert.ok(memory instanceof WebAssembly.Memory, "WASM must export linear memory");
assert.equal(typeof circula_alloc, "function", "missing circula_alloc export");
assert.equal(typeof circula_dealloc, "function", "missing circula_dealloc export");
assert.equal(typeof circula_eval_json, "function", "missing circula_eval_json export");
assert.equal(typeof circula_last_len, "function", "missing circula_last_len export");

const encoder = new TextEncoder();
const decoder = new TextDecoder();

function readAndFreeJson(outPtr) {
  const outLen = circula_last_len();
  assert.notEqual(outPtr, 0, "circula_eval_json returned null pointer");
  assert.ok(outLen > 0, "circula_last_len returned 0");
  // Re-read memory.buffer after WASM call in case linear memory grew.
  const outCopy = new Uint8Array(memory.buffer, outPtr, outLen).slice();
  circula_dealloc(outPtr, outLen);
  return JSON.parse(decoder.decode(outCopy));
}

function evalJson(requestObj) {
  const inputBytes = encoder.encode(JSON.stringify(requestObj));
  const inPtr = circula_alloc(inputBytes.length);
  assert.notEqual(inPtr, 0, "circula_alloc returned null pointer");

  new Uint8Array(memory.buffer, inPtr, inputBytes.length).set(inputBytes);
  const outPtr = circula_eval_json(inPtr, inputBytes.length);
  circula_dealloc(inPtr, inputBytes.length);

  return readAndFreeJson(outPtr);
}

let checksPassed = 0;
function check(name, fn) {
  fn();
  checksPassed += 1;
}

// 0. WASM ABI & linear-memory safety contract
check("abi_zero_imports_and_exact_5_export_contract", () => {
  assert.equal(
    WebAssembly.Module.imports(mod).length,
    0,
    "WASM module must have zero external host imports"
  );
  const exportMap = Object.fromEntries(
    WebAssembly.Module.exports(mod).map((e) => [e.name, e.kind])
  );
  assert.deepEqual(exportMap, {
    memory: "memory",
    circula_alloc: "function",
    circula_dealloc: "function",
    circula_eval_json: "function",
    circula_last_len: "function",
  });
});

check("ffi_dealloc_zeroizes_linear_memory", () => {
  const len = 64;
  const ptr = circula_alloc(len);
  assert.notEqual(ptr, 0, "circula_alloc(64) returned null");

  const view = new Uint8Array(memory.buffer, ptr, len);
  assert.ok(
    view.every((b) => b === 0x00),
    "circula_alloc must return zero-initialized linear memory"
  );
  view.fill(0xa5);
  assert.ok(view.every((b) => b === 0xa5));

  circula_dealloc(ptr, len);

  // Allocators such as dlmalloc may write free-list header pointers into the
  // leading bytes (e.g. ptr[0..8]) or boundary tags at the tail when releasing
  // a block, so verify interior bytes are zeroized and no 0xa5 sentinel bytes
  // remain anywhere in the freed span.
  const afterDealloc = new Uint8Array(memory.buffer, ptr, len);
  assert.ok(
    afterDealloc.subarray(16, len - 8).every((b) => b === 0x00),
    "circula_dealloc must zeroize interior linear memory before releasing"
  );
  assert.ok(
    !afterDealloc.includes(0xa5),
    "circula_dealloc must clear all 0xa5 sentinel bytes before releasing"
  );
});

check("ffi_null_zero_invalid_utf8_and_negative_i32_lengths", () => {
  const nullPtrRes = readAndFreeJson(circula_eval_json(0, 5));
  assert.equal(nullPtrRes.ok, false);
  assert.equal(nullPtrRes.error.code, "null_pointer");

  const zeroLenRes = readAndFreeJson(circula_eval_json(0, 0));
  assert.equal(zeroLenRes.ok, false);
  assert.equal(zeroLenRes.error.code, "invalid_request");

  const badUtf8 = new Uint8Array([0xff, 0xfe]);
  const badPtr = circula_alloc(badUtf8.length);
  assert.notEqual(badPtr, 0);
  new Uint8Array(memory.buffer, badPtr, badUtf8.length).set(badUtf8);
  const utf8OutPtr = circula_eval_json(badPtr, badUtf8.length);
  circula_dealloc(badPtr, badUtf8.length);
  const badUtf8Res = readAndFreeJson(utf8OutPtr);
  assert.equal(badUtf8Res.ok, false);
  assert.equal(badUtf8Res.error.code, "invalid_utf8");

  assert.equal(
    circula_alloc(-1),
    0,
    "circula_alloc(-1) must reject negative i32 length"
  );
  const probePtr = circula_alloc(8);
  assert.notEqual(probePtr, 0);
  const negLenRes = readAndFreeJson(circula_eval_json(probePtr, -1));
  circula_dealloc(probePtr, 8);
  assert.equal(negLenRes.ok, false);
  assert.equal(negLenRes.error.code, "input_too_large");
});

// 1. CPS-001 Money: parse, format, add_bounded, sum_saturating
check("parse_amount_basic", () => {
  const res = evalJson({ op: "parse_amount", text: "25.5", decimals: 2 });
  assert.deepEqual(res, { ok: true, result: { value: "2550" } });
});

check("parse_amount_i64_max_and_overflow", () => {
  const okRes = evalJson({
    op: "parse_amount",
    text: "922337203685477.5807",
    decimals: 4,
  });
  assert.equal(okRes.ok, true);
  assert.equal(okRes.result.value, "9223372036854775807");

  const errRes = evalJson({
    op: "parse_amount",
    text: "922337203685477.5808",
    decimals: 4,
  });
  assert.equal(errRes.ok, false);
  assert.equal(errRes.error.code, "validation-failed");
  assert.equal(errRes.error.field, "amount");
  assert.equal(errRes.error.detail, "too large");
});

check("format_amount_i64_min", () => {
  const res = evalJson({
    op: "format_amount",
    amount: "-9223372036854775808",
    decimals: 4,
  });
  assert.deepEqual(res, {
    ok: true,
    result: { formatted: "-922337203685477.5808" },
  });
});

check("add_bounded_and_sum_saturating", () => {
  const b1 = evalJson({
    op: "add_bounded",
    balance: "4611686018427387903",
    delta: "1",
  });
  assert.deepEqual(b1, {
    ok: true,
    result: { ok: true, value: "4611686018427387904" },
  });

  const b2 = evalJson({
    op: "add_bounded",
    balance: "4611686018427387904",
    delta: "1",
  });
  assert.deepEqual(b2, { ok: true, result: { ok: false, value: "0" } });

  const sum = evalJson({
    op: "sum_saturating",
    values: [
      "4611686018427387904",
      "4611686018427387904",
      "-4611686018427387904",
      "-4611686018427387904",
    ],
  });
  assert.deepEqual(sum, { ok: true, result: { value: "0" } });
});

// 2. CPS-003 State machines
check("transaction_dispute_member_transitions", () => {
  const txOk = evalJson({
    op: "next_tx_status",
    from: "proposed",
    command: "accept",
  });
  assert.deepEqual(txOk, {
    ok: true,
    result: { status: "completed", is_terminal: false, is_posted: true },
  });

  const txBad = evalJson({
    op: "next_tx_status",
    from: "reversed",
    command: "accept",
  });
  assert.equal(txBad.ok, false);
  assert.equal(txBad.error.code, "invalid-transaction-state");

  const dispOk = evalJson({
    op: "next_dispute_status",
    from: "posting_pending",
    command: "retry_post",
  });
  assert.deepEqual(dispOk, {
    ok: true,
    result: { status: "resolved", is_terminal: true },
  });

  const memOk = evalJson({
    op: "check_member_transition",
    from: "active",
    to: "suspended",
  });
  assert.deepEqual(memOk, {
    ok: true,
    result: { allowed: true, to: "suspended", account_state: "frozen" },
  });
});

// 3. CPS-004 Capacity
check("evaluate_capacity_expiry_and_bounds", () => {
  const atExpiry = evalJson({
    op: "evaluate_capacity",
    balance: "0",
    payee_balance: "0",
    default_limit: "100",
    limit_override: "200",
    expiry: "0",
    now: "0",
    reserved: "0",
    amount: "150",
    request_sum: "0",
    direction: "pay",
    system: false,
  });
  assert.deepEqual(atExpiry, {
    ok: true,
    result: {
      limit: "100",
      available: "100",
      need: "150",
      proposal: false,
      posting: "credit",
    },
  });

  const payerBound = evalJson({
    op: "evaluate_capacity",
    balance: "-4611686018427387904",
    payee_balance: "4611686018427387904",
    default_limit: "0",
    limit_override: null,
    expiry: null,
    now: "0",
    reserved: "0",
    amount: "1",
    request_sum: "0",
    direction: "pay",
    system: true,
  });
  assert.equal(payerBound.ok, true);
  assert.equal(payerBound.result.posting, "payer-bound");
});

// 4. CPS-006 Adaptive controller + exact econ.input.v2 SHA-256 hash
check("controller_step_single_and_multicategory_u64_max", () => {
  const res = evalJson({
    op: "controller_step",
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
      observed: { participation: { value_bp: 4000, cohort: 50 } },
      breached: {},
    },
  });

  assert.equal(res.ok, true);
  assert.equal(
    res.result.input_hash,
    "ebc3be7d942f5ca9484a2d699aea74885ef7cb96ecdb1a66d627921be7aec298"
  );
  assert.equal(res.result.decisions[0].next_bp, 10500);
  assert.equal(res.result.decisions[0].delta_bp, 500);
  assert.equal(res.result.decisions[0].reason, "moved");
  assert.equal(res.result.next.categories.participation.weight_bp, 10500);

  // Multicategory UTF-8 ordering + u64::MAX version vector
  const multi = evalJson({
    op: "controller_step",
    policy: {
      version: "18446744073709551615",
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
          id: "e\u0301",
          target_bp: 7000,
          direction: 1,
          gain_bp: 2000,
          lower_bp: 5000,
          upper_bp: 20000,
          guardrails: ["budget"],
        },
        {
          id: "\u00e9",
          target_bp: 7000,
          direction: -1,
          gain_bp: 2000,
          lower_bp: 5000,
          upper_bp: 20000,
          guardrails: [],
        },
        {
          id: "\ue000",
          target_bp: 7000,
          direction: 1,
          gain_bp: 2000,
          lower_bp: 5000,
          upper_bp: 20000,
          guardrails: [],
        },
        {
          id: "\ud800\udc00",
          target_bp: 7000,
          direction: 1,
          gain_bp: 2000,
          lower_bp: 5000,
          upper_bp: 20000,
          guardrails: [],
        },
      ],
    },
    prior: {
      policy_version: "18446744073709551615",
      categories: {
        "\ud800\udc00": { weight_bp: 10000, prev_error_bp: 0, has_prev: false, windows: 0 },
        "\ue000": { weight_bp: 10000, prev_error_bp: 0, has_prev: false, windows: 0 },
        "\u00e9": { weight_bp: 10000, prev_error_bp: 0, has_prev: false, windows: 0 },
        "e\u0301": { weight_bp: 10000, prev_error_bp: 0, has_prev: false, windows: 0 },
      },
    },
    snapshot: {
      window_end: "2026-12-01",
      paused: false,
      observed: {
        "\ue000": { value_bp: 4000, cohort: 19 },
        "\u00e9": { value_bp: 4000, cohort: 50 },
        "e\u0301": { value_bp: 4000, cohort: 50 },
      },
      breached: { "\ud800\udc00": true, budget: true, "\ue000": true },
    },
  });
  assert.equal(multi.ok, true);
  assert.equal(multi.result.policy_version, "18446744073709551615");
  assert.equal(
    multi.result.input_hash,
    "3059e391a627c6d4742591018441e9935831e0d0dd24ae296f2b3137f12137d3"
  );
  assert.deepEqual(
    multi.result.decisions.map((d) => [d.next_bp, d.reason]),
    [
      [10000, "increase_blocked"],
      [9500, "moved"],
      [10000, "frozen_small_cohort"],
      [10000, "frozen_missing"],
    ]
  );
});

// 5. CPS-007 Reward calculation
check("calculate_reward_capped_and_overflow", () => {
  const capped = evalJson({
    op: "calculate_reward",
    base: "1000",
    weight_bp: 11000,
    privacy_bp: 12500,
    quality_bp: 8000,
    member_remaining: "5000",
    category_remaining: "5000",
    budget_remaining: "700",
  });
  assert.deepEqual(capped, {
    ok: true,
    result: {
      amount: "700",
      uncapped: "1100",
      binding: "budget",
      denied: false,
    },
  });

  const overflow = evalJson({
    op: "calculate_reward",
    base: "9223372036854775807",
    weight_bp: 50000,
    privacy_bp: 50000,
    quality_bp: 50000,
    member_remaining: "0",
    category_remaining: "0",
    budget_remaining: "0",
  });
  assert.equal(overflow.ok, false);
  assert.equal(overflow.error.code, "overflow");
});

// 6. CPS-005 Activity scoring
check("score_activity_worked_example", () => {
  const res = evalJson({
    op: "score_activity",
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
  });
  assert.equal(res.ok, true);
  assert.equal(res.result.breakdown.total, 40);
  assert.equal(res.result.breakdown.trade_points, 25);
  assert.equal(res.result.breakdown.unique_counterparties, 2);
  assert.equal(res.result.breakdown.unique_items, 2);
  assert.equal(res.result.breakdown.self_trades_rejected, 1);
  assert.equal(res.result.breakdown.ignored_events, 1);
});

// 7. CPS-013 Audit hash & chain verification
check("audit_hash_and_verify_audit_chain", () => {
  const hashRes = evalJson({
    op: "audit_hash",
    event: {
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
  });
  assert.deepEqual(hashRes, {
    ok: true,
    result: {
      hash: "b38fd6df574433218ca26bb7d39853153800e7a748e0ba914aa64932c141a706",
    },
  });

  const validChain = evalJson({
    op: "verify_audit_chain",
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
  });
  assert.equal(validChain.ok, true);
  assert.equal(validChain.result.valid, true);
  assert.equal(validChain.result.findings.length, 0);
});

// 8. OPS-017/SEC-028 Backup manifest v2 HMAC-SHA256 verification
check("verify_manifest_v2_hmac_and_tamper", () => {
  const key = ["manifest", "version", "regression", "key", "0123456789"].join("-");
  const canonicalV2 =
    '{"format":1,"created_at":"2026-01-02T03:04:05Z","reason":"manual","app_version":"v1.0","schema_version":23,"file":"","bytes":123,"sha256":"abcdef","integrity_check":"ok","ledger_verification":{"status":"ok","networks":2,"failing_networks":0,"platform_audit":"ok"},"encrypted":true,"cipher":"AES-256-GCM","plaintext_bytes":100,"plaintext_sha256":"012345","hmac_version":2}';
  const macHex = crypto
    .createHmac("sha256", Buffer.from(key, "utf8"))
    .update(Buffer.from("circula-backup-v2\n" + canonicalV2, "utf8"))
    .digest("hex");

  const manifest = JSON.parse(canonicalV2);
  manifest.file = "renamed-backup.db";
  manifest.hmac_sha256 = macHex;

  const okRes = evalJson({
    op: "verify_manifest_v2",
    manifest,
    key_utf8: key,
  });
  assert.deepEqual(okRes, {
    ok: true,
    result: { valid: true, hmac_version: 2 },
  });

  const tampered = { ...manifest, bytes: 124 };
  const badRes = evalJson({
    op: "verify_manifest_v2",
    manifest: tampered,
    key_utf8: key,
  });
  assert.equal(badRes.ok, false);
  assert.equal(badRes.error.code, "invalid_signature");
});

// 9. Strict Ed25519 checkpoint verification (cross-checked against node:crypto Ed25519)
check("verify_checkpoint_ed25519_and_tamper", () => {
  const { publicKey, privateKey } = crypto.generateKeyPairSync("ed25519");
  const spkiDer = publicKey.export({ type: "spki", format: "der" });
  const rawPubKey = spkiDer.subarray(spkiDer.length - 32);
  const pubKeyHex = rawPubKey.toString("hex");

  const payload = {
    network_id: "net-1",
    audit_seq: 42,
    audit_hash:
      "39abfbcb54ec10c2dde61f0b41228ed367053efde0187230a74ca20d05627d5e",
    ledger_seq: 100,
    backup_seq: 7,
    created_at_ms: 1765954595000,
  };

  function u64be(n) {
    const b = Buffer.alloc(8);
    b.writeBigUInt64BE(BigInt(n));
    return b;
  }
  function i64be(n) {
    const b = Buffer.alloc(8);
    b.writeBigInt64BE(BigInt(n));
    return b;
  }
  const netBuf = Buffer.from(payload.network_id, "utf8");
  const hashBuf = Buffer.from(payload.audit_hash, "utf8");
  const canonicalMsg = Buffer.concat([
    Buffer.from("circula.checkpoint.v1\n", "utf8"),
    u64be(netBuf.length),
    netBuf,
    i64be(payload.audit_seq),
    u64be(hashBuf.length),
    hashBuf,
    i64be(payload.ledger_seq),
    i64be(payload.backup_seq),
    i64be(payload.created_at_ms),
  ]);
  const sigHex = crypto.sign(null, canonicalMsg, privateKey).toString("hex");

  const okRes = evalJson({
    op: "verify_checkpoint_ed25519",
    public_key_hex: pubKeyHex,
    expected_signer_id: "operator-wasm-smoke",
    checkpoint: {
      payload,
      signer_id: "operator-wasm-smoke",
      signature_hex: sigHex,
    },
  });
  assert.deepEqual(okRes, {
    ok: true,
    result: {
      valid: true,
      signer_id: "operator-wasm-smoke",
      public_key_hex: pubKeyHex,
    },
  });

  const badRes = evalJson({
    op: "verify_checkpoint_ed25519",
    public_key_hex: pubKeyHex,
    expected_signer_id: "operator-wasm-smoke",
    checkpoint: {
      payload: { ...payload, audit_seq: 43 },
      signer_id: "operator-wasm-smoke",
      signature_hex: sigHex,
    },
  });
  assert.equal(badRes.ok, false);
  assert.equal(badRes.error.code, "invalid_signature");
});

// 10. CPS-013 Audit anchor v2 verification (object, string, MAC, and tamper)
check("verify_anchor_v2_and_mac_tamper", () => {
  const anchorKey = Buffer.from("audit-anchor-parity-test-key-v2", "utf8");
  const anchorKeyHex = anchorKey.toString("hex");
  const anchor = {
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
  };
  const mac = crypto
    .createHmac("sha256", anchorKey)
    .update(Buffer.from(JSON.stringify(anchor), "utf8"))
    .digest("hex");
  const signedAnchor = { ...anchor, mac };

  const okObj = evalJson({
    op: "verify_anchor_v2",
    anchor: signedAnchor,
    key_hex: anchorKeyHex,
  });
  assert.deepEqual(okObj, {
    ok: true,
    result: {
      version: 2,
      db_id: "7e30d24087e4cf26",
      network_count: 1,
      platform_seq: 3,
      auth_status: "Verified",
    },
  });

  const okStr = evalJson({
    op: "verify_anchor_v2",
    anchor: JSON.stringify(anchor),
  });
  assert.deepEqual(okStr, {
    ok: true,
    result: {
      version: 2,
      db_id: "7e30d24087e4cf26",
      network_count: 1,
      platform_seq: 3,
      auth_status: "Unauthenticated",
    },
  });

  const tampered = evalJson({
    op: "verify_anchor_v2",
    anchor: { ...signedAnchor, db_id: "0000000000000000" },
    key_hex: anchorKeyHex,
  });
  assert.equal(tampered.ok, false);
  assert.equal(tampered.error.code, "mac_mismatch");
});

// 11. CPS-013 / OPS-019 CIRCBK1 backup container header inspection
check("inspect_circbk1_header_hkdf_argon2_and_invalid", () => {
  const hkdfHeaderHex =
    "43495243424b31010001000000112233445566778899aabbccddeeff0102030405060708";
  const hkdfRes = evalJson({
    op: "inspect_circbk1_header",
    header_hex: hkdfHeaderHex,
  });
  assert.deepEqual(hkdfRes, {
    ok: true,
    result: {
      magic: "CIRCBK1",
      kdf: 1,
      kdf_name: "hkdf-sha256",
      chunk_size: 65536,
      salt_hex: "00112233445566778899aabbccddeeff",
      nonce_prefix_hex: "0102030405060708",
    },
  });

  const argonHeaderHex =
    "43495243424b310200004000ffeeddccbbaa99887766554433221100a1a2a3a4a5a6a7a8";
  const argonRes = evalJson({
    op: "inspect_circbk1_header",
    header_hex: argonHeaderHex,
  });
  assert.deepEqual(argonRes, {
    ok: true,
    result: {
      magic: "CIRCBK1",
      kdf: 2,
      kdf_name: "argon2id",
      chunk_size: 16384,
      salt_hex: "ffeeddccbbaa99887766554433221100",
      nonce_prefix_hex: "a1a2a3a4a5a6a7a8",
    },
  });

  const badMagic = evalJson({
    op: "inspect_circbk1_header",
    header_hex: "00".repeat(36),
  });
  assert.equal(badMagic.ok, false);
  assert.equal(badMagic.error.code, "not_encrypted");
});

// 12. FFI linear-memory bounds (MAX_FFI_BYTES = 16 MiB, zero-length alloc returns 0)
check("ffi_bounds_reject_zero_and_oversized_alloc_and_eval", () => {
  const MAX_FFI_BYTES = 16 * 1024 * 1024;
  assert.equal(circula_alloc(0), 0, "circula_alloc(0) must return null");
  assert.equal(
    circula_alloc(MAX_FFI_BYTES + 1),
    0,
    "circula_alloc(MAX_FFI_BYTES + 1) must return null"
  );
  circula_dealloc(0, 0);
  circula_dealloc(1, MAX_FFI_BYTES + 1);

  const outPtr = circula_eval_json(1, MAX_FFI_BYTES + 1);
  const outLen = circula_last_len();
  assert.notEqual(outPtr, 0, "oversized eval must return structured error buffer");
  assert.ok(outLen > 0, "oversized eval must set circula_last_len");
  const outCopy = new Uint8Array(memory.buffer, outPtr, outLen).slice();
  circula_dealloc(outPtr, outLen);
  const parsed = JSON.parse(decoder.decode(outCopy));
  assert.equal(parsed.ok, false);
  assert.equal(parsed.error.code, "input_too_large");
});

// Expand fixture defaults into explicit, trusted facts at the test boundary.
function vectors(file) {
  const dir = path.resolve(here, "../../../../../docs/protocols");
  return JSON.parse(fs.readFileSync(path.join(dir, file), "utf8"));
}

check("settlement_compatibility_projection", () => {
  const trace = vectors("settlement-compatibility-vectors.json");
  function add(balance, delta, expected) {
    assert.deepEqual(evalJson({ op: "add_bounded", balance, delta }),
      { ok: true, result: { ok: true, value: expected } });
  }

  // WASM evaluates the accounting and transition rules on supplied facts.
  // SQLite migration, historical witnesses and retry persistence run in Go.
  add("0", "-" + trace.legacy_amount_minor, trace.migrated.payer_balance_minor);
  add("0", trace.legacy_amount_minor, trace.migrated.payee_balance_minor);
  const capacity = evalJson({
    op: "evaluate_capacity",
    balance: trace.migrated.payer_balance_minor,
    payee_balance: trace.migrated.payee_balance_minor,
    default_limit: trace.default_credit_limit_minor,
    reserved: trace.migrated.payer_reserved_minor,
    amount: trace.forward_amount_minor,
    now: trace.forward_accept_tick_ms,
    direction: "pay",
  });
  assert.equal(capacity.ok, true);
  assert.equal(capacity.result.posting, "allow");
  const transition = evalJson({ op: "next_tx_status", from: "proposed", command: "accept" });
  assert.equal(transition.ok, true);
  assert.equal(transition.result.status, trace.settled.posted_status);
  add(trace.migrated.payer_balance_minor, "-" + trace.forward_amount_minor,
    trace.settled.payer_balance_minor);
  add(trace.migrated.payee_balance_minor, trace.forward_amount_minor,
    trace.settled.payee_balance_minor);
  const duplicate = evalJson({
    op: "next_tx_status", from: trace.settled.posted_status, command: "accept",
  });
  assert.equal(duplicate.ok, false);
  assert.equal(duplicate.error.code, "invalid-transaction-state");
});

check("dual_control_preflight", () => {
  const { cases } = vectors("dual-control-vectors.json");
  assert.equal(cases.length, 34);
  for (const { id, input, expected } of cases) {
    const result = evalJson({
      op: "dual_control_preflight",
      operator: false,
      ...input,
      history: input.history.map((row) => ({
        same_admin: true, same_network: true, ...row,
      })),
    });
    if (expected === "pass" || expected === "pending") {
      assert.deepEqual(result, { ok: true, result: { route: expected } }, id);
    } else {
      assert.equal(result.ok, false, id);
      assert.equal(result.error.code, expected, id);
    }
  }
});

check("dispute_preflight", () => {
  const { vectors: cases } = vectors("dispute-vectors.json");
  assert.equal(cases.length, 46);
  for (const { id, input, expected } of cases) {
    const { command, outcome } = input;
    const decision = command === "resolve" ? {
      command, outcome, status: "under_review",
      responded: input.responded ?? false,
      response_due_ms: input.response_due_ms ?? 0,
      waive_reason: input.waive_reason,
    } : {
      command, outcome, requested: true,
      network_active: !input.network_inactive,
      competing_dispute: input.competing_dispute ?? false,
    };
    const result = evalJson({
      op: "dispute_preflight",
      roles: input.roles,
      active: !input.inactive,
      mfa_satisfied: !input.mfa_missing,
      recovery_age_ms: input.recovery_age_ms ?? null,
      participation: input.conflicts ?? [],
      resetter_participation: input.resetter_conflicts ?? [],
      rationale: input.rationale ?? "local test",
      amount: input.amount,
      remaining: input.remaining,
      decision,
    });
    if (expected.result === "allowed") {
      assert.deepEqual(result, {
        ok: true, result: { reversal: expected.reversal, waived: expected.waived },
      }, id);
    } else {
      assert.equal(result.ok, false, id);
      assert.equal(result.error.code, expected.result, id);
    }
  }
});

check("preflight_rejects_ambiguous_or_incomplete_facts", () => {
  const direct = {
    op: "dual_control_preflight", command: "direct", operator: false,
    amount: "1", threshold: "10", active_admins: 2, history: [],
  };
  for (const override of [
    { amount: "01" }, { amount: 1 }, { amount: "+1" }, { amount: "1.0" },
    { threshold: "9223372036854775808" }, { operator: true }, { admin: true },
    { history: undefined }, { active_admins: 0 },
    { history: [{ kind: "credit", amount: "1", age_ms: 0 }] },
  ]) {
    assert.equal(evalJson({ ...direct, ...override }).ok, false);
  }
  const dispute = {
    op: "dispute_preflight", roles: ["reviewer"], active: true,
    mfa_satisfied: true, recovery_age_ms: null, participation: [],
    resetter_participation: [], rationale: "private text", remaining: "1",
    amount: "0", decision: {
      command: "resolve", status: "open", outcome: "dismissed",
      responded: false, response_due_ms: 1, waive_reason: "private waiver",
    },
  };
  for (const override of [
    { mfa_satisfied: undefined }, { recovery_age_ms: undefined },
    { roles: ["reviewer", "reviewer"] }, { resetter_participation: undefined },
    { recovery_age_ms: 2 ** 53 }, { amount: "00" },
    { decision: { ...dispute.decision, requested: true } },
    { decision: { ...dispute.decision, status: "withdrawn" } },
  ]) {
    const rejected = evalJson({ ...dispute, ...override });
    assert.equal(rejected.ok, false);
    assert.ok(!JSON.stringify(rejected).includes("private"));
  }
});

check("export_preflight", () => {
  const data = vectors("export-vectors.json");
  assert.equal(data.protocol, "CPS-014");
  const { vectors: cases } = data;
  assert.equal(cases.length, 43);
  for (const { id, input, expected } of cases) {
    // The op requires explicit facts: expand fixture shortcuts here.
    const request = { op: "export_preflight", ...input };
    if (input.operation === "create") {
      request.hour_limit = input.hour_limit ?? 0;
      request.prior_exports = input.prior_exports ?? 0;
      request.snapshot = input.snapshot ?? null;
    }
    const result = evalJson(request);
    if (expected.result === "allowed") {
      assert.deepEqual(result, { ok: true, result: expected }, id);
    } else {
      // ok is true only for an allowed decision, so callers fail closed.
      assert.equal(result.ok, false, id);
      assert.equal(result.result, undefined, id);
      assert.equal(result.error.code, expected.result, id);
      assert.equal(expected.projection, "none", id);
      // The admission audit stays committed when the snapshot recheck fails.
      assert.equal(result.error.detail === "audited", expected.audited, id);
    }
  }
});

check("network_access_preflight", () => {
  const data = vectors("network-scope-vectors.json");
  assert.equal(data.protocol, "CPS-015");
  assert.equal(data.cases.length, 96);
  const bindings = {
    any: "any", same: { only: "net-a" }, other: { only: "net-b" },
  };
  for (const [index, c] of data.cases.entries()) {
    const result = evalJson({
      op: "network_access_preflight",
      scopes: c.scopes,
      must_change_password: c.reset,
      binding: bindings[c.binding],
      network: "net-a",
      required: c.action,
      member: c.member,
    });
    if (c.expected === "continue") {
      assert.deepEqual(result, { ok: true, result: { result: "continue" } }, `case ${index}`);
    } else {
      assert.equal(result.ok, false, `case ${index}`);
      assert.equal(result.error.code, c.expected, `case ${index}`);
    }
  }
});

check("export_and_network_preflight_reject_ambiguous_or_incomplete_facts", () => {
  const facts = {
    actor: "active", read: true, network_visible: true, admin: true,
    mfa_missing: false, erased: false, report_conflict: false,
  };
  const create = {
    op: "export_preflight", operation: "create", scope: "ledger", format: "json",
    facts, snapshot: null, hour_limit: 0, prior_exports: 0,
  };
  assert.equal(evalJson(create).ok, true);
  for (const override of [
    { format: undefined }, { snapshot: undefined }, { hour_limit: undefined },
    { prior_exports: undefined }, { hour_limit: -1 }, { hour_limit: "1" },
    { hour_limit: 2 ** 32 }, { operation: "recreate" }, { admin: true },
    { facts: { ...facts, actor: "root" } },
    { facts: { ...facts, admin: undefined } },
    { snapshot: { ...facts, extra: true } },
  ]) {
    assert.equal(evalJson({ ...create, ...override }).ok, false, JSON.stringify(override));
  }
  const download = {
    op: "export_preflight", operation: "download", scope: "ledger", facts,
  };
  assert.equal(evalJson(download).ok, true);
  for (const key of ["format", "snapshot", "hour_limit", "prior_exports"]) {
    assert.equal(evalJson({ ...download, [key]: null }).ok, false, key);
  }
  // A principal change between admission and recheck fails closed.
  const swapped = evalJson({ ...create, snapshot: { ...facts, actor: "system" } });
  assert.equal(swapped.ok, false);
  assert.equal(swapped.error.code, "forbidden");
  assert.equal(swapped.error.detail, "audited");

  const net = {
    op: "network_access_preflight", scopes: ["read"], must_change_password: false,
    binding: "any", network: "net-a", required: "read", member: true,
  };
  assert.equal(evalJson(net).ok, true);
  for (const override of [
    { scopes: undefined }, { binding: undefined }, { member: undefined },
    { must_change_password: undefined }, { scopes: ["read", "read"] },
    { scopes: ["admin"] }, { required: "admin" }, { binding: null },
    { binding: "same" }, { binding: { only: 1 } }, { member: 1 }, { extra: true },
  ]) {
    assert.equal(evalJson({ ...net, ...override }).ok, false, JSON.stringify(override));
  }
  // Network IDs compare exactly.
  const caseMismatch = evalJson({ ...net, binding: { only: "Net-A" } });
  assert.equal(caseMismatch.ok, false);
  assert.equal(caseMismatch.error.code, "not-found");
});

console.log(
  JSON.stringify({
    status: "ok",
    wasm_path: path.basename(wasmPath),
    wasm_bytes: wasmBytes.length,
    checks_passed: checksPassed,
  })
);
