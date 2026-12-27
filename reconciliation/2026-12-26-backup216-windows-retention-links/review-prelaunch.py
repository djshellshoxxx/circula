#!/usr/bin/env python3
"""Independent source/prelaunch review. All child process execution is blocked."""
import ast
import copy
import hashlib
import io
import json
from pathlib import Path
import re
import sys
import unittest

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parent
PROFILE = ROOT / "native-profile"
OLD = ROOT.parent / "circula-backup216-singlelink-repair-20261226/native-profile"
sys.path.insert(0, str(PROFILE))
blocked_process_calls = []


def forbid_process(event, args):
    if event in {"subprocess.Popen", "os.system", "os.posix_spawn", "pty.spawn", "os.exec", "os.fork", "os.forkpty", "os.spawn"} or event.startswith(("os.exec", "os.spawn")):
        blocked_process_calls.append(event)
        raise AssertionError("Review forbids native child execution: " + event)


sys.addaudithook(forbid_process)
import qualify_windows as q
from windows_results import validate, PACKAGE, EXCLUDED, SKIPPED, SKIP_REASON
from test_qualify_windows import package


def pin(path):
    data = path.read_bytes()
    return {"path": str(path), "bytes": len(data), "sha256": hashlib.sha256(data).hexdigest()}


def load(path):
    return json.loads(path.read_text())


def expect_refusal(callback, error_type):
    try:
        callback()
    except error_type:
        return
    raise AssertionError("Negative control was accepted")


def function_sources(path):
    source = path.read_text()
    return {node.name: ast.get_source_segment(source, node)
            for node in ast.parse(source).body if isinstance(node, ast.FunctionDef)}


request = load(PROFILE / "request.json")
assert pin(PROFILE / "request.json")["sha256"] == "4bf853a4d978b579a8de3c2688ba5f0acc02fe250fb79a36844c3d1b9a9e5078"
assert request == load(PROFILE / "prepared-request.json")
assert request["status"] == "PREPARED_NOT_OPEN" and request["launch_authorized"] is False
assert set(request["input_sha256"]) == q.INPUTS and len(q.INPUTS) == 25
assert all(pin(PROFILE / name)["sha256"] == expected for name, expected in request["input_sha256"].items())
spec, profile = load(PROFILE / "candidate.json"), load(PROFILE / "windows-profile.json")
old_spec, old_profile = load(OLD / "candidate.json"), load(OLD / "windows-profile.json")
q.metadata_gate(spec, profile)
expect_refusal(lambda: q.input_gate(PROFILE), RuntimeError)
assert pin(PROFILE / "writer-checks.json")["sha256"] == "c94103633b6a97e75e05380070368b312c1ab636690a52c8ec9ac104290d1191"
guarded = load(PROFILE / "guarded-mocks.json")
assert guarded["status"] == "PASS_GUARDED_STDLIB_MOCKS" and guarded["tests"] == 35
assert guarded["failures"] == guarded["errors"] == guarded["skipped"] == 0
assert guarded["process_creation_attempts"] == []
assert guarded["test_qualify_windows_sha256"] == pin(PROFILE / "test_qualify_windows.py")["sha256"]
assert all(pin(PROFILE / name)["sha256"] == item["sha256"] for name, item in guarded["raw"].items())
initial = load(PROFILE / "initial-unguarded-mocks/preservation.json")
assert all(pin(PROFILE / "initial-unguarded-mocks" / name)["sha256"] == item["sha256"] for name, item in initial["files"].items())
assert "patch.object(q.platform, 'platform', return_value='synthetic-Windows-host')" in (PROFILE / "test_qualify_windows.py").read_text()
assert spec["candidate_tree"] == "5a955b8fd67ada5f69a5470e76da0b2cd6dbd0de"
assert (spec["tracked_paths"], len(spec["payloads"]), len(spec["modified"]), len(spec["added"])) == (2711, 18, 10, 8)
assert spec["baseline"] == "6e7c999b7c02ff4f3f85256b68235c8f923a921f"
assert spec["preimages"] == old_spec["preimages"] and len(spec["preimages"]) == 10
for name, expected in spec["payloads"].items():
    original = ROOT / name if name == "zz_retention_windows_links_test.go" else OLD / name
    assert (PROFILE / name).read_bytes() == original.read_bytes()
    assert pin(PROFILE / name)["sha256"] == expected
for name, expected in spec["preimages"].items():
    assert (PROFILE / "preimages" / name).read_bytes() == (OLD / "preimages" / name).read_bytes()
    assert pin(PROFILE / "preimages" / name)["sha256"] == expected
unchanged_helpers = ["windows_runtime.py", "native_controls.py", "test_windows_runtime.py", "test_native_controls.py"]
for name in unchanged_helpers:
    assert (PROFILE / name).read_bytes() == (OLD / name).read_bytes()

