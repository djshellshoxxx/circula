"""Stdlib controller mocks only; no subprocess, SDK, formatter or Go execution."""
import copy
import hashlib
import json
from pathlib import Path
import shutil
import sys
import tempfile
import types
import unittest
from unittest.mock import patch
import qualify_windows as q
from test_windows_results import stream

ROOT = Path(__file__).resolve().parent


def prepared_request(directory):
    return {'status': 'PREPARED_NOT_OPEN', 'launch_authorized': False,
            'source': q.HEAD, 'source_tree': q.TREE, 'candidate_tree': q.CANDIDATE,
            'main_observed': q.MAIN,
            'prefix': q.PREFIX, 'workflow': q.WORKFLOW, 'launch_message': q.MESSAGE,
            'input_sha256': {n: q.digest(directory / n) for n in sorted(q.INPUTS)}}


def make_inputs(root):
    root.mkdir(parents=True)
    for name in q.INPUTS:
        shutil.copyfile(ROOT / name, root / name)
    request = prepared_request(root)
    request.update(status='OPEN', launch_authorized=True)
    (root / 'request.json').write_text(json.dumps(request))
    return request


def goenv(source, sdk):
    return {'GOMOD': str(source / 'go.mod'), 'GOROOT': str(sdk), 'GOOS': 'windows',
            'GOARCH': 'amd64', 'GOHOSTOS': 'windows', 'GOHOSTARCH': 'amd64',
            'CGO_ENABLED': '0', 'GOVERSION': 'go1.26.12', 'GOTOOLCHAIN': 'local',
            'GOFLAGS': q.GOFLAGS, 'GOTOOLDIR': str(sdk / 'pkg/tool/windows_amd64'),
            'GOWORK': 'off'}


def package(source):
    return {'ImportPath': q.PACKAGE, 'Name': 'main', 'Dir': str(source / 'cmd/circula'),
            'Module': {'Path': 'github.com/djshellshoxxx/circula', 'Main': True,
                       'Dir': str(source), 'GoMod': str(source / 'go.mod'), 'GoVersion': '1.26.12'},
            'GoFiles': ['backup_verify.go', 'backup_retention.go', 'serve.go', 'lock_windows.go',
                        'backupcrypt.go', 'fileident_other.go', 'fileident_link_windows.go'],
            'TestGoFiles': ['backup_retention_test.go', 'backup_test.go', 'backup_rollback_test.go',
                            'backup_path_hardening_test.go',
                            *[name for name in q.ADDED.values() if name.endswith('_test.go') and name != 'zz_singlelink_unknown_test.go']],
            'IgnoredGoFiles': ['lock_unix.go', 'lock_other.go', 'fileident_link_other.go', 'lock_symlink_unix_test.go', 'fileident_link_unknown.go', 'zz_singlelink_unknown_test.go']}


