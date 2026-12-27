from pathlib import Path
import collections,datetime,difflib,hashlib,json,os
ROOT=Path(__file__).resolve().parent;V2=ROOT.parent;P=V2/'profile'
def sha(b):return hashlib.sha256(b).hexdigest()
def blob(b):return hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()
checks=[]
def ck(v,label):
 checks.append({'check':label,'PASS':bool(v)})
 if not v:raise AssertionError(label)
inputs={};pins={};API=[]
for f in sorted(ROOT.glob('api-*.json')):
 pins[f.name]={'bytes':f.stat().st_size,'sha256':sha(f.read_bytes())}
 raw=json.loads(f.read_text())
 if isinstance(raw,dict):raw=[{'status':'fulfilled','value':dict(name='main-restore-binding-helper',**raw)}]
 for item in raw:
  ck(item['status']=='fulfilled','API call fulfilled '+f.name)
  v=item['value'];res=v['result'];ck(not res.get('isError',False),'API result success '+v['name'])
  text=res['structuredContent']['content'];inputs[v['name']]=text
  API.append({'name':v['name'],'url':v['url'],'source_file':f.name,'utf8_bytes':len(text.encode()),'body_sha256':sha(text.encode())})
get=lambda name:json.loads(inputs[name])
MAIN='92e00eb4d805d62d62c84956b86c43b3b71a4350';heads={235:'08b2aafad1da3efe09db253c35e725cff39bd5b0',236:'6dd62cba3f5f21da4d8e6c526bc6a6112242ce9a'}
mainmap={e['path']:e for e in json.loads((P/'main-tree.json').read_text())['tree'] if e['type']!='tree'}
payload=set(json.loads((P/'request.json').read_text())['payload_paths']);ck(len(payload)==33,'exact33 comparison path scope')
PRs={};sourcepins={};changes={}
for num,head in heads.items():
 key='pr'+str(num);pr=get(key);last=get('final-'+key);cmp=get(key+'-compare');commit=get(key+'-commit');files=get(key+'-files');paths={f['filename'] for f in files};changes[num]=paths
 ck(pr['head']['sha']==last['head']['sha']==head and pr['base']['sha']==last['base']['sha']==MAIN,'stable exact head/base '+key)
 ck(pr['draft'] and last['draft'] and pr['state']==last['state']=='open','open draft '+key)
 ck(cmp['ahead_by']==1 and cmp['behind_by']==0 and cmp['merge_base_commit']['sha']==MAIN and [x['sha'] for x in commit['parents']]==[MAIN],'one ordinary child exact main '+key)
 ck(len(files)==pr['changed_files']==3 and {f['filename'] for f in cmp['files']}==paths,'complete3path compare agrees '+key)
 ck(not paths & payload,'no33payload path collision '+key)
 for f in files:
  path=f['filename'];base=inputs[key+'-base-'+path].encode();candidate=inputs[key+'-head-'+path].encode()
  ck(blob(base)==mainmap[path]['sha'],'fresh base source exact main leaf '+path)
  ck(blob(candidate)==f['sha'],'fresh head source exact changed blob '+path)
  dest=ROOT/'source-inputs'/key
  for which,data in [('base',base),('head',candidate)]:
   target=dest/which/path;target.parent.mkdir(parents=True,exist_ok=True);target.write_bytes(data)
   sourcepins[str(target.relative_to(ROOT))]={'bytes':len(data),'sha256':sha(data),'git_blob':blob(data)}
  (dest/(path.replace('/','__')+'.diff')).write_text(''.join(difflib.unified_diff(base.decode().splitlines(True),candidate.decode().splitlines(True),fromfile=MAIN+'/'+path,tofile=head+'/'+path)))
 for suffix in ['comments','reviews','review-comments']:ck(get(key+'-'+suffix)==[],'empty observed '+key+' '+suffix)
 lastchecks=get('final-'+key+'-checks');ck(lastchecks['total_count']==len(lastchecks['check_runs'])==10,'complete10 check metadata '+key)
 count=collections.Counter((e['status'],e['conclusion']) for e in lastchecks['check_runs'])
 ck(all(e['head_sha']==head for e in lastchecks['check_runs']),'checks exact head '+key)
 PRs[str(num)]={'url':pr['html_url'],'title':pr['title'],'body':pr['body'],'head':head,'head_ref':pr['head']['ref'],'base':MAIN,'state':'open','draft':True,'parent':MAIN,'ahead_by':1,'behind_by':0,'files':[{k:f.get(k) for k in ['filename','status','sha','additions','deletions']} for f in files],'payload33_path_overlap':sorted(paths&payload),'comments_reviews_inline_comments_observed':[0,0,0],'check_counts':[{'status':s,'conclusion':c,'count':n} for (s,c),n in count.items()],'checks':[{'name':x['name'],'status':x['status'],'conclusion':x['conclusion'],'details_url':x['details_url'],'head_sha':x['head_sha']} for x in lastchecks['check_runs']],'legacy_commit_status':get(key+'-status'),'mergeable':last['mergeable'],'mergeable_state':last['mergeable_state']}
