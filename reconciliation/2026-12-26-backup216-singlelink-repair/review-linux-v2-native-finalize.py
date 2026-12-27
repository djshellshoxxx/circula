"""Detailed independent Linux V2 artifact review record; no native execution."""
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parent
OUT = ROOT / 'linux-v2-native'
H = lambda raw: hashlib.sha256(raw).hexdigest()
load = lambda name: json.loads((OUT / name).read_text())
checks = json.loads((ROOT / 'review-linux-v2-native-checks.json').read_text())
assert checks['status'] == 'ACCEPTED_SELECTED_NATIVE_LINUX_V2_CONFIRMED_LINK_CALLERS_NORMAL_RACE_ARTIFACT_REVIEW'
request = load('inputs/request.json')
receipts = load('receipts.json')
inputs = load('input-hashes.json')
tools = load('tools-before.json')
aftertools = load('tools-after.json')
integrity = load('final-integrity.json')
assert set(integrity['inputs']) == set(inputs) and len(inputs) == 21
for name, expected in inputs.items():
    archived = (OUT / 'inputs' / name).read_bytes()
    assert integrity['inputs'][name] == {'sha256': expected, 'bytes': len(archived), 'executable': False}
    assert H(archived) == expected
assert set(integrity['tools']) == set(tools['sdk']) and len(tools['sdk']) == 6
for name, expected in tools['sdk'].items():
    assert integrity['tools'][name]['sha256'] == expected == aftertools['sdk'][name]
    assert integrity['tools'][name]['bytes'] > 0 and integrity['tools'][name]['executable'] is True
assert aftertools['inputs'] == inputs
observations = [json.loads(line) for line in (OUT / 'capacity-observations.jsonl').read_text().splitlines()]
for index, filename in [(0, 'workflow-admission.json'), (1, 'admission.json')]:
    record = observations[index]
    assert load(filename) == dict(record['memory'], disk=record['disk'])
assert load('workflow-admission.json')['disk'] >= 1 << 30 and load('workflow-admission.json')['memory'] >= 7 << 29
assert load('admission.json')['disk'] >= 1 << 30 and load('admission.json')['memory'] >= 7 << 29
tests = [receipt for receipt in receipts if receipt['command'][:2] == ['go', 'test']]
positivezero = []
for receipt in tests:
    events = [json.loads(line) for line in (OUT / receipt['stdout']['file']).read_text().splitlines() if line.strip()]
    outcomes = [event for event in events if event.get('Test') == 'TestZeroFileRefusesReplacedName' and event['Action'] in ['pass', 'fail', 'skip']]
    assert len(outcomes) == 1 and outcomes[0]['Action'] == 'pass'
    positivezero.append({'race': '-race' in receipt['command'], 'action': 'pass'})
assert positivezero == [{'race': False, 'action': 'pass'}, {'race': True, 'action': 'pass'}]
def raw_for(command):
    matching = [receipt for receipt in receipts if receipt['command'] == command]
    assert len(matching) == 1
    return (OUT / matching[0]['stdout']['file']).read_text()
