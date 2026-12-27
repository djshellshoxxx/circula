"""Read-only local profile audit; synthetic mocks are not native qualification."""
import ast
import hashlib
import json
from pathlib import Path
import re
import sys

import qualify_windows as q
from test_windows_results import stream
from windows_results import validate

ROOT = Path(__file__).resolve().parent
SOURCE = ROOT.parent
OLD = SOURCE.parent / 'circula-backup216-singlelink-repair-20261226/native-profile'
NEW_FILE = 'zz_retention_windows_links_test.go'


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def functions(path):
    text = path.read_text()
    return {node.name: hashlib.sha256(ast.get_source_segment(text, node).encode()).hexdigest()
            for node in ast.parse(text).body if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef))}


def main():
    spec = json.loads((ROOT / 'candidate.json').read_text())
    profile = json.loads((ROOT / 'windows-profile.json').read_text())
    request = json.loads((ROOT / 'request.json').read_text())
    old_spec = json.loads((OLD / 'candidate.json').read_text())
    old_profile = json.loads((OLD / 'windows-profile.json').read_text())
    acceptance = json.loads((SOURCE / 'source-derived-acceptance.json').read_text())
    tree = json.loads((SOURCE / 'tree-proof.json').read_text())
    q.metadata_gate(spec, profile)
    assert tree['candidate_tree'] == q.CANDIDATE
    assert request['status'] == 'PREPARED_NOT_OPEN' and request['launch_authorized'] is False
    assert request == json.loads((ROOT / 'prepared-request.json').read_text())
    assert request['source'] == q.HEAD and request['source_tree'] == q.TREE
    assert request['candidate_tree'] == q.CANDIDATE and request['main_observed'] == q.MAIN
    assert (request['prefix'], request['workflow'], request['launch_message']) == (q.PREFIX, q.WORKFLOW, q.MESSAGE)
    assert set(request['input_sha256']) == q.INPUTS
    assert all(sha(ROOT / name) == expected for name, expected in request['input_sha256'].items())
    assert len(q.INPUTS) == 25 and len(q.PAYLOADS) == 18
    assert len(spec['modified']) == 10 and len(spec['added']) == 8
    assert old_spec['candidate_tree'] == '942eb30bec25c5a236aaeb8d6af31b91702f837a'
    assert old_spec['tracked_paths'] == 2710 and spec['tracked_paths'] == 2711

    payloads, preimages, witnesses = {}, {}, {}
    for name, expected in spec['payloads'].items():
        original = SOURCE / name if name == NEW_FILE else OLD / name
        assert sha(ROOT / name) == sha(original) == expected
        assert b'\r\n' not in (ROOT / name).read_bytes()
        if name != NEW_FILE:
            assert expected == old_spec['payloads'][name]
        payloads['cmd/circula/' + spec['added'].get(name, name)] = {
            'file': name, 'source_copy': str(original), 'sha256': expected,
            'bytes': (ROOT / name).stat().st_size, 'verbatim': True}
    assert spec['preimages'] == old_spec['preimages']
    for name, expected in spec['preimages'].items():
        assert (ROOT / 'preimages' / name).read_bytes() == (OLD / 'preimages' / name).read_bytes()
        assert sha(ROOT / 'preimages' / name) == expected
        preimages[name] = {'sha256': expected, 'original_6e7_preimage_verbatim': True}
    assert preimages['backup_retention.go']['sha256'] == '3784fc09900456dc83fd914afad2dd9ff6d44fe684c023312e4f59d0454e6954'
    assert preimages['backupcrypt.go']['sha256'] == 'e46270ab7f07f32895fc00d2c8967ebbffe4e180cc21320c6d9a40841d284259'
    for name in ['readback-go.mod', 'readback-go.sum', 'readback-cmd__circula__backup_path_hardening_test.go',
                 'readback-cmd__circula__fileident_other.go', 'readback-cmd__circula__lock_symlink_unix_test.go']:
        assert (ROOT / name).read_bytes() == (OLD / name).read_bytes()
        witnesses[name] = {'sha256': sha(ROOT / name), 'verbatim': True}

    new_roots, new_subs = acceptance['expected_new_root_ids'], acceptance['expected_new_subtest_ids']
    assert profile['selected_roots'] == old_profile['selected_roots'] + new_roots
    assert profile['required_subtests'] == old_profile['required_subtests'] + new_subs
    new_source = (ROOT / NEW_FILE).read_text()
    assert re.findall(r'^func (Test\w+)\(', new_source, re.M) == new_roots
    cases = re.findall(r'\{"(real_regular_target|dangling_target)", (?:true|false)\}', new_source)
    assert new_subs == [new_roots[0] + '/' + name for name in cases]
    assert sha(ROOT / NEW_FILE) == acceptance['go_file_sha256']
    assert new_source.startswith('//go:build windows\n') and 't.Skip' not in new_source
    assert 't.Run(tc.name' in new_source and 'os.Symlink(target, older)' in new_source
    assert profile['explicit_skip'] == old_profile['explicit_skip']
    assert profile['build_excluded'] == old_profile['build_excluded']
    assert 'if runtime.GOOS == "windows" {\n\t\tt.Skip("symlink privileges vary on Windows")' in (ROOT / 'backup_retention_test.go').read_text()
    assert (ROOT / 'readback-cmd__circula__lock_symlink_unix_test.go').read_text().startswith('//go:build unix\n')
    assert profile['native_go_list_required']['TestGoFiles_require'] == old_profile['native_go_list_required']['TestGoFiles_require'] + [NEW_FILE]
    events = stream()
    passed = {event['Test'] for event in events if event['Action'] == 'pass' and event.get('Test')}
    old_passed = (set(old_profile['selected_roots']) - {profile['explicit_skip'], profile['build_excluded']}) | set(old_profile['required_subtests'])
    assert len(old_passed) == 64 and old_passed <= passed
    observed = (sum('/' not in name for name in passed), sum('/' in name for name in passed), len(passed),
                sum(event['Action'] == 'skip' for event in events),
                sum(event['Action'] in {'pass', 'skip'} for event in events))
    assert observed == (30, 37, 67, 1, 69)
    summary = validate(events, profile['selected_roots'], profile['required_subtests'])
    assert summary['pass_test_identities'] == 67 and summary['terminal_events'] == 69
    assert summary['native_execution_claim'] is False

    frozen, diff = {}, {}
    for name in ['windows_runtime.py', 'native_controls.py', 'test_windows_runtime.py', 'test_native_controls.py']:
        assert (ROOT / name).read_bytes() == (OLD / name).read_bytes()
        frozen[name] = {'sha256': sha(ROOT / name), 'verbatim': True}
    for name in ['qualify_windows.py', 'windows_results.py']:
        old, new = functions(OLD / name), functions(ROOT / name)
        assert old.keys() == new.keys()
        diff[name] = {'unchanged_functions': sorted(key for key in old if old[key] == new[key]),
                      'changed_functions': sorted(key for key in old if old[key] != new[key]),
                      'old_sha256': sha(OLD / name), 'new_sha256': sha(ROOT / name)}
    assert diff['qualify_windows.py']['changed_functions'] == ['main', 'metadata_gate', 'validate_go_list']
    assert diff['windows_results.py']['changed_functions'] == ['validate']
    normalized = (OLD / 'windows_results.py').read_text().replace(
        'len(selected) != 31 or len(set(selected)) != 31 or len(expected) != 29',
        'len(selected) != 32 or len(set(selected)) != 32 or len(expected) != 30').replace(
        'len(required_subtests) != 35 or len(subs) != 35',
        'len(required_subtests) != 37 or len(subs) != 37').replace('(29, 35, 64, 1, 66)', '(30, 37, 67, 1, 69)')
    assert (ROOT / 'windows_results.py').read_text() == normalized
    assert 'Ran 35 tests' in (ROOT / 'writer-unittest.stderr.txt').read_text()
    assert (ROOT / 'writer-unittest.stderr.txt').read_text().endswith('\nOK\n')
    guarded = json.loads((ROOT / 'guarded-mocks.json').read_text())
    assert guarded['status'] == 'PASS_GUARDED_STDLIB_MOCKS'
    assert guarded['tests'] == 35 and guarded['failures'] == guarded['errors'] == guarded['skipped'] == 0
    assert guarded['process_creation_attempts'] == []
    assert guarded['test_qualify_windows_sha256'] == sha(ROOT / 'test_qualify_windows.py')
    assert all(sha(ROOT / name) == info['sha256'] for name, info in guarded['raw'].items())
    initial = json.loads((ROOT / 'initial-unguarded-mocks/preservation.json').read_text())
    assert all(sha(ROOT / 'initial-unguarded-mocks' / name) == info['sha256'] for name, info in initial['files'].items())
    assert json.loads((OLD / 'request.json').read_text())['status'] == 'CLOSED'

    all_files = sorted(q.INPUTS | {'request.json', 'prepared-request.json', 'test_qualify_windows.py',
        'test_windows_results.py', 'test_windows_runtime.py', 'test_native_controls.py', 'writer-checks.py',
        'writer-unittest.stdout.txt', 'writer-unittest.stderr.txt', 'guarded-mocks.json', 'run_guarded_mocks.py'})
    result = {'status': 'FROZEN_PREPARED_NATIVE_WINDOWS_UNEXECUTED', 'writer_finished': True,
        'python': sys.version, 'source': q.HEAD, 'source_tree': q.TREE, 'main_observed': q.MAIN,
        'baseline_candidate_tree': old_spec['candidate_tree'], 'candidate_tree': q.CANDIDATE,
        'tracked_paths': 2711, 'payload_count': 18, 'modified': 10, 'added': 8,
        'root': str(ROOT), 'root_tree_proof_sha256': sha(SOURCE / 'tree-proof.json'),
        'source_acceptance_sha256': sha(SOURCE / 'source-derived-acceptance.json'),
        'payload_verbatim_proof': payloads, 'original_6e7_preimage_proof': preimages,
        'original_source_witnesses': witnesses, 'frozen_runtime_helpers_tests': frozen,
        'function_diff_audit': diff, 'oracle_only_numeric_accounting_changed': True,
        'source_derived_identity_accounting': {'selected': 32, 'pass_roots': 30, 'pass_subtests': 37,
            'pass_test_identities': 67, 'original_skip': 1, 'package_pass': 1, 'terminal_events': 69,
            'old31_selection_and35subtests_verbatim': True, 'old64PASSidentities_retained': True,
            'new_roots': new_roots, 'new_subtests': new_subs, 'bounds': 'Source derivation and synthetic JSON only.'},
        'tests': {'command': 'python run_guarded_mocks.py',
            'methods': 35, 'exit': 0, 'scope': 'Python stdlib mocks under process-creation audit guard; native controller child executions and host platform metadata stubbed. Zero process-creation attempts; no Go/SDK/native execution.',
            'guarded_proof_sha256': sha(ROOT / 'guarded-mocks.json'),
            'initial_unguarded_run': 'Initial mocks and proof preserved under initial-unguarded-mocks; host metadata may have invoked uname -p, so initial no-subprocess wording was too broad.',
            'initial_preservation_sha256': sha(ROOT / 'initial-unguarded-mocks/preservation.json')},
        'preservation': {'old_profile_edited': False, 'old17payloads_edited': False, 'old_request_closed': True,
            'source_refs_changed': False, 'published': False, 'launch_authorized': False,
            'native_executed': False, 'formal_approval': False},
        'bounds': ['New request PREPARED_NOT_OPEN/false; root sole publisher and launch authority.',
            'Whole tracked source, SDK six files, inputs, original preimages, readonly formatting, module/stamping and final snapshots retain old gates.',
            'Native four JobObject controls unchanged; Popen-to-assignment window and cooperative resource polling remain.',
            'Selected normal Windows only; no race/fullsuite/hostile-parent/ReFS/networkfilesystem/arbitrary-ACL/general junction guarantee.',
            'Unknown !unix non-Windows legacy link-count permissiveness remains unfixed.'],
        'files': {name: {'bytes': (ROOT / name).stat().st_size, 'sha256': sha(ROOT / name)} for name in all_files}}
    (ROOT / 'writer-checks.json').write_text(json.dumps(result, indent=2) + '\n')
    print(json.dumps({'status': result['status'], 'inputs': len(q.INPUTS), 'payloads': len(q.PAYLOADS),
        'mocks': 35, 'request_sha256': sha(ROOT / 'request.json'),
        'writer_checks_sha256': sha(ROOT / 'writer-checks.json')}, indent=2))


if __name__ == '__main__':
    main()
