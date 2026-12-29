// Pure status classification and canonical minor-unit input validation for
// the Circula in-browser WASM verifier. Zero DOM dependencies so Node tests
// import and verify the exact production logic directly.

const I64_MIN = -9223372036854775808n;
const I64_MAX = 9223372036854775807n;
const CANONICAL_INT_RE = /^(0|-?[1-9][0-9]*)$/;

/**
 * Classifies a MAC authentication status string into an honest visual tone:
 * - "ok" (green) ONLY when MAC authentication actually verified.
 * - "warn" (amber) when neither MAC nor key was supplied (structure-only).
 * - "error" (red) for MissingMac, KeyMissingForMac, or any unknown value.
 *
 * @param {unknown} authStatus
 * @returns {{ tone: "ok" | "warn" | "error", authenticated: boolean, label: string }}
 */
export function classifyAuthStatus(authStatus) {
  switch (authStatus) {
    case "Verified":
    case "Authenticated":
      return {
        tone: "ok",
        authenticated: true,
        label: "Authenticated (MAC Verified)",
      };
    case "Unauthenticated":
      return {
        tone: "warn",
        authenticated: false,
        label: "Structure Valid — Unauthenticated (No MAC or Key)",
      };
    case "MissingMac":
      return {
        tone: "error",
        authenticated: false,
        label: "Unauthenticated — Missing MAC (Key Supplied)",
      };
    case "KeyMissingForMac":
      return {
        tone: "error",
        authenticated: false,
        label: "Unverified — Key Required for MAC",
      };
    default:
      return {
        tone: "error",
        authenticated: false,
        label: "Unverified — Unknown Authentication Status",
      };
  }
}

/**
 * Classifies a `verify_anchor_v2` WASM response.
 * Never returns tone "ok" or "Anchor Verified" unless MAC verification passed.
 *
 * @param {any} resp
 * @returns {{ tone: "ok" | "warn" | "error", authenticated: boolean, label: string }}
 */
export function classifyAnchorResult(resp) {
  if (!resp || resp.ok !== true) {
    const code = resp?.error?.code || "error";
    return {
      tone: "error",
      authenticated: false,
      label: `Rejected (${code})`,
    };
  }

  const authStatus = resp.result?.auth_status;
  switch (authStatus) {
    case "Verified":
    case "Authenticated":
      return {
        tone: "ok",
        authenticated: true,
        label: "Anchor Authenticated (MAC Verified)",
      };
    case "Unauthenticated":
      return {
        tone: "warn",
        authenticated: false,
        label: "Anchor Structure Valid — Unauthenticated (No MAC or Key)",
      };
    case "MissingMac":
      return {
        tone: "error",
        authenticated: false,
        label: "Anchor Unauthenticated — Missing MAC (Key Supplied)",
      };
    case "KeyMissingForMac":
      return {
        tone: "error",
        authenticated: false,
        label: "Anchor Unverified — Key Missing for MAC",
      };
    default:
      return {
        tone: "error",
        authenticated: false,
        label: "Anchor Unverified — Missing or Unknown Auth Status",
      };
  }
}

/**
 * Classifies a `verify_manifest_v2` WASM response.
 * Requires `ok: true`, `result.valid === true`, `result.hmac_version === 2`,
 * and (if an `auth_status` field is present) an authenticated status.
 *
 * @param {any} resp
 * @returns {{ tone: "ok" | "warn" | "error", authenticated: boolean, label: string }}
 */
export function classifyManifestResult(resp) {
  if (!resp || resp.ok !== true) {
    const code = resp?.error?.code || "error";
    return {
      tone: "error",
      authenticated: false,
      label: `Rejected (${code})`,
    };
  }

  const result = resp.result;
  if (result?.valid !== true || result?.hmac_version !== 2) {
    return {
      tone: "error",
      authenticated: false,
      label: "Manifest Not Authenticated",
    };
  }

  if (Object.prototype.hasOwnProperty.call(result, "auth_status")) {
    const authClass = classifyAuthStatus(result.auth_status);
    if (!authClass.authenticated) {
      return {
        tone: authClass.tone,
        authenticated: false,
        label: `Manifest ${authClass.label}`,
      };
    }
  }

  return {
    tone: "ok",
    authenticated: true,
    label: "Manifest Authenticated (HMAC-v2)",
  };
}

