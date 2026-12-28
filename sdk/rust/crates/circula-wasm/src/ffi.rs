//! Minimal WebAssembly linear-memory C-ABI bridge for [`crate::eval::eval_json`].
//!
//! All protocol business logic lives in [`crate::eval`] (`#![forbid(unsafe_code)]`).
//! This module contains only the four raw-memory ABI entry points required by
//! WebAssembly hosts (`circula_alloc`, `circula_dealloc`, `circula_eval_json`,
//! and `circula_last_len`).

#![allow(unsafe_code)]

use std::alloc::{alloc_zeroed, dealloc, Layout};
use std::cell::Cell;
use std::ptr;
use std::slice;

use zeroize::Zeroize;

/// Maximum permitted FFI / JSON payload byte length (16 MiB, strictly `<= isize::MAX`).
pub const MAX_FFI_BYTES: usize = 16 * 1024 * 1024;

const _: () = assert!(MAX_FFI_BYTES <= isize::MAX as usize);

/// Response used by [`eval_with_panic_guard`] when `catch_unwind` catches a panic.
///
/// Only reachable on targets that unwind. `rustc --print cfg --target
/// wasm32-unknown-unknown` reports `panic="abort"`, so the shipped module is
/// expected never to produce this payload. That is expected, not demonstrated on
/// the built module.
const INTERNAL_PANIC_JSON: &str =
    r#"{"ok":false,"error":{"code":"internal_panic","message":"unexpected internal panic"}}"#;

const INPUT_TOO_LARGE_JSON: &str = r#"{"ok":false,"error":{"code":"input_too_large","message":"input exceeds maximum FFI buffer size"}}"#;

thread_local! {
    static LAST_LEN: Cell<usize> = const { Cell::new(0) };
}

fn set_last_len(len: usize) {
    let _ = LAST_LEN.try_with(|cell| cell.set(len));
}

/// Zeroizes `len` initialized bytes starting at `ptr` using volatile writes so
/// secret material is not left behind in linear memory or eliminated by the optimizer.
///
/// # Safety
/// `ptr` must be valid for writes of `len` contiguous initialized bytes.
unsafe fn zeroize_raw(ptr: *mut u8, len: usize) {
    if ptr.is_null() || len == 0 {
        return;
    }
    // SAFETY: Caller guarantees `ptr` points to `len` contiguous initialized bytes.
    let buf = unsafe { slice::from_raw_parts_mut(ptr, len) };
    buf.zeroize();
}

fn alloc_response(response: &str) -> *mut u8 {
    let out_bytes = response.as_bytes();
    let out_len = out_bytes.len();
    if out_len == 0 || out_len > MAX_FFI_BYTES {
        set_last_len(0);
        return ptr::null_mut();
    }
    let out_ptr = circula_alloc(out_len);
    if out_ptr.is_null() {
        set_last_len(0);
        return ptr::null_mut();
    }
    // SAFETY: `out_ptr` was just freshly allocated with `out_len` bytes by
    // `circula_alloc(out_len)`, cannot overlap `out_bytes`, and both pointers
    // are valid for `out_len` bytes with alignment 1.
    unsafe {
        ptr::copy_nonoverlapping(out_bytes.as_ptr(), out_ptr, out_len);
    }
    set_last_len(out_len);
    out_ptr
}

/// Runs `f` and writes its response into a fresh linear-memory buffer.
///
/// On a target that unwinds (native builds and the unit tests) a panic in `f`
/// is caught and replaced by `internal_panic` JSON, so no panic crosses the C
/// ABI. On `wasm32-unknown-unknown` the target default is `panic=abort`, so a
/// panic is expected to trap the instance before `catch_unwind` can return, this
/// guard is expected not to run, and the host is expected to see a
/// `WebAssembly.RuntimeError` instead of a response. That is expected, not
/// demonstrated on the built module: no input is known to reach a panic. Hosts
/// must not rely on `internal_panic` as a wasm-side contract.
fn eval_with_panic_guard<F: FnOnce() -> String>(f: F) -> *mut u8 {
    let response = std::panic::catch_unwind(std::panic::AssertUnwindSafe(f))
        .unwrap_or_else(|_| INTERNAL_PANIC_JSON.to_string());
    std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| alloc_response(&response)))
        .unwrap_or_else(|_| {
            set_last_len(0);
            ptr::null_mut()
        })
}

