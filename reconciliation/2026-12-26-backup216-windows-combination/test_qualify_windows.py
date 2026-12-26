import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import qualify_windows as q


class Gates(unittest.TestCase):
    def test_non_windows_refuses_before_runtime_import(self):
        with patch.object(q.os, 'name', 'posix'), self.assertRaisesRegex(RuntimeError, 'native Windows'):
            q.main()

    def test_input_binding_positive_and_mutations(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            names = ('qualify_windows.py', 'windows_runtime.py', 'windows_results.py',
                     'windows-profile.json', 'candidate.json', 'workflow.yml', 'native_controls.py', 'zz_probe_windows_controls_test.go')
            for n in names:
                (root / n).write_bytes(b'fixture')
            request = {'status': 'OPEN', 'launch_authorized': True, 'source': q.HEAD,
                       'candidate_tree': q.CANDIDATE,
                       'input_sha256': {n: hashlib.sha256(b'fixture').hexdigest() for n in names}}
            def save(r):
                (root / 'request.json').write_text(json.dumps(r))
            save(request)
            self.assertEqual(q.input_gate(root), request)
            for key, value in [('status', 'CLOSED'), ('launch_authorized', False),
                               ('source', 'wrong'), ('candidate_tree', 'wrong'), ('input_sha256', {})]:
                with self.subTest(key=key):
                    save({**request, key: value})
                    with self.assertRaises(RuntimeError):
                        q.input_gate(root)
            save(request)
            (root / names[0]).write_bytes(b'tampered')
            with self.assertRaisesRegex(RuntimeError, 'input binding failed'):
                q.input_gate(root)

    def test_source_hash_is_sensitive(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / 'go.mod').write_bytes(b'baseline')
            before = q.file_manifest(root, ['go.mod'])
            (root / 'go.mod').write_bytes(b'changed')
            self.assertNotEqual(before, q.file_manifest(root, ['go.mod']))
            with self.assertRaises(RuntimeError):
                q.file_manifest(root, ['absent'])


if __name__ == '__main__':
    unittest.main()
