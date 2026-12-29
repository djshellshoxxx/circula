// Modular WebAssembly loader for circula_wasm.wasm.
// Matches the exact 5-export linear-memory ABI (memory + 4 C-ABI functions:
// circula_alloc, circula_dealloc, circula_eval_json, circula_last_len) in
// sdk/rust/crates/circula-wasm/src/ffi.rs and tests/wasm_node_smoke.mjs with
// zero host imports.

const DEFAULT_WASM_URL = "./pkg/circula_wasm.wasm";
const MAX_FFI_BYTES = 16 * 1024 * 1024;

const encoder = new TextEncoder();
const decoder = new TextDecoder();

let loadedInstance = null;
let loadPromise = null;
let loadError = null;

function validateExports(exports) {
  const {
    memory,
    circula_alloc,
    circula_dealloc,
    circula_eval_json,
    circula_last_len,
  } = exports;

  if (!(memory instanceof WebAssembly.Memory)) {
    throw new Error("WASM module must export linear memory");
  }
  if (typeof circula_alloc !== "function") {
    throw new Error("WASM module missing circula_alloc export");
  }
  if (typeof circula_dealloc !== "function") {
    throw new Error("WASM module missing circula_dealloc export");
  }
  if (typeof circula_eval_json !== "function") {
    throw new Error("WASM module missing circula_eval_json export");
  }
  if (typeof circula_last_len !== "function") {
    throw new Error("WASM module missing circula_last_len export");
  }
  return {
    memory,
    circula_alloc,
    circula_dealloc,
    circula_eval_json,
    circula_last_len,
  };
}

async function instantiateFromUrl(url) {
  const response = await fetch(url, { credentials: "same-origin" });
  if (!response.ok) {
    throw new Error(`Failed to fetch ${url} (HTTP ${response.status})`);
  }

  let result;
  if (typeof WebAssembly.instantiateStreaming === "function") {
    try {
      result = await WebAssembly.instantiateStreaming(response.clone(), {});
    } catch {
      // Fallback when server omits application/wasm MIME type.
      const bytes = await response.arrayBuffer();
      result = await WebAssembly.instantiate(bytes, {});
    }
  } else {
    const bytes = await response.arrayBuffer();
    result = await WebAssembly.instantiate(bytes, {});
  }

  return validateExports(result.instance.exports);
}

/**
 * Loads and caches the circula_wasm.wasm instance.
 * @param {string} [url]
 * @returns {Promise<object>}
 */
export async function loadCirculaWasm(url = DEFAULT_WASM_URL) {
  if (loadedInstance) {
    return loadedInstance;
  }
  if (!loadPromise) {
    loadPromise = instantiateFromUrl(url)
      .then((exports) => {
        loadedInstance = exports;
        loadError = null;
        return exports;
      })
      .catch((err) => {
        loadError = err instanceof Error ? err : new Error(String(err));
        loadPromise = null;
        throw loadError;
      });
  }
  return loadPromise;
}

/**
 * Returns the current loader state without triggering a fetch.
 */
export function getWasmStatus() {
  if (loadedInstance) {
    return { state: "ready", error: null };
  }
  if (loadError) {
    return { state: "error", error: loadError.message };
  }
  return { state: "loading", error: null };
}

/**
 * Evaluates a JSON request object via the circula_wasm.wasm linear-memory ABI.
 * @param {object} requestObj
 * @returns {Promise<object>}
 */
export async function evalCircula(requestObj) {
  const wasm = await loadCirculaWasm();
  const payload = JSON.stringify(requestObj);
  const inputBytes = encoder.encode(payload);

  if (inputBytes.length === 0) {
    return {
      ok: false,
      error: {
        code: "invalid_request",
        message: "request payload is empty",
      },
    };
  }
  if (inputBytes.length > MAX_FFI_BYTES) {
    return {
      ok: false,
      error: {
        code: "input_too_large",
        message: "input exceeds maximum FFI buffer size",
      },
    };
  }

  const inPtr = wasm.circula_alloc(inputBytes.length);
  if (inPtr === 0) {
    throw new Error("circula_alloc returned null pointer");
  }

  let outPtr = 0;
  let outLen = 0;
  try {
    new Uint8Array(wasm.memory.buffer, inPtr, inputBytes.length).set(inputBytes);
    outPtr = wasm.circula_eval_json(inPtr, inputBytes.length);
  } finally {
    inputBytes.fill(0);
    new Uint8Array(wasm.memory.buffer, inPtr, inputBytes.length).fill(0);
    wasm.circula_dealloc(inPtr, inputBytes.length);
  }

  outLen = wasm.circula_last_len();
  if (outPtr === 0 || outLen === 0) {
    throw new Error("circula_eval_json returned an empty or null buffer");
  }

  // Re-read memory.buffer after WASM execution in case linear memory grew.
  let outCopy;
  try {
    outCopy = new Uint8Array(wasm.memory.buffer, outPtr, outLen).slice();
  } finally {
    new Uint8Array(wasm.memory.buffer, outPtr, outLen).fill(0);
    wasm.circula_dealloc(outPtr, outLen);
  }

  return JSON.parse(decoder.decode(outCopy));
}