/// Allocates a zero-initialized linear-memory buffer of `len` bytes with 1-byte alignment.
///
/// Returns a null pointer when `len == 0`, `len > MAX_FFI_BYTES`, the
/// allocation layout is invalid, or allocation fails.
#[no_mangle]
pub extern "C" fn circula_alloc(len: usize) -> *mut u8 {
    if len == 0 || len > MAX_FFI_BYTES {
        return ptr::null_mut();
    }
    let Ok(layout) = Layout::from_size_align(len, 1) else {
        return ptr::null_mut();
    };
    // SAFETY: `0 < len <= MAX_FFI_BYTES <= isize::MAX` and alignment is `1`, so
    // `layout` has non-zero size and valid power-of-two alignment as required by
    // `std::alloc::alloc_zeroed`.
    unsafe { alloc_zeroed(layout) }
}

/// Zeroizes and frees a linear-memory buffer previously allocated by [`circula_alloc`]
/// or returned by [`circula_eval_json`] with the exact same byte length `len`.
///
/// Passing a null pointer, `len == 0`, or `len > MAX_FFI_BYTES` is a safe no-op.
///
/// # Safety
/// When `ptr` is non-null and `0 < len <= MAX_FFI_BYTES`, `ptr` must have been
/// allocated by [`circula_alloc`] (or returned by [`circula_eval_json`]) with
/// the exact same `len`, and must not have been previously deallocated.
#[no_mangle]
pub unsafe extern "C" fn circula_dealloc(ptr: *mut u8, len: usize) {
    if ptr.is_null() || len == 0 || len > MAX_FFI_BYTES {
        return;
    }
    let Ok(layout) = Layout::from_size_align(len, 1) else {
        return;
    };
    // SAFETY: Caller upholds that `ptr` was allocated with `Layout::from_size_align(len, 1)`
    // via `circula_alloc` / `circula_eval_json` (which zero-initializes all bytes) and has
    // not already been freed. Zeroize before releasing so secrets do not linger in linear memory.
    unsafe {
        zeroize_raw(ptr, len);
        dealloc(ptr, layout);
    }
}

/// Returns the byte length of the UTF-8 JSON buffer returned by the most recent
/// [`circula_eval_json`] call on the current thread.
#[no_mangle]
pub extern "C" fn circula_last_len() -> usize {
    LAST_LEN.try_with(Cell::get).unwrap_or(0)
}

