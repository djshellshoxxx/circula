"""Independent archived-byte and native-evidence review; never launches product/native code.

Run only after root preserves native-original.zip, native-full.log and private native/.
No CI access. Missing result produces retained partial evidence, never qualification.
"""
import hashlib
import json
from pathlib import Path, PurePosixPath, PureWindowsPath
import re
import stat
import zipfile

ROOT = Path(__file__).resolve().parent
OUT = ROOT / 'native'
ARCHIVE = ROOT / 'native-original.zip'
LOG = ROOT / 'native-full.log'
PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
HEAD = '6e7c999b7c02ff4f3f85256b68235c8f923a921f'
TREE = '3ca60340cae46d5f64b56d809b5afcd09981a906'
H = lambda b: hashlib.sha256(b).hexdigest()
load = lambda n: json.loads((OUT / n).read_text())


def check(ok, text):
    if not ok:
        raise AssertionError(text)


def binding(raw):
    return {'bytes': len(raw), 'sha256': H(raw)}


def strict_events(raw, profile):
    selected, subs = profile['selected_roots'], profile['required_subtests']
    skip, excluded = 'TestBackupRetentionRefusesSymlinks', 'TestAcquireLockDoesNotFollowSymlink'
    required = (set(selected) - {excluded}) | set(subs)
    check(len(selected) == len(set(selected)) == 29 and len(subs) == len(set(subs)) == 35,
          'source identity cardinalities')
    events = [json.loads(line) for line in raw.decode('utf-8').splitlines() if line.strip()]
    active, started, ended, paused = set(), set(), {}, set()
    outputs = {}
    closed = False
    for i, event in enumerate(events):
        check(isinstance(event, dict) and event.get('Package') == PACKAGE and not closed,
              'event package or event after terminal')
        name, action = event.get('Test', ''), event.get('Action')
        if i == 0:
            check(action == 'start' and not name, 'initial package start')
            continue
        if not name:
            if action == 'pass':
                check(started == set(ended) == required and not active and not paused,
                      'premature package pass')
                closed = True
            else:
                check(action == 'output', 'invalid package action')
            continue
        check(name in required, 'unknown/build-excluded identity')
        if action == 'run':
            parent = name.rsplit('/', 1)[0] if '/' in name else None
            check(name not in started and (parent is None or parent in active - paused),
                  'duplicate/unparented identity')
            started.add(name)
            active.add(name)
            continue
        check(name in active, 'event outside active lifecycle')
        if action == 'output':
            check(isinstance(event.get('Output'), str), 'invalid output event')
            outputs[name] = outputs.get(name, '') + event['Output']
        elif action == 'pause':
            check(name not in paused, 'duplicate pause')
            paused.add(name)
        elif action == 'cont':
            check(name in paused, 'cont without pause')
            paused.remove(name)
        else:
            check(action == ('skip' if name == skip else 'pass') and name not in paused,
                  'failure/unexpected skip/action')
            check(not any(t.startswith(name + '/') for t in active), 'active descendant at terminal')
            active.remove(name)
            ended[name] = action
    check(closed and started == set(ended) == required, 'incomplete stream')
    reason = 'symlink privileges vary on Windows'
    check(any(line.strip() == reason or line.strip().endswith(': ' + reason)
              for line in outputs.get(skip, '').splitlines()), 'exact original skip reason')
    summary = {'root_pass': sum('/' not in t and a == 'pass' for t, a in ended.items()),
               'sub_pass': sum('/' in t and a == 'pass' for t, a in ended.items()),
               'test_pass': sum(a == 'pass' for a in ended.values()),
               'skip': sum(a == 'skip' for a in ended.values()), 'package_pass': 1,
               'terminal_events': len(ended) + 1, 'events': len(events)}
    check(tuple(summary[k] for k in ('root_pass', 'sub_pass', 'test_pass', 'skip', 'terminal_events'))
          == (27, 35, 62, 1, 64), 'terminal accounting')
    return summary


