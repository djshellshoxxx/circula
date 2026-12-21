#!/usr/bin/env python3
"""ARC-024: Rust SDK dependency licence allowlist check (sdk/rust/Cargo.lock).

Checks every third-party crate in `cargo metadata --manifest-path sdk/rust/Cargo.toml
--locked --format-version 1` against `docs/legal/license-allowlist.txt`.

SPDX expressions support `OR`, `/`, `AND`, parentheses, and `WITH <exception>`
(matched against the base licence identifier). `A OR B` / `A / B` passes if
either side is allowlisted; `A AND B` passes only if both sides are allowlisted.

Audited build-only exception:
- `unicode-ident` carries `(MIT OR Apache-2.0) AND Unicode-3.0`. It is allowed
  ONLY when the Cargo resolve graph proves it is reachable exclusively through
  proc-macro crates or build-dependencies (never as a normal runtime dependency
  of any non-proc-macro crate).
"""

from __future__ import annotations

import argparse
import json
import re
import subprocess
import sys
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parent.parent
DEFAULT_MANIFEST = REPO_ROOT / "sdk" / "rust" / "Cargo.toml"
DEFAULT_ALLOWLIST = REPO_ROOT / "docs" / "legal" / "license-allowlist.txt"

BUILD_ONLY_EXCEPTIONS: dict[str, set[str]] = {
    "unicode-ident": {"Unicode-3.0"},
}

TOKEN_RE = re.compile(r"\s*(\(|\)|AND|OR|WITH|/|[A-Za-z0-9._+-]+)\s*")


class SPDXParseError(ValueError):
    """Raised when an SPDX licence expression cannot be parsed."""


def tokenize_spdx(expr: str) -> list[str]:
    tokens: list[str] = []
    pos = 0
    while pos < len(expr):
        if expr[pos].isspace():
            pos += 1
            continue
        m = TOKEN_RE.match(expr, pos)
        if not m:
            raise SPDXParseError(f"unexpected character at offset {pos} in {expr!r}")
        tokens.append(m.group(1))
        pos = m.end()
    if not tokens:
        raise SPDXParseError("empty SPDX expression")
    return tokens


class _SPDXParser:
    def __init__(self, tokens: list[str], allowlist: set[str]) -> None:
        self.tokens = tokens
        self.pos = 0
        self.allowlist = allowlist

    def peek(self) -> str | None:
        return self.tokens[self.pos] if self.pos < len(self.tokens) else None

    def consume(self) -> str:
        tok = self.tokens[self.pos]
        self.pos += 1
        return tok

    def parse(self) -> tuple[bool, list[str]]:
        ok, rejected = self.parse_or()
        if self.peek() is not None:
            raise SPDXParseError(f"unexpected trailing token {self.peek()!r}")
        return ok, rejected

    def parse_or(self) -> tuple[bool, list[str]]:
        ok, rejected = self.parse_and()
        while self.peek() in ("OR", "/"):
            self.consume()
            r_ok, r_rej = self.parse_and()
            if ok or r_ok:
                ok = True
                rejected = []
            else:
                rejected = rejected + r_rej
        return ok, rejected

    def parse_and(self) -> tuple[bool, list[str]]:
        ok, rejected = self.parse_primary()
        while self.peek() == "AND":
            self.consume()
            r_ok, r_rej = self.parse_primary()
            ok = ok and r_ok
            if ok:
                rejected = []
            else:
                rejected = rejected + r_rej
        return ok, rejected

    def parse_primary(self) -> tuple[bool, list[str]]:
        tok = self.peek()
        if tok is None:
            raise SPDXParseError("unexpected end of SPDX expression")
        if tok == "(":
            self.consume()
            ok, rejected = self.parse_or()
            if self.peek() != ")":
                raise SPDXParseError("missing closing parenthesis")
            self.consume()
            return ok, rejected
        if tok in (")", "AND", "OR", "/", "WITH"):
            raise SPDXParseError(f"unexpected operator {tok!r}")
        lic_id = self.consume()
        if self.peek() == "WITH":
            self.consume()
            exc = self.peek()
            if exc is None or exc in ("(", ")", "AND", "OR", "/", "WITH"):
                raise SPDXParseError(f"expected exception after WITH for {lic_id!r}")
            self.consume()
        if lic_id in self.allowlist:
            return True, []
        return False, [lic_id]


def evaluate_spdx(expr: str | None, allowlist: set[str]) -> tuple[bool, list[str]]:
    if not expr or not expr.strip():
        return False, ["MISSING"]
    try:
        tokens = tokenize_spdx(expr)
        return _SPDXParser(tokens, allowlist).parse()
    except SPDXParseError as exc:
        return False, [f"INVALID({exc})"]


