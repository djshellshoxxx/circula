"""One-time inert stdlib source preparation. No subprocess, SDK or network execution."""
from pathlib import Path
import hashlib, json, shutil
ROOT=Path(__file__).resolve().parent
OLD=ROOT.parents[1]/'circula-backup216-main-combination-macos-20261227/writer'
AID=ROOT.parents[1]/'circula-export-memory-fixture-preparation-20261227'
def write(name,raw):
 p=ROOT/name;p.parent.mkdir(parents=True,exist_ok=True);p.write_bytes(raw if isinstance(raw,bytes) else raw.encode())
def dump(name,obj):write(name,json.dumps(obj,indent=2,sort_keys=True)+'\n')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def blob(raw):return hashlib.sha1(b'blob '+str(len(raw)).encode()+b'\0'+raw).hexdigest()
for directory in ('Go-primary','cwd-proof','main-inputs','preimages','payloads','reference'):
 shutil.copytree(OLD/directory,ROOT/directory,dirs_exist_ok=True)
for name in ('runtime.py','native_controls.py','formatter_fixture.py','macho_buildinfo.py','qualify_macos.py','run_guarded.py','main-tree.json','union-proof.json'):
 write(name,(OLD/name).read_bytes())
for p in sorted((AID/'inputs').rglob('*')):
 if p.is_file():write('fixture-context/'+str(p.relative_to(AID/'inputs')),p.read_bytes())
write('fixture.patch',(AID/'writer/fixture.patch').read_bytes())
write('payloads/internal/api/export_memory_test.go',(AID/'writer/internal/api/export_memory_test.go').read_bytes())
write('preimages/internal/api/export_memory_test.go',(AID/'inputs/internal/api/export_memory_test.go').read_bytes())
assert sha((ROOT/'fixture.patch').read_bytes())=='cbdf89083c8135484b9dc92d9484426c928226946044f23b3f04a864d5c277b6'
new=(ROOT/'payloads/internal/api/export_memory_test.go').read_bytes();old=(ROOT/'preimages/internal/api/export_memory_test.go').read_bytes()
assert (len(new),sha(new),blob(new))==(6130,'3a9a110fea8aa38b37ca8168c9e3a01b67046e67ac2f57ce3f5579cb347fcba2','40e47a3434f8cac7f29ca89defdaefebd817d190')
assert (len(old),sha(old))==(5834,'3771c80ff4896133e4fe5e929e6977745b4e7c59b2daa89d81ade58e9944d9e4')
matrix=json.loads((OLD/'path-matrix.json').read_text());main={e['path']:{k:e[k] for k in ('mode','type','sha')} for e in json.loads((ROOT/'main-tree.json').read_text())['tree'] if e['type']!='tree'}
entry={'mode':'100644','type':'blob','sha':blob(new)}
matrix=[e for e in matrix if e['path']!='internal/api/export_memory_test.go']+[{'path':'internal/api/export_memory_test.go','base':main['internal/api/export_memory_test.go'],'main':main['internal/api/export_memory_test.go'],'candidate':entry,'main_changed':False}]
dump('path-matrix.json',sorted(matrix,key=lambda e:e['path']))
delta=[e for e in matrix if e['candidate']!=e['base'] and e['path']!='docs/TRACEABILITY.md'];union=dict(main)
for e in delta:union[e['path']]=e['candidate']
def tree_hash(entries):
 root={}
 for path,e in entries.items():
  node=root
  for piece in path.split('/')[:-1]:node=node.setdefault(piece,{})
  node[path.split('/')[-1]]=e
 def walk(node):
  records=[]
  for name,e in node.items():
   if 'sha' in e:mode=e['mode'];oid=e['sha'];sort=name.encode()
   else:mode='40000';oid=walk(e);sort=(name+'/').encode()
   records.append((sort,mode.encode()+b' '+name.encode()+b'\0'+bytes.fromhex(oid)))
  raw=b''.join(r for _,r in sorted(records));return hashlib.sha1(b'tree '+str(len(raw)).encode()+b'\0'+raw).hexdigest()
 return walk(root)