def verify():
    member_bindings = {}
    with zipfile.ZipFile(ARCHIVE) as archive:
        check(archive.testzip() is None, 'ZIP CRC')
        names = archive.namelist()
        check(len(names) == len(set(names)), 'duplicate ZIP members')
        for item in archive.infolist():
            name = PurePosixPath(item.filename)
            check(not name.is_absolute() and '..' not in name.parts and '\\' not in item.filename
                  and ':' not in item.filename and not item.is_dir(), 'unsafe ZIP path')
            check(stat.S_IFMT(item.external_attr >> 16) in (0, stat.S_IFREG), 'nonregular ZIP member')
            path = OUT.joinpath(*name.parts)
            check(path.is_file() and not path.is_symlink()
                  and stat.S_IMODE(path.stat().st_mode) == 0o600, 'private regular extraction')
            raw = archive.read(item)
            check(path.read_bytes() == raw, 'ZIP/extracted bytes')
            member_bindings[item.filename] = binding(raw)
    check({p.relative_to(OUT).as_posix() for p in OUT.rglob('*') if p.is_file()} == set(names),
          'exact ZIP/extraction path set')
    log_raw = LOG.read_bytes()
    log_text = log_raw.decode('utf-8-sig')
    receipts, raw_total, stderr_total = [], 0, 0
    for path in sorted(OUT.rglob('receipt.json')):
        receipt = json.loads(path.read_text())
        for stream in ('stdout', 'stderr'):
            meta = receipt[stream]
            check(meta['file'] == stream + '.raw', 'safe receipt RAW name')
            raw = (path.parent / meta['file']).read_bytes()
            check(binding(raw) == {k: meta[k] for k in ('bytes', 'sha256')}, 'complete RAW binding')
            raw_total += len(raw)
            stderr_total += len(raw) if stream == 'stderr' else 0
        receipts.append((path.relative_to(OUT).as_posix(), receipt))
    report = {'reviewer': '/root/windows_removal_review', 'reviewer_finished': True,
              'formal_approval': False, 'zip': {**binding(ARCHIVE.read_bytes()), 'safe_crc_members': len(names)},
              'log': {**binding(log_raw), 'lines': len(log_text.splitlines()),
                      'characters_without_BOM': len(log_text)},
              'archive_member_bindings': member_bindings, 'receipts': len(receipts),
              'raw_streams': 2 * len(receipts), 'raw_bytes': raw_total, 'stderr_bytes': stderr_total,
              'bounds': ['Archived bytes and runtime evidence review only; no local Go/SDK/native execution.',
                         'ZIP CRC and SHA commitments do not promise reconstruction of lost original RAW.',
                         'Host full-source/SDK hashes are observations, not local rehashes of unarchived source/allSDK.',
                         'JobObject assignment follows Popen; spawn window remains uncontained. Resource polling is cooperative.',
                         'Selected Windows normal CGO0 only; no race/fullsuite/fullPR/formal/protection/main merge or activation.',
                         'C4 public-helper refusal is not backend reparse/junction/pathrace/general ACL behavior; callback unlink denial remains synthetic.',
                         'Global source/integration owner remains ACTIVE/workers_finished=false/unreconciled.']}
    if not (OUT / 'result.json').exists():
        report.update(status='RETAINED_PARTIAL_NATIVE_EVIDENCE_NOT_QUALIFIED', native_accepted=False,
                      commands=[r['argv'] for _, r in receipts],
                      errors=[{'path': p, 'error': r['error'], 'cleanup_errors': r['cleanup_errors']}
                              for p, r in receipts if r['error'] or r['cleanup_errors']])
        return report
    result = load('result.json')
    check(result['status'] == 'PASS_SELECTED_REMOVAL_WINDOWS_NATIVE_NORMAL', 'unexpected result status')
    frozen = json.loads((ROOT / 'review-prelaunch.json').read_text())
    prepared = json.loads((ROOT / 'prepared-request.json').read_text())
    request = json.loads((ROOT / 'executed-request.json').read_text())
    check({k: v for k, v in request.items() if k not in ('status', 'launch_authorized')} ==
          {k: v for k, v in prepared.items() if k not in ('status', 'launch_authorized')}, 'only OPEN request delta')
    check(request['status'] == 'OPEN' and request['launch_authorized'] is True, 'executed open request')
    check((OUT / 'inputs/request.json').read_bytes() == (ROOT / 'executed-request.json').read_bytes(), 'executed request bytes')
    check({p.name for p in (OUT / 'inputs').iterdir()} == set(request['input_sha256']) |
          {'request.json', 'actual-workflow.yml'}, 'exact archived input set')
    for name, sha in request['input_sha256'].items():
        check(H((OUT / 'inputs' / name).read_bytes()) == sha == frozen['hashes'][name]['sha256'], 'frozen input ' + name)
    check((OUT / 'inputs/actual-workflow.yml').read_bytes() == (OUT / 'inputs/workflow.yml').read_bytes(), 'actual workflow bytes')
    admission = load('admission.json')
    check(admission['request_sha256'] == H((ROOT / 'executed-request.json').read_bytes()) and
          admission['workflow_sha256'] == request['input_sha256']['workflow.yml'] and
          admission['source'] == HEAD and admission['candidate_tree'] == TREE, 'preSDK source/input/workflow binding')
    check(admission['capacity']['disk'] >= 1024**3 and admission['capacity']['memory'] >= 7*1024**3//2, 'preSDK capacity')
    host = load('host.json')
    check(host['system'] == 'Windows' and host['machine'].lower() in ('amd64', 'x86_64') and
          host['python'] == result['python'] == admission['python'] and host['python'] and host['executable'], 'explicit actual host Python')
    spec, profile = load('inputs/candidate.json'), load('inputs/windows-profile.json')
    baseline, candidate = load('baseline-manifest.json'), load('candidate-before-manifest.json')
    prior = ROOT.parent / 'circula-backup216-removal-linux-native-20261226/native'
    expected_baseline = {k: v['sha256'] for k, v in json.loads((prior / 'baseline-before-manifest.json').read_text()).items()}
    expected_candidate = {k: v['sha256'] for k, v in json.loads((prior / 'candidate-before-manifest.json').read_text()).items()}
    expected_candidate['cmd/circula/zz_probe_windows_controls_test.go'] = spec['payloads']['zz_probe_windows_controls_test.go']
    check(baseline == expected_baseline and candidate == expected_candidate and len(baseline) == 2703 and len(candidate) == 2707,
          'complete tracked-source hash maps versus exact source composition')
    for label in ('after-modules', 'after-compile', 'after', 'final'):
        check(load('candidate-' + label + '-manifest.json') == candidate, 'candidate phase source integrity')
    check(load('baseline-after-sdk-manifest.json') == baseline, 'baseline SDK boundary integrity')
    mapping = {n: n for n in spec['modified']} | spec['added']
    changed = {p for p in set(baseline) | set(candidate) if baseline.get(p) != candidate.get(p)}
    check(changed == {'cmd/circula/' + n for n in mapping.values()} and len(changed) == 13, 'exact13 changed paths')
    for name, destination in mapping.items():
        check(H((OUT / 'inputs' / name).read_bytes()) == spec['payloads'][name] == candidate['cmd/circula/' + destination], 'archived payload/source map')
    check({p.name for p in (OUT / 'preimages').iterdir()} == set(spec['modified']), 'nine archived preimages')
    for name, sha in spec['preimages'].items():
        check(H((OUT / 'preimages' / name).read_bytes()) == sha == baseline['cmd/circula/' + name], 'original preimage binding')
    sdk = load('sdk-before.json')
    check(set(sdk) == {'VERSION', 'go.env', 'bin/go.exe', 'bin/gofmt.exe',
                      'pkg/tool/windows_amd64/compile.exe', 'pkg/tool/windows_amd64/link.exe'}, 'six SDK paths')
    for label in ('baseline-after-sdk', 'candidate-before', 'candidate-after-modules', 'candidate-after-compile', 'candidate-after', 'candidate-final'):
        check(load(label + '-sdk.json') == sdk, 'SDK phase equality')
    goenv = load('goenv-before.json')
    check(goenv == load('goenv-after.json'), 'Goenv pre/post')
    check(all(goenv[k] == v for k, v in {'GOOS':'windows','GOHOSTOS':'windows','GOARCH':'amd64','GOHOSTARCH':'amd64',
          'CGO_ENABLED':'0','GOVERSION':'go1.26.12','GOTOOLCHAIN':'local','GOWORK':'off',
          'GOFLAGS':'-buildvcs=true -mod=readonly -p=2'}.items()), 'native SDK/module/stamping scope')
    source = PureWindowsPath(goenv['GOMOD']).parent
    sdkroot = PureWindowsPath(goenv['GOROOT'])
    check(PureWindowsPath(goenv['GOTOOLDIR']) == sdkroot / 'pkg/tool/windows_amd64', 'native compiler directory')
    go, gofmt = str(sdkroot / 'bin/go.exe'), str(sdkroot / 'bin/gofmt.exe')
    commands = load('receipts.json')
    check(len(commands) == 29 and [(p,r) for p,r in receipts if p.startswith('command-')] ==
          [('command-%03d/receipt.json'%i,r) for i,r in enumerate(commands)], 'exact ordered command receipts')
    check(all(r['ok'] is True and r['exit'] == 0 and r['error'] is None and not r['cleanup_errors'] and
              r['job_assigned'] is True and r['job_empty_confirmed'] is True for r in commands), 'all command outcomes/containment')
    check(all(PureWindowsPath(r['cwd']) == source and r['poll_seconds'] == 0.2 and
              r['output_budget'] == 128*1024**2 and r['spawn_assignment_window'] is True for r in commands), 'command source/runtime binding')
    def raw(i):
        return (OUT / ('command-%03d'%i) / 'stdout.raw').read_bytes()
    def args(i, expected):
        check(commands[i]['argv'] == expected, 'command argv index ' + str(i))
    args(0,['git','rev-parse','HEAD']); check(raw(0).decode().strip() == HEAD, 'actual PR source head')
    args(1,['git','rev-parse','HEAD^{tree}']); check(raw(1).decode().strip() == spec['baseline_tree'], 'source tree')
    for i in (2,15,25):
        args(i,['git','status','--porcelain=v1']); check(not raw(i).strip(), 'clean source/candidate')
    for i, count in ((3,2703),(16,2707),(28,2707)):
        args(i,['git','ls-files','-z'])
        files = raw(i).decode().strip().split('\0'); files = [p for p in files if p]
        check(len(files) == len(set(files)) == count and set(files) == set(baseline if i == 3 else candidate), 'native tracked paths')
    for i in (4,24): check(raw(i).decode().strip() == 'go version go1.26.12 windows/amd64', 'actual SDK version')
    check(commands[6]['argv'][:2] == [gofmt,'-l'] and len(commands[6]['argv'][2:]) == 13 and not raw(6).strip() and commands[6]['stderr']['bytes'] == 0, 'readonly13payload formatting')
    check(not any('-w' in r['argv'] or '-race' in r['argv'] for r in commands), 'no mutating format or race mode')
    local = result['runner_local_commit']
    check(re.fullmatch('[0-9a-f]{40}',local) is not None and result['runner_commit_published'] is False, 'ordinary local candidate')
    args(13,['git','rev-list','--parents','-n','1','HEAD']); check(raw(13).decode().strip() == local+' '+HEAD, 'exact source sole parent')
    for i in (8,14,27): check(raw(i).decode().strip() == TREE, 'actual candidate tree')
    for i in (12,26): check(raw(i).decode().strip() == local, 'candidate commit stable')
    args(17,[go,'mod','download']); args(18,[go,'mod','verify']); args(19,[go,'build','-p=1','modernc.org/sqlite'])
    args(20,[go,'list','-json','./cmd/circula'])
    package = json.loads(raw(20)); check(package == load('native-go-list.json'), 'native GoList RAW')
    module = package['Module']
    check(package['ImportPath'] == PACKAGE and package['Name'] == 'main' and PureWindowsPath(package['Dir']) == source/'cmd/circula'
          and module['Main'] is True and module['Path'] == 'github.com/djshellshoxxx/circula' and module['GoVersion'] == '1.26.12'
          and PureWindowsPath(module['Dir']) == source and PureWindowsPath(module['GoMod']) == source/'go.mod'
          and not module.get('Replace') and not package.get('Error') and not package.get('Incomplete'), 'GoList exact module')
    for field, need in profile['native_go_list_required'].items():
        if field.endswith('_require'): check(set(need) <= set(package[field.removesuffix('_require')]), 'required compiled sources')
        elif field.endswith('_exclude'): check(not set(need) & set(package[field.removesuffix('_exclude')]), 'excluded sources compiled')
    check({'lock_unix.go','lock_other.go','lock_symlink_unix_test.go'} <= set(package['IgnoredGoFiles']), 'Unix sources build excluded')
    check(commands[21]['argv'][:3] == [go,'test','-c'], 'native test compilation')
    args(22,[go,'test','-json','-count=1','-parallel=2','-timeout=10m','-run','^('+'|'.join(profile['selected_roots'])+')$','./cmd/circula'])
    summary = strict_events(raw(22),profile)
    stored = load('normal-summary.json')
    check(stored == result['summary'] and stored['applicable_top_pass'] == 27 and stored['subtest_pass'] == 35 and
          stored['pass_test_identities'] == 62 and stored['terminal_events'] == 64 and stored['native_execution_claim'] is False,
          'independent summary matches archived summary')
    controls = load('native-controls/controls.json')
    check(set(controls) == {'positive','descendant','timeout','output'} and set(result['native_runtime_controls']) == set(controls), 'four fresh native helpers')
    for mode, receipt in controls.items():
        check(load('native-controls/'+mode+'/receipt.json') == receipt and receipt['job_assigned'] is True and
              receipt['job_empty_confirmed'] is True and not receipt['cleanup_errors'] and receipt['stderr']['bytes'] == 0, 'native helper receipt')
        check(b'NATIVE_CONTROL_READY' in (OUT/'native-controls'/mode/'stdout.raw').read_bytes(), 'native helper readiness')
        check(receipt['argv'][0] == host['executable'] and receipt['argv'][-2] == mode, 'helper host Python identity')
        if mode in ('positive','descendant'): check(receipt['ok'] is True and receipt['exit'] == 0 and receipt['error'] is None, 'positive helper')
        else:
            wanted = 'TimeoutError: child deadline exceeded' if mode == 'timeout' else 'RuntimeError: combined RAW output budget exceeded'
            check(receipt['ok'] is False and receipt['exit'] == 125 and receipt['error'] == wanted, 'expected abort helper')
    check((OUT/'native-controls/descendant-marker.txt').read_bytes(), 'descendant readiness marker')
    check(result['source'] == HEAD and result['candidate_tree'] == TREE and result['native_windows_executed'] is True and
          result['race_executed'] is False and result['source_baseline'] == baseline and result['source_candidate'] == candidate
          and result['sdk_six_files'] == sdk and result['input_request'] == request and result['seconds'] < 1800, 'result exact scope/integrity')
    report.update(status='ACCEPTED_SELECTED_WINDOWS_NATIVE_NORMAL_ARCHIVE_EVIDENCE', native_accepted=True,
                  source=HEAD, candidate_tree=TREE, runner_local_commit=local, independent_summary=summary,
                  commands=len(commands), native_helpers=len(controls), host=host,
                  sdk_six_files=sdk, findings=[])
    return report


if __name__ == '__main__':
    report = verify()
    (ROOT/'review-native-checks.json').write_text(json.dumps(report,indent=2)+'\n')
    print(json.dumps({k:v for k,v in report.items() if k != 'archive_member_bindings'},indent=2))
