"""Deny creation, network, native-library loading and signal delivery before review imports."""
import sys,os,signal
denied=[]
def refuse(*args,**kwargs):
    denied.append('direct_signal_or_process_action');raise RuntimeError('passive review forbids signal/process action')
def audit(event,args):
    if event.startswith(('subprocess.','socket.','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','os.kill','signal.pthread_kill')) or event in ('ctypes.dlopen','ctypes.dlsym') or event=='import' and args[0] in ('runtime','qualify_macos','native_controls','formatter_fixture','macho_buildinfo'):
        denied.append(event);raise RuntimeError('forbidden passive action: '+event)
sys.addaudithook(audit)
for name in ('kill','killpg','system','fork','forkpty','posix_spawn','posix_spawnp'):
    if hasattr(os,name):setattr(os,name,refuse)
for name in ('pthread_kill','raise_signal','signal','alarm','setitimer'):
    if hasattr(signal,name):setattr(signal,name,refuse)
sys.dont_write_bytecode=True
from pathlib import Path
import json
import hashlib
ROOT = Path(__file__).resolve().parent
SOURCE = Path('/workspace/scratch/7b1543290b2c/circula-backup216-main-combination-macos-20261227/original-native-capture/original-native/candidate-final-manifest.json')
raw = SOURCE.read_bytes()
meta = json.loads((ROOT / 'inputs/composition-preimage.json').read_bytes())
assert hashlib.sha256(raw).hexdigest() == meta['manifest_sha256']
assert json.loads(raw)[meta['path']] == meta['old_entry']
assert denied == []
for destination in [ROOT / 'inputs/prior-candidate-final-manifest.json', ROOT / 'results/attempt-003.json']:
    assert not destination.exists()
(ROOT / 'inputs/prior-candidate-final-manifest.json').write_bytes(raw)
result = {'status': 'FINISHED_RETAINED_COMPOSITION_PREIMAGE_PASS', 'manifest_sha256': hashlib.sha256(raw).hexdigest(), 'path': meta['path'], 'exact_entry': meta['old_entry'], 'source': str(SOURCE), 'native_execution': False, 'native_qualification_transfer': False, 'denied_actions': denied}
(ROOT / 'results/attempt-003.json').write_text(json.dumps(result, indent=2) + '\n')
print(json.dumps(result, indent=2))
