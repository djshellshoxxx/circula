"""Independent retained Linux V1 failure review; archive/metadata reads only."""
from pathlib import Path
import hashlib
import importlib.util
import json
import re
import stat

ROOT = Path(__file__).resolve().parent
OUT = ROOT / 'linux-native'
PROFILE = ROOT / 'linux-profile'
spec = importlib.util.spec_from_file_location('review_linux_native_checks', ROOT / 'review-linux-native-checks.py')
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
report = m.verify()
check = m.check
H = m.H
load = m.load
request = json.loads(m.EXECUTED.read_text())
result = load('result.json')
receipts = load('receipts.json')
check(report['status'] == 'ACCEPTED_RETAINED_NATIVE_FAILURE_NOT_QUALIFIED', 'expected retained failure')
check(result['phase'] == 'candidate_creation' and result['error'] == "RuntimeError('candidate source scope mismatch before staging')", 'exact gate failure')
check(len(receipts) == 24 and result['native_go_test_commands_attempted'] == result['native_go_test_started_events'] == 0, 'actual command/start counts')

# Bind the retained terminal API records to this exact launched revision and ZIP.
run = json.loads((ROOT / 'linux-run-api.json').read_text())
jobs = json.loads((ROOT / 'linux-jobs-api.json').read_text())
artifacts = json.loads((ROOT / 'linux-artifacts-api.json').read_text())
check(run['id'] == 52030912097 and run['head_sha'] == 'd089940243a96ba99a2ef2e720387856a4cdc9d6' and
      run['head_branch'] == 'automation/circula-coordinator' and run['run_attempt'] == 1 and run['event'] == 'push' and
      run['path'] == request['workflow_path'] and run['status'] == 'completed' and run['conclusion'] == 'failure', 'terminal exact run API')
check(jobs['total_count'] == len(jobs['jobs']) == 1, 'one terminal native job')
job = jobs['jobs'][0]
check(job['id'] == 160876897821 and job['run_id'] == run['id'] and job['head_sha'] == run['head_sha'] and
      job['status'] == 'completed' and job['conclusion'] == 'failure' and job['runner_name'], 'executed terminal failure job')
check(artifacts['total_count'] == len(artifacts['artifacts']) == 1, 'one retained artifact')
artifact = artifacts['artifacts'][0]
check(artifact['id'] == 17943898372 and not artifact['expired'] and artifact['size_in_bytes'] == m.ARCHIVE.stat().st_size and
      artifact['digest'] == 'sha256:' + H(m.ARCHIVE.read_bytes()) and artifact['workflow_run']['head_sha'] == run['head_sha'] and
      artifact['workflow_run']['id'] == run['id'], 'terminal artifact ZIP API binding')
for folder in [OUT] + [p for p in OUT.rglob('*') if p.is_dir()]:
    check(not folder.is_symlink() and stat.S_IMODE(folder.stat().st_mode) == 0o700, 'private extraction directory')
check({str(p.relative_to(OUT)) for p in OUT.rglob('*') if p.is_file()} == set(load('evidence-manifest.json')) | {'evidence-manifest.json'}, 'exact extraction no extra files')

# Reproduce only the pure comparison over the recorded Git RAW, without Git execution.
status = [r for r in receipts if r['command'] == ['git', 'status', '--porcelain=v1', '--untracked-files=all']]
check(len(status) == 3 and all(not (OUT / r['stdout']['file']).read_bytes() for r in status[:2]), 'baseline status clean twice')
actual = (OUT / status[-1]['stdout']['file']).read_text().splitlines()
expected = sorted([' M ' + path for path in request['modified_paths']] + ['?? ' + path for path in request['added_paths']], key=lambda line: line[3:])
check(len(actual) == len(set(actual)) == len(expected) == 17 and sorted(actual, key=lambda line: line[3:]) == expected, 'exact seventeen path/status tuples, no additions omissions duplicates')
check(actual != expected, 'actual order triggers existing comparison')
tracked_first = sorted([' M ' + p for p in request['modified_paths']], key=lambda line: line[3:]) + sorted(['?? ' + p for p in request['added_paths']], key=lambda line: line[3:])
check(actual == tracked_first, 'recorded order tracked block then untracked block')
first = next(index for index, pair in enumerate(zip(actual, expected)) if pair[0] != pair[1])
check(first == 6 and actual[first] == ' M cmd/circula/lock_other.go' and expected[first] == '?? cmd/circula/fileident_link_other.go', 'first exact comparison mismatch')
controller = (OUT / 'inputs/qualify.py').read_text()
check("require(git('status', '--porcelain=v1', '--untracked-files=all').splitlines() == expected_unstaged," in controller, 'exact reviewed failing ordered comparison')
check(receipts[-1] == status[-1] and not any(r['command'][:2] in [['git', 'add'], ['git', 'commit'], ['go', 'test'], ['go', 'build'], ['go', 'list'], ['go', 'mod']] for r in receipts), 'terminal gate before staging dependencies compilation list tests')