/// Evaluates a UTF-8 JSON protocol request in linear memory and returns a newly
/// allocated UTF-8 JSON response buffer.
///
/// Call [`circula_last_len`] immediately afterward on the same thread to obtain
/// the output buffer's byte length, read the UTF-8 JSON bytes from linear memory,
/// and free the output buffer with [`circula_dealloc`].
///
/// Never unwinds across the C ABI boundary. On targets that unwind, an
/// unexpected panic is caught and returns a structured `internal_panic` JSON
/// error payload. On `wasm32-unknown-unknown` (`panic=abort`) that guard is
/// expected to be inert: a panic is expected to trap the instance, so the host
/// would receive a trap, not a JSON response. That is expected, not demonstrated
/// on the built module. No reachable panic is known, but a host should handle a
/// trap.
/// Inputs exceeding [`MAX_FFI_BYTES`] are rejected with `input_too_large`
/// before dereferencing `ptr`.
///
/// # Safety
/// When `0 < len <= MAX_FFI_BYTES` and `ptr` is non-null, `ptr` must be valid for
/// reads of `len` contiguous bytes in linear memory for the duration of this call
/// (for example, allocated via [`circula_alloc`] and populated by the host).
#[no_mangle]
pub unsafe extern "C" fn circula_eval_json(ptr: *const u8, len: usize) -> *mut u8 {
    eval_with_panic_guard(|| {
        if len == 0 {
            crate::eval::eval_json("")
        } else if len > MAX_FFI_BYTES {
            INPUT_TOO_LARGE_JSON.to_string()
        } else if ptr.is_null() {
            r#"{"ok":false,"error":{"code":"null_pointer","message":"input pointer is null"}}"#
                .to_string()
        } else {
            // SAFETY: `0 < len <= MAX_FFI_BYTES <= isize::MAX` and `ptr` is non-null;
            // caller guarantees `ptr` points to `len` readable initialized bytes for
            // the duration of this call.
            let bytes = unsafe { slice::from_raw_parts(ptr, len) };
            match std::str::from_utf8(bytes) {
                Ok(text) => crate::eval::eval_json(text),
                Err(_) => {
                    r#"{"ok":false,"error":{"code":"invalid_utf8","message":"input is not valid UTF-8"}}"#
                        .to_string()
                }
            }
        }
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    unsafe fn read_and_free(out_ptr: *mut u8, out_len: usize) -> String {
        assert!(!out_ptr.is_null());
        assert!(out_len > 0);
        // SAFETY: Caller guarantees `out_ptr` was returned by `circula_eval_json` with `out_len`.
        let bytes = unsafe { slice::from_raw_parts(out_ptr, out_len) };
        let s = std::str::from_utf8(bytes).expect("valid UTF-8").to_string();
        // SAFETY: `out_ptr` was allocated with `out_len` bytes by `circula_eval_json`.
        unsafe { circula_dealloc(out_ptr, out_len) };
        s
    }

    #[test]
    fn ffi_roundtrip_alloc_eval_dealloc() {
        let input = br#"{"op":"parse_amount","text":"25.5","decimals":2}"#;
        let in_ptr = circula_alloc(input.len());
        assert!(!in_ptr.is_null());

        // SAFETY: `in_ptr` was allocated for `input.len()` bytes above.
        let out_ptr = unsafe {
            ptr::copy_nonoverlapping(input.as_ptr(), in_ptr, input.len());
            let p = circula_eval_json(in_ptr, input.len());
            circula_dealloc(in_ptr, input.len());
            p
        };

        let out_len = circula_last_len();
        // SAFETY: `out_ptr` was returned by `circula_eval_json` with length `out_len`.
        let out_str = unsafe { read_and_free(out_ptr, out_len) };

        let parsed: serde_json::Value = serde_json::from_str(&out_str).expect("valid JSON");
        assert_eq!(parsed["ok"], serde_json::json!(true));
        assert_eq!(parsed["result"]["value"], serde_json::json!("2550"));
    }

    #[test]
    fn ffi_handles_null_invalid_utf8_and_zero_len() {
        // SAFETY: null pointer with non-zero len is explicitly guarded by `circula_eval_json`.
        let out_ptr = unsafe { circula_eval_json(ptr::null(), 5) };
        let out_len = circula_last_len();
        // SAFETY: `out_ptr` was returned by `circula_eval_json` with length `out_len`.
        let out_str = unsafe { read_and_free(out_ptr, out_len) };
        assert!(out_str.contains("null_pointer"));

        let bad_utf8 = [0xFFu8, 0xFEu8];
        let in_ptr = circula_alloc(bad_utf8.len());
        assert!(!in_ptr.is_null());
        // SAFETY: `in_ptr` was allocated with `bad_utf8.len()` bytes.
        let out_ptr2 = unsafe {
            ptr::copy_nonoverlapping(bad_utf8.as_ptr(), in_ptr, bad_utf8.len());
            let p = circula_eval_json(in_ptr, bad_utf8.len());
            circula_dealloc(in_ptr, bad_utf8.len());
            p
        };
        let out_len2 = circula_last_len();
        // SAFETY: `out_ptr2` was returned by `circula_eval_json` with length `out_len2`.
        let out_str2 = unsafe { read_and_free(out_ptr2, out_len2) };
        assert!(out_str2.contains("invalid_utf8"));

        // Zero-length allocation returns null and zero-length dealloc is a safe no-op.
        let z = circula_alloc(0);
        assert!(z.is_null());
        // SAFETY: null pointer / zero-length dealloc is documented as a safe no-op.
        unsafe { circula_dealloc(z, 0) };

        // Zero-length eval returns structured invalid_request error without dereferencing ptr.
        // SAFETY: `len == 0` never dereferences `ptr`.
        let out_zero = unsafe { circula_eval_json(ptr::null(), 0) };
        let out_zero_len = circula_last_len();
        // SAFETY: `out_zero` was returned by `circula_eval_json` with length `out_zero_len`.
        let out_zero_str = unsafe { read_and_free(out_zero, out_zero_len) };
        assert!(out_zero_str.contains("invalid_request"));
    }

    #[test]
    fn ffi_rejects_oversized_lengths_including_usize_max_before_dereference() {
        for bad_len in [MAX_FFI_BYTES + 1, isize::MAX as usize + 1, usize::MAX] {
            assert!(
                circula_alloc(bad_len).is_null(),
                "circula_alloc({bad_len}) must return null"
            );

            // Dummy non-null byte pointer; dealloc & eval MUST NOT dereference or free it.
            let mut dummy = 0xAAu8;
            let dummy_ptr: *mut u8 = &mut dummy;
            // SAFETY: `bad_len > MAX_FFI_BYTES` is guarded as a no-op before `dealloc`.
            unsafe { circula_dealloc(dummy_ptr, bad_len) };

            // SAFETY: `bad_len > MAX_FFI_BYTES` is guarded before `slice::from_raw_parts`.
            let out_ptr = unsafe { circula_eval_json(dummy_ptr, bad_len) };
            let out_len = circula_last_len();
            // SAFETY: `out_ptr` was returned by `circula_eval_json` with length `out_len`.
            let out_str = unsafe { read_and_free(out_ptr, out_len) };
            let parsed: serde_json::Value = serde_json::from_str(&out_str).expect("valid JSON");
            assert_eq!(parsed["ok"], serde_json::json!(false));
            assert_eq!(
                parsed["error"]["code"],
                serde_json::json!("input_too_large")
            );
        }

        // Direct Rust eval_json also enforces MAX_FFI_BYTES.
        let oversized = " ".repeat(MAX_FFI_BYTES + 1);
        let direct_out = crate::eval::eval_json(&oversized);
        let direct_parsed: serde_json::Value =
            serde_json::from_str(&direct_out).expect("valid JSON");
        assert_eq!(direct_parsed["ok"], serde_json::json!(false));
        assert_eq!(
            direct_parsed["error"]["code"],
            serde_json::json!("input_too_large")
        );
    }

    // Host-only: this test unwinds. On `wasm32-unknown-unknown` (`panic=abort`)
    // the guard is expected not to run, so this is not evidence about the
    // shipped module.
    #[test]
    fn ffi_panic_guard_returns_structured_internal_panic_json() {
        let out_ptr = eval_with_panic_guard(|| panic!("simulated FFI internal panic"));
        let out_len = circula_last_len();
        // SAFETY: `out_ptr` was returned by `eval_with_panic_guard` with length `out_len`.
        let out_str = unsafe { read_and_free(out_ptr, out_len) };
        let parsed: serde_json::Value = serde_json::from_str(&out_str).expect("valid JSON");
        assert_eq!(parsed["ok"], serde_json::json!(false));
        assert_eq!(parsed["error"]["code"], serde_json::json!("internal_panic"));
        assert_eq!(
            parsed["error"]["message"],
            serde_json::json!("unexpected internal panic")
        );
    }

    #[test]
    fn ffi_last_len_is_isolated_across_concurrent_threads() {
        use std::sync::{Arc, Barrier};
        use std::thread;

        let thread_count = 8usize;
        let iterations = 150usize;
        let barrier = Arc::new(Barrier::new(thread_count));
        let mut handles = Vec::with_capacity(thread_count);

        for tid in 0..thread_count {
            let b = Arc::clone(&barrier);
            handles.push(thread::spawn(move || {
                // Choose distinct response lengths per thread so any cross-thread LAST_LEN
                // race immediately causes either a length mismatch, truncated JSON, or bad value.
                let amount = format!("{}.50", "9".repeat(tid + 1));
                let req = format!(r#"{{"op":"parse_amount","text":"{amount}","decimals":2}}"#);
                let expected_val = format!("{}50", "9".repeat(tid + 1));
                let expected_resp =
                    format!(r#"{{"ok":true,"result":{{"value":"{expected_val}"}}}}"#);
                let expected_len = expected_resp.len();

                b.wait();
                for _ in 0..iterations {
                    let in_bytes = req.as_bytes();
                    let in_ptr = circula_alloc(in_bytes.len());
                    assert!(!in_ptr.is_null());

                    // SAFETY: `in_ptr` was allocated with `in_bytes.len()` bytes above.
                    let out_ptr = unsafe {
                        ptr::copy_nonoverlapping(in_bytes.as_ptr(), in_ptr, in_bytes.len());
                        let p = circula_eval_json(in_ptr, in_bytes.len());
                        circula_dealloc(in_ptr, in_bytes.len());
                        p
                    };

                    let out_len = circula_last_len();
                    assert_eq!(
                        out_len, expected_len,
                        "thread {tid} observed mismatched LAST_LEN"
                    );
                    // SAFETY: `out_ptr` was returned by `circula_eval_json` on this thread with `out_len`.
                    let out_str = unsafe { read_and_free(out_ptr, out_len) };
                    assert_eq!(out_str, expected_resp);
                }
            }));
        }

        for h in handles {
            h.join().expect("worker thread panicked");
        }
    }

    #[test]
    fn ffi_zeroize_raw_clears_buffer_and_alloc_is_zeroed() {
        let len = 64usize;
        let ptr = circula_alloc(len);
        assert!(!ptr.is_null());

        // SAFETY: `ptr` was freshly allocated and zero-initialized with `len` bytes.
        unsafe {
            let view = slice::from_raw_parts_mut(ptr, len);
            assert!(
                view.iter().all(|&b| b == 0),
                "circula_alloc must return zero-initialized bytes"
            );
            view.fill(0xA5);
            zeroize_raw(ptr, len);
            let cleared = slice::from_raw_parts(ptr, len);
            assert!(
                cleared.iter().all(|&b| b == 0),
                "zeroize_raw must scrub every byte to 0"
            );
            // Safe no-op edge cases
            zeroize_raw(ptr::null_mut(), len);
            zeroize_raw(ptr, 0);
            circula_dealloc(ptr, len);
        }
    }
}
