"""Read-only frozen-source and AST audit; writes only this profile's writer-checks.json."""
import ast
import hashlib
import json
from pathlib import Path
import re
import sys
import qualify_windows as q

ROOT = Path(__file__).resolve().parent
BASE = ROOT.parent
OLD = BASE / 'circula-backup216-windows-combination-20261226'
PLAN = BASE / 'circula-backup216-removal-linux-native-20261226/consolidation/windows-next-plan.json'


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def functions(path):
    raw = path.read_text()
    return {n.name: hashlib.sha256(ast.get_source_segment(raw, n).encode()).hexdigest()
            for n in ast.parse(raw).body if isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef))}


def main():
    plan = json.loads(PLAN.read_text())
    spec = json.loads((ROOT / 'candidate.json').read_text())
    profile = json.loads((ROOT / 'windows-profile.json').read_text())
    request = json.loads((ROOT / 'request.json').read_text())
    q.metadata_gate(spec, profile)
    assert request['status'] == 'PREPARED_NOT_OPEN' and request['launch_authorized'] is False
    assert request == json.loads((ROOT / 'prepared-request.json').read_text())
    assert set(request['input_sha256']) == q.INPUTS
    assert all(sha(ROOT / n) == v for n, v in request['input_sha256'].items())
    payloads = {}
    test_functions = set()
    for dest, source in plan['source']['payloads'].items():
        input_path = Path(source['input'])
        local = ROOT / input_path.name
        assert sha(local) == source['sha256'] == sha(input_path)
        assert local.stat().st_size == source['bytes']
        assert b'\r\n' not in local.read_bytes()
        payloads[dest] = {'input': str(input_path), 'local_name': local.name,
                          'bytes': source['bytes'], 'sha256': sha(local), 'verbatim': True}
        test_functions.update(re.findall(r'^func (Test\w+)\(', local.read_text(), flags=re.M))
    assert len(payloads) == len(spec['payloads']) == 13
    assert len(spec['modified']) == 9 and len(spec['added']) == 4
    applicable = set(profile['selected_roots']) - {profile['build_excluded']}
    assert applicable <= test_functions and len(applicable) == 28
    assert profile['build_excluded'] not in test_functions
    skipped = profile['explicit_skip']
    retention = (ROOT / 'backup_retention_test.go').read_text()
    assert 'if runtime.GOOS == "windows" {\n\t\tt.Skip("symlink privileges vary on Windows")' in retention
    removal = (ROOT / 'zz_retention_remove_errors_test.go').read_text()
    c4 = (ROOT / 'zz_probe_windows_controls_test.go').read_text()
    assert 't.Skip' not in removal and 't.Skip' not in c4
    assert 'os.Symlink' in removal and 'os.Link' in removal
    assert 'actual ERROR_ACCESS_DENIED' in c4 and 'original DACL/protection not restored' in c4
    readback = json.loads((ROOT / 'source-manifest-readback.json').read_text())
    assert readback['source'] == q.HEAD
    readbacks = {}
    for item in readback['public_source_readbacks']:
        name = 'readback-' + item['path'].replace('/', '__')
        raw = (ROOT / name).read_bytes()
        assert sha(ROOT / name) == item['sha256']
        assert hashlib.sha1(b'blob ' + str(len(raw)).encode() + b'\0' + raw).hexdigest() == item['sha']
        readbacks[item['path']] = {'filename': name, 'sha256': item['sha256'], 'git_blob': item['sha']}
    unix_source = (ROOT / 'readback-cmd__circula__lock_symlink_unix_test.go').read_text()
    assert unix_source.startswith('//go:build unix\n')
    assert 'func TestAcquireLockDoesNotFollowSymlink(' in unix_source
    assert (ROOT / 'readback-go.mod').read_text().startswith('module github.com/djshellshoxxx/circula\n\ngo 1.26.12\n')
    roots_pass = len(applicable) - 1
    grouped = {}
    for sub in profile['required_subtests']:
        grouped.setdefault(sub.split('/')[0], []).append(sub)
    removal_subs = [s for s in profile['required_subtests'] if s.startswith('TestRetentionRemoval')]
    assert len(removal_subs) == 12
    assert sum(s.count('/') == 1 for s in removal_subs) == 4
    assert sum(s.count('/') == 2 for s in removal_subs) == 8
    assert roots_pass == 27 and len(profile['required_subtests']) == 35
    assert roots_pass + len(profile['required_subtests']) == 62
    assert roots_pass + len(profile['required_subtests']) + 1 + 1 == 64
    frozen = {}
    for name in ('windows_runtime.py', 'native_controls.py', 'test_windows_runtime.py', 'test_native_controls.py'):
        expected = plan['frozen_prior_files'][name]['sha256']
        assert sha(ROOT / name) == sha(OLD / name) == expected
        frozen[name] = {'sha256': expected, 'verbatim': True}
    audit = {}
    for name in ('qualify_windows.py', 'windows_results.py'):
        old, new = functions(OLD / name), functions(ROOT / name)
        audit[name] = {'unchanged_functions': sorted(n for n in old.keys() & new.keys() if old[n] == new[n]),
                       'changed_functions': sorted(n for n in old.keys() & new.keys() if old[n] != new[n]),
                       'added_functions': sorted(new.keys() - old.keys()),
                       'removed_functions': sorted(old.keys() - new.keys()),
                       'old_sha256': sha(OLD / name), 'new_sha256': sha(ROOT / name),
                       'new_function_sha256': new}
    files = sorted(q.INPUTS | {'request.json', 'prepared-request.json', 'test_qualify_windows.py',
                    'test_windows_results.py', 'test_windows_runtime.py', 'test_native_controls.py',
                    'writer-checks.py', 'writer-unittest.stdout.txt', 'writer-unittest.stderr.txt'})
    result = {
        'status': 'FROZEN_PREPARED_NATIVE_WINDOWS_UNEXECUTED', 'python': sys.version,
        'root': str(ROOT), 'plan': str(PLAN), 'plan_sha256': sha(PLAN),
        'source': {'head': q.HEAD, 'baseline_tree': q.TREE, 'candidate_tree': q.CANDIDATE,
                   'tracked_paths': 2707, 'payloads': 13, 'modified': 9, 'added': 4},
        'payload_verbatim_proof': payloads, 'frozen_windows_runtime_helpers_tests': frozen,
        'function_diff_audit': audit,
        'controller_changes': [
            'Exact13 request pins before SDK; actual workflow equals pinned workflow; source/head/tree/prefix/message bound.',
            'Source/profile metadata shape and independent29/27/35/62/64 accounting validated.',
            'Nativehost Go1.26.12windowsamd64CGO0/compiler-tool-dir/GOMOD/stamping/read-only modules bound.',
            'Readonly gofmt-l and diagnostic-d on all13 inputs before ordinary local sole-PR-parent candidate creation.',
            'Wholetracked-source manifest and SDK6/input/request/workflow hashes at boundaries;9 original preimages archived.',
            'Sequential moddownload/modverify/SQLite-p1warmbuild/GoList/compile/one selected normal JSON execution.',
            'Full native Windows GoList module/Dir/GoMod/source/test/build-exclusion contract; no race mode.',
            'Host Python/platform archived; frozen2positive+2abort native helper modes rerun by new profile.',
            'Strict oracle immediate-parent lifecycle plus active output/pause/cont, exact identities and package ordering.',
            'Preserved Popen-to-assignment window and cooperative resource/deadline/output/JobObject limitations.'
        ],
        'source_derived_identity_accounting': {
            'selected_roots': len(profile['selected_roots']), 'applicable_roots_found_in_exact_payload_source': len(applicable),
            'unix_build_excluded_original_source_confirmed': profile['build_excluded'],
            'original_source_readbacks_verified': readbacks,
            'original_explicit_windows_skip_found_in_exact_source': skipped,
            'pass_roots': roots_pass, 'pass_subtests': 35, 'pass_test_identities': 62,
            'package_pass': 1, 'original_skip': 1, 'terminal_events': 64,
            'removal_subtests': 12, 'removal_intermediate_or_bool_subtests': 4, 'removal_artifact_grandchildren': 8,
            'source_bound_subtests_by_root': grouped,
            'bounds': 'Source derivation plus synthetic fixture/oracle counts; native GoList/discovery/runtime still pending.'},
        'tests': {'command': 'python -m unittest -v test_windows_results test_qualify_windows test_windows_runtime test_native_controls',
                  'cwd': str(ROOT), 'exit': 0, 'tests': 33, 'seconds': 2.597,
                  'stdout_file': 'writer-unittest.stdout.txt', 'stderr_file': 'writer-unittest.stderr.txt',
                  'bounds': 'Python stdlib mocks only; no Go/SDK/gofmt/native Windows execution or subprocess in mocked controller.'},
        'failed_approaches': [
            'Initial read-only Linux candidate.json lookup failed because this file does not exist; used frozen Windows candidate plus exact plan instead.',
            'One aggregate read of historical Linux request/claim evidence produced truncated tool display; no evidence reconstructed or altered; exact bounded source reads used afterward.',
            'Inspected preserved native-original.zip filenames for baseline lock tests/go.mod; no matching entries, no extraction or mutation.',
            'Read-only sparse Git show for baseline cmd/circula/lock_test.go returned nonexistent path; lock_symlink_unix_test.go and go.mod returned missing bodies. No fetch/reconstruction/ref/index changes; available13payload source used, then root supplied verified original go.mod/go.sum/Unix-test readbacks; all3bodySHA256/nativeGitblob independently rechecked.'
        ],
        'preservation': {'old_roots_modified': False, 'product_code_modified': False, 'refs_modified': False,
                         'sdk_go_native_execution': False, 'published': False, 'launch_authorized': False,
                         'claim_state_modified_by_writer': False,
                         'new_pycache_preserved': True},
        'files': {n: {'bytes': (ROOT / n).stat().st_size, 'sha256': sha(ROOT / n)} for n in files}}
    (ROOT / 'writer-checks.json').write_text(json.dumps(result, indent=2) + '\n')
    print(json.dumps({'status': result['status'], 'files': len(files), 'payloads': len(payloads),
                      'tests': 33, 'candidate_tree': q.CANDIDATE,
                      'request_sha256': sha(ROOT / 'request.json'),
                      'writer_checks_sha256': sha(ROOT / 'writer-checks.json')}, indent=2))


if __name__ == '__main__':
    main()
