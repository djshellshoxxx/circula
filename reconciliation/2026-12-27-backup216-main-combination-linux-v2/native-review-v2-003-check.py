"""Independent passive artifact review. Python stdlib only; executes no artifact code."""
import argparse, collections, hashlib, json, os, re, stat, struct, sys, zipfile
from pathlib import Path, PurePosixPath

ROOT=Path(__file__).resolve().parent
MAIN='92e00eb4d805d62d62c84956b86c43b3b71a4350'
MAINTREE='4257381893b828d1a0e14989bb2c81bd3ca9cfcd'
PRETREE='479486432b510561974c956a48d0ef79783bdd3a'
LAUNCH='5079e17ef27c04697084cd4565932338b31b8f8d'
TRACE='docs/TRACEABILITY.md'
PKG='github.com/djshellshoxxx/circula/cmd/circula'
checks=[]; observations={}
def check(ok,name,detail=None):
    checks.append({'name':name,'pass':bool(ok),**({'detail':detail} if not ok or detail is not None else {})})
    if not ok: print('FAIL',name,detail)
def sha(b):return hashlib.sha256(b).hexdigest()
def blob(b):return hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()
def filehash(p):
    h=hashlib.sha256()
    with p.open('rb') as s:
        for b in iter(lambda:s.read(1<<20),b''):h.update(b)
    return h.hexdigest()
def js(p):return json.loads(p.read_text(encoding='utf-8'))
def treeid(leaves):
    tree={}
    for p,e in leaves.items():
        branch=tree; parts=p.split('/')
        for name in parts[:-1]:branch=branch.setdefault(name,{})
        branch[parts[-1]]=(e['mode'],e['sha'])
    def walk(node):
        entries=[]
        for n,v in node.items():
            if isinstance(v,dict):mode,oid,sort='40000',walk(v),n+'/'
            else:mode,oid=v;sort=n
            entries.append((sort.encode(),mode.encode()+b' '+n.encode()+b'\0'+bytes.fromhex(oid)))
        raw=b''.join(v for _,v in sorted(entries))
        return hashlib.sha1(b'tree '+str(len(raw)).encode()+b'\0'+raw).hexdigest()
    return walk(tree)
def parse_leaves(raw):
    result={}
    for entry in raw.split('\0'):
        if not entry:continue
        meta,name=entry.split('\t',1); mode,kind,oid=meta.split()
        if name in result:raise ValueError('duplicate Git path '+name)
        result[name]={'mode':mode,'type':kind,'sha':oid}
    return result
def buildinfo(raw):
    lines=raw.splitlines();settings={};paths=[];mods=[]
    for line in lines[1:]:
        f=line.strip().split('\t')
        if f[0]=='path':paths.append(f[1:])
        if f[0]=='mod':mods.append(f[1:])
        if len(f)==2 and f[0]=='build' and '=' in f[1]:
            k,v=f[1].split('=',1)
            if k in settings:raise ValueError('duplicate buildinfo '+k)
            settings[k]=v
    return lines[0],paths,mods,settings
def elfbuild(raw):
    if raw[:6]!=b'\x7fELF\x02\x01' or struct.unpack_from('<H',raw,18)[0]!=62:raise ValueError('not ELF64 little-endian x86-64')
    shoff=struct.unpack_from('<Q',raw,40)[0]; entsize,num,stridx=struct.unpack_from('<HHH',raw,58)
    sections=[struct.unpack_from('<IIQQQQIIQQ',raw,shoff+i*entsize) for i in range(num)]
    shstr=sections[stridx]; names=raw[shstr[4]:shstr[4]+shstr[5]]
    hits=[]
    for s in sections:
        name=names[s[0]:].split(b'\0',1)[0]
        if name==b'.go.buildinfo':hits.append(raw[s[4]:s[4]+s[5]])
    if len(hits)!=1:raise ValueError('missing/duplicate .go.buildinfo')
    b=hits[0]
    if b[:14]!=b'\xff Go buildinf:' or not b[15]&2:raise ValueError('unexpected Go buildinfo header')
    def string(i):
        v=shift=0
        while True:
            c=b[i];i+=1;v|=(c&127)<<shift
            if c<128:break
            shift+=7
            if shift>63:raise ValueError('bad varint')
        return b[i:i+v],i+v
    version,i=string(32);module,i=string(i)
    if len(module)<33 or module[-17]!=10:raise ValueError('module framing absent')
    return version.decode('utf-8'),module[16:-16].decode('utf-8')

