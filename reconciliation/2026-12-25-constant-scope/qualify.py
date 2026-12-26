"""Hosted, isolated QA-041 guard qualification. Never starts the application."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import time

BASELINE = '92e00eb4d805d62d62c84956b86c43b3b71a4350'
BASELINE_TREE = '4257381893b828d1a0e14989bb2c81bd3ca9cfcd'
PREFIX = 'reconciliation/2026-12-25-constant-scope'
TARGET = 'internal/testutil/seed_report_test.go'
TRACE = 'docs/TRACEABILITY.md'
PACKAGE = 'github.com/djshellshoxxx/circula/internal/testutil'
PRIOR_SHA256 = '8f158b89638031d70fbce781eeeae8ac058e25054fe2bae61624e98103978e31'
PRIOR_PARENT = 'TestQA041SeedDetectorRequiresEachNonconstantArgument'
NEW_PARENT = 'TestQA041SeedDetectorRespectsConstantScope'
OLD_PARENT = 'TestQA041SeedDetectorSeesPlantedViolations'
PRIOR_NEGATIVE = [
    'PCG_only_first_seed_logged', 'PCG_only_second_seed_logged',
    'PCG_converted_only_first_seed_logged', 'PCG_called_only_first_seed_logged',
    'NewSource_unrelated_converted_value_logged',
    'NewSource_unrelated_called_value_logged',
]
PRIOR_POSITIVE = [
    'PCG_both_converted_seeds_logged',
    'PCG_first_seed_logged_second_constant',
]
OLD_CONTROLS = [
    'unlogged_parameter_seed', 'logged_parameter_seed', 'logged_a_different_name',
    'constant_literal', 'constant_declaration', 'loop_variable_logged_in_closure',
    'loop_variable_unlogged', 'v2_PCG_derived_seed_unlogged',
    'v2_PCG_derived_seed_logged', 'v2_PCG_constant', 'aliased_v2_import',
    'crypto-random_seed_unlogged', 'lookalike_without_rand_import',
    'package-level_Seed_call',
]
NEGATIVE = ['unrelated_function_constant', 'expired_nested_block_constant', 'package_constant_shadowed_by_parameter', 'package_constant_shadowed_by_short_declaration', 'package_constant_shadowed_by_var_declaration', 'package_constant_shadowed_by_range_variable', 'package_constant_shadowed_by_closure_parameter', 'PCG_second_argument_masked_by_constant']
POSITIVE = ['package_constant_declared_after_function', 'local_constant', 'nested_block_constant_within_scope', 'captured_local_constant', 'constant_conversion_arithmetic', 'logged_shadowing_parameter', 'PCG_first_argument_logged_second_named_constant']
source = Path.cwd().resolve()
controller = Path(__file__).resolve()
repair = controller.parent
os.umask(0o077)
out = Path(os.environ['RUNNER_TEMP']).resolve() / 'qa041-constant-scope-evidence'
out.mkdir(exist_ok=False)
(out / 'tmp').mkdir()
started = time.monotonic()
receipts = []
minimum = {'disk': 1 << 63, 'memory': 1 << 63}
env = {k: os.environ[k] for k in ('PATH', 'HOME', 'LANG') if k in os.environ}
env.update(GOTOOLCHAIN='local', GOWORK='off', GOENV='off',
           GOFLAGS='-buildvcs=true -mod=readonly -p=2', GOMAXPROCS='2',
           GOMEMLIMIT='700MiB', CGO_ENABLED='1',
           GIT_DIR=str(source / '.git'), GIT_WORK_TREE=str(source),
           GIT_INDEX_FILE=str(source / '.git/index'),
           GIT_CONFIG_GLOBAL='/dev/null', GIT_CONFIG_NOSYSTEM='1',
           TMPDIR=str(out / 'tmp'), GOTMPDIR=str(out / 'tmp'))


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def fsync_directory(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def save_bytes(name, value):
    path = out / name
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = path.with_name(path.name + '.new')
    with temporary.open('wb') as stream:
        stream.write(value)
        stream.flush()
        os.fsync(stream.fileno())
    temporary.replace(path)
    fsync_directory(path.parent)
    fsync_directory(out)


def save(name, value):
    save_bytes(name, (json.dumps(value, indent=2, sort_keys=True) + '\n').encode())


def digest(path):
    h = hashlib.sha256()
    with path.open('rb') as stream:
        for block in iter(lambda: stream.read(1 << 20), b''):
            h.update(block)
    return h.hexdigest()


def capacity():
    current = {
        'disk': shutil.disk_usage(out).free,
        'memory': int(next(line.split()[1] for line in
                           Path('/proc/meminfo').read_text().splitlines()
                           if line.startswith('MemAvailable:'))) * 1024,
    }
    for key, value in current.items():
        minimum[key] = min(minimum[key], value)
    return current


def interrupt(signum, frame):
    raise KeyboardInterrupt(str(signum))


signal.signal(signal.SIGTERM, interrupt)
signal.signal(signal.SIGINT, interrupt)


def run(*command, expected_exit=0, timeout=900):
    """Retain complete raw streams, including expected failures and aborts."""
    require(0 < timeout <= 900, 'child timeout exceeds 900 seconds')
    index = len(receipts)
    stdout_path, stderr_path = out / f'{index:02d}.stdout', out / f'{index:02d}.stderr'
    child = None
    error = reason = None
    began = time.monotonic()
    save('launch.json', {'command': command, 'state': 'about_to_launch',
                         'expected_exit': expected_exit})
    handlers = {}
    with stdout_path.open('wb') as stdout, stderr_path.open('wb') as stderr:
        try:
            current = capacity()
            require(current['disk'] >= 512 << 20 and current['memory'] >= 2 << 30,
                    'resource threshold before launch')
            require(time.monotonic() - started <= 2400, 'root deadline before launch')
            child = subprocess.Popen(command, cwd=source, env=env,
                                     stdout=stdout, stderr=stderr, start_new_session=True)
            save('launch.json', {'command': command, 'pid': child.pid,
                                 'state': 'running', 'expected_exit': expected_exit})
            while child.poll() is None:
                current = capacity()
                if current['disk'] < 512 << 20 or current['memory'] < 2 << 30:
                    reason = 'resource_abort'
                if time.monotonic() - began > timeout or time.monotonic() - started > 2400:
                    reason = 'deadline_abort'
                if reason:
                    break
                time.sleep(0.2)
        except BaseException as exc:
            error = repr(exc)
        finally:
            handlers = {s: signal.signal(s, signal.SIG_IGN)
                        for s in (signal.SIGINT, signal.SIGTERM)}
            try:
                if child is not None:
                    for sig in (signal.SIGTERM, signal.SIGKILL):
                        try:
                            os.killpg(child.pid, sig)
                        except ProcessLookupError:
                            pass
                        if sig == signal.SIGTERM:
                            time.sleep(0.2)
                    child.wait()
            finally:
                stdout.flush()
                stderr.flush()
                os.fsync(stdout.fileno())
                os.fsync(stderr.fileno())
    record = {
        'command': command, 'cwd': str(source),
        'exit': child.returncode if child is not None else None,
        'expected_exit': expected_exit, 'error': error, 'reason': reason,
        'seconds': time.monotonic() - began,
        'stdout': {'file': stdout_path.name, 'bytes': stdout_path.stat().st_size,
                   'sha256': digest(stdout_path)},
        'stderr': {'file': stderr_path.name, 'bytes': stderr_path.stat().st_size,
                   'sha256': digest(stderr_path)},
    }
    receipts.append(record)
    save('receipts.json', receipts)
    save('launch.json', dict(record, state='completed'))
    for sig, handler in handlers.items():
        signal.signal(sig, handler)
    print(json.dumps(record), flush=True)
    for path, stream in ((stdout_path, sys.stdout), (stderr_path, sys.stderr)):
        if path.stat().st_size <= 65536:
            print(path.read_text(), end='', file=stream, flush=True)
        else:
            print('Complete stream retained: ' + path.name, file=stream, flush=True)
    require(record['exit'] == expected_exit and error is None and reason is None,
            'command failed: ' + json.dumps(record))
    return stdout_path.read_text().strip()


def git(*args):
    return run('git', *args)


def clean():
    require(git('status', '--porcelain=v1', '--untracked-files=all') == '',
            'source index/worktree is dirty')


def commit(message):
    git('-c', 'user.name=Circula qualification',
        '-c', 'user.email=circula-qualification@users.noreply.github.com',
        '-c', 'commit.gpgsign=false', 'commit', '-m', message)


def source_manifest():
    entries = git('ls-tree', '-r', '-z', 'HEAD').split('\0')
    manifest = {}
    for entry in entries:
        if not entry:
            continue
        metadata, name = entry.split('\t', 1)
        mode, kind, blob = metadata.split()
        require(kind == 'blob', 'unexpected nonblob source tree entry: ' + name)
        path = source / name
        require(path.is_file() and not path.is_symlink(), 'nonregular tracked file: ' + name)
        raw = path.read_bytes()
        actual_blob = hashlib.sha1(b'blob ' + str(len(raw)).encode() + b'\0' + raw).hexdigest()
        require(actual_blob == blob, 'source file differs from committed blob: ' + name)
        manifest[name] = {'bytes': path.stat().st_size, 'sha256': digest(path),
                          'executable': bool(path.stat().st_mode & 0o111),
                          'git_blob': blob, 'git_mode': mode}
    return manifest


def test_events(text):
    events = [json.loads(line) for line in text.splitlines() if line.strip()]
    require(events and all(isinstance(e, dict) and e.get('Package') == PACKAGE
                           for e in events), 'unexpected or missing package event')
    terminal = [e for e in events if e.get('Action') in ('pass', 'fail', 'skip')]
    keys = [e.get('Test', '') for e in terminal]
    require(len(keys) == len(set(keys)), 'duplicate terminal event')
    return events, {e.get('Test', ''): e['Action'] for e in terminal}


def red_events(text):
    events, terminal = test_events(text)
    expected = {'': 'fail', NEW_PARENT: 'fail'}
    expected.update({NEW_PARENT + '/' + name: 'fail' for name in NEGATIVE})
    expected.update({NEW_PARENT + '/' + name: 'pass' for name in POSITIVE})
    require(terminal == expected, 'RED did not fail exactly the eight scope negative controls')
    diagnostics = [e for e in events if e.get('Action') == 'output' and
                   'got 0 violations (<nil>), want 1: []' in e.get('Output', '')]
    require(len(diagnostics) == len(NEGATIVE) and
            {e.get('Test') for e in diagnostics} ==
            {NEW_PARENT + '/' + name for name in NEGATIVE},
            'RED failures are not the expected missing detector violations')
    require(receipts[-1]['stderr']['bytes'] == 0,
            'RED stderr contains a compilation/environment diagnostic')
    save('red-summary.json', {'terminal': terminal, 'negative_fail': len(NEGATIVE),
                              'positive_pass': len(POSITIVE), 'expected_exit': 1})


def green_events(name, text):
    _, terminal = test_events(text)
    require(terminal.get('') == 'pass', 'package did not pass')
    require(all(action == 'pass' for action in terminal.values()),
            'test failure or skip in full testutil run')
    required = {OLD_PARENT, PRIOR_PARENT, NEW_PARENT, 'TestQA041RandomisedTestsReportSeed'}
    required.update(OLD_PARENT + '/' + child for child in OLD_CONTROLS)
    required.update(PRIOR_PARENT + '/' + child for child in PRIOR_NEGATIVE + PRIOR_POSITIVE)
    required.update(NEW_PARENT + '/' + child for child in NEGATIVE + POSITIVE)
    require(required <= set(terminal), 'required old/new control or module seed scan missing')
    for parent, children in ((OLD_PARENT, OLD_CONTROLS),
                             (PRIOR_PARENT, PRIOR_NEGATIVE + PRIOR_POSITIVE),
                             (NEW_PARENT, NEGATIVE + POSITIVE)):
        require({key for key in terminal if key.startswith(parent + '/')} ==
                {parent + '/' + child for child in children}, 'control coverage changed')
    summary = {'terminal': terminal, 'old_controls_pass': 14,
               'prior_controls_pass': len(PRIOR_NEGATIVE) + len(PRIOR_POSITIVE),
               'new_controls_pass': len(NEGATIVE) + len(POSITIVE), 'module_seed_scan_pass': True,
               'test_subtest_pass': len(terminal) - 1, 'skips': 0}
    save(name + '-summary.json', summary)
    return summary


def main():
    current = capacity()
    save('admission.json', current)
    require(current['disk'] >= 1 << 30 and current['memory'] >= 7 << 29,
            'admission requires 1 GiB output disk and 3.5 GiB host memory')
    request_path = repair / 'request.json'
    request = json.loads(request_path.read_text())
    save_bytes('request.json', request_path.read_bytes())
    save_bytes('qualify.py', controller.read_bytes())
    require(request['status'] == 'OPEN' and request['prefix'] == PREFIX,
            'request is not the isolated OPEN repair')
    require(request['baseline'] == BASELINE and request['baseline_tree'] == BASELINE_TREE,
            'baseline binding mismatch')
    require(request['path'] == TARGET, 'target path mismatch')
    require(digest(controller) == request['controller_sha256'], 'controller hash mismatch')
    require(source != repair and source not in repair.parents and repair not in source.parents,
            'receipt and source must be separate checkouts')
    inputs = {p.name: digest(p) for p in
              (request_path, controller, repair / 'repair.patch',
               repair / 'regression-controls.txt', repair / 'seed_report_test.go',
               repair / 'prior-seed_report_test.go')}
    require(inputs['repair.patch'] == request['patch_sha256'] and
            (repair / 'repair.patch').stat().st_size == request['patch_bytes'], 'patch binding')
    require(inputs['regression-controls.txt'] == request['controls_sha256'], 'fragment binding')
    require(inputs['seed_report_test.go'] == request['candidate_sha256'], 'candidate binding')
    require(inputs['prior-seed_report_test.go'] == request['prior_sha256'] == PRIOR_SHA256,
            'prior qualified guard binding')
    require(len(NEGATIVE) == 8 and len(POSITIVE) == 7, 'scope control coverage count')
    require(git('rev-parse', 'HEAD') == BASELINE, 'source HEAD mismatch')
    require(git('rev-parse', 'HEAD^{tree}') == BASELINE_TREE, 'source root tree mismatch')
    require(git('rev-parse', 'HEAD:' + TARGET) == request['source_blob'], 'source blob mismatch')
    clean()
    original = (source / TARGET).read_bytes()
    require(digest(source / TARGET) == request['source_sha256'], 'original source hash mismatch')
    fragment = (repair / 'regression-controls.txt').read_bytes()
    candidate = (repair / 'seed_report_test.go').read_bytes()
    prior = (repair / 'prior-seed_report_test.go').read_bytes()
    require(candidate.endswith(fragment), 'candidate does not preserve exact regression fragment')
    old_controls = original[original.index(b'func TestQA041SeedDetectorSeesPlantedViolations('):]
    require(old_controls in candidate, 'existing planted controls/assertions were changed')
    prior_controls = prior[prior.index(b'func TestQA041SeedDetectorRequiresEachNonconstantArgument('):]
    require(prior_controls in candidate, 'prior qualified per-argument controls/assertions changed')
    before = source_manifest()
    save('source-before-manifest.json', before)
    require(run('go', 'version') == 'go version go1.26.12 linux/amd64', 'Go SDK version')
    goenv = json.loads(run('go', 'env', '-json', 'GOROOT', 'GOMOD', 'CGO_ENABLED',
                          'GOVERSION', 'GOTOOLCHAIN'))
    require(goenv['GOMOD'] == str(source / 'go.mod') and goenv['CGO_ENABLED'] == '1' and
            goenv['GOVERSION'] == 'go1.26.12' and goenv['GOTOOLCHAIN'] == 'local',
            'Go source/toolchain/CGO environment binding')
    sdk = Path(goenv['GOROOT']).resolve()
    require(Path(shutil.which('go', path=env['PATH'])).resolve() == sdk / 'bin/go',
            'PATH Go differs from the hashed SDK')
    tool_paths = [sdk / 'bin' / n for n in ('go', 'gofmt')]
    tool_paths += [sdk / 'pkg/tool/linux_amd64' / n for n in ('compile', 'link', 'asm', 'cgo')]
    tools = {str(path): digest(path) for path in tool_paths}
    save('tools-before.json', {'sdk': tools, 'goenv': goenv, 'python': sys.version,
                               'controller_sha256': digest(controller), 'inputs': inputs,
                               'environment': env})
    run('go', 'mod', 'download')
    run('go', 'mod', 'verify')
    clean()

    # RED isolates the new scope defect on the prior qualified per-argument guard.
    # Eight assertion failures, seven passing positives, and no other failure are required.
    baseline_controls = prior + fragment
    require(hashlib.sha256(baseline_controls).hexdigest() == request['baseline_controls_sha256'],
            'prior qualified guard plus scope controls hash mismatch')
    try:
        (source / TARGET).write_bytes(baseline_controls)
        save_bytes('red-seed_report_test.go', baseline_controls)
        red = run('go', 'test', '-json', '-count=1', '-timeout', '10m',
                  '-run', '^' + NEW_PARENT + '$', './internal/testutil', expected_exit=1)
        red_events(red)
    finally:
        (source / TARGET).write_bytes(original)
    clean()
    require(source_manifest() == before, 'RED failed to restore complete baseline source')

    patch = repair / 'repair.patch'
    git('apply', '--index', '--check', str(patch))
    git('apply', '--index', str(patch))
    require(git('write-tree') == request['prepared_tree'], 'prepared indexed tree mismatch')
    require(digest(source / TARGET) == request['candidate_sha256'], 'indexed candidate mismatch')
    run(str(sdk / 'bin/gofmt'), '-w', TARGET)
    require(git('diff', '--name-only').splitlines() in ([], [TARGET]),
            'native formatting changed unexpected files')
    git('add', '--', TARGET)
    require(git('diff', '--cached', '--name-only').splitlines() == [TARGET],
            'repair changed unexpected paths')
    commit('Repair QA-041 constant-scope seed reporting guard')
    clean()
    repair_commit = git('rev-parse', 'HEAD')

    # Generate exactly once from the requested baseline head, then verify the
    # generated file. This permits a baseline-working-tree input to the generator.
    run('go', 'run', './scripts/traceability', '-head', BASELINE[:7], '-o', TRACE)
    require(git('diff', '--name-only').splitlines() == [TRACE],
            'traceability generation did not change exactly TRACEABILITY.md')
    git('add', '--', TRACE)
    commit('Regenerate QA-041 constant-scope traceability from current main')
    clean()
    head, tree = git('rev-parse', 'HEAD'), git('write-tree')
    run('go', 'run', './scripts/traceability', '-check', '-o', TRACE)
    save_bytes('seed_report_test.go', (source / TARGET).read_bytes())
    save_bytes('TRACEABILITY.md', (source / TRACE).read_bytes())
    save_bytes('final-source/' + TARGET, (source / TARGET).read_bytes())
    save_bytes('final-source/' + TRACE, (source / TRACE).read_bytes())
    save('source.json', {'baseline': BASELINE, 'baseline_tree': BASELINE_TREE,
                         'prepared_tree': request['prepared_tree'], 'repair_commit': repair_commit,
                         'runner_commit': head, 'runner_tree': tree,
                         'formatted_target': {'path': TARGET,
                                              'bytes': (source / TARGET).stat().st_size,
                                              'sha256': digest(source / TARGET)}})

    normal = green_events('normal', run('go', 'test', '-json', '-count=1',
                                       '-timeout', '10m', './internal/testutil'))
    race = green_events('race', run('go', 'test', '-race', '-json', '-count=1',
                                   '-timeout', '10m', './internal/testutil'))
    run('go', 'vet', './internal/testutil')
    require(run(str(sdk / 'bin/gofmt'), '-l', TARGET) == '', 'target is not gofmt clean')
    clean()
    binary = out / 'circula'
    run('go', 'build', '-o', str(binary), './cmd/circula')
    build_info = run('go', 'version', '-m', str(binary))
    settings = dict(line.strip().removeprefix('build\t').split('=', 1)
                    for line in build_info.splitlines()
                    if line.strip().startswith('build\t') and '=' in line)
    require(settings.get('vcs') == 'git' and settings.get('vcs.revision') == head and
            settings.get('vcs.modified') == 'false' and settings.get('CGO_ENABLED') == '1',
            'CLI build lacks the exact clean Git/CGO stamp')
    save('cli-build.json', {'sha256': digest(binary), 'bytes': binary.stat().st_size,
                            'settings': settings})
    require(git('rev-parse', 'HEAD') == head and git('write-tree') == tree,
            'qualification changed final commit/tree')
    clean()
    require(set(git('diff', '--name-only', BASELINE, head).splitlines()) == {TARGET, TRACE},
            'committed change set is not target plus traceability')
    after = source_manifest()
    save('source-manifest.json', after)
    require(set(before) == set(after), 'tracked source paths changed')
    require({name for name in before if before[name] != after[name]} == {TARGET, TRACE},
            'whole-source hash manifest has unexpected differences')
    require(all(digest(Path(path)) == value for path, value in tools.items()),
            'SDK tools changed during qualification')
    require(all(digest(repair / name) == value for name, value in inputs.items()),
            'controller/request/repair inputs changed during qualification')
    save('tools-after.json', {'sdk': {str(p): digest(p) for p in tool_paths},
                              'controller_sha256': digest(controller),
                              'inputs': {name: digest(repair / name) for name in inputs}})
    require(time.monotonic() - started <= 2400, 'root qualification deadline exceeded')
    save('result.json', {'status': 'pass', 'source': head, 'tree': tree,
                         'commands': len(receipts), 'minimum': minimum,
                         'seconds': time.monotonic() - started, 'normal': normal, 'race': race})


try:
    main()
except BaseException as exc:
    save('result.json', {'status': 'failed', 'error': repr(exc),
                         'commands': len(receipts), 'minimum': minimum,
                         'seconds': time.monotonic() - started})
    raise
