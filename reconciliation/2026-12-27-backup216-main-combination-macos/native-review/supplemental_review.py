"""Additional passive original-log/resource/accounting reconciliation. No native actions."""
import guard
import json,math,os,re,sys,traceback
from pathlib import Path
from source_helpers import sha,require,object_id,MAIN
from datetime import datetime,timezone
from event_oracle import PACKAGE,validate_events
from passive_macho import parse as parse_macho

def audit(capture,review):
    evidence=capture/'original-native'
    data=lambda name:json.loads((evidence/name).read_bytes())
    result=data('result.json');rows=data('receipts.json');env=data('environment.json')
    contract=json.loads((review/'frozen-contract.json').read_bytes())
    pins=lambda:{n:sha((review.parent/'writer'/n).read_bytes()) for n in contract['pins']}
    before=pins();require(before==contract['pins'],'all92 writer frozen pins before supplement')
    original=json.loads((review/'attempts/003/report.json').read_bytes())
    require(original['status']=='PASS_PASSIVE_ORIGINAL_MAC711_SELECTED_NORMAL_RACE' and len(original['checks'])==14 and all(c['ok'] for c in original['checks']),'all14 actual original checks required')
    log=(capture/'original-job.log').read_text();logged=[]
    for line in log.splitlines():
        try:obj=json.loads(line.split(' ',1)[1])
        except (ValueError,IndexError):continue
        if type(obj) is dict and 'command' in obj:logged.append(obj)
    require(logged==rows,'all118 full log receipt objects exactly equal original receipts')
    flat={p.name for p in evidence.iterdir() if p.is_file() and re.fullmatch(r'[0-9]+\.(stdout|stderr)',p.name)}
    require(flat=={r[s]['file'] for r in rows for s in ('stdout','stderr')},'complete flat RAW files exactly indexed')
    require(data('launch.json')==dict(rows[-1],state='completed'),'last launch completed exact final receipt')
    for r in rows:
        journal=r['cleanup_journal']
        require(any(j.get('stage')=='final_reap' and j.get('result')=='direct_child_reaped' and j.get('exit')==r['exit'] for j in journal),'each direct child original final reap')
        require(any(j.get('stage')=='final_group_probe' and j.get('result')=='group_absent' for j in journal),'each original final group absence')
        require(any(j.get('stage')=='final_group_probe_grace' and j.get('result')=='group_drained' for j in journal),'each original final group drain')
    controls=data('native-controls-summary.json');controlled=[(i,r) for i,r in enumerate(rows) if r['control']]
    require(len(controlled)==4 and controls['product_tests'] is False,'exact4 controls excluded from product')
    for c,(index,r) in zip(controls['controls'],controlled):
        require(c==dict(kind=r['control'],receipt=index,exit=r['exit'],reason=r['reason'],group_empty_confirmed=True,ok=r['ok']),'full native control summary equals receipt')
        fixture=Path(env['qualification']['GIT_WORK_TREE']).parent/'tools'/contract['prepared_request']['prefix']/'native_controls.py'
        expected=[env['host']['executable'],'-I',str(fixture),'--fixture',r['control'],str(Path(env['qualification']['GOTMPDIR'])/'native-controls')]
        require(r['command']==expected and r['cwd']==env['qualification']['GIT_WORK_TREE'],'exact pinned native fixture argv and root cwd')
    obs=[json.loads(line) for line in (evidence/'capacity-observations.jsonl').read_bytes().splitlines()]
    require(all(type(r['seconds']) in (int,float) and math.isfinite(r['seconds']) and r['seconds']>=0 for r in obs),'finite observation receipt times')
    minimum={k:min(r['capacity'][k] for r in obs) for k in ('disk','memory')}
    require(result['minimum']==minimum,'all indexed original observations exactly explain result minima')
    require(all(r['capacity']['disk']>=512<<20 and r['capacity']['memory']>=2<<30 for r in obs),'all original observations above cooperative abort thresholds')
    workflow=data('workflow-admission.json');admission=data('admission.json')
    require(workflow['capacity']==obs[0]['capacity'] and admission==obs[1]['capacity'],'preSDK and runtime admission match original indexed observations')
    for capacity in (workflow['capacity'],admission):require(capacity['disk']>=1<<30 and capacity['memory']>=7<<29,'1GiB disk and3.5GiB free+inactive admission heuristic')
    require(workflow['request_sha256']==contract['target_OPEN_request_sha256'] and workflow['workflow_sha256']==contract['pins']['workflow.yml'],'preSDK admitted exact request/workflow')
    host=env['host']['uname'];require(host[0]=='Darwin' and host[4]=='x86_64','original Darwin x86_64 host observation')
    log_payloads=[line.split(' ',1)[1] for line in log.splitlines() if ' ' in line]
    at=log_payloads.index('##[group]Operating System');os_log=log_payloads[at+1:at+4]
    require(os_log[0]=='macOS' and os_log[1].startswith('15.'),'original log macOS15 OS presentation')
    at=log_payloads.index('##[group]Runner Image');image_log=log_payloads[at+1:at+3]
    require(image_log[0]=='Image: macos-15','original log macos15 image')
    product_metrics={}
    for mode in ('normal','race'):
        meta=data(mode+'-binary.json');raw=(evidence/('qualified-'+mode+'.test')).read_bytes();parsed=parse_macho(raw)
        require(meta['passive_MachO']==parsed and meta['race']==(mode=='race') and meta['retained_executable']=='qualified-'+mode+'.test','all original passive MachO fields/mode/executable match full retained decoder')
        candidates=[r for r in rows if r['command'][0].endswith('/test2json') and PACKAGE in r['command'] and r['command'][4].endswith('qualified-'+mode+'.test')]
        require(len(candidates)==1,'single actual mode runtime');r=candidates[0]
        events=[json.loads(line) for line in (evidence/r['stdout']['file']).read_bytes().splitlines()]
        validate_events(events,data('inputs/admission-contract.json'))
        product_metrics[mode]=dict(bytes=len(raw),sha256=sha(raw),load_commands=parsed['load_commands'],runtime_receipt=r['stdout']['file'],runtime_seconds=r['seconds'],events=len(events),RUN=sum(e.get('Action')=='run' for e in events),PASS=sum(e.get('Action')=='pass' and bool(e.get('Test')) for e in events),package_PASS=sum(e.get('Action')=='pass' and not e.get('Test') for e in events))
    binding=data('formatter-binding.json');parsed=parse_macho((evidence/'retained-formatter/test2json').read_bytes())
    require(binding['passive_MachO']==parsed,'full original formatter MachO decoder metadata')
    final=data('final-integrity.json');vcs=data('vcs-binding-current.json')
    require(final['vcs']['expected_head']==vcs['head'] and final['vcs']['expected_committer_utc_RFC3339']==vcs['committer_utc_RFC3339'] and final['vcs']['expected_module_version']==vcs['expected_module_version'],'final passive Git expected identity/time/version')
    phases=sorted(evidence.glob('phase-binding-*.json'));require(len(phases)==9,'all9 exact original phases')
    initial=json.loads((evidence/'phase-binding-01-before-combination.json').read_bytes())['vcs']
    for p in phases:
        phase=json.loads(p.read_bytes())
        bound=phase['vcs'];early=p.name in ('phase-binding-01-before-combination.json','phase-binding-01b-formatter-ready.json')
        reference=initial if early else vcs
        require({k:v for k,v in bound.items() if k!='commit_raw_receipt'}=={k:v for k,v in reference.items() if k!='commit_raw_receipt'},'all stable phase Git binding fields')
        require(bound['head']==(MAIN if early else vcs['head']),'exact sole MAIN-to-candidate phase transition')
        commit=rows[bound['commit_raw_receipt']];raw=(evidence/commit['stdout']['file']).read_bytes()
        require(commit['command']==['git','cat-file','commit',bound['head']] and object_id('commit',raw)==bound['head'] and sha(raw)==bound['commit_raw_sha256'],'each phase independently indexed original raw Git commit')
        epoch=int(re.findall(rb'^committer .+ ([0-9]+) [+-][0-9]{4}$',raw.split(b'\n\n',1)[0],re.M)[0]);stamp=datetime.fromtimestamp(epoch,timezone.utc)
        require(bound['committer_epoch']==epoch and bound['committer_utc_RFC3339']==stamp.strftime('%Y-%m-%dT%H:%M:%SZ') and bound['expected_module_version']=='v0.0.0-'+stamp.strftime('%Y%m%d%H%M%S')+'-'+bound['head'][:12],'each phase committer-derived UTC pseudoversion')
        require(rows[bound['commit_raw_receipt']-2]['command']==['git','tag','--list'] and (evidence/rows[bound['commit_raw_receipt']-2]['stdout']['file']).read_bytes()==b'' and rows[bound['commit_raw_receipt']-1]['command']==['git','show','-s','--format=%ct','HEAD'] and (evidence/rows[bound['commit_raw_receipt']-1]['stdout']['file']).read_text().strip()==str(epoch),'each phase original empty tags and committer time receipt')
        require(phase['formatter_copy']==(None if p.name=='phase-binding-01-before-combination.json' else binding['retained_copy']),'phase formatter copy path')
    require(result['native_selected_test_body_started'] is True and result['retained_formatter_executed'] is True and result['runner_local_commit_published'] is False and result['main']==contract['prepared_request']['main'],'complete original final actual execution/private parent accounting')
    require(result['native_controls']==[r['control'] for _,r in controlled],'original final control accounting')
    require(all(p.stat().st_mode&0o777==0o600 for p in evidence.rglob('*') if p.is_file()),'original extracted retained files remain exact0600')
    after=pins();require(after==before,'all92 writer frozen pins after supplement')
    return dict(status='PASS_SUPPLEMENTAL_PASSIVE_ORIGINAL_RECONCILIATION',primary_report_sha256=sha((review/'attempts/003/report.json').read_bytes()),writer_pins_unchanged=True,commands=len(rows),full_log_receipts_equal=True,flat_RAW_files=len(flat),all_cleanup_journals_final_reap_and_group_absent=True,controls=[dict(kind=r['control'],receipt=i,exit=r['exit'],reason=r['reason'],stdout_bytes=r['stdout']['bytes'],seconds=r['seconds']) for i,r in controlled],observations=dict(children=len(obs),stdout_bytes=sum(r['stdout']['bytes'] for r in obs),stderr_bytes=sum(r['stderr']['bytes'] for r in obs),min_stdout_bytes=min(r['stdout']['bytes'] for r in obs),max_stdout_bytes=max(r['stdout']['bytes'] for r in obs),min_record_seconds=min(r['seconds'] for r in obs),max_record_seconds=max(r['seconds'] for r in obs),page_sizes=sorted({r['capacity']['page_size'] for r in obs}),minimum=minimum,maximum={k:max(r['capacity'][k] for r in obs) for k in ('disk','memory')},workflow_admission=workflow['capacity'],runtime_admission=admission,all_above_abort_thresholds=True,admission_disk_bytes=1<<30,admission_memory_heuristic_bytes=7<<29,abort_disk_bytes=512<<20,abort_memory_heuristic_bytes=2<<30),products=product_metrics,final_group_counts={k:len(v.get('actual',{})) for k,v in final.items()},workflow_final_schema='mismatches-only; actual workflow bytes retained and phases bind SHA',phases=len(phases),result_seconds=result['seconds'],host=dict(uname=host,original_log_OS=os_log,original_log_image=image_log,note='macOS product version comes from original job log; Darwin kernel release comes from original host uname. They are distinct observations.'),native_code_executed=False,shared_implementation_limit='MachO/event/vm parsers remain source-identical passive copies, not independent decoder implementations or hostile-runner attestation.',resource_limit='free+inactive is a heuristic, not immediate availability/MemAvailable/reservation. Runtime900s/root1800s/job40min,0.2s polls,128MiB output/700MiBGo memory and2s vm child timeout/65536-byte postcapture guard are cooperative/source-derived; receipt times include overhead.')

