#!/usr/bin/env python3
"""Dependency vulnerability gate (SEC-029, owner decision 2026-12-03).

Runs govulncheck at symbol level and applies the threshold:

  * A vulnerability in code this module actually calls fails the gate. govulncheck marks such a finding with a
    function in the first frame of its trace (golang.org/x/vuln internal/scan/template.go isCalled:
    `f.Trace[0].Function != ""`; the JSON form is the Finding message of internal/govulncheck/govulncheck.go).
  * A vulnerability only in a required module or an imported package that is not called is printed as a warning
    and does not fail the gate.
  * A waiver (.github/vuln-waivers.json) lets a called finding with no fix yet pass with a printed notice. Each
    entry has an id (GO-YYYY-NNNN), a reason and an expiry date (YYYY-MM-DD, valid through that day, UTC). An
    expired waiver fails the gate, whether or not its vulnerability is still reported, so it is renewed or
    removed. A malformed waiver file fails the gate.

Exit status: 0 pass, 1 fail (called finding without a valid waiver, expired or malformed waiver, scanner error).

  scripts/check_govulncheck.py [--db URL] [--waivers FILE] [--today YYYY-MM-DD] [--input FILE] [PATTERN ...]

--db points govulncheck at another database (the self-test uses file:// fixtures, scripts/testdata/govulncheck).
--input reads a saved `govulncheck -format json` stream instead of running the scanner (unit tests).
"""

import argparse
import datetime
import json
from pathlib import Path
import re
import subprocess
import sys

# Pinned: the scanner is fetched by exact version, never by a moving reference.
GOVULNCHECK = "golang.org/x/vuln/cmd/govulncheck@v1.1.4"
DEFAULT_WAIVERS = Path(__file__).resolve().parents[1] / ".github" / "vuln-waivers.json"
ID_RE = re.compile(r"GO-[0-9]{4}-[0-9]{4,}")
DATE_RE = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}")
WAIVER_KEYS = {"id", "reason", "expires"}


class GateError(Exception):
    """Something that makes the result untrustworthy (bad waiver file, bad scanner output)."""


def parse_date(text, what):
    if not isinstance(text, str) or not DATE_RE.fullmatch(text):
        raise GateError(f"{what} must be a date written YYYY-MM-DD, got {text!r}")
    try:
        return datetime.date.fromisoformat(text)
    except ValueError:
        raise GateError(f"{what} is not a real calendar date: {text!r}") from None


def load_waivers(text):
    """Return a list of (id, reason, expiry date). Raises GateError for any malformation."""
    try:
        doc = json.loads(text)
    except ValueError as err:
        raise GateError(f"waiver file is not valid JSON: {err}") from None
    if not isinstance(doc, dict) or set(doc) != {"waivers"} or not isinstance(doc["waivers"], list):
        raise GateError('waiver file must be an object with exactly one key, "waivers", holding a list')
    waivers, seen = [], set()
    for n, item in enumerate(doc["waivers"], 1):
        where = f"waiver entry {n}"
        if not isinstance(item, dict) or set(item) != WAIVER_KEYS:
            raise GateError(f"{where} must be an object with exactly the keys id, reason and expires")
        vid, reason = item["id"], item["reason"]
        if not isinstance(vid, str) or not ID_RE.fullmatch(vid):
            raise GateError(f"{where}: id must look like GO-YYYY-NNNN, got {vid!r}")
        if not isinstance(reason, str) or not reason.strip():
            raise GateError(f"{where} ({vid}): reason must be a non-empty string")
        if vid in seen:
            raise GateError(f"{where}: {vid} is waived twice")
        seen.add(vid)
        waivers.append((vid, reason.strip(), parse_date(item["expires"], f"{where} ({vid}): expires")))
    return waivers


def parse_stream(text):
    """Decode govulncheck's concatenated JSON messages."""
    decoder, pos, messages = json.JSONDecoder(), 0, []
    while True:
        while pos < len(text) and text[pos].isspace():
            pos += 1
        if pos >= len(text):
            break
        try:
            message, pos = decoder.raw_decode(text, pos)
        except ValueError as err:
            raise GateError(f"scanner output is not a JSON stream: {err}") from None
        if not isinstance(message, dict):
            raise GateError("scanner output holds a message that is not an object")
        messages.append(message)
    return messages


