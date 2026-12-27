"""Independent passive V4 original archive, actual SDK readiness and WASM startup failure review."""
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
    if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('passive V4 artifact review forbids children')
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
ck(Z.stat().st_size==2833666 and sha(Z)=='ff758ba97d878a70c9f0b261062d01c01adecf62f8f4910994857423510cb425','original V4 ZIP exact size/SHA256')
with zipfile.ZipFile(Z) as z:
    infos=z.infolist();names=[i.filename for i in infos];ck(len(names)==len(set(names))==118,'118 unique original ZIP members');ck(z.testzip() is None,'all118 original ZIP CRCs valid')
    for item in infos:
        path=Path(item.filename);ck(not path.is_absolute() and '..' not in path.parts and not stat.S_ISLNK(item.external_attr>>16),'safe original ZIP member '+item.filename)
        if item.is_dir():continue
        p=N/path;ck(not p.is_symlink() and stat.S_IMODE(p.stat().st_mode)==0o600,'private0600 original extraction '+item.filename);ck(p.read_bytes()==z.read(item),'exact original ZIP bytes '+item.filename)
    ck({str(p.relative_to(N)) for p in N.rglob('*') if p.is_file()}=={i.filename for i in infos if not i.is_dir()},'complete extraction exact original member set')
ck(stat.S_IMODE(N.stat().st_mode)==0o700,'private0700 extraction root')
ck(LOG.stat().st_size==73546 and sha(LOG)=='1c424440dc16fd0d9e05ac682d175fb95943e8a4db48207e825cf75dafc417bb','full original job log exact size/hash');text=LOG.read_text(encoding='utf-8-sig');ck(len(text.splitlines())==345,'all345 complete UTF8 job-log lines retained')
req=read(N/'inputs/request.json');pre=read(N/'inputs/prelaunch-review.json')
ck(sha(N/'inputs/request.json')=='eefa65bcc1c1834dd63079fa6336a5fa13e0918524575f94581657c0dd546ae2','executed OPEN request exact authorized hash')
ck(sha(N/'inputs/prelaunch-review.json')=='4490837984b6f46450d37031cc2515180795b61e2004b11a80ae06a6b7e76d98','executed independent source review exact hash')
prepared=read(R/'profile/prepared-request.json');changed={k for k in set(req)|set(prepared) if req.get(k)!=prepared.get(k)}
ck(changed=={'status','launch_authorized','independent_review_sha256'} and req['status']=='OPEN' and req['launch_authorized'] is True,'root opened exact three authorization fields only')
ck(req['input_pins']==pre['static_input_pins'] and len(req['input_pins'])==48,'all48 static input pins match independent prelaunch source review')
inputs={str(p.relative_to(N/'inputs')):p for p in (N/'inputs').rglob('*') if p.is_file()};ck(set(inputs)==set(req['input_pins'])|{'request.json','prelaunch-review.json','actual-workflow.yml'} and len(inputs)==51,'all51 archived input bindings exact')
for name,h in req['input_pins'].items():ck(sha(inputs[name])==h,'archived static input exact '+name)
ck(sha(inputs['actual-workflow.yml'])==req['input_pins']['workflow.yml'],'actual workflow exact reviewed input')
spec=importlib.util.spec_from_file_location('passive_original_v4',inputs['qualify.py']);q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q);ck(q.validate_request(N/'inputs',inputs['actual-workflow.yml'])==req,'archived OPEN source extraction scope ownership validates passively')
rc=read(N/'receipts.json');manifest=read(N/'RAW-manifest.json');ck(len(rc)==24,'exact24 top-level child receipts');rawbytes=0
for i,r in enumerate(rc):
    ck(r['allowed_exits']==[0] and r['environment_overrides']=={},'no exit or environment waiver '+str(i));ck(r['error'] is None and r['group_empty_confirmed'] is True and r['cleanup_errors']==[],'complete clean process cleanup '+str(i));ck(not any(j.get('result')=='os_error' for j in r['cleanup_journal']),'no hidden cleanup OS error '+str(i))
    wanted=(-15,False,True) if i in (2,3) else ((1,False,False) if i==23 else (0,True,False))
    ck((r['exit'],r['ok'],r['accepted_expected_control'])==wanted,'exact observed exit/control classification '+str(i));ck(r['reason']=={2:'deadline_abort',3:'output_budget_abort'}.get(i),'exact expected control reason '+str(i))
    for stream in ('stdout','stderr'):
        f=r[stream];p=N/f['file'];rawbytes+=p.stat().st_size;ck(p.name=='%02d.%s'%(i,stream) and p.stat().st_size==f['bytes'] and sha(p)==f['sha256'],'complete RAW receipt exact '+str(i)+' '+stream);p.read_text(encoding='utf-8');ck(manifest[p.name]=={'bytes':p.stat().st_size,'sha256':sha(p),'utf8':True},'complete UTF8 RAW manifest '+p.name)
