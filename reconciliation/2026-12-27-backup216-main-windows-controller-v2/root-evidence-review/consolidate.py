"""Independent bounded stdlib native-evidence reconciliation. Never imports artifact code."""
import sys
sys.dont_write_bytecode=True
forbidden=[]
def guard(event,args):
    if event.startswith(('subprocess.','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','socket.')) or event=='ctypes.dlopen':
        forbidden.append(event);raise RuntimeError('blocked passive-review action: '+event)
sys.addaudithook(guard)
import collections
import contextlib
import hashlib
import json
import os
from pathlib import Path,PureWindowsPath,PurePosixPath
import struct
import traceback
import zipfile

os.umask(0o077)
ROOT=Path(__file__).resolve().parent
BASE=ROOT.parent
CAP=BASE/'original-native-capture'
NATIVE=CAP/'original-native'
ATTEMPT=ROOT/'attempts'/sys.argv[1]
ATTEMPT.mkdir(parents=True,exist_ok=False)
(ATTEMPT/'inputs').mkdir()
(ATTEMPT/'inputs/consolidate.py').write_bytes(Path(__file__).read_bytes())
checks=[]
observations={}
def require(condition,label):
    if not condition:raise AssertionError(label)
def check(label,condition):require(condition,label);checks.append(label)
def sha(raw):return hashlib.sha256(raw).hexdigest()
def raw(path):
    require(path.is_file() and not path.is_symlink(),'regular retained file')
    require(path.stat().st_size<=64<<20,'bounded retained file')
    return path.read_bytes()
def load(name,root=NATIVE):return json.loads(raw(root/name))
def relative(name,root=NATIVE):
    p=PureWindowsPath(name)
    require(not p.is_absolute() and not p.drive and all(x not in ('..','.') for x in p.parts),'safe original relative name')
    return root.joinpath(*p.parts)
def receipt_raw(rec,field):
    path=relative(rec[field]['file']);data=raw(path)
    require(len(data)==rec[field]['bytes'] and sha(data)==rec[field]['sha256'],'original RAW byte/hash agreement')
    return data

def tree_oid(entries):
    tree={}
    for name,e in entries.items():
        parts=PurePosixPath(name).parts
        require(not name.startswith('/') and all(x not in ('..','.') for x in parts),'safe tree leaf')
        branch=tree
        for part in parts[:-1]:branch=branch.setdefault(part,{})
        require(parts[-1] not in branch,'distinct tree leaf');branch[parts[-1]]=(e['mode'],e['sha'])
    def visit(branch):
        children=[]
        for name,value in branch.items():
            directory=isinstance(value,dict);mode,oid=('40000',visit(value)) if directory else value
            children.append((name.encode()+(b'/' if directory else b''),mode.encode()+b' '+name.encode()+b'\0'+bytes.fromhex(oid)))
        body=b''.join(v for _,v in sorted(children));return hashlib.sha1(b'tree '+str(len(body)).encode()+b'\0'+body).hexdigest()
    return visit(tree)

def parse_tree(data):
    out={}
    for rec in data.decode().split('\0'):
        if not rec:continue
        fields,name=rec.split('\t',1);mode,kind,oid=fields.split();require(kind=='blob' and name not in out,'original Git leaf scope')
        out[name]={'mode':mode,'type':kind,'sha':oid}
    return out

