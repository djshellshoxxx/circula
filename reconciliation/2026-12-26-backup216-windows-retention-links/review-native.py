#!/usr/bin/env python3
"""Independent offline review of attempt1 native evidence; executes no child."""
from collections import Counter
from datetime import datetime
import hashlib
import json
from pathlib import Path, PurePosixPath, PureWindowsPath
import re
import stat
import sys
import zipfile

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parent
NATIVE = ROOT / "native"
FROZEN = ROOT / "native-profile"
OLD = ROOT.parent / "circula-backup216-singlelink-repair-20261226/native-profile"
LAUNCH = "dfc2efe232630f89fb4d80cb846edf5654a3ecfc"
CANDIDATE = "5a955b8fd67ada5f69a5470e76da0b2cd6dbd0de"
HEAD = "6e7c999b7c02ff4f3f85256b68235c8f923a921f"
TREE = "5ab754376332c0ca38c0925766450594730c73a0"
RUN, JOB, ARTIFACT = 52041319553, 160910484540, 17948069909
sys.path.insert(0, str(FROZEN))
from windows_results import validate, PACKAGE, EXCLUDED, SKIPPED, SKIP_REASON


def load(path):
    return json.loads(path.read_text())


def sha(data):
    return hashlib.sha256(data).hexdigest()


def pin(path):
    data = path.read_bytes()
    return {"path": str(path), "bytes": len(data), "sha256": sha(data)}


checks = []


def require(condition, label):
    assert condition, label
    checks.append(label)


archive = ROOT / "native-original.zip"
archive_pin = pin(archive)
require((archive_pin["bytes"], archive_pin["sha256"]) == (1406170, "b0598d4fda74b2509ef5df3a27b2a5cc4ce621d4937069809c811284d6542165"), "exact original archive bytes/digest")
members = []
with zipfile.ZipFile(archive) as bundle:
    names = bundle.namelist()
    require(len(names) == len(set(names)) == len({name.casefold() for name in names}) == 160, "160 unique case-distinct archive members")
    require(bundle.testzip() is None, "all ZIP CRCs valid")
    for info in bundle.infolist():
        path = PurePosixPath(info.filename)
        require(not path.is_absolute() and ".." not in path.parts and "\\" not in info.filename and ":" not in info.filename and not info.is_dir(), "safe regular archive member: " + info.filename)
        extracted = NATIVE.joinpath(*path.parts)
        require(extracted.is_file() and not extracted.is_symlink() and extracted.read_bytes() == bundle.read(info), "extracted bytes match ZIP: " + info.filename)
        require(stat.S_IMODE(extracted.stat().st_mode) == 0o600, "private local extraction mode: " + info.filename)
        members.append(pin(extracted))
require({str(path.relative_to(NATIVE)) for path in NATIVE.rglob("*") if path.is_file()} == set(names), "no extra extracted files")

run = load(ROOT / "native-run.json")
artifacts, jobs = load(ROOT / "native-api-0.json"), load(ROOT / "native-api-2.json")
require(load(ROOT / "native-api-1.json")["artifacts"] == [] and load(ROOT / "native-api-3.json")["jobs"] == [], "artifact/job pagination exhausted")
require(run["id"] == RUN and run["head_sha"] == LAUNCH and run["head_branch"] == "automation/circula-coordinator" and run["run_attempt"] == 1 and run["event"] == "push" and run["status"] == "completed" and run["conclusion"] == "success", "exact terminal run1 launch identity")
require(run["path"] == ".github/workflows/circula-backup216-windows-retention-links-native.yml", "exact workflow path")
require(artifacts["total_count"] == len(artifacts["artifacts"]) == 1 and jobs["total_count"] == len(jobs["jobs"]) == 1, "one artifact and one job")
artifact, job = artifacts["artifacts"][0], jobs["jobs"][0]
require(artifact["id"] == ARTIFACT and artifact["name"] == "backup216-retention-links-windows-native-evidence" and artifact["size_in_bytes"] == archive_pin["bytes"] and artifact["digest"] == "sha256:" + archive_pin["sha256"] and not artifact["expired"], "artifact API binds original archive")
require(artifact["workflow_run"]["id"] == RUN and artifact["workflow_run"]["head_sha"] == LAUNCH, "artifact exact run/launch binding")
require(job["id"] == JOB and job["run_id"] == RUN and job["run_attempt"] == 1 and job["head_sha"] == LAUNCH and job["status"] == "completed" and job["conclusion"] == "success" and job["labels"] == ["windows-2022"], "native Windows job identity")
require(all(step["status"] == "completed" and step["conclusion"] == "success" for step in job["steps"]), "all job steps completed successfully")

