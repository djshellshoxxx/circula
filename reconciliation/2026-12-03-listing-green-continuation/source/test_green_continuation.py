#!/usr/bin/env python3
"""Stdlib controls against captured historical evidence; never execute native tools."""

import argparse
import ast
import copy
from datetime import datetime, timedelta, timezone
import importlib.util
import json
import os
import platform
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch


sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("green_continuation", Path(__file__).with_name("green-continuation.py"))
controller = importlib.util.module_from_spec(spec)
spec.loader.exec_module(controller)
QA = None
RED = None


class BoundControls(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.native_guard = patch.object(subprocess, "Popen", side_effect=RuntimeError("native execution forbidden in controls"))
        cls.native_guard.start()
        cls.original, cls.summary, cls.manifest = controller.verify_bindings(QA, RED)
        cls.raw = (RED / "PUBLIC-red-normal-test.jsonl").read_bytes()

    @classmethod
    def tearDownClass(cls):
        cls.native_guard.stop()

    def test_positive_all_historical_bindings(self):
        original, summary, manifest = controller.verify_bindings(QA, RED)
        self.assertEqual(summary["qa_before"], self.summary["qa_before"])
        self.assertEqual(len(manifest["expected_name_counts"]), 20)
        self.assertEqual(original.HEAD, "15733e653554c9d189a1055d4699c44a05ab1b01")

    def test_positive_exact_historical_red_parser(self):
        result = controller.validate_red_capture(self.original, self.manifest, self.raw)
        self.assertEqual(result, self.summary["tests"]["red-normal-test"])
        self.assertEqual(sum(e["Action"] == "pass" for e in result["named_results"]), 13)
        self.assertEqual(sum(e["Action"] == "fail" for e in result["named_results"]), 7)

    def test_negative_each_of_fourteen_qa_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            qa = Path(tmp) / "qa"
            shutil.copytree(QA, qa)
            for name in self.summary["qa_before"]:
                with self.subTest(file=name):
                    path = qa / name
                    raw = path.read_bytes()
                    path.write_bytes(raw + b"\n")
                    with self.assertRaises(RuntimeError):
                        controller.load_original(qa, self.summary)
                    path.write_bytes(raw)
            (qa / "extra").write_bytes(b"")
            with self.assertRaises(RuntimeError):
                controller.load_original(qa, self.summary)

    def test_negative_every_pinned_record(self):
        with tempfile.TemporaryDirectory() as tmp:
            evidence = Path(tmp) / "evidence"
            shutil.copytree(RED, evidence)
            for name in controller.RECORD_PINS:
                with self.subTest(file=name):
                    path = evidence / name
                    raw = path.read_bytes()
                    path.write_bytes(raw + b"\n")
                    with self.assertRaises(RuntimeError):
                        controller.verify_bindings(QA, evidence)
                    path.write_bytes(raw)

    def test_negative_command_capture_receipt(self):
        with tempfile.TemporaryDirectory() as tmp:
            evidence = Path(tmp) / "evidence"
            shutil.copytree(RED, evidence)
            (evidence / "PUBLIC-red-normal-build-info-stdout.log").write_bytes(b"changed")
            with self.assertRaises(RuntimeError):
                controller.verify_bindings(QA, evidence)

    def test_negative_symlink_qa_file(self):
        with tempfile.TemporaryDirectory() as tmp:
            qa = Path(tmp) / "qa"
            shutil.copytree(QA, qa)
            path = qa / "native-check.py"
            path.unlink()
            path.symlink_to(QA / "native-check.py")
            with self.assertRaises(RuntimeError):
                controller.load_original(qa, self.summary)

    def test_negative_red_semantics_and_privacy(self):
        events = [json.loads(line) for line in self.raw.splitlines()]
        run_i = next(i for i, e in enumerate(events) if e["Action"] == "run")
        fail_i = next(i for i, e in enumerate(events) if e.get("Test") and e["Action"] == "fail")
        assertion_i = next(i for i, e in enumerate(events) if "RL_CREATE_" in e.get("Output", ""))
        variants = {}
        extra = copy.deepcopy(events); extra.append(copy.deepcopy(events[run_i])); variants["duplicate-run"] = extra
        missing = copy.deepcopy(events); del missing[run_i]; variants["missing-run"] = missing
        skipped = copy.deepcopy(events); skipped[fail_i]["Action"] = "skip"; variants["skip"] = skipped
        outcome = copy.deepcopy(events); outcome[fail_i]["Action"] = "pass"; variants["wrong-outcome"] = outcome
        unknown = copy.deepcopy(events); unknown[run_i]["Test"] += "/unknown"; variants["unknown-name"] = unknown
        marker = copy.deepcopy(events); marker[assertion_i]["Output"] = marker[assertion_i]["Output"].replace("RL_CREATE_", "OTHER_"); variants["wrong-assertion"] = marker
        for text in ("secret form body", "WARNING: DATA RACE", "panic: forbidden", "testing: warning: no tests to run"):
            leaked = copy.deepcopy(events); leaked[assertion_i]["Output"] += text + "\n"; variants[text] = leaked
        for name, altered in variants.items():
            with self.subTest(control=name):
                raw = b"".join(json.dumps(e).encode() + b"\n" for e in altered)
                with self.assertRaises(RuntimeError):
                    controller.validate_red_capture(self.original, self.manifest, raw)

    def test_negative_compiled_provenance(self):
        build = (RED / "PUBLIC-red-normal-build-info-stdout.log").read_bytes()
        variants = [build.replace(b"go1.26.11", b"go1.26.10"),
                    build.replace(b"GOARCH=amd64", b"GOARCH=arm64"),
                    build.replace(b"vcs.modified=true", b"vcs.modified=false"),
                    build + b"\tbuild\t-race=true\n",
                    build + b"\tbuild\tGOOS=linux\n"]
        for raw in variants:
            with self.subTest(sha256=controller.digest(raw)):
                with self.assertRaises(RuntimeError):
                    controller.validate_provenance(self.original, self.summary, raw)
        changed = copy.deepcopy(self.summary)
        changed["go_env"]["GOHOSTARCH"] = "arm64"
        with self.assertRaises(RuntimeError):
            controller.validate_provenance(self.original, changed, build)

    def test_negative_output_and_tmp_overlap(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            protected = root / "protected"
            protected.mkdir()
            for out in (protected, protected / "new", root):
                with self.subTest(out=str(out)):
                    with self.assertRaises(RuntimeError):
                        controller.disjoint_output(out, [protected])
            controller.disjoint_output(root / "fresh", [protected])
            with patch.dict(os.environ, {"TMPDIR": str(protected)}):
                with self.assertRaises(RuntimeError):
                    controller.protected_temp([protected])

    def test_capacity_gate_positive_and_negative(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            evidence = root / "capacity.txt"
            evidence.write_bytes(b"CONTROL FIXTURE ONLY: not native capacity approval\n")
            now = datetime.now(timezone.utc)
            own = controller.own_snapshot()
            record = {"schema": 1, "decision": "approved-for-green-native", "host": socket.gethostname(),
                      "source": str(root), "head": self.original.HEAD, "green_tree": self.manifest["green_tree"],
                      "go_sdk": "go1.26.11", "accepted_red_summary_sha256": controller.SUMMARY_SHA256,
                      "controller_sha256": own["green-continuation.py"], "reviewer": "control-fixture",
                      "capacity_change": "control fixture only", "reviewed_at": now.isoformat(),
                      "expires_at": (now + timedelta(minutes=5)).isoformat(),
                      "capacity_evidence": str(evidence), "capacity_evidence_sha256": controller.digest(evidence.read_bytes())}
            path = root / "record.json"
            def check(value):
                path.write_text(json.dumps(value))
                return controller.capacity_gate(path, controller.digest(path.read_bytes()), root, own, self.original, self.manifest)
            self.assertEqual(check(record), record)
            for key, value in (("host", "another-host"), ("source", "/wrong"), ("decision", "pending"),
                               ("go_sdk", "go1.26.10"), ("reviewed_at", (now - timedelta(days=2)).isoformat()),
                               ("expires_at", (now - timedelta(seconds=1)).isoformat()),
                               ("capacity_evidence_sha256", "0" * 64)):
                altered = dict(record); altered[key] = value
                with self.subTest(field=key):
                    with self.assertRaises(RuntimeError):
                        check(altered)

    def test_inherited_guards_private_qa_and_static_green_order(self):
        own = controller.own_snapshot()
        green = controller.continuation_class(self.original, self.summary, own, "0" * 64)
        for name in ("compile", "test", "run", "stop_group", "snapshot", "safe_failed_test_diagnostics"):
            self.assertIs(getattr(green, name), getattr(self.original.NativeCheck, name))
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            out, runtime, source = root / "out", root / "runtime", root / "source"
            for path in (out, runtime, source):
                path.mkdir(mode=0o700)
            # platform.platform may launch uname -p; its descriptive metadata is
            # irrelevant to byte-copy initialization and is mocked explicitly.
            with patch.object(platform, "platform", return_value="Python-control-metadata"):
                checker = green(source, QA, out, runtime)
            self.assertEqual(checker.qa_snapshot(), self.summary["qa_before"])
            self.assertNotEqual(checker.qa, QA)
            self.assertEqual(checker.commands, [])
            self.assertFalse(checker.summary["success"])
        tree = ast.parse(Path(controller.__file__).read_text())
        native_execute = next(n for n in ast.walk(tree) if isinstance(n, ast.FunctionDef) and n.name == "execute")
        calls = []
        for node in ast.walk(native_execute):
            if (isinstance(node, ast.Call) and isinstance(node.func, ast.Attribute)
                    and isinstance(node.func.value, ast.Name) and node.func.value.id == "self"
                    and node.func.attr in ("compose", "compile", "test")
                    and node.args and isinstance(node.args[0], ast.Constant)):
                calls.append((node.lineno, node.func.attr, node.args[0].value))
        self.assertEqual([(kind, label) for _, kind, label in sorted(calls)], [
            ("compose", "red"), ("compose", "green"), ("compile", "green-normal"),
            ("test", "green-normal-test"), ("compile", "green-race"), ("test", "green-race-test")])

    def test_late_controller_change_invalidates_summary(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp)
            path = out / "PUBLIC-native-summary.json"
            # This is an isolated summary fixture, never NativeCheck.execute().
            path.write_text(json.dumps({"success": True, "fixture_only": True}))
            expected = controller.own_snapshot()
            with patch.object(controller, "own_snapshot", return_value=expected):
                self.assertEqual(controller.finish_controller_check(self.original, out, expected, 0), 0)
            changed = dict(expected, **{"README.md": "0" * 64})
            with patch.object(controller, "own_snapshot", return_value=changed):
                self.assertEqual(controller.finish_controller_check(self.original, out, expected, 0), 1)
            receipt = json.loads(path.read_text())
            self.assertFalse(receipt["success"])
            self.assertFalse(receipt["controller_unchanged"])
            self.assertEqual(receipt["failure"], "controller sources changed during final cleanup")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--qa", required=True, type=Path)
    parser.add_argument("--accepted-red", required=True, type=Path)
    args, remainder = parser.parse_known_args()
    QA, RED = args.qa.resolve(strict=True), args.accepted_red.resolve(strict=True)
    unittest.main(argv=[sys.argv[0], *remainder])