def pe_metadata(data):
    require(data[:2]==b'MZ' and len(data)>=64,'PE DOS')
    p=struct.unpack_from('<I',data,60)[0];require(data[p:p+4]==b'PE\0\0','PE header')
    machine,count,_,_,_,optional,_=struct.unpack_from('<HHIIIHH',data,p+4)
    require(machine==0x8664 and 0<count<=96,'PE native amd64')
    start=p+24;require(struct.unpack_from('<H',data,start)[0]==0x20b,'PE32+')
    headers=start+optional+40*count;require(headers<=len(data),'PE section headers')
    matches=[]
    for i in range(count):
        s=start+optional+40*i;vsize,vaddr,size,offset=struct.unpack_from('<IIII',data,s+8);flags=struct.unpack_from('<I',data,s+36)[0]
        require(offset<=len(data) and size<=len(data)-offset,'PE section file bounds')
        if size and vsize and vaddr and flags&~0x600000==0xc0000040:
            require(offset>=headers,'PE data outside headers');section=data[offset:offset+size]
            pos=0
            while True:
                pos=section.find(b'\xff Go buildinf:',pos)
                if pos<0:break
                if (vaddr+pos)%16==0:matches.append(section[pos:])
                pos+=1
    require(len(matches)==1,'one native inline metadata record')
    b=matches[0];require(len(b)>=32 and b[14]==8 and b[15]&2,'native64 inline record')
    def string(offset):
        n=0;shift=0
        for _ in range(10):
            require(offset<len(b),'bounded metadata varint');v=b[offset];offset+=1
            require(shift<63 or v<=1,'uint64 metadata length');n|=(v&127)<<shift
            if v<128:break
            shift+=7
        else:raise AssertionError('metadata varint overflow')
        require(n<=len(b)-offset,'bounded metadata string');return b[offset:offset+n],offset+n
    version,offset=string(32);module,offset=string(offset)
    require(len(module)>=33 and module[-17:-16]==b'\n','binary-framed module metadata')
    return version.decode(),module[16:-16].decode()

def module_record(text):
    paths=[];mods=[];settings={}
    for line in text.splitlines():
        f=line.strip().split('\t')
        if f[0]=='path':paths.append(f[1:])
        if f[0]=='mod':mods.append(f[1:])
        if f[0]=='build':
            k,v=f[1].split('=',1);require(k not in settings,'unique native setting');settings[k]=v
        require(f[0]!='=>','no native module replacement')
    return paths,mods,settings

def event_summary(data,roots,subtests,skip=None,excluded=None,package=None):
    events=[json.loads(l) for l in data.decode().splitlines()]
    require(all(type(e)is dict for e in events),'actual JSON event objects')
    expected=(set(roots)-({excluded} if excluded else set()))|set(subtests)
    states={};passes=[];skips=[];counts=collections.Counter();outputs=[];skip_outputs=[];started=False;finished=False
    for e in events:
        require(e.get('Package')==package and not finished,'exact package and terminal boundary');a=e.get('Action');counts[a]+=1
        name=e.get('Test');require('Test' not in e or type(name)is str and name in expected,'exact native test identity')
        if a=='start':require(not started and not states and name is None,'single initial package start');started=True
        elif a=='run':
            require(started and name in expected and name not in states,'unique actual test run')
            if '/' in name:require(states.get(name.rsplit('/',1)[0]) in ('run','pause'),'actual immediate parent active')
            states[name]='run'
        elif a=='pause':require(states.get(name)=='run','pause follows run');states[name]='pause'
        elif a=='cont':require(states.get(name)=='pause','cont follows pause');states[name]='run'
        elif a=='output':
            require(type(e.get('Output')) is str,'original output chunks');outputs.append(e['Output'])
            if name==skip:skip_outputs.append(e['Output'])
        elif a in ('pass','skip'):
            if name is None:
                require(a=='pass' and set(states)==expected and all(s in ('pass','skip') for s in states.values()),'package PASS after all native identities');finished=True
            else:
                require(states.get(name)=='run' and not any(k.startswith(name+'/') and v not in ('pass','skip') for k,v in states.items()),'native test terminal lifecycle')
                require((a=='skip')==(name==skip),'only original selected skip');states[name]=a
                (skips if a=='skip' else passes).append(name)
        else:raise AssertionError('unexpected native action')
    require(started and finished and set(states)==expected,'complete exact actual native lifecycle')
    joined=''.join(outputs).lower();require(not any(s in joined for s in ('panic:','fatal error:','data race')),'no combined actual diagnostics')
    if skip:require('symlink privileges vary on Windows' in ''.join(skip_outputs),'unchanged original skip reason')
    return {'events':len(events),'actions':dict(counts),'PASS_roots':sum('/' not in n for n in passes),'PASS_subtests':sum('/' in n for n in passes),'PASS_identities':len(passes),'original_skip':len(skips),'package_PASS':1,'terminals':len(passes)+len(skips)+1,'run_identities':len(states)},passes,skips


