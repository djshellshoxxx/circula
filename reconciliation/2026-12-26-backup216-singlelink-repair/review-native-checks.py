"""Independent original Windows artifact/RAW review. Never runs Go/SDK/native controllers."""
import ast
from collections import Counter
import hashlib
import importlib.util
import json
import math
from pathlib import Path, PurePosixPath, PureWindowsPath
import re
import stat
import zipfile

ROOT = Path(__file__).resolve().parent
OLD = ROOT.parent / 'circula-backup216-removal-windows-native-20261226'
LAUNCH = 'f80210ce0818ebedb0ce4b4717e75d0284b306fc'
SOURCE = '6e7c999b7c02ff4f3f85256b68235c8f923a921f'
TREE = '5ab754376332c0ca38c0925766450594730c73a0'
CANDIDATE = '942eb30bec25c5a236aaeb8d6af31b91702f837a'
OPEN_SHA = '9061d826e4192b292a0c4a09f490744b07a976963617716b4c327ae2638433a7'


def sha(data):
    return hashlib.sha256(data).hexdigest()


def binding(path):
    data = path.read_bytes()
    return {'bytes': len(data), 'sha256': sha(data)}


def pairs(items):
    result = {}
    for key, value in items:
        assert key not in result, 'duplicate JSON key'
        result[key] = value
    return result


def strict(data):
    return json.loads(data, object_pairs_hook=pairs,
                      parse_constant=lambda value: (_ for _ in ()).throw(ValueError(value)))


def win(value):
    return PureWindowsPath(value)


