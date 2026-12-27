import hashlib,json
from pathlib import Path
R=Path(__file__).resolve().parent;N=R/'native';read=lambda p:json.loads(p.read_text());sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest();report=read(R/'review-native.json');checks=[]
def ck(x,s):
 if not x:raise AssertionError(s)
 checks.append(s)
run=read(R/'review-native-api-run.json');jobs=read(R/'review-native-api-jobs.json');a=read(R/'review-native-api-extra0.json');empty=read(R/'review-native-api-extra1.json');emptyjobs=read(R/'review-native-api-extra2.json')
ck(run['id']==52053202063 and run['status']=='completed' and run['conclusion']=='success' and run['run_attempt']==1 and run['head_sha']=='60799587e53a796220fdfbeedf6c700c38107a87','fresh independent primary runAPI source/attempt/success')
ck(len(jobs['jobs'])==1 and jobs['jobs'][0]['id']==160948863057 and jobs['jobs'][0]['conclusion']=='success' and not emptyjobs['jobs'],'primary job1+empty2')
ck(len(a['artifacts'])==1 and not empty['artifacts'],'primary artifact1+empty2');artifact=a['artifacts'][0]
ck(artifact['id']==17953123164 and artifact['size_in_bytes']==report['archive']['bytes'] and artifact['digest']=='sha256:'+report['archive']['sha256'],'exact originalZIP bound independent primaryAPI digest/size')
ck(report['full_utf8_log']['bytes']==238090 and report['full_utf8_log']['sha256']=='a96dd7766e250eccbb244df59a6c9a5a8bc1ed186cda22fa95ff0e6cf3b3b98e','full UTF8joblog bytes/hash')
manifest=read(N/'evidence-manifest.json');files={str(p.relative_to(N)) for p in N.rglob('*') if p.is_file()};ck(set(manifest)==files-{'evidence-manifest.json'},'native evidence manifest covers246 otherarchivefiles exactly')
for path,v in manifest.items():
 p=N/path;ck(p.stat().st_size==v['bytes'] and sha(p)==v['sha256'],'native endmanifest bytebinding: '+path)
receipts=read(N/'receipts.json');journal=[z for q in receipts for z in q['cleanup_journal']];ck(len(receipts)==92 and len(journal)==920,'92receipts/920recordedcleanupentries');ck(sum(z.get('result')=='skip_sigkill_group_demonstrably_absent' for z in journal)==92 and not any(z.get('stage')=='send_sigkill' for z in journal),'92provenabsence skipKILL, noactualKILLbranchqualification')
report['checks']+=checks;report['check_count']=len(report['checks']);report['run']=52053202063;report['job']=160948863057;report['artifact']=17953123164;report['attempt']=1;report['archive_evidence_manifest_bindings']=len(manifest);report['native_host']=read(N/'tools-before.json');report['cleanup_observations']={'entries':len(journal),'proven_absence_skipKILL':92,'actualKILL':0,'OS_errors':0};report['reviewer_schema_fix']={'classification':'Reviewer-only schema assumption corrected; notnative/productfailure','details':'final-integrity source is SHA/size/executable, whilecandidate manifests recordSHA/size/Gitmode/blob. Final review matches allkeys/SHA/sizes/executable-vsGitmode; initial reviewer script preserved.'};report['limits'].append('No actualKILL/EPERMbranch qualification inferred from92observed skipKILL cleanups. Repeated normal/race58IDs are not116independenttests; package terminals are nottests.')
# Reduce duplicating large native host sourcehash data if schemas grow later.
report['native_host']={k:v for k,v in report['native_host'].items() if k in ['python','host_platform','system','machine','goenv','controller_sha256']}
(R/'review-native.json').write_text(json.dumps(report,indent=2)+'\n');proof={'decision':report['decision'],'check_count':report['check_count'],'native_source_mode':'exact801b/LinuxGo1.26.12CGO1normalrace selectedonly','checks':report['checks']};(R/'review-native-checks.json').write_text(json.dumps(proof,indent=2)+'\n')
print(json.dumps({'decision':report['decision'],'checks':report['check_count'],'report_bytes':(R/'review-native.json').stat().st_size,'report_sha256':sha(R/'review-native.json'),'checks_bytes':(R/'review-native-checks.json').stat().st_size,'checks_sha256':sha(R/'review-native-checks.json')}))
