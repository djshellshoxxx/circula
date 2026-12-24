#!/usr/bin/env bash
# Rust SDK portability matrix. Run from anywhere; the script changes into sdk/rust itself.
#
#   a  host           cargo check --no-default-features  (core, econ, crypto)
#   b  wasm32         same crates, --target wasm32-unknown-unknown
#   c  wasm release   cargo build --release -p circula-wasm for wasm32-unknown-unknown, reports .wasm size
#   d  32-bit usize   same crates as (a), --target i686-unknown-linux-gnu (check only)
#   e  big-endian     same crates as (a), --target s390x-unknown-linux-gnu (check only, no link)
#   f  MSRV           cargo +1.81.0 check --no-default-features -p circula-core -p circula-econ (needs --msrv)
#   g  duplicates     cargo tree -d --locked (informational unless CIRCULA_MAX_DUP_CRATES is set)
#
# Every cargo call uses --locked and CARGO_BUILD_JOBS (default 2). Nothing here edits Cargo.lock or the repo.
#
# Usage: portability-matrix.sh [--install-targets] [--msrv] [-h|--help]
#   --install-targets  run `rustup target add` for any missing target (wasm32, i686, s390x)
#   --msrv             run check f; installs the MSRV toolchain (minimal profile) first when it is missing
#
# Environment:
#   CARGO_BUILD_JOBS          parallel jobs, default 2
#   CIRCULA_MSRV_TOOLCHAIN    MSRV toolchain, default 1.81.0 (README claim for circula-core and circula-econ)
#   CIRCULA_MSRV_INSTALL_SECS time box for the toolchain install, default 300
#   CIRCULA_MAX_DUP_CRATES    when set to an integer, check g fails if more distinct duplicated crates exist
#
# Output: one PASS, FAIL or SKIP line per check, then a summary line.
# Exit status: 1 when any check FAILs, otherwise 0. SKIP never fails the run, so CI should pass both flags
# and treat any SKIP line as a finding.
set -u -o pipefail

CORE_CRATES=(-p circula-core -p circula-econ -p circula-crypto)
WASM_TARGET="wasm32-unknown-unknown"
I686_TARGET="i686-unknown-linux-gnu"
S390X_TARGET="s390x-unknown-linux-gnu"
MSRV_TOOLCHAIN="${CIRCULA_MSRV_TOOLCHAIN:-1.81.0}"
MSRV_INSTALL_SECS="${CIRCULA_MSRV_INSTALL_SECS:-300}"
export CARGO_BUILD_JOBS="${CARGO_BUILD_JOBS:-2}"

install_targets=0
run_msrv=0
for arg in "$@"; do
  case "$arg" in
    --install-targets) install_targets=1 ;;
    --msrv) run_msrv=1 ;;
    -h | --help)
      sed -n '2,/^set -u/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    *)
      echo "portability-matrix: unknown argument: $arg" >&2
      exit 2
      ;;
  esac
done

if ! command -v cargo >/dev/null 2>&1; then
  echo "portability-matrix: cargo not found in PATH" >&2
  exit 2
fi

cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 2

logdir="$(mktemp -d)"
trap 'rm -rf "$logdir"' EXIT

pass=0
fail=0
skip=0

record() {
  # record STATUS ID DESCRIPTION [DETAIL]
  local status="$1" id="$2" desc="$3" detail="${4:-}"
  case "$status" in
    PASS) pass=$((pass + 1)) ;;
    FAIL) fail=$((fail + 1)) ;;
    SKIP) skip=$((skip + 1)) ;;
  esac
  if [ -n "$detail" ]; then
    printf '%s  (%s) %s: %s\n' "$status" "$id" "$desc" "$detail"
  else
    printf '%s  (%s) %s\n' "$status" "$id" "$desc"
  fi
}

# run_check ID DESCRIPTION CMD...  -> PASS on exit 0, FAIL otherwise (last log lines are shown).
run_check() {
  local id="$1" desc="$2"
  shift 2
  local log="$logdir/$id.log" rc
  "$@" >"$log" 2>&1
  rc=$?
  if [ "$rc" -eq 0 ]; then
    record PASS "$id" "$desc"
    return 0
  fi
  record FAIL "$id" "$desc" "exit status $rc from: $*"
  tail -n 15 "$log" | sed 's/^/        /'
  return 1
}

# target_installed TRIPLE: true when the rust-std component for TRIPLE is present for the active toolchain.
target_installed() {
  local dir
  dir="$(rustc --print target-libdir --target "$1" 2>/dev/null)" || return 1
  [ -d "$dir" ] && compgen -G "$dir/libcore-*.rlib" >/dev/null
}

# ensure_target TRIPLE: installs with rustup when --install-targets was given; true when usable afterwards.
ensure_target() {
  local triple="$1"
  if target_installed "$triple"; then
    return 0
  fi
  if [ "$install_targets" -ne 1 ]; then
    return 1
  fi
  if ! command -v rustup >/dev/null 2>&1; then
    return 1
  fi
  rustup target add "$triple" >"$logdir/rustup-$triple.log" 2>&1 || return 1
  target_installed "$triple"
}