# All ten original preimages were captured, and the baseline manifest is exact.
baseline = load('baseline-before-manifest.json')
prior = json.loads((ROOT.parent / 'circula-backup216-removal-linux-native-20261226/native/baseline-before-manifest.json').read_text())
check(baseline == prior and len(baseline) == 2703 and m.tree_id(baseline) == request['tree'], 'full original baseline metadata and tree')
sourcebinding = load('baseline-source-binding.json')
check(sourcebinding['clean'] is True and sourcebinding['tracked_paths'] == 2703 and sourcebinding['head'] == request['head'] and
      sourcebinding['tree'] == request['tree'] and set(sourcebinding['tests_absent']) == set(request['added_paths']) and
      all(sourcebinding['tests_absent'].values()), 'source binding prewrite all seven additions absent')
for path in request['modified_paths']:
    name = Path(path).name
    raw = (OUT / 'inputs' / ('baseline-' + name)).read_bytes()
    check(raw == (PROFILE / 'preimages' / name).read_bytes() and H(raw) == baseline[path]['sha256'] == sourcebinding['repair_preimages_sha256'][path] == request[name[:-3] + '_preimage_sha256'] and
          hashlib.sha1(b'blob ' + str(len(raw)).encode() + b'\0' + raw).hexdigest() == baseline[path]['git_blob'], 'ten original preimages archived body/hash/blob')
integrity = load('final-integrity.json')
check(integrity['inputs_mismatches'] == integrity['tools_mismatches'] == [] and
      sorted(integrity['source_mismatches']) == sorted(request['modified_paths']) and set(integrity['source']) == set(baseline), 'ten expected overlay source mismatches only')
for path, metadata in baseline.items():
    final = integrity['source'][path]
    if path in request['modified_paths']:
        raw = (OUT / 'inputs' / Path(path).name).read_bytes()
        expected_final = {'sha256': H(raw), 'bytes': len(raw), 'executable': metadata['git_mode'] == '100755'}
    else:
        expected_final = {'sha256': metadata['sha256'], 'bytes': metadata['bytes'], 'executable': metadata['git_mode'] == '100755'}
    check(final == expected_final, 'source baseline plus modified overlay final hash/mode correspondence')

# All24 executed child commands cleaned up successfully; negative helper exits are expected.
stage_order = ['send_sigterm', 'reap_after_sigterm', 'probe_after_reap_grace', 'probe_after_reap', 'probe_after_reap_grace',
               'escalation_decision', 'final_reap', 'final_group_probe_grace', 'final_group_probe', 'final_group_probe_grace']
for index, receipt in enumerate(receipts):
    check(receipt['error'] is None and receipt['cleanup_errors'] == [] and receipt['group_empty_confirmed'] is True and receipt['stderr']['bytes'] == 0, 'all24 clean errors/group/stderr')
    journal = receipt['cleanup_journal']
    check([e['stage'] for e in journal] == stage_order and len({e['pid'] for e in journal}) == 1 and
          not any(e['result'] == 'os_error' or 'errno' in e for e in journal), 'exact retained native cleanup journal')
    check(journal[5]['result'] == 'skip_sigkill_group_demonstrably_absent' and journal[3]['result'] == journal[8]['result'] == 'group_absent' and
          journal[4]['result'] == journal[9]['result'] == 'group_drained' and journal[6]['exit'] == receipt['exit'], 'absence and reap binding')
    for offset, timeout in [(2, 0.5), (7, 5)]:
        check(journal[offset]['timeout'] == timeout and journal[offset]['poll_seconds'] == journal[offset]['initial_settle_seconds'] == 0.05, 'cooperative grace timing')
    if index in [2, 3]:
        check(receipt['exit'] == -15 and not receipt['ok'] and receipt['accepted_expected_control'] is True and
              receipt['reason'] == ('deadline_abort' if index == 2 else 'output_budget_abort'), 'two expected helper negative exits')
    else:
        check(receipt['exit'] == 0 and receipt['ok'] is True and receipt['reason'] is None, '22 positive commands completed')
