#!/usr/bin/env python3
"""Review final local documentation/closure content; does not publish or run CI."""
import hashlib
import json
from pathlib import Path
import stat

ROOT = Path(__file__).resolve().parent
NATIVE = ROOT / "native"


def load(path):
    return json.loads(path.read_text())


def pin(path):
    data = path.read_bytes()
    return {"path": str(path), "bytes": len(data), "sha256": hashlib.sha256(data).hexdigest()}


native = load(ROOT / "review-native.json")
native_checks = load(ROOT / "review-native-checks.json")
assert native["decision"] == "APPROVED_SELECTED_NATIVE_WINDOWS_NORMAL_ATTEMPT1"
assert native["formal_acceptance"] is False
assert native_checks["status"] == "PASS" and native_checks["count"] == len(native_checks["checks"]) == 924
assert pin(ROOT / "review-native.json")["sha256"] == "8a1c2a16b91021dc467d3459ca880580c774cd5368a7eb410fc16774e721046c"

manifest = load(ROOT / "native-evidence-manifest.json")
assert len(manifest) == len({entry["path"] for entry in manifest}) == 160
assert {entry["path"] for entry in manifest} == {str(path.relative_to(NATIVE)) for path in NATIVE.rglob("*") if path.is_file()}
for entry in manifest:
    actual = pin(NATIVE / entry["path"])
    assert actual["bytes"] == entry["bytes"] and actual["sha256"] == entry["sha256"]
    assert entry["mode"] == "0o600" and stat.S_IMODE((NATIVE / entry["path"]).stat().st_mode) == 0o600

root_check = load(ROOT / "root-artifact-checks.json")
assert root_check["status"] == "ROOT_ACCEPTED_SELECTED_NATIVE_WINDOWS_NORMAL_ONLY"
for key, expected in {
    "run": 52041319553, "job": 160910484540, "artifact": 17948069909,
    "candidate_tree": native["candidate_tree"], "runner_local_commit": native["runner_local_commit"],
    "archived_input_bindings": 27, "original_preimages": 10, "stable_sdk_files": 6,
    "commands_exit0": 29, "native_helpers": 4, "receipts": 33, "complete_RAW_files": 66,
    "complete_RAW_bytes": 490205, "go_events": 278, "PASS_test_sub_identities": 67,
    "PASS_roots": 30, "PASS_subtests": 37, "package_PASS": 1, "terminal_events": 69,
}.items():
    assert root_check[key] == expected, key
assert root_check["formal"] is root_check["adopted"] is root_check["merged"] is False
assert len(root_check["stderr"]) == 1 and root_check["stderr"][0]["bytes"] == 2299
assert root_check["stderr"][0]["text"].encode() == (NATIVE / "command-007/stderr.raw").read_bytes()
assert len(list((NATIVE / "inputs").iterdir())) == 27 and len(list((NATIVE / "preimages").iterdir())) == 10

evidence = load(ROOT / "evidence.json")
assert evidence["status"] == "SELECTED_NATIVE_WINDOWS_NORMAL_ATTEMPT1_INDEPENDENT_REVIEW_ACCEPTED"
for key, expected in {
    "run": 52041319553, "job": 160910484540, "artifact": 17948069909, "attempt": 1,
    "launch": native["launch_sha"], "candidate": native["candidate_tree"], "local_commit": native["runner_local_commit"],
    "raw_files": 66, "raw_bytes": 490205, "commands_exit0": 29, "receipt_total": 33,
    "go_json_events": 278, "passing_test_sub_identities": 67, "passing_roots": 30,
    "passing_subtests": 37, "package_pass": 1, "terminal_events": 69, "new_skips": 0,
    "input_bindings": 27, "original_preimages": 10, "sdk_files_stable": 6,
}.items():
    assert evidence[key] == expected, key
assert evidence["original_zip"]["sha256"] == native["archive"]["sha256"] and evidence["original_zip"]["bytes"] == 1406170 and evidence["original_zip"]["members"] == 160
assert evidence["private_full_utf8_job_log"]["sha256"] == native["job_log"]["sha256"] and evidence["private_full_utf8_job_log"]["bytes"] == 36776
assert evidence["private_full_utf8_job_log"]["lines"] == len((ROOT / "native-job.log").read_text().splitlines()) == 400
assert evidence["independent_review"]["checks"] == 924 and evidence["independent_review"]["formal_acceptance"] is False
assert evidence["new_required_identities"] == [entry["Test"] for entry in sorted(native["new_actual_pass_events"], key=lambda entry: "/" in entry["Test"])]