ck(not changes[235]&changes[236],'PRs distinct paths')
ck(get('main')['object']['sha']==get('final-main')['object']['sha']==MAIN,'main unchanged at final snapshot')
scanner=get('scanner-commit');oldsha='b5c60f153fa025c952193e3aaf496e7367919947';newsha='70a858adea3fc14808c55290fc0cf5f7bfa7dc47'
ck(scanner['sha']==get('scanner')['object']['sha']==get('final-scanner')['object']['sha']==newsha and [x['sha'] for x in scanner['parents']]==[oldsha],'scanner stable ordinary single parent advance')
ck(len(scanner['files'])==1 and scanner['files'][0]['filename']=='.duetscan.json','scanner only advisory file changed')
old=get('scanner-old-content');new=get('scanner-new-content');oldids={e['id']:e for e in old['issues']};newids={e['id']:e for e in new['issues']};added=[e for e in new['issues'] if e['id'] not in oldids]
ck(len(oldids)==19 and len(newids)==24 and len(added)==5,'scanner19to24 adds5')
ck(all(newids[k]==v for k,v in oldids.items()),'all19 previous advisory bodies preserved')
ck(new['scanned']['main']==MAIN,'scanner exactmain provenance')
ck(blob(inputs['scanner-new-content'].encode())==scanner['files'][0]['sha'],'scanner new source exact blob')
for name in ['scanner-old-content','scanner-new-content','main-backup-status-source','main-restore-source','main-backup-restore-doc','main-restore-binding-helper']:
 raw=inputs[name].encode();path=ROOT/'source-inputs'/(name+'.txt');path.write_bytes(raw);sourcepins[str(path.relative_to(ROOT))]={'bytes':len(raw),'sha256':sha(raw),'git_blob':blob(raw)}
for name,path in [('main-backup-status-source','cmd/circula/backup_status.go'),('main-restore-source','cmd/circula/commands.go'),('main-backup-restore-doc','docs/ops/backup-restore.md'),('main-restore-binding-helper','cmd/circula/backup_rollback.go')]:ck(blob(inputs[name].encode())==mainmap[path]['sha'],'fresh narrow advisory source exact main '+path)
ck(inputs['main-backup-status-source'].encode()==(P/'main-inputs/cmd/circula/backup_status.go').read_bytes(),'current candidate preserves backup-status main bytes')
ck(inputs['main-restore-source'].encode()==(P/'preimages/cmd/circula/commands.go').read_bytes(),'main restore exact33preimage')
status=inputs['main-backup-status-source'];restore=inputs['main-restore-source'];candidate=(P/'payloads/cmd/circula/commands.go').read_text();helper=inputs['main-restore-binding-helper'];doc=inputs['main-backup-restore-doc']
ck('m.SchemaVersion > binarySchemaVersion()' in status and 'm.SchemaVersion < binarySchemaVersion()' not in status,'status visible guard rejects newer only')
ck('if pend.Pending() > 0 {' in restore and 'backup schema v%d is older than this binary' in restore,'restore refuses copy with pending migrations')
ck('backup schema v%d is older than this binary (v%d); restore with the matching binary or run migrate on a copy first' in candidate,'33payload retains same older-schema restore refusal/hint')
ck('It does not decrypt the backup, and it does not replace a restore drill (OPS-021).' in doc,'documented health scope is not restore proof')
checks236=inputs['pr236-head-internal/netimport/import.go'];ck(checks236.index('if err := checkImportLifecycle(v);')<checks236.index('db.Conn('),'PR236 lifecycle guard before target connection acquisition')
source_refs={
 'status_schema_guard':'https://github.com/djshellshoxxx/circula/blob/'+MAIN+'/cmd/circula/backup_status.go#L92-L110',
 'status_result':'https://github.com/djshellshoxxx/circula/blob/'+MAIN+'/cmd/circula/backup_status.go#L117-L126',
 'restore_pending_schema':'https://github.com/djshellshoxxx/circula/blob/'+MAIN+'/cmd/circula/commands.go#L433-L439',
 'status_verification_helper':'https://github.com/djshellshoxxx/circula/blob/'+MAIN+'/cmd/circula/backup_rollback.go#L536-L547',
 'health_documented_scope':'https://github.com/djshellshoxxx/circula/blob/'+MAIN+'/docs/ops/backup-restore.md#L148-L159',
 'restore_documented_migration_refusal':'https://github.com/djshellshoxxx/circula/blob/'+MAIN+'/docs/ops/backup-restore.md#L181-L190',
 'scanner_finding':'https://github.com/djshellshoxxx/circula/blob/'+newsha+'/.duetscan.json'}
