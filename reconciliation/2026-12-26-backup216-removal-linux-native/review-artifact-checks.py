"""Independent archived-byte/metadata review. No native code or product process execution."""
from pathlib import Path, PurePosixPath
import hashlib
import json
import stat
import re
import zipfile

ROOT = Path(__file__).resolve().parent
OUT = ROOT / 'native'
ARCHIVE = ROOT / 'native-original.zip'
LOG = ROOT / 'native-full.log'
PRIOR = ROOT.parent / 'circula-backup216-retention-repair-20261226' / 'native'
H = lambda raw: hashlib.sha256(raw).hexdigest()
load = lambda name: json.loads((OUT / name).read_text())


def check(ok, message):
    if not ok:
        raise AssertionError(message)


def strict_events(raw, selected, subs, package):
    required = set(selected) | set(subs)
    check(len(selected) == len(set(selected)) == 26 and len(subs) == len(set(subs)) == 31 and len(required) == 57, 'identity contract')
    events = [json.loads(line) for line in raw.decode().splitlines() if line.strip()]
    started, ended, terminal = set(), set(), {}
    opened = closed = False
    for index, event in enumerate(events):
        check(isinstance(event, dict) and event.get('Package') == package and not closed, 'package/after-terminal')
        action, name = event.get('Action'), event.get('Test', '')
        check(action in ('start', 'run', 'pause', 'cont', 'output', 'pass'), 'unknown/fail/skip action')
        text = event.get('Output', '')
        check(not text.startswith(('panic:', 'fatal error:')) and 'last intact archive did not survive retention' not in text, 'failure output')
        if action == 'start':
            check(index == 0 and not opened and not name, 'initial package start')
            opened = True
            continue
        check(opened, 'event before package start')
        if name:
            check(name in required, 'unexpected identity')
            parent = name.rsplit('/', 1)[0] if '/' in name else ''
            if action == 'run':
                check(name not in started and (not parent or parent in started - ended), 'duplicate/unparented start')
                started.add(name)
            else:
                check(name in started - ended, 'event outside active identity')
                if action == 'pass':
                    check(all(c in ended for c in required if c.startswith(name + '/')), 'early parent terminal')
                    ended.add(name)
                    terminal[name] = action
                else:
                    check(action in ('pause', 'cont', 'output'), 'invalid test action')
        elif action == 'pass':
            check(started == ended == required, 'early/incomplete package terminal')
            closed = True
            terminal[''] = action
        else:
            check(action == 'output', 'invalid package action')
    check(opened and closed and set(terminal) == required | {''}, 'incomplete Go JSON')
    return {'events': len(events), 'top_pass': 26, 'sub_pass': 31, 'package_pass': 1, 'skip_fail': 0, 'terminal': terminal}


