"""Independent static prepared-profile review. No Go/SDK/native/controller execution."""
import ast
import hashlib
import json
from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parent
PROFILE = ROOT / 'native-profile'
OLD = ROOT.parent / 'circula-backup216-removal-windows-native-20261226'


def binding(path):
    data = path.read_bytes()
    return {'bytes': len(data), 'sha256': hashlib.sha256(data).hexdigest()}


def blob(data):
    return hashlib.sha1(b'blob ' + str(len(data)).encode() + b'\0' + data).hexdigest()


def metadata(data):
    result = {}
    for item in data.split(b'\0'):
        if item:
            value, name = item.split(b'\t', 1)
            assert name not in result
            result[name.decode()] = value.decode().split()
    return result


def function_source(text, name):
    return next(ast.get_source_segment(text, node) for node in ast.parse(text).body
                if isinstance(node, ast.FunctionDef) and node.name == name)


def main():
    candidate = json.loads((PROFILE / 'candidate.json').read_text())
    profile = json.loads((PROFILE / 'windows-profile.json').read_text())
    request = json.loads((PROFILE / 'request.json').read_text())
    previous_profile = json.loads((OLD / 'windows-profile.json').read_text())
    source_review = json.loads((ROOT / 'review.json').read_text())
    source_bundle = json.loads((ROOT / 'audit/source-go.json').read_text())
    original = {entry['path']: entry for entry in source_bundle['files']}
    source_files = {path: entry['content'].encode() for path, entry in original.items()}
    final_tree = metadata((ROOT / 'tree-13.stdout').read_bytes())
    assert binding(ROOT / 'review.json')['sha256'] == '7140d408304479971fea75b782be6e6e7fa1796cdaaf5023c2a68b85da9d698f'
    assert source_review['source_review_accepted'] and source_review['reviewer_finished']
    assert candidate['candidate_tree'] == source_review['candidate_tree'] == '942eb30bec25c5a236aaeb8d6af31b91702f837a'
    assert candidate['baseline'] == source_review['source'] == source_bundle['source']
    assert candidate['baseline_tree'] == source_review['source_tree'] == source_bundle['tree']
    assert candidate['tracked_paths'] == len(final_tree) == 2710
    assert candidate['baseline_tracked_paths'] == 2703
    assert candidate['main_observed'] == profile['main_observed'] == request['main_observed'] == '92e00eb4d805d62d62c84956b86c43b3b71a4350'
    assert len(candidate['modified']) == 10 and len(candidate['added']) == 7
    mapping = {name: name for name in candidate['modified']} | candidate['added']
    assert len(mapping) == len(set(mapping.values())) == candidate['payload_count'] == 17
    payloads = {}
    for name, destination in mapping.items():
        path = 'cmd/circula/' + destination
        data = (PROFILE / name).read_bytes()
        assert binding(PROFILE / name)['sha256'] == candidate['payloads'][name]
        assert final_tree[path] == ['100644', 'blob', blob(data)]
        source_files[path] = data
        expected = ROOT / name if name in source_review['candidate_sources'] or name == 'zz_singlelink_windows_test.go' else OLD / name
        assert data == expected.read_bytes()
        payloads[name] = {'destination': path, 'git_blob': blob(data), **binding(PROFILE / name)}
    assert len(source_files) == 156
    preimages = {}
    assert set(candidate['preimages']) == set(candidate['modified'])
    for name, expected in candidate['preimages'].items():
        path = 'cmd/circula/' + name
        data = (PROFILE / 'preimages' / name).read_bytes()
        assert data == original[path]['content'].encode()
        assert blob(data) == original[path]['sha']
        assert binding(PROFILE / 'preimages' / name)['sha256'] == expected
        preimages[name] = {'git_blob': blob(data), **binding(PROFILE / 'preimages' / name)}
    assert request['status'] == 'PREPARED_NOT_OPEN' and request['launch_authorized'] is False
    assert (PROFILE / 'request.json').read_bytes() == (PROFILE / 'prepared-request.json').read_bytes()
    assert binding(PROFILE / 'request.json')['sha256'] == 'f2c76d7d6de2127b13c6340fb99950f3444767c1e853e86f253d9eeb42a48b7f'
    assert request['source'] == candidate['baseline'] and request['source_tree'] == candidate['baseline_tree']
    assert request['candidate_tree'] == candidate['candidate_tree']
    extra_inputs = {'qualify_windows.py', 'windows_runtime.py', 'windows_results.py',
                    'windows-profile.json', 'candidate.json', 'workflow.yml', 'native_controls.py'}
    assert set(request['input_sha256']) == set(mapping) | extra_inputs
    assert len(request['input_sha256']) == 24
    for name, expected in request['input_sha256'].items():
        assert binding(PROFILE / name)['sha256'] == expected
    assert all(request['input_sha256'][name] == value for name, value in candidate['payloads'].items())
    assert profile['selected_roots'] == previous_profile['selected_roots'] + [
        'TestZeroFileRefusesReplacedName', 'TestZeroFileLeavesWindowsHardLinkedDataIntact']
    assert profile['required_subtests'] == previous_profile['required_subtests']
    definitions = {}
    for name, data in source_files.items():
        for test in re.findall(r'^func (Test\w+)\(t \*testing\.T\)', data.decode(), re.M):
            definitions.setdefault(test, []).append(name)
    assert all(len(definitions.get(test, [])) == 1 for test in profile['selected_roots'])
    assert definitions['TestAcquireLockDoesNotFollowSymlink'] == ['cmd/circula/lock_symlink_unix_test.go']
    assert source_files['cmd/circula/lock_symlink_unix_test.go'].startswith(b'//go:build unix\n')
    assert definitions['TestZeroFileRefusesReplacedName'] == ['cmd/circula/backup_path_hardening_test.go']
    assert definitions['TestZeroFileLeavesWindowsHardLinkedDataIntact'] == ['cmd/circula/zz_singlelink_windows_test.go']
    assert len(profile['selected_roots']) == len(set(profile['selected_roots'])) == 31
    assert len(profile['required_subtests']) == len(set(profile['required_subtests'])) == 35
    assert profile['explicit_skip'] == 'TestBackupRetentionRefusesSymlinks'
    assert profile['build_excluded'] == 'TestAcquireLockDoesNotFollowSymlink'
    expected_counts = (29, 35, 64, 1, 1, 66)
    count_keys = ('expected_applicable_top_pass', 'expected_sub_pass', 'expected_pass_test_identities',
                  'expected_package_pass', 'expected_original_skip', 'expected_terminal_events')
    assert tuple(profile[key] for key in count_keys) == expected_counts
    witnesses = {}
    for name in ('backup_path_hardening_test.go', 'fileident_other.go', 'lock_symlink_unix_test.go'):
        path = 'cmd/circula/' + name
        file = PROFILE / ('readback-cmd__circula__' + name)
        data = file.read_bytes()
        assert data == original[path]['content'].encode() and blob(data) == original[path]['sha']
        witnesses[path] = {'git_blob': blob(data), **binding(file)}
    old_readbacks = json.loads((OLD / 'source-manifest-readback.json').read_text())
    for entry in old_readbacks['public_source_readbacks']:
        file = PROFILE / ('readback-' + entry['path'].replace('/', '__'))
        assert binding(file) == {'bytes': entry['bytes'], 'sha256': entry['sha256']}
        assert blob(file.read_bytes()) == entry['sha']
        witnesses[entry['path']] = {'git_blob': entry['sha'], **binding(file)}
    frozen = ('windows_runtime.py', 'native_controls.py', 'test_windows_runtime.py', 'test_native_controls.py')
    for name in frozen:
        assert (PROFILE / name).read_bytes() == (OLD / name).read_bytes()
    before = (OLD / 'qualify_windows.py').read_text()
    after = (PROFILE / 'qualify_windows.py').read_text()
    for name in ('digest', 'require', 'file_manifest', 'validate_goenv'):
        assert function_source(before, name) == function_source(after, name)
    normalized_main = function_source(after, 'main').replace('tracked(2710)', 'tracked(2707)').replace(
        'PASS_SELECTED_SINGLELINK_WINDOWS_NATIVE_NORMAL', 'PASS_SELECTED_REMOVAL_WINDOWS_NATIVE_NORMAL')
    assert normalized_main == function_source(before, 'main')
    old_oracle = (OLD / 'windows_results.py').read_text()
    normalized_oracle = old_oracle.replace(
        'len(selected) != 29 or len(set(selected)) != 29 or len(expected) != 27',
        'len(selected) != 31 or len(set(selected)) != 31 or len(expected) != 29').replace(
        '(27, 35, 62, 1, 64)', '(29, 35, 64, 1, 66)')
    assert (PROFILE / 'windows_results.py').read_text() == normalized_oracle
    workflow = (PROFILE / 'workflow.yml').read_text()
    assert workflow.count('GIT_CONFIG_KEY_0: core.autocrlf') == 2
    assert workflow.count("GIT_CONFIG_VALUE_0: 'false'") == 2
    assert workflow.count('persist-credentials: false') == 2
    assert 'runs-on: windows-2022' in workflow and 'timeout-minutes: 40' in workflow
    assert 'branches: [automation/circula-coordinator]' in workflow
    assert 'contents: read' in workflow and 'cancel-in-progress: false' in workflow
    assert 'ref: ' + candidate['baseline'] in workflow
    assert "github.event.head_commit.message == '" + request['launch_message'] + "'" in workflow
    assert request['workflow'] in workflow and request['prefix'] + '/**' in workflow
    assert workflow.index('--admit') < workflow.index('actions/setup-go@')
    for action in re.findall(r'uses: ([^\s]+)', workflow):
        assert action in (OLD / 'workflow.yml').read_text()
    old_request = json.loads((OLD / 'request.json').read_text())
    assert old_request['status'] == 'CLOSED' and old_request['launch_authorized'] is False
    assert binding(OLD / 'request.json')['sha256'] == '7561bfc09bf15f1d48441e8690684ef58ea7046cf02a6e2a920e3f941035b3b1'
    tests = []
    for label, count in (('author', 33), ('independent', 8)):
        stderr = ROOT / ('review-' + label + '-mocks.stderr.raw')
        text = stderr.read_text()
        assert re.search(r'^Ran ' + str(count) + r' tests in ', text, re.M)
        assert text.endswith('\nOK\n') and 'skipped=' not in text and 'FAILED' not in text
        tests.append({'label': label, 'methods': count, 'exit': 0, 'skips': 0,
                      'stdout': binding(ROOT / ('review-' + label + '-mocks.stdout.raw')),
                      'stderr': binding(stderr), 'summary': text.splitlines()[-3:]})
    names = set(request['input_sha256']) | {'request.json', 'prepared-request.json', 'test_qualify_windows.py',
            'test_windows_results.py', 'test_windows_runtime.py', 'test_native_controls.py', 'writer-checks.py', 'writer-checks.json'}
    report = {
        'status': 'INDEPENDENT_STATIC_PRELAUNCH_CHECKS_PASS_PREPARED_ONLY',
        'python': sys.version, 'python_extra_packages_required': [],
        'source_head': candidate['baseline'], 'source_tree': candidate['baseline_tree'],
        'main_observed': request['main_observed'], 'candidate_tree': candidate['candidate_tree'], 'tracked_paths': 2710,
        'source_review': binding(ROOT / 'review.json'), 'tree_review': binding(ROOT / 'review-tree.json'),
        'frozen_profile_files': {name: binding(PROFILE / name) for name in sorted(names)},
        'reviewer_files': {name: binding(ROOT / name) for name in ('review_profile_oracle.py', 'review_profile_bindings.py', 'review_check_prelaunch.py')},
        'payloads': payloads, 'preimages_original6e7': preimages,
        'source_witnesses': witnesses, 'candidate_package_go_files': len(source_files),
        'every31selected_root_unique_source_definition': True,
        'source_derived_counts': dict(zip(count_keys, expected_counts)),
        'old29roots_and35subtests_verbatim': True,
        'frozen_runtime_helper_files_byte_equal': list(frozen),
        'whole_controller_main_unchanged_except_candidate_path_count_and_result_label': True,
        'source_manifest_and_native_sdk_binding_functions_verbatim': True,
        'strict_oracle_unchanged_except_new_numeric_accounting': True,
        'prepared_request_refusal_and_temp_open_tamper_controls_pass': True,
        'tests': tests, 'native_execution': 'UNEXECUTED', 'formal_approval': False,
        'old_closed_request_unchanged': binding(OLD / 'request.json'),
        'bounds': ['Static source/bytes and pure-Python mocks only; no Go/SDK/native/controller/wrapper launch.',
                   'Actual published OPEN request/workflow bytes and subsequent native evidence remain separate root-owned gates.',
                   'Metadata proof permits missing unchanged source bodies; no full checkout/ancestry/allSDK body claim.']}
    (ROOT / 'review-prelaunch-checks.json').write_text(json.dumps(report, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'mocks': [t['methods'] for t in tests],
                      'report': binding(ROOT / 'review-prelaunch-checks.json')}, indent=2))


if __name__ == '__main__':
    main()