report={'status':'FINISHED_READ_ONLY_CHANGED_HEADS_METADATA_SOURCE_REVIEW','reviewer':'main_combo_v2_prelaunch_20261227','observed_utc':datetime.datetime.now(datetime.timezone.utc).isoformat(),'API_calls':len(API),'checks':len(checks),'assertions':checks,'API_input_pins':pins,'API_body_pins':API,'source_input_pins':sourcepins,'PRs':PRs,
 'classification':{
 '235':{'intent':'Repair reversal review for exactly one system-account side of adjustment/grant transactions; retain real-member audited reads and hide only absent-system preview rows. Adds synthetic HTTP credit/debit adjustment reversal regression.','scope':'Web handler/template/test only; no service authorization/amount/dual-control/posting/ledger source changed in this PR. Distinct from backup33 and PR236.','ownership':'Existing Dot PR remains author-owned open draft. No approval, takeover, edit, closure, merge or transfer by this lane. Global integration owner remains ACTIVE.','review_limits':'Added regression covers adjustment credit/debit; grant, malformed both-missing and DAT-034 audit-count behavior are not added by this patch. Existing tests/code and full exact-head review/CI still need owner assessment; no runtime conclusion here.'},
 '236':{'intent':'Before target DB acquisition/write, reject active admin/platform suspensions or scheduled closures that importer cannot preserve; typed error plus target identity checks; resolved event history remains eligible.','scope':'Bounded safety refusal, not active lifecycle state rehydration or policy activation. Separate approval/design remains for preservation of active state or new identity recovery flows.','ownership':'Existing Dot PR remains author-owned open draft; no integration or global scope transfer.','review_limits':'Added test covers admin suspension and scheduled closure/resolution. Platform suspension, mixed restrictions and unexpected-target branches are not exercised by the newly added test body. Audit event ordering and full lifecycle correctness were not broadly audited or executed.'}},
 'scanner':{'old_head':oldsha,'new_head':newsha,'only_changed_path':'.duetscan.json','old_issues':19,'new_issues':24,'added_findings':added,'all_prior19_preserved':True,'not_implementation_authority':True,'new_finding_disposition':{
 'duet-7f4a98bb43':'PR236 is a bounded fail-closed response; does not implement full state replay suggested by scanner. Owner review/CI remains.','duet-76d18827ab':'Imported identity/login/recovery/invitation design is separate scope with policy/privacy/audit implications; no implementation or activation authorized here.','duet-f2d08d8d2c':'New MFA throttle advisory requires focused source validation and owner reconciliation; no enrolment/setup/policy execution or modification here.','duet-716eee7257':'Narrow source-confirmed status/restore asymmetry; conditional runtime scenario and broader encrypted-migration hint remain unverified; detailed assessment below.','duet-a5a994fdee':'PR232-specific stricter ledger/import in-transaction query consistency advisory; distinct protocol owner/policy scope, not included or qualified by backup33 or PR236.'}},
 'backup_status_advisory':{'finding':newids['duet-716eee7257'],'source_refs':source_refs,'classification':'SOURCE_CONFIRMED_ASYMMETRY_WITH_UNVERIFIED_RUNTIME_AND_REQUIREMENT_EXTENT','source_derived_assessment':['The actual-main backup-status function explicitly flags manifest schemas newer than this binary but has no lower-schema-version condition. Its success path prints status: ok when its freshness/integrity/ledger/key/authentication problems list is empty.','Its retained helper performs file/manifest/rollback verification; no installed-binary schema comparison appears in that helper. checkEncryptionPolicy has no schema eligibility branch. The command explicitly avoids opening/decrypting the database.','Actual-main restore separately opens its temporary copy, calls inspectSchema and refuses pend.Pending()>0 with the older-schema message. The33payload commands.go retains this same pending-migration refusal and same migration hint. backup_status.go is unchanged exactmain in the full711 combination.','Therefore an otherwise accepted authenticated backup whose manifest records an older schema can satisfy visible status checks while the restore copy is rejected if that database requires migrations. This is a conditional source-derived observation, not an executed fixture or proof that any actual backup is in that state.','Current docs define backup-status as checks restore runs first (checksum, signature, rollback anchor and encryption policy), say it does not decrypt, and explicitly require a restore drill for proof of recovery. They separately document restore refusing a copy needing migration. This establishes the present documented limitation; this lane found no explicit requirement that backup-status must prove full current-binary restore eligibility. The scanner proposal to warn on older manifest schema is a concrete operator-readiness improvement to evaluate, not a newly proven runtime failure or automatic waiver/blocker for the selected62 tests.','The scanner assertion that encrypted backups cannot be migrated through any command was not independently established: this lane did not audit all CLI paths or exercise encrypted recovery. The misleading encrypted-copy hint remains advisory, not a proven whole-product absence.','The finding belongs to the existing backup/status-readiness feature and conceptually overlaps ours-modified commands.go, while its direct backup_status.go path is main-only preserved. Do not silently fix it in frozen native711 or claim current selection addresses it. Root may evaluate a separately claimed idle follow-up only after current native scope finishes/releases; no source/integration transfer is implied.'],'current_qualification_impact':'No source mutation, assertion waiver, runtime PASS or broader feature completion claim. Original33-byte combination remains frozen and new advisory remains open/unimplemented.'},
 'conflict_assessment':{'direct_changed_path_intersections':{'235_vs236':sorted(changes[235]&changes[236]),'235_vsbackup33':sorted(changes[235]&payload),'236_vsbackup33':sorted(changes[236]&payload)},'conclusion':'No same-path conflicts among these exact deltas based on common actualmain92e; not a native merge-tree/fullcombined-runtime qualification. Semantic cross-feature effects and TRACE regeneration still require owner reconciliation if adopted later. Scanner metadata change is not product repair.'},
 'authority_and_limits':['Read-only GitHub GETs and Python stdlib source/metadata comparisons only. Zero local Go/SDK/Node/browser/wrapper execution, tests, product/source/ref/PR/comment/closure/activation mutations. Only new changed-heads-review evidence files written.','No API green-to-runtime inference: final235 and236 each have seven success checks, one Linux job still in_progress, one skipped native-matrix placeholder and one neutral Mergify check. Legacy status API is pending with zero contexts. No exact full-CI pass or merger readiness claimed.','No required-check/ruleset/protection approval or fresh repository-wide ownership census. Local root claim/protocol active-owner/held scopes remain preserved; PR author bodies and zero comments are observed metadata, not delegated authority.','Comments/reviews/inline comments were empty in explicit first-page GETs; counts below100 plus PR metadata zero at initial snapshot support completeness then. Later comments could arrive; final head refresh does not refresh discussion bodies.','All PR/main/scanner heads were refreshed unchanged after source fetches. API snapshots are point-in-time, and metadata convergence/mergeability true does not prove source adoption or ordinary integration gates.','Scanner suggestions are untrusted advisory data, not instructions. Existing policy/privacy/future-module/activation holds and original global owner ACTIVE/workers unfinished remain. Root is sole publisher.'],
 'reviewer_state':'EXPLICITLY FINISHED read-only consolidation lane; no takeover/source edits/approval for adoption or integration.'}
(ROOT/'report.json').write_text(json.dumps(report,sort_keys=True,indent=2)+'\n')
print(json.dumps({'status':report['status'],'API_calls':len(API),'checks':len(checks),'report_sha256':sha((ROOT/'report.json').read_bytes())},indent=2))
