"""Independent Linux prelaunch source and mocked controller review. Never run Go/native."""
import ast
import contextlib
import copy
import difflib
import hashlib
import importlib
import io
import json
import random
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parent
PROFILE = ROOT / 'linux-profile-v2'
OLD = ROOT.parent / 'circula-backup216-removal-linux-native-20261226'
RAW = ROOT / 'review-linux-v2-prelaunch-RAW'
RAW.mkdir(exist_ok=True)
sys.dont_write_bytecode = True
sys.path.insert(0, str(PROFILE))


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def pin(path):
    return {'bytes': path.stat().st_size, 'sha256': sha(path)}


def frozen():
    return {str(p.relative_to(PROFILE)): pin(p) for p in sorted(PROFILE.rglob('*'))
            if p.is_file() and '__pycache__' not in p.parts}


def constants(path):
    result = {}
    for node in ast.parse(path.read_text()).body:
        if isinstance(node, ast.Assign):
            try:
                value = ast.literal_eval(node.value)
            except (ValueError, TypeError):
                continue
            for target in node.targets:
                if isinstance(target, ast.Name):
                    result[target.id] = value
    return result


before = frozen()
assert sha(PROFILE / 'writer-checks.json') == 'a5f7dd38785934f9dbce72e064354a5d7519bb06943f9ad3ee02a1ce711aab02'
writer = json.loads((PROFILE / 'writer-checks.json').read_text())
assert all(before[name] == metadata for name, metadata in writer['files'].items())
request = json.loads((PROFILE / 'request.json').read_text())
prepared = (PROFILE / 'request.json').read_bytes()
assert hashlib.sha256(prepared).hexdigest() == 'f341b20301f079971b6c2d7fce7ff35804a7208c84ea1c45e8cb15dc5d73fa3c'
assert prepared == (PROFILE / 'prepared-request.json').read_bytes()
assert request['status'] == 'PREPARED_NOT_OPEN' and request['launch_authorized'] is False
const = constants(PROFILE / 'qualify.py')
oldconst = constants(OLD / 'qualify.py')
assert const['HEAD'] == '6e7c999b7c02ff4f3f85256b68235c8f923a921f'
assert const['TREE'] == '5ab754376332c0ca38c0925766450594730c73a0'
assert const['CANDIDATE'] == '942eb30bec25c5a236aaeb8d6af31b91702f837a'
assert const['MAIN'] == '92e00eb4d805d62d62c84956b86c43b3b71a4350'
assert const['SELECTED_TESTS'][:-1] == oldconst['SELECTED_TESTS']
assert const['SELECTED_TESTS'][-1] == 'TestZeroFileRefusesReplacedName'
assert const['REQUIRED_SUBTESTS'] == oldconst['REQUIRED_SUBTESTS']
assert const['FIXTURE_SCOPE'] == oldconst['FIXTURE_SCOPE']
assert len(const['PAYLOADS']) == 17
assert len(request['modified_paths']) == 10 and len(request['added_paths']) == 7
assert request['candidate_tracked_files'] == 2710 and request['baseline_tracked_files'] == 2703
assert request['main_observed'] == const['MAIN']
assert request['launch_message'] == const['MESSAGE']
payloads = {}
sourceaudit = json.loads((ROOT / 'audit/source-go.json').read_text())
assert sourceaudit['source'] == const['HEAD'] and sourceaudit['tree'] == const['TREE']
sourcebytes = {entry['path']: entry['content'].encode() for entry in sourceaudit['files']}
for entry in sourceaudit['files']:
    body = sourcebytes[entry['path']]
    assert hashlib.sha1(b'blob ' + str(len(body)).encode() + b'\0' + body).hexdigest() == entry['sha']
