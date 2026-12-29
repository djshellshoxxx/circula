// CPS-013 §6.3 M-of-N Ed25519 Quorum Checkpoint verifier.
// Composes strict single-signer `verify_checkpoint_ed25519` calls against
// circula_wasm.wasm while enforcing all quorum policy invariants:
//   - non-empty unique trusted signer IDs
//   - strictly distinct canonical Ed25519 public keys (no key aliasing)
//   - valid threshold (1 <= M <= N)
//   - non-empty, unique, trusted attestation signers
//   - strict WASM Ed25519 + payload-invariant verification on every attestation
//   - verified signer count >= threshold

const HEX64_RE = /^[0-9a-fA-F]{64}$/;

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
 *   checkpoint: { payload: object, attestations: Array<{ signer_id: string, signature_hex: string }> }
 * }} input
 * @param {(req: object) => Promise<object>} evalFn
 * @returns {Promise<object>}
 */
export async function verifyCheckpointQuorum(input, evalFn) {
  if (!input || typeof input !== "object") {
    return errResp("invalid_request", "Quorum request must be a JSON object.");
  }
  const { trusted_signers, threshold, checkpoint } = input;

  if (!Array.isArray(trusted_signers)) {
    return errResp(
      "invalid_request",
      "trusted_signers must be an array of { signer_id, public_key_hex } objects."
    );
  }
  if (!checkpoint || typeof checkpoint !== "object" || !checkpoint.payload) {
    return errResp(
      "invalid_request",
      "checkpoint must be an object containing payload and attestations."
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
    if (!entry || typeof entry !== "object") {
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
    const rawKey = typeof entry.public_key_hex === "string" ? entry.public_key_hex.trim() : "";
    if (!HEX64_RE.test(rawKey)) {
      return errResp(
        "invalid_public_key",
        `Trusted signer ${signerId} has an invalid 64-hex Ed25519 public key.`
      );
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
    if (!att || typeof att !== "object") {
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

    const publicKeyHex = trustedMap.get(signerId);
    if (!publicKeyHex) {
      return errResp(
        "unknown_signer",
        `Attestation signer_id "${signerId}" is not in trusted_signers.`
      );
    }

    const sigHex = typeof att.signature_hex === "string" ? att.signature_hex.trim() : "";
    const singleResp = await evalFn({
      op: "verify_checkpoint_ed25519",
      public_key_hex: publicKeyHex,
      expected_signer_id: signerId,
      checkpoint: {
        payload: checkpoint.payload,
        signer_id: signerId,
        signature_hex: sigHex,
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
