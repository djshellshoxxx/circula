"""Synthetic schema/error/oracle checks, never native Mac qualification."""
import copy,json,os,struct,tempfile,unittest
from pathlib import Path
import guard
from verify_native import *
CONTRACT=json.loads(Path(os.environ['MAC_REVIEW_CONTRACT']).read_bytes())
HEAD='a'*40;UTC='2026-12-27T12:00:00Z';VERSION='v0.0.0-20261227120000-'+HEAD[:12]
def events():
    result=[{'Action':'start','Package':PACKAGE}];children={}
    for n in CONTRACT['required_subtests']:children.setdefault(n.rsplit('/',1)[0],[]).append(n)
    def emit(n):
        result.append({'Action':'run','Package':PACKAGE,'Test':n})
        for c in children.get(n,[]):emit(c)
        result.append({'Action':'pass','Package':PACKAGE,'Test':n})
    for n in CONTRACT['selected_roots']:emit(n)
    return result+[{'Action':'pass','Package':PACKAGE}]
def metadata(race=False,path=PACKAGE):
    s={'GOOS':'darwin','GOARCH':'amd64','CGO_ENABLED':'1','vcs':'git','vcs.revision':HEAD,'vcs.modified':'false','vcs.time':UTC}
    if race:s['-race']='true'
    return 'path\t'+path+'\nmod\tgithub.com/djshellshoxxx/circula\t'+VERSION+'\n'+''.join('build\t'+k+'='+v+'\n' for k,v in s.items())
def fixture(text,dwarf=False):
    def var(n):
        r=bytearray()
        while n>=128:r.append((n&127)|128);n>>=7
        r.append(n);return bytes(r)
    version=b'go1.26.12';module=bytes(range(240,256))+text.encode()+bytes(range(224,240));data=b'\xff Go buildinf:'+bytes((8,2))+b'\0'*16+var(len(version))+version+var(len(module))+module
    raw=bytearray(1536);struct.pack_into('<8I',raw,0,0xfeedfacf,0x01000007,3,2,1+bool(dwarf),152*(1+bool(dwarf)),0,0)
    struct.pack_into('<II16sQQQQiiII',raw,32,0x19,152,b'__DATA',0x1000,512,512,512,3,3,1,0);struct.pack_into('<16s16sQQIIIIIIII',raw,104,b'__go_buildinfo',b'__DATA',0x1000,len(data),512,4,0,0,0,0,0,0);raw[512:512+len(data)]=data
    if dwarf:
        struct.pack_into('<II16sQQQQiiII',raw,184,0x19,152,b'__DWARF',0x2000,0,1024,512,0,0,1,0);struct.pack_into('<16s16sQQIIIIIIII',raw,256,b'__debug_info',b'__DWARF',0x2000,64,1024,0,0,0,0x02000000,0,0,0)
    return bytes(raw)
