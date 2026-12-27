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
# Read-only metadata consistency check; intentionally no historical/native execution.
from pathlib import Path
import hashlib
import json
ROOT = Path(__file__).resolve().parent
BASE = ROOT.parent
checks = []
def check(name, condition):
    if not condition:
        raise AssertionError(name)
    checks.append(name)
def snapshot(name):
    data = (BASE / name).read_bytes()
    dest = ROOT / 'inputs' / name
    if dest.exists():
        check('unchanged snapshot: ' + name, dest.read_bytes() == data)
    else:
        dest.write_bytes(data)
    return data
readme = snapshot('README.md')
composition = snapshot('composition-preimage.json')
writer = (BASE / 'writer/preservation.json').read_bytes()
writer_dest = ROOT / 'inputs' / 'writer-preservation.json'
check('writer-preservation not overwritten', not writer_dest.exists())
writer_dest.write_bytes(writer)
meta = json.loads(composition)
preservation = json.loads(writer)
result = json.loads((ROOT / 'results/attempt-001.json').read_bytes())
check('composition main/path and exact old entry agree with independent source result', meta['actual_main'] == result['baseline_main'] and meta['path'] == 'internal/api/export_memory_test.go' and {k:v for k,v in meta['old_entry'].items() if k != 'git_mode'} == result['preimages'][meta['path']] and meta['old_entry']['git_mode'] == '100644')
check('composition disclaims application and qualification', meta['aid_application_or_tree_produced'] is False and meta['native_qualification_transfer'] is False and meta['TRACE_regeneration_or_check'] is False)
check('writer hashes agree with independent result', preservation['patch_sha256'] == result['patch_sha256'] and preservation['new_sha256'] == result['candidate_sha256'] and preservation['new_Git_blob'] == result['candidate_git_blob'])
check('writer declares unexecuted native and unmeasured sufficiency', preservation['native_or_Go_execution'] is False and preservation['two_minute_budget_is_measured_sufficient'] is False and preservation['product_default_changed'] is False)
for label, tokens in {
    'source-only scope': [b'SOURCE AID ONLY', b'Go/native/format/compile/runtime UNEXECUTED', b'Global source/integration owner remains ACTIVE/xSyncUNRECONCILED'],
    'unmeasured finite budget': [b'120seconds is a proposed test budget, not measured sufficient', b'Production DefaultExportMaxDuration remains30seconds', b'Source presence is not a fresh runtime pass'],
    'no acceptance transfer': [b'No new combined tree or source adoption is produced', b'old selected Linux/Windows/Mac711 acceptance does not qualify it', b'This source aid is not a CI repair pass or a replacement for formal approval'],
}.items():
    check('README: ' + label, all(token in readme for token in tokens))
check('no forbidden actions', denied == [])
output = {'status': 'FINISHED_METADATA_SCOPE_CONSISTENCY_PASS', 'checks': checks, 'sha256': {name: hashlib.sha256(data).hexdigest() for name, data in [('README.md', readme), ('composition-preimage.json', composition), ('writer/preservation.json', writer)]}, 'historical_original_map_crosscheck': 'pending separate retained evidence if supplied; no runtime acceptance transfer', 'denied_actions': denied, 'native_execution': False}
destination = ROOT / 'results/attempt-002.json'
check('attempt result not overwritten', not destination.exists())
destination.write_text(json.dumps(output, indent=2) + '\n')
print(json.dumps(output, indent=2))
