"""Bounded native Windows containment controls. Import alone executes nothing."""
import json
import os
from pathlib import Path
import sys
import time


def controls(runtime, out, cwd, env):
    if os.name != 'nt':
        raise RuntimeError('native Windows controls required')
    out = Path(out)
    out.mkdir()
    script = str(Path(__file__).resolve())
    results = {}
    for mode, timeout in [('positive', 10), ('descendant', 10), ('timeout', 2), ('output', 10)]:
        target = out / mode
        marker = out / 'descendant-marker.txt'
        original_budget = runtime.OUTPUT_LIMIT
        try:
            if mode == 'output':
                runtime.OUTPUT_LIMIT = 1024
            receipt = runtime.run([sys.executable, '-u', script, mode, str(marker)],
                                  str(cwd), env, target, timeout)
        finally:
            runtime.OUTPUT_LIMIT = original_budget
        if not receipt['job_assigned'] or not receipt['job_empty_confirmed'] or receipt['cleanup_errors']:
            raise RuntimeError('native containment not established: ' + mode)
        raw = (target / receipt['stdout']['file']).read_bytes()
        if b'NATIVE_CONTROL_READY' not in raw or receipt['stderr']['bytes']:
            raise RuntimeError('native control setup failed: ' + mode)
        if mode in ('positive', 'descendant'):
            if not receipt['ok']:
                raise RuntimeError('native positive control failed: ' + mode)
        else:
            expected = 'child deadline exceeded' if mode == 'timeout' else 'combined RAW output budget exceeded'
            if receipt['ok'] or expected not in (receipt['error'] or ''):
                raise RuntimeError('native abort control failed: ' + mode)
        if mode == 'descendant':
            if not marker.is_file():
                raise RuntimeError('descendant never proved ready')
            saved = marker.read_bytes()
            time.sleep(0.3)
            if marker.read_bytes() != saved:
                raise RuntimeError('descendant survived cleanup')
        results[mode] = receipt
    (out / 'controls.json').write_text(json.dumps(results, indent=2), encoding='utf-8')
    return results


def fixture():
    import subprocess
    mode = sys.argv[1]
    marker = Path(sys.argv[2])
    print('NATIVE_CONTROL_READY', flush=True)
    time.sleep(0.5)  # Assignment headroom only; spawn-to-assignment window remains.
    if mode == 'positive':
        return
    if mode == 'descendant':
        subprocess.Popen([sys.executable, '-u', __file__, 'heartbeat', str(marker)],
                         stdin=subprocess.DEVNULL)
        deadline = time.monotonic() + 3
        while not marker.exists():
            if time.monotonic() > deadline:
                raise RuntimeError('descendant readiness timeout')
            time.sleep(0.05)
        return
    if mode == 'heartbeat':
        for _ in range(600):
            marker.write_text(str(time.monotonic()))
            time.sleep(0.05)
        return
    if mode == 'timeout':
        time.sleep(30)
        return
    if mode == 'output':
        for _ in range(200):
            print('x' * 128, flush=True)
            time.sleep(0.05)
        return
    raise RuntimeError('unknown fixture')


if __name__ == '__main__':
    fixture()
