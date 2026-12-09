#!/usr/bin/env bash
# OPS-035 sensitivity check for scripts/scan-release.sh: a clean archive passes, and archives that carry a secret
# canary, a secret-looking configuration value, a personal-data fixture (an e-mail address outside the reserved
# domains), a database file or a test source each fail. Without this, a scan that silently matched nothing would
# look the same as a clean release.
#
#   scripts/test-scan-release.sh
set -euo pipefail

cd "$(dirname "$0")/.."

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# archive NAME FILE CONTENT: a .tar.gz holding README.md plus FILE with CONTENT (FILE empty: README only).
archive() {
  local name="$1" file="$2" content="$3" root="$work/$1/circula-v0.0.0"
  mkdir -p "$root"
  echo "Circula release archive for the scan self-test." >"$root/README.md"
  if [ -n "$file" ]; then
    mkdir -p "$(dirname "$root/$file")"
    printf '%s\n' "$content" >"$root/$file"
  fi
  tar -C "$work/$1" -czf "$work/$name.tar.gz" circula-v0.0.0
  echo "$work/$name.tar.gz"
}

fail=0
clean="$(archive clean "" "")"
if ! scripts/scan-release.sh "$clean" >/dev/null; then
  echo "test-scan-release: a clean archive was reported" >&2
  fail=1
fi

canary=planted-Zq81canary-0099-value
cases=(
  "canary|notes.txt|value $canary|fixture secret or canary"
  "config-secret|ops/circula.env|CIRCULA_BACKUP_KEY=Zq81canary-config-value-0001|secret value in configuration"
  "personal-email|docs/members.txt|contact jane.doe@gmail.example.org"".uk|e-mail address outside reserved domains"
  "database|data/circula.db|SQLite format 3|forbidden file name"
  "test-source|internal/web/x_test.go|package web|forbidden file name"
)
for c in "${cases[@]}"; do
  IFS='|' read -r name file content rule <<<"$c"
  a="$(archive "$name" "$file" "$content")"
  if out="$(scripts/scan-release.sh -c "$canary" "$a" 2>&1)"; then
    echo "test-scan-release: $name was not reported" >&2
    fail=1
  elif ! grep -qF -- "$file: $rule" <<<"$out"; then
    echo "test-scan-release: $name was reported, but not as \"$rule\":" >&2
    echo "$out" >&2
    fail=1
  else
    echo "ok: $name reported as $rule"
  fi
done
exit "$fail"
