#!/usr/bin/env node
// Automated verification suite for Circula static site (site/) status
// classification, input validation, quorum checkpoint policy, HTML/CSP/metadata
// invariants, and live execution of every default sample against circula_wasm.wasm.
// Uses Node.js built-ins only (zero npm dependencies).

import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  classifyAnchorResult,
  classifyAuditChainResult,
  classifyAuthStatus,
  classifyManifestResult,
  classifyOpResult,
  parseJsonObjectField,
  validateCanonicalInt64,
} from "../site/status.js";
import { verifyCheckpointQuorum } from "../site/quorum.js";
import {
  SAMPLES,
  WASM_OPERATIONS,
  buildWasmRequestFromSample,
} from "../site/samples.js";

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, "..");
const siteDir = path.join(repoRoot, "site");
const wasmPath = path.join(
  repoRoot,
  "sdk/rust/target/wasm32-unknown-unknown/release/circula_wasm.wasm"
);

const encoder = new TextEncoder();
const decoder = new TextDecoder();

let wasmExports = null;
let wasmModule = null;

async function getWasm() {
  if (wasmExports) {
    return { module: wasmModule, exports: wasmExports };
  }
  if (!fs.existsSync(wasmPath)) {
    throw new Error(
      `Missing compiled WASM binary at ${wasmPath}. Build it with: cargo build --locked --release --target wasm32-unknown-unknown -p circula-wasm`
    );
  }
  const wasmBytes = fs.readFileSync(wasmPath);
  const compiled = await WebAssembly.compile(wasmBytes);
  const instance = await WebAssembly.instantiate(compiled, {});
  wasmModule = compiled;
  wasmExports = instance.exports;
  return { module: wasmModule, exports: wasmExports };
}

async function evalWasm(requestObj) {
  const { exports } = await getWasm();
  const {
    memory,
    circula_alloc,
    circula_dealloc,
    circula_eval_json,
    circula_last_len,
  } = exports;

  const inputBytes = encoder.encode(JSON.stringify(requestObj));
  const inPtr = circula_alloc(inputBytes.length);
  assert.notEqual(inPtr, 0, "circula_alloc returned null pointer");

  let outPtr = 0;
  try {
    new Uint8Array(memory.buffer, inPtr, inputBytes.length).set(inputBytes);
    outPtr = circula_eval_json(inPtr, inputBytes.length);
  } finally {
    inputBytes.fill(0);
    new Uint8Array(memory.buffer, inPtr, inputBytes.length).fill(0);
    circula_dealloc(inPtr, inputBytes.length);
  }

  const outLen = circula_last_len();
  assert.notEqual(outPtr, 0, "circula_eval_json returned null pointer");
  assert.ok(outLen > 0, "circula_last_len returned 0");

  let outCopy;
  try {
    outCopy = new Uint8Array(memory.buffer, outPtr, outLen).slice();
  } finally {
    new Uint8Array(memory.buffer, outPtr, outLen).fill(0);
    circula_dealloc(outPtr, outLen);
  }

  return JSON.parse(decoder.decode(outCopy));
}

// ---------------------------------------------------------------------------
// 1. Pure status classification unit tests (site/status.js)
// ---------------------------------------------------------------------------

test("classifyAuthStatus distinguishes every MAC authentication outcome", () => {
  const verified = classifyAuthStatus("Verified");
  assert.equal(verified.tone, "ok");
  assert.equal(verified.authenticated, true);

  const authenticated = classifyAuthStatus("Authenticated");
  assert.equal(authenticated.tone, "ok");
  assert.equal(authenticated.authenticated, true);

  const unauth = classifyAuthStatus("Unauthenticated");
  assert.equal(unauth.tone, "warn");
  assert.equal(unauth.authenticated, false);

  const missingMac = classifyAuthStatus("MissingMac");
  assert.equal(missingMac.tone, "error");
  assert.equal(missingMac.authenticated, false);

  const keyMissing = classifyAuthStatus("KeyMissingForMac");
  assert.equal(keyMissing.tone, "error");
  assert.equal(keyMissing.authenticated, false);

  for (const unknown of ["", null, undefined, "UnknownStatus", "verified"]) {
    const res = classifyAuthStatus(unknown);
    assert.equal(res.tone, "error", `unexpected tone for ${String(unknown)}`);
    assert.equal(res.authenticated, false);
  }
});