def main():
    os.umask(0o077);review=Path(__file__).resolve().parent;capture=Path(sys.argv[1]).resolve();attempt=review/'supplemental-attempts'/sys.argv[2]
    require(sys.argv[2].isalnum(),'fresh alphanumeric supplement attempt');attempt.mkdir(parents=True,exist_ok=False)
    (attempt/'script.py').write_bytes(Path(__file__).read_bytes())
    try:report=audit(capture,review)
    except BaseException as exc:
        (attempt/'stderr.raw').write_text(traceback.format_exc());report=dict(status='FAIL_SUPPLEMENTAL_PASSIVE',error=repr(exc))
    report.update(forbidden_actions=guard.denied,native_code_executed=False,python=sys.version,script_sha256=sha(Path(__file__).read_bytes()))
    if guard.denied:report['status']='FAIL_FORBIDDEN_ACTION'
    (attempt/'report.json').write_text(json.dumps(report,indent=2,sort_keys=True)+'\n')
    print(json.dumps(dict(status=report['status'],report_sha256=sha((attempt/'report.json').read_bytes()))))
    return 0 if report['status']=='PASS_SUPPLEMENTAL_PASSIVE_ORIGINAL_RECONCILIATION' else 1

if __name__=='__main__':raise SystemExit(main())
