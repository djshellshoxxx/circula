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

# Living docs (not docs/archive, not dated audit or QA records) that describe the product
# licence. Each must agree with LICENSE and LICENSING.md.
LICENCE_STATEMENT_FILES = [
    "README.md",
    "CONTRIBUTING.md",
    "docs/DECISIONS.md",
    "docs/wiki/Home.md",
    "docs/legal/DEPENDENCIES.md",
    "docs/future-features/README.md",
    "docs/future-features/UPSTREAM_PORTING_RESEARCH.md",
    "docs/specs/00-conventions.md",
    "docs/specs/01-vision-scope.md",
    "docs/specs/05-architecture.md",
    "docs/specs/09-security-privacy.md",
    "docs/specs/13-assumptions-risks-decisions.md",
    "scripts/licenses.sh",
]

# Case-insensitive: any line that says the licence is absent, unchosen or undecided.
STALE_PATTERNS = [
    re.compile(r"No licence file yet", re.I),
    re.compile(r"`LICENSE` is absent", re.I),
    re.compile(r"Do not redistribute until one is added", re.I),
    re.compile(r"product itself is undecided", re.I),
    re.compile(r"licen[cs]e[^.\n]*undecided", re.I),
    re.compile(r"no licen[cs]e( or contact)? file", re.I),
    re.compile(r"without licen[cs]e", re.I),
    re.compile(r"no licen[cs]e has been chosen", re.I),
    re.compile(r"Decide the licen[cs]e", re.I),
    re.compile(r"Not decided here", re.I),
    re.compile(r"no approved product licen", re.I),
    re.compile(r"unlicensed", re.I),
    re.compile(r"licen[cs]e (is )?(still )?open", re.I),
    re.compile(r"licen[cs]e undecided", re.I),
    re.compile(r"no licen[cs]e", re.I),
    re.compile(r"[Oo]wner gates?\b(?![^\n]*sub-decision)[^\n]*\blicen[cs]e\b"),
]

# Wider scan: future-feature specs, wiki, plans and HANDOFF.md. Archived and dated audit
# records (file names containing a YYYY-MM-DD date, or anything under an archive folder)
# are historical and are excluded.
DATED_NAME = re.compile(r"\d{4}-\d{2}-\d{2}")


def broad_statement_files():
    files = []
    for pattern in ("docs/future-features/*.md", "docs/wiki/*.md", "docs/plans/*.md"):
        for path in sorted(ROOT.glob(pattern)):
            rel = path.relative_to(ROOT).as_posix()
            if "archive" in rel or DATED_NAME.search(path.name):
                continue
            files.append(rel)
    files.append("HANDOFF.md")
    return files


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

    def test_broad_scan_covers_future_features_wiki_plans_and_handoff(self):
        files = broad_statement_files()
        self.assertIn("docs/future-features/UPSTREAM_PORTING_RESEARCH.md", files)
        self.assertIn("docs/wiki/Developer-Guide.md", files)
        self.assertIn("docs/plans/circula-completion-matrix.md", files)
        self.assertIn("HANDOFF.md", files)
        self.assertFalse(any("archive" in f for f in files))
        self.assertFalse(any(DATED_NAME.search(f) for f in files))

    def test_no_stale_licence_wording_in_broad_scan(self):
        problems = []
        for rel in broad_statement_files():
            text = (ROOT / rel).read_text(encoding="utf-8")
            for lineno, line in enumerate(text.splitlines(), 1):
                for pat in STALE_PATTERNS:
                    if pat.search(line):
                        problems.append(f"{rel}:{lineno}: {line.strip()}")
                        break
        self.assertEqual(problems, [], "stale licence wording in living docs:\n" + "\n".join(problems))


if __name__ == "__main__":
    unittest.main()
