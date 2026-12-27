"""Freeze source-only checks with audit-blocked children and unique RAW records."""
import ast
import contextlib
import hashlib
import io
import json
from pathlib import Path
import runpy
import shutil
import sys
import traceback

ROOT = Path(__file__).resolve().parent
BASE = ROOT.parents[1]
LINUX = BASE / 'circula-backup216-unknown-links-linux-20261226/profile'
OLDMAC = BASE / 'circula-backup216-singlelink-repair-20261226/macos-profile'
RUNS = ROOT / 'source-check-runs'
RUNS.mkdir(exist_ok=True)
number = 1
while (RUNS / ('%03d' % number)).exists():
    number += 1
OUT = RUNS / ('%03d' % number)
OUT.mkdir()
for path in ROOT.iterdir():
    if path.is_file():
        shutil.copyfile(path, OUT / path.name)
shutil.copytree(ROOT / 'preimages', OUT / 'preimages')
attempts = []
def audit(event, args):
    if event in {'subprocess.Popen', 'os.system', 'os.fork', 'os.forkpty', 'os.posix_spawn', 'os.posix_spawnp', 'pty.spawn'} or event.startswith(('os.exec', 'os.spawn')):
        attempts.append(event)
        raise RuntimeError('source checks reject real child: ' + event)
