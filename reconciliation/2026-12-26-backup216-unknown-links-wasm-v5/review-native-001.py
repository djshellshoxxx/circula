"""Independent passive V5 original hosted source-slice archive/runtime review; no binary execution."""
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import stat
import sys
import zipfile
R=Path(__file__).resolve().parent;N=R/'native';Z=R/'native-original.zip';LOG=R/'native-job.log';checks=[];attempts=[];sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('passive V5 artifact review forbids children')
sys.addaudithook(audit)
def ck(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def read(p):return json.loads(p.read_text())
def fp(p):return {'path':str(p),'bytes':p.stat().st_size,'sha256':sha(p)}
def reject(call,label):
    try:call()
    except (RuntimeError,ValueError,KeyError,TypeError):checks.append('strictly rejected '+label)
    else:raise AssertionError('unexpected acceptance '+label)
ck(Z.stat().st_size==2883752 and sha(Z)=='581a9282664bb8b45163711316bd7b11bb5721a3bcf2c5ccd7de16925939cd10','original V5 ZIP exact size/SHA256')
with zipfile.ZipFile(Z) as z:
    infos=z.infolist();names=[i.filename for i in infos];ck(len(names)==len(set(names))==227,'227 unique original ZIP members');ck(z.testzip() is None,'all227 original ZIP CRCs valid')
    for item in infos:
        path=Path(item.filename);ck(not path.is_absolute() and '..' not in path.parts and not stat.S_ISLNK(item.external_attr>>16),'safe original ZIP member '+item.filename)
        if item.is_dir():continue
        p=N/path;ck(not p.is_symlink() and stat.S_IMODE(p.stat().st_mode)==0o600,'private0600 original extraction '+item.filename);ck(p.read_bytes()==z.read(item),'exact original ZIP bytes '+item.filename)
    ck({str(p.relative_to(N)) for p in N.rglob('*') if p.is_file()}=={i.filename for i in infos if not i.is_dir()},'complete extraction exact original member set')
ck(stat.S_IMODE(N.stat().st_mode)==0o700,'private0700 extraction root')
ck(LOG.stat().st_size==157952 and sha(LOG)=='92550bd8e199441d52349ac5e5e3f05852a1adde8e892408e59780bbc1b50300','full original job log exact size/hash');text=LOG.read_text(encoding='utf-8-sig');ck(len(text.splitlines())==381,'all381 complete UTF8 job-log lines retained')
req=read(N/'inputs/request.json');pre=read(N/'inputs/prelaunch-review.json')
ck(sha(N/'inputs/request.json')=='20448c021b2f26e89617f46a1bc3e8422f71bb50b204b088c449f26167d277bc','executed OPEN request exact authorized hash')
ck(sha(N/'inputs/prelaunch-review.json')=='5021b71f581cac6ec43950330a17af999d38db08e906b42c3a58eb1b75e9dafd','executed independent source review exact hash')
prepared=read(R/'profile/prepared-request.json');changed={k for k in set(req)|set(prepared) if req.get(k)!=prepared.get(k)}
ck(changed=={'status','launch_authorized','independent_review_sha256'} and req['status']=='OPEN' and req['launch_authorized'] is True,'root opened exact three authorization fields only')
ck(req['input_pins']==pre['static_input_pins'] and len(req['input_pins'])==51,'all51 static input pins match independent prelaunch source review')
inputs={str(p.relative_to(N/'inputs')):p for p in (N/'inputs').rglob('*') if p.is_file()};ck(set(inputs)==set(req['input_pins'])|{'request.json','prelaunch-review.json','actual-workflow.yml'} and len(inputs)==54,'all54 archived input bindings exact')
for name,h in req['input_pins'].items():ck(sha(inputs[name])==h,'archived static input exact '+name)
ck(sha(inputs['actual-workflow.yml'])==req['input_pins']['workflow.yml'],'actual workflow exact reviewed input')
spec=importlib.util.spec_from_file_location('passive_original_v4',inputs['qualify.py']);q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q);ck(q.validate_request(N/'inputs',inputs['actual-workflow.yml'])==req,'archived OPEN source extraction scope ownership validates passively')
rc=read(N/'receipts.json');manifest=read(N/'RAW-manifest.json');ck(len(rc)==73,'exact73 top-level child receipts');rawbytes=0
for i,r in enumerate(rc):
    ck(r['allowed_exits']==[0] and r['environment_overrides']=={},'no exit or environment waiver '+str(i));ck(r['error'] is None and r['group_empty_confirmed'] is True and r['cleanup_errors']==[],'complete clean process cleanup '+str(i));ck(not any(j.get('result')=='os_error' for j in r['cleanup_journal']),'no hidden cleanup OS error '+str(i))
    wanted=(-15,False,True) if i in (2,3) else ((1,False,False) if i in (42,51,60) else (0,True,False))
    ck((r['exit'],r['ok'],r['accepted_expected_control'])==wanted,'exact observed exit/control classification '+str(i));ck(r['reason']=={2:'deadline_abort',3:'output_budget_abort'}.get(i),'exact expected control reason '+str(i))
    for stream in ('stdout','stderr'):
        f=r[stream];p=N/f['file'];rawbytes+=p.stat().st_size;ck(p.name=='%02d.%s'%(i,stream) and p.stat().st_size==f['bytes'] and sha(p)==f['sha256'],'complete RAW receipt exact '+str(i)+' '+stream);p.read_text(encoding='utf-8');ck(manifest[p.name]=={'bytes':p.stat().st_size,'sha256':sha(p),'utf8':True},'complete UTF8 RAW manifest '+p.name)
