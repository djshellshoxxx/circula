// CPS-013 §6.3 M-of-N Ed25519 Quorum Checkpoint verifier.
// Composes strict single-signer `verify_checkpoint_ed25519` calls against
// circula_wasm.wasm while enforcing all quorum policy invariants:
//   - non-empty unique trusted signer IDs
//   - strictly distinct canonical non-torsion Ed25519 public keys (all trusted
//     signers validated upfront via WASM `Ed25519PublicKey::from_hex`, no aliasing)
//   - valid threshold (1 <= M <= N)
//   - plain-object checkpoint payload and optional attestation payload equality
//   - non-empty, unique, trusted attestation signers (strict untrimmed hex)
//   - strict WASM Ed25519 + payload-invariant verification on EVERY attestation
//   - verified signer count >= threshold

const HEX64_RE = /^[0-9a-fA-F]{64}$/;

const KEY_PROBE_PAYLOAD = Object.freeze({
  network_id: "",
  audit_seq: 0,
  audit_hash: "",
  ledger_seq: 0,
  backup_seq: 0,
  created_at_ms: 0,
});

function isPlainObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function deepEqualJson(a, b) {
  if (a === b) {
    return true;
  }
  if (a === null || b === null || typeof a !== "object" || typeof b !== "object") {
    return false;
  }
  const aIsArr = Array.isArray(a);
  const bIsArr = Array.isArray(b);
  if (aIsArr !== bIsArr) {
    return false;
  }
  if (aIsArr) {
    if (a.length !== b.length) {
      return false;
    }
    for (let i = 0; i < a.length; i += 1) {
      if (!deepEqualJson(a[i], b[i])) {
        return false;
      }
    }
    return true;
  }
  const keysA = Object.keys(a);
  const keysB = Object.keys(b);
  if (keysA.length !== keysB.length) {
    return false;
  }
  for (const key of keysA) {
    if (!Object.prototype.hasOwnProperty.call(b, key)) {
      return false;
    }
    if (!deepEqualJson(a[key], b[key])) {
      return false;
    }
  }
  return true;
}

function errResp(code, message, extra = {}) {
  return {
    ok: false,
    error: { code, message, ...extra },
  };
}

/**
 * Verifies an M-of-N QuorumCheckpoint by composing `verify_checkpoint_ed25519`
 * calls via `evalFn`.
 *
 * @param {{
 *   trusted_signers: Array<{ signer_id: string, public_key_hex: string }>,
 *   threshold: number,
 *   checkpoint: { payload: object, attestations: Array<{ signer_id: string, signature_hex: string, payload?: object }> }
 * }} input
 * @param {(req: object) => Promise<object>} evalFn
 * @returns {Promise<object>}
 */
