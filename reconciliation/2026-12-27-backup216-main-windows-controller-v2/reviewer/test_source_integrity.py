"""Independent passive source-map tests; no Git, Go or native execution."""
import hashlib
import json
import os
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[2]
INPUTS = Path(os.environ['CIRCULA_REVIEW_INPUTS'])


def git_object(kind, raw):
    return hashlib.sha1(kind.encode() + b' ' + str(len(raw)).encode() + b'\0' + raw).hexdigest()


def tree_oid(entries):
    """Rebuild ordinary Git tree bytes directly from retained leaf metadata."""
    directory = {}
    for name, entry in entries.items():
        parts = name.split('/')
        if not name or any(p in ('', '.', '..') for p in parts):
            raise ValueError('unsafe tree path')
        branch = directory
        for part in parts[:-1]:
            child = branch.setdefault(part, {})
            if not isinstance(child, dict):
                raise ValueError('tree/file collision')
            branch = child
        if parts[-1] in branch:
            raise ValueError('duplicate tree leaf')
        branch[parts[-1]] = (entry['mode'], entry['sha'])

    def visit(branch):
        children = []
        for name, value in branch.items():
            is_tree = isinstance(value, dict)
            mode, oid = ('40000', visit(value)) if is_tree else value
            children.append((name.encode() + (b'/' if is_tree else b''),
                             mode.encode() + b' ' + name.encode() + b'\0' + bytes.fromhex(oid)))
        return git_object('tree', b''.join(raw for _, raw in sorted(children)))
    return visit(directory)


class SourceIntegrity(unittest.TestCase):
    def setUp(self):
        self.main = {e['path']: {k: e[k] for k in ('mode', 'type', 'sha')}
                     for e in json.loads((INPUTS / 'main-tree.json').read_text())['tree']
                     if e['type'] != 'tree'}
        self.delta = [e for e in json.loads((INPUTS / 'path-matrix.json').read_text())
                      if e['candidate'] != e['base'] and e['path'] != 'docs/TRACEABILITY.md']

    def test_full_main_and_payload_union(self):
        self.assertEqual(len(self.main), 2711)
        self.assertEqual(tree_oid(self.main), '4257381893b828d1a0e14989bb2c81bd3ca9cfcd')
        self.assertEqual(len(self.delta), 33)
        self.assertEqual(sum(e['main'] is not None for e in self.delta), 15)
        self.assertEqual(sum(e['path'].endswith('.go') for e in self.delta), 32)
        combined = dict(self.main)
        for entry in self.delta:
            name = entry['path']
            self.assertEqual(entry['base'], entry['main'])
            raw = (INPUTS / 'payloads' / name).read_bytes()
            self.assertEqual(git_object('blob', raw), entry['candidate']['sha'])
            if entry['main']:
                self.assertEqual(self.main[name], entry['main'])
                self.assertEqual(git_object('blob', (INPUTS / 'preimages' / name).read_bytes()), entry['main']['sha'])
            else:
                self.assertNotIn(name, self.main)
            combined[name] = entry['candidate']
        self.assertEqual(len(combined), 2729)
        self.assertEqual(tree_oid(combined), '479486432b510561974c956a48d0ef79783bdd3a')

    def test_exact_trace_and_main_only_preservation(self):
        combined = dict(self.main)
        combined.update({e['path']: e['candidate'] for e in self.delta})
        names = json.loads((INPUTS / 'union-proof.json').read_text())['main_only_changed']
        self.assertEqual(len(names), 28)
        self.assertEqual(len(set(names)), 28)
        self.assertFalse(set(names) & {e['path'] for e in self.delta})
        for name in names:
            self.assertEqual(combined[name], self.main[name])
        trace = (INPUTS / 'generated-TRACEABILITY.md').read_bytes()
        self.assertEqual(len(trace), 332920)
        self.assertEqual(hashlib.sha256(trace).hexdigest(), '24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67')
        self.assertEqual(git_object('blob', trace), 'b872e5389370c9fd0cea825001d33e776f6e5b35')
        combined['docs/TRACEABILITY.md'] = dict(combined['docs/TRACEABILITY.md'], sha=git_object('blob', trace))
        self.assertEqual(tree_oid(combined), '711dadb7c09af8cb98a7990173c243b922cebc7c')

    def test_writer_copies_match_retained_source_bytes(self):
        writer = Path(os.environ['CIRCULA_REVIEW_WRITER'])
        names = ['main-tree.json', 'path-matrix.json', 'union-proof.json', 'generated-TRACEABILITY.md']
        names += [str(p.relative_to(INPUTS)) for folder in ('payloads', 'preimages')
                  for p in (INPUTS / folder).rglob('*') if p.is_file()]
        for name in names:
            with self.subTest(path=name):
                self.assertEqual((writer / name).read_bytes(), (INPUTS / name).read_bytes())

