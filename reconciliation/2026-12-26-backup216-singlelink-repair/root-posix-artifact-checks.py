import hashlib,json,pathlib,runpy,sys
r=pathlib.Path(__file__).parent;n=r/sys.argv[1];p=r/sys.argv[2];out=r/sys.argv[3]
read=lambda f:json.loads(f.read_text());sha=lambda b:hashlib.sha256(b).hexdigest()
res=read(n/'result.json');assert res['candidate_tree']=='942eb30bec25c5a236aaeb8d6af31b91702f837a' and res['native_go_test_commands_attempted']==2 and res['runner_local_only'] and not res['published']
m=runpy.run_path(str(p/'qualify.py'),run_name='root_passive_source_review');receipts=read(n/'receipts.json');raw=0
for x in receipts:
 assert x['group_empty_confirmed'] and not x['cleanup_errors']
 for stream in ('stdout','stderr'):
  b=(n/x[stream]['file']).read_bytes();assert len(b)==x[stream]['bytes'] and sha(b)==x[stream]['sha256'];raw+=len(b)
 assert x['stderr']['bytes']==0
assert len(receipts)==res['commands'];controls=read(n/'native-controls-summary.json');assert controls['status']=='PASS_FOUR_NATIVE_PROCESS_GROUP_CONTROLS' and len(controls['controls'])==4
for c in controls['controls']:
 x=receipts[c['receipt']];assert x['group_empty_confirmed'];assert (x['exit'],x['ok'])==((0,True) if c['kind'] in ('positive','descendant') else (-15,False))
 assert x['accepted_expected_control']==(c['kind'] in ('deadline','output'))
product=[x for x in receipts if x['control'] is None];assert len(product)==len(receipts)-4 and all(x['exit']==0 and x['ok'] for x in product)
env=read(n/'environment.json');assert env['CGO_ENABLED']=='1' and env['GOFLAGS']=='-buildvcs=true -mod=readonly -p=2';assert all(x['cwd']==env['GIT_WORK_TREE'] for x in receipts)
base=read(n/'baseline-before-manifest.json');cand=read(n/'candidate-before-manifest.json');assert len(base)==2703 and len(cand)==2710
for f in n.glob('candidate-*-manifest.json'):assert read(f)==cand
expected={k:v['sha256'] for k,v in base.items()}
for dest,filename,_ in m['PAYLOADS']:expected[dest]=sha((p/filename).read_bytes())
assert expected=={k:v['sha256'] for k,v in cand.items()}
final=read(n/'final-integrity.json');assert not final['inputs_mismatches'] and not final['tools_mismatches'] and not final['source_mismatches'];assert len(final['source'])==2710 and {k:v['sha256'] for k,v in final['source'].items()}==expected
inputs=list((n/'inputs').iterdir());assert len(inputs)==32
for f in inputs:
 expected_path=p/('preimages/'+f.name.removeprefix('baseline-') if f.name.startswith('baseline-') else 'workflow.yml' if f.name=='actual-workflow.yml' else 'executed-request.json' if f.name=='request.json' else f.name)
 assert f.read_bytes()==expected_path.read_bytes()
assert len(final['inputs'])==21 and len(final['tools'])==6
for name,meta in final['inputs'].items():assert meta['sha256']==sha((n/'inputs'/name).read_bytes())
before_tools=read(n/'tools-before.json');after_tools=read(n/'tools-after.json');assert before_tools['sdk']==after_tools['sdk'] and before_tools['goenv']==after_tools['goenv'];assert before_tools['controller_sha256']==sha((p/'qualify.py').read_bytes());assert after_tools['inputs']=={k:v['sha256'] for k,v in final['inputs'].items()}
commit=read(n/'candidate-commit.json');assert commit['head']==res['candidate_head'] and commit['tree']==res['candidate_tree'] and commit['buildvcs'] is True
req=set(m['SELECTED_TESTS'])|set(m['REQUIRED_SUBTESTS']);assert len(req)==58
summaries=[]
for x in receipts:
 if 'test' not in x['command'] or '-json' not in x['command']:continue
 a=[json.loads(line) for line in (n/x['stdout']['file']).read_text().splitlines()];passes=[e['Test'] for e in a if e['Action']=='pass' and e.get('Test')];assert len(passes)==len(set(passes))==58 and set(passes)==req
 assert not any(e['Action'] in ('skip','fail') for e in a);assert sum(e['Action']=='pass' and not e.get('Test') for e in a)==1
 assert 'TestZeroFileRefusesReplacedName' in passes
 m['RECEIPTS'][:]=[x]
 s=m['validate_pass_events']((n/x['stdout']['file']).read_text(),m['SELECTED_TESTS'],x['exit'],True);summaries.append({'mode':'race' if '-race' in x['command'] else 'normal','events':len(a),'roots':sum('/' not in z for z in passes),'subtests':sum('/' in z for z in passes),'package_PASS':1,'oracle':{'validated':True,'events':len(s[0]),'terminals':len(s[1]),'RAW_sha256':sha((n/x['stdout']['file']).read_bytes())}})
assert sorted(x['mode'] for x in summaries)==['normal','race']
report={'status':'ROOT_ACCEPTED_SELECTED_POSIX_NORMAL_RACE_ONLY','folder':str(n),'source':res['baseline_head'],'candidate':res['candidate_tree'],'runner_local_commit':res['candidate_head'],'receipts':len(receipts),'product_commands_exit0':len(product),'native_helpers':4,'complete_RAW_files':len(receipts)*2,'complete_RAW_bytes':raw,'stderr_bytes':0,'summaries':summaries,'baseline_paths':2703,'candidate_paths':2710,'archived_inputs_including10preimages':32,'stable_final_input_files':21,'stable_SDK6':6,'seconds':res['seconds'],'minimum':res['minimum'],'source_adopted':False,'formal':False,'main_merge':False,'bounds':'Selected native mode only; hostsource/SDK6boundarymetadata plus archivedbytes/RAW not localfullunarchivedsource/allSDK/continuousmonitoring. Cooperativepolling/groupcontainment noreservation/hardcap/escapeguarantee. No fullsuite/formal/protection/deployment/adoption.'}
out.write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({k:v for k,v in report.items() if k not in ['summaries','bounds']}))
