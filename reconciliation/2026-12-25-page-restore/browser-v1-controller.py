#!/usr/bin/env python3
"""Bounded native-browser admission and evidence capture; Python stdlib only."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import time
import zipfile

GIB = 1024 ** 3
HERE = Path(__file__).resolve().parent


def digest(file):
    h = hashlib.sha256()
    with file.open('rb') as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b''):
            h.update(chunk)
    return h.hexdigest()


def resources(folder):
    values = {"disk_free": shutil.disk_usage(folder).free}
    for line in Path('/proc/meminfo').read_text().splitlines():
        if line.startswith('MemAvailable:'):
            values['host_available'] = int(line.split()[1]) * 1024
    maximum = Path('/sys/fs/cgroup/memory.max')
    current = Path('/sys/fs/cgroup/memory.current')
    if maximum.exists() and current.exists():
        limit = maximum.read_text().strip()
        if limit != 'max':
            values['cgroup_limit'] = int(limit)
            values['cgroup_current'] = int(current.read_text())
            values['cgroup_available'] = values['cgroup_limit'] - values['cgroup_current']
    return values


def resource_problem(values, runtime=False):
    disk_floor = 0.5 * GIB if runtime else GIB
    host_floor = 2 * GIB if runtime else 3.5 * GIB
    if values['disk_free'] < disk_floor:
        return 'output filesystem below ' + str(disk_floor / GIB) + ' GiB free'
    if values.get('host_available', 0) < host_floor:
        return 'host memory below ' + str(host_floor / GIB) + ' GiB available'
    if values.get('cgroup_available', GIB) < GIB:
        return 'cgroup has less than 1 GiB memory headroom'
    return None


def stop_group(child):
    try:
        os.killpg(child.pid, signal.SIGTERM)
    except ProcessLookupError:
        return
    try:
        child.wait(timeout=5)
    except subprocess.TimeoutExpired:
        pass
    # Also remove a lingering browser descendant after its Node parent exited.
    try:
        os.killpg(child.pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    try:
        child.wait(timeout=5)
    except subprocess.TimeoutExpired:
        pass


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--source', required=True, type=Path)
    parser.add_argument('--output', required=True, type=Path)
    args = parser.parse_args()
    os.umask(0o077)
    output = args.output.resolve()
    if output.exists() and any(output.iterdir()):
        raise SystemExit('Refusing nonempty output directory')
    output.mkdir(parents=True, exist_ok=True)
    receipt = {'status': 'NATIVE_ADMISSION_BLOCKED_NOTPASS', 'launch_attempted': False,
               'scope': 'Native BFCache on synthetic loopback HTML and exact JavaScript bytes only.',
               'resource_samples': [], 'raw_complete': True}
    child = None
    started = time.monotonic()
    clean_env = {key: os.environ[key] for key in ('PATH', 'HOME', 'LANG') if key in os.environ}
    clean_env.setdefault('PATH', os.defpath)
    def probe(label, command, timeout):
        fact = {'command': command}
        try:
            completed = subprocess.run(command, capture_output=True, env=clean_env, timeout=timeout)
            fact.update(returncode=completed.returncode, stdout=completed.stdout.decode('utf-8', 'replace'),
                        stderr=completed.stderr.decode('utf-8', 'replace'))
            raw_out, raw_err = completed.stdout, completed.stderr
        except subprocess.TimeoutExpired as error:
            raw_out, raw_err = error.stdout or b'', error.stderr or b''
            fact.update(returncode=None, timeout=True, stdout=raw_out.decode('utf-8', 'replace'),
                        stderr=raw_err.decode('utf-8', 'replace'))
        except OSError as error:
            raw_out, raw_err = b'', b''
            fact.update(returncode=None, startup_error=str(error), stdout='', stderr='')
        receipt.setdefault('probes', {})[label] = fact
        for suffix, raw in [('stdout', raw_out), ('stderr', raw_err)]:
            with (output / (label + '-' + suffix + '.raw')).open('wb') as stream:
                stream.write(raw)
                stream.flush()
                os.fsync(stream.fileno())
        if fact['returncode'] != 0:
            raise RuntimeError(label + ' probe failed; complete stdout/stderr retained')
        return fact['stdout'].strip()
    def interrupted(number, _frame):
        raise RuntimeError('controller interrupted by signal ' + str(number))
    old_handlers = {number: signal.signal(number, interrupted)
                    for number in (signal.SIGTERM, signal.SIGINT)}
    try:
        request = json.loads((HERE / 'browser-request.json').read_text())
        if request['status'] != 'OPEN':
            raise RuntimeError('browser request is not OPEN after independent review')
        if request['prefix'] != 'reconciliation/2026-12-25-page-restore':
            raise RuntimeError('unexpected isolated prefix')
        for name, key in [('browser-qualify.cjs', 'driver_sha256'),
                          ('browser-controller.py', 'controller_sha256')]:
            if digest(HERE / name) != request[key]:
                raise RuntimeError('controller pin mismatch: ' + name)
        source = args.source.resolve()
        revision = probe('git-head', ['git', '-C', str(source), 'rev-parse', 'HEAD'], 5)
        if revision != request['source_commit']:
            raise RuntimeError('source checkout is not the exact locked-project revision')
        receipt['source_commit'] = revision
        source_tree = probe('git-tree', ['git', '-C', str(source), 'rev-parse', 'HEAD^{tree}'], 5)
        if source_tree != request['source_tree']:
            raise RuntimeError('source tree mismatch')
        receipt['source_tree'] = source_tree
        sample = resources(output)
        receipt['resource_samples'].append(sample)
        problem = resource_problem(sample)
        if problem:
            raise RuntimeError(problem)
        node = shutil.which('node')
        if not node:
            raise RuntimeError('Node unavailable')
        version = probe('node-version', [node, '--version'], 5)
        receipt['node_version'] = version
        parsed = re.fullmatch(r'v(\d+)\.\d+\.\d+', version)
        if not parsed or int(parsed.group(1)) < 22:
            raise RuntimeError('Installed Node 22 or newer required')
        # Only inspect known browser locations. Reject wrappers, including a
        # wrapper that exits zero without an actual installed ELF executable.
        candidates = ([os.environ['CIRCULA_CHROMIUM_PATH']] if os.environ.get('CIRCULA_CHROMIUM_PATH') else
                      ['/usr/lib/chromium/chromium', '/opt/google/chrome/chrome',
                       '/usr/bin/chromium', '/usr/bin/google-chrome'])
        receipt['browser_paths'] = []
        executable = None
        for name in candidates:
            item = Path(name)
            fact = {'path': name, 'exists': item.is_file()}
            if item.is_file():
                with item.open('rb') as stream:
                    fact['elf'] = stream.read(4) == b'\x7fELF'
                fact['realpath'] = str(item.resolve())
                if fact['elf'] and os.access(item, os.X_OK):
                    executable = str(item.resolve())
                    receipt['browser_paths'].append(fact)
                    break
            receipt['browser_paths'].append(fact)
        if not executable:
            raise RuntimeError('No actual installed Chromium/Chrome ELF executable at known locations; no download or wrapper retry')
        reported = probe('browser-version', [executable, '--version'], 10)
        if not re.search(r'(Chromium|Google Chrome|Chrome for Testing) \d+\.', reported):
            raise RuntimeError('Installed executable did not report a recognized real browser version')
        inputs = [HERE / name for name in ('browser-request.json', 'browser-controller.py',
                  'browser-qualify.cjs', 'browser-baseline-app.js', 'app.js')]
        inputs += [source / 'e2e' / name for name in ('package.json', 'package-lock.json')]
        inputs += [Path(node), Path(executable)]
        receipt['input_hashes_before'] = {str(p): digest(p) for p in inputs}
        env = clean_env.copy()
        env['CIRCULA_CHROMIUM_PATH'] = executable
        env['PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD'] = '1'
        command = [node, str(HERE / 'browser-qualify.cjs'), str(source), str(output)]
        receipt['command'] = command
        with (output / 'stdout.raw').open('wb') as stdout, (output / 'stderr.raw').open('wb') as stderr:
            child = subprocess.Popen(command, stdout=stdout, stderr=stderr, env=env,
                                     start_new_session=True, cwd=HERE)
            receipt['launch_attempted'] = True
            deadline = time.monotonic() + 210
            while child.poll() is None:
                if time.monotonic() >= deadline:
                    raise RuntimeError('210-second outer timeout')
                sample = resources(output)
                receipt['resource_samples'].append(sample)
                problem = resource_problem(sample, runtime=True)
                if problem:
                    raise RuntimeError('runtime resource abort: ' + problem)
                if sum(f.stat().st_size for f in output.iterdir() if f.is_file()) > 16 * 1024 ** 2:
                    receipt['raw_complete'] = False
                    raise RuntimeError('16 MiB evidence limit exceeded; evidence is NOTPASS')
                time.sleep(0.5)
            receipt['returncode'] = child.returncode
        result_file = output / 'result.json'
        if result_file.is_file():
            result = json.loads(result_file.read_text())
            receipt['native_status'] = result.get('status')
            if child.returncode == 0 and result.get('status') == 'PASS':
                receipt['input_hashes_after'] = {str(p): digest(p) for p in inputs}
                if receipt['input_hashes_before'] != receipt['input_hashes_after']:
                    raise RuntimeError('source/driver/runtime inputs changed during qualification')
                receipt['status'] = 'PASS'
            else:
                receipt['status'] = 'NOTPASS'
        else:
            raise RuntimeError('driver did not produce complete result.json')
    except Exception as error:
        receipt['error'] = str(error)
    finally:
        # A second interrupt must not break TERM -> KILL, raw capture or ZIP.
        for number in old_handlers:
            signal.signal(number, signal.SIG_IGN)
        if child is not None:
            stop_group(child)
        for name in ('stdout.raw', 'stderr.raw'):
            raw = output / name
            if raw.is_file():
                with raw.open('r+b') as stream:
                    stream.flush()
                    os.fsync(stream.fileno())
        receipt['duration_seconds'] = time.monotonic() - started
        (output / 'controller.json').write_text(json.dumps(receipt, indent=2) + '\n')
        files = [f for f in output.iterdir() if f.is_file() and f.name != 'evidence.zip']
        inventory = {f.name: {'bytes': f.stat().st_size, 'sha256': digest(f)} for f in files}
        (output / 'inventory.json').write_text(json.dumps(inventory, indent=2) + '\n')
        with zipfile.ZipFile(output / 'evidence.zip', 'w', zipfile.ZIP_DEFLATED) as archive:
            for file in sorted(output.iterdir()):
                if file.is_file() and file.name != 'evidence.zip':
                    archive.write(file, file.name)
        for number, previous in old_handlers.items():
            signal.signal(number, previous)
    print(json.dumps(receipt))
    return 0 if receipt['status'] == 'PASS' else 1


if __name__ == '__main__':
    sys.exit(main())