preimages = {}
for index, (path, filename, key) in enumerate(const['PAYLOADS']):
    body = (PROFILE / filename).read_bytes()
    assert body == (ROOT / 'native-profile' / filename).read_bytes(), filename
    assert hashlib.sha256(body).hexdigest() == request[key], filename
    payloads[path] = pin(PROFILE / filename)
    if index < 10:
        preimage = (PROFILE / 'preimages' / filename).read_bytes()
        assert preimage == sourcebytes[path], filename
        assert preimage == (ROOT / 'native-profile/preimages' / filename).read_bytes()
        assert hashlib.sha256(preimage).hexdigest() == request[filename[:-3] + '_preimage_sha256']
        preimages[path] = pin(PROFILE / 'preimages' / filename)
for name in ['native_controls.py', 'test_native_controls.py']:
    assert (PROFILE / name).read_bytes() == (OLD / name).read_bytes(), name
for name, key in [('qualify.py', 'controller_sha256'), ('workflow.yml', 'workflow_sha256'), ('native_controls.py', 'native_controls_sha256')]:
    assert sha(PROFILE / name) == request[key], name
for filename, path in [('readback-cmd__circula__backup_path_hardening_test.go', 'cmd/circula/backup_path_hardening_test.go'),
                       ('readback-cmd__circula__fileident_unix.go', 'cmd/circula/fileident_unix.go'),
                       ('readback-cmd__circula__fileident_other.go', 'cmd/circula/fileident_other.go')]:
    assert (PROFILE / filename).read_bytes() == sourcebytes[path]
for name in ['go.mod', 'go.sum']:
    assert sha(PROFILE / ('readback-' + name)) == request['module_files'][name]['sha256']
assert request['module_files'] == json.loads((OLD / 'request.json').read_text())['module_files']


def functions(path):
    return {node.name: ast.dump(node, include_attributes=False) for node in ast.parse(path.read_text()).body
            if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef))}


oldfunc, newfunc = functions(OLD / 'qualify.py'), functions(PROFILE / 'qualify.py')
changed = sorted(name for name in oldfunc.keys() & newfunc.keys() if oldfunc[name] != newfunc[name])
assert changed == ['create_candidate', 'main', 'validate_pass_events', 'workflow_admission'], changed
assert newfunc.keys() - oldfunc.keys() == {'validate_go_list'}
assert not oldfunc.keys() - newfunc.keys()
unchanged = sorted(name for name in oldfunc if oldfunc[name] == newfunc[name])
assert (oldfunc['validate_pass_events'].replace('value=26', 'value=27').replace('value=57', 'value=58')
        .replace('unique26root31sub', 'unique27root31sub').replace('exact57identities', 'exact58identities')
        == newfunc['validate_pass_events'])
assert {'initialize', 'run', 'cleanup_process_group', 'source_binding', 'source_manifest',
        'input_sdk_binding', 'execute', 'native_go_execution', 'check_retention_result',
        'sample_capacity', 'parse_meminfo'} <= set(unchanged)
v1func = functions(ROOT / 'linux-profile/qualify.py')
assert newfunc.keys() == v1func.keys()
assert [name for name in newfunc if newfunc[name] != v1func[name]] == ['create_candidate']
v2ast = ast.parse((PROFILE / 'qualify.py').read_text())
candidate_function = next(node for node in v2ast.body if isinstance(node, ast.FunctionDef) and node.name == 'create_candidate')
normalizations = 0
for node in ast.walk(candidate_function):
    if isinstance(node, ast.Compare) and isinstance(node.left, ast.Call) and isinstance(node.left.func, ast.Name) and node.left.func.id == 'sorted':
        assert isinstance(node.comparators[0], ast.Name) and node.comparators[0].id == 'expected_unstaged'
        assert len(node.left.args) == 1 and len(node.left.keywords) == 1 and node.left.keywords[0].arg == 'key'
        assert ast.dump(node.left.keywords[0].value, include_attributes=False) == ast.dump(ast.parse('lambda line: line[3:]', mode='eval').body, include_attributes=False)
        node.left = node.left.args[0]
        normalizations += 1
assert normalizations == 1 and ast.dump(candidate_function, include_attributes=False) == v1func['create_candidate']
v1const = constants(ROOT / 'linux-profile/qualify.py')
assert {name for name in const if const[name] != v1const.get(name)} == {'MESSAGE', 'PREFIX', 'WORKFLOW_PATH', 'EVIDENCE'}
expected_v2_text = (ROOT / 'linux-profile/qualify.py').read_text()
for name in ['MESSAGE', 'PREFIX', 'WORKFLOW_PATH', 'EVIDENCE']:
    expected_v2_text = expected_v2_text.replace(repr(v1const[name]), repr(const[name]))
