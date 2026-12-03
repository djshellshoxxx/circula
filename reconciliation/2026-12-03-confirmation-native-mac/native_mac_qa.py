#!/usr/bin/env python3
"""Isolated Darwin/amd64 race qualification; Python standard library only."""
import argparse
import collections
import datetime
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import signal
import stat
import subprocess
import sys
import time

HEAD = "15733e653554c9d189a1055d4699c44a05ab1b01"
BASE_TREE = "b0ab3d2a7c74dd771083ae2f57dffbf47e959028"
TREE = "ea9e4140380d13ebc1757984b7476627cd5a6990"
PATCH_SHA = "369c2923b0c416f03aaf27de1c4e50f46a9a0702d1b00c1e123e14d1a557d532"
MANIFEST_SHA = "6f32d6a4203e03a5752ca9f7442c4f88a51448ad90309297b28956a180581e79"
CLI_PARENTS = ["TestPasswordDenylistRefusesListedPasswords", "TestPasswordDenylistRejectsMalformedFile", "TestPasswordDenylistFailsClosed"]
CLI_NAMES = CLI_PARENTS + [CLI_PARENTS[0] + "/with_list", CLI_PARENTS[0] + "/without_list"]
WEB_PARENTS = ["TestLeaveConfirmationCorrectionHTTP", "TestTermsAcceptanceRetryPreservesSafeNext", "TestTermsAcceptanceStaleVersionPreservesState", "TestTermsAcceptanceRetryRejectsExternalNext", "TestTermsPagesCatalogue", "TestLeaveCataloguePreviewAndControls", "TestLeaveConfirmationCatalogueStates", "TestTermsRulesLeaveCatalogueEscapesMessages"]
WEB_NAMES = WEB_PARENTS + [
    "TestLeaveConfirmationCatalogueStates/fresh",
    "TestLeaveConfirmationCatalogueStates/unchecked_refusal",
    "TestLeaveConfirmationCatalogueStates/unrelated_refusal_keeps_explicit_confirmation_semantics",
    "TestTermsRulesLeaveCatalogueEscapesMessages/terms",
    "TestTermsRulesLeaveCatalogueEscapesMessages/admin_terms",
    "TestTermsRulesLeaveCatalogueEscapesMessages/rules",
    "TestTermsRulesLeaveCatalogueEscapesMessages/leave",
]
MODULE = "github.com/djshellshoxxx/circula"
GLOBAL_SECONDS = 3000  # 50 minutes; the 60-minute job retains upload time.


def utc():
    return datetime.datetime.now(datetime.timezone.utc).isoformat()


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def object_hash(kind, data):
    return hashlib.sha1(kind.encode() + b" " + str(len(data)).encode() + b"\0" + data).hexdigest()


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def parse_build_info_path(text, role, package):
    packages = {"cli": MODULE + "/cmd/circula", "web": MODULE + "/internal/web"}
    require(role in packages and package == packages[role], "Unexpected build-info package role")
    expected = package if role == "cli" else package + ".test"
    paths = []
    for line in text.splitlines():
        fields = line.split("\t")
        if len(fields) >= 2 and fields[0] == "" and fields[1] == "path":
            require(len(fields) == 3, role + " malformed build-info path field")
            paths.append(fields[2])
    require(paths == [expected], role + " exact build-info path mismatch")
    return paths[0]


