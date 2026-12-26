"""Read-only checks of downloaded native evidence; never executes Go or a controller."""
import hashlib
import importlib.util
import json
from pathlib import Path


def sha(path):
    h = hashlib.sha256()
    with path.open('rb') as stream:
        for chunk in iter(lambda: stream.read(1 << 20), b''):
            h.update(chunk)
    return h.hexdigest()


def verify(root):
    native = root / 'native'
    read = lambda name: json.loads((native / name).read_text())
    manifest = read('evidence-manifest.json')
    actual = {str(p.relative_to(native)) for p in native.rglob('*') if p.is_file()}
    assert actual == set(manifest) | {'evidence-manifest.json'}
    for name, value in manifest.items():
        p = native / name
        assert p.stat().st_size == value['bytes'] and sha(p) == value['sha256'], name
    receipts = read('receipts.json')
    for i, receipt in enumerate(receipts):
        for label in ('stdout', 'stderr'):
            value = receipt[label]
            p = native / value['file']
            assert value['file'] == '%02d.%s' % (i, label)
            assert p.stat().st_size == value['bytes'] and sha(p) == value['sha256']
        assert receipt['error'] is None and not receipt['cleanup_errors']
        assert receipt['group_empty_confirmed'] is True
        if receipt['control'] in ('deadline', 'output'):
            assert receipt['exit'] in (-15, -9) and receipt['ok'] is False
            assert receipt['accepted_expected_control'] is True
            assert receipt['reason'] == {'deadline': 'deadline_abort', 'output': 'output_budget_abort'}[receipt['control']]
        else:
            assert receipt['exit'] == 0 and receipt['ok'] is True and receipt['reason'] is None
    assert [r['control'] for r in receipts if r['control']] == ['positive', 'descendant', 'deadline', 'output']
    spec = importlib.util.spec_from_file_location('reviewed_macos', root / 'qualify.py')
    controller = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(controller)
    tests = [r for r in receipts if r['command'][:2] == ['go', 'test']]
    assert len(tests) == 2
    modes = []
    for receipt in tests:
        controller.RECEIPTS = [receipt]
        events, terminal = controller.validate_pass_events(
            (native / receipt['stdout']['file']).read_text(), controller.SELECTED_TESTS, receipt['exit'], True)
        modes.append({'race': '-race' in receipt['command'], 'events': len(events),
                      'top': sum('/' not in n for n in terminal if n),
                      'sub': sum('/' in n for n in terminal), 'package': terminal['']})
    assert [m['race'] for m in modes] == [False, True]
    before = read('baseline-before-manifest.json')
    candidate = read('candidate-before-manifest.json')
    assert len(before) == 2703 and len(candidate) == 2705
    for name in ('candidate-after-normal-manifest.json', 'candidate-after-race-manifest.json', 'candidate-final-manifest.json'):
        assert read(name) == candidate
    old = root.parent / 'circula-backup216-retention-repair-20261226/native'
    assert json.loads((old / 'baseline-before-manifest.json').read_text()) == before
    assert json.loads((old / 'candidate-before-manifest.json').read_text()) == candidate
    request = read('inputs/request.json')
    for name, key in controller.INPUT_PINS:
        assert sha(native / 'inputs' / name) == request[key]
        assert (native / 'inputs' / name).read_bytes() == (root / name).read_bytes()
    assert (native / 'inputs/request.json').read_bytes() == (root / 'executed-request.json').read_bytes()
    assert (native / 'inputs/actual-workflow.yml').read_bytes() == (root / 'workflow.yml').read_bytes()
    for _, filename, _ in controller.PAYLOADS[:9]:
        assert sha(native / 'inputs' / ('baseline-' + filename)) == request[filename.removesuffix('.go') + '_preimage_sha256']
    tools_before, tools_after = read('tools-before.json'), read('tools-after.json')
    assert tools_before['sdk'] == tools_after['sdk'] and len(tools_before['sdk']) == 6
    assert tools_before['goenv'] == tools_after['goenv']
    integrity = read('final-integrity.json')
    assert all(not v for k, v in integrity.items() if k.endswith('_mismatches'))
    result = read('result.json')
    assert result['status'] == 'QUALIFIED_SELECTED_NATIVE_MACOS_RETENTION_LOCK_NORMAL_RACE'
    assert result['commands'] == len(receipts) and result['candidate_tree'] == request['candidate_tree']
    return {'status': 'ROOT_NATIVE_ARTIFACT_PASS', 'members': len(actual), 'manifest_bindings': len(manifest),
            'receipts': len(receipts), 'raw_files': len(receipts) * 2,
            'raw_bytes': sum(r[s]['bytes'] for r in receipts for s in ('stdout', 'stderr')),
            'stderr_bytes': sum(r['stderr']['bytes'] for r in receipts), 'modes': modes,
            'native_result': result, 'runtime': tools_before,
            'bounds': 'Full archived bytes/RAW/manifests checked; SDK/source body hashes outside archive are host observations, not local rehashes.'}


if __name__ == '__main__':
    root = Path(__file__).resolve().parent
    result = verify(root)
    (root / 'evidence-root.json').write_text(json.dumps(result, indent=2) + '\n')
    print(json.dumps(result, indent=2))