def review(args):
    evidence=Path(args.evidence);zpath=Path(args.zip);log=Path(args.log)
    check(zpath.is_file() and stat.S_IMODE(zpath.stat().st_mode)==0o600,'original ZIP private0600')
    observations['zip']={'path':str(zpath),'bytes':zpath.stat().st_size,'sha256':filehash(zpath)}
    with zipfile.ZipFile(zpath) as z:
        infos=z.infolist();names=[i.filename for i in infos]
        check(len(names)==len(set(names)),'ZIP unique entry names')
        check(all(not PurePosixPath(n).is_absolute() and '..' not in PurePosixPath(n).parts for n in names),'ZIP safe relative paths')
        check(z.testzip() is None,'ZIP complete CRC')
        files=[i for i in infos if not i.is_dir()]
        extracted={str(p.relative_to(evidence)):p for p in evidence.rglob('*') if p.is_file()}
        check(set(extracted)=={i.filename for i in files},'exact ZIP extraction file inventory',{'entries':len(files),'extracted':len(extracted)})
        for i in files:
            p=extracted.get(i.filename)
            check(p is not None and not p.is_symlink() and p.stat().st_size==i.file_size and sha(z.read(i))==filehash(p),'ZIP extracted exact '+i.filename)
            if p is not None:check(stat.S_IMODE(p.stat().st_mode)==0o600,'extracted private0600 '+i.filename)
        observations['zip_entries']=len(files)
    rawlog=log.read_bytes();textlog=rawlog.decode('utf-8-sig','strict')
    check(rawlog.startswith(b'\xef\xbb\xbf'),'full UTF8 hosted log retains BOM')
    observations['log']={'path':str(log),'bytes':len(rawlog),'sha256':sha(rawlog),'utf8_sig_valid':True}
    manifest=js(evidence/'evidence-manifest.json')
    actual={str(p.relative_to(evidence)):p for p in evidence.rglob('*') if p.is_file() and p.name!='evidence-manifest.json'}
    check(set(actual)==set(manifest),'full artifact manifest inventory',{'manifest':len(manifest),'artifact_minus_self':len(actual)})
    for name,expected in manifest.items():
        p=actual.get(name)
        check(p is not None and p.stat().st_size==expected['bytes'] and filehash(p)==expected['sha256'],'full manifest '+name)
    inputs=evidence/'inputs';request=js(inputs/'request.json');prepared=js(ROOT/'profile/request.json')
    check(prepared['status']=='PREPARED_NOT_OPEN' and prepared['launch_authorized'] is False and filehash(ROOT/'profile/request.json')=='30fc138853fe1ce03d81d2aa8a9a4d08498f640f146200ded390e75b55d9889c','immutable local V2 PREPARED source request exact')
    check((inputs/'request.json').read_bytes()==(ROOT/'executed-request.json').read_bytes(),'executed OPEN request exact')
    check(sha((inputs/'request.json').read_bytes())==filehash(ROOT/'executed-request.json'),'executed OPEN request SHA256')
    changed={k for k in prepared if prepared[k]!=request[k]}
    check(changed=={'status','launch_authorized','independent_review_sha256'},'OPEN only three authorized field changes')
    check(request['status']=='OPEN' and request['launch_authorized'] is True and request['independent_review_sha256']==filehash(ROOT/'review-prelaunch-final.json'),'OPEN authorization exact preparation witness')
    check(len(request['pins'])==75,'75 immutable static pins')
    hashes=js(evidence/'input-hashes.json')
    check(set(hashes)==set(request['pins'])|{'request.json'},'76 archived input hashes')
    for name,pin in request['pins'].items():
        check(filehash(inputs/name)==pin==filehash(ROOT/'profile'/name)==hashes[name],'executed static pin '+name)
    check(filehash(inputs/'actual-workflow.yml')==request['pins']['workflow.yml'],'actual executed workflow pin')
    check(filehash(inputs/'request.json')==hashes['request.json'],'request hash boundary')
    selection=js(inputs/'selection.json');roots=selection['selected_tests'];subs=selection['required_subtests'];required=set(roots)|set(subs)
    check(len(roots)==len(set(roots))==31 and len(subs)==len(set(subs))==31 and len(required)==62,'exact 31 roots31 subtests62 identities')
    check({'TestMigratePreflight','TestCheckConfigRefusesUnloadableTLS','TestBackupStatus','TestBackupStatusUnsignedIsNotHealthy'}<=set(roots),'all four actual-main readiness roots')
    result=js(evidence/'result.json');candidate=js(evidence/'candidate-commit.json');observed=js(evidence/'observed-final-tree.json')
    head=candidate['head'];finaltree=candidate['tree'];observations['candidate']={'head':head,'tree':finaltree,'parent':candidate['parent']}
    check(result['status']=='QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_COMBINATION_LINUX_NORMAL_RACE','native selected qualification status')
    check(result['main']==MAIN and result['pretrace_tree']==PRETREE and result['candidate_head']==head and result['candidate_tree']==finaltree,'result exact source binding')
    check(candidate['parent']==MAIN and candidate['published'] is False and candidate['runner_local_only'] is True and candidate['buildvcs'] is True,'ordinary private sole-parent candidate scope')
    main={e['path']:{k:e[k] for k in ('mode','type','sha')} for e in js(inputs/'main-tree.json')['tree'] if e['type']!='tree'}
    matrix=js(inputs/'path-matrix.json');delta=[e for e in matrix if e['candidate']!=e['base'] and e['path']!=TRACE];union=dict(main)
    for e in delta:union[e['path']]=e['candidate']
    check(len(main)==2711 and treeid(main)==MAINTREE,'full2711 main metadata Merkle')
    check(len(delta)==33 and sum(e['main'] is not None for e in delta)==15 and len(union)==2729 and treeid(union)==PRETREE,'full33 delta15modified18added2729 preTRACE Merkle')
    before=js(evidence/'baseline-before-manifest.json');pre=js(evidence/'pretrace-manifest.json');after=js(evidence/'candidate-final-manifest.json')
    def compare_manifest(man,expected,label):
        check(set(man)==set(expected),label+' inventory')
        for n,e in expected.items():check(man.get(n,{}).get('git_blob')==e['sha'] and man.get(n,{}).get('git_mode')==e['mode'],label+' '+n)
    compare_manifest(before,main,'baseline manifest');compare_manifest(pre,union,'preTRACE manifest')
    for e in delta:
        n=e['path'];payload=(inputs/'payloads'/n).read_bytes()
        check(pre[n]['sha256']==sha(payload) and pre[n]['bytes']==len(payload) and blob(payload)==e['candidate']['sha'],'payload fullbytes '+n)
        if e['main']:
            old=(inputs/'preimages'/n).read_bytes()
            check(before[n]['sha256']==sha(old) and before[n]['bytes']==len(old) and blob(old)==e['main']['sha'],'original preimage fullbytes '+n)
        else:check(n not in before,'new addition absent from baseline '+n)
    unchanged={n for n in main if n not in {e['path'] for e in delta}}
    check(all(before[n]==pre[n] for n in unchanged),'all main entries outside33 preserved bytehash/mode')
    newer=js(inputs/'union-proof.json')['main_only_changed']
    check(len(newer)==len(set(newer))==28 and all(before[n]==pre[n]==after[n] for n in newer),'all28 newer-main-only fullbyte/mode preserved')
    generated=(evidence/'generated/TRACEABILITY.md').read_bytes();final=dict(union);final[TRACE]=dict(union[TRACE],sha=blob(generated))
    check(generated==(inputs/'generated-TRACEABILITY.md').read_bytes()==(ROOT.parent/'circula-backup216-main-combination-linux-20261227/native/generated/TRACEABILITY.md').read_bytes() and len(generated)==332920 and sha(generated)=='24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67','exact original V1 native generated TRACE332920B reuse no reconstruction')
    check(treeid(final)==finaltree==observed['tree']=='711dadb7c09af8cb98a7990173c243b922cebc7c' and finaltree!=PRETREE,'known711 final full2729 Merkle')
    compare_manifest(after,final,'final manifest')
    check(set(pre)==set(after) and [n for n in pre if pre[n]!=after[n]]==[TRACE],'only TRACE differs all2728 other fullbytes/modes exact')
    check(after[TRACE]['sha256']==sha(generated) and after[TRACE]['bytes']==len(generated) and observed['generated_trace_sha256']==sha(generated) and observed['generated_trace_blob']==blob(generated),'archived full generated TRACE binding')
    check(observed['head_argument']==MAIN and observed['generator_write_commands']==0 and observed['freshness_commands']==1 and observed['reused_v1_generator_write_commands']==1 and observed['reused_v1_trace_sha256']=='24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67' and observed['leaves']==2729 and observed['unchanged_nontrace']==2728,'TRACE reuse0generation1readonlyfreshness exact explicit MAIN contract')
    receipts=js(evidence/'receipts.json');observations['commands']=len(receipts)
    commands=[r['command'] for r in receipts]
    all_stdout=[]
    for i,r in enumerate(receipts):
        for stream in ('stdout','stderr'):
            p=evidence/r[stream]['file'];b=p.read_bytes()
            check(r[stream]['file']==('%02d.'%i)+stream and r[stream]['bytes']==len(b) and r[stream]['sha256']==sha(b),'receipt RAW complete '+str(i)+' '+stream)
        out=(evidence/r['stdout']['file']).read_bytes().decode('utf-8','strict');all_stdout.append(out)
        check(r['error'] is None and r['group_empty_confirmed'] is True and not r['cleanup_errors'] and r['environment_overrides']=={},'receipt cleanup and environment '+str(i))
        check(any(x['stage']=='final_reap' and x['result']=='direct_child_reaped' for x in r['cleanup_journal']) and any(x['stage']=='final_group_probe' and x['result']=='group_absent' for x in r['cleanup_journal']),'receipt final reaping/group absence '+str(i))
        control=r['control'];negative=control in ('deadline','output')
        check(r['accepted_expected_control'] is True and r['ok'] is False and r['exit']==-15 and r['reason']=={'deadline':'deadline_abort','output':'output_budget_abort'}[control] if negative else r['ok'] is True and r['exit']==0 and r['reason'] is None and not r['accepted_expected_control'],'receipt exact exit/control classification '+str(i))
        check((r['command'][:3]==['go','run','./scripts/traceability'] and '-check' in r['command'] and (evidence/r['stderr']['file']).read_text()=='traceability: docs/TRACEABILITY.md is up to date\n') or r['stderr']['bytes']==0,'receipt stderr empty except exact readonly TRACE freshness diagnostic '+str(i))
        check(r['allowed_exits']==[0] and r['output_budget']==(1024 if control=='output' else 128<<20),'receipt allowed exits/output budget '+str(i))
    check(result['commands']==len(receipts),'result actual command count')
    controls=js(evidence/'native-controls-summary.json')
    check(controls['status']=='PASS_FOUR_NATIVE_PROCESS_GROUP_CONTROLS' and [r['control'] for r in receipts[:4]]==['positive','descendant','deadline','output'],'four actual native control order')
    for i,marker in enumerate(('NATIVE_POSITIVE_READY','NATIVE_DESCENDANT_READY','NATIVE_DEADLINE_READY','NATIVE_OUTPUT_READY')):check(marker in all_stdout[i],'native control marker '+str(i))
    check(receipts[3]['stdout']['bytes']>1024,'output control observed polled overshoot above1024B fixture bound')
    tracecmd=[(i,c) for i,c in enumerate(commands) if c[:3]==['go','run','./scripts/traceability']]
    check([c for i,c in tracecmd]==[['go','run','./scripts/traceability','-head',MAIN,'-check','-o',TRACE]],'actual no TRACE generator write exact one readonly check')
    compiles=[(i,c) for i,c in enumerate(commands) if c[:2]==['go','test']]
    runtimes=[(i,c) for i,c in enumerate(commands) if c[:3]==['go','tool','test2json']]
    check(len(compiles)==2 and all('-c' in c for i,c in compiles) and '-race' not in compiles[0][1] and '-race' in compiles[1][1],'exact two retained normal/race compilations')
    check(len(runtimes)==2,'exact two actual selected runtimes')
    pattern='^('+'|'.join(roots)+')$';modecounts={}
    for label,(ri,cmd),(ci,compilecmd) in zip(('normal','race'),runtimes,compiles):
        bp=evidence/('qualified-'+label+'.test');binarymeta=js(evidence/(label+'-binary.json'));b=bp.read_bytes()
        check(sha(b)==binarymeta['sha256'] and len(b)==binarymeta['bytes'],label+' original retained binary hash')
        version,module=elfbuild(b);_,embpaths,embmods,embsettings=buildinfo('embedded: '+version+'\n'+module)
        check(version=='go1.26.12',label+' passive ELF Go1.26.12')
        versionrecs=[(i,c) for i,c in enumerate(commands) if c[:3]==['go','version','-m'] and c[-1].endswith('/qualified-'+label+'.test')]
        check(len(versionrecs)==1,label+' actual go-version-m once')
        rawbi=all_stdout[versionrecs[0][0]];first,paths,mods,settings=buildinfo(rawbi)
        check(first.endswith(': go1.26.12') and paths==embpaths and mods==embmods and settings==embsettings==binarymeta['buildinfo'],label+' retained ELF embedded buildinfo exact RAW agreement')
        check(paths in ([[PKG]],[[PKG+'.test']]) and len(mods)==1 and mods[0][0]=='github.com/djshellshoxxx/circula',label+' package module metadata')
        for key,value in {'GOOS':'linux','GOARCH':'amd64','CGO_ENABLED':'1','vcs':'git','vcs.revision':head,'vcs.modified':'false'}.items():check(settings.get(key)==value,label+' embedded '+key)
        check(settings.get('-race')=='true' if label=='race' else '-race' not in settings,label+' race metadata')
        lists=[(i,c) for i,c in enumerate(commands) if c[0].endswith('/qualified-'+label+'.test')]
        check(len(lists)==1 and lists[0][1][1:]==['-test.list',pattern],label+' actual retained binary root discovery command')
        listed=all_stdout[lists[0][0]].splitlines()
        check(len(listed)==31 and set(listed)==set(roots) and listed==js(evidence/(label+'-test-list.json')),label+' actual binary31 roots discovery RAW')
        check(cmd[:6]==['go','tool','test2json','-t','-p',PKG] and cmd[-2:]==['-test.run',pattern] and '-test.v=test2json' in cmd and '-test.count=1' in cmd and '-test.timeout=14m' in cmd,label+' supported strict test2json runtime command')
        events=[json.loads(line) for line in all_stdout[ri].splitlines() if line.strip()];started=set();ended=set();packageend=False;actions=collections.Counter()
        check(bool(events) and events[0].get('Action')=='start',label+' package starts')
        for j,e in enumerate(events):
            action=e.get('Action');name=e.get('Test','');actions[action]+=1
            valid=e.get('Package')==PKG and not packageend and action in ('start','run','pause','cont','output','pass','fail','skip') and isinstance(e.get('Output',''),str)
            valid=valid and not any(m in e.get('Output','') for m in ('last intact archive did not survive retention','WARNING: DATA RACE','panic:','fatal error:'))
            if action=='start':valid=valid and j==0 and not name
            elif name:
                valid=valid and name in required
                parent=name.rsplit('/',1)[0] if '/' in name else ''
                if action=='run':valid=valid and name not in started and (not parent or parent in started-ended);started.add(name)
                else:
                    valid=valid and name in started-ended
                    if action in ('pass','fail','skip'):valid=valid and action=='pass' and all(n in ended for n in required if n.startswith(name+'/'));ended.add(name)
                    else:valid=valid and action in ('pause','cont','output')
            elif action in ('pass','fail','skip'):valid=valid and action=='pass' and started==ended==required;packageend=True
            else:valid=valid and action=='output'
            check(valid,label+' strict event '+str(j))
        summary=js(evidence/(label+'-summary.json'))
        check(packageend and started==ended==required and actions['skip']==actions['fail']==0,label+' all62 identities PASS0skip0fail plus package')
        check(summary=={'events':len(events),'PASS_ids':sorted(required),'package_PASS':True,'skip':0,'fail':0},label+' saved strict summary exact')
        modecounts[label]={'events':len(events),'roots':sum('/' not in n for n in ended),'subtests':sum('/' in n for n in ended),'unique_ids':len(ended),'actions':dict(actions)}
    observations['modes']=modecounts
    gitraw=[(i,c,all_stdout[i].rstrip('\n')) for i,c in enumerate(commands) if c[0]=='git'];observations['git_metadata_commands']=len(gitraw)
    leafraw=[(c,parse_leaves(out)) for i,c,out in gitraw if c[:4]==['git','ls-tree','-r','-z']]
    for k,(cmd,leaves) in enumerate(leafraw):
        want=main if cmd[-1]=='HEAD' and leaves==main else union if cmd[-1]==PRETREE else final
        check(leaves==want,'actual full Git ls-tree '+str(k))
    parents=[out for i,c,out in gitraw if c==['git','show','-s','--format=%P','HEAD']]
    check(len(parents)>=5 and all(out==MAIN for out in parents),'all recorded ordinary private sole-parent source stamps')
    clean=[out for i,c,out in gitraw if c==['git','status','--porcelain=v1','--untracked-files=all']]
    check(sum(out=='' for out in clean)>=6,'all clean source stamping boundaries')
    commit=[(i,c,out) for i,c,out in gitraw if 'commit' in c]
    check(len(commit)==1 and compiles[0][0]>commit[0][0]>tracecmd[-1][0],'ordinary private commit before both compilations/runtime')
    env=js(evidence/'environment.json');q=env['qualification'];source=receipts[0]['cwd']
    for i,r in enumerate(receipts):
        package_command=r['command'][:3]==['go','tool','test2json'] or r['command'][0].endswith('/qualified-normal.test') or r['command'][0].endswith('/qualified-race.test')
        check(r['cwd']==source+('/cmd/circula' if package_command else ''),'actual narrow package cwd/root cwd '+str(i))
    check(sum(r['cwd']==source+'/cmd/circula' for r in receipts)==4,'exact four discovery-runtime packagecwd commands root ENV unchanged')
    for k,v in {'GOMOD':source+'/go.mod','GIT_DIR':source+'/.git','GIT_WORK_TREE':source,'GIT_INDEX_FILE':source+'/.git/index','GIT_OPTIONAL_LOCKS':'0','GOFLAGS':'-buildvcs=true -mod=readonly -p=2','GOTOOLCHAIN':'local','GOWORK':'off','GOENV':'off','GOOS':'linux','GOARCH':'amd64','CGO_ENABLED':'1','GOMAXPROCS':'2','GOMEMLIMIT':'700MiB'}.items():check(q.get(k)==v,'actual sanitized explicit environment '+k)
    check(env['normal_config']['global_system_suppression'] is False and env['normal_config']['contents_read_or_printed'] is False,'ordinary configuration no suppression')
    tools=js(evidence/'tools-before.json');sdk=tools['sdk'];check(len(sdk)==6 and {Path(n).name for n in sdk}=={'go','gofmt','compile','link','asm','cgo'},'six SDK executable boundary pins')
    phases=sorted(evidence.glob('phase-binding-*.json'));check(len(phases)==7,'seven source/input SDK phase boundaries')
    for p in phases:check(js(p)=={'inputs':hashes,'sdk':sdk},'unchanged complete input/sixSDK phase '+p.name)
    integrity=js(evidence/'final-integrity.json')
    for group in ('source','inputs','tools'):
        check(integrity[group]['mismatches']==[],'final integrity zero '+group+' mismatches')
    check(set(integrity['source']['actual'])==set(after),'final integrity all2729 source paths')
    for n,e in after.items():
        a=integrity['source']['actual'][n];check(a=={'sha256':e['sha256'],'bytes':e['bytes'],'executable':e['git_mode']=='100755'},'final direct boundary source hash '+n)
    for n,v in hashes.items():check(integrity['inputs']['actual'][n]['sha256']==v,'final direct boundary input hash '+n)
    for n,v in sdk.items():check(integrity['tools']['actual'][n]['sha256']==v,'final direct boundary SDK hash '+n)
    capacities=[json.loads(line) for line in (evidence/'capacity-observations.jsonl').read_text().splitlines()]
    minmem=min(c['memory']['memory'] for c in capacities if c['memory']);mindisk=min(c['disk'] for c in capacities if c['disk'] is not None)
    check(all(c['error'] is None and c['memory'] is not None for c in capacities),'all retained capacity observations parse/errorfree')
    check(minmem>=2<<30 and mindisk>=512<<20,'observed cooperative abort minima respected')
    for n in ('workflow-admission.json','admission.json'):
        a=js(evidence/n);check(a['disk']>=1<<30 and a['memory']>=7<<29,n+' admission threshold')
    observations['capacity']={'observations':len(capacities),'all_observed_min_memory':minmem,'all_observed_min_disk':mindisk,'result_minimum':result['minimum'],'controller_seconds':result['seconds']}
    check(result['seconds']<1800 and all(r['seconds']<906 for r in receipts),'observed controller/child elapsed bounds')
    check(result['full_suite'] is False and result['published'] is False and result['packaged_application_started'] is False,'selected isolated limits retained')
    check(result['malformed_runtime_lines']==0 and len(result['test_compilations_attempted'])==2 and len(result['target_runtime_commands_attempted'])==2 and len(result['actual_test_run_events'])==len(result['actual_test_pass_events'])==124 and set(result['actual_test_run_events'])==set(result['actual_test_pass_events'])==required,'result actual124 across2modes is62 unique IDs')
    observations['result_sha256']=filehash(evidence/'result.json')