old_q, new_q = function_sources(OLD / "qualify_windows.py"), function_sources(PROFILE / "qualify_windows.py")
assert old_q.keys() == new_q.keys()
changed_functions = sorted(name for name in old_q if old_q[name] != new_q[name])
assert changed_functions == ["main", "metadata_gate", "validate_go_list"]
normalized_metadata = old_q["metadata_gate"].replace("== 2710", "== 2711").replace("== 17", "== 18").replace("== 31", "== 32").replace("== 35", "== 37").replace("(29, 35, 64, 1, 1, 66)", "(30, 37, 67, 1, 1, 69)")
assert new_q["metadata_gate"] == normalized_metadata
assert new_q["main"] == old_q["main"].replace("tracked(2710)", "tracked(2711)").replace("PASS_SELECTED_SINGLELINK_WINDOWS_NATIVE_NORMAL", "PASS_SELECTED_RETENTION_LINKS_WINDOWS_NATIVE_NORMAL")
assert new_q["validate_go_list"] == old_q["validate_go_list"].replace("'backup_path_hardening_test.go', 'zz_singlelink_windows_test.go'}", "'backup_path_hardening_test.go', 'zz_singlelink_windows_test.go',\n             'zz_retention_windows_links_test.go'}")
normalized_oracle = (OLD / "windows_results.py").read_text().replace("len(selected) != 31 or len(set(selected)) != 31 or len(expected) != 29", "len(selected) != 32 or len(set(selected)) != 32 or len(expected) != 30").replace("len(required_subtests) != 35 or len(subs) != 35", "len(required_subtests) != 37 or len(subs) != 37").replace("(29, 35, 64, 1, 66)", "(30, 37, 67, 1, 69)")
assert (PROFILE / "windows_results.py").read_text() == normalized_oracle

new_source = (PROFILE / "zz_retention_windows_links_test.go").read_text()
new_roots = re.findall(r"^func (Test\w+)\(", new_source, re.M)
assert new_roots == ["TestRetentionWindowsRefusesRealSymlinks"]
case_names = re.findall(r'\{"(real_regular_target|dangling_target)", (?:true|false)\}', new_source)
assert case_names == ["real_regular_target", "dangling_target"]
new_subs = [new_roots[0] + "/" + name for name in case_names]
acceptance = load(ROOT / "source-derived-acceptance.json")
assert acceptance["go_file_sha256"] == spec["payloads"]["zz_retention_windows_links_test.go"]
assert acceptance["expected_new_root_ids"] == new_roots and acceptance["expected_new_subtest_ids"] == new_subs
assert acceptance["baseline_tests"] == "All 2710 baseline candidate entries, including existing source and test bodies, remain unchanged; existing native profile ID/accounting rules are preserved."
assert profile["selected_roots"] == old_profile["selected_roots"] + new_roots
assert profile["required_subtests"] == old_profile["required_subtests"] + new_subs
assert profile["explicit_skip"] == old_profile["explicit_skip"] == SKIPPED
assert profile["build_excluded"] == old_profile["build_excluded"] == EXCLUDED
assert profile["native_go_list_required"]["TestGoFiles_require"] == old_profile["native_go_list_required"]["TestGoFiles_require"] + ["zz_retention_windows_links_test.go"]
assert 't.Skip("symlink privileges vary on Windows")' in (PROFILE / "backup_retention_test.go").read_text()


def event(action, test=None, **extra):
    return {"Package": PACKAGE, "Action": action, **({"Test": test} if test else {}), **extra}


events = [event("start")]


def emit(identity):
    events.append(event("run", identity))
    for child in profile["required_subtests"]:
        if child.rsplit("/", 1)[0] == identity:
            emit(child)
    if identity == SKIPPED:
        events.append(event("output", identity, Output=SKIP_REASON + "\n"))
    events.append(event("skip" if identity == SKIPPED else "pass", identity))


for root in profile["selected_roots"]:
    if root != EXCLUDED:
        emit(root)
events.append(event("pass"))
summary = validate(events, profile["selected_roots"], profile["required_subtests"])
assert (summary["applicable_top_pass"], summary["subtest_pass"], summary["pass_test_identities"], summary["package_pass"], summary["skip_test_identities"], summary["terminal_events"]) == (30, 37, 67, 1, 1, 69)
old_passed = (set(old_profile["selected_roots"]) - {EXCLUDED, SKIPPED}) | set(old_profile["required_subtests"])
new_passed = {item["Test"] for item in events if item["Action"] == "pass" and item.get("Test")}
assert len(old_passed) == 64 and old_passed <= new_passed and len(new_passed) == 67
negative_controls = []
for identity in new_roots + new_subs:
    mutations = {"missing": [item for item in events if item.get("Test") != identity]}
    for disposition in ("skip", "fail"):
        changed = copy.deepcopy(events)
        next(item for item in changed if item.get("Test") == identity and item["Action"] == "pass")["Action"] = disposition
        mutations[disposition] = changed
    for action in ("run", "pass"):
        position = next(index for index, item in enumerate(events) if item.get("Test") == identity and item["Action"] == action)
        mutations["duplicate_" + action] = events[:position] + [copy.deepcopy(events[position])] + events[position:]
    for label, changed in mutations.items():
        expect_refusal(lambda: validate(changed, profile["selected_roots"], profile["required_subtests"]), ValueError)
        negative_controls.append(identity + ":" + label)

