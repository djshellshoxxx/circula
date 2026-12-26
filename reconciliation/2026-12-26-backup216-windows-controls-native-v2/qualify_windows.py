"""Prepared native Windows public-probe supplement qualification over COMPLETE11; no activation/E2E."""
import hashlib
import json
import os
from pathlib import Path
import platform
import sys
import time

HEAD = '6e7c999b7c02ff4f3f85256b68235c8f923a921f'
TREE = '5ab754376332c0ca38c0925766450594730c73a0'
CANDIDATE = '2eeb7032bc78097306e6d8286a9c1a5065110eb4'


def digest(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def input_gate(directory):
    directory = Path(directory)
    request = json.loads((directory / 'request.json').read_text())
    require(request['status'] == 'OPEN' and request['launch_authorized'] is True,
            'profile not open')
    require(request['source'] == HEAD and request['candidate_tree'] == CANDIDATE,
            'wrong source or candidate')
    required = {'qualify_windows.py', 'windows_runtime.py', 'windows_results.py',
                'windows-profile.json', 'candidate.json', 'workflow.yml', 'native_controls.py',
                'zz_probe_windows_controls_test.go'}
    require(set(request['input_sha256']) == required, 'incomplete input pin set')
    for name, expected in request['input_sha256'].items():
        require(Path(name).name == name and digest(directory / name) == expected,
                'input binding failed: ' + name)
    return request


def file_manifest(source, paths):
    result = {}
    for path in paths:
        p = source / path
        require(p.is_file() and not p.is_symlink(), 'nonregular source: ' + path)
        result[path] = digest(p)
    return result


def main():
    require(os.name == 'nt' and sys.platform == 'win32', 'native Windows required')
    import windows_runtime
    from windows_results import validate
    directory = Path(__file__).resolve().parent
    request = input_gate(directory)
    request_hash = digest(directory / 'request.json')
    actual_workflow = directory.parents[1] / '.github/workflows/circula-backup216-windows-controls-native-v2.yml'
    require(digest(actual_workflow) == digest(directory / 'workflow.yml'), 'executed workflow mismatch')
    if sys.argv[1] == '--admit':
        Path(sys.argv[2]).mkdir(parents=True, exist_ok=True)
        windows_runtime.admission(Path(sys.argv[2]))
        return
    source = Path(sys.argv[1]).resolve()
    payload = Path(sys.argv[2]).resolve()
    output = Path(sys.argv[3]).resolve()
    output.mkdir(parents=True, exist_ok=True)
    windows_runtime.admission(output)
    archived_inputs = output / 'inputs'
    archived_inputs.mkdir()
    for name in list(request['input_sha256']) + ['request.json']:
        (archived_inputs / name).write_bytes((directory / name).read_bytes())
    (archived_inputs / 'actual-workflow.yml').write_bytes(actual_workflow.read_bytes())
    spec = json.loads((directory / 'candidate.json').read_text())
    profile = json.loads((directory / 'windows-profile.json').read_text())
    require(spec['baseline'] == HEAD and spec['baseline_tree'] == TREE and
            spec['candidate_tree'] == CANDIDATE, 'candidate metadata mismatch')
    started = time.monotonic()
    receipts = []
    env = {k: os.environ[k] for k in ('PATH', 'SystemRoot', 'WINDIR', 'PATHEXT') if k in os.environ}
    cache = output / 'cache'
    cache.mkdir()
    env.update(GOTOOLCHAIN='local', GOWORK='off', GOENV='off',
               GOFLAGS='-buildvcs=true -mod=readonly -p=2', GOMAXPROCS='2',
               GOMEMLIMIT='700MiB', CGO_ENABLED='0',
               GIT_DIR=str(source / '.git'), GIT_WORK_TREE=str(source),
               GIT_INDEX_FILE=str(source / '.git/index'),
               GIT_OPTIONAL_LOCKS='0', GOCACHE=str(cache / 'go'),
               GOMODCACHE=str(cache / 'modules'), TEMP=str(cache), TMP=str(cache))

    def command(argv, timeout=900):
        require(time.monotonic() - started < 1800, 'root deadline')
        target = output / ('command-%03d' % len(receipts))
        remaining = 1800 - (time.monotonic() - started)
        receipt = windows_runtime.run(argv, str(source), env, target, min(timeout, remaining))
        receipts.append(receipt)
        (output / 'receipts.json').write_text(json.dumps(receipts, indent=2), encoding='utf-8')
        require(receipt['exit'] == 0 and receipt['ok'], 'child command failed: ' + repr(argv))
        return (target / receipt['stdout']['file']).read_text(encoding='utf-8').strip()

    from native_controls import controls
    native_controls = controls(windows_runtime, output / 'native-controls', source, env)
    require(command(['git', 'rev-parse', 'HEAD']) == HEAD, 'checkout head')
    require(command(['git', 'rev-parse', 'HEAD^{tree}']) == TREE, 'checkout tree')
    require(command(['git', 'status', '--porcelain=v1']) == '', 'dirty source checkout')
    paths = command(['git', 'ls-files']).splitlines()
    require(len(paths) == 2703, 'baseline tracked count')
    baseline = file_manifest(source, paths)
    (output / 'baseline-manifest.json').write_text(json.dumps(baseline, indent=2), encoding='utf-8')
    archived_preimages = output / 'preimages'
    archived_preimages.mkdir()
    for name in spec['modified']:
        dest = source / 'cmd' / 'circula' / name
        require(digest(dest) == spec['preimages'][name], 'preimage changed: ' + name)
        (archived_preimages / name).write_bytes(dest.read_bytes())
    mapping = {name: name for name in spec['modified']}
    mapping.update(spec['added'])
    for name, mapped in mapping.items():
        require(digest(payload / name) == spec['payloads'][name], 'payload changed: ' + name)
        (source / 'cmd' / 'circula' / mapped).write_bytes((payload / name).read_bytes())
    changed = ['cmd/circula/' + mapped for mapped in mapping.values()]
    require(command(['gofmt', '-l'] + changed) == '', 'source formatting')
    command(['git', 'add', '--'] + changed)
    require(command(['git', 'write-tree']) == CANDIDATE, 'candidate tree mismatch')
    command(['git', 'config', 'user.name', 'Circula Qualification'])
    command(['git', 'config', 'user.email', 'circula-qualification@users.noreply.github.com'])
    command(['git', 'commit', '-m', 'Qualify Windows public probe controls over COMPLETE11'])
    local_commit = command(['git', 'rev-parse', 'HEAD'])
    require(command(['git', 'rev-parse', 'HEAD^']) == HEAD, 'candidate parent mismatch')
    require(command(['git', 'status', '--porcelain=v1']) == '', 'candidate dirty')
    paths = command(['git', 'ls-files']).splitlines()
    require(len(paths) == 2706, 'candidate tracked count')
    before = file_manifest(source, paths)
    (output / 'candidate-before-manifest.json').write_text(json.dumps(before, indent=2), encoding='utf-8')
    goenv = json.loads(command(['go', 'env', '-json', 'GOMOD', 'GOROOT', 'GOOS', 'GOARCH', 'CGO_ENABLED']))
    require(Path(goenv['GOMOD']).resolve() == source / 'go.mod', 'wrong GOMOD')
    require(goenv['GOOS'] == 'windows' and goenv['GOARCH'] == 'amd64' and
            goenv['CGO_ENABLED'] == '0', 'wrong native target')
    require(command(['go', 'version']).startswith('go version go1.26.12 windows/amd64'), 'SDK version')
    sdkroot = Path(goenv['GOROOT'])
    sdkpaths = ['VERSION', 'go.env', 'bin/go.exe', 'bin/gofmt.exe',
                'pkg/tool/windows_amd64/compile.exe', 'pkg/tool/windows_amd64/link.exe']
    sdkbefore = file_manifest(sdkroot, sdkpaths)
    (output / 'sdk-before.json').write_text(json.dumps(sdkbefore, indent=2), encoding='utf-8')
    command(['go', 'mod', 'download'])
    require(file_manifest(source, paths) == before, 'source changed while downloading modules')
    pattern = '^(' + '|'.join(profile['selected_roots']) + ')$'
    try:
        text = command(['go', 'test', '-json', '-count=1', '-timeout=10m', '-run', pattern, './cmd/circula'])
    finally:
        (output / 'candidate-after-manifest.json').write_text(json.dumps(file_manifest(source, paths), indent=2), encoding='utf-8')
        (output / 'sdk-after.json').write_text(json.dumps(file_manifest(sdkroot, sdkpaths), indent=2), encoding='utf-8')
    events = [json.loads(line) for line in text.splitlines()]
    summary = validate(events, profile['selected_roots'], profile['required_subtests'])
    require(file_manifest(source, paths) == before, 'source changed during test')
    require(file_manifest(sdkroot, sdkpaths) == sdkbefore, 'SDK changed during test')
    require(command(['git', 'status', '--porcelain=v1']) == '', 'final dirty source')
    input_gate(directory)
    require(digest(directory / 'request.json') == request_hash, 'request changed')
    result = {'status': 'PASS_NEW_WINDOWS_PUBLIC_PROBE_CONTROLS', 'platform': platform.platform(),
              'source': HEAD, 'candidate_tree': CANDIDATE, 'runner_local_commit': local_commit,
              'runner_commit_published': False, 'summary': summary,
              'native_windows_executed': True, 'race_executed': False, 'native_runtime_controls': list(native_controls),
              'dedicated_reparse_error_controls_executed': True,
              'control_scope': 'public probe helper refusal only; no backend reparse branch, junction or path-race guarantee',
              'source_baseline': baseline, 'source_candidate': before, 'sdk_six_files': sdkbefore,
              'input_request': request, 'seconds': time.monotonic() - started}
    (output / 'result.json').write_text(json.dumps(result, indent=2), encoding='utf-8')


if __name__ == '__main__':
    main()