ck(len(manifest)==146 and set(manifest)=={r[s]['file'] for r in rc for s in ('stdout','stderr')},'all146 RAW streams completely accounted')
controls=read(N/'native-controls-summary.json');ck(controls['status']=='PASS_FOUR_NATIVE_PROCESS_GROUP_CONTROLS' and len(controls['controls'])==4,'actual four native Python controls passed')
for i,kind in enumerate(('positive','descendant','deadline','output')):ck(rc[i]['control']==kind and controls['controls'][i]['receipt']==i and 'NATIVE_'+kind.upper()+'_READY' in (N/rc[i]['stdout']['file']).read_text() and rc[i]['stderr']['bytes']==0,'actual control marker order '+kind)
node=read(N/'node-before.json');tools=read(N/'tools-before.json');goenv=tools['goenv'];sdk=Path(goenv['GOROOT']);out=Path(rc[0]['cwd']).parent
ck(rc[4]['command']==[node['path'],'--version'] and (N/'04.stdout').read_text().strip()==node['version'] and re.fullmatch('[0-9a-f]{64}',node['sha256']) is not None,'actual installed Node path/hash/version observation only')
ck(rc[5]['command']==['go','version'] and (N/'05.stdout').read_text().strip()=='go version go1.26.12 linux/amd64','actual native Linux SDK Go1.26.12 version')
ck(read(N/'06.stdout')==goenv and goenv['GOOS']=='js' and goenv['GOARCH']=='wasm' and goenv['CGO_ENABLED']=='0' and goenv['GOVERSION']=='go1.26.12' and goenv['GOTOOLCHAIN']=='local' and goenv['GOFLAGS']=='-buildvcs=true -mod=readonly -p=2','actual target environment and strict stamping unchanged')
expected_sdk={str(sdk/'bin'/n) for n in ('go','gofmt')}|{str(sdk/'pkg/tool/linux_amd64'/n) for n in ('compile','link','asm','cgo')}|{str(sdk/'lib/wasm'/n) for n in ('go_js_wasm_exec','wasm_exec.js','wasm_exec_node.js')}|{str(sdk/'LICENSE')}
ck(set(tools['sdk'])==expected_sdk and len(tools['sdk'])==10 and tools['node']==node,'actual SDKbase10 separate from formatter and installed Node')
for name in ('Go-LICENSE','go_js_wasm_exec','wasm_exec_node.js'):
    actual=str(sdk/('LICENSE' if name=='Go-LICENSE' else 'lib/wasm/'+name));ck(tools['sdk'][actual]==sha(inputs['reference/'+name]),'actual SDK base official exact input '+name)
