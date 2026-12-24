# circula-client

Typed, transport-agnostic client for the Circula `/api/v1` HTTP API (CPS-017). Covers the 95 operations in the OpenAPI contract.

## Protocol coverage

Implements CPS-017 (`/api/v1`).

## Features

None. The crate uses `std`. It has no async runtime and no TLS dependency. Supply your own `Transport` for production.

## Dependency

```toml
[dependencies]
circula-client = { path = "../circula/sdk/rust/crates/circula-client" }
```

## Design

- Monetary values use exact `i64` minor-unit wire strings. No floats.
- Errors decode as RFC 9457 `ProblemDetails`, with `ErrorCode::Unknown` for forward compatibility.
- Supports `Idempotency-Key`, strong `If-Match` ETags and cursor pagination.
- `Http1Transport` is a bounded loopback HTTP/1.1 transport for development. Use TLS in production.
- Session-only operations need a caller-provided transport that supplies the session cookie and CSRF token. The SDK does not persist credentials.
- `pages` and `collect_all` walk any paginated listing.
- `RetryPolicy` is opt-in bounded retry of one unchanged request. Nothing retries by default.
- `download_export` checks length, type and SHA-256 before releasing bytes.

## Trust and safety

- `#![forbid(unsafe_code)]`.
- `BearerToken` zeroizes on drop and redacts `Debug`.

## Minimum Rust version

Rust 1.85.

## License

AGPL-3.0-only.
