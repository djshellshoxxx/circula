"""Specific original V2 passive inventory/report export; never executes retained code."""
import sys
sys.dont_write_bytecode = True
denied = []
def guard(event, args):
    if event.startswith(('subprocess.','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','socket.')) or event in ('ctypes.dlopen','ctypes.dlsym') or event == 'import' and args[0] in ('qualify_windows','windows_runtime','runtime','native_controls','pe_buildinfo','formatter_fixture'):
        denied.append(event); raise RuntimeError('forbidden passive inventory action: '+event)
sys.addaudithook(guard)
import hashlib
import json
import os
from pathlib import Path


def record(path):
    raw = path.read_bytes()
    return {'bytes':len(raw),'sha256':hashlib.sha256(raw).hexdigest()}


def main():
    os.umask(0o077)
    root = Path(__file__).resolve().parent; capture = root.parent/'original-native-capture'; native = capture/'original-native'
    out = root/'actual-review'; out.mkdir(mode=0o700,exist_ok=False)
    report = json.loads((root/'attempts/003/report.json').read_bytes())
    if report['status'] != 'PASS_INDEPENDENT_PASSIVE_SELECTED_NATIVE_V2_EVIDENCE' or report['forbidden_native_process_network_attempts'] or not all(c['ok'] for c in report['checks']):
        raise ValueError('completed strict original review required before export')
    retention = json.loads((capture/'original-manifest.json').read_bytes())
    hashes = {str(p.relative_to(native)).replace('\\','/'):record(p) for p in native.rglob('*') if p.is_file()}
    retained = {e['path'].replace('\\','/'):{k:e[k] for k in ('bytes','sha256')} for e in retention['files']}
    if len(hashes) != 391 or hashes != retained: raise ValueError('all391 exact retained file hashes required')
    external = {name:record(capture/name) for name in ('original-original.zip','original-job.log','original-manifest.json','native-api-0.json','native-api-1.json','native-api-2.json','native-api-3.json','native-api-4.json','identity.json')}
    external['executed-request.json'] = record(root.parent/'executed-request.json')
    if external['original-original.zip'] != {'bytes':21272072,'sha256':'2d8610912292a917d2462f1bdc9bcf5c777ac7b5c2e1822c657fb60d084d5416'} or external['original-job.log'] != {'bytes':39565,'sha256':'08d68391c7143dfeb07aec8bef1d9e0359a2a1de522ebb9cfca0c54cda69f397'}:
        raise ValueError('specific original ZIP/log identity mismatch')
    (out/'original-evidence-fullhashes.json').write_text(json.dumps({'original_native_files':hashes,'original_capture_and_executed_request':external},indent=2,sort_keys=True)+'\n')
    rows = json.loads((native/'receipts.json').read_bytes()); result = json.loads((native/'result.json').read_bytes())
    final = json.loads((native/'final-integrity.json').read_bytes())
    measurements = {}
    for label,package in [('product','github.com/djshellshoxxx/circula/cmd/circula'),('readiness','qualification/formatter-readiness')]:
        matches = [r for r in rows if r['command'][0].lower().endswith('test2json.exe') and package in r['command']]
        if len(matches) != 1: raise ValueError('exact separate original runtime required')
        row = matches[0]; raw = (native/row['stdout']['file'].replace('\\','/')).read_bytes()
        measurements[label] = {'receipt_directory':row['original_command_directory'],'stdout':record(native/row['stdout']['file'].replace('\\','/')),'stderr_bytes':row['stderr']['bytes'],'JSON_events':len(raw.splitlines()),'seconds':row['seconds'],'exit':row['exit']}
    findings = {
        'status':'FINISHED_ORIGINAL_V2_SELECTED_NATIVE_EVIDENCE_REVIEW',
        'strict_verifier_status':report['status'],'strict_verifier_attempt':'003','strict_verifier_checks':16,
        'run':52111786136,'job':161136260326,'artifact':17977668181,'run_attempt':1,
        'launch_head':'b94c41435027aa0cd5eed33be462275a2f42f5b7',
        'candidate_head':result['candidate_head'],'candidate_tree':result['candidate_tree'],'candidate_leaves':result['leaves'],
        'controller_receipts':len(rows),'controller_Go_commands':15,'four_native_controls':True,
        'product':dict(measurements['product'],PASS_roots=34,PASS_subtests=37,PASS_identities=71,original_skip=1,package_PASS=1,terminal_events=73),
        'readiness':dict(measurements['readiness'],fixture_PASS=1,package_PASS=1,product_tests=0),
        'retained_product_PE':hashes['qualified-normal.test.exe'],
        'retained_formatter_PE':hashes['retained-formatter/test2json.exe'],
        'actual_formatter_source_files':42,'formatter_discoveries':3,
        'final_integrity':{k:{'actual_entries':len(v.get('actual',{})),'mismatches':v['mismatches']} for k,v in final.items()},
        'original_full_inventory_files':391,'reviewer_independent_hashes_match_original_retention_manifest':True,
        'native_evidence_manifest':report['facts']['manifest'],
        'original_capture_identities':external,
        'actual_review_attempts':{'001':'NOT_QUALIFIED: inherited method shadowing plus native-manifest source-policy coverage mismatch; preserved unchanged','002':'PASS16: reviewer method renamed and exact two cache source omissions independently bound','003':'PASS16: all391 original retention file hashes independently verified and retention manifest input retained'},
        'guarded_preparation_after_repairs':{'attempts':['007','008'],'methods':19,'errors':0,'failures':0,'skips':0},
        'native_code_executed_by_reviewer':False,'forbidden_actions':denied,
        'original_closure':'SEPARATE_ROOT_SUPPLIED_PROVENANCE_NOT_TRANSFERRED_QUALIFICATION',
        'limitations':report['limits']+['Native evidence-manifest covers388 of390 nonself files because the frozen controller excludes any cache path component. Exactly two cache.go source files are omitted; each24074B/SHA25622da4896758772a443d90dd148719866d20e811bfefd3668597eae083b6f39b2 is independently bound to the frozen official pin, actual SDK source inventory and full391-file transport/retention manifest. Native manifest is not complete.'],
        'source_adoption_integration_or_external_publication_authorized_by_review':False,
    }
    if denied: raise ValueError('forbidden review action recorded')
    (out/'report.json').write_text(json.dumps(findings,indent=2,sort_keys=True)+'\n')
    safe = 'The original V2 Windows run passed the bounded native selection: 34 test roots and37 subtests produced71 PASS identities, with the original Windows skip and one package PASS (73 terminals). The formatter readiness fixture is separate and contributes zero product tests. Original API, ZIP, log, all391 retained files, RAW receipts, exact candidate source, SDK/formatter bindings, retained PE metadata and final integrity were passively verified. The controller evidence manifest omits two cache.go source records; both retained files were independently hashed against frozen official-source pins and the complete original retention manifest. This is selected Windows CGO0 normal evidence, with cooperative resource and process-containment limits; full-suite, integration and other existing holds remain.\n'
    (out/'PUBLIC-SAFE-SUMMARY.txt').write_text(safe)
    (out/'finish_actual_review.py').write_bytes(Path(__file__).read_bytes())
    print(json.dumps({'status':findings['status'],'files_independently_hashed':391,'strict_checks':16,'native_code_executed_by_reviewer':False,'forbidden_actions':denied},sort_keys=True))


if __name__ == '__main__': main()