def main():
    zip_path = ROOT / 'original-artifact.zip'
    assert binding(zip_path) == {'bytes': 1402786, 'sha256': '198232dbc24d9084644bedd06cfb67275f6c3f69e5da7d966ab1f3d99015e528'}
    log_path = ROOT / 'native-job.log'
    assert binding(log_path) == {'bytes': 36467, 'sha256': 'ba17d8f15dbcf44164bbb3a96c5a67ac79a61108f683e6eec90bb01014ae967d'}
    log = log_path.read_bytes().decode('utf-8-sig')
    assert len(log.splitlines()) == 396 and '##[error]' not in log and '##[warning]' not in log
    with zipfile.ZipFile(zip_path) as archive:
        entries = archive.infolist()
        names = [entry.filename for entry in entries]
        assert len(names) == len(set(names)) == len(set(name.casefold() for name in names)) == 159
        assert archive.testzip() is None
        contents = {}
        for entry in entries:
            name = entry.filename
            path = PurePosixPath(name)
            assert not path.is_absolute() and '..' not in path.parts and '\\' not in name and ':' not in name
            assert not entry.is_dir() and not stat.S_ISLNK(entry.external_attr >> 16)
            data = archive.read(entry)
            assert len(data) == entry.file_size
            local = ROOT / 'native' / name
            assert stat.S_ISREG(local.lstat().st_mode) and local.read_bytes() == data
            assert stat.S_IMODE(local.stat().st_mode) == 0o600
            contents[name] = data
    assert stat.S_IMODE((ROOT / 'native').stat().st_mode) == 0o700
    assert stat.S_IMODE(zip_path.stat().st_mode) == stat.S_IMODE(log_path.stat().st_mode) == 0o600
    jsons = {name: strict(data) for name, data in contents.items() if name.endswith('.json')}
    before_review = strict((ROOT / 'review-prelaunch-checks.json').read_bytes())
    source_review = strict((ROOT / 'review.json').read_bytes())
    request = jsons['inputs/request.json']
    assert len(contents['inputs/request.json']) == 3331 and sha(contents['inputs/request.json']) == OPEN_SHA
    assert request['status'] == 'OPEN' and request['launch_authorized'] is True
    assert request['source'] == SOURCE and request['source_tree'] == TREE and request['candidate_tree'] == CANDIDATE
    assert len(request['input_sha256']) == 24
    expected_inputs = set(request['input_sha256']) | {'request.json', 'actual-workflow.yml'}
    assert {name.removeprefix('inputs/') for name in names if name.startswith('inputs/')} == expected_inputs
    for name, expected in request['input_sha256'].items():
        assert sha(contents['inputs/' + name]) == expected == before_review['frozen_profile_files'][name]['sha256']
    assert contents['inputs/workflow.yml'] == contents['inputs/actual-workflow.yml']
    assert sha(contents['inputs/workflow.yml']) == '9afc17c2eaaa607f702e6b10a3a593cd77f3905e93b67a1c8792b38c7594a2e4'
    assert (ROOT / 'native-profile/executed-request.json').read_bytes() == contents['inputs/request.json']
    spec = jsons['inputs/candidate.json']
    profile = jsons['inputs/windows-profile.json']
    assert spec['baseline'] == SOURCE and spec['baseline_tree'] == TREE and spec['candidate_tree'] == CANDIDATE
    assert spec['tracked_paths'] == 2710 and spec['baseline_tracked_paths'] == 2703 and spec['payload_count'] == 17
    assert len(spec['modified']) == 10 and len(spec['added']) == 7
    mapping = {name: name for name in spec['modified']} | spec['added']
    assert len(mapping) == len(set(mapping.values())) == 17
    baseline = jsons['baseline-manifest.json']
    candidate = jsons['candidate-before-manifest.json']
    assert len(baseline) == 2703 and len(candidate) == 2710
    assert jsons['baseline-after-sdk-manifest.json'] == baseline
    assert baseline == strict((OLD / 'native/baseline-manifest.json').read_bytes())
    original = {f['path']: f for f in strict((ROOT / 'audit/source-go.json').read_bytes())['files']}
    for path, entry in original.items():
        assert baseline[path] == sha(entry['content'].encode())
    for name in ('go.mod', 'go.sum'):
        assert baseline[name] == sha((ROOT / 'native-profile' / ('readback-' + name)).read_bytes())
    expected_candidate = dict(baseline)
    payloads = {}
    for name, destination in mapping.items():
        data = contents['inputs/' + name]
        assert sha(data) == spec['payloads'][name]
        expected_candidate['cmd/circula/' + destination] = sha(data)
        payloads[name] = {'destination': 'cmd/circula/' + destination, 'bytes': len(data), 'sha256': sha(data)}
    assert candidate == expected_candidate
    assert set(candidate) - set(baseline) == {'cmd/circula/' + name for name in spec['added'].values()}
    assert {name for name in baseline if baseline[name] != candidate[name]} == {'cmd/circula/' + name for name in spec['modified']}
    assert len(set(baseline) - {'cmd/circula/' + name for name in spec['modified']}) == 2693
    for name in ('candidate-after-modules-manifest.json', 'candidate-after-compile-manifest.json',
                 'candidate-after-manifest.json', 'candidate-final-manifest.json'):
        assert jsons[name] == candidate
    assert {name.removeprefix('preimages/') for name in names if name.startswith('preimages/')} == set(spec['modified'])
    for name, expected in spec['preimages'].items():
        data = contents['preimages/' + name]
        assert sha(data) == expected == baseline['cmd/circula/' + name]
        assert data == original['cmd/circula/' + name]['content'].encode()
    sdk = jsons['sdk-before.json']
    sdk_names = {'VERSION', 'go.env', 'bin/go.exe', 'bin/gofmt.exe', 'pkg/tool/windows_amd64/compile.exe', 'pkg/tool/windows_amd64/link.exe'}
    assert set(sdk) == sdk_names and all(re.fullmatch('[0-9a-f]{64}', value) for value in sdk.values())
    for name in ('baseline-after-sdk-sdk.json', 'candidate-before-sdk.json', 'candidate-after-modules-sdk.json',
                 'candidate-after-compile-sdk.json', 'candidate-after-sdk.json', 'candidate-final-sdk.json'):
        assert jsons[name] == sdk
    result = jsons['result.json']
    assert result['status'] == 'PASS_SELECTED_SINGLELINK_WINDOWS_NATIVE_NORMAL'
    assert result['source'] == SOURCE and result['baseline_tree'] == TREE and result['candidate_tree'] == CANDIDATE
    assert result['source_baseline'] == baseline and result['source_candidate'] == candidate and result['sdk_six_files'] == sdk
    assert result['input_request'] == request and result['native_windows_executed'] is True
    assert result['race_executed'] is False and result['runner_commit_published'] is False
    assert math.isfinite(result['seconds']) and 0 < result['seconds'] < 1800
    host = jsons['host.json']
    assert host['system'] == 'Windows' and host['machine'] == 'AMD64'
    assert host['python'] == result['python'] and host['platform'] == result['platform']
    admission = jsons['admission.json']
    assert admission['request_sha256'] == OPEN_SHA and admission['workflow_sha256'] == sha(contents['inputs/workflow.yml'])
    assert admission['source'] == SOURCE and admission['source_tree'] == TREE and admission['candidate_tree'] == CANDIDATE
    assert admission['python'] == host['python'] and admission['platform'] == host['platform']
    receipts = jsons['receipts.json']
    assert len(receipts) == 29
    source_path = win(receipts[0]['cwd'])
    assert source_path == win(r'D:\a\circula\circula\source')
    raw_bindings = {}
    receipt_bindings = {}

    def receipt(folder, value, kind):
        assert jsons[folder + '/receipt.json'] == value
        assert win(value['cwd']) == source_path
        assert value['job_assigned'] is True and value['job_empty_confirmed'] is True and value['cleanup_errors'] == []
        assert value['poll_seconds'] == 0.2 and value['spawn_assignment_window'] is True
        assert value['admission']['disk'] >= 1024**3 and value['admission']['memory'] >= 7 * 1024**3 // 2
        assert value['minima']['disk'] >= 512 * 1024**2 and value['minima']['memory'] >= 2 * 1024**3
        assert math.isfinite(value['seconds']) and value['seconds'] >= 0
        for stream in ('stdout', 'stderr'):
            expected = value[stream]
            assert expected['file'] == stream + '.raw'
            name = folder + '/' + expected['file']
            data = contents[name]
            assert len(data) == expected['bytes'] and sha(data) == expected['sha256']
            raw_bindings[name] = {'bytes': len(data), 'sha256': sha(data)}
        receipt_bindings[folder] = {'kind': kind, 'exit': value['exit'], 'ok': value['ok'], 'error': value['error'],
                                    'seconds': value['seconds'], 'sha256': sha(contents[folder + '/receipt.json'])}

    for index, value in enumerate(receipts):
        receipt('command-%03d' % index, value, 'controller-command')
        assert value['exit'] == 0 and value['ok'] is True and value['error'] is None
        assert value['output_budget'] == 128 * 1024**2
    controls = jsons['native-controls/controls.json']
    assert set(controls) == set(result['native_runtime_controls']) == {'positive', 'descendant', 'timeout', 'output'}
    for name, value in controls.items():
        receipt('native-controls/' + name, value, 'native-helper')
        assert win(value['argv'][0]) == win(host['executable']) and value['argv'][1] == '-u'
        assert value['argv'][-2] == name and win(value['argv'][2]).name == 'native_controls.py'
        assert b'NATIVE_CONTROL_READY' in contents['native-controls/' + name + '/stdout.raw']
        assert value['stderr']['bytes'] == 0
        if name in ('positive', 'descendant'):
            assert value['exit'] == 0 and value['ok'] is True and value['error'] is None
        else:
            error = 'TimeoutError: child deadline exceeded' if name == 'timeout' else 'RuntimeError: combined RAW output budget exceeded'
            assert value['exit'] == 125 and value['ok'] is False and value['error'] == error
        assert value['output_budget'] == (1024 if name == 'output' else 128 * 1024**2)
    assert float(contents['native-controls/descendant-marker.txt']) > 0
    assert len(raw_bindings) == 66 and sum(v['bytes'] for v in raw_bindings.values()) == 487222
    assert len(receipt_bindings) == 33
    stderr_names = [name for name, value in raw_bindings.items() if name.endswith('stderr.raw') and value['bytes']]
    assert stderr_names == ['command-007/stderr.raw'] and len(contents[stderr_names[0]]) == 2160
    warning_lines = contents[stderr_names[0]].decode().splitlines()
    warning_paths = []
    for line in warning_lines:
        match = re.fullmatch(r"warning: in the working copy of '([^']+)', LF will be replaced by CRLF the next time Git touches it", line)
        assert match
        warning_paths.append(match[1])
    assert len(warning_paths) == len(set(warning_paths)) == 17
    assert set(warning_paths) == {'cmd/circula/' + name for name in mapping.values()}

    def output(index):
        return contents['command-%03d/stdout.raw' % index].decode('utf-8').strip()

    assert receipts[0]['argv'] == ['git', 'rev-parse', 'HEAD'] and output(0) == SOURCE
    assert receipts[1]['argv'] == ['git', 'rev-parse', 'HEAD^{tree}'] and output(1) == TREE
    assert receipts[2]['argv'] == ['git', 'status', '--porcelain=v1'] and output(2) == ''
    for index, manifest in ((3, baseline), (16, candidate), (28, candidate)):
        assert receipts[index]['argv'] == ['git', 'ls-files', '-z']
        paths = [value for value in output(index).split('\0') if value]
        assert len(paths) == len(set(paths)) == len(manifest) and set(paths) == set(manifest)
    assert receipts[4]['argv'] == ['go', 'version'] and output(4) == output(24) == 'go version go1.26.12 windows/amd64'
    env_before = jsons['goenv-before.json']
    assert env_before == jsons['goenv-after.json'] == strict(contents['command-005/stdout.raw']) == strict(contents['command-023/stdout.raw'])
    assert env_before['GOOS'] == env_before['GOHOSTOS'] == 'windows'
    assert env_before['GOARCH'] == env_before['GOHOSTARCH'] == 'amd64'
    assert env_before['CGO_ENABLED'] == '0' and env_before['GOVERSION'] == 'go1.26.12'
    assert env_before['GOTOOLCHAIN'] == 'local' and env_before['GOWORK'] == 'off'
    assert env_before['GOFLAGS'] == '-buildvcs=true -mod=readonly -p=2'
    assert win(env_before['GOMOD']) == source_path / 'go.mod'
    sdk_path = win(env_before['GOROOT'])
    assert win(env_before['GOTOOLDIR']) == sdk_path / 'pkg/tool/windows_amd64'
    assert receipts[5]['argv'][1:] == receipts[23]['argv'][1:] == ['env', '-json', 'GOMOD', 'GOROOT', 'GOOS', 'GOARCH', 'GOHOSTOS', 'GOHOSTARCH', 'CGO_ENABLED', 'GOVERSION', 'GOTOOLCHAIN', 'GOFLAGS', 'GOTOOLDIR', 'GOWORK']
    assert win(receipts[6]['argv'][0]) == sdk_path / 'bin/gofmt.exe' and receipts[6]['argv'][1] == '-l'
    assert [win(name).name for name in receipts[6]['argv'][2:]] == sorted(mapping)
    assert output(6) == '' and receipts[6]['stderr']['bytes'] == 0
    assert receipts[7]['argv'][:3] == ['git', 'add', '--'] and set(receipts[7]['argv'][3:]) == {'cmd/circula/' + name for name in mapping.values()}
    assert len(receipts[7]['argv'][3:]) == 17
    assert receipts[8]['argv'] == ['git', 'write-tree'] and output(8) == CANDIDATE
    assert receipts[9]['argv'] == ['git', 'config', 'user.name', 'Circula Qualification']
    assert receipts[10]['argv'] == ['git', 'config', 'user.email', 'circula-qualification@users.noreply.github.com']
    assert receipts[11]['argv'] == ['git', 'commit', '-m', request['launch_message']]
    local = result['runner_local_commit']
    assert re.fullmatch('[0-9a-f]{40}', local) and local != SOURCE
    for index in (12, 26):
        assert receipts[index]['argv'] == ['git', 'rev-parse', 'HEAD'] and output(index) == local
    assert receipts[13]['argv'] == ['git', 'rev-list', '--parents', '-n', '1', 'HEAD'] and output(13) == local + ' ' + SOURCE
    for index in (14, 27):
        assert receipts[index]['argv'] == ['git', 'rev-parse', 'HEAD^{tree}'] and output(index) == CANDIDATE
    for index in (15, 25):
        assert receipts[index]['argv'] == ['git', 'status', '--porcelain=v1'] and output(index) == ''
    for index in range(17, 25):
        assert win(receipts[index]['argv'][0]) == sdk_path / 'bin/go.exe'
    assert receipts[17]['argv'][1:] == ['mod', 'download'] and output(17) == ''
    assert receipts[18]['argv'][1:] == ['mod', 'verify'] and output(18) == 'all modules verified'
    assert receipts[19]['argv'][1:] == ['build', '-p=1', 'modernc.org/sqlite'] and output(19) == ''
    assert receipts[20]['argv'][1:] == ['list', '-json', './cmd/circula']
    package = jsons['native-go-list.json']
    assert package == strict(contents['command-020/stdout.raw'])
    assert package['ImportPath'] == 'github.com/djshellshoxxx/circula/cmd/circula' and package['Name'] == 'main'
    assert win(package['Dir']) == source_path / 'cmd/circula'
    module = package['Module']
    assert module['Main'] is True and module['Path'] == 'github.com/djshellshoxxx/circula' and module['GoVersion'] == '1.26.12'
    assert win(module['Dir']) == source_path and win(module['GoMod']) == source_path / 'go.mod'
    assert not package.get('Error') and not package.get('Incomplete') and not module.get('Replace')
    for key in ('GoFiles', 'TestGoFiles', 'IgnoredGoFiles'):
        assert len(package[key]) == len(set(package[key]))
    requirements = profile['native_go_list_required']
    assert set(requirements['GoFiles_require']) <= set(package['GoFiles'])
    assert not set(requirements['GoFiles_exclude']) & set(package['GoFiles'])
    assert set(requirements['GoFiles_exclude']) <= set(package['IgnoredGoFiles'])
    assert set(requirements['TestGoFiles_require']) <= set(package['TestGoFiles'])
    assert not set(requirements['TestGoFiles_exclude']) & set(package['TestGoFiles'])
    assert set(requirements['TestGoFiles_exclude']) <= set(package['IgnoredGoFiles'])
    assert {'fileident_link_windows.go', 'fileident_other.go', 'backupcrypt.go'} <= set(package['GoFiles'])
    assert {'backup_path_hardening_test.go', 'zz_singlelink_windows_test.go'} <= set(package['TestGoFiles'])
    assert {'fileident_link_other.go', 'fileident_unix.go'} <= set(package['IgnoredGoFiles'])
    assert set(package['GoFiles']) | set(package['TestGoFiles']) | set(package['IgnoredGoFiles']) == {
        PurePosixPath(name).name for name in candidate if name.startswith('cmd/circula/') and name.count('/') == 2 and name.endswith('.go')}
    assert receipts[21]['argv'][1:4] == ['test', '-c', '-o'] and receipts[21]['argv'][-1] == './cmd/circula' and output(21) == ''
    assert receipts[22]['argv'][1:] == ['test', '-json', '-count=1', '-parallel=2', '-timeout=10m', '-run', '^(' + '|'.join(profile['selected_roots']) + ')$', './cmd/circula']
    assert receipts[24]['argv'][1:] == ['version']
    events = [strict(line) for line in contents['command-022/stdout.raw'].splitlines()]
    assert len(events) == 266 and all(event['Package'] == package['ImportPath'] for event in events)
    actions = Counter(event['Action'] for event in events)
    assert actions == {'start': 1, 'run': 65, 'output': 134, 'pass': 65, 'skip': 1}
    starts = [event['Test'] for event in events if event['Action'] == 'run']
    terminals = [event for event in events if event['Action'] in ('pass', 'skip', 'fail')]
    ended = {event['Test']: event['Action'] for event in terminals if event.get('Test')}
    expected = set(profile['selected_roots']) - {profile['build_excluded']} | set(profile['required_subtests'])
    assert len(starts) == len(set(starts)) == len(ended) == 65 and set(starts) == set(ended) == expected
    assert {name for name, action in ended.items() if action == 'skip'} == {profile['explicit_skip']}
    assert sum('/' not in name and action == 'pass' for name, action in ended.items()) == 29
    assert sum('/' in name and action == 'pass' for name, action in ended.items()) == 35
    assert len(terminals) == 66 and len([event for event in terminals if not event.get('Test')]) == 1
    assert events[0]['Action'] == 'start' and events[-1]['Action'] == 'pass' and not events[-1].get('Test')
    required_roots = ['TestZeroFileRefusesReplacedName', 'TestZeroFileLeavesWindowsHardLinkedDataIntact',
                      'TestRetentionRemovalRejectsNonregularAndHardlinkOverwrite', 'TestRetentionRemovalCheckedHelper',
                      'TestRetentionRemovalFullPositiveControl', 'TestWindowsProbePreservesAccessDenied']
    for name in required_roots:
        assert ended[name] == 'pass'
    assert sha(contents['inputs/zz_singlelink_windows_test.go']) == source_review['new_test']['sha256']
    assert baseline['cmd/circula/backup_path_hardening_test.go'] == candidate['cmd/circula/backup_path_hardening_test.go'] == 'fe0f3f67bff022b81abda2b74a62c45faca1ae6d6b8725e86507073b26c51100'
    oracle_path = ROOT / 'native-profile/windows_results.py'
    assert sha(oracle_path.read_bytes()) == request['input_sha256']['windows_results.py']
    module_spec = importlib.util.spec_from_file_location('reviewed_native_oracle', oracle_path)
    oracle = importlib.util.module_from_spec(module_spec)
    module_spec.loader.exec_module(oracle)
    summary = oracle.validate(events, profile['selected_roots'], profile['required_subtests'])
    assert summary == jsons['normal-summary.json'] == result['summary']
    assert summary['native_execution_claim'] is False
    api_run = strict((ROOT / 'review-native-api-run.json').read_bytes())
    api_jobs = strict((ROOT / 'review-native-api-jobs.json').read_bytes())
    api_artifacts = strict((ROOT / 'review-native-api-artifacts.json').read_bytes())
    assert api_run['id'] == 52029321775 and api_run['head_sha'] == LAUNCH and api_run['run_attempt'] == 1
    assert api_run['status'] == 'completed' and api_run['conclusion'] == 'success' and api_run['event'] == 'push'
    assert api_run['path'] == request['workflow'] and api_run['head_commit']['tree_id'] == '86dd0b56d98a645bb12f533841270df64b8ad4e7'
    assert api_jobs['total_count'] == len(api_jobs['jobs']) == 1
    job = api_jobs['jobs'][0]
    assert job['id'] == 160871685949 and job['run_id'] == api_run['id'] and job['head_sha'] == LAUNCH
    assert job['run_attempt'] == 1 and job['conclusion'] == 'success' and job['labels'] == ['windows-2022']
    assert all(step['status'] == 'completed' and step['conclusion'] == 'success' for step in job['steps'])
    assert api_artifacts['total_count'] == len(api_artifacts['artifacts']) == 1
    artifact = api_artifacts['artifacts'][0]
    assert artifact['id'] == 17943279831 and artifact['size_in_bytes'] == 1402786
    assert artifact['digest'] == 'sha256:' + binding(zip_path)['sha256'] and artifact['expired'] is False
    assert artifact['workflow_run']['id'] == api_run['id'] and artifact['workflow_run']['head_sha'] == LAUNCH
    assert LAUNCH in log and SOURCE in log and '159 files uploaded' in log
    assert 'Uploaded bytes 1402786' in log and binding(zip_path)['sha256'] in log and 'Artifact ID 17943279831' in log
    assert log.index('qualify_windows.py --admit') < log.index('##[group]Run actions/setup-go@') < log.index('qualify_windows.py source tools/') < log.index('##[group]Run actions/upload-artifact@')
    closed = strict((ROOT / 'native-profile/request.json').read_bytes())
    assert closed['status'] == 'CLOSED' and closed['launch_authorized'] is False
    assert {key for key in request if request[key] != closed[key]} == {'status', 'launch_authorized'} and set(closed) == set(request)
    assert binding(ROOT / 'native-profile/request.json')['sha256'] == '9625502d8d14986073189b8629690297af4278347c546992218478078704d671'
    closure = (ROOT / 'closure-workflow.yml').read_bytes()
    executed_workflow = contents['inputs/actual-workflow.yml']
    condition = "if: github.event.head_commit.message == '" + request['launch_message'] + "'"
    guarded = "if: github.sha == '" + LAUNCH + "' && github.event.head_commit.message == '" + request['launch_message'] + "'"
    assert executed_workflow.count(condition.encode()) == 1
    assert closure == executed_workflow.replace(condition.encode(), guarded.encode(), 1)
    assert sha(closure) == '19db5c81093bf30da1b7b3f4624058c54b75f66d5b7c175cf0d7a6d6d53fbf3c'
    assert (ROOT / 'native-profile/workflow.yml').read_bytes() == executed_workflow
    root_evidence = strict((ROOT / 'evidence.json').read_bytes())
    assert root_evidence['run'] == api_run['id'] and root_evidence['job'] == job['id'] and root_evidence['artifact'] == artifact['id']
    assert root_evidence['complete_RAW_bytes'] == sum(value['bytes'] for value in raw_bindings.values())
    assert root_evidence['go_events'] == len(events) and root_evidence['candidate_tree'] == CANDIDATE
    assert root_evidence['formal'] is False and root_evidence['adopted'] is False and root_evidence['merged'] is False
    report = {'status': 'INDEPENDENT_SELECTED_WINDOWS_NATIVE_ARTIFACT_REVIEW_PASS',
              'run': api_run['id'], 'job': job['id'], 'artifact': artifact['id'], 'attempt': 1, 'launch': LAUNCH,
              'source': SOURCE, 'source_tree': TREE, 'candidate_tree': CANDIDATE,
              'zip': {**binding(zip_path), 'safe_unique_crc_members': 159, 'private_exact_extraction': True},
              'log': {**binding(log_path), 'UTF8_lines': 396},
              'api_snapshots': {name: binding(ROOT / name) for name in ('review-native-api-run.json', 'review-native-api-jobs.json', 'review-native-api-artifacts.json')},
              'api_bounds': 'Fresh connector JSON snapshots, not raw HTTP transport. Individual artifact endpoint was unsupported; supported run artifact collection verified total_count1 and exact ID/digest.',
              'members': {name: {'bytes': len(data), 'sha256': sha(data)} for name, data in sorted(contents.items())},
              'commands': 29, 'native_helpers': 4, 'receipt_count': 33, 'receipt_bindings': receipt_bindings,
              'raw_stream_count': 66, 'raw_bytes': 487222, 'raw_bindings': raw_bindings,
              'stderr_classification': {'command-007': {'bytes': 2160, 'warning_count': 17, 'only_future_touch_LF_to_CRLF': True}},
              'archived_input_bindings': 26, 'preimages_original6e7': 10, 'payloads': payloads,
              'baseline_paths': 2703, 'candidate_paths': 2710, 'unchanged_original_entries': 2693,
              'full_baseline_equals_retained_same_source_map': True, 'all_known149_source_bodies_match_baseline_SHA256': True,
              'candidate_equals_original_map_plus_exact17payloads': True,
              'all_candidate_phase_source_maps_equal': True, 'all_SDK6_phase_maps_equal': True, 'sdk_six_files': sdk,
              'SDK_hash_bounds': 'Host boundary observations; SDK bodies and full tracked source bodies not archived/rehashed locally, no continuous monitoring.',
              'goenv': env_before, 'native_go_list': {'GoFiles': len(package['GoFiles']), 'TestGoFiles': len(package['TestGoFiles']), 'IgnoredGoFiles': len(package['IgnoredGoFiles']), 'all_required_helper_and_test_selection_verified': True},
              'runner_local_commit': local, 'sole_parent': SOURCE, 'exact_tree_clean_final': True,
              'stamping_bounds': 'GOFLAGS buildvcs=true and reviewed explicit GOMOD/GIT_DIR/WORK_TREE/INDEX controller binding; encoded test binary build information not separately extracted.',
              'events': 266, 'action_counts': dict(actions), 'summary': summary,
              'required_positive_negative_and_retention_roots_pass': required_roots,
              'test_identity_dispositions': ended, 'host': host, 'runtime_seconds': result['seconds'],
              'reached': ['preSDK request/workflow/capacity admission', 'four native containment controls', 'original clean source/preimages', 'Goenv/SDK6/readonly formatting17', 'ordinary single-parent clean exact candidate', 'readonly modules/serialSQLite', 'native GoList', 'test binary compilation', 'selected normal tests and strict oracle', 'post-test and final source/SDK/Goenv/Git/input gates'],
              'missing_required_profile_gates': [],
              'closure': {'only_request_two_fields_changed': True, 'executed_OPEN_request': {'bytes': 3331, 'sha256': OPEN_SHA}, 'closed_request': binding(ROOT / 'native-profile/request.json'), 'only_exact_launch_SHA_workflow_guard_added': True, 'closure_workflow': binding(ROOT / 'closure-workflow.yml'), 'publication_reviewed': False},
              'final_local_documents': {'README.md': binding(ROOT / 'README.md'), 'evidence.json': binding(ROOT / 'evidence.json')},
              'native_execution_during_review': False, 'formal_approval': False, 'findings': []}
    (ROOT / 'review-native-checks.json').write_text(json.dumps(report, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'checks': binding(ROOT / 'review-native-checks.json'),
                      'summary': summary, 'receipts': 33, 'raw_streams': 66, 'raw_bytes': 487222}, indent=2))


if __name__ == '__main__':
    main()