ck(len(manifest)==48 and set(manifest)=={r[s]['file'] for r in rc for s in ('stdout','stderr')},'all48 RAW streams completely accounted')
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
converter=read(R/'review-converter-primary-001.json')['structuredContent']['content'].encode();ck(sources['src/cmd/internal/test2json/test2json.go']=={'bytes':len(converter),'sha256':hashlib.sha256(converter).hexdigest()},'actual SDK converter hash matches independent exact primary')
ck(rc[9]['command'][0]==str(sdk/'bin/gofmt') and len(rc[9]['command'])==12 and (N/'09.stdout').read_bytes()==b'' and rc[9]['stderr']['bytes']==0,'strict gofmt all10 Go module files passed')
binding=read(N/'synthetic-module-binding.json');phase=read(N/'module-before-tests.json');ck(binding==read(R/'profile/reused-v3-git-fixture001/checks.json')['binding'],'actual hosted synthetic Git binding matches unchanged ordinary fixture')
ck(phase['binding']==binding and phase['inventory']==q.inventory(N/'inputs/module') and phase['formatter_boundary']=={'binary':fm,'source_hashes':sources},'actual pretest source/Git/formatter boundary exact')
for i,wanted in [(13,''),(14,binding['synthetic_module_head']),(15,binding['synthetic_module_tree']),(16,binding['synthetic_module_tree']),(17,'')]:ck((N/rc[i]['stdout']['file']).read_text().strip()==wanted,'actual ordinary source Git guard '+str(i))
ck(rc[18]['command']==['go','mod','verify'] and read(N/'19.stdout')['Path']==q.PACKAGE and read(N/'19.stdout')['Main'] is True and (N/'21.stdout').read_text().strip()==q.PACKAGE,'actual stdlib-only module and dependency checks passed')
package=read(N/'target-go-list.json');ck(read(N/'20.stdout')==package and sorted(package['GoFiles'])==sorted(q.ACTIVE_GO) and sorted(package['TestGoFiles'])==sorted(q.ACTIVE_TEST) and sorted(package['IgnoredGoFiles'])==sorted(q.IGNORED) and not package.get('CgoFiles') and not package.get('DepsErrors'),'actual jswasm target source/test/ignored selection exact')
compiled=read(N/'compiled-wasm.json');wasm=N/'qualified.test.wasm';ck(rc[22]['command']==['go','test','-c','-o',str(out/'qualified.test.wasm'),'.'] and wasm.stat().st_size==compiled['bytes']==5452545 and sha(wasm)==compiled['sha256']=='4a489b68356597851f60bfac9fee100d40a428b2fdde3f1efda4baec298df156','actual explicit WASM compiled and retained byte exactly')
ck(wasm.read_bytes()[:8]==bytes.fromhex(compiled['magic_version_hex'])==b'\0asm\x01\0\0\0' and compiled['binding']==binding,'retained compiled WASM v1 and ordinary source Git binding')
expected23=[fm['path'],'-p',q.PACKAGE,'-t',str(sdk/'lib/wasm/go_js_wasm_exec'),str(out/'qualified.test.wasm'),'-test.v=test2json','-test.run=^TestQualificationEmbeddedBuildInfoWitness$','-test.timeout=2m']
ck(rc[23]['command']==expected23 and rc[23]['stderr']['bytes']==0 and rc[23]['stdout']['bytes']==8886,'same actual formatter invokes SDKNode retained WASM; clean exit1 startup failure')
raw=(N/'23.stdout').read_text();events=[q.strict_json(x) for x in raw.splitlines()];ck(len(events)==47 and events[0]['Action']=='start' and events[-1]['Action']=='fail' and all(e['Package']==q.PACKAGE and not e.get('Test') and e['Action'] in ('start','output','fail') for e in events),'actual target observation is47 package-only events with no Test identities')
trace=''.join(e.get('Output','') for e in events);ck(trace.startswith('fatal error: newosproc: not implemented\n') and 'runtime/os_wasm.go:114' in trace and 'runtime.newm1' in trace and 'runtime.init.6()' in trace,'actual GoWASM runtime started and failed creating unsupported OS thread during runtime init')
ck('QUALIFICATION_BUILDINFO_JSON' not in trace and not any(e['Action'] in ('run','pass','skip') for e in events),'no witness/test run/pass/skip/metadata marker occurred')
reject(lambda:q.validate_events(raw,(q.ROOTS[-1],),()),'target startup fatal under strict metadata terminal oracle');reject(lambda:q.validate_buildinfo_marker(raw,binding['synthetic_module_head']),'missing actual runtime metadata marker')
failure=read(N/'FAILED.json');ck(failure['classification']==q.CLASSIFICATION and failure['not_qualified'] is True and failure['receipts']==24 and failure['error'].startswith("RuntimeError('child_or_environment_failure: "),'failed receipt remains FAILED, never expected-fault acceptance')
ck(read(N/'launch.json')==dict(rc[-1],state='completed'),'final launch journal exact failed actual command')
for name in ('explicit-wasm-runtime-summary.json','module-after-explicit-witness.json','positive-summary.json','module-after-positive.json','expected-failure-summary.json','module-after-mutants.json','module-final.json','final-integrity.json'):ck(not (N/name).exists(),'unreached metadata/positive/fault/final artifact absent '+name)
source=inputs['qualify.py'].read_text();runner=inputs['reference/wasm_exec_node.js'].read_text();shell=inputs['reference/go_js_wasm_exec'].read_text()
ck("GOMAXPROCS='2'" in source and "GOMAXPROCS='1'" not in source and 'go.env = Object.assign({ TMPDIR: require("os").tmpdir() }, process.env);' in runner and 'exec node ' in shell,'source-bound host GOMAXPROCS2 inherited unchanged through official SDKNode environment')
primary=read(R/'review-wasm-fatal-primary-001.json');contents=[]
for i,row in enumerate(primary):
    ck(row['status']=='fulfilled' and not row['value']['isError'],'exact Go1.26.12 fatal primary fetch '+str(i));item=row['value']['structuredContent'];body=item['content'].encode();ck(hashlib.sha1(b'blob '+str(len(body)).encode()+b'\0'+body).hexdigest()==item['sha'],'exact fatal primary Git blob '+str(i));contents.append(item['content'])