def load_allowlist(path: Path) -> set[str]:
    entries: set[str] = set()
    for line in path.read_text(encoding="utf-8").splitlines():
        item = line.strip()
        if not item or item.startswith("#"):
            continue
        entries.add(item)
    if not entries:
        raise ValueError(f"license allowlist {path} is empty")
    return entries


def _is_proc_macro(pkg: dict[str, Any]) -> bool:
    targets = pkg.get("targets") or []
    return any("proc-macro" in (t.get("kind") or []) for t in targets)


def is_build_only_in_resolve(metadata: dict[str, Any], target_pkg_id: str) -> bool:
    """Return True iff target_pkg_id is NEVER linked at runtime into any workspace crate.

    Every edge from a workspace member down to target_pkg_id must cross at least
    one `build` dependency, `dev` dependency, or `proc-macro` crate.
    """
    pkgs_by_id = {p["id"]: p for p in metadata.get("packages", [])}
    resolve = metadata.get("resolve") or {}
    nodes_by_id = {n["id"]: n for n in resolve.get("nodes", [])}
    workspace_members = set(metadata.get("workspace_members") or [])
    if not workspace_members or not nodes_by_id:
        return False

    # Walk normal (runtime) dependencies of non-proc-macro crates starting from
    # each workspace member. If target_pkg_id is reachable, it is a runtime dep.
    visited: set[str] = set()
    stack = [wid for wid in workspace_members if wid in nodes_by_id]
    while stack:
        nid = stack.pop()
        if nid in visited:
            continue
        visited.add(nid)
        pkg = pkgs_by_id.get(nid)
        if pkg is None or _is_proc_macro(pkg):
            continue
        if nid == target_pkg_id:
            return False
        node = nodes_by_id.get(nid)
        if node is None:
            continue
        for dep in node.get("deps") or []:
            dep_id = dep["pkg"]
            dep_kinds = dep.get("dep_kinds") or []
            # If dep_kinds is absent (older cargo), treat conservatively as normal.
            is_normal = not dep_kinds or any(dk.get("kind") is None for dk in dep_kinds)
            if not is_normal:
                continue
            dep_pkg = pkgs_by_id.get(dep_id)
            if dep_pkg is None or _is_proc_macro(dep_pkg):
                continue
            if dep_id == target_pkg_id:
                return False
            if dep_id not in visited:
                stack.append(dep_id)
    return True


def check_metadata(metadata: dict[str, Any], allowlist: set[str]) -> tuple[list[str], list[str]]:
    """Return (errors, notes) for all third-party crates in cargo metadata."""
    errors: list[str] = []
    notes: list[str] = []
    third_party = [p for p in metadata.get("packages", []) if p.get("source") is not None]
    for pkg in sorted(third_party, key=lambda p: (p["name"], p["version"], p["id"])):
        name = pkg["name"]
        version = pkg["version"]
        lic = pkg.get("license")
        ok, rejected = evaluate_spdx(lic, allowlist)
        if ok:
            continue
        exc_set = BUILD_ONLY_EXCEPTIONS.get(name)
        if exc_set and is_build_only_in_resolve(metadata, pkg["id"]):
            exc_ok, _ = evaluate_spdx(lic, allowlist | exc_set)
            if exc_ok:
                notes.append(
                    f"build-only exception: {name} {version} ({lic}) is reachable only via proc-macro/build/dev deps"
                )
                continue
        reason = ", ".join(rejected) if rejected else "disallowed"
        errors.append(
            f"crate {name} {version} licence {lic!r} is not on the approved list (rejected: {reason})"
        )
    return errors, notes


def load_cargo_metadata(manifest_path: Path) -> dict[str, Any]:
    cmd = [
        "cargo",
        "metadata",
        "--manifest-path",
        str(manifest_path),
        "--locked",
        "--format-version",
        "1",
    ]
    proc = subprocess.run(cmd, capture_output=True, text=True, check=False)
    if proc.returncode != 0:
        raise RuntimeError(f"cargo metadata failed (exit {proc.returncode}): {proc.stderr.strip()}")
    return json.loads(proc.stdout)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Check Rust Cargo.lock licences against allowlist.")
    parser.add_argument("--manifest", type=Path, default=DEFAULT_MANIFEST)
    parser.add_argument("--allowlist", type=Path, default=DEFAULT_ALLOWLIST)
    parser.add_argument("--check", action="store_true", help="verify licences (default behaviour)")
    args = parser.parse_args(argv)

    allowlist = load_allowlist(args.allowlist)
    metadata = load_cargo_metadata(args.manifest)
    third_party_count = sum(1 for p in metadata.get("packages", []) if p.get("source") is not None)
    errors, notes = check_metadata(metadata, allowlist)
    for note in notes:
        print(f"rust dependency licences: {note}")
    if errors:
        for err in errors:
            print(err, file=sys.stderr)
        return 1
    print(f"rust dependency licences: ok ({third_party_count} third-party crates checked)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
