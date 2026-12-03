#!/usr/bin/env bash
# SEC-029 acceptance: "A build with a modified dependency checksum fails."
#
# Builds a tiny program that imports a real dependency (golang.org/x/crypto/argon2) inside a scratch module made from
# this repository's go.mod and go.sum, with -mod=readonly as the release build uses (scripts/package-release.sh).
# The unmodified go.sum must build (control, so a broken setup cannot pass as a refusal). Then, separately, the
# module-zip hash and the go.mod hash of that dependency are altered by one character; each build must fail with the
# go command's checksum-mismatch refusal, not with some other error.
#
#   scripts/test-gosum-tamper.sh
set -euo pipefail

cd "$(dirname "$0")/.."
GO="${GO:-go}"
DEP=golang.org/x/crypto

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

ver="$("$GO" list -m -f '{{.Version}}' "$DEP")"
[ -n "$ver" ] || { echo "test-gosum-tamper: $DEP is not a dependency" >&2; exit 1; }

cp go.mod go.sum "$work/"
cat >"$work/main.go" <<'EOF'
package main

import "golang.org/x/crypto/argon2"

func main() { _ = argon2.IDKey([]byte("p"), []byte("saltsaltsaltsalt"), 1, 8, 1, 16) }
EOF

build() {
  (cd "$work" && GOWORK=off GOFLAGS=-mod=readonly "$GO" build -o /dev/null . 2>&1)
}

# tamper LINE_SUFFIX: flip one character of the hash on the "$DEP $ver$LINE_SUFFIX h1:" line.
tamper() {
  local suffix="$1" prefix line hash flipped
  prefix="$DEP $ver$suffix h1:"
  cp go.sum "$work/go.sum"
  line="$(awk -v p="$prefix" 'index($0, p) == 1 { print; exit }' go.sum)"
  [ -n "$line" ] || { echo "test-gosum-tamper: no go.sum line for $prefix" >&2; exit 1; }
  hash="${line#"$prefix"}"
  if [ "${hash:0:1}" = A ]; then flipped="B${hash:1}"; else flipped="A${hash:1}"; fi
  awk -v want="$line" -v repl="$prefix$flipped" '$0 == want { print repl; next } { print }' go.sum >"$work/go.sum"
  if cmp -s go.sum "$work/go.sum"; then
    echo "test-gosum-tamper: tampering $prefix changed nothing" >&2
    exit 1
  fi
}

if ! out="$(build)"; then
  echo "test-gosum-tamper: control build with the unmodified go.sum failed:" >&2
  echo "$out" >&2
  exit 1
fi

for suffix in "" "/go.mod"; do
  tamper "$suffix"
  if out="$(build)"; then
    echo "test-gosum-tamper: build succeeded with a modified $DEP $ver$suffix checksum" >&2
    exit 1
  fi
  if ! grep -q 'checksum mismatch' <<<"$out"; then
    echo "test-gosum-tamper: build failed, but not with a checksum mismatch:" >&2
    echo "$out" >&2
    exit 1
  fi
  echo "ok: modified $DEP $ver$suffix checksum refused"
done