def verify_failure(names, manifest, receipts, raw_total, stderr_total, result):
    check(result['status'] == 'BLOCKED_OR_UNEXPECTED_FAILURE', 'unrecognized failure status')
    request = json.loads((ROOT / 'executed-request.json').read_text())
    check((OUT / 'inputs/request.json').read_bytes() == (ROOT / 'executed-request.json').read_bytes(), 'failure executed request immutable')
    hashes = load('input-hashes.json')
    check(len(hashes) == 16, 'failure all sixteen input hashes')
    for name, value in hashes.items():
        raw = (OUT / 'inputs' / name).read_bytes()
        check(H(raw) == value, 'failure archived input hash')
        if name != 'request.json': check(raw == (ROOT / name).read_bytes(), 'failure frozen local input')
    check(load('workflow-input-hashes.json') == hashes, 'failure preSDK input binding')
    check((OUT / 'inputs/actual-workflow.yml').read_bytes() == (ROOT / 'workflow.yml').read_bytes(), 'failure actual reviewed workflow')
    test_receipts = [r for r in receipts if r['command'][:2] == ['go', 'test']]
    starts = []
    for receipt in test_receipts:
        for line in (OUT / receipt['stdout']['file']).read_text().splitlines():
            try: event = json.loads(line)
            except ValueError: continue
            if event.get('Action') == 'run' and event.get('Test'): starts.append(event['Test'])
    check(result['commands'] == len(receipts) and result['native_go_test_commands_attempted'] == len(test_receipts) and result['native_go_test_started_events'] == len(starts) and result['native_go_test_events_started'] == bool(starts), 'failure truthful command/start accounting')
    if 'gofmt clean' in result.get('error', ''):
        check(not test_receipts and not starts and not (OUT / 'candidate-commit.json').exists(), 'format failure before tests/candidate')
        formatting = [r for r in receipts if Path(r['command'][0]).name == 'gofmt' and r['command'][1] == '-l']
        differences = [r for r in receipts if Path(r['command'][0]).name == 'gofmt' and r['command'][1] == '-d']
        check(len(formatting) == len(differences) == 1 and (OUT / formatting[0]['stdout']['file']).read_bytes().strip(), 'format failure list and complete diff receipts')
    full_log = LOG.read_bytes(); text = full_log.decode('utf-8-sig')
    printed = []
    for line in text.splitlines():
        match = re.match(r'^\S+Z (\{"command":.*)$', line)
        if match:
            value = json.loads(match[1])
            if 'group_empty_confirmed' in value and 'stdout' in value: printed.append(value)
    check(printed == receipts, 'failure full log/complete RAW receipt equality')
    return {'reviewer': '/root/rem_native_review', 'status': 'ACCEPTED_RETAINED_NATIVE_FAILURE_NOT_QUALIFIED',
            'zip': {'bytes': ARCHIVE.stat().st_size, 'sha256': H(ARCHIVE.read_bytes()), 'crc_unique_safe_members': len(names)},
            'log': {'bytes': len(full_log), 'sha256': H(full_log), 'lines': len(text.splitlines()), 'all_printed_receipts_equal_archive': True},
            'manifest_bindings': len(manifest), 'receipts': len(receipts), 'raw_streams': len(receipts)*2, 'raw_bytes': raw_total, 'stderr_bytes': stderr_total,
            'controller_result': result, 'go_test_commands_attempted': len(test_receipts), 'actual_run_events': starts,
            'normal_summary_present': (OUT / 'normal-summary.json').exists(), 'race_summary_present': (OUT / 'race-summary.json').exists(),
            'candidate_commit_present': (OUT / 'candidate-commit.json').exists(), 'cleanup_errors': [{'receipt': i, 'errors': r.get('cleanup_errors'), 'group_empty': r.get('group_empty_confirmed'), 'journal': r.get('cleanup_journal')} for i, r in enumerate(receipts) if r.get('cleanup_errors') or r.get('group_empty_confirmed') is not True], 'actual_commands': [r['command'] for r in receipts], 'bounds': ['Retained terminal failure is not selected Go acceptance; no missing phase is inferred executed.', 'Archive bytes/RAW/log and metadata review only; no local native Go execution.']}


