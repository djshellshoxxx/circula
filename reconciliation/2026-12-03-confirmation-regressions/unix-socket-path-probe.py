"""Bounded owned AF_UNIX path experiment; no browser or application acceptance."""
import json
from pathlib import Path
import socket
import sys
import tempfile

receipt = {'purpose': 'Verify changed private socket path shape before native browser launch', 'outcomes': []}
output = Path(sys.argv[1]).resolve()
failed = False
try:
    with tempfile.TemporaryDirectory(prefix='cf-', dir='/tmp') as tmp:
        root = Path(tmp)
        root.chmod(0o700)
        short = root / 'tmp' / 'org.chromium.Chromium.XXXXXX' / 'SingletonSocket'
        short.parent.mkdir(parents=True)
        previous = '/home/runner/work/circula/circula/evidence/.confirmation-private-XXXXXX/tmp/org.chromium.Chromium.XXXXXX/SingletonSocket'
        remainder = root / 'org.chromium.Chromium.XXXXXX' / 'SingletonSocket'
        padding = 'x' * (len(previous.encode()) - len(str(remainder).encode()) - 1)
        long = root / padding / 'org.chromium.Chromium.XXXXXX' / 'SingletonSocket'
        long.parent.mkdir(parents=True)
        assert len(str(long).encode()) == len(previous.encode())
        for name, path in [('prior-long-shape', long), ('short-owned-shape', short)]:
            result = {'case': name, 'path_bytes': len(str(path).encode()), 'bound': False}
            handle = None
            try:
                handle = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
                handle.bind(str(path))
                result['bound'] = True
            except OSError as error:
                result.update(error=str(error), errno=error.errno)
            finally:
                if handle is not None:
                    handle.close()
            receipt['outcomes'].append(result)
        assert not receipt['outcomes'][0]['bound'] and 'path too long' in receipt['outcomes'][0].get('error', '').lower()
        assert receipt['outcomes'][1]['bound'] and receipt['outcomes'][1]['path_bytes'] <= 80
        receipt['accepted'] = True
    receipt['owned_temporary_removed'] = not root.exists()
    assert receipt['owned_temporary_removed']
except Exception as error:
    failed = True
    receipt.update(accepted=False, failure=str(error))
    if 'root' in globals():
        receipt['owned_temporary_removed'] = not root.exists()
finally:
    output.write_text(json.dumps(receipt, indent=2) + '\n')
    print(json.dumps(receipt))
raise SystemExit(1 if failed else 0)