log_pin = pin(ROOT / "native-job.log")
require((log_pin["bytes"], log_pin["sha256"]) == (36776, "fc1497a2e7e0368aee740b4da9c334897375a0195ef6256c5f262fc760e7d442"), "exact complete job log digest")
log = (ROOT / "native-job.log").read_text()
require(all(text in log for text in ["Microsoft Windows Server 2022", "Image: windows-2022", LAUNCH, HEAD, "go version go1.26.12 windows/amd64", archive_pin["sha256"], "Artifact ID " + str(ARTIFACT), "Final size is 1406170 bytes"]), "job log runner/checkouts/SDK/upload corroboration")
require("##[error]" not in log and "Traceback (most recent call last)" not in log, "no job error annotation or Python traceback")

request = load(NATIVE / "inputs/request.json")
prepared = load(FROZEN / "prepared-request.json")
require(pin(NATIVE / "inputs/request.json")["sha256"] == "bdd88559f3345967a9e1a4fd4ca6f6fc3ab1bb9e81559afdc13ba6436daa1498", "exact executed request digest")
require(request == load(ROOT / "executed-request.json"), "immutable root executed request matches artifact")
require(request == {**prepared, "status": "OPEN", "launch_authorized": True}, "only two authorized request fields opened")
frozen_review = load(ROOT / "review-prelaunch.json")
require(len(request["input_sha256"]) == 25, "25 exact pinned launch inputs")
for name, expected in request["input_sha256"].items():
    require(pin(NATIVE / "inputs" / name)["sha256"] == expected == frozen_review["files"][name]["sha256"] and (NATIVE / "inputs" / name).read_bytes() == (FROZEN / name).read_bytes(), "artifact/frozen/prelaunch input binding: " + name)
require((NATIVE / "inputs/actual-workflow.yml").read_bytes() == (NATIVE / "inputs/workflow.yml").read_bytes(), "actual executed workflow matches archived input")
require(pin(NATIVE / "inputs/actual-workflow.yml")["sha256"] == "aa72d5212c0a09df4e2fef1a4ce1d42e5d39546ed818e3a6508a39eae1f9ff8a", "original executed workflow remains frozen")
spec, profile = load(NATIVE / "inputs/candidate.json"), load(NATIVE / "inputs/windows-profile.json")
require(spec["candidate_tree"] == CANDIDATE and spec["tracked_paths"] == 2711 and len(spec["payloads"]) == 18 and len(spec["modified"]) == 10 and len(spec["added"]) == 8 and len(spec["preimages"]) == 10, "18 payload /10 modified /8 added /10 preimage metadata")
for name, expected in spec["preimages"].items():
    require(pin(NATIVE / "preimages" / name)["sha256"] == expected and (NATIVE / "preimages" / name).read_bytes() == (OLD / "preimages" / name).read_bytes(), "original 6e7 preimage: " + name)

result = load(NATIVE / "result.json")
baseline, candidate = load(NATIVE / "baseline-manifest.json"), load(NATIVE / "candidate-before-manifest.json")
require(len(baseline) == 2703 and len(candidate) == 2711, "full baseline/candidate tracked manifests")
require(load(NATIVE / "baseline-after-sdk-manifest.json") == baseline, "baseline unchanged through SDK/readonly format")
for label in ["candidate-after-modules", "candidate-after-compile", "candidate-after", "candidate-final"]:
    require(load(NATIVE / (label + "-manifest.json")) == candidate, "full candidate unchanged: " + label)