def verify():
    with zipfile.ZipFile(ARCHIVE) as archive:
        check(archive.testzip() is None, 'ZIP CRC')
        names = archive.namelist()
        check(len(names) == len(set(names)), 'duplicate ZIP names')
        for member in archive.infolist():
            name = PurePosixPath(member.filename)
            check(not name.is_absolute() and '..' not in name.parts and '\\' not in member.filename and not member.is_dir(), 'unsafe ZIP path')
            check(stat.S_IFMT(member.external_attr >> 16) in (0, stat.S_IFREG), 'nonregular ZIP member')
            path = OUT.joinpath(*name.parts)
            check(path.is_file() and not path.is_symlink() and stat.S_IMODE(path.stat().st_mode) == 0o600, 'private regular extraction')
            check(path.read_bytes() == archive.read(member), 'ZIP/extracted byte mismatch')
    manifest = load('evidence-manifest.json')
    check(set(names) == set(manifest) | {'evidence-manifest.json'}, 'exact evidence-manifest path set')
    for name, meta in manifest.items():
        raw = (OUT / name).read_bytes()
        check(len(raw) == meta['bytes'] and H(raw) == meta['sha256'], 'manifest binding ' + name)
    receipts = load('receipts.json')
    if load('result.json')['status'] != 'QUALIFIED_SELECTED_NATIVE_LINUX_RETENTION_LOCK_REMOVAL_NORMAL_RACE':
        raw_total = stderr_total = 0
        for receipt in receipts:
            for field in ('stdout', 'stderr'):
                meta = receipt[field]
                check(Path(meta['file']).name == meta['file'], 'failed receipt RAW path')
                raw = (OUT / meta['file']).read_bytes()
                check(len(raw) == meta['bytes'] and H(raw) == meta['sha256'], 'failed receipt complete RAW commitment')
                raw_total += len(raw)
                stderr_total += len(raw) if field == 'stderr' else 0
        return verify_failure(names, manifest, receipts, raw_total, stderr_total, load('result.json'))
    raw_total = stderr_total = 0
    for i, receipt in enumerate(receipts):
        check(receipt['cleanup_errors'] == [] and receipt['group_empty_confirmed'] is True, 'receipt cleanup')
        journal = receipt['cleanup_journal']
        check(journal and all(entry['result'] != 'os_error' and 'errno' not in entry for entry in journal), 'cleanup journal retained error')
        check(journal[0]['stage'] == 'send_sigterm', 'cleanup starts TERM')
        check(len({entry['pid'] for entry in journal}) == 1, 'cleanup journal PID binding')
        for stage in ('reap_after_sigterm', 'escalation_decision', 'final_reap'):
            check(sum(entry['stage'] == stage for entry in journal) == 1, 'cleanup stage uniqueness')
        for stage, timeout in (('probe_after_reap', 0.5), ('final_group_probe', 5)):
            grace = [e for e in journal if e['stage'] == stage + '_grace']
            probes = [e for e in journal if e['stage'] == stage]
            check(len(grace) == 2 and grace[0]['result'] == 'bounded_group_drain_started' and grace[0]['timeout'] == timeout and grace[0]['initial_settle_seconds'] == grace[0]['poll_seconds'] == 0.05, 'bounded explicit grace journal')
            check(probes and all(e['result'] in ('group_present', 'group_absent') for e in probes), 'ordinary presence/absence probes only')
            check(grace[1]['result'] in ('group_drained', 'group_drain_grace_expired'), 'grace terminal')
            check((grace[1]['result'] == 'group_drained' and probes[-1]['result'] == 'group_absent') or (grace[1]['result'] == 'group_drain_grace_expired' and all(e['result'] == 'group_present' for e in probes) and grace[1]['seconds'] >= timeout), 'grace observed terminal correspondence')
            check(journal.index(grace[0]) < journal.index(probes[0]) <= journal.index(probes[-1]) < journal.index(grace[1]), 'grace/probe ordering')
        decision = next(entry['result'] for entry in journal if entry['stage'] == 'escalation_decision')
        pregrace = [e for e in journal if e['stage'] == 'probe_after_reap_grace']
        finalgrace = [e for e in journal if e['stage'] == 'final_group_probe_grace']
        check(finalgrace[-1]['result'] == 'group_drained' and journal[-1] == finalgrace[-1], 'final group absence proved')
        check((pregrace[-1]['result'] == 'group_drained' and decision == 'skip_sigkill_group_demonstrably_absent' and not any(e['stage'] == 'send_sigkill' for e in journal)) or (pregrace[-1]['result'] == 'group_drain_grace_expired' and decision == 'sigkill_required_absence_not_proven' and sum(e['stage'] == 'send_sigkill' for e in journal) == 1), 'SIGKILL only after unsuccessful bounded drainage')
        final_reap = next(entry for entry in journal if entry['stage'] == 'final_reap')
        check(final_reap['result'] == 'direct_child_reaped' and final_reap['exit'] == receipt['exit'], 'bounded final child reap')
        for field in ('stdout', 'stderr'):
            meta = receipt[field]
            check(Path(meta['file']).name == meta['file'], 'receipt RAW path')
            raw = (OUT / meta['file']).read_bytes()
            check(len(raw) == meta['bytes'] and H(raw) == meta['sha256'], 'RAW binding')
            raw_total += len(raw)
            stderr_total += len(raw) if field == 'stderr' else 0
        if receipt['control'] in ('deadline', 'output'):
            wanted = 'deadline_abort' if receipt['control'] == 'deadline' else 'output_budget_abort'
            check(receipt['error'] is None and receipt['exit'] in (-15, -9) and receipt['reason'] == wanted and not receipt['ok'] and receipt['accepted_expected_control'], 'expected negative native control')
        else:
            if load('result.json')['status'] == 'QUALIFIED_SELECTED_NATIVE_LINUX_RETENTION_LOCK_REMOVAL_NORMAL_RACE':
                check(receipt['error'] is None and receipt['exit'] == 0 and receipt['reason'] is None and receipt['ok'] is True, 'product/positive command failure')
    result = load('result.json')
    if result['status'] != 'QUALIFIED_SELECTED_NATIVE_LINUX_RETENTION_LOCK_REMOVAL_NORMAL_RACE':
        return verify_failure(names, manifest, receipts, raw_total, stderr_total, result)
    format_checks = [r for r in receipts if Path(r['command'][0]).name == 'gofmt' and r['command'][1:2] == ['-l']]
    check(len(format_checks) == 1 and len(format_checks[0]['command'][2:]) == 12 and not (OUT / format_checks[0]['stdout']['file']).read_bytes().strip() and format_checks[0]['stderr']['bytes'] == 0, 'strict readonly formatter gate for all twelve inputs')
    check(not any(Path(r['command'][0]).name == 'gofmt' and '-w' in r['command'] for r in receipts), 'no formatter write')
    controls = load('native-controls-summary.json')
    check(controls['status'] == 'PASS_FOUR_NATIVE_PROCESS_GROUP_CONTROLS' and controls['product_tests'] is False, 'native control summary')
    check([c['kind'] for c in controls['controls']] == ['positive', 'descendant', 'deadline', 'output'], 'four control identities')
    check([r['control'] for r in receipts if r['control']] == ['positive', 'descendant', 'deadline', 'output'], 'exact four control receipts')
    for c in controls['controls']:
        receipt = receipts[c['receipt']]
        check(receipt['control'] == c['kind'] and receipt['stderr']['bytes'] == 0, 'control receipt binding')
        check(('NATIVE_' + c['kind'].upper() + '_READY').encode() in (OUT / receipt['stdout']['file']).read_bytes(), 'native fixture setup witness')
        check(c['exit'] == receipt['exit'] and c['ok'] == receipt['ok'] and c['reason'] == receipt['reason'], 'control result binding')
    request = json.loads((ROOT / 'executed-request.json').read_text())
    check(request['status'] == 'OPEN' and request['launch_authorized'] is True, 'executed OPEN request')
    check((OUT / 'inputs/request.json').read_bytes() == (ROOT / 'executed-request.json').read_bytes(), 'executed request archived bytes')
    before = load('baseline-before-manifest.json')
    candidate = load('candidate-before-manifest.json')
    prior_before = json.loads((PRIOR / 'baseline-before-manifest.json').read_text())
    prior_candidate = json.loads((PRIOR / 'candidate-before-manifest.json').read_text())
    expected_candidate = dict(prior_candidate)
    for name in ('backup_retention.go', 'zz_retention_remove_errors_test.go'):
        raw = (ROOT / name).read_bytes()
        expected_candidate['cmd/circula/' + name] = {'bytes': len(raw), 'sha256': H(raw), 'git_blob': hashlib.sha1(b'blob ' + str(len(raw)).encode() + b'\0' + raw).hexdigest(), 'git_mode': '100644'}
    same_source_mac = json.loads((ROOT.parent / 'circula-backup216-removal-native-v2-20261226/native/candidate-before-manifest.json').read_text())
    check(candidate == same_source_mac, 'all2706source metadata equal frozen same94f4 native Mac source')
    check(len(before) == 2703 and len(candidate) == 2706 and before == prior_before and candidate == expected_candidate, 'exact all-source metadata versus frozen Linux plus frozen two-path supplement')
    for name in ('candidate-after-normal-manifest.json', 'candidate-after-race-manifest.json', 'candidate-final-manifest.json'):
        check(load(name) == candidate, 'unchanged candidate phase manifests')
    changed = sorted(p for p in set(before) | set(candidate) if before.get(p) != candidate.get(p))
    payloads = {path: Path(path).name for path in request['candidate_paths']}
    payloads['cmd/circula/zz_backup216_safety_regression_test.go'] = 'backup_safety_regression_test.go'
    check(changed == sorted(payloads) and len(changed) == 12, 'only twelve candidate changes')
    for path, name in payloads.items():
        raw = (ROOT / name).read_bytes()
        check(H(raw) == candidate[path]['sha256'] and (OUT / 'inputs' / name).read_bytes() == raw, 'payload archived candidate binding')
    for path in request['modified_paths']:
        name = Path(path).name
        raw = (OUT / 'inputs' / ('baseline-' + name)).read_bytes()
        meta = before[path]
        blob = hashlib.sha1(b'blob ' + str(len(raw)).encode() + b'\0' + raw).hexdigest()
        key = name.removesuffix('.go') + '_preimage_sha256'
        check(H(raw) == meta['sha256'] == request[key] and blob == meta['git_blob'], 'nine original preimages archived bytes/blob binding')
    input_hashes = load('input-hashes.json')
    check(len(input_hashes) == 16, 'sixteen source/controller/helper/workflow/request inputs')
    for name, sha in input_hashes.items():
        raw = (OUT / 'inputs' / name).read_bytes()
        check(H(raw) == sha, 'input archive byte commitment')
        if name != 'request.json': check(raw == (ROOT / name).read_bytes(), 'immutable local input binding')
    check(load('workflow-input-hashes.json') == input_hashes, 'preSDK/workflow input binding')
    check((OUT / 'inputs/actual-workflow.yml').read_bytes() == (OUT / 'inputs/workflow.yml').read_bytes(), 'actual workflow byte binding before SDK')
    tools_before, tools_after = load('tools-before.json'), load('tools-after.json')
    check(tools_before['sdk'] == tools_after['sdk'] and len(tools_before['sdk']) == 6, 'six SDK pre/post hashes')
    check(tools_before['goenv'] == tools_after['goenv'], 'native Go env pre/post')
    goenv = tools_before['goenv']
    check(goenv['GOVERSION'] == 'go1.26.12' and goenv['GOOS'] == 'linux' and goenv['GOARCH'] == 'amd64' and goenv['CGO_ENABLED'] == '1' and goenv['GOTOOLCHAIN'] == 'local', 'actual native Go scope')
    check('-buildvcs=true' in goenv['GOFLAGS'] and '-mod=readonly' in goenv['GOFLAGS'], 'stamping/readonly flags')
    env = load('environment.json')
    source = str(Path(goenv['GOMOD']).parent)
    check(env['GIT_DIR'] == source + '/.git' and env['GIT_WORK_TREE'] == source and env['GIT_INDEX_FILE'] == source + '/.git/index', 'Git/module source binding')
    check(tools_before['machine'] == 'x86_64' and tools_before['system'] == 'Linux' and tools_before['host_platform'].startswith('Linux-') and tools_before['python'], 'actual native Linux OS/Python captures')
    integrity = load('final-integrity.json')
    for group in ('source', 'tools', 'inputs'): check(integrity[group + '_mismatches'] == [], 'final integrity mismatch')
    commit = load('candidate-commit.json')
    check(commit['parent'] == request['head'] and commit['tree'] == request['candidate_tree'] == '94f4f9add3157576950f1a0110b129baeb25de10' and commit['runner_local_only'] and not commit['published'] and commit['source_clean'] and commit['buildvcs'], 'ordinary local candidate commitment')
    def raw_for(args):
        found = [r for r in receipts if r['command'] == args]
        check(found, 'required native source command missing ' + repr(args))
        return [(OUT / r['stdout']['file']).read_text().strip() for r in found]
    check(request['head'] in raw_for(['git', 'show', '-s', '--format=%P', 'HEAD']), 'RAW runner-local sole parent')
    check(request['candidate_tree'] in raw_for(['git', 'write-tree']) and request['candidate_tree'] in raw_for(['git', 'rev-parse', 'HEAD^{tree}']), 'RAW actual candidate tree/index')
    status_raw = raw_for(['git', 'status', '--porcelain=v1', '--untracked-files=all'])
    expected_overlay = '\n'.join(sorted([' M ' + name for name in request['modified_paths']] + ['?? ' + name for name in request['added_paths']], key=lambda line: line[3:])).strip()
    check(status_raw.count(expected_overlay) == 1 and all(value in ('', expected_overlay) for value in status_raw) and status_raw[-1] == '', 'RAW exact twelve-file pre-staging overlay and otherwise clean source/index')
    target = json.loads(raw_for(['go', 'list', '-json', './cmd/circula'])[0])
    check(target['ImportPath'] == 'github.com/djshellshoxxx/circula/cmd/circula' and target['Dir'] == source + '/cmd/circula', 'native Go import/checkout binding')
    check('lock_unix.go' in target['GoFiles'] and not {'lock_windows.go', 'lock_other.go'} & set(target['GoFiles']) and {'lock_symlink_unix_test.go', 'zz_retention_remove_errors_test.go'} <= set(target['TestGoFiles']), 'Linux build-tag and new test GoList binding')
    tests = []
    for receipt in receipts:
        if receipt['command'][:2] != ['go', 'test']: continue
        check({'-json', '-count=1', '-p=2', '-parallel=2', '-timeout=14m'} <= set(receipt['command']) and '-c' not in receipt['command'] and receipt['stderr']['bytes'] == 0, 'exact executed native selected Go mode')
        parsed = strict_events((OUT / receipt['stdout']['file']).read_bytes(), request['selected_tests'], request['required_subtests'], 'github.com/djshellshoxxx/circula/cmd/circula')
        parsed['race'] = '-race' in receipt['command']
        tests.append(parsed)
    check(len(tests) == 2 and [t['race'] for t in tests] == [False, True], 'normal and race both executed')
    for mode, test in zip(('normal', 'race'), tests):
        summary = load(mode + '-summary.json')
        check(summary['terminal'] == test['terminal'] and summary['top_level_tests'] == 26 and summary['subtests'] == 31 and summary['terminal_count_including_package'] == 58 and summary['race'] == test['race'], 'strict summary/event equality')
    result = load('result.json')
    check(result['status'] == 'QUALIFIED_SELECTED_NATIVE_LINUX_RETENTION_LOCK_REMOVAL_NORMAL_RACE' and result['candidate_tree'] == request['candidate_tree'] and result['retention_tests_executed'] and result['native_controller_executed'] and result['native_go_test_commands_attempted'] == 2 and result['native_go_test_events_started'] and result['native_go_test_started_events'] == 114, 'native completion result')
    observations = [json.loads(line) for line in (OUT / 'capacity-observations.jsonl').read_text().splitlines()]
    estimates, disks = [], []
    for observation in observations:
        check(observation['path'] == '/proc/meminfo' and observation['error'] is None and observation['disk'] > 0, 'successful native Linux capacity observation')
        raw = observation['raw'].encode('ascii', errors='strict')
        check(len(raw) <= 65536, 'capacity bounded complete raw')
        lines = [line for line in observation['raw'].splitlines() if line.startswith('MemAvailable:')]
        check(len(lines) == 1, 'one kernel MemAvailable field')
        match = re.fullmatch(r'MemAvailable:\s+([1-9][0-9]*)\s+kB\s*', lines[0])
        check(match is not None, 'strict native capacity unit/value')
        estimate = int(match[1]) * 1024
        check(observation['memory']['memory'] == estimate and 'MemAvailable' in observation['memory']['memory_metric'], 'native capacity parsed/raw correspondence')
        estimates.append(estimate); disks.append(observation['disk'])
    check(len(observations) >= 2 and min(estimates[1:]) == result['minimum']['memory'] and min(disks[1:]) == result['minimum']['disk'], 'controller minima match all root capacity observations excluding separate preSDK admission')
    full_log = LOG.read_bytes()
    text = full_log.decode('utf-8-sig')
    printed = []
    for line in text.splitlines():
        match = re.match(r'^\S+Z (\{"command":.*)$', line)
        if match:
            value = json.loads(match[1])
            if 'group_empty_confirmed' in value and 'stdout' in value: printed.append(value)
    check(printed == receipts, 'every full-log printed receipt equals complete artifact receipt')
    return {'reviewer': '/root/rem_native_review', 'status': 'ACCEPTED_SELECTED_NATIVE_LINUX_REMOVAL_NORMAL_RACE',
            'zip': {'bytes': ARCHIVE.stat().st_size, 'sha256': H(ARCHIVE.read_bytes()), 'crc_unique_safe_members': len(names)},
            'log': {'bytes': len(full_log), 'sha256': H(full_log), 'lines': len(text.splitlines()), 'all_printed_receipts_equal_archive': True},
            'manifest_bindings': len(manifest), 'receipts': len(receipts), 'raw_streams': len(receipts) * 2, 'raw_bytes': raw_total, 'stderr_bytes': stderr_total,
            'tests': [{k: v for k, v in test.items() if k != 'terminal'} for test in tests],
            'controller_result': result, 'source_counts': [len(before), len(candidate)], 'only_twelve_changed_paths': changed,
            'inputs': len(input_hashes) + 1, 'preimages': len(request['modified_paths']), 'SDK_boundary_hashes': 6,
            'native_host': {k: tools_before[k] for k in ('python', 'machine', 'host_platform', 'system')},
            'cleanup': {'entries': sum(len(r['cleanup_journal']) for r in receipts), 'absence_skip_kill': sum(any(e['result'] == 'skip_sigkill_group_demonstrably_absent' for e in r['cleanup_journal']) for r in receipts), 'justified_kill': sum(any(e['stage'] == 'send_sigkill' for e in r['cleanup_journal']) for r in receipts)},
            'capacity_observations': len(observations), 'capacity_minima_all_observed': {'disk': min(disks), 'MemAvailable': min(estimates)}, 'capacity_read_max_observed_seconds': max(o['seconds'] for o in observations),
            'bounds': ['V1 retained cleanup EPERM failure is not reclassified; its exact signal-stage/cause is not established by V2 outcome.', 'Archived byte rehash, complete RAW/ZIP/log and metadata equality review; source/SDK host-hashed metadata is not an independent local rehash of unarchived full source or all SDK bytes.', 'Selected same57identities normal/race on94f4 only; not fullsuite/formal/protection/product integration/main qualification, Windows addon absent.', 'Four observed native helper controls only; process groups do not contain escaping descendants. Linux MemAvailable kernel estimate/polled output/time limits and boundary hashes are cooperative observations, no reservations, hard caps or continuous wholehost audit.']}


if __name__ == '__main__':
    report = verify()
    output = ROOT / 'review-native-checks.json'
    output.write_text(json.dumps(report, indent=2) + '\n')
    output.chmod(0o600)
    print(json.dumps(report))