export async function verifyCheckpointQuorum(input, evalFn) {
  if (!isPlainObject(input)) {
    return errResp("invalid_request", "Quorum request must be a JSON object.");
  }
  const { trusted_signers, threshold, checkpoint } = input;

  if (!Array.isArray(trusted_signers)) {
    return errResp(
      "invalid_request",
      "trusted_signers must be an array of { signer_id, public_key_hex } objects."
    );
  }
  if (!isPlainObject(checkpoint) || !isPlainObject(checkpoint.payload)) {
    return errResp(
      "invalid_request",
      "checkpoint must be an object containing a JSON object payload and attestations."
    );
  }
  if (!Array.isArray(checkpoint.attestations)) {
    return errResp(
      "invalid_request",
      "checkpoint.attestations must be an array of { signer_id, signature_hex } objects."
    );
  }

  const trustedMap = new Map();
  const seenKeys = new Set();

  for (const entry of trusted_signers) {
    if (!isPlainObject(entry)) {
      return errResp("invalid_request", "Each trusted_signers entry must be an object.");
    }
    const signerId = typeof entry.signer_id === "string" ? entry.signer_id : "";
    if (!signerId) {
      return errResp("empty_signer_id", "Trusted signer_id must not be empty.");
    }
    if (trustedMap.has(signerId)) {
      return errResp(
        "duplicate_trusted_signer",
        `Duplicate trusted signer_id: ${signerId}`
      );
    }
    const rawKey = typeof entry.public_key_hex === "string" ? entry.public_key_hex : "";
    if (!HEX64_RE.test(rawKey)) {
      return errResp(
        "invalid_public_key",
        `Trusted signer ${signerId} has an invalid 64-hex Ed25519 public key.`
      );
    }

    // Validate EVERY trusted signer's Ed25519 public key upfront via WASM
    // (`Ed25519PublicKey::from_hex` runs before signature decoding, so a valid
    // canonical non-torsion key returns `invalid_signature_encoding` on an empty
    // signature while weak torsion / non-canonical keys fail with `invalid_public_key`).
    const probeResp = await evalFn({
      op: "verify_checkpoint_ed25519",
      public_key_hex: rawKey,
      expected_signer_id: signerId,
      checkpoint: {
        payload: KEY_PROBE_PAYLOAD,
        signer_id: signerId,
        signature_hex: "",
      },
    });
    if (!probeResp || probeResp.ok !== false || probeResp.error?.code !== "invalid_signature_encoding") {
      const code = probeResp?.error?.code || "invalid_public_key";
      const detail =
        probeResp?.error?.message ||
        `Trusted signer ${signerId} failed Ed25519 public key validation.`;
      return errResp(code, `Trusted signer "${signerId}" public key rejected: ${detail}`, {
        signer_id: signerId,
      });
    }

    const normKey = rawKey.toLowerCase();
    if (seenKeys.has(normKey)) {
      return errResp(
        "duplicate_trusted_public_key",
        "The same Ed25519 public key cannot be registered under multiple trusted signer IDs."
      );
    }
    seenKeys.add(normKey);
    trustedMap.set(signerId, normKey);
  }

  const totalTrusted = trustedMap.size;
  if (!Number.isInteger(threshold) || threshold < 1 || threshold > totalTrusted) {
    return errResp(
      "invalid_threshold",
      `Quorum threshold (${String(threshold)}) must be an integer between 1 and total_trusted (${totalTrusted}).`
    );
  }

  const seenAttestations = new Set();
  const verifiedSigners = [];

  for (const att of checkpoint.attestations) {
    if (!isPlainObject(att)) {
      return errResp("invalid_request", "Each attestation must be an object.");
    }
    const signerId = typeof att.signer_id === "string" ? att.signer_id : "";
    if (!signerId) {
      return errResp("empty_signer_id", "Attestation signer_id must not be empty.");
    }
    if (seenAttestations.has(signerId)) {
      return errResp(
        "duplicate_signer",
        `Duplicate attestation from signer_id: ${signerId}`
      );
    }
    seenAttestations.add(signerId);

    if (Object.prototype.hasOwnProperty.call(att, "payload") && att.payload !== undefined) {
      if (!isPlainObject(att.payload) || !deepEqualJson(att.payload, checkpoint.payload)) {
        return errResp(
          "payload_mismatch",
          `Attestation for "${signerId}" carries a payload that does not match checkpoint.payload.`,
          { signer_id: signerId }
        );
      }
    }

    const publicKeyHex = trustedMap.get(signerId);
    if (!publicKeyHex) {
      return errResp(
        "unknown_signer",
        `Attestation signer_id "${signerId}" is not in trusted_signers.`
      );
    }

    if (typeof att.signature_hex !== "string") {
      return errResp(
        "invalid_signature_encoding",
        `Attestation for "${signerId}" must supply signature_hex as a string.`,
        { signer_id: signerId }
      );
    }

    const singleResp = await evalFn({
      op: "verify_checkpoint_ed25519",
      public_key_hex: publicKeyHex,
      expected_signer_id: signerId,
      checkpoint: {
        payload: checkpoint.payload,
        signer_id: signerId,
        signature_hex: att.signature_hex,
      },
    });

    if (!singleResp || singleResp.ok !== true || singleResp.result?.valid !== true) {
      const code = singleResp?.error?.code || "invalid_signature";
      const detailMsg = singleResp?.error?.message || "signature verification failed";
      return errResp(
        code,
        `Attestation for "${signerId}" failed: ${detailMsg}`,
        { signer_id: signerId }
      );
    }

    verifiedSigners.push(signerId);
  }

  if (verifiedSigners.length < threshold) {
    return errResp(
      "insufficient_quorum",
      `Verified ${verifiedSigners.length} of ${threshold} required trusted signatures (out of ${totalTrusted} trusted signers).`
    );
  }

  return {
    ok: true,
    result: {
      valid: true,
      verified_signers: verifiedSigners,
      threshold,
      total_trusted: totalTrusted,
      via_wasm_op: "verify_checkpoint_ed25519",
    },
  };
}