controls = load('native-controls-summary.json')
check(controls['status'] == 'PASS_FOUR_NATIVE_PROCESS_GROUP_CONTROLS' and controls['product_tests'] is False and
      [c['kind'] for c in controls['controls']] == ['positive', 'descendant', 'deadline', 'output'], 'four actual native helper controls')
for index, control in enumerate(controls['controls']):
    receipt = receipts[index]
    check(control['receipt'] == index and receipt['control'] == control['kind'] and
          ('NATIVE_' + control['kind'].upper() + '_READY').encode() in (OUT / receipt['stdout']['file']).read_bytes(), 'native fixture setup markers')

# The read-only formatter gate passed; SDK6 was captured and final host hashes match.
formatting = [r for r in receipts if Path(r['command'][0]).name == 'gofmt']
check(len(formatting) == 1 and formatting[0]['command'][1] == '-l' and len(formatting[0]['command'][2:]) == 17 and
      not (OUT / formatting[0]['stdout']['file']).read_bytes() and formatting[0]['stderr']['bytes'] == 0, 'all17 readonly formatting clean')
tools = load('tools-before.json')
env = tools['goenv']
check(env['GOVERSION'] == 'go1.26.12' and env['GOOS'] == 'linux' and env['GOARCH'] == 'amd64' and env['CGO_ENABLED'] == '1' and env['GOTOOLCHAIN'] == 'local' and
      env['GOFLAGS'] == '-buildvcs=true -mod=readonly -p=2', 'actual SDK runtime CGO/stamping/readonly scope')
sdk = env['GOROOT']
check(set(tools['sdk']) == {sdk + '/bin/' + p for p in ['go', 'gofmt']} | {sdk + '/pkg/tool/linux_amd64/' + p for p in ['compile', 'link', 'asm', 'cgo']} and
      set(integrity['tools']) == set(tools['sdk']) and all(integrity['tools'][path]['sha256'] == digest for path, digest in tools['sdk'].items()), 'SDK6 before and failure-final hashes equal')
check(tools['controller_sha256'] == request['controller_sha256'] and tools['system'] == 'Linux' and tools['machine'] == 'x86_64', 'actual Linux/controller binding')
execution_env = load('environment.json')
source = str(Path(env['GOMOD']).parent)
check(execution_env['GIT_DIR'] == source + '/.git' and execution_env['GIT_WORK_TREE'] == source and execution_env['GIT_INDEX_FILE'] == source + '/.git/index' and
      execution_env['GOMAXPROCS'] == '2' and execution_env['GOMEMLIMIT'] == '700MiB', 'explicit source bindings and Go soft resource configuration')

# Reparse every archived MemAvailable observation and match only observed minima.
observations = [json.loads(line) for line in (OUT / 'capacity-observations.jsonl').read_text().splitlines()]
memory, disks = [], []
for observation in observations:
    check(observation['path'] == '/proc/meminfo' and observation['error'] is None and observation['disk'] > 0, 'capacity observation successful')
    raw = observation['raw'].encode('ascii')
    matches = [re.fullmatch(r'MemAvailable:\s+([1-9][0-9]*)\s+kB\s*', line) for line in observation['raw'].splitlines() if line.startswith('MemAvailable:')]
    check(len(raw) <= 65536 and len(matches) == 1 and matches[0] is not None, 'bounded unique positive MemAvailable raw')
    value = int(matches[0][1]) * 1024
    check(observation['memory']['memory'] == value, 'capacity raw parsed estimate')
    memory.append(value)
    disks.append(observation['disk'])
check(len(observations) == 61 and result['minimum'] == {'disk': min(disks[1:]), 'memory': min(memory[1:])}, 'all root minima excluding preSDK observation')
missing = ['candidate-commit.json', 'candidate-before-manifest.json', 'candidate-after-normal-manifest.json',
           'candidate-after-race-manifest.json', 'candidate-final-manifest.json', 'normal-summary.json', 'race-summary.json', 'tools-after.json']
