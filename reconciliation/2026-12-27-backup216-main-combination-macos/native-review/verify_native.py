"""Bounded passive original Mac711 evidence verification; no native imports/actions."""
import json,math,re,zipfile,struct
from pathlib import Path,PurePosixPath
from datetime import datetime,timezone
from source_helpers import *
from passive_macho import parse as parse_macho
from event_oracle import validate_events,PACKAGE
from vm_oracle import parse_vm_stat

SDK_FILES=('VERSION','go.env','bin/go','bin/gofmt','pkg/tool/darwin_amd64/compile','pkg/tool/darwin_amd64/link','pkg/tool/darwin_amd64/asm')
FORMATTER_SOURCES=('src/cmd/go/internal/tool/tool.go','src/cmd/test2json/main.go','src/cmd/internal/test2json/test2json.go','src/cmd/go/internal/work/build.go','src/cmd/go/internal/cache/cache.go')

def absolute(text):
    require(type(text) is str and text==text.strip() and text.startswith('/') and not text.startswith('//') and not any(ord(c)<32 or c=='"' for c in text) and '..' not in text.split('/'),'single absolute local POSIX path')
    return PurePosixPath(text)

def records(text):
    rows=[];paths=[];modules=[];settings={}
    for line in text.splitlines():
        line=line.strip()
        if not line:continue
        rows.append(line);f=line.split('\t');require(f[0] in ('path','mod','dep','build'),'unknown/replacement module record')
        if f[0]=='path':paths.append(f[1:])
        if f[0]=='mod':modules.append(f[1:])
        if f[0]=='build':
            require(len(f)==2 and '=' in f[1],'build setting syntax');k,v=f[1].split('=',1);require(k not in settings,'duplicate build setting');settings[k]=v
    return dict(rows=rows,paths=paths,modules=modules,settings=settings)

def product_metadata(text,head,vcs,race):
    r=records(text);s=r['settings']
    require(r['paths'] in ([[PACKAGE]],[[PACKAGE+'.test']]) and r['modules']==[['github.com/djshellshoxxx/circula',vcs['expected_module_version']]],'exact native test path/module pseudoversion')
    expected={'GOOS':'darwin','GOARCH':'amd64','CGO_ENABLED':'1','vcs':'git','vcs.revision':head,'vcs.modified':'false','vcs.time':vcs['committer_utc_RFC3339']}
    require(all(s.get(k)==v for k,v in expected.items()) and (s.get('-race')=='true' if race else '-race' not in s),'native normal/race ABI and VCS metadata')
    return r

