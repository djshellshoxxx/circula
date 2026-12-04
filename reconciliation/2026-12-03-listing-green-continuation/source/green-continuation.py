#!/usr/bin/env python3
"""Verify accepted historical RED, or dispatch a separately gated GREEN continuation.

Verification uses captured bytes only. It never executes Go, Git, or a test binary.
Native dispatch reuses the byte-pinned original main, including its cleanup guards.
"""

import argparse
from collections import Counter
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import socket
import sys
import tempfile
import types


SUMMARY_SHA256 = "bed43949d456789a9db2c8f3e3926f08d3d73a7fcedb1ebdde39c420c5170eeb"
RED_SHA256 = "c39ebfaf7e3122bc00eb9bd4920dd5c986c914c29d6b2b3adf8c4c8caeb4f00e"
MANIFEST_SHA256 = "7d7489577e326a5d671036e5deed8488d0e9e680693e3444e3b5e380894e8c10"
DRIVER_SHA256 = "22019898cba11f5220d6d35e3a623c8b81f7ea6d9d88fa33c8d0ebc70d40dbb4"
RECORD_PINS = {
    "PUBLIC-native-summary.json": SUMMARY_SHA256,
    "PUBLIC-red-normal-test.jsonl": RED_SHA256,
    "PUBLIC-source-main.json": "916da236399fb3099d4b105e01bd22790dd8279938b58fc62016dea0753ea49e",
    "PUBLIC-source-red-before.json": "cd214bbb1d177126b4bc241528020cc2c5720f084151db48b0407c4cf601ff6e",
    "PUBLIC-source-red-normal-compiled.json": "8883b7c76b0d43a8a7e205e401259f1bb7cd2fc81c5a52c853e391c74f948a76",
    "PUBLIC-source-red-after.json": "9ba7c72f97a5d47f49b80b595f0a1c0518c2497fa95206580755e3da9fc75ec7",
    "PUBLIC-source-green-before.json": "8962d741f45090a40aa9535d7a67837323ff93956e4671a92b942ec41f519664",
    "PUBLIC-compose-red.json": "148b64bffd827f77bac1bd3b90bc2ab56d25757488530d77b244ce9719aee604",
    "PUBLIC-compose-green.json": "56427907d0161f0ebe6bc5c348fdf880c9c4475978905bba68e6e06eaf42f0f1",
    "PUBLIC-red-normal-test-results.json": "14f8fb114686467908550dfb62803bfb255e0fd8509c130c91547c0a2c5dd589",
}
OWN_FILES = {"green-continuation.py", "test_green_continuation.py", "README.md", "manifest.json"}


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def ordinary_bytes(path):
    require(path.is_file() and not path.is_symlink(), "ordinary file required: " + path.name)
    return path.read_bytes()


def pinned(path, expected):
    raw = ordinary_bytes(path)
    require(digest(raw) == expected, "immutable byte binding failed: " + path.name)
    return raw


def own_snapshot():
    root = Path(__file__).resolve().parent
    require({p.name for p in root.iterdir()} == OWN_FILES, "unexpected controller source entry")
    return {name: digest(ordinary_bytes(root / name)) for name in sorted(OWN_FILES)}


def verify_own_manifest():
    snapshot = own_snapshot()
    m = json.loads((Path(__file__).resolve().parent / "manifest.json").read_bytes())
    require(m["files"] == {n: snapshot[n] for n in OWN_FILES - {"manifest.json"}},
            "controller manifest binding failed")
    return snapshot


def load_original(qa, summary):
    """Import only after every QA byte matches the independently pinned summary."""
    require(qa.is_dir() and not qa.is_symlink(), "ordinary explicit QA directory required")
    expected = summary["qa_before"]
    require(len(expected) == 14 and {p.name for p in qa.iterdir()} == set(expected),
            "exact fourteen-file original QA required")
    captured = {}
    for name, spec in expected.items():
        raw = pinned(qa / name, spec["sha256"])
        require(len(raw) == spec["bytes"], "QA byte count mismatch")
        captured[name] = raw
    require(digest(captured["native-check.py"]) == DRIVER_SHA256
            and digest(captured["source-manifest.json"]) == MANIFEST_SHA256,
            "original driver/contract identity mismatch")
    module = types.ModuleType("circula_immutable_attempt2_native")
    module.__file__ = str(qa / "native-check.py")
    # Execute the verified in-memory bytes; no pyc or other QA-directory mutation.
    exec(compile(captured["native-check.py"], module.__file__, "exec"), module.__dict__)
    module.verified_qa_bytes = captured
    return module


