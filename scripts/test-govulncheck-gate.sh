#!/usr/bin/env bash
# SEC-029 acceptance: "A seeded known-vulnerable dependency at or above the threshold fails the CI job."
#
# Runs the real gate (scripts/check_govulncheck.py, real govulncheck, real call analysis of this repository) against
# local vulnerability databases under scripts/testdata/govulncheck. The databases are file:// fixtures in the
# vuln.go.dev layout, so the data side needs no network. Each plants one entry for golang.org/x/crypto, whose version is
# the one pinned in go.mod (the planted ranges affect every version):
#   clean     no entries (control: the gate passes, so a broken setup cannot pass as a refusal)
#   called    GO-2099-0001 on argon2.IDKey, which this repository calls  -> the gate fails
#   uncalled  GO-2099-0002 on argon2.Key, which it imports but never calls -> a warning, the gate passes
# Waivers use a fixed --today so the result does not depend on the date: a valid waiver passes with a notice, an
# expired one fails, and a malformed waiver file fails. Each case also checks the gate's message, so a failure for
# some other reason (a scanner error, say) cannot stand in for the expected one.
#
#   scripts/test-govulncheck-gate.sh
set -euo pipefail

cd "$(dirname "$0")/.."
GATE=scripts/check_govulncheck.py
FIX="file://$PWD/scripts/testdata/govulncheck"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
fail=0

waivers() { # waivers NAME EXPIRES
  printf '{"waivers":[{"id":"GO-2099-0001","reason":"self-test: no fix released","expires":"%s"}]}\n' "$2" >"$work/$1.json"
  echo "$work/$1.json"
}
echo '{"waivers":[]}' >"$work/none.json"
echo '{"waivers":[{"id":"GO-2099-0001","reason":"","expires":"2030-01-01"}]}' >"$work/malformed.json"

# expect NAME WANT_STATUS WANT_TEXT -- GATE_ARGS...
expect() {
  local name="$1" want="$2" text="$3" status=0 out
  shift 4
  out="$(python3 -I "$GATE" "$@" 2>&1)" || status=$?
  if [ "$status" -ne "$want" ] || ! grep -qF -- "$text" <<<"$out"; then
    echo "test-govulncheck-gate: $name: wanted status $want and \"$text\", got status $status:" >&2
    echo "$out" >&2
    fail=1
    return
  fi
  echo "ok: $name"
}

expect "clean database passes" 0 "0 called, 0 not called" -- --db "$FIX/clean" --waivers "$work/none.json"
expect "called planted vulnerability fails" 1 "FAIL: called vulnerability GO-2099-0001" -- \
  --db "$FIX/called" --waivers "$work/none.json"
expect "uncalled planted vulnerability only warns" 0 "WARNING: vulnerability in a dependency this module does not call" -- \
  --db "$FIX/uncalled" --waivers "$work/none.json"
expect "unexpired waiver passes with a notice" 0 "NOTICE: called vulnerability waived until 2030-01-01" -- \
  --db "$FIX/called" --waivers "$(waivers valid 2030-01-01)" --today 2029-12-31
expect "waiver is valid through its expiry day" 0 "NOTICE: called vulnerability waived" -- \
  --db "$FIX/called" --waivers "$(waivers lastday 2030-01-01)" --today 2030-01-01
expect "expired waiver fails" 1 "waiver for GO-2099-0001 expired on 2030-01-01" -- \
  --db "$FIX/called" --waivers "$(waivers expired 2030-01-01)" --today 2030-01-02
expect "malformed waiver file fails" 1 "reason must be a non-empty string" -- \
  --db "$FIX/called" --waivers "$work/malformed.json"
expect "missing database is a scanner error, not a pass" 1 "FAIL: govulncheck exited" -- \
  --db "$FIX/absent" --waivers "$work/none.json"

# The repository's own waiver file must be valid, whatever it holds.
if ! python3 -I -c 'import sys; sys.path.insert(0, "scripts"); import check_govulncheck as g; g.load_waivers(open(".github/vuln-waivers.json").read())'; then
  echo "test-govulncheck-gate: .github/vuln-waivers.json is malformed" >&2
  fail=1
fi

exit "$fail"