class Verifier(SourceMixin):
    def __init__(self,evidence,contract,expected_bytes,identity,apis,archive,log):
        self.root=Path(evidence).resolve();self.contract=contract;self.expected_bytes=expected_bytes;self.expected=json.loads(expected_bytes)
        self.identity=identity;self.apis=apis;self.archive=Path(archive);self.log=Path(log);self.checks=[];self.facts={}
    def read(self,name):
        name=normalized(name);p=self.root/name
        require(p.is_file() and not p.is_symlink() and p.resolve().is_relative_to(self.root) and not any(q.is_symlink() for q in p.parents if q.is_relative_to(self.root)),'missing/nonregular evidence: '+name)
        require(p.stat().st_size<=256<<20,'individual evidence bound');return p.read_bytes()
    def data(self,name):return json.loads(self.read(name))
    def raw_for(self,row):return self.read(row['stdout']['file']).decode().rstrip('\r\n')
    @staticmethod
    def command(row):
        c=list(row['command'])
        if c and PurePosixPath(c[0]).name=='go':c[0]='go'
        return c
    def commands_matching(self,prefix):return [r for r in self.rows if self.command(r)[:len(prefix)]==prefix]
    def api(self):
        run,jobs,jobs2,arts,arts2=self.apis;i=self.identity
        require(i['run_id']==self.contract['target_original_run'] and i['launch_head']==self.contract['target_launch_head'],'frozen original Mac launch/run')
        require(run['id']==i['run_id'] and run['head_sha']==i['launch_head'] and run['run_attempt']==1 and run['event']=='push' and run['head_branch']=='automation/circula-coordinator' and run['repository']['full_name']=='djshellshoxxx/circula','original run binding')
        require(run['status']=='completed' and run['path'].split('@')[0]==self.expected['workflow_path'],'original terminal Mac workflow')
        require(jobs['total_count']==len(jobs['jobs'])==1 and jobs2['total_count']==1 and jobs2['jobs']==[] and arts['total_count']==len(arts['artifacts'])==1 and arts2['total_count']==1 and arts2['artifacts']==[],'complete API pages')
        job=jobs['jobs'][0];art=arts['artifacts'][0]
        require(job['id']==i['job_id'] and job['run_id']==run['id'] and job['head_sha']==run['head_sha'] and job['status']=='completed' and job['labels']==['macos-15-intel'],'original terminal Intel Mac job')
        require(art['id']==i['artifact_id'] and art['workflow_run']['id']==run['id'] and art['workflow_run']['head_sha']==run['head_sha'],'original artifact binding')
        self.api_success=run['conclusion']==job['conclusion']=='success' and all(sum(s['status']=='completed' and s['conclusion']=='success' and s['name']==name for s in job['steps'])==1 for name in ('Execute retained Intel macOS CGO1 normal and race selection','Preserve original evidence and retained MachO executables even after failure'))
        self.artifact=art;return dict(run=run['id'],job=job['id'],artifact=art['id'],conclusion=run['conclusion'])
    def transport(self):
        require(self.archive.stat().st_size<=512<<20,'ZIP bound');raw=self.archive.read_bytes()
        require(len(raw)==self.artifact['size_in_bytes'] and self.artifact['digest']=='sha256:'+sha(raw),'original ZIP API identity')
        with zipfile.ZipFile(self.archive) as z:
            members=z.infolist();names=[normalized(e.filename) for e in members]
            require(len(names)<=20000 and len(set(names))==len(names) and all(not e.is_dir() and (e.external_attr>>16)&0o170000!=0o120000 and e.file_size<=256<<20 for e in members) and sum(e.file_size for e in members)<=2<<30,'bounded unique regular ZIP files')
            require(z.testzip() is None and set(names)=={p.relative_to(self.root).as_posix() for p in self.root.rglob('*') if p.is_file()} and all(z.read(e)==self.read(normalized(e.filename)) for e in members),'all original CRC/extraction bytes')
        retention=json.loads((self.archive.parent/'original-manifest.json').read_bytes())
        require(retention['sha256']==sha(raw) and retention['archive_bytes']==len(raw) and retention['unique_CRC_members']==len(names),'root retention archive identity')
        files={normalized(e['path']):e for e in retention['files']};require(set(files)==set(names) and len(files)==len(retention['files']),'complete retention file inventory')
        for name,e in files.items():b=self.read(name);require(e['bytes']==len(b) and e['sha256']==sha(b),'retention full file hash')
        require(self.log.stat().st_size<=16<<20,'log bound');log=self.log.read_bytes();require(len(log)==self.identity['job_log_bytes'] and sha(log)==self.identity['job_log_sha256'],'original full log identity')
        return dict(files=len(names),archive_sha256=sha(raw),log_sha256=sha(log))
    def manifest(self):
        m=self.data('evidence-manifest.json');actual={p.relative_to(self.root).as_posix() for p in self.root.rglob('*') if p.is_file()}-{'evidence-manifest.json'}
        require(set(m)==actual and not any(n.split('/')[0] in ('cache','modules','tmp') for n in actual),'FULL manifest including nested cache sources')
        for n,e in m.items():b=self.read(n);require(e=={'bytes':len(b),'sha256':sha(b)},'manifest full bytes/hash')
        return dict(nonself_files=len(m),complete=True)
    def inputs(self):
        c=self.contract;r=self.expected;f=c['prepared_request'];require(self.read('inputs/request.json')==self.expected_bytes and sha(self.expected_bytes)==self.identity['OPEN_request_sha256'],'exact root OPEN bytes')
        require(sha(self.expected_bytes)==c['target_OPEN_request_sha256'],'frozen exact root OPEN identity')
        require(r['status']=='OPEN' and r['launch_authorized'] is True and r['independent_review_sha256']==c['independent_prelaunch_review_sha256'],'independent reviewed OPEN')
        require(set(r)==set(f) and all(r[k]==v for k,v in f.items() if k not in c['root_only_mutable_fields']) and r['pins']==c['pins'] and len(r['pins'])==92,'exact frozen Mac92 inputs')
        hashes={'request.json':sha(self.expected_bytes)}
        for n,h in c['pins'].items():hashes[n]=sha(self.read('inputs/'+n));require(hashes[n]==h,'frozen input '+n)
        require(self.data('input-hashes.json')==hashes,'93 observed input hashes')
        require(self.read('inputs/actual-workflow.yml')==self.read('inputs/workflow.yml'),'actual workflow exact bytes')
        self.hashes=hashes;return dict(pins=92,observed_inputs=93)
    def receipts(self):
        self.rows=self.data('receipts.json')
        for index,r in enumerate(self.rows):
            for stream in ('stdout','stderr'):
                e=r[stream];require(e['file']=='%02d.%s'%(index,stream),'flat POSIX original RAW naming');b=self.read(e['file']);require(e['bytes']==len(b) and e['sha256']==sha(b),'complete original RAW')
            require(r['group_empty_confirmed'] is True and r['cleanup_errors']==[] and r['environment_overrides']=={} and r['error'] is None,'POSIX group cleanup/no overrides')
            require(r['allowed_exits']==[0] and type(r['cleanup_journal']) is list,'unchanged allowed exits and cleanup journal')
            require(type(r['seconds']) in (int,float) and math.isfinite(r['seconds']) and r['seconds']>=0,'finite receipt time')
            control=r.get('control')
            if control in ('deadline','output'):require(r['accepted_expected_control'] is True and r['exit'] in (-15,-9) and r['reason']==('deadline_abort' if control=='deadline' else 'output_budget_abort'),'expected negative control SIGTERM/SIGKILL')
            else:require(r['ok'] is True and r['exit']==0 and r['reason'] is None,'successful command')
            require(r['output_budget']==(1024 if control=='output' else 128<<20),'RAW polled budget')
        return dict(commands=len(self.rows),Go_commands=len([r for r in self.rows if self.command(r)[0]=='go']))
    def observations(self):
        obs=[json.loads(line) for line in self.read('capacity-observations.jsonl').splitlines()];require(obs,'pre-SDK observation records')
        for index,r in enumerate(obs):
            require(r['observation_index']==index and r['command']==['/usr/bin/vm_stat'] and r['classification']=='capacity_observation_child_NOT_product_test' and r['exit']==0 and r['error'] is None and not r.get('parse_error'),'separate sequential vm_stat child')
            for stream in ('stdout','stderr'):
                e=r[stream];require(e['file']=='observations/%06d.%s.raw'%(index,stream),'observation RAW index');b=self.read(e['file']);require(e['bytes']==len(b) and e['sha256']==sha(b),'complete observation RAW')
            require(r['stderr']['bytes']==0 and r['stdout']['bytes']<=65536,'postcapture vm_stat bound');parsed=parse_vm_stat(self.read(r['stdout']['file']))
            require(all(r['capacity'][k]==v for k,v in parsed.items()) and r['capacity']['disk']>0,'heuristic original page counts')
        require(self.data('result.json')['capacity_observation_children']==len(obs),'all admission and runtime observation count')
        require({p.relative_to(self.root).as_posix() for p in (self.root/'observations').rglob('*') if p.is_file()}=={f'observations/{i:06d}.{s}.raw' for i in range(len(obs)) for s in ('stdout','stderr')},'exact observation RAW file inventory')
        return dict(children=len(obs),product_tests=0,memory='free+inactive heuristic, not MemAvailable or reservation',timeout_source_seconds=2,postcapture_bound=65536)
    def partial_accounting(self):
        facts={'compilations':[],'product_runtimes':[],'readiness_runtimes':[],'observed_product_RUN':[],'observed_product_PASS':[],'malformed':0}
        for r in self.rows:
            c=self.command(r)
            if c[:2]==['go','test']:facts['compilations'].append(c)
            if c and PurePosixPath(c[0]).name=='test2json':
                if READINESS_PACKAGE in c:facts['readiness_runtimes'].append(c);continue
                if PACKAGE not in c:continue
                facts['product_runtimes'].append(c)
                for line in self.raw_for(r).splitlines():
                    try:e=json.loads(line);require(type(e) is dict,'event object')
                    except (ValueError,TypeError):facts['malformed']+=1;continue
                    if e.get('Test') and e.get('Action') in ('run','pass'):facts['observed_product_'+e['Action'].upper()].append(e['Test'])
        facts['not_standalone_qualification']=True;return facts
    def vcs(self):
        v=self.data('vcs-binding-current.json');head=self.head;require(v['head']==head and v['tags']==[],'candidate untagged identity')
        row=self.rows[v['commit_raw_receipt']];require(self.command(row)==['git','cat-file','commit',head],'original raw commit command');raw=self.read(row['stdout']['file'])
        require(object_id('commit',raw)==head and sha(raw)==v['commit_raw_sha256'],'raw commit object SHA')
        headers=raw.split(b'\n\n',1)[0].decode();require(re.findall(r'^tree (.+)$',headers,re.M)==[FINAL] and re.findall(r'^parent (.+)$',headers,re.M)==[MAIN],'actual raw candidate sole MAIN parent/tree')
        epochs=re.findall(rb'^committer .+ ([0-9]+) [+-][0-9]{4}$',raw.split(b'\n\n',1)[0],re.M);require(epochs==[str(v['committer_epoch']).encode()],'raw committer epoch')
        stamp=datetime.fromtimestamp(v['committer_epoch'],timezone.utc)
        require(v['committer_utc_RFC3339']==stamp.strftime('%Y-%m-%dT%H:%M:%SZ') and v['expected_module_version']=='v0.0.0-'+stamp.strftime('%Y%m%d%H%M%S')+'-'+head[:12],'exact UTC module pseudoversion')
        require(any(self.raw_for(r)=='' for r in self.commands_matching(['git','tag','--list'])) and any(self.raw_for(r)==str(v['committer_epoch']) for r in self.commands_matching(['git','show','-s','--format=%ct','HEAD'])),'read-only original tag/time RAW')
        final=self.data('final-integrity.json')['vcs'];require(final['actual']==v['files'] and final['mismatches']==[] and final['semantic_rechecked_by_child'] is False,'passive final Git identity file inventory')
        require({'HEAD','index'}<=set(v['files']) and any(n.startswith('objects/') for n in v['files']),'nonempty Git identity/object inventory')
        self.vcs_record=v;return dict(head=head,module_version=v['expected_module_version'],files=len(v['files']))
    def sdk(self):
        s=self.data('sdk-before.json');e=s['goenv'];root=absolute(e['GOMOD']).parent;sdk=absolute(e['GOROOT'])
        require(all(e.get(k)==v for k,v in {'GOVERSION':'go1.26.12','GOOS':'darwin','GOHOSTOS':'darwin','GOARCH':'amd64','GOHOSTARCH':'amd64','CGO_ENABLED':'1','GOTOOLCHAIN':'local','GOFLAGS':'-buildvcs=true -mod=readonly -p=2','GOWORK':'off'}.items()),'actual native Mac SDK ABI')
        require(set(s['files'])=={str(sdk/n) for n in SDK_FILES} and absolute(e['GOTOOLDIR'])==sdk/'pkg/tool/darwin_amd64','seven fixed SDK files')
        env=self.data('environment.json');q=env['qualification'];require(env['normal_git_configuration'] is True and env['config_contents_read'] is False,'ordinary Git configuration')
        require(all(q[k]==str(p) for k,p in {'GOMOD':root/'go.mod','GIT_DIR':root/'.git','GIT_WORK_TREE':root,'GIT_INDEX_FILE':root/'.git/index'}.items()),'ROOT module/Git environment')
        require(q['CGO_ENABLED']=='1' and q['GOMAXPROCS']=='2' and q['GOMEMLIMIT']=='700MiB' and q['GOFLAGS']=='-buildvcs=true -mod=readonly -p=2','CGO1 soft bounds flags')
        require(sum(json.loads(self.raw_for(r))==e for r in self.commands_matching(['go','env','-json']))==2,'initial/final native Goenv RAW')
        self.sdkroot=sdk;self.source_root=root;self.qenv=q;return dict(fixed_files=7,target='darwin/amd64',CGO_ENABLED='1')
    def golist(self):
        p=self.data('native-go-list.json');m=p['Module'];root=self.source_root
        require(p['Name']=='main' and p['ImportPath']==PACKAGE and p['Dir']==str(root/'cmd/circula') and not p.get('Error') and not p.get('Incomplete'),'actual native package GoList')
        require(m['Main'] is True and m['Path']=='github.com/djshellshoxxx/circula' and m['Dir']==str(root) and m['GoMod']==str(root/'go.mod') and m['GoVersion']=='1.26.12' and 'Replace' not in m and not m.get('Error'),'exact root GoList module')
        for field,rule in self.data('inputs/admission-contract.json')['go_list'].items():
            values=p.get(field,[]);require(type(values) is list and len(values)==len(set(values)) and set(rule['require'])<=set(values) and not set(rule['exclude'])&set(values) and all(type(n) is str and '/' not in n and 'cmd/circula/'+n in self.final_map for n in values),'Mac source selection '+field)
        rows=self.commands_matching(['go','list','-json','./cmd/circula']);require(len(rows)==1 and json.loads(self.raw_for(rows[0]))==p,'full original GoList RAW')
        return dict(actual_native_module=True,source_contract_checked=True)
    def formatter(self):
        b=self.data('formatter-binding.json');origin=absolute(b['original_resolved_path']);copy=absolute(b['retained_copy']);cache=absolute(self.qenv['GOCACHE']);sdk=self.sdkroot
        require(origin.is_relative_to(cache) and not origin.is_relative_to(sdk) and origin.name=='test2json' and copy==cache.parent/'retained-formatter/test2json','derived original/private formatter paths')
        require(b['SDK_go_sha256']==self.data('sdk-before.json')['files'][str(sdk/'bin/go')] and b['product_tests']==0 and b['source_files']==self.data('formatter-source-before.json'),'bound SDK formatter source inventory')
        expected={}
        for name,value in b['source_files'].items():
            rel=absolute(name).relative_to(sdk).as_posix();raw=self.read('formatter-sdk-source/'+rel);require(value['bytes']==len(raw) and value['sha256']==sha(raw),'actual formatter source bytes');expected[name]=value
        for n in FORMATTER_SOURCES:require(self.read('formatter-sdk-source/'+n)==self.read('inputs/Go-primary/'+n),'five official source references')
        raw=self.read('retained-formatter/test2json');require(0<len(raw)<=64<<20 and b['original_and_copy']=={'bytes':len(raw),'sha256':sha(raw),'executable':True},'formatter retained/original bytes')
        pe=parse_macho(raw);r=records(pe['module_text']);require(pe['GoVersion']=='go1.26.12' and r['paths']==[['cmd/test2json']] and not r['modules'] and not any(line.startswith('dep\t') for line in r['rows']),'formatter native standard SDK identity')
        require(all(r['settings'].get(k)==v for k,v in {'GOOS':'darwin','GOARCH':'amd64','CGO_ENABLED':'1'}.items()) and '-race' not in r['settings'] and b['buildinfo']==r['settings'],'formatter ABI')
        queried=[row for row in self.commands_matching(['go','version','-m']) if self.command(row)[3:]==[str(copy)]];require(len(queried)==1 and self.raw_for(queried[0]).splitlines()[0]==str(copy)+': go1.26.12' and [l.strip() for l in self.raw_for(queried[0]).splitlines()[1:]]==r['rows'],'full formatter SDK/passive records')
        ds=self.commands_matching(['go','tool','-n','test2json']);require(len(ds)==4 and all(self.raw_for(row)==str(origin) for row in ds),'four exact actual discoveries')
        expected[str(origin)]=b['original_and_copy'];expected[str(copy)]=b['original_and_copy'];self.formatter_map=expected;self.formatter_copy=copy
        rows=[row for row in self.rows if row['command'][0]==str(copy) and READINESS_PACKAGE in row['command']];require(len(rows)==1 and rows[0]['stderr']['bytes']==0,'separate readiness original receipt')
        require(rows[0]['command']==[str(copy),'-t','-p',READINESS_PACKAGE,self.data('environment.json')['host']['executable'],'-u',str(self.source_root.parent/'tools'/self.expected['prefix']/'formatter_fixture.py')] and rows[0]['cwd']==str(self.source_root),'literal readiness fixture argv/root cwd')
        ready=readiness_events(self.read(rows[0]['stdout']['file']));require(ready==self.data('formatter-readiness.json'),'readiness bounded events, zero product')
        return dict(source_files=len(b['source_files']),discoveries=4,readiness=ready,sha256=sha(raw))
    def products(self):
        roots=self.data('inputs/selection.json')['selected_tests'];pattern='^('+'|'.join(roots)+')$';summaries={};allpasses=[];allruns=[];runtime_entries=[];compiles=[]
        for race in (False,True):
            mode='race' if race else 'normal';name='qualified-'+mode+'.test';binary=absolute(self.qenv['GOCACHE']).parent/name;raw=self.read(name);meta=self.data(mode+'-binary.json');pe=parse_macho(raw)
            require(meta['bytes']==len(raw) and meta['sha256']==sha(raw) and pe['GoVersion']=='go1.26.12','retained MachO bytes/version')
            passive=product_metadata(pe['module_text'],self.head,self.vcs_record,race);row=self.rows[meta['go_version_m_receipt']]
            require(self.command(row)==['go','version','-m',str(binary)] and self.raw_for(row).splitlines()[0]==str(binary)+': go1.26.12' and [l.strip() for l in self.raw_for(row).splitlines()[1:]]==passive['rows'] and meta['buildinfo']==passive['settings'],'complete target SDK/MachO records')
            compile_argv=['go','test']+(['-race'] if race else [])+['-c','-o',str(binary),'./cmd/circula'];cr=[r for r in self.rows if self.command(r)==compile_argv];require(len(cr)==1 and cr[0]['cwd']==str(self.source_root),'one normal/race compile');compiles.append({'command':compile_argv,'exit':0})
            listed=self.data(mode+'-test-list.json');dr=[r for r in self.rows if r['command']==[str(binary),'-test.list',pattern]];require(len(dr)==1 and len(listed)==31 and set(listed)==set(roots) and self.raw_for(dr[0]).splitlines()==listed,'actual retained discovery31')
            argv=[str(self.formatter_copy),'-t','-p',PACKAGE,str(binary),'-test.v=test2json','-test.count=1','-test.parallel=2','-test.timeout=14m','-test.run',pattern];rr=[r for r in self.rows if r['command']==argv];require(len(rr)==1 and rr[0]['cwd']==str(self.source_root/'cmd/circula') and rr[0]['stderr']['bytes']==0,'literal formatter retained runtime cwd')
            events=[json.loads(l) for l in self.raw_for(rr[0]).splitlines()];summary=validate_events(events,self.data('inputs/admission-contract.json'));require(summary==self.data(mode+'-summary.json'),'original mode summary');summaries[mode]=summary
            allpasses += [e['Test'] for e in events if e.get('Test') and e['Action']=='pass'];allruns += [e['Test'] for e in events if e.get('Test') and e['Action']=='run'];runtime_entries.append({'command':argv,'classification':['go','tool','test2json'],'exit':0})
        result=self.data('result.json');require(result['test_compilations_attempted']==compiles and result['target_runtime_commands_attempted']==runtime_entries and result['actual_test_pass_events']==allpasses and result['actual_test_run_events']==allruns and result['actual_test_skip_events']==[] and result['malformed_runtime_lines']==0,'original actual product accounting')
        require(len(self.commands_matching(['go','test']))==2 and len(self.commands_matching(['go','version','-m']))==3 and [self.command(r) for r in self.commands_matching(['go','run','./scripts/traceability'])]==[['go','run','./scripts/traceability','-head',MAIN,'-check','-o','docs/TRACEABILITY.md']],'no extra compile or implicit runtime; TRACE readonly')
        self.product_summaries=summaries;return dict(modes=summaries,unique_identities=62,mode_PASS_outcomes=124,not_124_distinct_tests=True)
    def finals(self):
        final=self.data('final-integrity.json');require(set(final)=={'inputs','tools','source','binary','formatter','workflow','vcs'} and all(not v['mismatches'] for v in final.values()),'all seven final integrity groups')
        for group in ('inputs','tools','source','binary','formatter'):
            for n,v in final[group]['actual'].items():require(v['regular_nonreparse'] is True,'final observed regular objects')
        require(set(final['inputs']['actual'])==set(self.hashes) and all(v['sha256']==self.hashes[n] for n,v in final['inputs']['actual'].items()),'final input hashes')
        source=self.data('candidate-final-manifest.json');require(len(source)==2729 and set(source)==set(final['source']['actual']) and all(final['source']['actual'][n]['sha256']==v['sha256'] and final['source']['actual'][n]['bytes']==v['bytes'] and final['source']['actual'][n]['executable']==(v['git_mode']=='100755') for n,v in source.items()),'complete final source/modes')
        sdk=self.data('sdk-before.json')['files'];require(set(final['tools']['actual'])==set(sdk) and all(final['tools']['actual'][n]['sha256']==v for n,v in sdk.items()),'seven final SDK hashes')
        require(set(final['formatter']['actual'])==set(self.formatter_map) and all(final['formatter']['actual'][n]['sha256']==v['sha256'] and final['formatter']['actual'][n]['bytes']==v['bytes'] for n,v in self.formatter_map.items()),'all formatter origin/copy/source final hashes')
        require(len(final['binary']['actual'])==2,'two final MachO originals')
        for mode in ('normal','race'):
            name='qualified-'+mode+'.test';v=final['binary']['actual'][str(absolute(self.qenv['GOCACHE']).parent/name)];b=self.read(name);require(v['sha256']==sha(b) and v['bytes']==len(b) and v['executable'] is True,'final executable')
        phases=('01-before-combination','01b-formatter-ready','02-final-tree-before-tests','03-after-modules','04-before-normal-runtime','05-after-normal-runtime','04-before-race-runtime','05-after-race-runtime','06-final')
        for index,label in enumerate(phases):
            p=self.data('phase-binding-'+label+'.json');require(p['sdk']==sdk and p['inputs']==self.hashes and p['workflow']['sha256']==self.expected['pins']['workflow.yml'],'phase SDK/input/workflow')
            require(p['formatter']==({} if index==0 else self.formatter_map),'phase formatter source/origin/copy')
            expected_binary={} if index<4 else self.data(('compiled-normal' if index<6 else 'compiled-race')+'-MachO-before-metadata.json')
            require(p['binary']==expected_binary,'phase exact retained normal/race binary inventory')
            if index>=2:require(p['vcs']['files']==self.vcs_record['files'] and p['vcs']['expected_module_version']==self.vcs_record['expected_module_version'],'phase Git identity')
        controls=self.data('native-controls-summary.json');require(controls['status']=='PASS_FOUR_NATIVE_PROCESS_GROUP_CONTROLS' and [r['kind'] for r in controls['controls']]==['positive','descendant','deadline','output'],'four native controls')
        for c in controls['controls']:
            r=self.rows[c['receipt']];require(r['control']==c['kind'] and 'NATIVE_'+c['kind'].upper()+'_READY' in self.raw_for(r),'control original marker')
        result=self.data('result.json');require(result['status']=='QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_MACOS_NORMAL_RACE' and result['candidate_head']==self.head and result['candidate_tree']==FINAL and result['leaves']==2729 and result['summary']==self.product_summaries,'original selected result')
        require(result['native_macos_executed'] is True and result['race_executed'] is True and result['retained_MachO_executed'] is True and result['full_suite'] is False and result['hard_resource_caps'] is False and result['escaping_descendants_contained'] is False and result['formatter_readiness_product_tests']==0 and result['seconds']<1800 and self.api_success,'bounded original API qualification')
        return dict(selected_normal_race_only=True,full_source_fixed_SDK_bytes_historical_measurements=True)
    def verify(self):
        for name in ('api','transport','manifest','inputs','receipts','observations','partial_accounting','source','vcs','sdk','golist','formatter','products','finals'):
            try:self.facts[name]=getattr(self,name)();self.checks.append(dict(name=name,ok=True))
            except (OSError,ValueError,KeyError,TypeError,IndexError,AttributeError,zipfile.BadZipFile,struct.error) as e:self.checks.append(dict(name=name,ok=False,error=type(e).__name__+': '+str(e)))
        return dict(status='PASS_PASSIVE_ORIGINAL_MAC711_SELECTED_NORMAL_RACE' if all(c['ok'] for c in self.checks) else 'NOT_QUALIFIED_PARTIAL_OR_FAILED',checks=self.checks,facts=self.facts,native_code_executed_by_verifier=False,limits='Historical source/fixed SDK/host filesystem measurements; no hostile-runner attestation. Free+inactive heuristic, cooperative caps, escaping process-group descendants uncontained. No integration/source-adoption/ownership/other holds cleared.')
