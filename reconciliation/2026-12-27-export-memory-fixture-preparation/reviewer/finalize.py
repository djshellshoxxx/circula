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
out = ROOT / 'MANIFEST.sha256.json'
assert not out.exists()
assert not denied
manifest = {str(p.relative_to(ROOT)): hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted(ROOT.rglob('*')) if p.is_file() and p.name != 'MANIFEST.sha256.json' and p.name not in ('finalize.stdout', 'finalize.stderr')}
out.write_text(json.dumps({'status': 'FINISHED', 'files_sha256': manifest}, indent=2) + '\n')
print(json.dumps({'status': 'FINISHED', 'report_sha256': manifest['REPORT.md'], 'manifest_sha256': hashlib.sha256(out.read_bytes()).hexdigest(), 'file_count': len(manifest)}, indent=2))