oswasm,proc,debug=contents
ck('func getCPUCount() int32 {\n\treturn 1\n}' in oswasm and 'func newosproc(mp *m) {\n\tthrow("newosproc: not implemented")\n}' in oswasm,'exact wasm primary declares single CPU and unsupported new OS thread')
ck('strconv.ParseInt(gogetenv("GOMAXPROCS"), 10, 32)' in proc and 'procs = int32(n)' in proc and 'if procresize(procs) != nil' in proc,'scheduler startup directly accepts positive GOMAXPROCS environment before procresize')
ck('if GOARCH == "wasm" && n > 1 {\n\t\tn = 1' in debug and 'newosproc(mp)' in proc,'runtime API wasm clamp is distinct from startup environment parse and native thread path')
capacity=[json.loads(line) for line in (N/'capacity-observations.jsonl').read_text().splitlines()]
for i,row in enumerate(capacity):
    mem=re.findall(r'^MemAvailable:\s+([1-9][0-9]*)\s+kB\s*$',row['raw'],re.M);ck(row['error'] is None and row['disk']>=512<<20 and len(mem)==1 and int(mem[0])*1024==row['memory']['memory'] and row['memory']['memory']>=2<<30,'valid actual cooperative resource observation '+str(i))
admission=read(N/'workflow-admission.json');ck(admission['status']=='OPEN_REQUEST_AND_CAPACITY_ADMITTED' and admission['request_sha256']==sha(inputs['request.json']) and admission['capacity']['disk']>=1<<30 and admission['capacity']['memory']>=7<<29,'actual unchanged capacity admission thresholds passed')
printed=[]
for line in text.splitlines():
    i=line.find('{')
    if i<0:continue
    try:value=json.loads(line[i:])
    except ValueError:continue
    if isinstance(value,dict) and {'command','stdout','stderr','group_empty_confirmed'}<=set(value):printed.append(value)
