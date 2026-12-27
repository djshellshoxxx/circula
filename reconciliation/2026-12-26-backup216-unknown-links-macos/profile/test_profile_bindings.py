"""Source-bound macOS profile controls; all process/capacity operations are mocked."""
import copy
import json
import subprocess
from pathlib import Path
import tempfile
import unittest
from unittest import mock

from test_controller import m, events, validate, ROOT, VM


def inputs(base):
    folder = base / 'receipt' / m.PREFIX
    folder.mkdir(parents=True)
    for name in m.REQUIRED_INPUTS:
        (folder / name).write_bytes((ROOT / name).read_bytes())
    request = json.loads((folder / 'request.json').read_text())
    request.update(status='OPEN', launch_authorized=True)
    (folder / 'request.json').write_text(json.dumps(request))
    actual = base / 'receipt' / m.WORKFLOW_PATH
    actual.parent.mkdir(parents=True)
    actual.write_bytes((ROOT / 'workflow.yml').read_bytes())
    return folder, actual, request


def package(source):
    return {'ImportPath': m.PACKAGE, 'Dir': str(source / 'cmd/circula'),
        'GoFiles': ['lock_unix.go', 'backupcrypt.go', 'fileident_unix.go', 'fileident_link_other.go'],
        'TestGoFiles': ['lock_symlink_unix_test.go', 'backup_path_hardening_test.go',
            'backup_retention_test.go', 'backup_test.go', 'backup_rollback_test.go',
            'zz_backup216_safety_regression_test.go', 'zz_retention_current_keeper_test.go',
            'zz_retention_remove_errors_test.go', 'zz_singlelink_supported_test.go'],
        'IgnoredGoFiles': ['lock_windows.go', 'lock_other.go', 'fileident_other.go',
            'fileident_link_windows.go', 'zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go', 'zz_retention_windows_links_test.go', 'fileident_link_unknown.go', 'zz_singlelink_unknown_test.go']}