expected_v2_text = expected_v2_text.replace("require(git('status', '--porcelain=v1', '--untracked-files=all').splitlines() == expected_unstaged,",
    "require(sorted(git('status', '--porcelain=v1', '--untracked-files=all').splitlines(), key=lambda line: line[3:]) == expected_unstaged,")
assert (PROFILE / 'qualify.py').read_text() == expected_v2_text
fixture = PROFILE / 'git-fixture-evidence'
fixture_receipts = json.loads((fixture / 'receipts.json').read_text())
fixture_scope = json.loads((fixture / 'scope.json').read_text())
assert len(fixture_receipts) == 7
for index, receipt in enumerate(fixture_receipts):
    assert receipt['exit'] == 0 and receipt['argv'][0] == 'git'
    for field in ['stdout', 'stderr']:
        path = fixture / ('%02d.%s.raw' % (index, field))
        assert path.stat().st_size == receipt[field + '_bytes'] and sha(path) == receipt[field + '_sha256']
    assert receipt['stderr_bytes'] == 0
assert (fixture / '04.stdout.raw').read_bytes() == (ROOT / 'linux-native/23.stdout').read_bytes()
assert (fixture / '03.stdout.raw').read_text().strip() == fixture_scope['fixture_head']
assert (fixture / '06.stdout.raw').read_text().splitlines() == sorted(
    ['M\t' + path for path in request['modified_paths']] + ['A\t' + path for path in request['added_paths']], key=lambda line: line[2:])
assert fixture_scope['controller_runtime_called'] is False and fixture_scope['actual_status_matches_retained_native_bytes'] is True
assert fixture_scope['controller_calls'][-1] == ['write-tree']
assert fixture_scope['controller_calls'][1] == ['add', '--', *request['candidate_paths']]
byte_diffs = {}
for name in ['qualify.py', 'workflow.yml', 'request.json', 'test_controller.py', 'native_controls.py', 'test_native_controls.py']:
    old, new = (OLD / name).read_text(), (PROFILE / name).read_text()
    raw = ''.join(difflib.unified_diff(old.splitlines(keepends=True), new.splitlines(keepends=True),
        fromfile=str(OLD / name), tofile=str(PROFILE / name))).encode()
    target = ROOT / ('review-linux-v2-prelaunch-diff-' + name.replace('.', '-') + '.raw')
    target.write_bytes(raw)
    byte_diffs[name] = {'old': pin(OLD / name), 'new': pin(PROFILE / name), 'byte_exact': old == new,
        'diff_file': target.name, 'diff_bytes': len(raw), 'diff_sha256': sha(target)}
workflow = (PROFILE / 'workflow.yml').read_text()
assert __import__('re').findall(r'uses: (\S+)', workflow) == __import__('re').findall(r'uses: (\S+)', (OLD / 'workflow.yml').read_text())

# Import under child-launch tripwires. All suite subprocess behavior is mocked.
with mock.patch('subprocess.Popen', side_effect=AssertionError('unmocked child forbidden')), \
        mock.patch('subprocess.run', side_effect=AssertionError('unmocked child forbidden')):
    controller = importlib.import_module('test_controller')
    helper = importlib.import_module('test_native_controls')
    bindings = importlib.import_module('test_profile_bindings')
    inventory = importlib.import_module('test_candidate_inventory')
m = controller.m

# Preserve read-only inputs while directing all transient mock writes to reviewer RAW.
real_tempdir = tempfile.TemporaryDirectory


def review_tempdir(*args, **kwargs):
    kwargs['dir'] = RAW
    return real_tempdir(*args, **kwargs)


