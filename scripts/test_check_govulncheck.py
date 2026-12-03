"""Decision-logic tests for the SEC-029 vulnerability gate, on canned govulncheck streams."""

import datetime
import io
import json
import unittest

from check_govulncheck import GateError, classify, evaluate, load_waivers

TODAY = datetime.date(2026, 12, 3)


def config(level="symbol"):
    return {"config": {"protocol_version": "v1.0.0", "scan_level": level}}


def finding(vid, package=None, function=None, receiver=None, fixed=None):
    frame = {"module": "example.org/dep", "version": "v1.0.0"}
    if package:
        frame["package"] = package
    if function:
        frame["function"] = function
    if receiver:
        frame["receiver"] = receiver
    out = {"osv": vid, "trace": [frame]}
    if fixed:
        out["fixed_version"] = fixed
    return {"finding": out}


def waiver_file(*entries):
    return json.dumps({"waivers": list(entries)})


def entry(vid="GO-2099-0001", reason="no fix yet", expires="2027-01-31"):
    return {"id": vid, "reason": reason, "expires": expires}


def run(messages, waivers=(), today=TODAY):
    out = io.StringIO()
    status = evaluate(messages, load_waivers(waiver_file(*waivers)), today, out)
    return status, out.getvalue()


class Gate(unittest.TestCase):
    def test_clean_scan_passes(self):
        status, out = run([config()])
        self.assertEqual(status, 0)
        self.assertIn("0 called", out)

    def test_called_finding_fails(self):
        status, out = run([config(), finding("GO-2099-0001", "example.org/dep/p", "Run")])
        self.assertEqual(status, 1)
        self.assertIn("FAIL: called vulnerability GO-2099-0001", out)

    def test_method_symbol_is_named_with_receiver(self):
        _, out = run([config(), finding("GO-2099-0001", "example.org/dep/p", "Do", "Client")])
        self.assertIn("calls Client.Do", out)

    def test_module_and_package_level_findings_only_warn(self):
        status, out = run([config(), finding("GO-2099-0002"), finding("GO-2099-0002", "example.org/dep/p")])
        self.assertEqual(status, 0)
        self.assertIn("WARNING", out)
        self.assertIn("GO-2099-0002", out)
        self.assertNotIn("FAIL", out)

    def test_called_wins_over_module_level_for_the_same_id(self):
        status, _ = run([config(), finding("GO-2099-0001"), finding("GO-2099-0001", "p", "F")])
        self.assertEqual(status, 1)

    def test_valid_waiver_passes_with_notice(self):
        status, out = run([config(), finding("GO-2099-0001", "p", "F")], [entry()])
        self.assertEqual(status, 0)
        self.assertIn("NOTICE: called vulnerability waived until 2027-01-31", out)

    def test_waiver_is_valid_through_its_expiry_day(self):
        status, _ = run([config(), finding("GO-2099-0001", "p", "F")], [entry(expires="2026-12-03")])
        self.assertEqual(status, 0)

    def test_expired_waiver_fails(self):
        status, out = run([config(), finding("GO-2099-0001", "p", "F")], [entry(expires="2026-12-02")])
        self.assertEqual(status, 1)
        self.assertIn("expired on 2026-12-02", out)

    def test_expired_waiver_fails_even_when_the_finding_is_gone(self):
        status, out = run([config()], [entry(expires="2026-01-01")])
        self.assertEqual(status, 1)
        self.assertIn("expired", out)

    def test_waiver_for_another_id_does_not_cover_a_called_finding(self):
        status, _ = run([config(), finding("GO-2099-0001", "p", "F")], [entry("GO-2099-0009")])
        self.assertEqual(status, 1)

    def test_waiver_does_not_hide_other_called_findings(self):
        msgs = [config(), finding("GO-2099-0001", "p", "F"), finding("GO-2099-0003", "q", "G")]
        status, out = run(msgs, [entry()])
        self.assertEqual(status, 1)
        self.assertIn("FAIL: called vulnerability GO-2099-0003", out)

    def test_unused_waiver_warns(self):
        status, out = run([config()], [entry()])
        self.assertEqual(status, 0)
        self.assertIn("matches no called finding", out)

    def test_non_symbol_scan_is_refused(self):
        with self.assertRaises(GateError):
            classify([config("package")])

    def test_missing_config_is_refused(self):
        with self.assertRaises(GateError):
            classify([])

    def test_malformed_finding_is_refused(self):
        with self.assertRaises(GateError):
            classify([config(), {"finding": {"osv": "GO-2099-0001", "trace": []}}])


class WaiverFile(unittest.TestCase):
    def bad(self, text):
        with self.assertRaises(GateError):
            load_waivers(text)

    def test_empty_list_is_valid(self):
        self.assertEqual(load_waivers(waiver_file()), [])

    def test_valid_entry(self):
        self.assertEqual(load_waivers(waiver_file(entry())),
                         [("GO-2099-0001", "no fix yet", datetime.date(2027, 1, 31))])

    def test_malformed_files_are_rejected(self):
        self.bad("")
        self.bad("{not json")
        self.bad("[]")
        self.bad('{"waivers": {}}')
        self.bad('{"waivers": [], "extra": 1}')
        self.bad(waiver_file("GO-2099-0001"))
        self.bad(waiver_file({"id": "GO-2099-0001", "reason": "x"}))
        self.bad(waiver_file({**entry(), "note": "extra key"}))
        self.bad(waiver_file(entry("CVE-2099-0001")))
        self.bad(waiver_file(entry("GO-99-1")))
        self.bad(waiver_file(entry(reason="  ")))
        self.bad(waiver_file(entry(reason=5)))
        self.bad(waiver_file(entry(expires="2027-1-31")))
        self.bad(waiver_file(entry(expires="2027-02-30")))
        self.bad(waiver_file(entry(expires="31/01/2027")))
        self.bad(waiver_file(entry(expires=20270131)))
        self.bad(waiver_file(entry(), entry()))


if __name__ == "__main__":
    unittest.main()
