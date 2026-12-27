"""Guarded stdlib-only preparation. All child/signal/network/native interfaces are fake."""
import ast
import copy
import hashlib
import json
import os
from pathlib import Path
import signal
import struct
import tempfile
import time
import types
import unittest
from unittest.mock import patch
import qualify_macos as Q
import runtime as R
from macho_buildinfo import parse
from admission import validate_events,PACKAGE
ROOT=Path(__file__).resolve().parent
CONTRACT=json.loads((ROOT/'admission-contract.json').read_text())
HEAD='1234567890abcdef1234567890abcdef12345678'
UTC='2026-12-27T09:36:45Z'
EPOCH=1798364205
VERSION='v0.0.0-20261227093645-'+HEAD[:12]


def events():
    result=[{'Action':'start','Package':PACKAGE}];children={}
    for name in CONTRACT['required_subtests']:children.setdefault(name.rsplit('/',1)[0],[]).append(name)
    def emit(name):
        result.append({'Action':'run','Package':PACKAGE,'Test':name})
        for child in children.get(name,[]):emit(child)
        result.append({'Action':'pass','Package':PACKAGE,'Test':name})
    for name in CONTRACT['selected_roots']:emit(name)
    result.append({'Action':'pass','Package':PACKAGE});return result


def metadata(race=False,formatter=False,target_path=PACKAGE):
    settings={'GOOS':'darwin','GOARCH':'amd64','CGO_ENABLED':'1'}
    body='path\tcmd/test2json\n' if formatter else 'path\t'+target_path+'\nmod\tgithub.com/djshellshoxxx/circula\t'+VERSION+'\n'
    if not formatter:settings.update({'vcs':'git','vcs.revision':HEAD,'vcs.modified':'false','vcs.time':UTC})
    if race:settings['-race']='true'
    return body+''.join('build\t'+k+'='+v+'\n' for k,v in settings.items())


def macho_bytes(text=None,dwarf=False,section=True):
    def var(n):
        out=bytearray()
        while n>=128:out.append((n&127)|128);n>>=7
        out.append(n);return bytes(out)
    version=b'go1.26.12';module=bytes(range(240,256))+(text or metadata()).encode()+bytes(range(224,240))
    data=b'\xff Go buildinf:'+bytes((8,2))+b'\0'*16+var(len(version))+version+var(len(module))+module
    command_size=152 if section else 72;total=command_size+(152 if dwarf else 0)
    raw=bytearray(1024+(512 if dwarf else 0));struct.pack_into('<8I',raw,0,0xfeedfacf,0x01000007,3,2,1+bool(dwarf),total,0,0)
    struct.pack_into('<II16sQQQQiiII',raw,32,0x19,command_size,b'__DATA',0x1000,512,512,512,3,3,int(section),0)
    if section:struct.pack_into('<16s16sQQIIIIIIII',raw,104,b'__go_buildinfo',b'__DATA',0x1000,len(data),512,4,0,0,0,0,0,0)
    raw[512:512+len(data)]=data
    if dwarf:
        c=32+command_size;struct.pack_into('<II16sQQQQiiII',raw,c,0x19,152,b'__DWARF',0x2000,0,1024,512,0,0,1,0)
        struct.pack_into('<16s16sQQIIIIIIII',raw,c+72,b'__debug_info',b'__DWARF',0x2000,64,1024,0,0,0,0x02000000,0,0,0)
    return bytes(raw)


