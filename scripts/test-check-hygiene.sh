#!/usr/bin/env bash
# QA-043 acceptance: "a test shows that the hygiene scan reports a planted address".
#
# Builds a scratch git repository holding only scripts/check-hygiene.sh, then runs its QA-043 section
# (--qa043-only) four times:
#   1. clean fixtures in every scanned location          -> must pass (control)
#   2. real-looking e-mail planted in a cmd/ test          -> must fail and name the address
#   3. real-looking e-mail planted in a scripts/ test file -> must fail and name the address
#   4. phone-number-like string planted in a cmd/ test     -> must fail and name the pattern
#
#   scripts/test-check-hygiene.sh
set -euo pipefail

cd "$(dirname "$0")/.."
script="$PWD/scripts/check-hygiene.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

git init -q "$work"
mkdir -p "$work/scripts" "$work/cmd/circula" "$work/internal/x" "$work/e2e"
cp "$script" "$work/scripts/check-hygiene.sh"
printf 'package main\n// carol@example.org uses a reserved domain\n' >"$work/cmd/circula/ok_test.go"
printf 'package x\n// bob@example.net\n' >"$work/internal/x/ok_test.go"
printf '# dave@test\n' >"$work/scripts/test_ok.py"
git -C "$work" add -A

run() { (cd "$work" && bash scripts/check-hygiene.sh --qa043-only 2>&1); }
fails=0
expect() { # name, want (pass|fail), needle
  local out rc=0
  out="$(run)" || rc=$?
  if [ "$2" = pass ] && [ "$rc" -ne 0 ]; then echo "FAIL $1: expected pass, got rc=$rc"; echo "$out"; fails=1; return; fi
  if [ "$2" = fail ]; then
    if [ "$rc" -eq 0 ]; then echo "FAIL $1: planted value was not reported"; fails=1; return; fi
    if ! grep -qF -- "$3" <<<"$out"; then echo "FAIL $1: refusal does not name $3"; echo "$out"; fails=1; return; fi
  fi
  echo "ok   $1"
}

expect "clean fixtures pass" pass
printf '// real.person@gmail.com\n' >>"$work/cmd/circula/ok_test.go"
git -C "$work" add -A
expect "planted e-mail in cmd test" fail "real.person@gmail.com"
printf 'package main\n// carol@example.org\n' >"$work/cmd/circula/ok_test.go"
printf '# jane.roe@corp.io\n' >>"$work/scripts/test_ok.py"
git -C "$work" add -A
expect "planted e-mail in scripts test" fail "jane.roe@corp.io"
printf '# dave@test\n' >"$work/scripts/test_ok.py"
printf 'package main\n// call 415 555 0100 now\n' >"$work/cmd/circula/ok_test.go"
git -C "$work" add -A
expect "planted phone number in cmd test" fail "415 555 0100"
exit "$fails"