ready=read(N/'formatter-readiness.json');fm=ready['formatter'];sources=ready['source_hashes'];binary=N/'formatter.native'
ck(rc[7]['command']==['go','tool','-n','test2json'] and (N/'07.stdout').read_text()==fm['path']+'\n' and rc[7]['stderr']['bytes']==0,'actual SDK builtin discovery clean command/path')
ck(Path(fm['path']).is_relative_to(out/'cache') and fm['cache']==str(out/'cache') and len(fm['path'].split())==1,'actual discovered executable path inside private cache')
ck(binary.stat().st_size==fm['bytes']==2408610 and sha(binary)==fm['sha256']=='1df77797f4d471d3a9f569911505b5a08b9a361a69a8b2373e5308b0ff2763ca','retained actual formatter exact hash and bytes')
header=binary.read_bytes()[:64];ck(header.hex()==fm['ELF_header_hex'] and header[:7]==b'\x7fELF\x02\x01\x01' and int.from_bytes(header[18:20],'little')==62,'retained formatter native amd64 ELF header exact')
ck(ready['discovery_receipt']==7 and ready['functional_receipt']==8 and rc[8]['command']==ready['command']==[fm['path'],'-p',q.PACKAGE+'.formatter-readiness','-t',rc[0]['command'][0],'-I','-c','pass'],'same actual formatter functional Python dispatch command exact')
ck(q.validate_formatter_readiness((N/'08.stdout').read_text())==ready['events'] and rc[8]['stderr']['bytes']==0 and ready['Go_or_WASM_test_identities']==0,'actual clean host readiness exact package start/pass, zero Go/WASM test IDs')
ck(read(N/'formatter-sources-before.json')['source_hashes']==sources and len(sources)==6,'six bounded immediate formatter source hashes retained')
for name,key in [('go-tool-primary.go','src/cmd/go/internal/tool/tool.go'),('test2json-main.go','src/cmd/test2json/main.go')]:ck(sources[key]=={'bytes':inputs['reference/'+name].stat().st_size,'sha256':sha(inputs['reference/'+name])},'actual SDK formatter primary source match '+name)
converter=read(R.parent/'circula-backup216-unknown-links-wasm-v4-20261226/review-converter-primary-001.json')['structuredContent']['content'].encode();ck(sources['src/cmd/internal/test2json/test2json.go']=={'bytes':len(converter),'sha256':hashlib.sha256(converter).hexdigest()},'actual SDK converter hash matches independent exact primary')
ck(rc[9]['command'][0]==str(sdk/'bin/gofmt') and len(rc[9]['command'])==12 and (N/'09.stdout').read_bytes()==b'' and rc[9]['stderr']['bytes']==0,'strict gofmt all10 Go module files passed')
binding=read(N/'synthetic-module-binding.json');module_inventory=q.inventory(N/'inputs/module')
ck(binding==read(R/'profile/git-fixture-runs/001/checks.json')['binding'],'actual hosted synthetic Git binding matches fresh11-entry ordinary fixture')
for start in (13,24,30,62,68):
    for offset,args,want in [(0,['status','--porcelain=v1','--untracked-files=all'],''),(1,['rev-parse','HEAD'],binding['synthetic_module_head']),(2,['rev-parse','HEAD^{tree}'],binding['synthetic_module_tree']),(3,['write-tree'],binding['synthetic_module_tree']),(4,['show','-s','--format=%P','HEAD'],'')]:
        i=start+offset;ck(rc[i]['command']==['git',*args] and (N/rc[i]['stdout']['file']).read_text().strip()==want,'actual ordinary source Git phase guard '+str(i))
for name in ('module-before-tests.json','module-after-explicit-witness.json','module-after-positive.json','module-after-mutants.json','module-final.json'):
    phase=read(N/name);ck(phase['binding']==binding and phase['inventory']==module_inventory and phase['formatter_boundary']=={'binary':fm,'source_hashes':sources},'exact actual module/Git/formatter binary/source phase '+name)