executed = load(ROOT / "executed-request.json")
closed = load(ROOT / "native-profile/request.json")
assert pin(ROOT / "native-profile/request.json")["sha256"] == "4c7c2b2f39d1ef55faac71037bcb2701c9d9260b2fc7691558f170b3d9e682dd"
assert closed["status"] == "CLOSED" and closed["launch_authorized"] is False
assert set(closed) - set(executed) == {"closed_after_run", "closed_after_attempt", "closure_scope"}
assert set(executed) <= set(closed) and all(closed[key] == value for key, value in executed.items() if key not in {"status", "launch_authorized"})
assert closed["closed_after_run"] == 52041319553 and closed["closed_after_attempt"] == 1
assert "No Actions rerun or cancellation" in closed["closure_scope"] and "does not authorize or revoke historical manual reruns" in closed["closure_scope"]
assert pin(ROOT / "executed-request.json")["sha256"] == "bdd88559f3345967a9e1a4fd4ca6f6fc3ab1bb9e81559afdc13ba6436daa1498"
assert executed == load(NATIVE / "inputs/request.json")
workflow = (ROOT / "native-profile/workflow.yml").read_bytes()
closure = (ROOT / "closure-workflow.yml").read_bytes()
assert workflow == (NATIVE / "inputs/actual-workflow.yml").read_bytes()
assert closure == workflow.replace(b"    if: github.event.head_commit.message ==", b"    if: github.sha == 'dfc2efe232630f89fb4d80cb846edf5654a3ecfc' && github.event.head_commit.message ==")
assert pin(ROOT / "closure-workflow.yml")["sha256"] == "f60044e96d58e23b1baf6d66e30618d76693fec998439ff33b6e90d4923cc2ec"
assert load(ROOT / "closure-preparation.json")["status"] == "PREPARED_ONLY_NOT_PUBLISHED"

readme = (ROOT / "README.md").read_text()
assert pin(ROOT / "README.md")["sha256"] == "d4131d8d6b449d76e2a6b311f8f0db864eeb48f46d24b30aa089c82fc4942f95"
for required in [
    "UNADOPTED", "all 2710 prior mode/blob/path entries are exact", "setup", "never a passing skip",
    "separate per-assertion filesystem telemetry is not archived", "NOT69 passed tests", "Original skip remains unqualified",
    "33receipts/66completeRAW/490205B", "Sole child stderr2299B is18 Git-add", "27 archived executed inputs",
    "encoded testbinary buildinfo not separately extracted", "unarchived runner source/SDK/cache bodies are not claimed retained",
    "Popen-to-JobObject-assignment window remains UNCONTAINED", "SDK action lies outside continuous polling",
    "The release will close the actual workflow and own record together", "metadata-only closure outcome is checked separately after publication",
    "Source/integration owner remains ACTIVE/workers_finished=false/xSync UNRECONCILED", "Agent review is not formal approval",
]:
    assert required.lower() in readme.lower(), required
patch_pin = pin(ROOT / "supplement.patch")
assert patch_pin["bytes"] == 7007 and patch_pin["sha256"] == "cfbc2308924ccc10e53b1e1ea77557dd8b288a2dd872e00fb6a3f5a0420e6ebc"