/**
 * Classifies a `verify_audit_chain` WASM response.
 * A tampered chain returns `ok: true` with `result.valid: false` and findings.
 *
 * @param {any} resp
 * @returns {{ tone: "ok" | "warn" | "error", label: string }}
 */
export function classifyAuditChainResult(resp) {
  if (!resp || resp.ok !== true) {
    const code = resp?.error?.code || "error";
    return { tone: "error", label: `Rejected (${code})` };
  }
  const findings = Array.isArray(resp.result?.findings) ? resp.result.findings : null;
  if (resp.result?.valid === true && findings && findings.length === 0) {
    return { tone: "ok", label: "Audit Chain Verified" };
  }
  const count = findings ? findings.length : "unknown";
  return {
    tone: "error",
    label: `Audit Chain Invalid (${count} finding${count === 1 ? "" : "s"})`,
  };
}

/**
 * Classifies any `circula_wasm` operation response into a visual tone and label.
 *
 * @param {string} op
 * @param {any} resp
 * @param {string} [defaultOkLabel]
 * @returns {{ tone: "ok" | "warn" | "error", label: string, authenticated?: boolean }}
 */
export function classifyOpResult(op, resp, defaultOkLabel = "OK") {
  if (op === "verify_anchor_v2") {
    return classifyAnchorResult(resp);
  }
  if (op === "verify_manifest_v2") {
    return classifyManifestResult(resp);
  }
  if (op === "verify_audit_chain") {
    return classifyAuditChainResult(resp);
  }

  if (!resp || resp.ok !== true) {
    const code = resp?.error?.code || "error";
    return { tone: "error", label: `Rejected (${code})` };
  }

  switch (op) {
    case "verify_checkpoint_ed25519":
    case "verify_checkpoint_quorum":
      if (resp.result?.valid === true) {
        return {
          tone: "ok",
          label:
            op === "verify_checkpoint_quorum"
              ? "Quorum Verified"
              : defaultOkLabel || "Signature Verified",
        };
      }
      return { tone: "error", label: "Checkpoint Not Verified" };

    case "add_bounded":
      if (resp.result?.ok === true) {
        return { tone: "ok", label: defaultOkLabel || "Within Bounds" };
      }
      return {
        tone: "warn",
        label: "Out of Bounds ([-MAX_BALANCE, MAX_BALANCE])",
      };

    case "evaluate_capacity":
      if (resp.result?.proposal === true && resp.result?.posting === "allow") {
        return { tone: "ok", label: defaultOkLabel || "Capacity Allowed" };
      }
      if (resp.result?.proposal === false && resp.result?.posting === "allow") {
        return { tone: "warn", label: "Proposal Blocked (Posting Allowed)" };
      }
      return {
        tone: "warn",
        label: `Capacity Constrained (${resp.result?.posting || "blocked"})`,
      };

    case "dual_control_preflight":
      if (resp.result?.route === "pass") {
        return { tone: "ok", label: "Dual Control: Pass" };
      }
      if (resp.result?.route === "pending") {
        return { tone: "warn", label: "Dual Control: Pending Second Approval" };
      }
      return { tone: "error", label: "Dual Control: Unexpected Route" };

    case "calculate_reward":
      if (resp.result?.denied === true) {
        return { tone: "warn", label: "Reward Denied (Capped at 0)" };
      }
      return {
        tone: "ok",
        label: defaultOkLabel || "Reward Calculated (Pure / Unwired)",
      };

    default:
      return { tone: "ok", label: defaultOkLabel || "OK" };
  }
}