class Qualification:
    def __init__(self, args):
        self.source = args.source.resolve()
        self.payload = args.payload.resolve()
        self.output = args.output.resolve()
        require(not self.output.exists(), "Output directory must be fresh; no evidence overwrite")
        require(self.source not in self.output.parents and self.output != self.source, "Output must be outside source")
        require(self.payload not in self.output.parents and self.output != self.payload, "Output must be outside payload")
        require(self.source not in self.payload.parents and self.payload != self.source, "Payload must be outside source")
        self.output.mkdir(parents=True)
        self.work = self.output / "private"
        require(self.work not in self.source.parents and self.work != self.source, "Source must be outside private work")
        require(self.work not in self.payload.parents and self.work != self.payload, "Payload must be outside private work")
        self.work.mkdir(mode=0o700)
        self.work.chmod(0o700)
        work_stat = self.work.stat()
        self.work_identity = (work_stat.st_dev, work_stat.st_ino)
        self.tmp = self.work / "tmp"
        self.tmp.mkdir(mode=0o700)
        self.index = self.work / "source.index"
        self.started = time.monotonic()
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        self.inherited_child_marker = os.environ.get("CIRCULA_TEST_DENYLIST_FAILS_CLOSED_PATH", "")
        self.env.pop("CIRCULA_TEST_DENYLIST_FAILS_CLOSED_PATH", None)
        self.original_home = os.environ.get("HOME")
        self.env.update(TMPDIR=str(self.tmp), TMP=str(self.tmp), TEMP=str(self.tmp), GOTMPDIR=str(self.tmp),
                        GOTOOLCHAIN="local", GOMAXPROCS="1", GOMEMLIMIT="256MiB", GOGC="10", GOFLAGS="", GOENV="off", GOWORK="off", CGO_ENABLED="1")
        # Use setup-go's existing module/build caches; never repurpose HOME.
        self.git_env = dict(self.env, GIT_DIR=str(self.source / ".git"), GIT_WORK_TREE=str(self.source), GIT_OPTIONAL_LOCKS="0")
        self.private_env = dict(self.git_env, GIT_INDEX_FILE=str(self.index))
        self.go = shutil.which("go", path=self.env.get("PATH"))
        self.summary = {
            "schema_version": 1, "started_utc": utc(), "status": "running", "source": str(self.source),
            "claim": "fa33aa7f0dd6f9ccb8d4d2a3abbeb0c266664103", "released_confirmation_parent": "aedeb68c",
            "expected_head": HEAD, "expected_tree": TREE, "commands": [], "results": {}, "binaries": {},
            "environment": {k: self.env.get(k) for k in ["HOME", "TMPDIR", "GOTMPDIR", "GOTOOLCHAIN", "GOMAXPROCS", "GOMEMLIMIT", "GOGC", "GOFLAGS", "GOENV", "GOWORK", "CGO_ENABLED", "GOCACHE", "GOMODCACHE", "GOPROXY", "GOSUMDB"]},
            "inherited_child_marker_nonempty": bool(self.inherited_child_marker),
            "runtime_removed_environment": ["all GIT_* selectors", "CIRCULA_TEST_DENYLIST_FAILS_CLOSED_PATH"],
            "budget_seconds": GLOBAL_SECONDS, "scope": "No native qualification completed yet. Actual stages and named results are recorded as they complete.",
        }
        self.save()

    def save(self):
        p = self.output / "summary.json"
        tmp = self.output / "summary.json.tmp"
        tmp.write_text(json.dumps(self.summary, indent=2) + "\n")
        tmp.replace(p)

    @staticmethod
    def group_exists(pgid):
        try:
            os.killpg(pgid, 0)
            return True
        except ProcessLookupError:
            return False
        except PermissionError:
            return True

    def cleanup_group(self, process, receipt):
        # Inspect and signal only this Popen's start_new_session process group.
        pgid = process.pid
        if self.group_exists(pgid):
            receipt["cleanup_signals"].append("TERM")
            try:
                os.killpg(pgid, signal.SIGTERM)
            except ProcessLookupError:
                pass
            deadline = time.monotonic() + 5
            while time.monotonic() < deadline:
                process.poll()
                if not self.group_exists(pgid):
                    break
                time.sleep(0.1)
        if self.group_exists(pgid):
            receipt["cleanup_signals"].append("KILL")
            try:
                os.killpg(pgid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            deadline = time.monotonic() + 5
            while time.monotonic() < deadline:
                process.poll()
                if not self.group_exists(pgid):
                    break
                time.sleep(0.1)
        process.poll()
        receipt["owned_process_group_absent"] = not self.group_exists(pgid)

    def run(self, label, argv, seconds, env=None, jsonl=False, cwd=None):
        remaining = GLOBAL_SECONDS - (time.monotonic() - self.started)
        require(remaining > 15, "Global execution deadline reached before " + label)
        timeout = min(seconds, remaining - 10)
        stdout = self.output / (label + (".jsonl" if jsonl else ".stdout.log"))
        stderr = self.output / (label + ".stderr.log")
        receipt_path = self.output / (label + ".receipt.json")
        require(not receipt_path.exists(), "No retries/overwriting command receipt: " + label)
        receipt = {"label": label, "argv": list(map(str, argv)), "cwd": str(cwd or self.source), "started_utc": utc(),
                   "timeout_seconds": timeout, "stdout": stdout.name, "stderr": stderr.name,
                   "environment_kind": "private-index" if env is self.private_env else "compile/source-git" if env is self.git_env else "runtime/git-cleared",
                   "cleanup_signals": [], "exit_code": None, "timed_out": False, "owned_process_group_absent": None}
        receipt_path.write_text(json.dumps(receipt, indent=2) + "\n")
        started = time.monotonic()
        process = None
        try:
            with stdout.open("wb") as out, stderr.open("wb") as err:
                process = subprocess.Popen(receipt["argv"], cwd=cwd or self.source, env=env or self.env,
                                           stdout=out, stderr=err, start_new_session=True)
                receipt["pid"] = receipt["owned_pgid"] = process.pid
                try:
                    process.wait(timeout=timeout)
                except subprocess.TimeoutExpired:
                    receipt["timed_out"] = True
                finally:
                    self.cleanup_group(process, receipt)
                receipt["exit_code"] = process.poll()
        except BaseException as exc:
            receipt["exception"] = repr(exc)
            if process is not None:
                self.cleanup_group(process, receipt)
                receipt["exit_code"] = process.poll()
            raise
        finally:
            receipt.update(finished_utc=utc(), duration_seconds=round(time.monotonic() - started, 3))
            for name, p in [("stdout", stdout), ("stderr", stderr)]:
                if p.exists():
                    receipt[name + "_sha256"] = sha256(p.read_bytes())
                    receipt[name + "_bytes"] = p.stat().st_size
            receipt_path.write_text(json.dumps(receipt, indent=2) + "\n")
            self.summary["commands"].append(receipt)
            self.save()
        require(not receipt["timed_out"], label + " timed out; preserved receipt/logs")
        require(receipt["exit_code"] == 0, label + " failed; preserved receipt/logs")
        require(receipt["owned_process_group_absent"], label + " left owned process-group members")
        return stdout.read_text(errors="replace")

    def git(self, label, *args, private=False):
        return self.run(label, ["git", *args], 10, self.private_env if private else self.git_env)

    def inventory(self):
        entries, tree = {}, {}
        for directory, dirs, files in os.walk(self.source, followlinks=False):
            dirs[:] = sorted(d for d in dirs if not (Path(directory) == self.source and d == ".git"))
            linked_dirs = [d for d in dirs if (Path(directory) / d).is_symlink()]
            dirs[:] = [d for d in dirs if d not in linked_dirs]
            for name in sorted(files + linked_dirs):
                p = Path(directory) / name
                rel = p.relative_to(self.source).as_posix()
                data = os.readlink(p).encode() if p.is_symlink() else p.read_bytes()
                mode = "120000" if p.is_symlink() else "100755" if p.stat().st_mode & 0o111 else "100644"
                entries[rel] = {"mode": mode, "blob": object_hash("blob", data), "bytes": len(data), "sha256": sha256(data)}
                node = tree
                parts = rel.split("/")
                for part in parts[:-1]:
                    node = node.setdefault(part, {})
                node[parts[-1]] = (mode, entries[rel]["blob"])
        def tree_hash(node):
            data = b""
            for name, value in sorted(node.items(), key=lambda item: item[0] + ("/" if isinstance(item[1], dict) else "")):
                mode, digest = ("40000", tree_hash(value)) if isinstance(value, dict) else value
                data += mode.encode() + b" " + name.encode() + b"\0" + bytes.fromhex(digest)
            return object_hash("tree", data)
        metadata = {}
        for name in ["HEAD", "config", "index"]:
            p = self.source / ".git" / name
            require(p.is_file(), "Expected real source .git/" + name)
            metadata[name] = {"sha256": sha256(p.read_bytes()), "bytes": p.stat().st_size, "mode": oct(stat.S_IMODE(p.stat().st_mode))}
        return {"source_tree": tree_hash(tree), "entries": entries, "git_metadata": metadata,
                "go_mod_sha256": sha256((self.source / "go.mod").read_bytes()), "go_sum_sha256": sha256((self.source / "go.sum").read_bytes())}

    def write_inventory(self, name, value):
        lightweight = {k: v for k, v in value.items() if k != "entries"}
        lightweight["source_file_count"] = len(value["entries"])
        lightweight["all_entries_manifest_sha256"] = sha256(json.dumps(value["entries"], sort_keys=True, separators=(",", ":")).encode())
        if hasattr(self, "frozen_paths"):
            lightweight["frozen_ten_paths"] = {p: value["entries"].get(p) for p in self.frozen_paths}
        (self.output / (name + ".json")).write_text(json.dumps(lightweight, indent=2) + "\n")

    def require_prepared(self, stage):
        require(self.inventory() == self.prepared_inventory, "Prepared source changed at " + stage)

    def build_info(self, label, binary, package):
        text = self.run(label + "-build-info", [self.go, "version", "-m", binary], 30)
        build_path = parse_build_info_path(text, label, package)
        expected = ["go1.26.11", "-race=true", "CGO_ENABLED=1", "GOOS=darwin", "GOARCH=amd64", "vcs=git", "vcs.revision=" + HEAD, "vcs.modified=true"]
        require(all(item in text for item in expected), label + " binary build-info mismatch")
        self.summary["binaries"][label] = {"path": str(binary), "bytes": binary.stat().st_size, "sha256": sha256(binary.read_bytes()),
                                            "build_info_path": build_path,
                                            "vcs_revision": HEAD, "vcs_modified": True, "source_tree": TREE, "goos": "darwin", "goarch": "amd64", "race": True, "cgo_enabled": True}
        self.save()

    def audit_tests(self, label, package, expected):
        stdout = self.output / (label + ".jsonl")
        stderr = self.output / (label + ".stderr.log")
        events = [json.loads(line) for line in stdout.read_text().splitlines()]
        ran = [e["Test"] for e in events if e.get("Action") == "run" and "Test" in e]
        passed = [e["Test"] for e in events if e.get("Action") == "pass" and "Test" in e]
        failed = [e.get("Test", "<package>") for e in events if e.get("Action") == "fail"]
        skipped = [e.get("Test", "<package>") for e in events if e.get("Action") == "skip"]
        package_events = [e["Action"] for e in events if "Test" not in e and e.get("Action") != "output"]
        race_warnings = any(marker in stdout.read_text() + stderr.read_text() for marker in ["WARNING: DATA RACE", "race detected during execution of test"])
        result = {"expected": expected, "run": ran, "pass": passed, "fail": failed, "skip": skipped, "race_warnings": race_warnings,
                  "framing": {"events": len(events), "package_events": package_events, "all_packages_correct": all(e.get("Package") == package for e in events),
                              "named_run_counts": dict(collections.Counter(ran)), "named_pass_counts": dict(collections.Counter(passed))}}
        self.summary["results"][label] = result
        self.save()
        require(collections.Counter(ran) == collections.Counter(expected), label + " exact run-name framing mismatch")
        require(collections.Counter(passed) == collections.Counter(expected), label + " exact pass-name framing mismatch")
        require(not failed and not skipped and not race_warnings, label + " failure, skip or race warning")
        require(package_events == ["start", "pass"] and result["framing"]["all_packages_correct"], label + " package framing mismatch")

    def execute(self):
        require(not self.inherited_child_marker, "Unexpected inherited CIRCULA_TEST_DENYLIST_FAILS_CLOSED_PATH; rejected before source snapshots")
        require(platform.system() == "Darwin" and platform.machine() == "x86_64", "Real native Darwin/x86_64 runner required")
        require(self.go is not None, "Go executable missing")
        require(self.env.get("HOME") == self.original_home, "Inherited HOME changed")
        require(not any(k.startswith("GIT_") for k in self.env), "Runtime Git selectors were not cleared")
        require("CIRCULA_TEST_DENYLIST_FAILS_CLOSED_PATH" not in self.env, "Inherited fail-closed child marker not cleared")
        patch = self.payload / "complete-main-code.patch"
        manifest_path = self.payload / "implementation.json"
        require(patch.stat().st_size == 31483 and sha256(patch.read_bytes()) == PATCH_SHA, "Immutable complete patch mismatch")
        require(sha256(manifest_path.read_bytes()) == MANIFEST_SHA, "Immutable implementation manifest mismatch")
        manifest = json.loads(manifest_path.read_text())
        self.frozen_paths = sorted(manifest["whole_ten_path_prepared_entries"])
        require(manifest["whole_ten_path_prepared_tree"] == TREE, "Manifest tree mismatch")
        self.source_checks_started = True
        require(self.git("baseline-head", "rev-parse", "HEAD").strip() == HEAD, "Pinned source HEAD mismatch")
        require(self.git("baseline-head-tree", "rev-parse", "HEAD^{tree}").strip() == BASE_TREE, "Pinned source tree mismatch")
        require(not self.git("baseline-status", "status", "--porcelain=v1", "--untracked-files=all").strip(), "Source checkout is not clean")
        baseline = self.inventory()
        self.write_inventory("source-baseline", baseline)
        require(baseline["source_tree"] == BASE_TREE, "Complete clean source inventory mismatch")
        self.git("private-index-read-tree", "read-tree", HEAD, private=True)
        self.git("private-index-apply-check", "apply", "--cached", "--check", str(patch), private=True)
        self.git("private-index-apply", "apply", "--cached", str(patch), private=True)
        require(self.git("private-index-write-tree", "write-tree", private=True).strip() == TREE, "Private prepared tree mismatch")
        require(self.inventory() == baseline, "Whole clean source or real HEAD/config/index changed during cached proof")
        self.git("worktree-apply-check", "apply", "--check", str(patch))
        self.git("worktree-apply", "apply", str(patch))
        prepared = self.inventory()
        self.prepared_inventory = prepared
        self.write_inventory("source-before", prepared)
        self.summary["baseline_git_metadata"] = baseline["git_metadata"]
        self.summary["prepared_binding"] = {k: prepared[k] for k in ["source_tree", "git_metadata", "go_mod_sha256", "go_sum_sha256"]}
        require(prepared["git_metadata"] == baseline["git_metadata"], "Real HEAD/config/index changed during private-index preparation")
        require(prepared["source_tree"] == TREE, "Whole prepared source tree mismatch")
        actual_delta = {p for p in set(baseline["entries"]) | set(prepared["entries"]) if baseline["entries"].get(p) != prepared["entries"].get(p)}
        require(actual_delta == set(manifest["whole_ten_path_prepared_entries"]), "Prepared delta is not exactly the ten frozen paths")
        for path, expected in manifest["whole_ten_path_prepared_entries"].items():
            require(prepared["entries"][path] == expected, "Frozen path hash/mode mismatch: " + path)
        version = self.run("sdk-version", [self.go, "version"], 30).strip()
        require(version == "go version go1.26.11 darwin/amd64", "SDK version/native target mismatch")
        goenv = json.loads(self.run("go-env", [self.go, "env", "-json", "GOMOD", "GOVERSION", "GOHOSTOS", "GOHOSTARCH", "GOOS", "GOARCH", "CGO_ENABLED", "GOTOOLCHAIN", "GOWORK", "GOCACHE", "GOMODCACHE", "GOPROXY", "GOSUMDB", "CC"], 30))
        require(goenv["GOMOD"] == str(self.source / "go.mod"), "Wrong exact-checkout GOMOD")
        require(all(goenv[k] == v for k, v in {"GOVERSION": "go1.26.11", "GOHOSTOS": "darwin", "GOHOSTARCH": "amd64", "GOOS": "darwin", "GOARCH": "amd64", "CGO_ENABLED": "1", "GOTOOLCHAIN": "local", "GOWORK": "off"}.items()), "Go native/race/workspace environment mismatch")
        for key in ["GOCACHE", "GOMODCACHE"]:
            cache = Path(goenv[key]).resolve()
            require(not any(base == cache or base in cache.parents for base in [self.source, self.payload]), key + " overlaps source/payload")
        self.summary.update(go_env=goenv, sdk={"path": self.go, "sha256": sha256(Path(self.go).read_bytes()), "version": version},
                            platform={"system": platform.system(), "machine": platform.machine(), "release": platform.release()},
                            disk_free_before=shutil.disk_usage(self.output).free)
        self.save()
        # Go's normal checksums/proxy settings are preserved. No go.mod/sum edits.
        self.run("module-download", [self.go, "mod", "download"], 300)
        self.run("module-verify", [self.go, "mod", "verify"], 120)
        self.require_prepared("after module preparation")
        for label, path, parents, names in [("cli", "cmd/circula", CLI_PARENTS, CLI_NAMES), ("web", "internal/web", WEB_PARENTS, WEB_NAMES)]:
            self.require_prepared("before " + label + " compile")
            binary = self.work / (label + "-race.test")
            self.run(label + "-compile", [self.go, "test", "-c", "-race", "-buildvcs=true", "-p=1", "-o", binary, "./" + path], 900, self.git_env)
            self.require_prepared("after " + label + " compile, before runtime")
            self.build_info(label, binary, MODULE + "/" + path)
            pattern = "^(" + "|".join(parents) + ")$"
            try:
                self.run(label + "-tests", [self.go, "tool", "test2json", "-t", "-p", MODULE + "/" + path, binary,
                                            "-test.v=test2json", "-test.run=" + pattern, "-test.timeout=4m", "-test.count=1"], 300, jsonl=True)
            finally:
                # Preserve actual names/framing even when the test process fails.
                if (self.output / (label + "-tests.jsonl")).exists():
                    self.audit_tests(label + "-tests", MODULE + "/" + path, names)
        self.summary["status"] = "passed"

    def finish(self):
        try:
            if getattr(self, "source_checks_started", False):
                after = self.inventory()
                self.write_inventory("source-after", after)
                if hasattr(self, "prepared_inventory"):
                    before = self.prepared_inventory
                    self.summary["prepared_source_unchanged"] = before == after
                    require(before == after and after["source_tree"] == TREE, "Prepared EA9 source/HEAD/config/index/go.mod/sum changed")
                else:
                    self.summary["prepared_source_unchanged"] = None
                self.summary["final_head"] = self.git("final-head", "rev-parse", "HEAD").strip()
                require(self.summary["final_head"] == HEAD, "Final HEAD mismatch")
            else:
                self.summary["prepared_source_unchanged"] = None
                self.summary["source_snapshots_not_started"] = True
        except BaseException as exc:
            self.summary["status"] = "failed"
            self.summary["final_integrity_error"] = repr(exc)
        try:
            require(self.work == self.output / "private" and not self.work.is_symlink(), "Private cleanup path guard failed")
            require(self.work not in self.source.parents and self.work != self.source, "Source overlaps cleanup subtree")
            require(self.work not in self.payload.parents and self.work != self.payload, "Payload overlaps cleanup subtree")
            work_stat = self.work.stat()
            require((work_stat.st_dev, work_stat.st_ino) == self.work_identity, "Private cleanup identity changed")
            require(stat.S_IMODE(work_stat.st_mode) == 0o700, "Private cleanup mode changed")
            require(all("pid" not in r or r["owned_process_group_absent"] is True for r in self.summary["commands"]), "Owned process-group absence not confirmed; private subtree preserved")
            shutil.rmtree(self.work)
            self.summary["private_tmp_removed"] = not self.work.exists()
            require(self.summary["private_tmp_removed"], "Private subtree still exists after cleanup")
        except BaseException as exc:
            self.summary["private_tmp_removed"] = False
            self.summary["private_cleanup_error"] = repr(exc)
            self.summary["status"] = "failed"
        completed = [r["label"] for r in self.summary["commands"] if r["exit_code"] == 0 and not r["timed_out"]]
        self.summary.update(finished_utc=utc(), duration_seconds=round(time.monotonic() - self.started, 3), completed_stages=completed,
                            scope="Actual completed stages only: " + ", ".join(completed) + ". Complete cmd/circula and internal/web race packages are compiled only if their compile stages passed. Only the three denylist parents (five names) and eight confirmation parents (fifteen names) may execute. No full suite, native production main execution, browser, npm/global setup, or held SEC-026 signal/purge/recovery qualification.")
        self.summary["evidence_files"] = {p.name: {"bytes": p.stat().st_size, "sha256": sha256(p.read_bytes())} for p in sorted(self.output.iterdir()) if p.is_file() and p.name != "summary.json"}
        self.save()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument("--payload", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    qa = Qualification(args)
    try:
        qa.execute()
    except BaseException as exc:
        qa.summary["status"] = "failed"
        qa.summary["error"] = repr(exc)
        print(str(exc), file=sys.stderr)
    finally:
        qa.finish()
    return 0 if qa.summary["status"] == "passed" else 1


if __name__ == "__main__":
    sys.exit(main())
