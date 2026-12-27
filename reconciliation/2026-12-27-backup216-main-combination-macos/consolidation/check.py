#!/usr/bin/env python3
"""Independent byte/record assessment. No artifact or controller imports."""
import sys, os, pathlib, json, hashlib, io, zipfile, struct, re, stat, datetime, collections, traceback

ROOT=pathlib.Path('/workspace/scratch/7b1543290b2c/circula-backup216-main-combination-macos-20261227')
OUT=pathlib.Path(__file__).resolve().parent
CAP=ROOT/'original-native-capture'
N=CAP/'original-native'
sys.stdout=open(OUT/'stdout.txt','x',encoding='utf-8')
sys.stderr=open(OUT/'stderr.txt','x',encoding='utf-8')
DENIED=[]
def audit(event,args):
    forbidden=event.startswith(('subprocess.','socket.','ctypes.')) or event in ('os.system','os.fork','os.forkpty','os.posix_spawn','os.spawn','os.exec','os.kill','os.killpg','signal.pthread_kill')
    if event=='import' and any(str(args[0]).startswith(x) for x in ('subprocess','socket','ctypes','signal','qualify_macos','runtime','native_controls','formatter_fixture','macho_buildinfo')): forbidden=True
    if event=='open':
        path,mode,flags=args
        writing=(isinstance(mode,str) and any(x in mode for x in 'wax+')) or (isinstance(flags,int) and bool(flags & (os.O_WRONLY|os.O_RDWR|os.O_CREAT|os.O_TRUNC)))
        if writing and (not isinstance(path,(str,bytes,os.PathLike)) or not pathlib.Path(path).resolve().is_relative_to(OUT)): forbidden=True
    if event in ('os.remove','os.rename','os.rmdir','os.chmod','os.mkdir','os.link','os.symlink','os.truncate'): forbidden=True
    if forbidden:
        DENIED.append(event); raise RuntimeError('guard denied '+event)
sys.addaudithook(audit)
INPUTS={};CHECKS=[];REPORT={'assessment':'independent passive byte/record consolidation; not a third full MachO decoder','status':'RUNNING'}
def read(p):
    p=pathlib.Path(p); b=p.read_bytes(); k=str(p)
    meta={'bytes':len(b),'sha256':hashlib.sha256(b).hexdigest()}
    if k in INPUTS: assert INPUTS[k]==meta,('input changed',k)
    INPUTS[k]=meta
    return b
def J(p): return json.loads(read(p))
def ok(name, condition, detail=None):
    CHECKS.append({'check':name,'pass':bool(condition),'detail':detail})
    if not condition: raise AssertionError(name+': '+repr(detail))
def record(p):
    b=read(p);return {'bytes':len(b),'sha256':hashlib.sha256(b).hexdigest()}
def gitobj(kind,b): return hashlib.sha1(kind.encode()+b' '+str(len(b)).encode()+b'\0'+b).hexdigest()
def tree(entries):
    nested={}
    for p,(mode,oid) in entries.items():
        d=nested; parts=p.split('/')
        for x in parts[:-1]: d=d.setdefault(x,{})
        assert parts[-1] not in d
        d[parts[-1]]=(mode,oid)
    def emit(d):
        seq=[]
        for name,val in d.items():
            if isinstance(val,dict): seq.append((name+'/',b'40000 '+name.encode()+b'\0'+bytes.fromhex(emit(val))))
            else: seq.append((name,val[0].encode()+b' '+name.encode()+b'\0'+bytes.fromhex(val[1])))
        return gitobj('tree',b''.join(v for k,v in sorted(seq,key=lambda q:q[0].encode())))
    return emit(nested)
def entries(man): return {p:(v['git_mode'],v['git_blob']) for p,v in man.items()}
def lstree(b):
    d={}
    for line in b.split(b'\0'):
        if not line:continue
        left,path=line.split(b'\t',1);mode,typ,oid=left.decode().split()
        assert typ=='blob' and path.decode() not in d
        d[path.decode()]=(mode,oid)
    return d