ck(rc[18]['command']==['go','mod','verify'] and read(N/'19.stdout')['Path']==q.PACKAGE and read(N/'19.stdout')['Main'] is True and (N/'21.stdout').read_text().strip()==q.PACKAGE,'actual stdlib-only module and dependency checks passed')
package=read(N/'target-go-list.json');ck(read(N/'20.stdout')==package and sorted(package['GoFiles'])==sorted(q.ACTIVE_GO) and sorted(package['TestGoFiles'])==sorted(q.ACTIVE_TEST) and sorted(package['IgnoredGoFiles'])==sorted(q.IGNORED) and not package.get('CgoFiles') and not package.get('DepsErrors'),'actual jswasm target source/test/ignored selection exact')
ck(package['Dir']==rc[0]['cwd'] and package['Module']['GoMod']==str(Path(rc[0]['cwd'])/'go.mod') and goenv['GOMOD']==package['Module']['GoMod'],'actual GOMOD GoList and source directory are same private module')
compiled=read(N/'compiled-wasm.json');wasm=N/'qualified.test.wasm'
ck(rc[22]['command']==['go','test','-c','-o',str(out/'qualified.test.wasm'),'.'] and wasm.stat().st_size==compiled['bytes'] and 0<wasm.stat().st_size<=128<<20 and sha(wasm)==compiled['sha256']=='9a0f202b32ce612787ec26133a953e942dbafcf2f98902669544ad57acae5ede','actual explicit WASM compiled bounded and retained byte exactly')
ck(wasm.read_bytes()[:8]==bytes.fromhex(compiled['magic_version_hex'])==b'\0asm\x01\0\0\0' and compiled['binding']==binding,'retained compiled WASM v1 and ordinary source Git binding')
launcher=read(N/'target-launcher-binding.json');remote_input=Path(rc[0]['command'][2]).parent
prefix=[rc[0]['command'][0],'-I',str(remote_input/'target_exec.py'),'--runner',str(sdk/'lib/wasm/go_js_wasm_exec'),'--']
import shlex
ck(launcher['target_prefix']==prefix and shlex.split(launcher['implicit_exec_argument'])==prefix and launcher['launcher_sha256']==sha(inputs['target_exec.py']),'actual same pinned launcher/SDKrunner and exact quoted prefix binding')
ck(launcher['host_GOMAXPROCS']=='2' and launcher['target_GOMAXPROCS']=='1' and launcher['sdk_runner']==str(sdk/'lib/wasm/go_js_wasm_exec'),'actual retained launch binding host2 target1')
ck("GOMAXPROCS='2'" in inputs['qualify.py'].read_text() and "result['GOMAXPROCS'] = '1'" in inputs['target_exec.py'].read_text() and 'return os.execve(' in inputs['target_exec.py'].read_text(),'source-bound host compiler/formatter2 with target-only exec replacement1')
expected23=[fm['path'],'-p',q.PACKAGE,'-t',*prefix,str(out/'qualified.test.wasm'),'-test.v=test2json','-test.run=^TestQualificationEmbeddedBuildInfoWitness$','-test.timeout=2m']
ck(rc[23]['command']==expected23 and rc[23]['stderr']['bytes']==0,'same actual formatter dispatches isolated Python launcher on retained WASM')
explicit=read(N/'explicit-wasm-runtime-summary.json');explicit_raw=(N/'23.stdout').read_text();explicit_terms=q.validate_events(explicit_raw,(q.ROOTS[-1],),());explicit_metadata=q.validate_buildinfo_marker(explicit_raw,binding['synthetic_module_head'])
ck(explicit_terms==explicit['terminal']=={q.ROOTS[-1]:'pass','':'pass'} and explicit_metadata==explicit['metadata'] and explicit['receipt']==23 and explicit['wasm_sha256']==sha(wasm),'actual retained explicit metadata witness and package PASS exact binary/hash')
def test_command(roots):return ['go','test','-exec',launcher['implicit_exec_argument'],'-json','-count=1','-p=2','-parallel=2','-timeout=2m','-run','^('+'|'.join(roots)+')$','.']
ck(rc[29]['command']==test_command(q.ROOTS) and rc[29]['stderr']['bytes']==0,'actual implicit positive suite same target launcher and strict flags')
positive=read(N/'positive-summary.json');positive_raw=(N/'29.stdout').read_text();positive_terms=q.validate_events(positive_raw);positive_metadata=q.validate_buildinfo_marker(positive_raw,binding['synthetic_module_head'])
ck(positive_terms==positive['terminal'] and len(positive_terms)==8 and set(positive_terms)==set(q.ROOTS)|set(q.SUBS)|{''} and set(positive_terms.values())=={'pass'},'actual positive exact7 unique test/subtest PASS identities plus package')
ck(positive_metadata==positive['metadata']==explicit_metadata and positive_metadata['go_version']=='go1.26.12' and type(positive_metadata['gomaxprocs']) is int and positive_metadata['gomaxprocs']==1,'both actual binaries independently observed strict Go1.26.12 metadata with target integer GOMAXPROCS1')
for key,want in {'GOOS':'js','GOARCH':'wasm','CGO_ENABLED':'0','vcs':'git','vcs.revision':binding['synthetic_module_head'],'vcs.modified':'false'}.items():ck(positive_metadata['settings'][key]==want,'actual observed strict runtime build setting '+key)
ck(positive['pass_ids']==7 and positive['package_pass'] is True and positive['whole_product'] is False and positive['native_unknown_os'] is False,'runtime acceptance remains source slice only')
for raw,name in ((explicit_raw,'explicit'),(positive_raw,'positive')):
    events=[q.strict_json(x) for x in raw.splitlines()];ck(sum('QUALIFICATION_BUILDINFO_JSON ' in e.get('Output','') for e in events)==1,'exactly one observed actual metadata marker '+name)
    ck(not any(e.get('Action') in ('skip','fail') for e in events),'no skipped/failed actual positive identity '+name)