class PreparedTests(unittest.TestCase):
    def setUp(self):
        self.old=(R.OUT,R.SOURCE,copy.deepcopy(R.SNAPSHOT),list(R.RECEIPTS),dict(R.ENV),R.SDK_GO,R.START,R.OBSERVATIONS,dict(R.MINIMUM))
        R.SNAPSHOT={'vcs':{'head':HEAD,'committer_epoch':EPOCH,'committer_utc_RFC3339':UTC,'expected_module_version':VERSION,'tags':[],'files':{}}}
    def tearDown(self):
        R.OUT,R.SOURCE,R.SNAPSHOT,R.RECEIPTS,R.ENV,R.SDK_GO,R.START,R.OBSERVATIONS,R.MINIMUM=self.old

    def test_original_source_inputs_trace_and_exact_pins(self):
        main,union,delta,newer=Q.maps();self.assertEqual((len(main),len(union),len(delta),len(newer)),(2711,2729,33,28))
        for e in delta:
            self.assertEqual(Q.blob((ROOT/'payloads'/e['path']).read_bytes()),e['candidate']['sha'])
            if e['main']:self.assertEqual(Q.blob((ROOT/'preimages'/e['path']).read_bytes()),e['main']['sha'])
        self.assertEqual(sum(e['main'] is not None for e in delta),15);self.assertEqual(sum(e['path'].endswith('.go') for e in delta),32)
        raw=(ROOT/'generated-TRACEABILITY.md').read_bytes();self.assertEqual((len(raw),Q.sha(raw),Q.blob(raw)),(332920,Q.TRACE_SHA256,Q.TRACE_BLOB))
        request=Q.load('request.json');self.assertEqual(set(request['pins']),Q.required_inputs())
        self.assertTrue(all(Q.sha((ROOT/n).read_bytes())==h for n,h in request['pins'].items()))

    def test_prepared_authority_only_root_open_and_owner_binding(self):
        request=Q.load('request.json');hashes={n:Q.sha((ROOT/n).read_bytes()) for n in Q.required_inputs()}
        with self.assertRaisesRegex(RuntimeError,'PREPARED_NOT_OPEN'):Q.admission_contract(request,hashes)
        opened=copy.deepcopy(request);opened.update(status='OPEN',launch_authorized=True,independent_review_sha256='a'*64)
        self.assertEqual(Q.admission_contract(opened,hashes)['selected_tests'],CONTRACT['selected_roots'])
        for field,value in [('main','0'*40),('final_tree',Q.AID_TREE),('race',False),('cgo_enabled','0'),('actual_go_required','go1.26.12 linux/amd64'),('workers_finished',True),('profile_owner',request['owner']),('task_claim_commit','0'*40)]:
            bad=copy.deepcopy(opened);bad[field]=value
            with self.assertRaises(RuntimeError):Q.admission_contract(bad,hashes)

    def test_exact63terminals_and_zero_skip_fail(self):
        original=events();self.assertEqual(validate_events(original,CONTRACT)['terminals'],63)
        for action in ('skip','fail','cont','start','unknown'):
            bad=copy.deepcopy(original);bad[2]['Action']=action
            with self.assertRaises(ValueError):validate_events(bad,CONTRACT)
        for bad in (original[:-1],original+[original[-1]],original[:1]+original[2:]):
            with self.assertRaises(ValueError):validate_events(bad,CONTRACT)

    def test_event_lifecycle_and_split_diagnostics(self):
        original=events()
        for extra in ({'Action':'run','Package':PACKAGE,'Test':'TestUnknown'},{'Action':'output','Package':PACKAGE,'Output':'panic: bad'},{'Action':'run','Package':PACKAGE,'Test':original[1]['Test']}):
            bad=copy.deepcopy(original);bad.insert(2,extra)
            with self.assertRaises(ValueError):validate_events(bad,CONTRACT)
        bad=copy.deepcopy(original);bad[1:1]=[{'Action':'output','Package':PACKAGE,'Output':'data '},{'Action':'output','Package':PACKAGE,'Output':'race'}]
        with self.assertRaises(ValueError):validate_events(bad,CONTRACT)
        bad=copy.deepcopy(original);bad[-1]['Test']=False
        with self.assertRaises(ValueError):validate_events(bad,CONTRACT)

    def test_macho_normal_race_and_writable_fallback(self):
        for race in (False,True):
            observed=parse(macho_bytes(metadata(race)));self.assertEqual(observed['GoVersion'],'go1.26.12');self.assertEqual(observed['module_text'],metadata(race))
            self.assertEqual(Q.parse_buildinfo('retained: go1.26.12\n'+observed['module_text'],HEAD,race)['vcs.revision'],HEAD)
        self.assertEqual(parse(macho_bytes(section=False))['module_text'],metadata())

    def test_macho_header_load_command_and_section_rejections(self):
        original=macho_bytes();variants=[b'',original[:31]]
        for offset,value in ((0,0xcafebabe),(4,0x0100000c),(12,6),(16,0),(20,8),(28,1),(36,7),(36,153),(32+48,600),(104+48,511),(104+32,0)):
            bad=bytearray(original);struct.pack_into('<I',bad,offset,value);variants.append(bytes(bad))
        for raw in variants:
            with self.assertRaises(ValueError):parse(raw)

    def test_macho_source_shaped_nonloaded_dwarf_only_exception(self):
        raw=macho_bytes(dwarf=True);self.assertEqual(parse(raw)['module_text'],metadata())
        c=184
        variants=[]
        for offset,value in ((c+56,1),(c+60,1),(c+72+64,0),(c+72+64,0x02000001),(c+72+48,1023)):
            bad=bytearray(raw);struct.pack_into('<I',bad,offset,value);variants.append(bytes(bad))
        bad=bytearray(raw);bad[c+8:c+24]=b'__OTHER'+b'\0'*9;bad[c+88:c+104]=b'__OTHER'+b'\0'*9;variants.append(bytes(bad))
        bad=bytearray(raw);bad[c+72:c+88]=b'__go_buildinfo'+b'\0'*2;variants.append(bytes(bad))
        for raw in variants:
            with self.assertRaises(ValueError):parse(raw)

    def test_macho_alignment_duplicate_framing_and_varints(self):
        original=macho_bytes();variants=[]
        bad=bytearray(original);bad[526]=4;variants.append(bytes(bad))
        bad=bytearray(original);bad[527]=3;variants.append(bytes(bad))
        bad=bytearray(original);bad[544:554]=b'\xff'*10;variants.append(bytes(bad))
        bad=bytearray(original);bad[512:544]=b'x'*32;variants.append(bytes(bad))
        bad=bytearray(original);bad[768:800]=original[512:544];struct.pack_into('<Q',bad,104+40,512);variants.append(bytes(bad))
        for raw in variants:
            with self.assertRaises(ValueError):parse(raw)
        with self.assertRaises(ValueError):parse(macho_bytes().replace(b'\n\xe0\xe1',b'x\xe0\xe1'))

    def test_metadata_strict_clean_module_revision_and_race(self):
        original=metadata()
        for text in (original.replace('vcs.modified=false','vcs.modified=true'),original.replace(HEAD,'0'*40),original.replace('CGO_ENABLED=1','CGO_ENABLED=0'),original.replace('path\t'+PACKAGE+'\n','path\tforeign/package\n'),original+'build\tGOOS=darwin\n',original+'build\t-race=true\n',original+'=>\tother\n'):
            with self.assertRaises(RuntimeError):Q.parse_buildinfo('retained: go1.26.12\n'+text,HEAD)
        with self.assertRaises(RuntimeError):Q.parse_buildinfo('retained: go1.26.12\n'+original,HEAD,True)

    def test_actual_original_and_regenerated_sdk_target_paths_normal_and_race(self):
        # Original bound Linux711 normal/race and Windows711 metadata use PACKAGE.
        # Official Go1.26.12 load/test.go285 inherits this main-package BuildInfo;
        # the conditional regeneration at296-304 derives PACKAGE+'.test'.
        for race in (False,True):
            for path in (PACKAGE,PACKAGE+'.test'):
                text=metadata(race=race,target_path=path);passive=parse(macho_bytes(text))
                self.assertEqual(passive['module_text'],text)
                self.assertEqual(Q.parse_buildinfo('retained: go1.26.12\n'+text,HEAD,race)['vcs.revision'],HEAD)
                with tempfile.TemporaryDirectory() as d:
                    R.OUT=Path(d);binary=R.OUT/'retained.test';binary.write_bytes(macho_bytes(text));binary.chmod(0o700)
                    with patch.object(R,'run',return_value=str(binary)+': go1.26.12\n'+text):
                        self.assertEqual(Q.retained_metadata(binary,HEAD,race)['buildinfo']['vcs.revision'],HEAD)
                for wrong in ('foreign/package',PACKAGE+'.test.foreign'):
                    with self.assertRaises(RuntimeError):Q.parse_buildinfo('retained: go1.26.12\n'+metadata(race=race,target_path=wrong),HEAD,race)
                for extra in (PACKAGE,PACKAGE+'.test'):
                    with self.assertRaises(RuntimeError):Q.parse_buildinfo('retained: go1.26.12\n'+text+'path\t'+extra+'\n',HEAD,race)

    def test_exact_candidate_pseudoversion_and_same_committer_time(self):
        original=metadata()
        for text in (original.replace(VERSION,'(devel)'),original.replace(VERSION,'v1.2.3'),original.replace(VERSION,VERSION+'+dirty'),original.replace(VERSION,VERSION[:-12]+'0'*12),original.replace('20261227093645','20261227093646'),original.replace(UTC,'2026-12-27T09:36:46Z')):
            with self.assertRaises(RuntimeError):Q.parse_buildinfo('retained: go1.26.12\n'+text,HEAD)
        R.SNAPSHOT['vcs']['head']='0'*40
        with self.assertRaises(RuntimeError):Q.parse_buildinfo('retained: go1.26.12\n'+original,HEAD)

    def test_readonly_vcs_tags_rawcommit_time_phases_and_passive_failure_final(self):
        with tempfile.TemporaryDirectory() as d:
            base=Path(d);R.OUT=base/'out';R.OUT.mkdir();R.SOURCE=base/'source';gitdir=R.SOURCE/'.git';(gitdir/'objects/ab').mkdir(parents=True);(gitdir/'refs/tags').mkdir(parents=True);(gitdir/'index').write_bytes(b'index');(gitdir/'objects/ab/object').write_bytes(b'compressed commit object stand-in')
            raw=b'tree '+b'a'*40+b'\nauthor Synthetic <fixture@invalid> '+str(EPOCH).encode()+b' +0000\ncommitter Synthetic <fixture@invalid> '+str(EPOCH).encode()+b' +0000\n\nSynthetic candidate\n'
            head=hashlib.sha1(b'commit '+str(len(raw)).encode()+b'\0'+raw).hexdigest();(gitdir/'HEAD').write_text(head+'\n');R.SNAPSHOT={};R.RECEIPTS=[]
            def git(*args):
                if args==('tag','--list'):return ''
                if args==('show','-s','--format=%ct','HEAD'):return str(EPOCH)
                if args==('cat-file','commit',head):
                    rawfile=R.OUT/('commit-%d.raw'%len(R.RECEIPTS));rawfile.write_bytes(raw);R.RECEIPTS.append({'stdout':{'file':rawfile.name}});return raw.decode().rstrip('\n')
                self.fail('unexpected Git command '+repr(args))
            with patch.object(Q,'git',side_effect=git):
                record=Q.vcs_binding(head);self.assertEqual(record['committer_utc_RFC3339'],UTC);self.assertEqual(record['expected_module_version'],'v0.0.0-20261227093645-'+head[:12]);Q.vcs_binding(head)
                (gitdir/'refs/tags/newtag').write_text(head+'\n')
                with self.assertRaisesRegex(RuntimeError,'phase Git identity/tag/time/object drift'):Q.vcs_binding(head)
            final=Q.final_integrity();self.assertIn('refs/tags/newtag',final['vcs']['mismatches']);self.assertFalse(final['vcs']['semantic_rechecked_by_child'])
            with patch.object(Q,'git',return_value='v1.2.3'):
                with self.assertRaisesRegex(RuntimeError,'untagged source required'):Q.vcs_binding(head)
            self.assertTrue((gitdir/'refs/tags/newtag').is_file())

    def test_retained_metadata_sdk_and_independent_bytes(self):
        with tempfile.TemporaryDirectory() as d:
            R.OUT=Path(d);binary=R.OUT/'candidate.test';binary.write_bytes(macho_bytes());binary.chmod(0o700)
            with patch.object(R,'run',return_value=str(binary)+': go1.26.12\n'+metadata()):self.assertEqual(Q.retained_metadata(binary,HEAD)['sha256'],R.digest(binary))
            with patch.object(R,'run',return_value='wrong: go1.26.12\n'+metadata()):
                with self.assertRaises(RuntimeError):Q.retained_metadata(binary,HEAD)
            with patch.object(R,'run',return_value=str(binary)+': go1.26.12\n'+metadata().replace('GOARCH=amd64','GOARCH=arm64')):
                with self.assertRaises(RuntimeError):Q.retained_metadata(binary,HEAD)

    def test_goenv_module_full_list_and_native_unix_selection(self):
        with tempfile.TemporaryDirectory() as d:
            R.SOURCE=Path(d);sdk=R.SOURCE/'sdk'
            env={'GOROOT':str(sdk),'GOMOD':str(R.SOURCE/'go.mod'),'GOOS':'darwin','GOHOSTOS':'darwin','GOARCH':'amd64','GOHOSTARCH':'amd64','CGO_ENABLED':'1','GOVERSION':'go1.26.12','GOTOOLCHAIN':'local','GOFLAGS':'-buildvcs=true -mod=readonly -p=2','GOWORK':'off','GOTOOLDIR':str(sdk/'pkg/tool/darwin_amd64')}
            self.assertEqual(Q.validate_goenv(env,R.SOURCE),sdk)
            for key in env:
                bad=dict(env);bad[key]='wrong'
                with self.assertRaises(RuntimeError):Q.validate_goenv(bad,R.SOURCE)
            _,final,delta,_=Q.maps();package={'Name':'main','ImportPath':PACKAGE,'Dir':str(R.SOURCE/'cmd/circula'),'Module':{'Path':'github.com/djshellshoxxx/circula','Main':True,'Dir':str(R.SOURCE),'GoMod':str(R.SOURCE/'go.mod'),'GoVersion':'1.26.12'}}
            for field,rules in CONTRACT['go_list'].items():package[field]=list(rules['require'])
            ignored=set(package['IgnoredGoFiles'])
            for e in delta:
                name=Path(e['path']).name
                if name.endswith('.go') and name not in ignored:
                    field='TestGoFiles' if name.endswith('_test.go') else 'GoFiles'
                    if name not in package[field]:package[field].append(name)
            Q.validate_go_list(package,final,delta)
            for field,value in [('Error',{'Err':'bad'}),('Incomplete',True),('CgoFiles',['backup_verify.go'])]:
                bad=copy.deepcopy(package);bad[field]=value
                with self.assertRaises(RuntimeError):Q.validate_go_list(bad,final,delta)
            bad=copy.deepcopy(package);bad['GoFiles'].append('lock_windows.go')
            with self.assertRaises(RuntimeError):Q.validate_go_list(bad,final,delta)

    def test_ordinary_git_config_and_no_suppression(self):
        with patch.dict(os.environ,{'GIT_CONFIG_GLOBAL':'/benign/global','GIT_CONFIG_SYSTEM':'/benign/system','GIT_CONFIG_COUNT':'4','GIT_CONFIG_NOSYSTEM':'1','PATH':'/bin'},clear=True):
            env=R.host_environment();self.assertEqual(env['GIT_CONFIG_GLOBAL'],'/benign/global');self.assertNotIn('GIT_CONFIG_COUNT',env);self.assertNotIn('GIT_CONFIG_NOSYSTEM',env)
        for value in ('','/dev/null'):
            with patch.dict(os.environ,{'GIT_CONFIG_GLOBAL':value},clear=True):
                with self.assertRaises(RuntimeError):R.host_environment()

    def test_package_cwd_rootenv_restored_after_error(self):
        with tempfile.TemporaryDirectory() as d:
            R.SOURCE=Path(d);(R.SOURCE/'cmd/circula').mkdir(parents=True);root=R.SOURCE;R.ENV={'GOMOD':str(root/'go.mod'),'GIT_DIR':str(root/'.git')};env=dict(R.ENV)
            def fail(*argv):self.assertEqual(R.SOURCE,root/'cmd/circula');self.assertEqual(R.ENV,env);raise RuntimeError('injected')
            with patch.object(R,'run',side_effect=fail):
                with self.assertRaises(RuntimeError):Q.run_in_package('retained')
            self.assertEqual(R.SOURCE,root);self.assertEqual(R.ENV,env)
            def mutate(*argv):R.ENV['GOMOD']='changed'
            with patch.object(R,'run',side_effect=mutate):
                with self.assertRaises(RuntimeError):Q.run_in_package('retained')
            self.assertEqual(R.SOURCE,root);self.assertEqual(R.ENV,env)

    def test_vmstat_heuristic_strict_bounded_parser(self):
        raw=b'Mach Virtual Memory Statistics: (page size of 4096 bytes)\nPages free: 100.\nPages inactive: 200.\n'
        self.assertEqual(R.parse_vm_stat(raw)['memory'],300*4096)
        for bad in (raw.replace(b'4096',b'8192'),raw+raw,raw.replace(b'100.',b'-1.'),raw.replace(b'Pages inactive',b'Inactive'),raw+b'\xff'):
            with self.assertRaises((RuntimeError,UnicodeError)):R.parse_vm_stat(bad)

    def test_vmstat_observation_original_raw_and_error_accounting(self):
        raw=b'Mach Virtual Memory Statistics: (page size of 4096 bytes)\nPages free: 1000000.\nPages inactive: 2000000.\n'
        with tempfile.TemporaryDirectory() as d:
            R.OUT=Path(d);R.OBSERVATIONS=0
            with patch.object(R,'native'),patch.object(R.subprocess,'run',return_value=types.SimpleNamespace(stdout=raw,stderr=b'',returncode=0)) as fake,patch.object(R.shutil,'disk_usage',return_value=types.SimpleNamespace(free=2<<30)):
                self.assertEqual(R.sample_capacity(R.OUT)['memory'],3000000*4096);self.assertEqual(fake.call_args.kwargs['timeout'],2)
            self.assertEqual((R.OUT/'observations/000000.stdout.raw').read_bytes(),raw)
            with patch.object(R,'native'),patch.object(R.subprocess,'run',return_value=types.SimpleNamespace(stdout=b'bad original',stderr=b'actual error',returncode=1)):
                with self.assertRaises(RuntimeError):R.sample_capacity(R.OUT)
            records=[json.loads(l) for l in (R.OUT/'capacity-observations.jsonl').read_text().splitlines()];self.assertEqual(len(records),2);self.assertIn('parse_error',records[-1]);self.assertEqual((R.OUT/'observations/000001.stderr.raw').read_bytes(),b'actual error')

    def test_four_original_controls_are_unchanged(self):
        text=(ROOT/'native_controls.py').read_text();self.assertIn("'positive'",text);self.assertIn("'descendant'",text);self.assertIn("'deadline'",text);self.assertIn("'output'",text)
        tree=ast.parse(text);self.assertIn('qualify',[n.name for n in tree.body if isinstance(n,ast.FunctionDef)])
        self.assertIn('POSIX process group only; escaping descendants not contained',text)

    def test_cleanup_uses_only_injected_fake_process_and_signals(self):
        child=types.SimpleNamespace(pid=987654321,wait=lambda timeout:0)
        def absent(pid,signo):raise ProcessLookupError()
        with patch.object(R.os,'killpg',side_effect=absent),patch.object(R.time,'sleep'):
            observed=R.cleanup_process_group(child)
        self.assertTrue(observed['group_empty_confirmed']);self.assertEqual(observed['cleanup_errors'],[])
        def denied(pid,signo):raise PermissionError(1,'synthetic only')
        with patch.object(R.os,'killpg',side_effect=denied),patch.object(R.time,'sleep'):
            observed=R.cleanup_process_group(child)
        self.assertFalse(observed['group_empty_confirmed']);self.assertTrue(observed['cleanup_errors'])

    def test_formatter_observed_cache_source_and_chmod_copy(self):
        with tempfile.TemporaryDirectory() as d:
            base=Path(d);R.OUT=base/'out';R.OUT.mkdir();sdk=base/'sdk';cache=R.OUT/'cache';cached=cache/'aa'/'tool with spaces'/'test2json';cached.parent.mkdir(parents=True);cached.write_bytes(macho_bytes(metadata(formatter=True),dwarf=True));cached.chmod(0o700)
            (sdk/'bin').mkdir(parents=True);(sdk/'bin/go').write_bytes(b'sdk driver')
            for name in Q.FORMATTER_PINNED_SOURCES:
                p=sdk/name;p.parent.mkdir(parents=True,exist_ok=True);p.write_bytes((ROOT/'Go-primary'/name).read_bytes())
            R.ENV={'GOCACHE':str(cache)};R.SNAPSHOT={'tools':{str(sdk/'bin/go'):R.digest(sdk/'bin/go')}};R.RECEIPTS=[]
            ready=[{'Package':Q.READINESS_PACKAGE,'Action':'start'},{'Package':Q.READINESS_PACKAGE,'Action':'run','Test':'TestFormatterReadiness'},{'Package':Q.READINESS_PACKAGE,'Action':'pass','Test':'TestFormatterReadiness'},{'Package':Q.READINESS_PACKAGE,'Action':'pass'}]
            def run(*argv,**kwargs):
                R.RECEIPTS.append({'command':list(argv),'stderr':{'bytes':0}})
                if argv[:3]==('go','tool','-n'):return str(cached)
                if argv[:3]==('go','version','-m'):return argv[3]+': go1.26.12\n'+metadata(formatter=True)
                self.assertEqual(kwargs['timeout'],15);return '\n'.join(json.dumps(e) for e in ready)
            with patch.object(R,'run',side_effect=run):
                retained=Q.prepare_formatter(sdk);Q.rediscover_formatter()
            self.assertEqual(retained.read_bytes(),cached.read_bytes());self.assertTrue(retained.stat().st_mode&0o111);self.assertEqual(json.loads((R.OUT/'formatter-readiness.json').read_text())['product_tests'],0)
            self.assertFalse(any('test2json' in n for n in Q.SDK_PATHS));self.assertEqual(len(Q.SDK_PATHS),7)
            self.assertTrue((R.OUT/'formatter-sdk-source/src/cmd/go/internal/cache/cache.go').is_file())
            cached.write_bytes(b'changed')
            with self.assertRaises(RuntimeError):Q.formatter_integrity()

    def test_formatter_unknown_metadata_records_rejected(self):
        text=metadata(formatter=True)+'unknown\tmalformed\n'
        with self.assertRaises(RuntimeError):Q.formatter_buildinfo('formatter: go1.26.12\n'+text,{'GoVersion':'go1.26.12','module_text':text},Path('formatter'))

    def test_formatter_readiness_and_path_rejections(self):
        ready=[{'Package':Q.READINESS_PACKAGE,'Action':'start'},{'Package':Q.READINESS_PACKAGE,'Action':'run','Test':'TestFormatterReadiness'},{'Package':Q.READINESS_PACKAGE,'Action':'pass','Test':'TestFormatterReadiness'},{'Package':Q.READINESS_PACKAGE,'Action':'pass'}]
        self.assertEqual(Q.validate_readiness('\n'.join(json.dumps(e) for e in ready))['fixture_test_PASS'],1)
        for original in (ready[:-1],ready+[ready[-1]],ready[:1]+[{'Package':Q.READINESS_PACKAGE,'Action':'skip'}]):
            with self.assertRaises(RuntimeError):Q.validate_readiness('\n'.join(json.dumps(e) for e in original))
        with tempfile.TemporaryDirectory() as d:
            root=Path(d);cache=root/'cache';cache.mkdir();sdk=root/'sdk';sdk.mkdir();p=cache/'test2json';p.write_bytes(b'x');p.chmod(0o700)
            self.assertEqual(Q.validate_formatter_path(str(p),cache,sdk),p)
            for text in ('test2json',str(p)+'\n',str(p)+' extra',str(p.parent/'..'/'test2json')):
                with self.assertRaises((RuntimeError,OSError)):Q.validate_formatter_path(text,cache,sdk)
            p.chmod(0o600)
            with self.assertRaises(RuntimeError):Q.validate_formatter_path(str(p),cache,sdk)

    def test_archive_manifest_keeps_all_nested_cache_sources(self):
        with tempfile.TemporaryDirectory() as d:
            R.OUT=Path(d)
            for name in ('inputs/Go-primary/src/cmd/go/internal/cache/cache.go','formatter-sdk-source/src/cmd/go/internal/cache/cache.go','cache/private','modules/private','tmp/private','original.stdout'):
                p=R.OUT/name;p.parent.mkdir(parents=True,exist_ok=True);p.write_bytes(name.encode())
            Q.archive_manifest();manifest=json.loads((R.OUT/'evidence-manifest.json').read_text())
            self.assertEqual(set(manifest),{'inputs/Go-primary/src/cmd/go/internal/cache/cache.go','formatter-sdk-source/src/cmd/go/internal/cache/cache.go','original.stdout'})

    def test_malformed_request_and_mismatched_workflow_keep_raw(self):
        with tempfile.TemporaryDirectory() as d:
            base=Path(d);inputs=base/'profile';inputs.mkdir();R.OUT=base/'out';R.OUT.mkdir();R.SNAPSHOT={};(inputs/'request.json').write_bytes(b'{malformed original')
            with patch.object(Q,'INPUT',inputs):
                with self.assertRaises(ValueError):Q.archive_inputs()
            self.assertEqual((R.OUT/'inputs/request.json').read_bytes(),b'{malformed original')
            actual=base/'actual.yml';actual.write_bytes(b'original workflow mismatch')
            with patch.object(Q,'workflow_path',return_value=actual):
                with self.assertRaises(RuntimeError):Q.archive_workflow({'pins':{'workflow.yml':'0'*64}})
            self.assertEqual((R.OUT/'inputs/actual-workflow.yml').read_bytes(),actual.read_bytes())

    def test_existing_attempt_is_never_overwritten(self):
        with tempfile.TemporaryDirectory() as d:
            out=Path(d);(out/'result.json').write_bytes(b'original failure')
            with self.assertRaises(RuntimeError):Q.execute(out/'source',out)
            self.assertEqual((out/'result.json').read_bytes(),b'original failure')

    def test_final_integrity_modes_hashes_and_provisional_pass_revoke(self):
        with tempfile.TemporaryDirectory() as d:
            out=Path(d);source=out/'source';source.mkdir();R.SNAPSHOT={};R.RECEIPTS=[];(out/'capacity-observations.jsonl').write_text('');(out/'input-hashes.json').write_text('{}')
            def initialize(s,o):R.SOURCE=s;R.OUT=o;R.START=time.monotonic()
            def passed_then_changed():
                binary=out/'retained.test';binary.write_bytes(b'MachO');binary.chmod(0o700);R.SNAPSHOT['binary']={str(binary):{'sha256':R.digest(binary),'bytes':5}};R.save('result.json',{'status':'QUALIFIED'});binary.chmod(0o600)
            with patch.object(Q,'reusable',return_value=True),patch.object(R,'initialize',side_effect=initialize),patch.object(Q,'main',side_effect=passed_then_changed),patch.object(Q,'workflow_path',return_value=ROOT/'workflow.yml'):
                with self.assertRaisesRegex(RuntimeError,'final evidence integrity mismatch'):Q.execute(source,out)
            record=json.loads((out/'result.json').read_text());self.assertEqual(record['status'],'BLOCKED_FINAL_INTEGRITY_MISMATCH');self.assertFalse(record['native_macos_qualification']);self.assertTrue((out/'evidence-manifest.json').is_file())

    def test_final_regularness_rejects_samebyte_symlinks_in_every_group(self):
        with tempfile.TemporaryDirectory() as d:
            base=Path(d);R.OUT=base/'out';R.OUT.mkdir();R.SOURCE=base/'source';R.SOURCE.mkdir();inputs=base/'inputs';inputs.mkdir();R.SNAPSHOT={}
            target=base/'original';target.write_bytes(b'unchanged');target.chmod(0o700)
            for group in ('inputs','source','binary','formatter','tools'):
                path=inputs/'input' if group=='inputs' else R.SOURCE/'source' if group=='source' else base/group
                path.symlink_to(target);name=path.name if group in ('inputs','source') else str(path)
                value={'sha256':R.digest(target),'bytes':9,'git_mode':'100755'} if group in ('source','binary','formatter') else R.digest(target)
                R.SNAPSHOT[group]={name:value}
            workflow=base/'workflow';workflow.symlink_to(target);R.SNAPSHOT['workflow']={'path':str(workflow),'sha256':R.digest(target)}
            with patch.object(Q,'INPUT',inputs):
                observed=Q.final_integrity()
            self.assertTrue(all(v['mismatches'] for v in observed.values()))

    def test_failure_accounting_original_partial_runtime_and_observations(self):
        with tempfile.TemporaryDirectory() as d:
            R.OUT=Path(d);(R.OUT/'stdout.raw').write_text(json.dumps({'Action':'run','Package':PACKAGE,'Test':'ActualPartial'})+'\nmalformed\n');R.OBSERVATIONS=7
            R.RECEIPTS=[{'command':['go','test','-c'],'exit':1},{'command':['go','tool','test2json'],'exit':1,'stdout':{'file':'stdout.raw'}}]
            result=Q.execution_accounting();self.assertEqual(result['actual_test_run_events'],['ActualPartial']);self.assertEqual(result['capacity_observation_children'],7);self.assertEqual(result['malformed_runtime_lines'],1)

    def test_command_accounting_exact2normalrace_and_no_implicit_runtime(self):
        commands=[['go','test','-c'],['go','test','-race','-c'],['go','tool','test2json','-test.v=test2json','-test.count=1'],['go','tool','test2json','-test.v=test2json','-test.count=1']]+[['go','version','-m']]*3+[['go','tool','-n','test2json']]*4+[['formatter-readiness'],['go','run','./scripts/traceability','-head',Q.MAIN,'-check','-o',Q.TRACE]]
        R.RECEIPTS=[{'command':c} for c in commands];Q.validate_command_accounting()
        for extra in (['go','test','-json'],['go','run','./scripts/traceability','-head',Q.MAIN]):
            R.RECEIPTS.append({'command':extra})
            with self.assertRaises(RuntimeError):Q.validate_command_accounting()
            R.RECEIPTS.pop()

    def test_workflow_trigger_source_runner_scope_and_no_wrapper_probes(self):
        text=(ROOT/'workflow.yml').read_text();self.assertIn('runs-on: macos-15-intel',text);self.assertIn('ref: ${{ github.sha }}',text);self.assertIn('ref: '+Q.MAIN,text);self.assertIn(Q.MESSAGE,text);self.assertEqual(text.count('persist-credentials: false'),2);self.assertEqual(text.count('fetch-depth: 1'),2);self.assertIn('timeout-minutes: 40',text);self.assertNotIn('GIT_CONFIG_',text)
        runtime=(ROOT/'runtime.py').read_text();self.assertNotIn('platform.',runtime);self.assertNotIn('GIT_CONFIG_NOSYSTEM=',runtime);self.assertNotIn('GIT_CONFIG_GLOBAL=',runtime);self.assertIn('os.uname()',runtime)


if __name__=='__main__':unittest.main()
