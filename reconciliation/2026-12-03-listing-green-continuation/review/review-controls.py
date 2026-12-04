#!/usr/bin/env python3
"""Independent offline review; only Python controls and immutable fixture bytes."""
import ast
from contextlib import redirect_stdout
from datetime import datetime, timezone
import hashlib
import io
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import tempfile
import time
import types
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
REVIEW = ROOT / "review"
SOURCE = ROOT / "source"
QA = ROOT / "recovered/attempt2-qa"
RED = ROOT / "native-recovered"


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def snapshot(root):
    result = {}
    for path in sorted(root.rglob("*")):
        assert not path.is_symlink(), str(path)
        if path.is_file():
            raw = path.read_bytes()
            result[str(path.relative_to(root))] = {"bytes": len(raw), "sha256": sha(raw)}
    return result


def write(path, value):
    path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n")


def refused(operation):
    try:
        operation()
    except RuntimeError:
        return
    raise AssertionError("operation was not refused")


def main():
    tmp_base = REVIEW / "tmp"
    tmp_base.mkdir(mode=0o700, exist_ok=True)
    os.environ["TMPDIR"] = str(tmp_base)
    tempfile.tempdir = str(tmp_base)
    protected = {"controller": SOURCE, "qa": QA, "historical_native_evidence": RED}
    before = {name: snapshot(path) for name, path in protected.items()}
    write(REVIEW / "inputs-before.json", before)
    command = [sys.executable, "-B", str(SOURCE / "test_green_continuation.py"),
               "--qa", str(QA), "--accepted-red", str(RED), "-v"]
    stdout_path = REVIEW / "python-controls-stdout.log"
    stderr_path = REVIEW / "python-controls-stderr.log"
    receipt_path = REVIEW / "python-controls-command.json"
    receipt = {"argv": command, "cwd": str(ROOT), "status": "prepared-before-launch",
               "environment_override": {"TMPDIR": str(tmp_base)},
               "scope": "Python historical evidence controls only; never NativeCheck.execute",
               "stdout": stdout_path.name, "stderr": stderr_path.name,
               "prepared_at": datetime.now(timezone.utc).isoformat()}
    # The receipt and both capture files exist before the Python test launch.
    with stdout_path.open("xb") as stdout, stderr_path.open("xb") as stderr:
        write(receipt_path, receipt)
        start = time.monotonic()
        receipt["started_at"] = datetime.now(timezone.utc).isoformat()
        process = subprocess.run(command, cwd=ROOT, stdin=subprocess.DEVNULL,
                                 stdout=stdout, stderr=stderr, timeout=120)
        receipt.update(status="completed", exit=process.returncode,
                       elapsed_seconds=round(time.monotonic() - start, 6),
                       finished_at=datetime.now(timezone.utc).isoformat())
    for stream, path in (("stdout", stdout_path), ("stderr", stderr_path)):
        raw = path.read_bytes()
        receipt[stream + "_bytes"] = len(raw)
        receipt[stream + "_sha256"] = sha(raw)
    write(receipt_path, receipt)
    assert process.returncode == 0, stderr_path.read_text()

    module = types.ModuleType("independent_green_review")
    module.__file__ = str(SOURCE / "green-continuation.py")
    raw = Path(module.__file__).read_bytes()
    exec(compile(raw, module.__file__, "exec"), module.__dict__)
    own = module.verify_own_manifest()
    checks = []
    deny = AssertionError("process or TMP operation forbidden during offline entrypoint")
    with patch.object(subprocess, "Popen", side_effect=deny), \
         patch.object(tempfile, "gettempdir", side_effect=deny), \
         patch.object(tempfile, "mkdtemp", side_effect=deny), \
         patch.object(tempfile, "TemporaryDirectory", side_effect=deny):
        with redirect_stdout(io.StringIO()) as capture:
            assert module.main(["--qa", str(QA), "--accepted-red", str(RED)]) == 0
        value = json.loads(capture.getvalue())
        assert value["native_executed"] is False and value["green_qualified"] is False
        checks.append("default_entrypoint_verifies_historical_bytes_without_processes_or_TMP")
        refused(lambda: module.main(["--qa", str(QA), "--accepted-red", str(RED), "--out", str(REVIEW / "must-not-exist")]))
        assert not (REVIEW / "must-not-exist").exists()
        refused(lambda: module.main(["--qa", str(QA), "--accepted-red", str(RED), "--execute-native"]))
        checks.append("native_only_arguments_and_incomplete_explicit_execution_refused")
        for protected_path in (QA, RED, SOURCE):
            for out in (protected_path / "must-not-exist", protected_path):
                refused(lambda out=out: module.disjoint_output(out, [protected_path]))
            with patch.dict(os.environ, {"TMPDIR": str(protected_path)}):
                refused(lambda: module.protected_temp([protected_path]))
        checks.append("protected_output_and_TMP_paths_refused_without_probes")

    original, historical, manifest = module.verify_bindings(QA, RED)
    green = module.continuation_class(original, historical, own, "0" * 64)
    allowed_overrides = {"__module__", "__doc__", "__init__", "execute"}
    assert set(green.__dict__) <= allowed_overrides, set(green.__dict__)
    inherited = sorted(name for name, value in original.NativeCheck.__dict__.items()
                       if callable(value) and name not in ("__init__", "execute"))
    assert all(getattr(green, name) is getattr(original.NativeCheck, name) for name in inherited)
    checks.append("all_original_methods_except_initialization_and_execute_inherited_identically")

    with tempfile.TemporaryDirectory(prefix="circula-independent-review-") as tmp:
        tmp_root = Path(tmp)
        qa_copy = tmp_root / "qa"
        shutil.copytree(QA, qa_copy)
        pinned_original = module.load_original(qa_copy, historical)
        copied_green = module.continuation_class(pinned_original, historical, own, "0" * 64)
        (qa_copy / "compose.py").write_bytes(b"external file changed after pinning\n")
        runtime, out, source = (tmp_root / name for name in ("runtime", "out", "source"))
        for path in (runtime, out, source):
            path.mkdir(mode=0o700)
        with patch.object(subprocess, "Popen", side_effect=deny), \
             patch.object(platform, "platform", return_value="offline review metadata"):
            checker = copied_green(source, qa_copy, out, runtime)
        assert checker.qa_snapshot() == historical["qa_before"]
        assert sha((checker.qa / "compose.py").read_bytes()) == historical["qa_before"]["compose.py"]["sha256"]
        assert checker.commands == [] and checker.summary["success"] is False
        checks.append("external_QA_change_after_pinning_cannot_change_private_composer_bytes")

    tree = ast.parse(raw)
    execute = next(n for n in ast.walk(tree) if isinstance(n, ast.FunctionDef) and n.name == "execute")
    calls = sorted((n.lineno, n.func.attr, n.args[0].value)
                   for n in ast.walk(execute)
                   if isinstance(n, ast.Call) and isinstance(n.func, ast.Attribute)
                   and isinstance(n.func.value, ast.Name) and n.func.value.id == "self"
                   and n.func.attr in ("snapshot", "compose", "compile", "test")
                   and n.args and isinstance(n.args[0], ast.Constant))
    assert [(kind, label) for _, kind, label in calls] == [
        ("snapshot", "main"), ("compose", "red"), ("snapshot", "red-composed-only"),
        ("compose", "green"), ("snapshot", "green-before"), ("compile", "green-normal"),
        ("test", "green-normal-test"), ("compile", "green-race"),
        ("test", "green-race-test"), ("snapshot", "green-after")]
    checks.append("static_order_pristine_main_RED_composition_GREEN_normal_race_final_snapshot")

    after = {name: snapshot(path) for name, path in protected.items()}
    write(REVIEW / "inputs-after.json", after)
    assert before == after, "review changed a protected input"
    checks.append("all_four_controller_all_fourteen_QA_all_eighty_seven_native_evidence_files_unchanged")
    result = {"status": "pass", "independent_checks": checks, "source_hashes": own,
              "inherited_original_methods": inherited, "python_controls_exit": process.returncode,
              "native_execution": False, "NativeCheck_execute_invoked": False,
              "protected_input_counts": {name: len(value) for name, value in before.items()},
              "finished_at": datetime.now(timezone.utc).isoformat()}
    write(REVIEW / "independent-controls-report.json", result)
    print(json.dumps({"status": "pass", "independent_checks": len(checks),
                      "python_control_methods": 12, "native_executed": False}, sort_keys=True))


if __name__ == "__main__":
    main()