sys.addaudithook(audit)
sha = lambda p: hashlib.sha256(p.read_bytes()).hexdigest()
stdout, stderr = io.StringIO(), io.StringIO()
proof = {}
passed = False
with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
    try:
        m = runpy.run_path(str(ROOT / 'qualify.py'), run_name='source_checks_only')
        r = json.loads((ROOT / 'request.json').read_text())
        spec = json.loads((ROOT / 'candidate.json').read_text())
        assert r == json.loads((ROOT / 'prepared-request.json').read_text())
        assert r['status'] == 'PREPARED_NOT_OPEN' and r['launch_authorized'] is False
        assert (len(m['PAYLOADS']), len(m['REPAIR_PATHS']), len(m['TEST_PATHS'])) == (22, 11, 11)
        assert (len(m['INPUT_PINS']), len(m['REQUIRED_INPUTS'])) == (26, 27)
        assert (len(spec['modified']), len(spec['added']), len(spec['preimages'])) == (11, 11, 11)
        assert r['candidate_paths'] == list(m['CANDIDATE_PATHS']) and r['modified_paths'] == list(m['REPAIR_PATHS']) and r['added_paths'] == list(m['TEST_PATHS'])
        assert spec['candidate_tree'] == r['candidate_tree'] == m['CANDIDATE'] == '801bffd8d25ba35a7e30454c21bdae743f8e6476'
        assert spec['tracked_paths'] == r['candidate_tracked_files'] == 2714
        assert spec['baseline_tracked_paths'] == r['baseline_tracked_files'] == 2703
        assert spec['additive_baseline_candidate_tree'] == '5a955b8fd67ada5f69a5470e76da0b2cd6dbd0de'
        assert spec['additive_baseline_tracked_paths'] == 2711
        for dest, name, key in m['PAYLOADS']:
            assert spec['payloads'][name] == r[key] == sha(ROOT / name) == sha(LINUX / name)
            assert dest == 'cmd/circula/' + spec['added'].get(name, name)
        for name in spec['modified']:
            assert r[name.removesuffix('.go') + '_preimage_sha256'] == spec['preimages'][name] == sha(ROOT / 'preimages' / name) == sha(LINUX / 'preimages' / name)
        for name, key in m['INPUT_PINS']:
            assert r[key] == sha(ROOT / name)
        assert len(m['SELECTED_TESTS']) == 27 and len(m['REQUIRED_SUBTESTS']) == 31
        assert len(set(m['SELECTED_TESTS']) | set(m['REQUIRED_SUBTESTS'])) == 58
        workflow = (ROOT / 'workflow.yml').read_text()
        assert "github.event.head_commit.message == '" + m['MESSAGE'] + "'" in workflow
        assert m['MESSAGE'] == 'Qualify isolated PR216 unknown-link repair macOS 20261226'
        assert m['PREFIX'] == 'reconciliation/2026-12-26-backup216-unknown-links-macos/profile'
        assert m['WORKFLOW_PATH'] == '.github/workflows/circula-backup216-unknown-links-macos.yml'
        assert 'runs-on: macos-15-intel' in workflow and "go-version: '1.26.12'" in workflow
        assert 'cancel-in-progress: false' in workflow and 'persist-credentials: false' in workflow and 'cache: false' in workflow
        for name in ['native_controls.py', 'test_native_controls.py']:
            assert (ROOT / name).read_bytes() == (OLDMAC / name).read_bytes()
        def definitions(path):
            return {n.name: ast.dump(n) for n in ast.parse(path.read_text()).body if isinstance(n, ast.FunctionDef)}
        old, current = definitions(OLDMAC / 'qualify.py'), definitions(ROOT / 'qualify.py')
        changed = sorted(n for n in old if old[n] != current[n])
        assert set(changed) == {'create_candidate', 'workflow_admission', 'validate_go_list', 'main'}
        added = sorted(set(current) - set(old))
        assert set(added) == {'compile_candidate', 'validate_test_command_accounting'}
        assert not set(old) - set(current)
        for n in ['parse_vm_stat', 'sample_capacity', 'cleanup_process_group', 'run', 'initialize']:
            assert old[n] == current[n]
        tree = ast.parse((ROOT / 'qualify.py').read_text())
        calls = {ast.unparse(n.func) for n in ast.walk(tree) if isinstance(n, ast.Call)}
        assert 'os.uname' in calls and not {'platform.platform', 'platform.mac_ver', 'platform.system'} & calls
        latest_mock = sorted((ROOT / 'preparation-runs').glob('*/guarded-mocks.json'))[-1]
        mocks = json.loads(latest_mock.read_text())
        assert mocks['status'] == 'PASS_GUARDED_STDLIB_MOCKS' and mocks['methods'] == 37 and mocks['real_process_attempts'] == []
        git = json.loads((ROOT / 'private-git-runs/001/private-git-fixture.json').read_text())
        assert git['status'] == 'PASS_PRIVATE_GIT_FIXTURE' and len(git['actual_git_children']) == 7
        claim = json.loads((ROOT / 'claim-state.json').read_text())['structuredContent']
        state = json.loads(claim['content'])
        task = next(t for t in state['tasks'] if t['id'] == 'CORE-backup216-unknown-links-macos-20261226')
        assert state['owner'] == 'codex-autonomous-01a2318d-20261201' and state['status'] == 'active' and state['workers_finished'] is False
        assert task['status'] == 'active_profile_preparation' and task['workers_finished'] is False
        proof = {'status': 'SOURCE_PREPARED_NOT_OPEN_NATIVE_UNEXECUTED', 'candidate_tree': m['CANDIDATE'],
            'payloads': 22, 'original_preimages': 11, 'modified': 11, 'added': 11, 'tracked_paths': 2714,
            'input_pins': 26, 'inputs_including_request': 27, 'actualworkflow_extra_binding': 1,
            'selected_roots': 27, 'required_subtests': 31, 'pass_identities_each_mode': 58, 'package_terminal_each_mode': 1,
            'stdlib_guarded_mock_methods': 37, 'mock_run': str(latest_mock.parent.relative_to(ROOT)),
            'private_git_fixture_methods': 1, 'private_git_children': 7, 'Go_or_native_execution': False,
            'changed_controller_functions_vs_old_Mac': changed, 'new_controller_functions': added,
            'runtime_functions_unchanged': sorted(set(old) - set(changed)),
            'metadata': 'Direct os.uname system call fields plus sys.version. No implicit platform.platform/mac_ver probe; kernel release does not assert macOS patch release.',
            'files': {str(p.relative_to(ROOT)): {'bytes': p.stat().st_size, 'sha256': sha(p)}
                      for p in sorted(list(ROOT.glob('*')) + list((ROOT / 'preimages').glob('*'))) if p.is_file()},
            'limitations': ['Source/mock/private Git only. No local Go, gofmt, compilation, native tests or readiness probes.',
                'Native Mac bounds remain cooperative: free+inactive heuristic is not MemAvailable/immediate availability/reservation; product process groups do not contain escaping descendants; no hard RSS/output caps.',
                'Only future selected macOS normal/race is scoped. Unknown fallback/Windows/Linux/full suite/formal/protection/main/adoption excluded.']}
        passed = True
        print(json.dumps({k: v for k, v in proof.items() if k not in {'files', 'limitations', 'runtime_functions_unchanged'}}, indent=2))
    except BaseException:
        traceback.print_exc()
(OUT / 'source-checks.stdout.raw').write_text(stdout.getvalue())
(OUT / 'source-checks.stderr.raw').write_text(stderr.getvalue())
proof.update(real_process_attempts=attempts, passed=passed,
    raw={p.name: {'bytes': p.stat().st_size, 'sha256': sha(p)} for p in OUT.glob('source-checks.*.raw')})
(OUT / 'writer-checks.json').write_text(json.dumps(proof, indent=2)+'\n')
if passed and not attempts:
    assert not (ROOT / 'writer-checks.json').exists(), 'first successful freeze is immutable'
    shutil.copyfile(OUT / 'writer-checks.json', ROOT / 'writer-checks.json')
print(json.dumps({'run': str(OUT.relative_to(ROOT)), 'passed': passed, 'real_process_attempts': attempts}))
raise SystemExit(0 if passed and not attempts else 1)