test("classifyAnchorResult never maps MissingMac, KeyMissingForMac, or Unauthenticated to ok or 'Anchor Verified'", () => {
  const verified = classifyAnchorResult({
    ok: true,
    result: { version: 2, db_id: "7e30d24087e4cf26", auth_status: "Verified" },
  });
  assert.equal(verified.tone, "ok");
  assert.equal(verified.authenticated, true);

  const authenticated = classifyAnchorResult({
    ok: true,
    result: { version: 2, db_id: "7e30d24087e4cf26", auth_status: "Authenticated" },
  });
  assert.equal(authenticated.tone, "ok");
  assert.equal(authenticated.authenticated, true);

  const unauth = classifyAnchorResult({
    ok: true,
    result: { version: 2, db_id: "7e30d24087e4cf26", auth_status: "Unauthenticated" },
  });
  assert.equal(unauth.tone, "warn");
  assert.equal(unauth.authenticated, false);
  assert.ok(!unauth.label.includes("Anchor Verified"), unauth.label);

  const missingMac = classifyAnchorResult({
    ok: true,
    result: { version: 2, db_id: "7e30d24087e4cf26", auth_status: "MissingMac" },
  });
  assert.equal(missingMac.tone, "error");
  assert.equal(missingMac.authenticated, false);
  assert.notEqual(missingMac.tone, "ok");
  assert.ok(!missingMac.label.includes("Anchor Verified"), missingMac.label);

  const keyMissing = classifyAnchorResult({
    ok: true,
    result: { version: 2, db_id: "7e30d24087e4cf26", auth_status: "KeyMissingForMac" },
  });
  assert.equal(keyMissing.tone, "error");
  assert.equal(keyMissing.authenticated, false);
  assert.ok(!keyMissing.label.includes("Anchor Verified"), keyMissing.label);

  const missingField = classifyAnchorResult({
    ok: true,
    result: { version: 2, db_id: "7e30d24087e4cf26" },
  });
  assert.equal(missingField.tone, "error");
  assert.equal(missingField.authenticated, false);

  const tampered = classifyAnchorResult({
    ok: false,
    error: { code: "mac_mismatch", message: "anchor MAC does not verify" },
  });
  assert.equal(tampered.tone, "error");
  assert.equal(tampered.authenticated, false);
  assert.match(tampered.label, /mac_mismatch/);
});

test("classifyManifestResult requires authenticated v2 MAC and fails closed otherwise", () => {
  const okV2 = classifyManifestResult({
    ok: true,
    result: { valid: true, hmac_version: 2 },
  });
  assert.equal(okV2.tone, "ok");
  assert.equal(okV2.authenticated, true);

  const okWithAuth = classifyManifestResult({
    ok: true,
    result: { valid: true, hmac_version: 2, auth_status: "Authenticated" },
  });
  assert.equal(okWithAuth.tone, "ok");
  assert.equal(okWithAuth.authenticated, true);

  const unauth = classifyManifestResult({
    ok: true,
    result: { valid: true, hmac_version: 2, auth_status: "Unauthenticated" },
  });
  assert.equal(unauth.tone, "warn");
  assert.equal(unauth.authenticated, false);
  assert.ok(!unauth.label.includes("Manifest Verified"), unauth.label);

  const missingMac = classifyManifestResult({
    ok: true,
    result: { valid: true, hmac_version: 2, auth_status: "MissingMac" },
  });
  assert.equal(missingMac.tone, "error");
  assert.equal(missingMac.authenticated, false);
  assert.ok(!missingMac.label.includes("Manifest Verified"), missingMac.label);

  const keyMissing = classifyManifestResult({
    ok: true,
    result: { valid: true, hmac_version: 2, auth_status: "KeyMissingForMac" },
  });
  assert.equal(keyMissing.tone, "error");
  assert.equal(keyMissing.authenticated, false);

  const notValid = classifyManifestResult({
    ok: true,
    result: { valid: false, hmac_version: 2 },
  });
  assert.equal(notValid.tone, "error");
  assert.equal(notValid.authenticated, false);

  // Invalid manifest with Unauthenticated auth_status must remain error, never warn.
  const invalidUnauth = classifyManifestResult({
    ok: true,
    result: { valid: false, hmac_version: 2, auth_status: "Unauthenticated" },
  });
  assert.equal(invalidUnauth.tone, "error");
  assert.equal(invalidUnauth.authenticated, false);

  const wrongVersion = classifyManifestResult({
    ok: true,
    result: { valid: true, hmac_version: 0 },
  });
  assert.equal(wrongVersion.tone, "error");
  assert.equal(wrongVersion.authenticated, false);

  const invalidSig = classifyManifestResult({
    ok: false,
    error: { code: "invalid_signature", message: "manifest signature does not verify" },
  });
  assert.equal(invalidSig.tone, "error");
  assert.equal(invalidSig.authenticated, false);
  assert.match(invalidSig.label, /invalid_signature/);
});