def validate_red_capture(original, manifest, raw):
    """Apply the unchanged driver's parser to historical bytes; no native execution.

    Discard the original parser's publication calls through an in-memory sink.
    They are never continuation execution evidence, and no TMP path is touched.
    """
    class DiscardPublication:
        def __truediv__(self, name):
            return self

        def write_bytes(self, value):
            return len(value)

        def write_text(self, value):
            return len(value)

    checker = original.NativeCheck.__new__(original.NativeCheck)
    checker.manifest = manifest
    checker.run_pattern = "^(?:" + "|".join(manifest["test_selection"]) + ")$"
    checker.source = Path("/never-executed")
    checker.out = DiscardPublication()
    checker.commands = [{"label": "historical-red-validation-test"}]
    checker.summary = {}
    checker.run = lambda *args, **kwargs: (raw, b"", 1)
    checker.flush = lambda: None
    checker.test("historical-red-validation-test", Path("/never-executed/binary"), red=True)
    receipt = checker.summary["tests"]["historical-red-validation-test"]
    counts = Counter(e["Action"] for e in receipt["named_results"])
    require(counts == {"pass": 13, "fail": 7} and receipt["run_count"] == 20
            and len(manifest["red_assertions"]) == 4
            and sum(v["count"] for v in manifest["red_assertions"].values()) == 4,
            "historical exact twenty-case RED contract mismatch")
    return receipt


def validate_provenance(original, summary, build_info):
    env = summary["go_env"]
    require(env["GOVERSION"] == "go1.26.11"
            and env["GOOS"] == env["GOHOSTOS"] == "linux"
            and env["GOARCH"] == env["GOHOSTARCH"] == "amd64"
            and env["CGO_ENABLED"] == "1" and env["GOFLAGS"] == ""
            and env["GOWORK"] == "off" and env["GOTOOLCHAIN"] == "local"
            and env["GOSUMDB"] == "sum.golang.org"
            and env["GOMOD"] == summary["source"] + "/go.mod",
            "historical native SDK/environment provenance mismatch")
    fields = [line.strip().split("\t") for line in build_info.decode("utf-8", "strict").splitlines()]
    require(fields[0][0].endswith(": go1.26.11"), "historical binary compiler mismatch")
    require([p for p in fields if p[0] == "path"] == [["path", original.PACKAGE + ".test"]],
            "historical binary package mismatch")
    settings = {}
    for parts in fields:
        if len(parts) == 2 and parts[0] == "build" and "=" in parts[1]:
            key, value = parts[1].split("=", 1)
            require(key not in settings, "duplicate historical build setting")
            settings[key] = value
    for key, value in {"GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "1",
                       "vcs": "git", "vcs.revision": original.HEAD,
                       "vcs.modified": "true"}.items():
        require(settings.get(key) == value, "historical compiled provenance mismatch: " + key)
    require("-race" not in settings, "historical RED must be a normal binary")
    require(summary["binaries"] == {"red-normal": {
        "bytes": 31615692, "package_path": original.PACKAGE + ".test", "race": False,
        "sha256": "7ff5ea96ee65e889e381b632796b9971141ecb88319b76894609c7d39401ffb5",
        "vcs_modified": True}}, "historical compiled binary receipt mismatch")


