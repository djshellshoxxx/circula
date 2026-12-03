"""Compose only already-reviewed test patches into a guarded private index."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

MAIN = '15733e653554c9d189a1055d4699c44a05ab1b01'
BASE_TREE = 'b0ab3d2a7c74dd771083ae2f57dffbf47e959028'
PATCHES = (
    ('repair.patch', '04d227e90ca224047e80465fa55544ff15eacb061f0785c57e998c7c879915f5'),
    ('response-guards-only.patch', '90b4ed1e9861b3c4f83a4f093a8747de79b90e01da1d40d1bb4132ea415f3377'),
)
OLD = {
    'e2e/tests/csp-sweep.spec.js': 'e56a8e153b462b83fad47767703d5f78f579336d',
    'e2e/tests/session-extend-csp.spec.js': 'a73f358ba99a6e95b6c6cca8e250af05e1109b6b',
}
NEW = {
    'e2e/tests/csp-sweep.spec.js': '3cc9bf26f76330d052a88f592356a5879b6589c6',
    'e2e/tests/session-extend-csp.spec.js': '954c4f3633d074c90ff73aaeb7c37a4ebb216243',
}
WINDOWS_PATH = 'cmd/circula/password_denylist_test.go'
WINDOWS_BEFORE = '92b23505edc8a32fcbf7909e94d28776f1a2cd8f2e28d6a15805abe07288679a'
WINDOWS_AFTER = 'b87a5a18c65e41cae1e3e0d8a20c023f9d7d968f918e7db823876cafd5d50cc5'


def compose(source, patch_dir, proof):
    source, patch_dir, proof = map(lambda p: Path(p).resolve(), (source, patch_dir, proof))
    env = dict(os.environ)
    for name in ('GIT_DIR', 'GIT_WORK_TREE', 'GIT_INDEX_FILE', 'GIT_COMMON_DIR'):
        env.pop(name, None)
    def git(*args):
        return subprocess.check_output(['git', '-C', str(source), *args], env=env)
    def sha(data):
        return hashlib.sha256(data).hexdigest()
    assert git('rev-parse', 'HEAD').decode().strip() == MAIN
    assert git('rev-parse', 'HEAD^{tree}').decode().strip() == BASE_TREE
    assert not git('status', '--porcelain'), 'source must start clean'
    for path, blob in OLD.items():
        assert git('rev-parse', f'HEAD:{path}').decode().strip() == blob
    assert sha(git('show', f'HEAD:{WINDOWS_PATH}')) == WINDOWS_BEFORE
    with tempfile.TemporaryDirectory(prefix='circula-private-index-') as tmp:
        env['GIT_INDEX_FILE'] = str(Path(tmp) / 'index')
        git('read-tree', MAIN)
        for name, digest in PATCHES:
            data = (patch_dir / name).read_bytes()
            assert sha(data) == digest, name
            git('apply', '--cached', '--check', str(patch_dir / name))
            git('apply', '--cached', str(patch_dir / name))
        changes = git('diff', '--cached', '--name-only', MAIN).decode().splitlines()
        assert sorted(changes) == sorted([WINDOWS_PATH, *NEW])
        git('diff', '--cached', '--check')
        tree = git('write-tree').decode().strip()
        records = {}
        for path in changes:
            entry = git('ls-files', '--stage', '--', path).decode().strip()
            mode, blob, rest = entry.split(maxsplit=2)
            assert mode == '100644' and rest == f'0\t{path}'
            data = git('cat-file', 'blob', blob)
            if path == WINDOWS_PATH:
                assert sha(data) == WINDOWS_AFTER
            else:
                assert blob == NEW[path]
            records[path] = {'mode': mode, 'blob': blob, 'bytes': len(data), 'sha256': sha(data)}
            (source / path).write_bytes(data)
        # Restore the private index to prove both patches reverse to the original tree.
        for name, _ in reversed(PATCHES):
            git('apply', '--cached', '--reverse', '--check', str(patch_dir / name))
            git('apply', '--cached', '--reverse', str(patch_dir / name))
        assert git('write-tree').decode().strip() == BASE_TREE
    env.pop('GIT_INDEX_FILE')
    assert sorted(git('diff', '--name-only').decode().splitlines()) == sorted([WINDOWS_PATH, *NEW])
    proof.parent.mkdir(parents=True, exist_ok=True)
    proof.write_text(json.dumps({'main': MAIN, 'base_tree': BASE_TREE, 'prepared_tree': tree,
                                'changes': records, 'strict_reverse_restored_base': True,
                                'patches': dict(PATCHES)}, indent=2) + '\n')
    print(json.dumps({'prepared_tree': tree, 'changed_paths': changes}))


if __name__ == '__main__':
    compose(*sys.argv[1:])