def consolidate():
    identity=load('identity.json',CAP);run=load('native-api-0.json',CAP);jobs=load('native-api-1.json',CAP);artifacts=load('native-api-3.json',CAP)
    check('hosted run/job/artifact identity and successful terminal',run['id']==52111786136 and run['status']=='completed' and run['conclusion']=='success' and jobs['total_count']==1 and jobs['jobs'][0]['id']==161136260326 and jobs['jobs'][0]['conclusion']=='success' and artifacts['total_count']==1 and artifacts['artifacts'][0]['id']==17977668181)
    check('complete API pagination',load('native-api-2.json',CAP)['jobs']==[] and load('native-api-4.json',CAP)['artifacts']==[])
    zipraw=raw(CAP/'original-original.zip');lograw=raw(CAP/'original-job.log')
    check('original ZIP size and digest',len(zipraw)==21272072 and sha(zipraw)=='2d8610912292a917d2462f1bdc9bcf5c777ac7b5c2e1822c657fb60d084d5416')
    check('original log size and digest',len(lograw)==39565 and sha(lograw)=='08d68391c7143dfeb07aec8bef1d9e0359a2a1de522ebb9cfca0c54cda69f397')
    check('API original artifact digest',artifacts['artifacts'][0]['digest']=='sha256:'+sha(zipraw))
    zipfiles={}
    with zipfile.ZipFile(CAP/'original-original.zip') as z:
        require(z.testzip() is None,'all original ZIP member CRCs')
        for info in z.infolist():
            require(not info.is_dir(),'file-only original ZIP inventory')
            p=PurePosixPath(info.filename);require(not p.is_absolute() and all(x not in ('..','.') for x in p.parts) and '\\' not in info.filename,'safe ZIP member')
            require(info.filename not in zipfiles and info.file_size<=64<<20,'unique bounded original member')
            data=z.read(info);require(data==raw(NATIVE/info.filename),'original ZIP versus retained extraction')
            zipfiles[info.filename]={'bytes':len(data),'sha256':sha(data)}
    extracted={str(p.relative_to(NATIVE)) for p in NATIVE.rglob('*') if p.is_file()}
    check('all391 original ZIP members CRC and exact extraction',len(zipfiles)==391 and set(zipfiles)==extracted)
    emitted_original=load('evidence-manifest.json');emitted={PureWindowsPath(k).as_posix():v for k,v in emitted_original.items()};require(len(emitted)==len(emitted_original),'distinct normalized emitted paths');expected_omissions={'inputs/Go-primary/src/cmd/go/internal/cache/cache.go','formatter-sdk-source/src/cmd/go/internal/cache/cache.go'}
    check('emitted388 manifest records valid',len(emitted)==388 and all(zipfiles[k]==v for k,v in emitted.items()))
    check('manifest two cache.go omissions explicit and original bodies retained',set(zipfiles)-set(emitted)==expected_omissions|{'evidence-manifest.json'})
    observations['archive']={'original_zip_bytes':len(zipraw),'zip_members':len(zipfiles),'CRC_passed':391,'original_extraction_byte_matches':391,'native_emitted_manifest_entries':388,'emitted_manifest_excludes_itself':True,'additional_manifest_omissions':sorted(expected_omissions),'full_archive_independently_hash_bound':True,'original_log_bytes':len(lograw)}
    # Actual OPEN authority is compared without exporting its body or identifiers.
    request=load('inputs/request.json');prepared=load('request.json',BASE/'writer');hashes=load('input-hashes.json')
    require(request['status']=='OPEN' and request['launch_authorized'] is True,'actual admitted request OPEN')
    expected=dict(prepared);expected.update({k:request[k] for k in ('status','launch_authorized','independent_review_sha256')})
    check('root opened only three authority fields from frozen request',request==expected and request['independent_review_sha256']==sha(raw(BASE/'reviewer/independent-review.json')))
    check('all85 executed frozen pins and86 archived input hashes',len(request['pins'])==85 and len(hashes)==86 and all(sha(raw(NATIVE/'inputs'/n))==v==sha(raw(BASE/'writer'/n)) for n,v in request['pins'].items()) and all(sha(raw(NATIVE/'inputs'/n))==v for n,v in hashes.items()))
    check('actual workflow equals frozen pinned workflow',raw(NATIVE/'inputs/actual-workflow.yml')==raw(BASE/'writer/workflow.yml'))
    rs=load('receipts.json');require(len(rs)==71,'71 ordinary command receipts')
    stderr_nonzero=[];stdout_total=0;stderr_total=0;all_min=[];cleanup_count=0
    for i,r in enumerate(rs):
        directory='command-%03d'%i;original=load(directory+'/receipt.json')
        for key,value in original.items():
            if key in ('stdout','stderr'):
                require({k:v for k,v in value.items() if k!='file'}=={k:v for k,v in r[key].items() if k!='file'},'aggregate preserves original RAW hashes/bytes')
                require(relative(r[key]['file'])==NATIVE/directory/value['file'],'aggregate RAW command-relative path')
            else:require(r[key]==value,'aggregate preserves original command receipt')
        require(r['command']==r['argv'] and r['original_command_directory']==directory,'original literal argv preserved')
        require(r['exit']==0 and r['ok'] is True and r['error'] is None and r['job_assigned'] is True and r['job_empty_confirmed'] is True and r['cleanup_errors']==[],'all ordinary native children clean successful JobObject cleanup')
        require(r['spawn_assignment_window'] is True and r['poll_seconds']==0.2 and r['output_budget']==128<<20,'original cooperative runtime bounds')
        out=receipt_raw(r,'stdout');err=receipt_raw(r,'stderr');stdout_total+=len(out);stderr_total+=len(err);cleanup_count+=1
        require(r['final_capacity']['disk']>=512<<20 and r['final_capacity']['memory']>=2<<30,'ordinary final abort capacity passed')
        require(r['minima']['disk']>=512<<20 and r['minima']['memory']>=2<<30,'ordinary sampled abort capacity passed');all_min.append(r['minima'])
        if err:
            lines=err.decode().splitlines()
            if i in (13,17,19):require(all('LF will be replaced by CRLF' in l for l in lines),'only Git LF-CRLF notices');category='Git LF-to-CRLF notice'
            elif i==18:require(err==b'traceability: docs/TRACEABILITY.md is up to date\n','read-only TRACE freshness notice');category='TRACE up-to-date notice'
            else:raise AssertionError('unexpected nonempty ordinary stderr')
            stderr_nonzero.append({'receipt':i,'bytes':len(err),'lines':len(lines),'category':category})
    check('all71 original receipts aggregate RAW hashes bytes and cleanup',True)
    controls=load('native-controls/controls.json');require(list(controls)==['positive','descendant','timeout','output'],'four exact native controls')
    control_raw_bytes=0
    for name,r in controls.items():
        original=load('native-controls/'+name+'/receipt.json');require(original==r,'original control receipt exact')
        require(r['job_assigned'] and r['job_empty_confirmed'] and not r['cleanup_errors'],'control JobObject cleanup')
        for field in ('stdout','stderr'):
            data=raw(NATIVE/'native-controls'/name/r[field]['file']);require(sha(data)==r[field]['sha256'] and len(data)==r[field]['bytes'],'control original RAW agreement');control_raw_bytes+=len(data)
        require(r['stderr']['bytes']==0,'native controls stderr empty')
        require((r['ok'] and r['exit']==0 and r['error'] is None) if name in ('positive','descendant') else (not r['ok'] and r['exit']==125 and ('deadline' if name=='timeout' else 'output budget') in r['error']),'expected positive or intentional negative control result')
        cleanup_count+=1;all_min.append(r['minima'])
    check('four original native controls RAW and expected negative outcomes',True)
    observations['receipts']={'ordinary_commands':71,'native_controls':4,'total_original_receipts':75,'ordinary_exit_zero':71,'job_assigned_and_empty_no_cleanup_errors':cleanup_count,'ordinary_stdout_bytes':stdout_total,'ordinary_stderr_bytes':stderr_total,'ordinary_nonempty_stderr':stderr_nonzero,'control_RAW_bytes':control_raw_bytes,'target_runtime_receipt':53,'target_runtime_stdout_bytes':rs[53]['stdout']['bytes'],'target_runtime_stderr_bytes':rs[53]['stderr']['bytes']}
    minima={k:min(x[k] for x in all_min) for k in ('disk','memory')}
    observations['capacity']={'minimum_sampled_disk_bytes_all75':minima['disk'],'minimum_sampled_available_memory_bytes_all75':minima['memory'],'admission_disk_bytes':load('admission.json')['disk'],'admission_memory_bytes':load('admission.json')['memory'],'ordinary_children_final_abort_capacity_passed':71,'polled_output_budget_bytes':128<<20,'poll_seconds':0.2,'root_deadline_seconds':1800,'child_deadline_seconds':900,'readiness_child_deadline_seconds':15,'limits_are_cooperative':True,'assignment_window_contained':False}
    sdk=load('sdk-before.json');goenv=sdk['goenv'];environment=load('environment.json');env=environment['qualification'];source=PureWindowsPath(goenv['GOMOD']).parent
    check('native actual SDK before and final RAW environment/version agree',json.loads(receipt_raw(rs[7],'stdout'))==goenv==json.loads(receipt_raw(rs[62],'stdout')) and receipt_raw(rs[6],'stdout')==receipt_raw(rs[63],'stdout')==b'go version go1.26.12 windows/amd64\n')
    check('actual Go mode module Git roots and normal config',goenv['GOOS']==goenv['GOHOSTOS']=='windows' and goenv['GOARCH']==goenv['GOHOSTARCH']=='amd64' and goenv['CGO_ENABLED']=='0' and goenv['GOVERSION']=='go1.26.12' and goenv['GOFLAGS']=='-buildvcs=true -mod=readonly -p=2' and goenv['GOTOOLCHAIN']=='local' and goenv['GOWORK']=='off' and environment['normal_git_configuration'] is True and PureWindowsPath(env['GOMOD'])==source/'go.mod' and PureWindowsPath(env['GIT_DIR'])==source/'.git' and PureWindowsPath(env['GIT_WORK_TREE'])==source and PureWindowsPath(env['GIT_INDEX_FILE'])==source/'.git/index')
    check('actual seven fixed SDK files five executables',len(sdk['files'])==7 and sum(PureWindowsPath(n).suffix=='.exe' for n in sdk['files'])==5)
    package=json.loads(receipt_raw(rs[41],'stdout'));check('actual GoList rooted complete native package',package['ImportPath']=='github.com/djshellshoxxx/circula/cmd/circula' and package['Name']=='main' and not package.get('Error') and not package.get('Incomplete') and PureWindowsPath(package['Dir'])==source/'cmd/circula' and package['Module']['Main'] is True and PureWindowsPath(package['Module']['Dir'])==source and PureWindowsPath(package['Module']['GoMod'])==source/'go.mod' and package['Module']['GoVersion']=='1.26.12' and 'Replace' not in package['Module'] and not package.get('CgoFiles'))
    observations['native_mode']={'runner':'windows-2022','Go':'go1.26.12','GOOS':'windows','GOARCH':'amd64','CGO_ENABLED':'0','normal_only':True,'race_executed':False,'strict_gofmt_payloads':len(rs[8]['command'])-2,'root_module_and_Git_environment_preserved':True,'fixed_SDK_files':7,'fixed_SDK_executables':5}
    require(receipt_raw(rs[8],'stdout')==b'' and rs[8]['stderr']['bytes']==0 and len(rs[8]['command'])-2==32,'strict gofmt32 RAW')
    candidate=load('candidate-commit.json');tree=load('observed-final-tree.json')
    check('private sole-MAIN native candidate tree and read-only TRACE reuse',candidate['tree']==tree['tree']=='711dadb7c09af8cb98a7990173c243b922cebc7c' and candidate['parent']=='92e00eb4d805d62d62c84956b86c43b3b71a4350' and candidate['runner_local_only'] is True and candidate['published'] is False and candidate['buildvcs'] is True and tree['leaves']==2729 and tree['generator_write_commands']==0 and tree['freshness_commands']==1 and tree['generated_trace_sha256']=='24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67')
    baseline=load('baseline-before-manifest.json');pre=load('pretrace-manifest.json');finalsource=load('candidate-final-manifest.json');mainmap={e['path']:{k:e[k] for k in ('mode','type','sha')} for e in load('inputs/main-tree.json')['tree'] if e['type']=='blob'}
    check('independent actual RAW main preTRACE final Git trees',parse_tree(receipt_raw(rs[5],'stdout'))==mainmap and tree_oid(mainmap)=='4257381893b828d1a0e14989bb2c81bd3ca9cfcd' and tree_oid(parse_tree(receipt_raw(rs[16],'stdout')))=='479486432b510561974c956a48d0ef79783bdd3a' and all(tree_oid(parse_tree(receipt_raw(rs[i],'stdout')))==candidate['tree'] for i in (21,29,39,50,59,69)))
    require(len(baseline)==2711 and len(pre)==len(finalsource)==2729,'actual source manifest leaf counts')
    check('all2728 nonTRACE pre-final source manifest records unchanged',all(pre[n]==v for n,v in finalsource.items() if n!='docs/TRACEABILITY.md'))
    check('full final source manifest modes and blobs equal RAW final Git tree',{n:{'mode':v['git_mode'],'type':'blob','sha':v['git_blob']} for n,v in finalsource.items()}==parse_tree(receipt_raw(rs[69],'stdout')))
    for i in (24,34,45,54,64):require(receipt_raw(rs[i],'stdout')==b'HEAD\n','detached actual candidate')
    for i in (25,35,46,55,65):require(receipt_raw(rs[i],'stdout').decode().strip()==candidate['head'],'actual private candidate head')
    for i in (26,27,36,37,47,48,56,57,66,67):require(receipt_raw(rs[i],'stdout').decode().strip()==candidate['tree'],'actual clean HEAD/index final tree')
    for i in (28,38,49,58,68):require(receipt_raw(rs[i],'stdout')==b'','actual final clean Git status')
    for i in (30,40,51,60,70):require(receipt_raw(rs[i],'stdout').decode().strip()==candidate['parent'],'actual sole MAIN parent')
    check('repeated detached head index clean status and sole MAIN parent RAW',True)
    metadata=load('normal-binary.json');binary=raw(NATIVE/'qualified-normal.test.exe');version,module=pe_metadata(binary);sdkmodule='\n'.join(l.strip() for l in receipt_raw(rs[43],'stdout').decode().splitlines()[1:] if l.strip());paths,mods,settings=module_record(module)
    check('retained product PE original SHA size complete SDK/passive native metadata',len(binary)==metadata['bytes']==34025472 and sha(binary)==metadata['sha256'] and version=='go1.26.12' and sdkmodule=='\n'.join(l.strip() for l in module.splitlines() if l.strip()) and settings==metadata['buildinfo'] and paths in ([['github.com/djshellshoxxx/circula/cmd/circula']],[['github.com/djshellshoxxx/circula/cmd/circula.test']]) and len(mods)==1 and mods[0][0]=='github.com/djshellshoxxx/circula' and settings['vcs.revision']==candidate['head'] and settings['vcs.modified']=='false' and settings['GOOS']=='windows' and settings['GOARCH']=='amd64' and settings['CGO_ENABLED']=='0' and '-race' not in settings)
    selection=load('inputs/selection.json');roots=selection['selected_roots'];subs=selection['required_subtests'];excluded='TestLockRefusesSymlink';contract=load('inputs/admission-contract.json')
    # Derive the original Windows skip and Unix-only exclusion from frozen source constants, without importing code.
    import ast
    assignments={}
    for node in ast.parse(raw(NATIVE/'inputs/admission.py')).body:
        if isinstance(node,ast.Assign) and len(node.targets)==1 and isinstance(node.targets[0],ast.Name) and isinstance(node.value,ast.Constant):assignments[node.targets[0].id]=node.value.value
    skip=assignments['SKIP'];excluded=assignments['EXCLUDED'];package_name=assignments['PACKAGE']
    listed=receipt_raw(rs[44],'stdout').decode().splitlines();check('actual retained product discovery exactly35 Windows roots',len(listed)==len(set(listed))==35 and set(listed)==set(roots)-{excluded} and listed==load('normal-test-list.json'))
    runtime=rs[53];require(PureWindowsPath(runtime['cwd'])==source/'cmd/circula','actual product package cwd')
    summary,passes,skips=event_summary(receipt_raw(runtime,'stdout'),roots,subs,skip,excluded,package_name)
    check('independent actual71 PASS plus originalSKIP packagePASS73 terminals',summary['PASS_roots']==34 and summary['PASS_subtests']==37 and summary['PASS_identities']==71 and summary['original_skip']==1 and summary['package_PASS']==1 and summary['terminals']==73 and {k:summary[k] for k in load('normal-summary.json')}==load('normal-summary.json'))
    binding=load('formatter-binding.json');formatter=raw(NATIVE/'retained-formatter/test2json.exe');fv,fmodule=pe_metadata(formatter);fpaths,fmods,fsettings=module_record(fmodule)
    check('retained formatter separate native PE and complete SDK metadata',len(formatter)==binding['original_and_copy']['bytes']==2680320 and sha(formatter)==binding['original_and_copy']['sha256'] and sha(formatter)!=sha(binary) and fv=='go1.26.12' and fpaths==[['cmd/test2json']] and not fmods and fsettings==binding['buildinfo'] and fsettings['GOOS']=='windows' and fsettings['GOARCH']=='amd64' and fsettings['CGO_ENABLED']=='0' and '\n'.join(l.strip() for l in receipt_raw(rs[10],'stdout').decode().splitlines()[1:] if l.strip())=='\n'.join(l.strip() for l in fmodule.splitlines() if l.strip()))
    discoveries=[rs[i] for i in (9,52,61)];discovered=[receipt_raw(r,'stdout').decode().strip() for r in discoveries]
    check('three actual bound SDK discoveries same cache origin',len(set(discovered))==1 and discovered[0]==binding['original_resolved_path'] and all(r['command'][1:]==['tool','-n','test2json'] and PureWindowsPath(r['command'][0])==PureWindowsPath(goenv['GOROOT'])/'bin/go.exe' and PureWindowsPath(r['cwd'])==source for r in discoveries) and PureWindowsPath(discovered[0]).is_relative_to(PureWindowsPath(env['GOCACHE'])) and not PureWindowsPath(discovered[0]).is_relative_to(PureWindowsPath(goenv['GOROOT'])))
    check('literal retained formatter wraps exact retained product PE',runtime['command'][0]==binding['retained_copy'] and runtime['command'][1:4]==['-t','-p',package_name] and PureWindowsPath(runtime['command'][4]).name=='qualified-normal.test.exe' and '-test.v=test2json' in runtime['command'] and '-test.count=1' in runtime['command'] and '-test.parallel=2' in runtime['command'] and '-test.timeout=14m' in runtime['command'])
    ready,_,_=event_summary(receipt_raw(rs[11],'stdout'),['TestFormatterReadiness'],[],package='qualification/formatter-readiness')
    check('actual formatter readiness separate7events product0',ready['events']==7 and ready['PASS_identities']==1 and ready['terminals']==2 and load('formatter-readiness.json')['product_tests']==binding['product_tests']==0 and rs[11]['command'][0]==binding['retained_copy'] and rs[11]['seconds']<15 and rs[11]['stdout']['bytes']<=16384)
    sources=binding['source_files'];require(len(sources)==42,'observed formatter source inventory42')
    for name,record in sources.items():
        rel=PureWindowsPath(name).relative_to(PureWindowsPath(goenv['GOROOT']));data=raw(NATIVE/'formatter-sdk-source'/Path(*rel.parts))
        require(len(data)==record['bytes'] and sha(data)==record['sha256'],'all retained SDK formatter source hashes')
    official=('src/cmd/go/internal/tool/tool.go','src/cmd/test2json/main.go','src/cmd/internal/test2json/test2json.go','src/cmd/go/internal/work/build.go','src/cmd/go/internal/cache/cache.go')
    check('all42 formatter SDK sources and five official source bodies match',all(raw(NATIVE/'formatter-sdk-source'/name)==raw(NATIVE/'inputs/Go-primary'/name) for name in official))
    final=load('final-integrity.json');check('all final integrity mismatch arrays empty',all(not value['mismatches'] for value in final.values()))
    require(len(final['inputs']['actual'])==86 and len(final['source']['actual'])==2729 and len(final['tools']['actual'])==7 and len(final['binary']['actual'])==1 and len(final['formatter']['actual'])==44,'exact final group coverage')
    check('all final formatter and SDK regular-nonreparse observations true',all(v['regular_nonreparse'] is True for group in ('formatter','tools') for v in final[group]['actual'].values()))
    check('all final source hash and byte records match final source manifest',all(final['source']['actual'][n]['sha256']==v['sha256'] and final['source']['actual'][n]['bytes']==v['bytes'] for n,v in finalsource.items()))
    check('all seven phase binding records preserve SDK inputs workflow formatter',all(load(p.name)['sdk']==sdk['files'] for p in NATIVE.glob('phase-binding-*.json')) and len(list(NATIVE.glob('phase-binding-*.json')))==7)
    observations['source']={'main_leaves':2711,'candidate_leaves':2729,'nonTRACE_records_preserved_pre_to_final':2728,'native_private_commit':candidate['head'],'candidate_tree':candidate['tree'],'ordinary_unpublished_sole_MAIN_parent':True,'new_TRACE_generations':0,'read_only_TRACE_freshness':1,'source_final_integrity_entries':2729,'phase_bindings':7}
    observations['product_events']=summary
    observations['retained_executables']={'product_PE_bytes':len(binary),'product_PE_sha256':sha(binary),'formatter_PE_bytes':len(formatter),'formatter_PE_sha256':sha(formatter),'distinct_original_PE_bodies':True,'three_driver_discoveries_same_origin':True,'formatter_SDK_source_files':42,'formatter_final_objects':44,'readiness_events':7,'readiness_fixture_PASS':1,'readiness_package_PASS':1,'readiness_product_tests':0}
    # Only now compare result claims to independently reconciled originals.
    result=load('result.json')
    check('result claims agree with independently observed originals',result['status']=='QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_WINDOWS_NORMAL' and result['summary']==load('normal-summary.json') and result['actual_test_pass_events']==passes and result['actual_test_skip_events']==skips and result['candidate_head']==candidate['head'] and result['candidate_tree']==candidate['tree'] and result['race_executed'] is False and result['full_suite'] is False and result['hard_resource_caps'] is False and result['assignment_gap_contained'] is False and result['retained_PE_executed'] is True and result['retained_formatter_executed'] is True and result['formatter_readiness_product_tests']==0 and len(result['test_compilations_attempted'])==1 and len(result['target_runtime_commands_attempted'])==1 and result['target_runtime_commands_attempted'][0]['command']==runtime['command'])
    observations['result']={'status':result['status'],'controller_execution_seconds':result['seconds'],'root_recorded_minimum':result['minimum'],'full_suite':False,'race':False,'hard_resource_caps':False,'assignment_gap_contained':False,'native_normal_selection_consistent':True}
    observations['findings']=[{'severity':'coverage_limit','finding':'The emitted native evidence-manifest is not a complete inventory of retained original files. Its broad cache-component exclusion omits two retained official cache.go bodies in addition to the intentional self-exclusion.','emitted_entries':388,'full_original_members':391,'retained_omitted_source_bodies_independently_verified':True,'qualification_assertions_waived':False}]
    check('no forbidden process native or network attempts',not forbidden)