original={name:(inputs['module/'+name]).read_bytes() for name in q.MODULE_FILES}
def git_tree(files):
    raw=b''
    for name in sorted(files):
        body=files[name];raw+=b'100644 '+name.encode()+b'\0'+hashlib.sha1(b'blob '+str(len(body)).encode()+b'\0'+body).digest()
    return hashlib.sha1(b'tree '+str(len(raw)).encode()+b'\0'+raw).hexdigest()
def git_commit(tree,message):
    body=('tree '+tree+'\nauthor Source slice qualification <qualification@invalid> 1798243200 +0000\ncommitter Source slice qualification <qualification@invalid> 1798243200 +0000\n\n'+message+'\n').encode()
    return hashlib.sha1(b'commit '+str(len(body)).encode()+b'\0'+body).hexdigest()
ck(git_tree(original)==binding['synthetic_module_tree'] and git_commit(binding['synthetic_module_tree'],'Private stdlib JS WASM source-slice qualification fixture')==binding['synthetic_module_head'],'independent synthetic source Git tree and root commit reconstruction')
faults=read(N/'expected-failure-summary.json');ck(len(faults)==3 and [x['kind'] for x in faults]==['path','open','nil'],'exact3 separately committed admission fault controls')
mutations=(('path','func confirmedSingleLink(_ string, _ os.FileInfo) bool { return false }','func confirmedSingleLink(_ string, _ os.FileInfo) bool { return true }','path predicate admitted overwrite without a supported link-count check',35,42),('open','func confirmedSingleLinkFile(_ *os.File, _ os.FileInfo) bool { return false }','func confirmedSingleLinkFile(f *os.File, _ os.FileInfo) bool { return f != nil }','open-file predicate admitted overwrite without a supported link-count check',44,51),('nil','func confirmedSingleLinkFile(_ *os.File, _ os.FileInfo) bool { return false }','func confirmedSingleLinkFile(f *os.File, _ os.FileInfo) bool { return f == nil }','nil-file predicate admitted overwrite',53,60))
for row,(kind,old,new,message,start,idx) in zip(faults,mutations):
    files=dict(original);ck(files['fileident_link_unknown.go'].count(old.encode())==1,'unique original mutation site '+kind);files['fileident_link_unknown.go']=files['fileident_link_unknown.go'].replace(old.encode(),new.encode())
    inv={n:{'bytes':len(b),'sha256':hashlib.sha256(b).hexdigest()} for n,b in files.items()};tree=git_tree(files);head=git_commit(tree,'Private admission predicate expected-failure control '+kind)
    ck(row['source_inventory']==inv and row['binding']=={'head':head,'tree':tree,'parents':''},'independently reconstructed exact mutant source inventory/tree/root commit '+kind)
    ck(row['receipt']==idx and row['exact_original_message']==message and row['zeroFile_mutant_executed'] is False,'actual strict original assertion and no zeroFile mutant '+kind)
    for n in q.MODULE_FILES:
        if n!='fileident_link_unknown.go':ck(inv[n]==module_inventory[n],'mutant preserves original input '+kind+' '+n)
    expected=[['git','init'],['git','add','--',*q.MODULE_FILES],['git','commit','-m','Private admission predicate expected-failure control '+kind],['git','rev-parse','HEAD'],['git','rev-parse','HEAD^{tree}'],['git','show','-s','--format=%P','HEAD'],['git','status','--porcelain=v1','--untracked-files=all'],test_command((q.ROOTS[0],)),['git','status','--porcelain=v1','--untracked-files=all']]
    for offset,command in enumerate(expected):ck(rc[start+offset]['command']==command and rc[start+offset]['cwd']==str(out/('mutant-'+kind)),'actual mutant separate-source command '+kind+' '+str(offset))
    for offset,want in ((3,head),(4,tree),(5,''),(6,''),(8,'')):ck((N/rc[start+offset]['stdout']['file']).read_text().strip()==want,'actual clean root Git observation '+kind+' '+str(offset))
    raw=(N/rc[idx]['stdout']['file']).read_text();terms=q.validate_events(raw,(q.ROOTS[0],),q.SUBS,message)
    ck(terms==row['terminal'] and set(terms)==set(q.SUBS)|{q.ROOTS[0],''} and set(terms.values())=={'fail'},'actual fault exact4 FAIL identities plus package '+kind)
    ck('QUALIFICATION_BUILDINFO_JSON ' not in raw and q.ROOTS[1] not in raw and q.ROOTS[2] not in raw and q.ROOTS[-1] not in raw,'only original admission root executes on mutant '+kind)
    ck(rc[idx]['exit']==1 and rc[idx]['error'] is None and rc[idx]['reason'] is None and rc[idx]['stderr']['bytes']==0 and rc[idx]['cleanup_errors']==[] and rc[idx]['group_empty_confirmed'] is True,'actual expected fault clean exit1 no resource/tool/panic/cleanup waiver '+kind)
