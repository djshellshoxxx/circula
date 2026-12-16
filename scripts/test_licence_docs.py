"""Regression checks for the licence statement (DEC-004, owner direction 2026-12-16).

* LICENSE is the SPDX AGPL-3.0 text (byte-identical digest).
* Generated or operator-facing text no longer says the product licence is absent or undecided,
  which contradicted the LICENSE file and the README Licence section.
"""
import hashlib
import pathlib
import re
import unittest

ROOT = pathlib.Path(__file__).resolve().parent.parent

AGPL_SHA256 = "d8a6cc31abc16b6748c7a21f21611f5a1ec33f67d22ca23d7da1c19b95496bee"

# Files that describe the product licence as absent or undecided. Each must agree with LICENSE.
LICENCE_STATEMENT_FILES = [
    "docs/wiki/Home.md",
    "scripts/licenses.sh",
    "docs/legal/DEPENDENCIES.md",
]

STALE_PATTERNS = [
    re.compile(r"No licence file yet"),
    re.compile(r"`LICENSE` is absent"),
    re.compile(r"Do not redistribute until one is added"),
    re.compile(r"product itself is undecided"),
    re.compile(r"Licence undecided"),
]


class LicenceDocsTest(unittest.TestCase):
    def test_licence_file_is_agpl_v3_text(self):
        data = (ROOT / "LICENSE").read_bytes()
        self.assertEqual(hashlib.sha256(data).hexdigest(), AGPL_SHA256)
        self.assertTrue(data.startswith(b"GNU AFFERO GENERAL PUBLIC LICENSE\nVersion 3, 19 November 2007"))

    def test_no_stale_licence_absent_or_undecided_statements(self):
        problems = []
        for rel in LICENCE_STATEMENT_FILES:
            text = (ROOT / rel).read_text(encoding="utf-8")
            for lineno, line in enumerate(text.splitlines(), 1):
                for pat in STALE_PATTERNS:
                    if pat.search(line):
                        problems.append(f"{rel}:{lineno}: {line.strip()}")
                        break
        self.assertEqual(problems, [], "stale licence statements contradict LICENSE:\n" + "\n".join(problems))


if __name__ == "__main__":
    unittest.main()