class Gates(unittest.TestCase):
    def test_non_windows_refuses_before_runtime_import(self):
        with patch.object(q, 'os', types.SimpleNamespace(name='posix')), self.assertRaisesRegex(RuntimeError, 'native Windows'):
            q.main()

    def test_input_binding_positive_and_mutations(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / 'inputs'
            request = make_inputs(root)
            self.assertEqual(q.input_gate(root), request)
            for key, value in [('status', 'PREPARED_NOT_OPEN'), ('launch_authorized', False),
                               ('source', 'wrong'), ('source_tree', 'wrong'), ('candidate_tree', 'wrong'), ('main_observed', 'wrong'),
                               ('prefix', 'old'), ('workflow', 'old'), ('launch_message', 'old'),
                               ('input_sha256', {})]:
                with self.subTest(key=key):
                    (root / 'request.json').write_text(json.dumps({**request, key: value}))
                    with self.assertRaises(RuntimeError):
                        q.input_gate(root)
            (root / 'request.json').write_text(json.dumps(request))
            for name in q.PAYLOADS | {'qualify_windows.py', 'native_controls.py'}:
                original = (root / name).read_bytes()
                (root / name).write_bytes(original + b'tamper')
                with self.subTest(name=name), self.assertRaisesRegex(RuntimeError, 'input binding failed'):
                    q.input_gate(root)
                (root / name).write_bytes(original)

    def test_workflow_binding_is_actual_executed_path(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp) / 'tools' / q.PREFIX
            make_inputs(directory)
            actual = directory.parents[2] / q.WORKFLOW
            actual.parent.mkdir(parents=True)
            actual.write_bytes((directory / 'workflow.yml').read_bytes())
            self.assertEqual(q.workflow_gate(directory), actual)
            actual.write_bytes(actual.read_bytes() + b'tamper')
            with self.assertRaisesRegex(RuntimeError, 'executed workflow mismatch'):
                q.workflow_gate(directory)

    def test_pre_sdk_admission_refuses_prepared_request_and_workflow_mutation(self):
        from unittest.mock import Mock
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp) / 'tools' / q.PREFIX
            request = make_inputs(directory)
            actual = directory.parents[2] / q.WORKFLOW
            actual.parent.mkdir(parents=True)
            actual.write_bytes((directory / 'workflow.yml').read_bytes())
            runtime = types.SimpleNamespace(admission=Mock())
            fake_sys = types.SimpleNamespace(platform='win32', argv=['qualify_windows.py', '--admit', str(Path(tmp) / 'output')],
                                             version=sys.version, executable=sys.executable)
            for mode in ('prepared', 'workflow'):
                changed = dict(request)
                if mode == 'prepared':
                    changed.update(status='PREPARED_NOT_OPEN', launch_authorized=False)
                else:
                    actual.write_bytes(actual.read_bytes() + b'tamper')
                (directory / 'request.json').write_text(json.dumps(changed))
                with self.subTest(mode=mode), patch.object(q, '__file__', str(directory / 'qualify_windows.py')), \
                        patch.object(q, 'os', types.SimpleNamespace(name='nt')), patch.object(q, 'sys', fake_sys), \
                        patch.dict(sys.modules, {'windows_runtime': runtime}), self.assertRaises(RuntimeError):
                    q.main()
                runtime.admission.assert_not_called()

    def test_source_hash_is_sensitive_and_rejects_path_escape(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / 'go.mod').write_bytes(b'baseline')
            before = q.file_manifest(root, ['go.mod'])
            (root / 'go.mod').write_bytes(b'changed')
            self.assertNotEqual(before, q.file_manifest(root, ['go.mod']))
            for names in (['absent'], ['../escape'], ['/absolute'], ['go.mod', 'go.mod']):
                with self.subTest(names=names), self.assertRaises(RuntimeError):
                    q.file_manifest(root, names)
            (root / 'link').symlink_to(root / 'go.mod')
            with self.assertRaises(RuntimeError):
                q.file_manifest(root, ['link'])

    def test_native_goenv_rejects_cross_target_compiler_module_and_stamp_changes(self):
        source, sdk = Path('/synthetic/source'), Path('/synthetic/sdk')
        binding = goenv(source, sdk)
        self.assertEqual(q.validate_goenv(binding, source), sdk)
        for key, value in [('GOMOD', '/other/go.mod'), ('GOOS', 'linux'), ('GOHOSTOS', 'linux'),
                           ('GOARCH', 'arm64'), ('GOHOSTARCH', 'arm64'), ('CGO_ENABLED', '1'),
                           ('GOVERSION', 'go1.26.11'), ('GOTOOLCHAIN', 'auto'), ('GOWORK', '/other/go.work'),
                           ('GOFLAGS', '-buildvcs=false -mod=mod -p=2'), ('GOTOOLDIR', '/other/compiler')]:
            with self.subTest(key=key), self.assertRaises(RuntimeError):
                q.validate_goenv({**binding, key: value}, source)

    def test_go_list_rejects_wrong_module_paths_compiler_tags_and_missing_tests(self):
        source = Path('/synthetic/source')
        binding = package(source)
        q.validate_go_list(binding, source)
        mutations = []
        for key, value in [('ImportPath', 'other'), ('Dir', '/other'), ('Name', 'other'),
                           ('Incomplete', True), ('Error', {'Err': 'compile'})]:
            mutations.append({**binding, key: value})
        for key, value in [('Path', 'other'), ('Dir', '/other'), ('GoMod', '/other/go.mod'),
                           ('Main', False), ('GoVersion', '1.26.11'), ('Replace', {'Dir': '/other'})]:
            mutations.append({**binding, 'Module': {**binding['Module'], key: value}})
        for key in ('GoFiles', 'TestGoFiles', 'IgnoredGoFiles'):
            for name in binding[key]:
                mutations.append({**binding, key: [n for n in binding[key] if n != name]})
        mutations += [{**binding, 'GoFiles': binding['GoFiles'] + ['lock_unix.go']},
                      {**binding, 'GoFiles': binding['GoFiles'] + ['lock_other.go']},
                      {**binding, 'GoFiles': binding['GoFiles'] + ['fileident_link_other.go']},
                      {**binding, 'TestGoFiles': binding['TestGoFiles'] + ['lock_symlink_unix_test.go']},
                      {**binding, 'GoFiles': binding['GoFiles'] + ['fileident_link_unknown.go']},
                      {**binding, 'TestGoFiles': binding['TestGoFiles'] + ['zz_singlelink_unknown_test.go']}]
        for i, changed in enumerate(mutations):
            with self.subTest(i=i), self.assertRaises(RuntimeError):
                q.validate_go_list(changed, source)

    def test_workflow_preserves_both_lf_checkout_and_serial_normal_selection(self):
        workflow = (ROOT / 'workflow.yml').read_text()
        self.assertEqual(workflow.count('GIT_CONFIG_KEY_0: core.autocrlf'), 2)
        self.assertEqual(workflow.count("GIT_CONFIG_VALUE_0: 'false'"), 2)
        self.assertIn('runs-on: windows-2022', workflow)
        self.assertIn("github.event.head_commit.message == '" + q.MESSAGE + "'", workflow)
        self.assertIn('ref: ' + q.HEAD, workflow)
        self.assertLess(workflow.index(' --admit '), workflow.index('actions/setup-go@'))
        self.assertNotIn('cancel-in-progress: true', workflow)