ck(printed[:24]==rc and printed[24:]==[rc[-1]],'all24 job-log receipts exact plus one repeated final failed receipt in traceback; no extra command')
live=[json.loads(row['value']['structuredContent']['content']) for row in read(R/'review-failed-live-api-001.json')];run,jobs,arts=live
for actual,name in zip(live,('native-api-0.json','native-api-1.json','native-api-3.json')):ck(actual==read(R/name),'fresh independent terminal API exact '+name)
ck(run['id']==52071925391 and run['run_attempt']==1 and run['head_sha']=='9848ecab18c71b6414b7377be4c93fb3cfbdcd77' and run['status']=='completed' and run['conclusion']=='failure' and run['event']=='push' and run['path']==q.WORKFLOW,'exact original V4 failed launch attempt1')
ck(jobs['total_count']==len(jobs['jobs'])==1 and read(R/'native-api-2.json')['jobs']==[],'one original job and empty continuation');job=jobs['jobs'][0];ck(job['id']==161008520734 and job['conclusion']=='failure' and job['head_sha']==run['head_sha'],'actual failed job exact launch binding')
steps={s['name']:s for s in job['steps']}
for name,result in [('Admit reviewed OPEN request and Linux capacity before SDK setup','success'),('Set up exact Linux host Go SDK for JS WASM target','success'),('Qualify process controls and source-slice JS WASM runtime','failure'),('Retain complete RAW receipts and inputs even on failure','success')]:ck(steps[name]['conclusion']==result,'actual hosted step result '+name)
ck(arts['total_count']==len(arts['artifacts'])==1 and read(R/'native-api-4.json')['artifacts']==[],'one original artifact and empty continuation');artifact=arts['artifacts'][0];ck(artifact['id']==17961141538 and artifact['size_in_bytes']==Z.stat().st_size and artifact['digest']=='sha256:'+sha(Z) and artifact['workflow_run']['id']==run['id'] and artifact['workflow_run']['head_sha']==run['head_sha'],'original ZIP API digest size run head exact')
ck(not attempts,'zero reviewer child attempts or native probes')
report={'decision':'REVIEWED_V4_WASM_STARTUP_GOMAXPROCS_THREAD_FAILURE_NO_TEST_QUALIFICATION','acceptance':False,'formal_acceptance':False,'source_adopted':False,'classification':'WASM_RUNTIME_STARTUP_ENVIRONMENT_GOMAXPROCS2_NEWOSPROC_FAILURE','run':run['id'],'job':job['id'],'artifact':artifact['id'],'attempt':1,'head':run['head_sha'],'check_count':len(checks),'checks':checks,'receipts':24,'complete_RAW_files':48,'complete_RAW_bytes':rawbytes,'archived_input_bindings':51,'actual_native_process_controls_passed':4,'actual_formatter_discovery':True,'actual_formatter_functional_host_readiness_passed':True,'formatter_host_readiness_Go_WASM_test_ids':0,'SDK_base_files':10,'SDK_small_formatter_source_files':6,'gofmt_Go_files':10,'explicit_WASM_compile_commands':1,'retained_WASM_startup_attempts':1,'target_test_run_ids':0,'target_test_PASS_ids':0,'metadata_observations':0,'positive_suites_executed':0,'fault_controls_executed':0,'final_SDK_Node_source_boundary_reached':False,'archive':fp(Z),'complete_UTF8_log':dict(fp(LOG),lines=len(text.splitlines())),'retained_formatter':fp(binary),'retained_WASM':fp(wasm),'real_child_attempts':attempts,'primary_source':fp(R/'review-wasm-fatal-primary-001.json'),'limits':['V4 remains FAILED. The retained actual WASM entered Go runtime startup and failed before any test identity or runtime metadata witness ran; no metadata absence or product assertion defect is established.','Actual SDK builtin discovery and native formatter functional Python readiness passed, with no Go/WASM test identity. Strict10-file gofmt/module/target selection and one WASM compilation passed within this failed attempt.','Only initial SDKbase10/Node/source and pretest formatter/source boundaries exist; later source phases/final Node/SDK/retained-WASM rechecks were not reached. Retained binaries are original archive observations, not a final integrity result.','Exact upstream source plus archived source-bound inheritance explains host GOMAXPROCS2 reaching single-thread GoWASM startup. A separate reviewed target-only launch environment and stronger GOMAXPROCS1 runtime witness are source-feasible only; no V5 permission or target success follows.','No local Go/Node/formatter/SDK/wrapper/browser/native target probes were executed. All original assertions/stamping/resource controls and prior closed failed profiles remain intact.','No full Circula/native unknown OS/browser/dependency/race/device/support/adoption/formal/protection/main or integration authority acceptance follows.']}
with (R/'review-failure-003.json').open('x') as f:json.dump(report,f,indent=2);f.write('\n')
print(json.dumps({'decision':report['decision'],'check_count':len(checks),'receipts':24,'complete_RAW_files':48,'complete_RAW_bytes':rawbytes}))