synthetic_source = Path("/synthetic/source")
listing = package(synthetic_source)
q.validate_go_list(listing, synthetic_source)
listing["TestGoFiles"].remove("zz_retention_windows_links_test.go")
expect_refusal(lambda: q.validate_go_list(listing, synthetic_source), RuntimeError)
negative_controls.append("native-GoList-missing-new-file")

log = io.StringIO()
suite = unittest.TestLoader().loadTestsFromNames([
    "test_windows_runtime", "test_native_controls", "test_windows_results", "test_qualify_windows",
])
results = unittest.TextTestRunner(stream=log, verbosity=2).run(suite)
(ROOT / "review-prelaunch-unittest.txt").write_text(log.getvalue())
assert results.wasSuccessful() and results.testsRun == 35 and not results.skipped
assert not blocked_process_calls

review = {
    "task": "CORE-backup216-windows-retention-links-20261226",
    "reviewer": "/root/retention_links_review",
    "decision": "APPROVED_PRELAUNCH_SOURCE_ONLY",
    "formal_acceptance": False,
    "native_status": "UNEXECUTED",
    "request_status": request["status"],
    "launch_authorized": False,
    "candidate_tree": q.CANDIDATE,
    "tracked_paths": 2711,
    "payloads": 18, "modified": 10, "added": 8, "original_6e7_preimages": 10,
    "old_payloads_byte_identical": 17,
    "old_pass_identities_retained": 64,
    "identity_counts": {"selected_roots": 32, "pass_roots": 30, "pass_subtests": 37, "pass_identities": 67, "original_skip": 1, "package_pass": 1, "terminal_events": 69},
    "new_roots": new_roots, "new_subtests": new_subs,
    "source_binding": {"inputs_exact_sha256": 25, "prepared_request_rejected_by_admission": True, "new_go_list_file_required": True, "all_new_ids_require_pass": True},
    "controller_function_delta": changed_functions,
    "controller_delta_exact_normalization_verified": True,
    "oracle_delta_only_numeric_accounting": True,
    "unchanged_helpers": unchanged_helpers,
    "tests": {"stdlib_mock_methods": results.testsRun, "failures": len(results.failures), "errors": len(results.errors), "skipped": len(results.skipped), "independent_negative_controls": negative_controls, "process_audit_guard": True, "attempted_real_child_process_calls": blocked_process_calls},
    "files": {name: pin(PROFILE / name) for name in sorted(q.INPUTS | {"request.json", "prepared-request.json", "test_qualify_windows.py", "test_windows_results.py", "writer-checks.json", "writer-checks.py", "guarded-mocks.json", "run_guarded_mocks.py", "initial-unguarded-mocks/preservation.json"})},
    "own_script": pin(Path(__file__).resolve()),
    "own_unittest_log": pin(ROOT / "review-prelaunch-unittest.txt"),
    "source_acceptance": pin(ROOT / "source-derived-acceptance.json"),
    "review_findings": [{
        "finding": "Initial35-method run's4 mocked-controller methods attempted an implicit platform.platform()->processor()->uname subprocess outside the mocked child-command interface.",
        "reviewer_effect": "Audit guard blocked each attempt before child creation; initial log is preserved.",
        "resolution": "MockNativeController.execute patches q.platform.platform to synthetic text; final35 methods pass under the process audit guard.",
        "status": "resolved",
        "initial_log": pin(ROOT / "review-prelaunch-initial-unittest.txt"),
    }],
    "limits": [
        "Python standard library mock/source checks only. No actual Go, SDK, native Windows runtime, Git command, browser, controller probe, launch, or publication.",
        "The controller's q.main was exercised only under test stubs for runtime, native controls, and child commands; process auditing would reject any real child spawn.",
        "All original helper guarantees and limitations persist, including the Popen-to-JobObject-assignment window and cooperative capacity polling.",
        "Prelaunch source approval is not runtime qualification, formal acceptance, E2E/fullsuite/race or general filesystem/ACL/junction/pathrace assurance. Root alone may open/publish/launch the prepared request.",
    ],
}
(ROOT / "review-prelaunch.json").write_text(json.dumps(review, indent=2) + "\n")
print(json.dumps({"decision": review["decision"], "stdlib_mock_methods": results.testsRun, "negative_controls": len(negative_controls), "native_status": "UNEXECUTED", "report": pin(ROOT / "review-prelaunch.json")}, indent=2))