final=read(N/'final-integrity.json')
ck(final['status']=='PASS' and final['classification']==q.CLASSIFICATION and final['inputs']==req['input_pins'] and final['request_sha256']==sha(inputs['request.json']),'actual final exact input/request integrity reached')
ck(final['binding']==binding and final['module_inventory']==module_inventory and final['retained_explicit_wasm_sha256']==sha(wasm) and final['retained_explicit_metadata_witness_executed'] is True,'actual final original source/Git/retained WASM witness/hash binding')
ck(final['sdk_base10']==tools['sdk'] and final['formatter']==fm and final['formatter_sources']==sources and final['node']==node,'actual final SDKbase10/cacheformatter/boundedsource/Node boundary equality')
ck(rc[67]['command']==[node['path'],'--version'] and (N/'67.stdout').read_text().strip()==node['version'] and rc[67]['stderr']['bytes']==0,'actual final Node observed path/version unchanged')
ck(read(N/'launch.json')==dict(rc[-1],state='completed') and not (N/'FAILED.json').exists(),'actual completed final launch journal and no failed execution marker')
capacity=[json.loads(line) for line in (N/'capacity-observations.jsonl').read_text().splitlines()]
ck(len(capacity)==216,'all216 actual cooperative capacity observations retained')
for i,row in enumerate(capacity):
    mem=re.findall(r'^MemAvailable:\s+([1-9][0-9]*)\s+kB\s*$',row['raw'],re.M)
    ck(row['error'] is None and row['disk']>=512<<20 and len(mem)==1 and int(mem[0])*1024==row['memory']['memory'] and row['memory']['memory']>=2<<30,'valid actual cooperative resource observation '+str(i))
