"""Guarded preparation tests: passive parsers and injected stand-ins, no native calls."""
import ast
import copy
import hashlib
import json
import math
import os
from pathlib import Path
import struct
import tempfile
import time
import types
import unittest
from unittest.mock import patch
import qualify_windows as Q
import runtime as R
from pe_buildinfo import parse
from admission import validate_events, PACKAGE, SKIP, EXCLUDED

ROOT=Path(__file__).resolve().parent
CONTRACT=json.loads((ROOT/'admission-contract.json').read_text())
HEAD='1234567890abcdef1234567890abcdef12345678'


def events():
    out=[{'Action':'start','Package':PACKAGE}];children={}
    for sub in CONTRACT['required_subtests']:children.setdefault(sub.rsplit('/',1)[0],[]).append(sub)
    def emit(name):
        out.append({'Action':'run','Package':PACKAGE,'Test':name})
        if name==SKIP:out.append({'Action':'output','Package':PACKAGE,'Test':name,'Output':'file.go:1: symlink privileges vary on Windows\n'})
        for child in children.get(name,[]):emit(child)
        out.append({'Action':'skip' if name==SKIP else 'pass','Package':PACKAGE,'Test':name})
    for name in CONTRACT['selected_roots']:
        if name!=EXCLUDED:emit(name)
    out.append({'Action':'pass','Package':PACKAGE});return out


def metadata(head=HEAD):
    return 'path\t'+PACKAGE+'.test\nmod\tgithub.com/djshellshoxxx/circula\t(devel)\n'+''.join('build\t'+k+'='+v+'\n' for k,v in {'GOOS':'windows','GOARCH':'amd64','CGO_ENABLED':'0','vcs':'git','vcs.revision':head,'vcs.modified':'false'}.items())


def pe_bytes(text=None):
    def var(n):
        b=bytearray()
        while n>=128:b.append((n&127)|128);n>>=7
        b.append(n);return b
    version=b'go1.26.12';module=bytes(range(240,256))+(text or metadata()).encode()+bytes(range(224,240))
    data=b'\xff Go buildinf:'+bytes([8,2])+b'\0'*16+var(len(version))+version+var(len(module))+module
    raw=bytearray(512+max(512,len(data)));raw[:2]=b'MZ';struct.pack_into('<I',raw,60,64);raw[64:68]=b'PE\0\0';struct.pack_into('<HHIIIHH',raw,68,0x8664,1,0,0,0,240,0);struct.pack_into('<H',raw,88,0x20b)
    section=88+240;raw[section:section+5]=b'.data';struct.pack_into('<II',raw,section+8,len(raw)-512,4096);struct.pack_into('<II',raw,section+16,len(raw)-512,512);struct.pack_into('<I',raw,section+36,0xc0000040);raw[512:512+len(data)]=data
    return bytes(raw)


