#!/usr/bin/env python3
"""Serial native RED -> GREEN qualification with in-process Go HTTP fixtures."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import signal
import stat
import subprocess
import sys
import tempfile
import time


HEAD = "15733e653554c9d189a1055d4699c44a05ab1b01"
MAIN = "b0ab3d2a7c74dd771083ae2f57dffbf47e959028"
PREPARED = "ebb6efd520d43aa0224870eb000a921f0b7c6974"
RED_TREE = "92f28b851f1db9d6f4b8e1c38fc251ec7105bd69"
GREEN_TREE = "f1eed0594aae933660876dd8f1b7d1182169a5a4"
PACKAGE = "github.com/djshellshoxxx/circula/internal/web"
TEST = "TestZeroAvailableCreditHTTP"
MARKER = "zero available credit lacks visible wording"
TEST_SHA256 = "198f31ba51509e8b818a57b905d27d0682fd78eca74b788f0a029eb7d32714ed"
DENYLIST_MARKER = "CIRCULA_TEST_DENYLIST_FAILS_CLOSED_PATH"
SUBTESTS = [
    "fresh-level-balance", "positive-balance", "negative-balance-with-credit",
    "one-minor-unit-remaining", "posted-to-limit", "all-credit-reserved",
    "posted-and-reserved-to-limit", "reservation-with-credit-remaining",
    "negative-available-after-limit-reduction",
]
RED_FAILS = ["posted-to-limit", "all-credit-reserved", "posted-and-reserved-to-limit"]
RUN_PATTERN = "^" + TEST + "$"


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def write_json(path, value):
    path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n")


class NativeCheck:
    def __init__(self, source, qa, out, runtime):
        self.source, self.qa, self.out, self.runtime = source, qa, out, runtime
        self.commands = []
        self.stage = "initial"
        self.current = None
        self.private_test_label = None
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        require(DENYLIST_MARKER not in os.environ, "denylist test marker must not be preset")
        self.env.pop(DENYLIST_MARKER, None)
        require(not self.env.get("GOFLAGS", "").strip(), "unexpected ambient GOFLAGS")
        # HOME and Go's default caches/checksum database are intentionally inherited.
        self.env.update({
            "GOWORK": "off", "GOTOOLCHAIN": "local", "GIT_OPTIONAL_LOCKS": "0",
            "GIT_TERMINAL_PROMPT": "0", "GOMAXPROCS": "2", "GOMEMLIMIT": "768MiB",
            "TMPDIR": str(runtime / "tmp"),
        })
        (runtime / "tmp").mkdir(mode=0o700)
        self.summary = {
            "schema": 1, "success": False, "source": str(source),
            "native_os": {"system": platform.system(), "release": platform.release(),
                          "machine": platform.machine(), "platform": platform.platform()},
            "git_selectors_removed": sorted(k for k in os.environ if k.startswith("GIT_")),
            "home_preserved": self.env.get("HOME") == os.environ.get("HOME"),
            "denylist_test_marker_absent": DENYLIST_MARKER not in self.env,
            "test_name": TEST, "test_pattern": RUN_PATTERN, "package": PACKAGE,
            "expected_subtests": SUBTESTS, "expected_red_fail_subtests": RED_FAILS,
            "red_assertion_marker": MARKER, "commands": self.commands,
        }

    def flush(self):
        write_json(self.out / "PUBLIC-native-summary.json", self.summary)

    def stop_group(self, process):
        pid = process.pid
        def present():
            # Reap our group leader even when this follows a timeout/signal.
            process.poll()
            try:
                os.killpg(pid, 0)
                return True
            except ProcessLookupError:
                return False
        if not present():
            return {"term": False, "kill": False, "absent": True}
        os.killpg(pid, signal.SIGTERM)
        until = time.monotonic() + 5
        while present() and time.monotonic() < until:
            time.sleep(0.05)
        killed = present()
        if killed:
            os.killpg(pid, signal.SIGKILL)
            until = time.monotonic() + 5
            while present() and time.monotonic() < until:
                time.sleep(0.05)
        return {"term": True, "kill": killed, "absent": not present()}

    def run(self, label, argv, timeout=60, cwd=None, env_extra=None, allowed=(0,)):
        require(re.fullmatch(r"[a-z0-9-]+", label) is not None, "invalid command label")
        private_capture = label.endswith("-test")
        capture_root = self.runtime if private_capture else self.out
        prefix = "PRIVATE-" if private_capture else "PUBLIC-"
        stdout = capture_root / (prefix + label + "-stdout.log")
        stderr = capture_root / (prefix + label + "-stderr.log")
        env = dict(self.env)
        env.update(env_extra or {})
        started = time.monotonic()
        record = {"label": label, "stage": self.stage, "argv": list(argv),
                  "cwd": str(cwd or self.source), "timeout_seconds": timeout,
                  "capture_classification": "private-unvalidated-focused-test" if private_capture else "public-command-output"}
        if not private_capture:
            record.update(stdout=stdout.name, stderr=stderr.name)
        self.commands.append(record)
        self.flush()
        process = None
        interrupted = None
        try:
            with stdout.open("xb") as outf, stderr.open("xb") as errf:
                process = subprocess.Popen(argv, cwd=cwd or self.source, env=env,
                                           stdin=subprocess.DEVNULL, stdout=outf, stderr=errf,
                                           start_new_session=True)
                self.current = process
                record["process_group"] = process.pid
                try:
                    process.wait(timeout=timeout)
                except subprocess.TimeoutExpired:
                    record["timed_out"] = True
                except BaseException as exc:
                    interrupted = exc
                finally:
                    record["cleanup"] = self.stop_group(process)
                    process.wait(timeout=10)
                    record["exit"] = process.returncode
                    self.current = None
        finally:
            if process is not None and "cleanup" not in record:
                record["cleanup"] = self.stop_group(process)
                process.wait(timeout=10)
                record["exit"] = process.returncode
                self.current = None
            record["elapsed_seconds"] = round(time.monotonic() - started, 3)
            for stream, path in (("stdout", stdout), ("stderr", stderr)):
                if path.exists():
                    data = path.read_bytes()
                    record[stream + "_bytes"] = len(data)
                    record[stream + "_sha256"] = digest(data)
            self.flush()
        if interrupted is not None:
            raise interrupted
        require(process is not None, "failed to create " + label)
        require(record["cleanup"]["absent"], "process group survived " + label)
        require(not record.get("timed_out"), "command timed out: " + label)
        require(record["exit"] in allowed, "unexpected exit for " + label + ": " + str(record["exit"]))
        return stdout.read_bytes(), stderr.read_bytes(), record["exit"]

    def git(self, label, *args, env_extra=None):
        output, _, _ = self.run(label, ["git", "-C", str(self.source), *args],
                                env_extra=env_extra)
        return output.decode("utf-8", "strict").strip()

    def git_metadata(self):
        gitdir = self.source / ".git"
        require(gitdir.is_dir() and not gitdir.is_symlink(), "checkout must have its own real .git directory")
        result = {}
        for name in ("HEAD", "index", "config"):
            path = gitdir / name
            require(path.is_file() and not path.is_symlink(), "missing ordinary Git metadata: " + name)
            data = path.read_bytes()
            result[name] = {"bytes": len(data), "sha256": digest(data)}
        return result

    def snapshot(self, label, expected_tree):
        self.stage = label
        head = self.git(label + "-head", "rev-parse", "HEAD")
        require(head == HEAD, "unexpected HEAD at " + label)
        require(self.git(label + "-head-tree", "rev-parse", "HEAD^{tree}") == MAIN,
                "unexpected committed main tree")
        index = self.runtime / (label + ".index")
        index_env = {"GIT_INDEX_FILE": str(index)}
        self.git(label + "-read-tree", "read-tree", HEAD, env_extra=index_env)
        self.git(label + "-stage-tree", "add", "-A", "--", ".", env_extra=index_env)
        actual_tree = self.git(label + "-write-tree", "write-tree", env_extra=index_env)
        require(actual_tree == expected_tree, "unexpected complete source tree at " + label)
        status = self.git(label + "-status", "status", "--porcelain=v1", "--untracked-files=all")
        files = {}
        for parent, dirs, names in os.walk(self.source, followlinks=False):
            if Path(parent) == self.source:
                dirs[:] = sorted(d for d in dirs if d != ".git")
            else:
                dirs.sort()
            for name in sorted(names + [d for d in dirs if (Path(parent) / d).is_symlink()]):
                path = Path(parent) / name
                relative = path.relative_to(self.source).as_posix()
                mode = path.lstat().st_mode
                if stat.S_ISLNK(mode):
                    value = os.readlink(path).encode()
                    kind = "symlink"
                else:
                    require(stat.S_ISREG(mode), "unsupported source entry: " + relative)
                    value = path.read_bytes()
                    kind = "file"
                files[relative] = {"kind": kind, "mode": stat.S_IMODE(mode),
                                   "bytes": len(value), "sha256": digest(value)}
        metadata = self.git_metadata()
        require(metadata == self.initial_metadata, "real Git index/config/HEAD changed")
        result = {"label": label, "head": head, "tree": actual_tree, "status": status,
                  "git_metadata": metadata, "files": files}
        write_json(self.out / ("PUBLIC-source-" + label + ".json"), result)
        return result

    def compose(self, stage):
        self.stage = "compose-" + stage
        proof = self.out / ("PUBLIC-compose-" + stage + ".json")
        self.run("compose-" + stage, [sys.executable, str(self.qa / "compose.py"),
                                     "--source", str(self.source), "--stage", stage,
                                     "--out", str(proof)], timeout=120)
        require(proof.is_file(), "compose did not produce proof")
        json.loads(proof.read_text())

    def compile(self, label, race=False):
        binary = self.runtime / ("race.test" if race else "normal.test")
        binary.unlink(missing_ok=True)
        command = ["go", "test", "-c", "-buildvcs=true", "-p", "1"]
        if race:
            command.append("-race")
        command.extend(["-o", str(binary), "./internal/web"])
        self.run(label + "-compile", command, timeout=900)
        require(binary.is_file() and os.access(binary, os.X_OK), "test binary missing")
        raw, _, _ = self.run(label + "-build-info", ["go", "version", "-m", str(binary)])
        text = raw.decode("utf-8", "strict")
        fields = [line.strip().split("\t") for line in text.splitlines()]
        require(any(parts == ["path", PACKAGE + ".test"] for parts in fields), "test binary package path mismatch")
        for value in ("go1.26.11", "GOOS=linux", "vcs.revision=" + HEAD, "vcs.modified=true"):
            require(value in text, "missing build provenance: " + value)
        require(("-race=true" in text) == race, "unexpected race build mode")
        self.summary.setdefault("binaries", {})[label] = {
            "sha256": digest(binary.read_bytes()), "bytes": binary.stat().st_size,
            "package_path": PACKAGE + ".test", "race": race, "vcs_modified": True,
        }
        self.flush()
        return binary

    def test(self, label, binary, red=False, race=False):
        self.stage = label
        self.private_test_label = label
        timeout = "5m" if race else "3m"
        raw, stderr, status = self.run(label, [
            "go", "tool", "test2json", "-t", "-p", PACKAGE, str(binary),
            "-test.v=test2json", "-test.run=" + RUN_PATTERN,
            "-test.count=1", "-test.timeout=" + timeout,
        ], timeout=340 if race else 220, cwd=self.source / "internal/web", allowed=(1,) if red else (0,))
        require(not stderr.strip(), "unexpected test2json stderr")
        events = []
        for line in raw.splitlines():
            require(bool(line.strip()), "blank test2json framing line")
            event = json.loads(line)
            require(isinstance(event, dict) and event.get("Package") == PACKAGE, "invalid test2json package framing")
            events.append(event)
        require(events, "empty test2json stream")
        names = [TEST] + [TEST + "/" + sub for sub in SUBTESTS]
        named_runs = [e.get("Test") for e in events if e.get("Action") == "run"]
        require(named_runs == names, "test did not run exactly the ordered expected cases")
        finals = [e for e in events if e.get("Test") and e.get("Action") in ("pass", "fail", "skip")]
        require(len(finals) == len(names) and {e["Test"] for e in finals} == set(names),
                "missing, duplicate, skipped, or extra named test results")
        failing = {TEST + "/" + sub for sub in RED_FAILS} | {TEST} if red else set()
        for event in finals:
            require(event["Action"] == ("fail" if event["Test"] in failing else "pass"),
                    "unexpected named test outcome: " + event["Test"])
        package_finals = [e for e in events if not e.get("Test") and e.get("Action") in ("pass", "fail", "skip")]
        require(len(package_finals) == 1 and package_finals[0]["Action"] == ("fail" if red else "pass"),
                "unexpected package final outcome")
        all_output = "".join(e.get("Output", "") for e in events)
        require(re.search(r"(?im)panic:|fatal error:|WARNING: DATA RACE|no tests to run|build failed|testing: warning", all_output) is None,
                "runtime failure or incomplete-test marker")
        if red:
            for sub in RED_FAILS:
                output = "".join(e.get("Output", "") for e in events if e.get("Test") == TEST + "/" + sub)
                require(output.count(MARKER) == 1, "RED failure lacks its unique expected assertion: " + sub)
                assertion_lines = [line for line in output.splitlines() if re.search(r"\.go:\d+: ", line)]
                require(len(assertion_lines) == 1 and MARKER in assertion_lines[0],
                        "RED contains an unrelated fixture/assertion failure: " + sub)
            require(all_output.count(MARKER) == len(RED_FAILS), "unexpected RED assertion count")
        else:
            require(MARKER not in all_output, "GREEN contains RED assertion marker")
        # Fixture errors can contain rendered forms and hidden CSRF values.
        # Only an entirely validated, frozen focused-test stream is public.
        (self.out / ("PUBLIC-" + label + ".jsonl")).write_bytes(raw)
        receipt = {"exit": status, "run_count": len(named_runs), "named_results": finals,
                   "package_result": package_finals[0], "assertion_red_verified": red,
                   "stdout_sha256": digest(raw), "stderr_sha256": digest(stderr)}
        write_json(self.out / ("PUBLIC-" + label + "-results.json"), receipt)
        self.summary.setdefault("tests", {})[label] = receipt
        self.commands[-1]["capture_classification"] = "validated-focused-test-jsonl-published"
        self.private_test_label = None
        self.flush()

    def execute(self):
        require(platform.system() == "Linux", "native Linux required")
        manifest_path = self.qa / "source-manifest.json"
        manifest = json.loads(manifest_path.read_text())
        self.summary["source_manifest_sha256"] = digest(manifest_path.read_bytes())
        expected = {"head": HEAD, "main_tree": MAIN, "prepared_tree": PREPARED,
                    "red_tree": RED_TREE, "green_tree": GREEN_TREE,
                    "package": PACKAGE, "test_name": TEST, "subtests": SUBTESTS,
                    "red_fail_subtests": RED_FAILS, "red_assertion_marker": MARKER,
                    "test_path": "internal/web/zero_available_credit_test.go", "test_sha256": TEST_SHA256}
        for key, value in expected.items():
            require(manifest.get(key) == value, "manifest contract mismatch: " + key)
        for key in ("red_tree", "green_tree"):
            require(isinstance(manifest.get(key), str) and re.fullmatch(r"[0-9a-f]{40}", manifest[key]),
                    "missing expected tree: " + key)
        require(manifest["red_tree"] != manifest["green_tree"], "RED and GREEN trees must differ")
        self.initial_metadata = self.git_metadata()
        self.snapshot("main", MAIN)
        go_raw, _, _ = self.run("go-version", ["go", "version"])
        require(go_raw.decode().strip().split()[2] == "go1.26.11", "unexpected Go SDK")
        env_raw, _, _ = self.run("go-env", ["go", "env", "-json", "GOVERSION", "GOOS", "GOARCH", "GOHOSTOS",
                                                      "GOHOSTARCH", "CGO_ENABLED", "GOMOD", "GOWORK", "GOFLAGS",
                                                      "GOTOOLCHAIN", "GOSUMDB", "GOCACHE", "GOMODCACHE"])
        go_env = json.loads(env_raw)
        self.summary["go_env"] = go_env
        require(go_env["GOVERSION"] == "go1.26.11" and go_env["GOOS"] == go_env["GOHOSTOS"] == "linux",
                "SDK or native operating system mismatch")
        require(go_env["GOARCH"] == go_env["GOHOSTARCH"], "cross compilation is not permitted")
        require(go_env["GOMOD"] == str(self.source / "go.mod") and go_env["GOWORK"] == "off",
                "incorrect module/workspace")
        require(go_env["CGO_ENABLED"] == "1" and not go_env["GOFLAGS"], "CGO must be enabled and GOFLAGS empty")
        self.compose("red")
        red_before = self.snapshot("red-before", manifest["red_tree"])
        test_path = self.source / "internal/web/zero_available_credit_test.go"
        require(digest(test_path.read_bytes()) == TEST_SHA256, "frozen regression test hash mismatch")
        normal = self.compile("red-normal")
        self.test("red-normal-test", normal, red=True)
        red_after = self.snapshot("red-after", manifest["red_tree"])
        require(red_before["files"] == red_after["files"], "RED test mutated source")
        self.summary["red_gate_passed"] = True
        self.flush()
        # This mutation is unreachable until a real, complete named assertion RED.
        self.compose("green")
        green_before = self.snapshot("green-before", manifest["green_tree"])
        require(digest(test_path.read_bytes()) == TEST_SHA256, "GREEN changed frozen regression test")
        fmt_stdout, fmt_stderr, _ = self.run("green-gofmt", [
            "gofmt", "-l", "internal/web/format.go", "internal/web/zero_available_credit_test.go",
        ])
        require(not fmt_stdout and not fmt_stderr, "owned Go sources are not gofmt clean")
        normal = self.compile("green-normal")
        self.test("green-normal-test", normal)
        race = self.compile("green-race", race=True)
        self.test("green-race-test", race, race=True)
        self.run("green-vet", ["go", "vet", "-p", "1", "./internal/web"], timeout=600)
        green_after = self.snapshot("green-after", manifest["green_tree"])
        require(green_before["files"] == green_after["files"], "GREEN checks mutated source")
        self.summary["success"] = True
        self.summary["complete_package_compiled"] = True
        self.summary["real_index_config_head_unchanged"] = self.git_metadata() == self.initial_metadata
        self.flush()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--source", required=True)
    parser.add_argument("--out", required=True)
    args = parser.parse_args()
    require(not sys.flags.optimize, "assertion-enabled Python required")
    source = Path(args.source).resolve(strict=True)
    qa = Path(__file__).resolve().parent
    out = Path(args.out).resolve()
    require(not out.exists(), "evidence destination already exists")
    require(source not in out.parents and out != source, "evidence cannot be inside source")
    out.mkdir(mode=0o700, parents=True)
    previous_umask = os.umask(0o077)
    runtime = Path(tempfile.mkdtemp(prefix="circula-zero-native-"))
    runtime.chmod(0o700)
    checker = None
    exit_code = 1
    try:
        checker = NativeCheck(source, qa, out, runtime)
        def interrupted(signum, _frame):
            raise RuntimeError("qualification interrupted by signal " + str(signum))
        signal.signal(signal.SIGTERM, interrupted)
        signal.signal(signal.SIGINT, interrupted)
        checker.execute()
        exit_code = 0
    except BaseException as exc:
        if checker is not None:
            checker.summary["success"] = False
            private_failure = checker.private_test_label is not None
            message = "focused test validation failed; raw diagnostics withheld" if private_failure else str(exc)
            checker.summary["failure"] = message
            if private_failure:
                if checker.commands and checker.commands[-1]["label"] == checker.private_test_label:
                    checker.commands[-1]["capture_classification"] = "unexpected-focused-test-hash-only"
                checker.summary["failure_diagnostics"] = {
                    "stage": checker.private_test_label,
                    "status": "unexpected-focused-test-outcome",
                    "message": "Raw output is private; public diagnostics contain hashes and byte counts only.",
                }
            checker.flush()
        else:
            message = str(exc)
            write_json(out / "PUBLIC-native-summary.json", {"success": False, "failure": message})
        print(message, file=sys.stderr)
    finally:
        cleanup_error = None
        try:
            shutil.rmtree(runtime)
        except BaseException as exc:
            cleanup_error = str(exc)
            exit_code = 1
        if checker is not None:
            checker.summary["private_runtime_removed"] = not runtime.exists()
            if cleanup_error is not None:
                checker.summary["success"] = False
                checker.summary["cleanup_failure"] = cleanup_error
            checker.flush()
        allowed = re.compile(r"PUBLIC-[A-Za-z0-9-]+\.(?:json|jsonl|log)$")
        require(all(p.is_file() and not p.is_symlink() and allowed.fullmatch(p.name)
                    for p in out.iterdir()), "unexpected nonpublic evidence artifact")
        os.umask(previous_umask)
    return exit_code


if __name__ == "__main__":
    sys.exit(main())
