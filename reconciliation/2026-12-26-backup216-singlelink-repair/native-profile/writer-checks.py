"""Read-only source/pin/accounting audit; writes only this profile's proof JSON."""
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
OLD = SOURCE.parent / 'circula-backup216-removal-windows-native-20261226'


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def functions(path):
    text = path.read_text()
    return {n.name: hashlib.sha256(ast.get_source_segment(text, n).encode()).hexdigest()
            for n in ast.parse(text).body if isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef))}


def main():
    spec = json.loads((ROOT / 'candidate.json').read_text())
    profile = json.loads((ROOT / 'windows-profile.json').read_text())
    request = json.loads((ROOT / 'request.json').read_text())
    old_spec = json.loads((OLD / 'candidate.json').read_text())
    old_profile = json.loads((OLD / 'windows-profile.json').read_text())
    source_review = json.loads((SOURCE / 'review.json').read_text())
    tree = json.loads((SOURCE / 'tree-proof.json').read_text())
    q.metadata_gate(spec, profile)
    assert source_review['source_review_accepted'] and source_review['reviewer_finished']
    assert tree['candidate_tree'] == q.CANDIDATE and tree['candidate_files'] == 2710
    assert request['status'] == 'PREPARED_NOT_OPEN' and request['launch_authorized'] is False
    assert request == json.loads((ROOT / 'prepared-request.json').read_text())
    assert request['source'] == q.HEAD and request['source_tree'] == q.TREE
    assert request['candidate_tree'] == q.CANDIDATE and request['main_observed'] == q.MAIN
    assert (request['prefix'], request['workflow'], request['launch_message']) == (q.PREFIX, q.WORKFLOW, q.MESSAGE)
    assert set(request['input_sha256']) == q.INPUTS
    assert all(sha(ROOT / n) == v for n, v in request['input_sha256'].items())
    assert len(q.INPUTS) == 24 and len(q.PAYLOADS) == 17
    assert len(spec['modified']) == 10 and len(spec['added']) == 7

    sources = {f['path']: f for f in json.loads((SOURCE / 'audit/source-go.json').read_text())['files']}
    payload_proof, preimages, witnesses = {}, {}, {}
    tests = set()
    for name, expected in spec['payloads'].items():
        original = SOURCE / name if name in {'backup_retention.go', 'backupcrypt.go',
            'fileident_link_windows.go', 'fileident_link_other.go', 'zz_singlelink_windows_test.go'} else OLD / name
        assert sha(ROOT / name) == sha(original) == expected
        assert b'\r\n' not in (ROOT / name).read_bytes()
        mapped = spec['added'].get(name, name)
        payload_proof['cmd/circula/' + mapped] = {'file': name, 'source_copy': str(original),
            'bytes': (ROOT / name).stat().st_size, 'sha256': expected, 'verbatim': True}
        tests.update(re.findall(r'^func (Test\w+)\(', (ROOT / name).read_text(), re.M))
    for name in set(old_spec['payloads']) - {'backup_retention.go'}:
        assert spec['payloads'][name] == old_spec['payloads'][name]
    assert len(set(old_spec['payloads']) - {'backup_retention.go'}) == 12
    for name, expected in spec['preimages'].items():
        raw = sources['cmd/circula/' + name]['content'].encode()
        assert (ROOT / 'preimages' / name).read_bytes() == raw
        assert hashlib.sha256(raw).hexdigest() == expected
        preimages[name] = {'bytes': len(raw), 'sha256': expected,
                          'git_blob': sources['cmd/circula/' + name]['sha'], 'original_6e7': True}
    assert preimages['backup_retention.go']['sha256'] == '3784fc09900456dc83fd914afad2dd9ff6d44fe684c023312e4f59d0454e6954'
    assert preimages['backupcrypt.go']['git_blob'] == '991ac009c05cc7b6f0e77b6b39d7215ab5158901'
    for name in ['backup_path_hardening_test.go', 'fileident_other.go', 'lock_symlink_unix_test.go']:
        path = 'cmd/circula/' + name
        local = ROOT / ('readback-cmd__circula__' + name)
        raw = local.read_bytes()
        assert raw == sources[path]['content'].encode()
        blob = hashlib.sha1(b'blob ' + str(len(raw)).encode() + b'\0' + raw).hexdigest()
        assert blob == sources[path]['sha']
        witnesses[path] = {'bytes': len(raw), 'sha256': sha(local), 'git_blob': blob}
    positive = (ROOT / 'readback-cmd__circula__backup_path_hardening_test.go').read_text()
    assert 'func TestZeroFileRefusesReplacedName(' in positive
    assert 'the inspected file was not overwritten' in positive
    tests.update(re.findall(r'^func (Test\w+)\(', positive, re.M))
    assert (ROOT / 'readback-cmd__circula__lock_symlink_unix_test.go').read_text().startswith('//go:build unix\n')
    assert (ROOT / 'readback-go.mod').read_bytes() == (OLD / 'readback-go.mod').read_bytes()
    assert (ROOT / 'readback-go.sum').read_bytes() == (OLD / 'readback-go.sum').read_bytes()

    assert profile['selected_roots'][:29] == old_profile['selected_roots']
    assert profile['selected_roots'][29:] == ['TestZeroFileRefusesReplacedName', 'TestZeroFileLeavesWindowsHardLinkedDataIntact']
    assert profile['required_subtests'] == old_profile['required_subtests']
    applicable = set(profile['selected_roots']) - {profile['build_excluded']}
    assert len(applicable) == 30 and applicable <= tests
    assert profile['build_excluded'] not in tests
    assert profile['explicit_skip'] == old_profile['explicit_skip']
    retention = (ROOT / 'backup_retention_test.go').read_text()
    assert 'if runtime.GOOS == "windows" {\n\t\tt.Skip("symlink privileges vary on Windows")' in retention
    for name in ['zz_retention_remove_errors_test.go', 'zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go']:
        assert 't.Skip' not in (ROOT / name).read_text()
    direct = (ROOT / 'zz_singlelink_windows_test.go').read_text()
    assert direct.startswith('//go:build windows\n') and 'os.Link(original, alias)' in direct
    assert 'os.SameFile(originalInfo, aliasInfo)' in direct and 'zeroFile(alias, aliasInfo)' in direct
    assert 'bytes.Equal(got, wantBytes)' in direct
    events = stream()
    passed = [e['Test'] for e in events if e['Action'] == 'pass' and e.get('Test')]
    observed = (sum('/' not in n for n in passed), sum('/' in n for n in passed), len(passed),
                sum(e['Action'] == 'skip' for e in events), sum(e['Action'] in {'pass', 'skip'} for e in events))
    assert observed == (29, 35, 64, 1, 66)
    summary = validate(events, profile['selected_roots'], profile['required_subtests'])
    assert summary['pass_test_identities'] == 64 and summary['terminal_events'] == 66
    assert summary['native_execution_claim'] is False

    frozen = {}
    for name in ['windows_runtime.py', 'native_controls.py', 'test_windows_runtime.py', 'test_native_controls.py']:
        assert (ROOT / name).read_bytes() == (OLD / name).read_bytes()
        frozen[name] = {'sha256': sha(ROOT / name), 'verbatim': True}
    diff = {}
    for name in ['qualify_windows.py', 'windows_results.py']:
        old, new = functions(OLD / name), functions(ROOT / name)
        assert old.keys() == new.keys()
        diff[name] = {'unchanged_functions': sorted(n for n in old if old[n] == new[n]),
                      'changed_functions': sorted(n for n in old if old[n] != new[n]),
                      'old_sha256': sha(OLD / name), 'new_sha256': sha(ROOT / name)}
    old_oracle = (OLD / 'windows_results.py').read_text()
    normalized_oracle = old_oracle.replace('len(selected) != 29 or len(set(selected)) != 29 or len(expected) != 27',
        'len(selected) != 31 or len(set(selected)) != 31 or len(expected) != 29').replace('(27, 35, 62, 1, 64)', '(29, 35, 64, 1, 66)')
    assert (ROOT / 'windows_results.py').read_text() == normalized_oracle
    assert "Ran 33 tests" in (ROOT / 'writer-unittest.stderr.txt').read_text()
    assert (ROOT / 'writer-unittest.stderr.txt').read_text().endswith('\nOK\n')
    assert (OLD / 'request.json').is_file() and json.loads((OLD / 'request.json').read_text())['status'] == 'CLOSED'
    assert sha(OLD / 'request.json') == '7561bfc09bf15f1d48441e8690684ef58ea7046cf02a6e2a920e3f941035b3b1'
    all_files = sorted(q.INPUTS | {'request.json', 'prepared-request.json', 'test_qualify_windows.py',
        'test_windows_results.py', 'test_windows_runtime.py', 'test_native_controls.py', 'writer-checks.py',
        'writer-unittest.stdout.txt', 'writer-unittest.stderr.txt'})
    result = {'status': 'FROZEN_PREPARED_NATIVE_WINDOWS_UNEXECUTED', 'writer_finished': True,
        'python': sys.version, 'source': q.HEAD, 'source_tree': q.TREE, 'main_observed': q.MAIN,
        'candidate_tree': q.CANDIDATE, 'tracked_paths': 2710, 'payload_count': 17, 'modified': 10, 'added': 7,
        'root': str(ROOT), 'root_source_review_sha256': sha(SOURCE / 'review.json'),
        'root_tree_proof_sha256': sha(SOURCE / 'tree-proof.json'), 'payload_verbatim_proof': payload_proof,
        'original_6e7_preimage_proof': preimages, 'original_source_witnesses': witnesses,
        'frozen_runtime_helpers_tests': frozen, 'function_diff_audit': diff,
        'oracle_only_numeric_accounting_changed': True,
        'source_derived_identity_accounting': {'selected': 31, 'applicable_in_source': 30, 'pass_roots': 29,
            'pass_subtests': 35, 'pass_test_identities': 64, 'original_skip': 1, 'package_pass': 1,
            'terminal_events': 66, 'old29_selection_and35subtests_verbatim': True,
            'new_roots': profile['selected_roots'][29:], 'bounds': 'Source derivation and synthetic JSON only.'},
        'tests': {'command': 'python3 -m unittest -v test_windows_runtime.py test_native_controls.py test_windows_results.py test_qualify_windows.py',
            'methods': 33, 'exit': 0, 'scope': 'Python stdlib mocks; controller subprocesses are stubbed. No Go/SDK/native Windows execution.'},
        'preservation': {'top_source_files_and_patch_edited': False, 'old_roots_edited': False,
            'old_request_closed': True, 'source_refs_changed': False, 'published': False,
            'launch_authorized': False, 'native_executed': False, 'formal_approval': False},
        'bounds': ['New request PREPARED_NOT_OPEN/false; root sole publisher and launch authority.',
            'Whole tracked source, SDK six files, inputs, original preimages, readonly formatting, module/stamping and final snapshots retain old gates.',
            'Native four JobObject controls unchanged; Popen-to-assignment window and cooperative resource polling remain.',
            'Selected normal Windows only; no race/fullsuite/hostile-parent/ReFS/networkfilesystem/arbitrary-ACL/general junction guarantee.',
            'Unknown !unix non-Windows legacy link-count permissiveness remains unfixed.'],
        'files': {n: {'bytes': (ROOT / n).stat().st_size, 'sha256': sha(ROOT / n)} for n in all_files}}
    (ROOT / 'writer-checks.json').write_text(json.dumps(result, indent=2) + '\n')
    print(json.dumps({'status': result['status'], 'inputs': len(q.INPUTS), 'payloads': len(q.PAYLOADS),
        'mocks': 33, 'request_sha256': sha(ROOT / 'request.json'),
        'writer_checks_sha256': sha(ROOT / 'writer-checks.json')}, indent=2))


if __name__ == '__main__':
    main()
