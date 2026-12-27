"""Isolated exact-source native Windows normal qualification; no activation/E2E."""
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import platform
import shutil
import sys
import time

HEAD = '6e7c999b7c02ff4f3f85256b68235c8f923a921f'
TREE = '5ab754376332c0ca38c0925766450594730c73a0'
CANDIDATE = '801bffd8d25ba35a7e30454c21bdae743f8e6476'
MAIN = '92e00eb4d805d62d62c84956b86c43b3b71a4350'
PREFIX = 'reconciliation/2026-12-26-backup216-unknown-links-windows/profile'
WORKFLOW = '.github/workflows/circula-backup216-unknown-links-windows.yml'
MESSAGE = 'Qualify isolated PR216 unknown-link repair Windows 20261226'
GOFLAGS = '-buildvcs=true -mod=readonly -p=2'
PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
MODIFIED = ('backup_verify.go',
 'lock_unix.go',
 'lock_windows.go',
 'lock_other.go',
 'backup_retention.go',
 'serve.go',
 'backup_retention_test.go',
 'backup_test.go',
 'backup_rollback_test.go',
 'backupcrypt.go',
 'backup_path_hardening_test.go')
ADDED = {'backup_safety_regression_test.go': 'zz_backup216_safety_regression_test.go',
 'zz_retention_current_keeper_test.go': 'zz_retention_current_keeper_test.go',
 'zz_probe_windows_controls_test.go': 'zz_probe_windows_controls_test.go',
 'zz_retention_remove_errors_test.go': 'zz_retention_remove_errors_test.go',
 'fileident_link_other.go': 'fileident_link_other.go',
 'fileident_link_windows.go': 'fileident_link_windows.go',
 'zz_singlelink_windows_test.go': 'zz_singlelink_windows_test.go',
 'zz_retention_windows_links_test.go': 'zz_retention_windows_links_test.go',
 'fileident_link_unknown.go': 'fileident_link_unknown.go',
 'zz_singlelink_unknown_test.go': 'zz_singlelink_unknown_test.go',
 'zz_singlelink_supported_test.go': 'zz_singlelink_supported_test.go'}
PAYLOADS = set(MODIFIED) | set(ADDED)
INPUTS = PAYLOADS | {'qualify_windows.py', 'windows_runtime.py', 'windows_results.py',
                     'windows-profile.json', 'candidate.json', 'workflow.yml', 'native_controls.py'}
SDK_PATHS = ('VERSION', 'go.env', 'bin/go.exe', 'bin/gofmt.exe',
             'pkg/tool/windows_amd64/compile.exe', 'pkg/tool/windows_amd64/link.exe')
GOENV_KEYS = ('GOMOD', 'GOROOT', 'GOOS', 'GOARCH', 'GOHOSTOS', 'GOHOSTARCH',
              'CGO_ENABLED', 'GOVERSION', 'GOTOOLCHAIN', 'GOFLAGS', 'GOTOOLDIR', 'GOWORK')


