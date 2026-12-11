#!/usr/bin/env bash
# OPS-026 acceptance: scripts/check-release-notes.sh refuses incomplete release notes and accepts a complete record.
#
# Each case writes a release record into a scratch directory, points EVIDENCE_ROOT at a scratch evidence tree and
# runs the checker. A valid record must pass (control, so a broken harness cannot pass as a refusal); every defect
# the checker documents must fail with a message naming that defect, not with some other error.
#
#   scripts/test-check-release-notes.sh
set -euo pipefail

cd "$(dirname "$0")/.."
checker="$PWD/scripts/check-release-notes.sh"
template="$PWD/docs/releases/TEMPLATE.md"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
export EVIDENCE_ROOT="$work/evidence"
V=v1.2.3
mkdir -p "$EVIDENCE_ROOT/$V"

# write_notes FILE [heading] [schema] [api] [evidence]: a complete record, with one part replaceable per case.
write_notes() {
  local f="$1" heading="${2-# Circula $V}" schema="${3-- none}" api="${4-- none}"
  local evidence="${5-- Evidence directory: [docs/qa/evidence/$V/](../qa/evidence/$V/)}"
  {
    printf '%s\n\n' "$heading"
    printf '## Breaking changes\n- none\n\n'
    printf '## Schema changes\n%s\n\n' "$schema"
    printf '## Configuration changes\n- none\n\n'
    printf '## API changes\n%s\n\n' "$api"
    printf '## Security fixes\n- none\n\n'
    printf '## Required operator actions\n- none\n\n'
    printf '## Evidence\n%s\n' "$evidence"
  } >"$f"
}

fails=0
case_pass() { # name (checks $n)
  local out rc=0
  out="$("$checker" "$n" "$V" 2>&1)" || rc=$?
  if [ "$rc" -eq 0 ]; then echo "ok   $1"; else echo "FAIL $1: expected pass, rc=$rc"; echo "$out"; fails=1; fi
}
case_fail() { # name file needle
  local out rc=0
  out="$("$checker" "$2" "$V" 2>&1)" || rc=$?
  if [ "$rc" -eq 0 ]; then echo "FAIL $1: defective record was accepted"; fails=1; return; fi
  if ! grep -qF -- "$3" <<<"$out"; then echo "FAIL $1: refusal does not mention '$3'"; echo "$out"; fails=1; return; fi
  echo "ok   $1"
}

n="$work/notes.md"
write_notes "$n";                                                              case_pass "complete record"
write_notes "$n" "# Circula v9.9.9";                                           case_fail "heading names another version" "$n" "first heading must name $V"
write_notes "$n" "# Circula vX.Y.Z";                                           case_fail "template version left in" "$n" "vX.Y.Z"
write_notes "$n" "# Circula $V" "- none" "- [none]";                           case_fail "bracketed placeholder left in" "$n" "placeholders are left in"
write_notes "$n" "# Circula $V" "- none" "";                                  case_fail "empty section" "$n" "section '## API changes' is empty"
write_notes "$n"; grep -v '^## API changes$' "$n" >"$n.x"; mv "$n.x" "$n";    case_fail "missing section" "$n" "section '## API changes' appears 0 times"
write_notes "$n"; printf '\n## Security fixes\n- none\n' >>"$n";               case_fail "duplicated section" "$n" "section '## Security fixes' appears 2 times"
write_notes "$n" "# Circula $V" "- Added migration 0031.";                     case_fail "schema change without backup statement" "$n" "Backup required before upgrade"
write_notes "$n" "# Circula $V" $'- Added migration 0031.\n- Backup required before upgrade: yes'; case_pass "schema change with backup statement"
write_notes "$n" "# Circula $V" "- none" "- none" "- Notes only.";             case_fail "evidence section does not link the directory" "$n" "Evidence must link docs/qa/evidence/$V/"
write_notes "$n"; printf '<!-- [placeholder] vX.Y.Z -->\n' >>"$n";            case_pass "HTML comments are ignored"
write_notes "$n"; rm -rf "$EVIDENCE_ROOT/$V";                                  case_fail "evidence directory missing" "$n" "does not exist"
mkdir -p "$EVIDENCE_ROOT/$V"

# The shipped template must never pass as a release record.
case_fail "unedited TEMPLATE.md is refused" "$template" "template"

rc=0; "$checker" >/dev/null 2>&1 || rc=$?
if [ "$rc" -eq 2 ]; then echo "ok   usage error exits 2"; else echo "FAIL usage error: rc=$rc, want 2"; fails=1; fi
rc=0; "$checker" "$work/absent.md" "$V" >/dev/null 2>&1 || rc=$?
if [ "$rc" -eq 1 ]; then echo "ok   missing file exits 1"; else echo "FAIL missing file: rc=$rc, want 1"; fails=1; fi
exit "$fails"
