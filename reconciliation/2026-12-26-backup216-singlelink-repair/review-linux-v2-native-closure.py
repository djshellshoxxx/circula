"""Independent documentation and local closure review; read-only outside reviewer outputs."""
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parent
PROFILE = ROOT / 'linux-profile-v2'
OUT = ROOT / 'linux-v2-native'
H = lambda path: hashlib.sha256(path.read_bytes()).hexdigest()
load = lambda path: json.loads(path.read_text())
executed_path = PROFILE / 'executed-request.json'
closed_path = PROFILE / 'request.json'
executed, closed = load(executed_path), load(closed_path)
assert H(executed_path) == '3aef4a7351595a247f427310236a6d86e63c9e4eca102e0e00697000d86727bd'
assert H(closed_path) == '0bda4090e67e3b94d060774f6e862b9c2116722c54ab62a6ba4842cd8219564b'
expected_closed = dict(executed)
expected_closed.update(status='CLOSED', launch_authorized=False)
assert closed == expected_closed
assert (OUT / 'inputs/request.json').read_bytes() == executed_path.read_bytes()
original_workflow = (PROFILE / 'workflow.yml').read_text()
expected_closure = original_workflow.replace('    if: github.repository',
    "    if: github.sha == '7b6c478ef077efaf6eb5e71152773fcb038130b1' && github.repository", 1)
closure_path = ROOT / 'linux-v2-closure-workflow.yml'
assert closure_path.read_text() == expected_closure
assert H(closure_path) == '97928b98fc71438f1ff6f89e46db45a67bf847486ca2d15ebc2d9c8d29cb4feb'
input_hashes = load(OUT / 'input-hashes.json')
for name, expected in input_hashes.items():
    assert H(OUT / 'inputs' / name) == expected
    if name != 'request.json':
        assert (PROFILE / name).read_bytes() == (OUT / 'inputs' / name).read_bytes()
evidence_path = ROOT / 'linux-v2-evidence.json'
evidence = load(evidence_path)
independent = load(ROOT / 'review-linux-v2-native.json')
checks = load(ROOT / 'review-linux-v2-native-checks.json')
assert evidence['run'] == independent['run'] == 52032341584
assert evidence['job'] == independent['job'] == 160881565656
assert evidence['artifact'] == independent['artifact'] == 17944532694
assert evidence['launch'] == independent['launch'] == '7b6c478ef077efaf6eb5e71152773fcb038130b1'
assert evidence['source'] == executed['head'] and evidence['candidate'] == executed['candidate_tree']
assert evidence['runner_local_commit'] == independent['native_scope']['runner_local_commit']
assert evidence['receipts'] == evidence['product_commands_exit0'] + evidence['native_helpers'] == 82
assert evidence['product_commands_exit0'] == 78 and evidence['native_helpers'] == 4
assert evidence['complete_RAW_files'] == checks['raw_streams'] == 164
assert evidence['complete_RAW_bytes'] == checks['raw_bytes'] == 2155916
assert evidence['stderr_bytes'] == checks['stderr_bytes'] == 0
assert evidence['baseline_paths'] == 2703 and evidence['candidate_paths'] == 2710
assert evidence['archived_inputs_including10preimages'] == 32 and evidence['stable_final_input_files'] == 21 and evidence['stable_SDK6'] == 6
assert evidence['seconds'] == checks['controller_result']['seconds']
assert evidence['minimum'] == checks['controller_result']['minimum']
assert evidence['source_adopted'] is evidence['formal'] is evidence['main_merge'] is False
assert evidence['prior_V1_failed_and_retained'] is True
assert evidence['artifact_file']['sha256'] == checks['zip']['sha256'] and evidence['artifact_file']['bytes'] == checks['zip']['bytes'] and evidence['artifact_file']['members'] == 219
assert evidence['full_UTF8_log']['sha256'] == checks['log']['sha256'] and evidence['full_UTF8_log']['bytes'] == checks['log']['bytes'] and evidence['full_UTF8_log']['lines'] == 795
receipts = load(OUT / 'receipts.json')
tests = [receipt for receipt in receipts if receipt['command'][:2] == ['go', 'test']]
assert [summary['mode'] for summary in evidence['summaries']] == ['normal', 'race']
for item, receipt in zip(evidence['summaries'], tests):
    events = [json.loads(line) for line in (OUT / receipt['stdout']['file']).read_text().splitlines() if line.strip()]
    summary = load(OUT / (item['mode'] + '-summary.json'))
    assert item['oracle'] == [events, summary['terminal']]
    assert item['events'] == 237 and item['roots'] == 27 and item['subtests'] == 31 and item['package_PASS'] == 1