ck(final['minimum_capacity']['disk']>=512<<20 and final['minimum_capacity']['memory']>=2<<30,'actual child minimum cooperative capacity remains above abort bounds')
admission=read(N/'workflow-admission.json');ck(admission['status']=='OPEN_REQUEST_AND_CAPACITY_ADMITTED' and admission['request_sha256']==sha(inputs['request.json']) and admission['capacity']['disk']>=1<<30 and admission['capacity']['memory']>=7<<29,'actual unchanged admission1GiBdisk/3.5GiBmemory thresholds passed')
for i,r in enumerate(rc):ck(r['seconds']>=0 and r['seconds']<=900 and r['output_budget']==(65536 if i==3 else 128<<20) and (r['stdout']['bytes']+r['stderr']['bytes']<=r['output_budget'] or i==3),'actual bounded child time/output accounting '+str(i))
printed=[]
for line in text.splitlines():
    i=line.find('{')
    if i<0:continue
    try:value=json.loads(line[i:])
    except ValueError:continue
    if isinstance(value,dict) and {'command','stdout','stderr','group_empty_confirmed'}<=set(value):printed.append(value)
ck(printed==rc,'all73 full job-log printed receipts match original complete RAW receipt objects exactly')
live=[]
for i,row in enumerate(read(R/'review-native-live-api-001.json')):
    ck(row['status']=='fulfilled' and not row['value'].get('isError',False),'independent complete terminal API fetch '+str(i));live.append(json.loads(row['value']['structuredContent']['content']))
