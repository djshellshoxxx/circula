#!/usr/bin/env bash
# Runs all fast deterministic Circula Protocol Specification (CPS) conformance suites:
#   - Interface contract & coverage registry schema/SHA-256 verification
#   - Python schema, reference, math, decision, diagram, reservation, direct-sum, and aggregate qualifications
#   - Node.js strict JSON, controller hash, controller math, and composed qualifications
#   - Go //go:build ignore differential adapters (money, budget, controller, reward, audit, activity, mutual-credit)
#   - Optional: --with-rust invokes Rust SDK conformance when sdk/rust exists
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

WITH_RUST=0
for arg in "$@"; do
  case "$arg" in
    --with-rust) WITH_RUST=1 ;;
    *)
      echo "usage: $0 [--with-rust]" >&2
      exit 2
      ;;
  esac
done

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/circula-cps-conformance.XXXXXX")"
trap 'rm -rf "$WORK_DIR"' EXIT

echo "[1/5] Validating interface-contract.json and machine-readable-coverage.json..."
python3 -B - <<'PY'
import hashlib
import json
import sys
from pathlib import Path

from jsonschema import Draft202012Validator

sys.path.insert(0, str(Path("docs/protocols/conformance").resolve()))
from reference import strict_json

proto = Path("docs/protocols")

ic = strict_json((proto / "interface-contract.json").read_bytes())
ic_schema = strict_json((proto / "interface-contract.schema.json").read_bytes())
Draft202012Validator.check_schema(ic_schema)
Draft202012Validator(ic_schema).validate(ic)

module_ids = [m["id"] for m in ic["modules"]]
if len(module_ids) != len(set(module_ids)):
    raise AssertionError("duplicate module id in interface-contract.json")

cov = strict_json((proto / "machine-readable-coverage.json").read_bytes())
cov_schema = strict_json((proto / "machine-readable-coverage.schema.json").read_bytes())
Draft202012Validator.check_schema(cov_schema)
Draft202012Validator(cov_schema).validate(cov)
available = {vol["id"]: set(vol["available"]) for vol in cov["volumes"]}

for mod in ic["modules"]:
    # A valid digest on a different file must never substitute for a declared asset.
    assets = set(mod["models"] + mod["schemas"] + mod["vectors"])
    references = assets.union(mod["adapters"], mod["conformance"])
    pins = set(mod["pinned_sha256"])
    if references != pins:
        raise AssertionError(
            f"{mod['id']}: unpinned references {sorted(references - pins)}, "
            f"unreferenced pins {sorted(pins - references)}"
        )
    missing = assets - available[mod["cps_volume"]]
    if missing:
        raise AssertionError(f"{mod['id']}: absent from {mod['cps_volume']} coverage: {sorted(missing)}")
    for rel, expected_sha in mod["pinned_sha256"].items():
        target = proto / rel
        if not target.is_file():
            raise AssertionError(f"missing pinned file for {mod['id']}: {rel}")
        actual_sha = hashlib.sha256(target.read_bytes()).hexdigest()
        if actual_sha != expected_sha:
            raise AssertionError(f"SHA-256 mismatch for {rel}: got {actual_sha}, expected {expected_sha}")

for vol in cov["volumes"]:
    for rel in vol["available"]:
        if not (proto / rel).is_file():
            raise AssertionError(f"missing coverage asset in {vol['id']}: {rel}")

print(json.dumps({
    "interface_contract_modules": len(ic["modules"]),
    "pinned_files_verified": sum(len(m["pinned_sha256"]) for m in ic["modules"]),
    "coverage_partial_volumes": sum(v["status"] == "partial-machine-model" for v in cov["volumes"]),
}, sort_keys=True))
PY

echo "[2/5] Running Python schema and semantic qualification suites..."
python3 -B docs/protocols/conformance/reference.py
python3 -B -m unittest discover -s docs/protocols/conformance -v
python3 -B docs/protocols/conformance/schema_qualification.py -v
python3 -B docs/protocols/conformance/extended_schema_qualification.py -v
python3 -B docs/protocols/conformance/capacity_qualification.py
python3 -B docs/protocols/conformance/controller.py
python3 -B docs/protocols/conformance/controller_preflight.py
python3 -B docs/protocols/conformance/controller_math_schema_qualification.py -v
python3 -B docs/protocols/conformance/controller_decision_qualification.py -v
python3 -B docs/protocols/conformance/multicategory_qualification.py -v
python3 -B docs/protocols/conformance/math_qualification.py -v
python3 -B docs/protocols/conformance/binding_qualification.py -v
python3 -B docs/protocols/conformance/reward_model_qualification.py -v
python3 -B docs/protocols/conformance/diagram_qualification.py
python3 -B docs/protocols/conformance/reservation_qualification.py
python3 -B docs/protocols/conformance/direct_sum_qualification.py
python3 -B docs/protocols/conformance/aggregate_qualification.py

