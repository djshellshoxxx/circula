from pathlib import Path, PurePosixPath
import hashlib
import json
import os
import zipfile

ROOT = Path(__file__).resolve().parent
ARCHIVE = ROOT / 'native-original.zip'
OUT = ROOT / 'native'
H = lambda b: hashlib.sha256(b).hexdigest()
with zipfile.ZipFile(ARCHIVE) as z:
    assert z.testzip() is None
    names = z.namelist()
    assert len(names) == len(set(names))
    for member in z.infolist():
        name = PurePosixPath(member.filename)
        assert not name.is_absolute() and '..' not in name.parts and not member.is_dir()
        dest = OUT.joinpath(*name.parts)
        dest.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        data = z.read(member)
        if dest.exists():
            assert dest.read_bytes() == data
        else:
            dest.write_bytes(data)
        os.chmod(dest, 0o600)
    member_count = len(names)

load = lambda name: json.loads((OUT / name).read_text())
manifest = load('evidence-manifest.json')
for name, expected in manifest.items():
    data = (OUT / name).read_bytes()
    assert len(data) == expected['bytes'] and H(data) == expected['sha256']
assert set(names) == set(manifest) | {'evidence-manifest.json'}
receipts = load('receipts.json')
raw_bytes = 0
for receipt in receipts:
    assert receipt['exit'] == 0 and receipt['error'] is None and receipt['reason'] is None
    for stream in ['stdout', 'stderr']:
        meta = receipt[stream]
        data = (OUT / meta['file']).read_bytes()
        assert len(data) == meta['bytes'] and H(data) == meta['sha256']
        raw_bytes += len(data)
    assert receipt['stderr']['bytes'] == 0

baseline = load('baseline-before-manifest.json')
api = {x['path']: x for x in json.loads((ROOT / 'source-manifest.json').read_text())['entries']}
assert set(baseline) == set(api) and len(api) == 2703
assert all(baseline[p]['git_blob'] == api[p]['sha'] and baseline[p]['git_mode'] == api[p]['mode'] for p in api)
candidate = load('candidate-before-manifest.json')
assert len(candidate) == 2705
assert all(load(name) == candidate for name in ['candidate-after-normal-manifest.json', 'candidate-after-race-manifest.json', 'candidate-after-crosscompile-manifest.json', 'candidate-final-manifest.json'])
changed = sorted(p for p in set(baseline) | set(candidate) if baseline.get(p) != candidate.get(p))
aid = json.loads((ROOT / 'candidate.json').read_text())
payloads = {'cmd/circula/' + n: n for n in aid['modified']}
payloads.update({'cmd/circula/' + dest: n for n, dest in aid['added'].items()})
assert changed == sorted(payloads)
for path, name in payloads.items():
    assert H((ROOT / name).read_bytes()) == candidate[path]['sha256']
    assert (OUT / 'inputs' / name).read_bytes() == (ROOT / name).read_bytes()
for name in aid['modified']:
    b = (OUT / 'inputs' / ('baseline-' + name)).read_bytes()
    path = 'cmd/circula/' + name
    assert H(b) == baseline[path]['sha256']
    assert hashlib.sha1(b'blob ' + str(len(b)).encode() + b'\0' + b).hexdigest() == api[path]['sha']
tools_before, tools_after = load('tools-before.json'), load('tools-after.json')
assert tools_before['sdk'] == tools_after['sdk'] and len(tools_before['sdk']) == 6
assert tools_before['goenv'] == tools_after['goenv']
for group in ['source', 'inputs', 'tools']:
    assert load('final-integrity.json')[group + '_mismatches'] == []

request = json.loads((ROOT / 'executed-request.json').read_text())
selected = set(request['selected_tests'])
tests = []
for receipt in receipts:
    cmd = receipt['command']
    if cmd[:2] != ['go', 'test'] or '-c' in cmd:
        continue
    events = [json.loads(line) for line in (OUT / receipt['stdout']['file']).read_text().splitlines()]
    starts = [e['Test'] for e in events if e['Action'] == 'run' and e.get('Test')]
    terminals = [e for e in events if e['Action'] in ['pass', 'fail', 'skip']]
    assert len(starts) == len(set(starts))
    assert {n for n in starts if '/' not in n} == selected
    assert len(terminals) == len(starts) + 1 and all(e['Action'] == 'pass' for e in terminals)
    assert {e.get('Test', '') for e in terminals} == set(starts) | {''}
    assert set(request['required_subtests']).issubset(starts)
    tests.append(dict(race='-race' in cmd, top_pass=len(selected), sub_pass=sum('/' in n for n in starts), package_pass=1, fail_skip=0))
assert len(tests) == 2 and tests[0]['race'] is False and tests[1]['race'] is True
cross = load('windows-crosscompile-summary.json')
assert cross['executed'] is False and cross['archived'] is False
assert all(cross['environment'][k] == v for k, v in dict(GOOS='windows', GOARCH='amd64', CGO_ENABLED='0').items())
assert len([r for r in receipts if r['command'][:3] == ['go', 'test', '-c']]) == 1
result = load('result.json')
assert result['status'].startswith('QUALIFIED_') and result['retention_tests_executed'] is True
assert result['candidate_tree'] == aid['candidate_tree']
evidence = dict(result=result, zip=dict(bytes=ARCHIVE.stat().st_size, sha256=H(ARCHIVE.read_bytes()), members=member_count),
                manifest_bindings=len(manifest), commands=len(receipts), raw_streams=len(receipts) * 2, raw_bytes=raw_bytes,
                changed_paths=changed, tests=tests, crosscompile=cross,
                bounds='Selected Linux normal/race only; Windows crosscompile not native execution. Selected retention and lock fixture acceptance only; not full suite/PR/native Windows-macOS/formal/protection qualification. Host fullsourceSDK hashes vs independent archived-byte/metadata checks; no independent unarchived SDK/fullsource byte audit or durable RAW reparse promise.')
(ROOT / 'evidence.json').write_text(json.dumps(evidence, indent=2) + '\n')
print(json.dumps(evidence))