class ProfileBindings(unittest.TestCase):
    def test_native_go_list_requires_unix_helper_positive_test_and_windows_exclusions(self):
        source = Path('/synthetic/source')
        binding = package(source)
        with mock.patch.object(m, 'SOURCE', source):
            m.validate_go_list(binding)
            changes = [{**binding, 'ImportPath': 'other'}, {**binding, 'Dir': '/other'}]
            for key in ['GoFiles', 'TestGoFiles', 'IgnoredGoFiles']:
                for name in binding[key]:
                    changes.append({**binding, key: [n for n in binding[key] if n != name]})
            for name in ['lock_windows.go', 'lock_other.go', 'fileident_other.go', 'fileident_link_windows.go', 'fileident_link_unknown.go']:
                changes.append({**binding, 'GoFiles': binding['GoFiles'] + [name]})
            for name in ['zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go', 'zz_retention_windows_links_test.go', 'zz_singlelink_unknown_test.go']:
                changes.append({**binding, 'TestGoFiles': binding['TestGoFiles'] + [name]})
            for key in ['GoFiles', 'TestGoFiles']:
                changes.append({**binding, key: binding[key] + [binding[key][0]]})
            for index, changed in enumerate(changes):
                with self.subTest(index=index), self.assertRaisesRegex(RuntimeError, 'source/build-tag/test'):
                    m.validate_go_list(changed)

    def test_pre_sdk_admission_binds_nested_actual_workflow_path_and_positive_inputs(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
            base = Path(tmp)
            folder, actual, _ = inputs(base)
            with mock.patch.object(m.sys, 'platform', 'darwin'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), \
                    mock.patch.object(m, 'sample_capacity', return_value={'disk': 2 << 30, 'memory': 8 << 30}) as capacity, \
                    mock.patch.object(m.subprocess, 'Popen') as child, mock.patch.object(m.subprocess, 'run') as run:
                m.workflow_admission(folder, base / 'positive', actual)
                capacity.assert_called_once()
                child.assert_not_called()
                run.assert_not_called()
                capacity.reset_mock()
                wrong = base / 'wrong-workflow.yml'
                wrong.write_bytes(actual.read_bytes())
                with self.assertRaisesRegex(RuntimeError, 'actual workflow'):
                    m.workflow_admission(folder, base / 'wrong-path', wrong)
                capacity.assert_not_called()

    def test_request_shape_and_source_mutations_refuse_before_capacity_or_process(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
            base = Path(tmp)
            folder, actual, original = inputs(base)
            changes = [('status', 'PREPARED_NOT_OPEN'), ('launch_authorized', False),
                ('head', '0' * 40), ('tree', '0' * 40), ('candidate_tree', '0' * 40),
                ('main_observed', '0' * 40), ('launch_message', 'old'), ('prefix', 'old'),
                ('workflow_path', 'old'), ('candidate_paths', []), ('modified_paths', []),
                ('added_paths', []), ('selected_tests', original['selected_tests'][:-1]),
                ('required_subtests', []), ('test_scope', 'old'), ('test_fixture_scope', 'other'),
                ('actual_go_required', 'go1.26.11 darwin/amd64'), ('race', False),
                ('cgo_enabled', '0'), ('baseline_tracked_files', 2702), ('candidate_tracked_files', 2706),
                ('test_sha256', '0' * 64), ('forbidden_output_markers', [])]
            changes += [(filename.removesuffix('.go') + '_preimage_sha256', 'invalid')
                        for _, filename, _ in m.PAYLOADS[:11]]
            with mock.patch.object(m.sys, 'platform', 'darwin'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), \
                    mock.patch.object(m, 'sample_capacity') as capacity, \
                    mock.patch.object(m.subprocess, 'Popen') as child, mock.patch.object(m.subprocess, 'run') as run:
                for index, (key, value) in enumerate(changes):
                    (folder / 'request.json').write_text(json.dumps({**original, key: value}))
                    with self.subTest(key=key), self.assertRaises(RuntimeError):
                        m.workflow_admission(folder, base / ('change-%02d' % index), actual)
                    capacity.assert_not_called()
                    child.assert_not_called()
                    run.assert_not_called()

    def test_all_twenty_six_input_pin_mutations_refuse_before_capacity_or_process(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
            base = Path(tmp)
            folder, actual, _ = inputs(base)
            self.assertEqual(len(m.INPUT_PINS), 26)
            with mock.patch.object(m.sys, 'platform', 'darwin'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), \
                    mock.patch.object(m, 'sample_capacity') as capacity, \
                    mock.patch.object(m.subprocess, 'Popen') as child, mock.patch.object(m.subprocess, 'run') as run:
                for index, (name, _) in enumerate(m.INPUT_PINS):
                    original = (folder / name).read_bytes()
                    (folder / name).write_bytes(original + b'tamper')
                    with self.subTest(name=name), self.assertRaises(RuntimeError):
                        m.workflow_admission(folder, base / ('pin-%02d' % index), actual)
                    (folder / name).write_bytes(original)
                    capacity.assert_not_called()
                    child.assert_not_called()
                    run.assert_not_called()

    def test_explicit_compile_failure_stops_before_postcompile_binding(self):
        source = Path('/synthetic/source')
        output = Path('/synthetic/evidence')
        with mock.patch.object(m, 'OUT', output), mock.patch.object(m, 'run', side_effect=RuntimeError('compile failed')) as run, \
                mock.patch.object(m, 'source_binding') as binding, mock.patch.object(m, 'source_manifest') as manifest, \
                mock.patch.object(m, 'input_sdk_binding') as inputs:
            with self.assertRaisesRegex(RuntimeError, 'compile failed'):
                m.compile_candidate({}, {})
            run.assert_called_once_with('go', 'test', '-c', '-o', str(output / 'cache/qualified.test'), './cmd/circula')
            binding.assert_not_called(); manifest.assert_not_called(); inputs.assert_not_called()

    def test_explicit_compile_positive_requires_unchanged_source_and_sdk(self):
        with mock.patch.object(m, 'OUT', Path('/synthetic/evidence')), mock.patch.object(m, 'run') as run, \
                mock.patch.object(m, 'source_binding') as binding, mock.patch.object(m, 'source_manifest', return_value={'file': 'pin'}), \
                mock.patch.object(m, 'input_sdk_binding') as inputs:
            m.compile_candidate({}, {'file': 'pin'})
            self.assertEqual(run.call_count, 1); binding.assert_called_once_with({}, True); inputs.assert_called_once()
            with self.assertRaisesRegex(RuntimeError, 'compilation changed'):
                m.compile_candidate({}, {'file': 'other'})

    def test_compile_and_selected_command_accounting_is_exact(self):
        compile_command = ('go', 'test', '-c', '-o', '/private/qualified.test', './cmd/circula')
        normal = ('go', 'test', '-json', './cmd/circula')
        race = ('go', 'test', '-race', '-json', './cmd/circula')
        positive = [compile_command, normal, race]
        with mock.patch.object(m, 'RECEIPTS', [{'command': c} for c in positive]):
            m.validate_test_command_accounting()
        for commands in [positive[1:], positive[:2], positive + [compile_command], positive + [('go', 'test', './cmd/circula')],
                         [compile_command + ('-json',), normal, race], [compile_command, normal, normal],
                         [compile_command, race, race], [compile_command + ('-race',), normal, race]]:
            with self.subTest(commands=commands), mock.patch.object(m, 'RECEIPTS', [{'command': c} for c in commands]), self.assertRaises(RuntimeError):
                m.validate_test_command_accounting()

    def test_original_positive_root_is_required_and_skip_fail_remain_fatal(self):
        original = events()
        name = 'TestZeroFileRefusesReplacedName'
        variants = [[e for e in original if e.get('Test') != name]]
        for action in ['skip', 'fail']:
            changed = copy.deepcopy(original)
            next(e for e in changed if e.get('Test') == name and e['Action'] == 'pass')['Action'] = action
            variants.append(changed)
        for index, changed in enumerate(variants):
            with self.subTest(index=index), self.assertRaises(RuntimeError):
                validate(changed)
        passed = [e['Test'] for e in original if e['Action'] == 'pass' and e.get('Test')]
        self.assertEqual(sum('/' not in name for name in passed), 27)
        self.assertEqual(sum('/' in name for name in passed), 31)
        self.assertEqual(len(passed), 58)
        self.assertEqual(sum(e['Action'] in {'pass', 'skip', 'fail'} for e in original), 59)


if __name__ == '__main__':
    unittest.main()


class MacCapacityControls(unittest.TestCase):
    def test_exact_vm_stat_query_and_errors_remain_fail_closed(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
            base = Path(tmp)
            good = subprocess.CompletedProcess(['/usr/bin/vm_stat'], 0, VM, b'')
            with mock.patch.object(m.sys, 'platform', 'darwin'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), \
                    mock.patch.object(m.subprocess, 'run', return_value=good) as observation, \
                    mock.patch.object(m.shutil, 'disk_usage', return_value=type('Disk', (), {'free': 2 << 30})()), \
                    mock.patch.object(m.subprocess, 'Popen') as child:
                capacity = m.sample_capacity(base / 'positive')
                self.assertEqual(capacity['memory'], 2000000 * 4096)
                self.assertEqual(capacity['memory_metric'], 'free+inactive page-count heuristic; not MemAvailable, immediate availability, or reservation')
                observation.assert_called_once_with(('/usr/bin/vm_stat',), stdin=subprocess.DEVNULL,
                    stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                    env={'PATH': '/usr/bin:/bin', 'LANG': 'C', 'LC_ALL': 'C'}, timeout=2, check=False)
                child.assert_not_called()
            variants = [subprocess.CompletedProcess(['/usr/bin/vm_stat'], 1, VM, b''),
                subprocess.CompletedProcess(['/usr/bin/vm_stat'], 0, VM, b'error'),
                subprocess.CompletedProcess(['/usr/bin/vm_stat'], 0, b'x' * 65537, b'')]
            for index, result in enumerate(variants):
                with self.subTest(index=index), mock.patch.object(m.sys, 'platform', 'darwin'), \
                        mock.patch.object(m.platform, 'machine', return_value='x86_64'), \
                        mock.patch.object(m.subprocess, 'run', return_value=result), \
                        self.assertRaisesRegex(RuntimeError, 'vm_stat query failed'):
                    m.sample_capacity(base / ('failure-%d' % index))
            with mock.patch.object(m.sys, 'platform', 'darwin'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), \
                    mock.patch.object(m.subprocess, 'run', side_effect=OSError('synthetic vm_stat failure')), \
                    self.assertRaisesRegex(RuntimeError, 'vm_stat query failed'):
                m.sample_capacity(base / 'os-error')
            self.assertIn('OSError', json.loads((base / 'os-error/capacity-observations.jsonl').read_text())['error'])

    def test_native_macos_capacity_thresholds_reject_low_estimates_before_sdk(self):
        for disk, memory in [(2 << 30, (7 << 29) - 1), ((1 << 30) - 1, 8 << 30)]:
            with self.subTest(disk=disk, memory=memory), tempfile.TemporaryDirectory(dir=ROOT) as tmp:
                base = Path(tmp)
                folder, actual, _ = inputs(base)
                with mock.patch.object(m.sys, 'platform', 'darwin'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), \
                        mock.patch.object(m, 'sample_capacity', return_value={'disk': disk, 'memory': memory}), \
                        mock.patch.object(m.subprocess, 'Popen') as child, mock.patch.object(m.subprocess, 'run') as run:
                    with self.assertRaisesRegex(RuntimeError, r'free\+inactive page-count heuristic'):
                        m.workflow_admission(folder, base / 'output', actual)
                    child.assert_not_called()
                    run.assert_not_called()

    def test_wrong_arch_rejects_before_vm_stat_or_process_launch(self):
        with mock.patch.object(m.sys, 'platform', 'darwin'), mock.patch.object(m.platform, 'machine', return_value='arm64'), \
                mock.patch.object(m.subprocess, 'run') as observation, mock.patch.object(m.subprocess, 'Popen') as child:
            with self.assertRaisesRegex(RuntimeError, 'native macOS Intel'):
                m.sample_capacity(ROOT)
            observation.assert_not_called()
            child.assert_not_called()