class MockNativeController(unittest.TestCase):
    def execute(self, formatting='', fail_list=False):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        base = Path(tmp.name)
        directory = base / 'tools' / q.PREFIX
        make_inputs(directory)
        actual = directory.parents[2] / q.WORKFLOW
        actual.parent.mkdir(parents=True)
        actual.write_bytes((directory / 'workflow.yml').read_bytes())
        source, sdk, output = base / 'source', base / 'sdk', base / 'output'
        (source / '.git').mkdir(parents=True)
        (source / 'cmd/circula').mkdir(parents=True)
        paths = ['go.mod'] + ['cmd/circula/' + n for n in q.MODIFIED]
        paths += ['fixture-%04d' % n for n in range(2703 - len(paths))]
        for path in paths:
            (source / path).write_bytes(b'synthetic baseline')
        spec = json.loads((directory / 'candidate.json').read_text())
        spec['preimages'] = {name: q.digest(source / 'cmd/circula' / name) for name in q.MODIFIED}
        (directory / 'candidate.json').write_text(json.dumps(spec))
        request = prepared_request(directory)
        request.update(status='OPEN', launch_authorized=True)
        (directory / 'request.json').write_text(json.dumps(request))
        for name in q.SDK_PATHS:
            p = sdk / name
            p.parent.mkdir(parents=True, exist_ok=True)
            p.write_bytes(b'synthetic SDK')
        calls = []
        state = {'candidate': False}
        receipt_template = {'ok': True, 'exit': 0, 'job_assigned': True,
                            'job_empty_confirmed': True, 'cleanup_errors': [], 'stderr': {'bytes': 0}}

        def run(argv, cwd, env, target, timeout):
            calls.append(list(argv))
            self.assertEqual(cwd, str(source))
            self.assertEqual(env['GOMOD'], str(source / 'go.mod'))
            self.assertEqual(env['GIT_DIR'], str(source / '.git'))
            self.assertEqual(env['GIT_WORK_TREE'], str(source))
            self.assertEqual(env['GIT_INDEX_FILE'], str(source / '.git/index'))
            self.assertEqual(env['GOFLAGS'], q.GOFLAGS)
            self.assertEqual(env['CGO_ENABLED'], '0')
            self.assertNotIn('SECRET', env)
            self.assertLessEqual(timeout, 900)
            text = ''
            name = Path(argv[0]).name
            if name == 'git':
                args = argv[1:]
                if args == ['rev-parse', 'HEAD']:
                    text = 'candidate-local' if state['candidate'] else q.HEAD
                elif args == ['rev-parse', 'HEAD^{tree}']:
                    text = q.CANDIDATE if state['candidate'] else q.TREE
                elif args == ['write-tree']:
                    text = q.CANDIDATE
                elif args == ['ls-files', '-z']:
                    current = paths + (['cmd/circula/' + n for n in q.ADDED.values()] if state['candidate'] else [])
                    text = '\0'.join(current) + '\0'
                elif args[0] == 'commit':
                    state['candidate'] = True
                elif args[0] == 'rev-list':
                    text = 'candidate-local ' + q.HEAD
            elif name in ('go', 'go.exe'):
                if argv[1] == 'version':
                    text = 'go version go1.26.12 windows/amd64'
                elif argv[1] == 'env':
                    text = json.dumps(goenv(source, sdk))
                elif argv[1] == 'list':
                    p = package(source)
                    if fail_list:
                        p['TestGoFiles'].remove(fail_list if isinstance(fail_list, str) else 'zz_retention_remove_errors_test.go')
                    text = json.dumps(p)
                elif argv[1:3] == ['test', '-json']:
                    text = '\n'.join(json.dumps(e) for e in stream())
            elif name == 'gofmt.exe':
                text = formatting
            target.mkdir()
            (target / 'stdout.raw').write_text(text)
            (target / 'stderr.raw').write_bytes(b'')
            return {**receipt_template, 'argv': argv, 'stdout': {'file': 'stdout.raw'}}

        runtime = types.SimpleNamespace(admission=lambda path: {'disk': 10**10, 'memory': 10**10}, run=run)
        controls = types.SimpleNamespace(controls=lambda *args: {n: {} for n in ('positive', 'descendant', 'timeout', 'output')})
        fake_sys = types.SimpleNamespace(platform='win32', argv=['qualify_windows.py', str(source), str(directory), str(output)],
                                         version=sys.version, executable=sys.executable)
        with patch.object(q, '__file__', str(directory / 'qualify_windows.py')), \
                patch.object(q.platform, 'platform', return_value='synthetic-Windows-host'), \
                patch.object(q, 'os', types.SimpleNamespace(name='nt', environ={'PATH': 'synthetic', 'SECRET': 'not inherited'})), \
                patch.object(q, 'sys', fake_sys), patch.object(q.shutil, 'which', side_effect=lambda name, path: str(sdk / ('bin/' + name + '.exe'))), \
                patch.dict(sys.modules, {'windows_runtime': runtime, 'native_controls': controls}):
            error = None
            try:
                q.main()
            except RuntimeError as exc:
                error = exc
        return calls, output, error

    def test_complete_orchestration_uses_serial_sqlite_compile_then_exact_normal_json(self):
        calls, output, error = self.execute()
        self.assertIsNone(error)
        result = json.loads((output / 'result.json').read_text())
        self.assertEqual(result['summary']['pass_test_identities'], 67)
        self.assertEqual(result['summary']['terminal_events'], 69)
        self.assertEqual(len(list((output / 'inputs').glob('*.go'))), 22)
        self.assertEqual(len(list((output / 'preimages').iterdir())), 11)
        self.assertEqual(result['python'], sys.version)
        build = next(i for i, a in enumerate(calls) if a[1:3] == ['build', '-p=1'])
        listing = next(i for i, a in enumerate(calls) if a[1] == 'list')
        compile_index = next(i for i, a in enumerate(calls) if a[1:3] == ['test', '-c'])
        tests = [i for i, a in enumerate(calls) if a[1:3] == ['test', '-json']]
        self.assertEqual(len(tests), 1)
        self.assertLess(build, listing)
        self.assertLess(listing, compile_index)
        self.assertLess(compile_index, tests[0])
        self.assertTrue(all('-race' not in a for a in calls))
        self.assertTrue(all('-w' not in a for a in calls if Path(a[0]).name == 'gofmt.exe'))
        self.assertTrue((output / 'candidate-after-sdk.json').is_file())
        self.assertTrue((output / 'candidate-final-sdk.json').is_file())

    def test_readonly_gofmt_failure_prevents_candidate_and_go_build(self):
        calls, output, error = self.execute(formatting='bad.go\n')
        self.assertIn('not gofmt clean', str(error))
        self.assertEqual(sum(Path(a[0]).name == 'gofmt.exe' for a in calls), 2)
        self.assertFalse(any(a[1] in ('add', 'commit', 'build', 'test') for a in calls))
        self.assertFalse((output / 'result.json').exists())

    def test_go_list_missing_retention_link_test_prevents_compile_and_selected_execution(self):
        calls, output, error = self.execute(fail_list='zz_retention_windows_links_test.go')
        self.assertIn('GoList build-tag/test binding', str(error))
        self.assertFalse(any(a[1] == 'test' for a in calls))
        self.assertTrue((output / 'candidate-after-sdk.json').is_file())
        self.assertFalse((output / 'result.json').exists())

    def test_go_list_missing_removal_test_prevents_compile_and_selected_execution(self):
        calls, output, error = self.execute(fail_list=True)
        self.assertIn('GoList build-tag/test binding', str(error))
        self.assertFalse(any(a[1] == 'test' for a in calls))
        self.assertTrue((output / 'candidate-after-sdk.json').is_file())
        self.assertFalse((output / 'result.json').exists())


if __name__ == '__main__':
    unittest.main()