for i,(actual,name) in enumerate(zip(live,('native-api-0.json','native-api-1.json','native-api-2.json','native-api-3.json','native-api-4.json'))):ck(actual==read(R/name),'independent terminal API equals full retained original '+name)
run,jobs,jobs2,arts,arts2=live
ck(run['id']==52074249665 and run['run_attempt']==1 and run['head_sha']=='314ef392bf2bf0e7260fc3dbbf9140a6ff1b8692' and run['status']=='completed' and run['conclusion']=='success' and run['event']=='push' and run['path']==q.WORKFLOW,'exact original V5 terminal success launch attempt1')
ck(jobs['total_count']==len(jobs['jobs'])==1 and jobs2['jobs']==[],'one original hosted job and complete empty continuation page')
job=jobs['jobs'][0];ck(job['id']==161015847328 and job['conclusion']=='success' and job['head_sha']==run['head_sha'],'actual completed native-host job exact launch binding')
steps={s['name']:s for s in job['steps']}
for name in ('Admit reviewed OPEN request and Linux capacity before SDK setup','Set up exact Linux host Go SDK for JS WASM target','Qualify process controls and source-slice JS WASM runtime','Retain complete RAW receipts and inputs even on failure'):ck(steps[name]['conclusion']=='success','actual hosted successful step '+name)
ck(arts['total_count']==len(arts['artifacts'])==1 and arts2['artifacts']==[],'one original artifact and complete empty continuation page')
artifact=arts['artifacts'][0];ck(artifact['id']==17961282998 and artifact['size_in_bytes']==Z.stat().st_size and artifact['digest']=='sha256:'+sha(Z) and artifact['workflow_run']['id']==run['id'] and artifact['workflow_run']['head_sha']==run['head_sha'],'original ZIP exact API digest size run head binding')
ck(not attempts,'zero reviewer actual exec/children or native probes')
report={'decision':'APPROVED_V5_SOURCE_SLICE_JS_WASM_RUNTIME_ONLY','formal_acceptance':False,'full_product_acceptance':False,'source_adopted':False,'classification':q.CLASSIFICATION,'run':run['id'],'job':job['id'],'artifact':artifact['id'],'attempt':1,'head':run['head_sha'],'check_count':len(checks),'checks':checks,'receipts':len(rc),'complete_RAW_files':len(manifest),'complete_RAW_bytes':rawbytes,'archived_input_bindings':len(inputs),'static_inputs':len(req['input_pins']),'actual_native_process_controls_passed':4,'actual_formatter_discovery':True,'actual_formatter_functional_host_readiness_passed':True,'formatter_host_readiness_Go_WASM_test_ids':0,'SDK_base_files':10,'SDK_small_formatter_source_files':6,'gofmt_Go_files':10,'explicit_WASM_compile_commands':1,'explicit_retained_metadata_test_PASS_ids':1,'explicit_retained_package_PASS':1,'positive_unique_test_subtest_PASS_ids':7,'positive_package_PASS':1,'retained_metadata_identity_repeated_not_additional':True,'actual_metadata_observations':2,'actual_observed_GOMAXPROCS':[explicit_metadata['gomaxprocs'],positive_metadata['gomaxprocs']],'host_GOMAXPROCS_source_bound':'2','actual_admission_fault_controls':3,'fault_test_subtest_fail_ids_per_run':4,'fault_receipts':[42,51,60],'zeroFile_mutant_runs':0,'capacity_observations':len(capacity),'final_SDK_Node_source_binary_boundary_reached':True,'archive':fp(Z),'complete_UTF8_log':dict(fp(LOG),lines=len(text.splitlines())),'retained_formatter':fp(binary),'retained_WASM':fp(wasm),'module_binding':binding,'real_child_attempts':attempts,'independent_terminal_API':fp(R/'review-native-live-api-001.json'),'limits':['Actual hosted evidence qualifies only the exact private stdlib JS/WASM source slice under installed Node and Go1.26.12; no full Circula/SQLite/dependency/native unknown OS/browser/device/race/support/main/fullPR acceptance.','Retained explicit-c WASM metadata witness PASS repeats one of the implicit positive7 unique IDs. The later implicit binary is separate and its byte identity with retained artifact is not claimed. Both actual metadata observations require Go1.26.12/jswasm/CGO0/git/independently observed private root revision/clean and integer runtime GOMAXPROCS1.','Host compiler/formatter GOMAXPROCS2 is source-bound by frozen controller; target1 is observed in both positive binary metadata witnesses. The three mutant runs use the exact same pinned target launcher, with only the original admission root selected; they do not independently emit metadata.','Each separate clean Git-root mutant changes only one original predicate and yields clean exit1 with exact unchanged original assertions and4 fail IDs plus package. No zeroFile mutant executes and no panic/resource/tool/cleanup failure is accepted.','SDKbase10 hashes, installed Node and resolved cached native formatter/retained copy/six bounded SDKsource hashes remain separate observed boundaries. Boundary equality is not continuous monitoring or wholeSDK/source-host auditing.','Cooperative1GiBdisk/3.5GiBMemAvailable admission,512MiB/2GiB abort and polling/time/output controls do not reserve resources or impose hard RSS/output limits; process group escaping descendants remain uncontained and SDK setup is outside continuous polling.','All original source assertions, exact source/extraction/VCS/stamping/ordinary configuration/process/resource/license gates remain; only qualification metadata observes target1 and the pinned launcher changes the child environment. No retained binary, SDK, wrapper, Node or target was executed locally by reviewer.','V1/V2/V3/V4 original failures remain failed, preserved and closed. No Actions rerun/unchanged retry, source adoption, integration transfer, global completion, formal review or protection qualification follows. All policy/privacy/recovery/future-module/SDK-econ-gov-AG/CPS/practical-mail holds persist.']}
with (R/'review-native-001.json').open('x') as f:json.dump(report,f,indent=2);f.write('\n')
print(json.dumps({'decision':report['decision'],'checks':len(checks),'review_sha256':sha(R/'review-native-001.json'),'RAW_files':len(manifest),'RAW_bytes':rawbytes,'WASM_bytes':wasm.stat().st_size}))
