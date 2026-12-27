"""Read-only macOS source/pin/runtime audit; writes this profile's proof only."""
import ast
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parent
SOURCE = ROOT.parent
OLD = SOURCE.parent / 'circula-backup216-removal-native-v2-20261226'
WINDOWS = SOURCE / 'native-profile'
spec = importlib.util.spec_from_file_location('macos_profile_static_audit', ROOT / 'qualify.py')
q = importlib.util.module_from_spec(spec)
spec.loader.exec_module(q)


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def functions(path):
    text = path.read_text()
    return {n.name: ast.get_source_segment(text, n) for n in ast.parse(text).body if isinstance(n, ast.FunctionDef)}


def main():
    request = json.loads((ROOT / 'request.json').read_text())
    candidate = json.loads((ROOT / 'candidate.json').read_text())
    old_request = json.loads((OLD / 'prepared-request.json').read_text())
    tree = json.loads((SOURCE / 'tree-proof.json').read_text())
    assert request['status'] == 'PREPARED_NOT_OPEN' and request['launch_authorized'] is False
    assert request == json.loads((ROOT / 'prepared-request.json').read_text())
    assert (request['head'], request['tree'], request['candidate_tree'], request['main_observed']) == (q.HEAD, q.TREE, q.CANDIDATE, q.MAIN)
    assert (request['prefix'], request['workflow_path'], request['launch_message']) == (q.PREFIX, q.WORKFLOW_PATH, q.MESSAGE)
    assert q.CANDIDATE == tree['candidate_tree'] == candidate['candidate_tree']
    assert tree['candidate_files'] == request['candidate_tracked_files'] == candidate['tracked_paths'] == 2710
    assert request['baseline_tracked_files'] == candidate['baseline_tracked_paths'] == 2703
    assert (ROOT / 'candidate.json').read_bytes() == (WINDOWS / 'candidate.json').read_bytes()
    assert len(q.PAYLOADS) == 17 and len(q.REPAIR_PATHS) == 10 and len(q.TEST_PATHS) == 7
    assert len(q.REQUIRED_INPUTS) == 21 and len(q.INPUT_PINS) == 20
    assert request['candidate_paths'] == list(q.CANDIDATE_PATHS)
    assert request['modified_paths'] == list(q.REPAIR_PATHS)
    assert request['added_paths'] == list(q.TEST_PATHS)
    assert request['selected_tests'] == list(q.SELECTED_TESTS)
    assert request['required_subtests'] == list(q.REQUIRED_SUBTESTS)
    assert request['test_scope'] == q.TEST_SCOPE and request['test_fixture_scope'] == q.FIXTURE_SCOPE
    assert request['actual_go_required'] == 'go1.26.12 darwin/amd64' and request['cgo_enabled'] == '1' and request['race'] is True
    assert request['forbidden_output_markers'] == list(q.FORBIDDEN_MARKERS)
    assert all(sha(ROOT / name) == request[key] for name, key in q.INPUT_PINS)

    source = {f['path']: f for f in json.loads((SOURCE / 'audit/source-go.json').read_text())['files']}
    payloads, preimages, witnesses = {}, {}, {}
    test_functions = set()
    for path, name, key in q.PAYLOADS:
        assert sha(ROOT / name) == candidate['payloads'][name] == sha(WINDOWS / name) == request[key]
        assert candidate['added'].get(name, name) == path.removeprefix('cmd/circula/')
        assert b'\r\n' not in (ROOT / name).read_bytes()
        payloads[path] = {'file': name, 'bytes': (ROOT / name).stat().st_size,
                         'sha256': request[key], 'same_frozen_windows_payload': True}
        test_functions.update(re.findall(r'^func (Test\w+)\(', (ROOT / name).read_text(), re.M))
    for path, name, _ in q.PAYLOADS[:10]:
        raw = source[path]['content'].encode()
        expected = request[name.removesuffix('.go') + '_preimage_sha256']
        assert raw == (ROOT / 'preimages' / name).read_bytes()
        assert hashlib.sha256(raw).hexdigest() == expected == candidate['preimages'][name]
        preimages[path] = {'sha256': expected, 'git_blob': source[path]['sha'], 'bytes': len(raw), 'original_6e7': True}
    assert preimages['cmd/circula/backup_retention.go']['sha256'] == '3784fc09900456dc83fd914afad2dd9ff6d44fe684c023312e4f59d0454e6954'
    assert preimages['cmd/circula/backupcrypt.go']['git_blob'] == '991ac009c05cc7b6f0e77b6b39d7215ab5158901'
    for name in ['backup_path_hardening_test.go', 'fileident_unix.go', 'fileident_other.go', 'lock_symlink_unix_test.go']:
        path = 'cmd/circula/' + name
        local = ROOT / ('readback-cmd__circula__' + name)
        raw = local.read_bytes()
        assert raw == source[path]['content'].encode()
        blob = hashlib.sha1(b'blob ' + str(len(raw)).encode() + b'\0' + raw).hexdigest()
        assert blob == source[path]['sha']
        witnesses[path] = {'sha256': sha(local), 'git_blob': blob, 'bytes': len(raw)}
    positive = (ROOT / 'readback-cmd__circula__backup_path_hardening_test.go').read_text()
    assert 'func TestZeroFileRefusesReplacedName(' in positive and 'the inspected file was not overwritten' in positive
    test_functions.update(re.findall(r'^func (Test\w+)\(', positive, re.M))
    test_functions.update(re.findall(r'^func (Test\w+)\(', (ROOT / 'readback-cmd__circula__lock_symlink_unix_test.go').read_text(), re.M))
    assert set(q.SELECTED_TESTS) <= test_functions
    assert list(q.SELECTED_TESTS[:26]) == old_request['selected_tests']
    assert q.SELECTED_TESTS[26:] == ('TestZeroFileRefusesReplacedName',)
    assert list(q.REQUIRED_SUBTESTS) == old_request['required_subtests']
    assert len(q.SELECTED_TESTS) == len(set(q.SELECTED_TESTS)) == 27
    assert len(q.REQUIRED_SUBTESTS) == len(set(q.REQUIRED_SUBTESTS)) == 31
    assert len(set(q.SELECTED_TESTS) | set(q.REQUIRED_SUBTESTS)) == 58
    assert len(set(q.SELECTED_TESTS) | set(q.REQUIRED_SUBTESTS) | {''}) == 59
    for name in ['go.mod', 'go.sum']:
        assert (ROOT / ('readback-' + name)).read_bytes() == (WINDOWS / ('readback-' + name)).read_bytes()
        assert sha(ROOT / ('readback-' + name)) == request['module_files'][name]['sha256']

    old_functions, new_functions = functions(OLD / 'qualify.py'), functions(ROOT / 'qualify.py')
    changed = sorted(name for name in old_functions if old_functions[name] != new_functions[name])
    unchanged = sorted(name for name in old_functions if old_functions[name] == new_functions[name])
    assert changed == ['create_candidate', 'main', 'validate_pass_events', 'workflow_admission']
    assert set(new_functions) - set(old_functions) == {'validate_go_list'}
    assert not set(old_functions) - set(new_functions)
    normalized_oracle = old_functions['validate_pass_events'].replace('len(selected) == 26 and len(set(selected)) == 26',
        'len(selected) == 27 and len(set(selected)) == 27').replace('len(required) == 57', 'len(required) == 58').replace('unique26root31sub', 'unique27root31sub').replace('exact57identities', 'exact58identities')
    assert normalized_oracle == new_functions['validate_pass_events']
    assert old_functions['parse_vm_stat'] == new_functions['parse_vm_stat']
    assert old_functions['sample_capacity'] == new_functions['sample_capacity']
    assert 'parse_meminfo' not in new_functions
    assert "('/usr/bin/vm_stat',)" in new_functions['sample_capacity']
    assert "/proc/meminfo" not in (ROOT / 'qualify.py').read_text()
    prior_profile = SOURCE / 'saved-macos-draft1'
    old_prior_functions = functions(prior_profile / 'qualify.py')
    assert sorted(n for n in old_prior_functions if old_prior_functions[n] != new_functions[n]) == ['create_candidate']
    previous_comparison = "require(git('status', '--porcelain=v1', '--untracked-files=all').splitlines() == expected_unstaged,"
    corrected_comparison = "require(sorted(git('status', '--porcelain=v1', '--untracked-files=all').splitlines(), key=lambda line: line[3:]) == expected_unstaged,"
    assert old_prior_functions['create_candidate'].replace(previous_comparison, corrected_comparison) == new_functions['create_candidate']
    assert (ROOT / 'prior-linux-v1-23.stdout.raw').read_bytes() == (SOURCE / 'linux-native/23.stdout').read_bytes()
    assert sha(ROOT / 'prior-linux-v1-23.stdout.raw') == 'f4ae930734c0b9627fda8c3801e0840552c50ef5c2c6e124bf9ee41532f26316'
    git_receipts = json.loads((ROOT / 'git-fixture-evidence/receipts.json').read_text())
    assert len(git_receipts) == 7 and all(x['exit'] == 0 and x['stderr_bytes'] == 0 for x in git_receipts)
    assert len(list((ROOT / 'git-fixture-evidence').glob('*.raw'))) == 14
    for index, receipt in enumerate(git_receipts):
        for stream in ['stdout', 'stderr']:
            raw = ROOT / 'git-fixture-evidence' / ('%02d.%s.raw' % (index, stream))
            assert raw.stat().st_size == receipt[stream + '_bytes'] and sha(raw) == receipt[stream + '_sha256']
    assert next(x for x in git_receipts if '--porcelain=v1' in x['argv'])['stdout_sha256'] == sha(ROOT / 'prior-linux-v1-23.stdout.raw')
    git_scope = json.loads((ROOT / 'git-fixture-evidence/scope.json').read_text())
    assert git_scope['actual_status_matches_retained_native_bytes'] is True
    assert git_scope['controller_runtime_called'] is False and git_scope['controller_calls'][-1] == ['write-tree']
    saved_manifest = json.loads((SOURCE / 'macos-draft1-preservation.json').read_text())['files']
    for filename, item in saved_manifest.items():
        saved_file = prior_profile / filename
        assert saved_file.stat().st_size == item['bytes'] and sha(saved_file) == item['sha256']
    frozen = {}
    for name in ['native_controls.py', 'test_native_controls.py']:
        assert (ROOT / name).read_bytes() == (OLD / name).read_bytes()
        frozen[name] = {'sha256': sha(ROOT / name), 'verbatim': True}
    assert json.loads((OLD / 'request.json').read_text())['status'] == 'CLOSED'
    assert sha(OLD / 'request.json') == '0c031b2a3ad103ca36a79e146bb851c1f79afca920c90777a7ee22eebf144efc'
    assert (ROOT / 'writer-repair-unittest.stderr.txt').read_text().endswith('\nOK\n')
    assert 'Ran 33 tests' in (ROOT / 'writer-repair-unittest.stderr.txt').read_text()
    workflow = (ROOT / 'workflow.yml').read_text()
    assert "github.event.head_commit.message == '" + q.MESSAGE + "'" in workflow
    assert q.PREFIX + '/request.json' in workflow and q.WORKFLOW_PATH in workflow
    assert 'runs-on: macos-15-intel' in workflow and 'ref: ' + q.HEAD in workflow
    assert workflow.index("module['workflow_admission']") < workflow.index('actions/setup-go@')
    assert 'cancel-in-progress: false' in workflow and 'persist-credentials: false' in workflow
    files = sorted(set(q.REQUIRED_INPUTS) | {'prepared-request.json', 'candidate.json', 'test_controller.py',
        'test_native_controls.py', 'test_profile_bindings.py', 'writer-checks.py', 'test_candidate_inventory.py', 'run_mock_tests.py', 'prior-linux-v1-23.stdout.raw', 'README.md', 'writer-repair-unittest.stdout.txt', 'writer-repair-unittest.stderr.txt', 'README.md', 'writer-unittest.stdout.txt', 'writer-unittest.stderr.txt'})
    proof = {'status': 'FROZEN_PREPARED_MACOS_NATIVE_UNEXECUTED', 'writer_finished': True,
        'root': str(ROOT), 'python': sys.version, 'source': q.HEAD, 'source_tree': q.TREE,
        'candidate_tree': q.CANDIDATE, 'main_observed': q.MAIN,
        'tracked_paths': 2710, 'payload_count': 17, 'modified': 10, 'added': 7,
        'payload_verbatim_proof': payloads, 'original_6e7_preimages': preimages, 'source_witnesses': witnesses,
        'runtime_function_preservation': {'unchanged': unchanged, 'changed': changed,
            'added': ['validate_go_list'], 'oracle_only_counts_changed': True, 'original_vm_stat_functions_verbatim': True,
            'old_controller_sha256': sha(OLD / 'qualify.py'), 'new_controller_sha256': sha(ROOT / 'qualify.py')},
        'frozen_native_controls': frozen,
        'source_derived_accounting_per_mode': {'old_roots_preserved': 26, 'new_original_positive_root': 'TestZeroFileRefusesReplacedName',
            'roots': 27, 'subtests': 31, 'pass_identities': 58, 'package_pass': 1, 'terminals': 59,
            'skip': 0, 'fail': 0, 'modes': ['normal', 'race'], 'cgo_enabled': '1',
            'bounds': 'Source-derived counts and mocked event streams only; native discovery/runtime pending.'},
        'go_list_binding': {'GoFiles_required': ['lock_unix.go', 'backupcrypt.go', 'fileident_unix.go', 'fileident_link_other.go'],
            'TestGoFiles_required_original': ['lock_symlink_unix_test.go', 'backup_path_hardening_test.go'],
            'Windows_files_ignored': ['lock_windows.go', 'lock_other.go', 'fileident_other.go', 'fileident_link_windows.go',
                'zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go']},
        'preparation_notes': ['Initial mock run passed with a Python regex escape warning; raw-string spelling corrected, initial logs preserved, final29method rerun passed without that warning. No controller/source payload changed for this correction.'],
        'comparator_repair': {'prior_profile': str(prior_profile), 'only_function_changed_from_prior_profile': 'create_candidate',
            'actual_full_lines_sorted_by_path': True, 'expected_status_path_list_unchanged': True,
            'multiplicity_preserved': True, 'staged_inventory_unchanged': True,
            'prior_linux_run': 52030912097, 'prior_failure_before_staging_and_go_tests': True,
            'retained_native_status_sha256': sha(ROOT / 'prior-linux-v1-23.stdout.raw'),
            'private_git_commands': 7, 'private_git_raw_streams': 14,
            'fixture_stops_at_next_pinned_tree_gate': True, 'native_go_qualification_claim': False},
        'private_git_fixture_files': {str(path.relative_to(ROOT)): {'bytes': path.stat().st_size, 'sha256': sha(path)}
            for path in sorted((ROOT / 'git-fixture-evidence').iterdir()) if path.is_file()},
        'entire_macos_draft1_preserved': {'files': len(saved_manifest), 'manifest_sha256': sha(SOURCE / 'macos-draft1-preservation.json'), 'saved_root': str(prior_profile)},
        'tests': {'command': 'python3 run_mock_tests.py --retain-git-fixture',
            'methods': 33, 'exit': 0, 'scope': 'Python contracts plus authorized private local Git fixture; no Go/SDK/native/controller runtime launch.'},
        'preservation': {'request_prepared_false': True, 'old_request_closed_unchanged': True,
            'frozen_windows_profile_modified': False, 'top_source_and_patch_modified': False,
            'refs_modified': False, 'published': False, 'native_executed': False, 'formal_approval': False},
        'bounds': ['Root owns the next claim, authorization, publication and launch. This profile is local PREPARED_NOT_OPEN/false only.',
            'Original Mac V2 process-group cleanup, complete RAW writes, capacity/deadline/output budgets, SDK hashes, source manifests, VCS stamping and final integrity functions remain byte exact.',
            'Normal and race must independently meet 27roots/31subs/58PASSidentities/packagePASS/zeroSkipFail on exact942eb3 tree.',
            'Windows helper and Windows-only tests are present in the same17payload tree but must be ignored on Darwin; no Windows result is inferred here.',
            'Native vm_stat free+inactive heuristic excludes purgeable pages; query timeout and post-capture size guard remain cooperative, not hard output/RSS limits or reservations. Process groups exclude escaped descendants.',
            'No fullsuite, packaged app, E2E/globalsetup, production data, held activation or physical erasure guarantee.'],
        'files': {name: {'bytes': (ROOT / name).stat().st_size, 'sha256': sha(ROOT / name)} for name in files}}
    (ROOT / 'writer-checks.json').write_text(json.dumps(proof, indent=2) + '\n')
    print(json.dumps({'status': proof['status'], 'inputs': 21, 'payloads': 17, 'mocks': 33,
        'request_sha256': sha(ROOT / 'request.json'), 'writer_checks_sha256': sha(ROOT / 'writer-checks.json')}, indent=2))


if __name__ == '__main__':
    main()