def classify(messages):
    """Return (called, warned): dicts of OSV id to a description line.

    The first frame of a finding's trace is the vulnerable symbol. With a Function it is a call the module
    makes (symbol level); without one the finding says only that the module or package is in the build.
    """
    config = next((m["config"] for m in messages if isinstance(m.get("config"), dict)), None)
    if config is None or config.get("scan_level") != "symbol":
        raise GateError("scanner did not report a symbol-level scan; refusing to trust the result")
    titles, called, seen = {}, {}, {}
    for message in messages:
        osv = message.get("osv")
        if isinstance(osv, dict) and isinstance(osv.get("id"), str):
            titles[osv["id"]] = osv.get("summary") or ""
        finding = message.get("finding")
        if not isinstance(finding, dict):
            continue
        vid, trace = finding.get("osv"), finding.get("trace")
        if not isinstance(vid, str) or not isinstance(trace, list) or not trace or not isinstance(trace[0], dict):
            raise GateError(f"scanner finding is malformed: {finding!r}")
        top = trace[0]
        where = f"{top.get('module', '?')}@{top.get('version', '?')}"
        if top.get("package"):
            where = f"{top['package']} ({where})"
        fixed = finding.get("fixed_version") or "no fix released"
        if top.get("function"):
            symbol = ".".join(p for p in (top.get("receiver"), top["function"]) if p)
            called.setdefault(vid, f"{where} calls {symbol}; {fixed}")
        else:
            seen.setdefault(vid, f"{where}; {fixed}")
    summary = lambda vid, line: f"{vid}: {titles.get(vid) or 'no summary'} [{line}]"
    called_lines = {v: summary(v, line) for v, line in called.items()}
    warned_lines = {v: summary(v, line) for v, line in seen.items() if v not in called}
    return called_lines, warned_lines


def evaluate(messages, waivers, today, out):
    """Print the verdict to out and return the exit status."""
    called, warned = classify(messages)
    failed = False
    waived = {vid: (reason, expires) for vid, reason, expires in waivers}
    for vid, reason, expires in sorted(waivers, key=lambda w: w[0]):
        if expires < today:
            print(f"FAIL: waiver for {vid} expired on {expires} (today {today}); renew or remove it", file=out)
            failed = True
    for vid, line in sorted(called.items()):
        if vid in waived and waived[vid][1] >= today:
            reason, expires = waived[vid]
            print(f"NOTICE: called vulnerability waived until {expires}: {line}; reason: {reason}", file=out)
        elif vid in waived:
            print(f"FAIL: called vulnerability with an expired waiver: {line}", file=out)
            failed = True
        else:
            print(f"FAIL: called vulnerability {line}", file=out)
            failed = True
    for vid, line in sorted(warned.items()):
        print(f"WARNING: vulnerability in a dependency this module does not call (not failing): {line}", file=out)
    for vid, reason, expires in sorted(waivers, key=lambda w: w[0]):
        if vid not in called and expires >= today:
            print(f"WARNING: waiver for {vid} matches no called finding; remove it when no longer needed", file=out)
    print(f"govulncheck gate: {len(called)} called, {len(warned)} not called, {len(waivers)} waiver(s): "
          f"{'FAIL' if failed else 'PASS'}", file=out)
    return 1 if failed else 0


def scan(db, patterns):
    cmd = ["go", "run", GOVULNCHECK, "-format", "json", "-scan", "symbol"]
    if db:
        cmd += ["-db", db]
    cmd += patterns
    try:
        run = subprocess.run(cmd, capture_output=True, text=True, check=False)
    except OSError as err:
        raise GateError(f"cannot run {cmd[0]}: {err}") from None
    # JSON mode exits 0 even with findings; any other status means the scan itself failed.
    if run.returncode != 0:
        raise GateError(f"govulncheck exited with status {run.returncode}:\n{run.stderr.strip() or run.stdout[-2000:]}")
    return run.stdout


def main(argv=None, out=sys.stdout):
    parser = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    parser.add_argument("--db", help="vulnerability database URL (default: govulncheck's own, vuln.go.dev)")
    parser.add_argument("--waivers", type=Path, default=DEFAULT_WAIVERS)
    parser.add_argument("--today", help="override today's date (UTC) for tests")
    parser.add_argument("--input", type=Path, help="read a saved govulncheck JSON stream instead of scanning")
    parser.add_argument("patterns", nargs="*", default=["./..."])
    args = parser.parse_args(argv)
    try:
        today = (parse_date(args.today, "--today") if args.today
                 else datetime.datetime.now(datetime.timezone.utc).date())
        try:
            waiver_text = args.waivers.read_text(encoding="utf-8")
        except OSError as err:
            raise GateError(f"cannot read waiver file {args.waivers}: {err}") from None
        waivers = load_waivers(waiver_text)
        stream = args.input.read_text(encoding="utf-8") if args.input else scan(args.db, args.patterns)
        return evaluate(parse_stream(stream), waivers, today, out)
    except GateError as err:
        print(f"FAIL: {err}", file=out)
        return 1


if __name__ == "__main__":
    sys.exit(main())