try:
    # Inert source/contract reading, without evaluating code or loading local modules.
    for p in ['README.md','native-review/README.md','native-review/frozen-contract.json','writer/qualify_macos.py','writer/runtime.py','writer/workflow.yml','writer/writer-freeze-002.json']:
        read(ROOT/p)
    ident=J(CAP/'identity.json');api=[J(CAP/f'native-api-{i}.json') for i in range(5)]
    run=api[0];job=api[1]['jobs'][0];art=api[3]['artifacts'][0]
    launch='04bb6b7c53bfd95ab5a45faa6a5db2dd3e698e95'
    ok('same original run/job/artifact terminal identities',run['id']==52120568543 and run['head_sha']==launch and run['run_attempt']==1 and run['status']=='completed' and run['conclusion']=='success' and job['id']==161164240625 and job['run_id']==run['id'] and job['head_sha']==launch and job['run_attempt']==1 and job['conclusion']=='success' and art['id']==17981502358 and art['workflow_run']['id']==run['id'] and art['workflow_run']['head_sha']==launch and not art['expired'])
    ok('complete paginated jobs/artifacts',api[1]['total_count']==api[2]['total_count']==1 and api[2]['jobs']==[] and api[3]['total_count']==api[4]['total_count']==1 and api[4]['artifacts']==[])
    ok('all job steps terminal success',all(x['status']=='completed' and x['conclusion']=='success' for x in job['steps']))
    zb=read(CAP/'original-original.zip');zh=hashlib.sha256(zb).hexdigest();om=J(CAP/'original-manifest.json')
    ok('archive API/original manifest exact bytes',len(zb)==art['size_in_bytes']==om['archive_bytes']==46237545 and art['digest']=='sha256:'+zh and zh==om['sha256']=='b5b3958e21f4685493181f8b11631dc39e46df31e0894cad6408d2f31252d58e')
    archive=zipfile.ZipFile(io.BytesIO(zb)); names=archive.namelist()
    ok('unique safe archive CRC members',len(names)==len(set(names))==4161 and all(not p.startswith('/') and '..' not in pathlib.PurePosixPath(p).parts and not p.endswith('/') for p in names) and archive.testzip() is None)
    local={str(p.relative_to(N)) for p in N.rglob('*') if p.is_file()}
    ok('archive exact extracted path set',set(names)==local)
    for p in names:
        b=read(N/p);ok('archive/extracted byte equality '+p,archive.read(p)==b)
    ev=J(N/'evidence-manifest.json')
    expected={p for p in local if p!='evidence-manifest.json' and pathlib.PurePosixPath(p).parts[0] not in ('cache','modules','tmp')}
    ok('complete manifest top-level-only exclusion',set(ev)==expected and len(ev)==4160)
    for p,v in ev.items():ok('manifest bytes '+p,record(N/p)==v)
    nestedcache=[p for p in ev if p.endswith('/cache/cache.go')]
    ok('both nested cache.go source copies retained',len(nestedcache)==2,nestedcache)
    log=read(CAP/'original-job.log');ok('full original UTF8 BOM log hash/size',len(log)==259843 and hashlib.sha256(log).hexdigest()==ident['job_log_sha256']=='a9f8e18ff12880230dd7dac28fd2f9644a95528a2c993dd5e60c18e868cb20e4' and log.startswith(b'\xef\xbb\xbf'))
    logtext=log.decode('utf-8-sig')
    req=J(N/'inputs/request.json');rawreq=read(ROOT/'executed-request.json')
    ok('exact executed OPEN bytes',rawreq==read(N/'inputs/request.json') and hashlib.sha256(rawreq).hexdigest()==ident['OPEN_request_sha256']=='21ef634c49927514f24fe7f32014bc721ac6e468e0f00faf078422b54ea572c3')
    for p,h in req['pins'].items():ok('retained pinned input '+p,hashlib.sha256(read(N/'inputs'/p)).hexdigest()==h)
    receipts=J(N/'receipts.json')
    ok('118 flat child receipts',len(receipts)==118)
    for i,r in enumerate(receipts):
        for stream in ('stdout','stderr'):
            item=r[stream];ok('receipt RAW '+str(i)+' '+stream,item['file']==f'{i:02d}.{stream}' and record(N/item['file'])=={'bytes':item['bytes'],'sha256':item['sha256']})
        ok('receipt cleanup and no environment overrides '+str(i),r['group_empty_confirmed'] is True and r['cleanup_errors']==[] and r['environment_overrides']=={} and r['error'] is None)
        ok('receipt documented outcome '+str(i),(i in (2,3) and r['exit']==-15 and r['accepted_expected_control'] and r['reason']==('deadline_abort' if i==2 else 'output_budget_abort')) or (i not in (2,3) and r['exit']==0 and r['ok'] and r['reason'] is None))
        ok('recorded final child reap '+str(i),any(x.get('stage')=='final_reap' and x.get('result')=='direct_child_reaped' and x.get('exit')==r['exit'] for x in r['cleanup_journal']))
    controls=J(N/'native-controls-summary.json');ok('four separately retained original controls',[r['control'] for r in receipts[:4]]==['positive','descendant','deadline','output'] and controls['status']=='PASS_FOUR_NATIVE_PROCESS_GROUP_CONTROLS' and controls['product_tests'] is False)
    # Reconstruct actual Git tree hashes solely from leaves and archived byte overlays.
    base=J(N/'baseline-before-manifest.json');pre=J(N/'pretrace-manifest.json');final=J(N/'candidate-final-manifest.json')
    ok('original tree RAW equality',lstree(read(N/'09.stdout'))==entries(base) and lstree(read(N/'23.stdout'))==entries(pre) and lstree(read(N/'28.stdout'))==entries(final))
    ok('recomputed three Git Merkle trees',tree(entries(base))==req['main_tree'] and tree(entries(pre))==req['pretrace_tree'] and tree(entries(final))==req['final_tree'])
    composed=entries(base)
    for p in req['payload_paths']:
        b=read(N/'inputs/payloads'/p);composed[p]=(final[p]['git_mode'],gitobj('blob',b));ok('overlay bytes '+p,record(N/'inputs/payloads'/p)=={k:final[p][k] for k in ('bytes','sha256')})
    ok('33 exact nonTRACE overlays',len(req['payload_paths'])==33 and composed==entries(pre))
    trace=read(N/'inputs/generated-TRACEABILITY.md');composed['docs/TRACEABILITY.md']=('100644',gitobj('blob',trace))
    ok('exact TRACE reuse final composition',len(trace)==332920 and hashlib.sha256(trace).hexdigest()==req['generated_trace_sha256'] and composed==entries(final))
    union=J(N/'inputs/union-proof.json');mainonly=union['main_only_changed']
    ok('all 28 main-only paths preserved',len(mainonly)==28 and all(base[p]==final[p] for p in mainonly))
    changed=[p for p in composed if p not in base or composed[p]!=entries(base).get(p)]
    ok('2729 leaves/34 changes/18 adds/16 modifies',len(base)==2711 and len(final)==2729 and len(changed)==34 and len(set(final)-set(base))==18 and len(set(base)-set(final))==0)
    candidate=J(N/'candidate-commit.json');head=candidate['head'];commit=read(N/'40.stdout')
    ok('ordinary unpublished sole-MAIN candidate',gitobj('commit',commit)==head and candidate['parent']==req['main'] and candidate['tree']==req['final_tree'] and candidate['published'] is False and candidate['runner_local_only'] and re.findall(rb'^parent ([0-9a-f]{40})$',commit,re.M)==[req['main'].encode()] and b'tree '+req['final_tree'].encode()+b'\n' in commit)
    epoch=int(re.search(rb'^committer .* ([0-9]+) [+-][0-9]{4}$',commit,re.M)[1]);utc=datetime.datetime.fromtimestamp(epoch,datetime.timezone.utc);version='v0.0.0-'+utc.strftime('%Y%m%d%H%M%S')+'-'+head[:12]
    ok('raw committer timestamp and empty tag inventories',all(read(N/f'{i:02d}.stdout')==b'' for i in [38,51,65,77,90,102,115]) and all(read(N/f'{i:02d}.stdout').strip()==str(epoch).encode() for i in [39,52,66,78,91,103,116]))
    ok('all candidate commit RAW copies identical',all(read(N/f'{i:02d}.stdout')==commit for i in [53,67,79,92,104,117]))
    env=J(N/'environment.json');q=env['qualification'];source='/Users/runner/work/circula/circula/source';pkg='github.com/djshellshoxxx/circula/cmd/circula'
    ok('explicit root module/Git identity and native Go target',q['GOMOD']==source+'/go.mod' and q['GIT_DIR']==source+'/.git' and q['GIT_WORK_TREE']==source and q['GIT_INDEX_FILE']==source+'/.git/index' and q['GOOS']=='darwin' and q['GOARCH']=='amd64' and q['CGO_ENABLED']=='1' and q['GOFLAGS']=='-buildvcs=true -mod=readonly -p=2' and env['normal_git_configuration'])
    roots=set(req['selected_roots']);subs=set(req['required_subtests']);expectedids=roots|subs
    source_blobs={p:read(N/'inputs/payloads'/p).decode() for p in req['payload_paths'] if p.endswith('_test.go')}
    for p in req['main_input_paths']:
        if p.endswith('_test.go'):source_blobs[p]=read(N/'inputs/main-inputs'/p).decode()
    defined=set(re.findall(r'(?m)^func\s+(Test[A-Za-z0-9_]+)\s*\(t \*testing\.T\)', '\n'.join(source_blobs.values())))
    ok('retained source subset 30 roots; unchanged root via discovery and native tree binding',len(roots)==31 and len(subs)==31 and roots-defined=={'TestAcquireLockDoesNotFollowSymlink'} and 'cmd/circula/lock_symlink_unix_test.go' in final and base['cmd/circula/lock_symlink_unix_test.go']==final['cmd/circula/lock_symlink_unix_test.go'],sorted(roots-defined))
    modefacts={}
    for mode,ri,li,mi in [('normal',69,57,56),('race',94,82,81)]:
        r=receipts[ri];lines=read(N/r['stdout']['file']).splitlines();events=[json.loads(x) for x in lines];passed=[e['Test'] for e in events if e['Action']=='pass' and 'Test' in e];ran=[e['Test'] for e in events if e['Action']=='run' and 'Test' in e]
        ok(mode+' exact 62 unique RUN/PASS identities',len(passed)==len(set(passed))==len(ran)==len(set(ran))==62 and set(passed)==set(ran)==expectedids and all(e.get('Package')==pkg for e in events))
        ok(mode+' package PASS zero SKIP FAIL',sum(e['Action']=='pass' and not e.get('Test') for e in events)==1 and not any(e['Action'] in ('skip','fail') for e in events))
        ok(mode+' actual retained binary discovery',set(read(N/f'{li:02d}.stdout').decode().splitlines())==roots and set(J(N/f'{mode}-test-list.json'))==roots)
        ok(mode+' retained formatter runtime/package cwd',r['cwd']==source+'/cmd/circula' and r['command'][0].endswith('/retained-formatter/test2json') and r['command'][4].endswith('/qualified-'+mode+'.test') and r['command'][-2]=='-test.run')
        binary=J(N/f'{mode}-binary.json');b=read(N/f'qualified-{mode}.test');native=read(N/f'{mi:02d}.stdout').decode()
        ok(mode+' retained binary hash and thin Intel header',len(b)==binary['bytes'] and hashlib.sha256(b).hexdigest()==binary['sha256'] and struct.unpack_from('<II',b)==(0xfeedfacf,0x01000007))
        # A limited independent inline payload location/string check, not full load-command validation.
        offset=binary['passive_MachO']['buildinfo_data_offset'];ok(mode+' exact inline buildinfo marker',b[offset:offset+14]==b'\xff Go buildinf:' and b[offset+14]==8 and b[offset+15]&2)
        def take(at):
            length=0;shift=0
            while True:
                x=b[at];at+=1;length|=(x&127)<<shift;shift+=7
                if not x&128:break
                assert shift<64
            return b[at:at+length],at+length
        gov,at=take(offset+32);module,at=take(at);text=module[16:-16].decode()
        ok(mode+' independent inline payload/native full module record',gov==b'go1.26.12' and text==binary['passive_MachO']['module_text'] and all('\t'+line in native for line in text.splitlines()) and 'mod\tgithub.com/djshellshoxxx/circula\t'+version+'\t' in text and 'build\tvcs.revision='+head in text and 'build\tvcs.modified=false' in text and 'build\tvcs.time='+utc.strftime('%Y-%m-%dT%H:%M:%SZ') in text and 'build\tCGO_ENABLED=1' in text and ('build\t-race=true' in text)==(mode=='race'))
        modefacts[mode]={'events':len(events),'roots':len(roots),'subtests':len(subs),'unique_test_PASS':len(passed),'package_PASS':1,'skip':0,'fail':0,'runtime_seconds':r['seconds'],'binary_bytes':len(b),'binary_sha256':hashlib.sha256(b).hexdigest()}
    # Formatter cache discovery/copy and archived actual SDK sources.
    fb=J(N/'formatter-binding.json');formatter=record(N/'retained-formatter/test2json');ok('formatter retained-copy exact private-cache identity',formatter=={k:fb['original_and_copy'][k] for k in ('bytes','sha256')} and fb['original_and_copy']['sha256'] in fb['original_resolved_path'])
    discoveries=[i for i,r in enumerate(receipts) if r['command'][-3:]==['tool','-n','test2json']]
    ok('four actual supported formatter discoveries',discoveries==[16,68,93,105] and all(read(N/f'{i:02d}.stdout').decode().strip()==fb['original_resolved_path'] for i in discoveries))
    sdkroot=fb['SDK_GOROOT'];actual_sources={str(p.relative_to(N/'formatter-sdk-source')):record(p) for p in (N/'formatter-sdk-source').rglob('*') if p.is_file()}
    ok('42 actual formatter sources archived and hash-bound',len(actual_sources)==42 and all(actual_sources[k[len(sdkroot)+1:]]==v for k,v in fb['source_files'].items()))
    official=['src/cmd/go/internal/tool/tool.go','src/cmd/test2json/main.go','src/cmd/internal/test2json/test2json.go','src/cmd/go/internal/work/build.go','src/cmd/go/internal/cache/cache.go']
    ok('five official formatter source references byte equal',all(read(N/'formatter-sdk-source'/p)==read(N/'inputs/Go-primary'/p) for p in official))
    ready=J(N/'formatter-readiness.json');revents=[json.loads(x) for x in read(N/'18.stdout').splitlines()]
    ok('separate readiness zero product tests',ready['product_tests']==fb['product_tests']==0 and ready['events']==len(revents)==7 and all(e['Package']=='qualification/formatter-readiness' for e in revents))
    # Independent vm_stat arithmetic and original observation stream hashes.
    obs=[json.loads(x) for x in read(N/'capacity-observations.jsonl').splitlines()];mem=[];disk=[]
    for i,o in enumerate(obs):
        ok('observation index/outcome '+str(i),o['observation_index']==i and o['exit']==0 and o['error'] is None and o['command']==['/usr/bin/vm_stat'])
        for st in ('stdout','stderr'):
            v=o[st];ok('observation RAW '+str(i)+' '+st,record(N/v['file'])=={k:v[k] for k in ('bytes','sha256')} and v['bytes']<=65536)
        text=read(N/o['stdout']['file']).decode();page=int(re.search(r'page size of (\d+) bytes',text)[1]);free=int(re.search(r'^Pages free:\s+(\d+)\.$',text,re.M)[1]);inactive=int(re.search(r'^Pages inactive:\s+(\d+)\.$',text,re.M)[1]);c=o['capacity']
        ok('independent vm_stat arithmetic '+str(i),page==c['page_size'] and free==c['page_counts']['Pages free'] and inactive==c['page_counts']['Pages inactive'] and (free+inactive)*page==c['memory'])
        mem.append(c['memory']);disk.append(c['disk'])
    result=J(N/'result.json');ok('1872 full observation records and extrema',len(obs)==result['capacity_observation_children']==1872 and min(mem)==result['minimum']['memory']==5270306816 and min(disk)==result['minimum']['disk']==110365700096)
    integ=J(N/'final-integrity.json');ok('all seven final groups no mismatches',set(integ)=={'binary','formatter','inputs','source','tools','vcs','workflow'} and all(v['mismatches']==[] for v in integ.values()))
    ok('full final source byte/mode binding',all({k:v[k] for k in ('bytes','sha256')}=={k:final[p][k] for k in ('bytes','sha256')} and v['executable']==(final[p]['git_mode']=='100755') and v['regular_nonreparse'] for p,v in integ['source']['actual'].items()) and len(integ['source']['actual'])==2729)
    sdk=J(N/'sdk-before.json');ok('seven fixed SDK records unchanged',len(sdk['files'])==7 and {p:v['sha256'] for p,v in integ['tools']['actual'].items()}==sdk['files'])
    phases={p.name:J(p) for p in sorted(N.glob('phase-binding-*.json'))}
    ok('final candidate VCS recorded identity bound',integ['vcs']['expected_head']==head and integ['vcs']['expected_module_version']==version and integ['vcs']['expected_committer_utc_RFC3339']==utc.strftime('%Y-%m-%dT%H:%M:%SZ'))
    ok('native result concordance',result['candidate_head']==head and result['candidate_tree']==req['final_tree'] and result['status']=='QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_MACOS_NORMAL_RACE' and result['formatter_readiness_product_tests']==0 and result['full_suite'] is False and result['runner_local_commit_published'] is False)
    ok('original log exact macOS image and successful artifact upload',str(art['id']) in logtext and 'Image: macos-15' in logtext and 'has been successfully uploaded! Final size is 46237545 bytes.' in logtext and 'macos-15-intel' in job['labels'])
    ok('private original extraction file modes',all(stat.S_IMODE((N/p).stat().st_mode)==0o600 and not (N/p).is_symlink() for p in local))
    inert=read(N/'inputs/qualify_macos.py').decode()
    ok('reviewed package cwd restoration in finally',"finally:\n        R.SOURCE=root;unchanged=R.ENV==env;R.ENV=env;require(unchanged,'package execution changed ROOT environment')" in inert)
    golist=J(N/'native-go-list.json');module=golist['Module']
    ok('native GoList RAW/full module bindings',golist==J(N/'54.stdout') and golist['Dir']==source+'/cmd/circula' and golist['ImportPath']==pkg and golist['Root']==source and golist['Name']=='main' and module['Dir']==source and module['GoMod']==source+'/go.mod' and module['Path']=='github.com/djshellshoxxx/circula' and module['Main'] is True and module['GoVersion']=='1.26.12' and not golist.get('Incomplete') and not golist.get('Error') and not golist.get('DepsErrors'))
    listedfiles=set();filecounts={}
    for group in ['GoFiles','CgoFiles','TestGoFiles','XTestGoFiles','IgnoredGoFiles']:
        items=golist.get(group,[]);filecounts[group]=len(items);ok('GoList '+group+' unique source paths',len(items)==len(set(items)) and all('/' not in p and 'cmd/circula/'+p in final for p in items));listedfiles.update(items)
    expectedfiles={p.rsplit('/',1)[1] for p in final if p.startswith('cmd/circula/') and p.count('/')==2 and p.endswith('.go')}
    ok('GoList complete package source inventory',listedfiles==expectedfiles)
    ok('SDK environment/version retained final agreement',J(N/'14.stdout')==J(N/'106.stdout')==sdk['goenv'] and read(N/'13.stdout')==read(N/'107.stdout')==b'go version go1.26.12 darwin/amd64\n' and all(p['sdk']==sdk['files'] for p in phases.values()))
    nw=J(ROOT/'native-review/attempts/003/report.json')
    ok('separate prepared verifier terminal original corroboration',nw['status']=='PASS_PASSIVE_ORIGINAL_MAC711_SELECTED_NORMAL_RACE' and nw['forbidden_actions']==[] and nw['native_code_executed_by_verifier'] is False)
    REPORT['golist_file_counts']=filecounts
    REPORT['prepared_verifier_report_sha256']=hashlib.sha256(read(ROOT/'native-review/attempts/003/report.json')).hexdigest()
    REPORT.update(status='FINISHED_PASS_INDEPENDENT_CONSOLIDATION',identity=ident,run={'status':run['status'],'conclusion':run['conclusion'],'started_at':job['started_at'],'completed_at':job['completed_at'],'job_steps':len(job['steps'])},archive={'bytes':len(zb),'sha256':zh,'members':len(names),'manifest_files':len(ev),'nested_cache_go':nestedcache},source={'main':req['main'],'main_tree':req['main_tree'],'candidate_head':head,'pretrace_tree':tree(entries(pre)),'final_tree':tree(entries(final)),'baseline_leaves':len(base),'final_leaves':len(final),'overlay_paths':33,'modified_with_TRACE':16,'added':18,'preserved_main_only':28,'trace_bytes':len(trace),'trace_sha256':hashlib.sha256(trace).hexdigest(),'committer_epoch':epoch,'module_version':version},tests=modefacts,retained_source_definition_roots=30,unchanged_source_body_unavailable=['TestAcquireLockDoesNotFollowSymlink'],distinct_test_identities_across_modes=62,mode_test_PASS_outcomes=124,formatter={'bytes':formatter['bytes'],'sha256':formatter['sha256'],'source_files':len(actual_sources),'supported_discoveries':discoveries,'readiness_events':len(revents),'product_tests':0},receipts={'count':len(receipts),'all_recorded_group_empty':True,'expected_negative_exits':[-15,-15],'output_control_bytes':receipts[3]['stdout']['bytes'],'maximum_child_seconds':max(r['seconds'] for r in receipts),'maximum_child_RAW_bytes':max(r['stdout']['bytes']+r['stderr']['bytes'] for r in receipts)},capacity={'observations':len(obs),'minimum_memory_heuristic_bytes':min(mem),'maximum_memory_heuristic_bytes':max(mem),'minimum_disk_bytes':min(disk),'maximum_disk_bytes':max(disk),'maximum_observation_seconds':max(o['seconds'] for o in obs),'admission':J(N/'admission.json'),'workflow_admission':J(N/'workflow-admission.json')},final_groups={k:len(v.get('actual',{})) for k,v in integ.items()},phase_records=list(phases),qualification_seconds=result['seconds'],limits=['Independent byte/record assessment; limited separate inline buildinfo extraction is not a third full MachO decoder or segment proof.','Historical complete source/SDK/cache/Git measurements are controller records; passive host cannot attest historical filesystem, hostile-runner integrity, executable mode, or whole-host process tree.','Free+inactive page heuristic is not MemAvailable, immediate availability or reservation. Bounds are cooperative: escaping process-group descendants remain uncontained; no hard RSS/output caps or reservation; setup is outside product polling.','62 distinct test identities repeated in two modes, 124 mode PASS outcomes; readiness counts zero product tests; selected scope does not qualify full suite, main CI, packaged CLI, auth browser/device, real data or formal review.','No source adoption, PR/ref mutation, merge, deployment, activation, owner transfer, main CI export-memory repair/rerun, or hold changes.'])
except BaseException as e:
    REPORT.update(status='FINISHED_FAILED',error=repr(e));traceback.print_exc()
finally:
    REPORT['checks']=CHECKS;REPORT['passed_checks']=sum(c['pass'] for c in CHECKS);REPORT['forbidden_actions']=DENIED;REPORT['input_count']=len(INPUTS)
    (OUT/'report.json').write_text(json.dumps(REPORT,indent=2,sort_keys=True)+'\n')
    (OUT/'input-hashes.json').write_text(json.dumps(INPUTS,indent=2,sort_keys=True)+'\n')
    print(json.dumps({k:REPORT[k] for k in ('status','passed_checks','input_count','forbidden_actions')},indent=2))
    if 'error' in REPORT:print(REPORT['error'])
    sys.stdout.flush();sys.stderr.flush()
