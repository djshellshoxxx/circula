//! Deterministic WebAssembly (`wasm32-unknown-unknown`) JSON evaluator for the
//! Circula protocol (`circula-core`, `circula-econ`, `circula-crypto`).
//!
//! All protocol evaluation logic resides in [`eval`], which strictly forbids
//! `unsafe` code (`#![forbid(unsafe_code)]`). The minimal linear-memory C-ABI
//! pointer bridge is isolated in [`ffi`].

#![deny(unsafe_code)]
#![warn(missing_docs)]

pub mod eval;
pub mod ffi;

pub use eval::{
    eval_json, eval_request, EvalError, EvalRequest, EvalResponse, RedactedSecretString,
};
pub use ffi::{circula_alloc, circula_dealloc, circula_eval_json, circula_last_len, MAX_FFI_BYTES};