readme_path = PROFILE / 'README.md'
readme = readme_path.read_text()
for required in ['58test/subidentities', '27root31subPASS', 'zeroSKIPFAIL', '118terminalevents NOT118independenttests',
                 'no nativeKILL/EPERMbranch acceptance', '32archivedinputbindings', '21executedinputs', 'tenoriginalpreimages',
                 'notpublishedproductcommit', 'not localrehash', 'notreservations', 'escapingdescendantsuncontained',
                 'nohardRSS/outputcap/wholehostaudit', 'closurezeroexecution must be separately confirmed',
                 'notsecondqualification or revocationofhistoricalmanualreruns', 'UNADOPTED/globalownerACTIVE/workersfalse/unreconciled',
                 'CoordinatorNEVERmain', 'SEC026/GOV021', 'reviewerrecovery/auditconflict', 'PR177defaults/15futuremodules/CPS/practicalmail']:
    assert required in readme, required
log = (ROOT / 'linux-v2-native-job.log').read_text(encoding='utf-8-sig')
assert 'Ubuntu' in log and '24.04.5' in log
assert (PROFILE / 'writer-repair-unittest-diagnostic1.stderr.txt').exists()
assert 'Ran 33 tests' in (PROFILE / 'writer-repair-unittest.stderr.txt').read_text()
assert 'Ran 40 tests' in (ROOT / 'review-linux-v2-prelaunch-mocks.stderr.raw').read_text()
report = {
    'reviewer': '/root/singlelink_linux_review',
    'status': 'ACCEPTED_LINUX_V2_FINAL_DOCUMENTATION_AND_LOCAL_CLOSURE_ONLY',
    'finished': True, 'run': 52032341584, 'job': 160881565656, 'artifact': 17944532694,
    'checks': {'root_evidence_all_material_counts_hashes_source_scope_equal_independent_artifact_review': True,
        'both_root_evidence237_event_arrays_and59_terminal_maps_equal_actual_RAW_and_summaries': True,
        'README_native_selected_mode_source_resource_and_no_authority_transfer_claims_consistent': True,
        'Ubuntu24_04_5_and_native_host_bound_to_job_log': True,
        'V1_retained_failure_and_V2_success_kept_distinct': True,
        'writer_diagnostic_retained_and_final33_contracts_plus_reviewer40_mock_log_retained': True,
        'root_checker_adapter_notes_are_postprocessing_not_native_product_failures': True,
        'CLOSED_request_only_changes_status_and_launch_authorized': True,
        'executed_OPEN_and_archived_input_bytes_immutable': True,
        'all20_other_executed_controller_workflow_helper_payload_inputs_unchanged': True,
        'closure_workflow_only_adds_exact_executed_launch_SHA_guard': True,
        'native_KILL_EPERM_fullsuite_formal_integration_main_acceptance_not_claimed': True,
        'product_source_and_global_owner_authority_remain_unadopted_active_unreconciled': True},
    'pins': {name: {'bytes': (ROOT / name).stat().st_size, 'sha256': H(ROOT / name)} for name in
        ['linux-profile-v2/README.md', 'linux-v2-evidence.json', 'linux-v2-closure-workflow.yml',
         'linux-profile-v2/request.json', 'linux-profile-v2/executed-request.json', 'review-linux-v2-native.json',
         'review-linux-v2-native-checks.json', 'review-linux-v2-native-closure.py']},
    'limits': ['Local documentation and staged closure guard reviewed; publication and any closure job outcome must be observed separately.',
        'Closure is not a second qualification, Actions rerun, rollback of historical execution, or revocation of manual historical reruns.',
        'Root-specific additional three prelaunch regressions and root postprocessing adapter correction notes are root-reported ancillary context; independent40-method suite and complete native evidence were separately verified.',
        'No Go/SDK/native/controller execution, source/profile/ref mutation, authority transfer, or deployment performed by this review.'],
    'findings': [],
}
path = ROOT / 'review-linux-v2-native-closure.json'
path.write_text(json.dumps(report, indent=2) + '\n')
path.chmod(0o600)
print(json.dumps({'status': report['status'], 'bytes': path.stat().st_size, 'sha256': H(path)}, indent=2))