def main():
    parser=argparse.ArgumentParser();parser.add_argument('--zip',required=True);parser.add_argument('--evidence',required=True);parser.add_argument('--log',required=True);parser.add_argument('--report',required=True);args=parser.parse_args()
    report=Path(args.report)
    if report.exists():raise RuntimeError('review report exists; preserve previous attempt')
    fatal=None
    try:review(args)
    except Exception as e:fatal=repr(e);check(False,'review completed without parsing failure',fatal)
    final={'status':'PASS_PASSIVE_NATIVE_ARTIFACT_REVIEW' if all(c['pass'] for c in checks) and not fatal else 'FINDINGS_OR_INCOMPLETE','reviewer':'main_combo_native_review_v2_20261227','review_script_sha256':filehash(Path(__file__)),'assertions':len(checks),'failed_assertions':[c for c in checks if not c['pass']],'observations':observations,'checks':checks,'execution':'Python stdlib passive file parsing only; no artifact/controller/Go/SDK/Node/browser/wrapper execution; no source/preparation tests rerun','limits':['Artifact API/run/job/log publication bindings and final closure documentation are reviewed separately.','Full source/SDK bodies beyond archived inputs/TRACE/binaries are not locally rehashed; retained manifest/hash boundaries are observations.','Six SDK tools exclude separate builtin test2json and full SDK/GCC/system audit.','Cooperative polling/capacity/deadlines, no hard RSS/output caps/reservations/whole-host or escaping-descendant containment.','Selected Linux normal/race private candidate only; no full suite/other platform/browser/packaged CLI/real data/CI/protection/formal/main/adoption acceptance.']}
    with report.open('x') as s:json.dump(final,s,indent=2,sort_keys=True);s.write('\n')
    print(json.dumps({k:final[k] for k in ('status','assertions','failed_assertions','observations')},indent=2))
    print('REPORT_SHA256',filehash(report))
    return 0 if final['status'].startswith('PASS') else 1
if __name__=='__main__':sys.exit(main())
