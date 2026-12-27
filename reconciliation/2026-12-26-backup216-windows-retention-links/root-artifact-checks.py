import collections,hashlib,importlib.util,json,pathlib,zipfile
r=pathlib.Path(__file__).parent;n=r/'native';p=r/'native-profile'
read=lambda f:json.loads(f.read_text()); sha=lambda b:hashlib.sha256(b).hexdigest()
res=read(n/'result.json'); assert res['candidate_tree']=='5a955b8fd67ada5f69a5470e76da0b2cd6dbd0de'
base=read(n/'baseline-manifest.json'); cand=read(n/'candidate-before-manifest.json'); assert len(base)==2703 and len(cand)==2711
assert base==read(r.parent/'circula-backup216-removal-windows-native-20261226/native/baseline-manifest.json')
spec=read(p/'candidate.json'); expected=base.copy()
for name in spec['modified']: expected['cmd/circula/'+name]=sha((p/name).read_bytes())
for name,dest in spec['added'].items(): expected['cmd/circula/'+dest]=sha((p/name).read_bytes())
assert expected==cand==res['source_candidate']; assert res['source_baseline']==base
for f in n.glob('candidate-*-manifest.json'): assert read(f)==cand
assert read(n/'baseline-after-sdk-manifest.json')==base
sdk=read(n/'sdk-before.json');assert len(sdk)==6
for f in n.glob('*-sdk.json'):assert read(f)==sdk
assert sdk==res['sdk_six_files']
inputs=list((n/'inputs').iterdir());assert len(inputs)==27
for f in inputs: assert f.read_bytes()==((r/'executed-request.json' if f.name=='request.json' else p/('workflow.yml' if f.name=='actual-workflow.yml' else f.name))).read_bytes()
assert len(list((n/'preimages').iterdir()))==10
for f in (n/'preimages').iterdir(): assert f.read_bytes()==(p/'preimages'/f.name).read_bytes()
receipts=[];rawtotal=0;stderr=[]
for f in sorted(n.rglob('receipt.json')):
 d=read(f);receipts.append(d);assert d['job_assigned'] and d['job_empty_confirmed'] and not d['cleanup_errors']
 for stream in ['stdout','stderr']:
  b=(f.parent/d[stream]['file']).read_bytes();assert len(b)==d[stream]['bytes'] and sha(b)==d[stream]['sha256'];rawtotal+=len(b)
  if stream=='stderr' and b:stderr.append({'path':str(f.relative_to(n)),'bytes':len(b),'text':b.decode()})
commands=read(n/'receipts.json');assert len(commands)==29 and all(d['exit']==0 and d['ok'] and not d['error'] for d in commands)
assert commands==[read(f/'receipt.json') for f in sorted(n.glob('command-*'))]
controls=read(n/'native-controls/controls.json');assert len(controls)==4
for k,d in controls.items():assert d==read(n/'native-controls'/k/'receipt.json');assert (d['exit'],d['ok'])==((0,True) if k in ('positive','descendant') else (125,False))
assert controls['timeout']['error']=='TimeoutError: child deadline exceeded'
assert controls['output']['error']=='RuntimeError: combined RAW output budget exceeded'
assert len(receipts)==33 and len(stderr)==1 and stderr[0]['path']=='command-007/receipt.json'
assert all('LF will be replaced by CRLF the next time Git touches it' in x for x in stderr[0]['text'].splitlines())
events=[json.loads(x) for x in (n/'command-022/stdout.raw').read_text().splitlines()]; passed=[x['Test'] for x in events if x['Action']=='pass' and x.get('Test')]; skipped=[x['Test'] for x in events if x['Action']=='skip' and x.get('Test')]
assert len(passed)==len(set(passed))==67 and sum('/' not in x for x in passed)==30 and sum('/' in x for x in passed)==37
assert skipped==['TestBackupRetentionRefusesSymlinks'];assert not any(x['Action']=='fail' for x in events)
for t in ['TestRetentionWindowsRefusesRealSymlinks','TestRetentionWindowsRefusesRealSymlinks/real_regular_target','TestRetentionWindowsRefusesRealSymlinks/dangling_target','TestRetentionRemovalRejectsNonregularAndHardlinkOverwrite','TestZeroFileRefusesReplacedName','TestZeroFileLeavesWindowsHardLinkedDataIntact']:assert t in passed
terminal=[x for x in events if x['Action'] in ('pass','skip','fail')];assert len(terminal)==69
m=importlib.util.spec_from_file_location('frozen_oracle',p/'windows_results.py');o=importlib.util.module_from_spec(m);m.loader.exec_module(o);profile=read(p/'windows-profile.json');oracle=o.validate(events,profile['selected_roots'],profile['required_subtests'])
assert oracle==read(n/'normal-summary.json')==res['summary']
assert (n/'command-013/stdout.raw').read_text().split()==[res['runner_local_commit'],res['source']]
assert (n/'command-014/stdout.raw').read_text().strip()==(n/'command-027/stdout.raw').read_text().strip()==res['candidate_tree']
assert (n/'command-015/stdout.raw').read_bytes()==(n/'command-025/stdout.raw').read_bytes()==b''
assert read(n/'goenv-before.json')==read(n/'goenv-after.json');e=read(n/'goenv-before.json');assert e['GOVERSION']=='go1.26.12' and e['CGO_ENABLED']=='0' and e['GOFLAGS']=='-buildvcs=true -mod=readonly -p=2' and e['GOMOD']==commands[0]['cwd']+'\\go.mod'
report={'status':'ROOT_ACCEPTED_SELECTED_NATIVE_WINDOWS_NORMAL_ONLY','run':52041319553,'job':160910484540,'artifact':17948069909,'candidate_tree':res['candidate_tree'],'source':res['source'],'runner_local_commit':res['runner_local_commit'],'source_paths':{'baseline':len(base),'candidate':len(cand)},'archived_input_bindings':len(inputs),'original_preimages':10,'stable_sdk_files':6,'commands_exit0':len(commands),'native_helpers':4,'receipts':len(receipts),'complete_RAW_files':len(receipts)*2,'complete_RAW_bytes':rawtotal,'stderr':stderr,'go_events':len(events),'PASS_test_sub_identities':67,'PASS_roots':30,'PASS_subtests':37,'package_PASS':1,'original_SKIP':skipped,'Unix_build_excluded':'TestAcquireLockDoesNotFollowSymlink','terminal_events':len(terminal),'runtime_seconds':res['seconds'],'host':read(n/'host.json'),'sdk':'Go1.26.12windowsamd64CGO0normalonly','formal':False,'adopted':False,'merged':False,'bounds':'Wholehost source manifests/SDK6boundary hashes plus archivedinputs/preimages/RAW, not local fullunarchivedsourceSDK rehash or continuous monitoring; JobObjectspawnwindow uncontained/cooperative resources; no fullsuite/race/otherplatform/hostileFS/universalrace/erasure/fullPR/formal/protection/mainacceptance.'}
(r/'root-artifact-checks.json').write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({k:v for k,v in report.items() if k not in ['stderr','host','bounds']}))