class Preparation(unittest.TestCase):
    def test_modes_62_unique_not_124_tests(self):
        for _ in (False,True):self.assertEqual(validate_events(events(),CONTRACT)['PASS_identities'],62)
        self.assertEqual(len({e['Test'] for e in events() if e.get('Test')}),62)
    def test_skip_fail_and_split_diagnostic_refused(self):
        for action in ('skip','fail'):
            e=events();e[-2]['Action']=action
            with self.assertRaises(ValueError):validate_events(e,CONTRACT)
        e=events();e[1:1]=[dict(Action='output',Package=PACKAGE,Output=s) for s in ('pa','nic:')]
        with self.assertRaises(ValueError):validate_events(e,CONTRACT)
    def test_macho_normal_race_and_narrow_dwarf(self):
        for race in (False,True):
            for dwarf in (False,True):
                p=parse_macho(fixture(metadata(race),dwarf));self.assertEqual(p['GoVersion'],'go1.26.12');product_metadata(p['module_text'],HEAD,dict(expected_module_version=VERSION,committer_utc_RFC3339=UTC),race)
        raw=bytearray(fixture(metadata(),True));struct.pack_into('<I',raw,320,0)
        with self.assertRaises(ValueError):parse_macho(bytes(raw))
    def test_foreign_architecture_and_truncation(self):
        raw=bytearray(fixture(metadata()));struct.pack_into('<I',raw,4,0x0100000c)
        for b in (bytes(raw),b'PE\0\0',fixture(metadata())[:80]):
            with self.assertRaises((ValueError,struct.error)):parse_macho(b)
    def test_exact_path_module_time_mode(self):
        v=dict(expected_module_version=VERSION,committer_utc_RFC3339=UTC)
        for path in (PACKAGE,PACKAGE+'.test'):product_metadata(metadata(path=path),HEAD,v,False)
        for bad in (metadata(path=PACKAGE+'.test.exe'),metadata().replace(VERSION,'(devel)'),metadata().replace(UTC,'2026-01-01T00:00:00Z'),metadata(True),metadata().replace('CGO_ENABLED=1','CGO_ENABLED=0')):
            with self.assertRaises(ValueError):product_metadata(bad,HEAD,v,False)
    def test_vm_stat_heuristic_duplicate_and_bounds(self):
        raw=b'Mach Virtual Memory Statistics: (page size of 4096 bytes)\nPages free: 10.\nPages inactive: 20.\n';self.assertEqual(parse_vm_stat(raw)['memory'],30*4096)
        for b in (raw+b'Pages free: 30.\n',b'x'*65537,raw.replace(b'4096',b'8192')):
            with self.assertRaises(ValueError):parse_vm_stat(b)
    def test_paths_tree_no_method_shadow_and_guarded_signals(self):
        for p in ('../x','/x','C:\\x'):
            with self.assertRaises(ValueError):normalized(p)
        for p in ('/tmp/../x','//server/x',' /tmp/x'):
            with self.assertRaises(ValueError):absolute(p)
        self.assertEqual(tree_id({}),'4b825dc642cb6eb9a060e54bf8d69288fbee4904');self.assertTrue(callable(Verifier.finals));self.assertIs(os.kill,guard.refuse);self.assertIs(os.killpg,guard.refuse)
    def test_missing_originals_or_result_only_never_qualify(self):
        with tempfile.TemporaryDirectory(dir=os.environ['MAC_REVIEW_TEMP']) as folder:
            p=Path(folder);(p/'result.json').write_text(json.dumps(dict(status='QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_MACOS_NORMAL_RACE')))
            r=Verifier(p,{},b'{}',{},[{}]*5,p/'missing.zip',p/'missing.log').verify();self.assertEqual(r['status'],'NOT_QUALIFIED_PARTIAL_OR_FAILED')
    def test_readiness_zero_product_and_fixture_not_product(self):
        pkg=READINESS_PACKAGE;e=[dict(Action='start',Package=pkg),dict(Action='run',Package=pkg,Test='TestFormatterReadiness'),dict(Action='pass',Package=pkg,Test='TestFormatterReadiness'),dict(Action='pass',Package=pkg)]
        raw='\n'.join(json.dumps(x) for x in e).encode();self.assertEqual(readiness_events(raw)['product_tests'],0)
        with self.assertRaises(ValueError):validate_events(e,CONTRACT)
    def make_verifier(self,p):return Verifier(p,{},b'{}',{},[{}]*5,p/'missing.zip',p/'missing.log')
    def test_actual_flat_posix_receipt_negative_controls_both_signals(self):
        with tempfile.TemporaryDirectory(dir=os.environ['MAC_REVIEW_TEMP']) as folder:
            p=Path(folder);v=self.make_verifier(p)
            for signum in (-15,-9):
                rows=[]
                for i,control in enumerate(('positive','descendant','deadline','output')):
                    streams={}
                    for s in ('stdout','stderr'):
                        raw=b'ready\n' if s=='stdout' else b'';name='%02d.%s'%(i,s);(p/name).write_bytes(raw);streams[s]=dict(file=name,bytes=len(raw),sha256=sha(raw))
                    negative=control in ('deadline','output');rows.append(dict(command=['python','fixture'],control=control,group_empty_confirmed=True,cleanup_errors=[],cleanup_journal=[],environment_overrides={},error=None,seconds=1,exit=signum if negative else 0,ok=not negative,accepted_expected_control=negative,allowed_exits=[0],reason=('deadline_abort' if control=='deadline' else 'output_budget_abort') if negative else None,output_budget=1024 if control=='output' else 128<<20,**streams))
                (p/'receipts.json').write_text(json.dumps(rows));self.assertEqual(v.receipts()['commands'],4)
                rows[2]['group_empty_confirmed']=False;(p/'receipts.json').write_text(json.dumps(rows))
                with self.assertRaises(ValueError):v.receipts()
    def test_observation_actual_indexed_raw_schema_separate_from_product(self):
        with tempfile.TemporaryDirectory(dir=os.environ['MAC_REVIEW_TEMP']) as folder:
            p=Path(folder);(p/'observations').mkdir();raw=b'Mach Virtual Memory Statistics: (page size of 4096 bytes)\nPages free: 10.\nPages inactive: 20.\n';streams={}
            for s,b in [('stdout',raw),('stderr',b'')]:
                n='observations/000000.'+s+'.raw';(p/n).write_bytes(b);streams[s]=dict(file=n,bytes=len(b),sha256=sha(b))
            row=dict(observation_index=0,command=['/usr/bin/vm_stat'],classification='capacity_observation_child_NOT_product_test',exit=0,error=None,seconds=.01,capacity=dict(parse_vm_stat(raw),disk=1<<40),**streams)
            (p/'capacity-observations.jsonl').write_text(json.dumps(row)+'\n');(p/'result.json').write_text(json.dumps(dict(capacity_observation_children=1)))
            self.assertEqual(self.make_verifier(p).observations()['product_tests'],0)
            row['observation_index']=1;(p/'capacity-observations.jsonl').write_text(json.dumps(row)+'\n')
            with self.assertRaises(ValueError):self.make_verifier(p).observations()
    def test_full_manifest_must_include_nested_cache_source(self):
        with tempfile.TemporaryDirectory(dir=os.environ['MAC_REVIEW_TEMP']) as folder:
            p=Path(folder);name='inputs/Go-primary/src/cmd/go/internal/cache/cache.go';path=p/name;path.parent.mkdir(parents=True);path.write_bytes(b'nested official source')
            (p/'evidence-manifest.json').write_text(json.dumps({name:dict(bytes=22,sha256=sha(b'nested official source'))}))
            self.assertTrue(self.make_verifier(p).manifest()['complete'])
            (p/'evidence-manifest.json').write_text('{}')
            with self.assertRaises(ValueError):self.make_verifier(p).manifest()
if __name__=='__main__':unittest.main()