# target_check ID DESCRIPTION TRIPLE: no_std-style cargo check of the portable crates for TRIPLE.
target_check() {
  local id="$1" desc="$2" triple="$3"
  if ! ensure_target "$triple"; then
    record SKIP "$id" "$desc" "target $triple not installed (rerun with --install-targets)"
    return 0
  fi
  run_check "$id" "$desc" \
    cargo check --locked --no-default-features "${CORE_CRATES[@]}" --target "$triple"
}

echo "portability-matrix: rustc $(rustc --version 2>/dev/null | cut -d' ' -f2), CARGO_BUILD_JOBS=$CARGO_BUILD_JOBS"

# (a) host, no default features
run_check a "host no-default-features (core, econ, crypto)" \
  cargo check --locked --no-default-features "${CORE_CRATES[@]}"

# (b) wasm32 check of the portable crates
target_check b "wasm32 no-default-features (core, econ, crypto)" "$WASM_TARGET"

# (c) wasm32 release cdylib and its size
if ensure_target "$WASM_TARGET"; then
  if run_check c "wasm32 release build of circula-wasm" \
    cargo build --locked --release --target "$WASM_TARGET" -p circula-wasm; then
    wasm_file="${CARGO_TARGET_DIR:-target}/$WASM_TARGET/release/circula_wasm.wasm"
    if [ -f "$wasm_file" ]; then
      wasm_bytes="$(wc -c <"$wasm_file" | tr -d '[:space:]')"
      echo "        circula_wasm.wasm size: $wasm_bytes bytes ($((wasm_bytes / 1024)) KiB) at $wasm_file"
    else
      echo "        circula_wasm.wasm size: unverified (artifact not found at $wasm_file; custom target-dir?)"
    fi
  fi
else
  record SKIP c "wasm32 release build of circula-wasm" "target $WASM_TARGET not installed (rerun with --install-targets)"
fi

# (d) 32-bit usize
target_check d "32-bit usize ($I686_TARGET, check only)" "$I686_TARGET"

# (e) big-endian
target_check e "big-endian ($S390X_TARGET, check only, no link)" "$S390X_TARGET"

# (f) MSRV
msrv_desc="MSRV $MSRV_TOOLCHAIN (core, econ)"
if [ "$run_msrv" -ne 1 ]; then
  record SKIP f "$msrv_desc" "not requested (rerun with --msrv)"
elif ! command -v rustup >/dev/null 2>&1; then
  record SKIP f "$msrv_desc" "unverified: rustup not found"
else
  msrv_ready=1
  installed_toolchains="$(rustup toolchain list 2>/dev/null)"
  if ! grep -q "^$MSRV_TOOLCHAIN-" <<<"$installed_toolchains"; then
    msrv_ready=0
    if command -v timeout >/dev/null 2>&1; then
      timeout "$MSRV_INSTALL_SECS" rustup toolchain install "$MSRV_TOOLCHAIN" --profile minimal \
        >"$logdir/msrv-install.log" 2>&1 && msrv_ready=1
    else
      rustup toolchain install "$MSRV_TOOLCHAIN" --profile minimal \
        >"$logdir/msrv-install.log" 2>&1 && msrv_ready=1
    fi
  fi
  if [ "$msrv_ready" -ne 1 ]; then
    record SKIP f "$msrv_desc" "unverified: toolchain install failed or timed out after ${MSRV_INSTALL_SECS}s"
    tail -n 5 "$logdir/msrv-install.log" 2>/dev/null | sed 's/^/        /'
  else
    run_check f "$msrv_desc" \
      cargo "+$MSRV_TOOLCHAIN" check --locked --no-default-features -p circula-core -p circula-econ
  fi
fi

# (g) duplicate dependencies
dups_log="$logdir/g.log"
if cargo tree -d --locked >"$dups_log" 2>&1; then
  dup_names="$(grep -E '^[A-Za-z0-9_-]+ v[0-9]' "$dups_log" | awk '{print $1}' | sort -u)"
  dup_count=0
  if [ -n "$dup_names" ]; then
    dup_count="$(printf '%s\n' "$dup_names" | wc -l | tr -d '[:space:]')"
  fi
  dup_list="$(grep -E '^[A-Za-z0-9_-]+ v[0-9]' "$dups_log" | awk '{print $1 "@" $2}' | tr '\n' ' ' | sed 's/ $//')"
  max_dups="${CIRCULA_MAX_DUP_CRATES:-}"
  if [ -n "$max_dups" ] && ! [[ "$max_dups" =~ ^[0-9]+$ ]]; then
    # A mistyped threshold must not silently disable the gate.
    record FAIL g "duplicate dependencies" "CIRCULA_MAX_DUP_CRATES must be a non-negative integer, got '$max_dups'"
  elif [ -n "$max_dups" ] && [ "$dup_count" -gt "$max_dups" ]; then
    record FAIL g "duplicate dependencies" "$dup_count duplicated crates exceeds CIRCULA_MAX_DUP_CRATES=$max_dups: $dup_list"
  else
    record PASS g "duplicate dependencies" "$dup_count duplicated crates (informational): ${dup_list:-none}"
  fi
else
  record FAIL g "duplicate dependencies" "cargo tree -d --locked failed"
  tail -n 15 "$dups_log" | sed 's/^/        /'
fi

echo "SUMMARY pass=$pass fail=$fail skip=$skip"
if [ "$fail" -gt 0 ]; then
  exit 1
fi
exit 0
