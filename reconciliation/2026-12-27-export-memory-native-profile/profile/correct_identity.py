"""Authorized inert identity-only correction; prior freeze and attempts retained."""
import sys
sys.dont_write_bytecode=True
def deny(event,args):
 if event.startswith(('subprocess.Popen','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','socket.')) or event in ('os.kill','os.killpg','signal.pthread_kill','ctypes.dlopen'):raise RuntimeError('forbidden identity correction action '+event)
sys.addaudithook(deny)
from pathlib import Path
import hashlib,json
root=Path(__file__).resolve().parent
prior=root/'writer-freeze.json';preserved=root/'writer-freeze-001.json'
if not preserved.exists():preserved.write_bytes(prior.read_bytes())
assert hashlib.sha256(preserved.read_bytes()).hexdigest()=='e7594c5813687f19ecb1444f3cd12a217bd3bd580504370c2da68f3625f424ab'
claimraw=(root.parent/'reference/claim-record.json').read_bytes();claim=json.loads(claimraw);claimsha=hashlib.sha256(claimraw).hexdigest()
assert claim['claim_commit']=='9be351d099577bb6498ba6840adc1bed80b92966' and claim['state_blob']=='2e61e17b6337dfebbc8cd2eb7508312a3e6c26b6'
assert claim['task']['id']=='CORE-export-memory-native-profile-preparation-20261227' and claim['task']['owner']=='circula-export-memory-native-preparation-root-20261227'
(root/'claim-record.json').write_bytes(claimraw)
p=root/'ownership.json';ownership=json.loads(p.read_text());ownership.update(task=claim['task']['id'],profile_owner=claim['task']['owner'],task_claim_state_blob=claim['state_blob']);p.write_text(json.dumps(ownership,indent=2,sort_keys=True)+'\n')
p=root/'qualify_macos.py';q=p.read_text();anchor="WORKFLOW='.github/workflows/circula-export-memory-native.yml'"
q=q.replace(anchor,anchor+"\nCLAIM_COMMIT='9be351d099577bb6498ba6840adc1bed80b92966'\nCLAIM_STATE_BLOB='2e61e17b6337dfebbc8cd2eb7508312a3e6c26b6'\nCLAIM_TASK='CORE-export-memory-native-profile-preparation-20261227'\nCLAIM_OWNER='circula-export-memory-native-preparation-root-20261227'\nCLAIM_RECORD_SHA256='"+claimsha+"'")
q=q.replace("'prior-candidate-final-manifest.json')","'prior-candidate-final-manifest.json','claim-record.json','correct_identity.py')",1)
q=q.replace("    require(all(request.get(k)==v for k,v in load('ownership.json').items()),'ownership identity')","    claimraw=(INPUT/'claim-record.json').read_bytes();require(sha(claimraw)==CLAIM_RECORD_SHA256,'exact external claim record bytes')\n    ownership=load('ownership.json');validate_claim_identity(request,ownership,json.loads(claimraw))\n    require(all(request.get(k)==v for k,v in ownership.items()),'ownership identity')")
idx=q.index('\ndef validate_prepared_contract(')
q=q[:idx]+'''
def validate_claim_identity(request,ownership,claim):
    require(claim.get('claim_commit')==CLAIM_COMMIT and claim.get('state_blob')==CLAIM_STATE_BLOB and claim.get('state_path')=='state.json','canonical external claim commit/state')
    task=claim.get('task',{})
    require(task.get('id')==CLAIM_TASK and task.get('owner')==CLAIM_OWNER and task.get('baseline_main')==MAIN,'canonical external claim task/owner/main')
    require(task.get('status')=='active_new_source_native_controller_preparation' and task.get('workers_finished') is False,'preparation claim status')
    require('reconciliation/2026-12-27-export-memory-native-profile' in task.get('owned_paths',[]) and WORKFLOW in task.get('owned_paths',[]),'claimed isolated namespace/workflow')
    for observed in (request,ownership):
        require(observed.get('task')==CLAIM_TASK and observed.get('profile_owner')==CLAIM_OWNER and observed.get('task_claim_commit')==CLAIM_COMMIT and observed.get('task_claim_state_blob')==CLAIM_STATE_BLOB,'request/ownership must match canonical external claim identity')
    require(request.get('root_open_mutable_authority_fields')==['status','launch_authorized','independent_review_sha256'],'exact three root OPEN mutable authority fields')

''' +q[idx:]
p.write_text(q)
p=root/'test_controller.py';s=p.read_text();idx=s.index('    def test_exact_fixture_assertions_preserved(self):')
s=s[:idx]+'''    def test_canonical_external_claim_identity_and_negative_regressions(self):
        request=Q.load('request.json');ownership=Q.load('ownership.json');claim=Q.load('claim-record.json')
        self.assertEqual(Q.CLAIM_TASK,'CORE-export-memory-native-profile-preparation-20261227')
        self.assertEqual(Q.CLAIM_OWNER,'circula-export-memory-native-preparation-root-20261227')
        self.assertEqual(Q.CLAIM_COMMIT,'9be351d099577bb6498ba6840adc1bed80b92966')
        self.assertEqual(Q.CLAIM_STATE_BLOB,'2e61e17b6337dfebbc8cd2eb7508312a3e6c26b6')
        self.assertEqual(Q.sha((ROOT/'claim-record.json').read_bytes()),Q.CLAIM_RECORD_SHA256)
        Q.validate_claim_identity(request,ownership,claim)
        for field in ('task','profile_owner','task_claim_commit','task_claim_state_blob'):
            for location in ('request','ownership','both'):
                r=copy.deepcopy(request);o=copy.deepcopy(ownership)
                if location in ('request','both'):r[field]='mutually-consistent-but-wrong'
                if location in ('ownership','both'):o[field]='mutually-consistent-but-wrong'
                with self.subTest(field=field,location=location),self.assertRaises(RuntimeError):Q.validate_claim_identity(r,o,claim)
        for field in ('claim_commit','state_blob'):
            c=copy.deepcopy(claim);c[field]='bad'
            with self.subTest(claim=field),self.assertRaises(RuntimeError):Q.validate_claim_identity(request,ownership,c)
        for field in ('id','owner','baseline_main'):
            c=copy.deepcopy(claim);c['task'][field]='bad'
            with self.subTest(task=field),self.assertRaises(RuntimeError):Q.validate_claim_identity(request,ownership,c)
        # Even jointly edited request, ownership and supplied claim cannot redefine canonical constants.
        r=copy.deepcopy(request);o=copy.deepcopy(ownership);c=copy.deepcopy(claim)
        r['task']=o['task']=c['task']['id']='CORE-export-memory-native-profile-20261227'
        r['profile_owner']=o['profile_owner']=c['task']['owner']='circula-export-memory-native-profile-root-20261227'
        with self.assertRaises(RuntimeError):Q.validate_claim_identity(r,o,c)
        r=copy.deepcopy(request);r['root_open_mutable_authority_fields'].append('task')
        with self.assertRaises(RuntimeError):Q.validate_claim_identity(r,ownership,claim)
        prepared=copy.deepcopy(request);opened=copy.deepcopy(request);opened.update(status='OPEN',launch_authorized=True,independent_review_sha256='a'*64)
        self.assertEqual({k for k in prepared if prepared[k]!=opened[k]},set(prepared['root_open_mutable_authority_fields']))
        Q.validate_claim_identity(opened,ownership,claim)
''' +s[idx:]
p.write_text(s)
p=root/'README.md';p.write_text(p.read_text()+"\nCanonical ownership boundary: the exact root-fetched claim record is pinned separately from ownership.json. Claim9be351d099577bb6498ba6840adc1bed80b92966/state blob2e61e17b6337dfebbc8cd2eb7508312a3e6c26b6 assigns task CORE-export-memory-native-profile-preparation-20261227 to profile owner circula-export-memory-native-preparation-root-20261227. Request and ownership must both match those fixed canonical identities; mutually consistent replacement labels are rejected. Only status, launch_authorized and independent_review_sha256 may differ for later root OPEN admission. The prior freeze and every attempt remain retained; this correction changes no fixture, source composition, selection, TRACE or resource behavior.\n")
print(json.dumps({'identity_only_correction':True,'claim_record_sha256':claimsha,'preserved_freeze001':hashlib.sha256(preserved.read_bytes()).hexdigest()}))
