#!/usr/bin/env python3
"""Serial native RED -> GREEN qualification with in-process Go HTTP fixtures."""

import argparse
from collections import Counter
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
PREPARED = "f1eed0594aae933660876dd8f1b7d1182169a5a4"
PACKAGE = "github.com/djshellshoxxx/circula/internal/web"
DENYLIST_MARKER = "CIRCULA_TEST_DENYLIST_FAILS_CLOSED_PATH"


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
        self.manifest = self.read_contract()
        self.qa_before = self.qa_snapshot()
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
            "test_selection": self.manifest["test_selection"],
            "test_pattern": self.run_pattern, "package": PACKAGE,
            "expected_name_counts": self.manifest["expected_name_counts"],
            "red_fail_names": self.manifest["red_fail_names"],
            "red_assertions": self.manifest["red_assertions"],
            "qa_before": self.qa_before, "commands": self.commands,
        }

    def read_contract(self):
        m = json.loads((self.qa / "source-manifest.json").read_text())
        require(m.get("head") == HEAD and m.get("main_tree") == MAIN
                and m.get("prepared_tree") == PREPARED and m.get("package") == PACKAGE,
                "source manifest baseline contract mismatch")
        for field in ("red_tree", "green_tree"):
            require(isinstance(m.get(field), str) and re.fullmatch(r"[0-9a-f]{40}", m[field]),
                    "invalid source tree contract")
        require(m["red_tree"] != m["green_tree"], "RED and GREEN trees must differ")
        parents = m.get("test_selection")
        require(isinstance(parents, list) and parents and len(set(parents)) == len(parents)
                and all(isinstance(n, str) and re.fullmatch(r"Test[A-Za-z0-9_]+", n) for n in parents),
                "invalid anchored test selection")
        self.run_pattern = "^(?:" + "|".join(parents) + ")$"
        counts = m.get("expected_name_counts")
        require(isinstance(counts, dict) and counts and all(type(c) is int and c == 1 for c in counts.values()),
                "expected each named case exactly once")
        require(all(isinstance(n, str) and re.fullmatch(r"Test[A-Za-z0-9_]+(?:/[A-Za-z0-9_-]+)*", n)
                    and n.split("/")[0] in parents for n in counts), "invalid expected case name")
        require(set(n for n in counts if "/" not in n) == set(parents), "selection/parent mismatch")
        fails, assertions = m.get("red_fail_names"), m.get("red_assertions")
        require(isinstance(fails, list) and fails and len(set(fails)) == len(fails)
                and set(fails) <= set(counts), "invalid expected RED failure names")
        require(isinstance(assertions, dict) and assertions and set(assertions) <= set(fails),
                "invalid expected RED assertion names")
        require(all(any(n == f or n.startswith(f + "/") for n in assertions) for f in fails),
                "RED failing case lacks declared assertion descendant")
        for spec in assertions.values():
            require(isinstance(spec, dict) and set(spec) == {"marker", "count"}
                    and isinstance(spec["marker"], str) and 8 <= len(spec["marker"]) <= 160
                    and "\n" not in spec["marker"] and type(spec["count"]) is int and spec["count"] > 0,
                    "invalid RED assertion contract")
        path = m.get("test_path")
        require(path == "internal/web/departure_blocker_links_test.go",
                "invalid frozen test path")
        require(isinstance(m.get("test_sha256"), str) and re.fullmatch(r"[0-9a-f]{64}", m["test_sha256"]),
                "invalid frozen test hash")
        frozen = m.get("frozen_tests")
        require(isinstance(frozen, dict)
                and set(frozen) == {path, "internal/web/terms_rules_leave_catalog_test.go"}
                and frozen[path] == m["test_sha256"]
                and all(isinstance(v, str) and re.fullmatch(r"[0-9a-f]{64}", v) for v in frozen.values()),
                "invalid immutable test source contract")
        require(m.get("format_paths") == ["internal/web/h_gov.go", path,
                                           "internal/web/terms_rules_leave_catalog_test.go"],
                "unexpected owned format paths")
        return m

    def check_frozen_tests(self):
        require(all(digest((self.source / p).read_bytes()) == sha
                    for p, sha in self.manifest["frozen_tests"].items()),
                "frozen regression source changed")

    def qa_snapshot(self):
        result = {}
        for path in sorted(self.qa.iterdir()):
            require(path.is_file() and not path.is_symlink(), "QA must contain ordinary files only")
            data = path.read_bytes()
            result[path.name] = {"bytes": len(data), "sha256": digest(data)}
        return result

    def flush(self):
        write_json(self.out / "PUBLIC-native-summary.json", self.summary)

    def safe_failed_test_diagnostics(self):
        """Extract coordinates/counters only; never return captured diagnostic text."""
        result = {"classification": "unexpected-focused-test-outcome",
                  "raw_output_withheld": True, "prefix_limit_bytes": 1024 * 1024}
        try:
            label = self.private_test_label
            require(isinstance(label, str) and re.fullmatch(r"[a-z0-9-]+-test", label),
                    "invalid private capture label")
            path = self.runtime / ("PRIVATE-" + label + "-stdout.log")
            require(path.is_file() and not path.is_symlink(), "missing private capture")
            with path.open("rb") as capture:
                prefix = capture.read(result["prefix_limit_bytes"])
            result["inspected_prefix_bytes"] = len(prefix)
            result["total_stdout_bytes"] = path.stat().st_size
            result["prefix_truncated"] = len(prefix) < path.stat().st_size
            known = set(self.manifest["expected_name_counts"])
            known_files = {}
            for source in (self.source / "internal/web").glob("*.go"):
                if source.is_file() and not source.is_symlink() and re.fullmatch(r"[a-z0-9_]+\.go", source.name):
                    known_files[source.name] = source.read_bytes().count(b"\n") + 1
            actions, locations = Counter(), set()
            invalid_frames = 0
            for raw_line in prefix.splitlines():
                try:
                    event = json.loads(raw_line)
                except (ValueError, UnicodeError):
                    invalid_frames += 1
                    continue
                if not isinstance(event, dict) or event.get("Package") != PACKAGE:
                    invalid_frames += 1
                    continue
                name, action = event.get("Test"), event.get("Action")
                if not isinstance(name, str) or name not in known:
                    continue
                if isinstance(action, str) and action in ("run", "pass", "fail", "skip"):
                    actions[(name, action)] += 1
                output = event.get("Output")
                if not isinstance(output, str):
                    continue
                for filename, number in re.findall(r"\b([a-z0-9_]+\.go):(\d{1,7}):", output):
                    line = int(number)
                    if filename in known_files and 1 <= line <= known_files[filename] and len(locations) < 64:
                        locations.add((name, filename, line))
            result["known_test_actions"] = [
                {"test": name, "action": action, "count": count}
                for (name, action), count in sorted(actions.items())]
            result["source_location_candidates"] = [
                {"test": name, "file": filename, "line": line}
                for name, filename, line in sorted(locations)]
            result["invalid_or_incomplete_frames"] = invalid_frames
            result["coordinate_limit"] = 64
            result["limits"] = "Coordinates are observed markers, not validated failure causality; assertion text and body omitted."
        except BaseException:
            result = {"classification": "safe-coordinate-extraction-unavailable",
                      "raw_output_withheld": True}
        return result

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
        compile_env = {"GIT_DIR": str(self.source / ".git"), "GIT_WORK_TREE": str(self.source)}
        self.run(label + "-compile", command, timeout=900, env_extra=compile_env)
        require(binary.is_file() and os.access(binary, os.X_OK), "test binary missing")
        raw, _, _ = self.run(label + "-build-info", ["go", "version", "-m", str(binary)])
        text = raw.decode("utf-8", "strict")
        fields = [line.strip().split("\t") for line in text.splitlines()]
        require([parts for parts in fields if parts and parts[0] == "path"] == [["path", PACKAGE + ".test"]],
                "test binary package path mismatch")
        settings = {}
        for parts in fields:
            if len(parts) == 2 and parts[0] == "build" and "=" in parts[1]:
                key, value = parts[1].split("=", 1)
                require(key not in settings, "duplicate build metadata setting")
                settings[key] = value
        require(text.splitlines()[0].endswith(": go1.26.11"), "unexpected binary Go compiler")
        for key, value in {"GOOS": "linux", "GOARCH": self.go_env["GOARCH"], "CGO_ENABLED": "1",
                           "vcs": "git", "vcs.revision": HEAD, "vcs.modified": "true"}.items():
            require(settings.get(key) == value, "missing exact build provenance: " + key)
        require(settings.get("-race") == ("true" if race else None), "unexpected race build mode")
        self.summary.setdefault("binaries", {})[label] = {
            "sha256": digest(binary.read_bytes()), "bytes": binary.stat().st_size,
            "package_path": PACKAGE + ".test", "race": race, "vcs_modified": True,
        }
        self.flush()
        expected_tree = self.manifest["red_tree" if label.startswith("red-") else "green_tree"]
        self.snapshot(label + "-compiled", expected_tree)
        return binary

    def test(self, label, binary, red=False, race=False):
        self.stage = label
        self.private_test_label = label
        timeout = "5m" if race else "3m"
        raw, stderr, status = self.run(label, [
            "go", "tool", "test2json", "-t", "-p", PACKAGE, str(binary),
            "-test.v=test2json", "-test.run=" + self.run_pattern,
            "-test.count=1", "-test.timeout=" + timeout,
        ], timeout=340 if race else 220, cwd=self.source / "internal/web", allowed=(1,) if red else (0,))
        require(not stderr.strip(), "unexpected test2json stderr")
        events = []
        for line in raw.splitlines():
            require(bool(line.strip()), "blank test2json framing line")
            event = json.loads(line)
            require(isinstance(event, dict) and event.get("Package") == PACKAGE, "invalid test2json package framing")
            require(set(event) <= {"Time", "Action", "Package", "Test", "Elapsed", "Output"},
                    "unexpected test2json field")
            require("Output" not in event or isinstance(event["Output"], str),
                    "invalid test2json output value")
            require(event.get("Action") in ("start", "run", "output", "pass", "fail"),
                    "unexpected focused test action")
            require(not event.get("Test") or event["Test"] in self.manifest["expected_name_counts"],
                    "unexpected test event name")
            events.append(event)
        require(events, "empty test2json stream")
        expected_counts = self.manifest["expected_name_counts"]
        named_runs = [e.get("Test") for e in events if e.get("Action") == "run"]
        require(Counter(named_runs) == expected_counts, "test did not run exactly the expected named cases")
        finals = [e for e in events if e.get("Test") and e.get("Action") in ("pass", "fail", "skip")]
        require(Counter(e["Test"] for e in finals) == expected_counts,
                "missing, duplicate, skipped, or extra named test results")
        failing = set(self.manifest["red_fail_names"]) if red else set()
        for event in finals:
            require(event["Action"] == ("fail" if event["Test"] in failing else "pass"),
                    "unexpected named test outcome: " + event["Test"])
        package_finals = [e for e in events if not e.get("Test") and e.get("Action") in ("pass", "fail", "skip")]
        require(len(package_finals) == 1 and package_finals[0]["Action"] == ("fail" if red else "pass"),
                "unexpected package final outcome")
        all_output = "".join(e.get("Output", "") for e in events)
        require(re.search(r"(?im)panic:|fatal error:|WARNING: DATA RACE|no tests to run|build failed|testing: warning", all_output) is None,
                "runtime failure or incomplete-test marker")
        assertions = self.manifest["red_assertions"] if red else {}
        observed_assertions = Counter()
        # Permit only Go's framing and exact declared safe assertion messages.
        # Even an expected failing case cannot publish unexpected t.Log/body text.
        for event in events:
            for line in event.get("Output", "").splitlines():
                if re.fullmatch(r"=== RUN   Test[A-Za-z0-9_]+(?:/[A-Za-z0-9_-]+)*", line):
                    continue
                if re.fullmatch(r"\s*--- (?:PASS|FAIL): Test[A-Za-z0-9_]+(?:/[A-Za-z0-9_-]+)* \([0-9.]+s\)", line):
                    continue
                if not event.get("Test") and line in ("PASS", "FAIL"):
                    continue
                match = re.fullmatch(r"\s+[a-z0-9_]+_test\.go:\d+: (.+)", line)
                spec = assertions.get(event.get("Test"))
                require(match is not None and spec is not None and match[1] == spec["marker"],
                        "focused output contains undeclared diagnostic text")
                observed_assertions[event["Test"]] += 1
        require(observed_assertions == {n: spec["count"] for n, spec in assertions.items()},
                "expected semantic RED assertion counts differ")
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
        manifest = self.manifest
        self.summary["source_manifest_sha256"] = digest(manifest_path.read_bytes())
        self.initial_metadata = self.git_metadata()
        self.snapshot("main", MAIN)
        go_raw, _, _ = self.run("go-version", ["go", "version"])
        require(go_raw.decode().strip().split()[2] == "go1.26.11", "unexpected Go SDK")
        env_raw, _, _ = self.run("go-env", ["go", "env", "-json", "GOVERSION", "GOOS", "GOARCH", "GOHOSTOS",
                                                      "GOHOSTARCH", "CGO_ENABLED", "GOMOD", "GOWORK", "GOFLAGS",
                                                      "GOTOOLCHAIN", "GOSUMDB", "GOCACHE", "GOMODCACHE"])
        go_env = json.loads(env_raw)
        self.go_env = go_env
        self.summary["go_env"] = go_env
        require(go_env["GOVERSION"] == "go1.26.11" and go_env["GOOS"] == go_env["GOHOSTOS"] == "linux",
                "SDK or native operating system mismatch")
        require(go_env["GOARCH"] == go_env["GOHOSTARCH"], "cross compilation is not permitted")
        require(go_env["GOMOD"] == str(self.source / "go.mod") and go_env["GOWORK"] == "off",
                "incorrect module/workspace")
        require(go_env["CGO_ENABLED"] == "1" and not go_env["GOFLAGS"], "CGO must be enabled and GOFLAGS empty")
        self.compose("red")
        red_before = self.snapshot("red-before", manifest["red_tree"])
        self.check_frozen_tests()
        normal = self.compile("red-normal")
        self.test("red-normal-test", normal, red=True)
        red_after = self.snapshot("red-after", manifest["red_tree"])
        require(red_before["files"] == red_after["files"], "RED test mutated source")
        self.summary["red_gate_passed"] = True
        self.flush()
        # This mutation is unreachable until a real, complete named assertion RED.
        self.compose("green")
        green_before = self.snapshot("green-before", manifest["green_tree"])
        self.check_frozen_tests()
        fmt_stdout, fmt_stderr, _ = self.run("green-gofmt", [
            "gofmt", "-l", *manifest["format_paths"],
        ])
        require(not fmt_stdout and not fmt_stderr, "owned Go sources are not gofmt clean")
        normal = self.compile("green-normal")
        self.test("green-normal-test", normal)
        race = self.compile("green-race", race=True)
        self.test("green-race-test", race, race=True)
        self.run("green-vet", ["go", "vet", "-p", "1", "./internal/web"], timeout=600,
                 env_extra={"GIT_DIR": str(self.source / ".git"), "GIT_WORK_TREE": str(self.source)})
        green_after = self.snapshot("green-after", manifest["green_tree"])
        require(green_before["files"] == green_after["files"], "GREEN checks mutated source")
        self.summary["success"] = True
        self.summary["complete_package_compiled"] = True
        self.summary["real_index_config_head_unchanged"] = self.git_metadata() == self.initial_metadata
        self.summary["qa_after"] = self.qa_snapshot()
        require(self.summary["qa_after"] == self.qa_before, "QA source changed during qualification")
        self.summary["qa_unchanged"] = True
        self.check_frozen_tests()
        self.summary["frozen_regression_unchanged"] = True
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
    runtime = Path(tempfile.mkdtemp(prefix="circula-departure-native-"))
    runtime.chmod(0o700)
    runtime_stat = runtime.lstat()
    runtime_identity = (runtime_stat.st_dev, runtime_stat.st_ino)
    checker = None
    exit_code = 1
    try:
        checker = NativeCheck(source, qa, out, runtime)
        def interrupted(signum, _frame):
            raise RuntimeError("qualification interrupted by signal " + str(signum))
        signal.signal(signal.SIGTERM, interrupted)
        signal.signal(signal.SIGINT, interrupted)
        signal.signal(signal.SIGALRM, interrupted)
        signal.setitimer(signal.ITIMER_REAL, 50 * 60)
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
                    "message": "Raw output is private; public diagnostics contain hashes, byte counts, known-test actions and source coordinates only.",
                }
                checker.summary["failure_diagnostics"]["safe_coordinates"] = checker.safe_failed_test_diagnostics()
            checker.flush()
        else:
            message = str(exc)
            write_json(out / "PUBLIC-native-summary.json", {"success": False, "failure": message})
        print(message, file=sys.stderr)
    finally:
        signal.setitimer(signal.ITIMER_REAL, 0)
        cleanup_error = None
        try:
            current = runtime.lstat()
            require(stat.S_ISDIR(current.st_mode) and not runtime.is_symlink()
                    and stat.S_IMODE(current.st_mode) == 0o700
                    and (current.st_dev, current.st_ino) == runtime_identity,
                    "private runtime identity changed; refuse cleanup")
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
