#!/usr/bin/env bash
# Self-test for scripts/check-release-notes.sh (OPS-026, QA-039, QA-044).
set -euo pipefail
cd "$(dirname "$0")/.."

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

ev="$tmp/evidence"
mkdir -p "$ev/v1.2.3"
export EVIDENCE_ROOT="$ev"

valid="$tmp/valid.md"
cat > "$valid" <<'EOF'
# Circula v1.2.3

<!-- template comments with vX.Y.Z or [placeholders] inside HTML comments must be ignored -->

## Breaking changes
none

## Schema changes
- 0035_example.sql: add example index.
- Backup required before upgrade: yes

## Configuration changes
none

## API changes
none

## Security fixes
none

## Required operator actions
none

## Evidence
- Evidence directory: [docs/qa/evidence/v1.2.3/](../qa/evidence/v1.2.3/)
EOF

if ! scripts/check-release-notes.sh "$valid" v1.2.3 >/dev/null; then
  echo "FAIL: expected valid release notes to pass" >&2
  exit 1
fi

expect_fail() {
  local name="$1" file="$2" want="$3"
  local out
  if out="$(scripts/check-release-notes.sh "$file" v1.2.3 2>&1)"; then
    echo "FAIL ($name): expected check-release-notes.sh to fail, but it passed" >&2
    exit 1
  fi
  if ! printf '%s\n' "$out" | grep -qiE "$want"; then
    echo "FAIL ($name): expected output matching /$want/, got:" >&2
    printf '%s\n' "$out" >&2
    exit 1
  fi
}

# 1. Bad heading
f="$tmp/bad-heading.md"
sed '1s/v1\.2\.3/v9.9.9/' "$valid" > "$f"
expect_fail "bad-heading" "$f" "first heading must name v1\.2\.3"

# 2. vX.Y.Z leftover
f="$tmp/leftover-version.md"
sed 's/none/see vX.Y.Z notes/' "$valid" > "$f"
expect_fail "vX.Y.Z-leftover" "$f" "template text vX\.Y\.Z"

# 3. Bracket placeholder leftover
f="$tmp/bracket-placeholder.md"
sed 's/none/[fill this in]/' "$valid" > "$f"
expect_fail "bracket-placeholder" "$f" "bracketed template placeholders"

# 4. Missing section
f="$tmp/missing-section.md"
awk '!/^## API changes$/ && !want_skip {print; next} /^## API changes$/ {want_skip=1; next} want_skip && /^## / {want_skip=0; print}' "$valid" > "$f"
expect_fail "missing-section" "$f" "API changes"

# 5. Missing "Backup required before upgrade" when Schema changes != none
f="$tmp/missing-backup-req.md"
grep -v "Backup required before upgrade" "$valid" > "$f"
expect_fail "missing-backup-required" "$f" "Backup required before upgrade"

# 6. Missing evidence directory
f="$tmp/missing-evidence.md"
sed 's/v1\.2\.3/v1.2.4/g' "$valid" > "$f"
if out="$(scripts/check-release-notes.sh "$f" v1.2.4 2>&1)"; then
  echo "FAIL (missing-evidence-dir): expected failure when evidence dir is absent" >&2
  exit 1
fi
if ! printf '%s\n' "$out" | grep -qi "evidence directory"; then
  echo "FAIL (missing-evidence-dir): unexpected output: $out" >&2
  exit 1
fi

echo "test-check-release-notes: ok"