inventory, delta = load(ROOT / "inventory.json"), load(ROOT / "head-delta.json")
assert len(inventory["branches"]) == 264 and len(inventory["prs"]) == 33
assert inventory["branch_pages"] == delta["branch_pages"] == [100, 100, 64, 0]
assert inventory["pr_pages"] == delta["pr_pages"] == [33, 0]
assert delta["added"] == delta["removed"] == delta["pr_head_base_changes"] == []
assert len(delta["changed"]) == 1 and delta["changed"][0]["name"] == "automation/circula-coordinator"
assert delta["changed"][0]["after"] == native["launch_sha"]
assert "incomplete" in delta["semantic_coverage"] and "29 inherited" in delta["semantic_coverage"]
launch = load(ROOT / "launch-publication.json")
assert launch["launch_sha"] == native["launch_sha"] and launch["tree"] == native["launch_tree_reported_by_root"] and launch["sole_parent"] == "7781c26d3fc0c7af99a23cbd500111e77dd4e993"
assert launch["changed_paths"] == launch["full_text_readbacks"] == 88 and launch["native_git_blob_matches"] == 87
assert launch["complete_publication_merkle"] is False
release, refresh = load(ROOT / "release-record.preview.json"), load(ROOT / "final-refresh.json")
assert release["id"] == "CORE-backup216-windows-retention-links-20261226" and release["status"] == "released" and release["workers_finished"] is True
assert release["candidate_tree"] == native["candidate_tree"] and release["native_run"] == 52041319553
assert release["source_adopted"] is release["formal_approval"] is False
assert "Global ownerACTIVE/workers_finished=false/xSyncunreconciled" in release["next"]
assert refresh["coord"] == native["launch_sha"] and refresh["main"] == "92e00eb4d805d62d62c84956b86c43b3b71a4350"
assert refresh["pr216"] == {"head": "6e7c999b7c02ff4f3f85256b68235c8f923a921f", "base": "3ad8ff2db73f197b8e7e474d9a00635d1dd10e34"}
assert refresh["pr_pages"] == [33, 0] and refresh["not_foreign_worker_termination"] is True

report = {
    "decision": "APPROVED_FINAL_LOCAL_DOCUMENTATION_AND_CLOSURE_CONTENT",
    "worker_finished": True,
    "no_known_blockers": True,
    "formal_acceptance": False,
    "native_qualification": "Selected native Windows normal attempt1 accepted in independently reviewed archive/log evidence.",
    "closure_publication_status": "NOT_YET_PUBLISHED_BY_REVIEWER; root must perform guarded publication and inspect metadata-only closure outcome separately.",
    "reviewed": ["Final README full text and bounded claims", "evidence/root-artifact-checks report agreement", "160-entry native-evidence-manifest byte/size/mode agreement", "exact latest CLOSED request delta with immutable executed OPEN request", "exact one-line launch-SHA workflow guard", "inventory and launch metadata claim consistency"],
    "counts": {"native_independent_checks": 924, "archive_members": 160, "archived_inputs": 27, "preimages": 10, "receipts": 33, "complete_raw_streams": 66, "complete_raw_bytes": 490205, "go_json_events": 278, "pass_identities": 67, "terminal_events": 69},
    "documentation_finding": {"status": "resolved", "finding": "Earlier preservation sentence could imply retention of unarchived runner source/SDK/cache bodies.", "resolution": "Final README explicitly distinguishes downloaded original evidence and existing local materials from unarchived runner bodies; it also states per-assertion filesystem telemetry is not archived."},
    "files": {name: pin(ROOT / name) for name in ["README.md", "evidence.json", "root-artifact-checks.py", "root-artifact-checks.json", "native-evidence-manifest.json", "native-profile/request.json", "executed-request.json", "closure-workflow.yml", "closure-preparation.json", "review-native.py", "review-native.json", "review-native-checks.json", "inventory.json", "head-delta.json", "launch-publication.json", "supplement.patch", "release-record.preview.json", "final-refresh.json"]},
    "own_script": pin(Path(__file__).resolve()),
    "limits": ["Offline local file review only; no publication, ref mutation, native execution, network/head/owner refresh or controller probe by reviewer.", "Inventory and launch metadata statements were reconciled to saved root evidence; no fresh broad semantic branch classification or independent publication claim.", "Root remains sole publisher and retains responsibility for final fresh owner/state/main/PR guards, exact path-set/readback verification, closing only its own record, and checking the nonqualification closure workflow outcome.", "Source/integration ownership remains ACTIVE with global workers_finished=false and xSync UNRECONCILED. No adoption, product merge, formal approval, protection acceptance or other hold waiver."],
}
(ROOT / "review-closure.json").write_text(json.dumps(report, indent=2) + "\n")
print(json.dumps({"decision": report["decision"], "worker_finished": True, "no_known_blockers": True, "report": pin(ROOT / "review-closure.json")}, indent=2))
