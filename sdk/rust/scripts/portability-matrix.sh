#!/usr/bin/env bash
# Rust SDK portability matrix. Run from anywhere; the script changes into sdk/rust itself.
#
#   a   host            cargo check --no-default-features  (core, econ, crypto[, sdk])
#   a2  features/argon2 crypto --no-default-features --features argon2, cargo test crypto --features argon2,
#                       and (when circula-sdk exists) sdk --no-default-features --features argon2 & --all-features
#   b   wasm32          same crates as (a), --target wasm32-unknown-unknown
#   c   wasm release    cargo build --release -p circula-wasm for wasm32-unknown-unknown, reports .wasm size
#   c2  wasm repro      build circula-wasm twice into separate temp CARGO_TARGET_DIRs with --remap-path-prefix
#                       and verify identical SHA-256 digests (runs by default when wasm32 is installed; --no-repro skips)
#   c3  wasm node smoke node crates/circula-wasm/tests/wasm_node_smoke.mjs (when node is installed)
#   d   32-bit usize    same crates as (a), --target i686-unknown-linux-gnu (check only)
#   e   big-endian      same crates as (a), --target s390x-unknown-linux-gnu (check only, no link)
#   e2  aarch64 linux   same crates as (a), --target aarch64-unknown-linux-gnu (check only; native link/tests need native runner)
#   e3  windows gnu     same crates as (a), --target x86_64-pc-windows-gnu (check only; native link/tests need native runner)
#   e4  macos arm64     same crates as (a), --target aarch64-apple-darwin (check only; native link/tests need native runner)
#   f   MSRV core/econ  cargo +1.81.0 check --no-default-features -p circula-core -p circula-econ (needs --msrv)
#   f2  MSRV workspace  cargo +1.85.0 check --workspace (needs --msrv)
#   g   duplicates      cargo tree -d --locked (informational unless CIRCULA_MAX_DUP_CRATES is set)
#
# Every cargo call uses --locked and CARGO_BUILD_JOBS (default 2). Nothing here edits Cargo.lock or the repo.
#
# Usage: portability-matrix.sh [--install-targets] [--msrv] [--repro|--no-repro] [-h|--help]
#   --install-targets  run `rustup target add` for any missing cross target
#   --msrv             run checks f and f2; installs each MSRV toolchain (minimal profile) if missing
#   --repro            explicitly enable check c2 (enabled by default when wasm32 is installed)
#   --no-repro         skip check c2 (WASM reproducible-build double compile)
#
# Environment:
#   CARGO_BUILD_JOBS                  parallel jobs, default 2
#   CIRCULA_MSRV_TOOLCHAIN            core/econ MSRV toolchain, default 1.81.0
#   CIRCULA_WORKSPACE_MSRV_TOOLCHAIN  workspace MSRV toolchain, default 1.85.0
#   CIRCULA_MSRV_INSTALL_SECS         time box per toolchain install, default 300
#   CIRCULA_MAX_DUP_CRATES            when set to an integer, check g fails if more distinct duplicated crates exist
#
# Output: one PASS, FAIL or SKIP line per check, then a summary line.
# Exit status: 1 when any check FAILs, otherwise 0. SKIP never fails the run, so CI should pass both flags
# and treat any SKIP line as a finding.
set -u -o pipefail

WASM_TARGET="wasm32-unknown-unknown"
I686_TARGET="i686-unknown-linux-gnu"
S390X_TARGET="s390x-unknown-linux-gnu"
AARCH64_LINUX_TARGET="aarch64-unknown-linux-gnu"
WIN64_TARGET="x86_64-pc-windows-gnu"
AARCH64_DARWIN_TARGET="aarch64-apple-darwin"