def verify_bindings(qa, accepted_red):
    require(not sys.flags.optimize, "assertion-enabled Python required")
    require(accepted_red.is_dir() and not accepted_red.is_symlink(), "ordinary evidence directory required")
    records = {n: pinned(accepted_red / n, sha) for n, sha in RECORD_PINS.items()}
    summary = json.loads(records["PUBLIC-native-summary.json"])
    original = load_original(qa, summary)
    manifest = json.loads(pinned(qa / "source-manifest.json", MANIFEST_SHA256))
    # Invoke the original manifest validator without constructing a native runtime.
    contract_reader = original.NativeCheck.__new__(original.NativeCheck)
    contract_reader.qa = qa
    require(contract_reader.read_contract() == manifest, "original contract validation failed")
    require(summary["source_manifest_sha256"] == MANIFEST_SHA256
            and summary["red_gate_passed"] is True and summary["success"] is False
            and summary["private_runtime_removed"] is True
            and summary["failure"] == "unexpected exit for green-normal-compile: 1",
            "historical result was not accepted RED followed by failed GREEN compile")
    for field in ("expected_name_counts", "red_fail_names", "red_assertions", "test_selection", "package"):
        require(summary[field] == manifest[field], "historical contract differs: " + field)
    commands = summary["commands"]
    require(len(commands) == 39 and len({c["label"] for c in commands}) == 39,
            "historical command sequence mismatch")
    by_label = {c["label"]: c for c in commands}
    for command in commands:
        require(command["cleanup"]["absent"] is True and not command.get("timed_out"),
                "historical timeout/process cleanup failure")
        expected_exit = 1 if command["label"] in ("red-normal-test", "green-normal-compile") else 0
        require(command["exit"] == expected_exit, "historical command exit mismatch")
        for stream in ("stdout", "stderr"):
            if command["label"] == "red-normal-test":
                raw = records["PUBLIC-red-normal-test.jsonl"] if stream == "stdout" else b""
            else:
                name = command[stream]
                require(Path(name).name == name and name.startswith("PUBLIC-"), "invalid public capture path")
                raw = ordinary_bytes(accepted_red / name)
            require(len(raw) == command[stream + "_bytes"]
                    and digest(raw) == command[stream + "_sha256"], "historical command capture changed")
    receipt = validate_red_capture(original, manifest, records["PUBLIC-red-normal-test.jsonl"])
    require(receipt == summary["tests"]["red-normal-test"]
            == json.loads(records["PUBLIC-red-normal-test-results.json"]),
            "historical parsed RED receipt mismatch")
    validate_provenance(original, summary, ordinary_bytes(accepted_red / by_label["red-normal-build-info"]["stdout"]))
    snapshots = {label: json.loads(records["PUBLIC-source-" + label + ".json"])
                 for label in ("main", "red-before", "red-normal-compiled", "red-after", "green-before")}
    initial_metadata = snapshots["main"]["git_metadata"]
    for label, snapshot in snapshots.items():
        expected_tree = manifest["main_tree" if label == "main" else
                                 "green_tree" if label == "green-before" else "red_tree"]
        require(snapshot["head"] == original.HEAD and snapshot["tree"] == expected_tree
                and snapshot["git_metadata"] == initial_metadata, "historical source/Git provenance mismatch")
        if label != "main":
            require(all(snapshot["files"][name]["sha256"] == sha
                        for name, sha in manifest["frozen_tests"].items()), "historical frozen test changed")
    require(snapshots["red-before"]["files"] == snapshots["red-normal-compiled"]["files"]
            == snapshots["red-after"]["files"], "historical RED source was mutated")
    for stage, old in (("red", "main_tree"), ("green", "red_tree")):
        proof = json.loads(records["PUBLIC-compose-" + stage + ".json"])
        require(proof["source_head"] == original.HEAD and proof["old_tree"] == manifest[old]
                and proof["new_tree"] == manifest[stage + "_tree"]
                and proof["real_git_metadata_unchanged"] is True,
                "historical composer provenance mismatch")
    return original, summary, manifest


def capacity_gate(record_path, expected_sha256, source, controller_snapshot, original, manifest):
    """Require a separately reviewed, fresh, host-bound capacity decision.

    This verifies its binding, not the reviewer's capacity assessment. No record
    is supplied by this source-only preparation and no default can authorize Go.
    """
    require(re.fullmatch(r"[0-9a-f]{64}", expected_sha256 or "") is not None,
            "separately reviewed capacity record SHA-256 required")
    record = json.loads(pinned(record_path, expected_sha256))
    expected = {"schema": 1, "decision": "approved-for-green-native", "host": socket.gethostname(),
                "source": str(source), "head": original.HEAD, "green_tree": manifest["green_tree"],
                "go_sdk": "go1.26.11", "accepted_red_summary_sha256": SUMMARY_SHA256,
                "controller_sha256": controller_snapshot["green-continuation.py"]}
    require(all(record.get(k) == v for k, v in expected.items()), "capacity decision binding mismatch")
    now = datetime.now(timezone.utc)
    reviewed = datetime.fromisoformat(record["reviewed_at"])
    expires = datetime.fromisoformat(record["expires_at"])
    require(reviewed.tzinfo is not None and expires.tzinfo is not None
            and 0 <= (now - reviewed).total_seconds() <= 86400
            and reviewed < expires and now < expires
            and (expires - reviewed).total_seconds() <= 86400,
            "capacity review must be current and valid for at most twenty-four hours")
    require(isinstance(record.get("reviewer"), str) and bool(record["reviewer"].strip())
            and isinstance(record.get("capacity_change"), str) and bool(record["capacity_change"].strip()),
            "capacity reviewer and demonstrated change required")
    evidence_path = Path(record["capacity_evidence"]).resolve(strict=True)
    require(evidence_path != record_path, "capacity evidence must be distinct")
    pinned(evidence_path, record["capacity_evidence_sha256"])
    return record