assert tree_hash(main)=='4257381893b828d1a0e14989bb2c81bd3ca9cfcd'
pretrace=tree_hash(union)
PREFIX='reconciliation/2026-12-27-export-memory-native-profile/profile';WORKFLOW='.github/workflows/circula-export-memory-native.yml';MESSAGE='Qualify export memory fixture Mac race composition 20261227'
q=(ROOT/'qualify_macos.py').read_text()
q=q.replace('Prepared actual-main PR216 macOS native retained candidate controller.','Prepared export-memory native Intel macOS race-only source controller.')
q=q.replace("PRETRACE='479486432b510561974c956a48d0ef79783bdd3a'",f"PRETRACE='{pretrace}'")
q=q.replace("FINAL_TREE='711dadb7c09af8cb98a7990173c243b922cebc7c'","PRIOR_TREE='711dadb7c09af8cb98a7990173c243b922cebc7c'")
q=q.replace("TRACE_SHA256='24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67'\nTRACE_BLOB='b872e5389370c9fd0cea825001d33e776f6e5b35'\n",'')
q=q.replace('reconciliation/2026-12-27-backup216-main-combination-macos/profile',PREFIX).replace('.github/workflows/circula-backup216-main-combination-macos.yml',WORKFLOW).replace('Qualify actual-main PR216 Mac retained combination 20261227',MESSAGE)
q=q.replace("PACKAGE='github.com/djshellshoxxx/circula/cmd/circula'","MODULE='github.com/djshellshoxxx/circula'\nTARGETS=('internal/api','internal/service')")
q=q.replace('len(delta) == 33 and sum(e[\'main\'] is not None for e in delta) == 15','len(delta) == 34 and sum(e[\'main\'] is not None for e in delta) == 16').replace('delta15modified18added','delta16modified18added')
start=q.index('STATIC_INPUTS = ');end=q.index('\ndef git(',start)
q=q[:start]+'''STATIC_INPUTS = ('qualify_macos.py','runtime.py','native_controls.py','workflow.yml','selection.json','main-tree.json','path-matrix.json','union-proof.json','Go-primary/LICENSE','Go-primary/src/cmd/vendor/golang.org/x/mod/LICENSE','cwd-proof/upgrade_test.go','cwd-proof/go-test-primary.go','admission.py','admission-contract.json','macho_buildinfo.py','test_controller.py','run_guarded.py','reference/public-macos-qualify.py','reference/public-macos-qualify.py.api.json','README.md','ownership.json','publication-allowlist.json','formatter_fixture.py','fixture.patch','source-preparation.json','metadata-source-proof.json','prepare_writer.py')


def required_inputs():
    _,_,delta,_=maps()
    context={str(p.relative_to(INPUT)) for p in (INPUT/'fixture-context').rglob('*') if p.is_file()}
    return set(STATIC_INPUTS) | context | {'Go-primary/'+n for n in PRIMARY} | {'main-inputs/'+n for n in MAIN_INPUTS} | {'payloads/'+e['path'] for e in delta} | {'preimages/'+e['path'] for e in delta if e['main']}

''' +q[end:]
start=q.index('def admission_contract(');end=q.index('\nGOENV_KEYS=',start)
q=q[:start]+'''def validate_prepared_contract(request,hashes):
    require(request['prefix']==PREFIX and request['workflow_path']==WORKFLOW and request['launch_message']==MESSAGE,'new namespace')
    require(request['main']==MAIN and request['main_tree']==MAIN_TREE and request['pretrace_tree']==PRETRACE and request['prior_selected_tree']==PRIOR_TREE,'exact source identity')
    require(request['final_tree'] is None and request['generated_trace_sha256'] is None and request['final_tree_policy']=='GENERATE_ONCE_FULL_INTENDED_SOURCE_THEN_READONLY_CHECK_BEFORE_COMMIT_AND_COMPILE','fresh derived TRACE policy')
    require(set(request['pins'])==required_inputs() and all(type(v) is str and re.fullmatch('[0-9a-f]{64}',v) and hashes.get(n)==v for n,v in request['pins'].items()),'exact mandatory input pins')
    require(request['actual_go_required']=='go1.26.12 darwin/amd64' and request['cgo_enabled']=='1' and request['race'] is True and request['normal'] is False and request['baseline_leaves']==2711 and request['union_leaves']==2729,'native race-only scope')
    require(request['main_input_paths']==list(MAIN_INPUTS),'main reference inputs')
    require(all(request.get(k)==v for k,v in load('ownership.json').items()),'ownership identity')
    contract=load('admission-contract.json');selection=load('selection.json')
    require(selection==contract and request['packages']==contract['packages'],'exact two-package selection')
    require(sum(len(c['selected_roots']) for c in contract['packages'].values())==3 and sum(len(c['required_subtests']) for c in contract['packages'].values())==5,'3roots5subs8IDs')
    main,union,delta,newer=maps()
    require(set(request['payload_paths'])=={e['path'] for e in delta},'all34 nonTRACE overlays')
    for e in delta:
        require(blob((INPUT/'payloads'/e['path']).read_bytes())==e['candidate']['sha'],'payload blob: '+e['path'])
        if e['main']:require(blob((INPUT/'preimages'/e['path']).read_bytes())==e['main']['sha'],'preimage blob: '+e['path'])
    require(sha((INPUT/'fixture.patch').read_bytes())=='cbdf89083c8135484b9dc92d9484426c928226946044f23b3f04a864d5c277b6','exact fixture patch')
    require(source_selection_proof()==load('source-preparation.json')['selection_source_proof'],'source-derived selection')
    return contract


def admission_contract(request,hashes):
    require(request['status']=='OPEN' and request['launch_authorized'] is True and type(request['independent_review_sha256']) is str and re.fullmatch('[0-9a-f]{64}',request['independent_review_sha256']),'PREPARED_NOT_OPEN')
    return validate_prepared_contract(request,hashes)


def source_selection_proof():
    paths={'internal/api/export_memory_test.go':INPUT/'payloads/internal/api/export_memory_test.go','internal/api/fr095_export_bounds_test.go':INPUT/'fixture-context/internal/api/fr095_export_bounds_test.go','internal/service/fr095_bounds_test.go':INPUT/'fixture-context/internal/service/fr095_bounds_test.go'}
    roots={}
    for target,c in load('selection.json')['packages'].items():
        roots[target]={}
        for name in c['selected_roots']:
            candidates=[n for n,p in paths.items() if n.startswith(target+'/') and re.search(r'^func '+re.escape(name)+r'\\(t \\*testing\\.T\\)',p.read_text(),re.M)]
            require(len(candidates)==1,'exact source root declaration '+name);roots[target][name]=candidates[0]
    bounds=paths['internal/api/fr095_export_bounds_test.go'].read_text()
    for name in ('bounded_complete','size_limit_service_and_spool','duration_limit'):
        require('t.Run("'+name+'", func(t *testing.T)' in bounds,'literal API subtest '+name)
    for name in ('service_payload_cap','api_archive_cap'):
        require('{"'+name+'",' in bounds,'table API child '+name)
    return {'roots':roots,'required_subtests':load('selection.json')['packages']['internal/api']['required_subtests'],'source_derived_only':True,'actual_Go_discovery':False}


def create_combination(main,union,delta,newer):
    paths=[e['path'] for e in delta]
    for e in delta:
        name=e['path'];path=R.SOURCE/name
        if e['main']:require(path.read_bytes()==(INPUT/'preimages'/name).read_bytes(),'main preimage '+name)
        else:require(not path.exists(),'new path exists '+name)
        path.parent.mkdir(parents=True,exist_ok=True);raw=(INPUT/'payloads'/name).read_bytes()
        R.SNAPSHOT.setdefault('source',{})[name]={'bytes':len(raw),'sha256':sha(raw),'git_blob':e['candidate']['sha'],'git_mode':e['candidate']['mode']}
        path.write_bytes(raw);path.chmod(0o755 if e['candidate']['mode']=='100755' else 0o644)
    expected=sorted([(' M ' if e['main'] else '?? ')+e['path'] for e in delta],key=lambda x:x[3:])
    require(sorted(git('status','--porcelain=v1','--untracked-files=all').splitlines(),key=lambda x:x[3:])==expected,'exact16modified18added')
    git('add','--',*paths)
    require(git('diff','--cached','--name-status',MAIN).splitlines()==sorted([('M\\t' if e['main'] else 'A\\t')+e['path'] for e in delta],key=lambda x:x[2:]),'staged34 scope')
    require(git('write-tree')==PRETRACE and leafmap(PRETRACE)==union,'full intended preTRACE tree')
    pre=manifest(union);R.save('pretrace-manifest.json',pre);R.SNAPSHOT['source']=pre
    require(all(union[n]==v for n,v in main.items() if n not in paths),'all unrelated main paths preserved')
    require(all(union[n]==v for n,v in newer.items()),'all28 newer main paths preserved')
    # New fixture shifts citation lines: never reuse prior711 TRACE as qualified output.
    R.run('go','run','./scripts/traceability','-head',MAIN,'-o',TRACE)
    generated=(R.SOURCE/TRACE).read_bytes();R.save_bytes('generated/TRACEABILITY.md',generated)
    final=dict(union);final[TRACE]=dict(union[TRACE],sha=blob(generated))
    R.SNAPSHOT['source'][TRACE]={'bytes':len(generated),'sha256':sha(generated),'git_blob':blob(generated),'git_mode':union[TRACE]['mode']}
    post=manifest(final)
    require(post.keys()==pre.keys() and all(post[n]==v for n,v in pre.items() if n!=TRACE),'all2728 nonTRACE entries preserved during generator')
    require(set(git('diff','--name-only').splitlines())<={TRACE},'only TRACE generator output allowed')
    R.run('go','run','./scripts/traceability','-head',MAIN,'-check','-o',TRACE)
    require((R.SOURCE/TRACE).read_bytes()==generated and manifest(final)==post,'freshness read-only full source')
    git('add','--',TRACE);tree=git('write-tree');require(leafmap(tree)==final,'derived full final tree')
    R.save('observed-final-tree.json',{'tree':tree,'pretrace_tree':PRETRACE,'leaves':2729,'unchanged_nontrace':2728,'generated_trace_sha256':sha(generated),'generated_trace_blob':blob(generated),'head_argument':MAIN,'generator_write_commands':1,'freshness_commands':1,'before_commit_and_compile':True,'prior_tree_reused':False})
    R.save('derived-final-manifest-before-commit.json',post)
    git('-c','user.name=Circula isolated qualification','-c','user.email=circula-qualification@invalid','commit','-m','Runner-local actual main plus retained overlays and export memory fixture')
    head=git('rev-parse','HEAD');R.SNAPSHOT['source']=source_binding(head,tree,final,MAIN);R.SNAPSHOT['candidate_head']=head
    R.save('candidate-commit.json',{'head':head,'tree':tree,'parent':MAIN,'published':False,'runner_local_only':True,'buildvcs':True})
    return head,tree,final

''' +q[end:]
start=q.index('def validate_go_list(');end=q.index('\ndef canonical_command(',start)
q=q[:start]+'''def validate_go_list(package,final,target):
    require(target in TARGETS,'target package')
    root=R.SOURCE.resolve();module=package.get('Module',{});name=target.rsplit('/',1)[-1]
    require(package.get('Name')==name and package.get('ImportPath')==MODULE+'/'+target and Path(package.get('Dir','')).resolve()==root/target and not package.get('Error') and not package.get('Incomplete'),'library GoList package/error binding')
    require(module.get('Path')==MODULE and module.get('Main') is True and Path(module.get('Dir','')).resolve()==root and Path(module.get('GoMod','')).resolve()==root/'go.mod' and module.get('GoVersion')=='1.26.12' and 'Replace' not in module and not module.get('Error'),'actual root module')
    for field in ('GoFiles','TestGoFiles','CgoFiles','XTestGoFiles','IgnoredGoFiles','SFiles','HFiles','CFiles','CXXFiles','MFiles','FFiles','SysoFiles','SwigFiles','SwigCXXFiles'):
        values=package.get(field,[])
        require(type(values) is list and all(type(v) is str and v and '/' not in v and '\\\\' not in v and v not in ('.','..') for v in values) and len(values)==len(set(values)),'GoList array names')
        require(all(target+'/'+v in final for v in values),'GoList source outside full tree')
    active=package.get('TestGoFiles',[])+package.get('XTestGoFiles',[])
    require(len(active)==len(set(active)) and active,'library Test+XTest files disjoint and present')
    fields={'internal/api':{'TestGoFiles':['export_memory_test.go','fr095_export_bounds_test.go']},'internal/service':{'XTestGoFiles':['fr095_bounds_test.go']}}
    for field,names in fields[target].items():require(set(names)<=set(package.get(field,[])),'selected source file class '+field)
    require(not package.get('CgoFiles'),'bound library itself pure Go; dependencies CGO1')


def parse_buildinfo(raw,head,race=True,target=None):
    require(target in TARGETS and race is True,'race-only exact target')
    lines=raw.splitlines();require(lines and lines[0].endswith(': go1.26.12'),'retained Go version')
    settings={};paths=[];modules=[];deps=[]
    for line in lines[1:]:
        fields=line.strip().split('\\t');require(fields and fields[0] in ('path','mod','dep','build'),'unknown/replacement buildinfo record')
        if fields[0]=='path':paths.append(fields[1:])
        elif fields[0]=='mod':modules.append(fields[1:])
        elif fields[0]=='dep':
            require(len(fields)==4 and fields[1] and fields[2] and fields[3].startswith('h1:') and fields[1] not in deps,'exact unique dependency record');deps.append(fields[1])
        else:
            require(len(fields)==2 and '=' in fields[1],'setting syntax');k,v=fields[1].split('=',1);require(k not in settings,'duplicate setting');settings[k]=v
    vcs=R.SNAPSHOT.get('vcs',{});require(vcs.get('head')==head,'bound candidate Git identity')
    require(paths==[[MODULE+'/'+target+'.test']] and modules==[[MODULE,vcs.get('expected_module_version')]],'source-derived library testmain path/root module/pseudoversion')
    expected={'GOOS':'darwin','GOARCH':'amd64','CGO_ENABLED':'1','-race':'true','vcs':'git','vcs.revision':head,'vcs.modified':'false','vcs.time':vcs['committer_utc_RFC3339']}
    require(all(settings.get(k)==v for k,v in expected.items()),'native race clean candidate VCS')
    return settings


def retained_metadata(binary,head,target):
    require(binary.is_file() and not binary.is_symlink() and bool(binary.stat().st_mode & 0o111),'regular executable retained MachO')
    before=R.digest(binary);raw=R.run('go','version','-m',str(binary));require(raw.splitlines()[0]==str(binary)+': go1.26.12','queried binary path')
    settings=parse_buildinfo(raw,head,True,target);passive=parse_macho(binary.read_bytes())
    require(passive['GoVersion']=='go1.26.12','passive MachO version')
    require([l.strip() for l in raw.splitlines()[1:] if l.strip()]==[l.strip() for l in passive['module_text'].splitlines() if l.strip()],'complete SDK/passive module record disagreement')
    require(parse_buildinfo(str(binary)+': '+passive['GoVersion']+'\\n'+passive['module_text'],head,True,target)==settings and R.digest(binary)==before,'SDK/passive metadata or bytes changed')
    record={'sha256':before,'bytes':binary.stat().st_size,'buildinfo':settings,'passive_MachO':passive,'go_version_m_receipt':len(R.RECEIPTS)-1,'retained_executable':binary.name,'race':True,'target':target}
    R.save(target.rsplit('/',1)[-1]+'-race-binary.json',record);return record


def run_in_package(target,*argv):
    require(target in TARGETS,'exact target cwd')
    root=R.SOURCE;env=dict(R.ENV);package=root/target
    require(package.is_dir() and package.resolve()==package,'package cwd')
    R.SOURCE=package
    try:return R.run(*argv)
    finally:
        R.SOURCE=root;unchanged=R.ENV==env;R.ENV=env;require(unchanged,'package execution changed ROOT environment')

''' +q[end:]
q=q.replace("sum('-race' in c for c in tests)==1","sum('-race' in c for c in tests)==2").replace('exact2 retained normal/race compiles','exact2 retained race-only compiles').replace('exact2 retained normal/race native runtimes','exact2 retained race-only native runtimes')
q=q.replace("require(trace==[('go','run','./scripts/traceability','-head',MAIN,'-check','-o',TRACE)],'zero generation/one readonly freshness')","require(trace==[('go','run','./scripts/traceability','-head',MAIN,'-o',TRACE),('go','run','./scripts/traceability','-head',MAIN,'-check','-o',TRACE)],'exactly one generation and one readonly freshness')")
start=q.index('def main():');end=q.index('\ndef execute(',start)
q=q[:start]+'''def main():
    global PHASE
    PHASE='input_admission';request,hashes=archive_inputs();selection=admission_contract(request,hashes);R.input_sdk_binding()
    require(R.SOURCE!=INPUT and R.SOURCE not in INPUT.parents and INPUT not in R.SOURCE.parents and (R.SOURCE/'.git').is_dir() and R.OUT!=R.SOURCE and R.OUT not in R.SOURCE.parents and R.SOURCE not in R.OUT.parents and R.OUT not in INPUT.parents and INPUT not in R.OUT.parents,'separate regular source/input/output')
    current=R.capacity();R.save('admission.json',current);require(current['disk']>=1<<30 and current['memory']>=7<<29,'admission1GiBdisk3.5GiBheuristic')
    PHASE='four_native_controls'
    import native_controls
    native_controls.qualify(R);controls_result=['positive','descendant','deadline','output'];require(time.monotonic()-R.START<1800,'root deadline')
    mainmap,union,delta,newer=maps();PHASE='main_source_binding'
    before=source_binding(MAIN,MAIN_TREE,mainmap);R.SNAPSHOT['source']=before;R.save('baseline-before-manifest.json',before)
    for name in MAIN_INPUTS:require((R.SOURCE/name).read_bytes()==(INPUT/'main-inputs'/name).read_bytes(),'main reference '+name)
    PHASE='sdk_binding';sdk,goenv=bind_sdk();sdk_phase('01-before-combination')
    gofiles=[str(INPUT/'payloads'/e['path']) for e in delta if e['path'].endswith('.go')];require(len(gofiles)==33,'all33 Go payloads')
    require(R.run(str(sdk/'bin/gofmt'),'-l',*gofiles)=='' and R.RECEIPTS[-1]['stderr']['bytes']==0,'readonly gofmt all33')
    PHASE='formatter_discovery_readiness';formatter=prepare_formatter(sdk);sdk_phase('02-formatter-ready')
    PHASE='combination';head,tree,final=create_combination(mainmap,union,delta,newer);sdk_phase('03-derived-final-before-compile')
    PHASE='dependencies';R.run('go','mod','download');R.run('go','mod','verify');R.run('go','build','-p=1','modernc.org/sqlite');source_binding(head,tree,final,MAIN);sdk_phase('04-after-modules')
    summaries={}
    for i,target in enumerate(TARGETS):
        label=target.rsplit('/',1)[-1]+'-race';contract=selection['packages'][target];roots=contract['selected_roots'];pattern='^('+'|'.join(roots)+')$'
        package=json.loads(R.run('go','list','-json','./'+target));validate_go_list(package,final,target);R.save(label+'-go-list.json',package)
        PHASE=label+'_compile';binary=R.OUT/('qualified-'+label+'.test')
        R.run('go','test','-race','-c','-o',str(binary),'./'+target)
        R.SNAPSHOT.setdefault('binary',{})[str(binary)]={'sha256':R.digest(binary),'bytes':binary.stat().st_size}
        R.save(label+'-MachO-before-metadata.json',R.SNAPSHOT['binary']);metadata=retained_metadata(binary,head,target)
        listed=run_in_package(target,str(binary),'-test.list',pattern).splitlines()
        require(R.RECEIPTS[-1]['stderr']['bytes']==0 and len(listed)==len(set(listed))==len(roots) and set(listed)==set(roots),'actual retained native root discovery')
        R.save(label+'-test-list.json',listed);source_binding(head,tree,final,MAIN);sdk_phase(str(5+i*2).zfill(2)+'-before-'+label);rediscover_formatter()
        PHASE=label+'_runtime'
        raw=run_in_package(target,str(formatter),'-t','-p',MODULE+'/'+target,str(binary),'-test.v=test2json','-test.count=1','-test.parallel=2','-test.timeout=14m','-test.run',pattern)
        require(R.RECEIPTS[-1]['exit']==0 and R.RECEIPTS[-1]['stderr']['bytes']==0,'native runtime exit/stderr')
        summary=validate_events([json.loads(line) for line in raw.splitlines()],contract);summaries[target]=summary;R.save(label+'-summary.json',summary)
        require(R.digest(binary)==metadata['sha256'],'retained executable changed');source_binding(head,tree,final,MAIN);sdk_phase(str(6+i*2).zfill(2)+'-after-'+label)
    require(sum(v['PASS_roots'] for v in summaries.values())==3 and sum(v['PASS_subtests'] for v in summaries.values())==5 and sum(v['terminals'] for v in summaries.values())==10,'aggregate3roots5subs2packagePASS10terminals')
    PHASE='final_integrity';rediscover_formatter();validate_command_accounting()
    require(json.loads(R.run('go','env','-json',*GOENV_KEYS))==goenv and R.run('go','version')=='go version go1.26.12 darwin/amd64','final SDK environment/version')
    after=source_binding(head,tree,final,MAIN);require(after==R.SNAPSHOT['source'],'source changed');R.save('candidate-final-manifest.json',after);sdk_phase('09-final')
    integrity=final_integrity();require(all(not v['mismatches'] for v in integrity.values()),'final integrity');require(time.monotonic()-R.START<1800,'root deadline')
    R.save('result.json',{'status':'QUALIFIED_SELECTED_EXPORT_MEMORY_NATIVE_MACOS_RACE','main':MAIN,'candidate_head':head,'candidate_tree':tree,'leaves':2729,'summary':summaries,'native_macos_executed':True,'race_executed':True,'normal_executed':False,'retained_MachO_executed':True,'retained_formatter_executed':True,'formatter_readiness_product_tests':0,'runner_local_commit_published':False,'full_suite':False,'native_controls':controls_result,'escaping_descendants_contained':False,'hard_resource_caps':False,'minimum':R.MINIMUM,'seconds':time.monotonic()-R.START,**execution_accounting()})

''' +q[end:]
write('qualify_macos.py',q)
rt=(ROOT/'runtime.py').read_text().replace("EVIDENCE='backup216-main-combination-macos-evidence'","EVIDENCE='export-memory-native-evidence'")
write('runtime.py',rt)
workflow=(OLD/'workflow.yml').read_text().replace('Actual-main PR216 Mac retained normal and race qualification','Export memory fixture Mac retained race qualification').replace('reconciliation/2026-12-27-backup216-main-combination-macos/profile',PREFIX).replace('.github/workflows/circula-backup216-main-combination-macos.yml',WORKFLOW).replace('Qualify actual-main PR216 Mac retained combination 20261227',MESSAGE).replace('backup216-main-combination-macos','export-memory-native').replace('CGO1 normal and race selection','CGO1 race-only selection')
write('workflow.yml',workflow)
root='TestFR095APIExportSizeAndDurationBounds';subs=[root+'/bounded_complete',root+'/size_limit_service_and_spool',root+'/size_limit_service_and_spool/service_payload_cap',root+'/size_limit_service_and_spool/api_archive_cap',root+'/duration_limit']
selection={'packages':{'internal/api':{'package':'github.com/djshellshoxxx/circula/internal/api','selected_roots':['TestExportStreamsWithBoundedMemory',root],'required_subtests':subs},'internal/service':{'package':'github.com/djshellshoxxx/circula/internal/service','selected_roots':['TestFR095ExportDurationLimitFailsHonestly'],'required_subtests':[]}},'readiness_product_tests':0,'actual_Go_discovery':False,'total_roots':3,'total_subtests':5,'total_identities':8,'total_package_PASS':2,'total_terminals':10}
dump('selection.json',selection);dump('admission-contract.json',selection)
ownership={'owner':'codex-autonomous-01a2318d-20261201','global_owner_state':'ACTIVE','workers_finished':False,'xSync':'UNRECONCILED','task':'CORE-export-memory-native-profile-20261227','profile_owner':'circula-export-memory-native-profile-root-20261227','task_claim_commit':'9be351d099577bb6498ba6840adc1bed80b92966','owner_role':'Existing global integration owner; not owner of this isolated profile'}
dump('ownership.json',ownership)
dump('source-preparation.json',{'status':'PREPARED_NOT_OPEN','main':'92e00eb4d805d62d62c84956b86c43b3b71a4350','main_tree':tree_hash(main),'pretrace_tree':pretrace,'prior_selected_tree':'711dadb7c09af8cb98a7990173c243b922cebc7c','baseline_leaves':2711,'intended_leaves':2729,'nonTRACE_overlays':34,'modified':16,'added':18,'fixture_bytes':len(new),'fixture_sha256':sha(new),'fixture_blob':blob(new),'oldfixture_sha256':sha(old),'final_tree':None,'generated_trace_sha256':None,'trace_policy':'Generate exactly once on full intended source, then readonly freshness; archive derived full manifest and TRACE before ordinary sole-MAIN-child commit and any retained compile.','old_profile_execution_reused':False,'selection_source_proof':{'roots':{'internal/api':{'TestExportStreamsWithBoundedMemory':'internal/api/export_memory_test.go',root:'internal/api/fr095_export_bounds_test.go'},'internal/service':{'TestFR095ExportDurationLimitFailsHonestly':'internal/service/fr095_bounds_test.go'}},'required_subtests':subs,'source_derived_only':True,'actual_Go_discovery':False}})
dump('metadata-source-proof.json',{'status':'SOURCE_DERIVED_NOT_NATIVE_OBSERVED','primary_sources':{'Go-primary/src/cmd/go/internal/load/test.go':sha((ROOT/'Go-primary/src/cmd/go/internal/load/test.go').read_bytes()),'Go-primary/src/cmd/go/internal/load/pkg.go':sha((ROOT/'Go-primary/src/cmd/go/internal/load/pkg.go').read_bytes())},'library_path':'<module>/<target>.test','test_go_files':'internal/api package api TestGoFiles; internal/service package service_test XTestGoFiles allowed and bound','derivation':['load/pkg.go setBuildInfo only for main packages; library package begins without BuildInfo','load/test.go pmain ImportPath=p.ImportPath+.test, Module=p.Module, Name=main','load/test.go nil inherited BuildInfo triggers pmain.setBuildInfo','load/pkg.go setBuildInfo Path=p.ImportPath; -buildvcs=true includes tests; clean VCS status and repository Stat determine exact module pseudoversion'],'native_metadata_not_yet_observed':True})
print(json.dumps({'pretrace_tree':pretrace,'nonTRACE_overlays':len(delta),'leaves':len(union)}))
