//! Minimal WebAssembly linear-memory C-ABI bridge for [`crate::eval::eval_json`].
//!
//! All protocol business logic lives in [`crate::eval`] (`#![forbid(unsafe_code)]`).
//! This module contains only the four raw-memory ABI entry points required by
//! WebAssembly hosts (`circula_alloc`, `circula_dealloc`, `circula_eval_json`,
//! and `circula_last_len`).

#![allow(unsafe_code)]

use std::alloc::{alloc, dealloc, Layout};
use std::ptr::{self, NonNull};
use std::slice;
use std::sync::atomic::{AtomicUsize, Ordering};

static LAST_LEN: AtomicUsize = AtomicUsize::new(0);

/// Allocates a linear-memory buffer of `len` bytes with 1-byte alignment.
///
/// For `len == 0`, returns a non-null dangling pointer that may be passed back
/// to [`circula_dealloc`] as a no-op. Returns a null pointer if the allocation
/// layout is invalid or out of memory.
#[no_mangle]
pub extern "C" fn circula_alloc(len: usize) -> *mut u8 {
    if len == 0 {
        return NonNull::<u8>::dangling().as_ptr();
    }
    let Ok(layout) = Layout::from_size_align(len, 1) else {
        return ptr::null_mut();
    };
    // SAFETY: `len > 0` and alignment is `1`, so `layout` has non-zero size
    // and valid power-of-two alignment as required by `std::alloc::alloc`.
    unsafe { alloc(layout) }
}

/// Frees a linear-memory buffer previously allocated by [`circula_alloc`] or
/// returned by [`circula_eval_json`] with the exact same byte length `len`.
///
/// Passing a null pointer or `len == 0` is a safe no-op.
///
/// # Safety
/// When `ptr` is non-null and `len > 0`, `ptr` must have been allocated by
/// [`circula_alloc`] (or returned by [`circula_eval_json`]) with the exact
/// same `len`, and must not have been previously deallocated.
#[no_mangle]
pub unsafe extern "C" fn circula_dealloc(ptr: *mut u8, len: usize) {
    if ptr.is_null() || len == 0 {
        return;
    }
    let Ok(layout) = Layout::from_size_align(len, 1) else {
        return;
    };
    // SAFETY: Caller upholds that `ptr` was allocated with `Layout::from_size_align(len, 1)`
    // via `circula_alloc` / `circula_eval_json` and has not already been freed.
    unsafe {
        dealloc(ptr, layout);
    }
}

/// Returns the byte length of the UTF-8 JSON buffer returned by the most recent
/// [`circula_eval_json`] call.
#[no_mangle]
pub extern "C" fn circula_last_len() -> usize {
    LAST_LEN.load(Ordering::SeqCst)
}

/// Evaluates a UTF-8 JSON protocol request in linear memory and returns a newly
/// allocated UTF-8 JSON response buffer.
///
/// Call [`circula_last_len`] immediately afterward to obtain the output buffer's
/// byte length, read the UTF-8 JSON bytes from linear memory, and free the output
/// buffer with [`circula_dealloc`].
///
/// # Safety
/// When `len > 0`, `ptr` must be valid for reads of `len` contiguous bytes in
/// linear memory for the duration of this call (for example, allocated via
/// [`circula_alloc`] and populated by the host).
#[no_mangle]
pub unsafe extern "C" fn circula_eval_json(ptr: *const u8, len: usize) -> *mut u8 {
    let response = if len == 0 {
        crate::eval::eval_json("")
    } else if ptr.is_null() {
        r#"{"ok":false,"error":{"code":"null_pointer","message":"input pointer is null"}}"#
            .to_string()
    } else {
        // SAFETY: `len > 0` and `ptr` is non-null; caller guarantees `ptr` points
        // to `len` readable initialized bytes for the duration of this call.
        let bytes = unsafe { slice::from_raw_parts(ptr, len) };
        match std::str::from_utf8(bytes) {
            Ok(text) => crate::eval::eval_json(text),
            Err(_) => {
                r#"{"ok":false,"error":{"code":"invalid_utf8","message":"input is not valid UTF-8"}}"#
                    .to_string()
            }
        }
    };

    let out_bytes = response.as_bytes();
    let out_len = out_bytes.len();
    let out_ptr = circula_alloc(out_len);
    if out_ptr.is_null() {
        LAST_LEN.store(0, Ordering::SeqCst);
        return ptr::null_mut();
    }
    if out_len > 0 {
        // SAFETY: `out_ptr` was just freshly allocated with `out_len` bytes by
        // `circula_alloc(out_len)`, cannot overlap `out_bytes`, and both pointers
        // are valid for `out_len` bytes with alignment 1.
        unsafe {
            ptr::copy_nonoverlapping(out_bytes.as_ptr(), out_ptr, out_len);
        }
    }
    LAST_LEN.store(out_len, Ordering::SeqCst);
    out_ptr
}

#[cfg(test)]
mod tests {
    use super::*;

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
        assert!(!out_ptr.is_null());
        assert!(out_len > 0);

        // SAFETY: `out_ptr` was returned by `circula_eval_json` with length `out_len`.
        let out_str = unsafe {
            let bytes = slice::from_raw_parts(out_ptr, out_len);
            let s = std::str::from_utf8(bytes).expect("valid UTF-8").to_string();
            circula_dealloc(out_ptr, out_len);
            s
        };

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
        let out_str = unsafe {
            let s = std::str::from_utf8(slice::from_raw_parts(out_ptr, out_len))
                .unwrap()
                .to_string();
            circula_dealloc(out_ptr, out_len);
            s
        };
        assert!(out_str.contains("null_pointer"));

        let bad_utf8 = [0xFFu8, 0xFEu8];
        let in_ptr = circula_alloc(bad_utf8.len());
        // SAFETY: `in_ptr` was allocated with `bad_utf8.len()` bytes.
        let out_ptr2 = unsafe {
            ptr::copy_nonoverlapping(bad_utf8.as_ptr(), in_ptr, bad_utf8.len());
            let p = circula_eval_json(in_ptr, bad_utf8.len());
            circula_dealloc(in_ptr, bad_utf8.len());
            p
        };
        let out_len2 = circula_last_len();
        // SAFETY: `out_ptr2` was returned by `circula_eval_json` with length `out_len2`.
        let out_str2 = unsafe {
            let s = std::str::from_utf8(slice::from_raw_parts(out_ptr2, out_len2))
                .unwrap()
                .to_string();
            circula_dealloc(out_ptr2, out_len2);
            s
        };
        assert!(out_str2.contains("invalid_utf8"));

        // Zero-length allocation/deallocation no-op.
        let z = circula_alloc(0);
        assert!(!z.is_null());
        // SAFETY: zero-length dealloc is documented as a safe no-op.
        unsafe { circula_dealloc(z, 0) };
    }
}
