"""Independent synthetic formatter-boundary regressions; no executable runs."""
import copy
import hashlib
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
from test_controller import Q, WRITER


def readiness():
    p=Q.READINESS_PACKAGE
    return [{'Action':'start','Package':p},
            {'Action':'run','Package':p,'Test':'TestFormatterReadiness'},
            {'Action':'output','Package':p,'Test':'TestFormatterReadiness','Output':'=== RUN   TestFormatterReadiness\n'},
            {'Action':'pass','Package':p,'Test':'TestFormatterReadiness','Elapsed':0},
            {'Action':'output','Package':p,'Output':'PASS\n'},
            {'Action':'pass','Package':p,'Elapsed':0}]


def stream(events):
    return '\n'.join(json.dumps(e) for e in events)+'\n'


def metadata(binary):
    text='path\tcmd/test2json\n'
    text+=''.join('build\t'+k+'='+v+'\n' for k,v in {'GOOS':'windows','GOARCH':'amd64','CGO_ENABLED':'0'}.items())
    return str(binary)+': go1.26.12\n'+text,{'GoVersion':'go1.26.12','module_text':text}


class FormatterBoundary(unittest.TestCase):
    def test_cache_discovery_path_is_regular_local_bounded_and_whole_line(self):
        with tempfile.TemporaryDirectory(dir=os.environ['CIRCULA_REVIEW_TEMP']) as folder:
            root=Path(folder);cache=root/'cache with spaces';sdk=root/'sdk'
            cache.mkdir();sdk.mkdir();sub=cache/'hash-d';sub.mkdir();binary=sub/'test2json.exe';binary.write_bytes(b'never executed')
            self.assertEqual(Q.validate_formatter_path(str(binary),cache,sdk),binary.resolve())
            for text in ('', ' '+str(binary),str(binary)+' ',str(binary)+'\n'+str(binary),str(binary)+'\r',str(binary)+'\x00','"'+str(binary)+'"','relative/test2json.exe',str(binary)+' --help',str(root/'missing.exe'),str(sub/'wrong.exe')):
                with self.subTest(path=repr(text)),self.assertRaises((RuntimeError,OSError,ValueError)):
                    Q.validate_formatter_path(text,cache,sdk)
            outside=root/'test2json.exe';outside.write_bytes(b'outside')
            with self.assertRaises(RuntimeError):Q.validate_formatter_path(str(outside),cache,sdk)
            binary.write_bytes(b'')
            with self.assertRaises(RuntimeError):Q.validate_formatter_path(str(binary),cache,sdk)
            with binary.open('wb') as f:f.truncate((64<<20)+1)
            with self.assertRaises(RuntimeError):Q.validate_formatter_path(str(binary),cache,sdk)
            binary.unlink();binary.symlink_to(outside)
            with self.assertRaises(RuntimeError):Q.validate_formatter_path(str(binary),cache,sdk)
            binary.unlink();sub.rmdir();sub.symlink_to(root,target_is_directory=True)
            with self.assertRaises(RuntimeError):Q.validate_formatter_path(str(sub/'test2json.exe'),cache,sdk)

    def test_formatter_sdk_passive_metadata_requires_exact_standard_native_package(self):
        binary=Path('/synthetic-retained/test2json.exe');raw,pe=metadata(binary)
        self.assertEqual(Q.formatter_buildinfo(raw,pe,binary)['GOOS'],'windows')
        for text in (raw.replace('cmd/test2json','cmd/other'),raw.replace('GOOS=windows','GOOS=linux'),raw.replace('GOARCH=amd64','GOARCH=386'),raw.replace('CGO_ENABLED=0','CGO_ENABLED=1'),raw+'build\t-race=true\n',raw+'mod\tmalicious.example/formatter\tv1.0.0\n',raw+'dep\tmalicious.example/formatter\tv1.0.0\n',raw+'build\tGOOS=windows\n',raw.replace('go1.26.12','go1.26.11')):
            changed=copy.deepcopy(pe);changed['module_text']='\n'.join(text.splitlines()[1:])+'\n'
            with self.subTest(text=text),self.assertRaises((RuntimeError,ValueError)):
                Q.formatter_buildinfo(text,changed,binary)
        for key,value in (('GoVersion','go1.26.11'),('module_text',pe['module_text']+'build\tEXTRA=true\n')):
            changed=dict(pe);changed[key]=value
            with self.assertRaises(RuntimeError):Q.formatter_buildinfo(raw,changed,binary)

    def test_readiness_has_own_identity_and_never_claims_product_coverage(self):
        summary=Q.validate_readiness(stream(readiness()))
        self.assertEqual(summary['product_tests'],0)
        self.assertEqual((summary['fixture_test_PASS'],summary['package_PASS']),(1,1))
        variants={}
        variants['no_start']=readiness()[1:]
        variants['no_package_terminal']=readiness()[:-1]
        variants['unexpected_package']=readiness();variants['unexpected_package'][2]['Package']=Q.PACKAGE
        variants['duplicate_terminal']=readiness()+[readiness()[-1]]
        variants['out_of_order_pass']=[readiness()[0],readiness()[3],*readiness()[1:]]
        variants['unexpected_skip']=readiness();variants['unexpected_skip'][3]['Action']='skip'
        variants['scalar_start']=[False,*readiness()[1:]]
        variants['scalar_event']=[readiness()[0],False,*readiness()[1:]]
        variants['null_identity']=readiness();variants['null_identity'][2]['Test']=None
        variants['split_panic']=readiness();variants['split_panic'][2:2]=[{'Action':'output','Package':Q.READINESS_PACKAGE,'Output':s} for s in ('pa','nic: failed\n')]
        for name,events in variants.items():
            with self.subTest(case=name),self.assertRaises((RuntimeError,ValueError)):
                Q.validate_readiness(stream(events))

    def test_new_source_is_pinned_and_historical_controls_unchanged(self):
        request=json.loads((WRITER/'request.json').read_text())
        for name in ('formatter_fixture.py','Go-primary/src/cmd/go/internal/tool/tool.go','Go-primary/src/cmd/test2json/main.go','Go-primary/src/cmd/internal/test2json/test2json.go'):
            self.assertEqual(request['pins'][name],hashlib.sha256((WRITER/name).read_bytes()).hexdigest())
        self.assertEqual(hashlib.sha256((WRITER/'native_controls.py').read_bytes()).hexdigest(),'74dbbdad32c72ea9a5f09a90fb26a0b6653af05fb188fe193bdc4c1db4140efb')
        self.assertEqual(hashlib.sha256((WRITER/'windows_runtime.py').read_bytes()).hexdigest(),'c9404b2f1b05d666f51f1b3490880ebb6314f572335e17fd789bbb7f4c210c9c')
        self.assertNotIn('pkg/tool/windows_amd64/test2json.exe',Q.SDK_PATHS)
        self.assertEqual(Q.SDK_PATHS,('VERSION','go.env','bin/go.exe','bin/gofmt.exe','pkg/tool/windows_amd64/compile.exe','pkg/tool/windows_amd64/link.exe','pkg/tool/windows_amd64/asm.exe'))
        self.assertEqual(len([p for p in Q.SDK_PATHS if p.endswith('.exe')]),5)

    def test_final_formatter_integrity_rejects_same_bytes_symlink_and_content_drift(self):
        saved=Q.R.OUT,Q.R.SNAPSHOT
        try:
            with tempfile.TemporaryDirectory(dir=os.environ['CIRCULA_REVIEW_TEMP']) as folder:
                root=Path(folder);binary=root/'test2json.exe';origin=root/'origin.exe';origin.write_bytes(b'never executed');binary.write_bytes(origin.read_bytes())
                Q.R.OUT=root;Q.R.SNAPSHOT={'formatter':{str(binary):{'sha256':hashlib.sha256(binary.read_bytes()).hexdigest(),'bytes':binary.stat().st_size}}}
                self.assertEqual(Q.final_integrity()['formatter']['mismatches'],[])
                binary.unlink();binary.symlink_to(origin)
                self.assertEqual(Q.final_integrity()['formatter']['mismatches'],[str(binary)])
                binary.unlink();binary.write_bytes(b'changed synthetic file')
                self.assertEqual(Q.final_integrity()['formatter']['mismatches'],[str(binary)])
        finally:Q.R.OUT,Q.R.SNAPSHOT=saved

    def test_actual_driver_rediscovery_keeps_root_context_and_exact_origin(self):
        saved=Q.R.SOURCE,Q.R.ENV,Q.R.SNAPSHOT
        try:
            with tempfile.TemporaryDirectory(dir=os.environ['CIRCULA_REVIEW_TEMP']) as folder:
                root=Path(folder);cache=root/'cache';cache.mkdir();sdk=root/'sdk';sdk.mkdir();binary=cache/'test2json.exe';binary.write_bytes(b'never executed')
                other=cache/'other';other.mkdir();other_binary=other/'test2json.exe';other_binary.write_bytes(binary.read_bytes())
                Q.R.SOURCE=root;Q.R.ENV={'GOCACHE':str(cache),'GOMOD':str(root/'go.mod'),'GIT_DIR':str(root/'.git'),'GIT_WORK_TREE':str(root),'GIT_INDEX_FILE':str(root/'.git/index')}
                expected_env=dict(Q.R.ENV)
                Q.R.SNAPSHOT={'formatter_origin':str(binary),'formatter_sdk':str(sdk),'formatter':{str(binary):{'sha256':hashlib.sha256(binary.read_bytes()).hexdigest(),'bytes':binary.stat().st_size}}}
                observed=[]
                def fake(*argv,**kwargs):
                    observed.append((argv,Q.R.SOURCE,dict(Q.R.ENV)))
                    return str(binary)
                with patch.object(Q.R,'run',fake):Q.rediscover_formatter()
                self.assertEqual(observed,[(('go','tool','-n','test2json'),root,expected_env)])
                self.assertEqual(Q.R.ENV,expected_env)
                with patch.object(Q.R,'run',return_value=str(other_binary)),self.assertRaisesRegex(RuntimeError,'rediscovery path changed'):Q.rediscover_formatter()
                binary.write_bytes(b'mutated')
                with patch.object(Q.R,'run',fake),self.assertRaises(RuntimeError):Q.rediscover_formatter()
        finally:Q.R.SOURCE,Q.R.ENV,Q.R.SNAPSHOT=saved

    def test_readiness_receipt_does_not_become_product_test_accounting(self):
        saved=Q.R.OUT,Q.R.SNAPSHOT,Q.R.RECEIPTS
        try:
            with tempfile.TemporaryDirectory(dir=os.environ['CIRCULA_REVIEW_TEMP']) as folder:
                root=Path(folder);formatter=root/'test2json.exe';raw=root/'fixture.raw';raw.write_text(stream(readiness()))
                Q.R.OUT=root;Q.R.SNAPSHOT={'formatter_copy':str(formatter)}
                Q.R.RECEIPTS=[{'command':[str(formatter),'-t','-p',Q.READINESS_PACKAGE,'synthetic-fixture'], 'exit':0,'stdout':{'file':raw.name}}]
                account=Q.execution_accounting()
                self.assertEqual(account['target_runtime_commands_attempted'],[])
                self.assertEqual(account['actual_test_run_events'],[])
                self.assertEqual(account['actual_test_pass_events'],[])
                self.assertFalse(account['native_selected_test_body_started'])
                command=[str(formatter),'-t','-p',Q.PACKAGE,'synthetic-retained-target.exe']
                Q.R.RECEIPTS=[{'command':command,'exit':1,'stdout':{'file':raw.name}}]
                product=Q.execution_accounting()['target_runtime_commands_attempted'][0]
                self.assertEqual(product['command'],command)
                self.assertEqual(product['classification'],['go','tool','test2json'])
        finally:Q.R.OUT,Q.R.SNAPSHOT,Q.R.RECEIPTS=saved

    def test_synthetic_windows_reparse_attributes_reject_file_and_parent(self):
        saved=Q.R.OUT,Q.R.SNAPSHOT
        real_stat=Path.stat
        class StatProxy:
            def __init__(self,value):self.value=value
            def __getattr__(self,name):return 0x400 if name=='st_file_attributes' else getattr(self.value,name)
        try:
            with tempfile.TemporaryDirectory(dir=os.environ['CIRCULA_REVIEW_TEMP']) as folder:
                root=Path(folder);cache=root/'cache';cache.mkdir();sdk=root/'sdk';sdk.mkdir();parent=cache/'hash-d';parent.mkdir();binary=parent/'test2json.exe';binary.write_bytes(b'never executed')
                Q.R.OUT=root;Q.R.SNAPSHOT={'formatter':{str(binary):{'sha256':hashlib.sha256(binary.read_bytes()).hexdigest(),'bytes':binary.stat().st_size}}}
                for tagged in (binary,parent):
                    def synthetic_stat(path,*args,**kwargs):
                        value=real_stat(path,*args,**kwargs)
                        return StatProxy(value) if path==tagged else value
                    with self.subTest(path=str(tagged)),patch.object(Path,'stat',synthetic_stat):
                        with self.assertRaises(RuntimeError):Q.validate_formatter_path(str(binary),cache,sdk)
                        with self.assertRaises(RuntimeError):Q.formatter_integrity()
                        self.assertEqual(Q.final_integrity()['formatter']['mismatches'],[str(binary)])
        finally:Q.R.OUT,Q.R.SNAPSHOT=saved

    def test_fixed_sdk_inventory_requires_regular_files_and_final_alias_rejection(self):
        saved=Q.R.OUT,Q.R.SOURCE,Q.R.ENV,Q.R.SNAPSHOT,Q.R.SDK_GO
        try:
            with tempfile.TemporaryDirectory(dir=os.environ['CIRCULA_REVIEW_TEMP']) as folder:
                root=Path(folder);sdk=root/'sdk';source=root/'source';source.mkdir();out=root/'out';out.mkdir()
                for name in Q.SDK_PATHS:
                    path=sdk/name;path.parent.mkdir(parents=True,exist_ok=True);path.write_bytes(('synthetic '+name).encode())
                env={'GOROOT':str(sdk),'GOMOD':str(source/'go.mod'),'GOOS':'windows','GOHOSTOS':'windows','GOARCH':'amd64','GOHOSTARCH':'amd64','CGO_ENABLED':'0','GOVERSION':'go1.26.12','GOTOOLCHAIN':'local','GOFLAGS':'-buildvcs=true -mod=readonly -p=2','GOWORK':'off','GOTOOLDIR':str(sdk/'pkg/tool/windows_amd64')}
                Q.R.OUT=out;Q.R.SOURCE=source;Q.R.ENV={'PATH':'synthetic-never-used'};Q.R.SNAPSHOT={}
                def probe(*argv):
                    if argv==('go','version'):return 'go version go1.26.12 windows/amd64'
                    if argv==('go','env','-json',*Q.GOENV_KEYS):return json.dumps(env)
                    raise AssertionError('unexpected SDK probe')
                with patch.object(Q.R,'run',probe),patch.object(Q.shutil,'which',side_effect=lambda name,path=None:str(sdk/'bin'/(name+'.exe'))):
                    actual,_=Q.bind_sdk();self.assertEqual(actual,sdk)
                    self.assertEqual(set(Q.R.SNAPSHOT['tools']),{str(sdk/name) for name in Q.SDK_PATHS})
                    binary=sdk/'pkg/tool/windows_amd64/asm.exe';copy_path=root/'original-asm.exe';copy_path.write_bytes(binary.read_bytes());binary.unlink();binary.symlink_to(copy_path)
                    with self.assertRaisesRegex(RuntimeError,'regular native SDK file'):Q.bind_sdk()
                    self.assertEqual(Q.final_integrity()['tools']['mismatches'],[str(binary)])
        finally:Q.R.OUT,Q.R.SOURCE,Q.R.ENV,Q.R.SNAPSHOT,Q.R.SDK_GO=saved
