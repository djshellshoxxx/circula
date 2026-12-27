"""Private native process-group fixture controls. No Circula code or network use."""
import json
from pathlib import Path
import subprocess
import sys
import time


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def fixture(kind, folder):
    folder.mkdir(exist_ok=True, parents=True)
    if kind == 'positive':
        print('NATIVE_POSITIVE_READY', flush=True)
        return
    if kind == 'heartbeat':
        while True:
            with (folder / 'heartbeat').open('a') as stream:
                stream.write('tick\n')
                stream.flush()
            time.sleep(0.05)
    if kind == 'descendant':
        child = subprocess.Popen((sys.executable, '-I', str(Path(__file__).resolve()), '--fixture', 'heartbeat', str(folder)))
        until = time.monotonic() + 3
        while not (folder / 'heartbeat').is_file() and time.monotonic() < until:
            time.sleep(0.01)
        require((folder / 'heartbeat').is_file() and child.poll() is None, 'descendant did not establish heartbeat')
        print('NATIVE_DESCENDANT_READY', child.pid, flush=True)
        return
    if kind == 'deadline':
        print('NATIVE_DEADLINE_READY', flush=True)
        while True:
            time.sleep(0.1)
    if kind == 'output':
        print('NATIVE_OUTPUT_READY', flush=True)
        while True:
            print('x' * 4096, flush=True)
            time.sleep(0.01)
    raise RuntimeError('unknown fixture')


def qualify(controller):
    folder = controller.OUT / 'tmp/native-controls'
    require(not folder.exists(), 'native control folder already exists')
    expected = {'positive': 'NATIVE_POSITIVE_READY', 'descendant': 'NATIVE_DESCENDANT_READY',
                'deadline': 'NATIVE_DEADLINE_READY', 'output': 'NATIVE_OUTPUT_READY'}
    records = []
    for kind, marker in expected.items():
        command = (sys.executable, '-I', str(controller.INPUT / 'native_controls.py'), '--fixture', kind, str(folder))
        raw = controller.run(*command, timeout=2 if kind == 'deadline' else 10, control=kind)
        record = controller.RECEIPTS[-1]
        require(marker in raw and record['stderr']['bytes'] == 0 and record['group_empty_confirmed'] is True and
                record['cleanup_errors'] == [], 'native marker/stderr/group cleanup control failed: ' + kind)
        require(record['ok'] if kind in ('positive', 'descendant') else record['accepted_expected_control'],
                'native expected status control failed: ' + kind)
        if kind == 'descendant':
            before = (folder / 'heartbeat').read_bytes()
            time.sleep(0.3)
            require(before == (folder / 'heartbeat').read_bytes() and before, 'descendant heartbeat not drained')
        records.append({'kind': kind, 'receipt': len(controller.RECEIPTS) - 1,
                        'exit': record['exit'], 'ok': record['ok'], 'reason': record['reason'],
                        'group_empty_confirmed': True})
    controller.save('native-controls-summary.json', {'status': 'PASS_FOUR_NATIVE_PROCESS_GROUP_CONTROLS',
                    'controls': records, 'product_tests': False,
                    'limits': 'POSIX process group only; escaping descendants not contained; cooperative polling/timeout/output bounds, no hard RSS/output cap or reservation'})


if __name__ == '__main__':
    require(len(sys.argv) == 4 and sys.argv[1] == '--fixture' and sys.argv[2] in ('positive', 'descendant', 'heartbeat', 'deadline', 'output'), 'exact fixture arguments required')
    fixture(sys.argv[2], Path(sys.argv[3]))
