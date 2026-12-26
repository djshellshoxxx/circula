# PR216 read-only lock probe source repair aid

This is an isolated SOURCE-ONLY aid pinned to PR216 `6e7c999b7c02ff4f3f85256b68235c8f923a921f`. The four replacement payloads map to the identically named files under `cmd/circula/`. The source owner's PR, all cached baseline files, and the prior native regression profile remain unchanged. Root retains the prior regression source separately, verbatim; its retention safety case remains known RED and is not repaired here.

## Implementation

`probeLockHeld` retains the original Lstat precheck: an initially absent path returns `(false,nil)` without creating it, and symlinks/nonregular paths fail closed. A validated existing path dispatches to the platform's `probeExistingLock`. It no longer calls `acquireLock` or `newDBLock`; normal writer acquisition and PID ownership recording remain unchanged.

The Unix implementation adapts PR217's read-only/noncreating/no-follow/nonblocking-flock donor primitive to the bool/error contract. It adds `O_NONBLOCK` so a replacement FIFO cannot block the open, checks descriptor regularity and inode identity against the initial inspection and current Lstat before locking, rechecks after obtaining exclusion, and releases the lock. Descriptor close and explicit unlock failures return nonnil errors. Failed/invalid/unsupported outcomes cannot become successful false-unlocked results. An actual flock contention result returns held=true; other lock errors remain errors.

The Windows implementation uses read-only `OPEN_EXISTING` with `FILE_FLAG_OPEN_REPARSE_POINT`; it never creates the file or writes PID bytes. It first opens a temporary `GENERIC_READ`, fully shared handle. An actual writer's no-sharing handle denies this open with a sharing violation, classified held. The temporary handle captures native volume/index identity and `f.Stat` metadata, refuses reparse-point attributes, and CLOSES with errors preserved before performing any `os.SameFile` lookup. The captured regular-file metadata is then compared with the initial/current path inspections through the common checker. This avoids conflicting with Go's lazy no-sharing file-ID lookup while our own read handle is open. Windows initial Lstat identity may itself materialize later; this is a bound captured-metadata/second-handle consistency observation, not a universal initial-Lstat inode guarantee.

A second read-only, no-sharing `OPEN_EXISTING` handle probes the actual writer-exclusion contract. Its native volume/index identities must match the captured handle identity, and its attributes must remain neither directory nor reparse point. Closing the no-sharing handle releases exclusion, with errors preserved. Only CreateFile sharing violations are classified held; unrelated inspection/open/identity/close errors remain nonnil. Unsupported platforms return an explicit error for an existing lock.

A probe observes one point in time; it does not reserve a path after return or guarantee that an arbitrarily mutable parent hierarchy cannot change. The repair avoids content writes and creation, but does not claim universal timestamp/metadata preservation on every filesystem. Source-only reasoning is not Windows, Linux, macOS, network-filesystem or cross-process native acceptance.

## Scope and verification

Only the dispatch and common descriptor/captured-metadata identity checkers change in `backup_verify.go`; other existing functions are byte-preserved. Platform files retain every original function/import and append the read-only helper. Retention planning/apply, acquisition behavior, manifests/authentication, service/domain rules, privacy/policy defaults, PR177 HOLD, held modules, and activation remain outside this change.

I inspected source and performed standard-library file/diff/hash checks only. I ran NO Go command, compiler, formatter, controller, test, dependency installation, product command, server, deployment or publication. The original native expected-RED finding is reused, not rerun. The complete aid must not be called GREEN: native selected lock regressions, error/invalid-path controls, Windows sharing/reparse handling, Unix platform behavior and the full intended candidate's required gates remain pending. Root's independent review can require further changes before freezing/adoption.

## Payload SHA-256

- `backup_verify.go`: `319d993804c1a8f85341dc3f6cbff93f5786356ba190d596663aa18928605811`
- `lock_unix.go`: `cd356c2d9712ed0f2787747479ea77dbf031f62e55b1e47eaaac8d43b9383f7b`
- `lock_windows.go`: `a4361cc441159af1ef8f5738c5edbe1d4b5eb286c11f612e5b887531e485114d`
- `lock_other.go`: `a48b1ec567ceca151d3e205f9014d77c434470284de97eba1a8275d19eca9ef3`
