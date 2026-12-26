"""Bind one additive test to COMPLETE11 with an isolated native Git index.

This proves patch/tree content only, never Go syntax or runtime correctness.
"""
import hashlib
import json
import os
from pathlib import Path
import subprocess

BASE = 'a46db0f93863a2ce9fbd6239d4698453a22f21bf'


def prove(root, gitdir):
    root, gitdir = Path(root).resolve(), Path(gitdir).resolve()
    source = root / 'zz_probe_windows_controls_test.go'
    destination = 'cmd/circula/' + source.name
    raw = source.read_bytes()
    if not raw.startswith(b'//go:build windows\n') or not raw.endswith(b'\n'):
        raise RuntimeError('unexpected test build constraint or final newline')
    text = raw.decode('utf-8')
    patch = ('diff --git a/' + destination + ' b/' + destination + '\n'
             'new file mode 100644\n--- /dev/null\n+++ b/' + destination + '\n'
             '@@ -0,0 +1,' + str(len(text.splitlines())) + ' @@\n' +
             ''.join('+' + line for line in text.splitlines(keepends=True)))
    patch_path = root / 'supplement.patch'
    patch_path.write_text(patch, encoding='utf-8', newline='\n')
    index = root / 'supplement.index'
    if index.exists():
        raise RuntimeError('owned proof index already exists; preserve before choosing a fresh index')
    env = dict(os.environ, GIT_INDEX_FILE=str(index))
    commands = []
    def run(args):
        p = subprocess.run(['git', '--git-dir=' + str(gitdir)] + args,
                           env=env, capture_output=True, text=True, check=False)
        commands.append({'argv': args, 'exit': p.returncode, 'stdout': p.stdout, 'stderr': p.stderr})
        if p.returncode:
            raise RuntimeError('native Git proof command failed: ' + repr(commands[-1]))
        return p.stdout.strip()
    run(['read-tree', BASE])
    run(['apply', '--cached', '--check', str(patch_path)])
    run(['apply', '--cached', str(patch_path)])
    tree = run(['write-tree', '--missing-ok'])
    report = {'base_candidate_tree': BASE, 'supplement_tree': tree,
              'path': destination, 'source_sha256': hashlib.sha256(raw).hexdigest(),
              'source_bytes': len(raw), 'patch_bytes': patch_path.stat().st_size,
              'patch_sha256': hashlib.sha256(patch_path.read_bytes()).hexdigest(),
              'commands': commands, 'go_executed': False,
              'bounds': 'four native Git index commands bind one additive source file; missing unchanged blobs permitted, not a full checkout/original commit ancestry or Go formatting/compilation/native acceptance'}
    (root / 'candidate.json').write_text(json.dumps(report, indent=2) + '\n', encoding='utf-8')
    return report


if __name__ == '__main__':
    import sys
    print(json.dumps(prove(sys.argv[1], sys.argv[2]), indent=2))