check(all(not (OUT / name).exists() for name in missing), 'missing phases not claimed reached')

report.update({
    'finished_artifact_review': True, 'run': run['id'], 'job': job['id'], 'artifact': artifact['id'], 'attempt': 1,
    'launch_head': run['head_sha'], 'terminal_api': {'run': run['conclusion'], 'job': job['conclusion'], 'artifact_digest_bound': True},
    'cause': {'classification': 'CONTROLLER_ORDERED_SCOPE_COMPARISON_FAILURE_BEFORE_STAGING',
        'actual_RAW': status[-1]['stdout'], 'actual_order': actual, 'expected_order': expected,
        'same_exact_17_status_path_tuples': True, 'first_difference_index_zero_based': first,
        'actual_tracked_then_untracked': True, 'expected_globally_sorted_by_path': True,
        'ordering_only_mismatch': True, 'product_assertion_failure_observed': False,
        'method': 'Pure reproduction of archived controller expression and RAW lists; no local Git/native execution.'},
    'reached': ['PreSDK request/workflow20pins/capacity admission', 'Four native helper controls', 'Exact2703 baseline source binding',
                'Go1.26.12 linux/amd64 CGO1 environment and SDK6 capture', 'Readonly gofmt17 clean',
                'Second unchanged baseline source binding', 'All10 original preimages captured',
                'All17 candidate payload writes followed by scope comparison'],
    'not_reached': ['Candidate staging/index tree proof/runner-local candidate commit', 'Dependencies SQLite preparation',
                    'Candidate Go-list/build-tag binding', 'Compilation/selected normal and race tests', 'Success final SDK/source gates'],
    'source_integrity': {'baseline_paths': 2703, 'baseline_tree_rebuilt': request['tree'], 'archived_original_preimages': 10,
        'final_original_path_hashes': 2703, 'expected_overlay_mismatches': 10, 'other_original_entries_unchanged': 2693,
        'added7_actual_bytes_not_in_final_source_map': 'Archived input bytes and exact status names retained; final source snapshot enumerates original baseline paths only because candidate creation did not complete.',
        'inputs_mismatches': [], 'SDK6_failure_final_mismatches': []},
    'runtime_controls': {'receipts': 24, 'positive_exit0_ok': 22, 'expected_negative_helpers_exit_minus15': 2,
        'cleanup_journal_entries': 240, 'absence_skipKILL': 24, 'KILL': 0, 'OS_errors': 0,
        'four_helper_controls_passed': True, 'native_KILL_or_EPERM_branches_executed': False},
    'native_host': {k: tools[k] for k in ['python', 'machine', 'host_platform', 'system']},
    'resources': {'observations': 61, 'minimum_root_disk_bytes': min(disks[1:]), 'minimum_root_MemAvailable_estimate_bytes': min(memory[1:]),
        'controller_seconds': result['seconds'], 'formatter17_clean': True},
    'bounds': ['Retained terminal native controller failure is not source942 Linux qualification; zero selected Go test commands/events and no product assertion outcomes.',
        'Archive/RAW/log/metadata rehash only; unarchived full-source or SDK bytes were not locally rehashed or executed.',
        'Original2703 baseline source map remains SNAPSHOT source at failure; ten source mismatches are expected overlay writes, not an accepted candidate source proof.',
        'POSIX groups/cooperative polling/time/output only; escaped descendants not contained, Linux MemAvailable is an estimate not reservation/hard cap.',
        'No unchanged retry authorized by this review; changed controller scope comparator requires new review and new exact launch.',
        'No globalowner/integrationauthority/ref/main/formal/protection/adoption/deployment changes or claims.'],
    'findings': [{'severity': 'BLOCKING_NATIVE_ACCEPTANCE', 'location': 'archived qualify.py create_candidate ordered unstaged comparison',
                  'detail': 'List order differs despite exact17 allowed path/status tuples. Linux V1 stops before staging and selected tests.'}],
})
output = ROOT / 'review-linux-native.json'
output.write_text(json.dumps(report, indent=2) + '\n')
output.chmod(0o600)
print(json.dumps({'status': report['status'], 'ordering_only_mismatch': True, 'receipts': 24, 'go_test_commands': 0,
                  'report_bytes': output.stat().st_size, 'report_sha256': H(output.read_bytes())}, indent=2))