with (ATTEMPT/'stdout.raw').open('x') as stdout,(ATTEMPT/'stderr.raw').open('x') as stderr:
    with contextlib.redirect_stdout(stdout),contextlib.redirect_stderr(stderr):
        try:consolidate();status='PASS'
        except BaseException:
            status='FAIL';traceback.print_exc()
        source_bindings={str(p.relative_to(CAP)):{'bytes':p.stat().st_size,'sha256':sha(raw(p))} for p in CAP.rglob('*') if p.is_file()}
        report={'status':status,'scope':'Independent passive stdlib reconciliation only; no artifact code imported or executable/Go/SDK/controller/native/network actions.','checks_passed':len(checks),'checks':checks,'forbidden_actions':forbidden,'observations':observations,'original_input_bindings':source_bindings,'script_sha256':sha(raw(Path(__file__)))}
        (ATTEMPT/'report.json').write_text(json.dumps(report,indent=2,sort_keys=True)+'\n')
        print(json.dumps({'status':status,'checks_passed':len(checks),'forbidden_actions':forbidden}))
print(json.dumps({'status':status,'checks_passed':len(checks),'forbidden_actions':forbidden,'report_sha256':sha(raw(ATTEMPT/'report.json'))}))
raise SystemExit(0 if status=='PASS' else 1)
