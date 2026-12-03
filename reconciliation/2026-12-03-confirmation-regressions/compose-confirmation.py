#!/usr/bin/env python3
"""Compose the exact frozen ten-path candidate into a clean immutable-main checkout.

No real index/HEAD or commit is changed. Object writes use a disposable object store.
Run only in the explicitly authorized fresh QA checkout, never the frozen checkout.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import stat
import subprocess
import tempfile

PIN = '15733e653554c9d189a1055d4699c44a05ab1b01'
MAIN = 'b0ab3d2a7c74dd771083ae2f57dffbf47e959028'
BASE = '0377c533f1db4accae936554ff439d76a0f77edb'
FINAL = 'ea9e4140380d13ebc1757984b7476627cd5a6990'
MANIFEST_SHA = '6f32d6a4203e03a5752ca9f7442c4f88a51448ad90309297b28956a180581e79'
PATCHES = [
    ('windows-repair.patch', 1493, '04d227e90ca224047e80465fa55544ff15eacb061f0785c57e998c7c879915f5'),
    ('csp-response-guards.patch', 1657, '90b4ed1e9861b3c4f83a4f093a8747de79b90e01da1d40d1bb4132ea415f3377'),
    ('confirmation-only.patch', 28222, '5cbf5267aa756917d10cc2abcbfc586e9e2f07c9653359ffa0ff9ed8d30cdf08'),
]

def sha(data):
    return hashlib.sha256(data).hexdigest()

def require(condition, message):
    if not condition:
        raise RuntimeError(message)

def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--source', required=True)
    ap.add_argument('--patch-dir', required=True)
    ap.add_argument('--out-proof', required=True)
    args = ap.parse_args()
    source = Path(args.source).resolve(strict=True)
    qa = Path(args.patch_dir).resolve(strict=True)
    proof = Path(args.out_proof).absolute()
    require(not proof.exists(), 'out-proof must be new')
    require(proof.parent.is_dir(), 'out-proof parent must exist')
    require(not proof.is_relative_to(source), 'out-proof must be outside source')
    data = (qa / 'implementation.json').read_bytes()
    require(sha(data) == MANIFEST_SHA, 'frozen implementation.json SHA mismatch')
    manifest = json.loads(data)
    entries = manifest['whole_ten_path_prepared_entries']
    require(len(entries) == 10 and len(manifest['changes']) == 7, 'exact ten/seven path contract')
    for file in entries:
        require(not Path(file).is_absolute() and '..' not in Path(file).parts, 'unsafe manifest path')
    for file, size, digest in PATCHES:
        content = (qa / file).read_bytes()
        require(len(content) == size and sha(content) == digest, 'canonical patch mismatch: ' + file)
    env = dict(os.environ)
    for key in list(env):
        if key.startswith('GIT_'):
            del env[key]
    env['GIT_OPTIONAL_LOCKS'] = '0'
    def git(*argv, local_env=None):
        return subprocess.check_output(['git', '-C', str(source), *argv], env=local_env or env)
    def text(*argv, local_env=None):
        return git(*argv, local_env=local_env).decode().strip()
    require(text('rev-parse', 'HEAD') == PIN, 'HEAD mismatch')
    require(text('rev-parse', 'HEAD^{tree}') == MAIN, 'main tree mismatch')
    require(not git('status', '--porcelain=v1', '--untracked-files=all'), 'source must be entirely clean including untracked paths')
    index = Path(text('rev-parse', '--git-path', 'index'))
    if not index.is_absolute():
        index = source / index
    index_before = index.read_bytes()
    objects = Path(text('rev-parse', '--git-path', 'objects'))
    if not objects.is_absolute():
        objects = source / objects
    initial = {'head': PIN, 'tree': MAIN, 'real_index_sha256': sha(index_before), 'status': []}
    with tempfile.TemporaryDirectory(prefix='.compose-confirmation-', dir=proof.parent) as tmp:
        private_objects = Path(tmp) / 'objects'
        private_objects.mkdir()
        private = dict(env, GIT_INDEX_FILE=str(Path(tmp) / 'index'),
                       GIT_OBJECT_DIRECTORY=str(private_objects),
                       GIT_ALTERNATE_OBJECT_DIRECTORIES=str(objects.resolve()))
        def pg(*argv):
            return git(*argv, local_env=private)
        def pt(*argv):
            return pg(*argv).decode().strip()
        def tree():
            return pt('write-tree')
        def entry(file):
            raw = pg('ls-files', '--stage', '--', file).decode().strip()
            if not raw:
                return None
            mode, blob, stage_path = raw.split(' ', 2)
            require(stage_path == '0\t' + file, 'unexpected index entry ' + file)
            content = pg('cat-file', 'blob', blob)
            return {'mode': mode, 'blob': blob, 'bytes': len(content), 'sha256': sha(content)}
        def exact(file, wanted):
            actual = entry(file)
            if wanted.get('absent'):
                require(actual is None, 'required absence: ' + file)
            else:
                require(actual == wanted, 'mode/blob/bytes/SHA mismatch: ' + file)
        def apply(file, reverse=False):
            options = ['apply', '--cached', '--whitespace=error-all'] + (['--reverse'] if reverse else [])
            pg(*options, '--check', str(qa / file))
            pg(*options, str(qa / file))
        pg('read-tree', PIN)
        require(tree() == MAIN, 'private initial tree')
        for file, _, _ in PATCHES[:2]:
            apply(file)
        require(tree() == BASE, 'two old patches must apply exactly once to baseline tree')
        for file, wanted in manifest['preserved_existing_three_paths'].items():
            exact(file, wanted)
        for file, pair in manifest['changes'].items():
            exact(file, pair['old'])
        apply(PATCHES[2][0])
        require(tree() == FINAL, 'confirmation forward tree mismatch')
        delta = set(pt('diff-tree', '--no-commit-id', '--name-only', '-r', MAIN, FINAL).splitlines())
        require(delta == set(entries), 'exact ten-path delta from immutable main')
        for file, wanted in entries.items():
            exact(file, wanted)
        contents = {file: pg('cat-file', 'blob', wanted['blob']) for file, wanted in entries.items()}
        apply(PATCHES[2][0], reverse=True)
        require(tree() == BASE, 'strict confirmation reverse must restore baseline')
        for file, _, _ in reversed(PATCHES[:2]):
            apply(file, reverse=True)
        require(tree() == MAIN, 'strict reverse old patches must restore main')
        require(index.read_bytes() == index_before and text('rev-parse', 'HEAD') == PIN, 'real index/HEAD changed')
        require(not git('status', '--porcelain=v1', '--untracked-files=all'), 'source changed before materialization')
        # Every preimage/absence and both reverse transitions passed before touching source.
        for file, content in contents.items():
            dest = source / file
            require(not dest.is_symlink(), 'symlink destination')
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(content)
            dest.chmod(0o755 if entries[file]['mode'] == '100755' else 0o644)
        pg('read-tree', PIN)
        pg('add', '--', *sorted(entries))
        require(tree() == FINAL, 'materialized worktree must reproduce final tree including three new untracked files')
        for file, wanted in entries.items():
            exact(file, wanted)
            disk = source / file
            mode = '100755' if stat.S_IMODE(disk.stat().st_mode) & 0o111 else '100644'
            require(mode == wanted['mode'] and sha(disk.read_bytes()) == wanted['sha256'], 'materialized disk mismatch ' + file)
        status = git('status', '--porcelain=v1', '--untracked-files=all').decode().splitlines()
        require({line[3:] for line in status} == set(entries), 'materialized exact status/untracked union')
        require(not git('diff', '--cached', '--name-only'), 'real index staged changes')
        require(index.read_bytes() == index_before and text('rev-parse', 'HEAD') == PIN, 'real index/HEAD changed')
        result = {'schema_version': 1, 'source_head': PIN, 'main_tree': MAIN, 'baseline_tree': BASE,
                  'prepared_tree': FINAL, 'frozen_implementation_sha256': MANIFEST_SHA,
                  'patches': [{'file': p, 'bytes': n, 'sha256': s} for p, n, s in PATCHES],
                  'source_before': initial, 'entries': entries, 'status_including_untracked': status,
                  'strict_forward_and_reverse': True, 'real_index_unchanged': True,
                  'head_unchanged': True, 'source_materialized_only_exact_ten_paths': True,
                  'native_commits_created': False}
        with proof.open('x') as out:
            json.dump(result, out, indent=2)
            out.write('\n')
    print(json.dumps({'prepared_tree': FINAL, 'proof': str(proof), 'paths': len(entries)}))

if __name__ == '__main__':
    main()