test("classifyAuditChainResult and classifyOpResult catch non-passing ok:true payloads", () => {
  const validChain = classifyAuditChainResult({
    ok: true,
    result: { valid: true, findings: [] },
  });
  assert.equal(validChain.tone, "ok");

  const tamperedChain = classifyAuditChainResult({
    ok: true,
    result: { valid: false, findings: [{ kind: "hash_mismatch" }] },
  });
  assert.equal(tamperedChain.tone, "error");

  const boundedOverflow = classifyOpResult("add_bounded", {
    ok: true,
    result: { ok: false, value: "0" },
  });
  assert.equal(boundedOverflow.tone, "warn");

  const capacityBlocked = classifyOpResult("evaluate_capacity", {
    ok: true,
    result: { proposal: false, posting: "credit" },
  });
  assert.equal(capacityBlocked.tone, "warn");

  const proposalBlockedPostingAllowed = classifyOpResult("evaluate_capacity", {
    ok: true,
    result: { proposal: false, posting: "allow" },
  });
  assert.equal(proposalBlockedPostingAllowed.tone, "warn");
  assert.equal(proposalBlockedPostingAllowed.label, "Proposal Blocked (Posting Allowed)");

  const dualPending = classifyOpResult("dual_control_preflight", {
    ok: true,
    result: { route: "pending" },
  });
  assert.equal(dualPending.tone, "warn");

  const rewardDenied = classifyOpResult("calculate_reward", {
    ok: true,
    result: { amount: "0", uncapped: "100", binding: "budget", denied: true },
  });
  assert.equal(rewardDenied.tone, "warn");
});

test("parseJsonObjectField rejects foreign op keys and non-object JSON while pinning expectedOp", () => {
  const okNoOp = parseJsonObjectField('{"scope":"ledger"}', "export preflight JSON", "export_preflight");
  assert.deepEqual(okNoOp, { scope: "ledger", op: "export_preflight" });

  const okSameOp = parseJsonObjectField(
    '{"op":"export_preflight","scope":"ledger"}',
    "export preflight JSON",
    "export_preflight"
  );
  assert.deepEqual(okSameOp, { op: "export_preflight", scope: "ledger" });

  // Foreign "op" key must be rejected so pasted payloads cannot hijack another WASM op.
  assert.throws(
    () =>
      parseJsonObjectField(
        '{"op":"parse_amount","text":"1","decimals":2}',
        "export preflight JSON",
        "export_preflight"
      ),
    /Unexpected "op"/
  );
  assert.throws(
    () => parseJsonObjectField('{"op":null}', "dual-control JSON", "dual_control_preflight"),
    /Unexpected "op"/
  );

  // Non-object JSON values must be rejected.
  for (const raw of ["null", "[]", '"text"', "42", "true", "   "]) {
    assert.throws(
      () => parseJsonObjectField(raw, "test JSON", "export_preflight"),
      /must be a JSON object|must not be empty/
    );
  }
});

// ---------------------------------------------------------------------------
// 2. D13 Canonical minor-unit integer input validation
// ---------------------------------------------------------------------------

test("validateCanonicalInt64 rejects non-canonical strings (+5, 007, -0, decimals, out of range) with clear explanations", () => {
  for (const good of [
    "0",
    "5",
    "-42",
    "2550",
    "-9223372036854775808",
    "9223372036854775807",
  ]) {
    const res = validateCanonicalInt64(good, "amount");
    assert.equal(res.valid, true, `expected canonical int64 to pass: ${good}`);
    assert.equal(res.value, good);
  }

  const plusFive = validateCanonicalInt64("+5", "amount");
  assert.equal(plusFive.valid, false);
  assert.match(plusFive.message, /\+/);
  assert.match(plusFive.message, /canonical/i);

  const leadingZero = validateCanonicalInt64("007", "amount");
  assert.equal(leadingZero.valid, false);
  assert.match(leadingZero.message, /leading zero/i);
  assert.match(leadingZero.message, /canonical/i);

  const negZero = validateCanonicalInt64("-0", "amount");
  assert.equal(negZero.valid, false);
  assert.match(negZero.message, /-0/);

  for (const bad of [
    "",
    " 25",
    "25 ",
    "-05",
    "1,000",
    "25.50",
    "abc",
    "-9223372036854775809",
    "9223372036854775808",
  ]) {
    const res = validateCanonicalInt64(bad, "amount");
    assert.equal(res.valid, false, `expected rejection for ${JSON.stringify(bad)}`);
    assert.ok(res.message.length > 15, `expected helpful validation message for ${bad}`);
  }
});

