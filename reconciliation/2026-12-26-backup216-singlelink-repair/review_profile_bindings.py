"""Independent synthetic controller input and toolchain contract controls."""
import copy
import importlib.util
import json
from pathlib import Path
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent / 'native-profile'
sys.path.insert(0, str(ROOT))
spec = importlib.util.spec_from_file_location('reviewed_qualify_windows', ROOT / 'qualify_windows.py')
q = importlib.util.module_from_spec(spec)
spec.loader.exec_module(q)


class IndependentBindingsReview(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.source = Path(self.tmp.name) / 'source'
        self.source.mkdir()
        self.sdk = Path(self.tmp.name) / 'sdk'
        self.sdk.mkdir()

    def package(self):
        return {'ImportPath': 'github.com/djshellshoxxx/circula/cmd/circula', 'Name': 'main',
                'Dir': str(self.source / 'cmd/circula'),
                'Module': {'Path': 'github.com/djshellshoxxx/circula', 'Main': True,
                           'Dir': str(self.source), 'GoMod': str(self.source / 'go.mod'),
                           'GoVersion': '1.26.12'},
                'GoFiles': ['backup_verify.go', 'backup_retention.go', 'serve.go', 'lock_windows.go',
                            'backupcrypt.go', 'fileident_other.go', 'fileident_link_windows.go'],
                'TestGoFiles': ['backup_retention_test.go', 'backup_test.go', 'backup_rollback_test.go',
                               'zz_backup216_safety_regression_test.go', 'zz_retention_current_keeper_test.go',
                               'zz_retention_remove_errors_test.go', 'zz_probe_windows_controls_test.go',
                               'backup_path_hardening_test.go', 'zz_singlelink_windows_test.go'],
                'IgnoredGoFiles': ['lock_unix.go', 'lock_other.go', 'fileident_link_other.go',
                                   'lock_symlink_unix_test.go']}

    def goenv(self):
        return {'GOMOD': str(self.source / 'go.mod'), 'GOROOT': str(self.sdk), 'GOOS': 'windows',
                'GOHOSTOS': 'windows', 'GOARCH': 'amd64', 'GOHOSTARCH': 'amd64', 'CGO_ENABLED': '0',
                'GOVERSION': 'go1.26.12', 'GOTOOLCHAIN': 'local',
                'GOFLAGS': '-buildvcs=true -mod=readonly -p=2', 'GOWORK': 'off',
                'GOTOOLDIR': str(self.sdk / 'pkg/tool/windows_amd64')}

    def test_native_go_list_contract(self):
        valid = self.package()
        q.validate_go_list(valid, self.source)
        variants = []
        for key, value in [('ImportPath', 'other/package'), ('Dir', str(self.source)), ('Name', 'other'),
                           ('Error', {'Err': 'not compiled'}), ('Incomplete', True)]:
            p = copy.deepcopy(valid)
            p[key] = value
            variants.append((key, p))
        for key, value in [('Path', 'other/module'), ('Dir', str(self.sdk)),
                           ('GoMod', str(self.sdk / 'go.mod')), ('GoVersion', '1.26.11'),
                           ('Main', False), ('Replace', {'Path': '../other'})]:
            p = copy.deepcopy(valid)
            p['Module'][key] = value
            variants.append(('Module.' + key, p))
        for field in ['GoFiles', 'TestGoFiles', 'IgnoredGoFiles']:
            for name in valid[field]:
                p = copy.deepcopy(valid)
                p[field].remove(name)
                variants.append(('missing ' + name, p))
        for field in ['GoFiles', 'TestGoFiles']:
            p = copy.deepcopy(valid)
            p[field].append(p[field][0])
            variants.append(('duplicate ' + field, p))
        p = copy.deepcopy(valid)
        p['GoFiles'].append('lock_unix.go')
        variants.append(('Unix lock compiled', p))
        p = copy.deepcopy(valid)
        p['TestGoFiles'].append('lock_symlink_unix_test.go')
        variants.append(('Unix test compiled', p))
        for label, package in variants:
            with self.subTest(label=label), self.assertRaises(RuntimeError):
                q.validate_go_list(package, self.source)

    def test_sdk_module_host_and_stamping_contract(self):
        valid = self.goenv()
        self.assertEqual(q.validate_goenv(valid, self.source), self.sdk)
        mutations = {'GOMOD': str(self.sdk / 'go.mod'), 'GOOS': 'linux', 'GOHOSTOS': 'linux',
                     'GOARCH': 'arm64', 'GOHOSTARCH': 'arm64', 'CGO_ENABLED': '1',
                     'GOVERSION': 'go1.26.11', 'GOTOOLCHAIN': 'auto', 'GOFLAGS': '-buildvcs=false',
                     'GOWORK': str(self.sdk / 'go.work'), 'GOTOOLDIR': str(self.sdk / 'bin')}
        for key, value in mutations.items():
            with self.subTest(key=key), self.assertRaises(RuntimeError):
                q.validate_goenv({**valid, key: value}, self.source)

    def test_prepared_request_refuses_execution(self):
        request = json.loads((ROOT / 'request.json').read_text())
        self.assertEqual(request['status'], 'PREPARED_NOT_OPEN')
        self.assertIs(request['launch_authorized'], False)
        with self.assertRaisesRegex(RuntimeError, 'profile not open'):
            q.input_gate(ROOT)

    def test_complete_input_binding_and_tamper_refusal(self):
        target = Path(self.tmp.name) / 'profile'
        target.mkdir()
        request = json.loads((ROOT / 'request.json').read_text())
        for name in request['input_sha256']:
            (target / name).write_bytes((ROOT / name).read_bytes())
        request.update(status='OPEN', launch_authorized=True)
        (target / 'request.json').write_text(json.dumps(request))
        q.input_gate(target)
        name = 'zz_singlelink_windows_test.go'
        original = (target / name).read_bytes()
        (target / name).write_bytes(original + b'\n')
        with self.assertRaisesRegex(RuntimeError, 'input binding failed'):
            q.input_gate(target)
        (target / name).write_bytes(original)
        request['input_sha256'].pop(name)
        (target / 'request.json').write_text(json.dumps(request))
        with self.assertRaisesRegex(RuntimeError, 'incomplete input pin set'):
            q.input_gate(target)


if __name__ == '__main__':
    unittest.main(verbosity=2)