echo "[3/5] Running Node.js strict JSON and controller qualification suites..."
node docs/protocols/conformance/strict_json_qualification.mjs
node docs/protocols/conformance/controller_hash_qualification.mjs
node docs/protocols/conformance/controller_math_qualification.mjs
node docs/protocols/conformance/controller_composed_qualification.mjs

echo "[4/5] Building and running Go differential adapters and live protocolcheck suite..."
for adapter in money budget controller reward audit activity; do
  go build -o "$WORK_DIR/${adapter}_adapter" "docs/protocols/conformance/${adapter}_adapter.go"
done

python3 -B docs/protocols/conformance/money_qualification.py "$WORK_DIR/money_adapter"
python3 -B docs/protocols/conformance/mutual_credit_qualification.py "$WORK_DIR/money_adapter"
python3 -B docs/protocols/conformance/budget_qualification.py "$WORK_DIR/budget_adapter"
python3 -B docs/protocols/conformance/budget_trace_qualification.py "$WORK_DIR/budget_adapter"
python3 -B docs/protocols/conformance/controller_differential.py "$WORK_DIR/controller_adapter"
python3 -B docs/protocols/conformance/controller_fixed_go_qualification.py "$WORK_DIR/controller_adapter"
python3 -B docs/protocols/conformance/reward_differential.py "$WORK_DIR/reward_adapter"
python3 -B docs/protocols/conformance/audit_qualification.py "$WORK_DIR/audit_adapter"
python3 -B docs/protocols/conformance/activity_qualification.py "$WORK_DIR/activity_adapter"
go test -count=1 ./internal/protocolcheck/...

# A renamed, absent or skipped Go test can exit zero with -run. Require a
# passing result for each cross-language boundary before reporting success.
run_go_boundary() {
  local package="$1" test_name="$2"
  go test -count=1 -v -run "^${test_name}$" "$package" | tee "$WORK_DIR/$test_name.log"
  grep -Fq -- "--- PASS: $test_name (" "$WORK_DIR/$test_name.log" || {
    echo "Required conformance test did not pass: $test_name" >&2
    return 1
  }
}

run_go_boundary ./internal/service TestCPSAcceptance
run_go_boundary ./internal/service TestCPSDisputeDecisions
run_go_boundary ./internal/service TestCPSSignals
run_go_boundary ./internal/service TestCPSDualControl
run_go_boundary ./internal/service TestCPSExportGuards
run_go_boundary ./internal/service TestCPSNetworkAccess
run_go_boundary ./internal/service TestCPSSettlementAtomicity
run_go_boundary ./internal/service TestCPSSettlementMigrationCompatibility
run_go_boundary ./internal/service TestRustServiceFingerprints
run_go_boundary ./internal/api TestCPSMinorUnits
run_go_boundary ./cmd/circula TestRustRollbackParity

if [ "$WITH_RUST" -eq 1 ]; then
  echo "[5/5] Checking Rust SDK conformance and WebAssembly runtime..."
  if [ -f "sdk/rust/Cargo.toml" ]; then
    (
      cd "$ROOT/sdk/rust"
      cargo check --locked -p circula-sdk --no-default-features
      cargo test --locked --workspace
      cargo test --locked -p circula-crypto --features argon2
      cargo run --locked -p circula-conformance -- --protocols-dir ../../docs/protocols
      cargo build --locked --release --target wasm32-unknown-unknown -p circula-wasm
      node crates/circula-wasm/tests/wasm_node_smoke.mjs
    )
    for f in site/*.js; do
      node --check "$f"
    done
    node --test scripts/test_site_verifier.mjs
    CIRCULA_RUST_CLIENT_LIVE=1 run_go_boundary ./internal/api TestRustClientLive
    CIRCULA_RUST_BACKUP_LIVE=1 run_go_boundary ./cmd/circula TestRustSignedBackupLive
  else
    echo "sdk/rust/Cargo.toml not present; cannot run --with-rust conformance" >&2
    exit 1
  fi
else
  echo "[5/5] Rust SDK conformance skipped (pass --with-rust to enable)"
fi

echo "All protocol conformance suites passed."