def continuation_class(original, historical_summary, controller_snapshot, capacity_record_sha256):
    class GreenContinuation(original.NativeCheck):
        def __init__(self, source, qa, out, runtime):
            # Composer rereads its siblings. Give it the already verified bytes
            # in the private runtime, closing the external dependency reread gap.
            self.supplied_qa = qa
            private_qa = runtime / "immutable-qa"
            private_qa.mkdir(mode=0o700)
            for name, raw in original.verified_qa_bytes.items():
                path = private_qa / name
                path.write_bytes(raw)
                path.chmod(0o400)
            super().__init__(source, private_qa, out, runtime)

        def execute(self):
            require(platform.system() == "Linux", "native Linux required")
            self.summary.update({
                "qualification_kind": "green-only-continuation", "historical_red_reexecuted": False,
                "accepted_red_summary_sha256": SUMMARY_SHA256, "accepted_red_jsonl_sha256": RED_SHA256,
                "historical_red_status": "accepted-immutable-prior-run",
                "controller_before": controller_snapshot,
                "capacity_record_sha256": capacity_record_sha256,
                "source_manifest_sha256": MANIFEST_SHA256,
            })
            require(self.qa_before == historical_summary["qa_before"], "original QA changed before continuation")
            self.initial_metadata = self.git_metadata()
            main = self.snapshot("main", original.MAIN)
            require(main["status"] == "", "continuation must start from pristine full main")
            go_raw, _, _ = self.run("go-version", ["go", "version"])
            require(go_raw.decode().strip().split()[2] == "go1.26.11", "unexpected Go SDK")
            env_raw, _, _ = self.run("go-env", ["go", "env", "-json", "GOVERSION", "GOOS", "GOARCH",
                "GOHOSTOS", "GOHOSTARCH", "CGO_ENABLED", "GOMOD", "GOWORK", "GOFLAGS", "GOTOOLCHAIN",
                "GOSUMDB", "GOCACHE", "GOMODCACHE"])
            self.go_env = json.loads(env_raw)
            self.summary["go_env"] = self.go_env
            e = self.go_env
            require(e["GOVERSION"] == "go1.26.11" and e["GOOS"] == e["GOHOSTOS"] == "linux"
                    and e["GOARCH"] == e["GOHOSTARCH"], "SDK/native platform mismatch")
            require(e["GOMOD"] == str(self.source / "go.mod") and e["GOWORK"] == "off"
                    and e["CGO_ENABLED"] == "1" and e["GOFLAGS"] == ""
                    and e["GOTOOLCHAIN"] == "local" and e["GOSUMDB"] == "sum.golang.org",
                    "incorrect native module/workspace/environment")
            # Composition only. No RED binary compilation or test execution.
            self.compose("red")
            self.snapshot("red-composed-only", self.manifest["red_tree"])
            self.check_frozen_tests()
            self.compose("green")
            before = self.snapshot("green-before", self.manifest["green_tree"])
            self.check_frozen_tests()
            stdout, stderr, _ = self.run("green-gofmt", ["gofmt", "-l", *self.manifest["format_paths"]])
            require(not stdout and not stderr, "owned Go sources are not gofmt clean")
            normal = self.compile("green-normal")
            self.test("green-normal-test", normal)
            race = self.compile("green-race", race=True)
            self.test("green-race-test", race, race=True)
            self.run("green-vet", ["go", "vet", "-p", "1", "./internal/web"], timeout=600,
                     env_extra={"GIT_DIR": str(self.source / ".git"), "GIT_WORK_TREE": str(self.source)})
            after = self.snapshot("green-after", self.manifest["green_tree"])
            require(before["files"] == after["files"], "GREEN checks mutated source")
            require(self.git_metadata() == self.initial_metadata, "real Git metadata changed")
            self.summary["qa_after"] = self.qa_snapshot()
            require(self.summary["qa_after"] == self.qa_before, "QA changed during continuation")
            require(all(digest(ordinary_bytes(self.supplied_qa / n)) == spec["sha256"]
                        for n, spec in self.qa_before.items())
                    and {p.name for p in self.supplied_qa.iterdir()} == set(self.qa_before),
                    "supplied original QA changed during continuation")
            self.check_frozen_tests()
            require(own_snapshot() == controller_snapshot, "controller sources changed during continuation")
            self.summary.update(success=True, complete_package_compiled=True,
                                real_index_config_head_unchanged=True, qa_unchanged=True,
                                frozen_regression_unchanged=True, controller_unchanged=True)
            self.flush()
    return GreenContinuation