class PreparedTests(unittest.TestCase):
    def setUp(self):
        self.old=(R.OUT,R.SOURCE,copy.deepcopy(R.SNAPSHOT),list(R.RECEIPTS),dict(R.ENV),R.SDK_GO)
    def tearDown(self): R.OUT,R.SOURCE,R.SNAPSHOT,R.RECEIPTS,R.ENV,R.SDK_GO=self.old

    def test_exact_full_source_maps_and_payloads(self):
        main,union,delta,newer=Q.maps();self.assertEqual((len(main),len(union),len(delta),len(newer)),(2711,2729,33,28));self.assertEqual(sum(e['main'] is not None for e in delta),15)
        for e in delta:
            self.assertEqual(Q.blob((ROOT/'payloads'/e['path']).read_bytes()),e['candidate']['sha'])
            if e['main']:self.assertEqual(Q.blob((ROOT/'preimages'/e['path']).read_bytes()),e['main']['sha'])
        raw=(ROOT/'generated-TRACEABILITY.md').read_bytes();self.assertEqual((len(raw),Q.sha(raw),Q.blob(raw)),(332920,Q.TRACE_SHA256,Q.TRACE_BLOB))
        self.assertEqual(sum(e['path'].endswith('.go') for e in delta),32)

    def test_prepared_request_cannot_open(self):
        request=Q.load('request.json');hashes={n:Q.sha((ROOT/n).read_bytes()) for n in Q.required_inputs()};hashes['request.json']=Q.sha((ROOT/'request.json').read_bytes())
        self.assertEqual(set(request['pins']),Q.required_inputs())
        with self.assertRaisesRegex(RuntimeError,'PREPARED_NOT_OPEN'):Q.admission_contract(request,hashes)
        opened=copy.deepcopy(request);opened.update(status='OPEN',launch_authorized=True,independent_review_sha256='a'*64)
        self.assertEqual(Q.admission_contract(opened,hashes)['selected_roots'],CONTRACT['selected_roots'])
        for field,value in [('main','0'*40),('final_tree',Q.AID_TREE),('race',True),('cgo_enabled','1'),('actual_go_required','go1.26.12 linux/amd64')]:
            bad=copy.deepcopy(opened);bad[field]=value
            with self.assertRaises(RuntimeError):Q.admission_contract(bad,hashes)
        bad=copy.deepcopy(opened);bad['pins'].pop('pe_buildinfo.py')
        with self.assertRaises(RuntimeError):Q.admission_contract(bad,hashes)

    def test_events_exact_identities_and_split_diagnostics(self):
        original=events();self.assertEqual(validate_events(original,CONTRACT)['terminals'],73)
        variants=[]
        bad=copy.deepcopy(original);bad[-1]['Test']=False;variants.append(bad)
        bad=copy.deepcopy(original);bad.insert(1,{'Action':'run','Package':PACKAGE,'Test':EXCLUDED});variants.append(bad)
        variants.append(original[:-1]);variants.append(original+[original[-1]])
        bad=copy.deepcopy(original);bad[1:1]=[{'Action':'output','Package':PACKAGE,'Output':'pa'},{'Action':'output','Package':PACKAGE,'Output':'nic: synthetic'}];variants.append(bad)
        bad=copy.deepcopy(original);bad=[e for e in bad if e.get('Action')!='output'];variants.append(bad)
        for bad in variants:
            with self.assertRaises(ValueError):validate_events(bad,CONTRACT)

    def test_event_lifecycle_and_original_skip(self):
        original=events();test=original[1]['Test']
        for extra in [{'Action':'cont','Package':PACKAGE,'Test':test},{'Action':'run','Package':PACKAGE,'Test':test},{'Action':'pause','Package':PACKAGE,'Test':test}]:
            bad=copy.deepcopy(original);bad.insert(2,extra)
            with self.assertRaises(ValueError):validate_events(bad,CONTRACT)
        for e in original:
            if e.get('Test')==SKIP and e['Action']=='skip':e['Action']='pass'
        with self.assertRaises(ValueError):validate_events(original,CONTRACT)

    def test_pe_binary_sentinels_and_metadata_crosscheck(self):
        result=parse(pe_bytes());self.assertEqual(result['module_text'],metadata());self.assertEqual(result['GoVersion'],'go1.26.12')
        self.assertEqual(Q.parse_buildinfo('x.exe: go1.26.12\n'+result['module_text'],HEAD)['vcs.revision'],HEAD)
        for raw in [b'',pe_bytes().replace(b'MZ',b'XY',1),pe_bytes().replace(b'\x64\x86',b'\x4c\x01',1),pe_bytes().replace(b'.data',b'.text',1)[:100]]:
            with self.assertRaises(ValueError):parse(raw)
        for text in [metadata().replace('vcs.modified=false','vcs.modified=true'),metadata().replace('CGO_ENABLED=0','CGO_ENABLED=1'),metadata()+'build\t-race=true\n',metadata()+'build\tGOOS=windows\n',metadata().replace(PACKAGE+'.test','other')]:
            with self.assertRaises(RuntimeError):Q.parse_buildinfo('x.exe: go1.26.12\n'+text,HEAD)

    def test_retained_metadata_actual_bytes_and_original_receipt(self):
        with tempfile.TemporaryDirectory() as d:
            R.OUT=Path(d);binary=R.OUT/'retained.exe';binary.write_bytes(pe_bytes())
            with patch.object(R,'run',return_value='x.exe: go1.26.12\n'+metadata()):self.assertEqual(Q.retained_metadata(binary,HEAD)['sha256'],R.digest(binary))
            with patch.object(R,'run',return_value='x.exe: go1.26.12\n'+metadata().replace(PACKAGE+'.test',PACKAGE)):
                with self.assertRaises(RuntimeError):Q.retained_metadata(binary,HEAD)

    def test_module_and_windows_build_selection(self):
        with tempfile.TemporaryDirectory() as d:
            R.SOURCE=Path(d).resolve();main,union,delta,_=Q.maps()
            package={'Name':'main','ImportPath':PACKAGE,'Dir':str(R.SOURCE/'cmd/circula'),'Module':{'Path':'github.com/djshellshoxxx/circula','Main':True,'Dir':str(R.SOURCE),'GoMod':str(R.SOURCE/'go.mod'),'GoVersion':'1.26.12'}}
            for field,rules in CONTRACT['go_list'].items():package[field]=list(rules['require'])
            excluded={'fileident_link_other.go','fileident_link_unknown.go','lock_other.go','lock_unix.go','zz_singlelink_unknown_test.go'}
            for e in delta:
                name=Path(e['path']).name
                if name.endswith('.go'):
                    target='IgnoredGoFiles' if name in excluded else 'TestGoFiles' if name.endswith('_test.go') else 'GoFiles'
                    if name not in package[target]:package[target].append(name)
            Q.validate_go_list(package,union,delta)
            for field,value in [('Error',{'Err':'bad'}),('Incomplete',True),('Name','x'),('CgoFiles',['backup_verify.go'])]:
                bad=copy.deepcopy(package);bad[field]=value
                with self.assertRaises(RuntimeError):Q.validate_go_list(bad,union,delta)
            for field,value in [('Replace',None),('Main',False),('GoVersion','1.26.11'),('GoMod','other')]:
                bad=copy.deepcopy(package);bad['Module'][field]=value
                with self.assertRaises(RuntimeError):Q.validate_go_list(bad,union,delta)
            bad=copy.deepcopy(package);bad['GoFiles'].append('lock_unix.go')
            with self.assertRaises(RuntimeError):Q.validate_go_list(bad,union,delta)

    def test_goenv_native_stamp(self):
        with tempfile.TemporaryDirectory() as d:
            source=Path(d).resolve();sdk=source/'sdk';env={'GOROOT':str(sdk),'GOMOD':str(source/'go.mod'),'GOOS':'windows','GOHOSTOS':'windows','GOARCH':'amd64','GOHOSTARCH':'amd64','CGO_ENABLED':'0','GOVERSION':'go1.26.12','GOTOOLCHAIN':'local','GOFLAGS':'-buildvcs=true -mod=readonly -p=2','GOWORK':'off','GOTOOLDIR':str(sdk/'pkg/tool/windows_amd64')}
            self.assertEqual(Q.validate_goenv(env,source),sdk)
            for key in env:
                bad=dict(env);bad[key]='wrong'
                with self.assertRaises(RuntimeError):Q.validate_goenv(bad,source)

    def test_normal_config_pointers_without_secret_reads(self):
        with patch.dict(os.environ,{'GIT_CONFIG_GLOBAL':'C:/benign/config','GIT_CONFIG_SYSTEM':'C:/benign/system','GIT_CONFIG_NOSYSTEM':'1','GIT_CONFIG_COUNT':'4'},clear=True):
            env=R.host_environment();self.assertEqual(env['GIT_CONFIG_GLOBAL'],'C:/benign/config');self.assertNotIn('GIT_CONFIG_NOSYSTEM',env);self.assertNotIn('GIT_CONFIG_COUNT',env)
        for value in ['NUL','/dev/null','',r'C:\temp\NUL',r'\\.\NUL',r'C:\temp\NUL.txt']:
            with patch.dict(os.environ,{'GIT_CONFIG_GLOBAL':value},clear=True):
                with self.assertRaises(RuntimeError):R.host_environment()

    def test_package_cwd_rootenv_restored_on_failure(self):
        with tempfile.TemporaryDirectory() as d:
            R.SOURCE=Path(d).resolve();(R.SOURCE/'cmd/circula').mkdir(parents=True);root=R.SOURCE;R.ENV={'GOMOD':str(root/'go.mod'),'GIT_DIR':str(root/'.git')};env=dict(R.ENV)
            def fail(*argv):
                self.assertEqual(R.SOURCE,root/'cmd/circula');self.assertEqual(R.ENV,env);raise RuntimeError('synthetic failure')
            with patch.object(R,'run',side_effect=fail):
                with self.assertRaises(RuntimeError):Q.run_in_package('retained.exe')
            self.assertEqual(R.SOURCE,root);self.assertEqual(R.ENV,env)

    def test_source_manifest_and_final_binary_integrity(self):
        with tempfile.TemporaryDirectory() as d:
            R.OUT=Path(d)/'evidence';R.OUT.mkdir();R.SOURCE=Path(d)/'source';R.SOURCE.mkdir();p=R.SOURCE/'a';p.write_bytes(b'a')
            expected={'a':{'type':'blob','mode':'100755','sha':Q.blob(b'a')}};self.assertEqual(Q.manifest(expected)['a']['git_mode'],'100755')
            p.write_bytes(b'b')
            with self.assertRaises(RuntimeError):Q.manifest(expected)
            binary=R.OUT/'retained.exe';binary.write_bytes(b'PE');R.SNAPSHOT={'binary':{str(binary):{'sha256':R.digest(binary),'bytes':2}}};binary.write_bytes(b'changed')
            self.assertEqual(Q.final_integrity()['binary']['mismatches'],[str(binary)])

    def test_completed_or_failed_attempt_never_reused(self):
        with tempfile.TemporaryDirectory() as d:
            out=Path(d);(out/'result.json').write_text('{"status":"FAILED"}');before=(out/'result.json').read_bytes()
            with self.assertRaises(RuntimeError):Q.execute(Path(d)/'source',out)
            self.assertEqual((out/'result.json').read_bytes(),before)

    def test_failure_accounting_preserves_partial_runtime(self):
        with tempfile.TemporaryDirectory() as d:
            R.OUT=Path(d);(R.OUT/'stdout.raw').write_text(json.dumps({'Action':'run','Package':PACKAGE,'Test':'TestX'})+'\nmalformed\n')
            R.RECEIPTS=[{'command':['go','test','-c'],'exit':1},{'command':['go','tool','test2json'],'exit':1,'stdout':{'file':'stdout.raw'}}]
            report=Q.execution_accounting();self.assertEqual(report['actual_test_run_events'],['TestX']);self.assertTrue(report['native_selected_test_body_started']);self.assertEqual(report['malformed_runtime_lines'],1)

    def test_command_accounting_requires_retained_only(self):
        cmds=[['go','test','-c'],['go','tool','test2json'],['go','version','-m'],['go','version','-m'],['go','tool','-n','test2json'],['go','tool','-n','test2json'],['go','tool','-n','test2json'],['formatter-readiness'],['go','run','./scripts/traceability','-head',Q.MAIN,'-check','-o',Q.TRACE]]
        R.RECEIPTS=[{'command':c} for c in cmds];Q.validate_command_accounting()
        for extra in [['go','test','-json'],['go','run','./scripts/traceability','-head',Q.MAIN]]:
            R.RECEIPTS.append({'command':extra})
            with self.assertRaises(RuntimeError):Q.validate_command_accounting()
            R.RECEIPTS.pop()

    def test_rejected_original_request_and_workflow_bytes_survive(self):
        with tempfile.TemporaryDirectory() as d:
            base=Path(d);inputs=base/'profile';inputs.mkdir();R.OUT=base/'out';R.OUT.mkdir();R.SNAPSHOT={}
            malformed=b'{malformed original request';(inputs/'request.json').write_bytes(malformed)
            with patch.object(Q,'INPUT',inputs):
                with self.assertRaises(ValueError):Q.archive_inputs()
            self.assertEqual((R.OUT/'inputs/request.json').read_bytes(),malformed)
            actual=base/'actual.yml';actual.write_bytes(b'original mismatching actual workflow')
            with patch.object(Q,'workflow_path',return_value=actual):
                with self.assertRaises(RuntimeError):Q.archive_workflow({'pins':{'workflow.yml':'0'*64}})
            self.assertEqual((R.OUT/'inputs/actual-workflow.yml').read_bytes(),actual.read_bytes());self.assertEqual(json.loads((R.OUT/'workflow-observation.json').read_text())['status'],'MISMATCH')

    def test_execute_failure_original_accounting_and_archive(self):
        with tempfile.TemporaryDirectory() as d:
            output=Path(d);source=output/'source';source.mkdir();R.SNAPSHOT={};R.RECEIPTS=[]
            def initialize(s,o):R.SOURCE=s;R.OUT=o;R.START=time.monotonic()
            def failed():raise RuntimeError('injected original failure')
            with patch.object(Q,'reusable',return_value=True),patch.object(R,'initialize',side_effect=initialize),patch.object(Q,'main',side_effect=failed),patch.object(Q,'workflow_path',return_value=ROOT/'workflow.yml'):
                (output/'input-hashes.json').write_text('{}')
                with self.assertRaisesRegex(RuntimeError,'injected original failure'):Q.execute(source,output)
            report=json.loads((output/'result.json').read_text());self.assertEqual(report['status'],'BLOCKED_OR_UNEXPECTED_FAILURE');self.assertFalse(report['native_windows_qualification']);self.assertEqual(report['actual_test_run_events'],[]);self.assertTrue((output/'evidence-manifest.json').is_file())

    def test_execute_final_mismatch_revokes_provisional_pass(self):
        with tempfile.TemporaryDirectory() as d:
            output=Path(d);source=output/'source';source.mkdir();R.SNAPSHOT={};R.RECEIPTS=[]
            def initialize(s,o):R.SOURCE=s;R.OUT=o;R.START=time.monotonic()
            def passed_then_changed():
                binary=output/'retained.exe';binary.write_bytes(b'PE');R.SNAPSHOT['binary']={str(binary):{'sha256':R.digest(binary),'bytes':2}};R.save('result.json',{'status':'QUALIFIED'});binary.write_bytes(b'changed')
            with patch.object(Q,'reusable',return_value=True),patch.object(R,'initialize',side_effect=initialize),patch.object(Q,'main',side_effect=passed_then_changed),patch.object(Q,'workflow_path',return_value=ROOT/'workflow.yml'):
                (output/'input-hashes.json').write_text('{}')
                with self.assertRaisesRegex(RuntimeError,'final evidence integrity mismatch'):Q.execute(source,output)
            report=json.loads((output/'result.json').read_text());self.assertEqual(report['status'],'BLOCKED_FINAL_INTEGRITY_MISMATCH');self.assertFalse(report['native_windows_qualification']);self.assertTrue((output/'evidence-manifest.json').is_file())

    def test_formatter_missing_static_sdk_tool_actual_cached_pe(self):
        with tempfile.TemporaryDirectory() as d:
            base=Path(d);R.OUT=base/'evidence';R.OUT.mkdir();sdk=base/'sdk';cache=R.OUT/'cache';cache.mkdir();cached=cache/'aa'/'tool with spaces'/'test2json.exe';cached.parent.mkdir(parents=True)
            text='path\tcmd/test2json\n'+''.join('build\t'+k+'='+v+'\n' for k,v in {'GOOS':'windows','GOARCH':'amd64','CGO_ENABLED':'0'}.items())
            cached.write_bytes(pe_bytes(text));(sdk/'bin').mkdir(parents=True);(sdk/'bin/go.exe').write_bytes(b'hashed sdk driver')
            for name in Q.FORMATTER_PINNED_SOURCES:
                target=sdk/name;target.parent.mkdir(parents=True,exist_ok=True);target.write_bytes((ROOT/'Go-primary'/name).read_bytes())
            self.assertFalse((sdk/'pkg/tool/windows_amd64/test2json.exe').exists());self.assertFalse(any('test2json.exe' in n for n in Q.SDK_PATHS))
            R.ENV={'GOCACHE':str(cache)};R.SNAPSHOT={'tools':{str(sdk/'bin/go.exe'):R.digest(sdk/'bin/go.exe')}};R.RECEIPTS=[]
            ready=[{'Package':Q.READINESS_PACKAGE,'Action':'start'},{'Package':Q.READINESS_PACKAGE,'Action':'run','Test':'TestFormatterReadiness'},{'Package':Q.READINESS_PACKAGE,'Action':'pass','Test':'TestFormatterReadiness'},{'Package':Q.READINESS_PACKAGE,'Action':'pass'}]
            commands=[]
            def run(*argv,**kwargs):
                commands.append(argv);R.RECEIPTS.append({'command':list(argv),'stderr':{'bytes':0}})
                if argv[:3]==('go','tool','-n'):return str(cached)
                if argv[:3]==('go','version','-m'):return argv[3]+': go1.26.12\n'+text
                return '\n'.join(json.dumps(e) for e in ready)
            with patch.object(R,'run',side_effect=run):retained=Q.prepare_formatter(sdk)
            self.assertEqual(retained.read_bytes(),cached.read_bytes());self.assertEqual(commands[0],('go','tool','-n','test2json'));self.assertEqual(Q.canonical_command(R.RECEIPTS[-1])[0],'formatter-readiness');Q.formatter_integrity()
            self.assertEqual(json.loads((R.OUT/'formatter-readiness.json').read_text())['product_tests'],0)
            cached.write_bytes(b'mutated')
            with self.assertRaises(RuntimeError):Q.formatter_integrity()
            self.assertIn(str(cached),Q.final_integrity()['formatter']['mismatches'])

    def test_formatter_path_source_and_architecture_negatives(self):
        with tempfile.TemporaryDirectory() as d:
            base=Path(d);cache=base/'cache';cache.mkdir();sdk=base/'sdk';sdk.mkdir();valid=cache/'test2json.exe';valid.write_bytes(pe_bytes())
            self.assertEqual(Q.validate_formatter_path(str(valid),cache,sdk),valid)
            outside=base/'test2json.exe';outside.write_bytes(pe_bytes())
            for text in [str(outside),str(valid)+'\nother',str(valid)+' ',str(cache/'missing.exe'),str(cache/'..'/'cache'/'test2json.exe'),'relative/test2json.exe','"'+str(valid)+'"']:
                with self.assertRaises(RuntimeError):Q.validate_formatter_path(text,cache,sdk)
            bad=pe_bytes().replace(b'\x64\x86',b'\x4c\x01',1)
            with self.assertRaises(ValueError):parse(bad)
            for name in Q.FORMATTER_PINNED_SOURCES:
                target=sdk/name;target.parent.mkdir(parents=True,exist_ok=True);target.write_bytes((ROOT/'Go-primary'/name).read_bytes())
            Q.observe_formatter_sources(sdk);(sdk/Q.FORMATTER_DRIVER_SOURCE).write_bytes(b'changed')
            with self.assertRaises(RuntimeError):Q.observe_formatter_sources(sdk)
            self.assertEqual(Q.validate_readiness('\n'.join(json.dumps(e) for e in [{'Package':Q.READINESS_PACKAGE,'Action':'start'},{'Package':Q.READINESS_PACKAGE,'Action':'run','Test':'TestFormatterReadiness'},{'Package':Q.READINESS_PACKAGE,'Action':'pass','Test':'TestFormatterReadiness'},{'Package':Q.READINESS_PACKAGE,'Action':'pass'}]))['product_tests'],0)
            for raw in ['{}','bad-json',json.dumps({'Package':PACKAGE,'Action':'start'})]:
                with self.assertRaises((ValueError,RuntimeError)):Q.validate_readiness(raw)

    def test_formatter_rediscovery_and_readiness_failure_accounting(self):
        with tempfile.TemporaryDirectory() as d:
            base=Path(d);R.OUT=base;cache=base/'cache';cache.mkdir();original=cache/'test2json.exe';original.write_bytes(pe_bytes());retained=base/'retained.exe';retained.write_bytes(original.read_bytes())
            observed={'sha256':R.digest(original),'bytes':original.stat().st_size};R.SNAPSHOT={'formatter':{str(original):observed,str(retained):observed},'formatter_origin':str(original),'formatter_copy':str(retained),'formatter_sdk':str(base/'sdk')};R.ENV={'GOCACHE':str(cache)}
            with patch.object(R,'run',return_value=str(original)):Q.rediscover_formatter()
            alternative=cache/'other'/'test2json.exe';alternative.parent.mkdir();alternative.write_bytes(original.read_bytes())
            with patch.object(R,'run',return_value=str(alternative)):
                with self.assertRaises(RuntimeError):Q.rediscover_formatter()
            raw=base/'ready.raw';raw.write_text(json.dumps({'Package':Q.READINESS_PACKAGE,'Action':'run','Test':'TestFormatterReadiness'})+'\n')
            R.RECEIPTS=[{'command':[str(retained),'-p',Q.READINESS_PACKAGE],'exit':1,'stdout':{'file':'ready.raw'}}]
            accounting=Q.execution_accounting();self.assertFalse(accounting['native_selected_test_body_started']);self.assertEqual(accounting['actual_test_run_events'],[])
            (base/'target.raw').write_bytes(b'');actual_command=[str(retained),'-p',PACKAGE]
            R.RECEIPTS.append({'command':actual_command,'exit':1,'stdout':{'file':'target.raw'}})
            target=Q.execution_accounting()['target_runtime_commands_attempted'][0];self.assertEqual(target['command'],actual_command);self.assertEqual(target['classification'],['go','tool','test2json'])
            retained.unlink();retained.symlink_to(original)
            self.assertIn(str(retained),Q.final_integrity()['formatter']['mismatches'])

    def test_terminal_only_output_overflow_full_raw_retained(self):
        self._runtime_case(2048,False)

    def test_terminal_capacity_failure_and_positive(self):
        self._runtime_case(1,True);self._runtime_case(1,False)

    def _runtime_case(self,size,low_final):
        # Extract only pure runtime functions; no import of ctypes or native API module.
        tree=ast.parse((ROOT/'windows_runtime.py').read_text());nodes=[n for n in tree.body if isinstance(n,ast.FunctionDef) and n.name in ('run','_file_receipt','_threshold')]
        with tempfile.TemporaryDirectory() as d:
            parent=Path(d);capacity_calls=[]
            class API:
                def capacity(self,path):
                    capacity_calls.append(path);return {'disk':1<<40,'memory':1 if low_final and len(capacity_calls)>=3 else 1<<40}
                def create_job(self):return 1
                def assign(self,*a):pass
                def terminate(self,*a):pass
                def active(self,*a):return 0
                def close(self,*a):pass
            class Process:
                pid=123
                def __init__(self,argv,**kw):self.stream=kw['stdout'];self.wrote=False
                def poll(self):
                    if not self.wrote:self.stream.write(b'x'*size);self.wrote=True
                    return 0
                def wait(self,**kw):return 0
            namespace={'Path':Path,'hashlib':hashlib,'json':json,'math':math,'os':os,'time':time,'subprocess':types.SimpleNamespace(Popen=Process,DEVNULL=None),'_require_windows':lambda:None,'_WinAPI':API,'ADMIT_DISK':1<<30,'ADMIT_MEMORY':7<<29,'ABORT_DISK':1<<29,'ABORT_MEMORY':2<<30,'POLL_SECONDS':.2,'OUTPUT_LIMIT':1024,'REAP_SECONDS':5}
            exec(compile(ast.Module(body=nodes,type_ignores=[]),'<extracted-runtime-pure-mock>','exec'),namespace)
            receipt=namespace['run'](['fixture'],parent,{},parent/'out',1)
            self.assertEqual((parent/'out/stdout.raw').read_bytes(),b'x'*size);self.assertEqual(receipt['stdout']['bytes'],size);self.assertTrue((parent/'out/receipt.json').is_file());self.assertEqual(receipt['ok'],size<=1024 and not low_final)
            if size>1024:self.assertIn('final RAW',receipt['error'])
            if low_final:self.assertIn('capacity below',receipt['error'])

if __name__=='__main__':unittest.main()
