#!/usr/bin/env python3
"""Unit tests for scripts/rust-licenses.py."""

from __future__ import annotations

import importlib.util
import sys
import unittest
from pathlib import Path

SCRIPT_PATH = Path(__file__).resolve().parent / "rust-licenses.py"
SPEC = importlib.util.spec_from_file_location("rust_licenses", SCRIPT_PATH)
assert SPEC is not None and SPEC.loader is not None
rust_licenses = importlib.util.module_from_spec(SPEC)
sys.modules[SPEC.name] = rust_licenses
SPEC.loader.exec_module(rust_licenses)

ALLOW = {"MIT", "BSD-2-Clause", "BSD-3-Clause", "Apache-2.0", "ISC", "MPL-2.0"}


class TestSPDXEvaluation(unittest.TestCase):
    def test_single_and_compound_expressions(self) -> None:
        self.assertTrue(rust_licenses.evaluate_spdx("MIT", ALLOW)[0])
        self.assertTrue(rust_licenses.evaluate_spdx("Apache-2.0", ALLOW)[0])
        self.assertTrue(rust_licenses.evaluate_spdx("MIT OR Apache-2.0", ALLOW)[0])
        self.assertTrue(rust_licenses.evaluate_spdx("MIT/Apache-2.0", ALLOW)[0])
        self.assertTrue(rust_licenses.evaluate_spdx("Apache-2.0 / MIT", ALLOW)[0])
        self.assertTrue(rust_licenses.evaluate_spdx("MIT OR Apache-2.0 OR LGPL-2.1-or-later", ALLOW)[0])
        self.assertTrue(rust_licenses.evaluate_spdx("Unlicense OR MIT", ALLOW)[0])
        self.assertTrue(rust_licenses.evaluate_spdx("Apache-2.0 WITH LLVM-exception OR MIT", ALLOW)[0])
        self.assertTrue(rust_licenses.evaluate_spdx("MIT AND BSD-3-Clause", ALLOW)[0])
        self.assertTrue(rust_licenses.evaluate_spdx("(MIT OR Apache-2.0) AND ISC", ALLOW)[0])

    def test_rejects_disallowed_missing_and_invalid(self) -> None:
        for bad in [
            None,
            "",
            "   ",
            "GPL-3.0-only",
            "AGPL-3.0-only",
            "MIT AND GPL-3.0-only",
            "(MIT OR Apache-2.0) AND Unicode-3.0",
            "MIT OR",
            "(MIT",
        ]:
            ok, rejected = rust_licenses.evaluate_spdx(bad, ALLOW)
            self.assertFalse(ok, f"expected {bad!r} to be rejected")
            self.assertTrue(rejected, f"expected non-empty rejection reason for {bad!r}")


class TestBuildOnlyException(unittest.TestCase):
    def _metadata(self, proc_macro_bridge: bool) -> dict:
        bridge_kind = ["proc-macro"] if proc_macro_bridge else ["lib"]
        return {
            "workspace_members": ["app"],
            "packages": [
                {
                    "id": "app",
                    "name": "circula-core",
                    "version": "0.1.0",
                    "source": None,
                    "license": "AGPL-3.0-only",
                    "targets": [{"kind": ["lib"]}],
                },
                {
                    "id": "bridge",
                    "name": "serde_derive",
                    "version": "1.0.0",
                    "source": "registry+crates",
                    "license": "MIT OR Apache-2.0",
                    "targets": [{"kind": bridge_kind}],
                },
                {
                    "id": "ui",
                    "name": "unicode-ident",
                    "version": "1.0.27",
                    "source": "registry+crates",
                    "license": "(MIT OR Apache-2.0) AND Unicode-3.0",
                    "targets": [{"kind": ["lib"]}],
                },
            ],
            "resolve": {
                "nodes": [
                    {
                        "id": "app",
                        "deps": [{"pkg": "bridge", "dep_kinds": [{"kind": None}]}],
                    },
                    {
                        "id": "bridge",
                        "deps": [{"pkg": "ui", "dep_kinds": [{"kind": None}]}],
                    },
                    {"id": "ui", "deps": []},
                ]
            },
        }

    def test_unicode_ident_allowed_only_via_proc_macro(self) -> None:
        errors, notes = rust_licenses.check_metadata(self._metadata(proc_macro_bridge=True), ALLOW)
        self.assertEqual(errors, [])
        self.assertEqual(len(notes), 1)
        self.assertIn("unicode-ident", notes[0])

    def test_unicode_ident_rejected_as_runtime_dependency(self) -> None:
        errors, _ = rust_licenses.check_metadata(self._metadata(proc_macro_bridge=False), ALLOW)
        self.assertEqual(len(errors), 1)
        self.assertIn("unicode-ident", errors[0])

    def test_unicode_ident_rejected_when_direct_runtime_dep(self) -> None:
        meta = self._metadata(proc_macro_bridge=True)
        meta["resolve"]["nodes"][0]["deps"].append({"pkg": "ui", "dep_kinds": [{"kind": None}]})
        errors, _ = rust_licenses.check_metadata(meta, ALLOW)
        self.assertEqual(len(errors), 1)
        self.assertIn("unicode-ident", errors[0])

    def test_other_disallowed_crate_always_rejected(self) -> None:
        meta = self._metadata(proc_macro_bridge=True)
        meta["packages"].append(
            {
                "id": "evil",
                "name": "evil-gpl",
                "version": "0.1.0",
                "source": "registry+crates",
                "license": "GPL-3.0-only",
                "targets": [{"kind": ["proc-macro"]}],
            }
        )
        errors, _ = rust_licenses.check_metadata(meta, ALLOW)
        self.assertEqual(len(errors), 1)
        self.assertIn("evil-gpl", errors[0])


if __name__ == "__main__":
    unittest.main()