/**
 * Parses a JSON object textarea input, rejecting null, arrays, and primitives.
 * When `expectedOp` is provided, rejects any foreign `"op"` property and pins
 * `op: expectedOp` AFTER spreading the parsed object so pasted payloads can
 * never hijack a different WASM operation.
 *
 * @param {string} raw
 * @param {string} fieldName
 * @param {string} [expectedOp]
 * @returns {Record<string, any>}
 */
export function parseJsonObjectField(raw, fieldName, expectedOp) {
  if (typeof raw !== "string") {
    throw new Error(`${fieldName} must not be empty.`);
  }
  const trimmed = raw.trim();
  if (!trimmed) {
    throw new Error(`${fieldName} must not be empty.`);
  }
  let parsed;
  try {
    parsed = JSON.parse(trimmed);
  } catch (err) {
    throw new Error(`Invalid JSON in ${fieldName}: ${err.message}`);
  }
  if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
    throw new Error(`${fieldName} must be a JSON object.`);
  }
  if (expectedOp !== undefined) {
    if (
      Object.prototype.hasOwnProperty.call(parsed, "op") &&
      parsed.op !== expectedOp
    ) {
      throw new Error(
        `Unexpected "op" in ${fieldName}: expected "${expectedOp}" (or omit "op").`
      );
    }
    return { ...parsed, op: expectedOp };
  }
  return parsed;
}

/**
 * Validates a canonical signed 64-bit minor-unit integer string per CPS-017 §2.1
 * (no "+", no leading zeros like "007", no "-0", no whitespace, no decimal point,
 * no grouping separators, within [i64::MIN, i64::MAX]).
 *
 * @param {string} raw
 * @param {string} [fieldName]
 * @returns {{ valid: true, value: string } | { valid: false, message: string }}
 */
export function validateCanonicalInt64(raw, fieldName = "amount") {
  if (typeof raw !== "string" || raw.length === 0) {
    return {
      valid: false,
      message: `${fieldName} must not be empty. Enter a canonical signed 64-bit integer string in minor units (for example "0", "2550", or "-9223372036854775808").`,
    };
  }
  if (raw !== raw.trim()) {
    return {
      valid: false,
      message: `Invalid ${fieldName}: whitespace is not allowed. Canonical minor-unit strings use digits only with an optional leading "-" (for example "0", "2550", "-500").`,
    };
  }
  if (raw.startsWith("+")) {
    return {
      valid: false,
      message: `Invalid ${fieldName}: leading "+" sign is not allowed (e.g. "+5" is non-canonical). Canonical minor-unit strings use digits only with an optional leading "-" (for example "5", "0", "-2550").`,
    };
  }
  if (raw === "-0") {
    return {
      valid: false,
      message: `Invalid ${fieldName}: "-0" is non-canonical; use "0". Canonical minor-unit strings use digits only with an optional leading "-".`,
    };
  }
  if (/^-?0\d/.test(raw)) {
    return {
      valid: false,
      message: `Invalid ${fieldName}: leading zeros are not allowed (e.g. "007" is non-canonical). Canonical minor-unit strings use digits only with no leading zeros (for example "7", "0", "-42").`,
    };
  }
  if (raw.includes(".")) {
    return {
      valid: false,
      message: `Invalid ${fieldName}: decimal points are not allowed in minor-unit integer fields. Enter whole minor units (for example "2550" for 25.50 at 2 decimals), or use parse_amount to convert decimal text.`,
    };
  }
  if (!CANONICAL_INT_RE.test(raw)) {
    return {
      valid: false,
      message: `Invalid ${fieldName}: expected a canonical signed 64-bit integer string in minor units (digits only, optional leading "-", no "+", no leading zeros, no commas or spaces; for example "0", "2550", "-9223372036854775808").`,
    };
  }
  const num = BigInt(raw);
  if (num < I64_MIN || num > I64_MAX) {
    return {
      valid: false,
      message: `Invalid ${fieldName}: value exceeds signed 64-bit integer range (${I64_MIN.toString()} to ${I64_MAX.toString()}).`,
    };
  }
  return { valid: true, value: raw };
}