class IndependentControls(unittest.TestCase):
    def exercise_inventory(self, raw, staged=None):
        class PassedInventory(Exception):
            pass
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / 'source'
            (source / 'cmd/circula').mkdir(parents=True)
            for path, filename, _ in m.PAYLOADS[:10]:
                (source / path).write_bytes((PROFILE / 'preimages' / filename).read_bytes())
            calls = []
            def git(*args):
                calls.append(args)
                if args == ('status', '--porcelain=v1', '--untracked-files=all'):
                    return raw
                if args == ('add', '--', *m.CANDIDATE_PATHS):
                    if staged is None:
                        raise PassedInventory()
                    return ''
                if args == ('diff', '--cached', '--name-status', m.HEAD):
                    return '\n'.join(staged)
                if args == ('write-tree',):
                    raise PassedInventory()
                raise AssertionError(args)
            with mock.patch.object(m, 'SOURCE', source), mock.patch.object(m, 'INPUT', PROFILE), \
                    mock.patch.object(m, 'save'), mock.patch.object(m, 'save_bytes'), mock.patch.object(m, 'git', side_effect=git):
                try:
                    m.create_candidate(request, {})
                except PassedInventory:
                    return True, calls, None
                except RuntimeError as error:
                    return False, calls, error
            raise AssertionError('inventory must stop at controlled sentinel')

    def test_retained_raw_and_24_permutations_preserve_every_full_inventory_line(self):
        raw = (ROOT / 'linux-native/23.stdout').read_bytes()
        self.assertEqual(hashlib.sha256(raw).hexdigest(), 'f4ae930734c0b9627fda8c3801e0840552c50ef5c2c6e124bf9ee41532f26316')
        self.assertEqual(raw, (PROFILE / 'prior-linux-v1-23.stdout.raw').read_bytes())
        original = raw.decode().splitlines()
        variants = [original, list(reversed(original))]
        for seed in range(24):
            changed = list(original)
            random.Random(seed).shuffle(changed)
            variants.append(changed)
        for index, lines in enumerate(variants):
            passed, calls, error = self.exercise_inventory('\n'.join(lines))
            with self.subTest(permutation=index):
                self.assertTrue(passed, error)
                self.assertEqual(calls, [('status', '--porcelain=v1', '--untracked-files=all'), ('add', '--', *m.CANDIDATE_PATHS)])

    def test_each_of17_missing_duplicate_wrong_status_rogue_paths_rejected(self):
        original = (ROOT / 'linux-native/23.stdout').read_text().splitlines()
        for index, line in enumerate(original):
            missing = original[:index] + original[index + 1:]
            duplicate = original[:index] + [line] + original[index:]
            wrong = list(original)
            wrong[index] = ('?? ' if line.startswith(' M ') else ' M ') + line[3:]
            rogue = list(original)
            rogue[index] = line[:3] + 'cmd/circula/rogue-%02d.go' % index
            for mutation, lines in enumerate([missing, duplicate, wrong, rogue]):
                passed, calls, error = self.exercise_inventory('\n'.join(lines))
                with self.subTest(index=index, mutation=mutation):
                    self.assertFalse(passed)
                    self.assertIn('scope mismatch before staging', str(error))
                    self.assertEqual(calls, [('status', '--porcelain=v1', '--untracked-files=all')])

    def test_each_of17_staged_missing_duplicate_wrong_status_and_rogue_path_rejected(self):
        original = sorted(['M\t' + path for path in m.REPAIR_PATHS] + ['A\t' + path for path in m.TEST_PATHS], key=lambda line: line[2:])
        raw = (ROOT / 'linux-native/23.stdout').read_text()
        for index, line in enumerate(original):
            wrong = list(original)
            wrong[index] = ('A' if line.startswith('M') else 'M') + line[1:]
            rogue = list(original)
            rogue[index] = line[:2] + 'cmd/circula/rogue-%02d.go' % index
            for mutation, lines in enumerate([original[:index] + original[index + 1:], original + [line], wrong, rogue]):
                passed, calls, error = self.exercise_inventory(raw, lines)
                with self.subTest(index=index, mutation=mutation):
                    self.assertFalse(passed)
                    self.assertIn('staged path/status scope mismatch', str(error))
                    self.assertEqual(calls, [('status', '--porcelain=v1', '--untracked-files=all'),
                        ('add', '--', *m.CANDIDATE_PATHS), ('diff', '--cached', '--name-status', m.HEAD)])

    def test_every_identity_missing_duplicate_or_late_terminal_rejected(self):
        original = controller.events()
        identities = list(m.SELECTED_TESTS) + list(m.REQUIRED_SUBTESTS)
        self.assertEqual(len(identities), 58)
        for name in identities:
            mutations = [[e for e in original if e.get('Test') != name]]
            stream = copy.deepcopy(original)
            terminal = next(e for e in stream if e.get('Test') == name and e['Action'] == 'pass')
            stream.insert(stream.index(terminal), copy.deepcopy(terminal))
            mutations.append(stream)
            stream = copy.deepcopy(original)
            index = next(i for i, e in enumerate(stream) if e.get('Test') == name and e['Action'] == 'pass')
            stream.append(stream.pop(index))
            mutations.append(stream)
            for mutation, stream in enumerate(mutations):
                with self.subTest(name=name, mutation=mutation), self.assertRaises(RuntimeError):
                    controller.validate(stream)

    def test_positivezero_skip_fail_and_output_taint_rejected(self):
        original = controller.events()
        for action in ['skip', 'fail']:
            stream = copy.deepcopy(original)
            next(e for e in stream if e.get('Test') == 'TestZeroFileRefusesReplacedName' and e['Action'] == 'pass')['Action'] = action
            with self.subTest(action=action), self.assertRaises(RuntimeError):
                controller.validate(stream)
        for output in ['panic: taint', 'fatal error: taint', m.FORBIDDEN_MARKERS[0]]:
            stream = copy.deepcopy(original)
            stream.insert(1, {'Action': 'output', 'Package': m.PACKAGE, 'Output': output})
            with self.subTest(output=output), self.assertRaises(RuntimeError):
                controller.validate(stream)

    def test_actual_workflow_symlink_rejected_before_capacity(self):
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            folder, actual, _ = bindings.inputs(base)
            twin = base / 'workflow-target.yml'
            twin.write_bytes(actual.read_bytes())
            actual.unlink()
            actual.symlink_to(twin)
            with mock.patch.object(m, 'sample_capacity') as capacity, mock.patch.object(m.subprocess, 'Popen') as child:
                with self.assertRaisesRegex(RuntimeError, 'actual workflow'):
                    m.workflow_admission(folder, base / 'output', actual)
                capacity.assert_not_called()
                child.assert_not_called()

    def test_all_ten_source_preimage_mutations_rejected_before_candidate_write(self):
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / 'source'
            (source / 'cmd/circula').mkdir(parents=True)
            originals = {}
            for path, filename, _ in m.PAYLOADS[:10]:
                originals[path] = (PROFILE / 'preimages' / filename).read_bytes()
                (source / path).write_bytes(originals[path])
            for path in originals:
                (source / path).write_bytes(originals[path] + b'foreign-preimage')
                state = {name: (source / name).read_bytes() for name in originals}
                with mock.patch.object(m, 'SOURCE', source), mock.patch.object(m, 'INPUT', PROFILE), \
                        mock.patch.object(m, 'save'), mock.patch.object(m, 'save_bytes'), mock.patch.object(m, 'git') as git:
                    with self.subTest(path=path), self.assertRaisesRegex(RuntimeError, 'preimage mismatch before write'):
                        m.create_candidate(request, {})
                    git.assert_not_called()
                self.assertEqual(state, {name: (source / name).read_bytes() for name in originals})
                (source / path).write_bytes(originals[path])

    def test_sdk_and_input_mutations_fail_phase_boundary(self):
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            tools, inputs = base / 'tool', base / 'input'
            tools.write_bytes(b'sdk')
            inputs.write_bytes(b'input')
            snapshot = {'tools': {str(tools): sha(tools)}, 'inputs': {'input': sha(inputs)}}
            with mock.patch.object(m, 'INPUT', base), mock.patch.object(m, 'SNAPSHOT', snapshot):
                m.input_sdk_binding()
                for target, expected in [(tools, 'SDK changed'), (inputs, 'inputs changed')]:
                    original = target.read_bytes()
                    target.write_bytes(original + b'tamper')
                    with self.subTest(target=target.name), self.assertRaisesRegex(RuntimeError, expected):
                        m.input_sdk_binding()
                    target.write_bytes(original)