require(result["source_baseline"] == baseline and result["source_candidate"] == candidate, "result embeds full matching manifests")
mapping = {name: name for name in spec["modified"]} | spec["added"]
expected_paths = {"cmd/circula/" + mapped for mapped in mapping.values()}
require(set(candidate) - set(baseline) == {"cmd/circula/" + mapped for mapped in spec["added"].values()} and not set(baseline) - set(candidate), "exact eight added source paths; none deleted")
for name, mapped in mapping.items():
    require(candidate["cmd/circula/" + mapped] == spec["payloads"][name] == pin(NATIVE / "inputs" / name)["sha256"], "candidate working bytes match payload: " + mapped)
    if name in spec["modified"]:
        require(baseline["cmd/circula/" + name] == spec["preimages"][name], "baseline matches original preimage: " + name)
require(all(candidate[name] == expected for name, expected in baseline.items() if name not in expected_paths), "all 2693 unmodified original files unchanged")
require(candidate["go.mod"] == baseline["go.mod"] and candidate["go.sum"] == baseline["go.sum"], "module files unchanged")

sdk = load(NATIVE / "sdk-before.json")
sdk_paths = {"VERSION", "go.env", "bin/go.exe", "bin/gofmt.exe", "pkg/tool/windows_amd64/compile.exe", "pkg/tool/windows_amd64/link.exe"}
require(set(sdk) == sdk_paths and all(re.fullmatch(r"[0-9a-f]{64}", value) for value in sdk.values()), "six SDK component hashes")
sdk_labels = ["baseline-after-sdk", "candidate-before", "candidate-after-modules", "candidate-after-compile", "candidate-after", "candidate-final"]
for label in sdk_labels:
    require(load(NATIVE / (label + "-sdk.json")) == sdk, "six SDK components unchanged: " + label)