MSRV_TOOLCHAIN="${CIRCULA_MSRV_TOOLCHAIN:-1.81.0}"
WORKSPACE_MSRV_TOOLCHAIN="${CIRCULA_WORKSPACE_MSRV_TOOLCHAIN:-1.85.0}"
MSRV_INSTALL_SECS="${CIRCULA_MSRV_INSTALL_SECS:-300}"
export CARGO_BUILD_JOBS="${CARGO_BUILD_JOBS:-2}"

install_targets=0
run_msrv=0
run_repro=1
for arg in "$@"; do
  case "$arg" in
    --install-targets) install_targets=1 ;;
    --msrv) run_msrv=1 ;;
    --repro) run_repro=1 ;;
    --no-repro) run_repro=0 ;;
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

# Absolutize relative CARGO_TARGET_DIR before changing into sdk/rust.
if [ -n "${CARGO_TARGET_DIR:-}" ] && [[ "$CARGO_TARGET_DIR" != /* ]]; then
  CARGO_TARGET_DIR="$PWD/$CARGO_TARGET_DIR"
  export CARGO_TARGET_DIR
fi

cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 2

CORE_CRATES=(-p circula-core -p circula-econ -p circula-crypto)
CORE_CRATES_LABEL="core, econ, crypto"
has_circula_sdk=0
if [ -d crates/circula-sdk ]; then
  CORE_CRATES+=(-p circula-sdk)
  CORE_CRATES_LABEL="core, econ, crypto, sdk"
  has_circula_sdk=1
fi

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

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    return 1
  fi
}

# toolchain_installed TOOLCHAIN: exact or hyphen-delimited prefix match (handles hyphenated toolchains).
toolchain_installed() {
  local tc="$1" installed name _rest
  installed="$(rustup toolchain list 2>/dev/null)" || return 1
  while read -r name _rest; do
    if [[ "$name" == "$tc" || "$name" == "$tc-"* ]]; then
      return 0
    fi
  done <<<"$installed"
  return 1
}

# run_msrv_check ID DESCRIPTION TOOLCHAIN CARGO_ARGS...
run_msrv_check() {
  local id="$1" desc="$2" tc="$3"
  shift 3
  if [ "$run_msrv" -ne 1 ]; then
    record SKIP "$id" "$desc" "not requested (rerun with --msrv)"
    return 0
  fi
  if ! command -v rustup >/dev/null 2>&1; then
    record SKIP "$id" "$desc" "unverified: rustup not found"
    return 0
  fi
  local ready=1
  if ! toolchain_installed "$tc"; then
    ready=0
    if command -v timeout >/dev/null 2>&1; then
      timeout "$MSRV_INSTALL_SECS" rustup toolchain install "$tc" --profile minimal \
        >"$logdir/msrv-$id-install.log" 2>&1 && ready=1
    else
      rustup toolchain install "$tc" --profile minimal \
        >"$logdir/msrv-$id-install.log" 2>&1 && ready=1
    fi
  fi
  if [ "$ready" -ne 1 ]; then
    record SKIP "$id" "$desc" "unverified: toolchain $tc install failed or timed out after ${MSRV_INSTALL_SECS}s"
    tail -n 5 "$logdir/msrv-$id-install.log" 2>/dev/null | sed 's/^/        /'
    return 0
  fi
  run_check "$id" "$desc" cargo "+$tc" "$@"
}

echo "portability-matrix: rustc $(rustc --version 2>/dev/null | cut -d' ' -f2), CARGO_BUILD_JOBS=$CARGO_BUILD_JOBS"

# (a) host, no default features
run_check a "host no-default-features ($CORE_CRATES_LABEL)" \
  cargo check --locked --no-default-features "${CORE_CRATES[@]}"

# (a2) optional feature combinations & argon2 tests
run_check a2-crypto-check "circula-crypto --no-default-features --features argon2" \
  cargo check --locked -p circula-crypto --no-default-features --features argon2
run_check a2-crypto-test "circula-crypto tests (--features argon2)" \
  cargo test --locked -p circula-crypto --features argon2
if [ "$has_circula_sdk" -eq 1 ]; then
  run_check a2-sdk-argon2 "circula-sdk --no-default-features --features argon2" \
    cargo check --locked -p circula-sdk --no-default-features --features argon2
  run_check a2-sdk-all "circula-sdk --all-features" \
    cargo check --locked -p circula-sdk --all-features
else
  record SKIP a2-sdk "circula-sdk feature matrix" "crates/circula-sdk not present in this checkout"
fi

# (b) wasm32 check of the portable crates
target_check b "wasm32 no-default-features ($CORE_CRATES_LABEL)" "$WASM_TARGET"

# (c) wasm32 release cdylib and its size
wasm_built=0
wasm_file="${CARGO_TARGET_DIR:-target}/$WASM_TARGET/release/circula_wasm.wasm"
if ensure_target "$WASM_TARGET"; then
  if run_check c "wasm32 release build of circula-wasm" \
    cargo build --locked --release --target "$WASM_TARGET" -p circula-wasm; then
    wasm_built=1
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

# (c2) wasm32 reproducible-build check across two independent CARGO_TARGET_DIRs
build_repro_encoded_rustflags() {
  local target_dir="$1"
  local sep=$'\x1f'
  local out=""
  if [ -n "${CARGO_ENCODED_RUSTFLAGS:-}" ]; then
    out="$CARGO_ENCODED_RUSTFLAGS"
  elif [ -n "${RUSTFLAGS:-}" ]; then
    local -a existing=()
    local f
    # Split RUSTFLAGS on ASCII whitespace without pathname expansion, matching Cargo.
    set -f
    for f in $RUSTFLAGS; do
      existing+=("$f")
    done
    set +f
    if [ "${#existing[@]}" -gt 0 ]; then
      local old_ifs="$IFS"
      IFS="$sep"
      out="${existing[*]}"
      IFS="$old_ifs"
    fi
  fi
  local remap_src="--remap-path-prefix=$PWD=/src"
  local remap_target="--remap-path-prefix=$target_dir=/target"
  if [ -n "$out" ]; then
    printf '%s' "${out}${sep}${remap_src}${sep}${remap_target}"
  else
    printf '%s' "${remap_src}${sep}${remap_target}"
  fi
}

if [ "$run_repro" -ne 1 ]; then
  record SKIP c2 "wasm32 reproducible build of circula-wasm" "disabled via --no-repro"
elif ! ensure_target "$WASM_TARGET"; then
  record SKIP c2 "wasm32 reproducible build of circula-wasm" "target $WASM_TARGET not installed (rerun with --install-targets)"
elif ! command -v sha256sum >/dev/null 2>&1 && ! command -v shasum >/dev/null 2>&1; then
  record SKIP c2 "wasm32 reproducible build of circula-wasm" "neither sha256sum nor shasum found in PATH"
else
  repro_dir1="$logdir/repro-1"
  repro_dir2="$logdir/repro-2"
  repro_flags1="$(build_repro_encoded_rustflags "$repro_dir1")"
  repro_flags2="$(build_repro_encoded_rustflags "$repro_dir2")"
  repro_ok=1
  if ! env -u RUSTFLAGS CARGO_TARGET_DIR="$repro_dir1" CARGO_ENCODED_RUSTFLAGS="$repro_flags1" \
    cargo build --locked --release --target "$WASM_TARGET" -p circula-wasm >"$logdir/c2-1.log" 2>&1; then
    repro_ok=0
    record FAIL c2 "wasm32 reproducible build of circula-wasm" "first build failed"
    tail -n 15 "$logdir/c2-1.log" | sed 's/^/        /'
  elif ! env -u RUSTFLAGS CARGO_TARGET_DIR="$repro_dir2" CARGO_ENCODED_RUSTFLAGS="$repro_flags2" \
    cargo build --locked --release --target "$WASM_TARGET" -p circula-wasm >"$logdir/c2-2.log" 2>&1; then
    repro_ok=0
    record FAIL c2 "wasm32 reproducible build of circula-wasm" "second build failed"
    tail -n 15 "$logdir/c2-2.log" | sed 's/^/        /'
  fi
  if [ "$repro_ok" -eq 1 ]; then
    w1="$repro_dir1/$WASM_TARGET/release/circula_wasm.wasm"
    w2="$repro_dir2/$WASM_TARGET/release/circula_wasm.wasm"
    if [ ! -f "$w1" ] || [ ! -f "$w2" ]; then
      record FAIL c2 "wasm32 reproducible build of circula-wasm" "missing built .wasm artifacts"
    else
      h1="$(sha256_file "$w1")"
      h2="$(sha256_file "$w2")"
      if [ -n "$h1" ] && [ "$h1" = "$h2" ]; then
        record PASS c2 "wasm32 reproducible build of circula-wasm" "sha256=$h1"
      else
        record FAIL c2 "wasm32 reproducible build of circula-wasm" "digest mismatch: build1=$h1 build2=$h2"
      fi
    fi
  fi
fi

# (c3) Node.js WebAssembly runtime smoke test
smoke_script="crates/circula-wasm/tests/wasm_node_smoke.mjs"
default_wasm="target/$WASM_TARGET/release/circula_wasm.wasm"
if [ "$wasm_built" -ne 1 ]; then
  record SKIP c3 "wasm32 Node.js runtime smoke test" "wasm release build did not run or failed"
elif ! command -v node >/dev/null 2>&1; then
  record SKIP c3 "wasm32 Node.js runtime smoke test" "node not found in PATH"
elif [ ! -f "$smoke_script" ]; then
  record SKIP c3 "wasm32 Node.js runtime smoke test" "$smoke_script not present"
elif [ ! -f "$wasm_file" ]; then
  record SKIP c3 "wasm32 Node.js runtime smoke test" "built artifact not found at $wasm_file"
elif grep -Fq "CARGO_TARGET_DIR" "$smoke_script"; then
  run_check c3 "wasm32 Node.js runtime smoke test" node "$smoke_script" "$wasm_file"
elif [ -n "${CARGO_TARGET_DIR:-}" ] && [ ! "$wasm_file" -ef "$default_wasm" ]; then
  record SKIP c3 "wasm32 Node.js runtime smoke test" "$smoke_script does not support custom CARGO_TARGET_DIR ($CARGO_TARGET_DIR)"
else
  run_check c3 "wasm32 Node.js runtime smoke test" node "$smoke_script"
fi

# (d) 32-bit usize (check only; native linking/tests require a 32-bit linker/runner)
target_check d "32-bit usize ($I686_TARGET, check only)" "$I686_TARGET"

# (e) big-endian (check only, no link; native linking/tests require an s390x runner)
target_check e "big-endian ($S390X_TARGET, check only, no link)" "$S390X_TARGET"

# (e2..e4) Additional cross-architecture check-only targets.
# Native linking and running tests on these targets require native runners/toolchains.
target_check e2 "ARM64 Linux ($AARCH64_LINUX_TARGET, check only)" "$AARCH64_LINUX_TARGET"
target_check e3 "Windows x86_64 GNU ($WIN64_TARGET, check only)" "$WIN64_TARGET"
target_check e4 "Apple Silicon macOS ($AARCH64_DARWIN_TARGET, check only)" "$AARCH64_DARWIN_TARGET"

# (f) MSRV core/econ (1.81.0) and workspace (1.85.0)
run_msrv_check f "MSRV $MSRV_TOOLCHAIN (core, econ)" "$MSRV_TOOLCHAIN" \
  check --locked --no-default-features -p circula-core -p circula-econ
run_msrv_check f2 "workspace MSRV $WORKSPACE_MSRV_TOOLCHAIN (--workspace)" "$WORKSPACE_MSRV_TOOLCHAIN" \
  check --locked --workspace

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
