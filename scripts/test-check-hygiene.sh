#!/usr/bin/env bash
# Self-test for scripts/check-hygiene.sh (QA-043).
# Verifies clean files pass and planted non-reserved email addresses fail.
set -euo pipefail
cd "$(dirname "$0")/.."

# 1. Verify the live check-hygiene script passes on this repository (once tracked/staged, or in working tree copy).
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# Mirror tracked files plus our working-tree scripts into a temp git repo so
# git ls-files in check-hygiene.sh exercises our exact updated checks.
mkdir -p "$tmp/repo"
git archive HEAD | tar -x -C "$tmp/repo"
cp scripts/check-hygiene.sh "$tmp/repo/scripts/check-hygiene.sh"
cp scripts/test-check-release-notes.sh "$tmp/repo/scripts/test-check-release-notes.sh"
cp scripts/test-scan-release.sh "$tmp/repo/scripts/test-scan-release.sh"
chmod +x "$tmp/repo/scripts/"*.sh

(
  cd "$tmp/repo"
  git init -q
  git config user.email "ci@example.invalid"
  git config user.name "CI"
  git add -A
  git commit -q -m "snapshot"

  # Clean repo must pass.
  if ! scripts/check-hygiene.sh >/dev/null; then
    echo "FAIL: expected clean repo snapshot to pass check-hygiene.sh" >&2
    exit 1
  fi

  # Plant a real-looking email address (assembled dynamically so this file stays clean under QA-043).
  planted="alice.smith@""gmail.com"
  cat > cmd/circula/planted_qa043_test.go <<EOF
package main

const plantedEmail = "$planted"
EOF
  git add cmd/circula/planted_qa043_test.go

  if out="$(scripts/check-hygiene.sh 2>&1)"; then
    echo "FAIL: check-hygiene.sh should fail when cmd/circula/*_test.go contains $planted" >&2
    exit 1
  fi
  if ! printf '%s\n' "$out" | grep -qF "$planted"; then
    echo "FAIL: expected planted address $planted in QA-043 failure output, got:" >&2
    printf '%s\n' "$out" >&2
    exit 1
  fi

  git rm -qf cmd/circula/planted_qa043_test.go

  # Also verify scripts/*.sh is covered by QA-043.
  cat > scripts/planted_qa043.sh <<EOF
#!/usr/bin/env bash
# contact: $planted
EOF
  git add scripts/planted_qa043.sh
  if out="$(scripts/check-hygiene.sh 2>&1)"; then
    echo "FAIL: check-hygiene.sh should fail when scripts/*.sh contains $planted" >&2
    exit 1
  fi
  if ! printf '%s\n' "$out" | grep -qF "$planted"; then
    echo "FAIL: expected planted address $planted in scripts/*.sh failure output, got:" >&2
    printf '%s\n' "$out" >&2
    exit 1
  fi
)

echo "test-check-hygiene: ok"
