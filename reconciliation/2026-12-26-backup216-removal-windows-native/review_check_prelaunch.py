"""Independent frozen-profile source/hash and Python stdlib mock review only."""
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parent
OLD = ROOT.parent / 'circula-backup216-windows-combination-20261226'
LINUX = ROOT.parent / 'circula-backup216-removal-linux-native-20261226'
PLAN = json.loads((LINUX / 'consolidation/windows-next-plan.json').read_text())


def binding(path):
    data = path.read_bytes()
    return {'bytes': len(data), 'sha256': hashlib.sha256(data).hexdigest()}


def main():
    plan = PLAN['source']
    candidate = json.loads((ROOT / 'candidate.json').read_text())
    profile = json.loads((ROOT / 'windows-profile.json').read_text())
    request = json.loads((ROOT / 'request.json').read_text())
    assert candidate['baseline'] == plan['head']
    assert candidate['baseline_tree'] == plan['baseline_tree']
    assert candidate['candidate_tree'] == plan['composed_candidate_tree']
    assert (candidate['tracked_paths'], candidate['payload_count']) == (2707, 13)
    assert request['status'] == 'PREPARED_NOT_OPEN' and request['launch_authorized'] is False
    assert (ROOT / 'request.json').read_bytes() == (ROOT / 'prepared-request.json').read_bytes()
    assert candidate['preimages'] == json.loads((OLD / 'candidate.json').read_text())['preimages']
    for name, sha in candidate['preimages'].items():
        assert binding(OLD / 'native/preimages' / name)['sha256'] == sha
    payloads = {}
    destinations = {n: n for n in candidate['modified']} | candidate['added']
    assert len(destinations) == 13 and len(set(destinations.values())) == 13
    for source, destination in destinations.items():
        expected = plan['payloads']['cmd/circula/' + destination]
        actual = binding(ROOT / source)
        assert actual['sha256'] == expected['sha256'] == candidate['payloads'][source]
        assert actual['bytes'] == expected['bytes']
        assert (ROOT / source).read_bytes() == Path(expected['input']).read_bytes()
        payloads[source] = {'destination': 'cmd/circula/' + destination, **actual}
    selected = PLAN['source_derived_selection']
    assert profile['selected_roots'] == selected['selected_roots']
    assert profile['required_subtests'] == selected['required_subtests']
    assert profile['native_go_list_required'] == PLAN['native_go_list_required']
    roots = set()
    for name in payloads:
        roots |= set(re.findall(r'^func (Test\w+)\(t \*testing\.T\)', (ROOT / name).read_text(), re.M))
    assert set(profile['selected_roots']) - roots == {'TestAcquireLockDoesNotFollowSymlink'}
    frozen = ['windows_runtime.py', 'native_controls.py', 'test_windows_runtime.py', 'test_native_controls.py']
    for name in frozen:
        assert (ROOT / name).read_bytes() == (OLD / name).read_bytes()
    expected_inputs = set(payloads) | {'qualify_windows.py', 'windows_runtime.py', 'windows_results.py',
            'windows-profile.json', 'candidate.json', 'workflow.yml', 'native_controls.py'}
    assert set(request['input_sha256']) == expected_inputs
    for name, sha in request['input_sha256'].items():
        assert binding(ROOT / name)['sha256'] == sha
    workflow = (ROOT / 'workflow.yml').read_text()
    assert workflow.count('GIT_CONFIG_KEY_0: core.autocrlf') == 2
    assert workflow.count("GIT_CONFIG_VALUE_0: 'false'") == 2
    assert "runs-on: windows-2022" in workflow
    assert "github.event.head_commit.message == 'Qualify isolated PR216 removal Windows native 20261226'" in workflow
    assert '.github/workflows/circula-backup216-removal-windows-native.yml' in workflow
    assert 'reconciliation/2026-12-26-backup216-removal-windows-native/**' in workflow
    assert workflow.index('--admit') < workflow.index('actions/setup-go@')
    assert 'cancel-in-progress: false' in workflow and 'persist-credentials: true' not in workflow
    proof = json.loads((ROOT / 'tree-proof.json').read_text())
    for i, receipt in enumerate(proof['commands']):
        for stream in ['stdout', 'stderr']:
            actual = binding(ROOT / f'source-proof-{i:02d}.{stream}')
            assert actual == {'bytes': receipt[stream + '_bytes'], 'sha256': receipt[stream + '_sha256']}

    def metadata(name):
        entries = {}
        for item in (ROOT / name).read_bytes().split(b'\0'):
            if item:
                value, path = item.split(b'\t', 1)
                assert path not in entries
                entries[path] = value
        return entries

    before, after = metadata('source-proof-04.stdout'), metadata('source-proof-05.stdout')
    assert (len(before), len(after)) == (2706, 2707)
    assert set(after) - set(before) == {b'cmd/circula/zz_probe_windows_controls_test.go'}
    assert all(after[k] == v for k, v in before.items())
    assert after[b'cmd/circula/zz_probe_windows_controls_test.go'] == b'100644 blob 5cd6845893e24e01af818480a6762b48b2566c1e'
    assert (ROOT / 'source-proof-03.stdout').read_text().strip() == plan['composed_candidate_tree']
    readbacks = json.loads((ROOT / 'source-manifest-readback.json').read_text())
    assert readbacks['source'] == plan['head']
    source_readbacks = {}
    for entry in readbacks['public_source_readbacks']:
        filename = 'readback-' + entry['path'].replace('/', '__')
        body = (ROOT / filename).read_bytes()
        assert binding(ROOT / filename) == {'bytes': entry['bytes'], 'sha256': entry['sha256']}
        assert hashlib.sha1(b'blob ' + str(len(body)).encode() + b'\0' + body).hexdigest() == entry['sha']
        source_readbacks[entry['path']] = {'git_blob': entry['sha'], **binding(ROOT / filename)}
    assert re.search(r'^go 1\.26\.12$', (ROOT / 'readback-go.mod').read_text(), re.M)
    unixsource = (ROOT / 'readback-cmd__circula__lock_symlink_unix_test.go').read_text()
    assert unixsource.startswith('//go:build unix\n')
    assert 'func TestAcquireLockDoesNotFollowSymlink(t *testing.T)' in unixsource
    test_results = []
    for label, modules in [
        ('author-mocks', ['test_windows_runtime', 'test_native_controls', 'test_windows_results', 'test_qualify_windows']),
        ('independent-mocks', ['review_test_oracle', 'review_test_bindings']),
    ]:
        argv = [sys.executable, '-m', 'unittest', '-v', *modules]
        result = subprocess.run(argv, cwd=ROOT, capture_output=True)
        for stream in ['stdout', 'stderr']:
            (ROOT / ('review-' + label + '.' + stream + '.raw')).write_bytes(getattr(result, stream))
        test_results.append({'argv': argv, 'cwd': str(ROOT), 'exit': result.returncode,
            'stdout': binding(ROOT / ('review-' + label + '.stdout.raw')),
            'stderr': binding(ROOT / ('review-' + label + '.stderr.raw')),
            'output_summary': result.stderr.decode('utf-8').strip().splitlines()[-3:]})
        if result.returncode:
            print(result.stderr.decode('utf-8'))
        assert result.returncode == 0, label
    names = sorted(expected_inputs | {'request.json', 'test_windows_runtime.py', 'test_native_controls.py',
                   'test_windows_results.py', 'test_qualify_windows.py', 'review_test_oracle.py',
                   'review_test_bindings.py', 'review_check_prelaunch.py'})
    report = {'status': 'INDEPENDENT_PRELAUNCH_REVIEW_ACCEPTED_FROZEN_PREPARED_INPUTS_ONLY',
        'reviewer_finished': True, 'native_review_finished': False, 'formal_approval': False,
        'python': sys.version, 'python_extra_packages_required': [],
        'source_head': plan['head'], 'source_tree': plan['baseline_tree'],
        'candidate_tree': plan['composed_candidate_tree'], 'paths': 2707,
        'hashes': {name: binding(ROOT / name) for name in names}, 'source_payloads': payloads,
        'preimages': candidate['preimages'],
        'source_original_public_readbacks_verified': source_readbacks,
        'metadata_proof': {'commands': 6, 'complete_streams_verified': 12,
            'old_entries': 2706, 'new_entries': 2707, 'all_existing_metadata_exact': True,
            'only_addition': 'cmd/circula/zz_probe_windows_controls_test.go'},
        'source_identity_expectation': {'selected_roots': 29, 'pass_roots': 27, 'pass_subtests': 35,
            'pass_test_identities': 62, 'package_pass': 1, 'explicit_skip': 1, 'terminal_events': 64},
        'frozen_runtime_helper_files_byte_identical': frozen, 'tests': test_results,
        'findings': [], 'bounds': [
            'Python stdlib mocks and static byte/source/metadata review only; no Go, SDK, native Windows, wrapper, browser, CI or publication action.',
            'Prepared request remains launch_authorized=false. Only root may authorize/publish/launch after final refreshed source and ownership checks.',
            'Actual .github workflow path is runtime-gated before SDK against reviewed workflow.yml; installed publication bytes are not yet reviewed here.',
            'Metadata comparison allows missing unchanged blob bodies; no full checkout/original ancestry/full-source-body rehash claim.',
            'Frozen Windows Popen-to-JobObject assignment window remains uncontained; available-memory/disk/output polling is cooperative with output overshoot possible.',
            'Native four controls, source/SDK/GoList/result and original complete artifact/RAW/log evidence need fresh execution and independent review.',
            'Selected normal CGO0 expected identities only; no fullsuite/fullPR/race/formal/protection/merge/activation/general reparse-junction-pathrace-ACL or real unlink-denial acceptance.',
            'Global/source/integration owner remains ACTIVE/workers_finished=false/unreconciled; this reviewer transfers no source/product/publication authority.'
        ]}
    (ROOT / 'review-prelaunch.json').write_text(json.dumps(report, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'reviewer_finished': True,
                      'tests': test_results, 'findings': []}, indent=2))


if __name__ == '__main__':
    main()