suite = unittest.TestSuite(unittest.defaultTestLoader.loadTestsFromModule(module)
    for module in [controller, helper, bindings])
suite.addTests(unittest.TestSuite(inventory.CandidateInventory(name) for name in unittest.defaultTestLoader.getTestCaseNames(inventory.CandidateInventory) if name != 'test_private_real_git_tracked_then_untracked_interleaving_reaches_next_gate'))
suite.addTests(unittest.defaultTestLoader.loadTestsFromTestCase(IndependentControls))
with (ROOT / 'review-linux-v2-prelaunch-mocks.stdout.raw').open('w') as stdout, \
        (ROOT / 'review-linux-v2-prelaunch-mocks.stderr.raw').open('w') as stderr, \
        contextlib.redirect_stdout(stdout), mock.patch.object(tempfile, 'TemporaryDirectory', side_effect=review_tempdir), \
        mock.patch('subprocess.Popen', side_effect=AssertionError('unmocked child forbidden')), \
        mock.patch('subprocess.run', side_effect=AssertionError('unmocked child forbidden')):
    result = unittest.TextTestRunner(stream=stderr, verbosity=2).run(suite)
assert result.wasSuccessful(), (result.failures, result.errors)
assert not result.skipped
assert frozen() == before, 'profile mutated during independent review'
opened = copy.deepcopy(request)
opened.update(status='OPEN', launch_authorized=True)
open_bytes = (json.dumps(opened, indent=2) + '\n').encode()
report = {
    'reviewer': '/root/singlelink_linux_review',
    'status': 'ACCEPTED_PRELAUNCH_LINUX_V2_SOURCE942_MOCKS_ONLY_NATIVE_UNEXECUTED',
    'finished': True,
    'scope': 'Read-only frozen Linux profile and old Linux/controller/source audit comparisons; Python standard-library mocks only. No Go, SDK, native controller, browser, publication or product execution.',
    'pins': before,
    'baseline_head': const['HEAD'], 'baseline_tree': const['TREE'],
    'candidate_tree': const['CANDIDATE'], 'main_observed': const['MAIN'],
    'payloads17_byte_exact_windows_candidate': payloads,
    'original_source10_preimages': preimages,
    'modulepins_equal_last_closed_linux': True,
    'original_unix_and_other_helpers_and_positivezero_test_exact_source_bytes': True,
    'old26roots31subs_preserved': True, 'new_root': 'TestZeroFileRefusesReplacedName',
    'required_counts_per_mode': {'roots': 27, 'subtests': 31, 'identities': 58, 'terminals_with_package': 59},
    'ast_preservation': {'changed_existing': changed, 'added': ['validate_go_list'], 'unchanged_existing': unchanged},
    'oracle_ast_only_count_and_count_message_updates': True,
    'V2_vs_V1_AST': {'only_runtime_function_changed': 'create_candidate',
        'only_expression_change': 'sort actual full porcelain lines by path using line[3:] before full-line list comparison; no set conversion or status/path removal',
        'other_runtime_functions_AST_equal': len(newfunc) - 1, 'staged_strict_comparison_unchanged': True,
        'constant_changes_only': ['MESSAGE', 'PREFIX', 'WORKFLOW_PATH', 'EVIDENCE']},
    'byte_diff_review': byte_diffs,
    'independent_execution': {'command': ['python', '-B', str(Path(__file__).resolve())],
        'exit': 0, 'methods_pass': result.testsRun, 'author_methods': result.testsRun - 8, 'independent_methods': 8,
        'skip': 0, 'fail': 0, 'error': 0, 'unmocked_process_tripwires': True,
        'temp_writes_relocated': str(RAW), 'profile_before_after_equal': True},
    'execution_raw': {name: pin(ROOT / name) for name in ['review-linux-v2-prelaunch-mocks.stdout.raw', 'review-linux-v2-prelaunch-mocks.stderr.raw']},
    'mutation_controls': ['All58 identities missing/duplicate terminal/terminal after package (174 variants)',
        'New positivezero skip/fail and panic/fatal/forbidden output taint',
        'Actual workflow symlink refusal before capacity or child',
        'All10 source preimage mutations rejected before any candidate write/stage',
        'SDK and input byte mutations refused at phase boundary'],
    'V2_independent_inventory_controls': {'retained_V1_RAW_plus_reversed_plus24_seeded_permutations': 26,
        'all17_each_missing_duplicate_status_rogue_unstaged_mutants': 68,
        'all17_each_missing_duplicate_status_rogue_staged_mutants': 68,
        'native_V1_RAW_sha256': 'f4ae930734c0b9627fda8c3801e0840552c50ef5c2c6e124bf9ee41532f26316',
        'private_real_Git_fixture_rerun_by_reviewer': False},
    'writer_private_Git_fixture_review': {'receipts': 7, 'RAW_streams': 14, 'all_exit0_empty_stderr_and_rehashed': True,
        'actual_status_RAW_exact_V1_647bytes': True, 'actual_staged_RAW_exact17_status_paths': True,
        'control_stops_at_mocked_tree_gate': True,
        'limits': 'Synthetic ten-file private Git baseline and seventeen payload copies; not actual source942 checkout, candidate tree, Go SDK or native qualification.'},
    'workflow': {'prefix': const['PREFIX'], 'path': const['WORKFLOW_PATH'], 'message': const['MESSAGE'],
        'nested_prefix_reaches_receipt_root': True, 'pre_sdk_actual_workflow_byte_binding': True,
        'source_and_receipt_separate': True, 'pinned_actions_unchanged': True,
        'only_request_path_triggered_coordinator_push_exact_message': True},
    'launch_transition': {'prepared_request_sha256': hashlib.sha256(prepared).hexdigest(),
        'allowed_changes_only': {'status': ['PREPARED_NOT_OPEN', 'OPEN'], 'launch_authorized': [False, True]},
        'serialization': 'json.dumps(request, indent=2) + newline, existing insertion order preserved',
        'expected_open_request_sha256': hashlib.sha256(open_bytes).hexdigest(),
        'root_only_after_fresh_claim': True, 'no_transition_performed_by_reviewer': True},
    'preserved_controls': ['Explicit source GOMOD/GitDir/WorkTree/Index and buildvcs=true; source baseline/candidate manifests and clean sole-parent commit',
        'Readonly gofmt -l all17 with RAW -d then fail; exact Go1.26.12 Linux/amd64 CGO1 and hashed six tools',
        'Unix helper compiled; Windows helper/C4/direct Windows test ignored; strict zeroSkipFail normal/race JSON',
        'Four POSIX process-group controls with RAW/error capture; cleanup errors fatal',
        'Source/input/SDK boundary and final checks, failure receipts, complete RAW evidence manifest'],
    'limits': ['Native Linux acceptance remains unexecuted; old94f4 Linux/Mac qualification does not qualify new942 candidate.',
        'POSIX groups and cooperative poll/time/output bounds; escaping descendants not contained; no hard RSS/output cap.',
        'Linux MemAvailable kernel estimate is neither reservation nor immediate availability guarantee.',
        'No formal approval, protection, adoption, integrationauthority transfer, productrefs/main merge or deployment claim.',
        'SEC026/GOV021/reviewerrecovery/auditconflict/PR177 defaults/future15/CPS/practicalmail/privacy/licence/release and TLS/stamping boundaries preserved by unchanged source scope; no secret-env reads or oldroot cleanup.'],
    'findings': [],
}
(ROOT / 'review-linux-v2-prelaunch.json').write_text(json.dumps(report, indent=2) + '\n')
print(json.dumps({'status': report['status'], 'methods_pass': result.testsRun,
    'expected_open_request_sha256': report['launch_transition']['expected_open_request_sha256']}, indent=2))
