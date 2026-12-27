"""Independent static review; no module imports or child execution."""
import ast
import hashlib
import json
from pathlib import Path

R = Path(__file__).resolve().parent
P = R / 'profile'
L = R.parent / 'circula-backup216-unknown-links-linux-20261226'
M = R.parent / 'circula-backup216-unknown-links-macos-20261226/profile'
checks = []

def check(value, label):
    if not value:
        raise AssertionError(label)
    checks.append(label)

def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()

def blob(path):
    raw = path.read_bytes()
    return hashlib.sha1(b'blob ' + str(len(raw)).encode() + b'\0' + raw).hexdigest()

check((P/'runtime.py').read_bytes() == (L/'profile/qualify.py').read_bytes(), 'runtime.py full exact prior Linux controller')
check((P/'native_controls.py').read_bytes() == (L/'profile/native_controls.py').read_bytes(), 'native controls byte exact prior Linux control fixtures')
spec = json.loads((P/'source-inputs/candidate.json').read_text())
check(spec['candidate_tree'] == '801bffd8d25ba35a7e30454c21bdae743f8e6476', 'original full source candidate pin')
for path in sorted((P/'source-inputs').glob('*.go')):
    check(path.read_bytes() == (M/path.name).read_bytes(), 'source input exact prior macOS preserved payload: ' + path.name)
    check(sha(path) == spec['payloads'][path.name], 'source input candidate manifest sha256: ' + path.name)
feasibility = json.loads((R/'feasibility.json').read_text())
for row in feasibility['refs']:
    path = R/'reference'/row['name']
    check(blob(path) == row['blob'], 'reference bytes agree recorded Git blob: ' + row['name'])
    check(path.read_bytes() == (P/'reference'/path.name).read_bytes(), 'profile reference exact root copy: ' + path.name)
proof = json.loads((L/'root-composition-proof.json').read_text())
check(proof['candidate'] == spec['candidate_tree'] and proof['paths'] == [2703, 2714], 'cached complete original source composition identifiers')
for i, receipt in enumerate(proof['commands']):
    check(receipt['exit'] == 0, 'cached composition Git exit zero: ' + str(i))
    for stream in ('stdout', 'stderr'):
        path = L / ('composition-%02d.%s' % (i, stream))
        check(sha(path) == receipt[stream+'_sha256'], 'cached composition RAW sha256: ' + path.name)
report = {'decision': 'BASELINE_STATIC_REVIEW_PASS_ONLY', 'target_executed': False,
          'check_count': len(checks), 'checks': checks,
          'limits': 'Preliminary static baseline only, not frozen profile or runtime qualification. No Go/Node/process execution or launch performed.'}
out = R/'review-baseline-001.json'
with out.open('x') as stream:
    json.dump(report, stream, indent=2)
    stream.write('\n')
print(json.dumps({'decision': report['decision'], 'check_count': len(checks)}))