require(result["sdk_six_files"] == sdk, "result binds unchanged SDK component snapshot")
host, admission = load(NATIVE / "host.json"), load(NATIVE / "admission.json")
require(host["system"] == "Windows" and host["machine"] == "AMD64" and host["platform"] == "Windows-2022Server-10.0.20348-SP0" and "64 bit (AMD64)" in host["python"], "actual native Win64 host metadata")
require(admission["candidate_tree"] == CANDIDATE and admission["source"] == HEAD and admission["source_tree"] == TREE and admission["request_sha256"] == pin(NATIVE / "inputs/request.json")["sha256"] and admission["workflow_sha256"] == pin(NATIVE / "inputs/workflow.yml")["sha256"], "pre-SDK native admission binds source/request/workflow")
require(admission["capacity"]["disk"] >= 1024**3 and admission["capacity"]["memory"] >= 7*1024**3//2, "native initial admission capacity thresholds")
environment = load(NATIVE / "goenv-before.json")
require(load(NATIVE / "goenv-after.json") == environment, "Go runtime environment unchanged")
require(environment["GOOS"] == environment["GOHOSTOS"] == "windows" and environment["GOARCH"] == environment["GOHOSTARCH"] == "amd64" and environment["CGO_ENABLED"] == "0" and environment["GOVERSION"] == "go1.26.12" and environment["GOTOOLCHAIN"] == "local" and environment["GOWORK"] == "off" and environment["GOFLAGS"] == "-buildvcs=true -mod=readonly -p=2", "native host/compiler/module/stamping environment")
sdk_root = PureWindowsPath(environment["GOROOT"])
require(PureWindowsPath(environment["GOTOOLDIR"]) == sdk_root / "pkg/tool/windows_amd64", "compiler tool directory binding")

receipts = load(NATIVE / "receipts.json")
require(len(receipts) == 29, "29 complete controller command receipts")
source = PureWindowsPath(receipts[0]["cwd"])
require(PureWindowsPath(environment["GOMOD"]) == source / "go.mod", "exact isolated native module path")
raw_count = 0
raw_bytes = 0


def validate_receipt(directory, receipt, ordinary):
    global raw_count, raw_bytes
    require(load(directory / "receipt.json") == receipt, "aggregate matches individual receipt: " + str(directory.relative_to(NATIVE)))
    for stream in ["stdout", "stderr"]:
        recorded = receipt[stream]
        require(recorded["file"] == stream + ".raw", "fixed RAW filename")
        data = (directory / recorded["file"]).read_bytes()
        require((len(data), sha(data)) == (recorded["bytes"], recorded["sha256"]), "full RAW bytes/hash: " + str(directory.relative_to(NATIVE)) + "/" + stream)
        raw_count += 1
        raw_bytes += len(data)
    require(receipt["job_assigned"] and receipt["job_empty_confirmed"] and receipt["cleanup_errors"] == [] and isinstance(receipt["pid"], int) and receipt["pid"] > 0, "actual JobObject admission/termination/empty witness: " + str(directory.relative_to(NATIVE)))
    require(PureWindowsPath(receipt["cwd"]) == source and 0 < receipt["seconds"] <= 900 and receipt["poll_seconds"] == 0.2 and receipt["spawn_assignment_window"] is True, "command native cwd/deadline/polling bounds")
    require(receipt["admission"]["disk"] >= 1024**3 and receipt["admission"]["memory"] >= 7*1024**3//2 and receipt["minima"]["disk"] >= 1024**3//2 and receipt["minima"]["memory"] >= 2*1024**3, "receipt native capacity admission/minima")
    if ordinary:
        require(receipt["ok"] and receipt["exit"] == 0 and receipt["error"] is None and receipt["output_budget"] == 128*1024**2, "ordinary command succeeded within native policy")


for index, receipt in enumerate(receipts):
    validate_receipt(NATIVE / f"command-{index:03d}", receipt, True)


def raw(index, stream="stdout"):
    return (NATIVE / f"command-{index:03d}" / (stream + ".raw")).read_text().strip()


local_commit = result["runner_local_commit"]
require(re.fullmatch(r"[0-9a-f]{40}", local_commit) is not None and local_commit == "7089635a46d26a56ff624eb5db26b0aa65bcc762", "exact ephemeral native candidate commit")
require(raw(0) == HEAD and raw(1) == TREE and raw(8) == raw(14) == raw(27) == CANDIDATE and raw(12) == raw(26) == local_commit and raw(13) == local_commit + " " + HEAD, "native Git source/tree/sole-parent/final identity")
require(all(raw(index) == "" for index in [2, 6, 15, 25]), "readonly gofmt and Git clean outputs")
require(receipts[6]["argv"][1] == "-l" and len(receipts[6]["argv"][2:]) == 18 and {PureWindowsPath(path).name for path in receipts[6]["argv"][2:]} == set(spec["payloads"]), "readonly format check covers exact18 payloads")
for index, expected_count, expected_set in [(3, 2703, set(baseline)), (16, 2711, set(candidate)), (28, 2711, set(candidate))]:
    paths = [name for name in (NATIVE / f"command-{index:03d}/stdout.raw").read_text().split("\0") if name]
    require(len(paths) == len(set(paths)) == expected_count and set(paths) == expected_set, "native ls-files full path binding: " + str(index))
require(raw(4) == raw(24) == "go version go1.26.12 windows/amd64" and json.loads(raw(5)) == json.loads(raw(23)) == environment, "raw actual SDK version/environment match snapshots")
require(receipts[17]["argv"] == [str(sdk_root / "bin/go.exe"), "mod", "download"] and receipts[18]["argv"][1:] == ["mod", "verify"] and raw(18) == "all modules verified" and receipts[19]["argv"][1:] == ["build", "-p=1", "modernc.org/sqlite"], "module verification and serial cold SQLite build precede package work")
require(receipts[20]["argv"][1:] == ["list", "-json", "./cmd/circula"] and receipts[21]["argv"][1:3] == ["test", "-c"] and receipts[22]["argv"][1:7] == ["test", "-json", "-count=1", "-parallel=2", "-timeout=10m", "-run"], "native list/compile/exact uncached normal test ordering")
require(receipts[22]["argv"][7] == "^(" + "|".join(profile["selected_roots"]) + ")$" and receipts[22]["argv"][-1] == "./cmd/circula" and all("-race" not in receipt["argv"] for receipt in receipts), "exact32 root normal-only selection")
stderr = raw(7, "stderr")
warning_paths = re.findall(r"^warning: in the working copy of '([^']+)', LF will be replaced by CRLF the next time Git touches it$", stderr, re.M)
require(len(warning_paths) == len(stderr.splitlines()) == 18 and set(warning_paths) == expected_paths and all(receipt["stderr"]["bytes"] == 0 for index, receipt in enumerate(receipts) if index != 7), "only stderr is18 exact LF/CRLF advisory warnings; working hashes unchanged")

listing = load(NATIVE / "native-go-list.json")
require(listing == json.loads(raw(20)), "saved GoList equals raw native output")
module = listing["Module"]
require(listing["ImportPath"] == PACKAGE and listing["Name"] == "main" and PureWindowsPath(listing["Dir"]) == source / "cmd/circula" and module["Path"] == "github.com/djshellshoxxx/circula" and module["Main"] and module["GoVersion"] == "1.26.12" and PureWindowsPath(module["Dir"]) == source and PureWindowsPath(module["GoMod"]) == source / "go.mod" and not listing.get("Error") and not listing.get("Incomplete") and not module.get("Replace"), "actual native GoList module/path/compiler binding")
for category, required_key, excluded_key in [("GoFiles", "GoFiles_require", "GoFiles_exclude"), ("TestGoFiles", "TestGoFiles_require", "TestGoFiles_exclude")]:
    values = listing[category]
    require(len(values) == len(set(values)) and set(profile["native_go_list_required"][required_key]) <= set(values) and not set(profile["native_go_list_required"][excluded_key]) & set(values), "native GoList build selection: " + category)
require({"lock_unix.go", "lock_other.go", "fileident_link_other.go", "lock_symlink_unix_test.go"} <= set(listing["IgnoredGoFiles"]), "native ignored platform files")

events = [json.loads(line) for line in (NATIVE / "command-022/stdout.raw").read_text().splitlines()]
summary = validate(events, profile["selected_roots"], profile["required_subtests"])
require(summary == load(NATIVE / "normal-summary.json") == result["summary"], "strict frozen oracle recomputed from full actual278-event Go JSON")
require(len(events) == 278 and summary["pass_test_identities"] == 67 and summary["terminal_events"] == 69, "actual278 events/67PASS/69terminals")
passed = {event["Test"] for event in events if event["Action"] == "pass" and event.get("Test")}
old_profile = load(OLD / "windows-profile.json")
old_passed = (set(old_profile["selected_roots"]) - {EXCLUDED, SKIPPED}) | set(old_profile["required_subtests"])
new_ids = ["TestRetentionWindowsRefusesRealSymlinks", "TestRetentionWindowsRefusesRealSymlinks/real_regular_target", "TestRetentionWindowsRefusesRealSymlinks/dangling_target"]
require(len(old_passed) == 64 and old_passed <= passed and passed - old_passed == set(new_ids), "all64 old PASS identities plus exact3 new PASS identities")
require(Counter(event.get("Test") for event in events if event["Action"] == "skip") == Counter({SKIPPED: 1}) and not any(event["Action"] == "fail" for event in events), "sole original skip; zero failures/new skips")
for identity in new_ids:
    require(Counter(event["Action"] for event in events if event.get("Test") == identity)["run"] == 1 and Counter(event["Action"] for event in events if event.get("Test") == identity)["pass"] == 1, "actual unique new run/PASS: " + identity)
require(all(event.get("Time") and datetime.fromisoformat(job["started_at"].replace("Z", "+00:00")) <= datetime.fromisoformat(event["Time"].replace("Z", "+00:00")) <= datetime.fromisoformat(job["completed_at"].replace("Z", "+00:00")) for event in events), "all actual Go events inside exact job interval")

controls = load(NATIVE / "native-controls/controls.json")
require(set(controls) == {"positive", "descendant", "timeout", "output"}, "four actual native runtime controls")
for mode, receipt in controls.items():
    directory = NATIVE / "native-controls" / mode
    validate_receipt(directory, receipt, mode in {"positive", "descendant"})
    require(receipt["argv"][0] == host["executable"] and receipt["argv"][-2] == mode and PureWindowsPath(receipt["argv"][2]).name == "native_controls.py" and b"NATIVE_CONTROL_READY" in (directory / "stdout.raw").read_bytes() and receipt["stderr"]["bytes"] == 0, "actual fixture readiness/native Python/control invocation: " + mode)
    if mode in {"timeout", "output"}:
        expected_error = "TimeoutError: child deadline exceeded" if mode == "timeout" else "RuntimeError: combined RAW output budget exceeded"
        require(not receipt["ok"] and receipt["exit"] == 125 and receipt["error"] == expected_error, "expected bounded native abort: " + mode)
require(float((NATIVE / "native-controls/descendant-marker.txt").read_text()) > 0 and controls["descendant"]["stdout"]["bytes"] == 44, "descendant heartbeat readiness marker and parent/child readiness output")
require(controls["timeout"]["seconds"] > 2 and controls["output"]["output_budget"] == 1024 and controls["output"]["stdout"]["bytes"] == 1322 > 1024, "actual timeout and RAW output overshoot witnesses")
require(raw_count == 66, "66 complete hashed RAW streams across33 native command/control receipts")
require(raw_bytes == 490205, "490205 complete RAW bytes independently summed")
require(result["status"] == "PASS_SELECTED_RETENTION_LINKS_WINDOWS_NATIVE_NORMAL" and result["source"] == HEAD and result["baseline_tree"] == TREE and result["candidate_tree"] == CANDIDATE and result["native_windows_executed"] is True and result["race_executed"] is False and result["runner_commit_published"] is False and result["input_request"] == request and result["seconds"] < 1800, "final native result exact scope/source/request/deadline")

closure = (ROOT / "closure-workflow.yml").read_bytes()
executed_workflow = (NATIVE / "inputs/actual-workflow.yml").read_bytes()
require(sha(closure) == "f60044e96d58e23b1baf6d66e30618d76693fec998439ff33b6e90d4923cc2ec" and closure == executed_workflow.replace(b"    if: github.event.head_commit.message ==", b"    if: github.sha == '" + LAUNCH.encode() + b"' && github.event.head_commit.message =="), "closure template only adds exact launch SHA guard")

report = {
    "decision": "APPROVED_SELECTED_NATIVE_WINDOWS_NORMAL_ATTEMPT1",
    "formal_acceptance": False,
    "task": "CORE-backup216-windows-retention-links-20261226",
    "reviewer": "/root/retention_links_review",
    "run_id": RUN, "job_id": JOB, "artifact_id": ARTIFACT, "attempt": 1,
    "launch_sha": LAUNCH, "launch_tree_reported_by_root": "ecded27fad3545eadd6fcf99feb19a0e8331cdfa",
    "candidate_tree": CANDIDATE, "tracked_paths": 2711, "runner_local_commit": local_commit,
    "archive": archive_pin, "job_log": log_pin,
    "native_host": host, "native_go_environment": environment,
    "payload_count": 18, "input_pin_count": 25, "original_preimage_count": 10,
    "source_snapshot_counts": {"baseline": 2703, "candidate": 2711, "unchanged_original_entries": 2693, "modified": 10, "added": 8},
    "sdk_six_components": sdk,
    "normal_summary": summary, "actual_go_json_events": len(events),
    "new_actual_pass_events": [event for event in events if event.get("Test") in new_ids and event["Action"] == "pass"],
    "old_pass_identities_retained": 64,
    "native_receipts": {"ordinary_commands": 29, "runtime_controls": 4, "complete_raw_streams": raw_count, "complete_raw_bytes": raw_bytes, "all_jobs_empty_confirmed": True, "controls": {mode: {key: receipt[key] for key in ["exit", "ok", "error", "job_assigned", "job_empty_confirmed", "cleanup_errors", "seconds", "output_budget"]} for mode, receipt in controls.items()}},
    "witness_assessment": [
        "Exact archived Windows-only test file compiled and selected by native GoList. Its new root and both regular-target/dangling-target subcases each emitted one actual run and PASS with no skip.",
        "Because this exact source makes fixture creation, Lstat/Readlink, pre-apply SameFile identity, deep recoverable keeper admission, actual planner prune selection, exact symlink refusal, zero removals, target preservation, and keeper/manifest/anchor byte checks fatal on failure, those assertions completed in the actual Windows run. PASS events provide test outcomes; separate per-assertion filesystem telemetry is not archived.",
        "Existing probe real/dangling symlink, actual access-denied preservation and DACL restoration, hardlink target preservation, removal controls, current-keeper refusal and positive controls remain among the64 actual retained PASS identities.",
        "All four actual native containment controls are source-bound and hash-complete. Positive/descendant succeeded, descendant readiness marker exists, and expected timeout/output aborts exit125 with JobObject assignment and empty confirmation.",
        "Git add emitted18 LF-to-CRLF advisory warnings. Native working-tree snapshots and all18 payload hashes remained exact throughout; no formatter rewrite occurred.",
    ],
    "closure_template": pin(ROOT / "closure-workflow.yml"),
    "files": {name: pin(ROOT / name) for name in ["native-run.json", "native-api-0.json", "native-api-1.json", "native-api-2.json", "native-api-3.json", "executed-request.json", "review-source.json", "review-prelaunch.json"]},
    "native_members": members,
    "checks_file": str(ROOT / "review-native-checks.json"),
    "own_script": pin(Path(__file__).resolve()),
    "limits": [
        "Reviewer performed offline standard-library evidence inspection only; no new native command, SDK invocation, repository/ref mutation, browser/controller probe, or publication.",
        "Qualification covers this exact selected normal Windows2022/amd64 Go1.26.12 CGO0 run. No fullsuite/race/E2E/mainmerge/formal/protection or general filesystem/ACL/junction/pathrace claim.",
        "JobObject assignment follows Popen; the spawn-to-assignment window remains. Capacity/output polling remains cooperative, with overshoot and no reservation/hardRSS guarantee.",
        "SDK bodies and full unchanged source bodies are represented by source-bound native hash snapshots rather than all being included in the artifact. Their unchanged identities, native checkout/tree/parent receipts, actual compiler/list/test invocation and outcome are verified; no extra independent SDK rebuild is claimed.",
        "Closure template source is cleared. Actual request/workflow/state closure, fresh owner/main/PR checks, and final guarded publication remain root responsibilities.",
    ],
}
(ROOT / "review-native-checks.json").write_text(json.dumps({"status": "PASS", "checks": checks, "count": len(checks)}, indent=2) + "\n")
(ROOT / "review-native.json").write_text(json.dumps(report, indent=2) + "\n")
print(json.dumps({"decision": report["decision"], "checks": len(checks), "new_ids": len(new_ids), "old_ids": 64, "native_summary": summary, "report": pin(ROOT / "review-native.json"), "checks_file": pin(ROOT / "review-native-checks.json")}, indent=2))