// ---------------------------------------------------------------------------
// 3. Static site HTML / CSP / CDL branding / metadata / CSS checks
// ---------------------------------------------------------------------------

test("site/index.html preserves strict CSP, zero-CDN, CDL identity, accurate metadata, and complete controls", () => {
  const html = fs.readFileSync(path.join(siteDir, "index.html"), "utf8");
  const css = fs.readFileSync(path.join(siteDir, "styles.css"), "utf8");

  // Strict CSP & zero-CDN / zero inline JS or inline style handlers.
  assert.match(html, /Content-Security-Policy/);
  assert.match(html, /default-src 'self'/);
  assert.match(html, /script-src 'self' 'wasm-unsafe-eval'/);
  assert.match(html, /style-src 'self'/);
  assert.match(html, /object-src 'none'/);
  assert.match(html, /base-uri 'none'/);
  assert.match(html, /form-action 'none'/);

  // Zero inline <script> bodies, zero on*= attributes, zero style="" attributes.
  const scriptTags = [...html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/gi)];
  assert.ok(scriptTags.length >= 1, "expected module script tag");
  for (const [, attrs, body] of scriptTags) {
    assert.match(attrs, /\bsrc=["']\.\/[^"']+["']/);
    assert.equal(body.trim(), "", "inline <script> bodies are forbidden");
  }
  assert.equal(/\bon[a-z]+\s*=/i.test(html), false, "inline event handlers are forbidden");
  assert.equal(/\sstyle\s*=/i.test(html), false, "inline style attributes are forbidden");
  assert.equal(/<(?:script|link|img)\b[^>]+https?:\/\//i.test(html), false, "external CDN assets are forbidden");

  // Circuit Drift Labs identity & navigation.
  assert.match(html, /src="\.\/cdl-mark\.svg"/);
  assert.match(html, /https:\/\/djshellshoxxx\.github\.io\/circuitdriftlabs\//);
  assert.match(html, /https:\/\/djshellshoxxx\.github\.io\/circuitdriftlabs\/#projects/);
  assert.match(html, /id="theme-toggle"/);

  // Accurate SDK crate table (all 8 crates), MSRV copy, and 5-export WASM ABI copy.
  for (const crate of [
    "circula-core",
    "circula-econ",
    "circula-crypto",
    "circula-sdk",
    "circula-wasm",
    "circula-verify",
    "circula-client",
    "circula-conformance",
  ]) {
    assert.ok(html.includes(`<code>${crate}</code>`), `missing crate in index.html: ${crate}`);
  }
  assert.match(html, /1\.81\+/);
  assert.match(html, /1\.85\+/);
  assert.match(html, /zeroize.*1\.9\.2|1\.9\.2.*zeroize/i);
  assert.match(html, /5 exports|5-export/i);
  assert.match(html, /pure[\s/]+unwired|unwired protocol math/i);

  // Accessible tabs & panels match 1:1.
  const tabControls = [...html.matchAll(/role="tab"[^>]*aria-controls="([^"]+)"/g)].map(
    (m) => m[1]
  );
  const panelIds = [...html.matchAll(/id="([^"]+)"[^>]*role="tabpanel"/g)].map((m) => m[1]);
  assert.ok(tabControls.length >= 7, "expected expanded verifier tabs");
  assert.deepEqual(tabControls, panelIds, "every tab aria-controls must match a tabpanel id");

  // Every data-sample button references a real SAMPLES key; every data-clear button references a real form id.
  const sampleButtons = [...html.matchAll(/data-sample="([^"]+)"/g)].map((m) => m[1]);
  assert.ok(sampleButtons.length >= 22, "expected sample buttons for all 21 WASM ops + quorum");
  for (const key of sampleButtons) {
    assert.ok(
      Object.prototype.hasOwnProperty.call(SAMPLES, key),
      `data-sample="${key}" missing from SAMPLES`
    );
  }
  const clearButtons = [...html.matchAll(/data-clear="([^"]+)"/g)].map((m) => m[1]);
  assert.equal(
    clearButtons.length,
    sampleButtons.length,
    "every verifier form with a sample button should also provide a Clear button"
  );
  for (const formId of clearButtons) {
    assert.ok(html.includes(`id="${formId}"`), `data-clear="${formId}" target missing`);
  }

  // Stylesheet defines distinct ok, warn, and err result styles and allows .op-badge wrapping.
  assert.match(css, /\.result-ok\b/);
  assert.match(css, /\.result-warn\b/);
  assert.match(css, /\.result-err\b/);
  const opBadgeBlock = css.match(/\.op-badge\s*\{[^}]*\}/);
  assert.ok(opBadgeBlock, "missing .op-badge CSS block");
  assert.equal(
    /white-space\s*:\s*nowrap/i.test(opBadgeBlock[0]),
    false,
    ".op-badge must allow wrapping on narrow viewports"
  );

  // Every DOM element ID referenced in site/app.js must exist in site/index.html,
  // and no form handler may spread user JSON after setting `op`.
  const appJs = fs.readFileSync(path.join(siteDir, "app.js"), "utf8");
  assert.equal(
    /\{\s*op\s*:\s*["'][^"']+["']\s*,\s*\.\.\./.test(appJs),
    false,
    "site/app.js must never place untrusted spread after `op:`"
  );
  const referencedIds = new Set([
    ...[...appJs.matchAll(/document\.getElementById\("([^"]+)"\)/g)].map((m) => m[1]),
    ...[...appJs.matchAll(/\bsetVal\("([^"]+)"/g)].map((m) => m[1]),
  ]);
  assert.ok(referencedIds.size >= 40, `expected >= 40 referenced DOM IDs, got ${referencedIds.size}`);
  for (const id of referencedIds) {
    assert.ok(
      html.includes(`id="${id}"`),
      `site/app.js references id="${id}" which is missing from site/index.html`
    );
  }

  // VIS-001 copy guard across every text asset in site/.
  const vis001Rules = [
    /\bredeem(?:able|ed|ing|s)?\b/i,
    /\bcash[\s-]+out\b/i,
    /\bguaranteed\s+value\b/i,
    /\binvestment(?:s)?\b/i,
  ];
  for (const name of fs.readdirSync(siteDir)) {
    if (!/\.(html|js|css|md)$/i.test(name)) {
      continue;
    }
    const content = fs.readFileSync(path.join(siteDir, name), "utf8");
    for (const rule of vis001Rules) {
      assert.equal(
        rule.test(content),
        false,
        `VIS-001 prohibited wording (${rule}) found in site/${name}`
      );
    }
  }
});

// ---------------------------------------------------------------------------
// 4. Live circula_wasm.wasm ABI & full default-sample + negative-sample suite
// ---------------------------------------------------------------------------

test("circula_wasm.wasm exposes exactly 5 ABI exports and zero host imports", async () => {
  const { module, exports } = await getWasm();
  assert.deepEqual(WebAssembly.Module.imports(module), [], "WASM module must have zero host imports");
  const exportNames = WebAssembly.Module.exports(module)
    .map((e) => e.name)
    .sort();
  assert.deepEqual(exportNames, [
    "circula_alloc",
    "circula_dealloc",
    "circula_eval_json",
    "circula_last_len",
    "memory",
  ]);
  assert.ok(exports.memory instanceof WebAssembly.Memory);
});

test("all 21 compiled circula-wasm operations have default samples and pass live against circula_wasm.wasm", async () => {
  const expectedOps = [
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
  ];

  assert.deepEqual([...WASM_OPERATIONS].sort(), [...expectedOps].sort());

  for (const op of expectedOps) {
    const req = buildWasmRequestFromSample(op);
    assert.equal(req.op, op, `sample builder returned wrong op for ${op}`);
    const resp = await evalWasm(req);
    assert.equal(resp.ok, true, `default sample for ${op} failed: ${JSON.stringify(resp)}`);
    const status = classifyOpResult(op, resp);
    assert.equal(
      status.tone,
      "ok",
      `default sample for ${op} expected ok tone, got ${JSON.stringify(status)} for ${JSON.stringify(resp)}`
    );
  }
});

test("live WASM verify_anchor_v2 produces Verified, Unauthenticated, MissingMac, KeyMissingForMac, and mac_mismatch classified honestly", async () => {
  const signedReq = buildWasmRequestFromSample("verify_anchor_v2");
  const signedAnchorObj = JSON.parse(signedReq.anchor);
  const unsignedAnchorObj = { ...signedAnchorObj };
  delete unsignedAnchorObj.mac;

  // 1. Verified (signed + valid key, both compact and pretty-printed textarea JSON) -> ok
  const verifiedResp = await evalWasm(signedReq);
  assert.equal(verifiedResp.ok, true);
  assert.equal(verifiedResp.result.auth_status, "Verified");
  assert.equal(classifyAnchorResult(verifiedResp).tone, "ok");

  const prettyVerifiedResp = await evalWasm({
    op: "verify_anchor_v2",
    anchor: JSON.stringify(signedAnchorObj, null, 2),
    key_hex: signedReq.key_hex,
  });
  assert.equal(prettyVerifiedResp.ok, true);
  assert.equal(prettyVerifiedResp.result.auth_status, "Verified");
  assert.equal(classifyAnchorResult(prettyVerifiedResp).tone, "ok");

  // 2. Unauthenticated (no MAC, no key) -> warn (amber)
  const unauthResp = await evalWasm({
    op: "verify_anchor_v2",
    anchor: JSON.stringify(unsignedAnchorObj),
  });
  assert.equal(unauthResp.ok, true);
  assert.equal(unauthResp.result.auth_status, "Unauthenticated");
  const unauthClass = classifyAnchorResult(unauthResp);
  assert.equal(unauthClass.tone, "warn");
  assert.equal(unauthClass.authenticated, false);

  // 3. MissingMac (key supplied, anchor has no MAC) -> error (red), NEVER ok
  const missingMacResp = await evalWasm({
    op: "verify_anchor_v2",
    anchor: JSON.stringify(unsignedAnchorObj),
    key_hex: signedReq.key_hex,
  });
  assert.equal(missingMacResp.ok, true);
  assert.equal(missingMacResp.result.auth_status, "MissingMac");
  const missingMacClass = classifyAnchorResult(missingMacResp);
  assert.equal(missingMacClass.tone, "error");
  assert.equal(missingMacClass.authenticated, false);
  assert.ok(!missingMacClass.label.includes("Anchor Verified"));

  // 4. KeyMissingForMac (anchor has MAC, no key supplied) -> error (red), NEVER ok
  const keyMissingResp = await evalWasm({
    op: "verify_anchor_v2",
    anchor: JSON.stringify(signedAnchorObj),
  });
  assert.equal(keyMissingResp.ok, true);
  assert.equal(keyMissingResp.result.auth_status, "KeyMissingForMac");
  const keyMissingClass = classifyAnchorResult(keyMissingResp);
  assert.equal(keyMissingClass.tone, "error");
  assert.equal(keyMissingClass.authenticated, false);

  // 5. Tampered anchor with key -> mac_mismatch error (red)
  const tamperedResp = await evalWasm({
    op: "verify_anchor_v2",
    anchor: JSON.stringify({ ...signedAnchorObj, db_id: "0000000000000000" }),
    key_hex: signedReq.key_hex,
  });
  assert.equal(tamperedResp.ok, false);
  assert.equal(tamperedResp.error.code, "mac_mismatch");
  assert.equal(classifyAnchorResult(tamperedResp).tone, "error");
});

test("live WASM negative/tampered samples fail as expected across manifest, audit chain, checkpoint, money, and preflights", async () => {
  // Tampered & stripped manifest
  const manifestReq = buildWasmRequestFromSample("verify_manifest_v2");
  const badManifest = await evalWasm({
    ...manifestReq,
    manifest: { ...manifestReq.manifest, bytes: manifestReq.manifest.bytes + 1 },
  });
  assert.equal(badManifest.ok, false);
  assert.equal(badManifest.error.code, "invalid_signature");
  assert.equal(classifyManifestResult(badManifest).tone, "error");

  const strippedManifest = await evalWasm({
    ...manifestReq,
    manifest: { ...manifestReq.manifest, hmac_sha256: "" },
  });
  assert.equal(strippedManifest.ok, false);
  assert.equal(strippedManifest.error.code, "missing_signature");
  assert.equal(classifyManifestResult(strippedManifest).tone, "error");

  // Tampered audit chain returns ok:true, result.valid:false -> classified as error
  const chainReq = buildWasmRequestFromSample("verify_audit_chain");
  const tamperedChain = await evalWasm({
    ...chainReq,
    events: [{ ...chainReq.events[0], reason: "tampered reason" }],
  });
  assert.equal(tamperedChain.ok, true);
  assert.equal(tamperedChain.result.valid, false);
  assert.equal(classifyAuditChainResult(tamperedChain).tone, "error");

  // Non-canonical format_amount inputs rejected by WASM as well as client validation
  for (const badAmount of ["+5", "007", "-0"]) {
    const fmtErr = await evalWasm({ op: "format_amount", amount: badAmount, decimals: 2 });
    assert.equal(fmtErr.ok, false);
    assert.equal(fmtErr.error.code, "invalid_request");
  }

  // Tampered single Ed25519 checkpoint
  const cpReq = buildWasmRequestFromSample("verify_checkpoint_ed25519");
  const badCp = await evalWasm({
    ...cpReq,
    checkpoint: {
      ...cpReq.checkpoint,
      payload: { ...cpReq.checkpoint.payload, audit_seq: cpReq.checkpoint.payload.audit_seq + 1 },
    },
  });
  assert.equal(badCp.ok, false);
  assert.equal(badCp.error.code, "invalid_signature");

  // Preflight refusal checks (fail-closed ok:false)
  const dcRefused = await evalWasm({
    ...buildWasmRequestFromSample("dual_control_preflight"),
    command: "direct",
    threshold: "100",
    amount: "101",
    history: [],
  });
  assert.equal(dcRefused.ok, false);
  assert.equal(dcRefused.error.code, "approval-required");

  const disputeRefused = await evalWasm({
    ...buildWasmRequestFromSample("dispute_preflight"),
    participation: ["party"],
  });
  assert.equal(disputeRefused.ok, false);
  assert.equal(disputeRefused.error.code, "forbidden");

  const exportRefused = await evalWasm({
    ...buildWasmRequestFromSample("export_preflight"),
    scope: "ledger",
    facts: { ...buildWasmRequestFromSample("export_preflight").facts, admin: false },
  });
  assert.equal(exportRefused.ok, false);
  assert.equal(exportRefused.error.code, "forbidden");

  const netRefused = await evalWasm({
    ...buildWasmRequestFromSample("network_access_preflight"),
    binding: { only: "net-other" },
  });
  assert.equal(netRefused.ok, false);
  assert.equal(netRefused.error.code, "not-found");
});

test("M-of-N Quorum Checkpoint verifier passes valid 2-of-3 and rejects shortfall, duplicates, key aliasing, unknown signers, and forgeries against live WASM", async () => {
  const sample = SAMPLES.verify_checkpoint_quorum;

  // Valid 2-of-3 quorum
  const ok = await verifyCheckpointQuorum(sample, evalWasm);
  assert.equal(ok.ok, true, `quorum sample failed: ${JSON.stringify(ok)}`);
  assert.equal(ok.result.valid, true);
  assert.equal(ok.result.threshold, 2);
  assert.equal(ok.result.total_trusted, 3);
  assert.deepEqual(ok.result.verified_signers, ["operator-alpha", "operator-beta"]);

  // Insufficient quorum (1-of-3 when threshold=2)
  const shortQ = await verifyCheckpointQuorum(
    {
      ...sample,
      checkpoint: {
        ...sample.checkpoint,
        attestations: [sample.checkpoint.attestations[0]],
      },
    },
    evalWasm
  );
  assert.equal(shortQ.ok, false);
  assert.equal(shortQ.error.code, "insufficient_quorum");

  // Duplicate signer attestation
  const dupSigner = await verifyCheckpointQuorum(
    {
      ...sample,
      checkpoint: {
        ...sample.checkpoint,
        attestations: [
          sample.checkpoint.attestations[0],
          sample.checkpoint.attestations[0],
        ],
      },
    },
    evalWasm
  );
  assert.equal(dupSigner.ok, false);
  assert.equal(dupSigner.error.code, "duplicate_signer");

  // Duplicate trusted public key aliasing under second signer_id
  const aliasedKey = await verifyCheckpointQuorum(
    {
      ...sample,
      trusted_signers: [
        sample.trusted_signers[0],
        {
          signer_id: "operator-alias",
          public_key_hex: sample.trusted_signers[0].public_key_hex.toUpperCase(),
        },
      ],
    },
    evalWasm
  );
  assert.equal(aliasedKey.ok, false);
  assert.equal(aliasedKey.error.code, "duplicate_trusted_public_key");

  // Unknown signer
  const unknownSigner = await verifyCheckpointQuorum(
    {
      ...sample,
      checkpoint: {
        ...sample.checkpoint,
        attestations: [
          ...sample.checkpoint.attestations,
          {
            signer_id: "rogue-signer",
            signature_hex: sample.checkpoint.attestations[0].signature_hex,
          },
        ],
      },
    },
    evalWasm
  );
  assert.equal(unknownSigner.ok, false);
  assert.equal(unknownSigner.error.code, "unknown_signer");

  // Forged signature (tampered payload)
  const forged = await verifyCheckpointQuorum(
    {
      ...sample,
      checkpoint: {
        ...sample.checkpoint,
        payload: { ...sample.checkpoint.payload, audit_seq: sample.checkpoint.payload.audit_seq + 1 },
      },
    },
    evalWasm
  );
  assert.equal(forged.ok, false);
  assert.equal(forged.error.code, "invalid_signature");

  // (a) Non-attesting 3rd trusted signer with weak torsion key ("00".repeat(32))
  // MUST be rejected upfront as invalid_public_key even when 2 valid signers attest.
  const weakUnusedKey = await verifyCheckpointQuorum(
    {
      ...sample,
      trusted_signers: [
        sample.trusted_signers[0],
        sample.trusted_signers[1],
        { signer_id: "operator-gamma", public_key_hex: "00".repeat(32) },
      ],
    },
    evalWasm
  );
  assert.equal(weakUnusedKey.ok, false);
  assert.equal(weakUnusedKey.error.code, "invalid_public_key");

  // (a2) Non-attesting 3rd trusted signer with non-canonical y >= 2^255 - 19
  // MUST also be rejected as invalid_public_key.
  const nonCanonicalUnusedKey = await verifyCheckpointQuorum(
    {
      ...sample,
      trusted_signers: [
        sample.trusted_signers[0],
        sample.trusted_signers[1],
        { signer_id: "operator-gamma", public_key_hex: "ff".repeat(31) + "7f" },
      ],
    },
    evalWasm
  );
  assert.equal(nonCanonicalUnusedKey.ok, false);
  assert.equal(nonCanonicalUnusedKey.error.code, "invalid_public_key");

  // (b) Forged 3rd *trusted* attestation AFTER threshold M=2 is met MUST be rejected.
  const forgedThirdTrusted = await verifyCheckpointQuorum(
    {
      ...sample,
      checkpoint: {
        ...sample.checkpoint,
        attestations: [
          ...sample.checkpoint.attestations,
          {
            signer_id: "operator-gamma",
            signature_hex: sample.checkpoint.attestations[0].signature_hex,
          },
        ],
      },
    },
    evalWasm
  );
  assert.equal(forgedThirdTrusted.ok, false);
  assert.equal(forgedThirdTrusted.error.code, "invalid_signature");
  assert.equal(forgedThirdTrusted.error.signer_id, "operator-gamma");

  // (c) Attestation carrying a mismatched att.payload MUST be rejected as payload_mismatch.
  const mismatchedAttPayload = await verifyCheckpointQuorum(
    {
      ...sample,
      checkpoint: {
        ...sample.checkpoint,
        attestations: [
          {
            ...sample.checkpoint.attestations[0],
            payload: {
              ...sample.checkpoint.payload,
              audit_seq: sample.checkpoint.payload.audit_seq + 1,
            },
          },
          sample.checkpoint.attestations[1],
        ],
      },
    },
    evalWasm
  );
  assert.equal(mismatchedAttPayload.ok, false);
  assert.equal(mismatchedAttPayload.error.code, "payload_mismatch");

  // (d) Whitespace-padded public_key_hex or signature_hex inside JSON must NOT be silently trimmed.
  const paddedPubKey = await verifyCheckpointQuorum(
    {
      ...sample,
      trusted_signers: [
        {
          ...sample.trusted_signers[0],
          public_key_hex: ` ${sample.trusted_signers[0].public_key_hex} `,
        },
        sample.trusted_signers[1],
        sample.trusted_signers[2],
      ],
    },
    evalWasm
  );
  assert.equal(paddedPubKey.ok, false);
  assert.equal(paddedPubKey.error.code, "invalid_public_key");

  const paddedSig = await verifyCheckpointQuorum(
    {
      ...sample,
      checkpoint: {
        ...sample.checkpoint,
        attestations: [
          {
            ...sample.checkpoint.attestations[0],
            signature_hex: ` ${sample.checkpoint.attestations[0].signature_hex} `,
          },
          sample.checkpoint.attestations[1],
        ],
      },
    },
    evalWasm
  );
  assert.equal(paddedSig.ok, false);
  assert.equal(paddedSig.error.code, "invalid_signature_encoding");

  // (e) Non-plain-object checkpoint.payload (array / primitive) MUST be rejected.
  for (const badPayload of [[], "not-an-object", 42]) {
    const bad = await verifyCheckpointQuorum(
      {
        ...sample,
        checkpoint: { ...sample.checkpoint, payload: badPayload },
      },
      evalWasm
    );
    assert.equal(bad.ok, false);
    assert.equal(bad.error.code, "invalid_request");
  }
});