def digest(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def metadata_gate(spec, profile):
    require(spec['baseline'] == HEAD and spec['baseline_tree'] == TREE and
            spec['candidate_tree'] == CANDIDATE and spec['main_observed'] == MAIN and
            spec['tracked_paths'] == 2714 and
            spec['baseline_tracked_paths'] == 2703 and spec['payload_count'] == 22,
            'candidate metadata mismatch')
    require(spec['modified'] == list(MODIFIED) and spec['added'] == ADDED and
            set(spec['payloads']) == PAYLOADS and set(spec['preimages']) == set(MODIFIED),
            'payload/preimage mapping mismatch')
    require(profile['source_head'] == HEAD and profile['candidate_tree'] == CANDIDATE and
            profile['main_observed'] == MAIN and
            profile['runner'] == 'windows-2022' and profile['go_version'] == 'go1.26.12' and
            profile['goos'] == 'windows' and profile['goarch'] == 'amd64' and
            profile['cgo_enabled'] == '0' and profile['race'] is False,
            'profile native source binding mismatch')
    from windows_results import EXCLUDED, SKIPPED
    # Independent profile accounting; this does not fabricate runtime observations.
    selected, subs = profile['selected_roots'], profile['required_subtests']
    require(len(selected) == len(set(selected)) == 32 and
            EXCLUDED in selected and SKIPPED in selected and
            len(subs) == len(set(subs)) == 37 and
            all('/' in t and t.rsplit('/', 1)[0] in set(selected) | set(subs) for t in subs),
            'profile identity accounting mismatch')
    require(tuple(profile[k] for k in ('expected_applicable_top_pass', 'expected_sub_pass',
            'expected_pass_test_identities', 'expected_package_pass', 'expected_original_skip',
            'expected_terminal_events')) == (30, 37, 67, 1, 1, 69), 'profile counts mismatch')


def input_gate(directory):
    directory = Path(directory)
    request = json.loads((directory / 'request.json').read_text())
    require(request['status'] == 'OPEN' and request['launch_authorized'] is True,
            'profile not open')
    require(request['source'] == HEAD and request['source_tree'] == TREE and
            request['main_observed'] == MAIN and
            request['candidate_tree'] == CANDIDATE and request['prefix'] == PREFIX and
            request['workflow'] == WORKFLOW and request['launch_message'] == MESSAGE,
            'wrong source, workflow or candidate')
    require(set(request['input_sha256']) == INPUTS, 'incomplete input pin set')
    for name, expected in request['input_sha256'].items():
        require(Path(name).name == name and (directory / name).is_file() and
                not (directory / name).is_symlink() and digest(directory / name) == expected,
                'input binding failed: ' + name)
    spec = json.loads((directory / 'candidate.json').read_text())
    profile = json.loads((directory / 'windows-profile.json').read_text())
    metadata_gate(spec, profile)
    require(all(request['input_sha256'][n] == v for n, v in spec['payloads'].items()),
            'request/payload metadata mismatch')
    return request


def workflow_gate(directory):
    directory = Path(directory)
    actual = directory.parents[len(PurePosixPath(PREFIX).parts) - 1] / WORKFLOW
    require(actual.is_file() and not actual.is_symlink() and
            digest(actual) == digest(directory / 'workflow.yml'), 'executed workflow mismatch')
    return actual


def file_manifest(source, paths):
    source = Path(source).resolve()
    result = {}
    for path in paths:
        rel = PurePosixPath(path)
        require(not rel.is_absolute() and '..' not in rel.parts and path not in result,
                'invalid manifest path')
        p = source / path
        require(p.is_file() and not p.is_symlink() and p.resolve().is_relative_to(source),
                'nonregular source: ' + path)
        require(not any(parent.is_symlink() for parent in p.parents if parent != source),
                'symlink parent: ' + path)
        result[path] = digest(p)
    return result


def validate_goenv(goenv, source):
    source = Path(source).resolve()
    sdk = Path(goenv['GOROOT']).resolve()
    require(Path(goenv['GOMOD']).resolve() == source / 'go.mod' and
            goenv['GOOS'] == goenv['GOHOSTOS'] == 'windows' and
            goenv['GOARCH'] == goenv['GOHOSTARCH'] == 'amd64' and
            goenv['CGO_ENABLED'] == '0' and goenv['GOVERSION'] == 'go1.26.12' and
            goenv['GOTOOLCHAIN'] == 'local' and goenv['GOFLAGS'] == GOFLAGS and
            goenv['GOWORK'] == 'off' and
            Path(goenv['GOTOOLDIR']).resolve() == sdk / 'pkg/tool/windows_amd64',
            'GOMOD/native target/compiler/stamping binding mismatch')
    return sdk


def validate_go_list(package, source):
    source = Path(source).resolve()
    module = package.get('Module', {})
    gofiles, tests = package.get('GoFiles', []), package.get('TestGoFiles', [])
    ignored = package.get('IgnoredGoFiles', [])
    require(package.get('ImportPath') == PACKAGE and package.get('Name') == 'main' and
            Path(package.get('Dir', '')).resolve() == source / 'cmd/circula' and
            module.get('Path') == 'github.com/djshellshoxxx/circula' and module.get('Main') is True and
            Path(module.get('Dir', '')).resolve() == source and
            Path(module.get('GoMod', '')).resolve() == source / 'go.mod' and
            module.get('GoVersion') == '1.26.12' and not package.get('Error') and
            not package.get('Incomplete') and not module.get('Replace'),
            'native GoList module/Dir/GoMod binding mismatch')
    require(len(gofiles) == len(set(gofiles)) and len(tests) == len(set(tests)) and
            {'backup_verify.go', 'backup_retention.go', 'serve.go', 'lock_windows.go',
             'backupcrypt.go', 'fileident_other.go', 'fileident_link_windows.go'} <= set(gofiles) and
            not {'lock_unix.go', 'lock_other.go', 'fileident_link_other.go', 'fileident_link_unknown.go'} & set(gofiles) and
            {'lock_unix.go', 'lock_other.go', 'fileident_link_other.go', 'lock_symlink_unix_test.go', 'fileident_link_unknown.go', 'zz_singlelink_unknown_test.go'} <= set(ignored) and
            {'backup_retention_test.go', 'backup_test.go', 'backup_rollback_test.go',
             'zz_backup216_safety_regression_test.go', 'zz_retention_current_keeper_test.go',
             'zz_retention_remove_errors_test.go', 'zz_probe_windows_controls_test.go',
             'backup_path_hardening_test.go', 'zz_singlelink_windows_test.go',
             'zz_retention_windows_links_test.go', 'zz_singlelink_supported_test.go'} <= set(tests) and
            not {'lock_symlink_unix_test.go', 'zz_singlelink_unknown_test.go'} & set(tests),
            'native GoList build-tag/test binding mismatch')


def main():
    require(os.name == 'nt' and sys.platform == 'win32', 'native Windows required')
    import windows_runtime
    from windows_results import validate
    directory = Path(__file__).resolve().parent
    request = input_gate(directory)
    request_hash = digest(directory / 'request.json')
    actual_workflow = workflow_gate(directory)
    if sys.argv[1] == '--admit':
        target = Path(sys.argv[2])
        target.mkdir(parents=True, exist_ok=True)
        capacity = windows_runtime.admission(target)
        (target / 'admission.json').write_text(json.dumps({'capacity': capacity,
            'request_sha256': request_hash, 'workflow_sha256': digest(actual_workflow),
            'source': HEAD, 'source_tree': TREE, 'candidate_tree': CANDIDATE,
            'python': sys.version, 'platform': platform.platform()}, indent=2), encoding='utf-8')
        return
    source, payload, output = (Path(p).resolve() for p in sys.argv[1:4])
    require(payload == directory and source != directory and source != output and
            not output.is_relative_to(source) and not source.is_relative_to(output) and
            not output.is_relative_to(directory) and (source / '.git').is_dir(),
            'isolated source/payload/output paths required')
    output.mkdir(parents=True, exist_ok=True)
    windows_runtime.admission(output)
    spec = json.loads((directory / 'candidate.json').read_text())
    profile = json.loads((directory / 'windows-profile.json').read_text())
    started, receipts = time.monotonic(), []

    def save(name, data):
        (output / name).write_text(json.dumps(data, indent=2), encoding='utf-8')

    archived_inputs = output / 'inputs'
    archived_inputs.mkdir()
    for name in sorted(INPUTS | {'request.json'}):
        (archived_inputs / name).write_bytes((directory / name).read_bytes())
    (archived_inputs / 'actual-workflow.yml').write_bytes(actual_workflow.read_bytes())
    save('host.json', {'python': sys.version, 'executable': sys.executable,
                       'platform': platform.platform(), 'system': platform.system(),
                       'machine': platform.machine()})
    env = {k: os.environ[k] for k in ('PATH', 'SystemRoot', 'WINDIR', 'PATHEXT') if k in os.environ}
    cache = output / 'cache'
    cache.mkdir()
    env.update(GOTOOLCHAIN='local', GOWORK='off', GOENV='off', GOFLAGS=GOFLAGS,
               GOMAXPROCS='2', GOMEMLIMIT='700MiB', CGO_ENABLED='0',
               GOMOD=str(source / 'go.mod'), GIT_DIR=str(source / '.git'),
               GIT_WORK_TREE=str(source), GIT_INDEX_FILE=str(source / '.git/index'),
               GIT_OPTIONAL_LOCKS='0', GOCACHE=str(cache / 'go'),
               GOMODCACHE=str(cache / 'modules'), TEMP=str(cache), TMP=str(cache))

    def command(argv, timeout=900):
        remaining = 1800 - (time.monotonic() - started)
        require(remaining > 0, 'root deadline')
        target = output / ('command-%03d' % len(receipts))
        receipt = windows_runtime.run(argv, str(source), env, target, min(timeout, remaining))
        receipts.append(receipt)
        save('receipts.json', receipts)
        require(receipt['exit'] == 0 and receipt['ok'], 'child command failed: ' + repr(argv))
        return (target / receipt['stdout']['file']).read_text(encoding='utf-8').strip()

    def tracked(count):
        paths = [p for p in command(['git', 'ls-files', '-z']).split('\0') if p]
        require(len(paths) == len(set(paths)) == count, 'tracked path count')
        return paths

    def inputs_unchanged():
        input_gate(directory)
        require(digest(directory / 'request.json') == request_hash, 'request changed')
        workflow_gate(directory)

    def snapshot(label, paths, expected=None, sdkroot=None, sdkbefore=None):
        manifest = file_manifest(source, paths)
        save(label + '-manifest.json', manifest)
        if sdkroot is not None:
            sdk = file_manifest(sdkroot, SDK_PATHS)
            save(label + '-sdk.json', sdk)
            require(sdk == sdkbefore, 'SDK changed at ' + label)
        inputs_unchanged()
        require(expected is None or manifest == expected, 'source changed at ' + label)
        return manifest

    from native_controls import controls
    require(time.monotonic() - started < 1800, 'root deadline')
    native_controls = controls(windows_runtime, output / 'native-controls', source, env)
    require(command(['git', 'rev-parse', 'HEAD']) == HEAD, 'checkout head')
    require(command(['git', 'rev-parse', 'HEAD^{tree}']) == TREE, 'checkout tree')
    require(command(['git', 'status', '--porcelain=v1']) == '', 'dirty source checkout')
    paths = tracked(2703)
    baseline = snapshot('baseline', paths)
    archived_preimages = output / 'preimages'
    archived_preimages.mkdir()
    for name in MODIFIED:
        dest = source / 'cmd/circula' / name
        require(digest(dest) == spec['preimages'][name], 'preimage changed: ' + name)
        (archived_preimages / name).write_bytes(dest.read_bytes())
    require(command(['go', 'version']) == 'go version go1.26.12 windows/amd64', 'SDK version')
    goenv = json.loads(command(['go', 'env', '-json', *GOENV_KEYS]))
    sdkroot = validate_goenv(goenv, source)
    for name in ('go', 'gofmt'):
        require(Path(shutil.which(name, path=env['PATH']) or '').resolve() == sdkroot / ('bin/' + name + '.exe'),
                'PATH tool differs from hashed SDK: ' + name)
    sdkbefore = file_manifest(sdkroot, SDK_PATHS)
    save('sdk-before.json', sdkbefore)
    save('goenv-before.json', goenv)
    go, gofmt = str(sdkroot / 'bin/go.exe'), str(sdkroot / 'bin/gofmt.exe')
    formatting = command([gofmt, '-l', *(str(payload / n) for n in sorted(PAYLOADS))])
    require(receipts[-1]['stderr']['bytes'] == 0, 'gofmt listing stderr must be empty')
    if formatting:
        command([gofmt, '-d', *(str(payload / n) for n in sorted(PAYLOADS))])
    require(formatting == '', 'repair/test input is not gofmt clean')
    snapshot('baseline-after-sdk', paths, baseline, sdkroot, sdkbefore)
    mapping = {name: name for name in MODIFIED} | ADDED
    for name, mapped in mapping.items():
        require(digest(payload / name) == spec['payloads'][name], 'payload changed: ' + name)
        (source / 'cmd/circula' / mapped).write_bytes((payload / name).read_bytes())
    changed = ['cmd/circula/' + mapped for mapped in mapping.values()]
    command(['git', 'add', '--', *changed])
    require(command(['git', 'write-tree']) == CANDIDATE, 'candidate tree mismatch')
    command(['git', 'config', 'user.name', 'Circula Qualification'])
    command(['git', 'config', 'user.email', 'circula-qualification@users.noreply.github.com'])
    command(['git', 'commit', '-m', MESSAGE])
    local_commit = command(['git', 'rev-parse', 'HEAD'])
    require(command(['git', 'rev-list', '--parents', '-n', '1', 'HEAD']) == local_commit + ' ' + HEAD,
            'candidate must have exactly one actual PR-source parent')
    require(command(['git', 'rev-parse', 'HEAD^{tree}']) == CANDIDATE, 'committed candidate tree')
    require(command(['git', 'status', '--porcelain=v1']) == '', 'candidate dirty')
    paths = tracked(2714)
    before = snapshot('candidate-before', paths, sdkroot=sdkroot, sdkbefore=sdkbefore)
    try:
        command([go, 'mod', 'download'])
        command([go, 'mod', 'verify'])
        # One cold SQLite compilation at p=1, before any selected package compilation.
        command([go, 'build', '-p=1', 'modernc.org/sqlite'])
        snapshot('candidate-after-modules', paths, before, sdkroot, sdkbefore)
        package = json.loads(command([go, 'list', '-json', './cmd/circula']))
        validate_go_list(package, source)
        save('native-go-list.json', package)
        command([go, 'test', '-c', '-o', str(cache / 'qualified.test.exe'), './cmd/circula'])
        snapshot('candidate-after-compile', paths, before, sdkroot, sdkbefore)
        pattern = '^(' + '|'.join(profile['selected_roots']) + ')$'
        text = command([go, 'test', '-json', '-count=1', '-parallel=2', '-timeout=10m',
                        '-run', pattern, './cmd/circula'])
        summary = validate([json.loads(line) for line in text.splitlines()],
                           profile['selected_roots'], profile['required_subtests'])
        save('normal-summary.json', summary)
    finally:
        snapshot('candidate-after', paths, before, sdkroot, sdkbefore)
    afterenv = json.loads(command([go, 'env', '-json', *GOENV_KEYS]))
    save('goenv-after.json', afterenv)
    require(afterenv == goenv, 'Go runtime/module binding changed')
    require(command([go, 'version']) == 'go version go1.26.12 windows/amd64', 'SDK version changed')
    require(command(['git', 'status', '--porcelain=v1']) == '', 'final dirty source')
    require(command(['git', 'rev-parse', 'HEAD']) == local_commit and
            command(['git', 'rev-parse', 'HEAD^{tree}']) == CANDIDATE, 'final candidate changed')
    snapshot('candidate-final', tracked(2714), before, sdkroot, sdkbefore)
    require(time.monotonic() - started < 1800, 'root deadline')
    save('result.json', {'status': 'PASS_SELECTED_UNKNOWN_LINK_CALLERS_WINDOWS_NATIVE_NORMAL',
        'platform': platform.platform(), 'python': sys.version, 'source': HEAD,
        'baseline_tree': TREE, 'candidate_tree': CANDIDATE, 'runner_local_commit': local_commit,
        'runner_commit_published': False, 'summary': summary, 'native_windows_executed': True,
        'race_executed': False, 'native_runtime_controls': list(native_controls),
        'dedicated_reparse_error_controls_executed': True,
        'control_scope': 'public probe helper refusal only; no backend reparse/junction/path-race/arbitrary-ACL/full-suite/formal/protection/main-merge guarantee',
        'source_baseline': baseline, 'source_candidate': before, 'sdk_six_files': sdkbefore,
        'input_request': request, 'seconds': time.monotonic() - started})


if __name__ == '__main__':
    main()