listing = json.loads(raw_for(['go', 'list', '-json', './cmd/circula']))
assert 'fileident_link_other.go' in listing['GoFiles'] and 'fileident_unix.go' in listing['GoFiles']
assert 'fileident_link_windows.go' in listing['IgnoredGoFiles'] and 'zz_probe_windows_controls_test.go' in listing['IgnoredGoFiles'] and 'zz_singlelink_windows_test.go' in listing['IgnoredGoFiles']
commit = load('candidate-commit.json')
assert commit['head'] == checks['controller_result']['candidate_head'] == '69eb1061fe8bd0a0243175d003eae01a0f748ac7'
report = {
    'reviewer': '/root/singlelink_linux_review',
    'status': checks['status'], 'finished_artifact_review': True, 'pending_final_doc_closure_review': True,
    'run': 52032341584, 'job': 160881565656, 'artifact': 17944532694, 'attempt': 1,
    'launch': '7b6c478ef077efaf6eb5e71152773fcb038130b1',
    'checks': {name: {'bytes': (ROOT / name).stat().st_size, 'sha256': H((ROOT / name).read_bytes())}
               for name in ['review-linux-v2-native-checks.py', 'review-linux-v2-native-checks.json',
                            'review-linux-v2-native-finalize.py']},
    'native_scope': {'host': tools['host_platform'], 'hostPython': tools['python'], 'go': 'go1.26.12 linux/amd64', 'cgo': '1',
        'source_parent': request['head'], 'baseline_tree': request['tree'], 'candidate_tree': request['candidate_tree'],
        'runner_local_commit': commit['head'], 'published_product_commit': False,
        'modes': ['normal', 'race'], 'each_mode': {'root_pass': 27, 'sub_pass': 31, 'package_pass': 1,
            'skip': 0, 'fail': 0, 'GoJSONevents': 237}, 'same_test_sub_identities_each_mode': 58,
        'both_mode_test_sub_outcomes': 116, 'package_outcomes': 2, 'terminal_events': 118,
        'terminal_events_are_not_independent_tests': True, 'original_positivezero': positivezero,
        'Unix_link_wrapper_selected_and_original_Unix_singleLink_compiled': True,
        'Windows_link_helper_C4_and_direct_Windows_test_ignored': True},
    'runtime_controls': {'controller_product_commands_exit0_ok': 78, 'helper_positive_exit0_ok': 2,
        'helper_expected_abort_exit_minus15_okfalse': 2, 'expected_reasons': ['deadline_abort', 'output_budget_abort'],
        'receipts': 82, 'RAW_streams': 164, 'RAW_bytes': 2155916, 'stderr_bytes': 0,
        'cleanup_entries': 820, 'proved_absence_skipKILL': 82, 'KILL': 0, 'OS_errors': 0,
        'observations': 'All four fresh native Linux helper controls passed including descendant setup marker and controller-observed stopped heartbeat. All82 direct-child reaps and groupabsence journals checked. Native KILL/EPERM/error branches remain unexecuted; their mock coverage is separate.'},
    'source_integrity': {'baseline_files': 2703, 'candidate_files': 2710, 'modified_originals': 10, 'added_paths': 7,
        'baseline_all2703_metadata_equal_prior_original_source': True,
        'candidate_all2710_metadata_equal_original_plus_frozen17_payloads': True,
        'both_git_tree_IDs_rebuilt_from_all_leaf_metadata': True, 'only17_changed_paths': True,
        'all_other2693_original_entries_unchanged': True, 'four_phase_candidate_maps_equal': True,
        'final_source2710_inputs21_SDK6_mismatches': [], 'executed_OPEN_sha256': H((OUT / 'inputs/request.json').read_bytes()),
        'archived_executed_inputs_with_actual_workflow': 22, 'archived_original_preimages': 10,
        'SDK6_before_after_and_final_integrity_equal': True, 'SDK6_final_executable_metadata_checked': True,
        'actual_workflow_verified_beforeSDK': True, 'GOMOD_GitDir_WorkTree_Index_and_all82childcwd_explicit': True,
        'readonly_modules': True, 'VCSstamping_enabled': True, 'RAW_sole_parent_candidate_tree_index_clean_status_GoList_verified': True,
        'actual_unsorted17_full_status_tuples_canonicalize_exactly': True,
        'staged17_full_status_tuples_multiplicity_and_order_strict': True,
        'strict_readonly_gofmt_all17_clean': True, 'encoded_testbinary_buildinfo_extracted': False,
        'rehash_scope': 'Every archived byte, source payload, original preimage, RAW, ZIP and log locally rehashed. Fullsource/SDK6 remain host-hashed metadata plus boundary/final cross-checks; their unarchived complete bodies were not locally rehashed.'},
    'resources': {'runtime_seconds': checks['controller_result']['seconds'],
        'minimum_disk_bytes': checks['controller_result']['minimum']['disk'],
        'minimum_MemAvailable_kernel_estimate_bytes': checks['controller_result']['minimum']['memory'],
        'capacity_observations_reparsed_from_complete_raw': 1261,
        'preSDK_and_root_admission_match_corresponding_raw': True,
        'maximum_observed_capacity_read_seconds': checks['capacity_read_max_observed_seconds'],
        'bounds': 'MemAvailable estimate not reservation; cooperative polling/time/output and Go soft700MiB/p2 controls, no hard RSS/outputcap or immediate availability guarantee. SDK setup outside controller polling; no wholehost/continuous fullSDK audit.'},
    'archive': checks['zip'], 'log': checks['log'],
    'preserved_limits': ['Linux V1 ordering failure is retained and remains not qualified; V2 is a new changed controller and new exact launch.',
        'This selected58identity normal/race qualification applies to exact942 source and hosted Linux/amd64 CGO1 only; no fullsuite/fullPR/formal/protection/adoption/integration/main qualification.',
        'POSIX process group only; escaping descendants are not contained. Native KILL/EPERM/error branch acceptance is not inferred.',
        'Global/source/integration owner remains ACTIVE/unreconciled; no authority transfer, product refs, main merge, deployment or held activation.',
        'SEC026/GOV021/reviewerrecovery/auditconflict/PR177 defaults/future15/CPS/practicalmail/privacy/licence/release and TLS/stamping boundaries preserved; no secret-env reads or oldroot cleanup.'],
    'findings': [],
}
path = ROOT / 'review-linux-v2-native.json'
path.write_text(json.dumps(report, indent=2) + '\n')
path.chmod(0o600)
print(json.dumps({'status': report['status'], 'report_bytes': path.stat().st_size, 'report_sha256': H(path.read_bytes())}, indent=2))