def disjoint_output(out, protected):
    require(not out.exists(), "evidence destination already exists")
    for path in protected:
        require(out != path and out not in path.parents and path not in out.parents,
                "evidence destination overlaps a protected input")


def protected_temp(protected):
    # gettempdir probes candidates by writing. Select and inspect without probes,
    # then pin this base for the original main's mkdtemp below.
    configured = next((os.environ[n] for n in ("TMPDIR", "TEMP", "TMP") if os.environ.get(n)), "/tmp")
    base = Path(configured).resolve(strict=True)
    require(base.is_dir(), "private TMP base must be an existing directory")
    for path in protected:
        require(base != path and path not in base.parents, "private TMP base lies inside a protected input")
    return base


def finish_controller_check(original, out, expected, result):
    """A late source change must invalidate the public success flag as well."""
    try:
        unchanged = own_snapshot() == expected
    except Exception:
        unchanged = False
    if unchanged:
        return result
    path = out / "PUBLIC-native-summary.json"
    summary = json.loads(ordinary_bytes(path))
    summary.update(success=False, controller_unchanged=False,
                   failure="controller sources changed during final cleanup")
    original.write_json(path, summary)
    return 1


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--qa", required=True, type=Path)
    parser.add_argument("--accepted-red", required=True, type=Path)
    parser.add_argument("--execute-native", action="store_true")
    parser.add_argument("--source", type=Path)
    parser.add_argument("--out", type=Path)
    parser.add_argument("--capacity-record", type=Path)
    parser.add_argument("--capacity-record-sha256")
    args = parser.parse_args(argv)
    require(not sys.flags.optimize, "assertion-enabled Python required")
    own = verify_own_manifest()
    # Reject symlink directory arguments before canonicalization.
    require(not args.qa.is_symlink() and not args.accepted_red.is_symlink(), "input directory cannot be a symlink")
    qa = args.qa.resolve(strict=True)
    accepted_red = args.accepted_red.resolve(strict=True)
    original, historical, manifest = verify_bindings(qa, accepted_red)
    if not args.execute_native:
        require(all(v is None for v in (args.source, args.out, args.capacity_record, args.capacity_record_sha256)),
                "native-only arguments require explicit --execute-native")
        print(json.dumps({"mode": "historical-bindings-only", "historical_red_verified": True,
                          "native_executed": False, "green_qualified": False,
                          "accepted_red_summary_sha256": SUMMARY_SHA256}, sort_keys=True))
        return 0
    require(all(v is not None for v in (args.source, args.out, args.capacity_record, args.capacity_record_sha256)),
            "native execution requires source, fresh out, separate capacity record and its reviewed SHA-256")
    source = args.source.resolve(strict=True)
    out = args.out.resolve()
    capacity_path = args.capacity_record.resolve(strict=True)
    capacity = capacity_gate(capacity_path, args.capacity_record_sha256, source, own, original, manifest)
    protected = [source, qa, accepted_red, Path(__file__).resolve().parent,
                 capacity_path, Path(capacity["capacity_evidence"]).resolve(strict=True)]
    disjoint_output(out, protected)
    temp_base = protected_temp(protected + [out])
    original.NativeCheck = continuation_class(original, historical, own, args.capacity_record_sha256)
    saved_argv = sys.argv
    saved_tempdir = tempfile.tempdir
    try:
        tempfile.tempdir = str(temp_base)
        sys.argv = [str(qa / "native-check.py"), "--source", str(source), "--out", str(out)]
        # Retain original main's umask, private TMP identity, signals, deadlines,
        # process-group cleanup, failure privacy, output allowlist and exit code.
        result = original.main()
    finally:
        sys.argv = saved_argv
        tempfile.tempdir = saved_tempdir
    return finish_controller_check(original, out, own, result)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:
        print("continuation refused: " + str(exc), file=sys.stderr)
        sys.exit(1)
