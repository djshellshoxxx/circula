"""Guarded stdlib preparation, synthetic events only; no SDK, native or host probes."""
import copy
import hashlib
import json
from pathlib import Path
import struct
import tempfile
import unittest
from unittest.mock import patch
import qualify_macos as Q
R=Q.R
ROOT=Path(__file__).resolve().parent
HEAD='1234567890abcdef1234567890abcdef12345678';UTC='2026-12-27T09:36:45Z';VERSION='v0.0.0-20261227093645-'+HEAD[:12]

def events(c):
    result=[{'Action':'start','Package':c['package']}];children={}
    for n in c['required_subtests']:children.setdefault(n.rsplit('/',1)[0],[]).append(n)
    def emit(n):
        result.append({'Action':'run','Package':c['package'],'Test':n})
        for sub in children.get(n,[]):emit(sub)
        result.append({'Action':'pass','Package':c['package'],'Test':n})
    for n in c['selected_roots']:emit(n)
    return result+[{'Action':'pass','Package':c['package']}]

def metadata(target='internal/api',race=True):
    body='path\t'+Q.MODULE+'/'+target+'.test\nmod\t'+Q.MODULE+'\t'+VERSION+'\n'
    settings={'GOOS':'darwin','GOARCH':'amd64','CGO_ENABLED':'1','vcs':'git','vcs.revision':HEAD,'vcs.modified':'false','vcs.time':UTC}
    if race:settings['-race']='true'
    return '/synthetic.test: go1.26.12\n'+body+''.join('build\t'+k+'='+v+'\n' for k,v in settings.items())

class PreparedTests(unittest.TestCase):
    def setUp(self):
        self.old=(R.OUT,R.SOURCE,copy.deepcopy(R.SNAPSHOT),list(R.RECEIPTS),dict(R.ENV),R.SDK_GO,R.START)
        R.SNAPSHOT={'vcs':{'head':HEAD,'committer_utc_RFC3339':UTC,'expected_module_version':VERSION}}
    def tearDown(self):R.OUT,R.SOURCE,R.SNAPSHOT,R.RECEIPTS,R.ENV,R.SDK_GO,R.START=self.old
    def test_source_inventory(self):
        main,union,delta,newer=Q.maps();self.assertEqual((len(main),len(union),len(delta),sum(e['main'] is not None for e in delta),len(newer)),(2711,2729,34,16,28))
        for e in delta:
            self.assertEqual(Q.blob((ROOT/'payloads'/e['path']).read_bytes()),e['candidate']['sha'])
            if e['main']:self.assertEqual(Q.blob((ROOT/'preimages'/e['path']).read_bytes()),e['main']['sha'])
        self.assertEqual(Q.source_selection_proof(),Q.load('source-preparation.json')['selection_source_proof'])
    def test_prepared_pins_and_closed_admission(self):
        request=Q.load('request.json');hashes={n:Q.sha((ROOT/n).read_bytes()) for n in Q.required_inputs()}
        self.assertEqual(Q.validate_prepared_contract(request,hashes),Q.load('selection.json'))
        with self.assertRaisesRegex(RuntimeError,'PREPARED_NOT_OPEN'):Q.admission_contract(request,hashes)
        request.update(status='OPEN',launch_authorized=True,independent_review_sha256='a'*64)
        Q.admission_contract(request,hashes)
        for name in ('prefix','main','main_tree','pretrace_tree','task_claim_commit'):
            bad=copy.deepcopy(request);bad[name]='bad'
            with self.subTest(name=name),self.assertRaises(RuntimeError):Q.admission_contract(bad,hashes)
        bad=dict(hashes);bad['runtime.py']='0'*64
        with self.assertRaises(RuntimeError):Q.admission_contract(request,bad)
    def test_canonical_external_claim_identity_and_negative_regressions(self):
        request=Q.load('request.json');ownership=Q.load('ownership.json');claim=Q.load('claim-record.json')
        self.assertEqual(Q.CLAIM_TASK,'CORE-export-memory-native-profile-preparation-20261227')
        self.assertEqual(Q.CLAIM_OWNER,'circula-export-memory-native-preparation-root-20261227')
        self.assertEqual(Q.CLAIM_COMMIT,'9be351d099577bb6498ba6840adc1bed80b92966')
        self.assertEqual(Q.CLAIM_STATE_BLOB,'2e61e17b6337dfebbc8cd2eb7508312a3e6c26b6')
        self.assertEqual(Q.sha((ROOT/'claim-record.json').read_bytes()),Q.CLAIM_RECORD_SHA256)
        Q.validate_claim_identity(request,ownership,claim)
        for field in ('task','profile_owner','task_claim_commit','task_claim_state_blob'):
            for location in ('request','ownership','both'):
                r=copy.deepcopy(request);o=copy.deepcopy(ownership)
                if location in ('request','both'):r[field]='mutually-consistent-but-wrong'
                if location in ('ownership','both'):o[field]='mutually-consistent-but-wrong'
                with self.subTest(field=field,location=location),self.assertRaises(RuntimeError):Q.validate_claim_identity(r,o,claim)
        for field in ('claim_commit','state_blob'):
            c=copy.deepcopy(claim);c[field]='bad'
            with self.subTest(claim=field),self.assertRaises(RuntimeError):Q.validate_claim_identity(request,ownership,c)
        for field in ('id','owner','baseline_main'):
            c=copy.deepcopy(claim);c['task'][field]='bad'
            with self.subTest(task=field),self.assertRaises(RuntimeError):Q.validate_claim_identity(request,ownership,c)
        # Even jointly edited request, ownership and supplied claim cannot redefine canonical constants.
        r=copy.deepcopy(request);o=copy.deepcopy(ownership);c=copy.deepcopy(claim)
        r['task']=o['task']=c['task']['id']='CORE-export-memory-native-profile-20261227'
        r['profile_owner']=o['profile_owner']=c['task']['owner']='circula-export-memory-native-profile-root-20261227'
        with self.assertRaises(RuntimeError):Q.validate_claim_identity(r,o,c)
        r=copy.deepcopy(request);r['root_open_mutable_authority_fields'].append('task')
        with self.assertRaises(RuntimeError):Q.validate_claim_identity(r,ownership,claim)
        prepared=copy.deepcopy(request);opened=copy.deepcopy(request);opened.update(status='OPEN',launch_authorized=True,independent_review_sha256='a'*64)
        self.assertEqual({k for k in prepared if prepared[k]!=opened[k]},set(prepared['root_open_mutable_authority_fields']))
        Q.validate_claim_identity(opened,ownership,claim)
    def test_exact_fixture_assertions_preserved(self):
        old=(ROOT/'preimages/internal/api/export_memory_test.go').read_text();new=(ROOT/'payloads/internal/api/export_memory_test.go').read_text()
        start=old.index('\tenv := testutil.NewEnvWith');end=old.index('\n',start)
        replacement='\t// This fixture measures heap growth under race instrumentation, not the\n\t// production export deadline. Keep a finite budget for its 150,000 rows;\n\t// FR-095 duration refusal is covered separately by the bounds tests.\n\tenv := testutil.NewEnvConfig(t, func(s store.Store) store.Store { return &bigLedger{Store: s, n: rows} }, func(cfg *service.Config) {\n\t\tcfg.ExportMaxDuration = 2 * time.Minute\n\t})'
        self.assertEqual(new,old[:start]+replacement+old[end:])
        self.assertIn('const rows = 150_000',new)
        self.assertIn('30 * time.Second',(ROOT/'fixture-context/internal/service/export.go').read_text())
    def test_metadata_exact_library_paths(self):
        for target in Q.TARGETS:self.assertEqual(Q.parse_buildinfo(metadata(target),HEAD,True,target)['-race'],'true')
    def test_metadata_rejections(self):
        raw=metadata()
        changes=[('.test\n','\n'),(VERSION,'(devel)'),('CGO_ENABLED=1','CGO_ENABLED=0'),('vcs.modified=false','vcs.modified=true'),('GOARCH=amd64','GOARCH=arm64'),('vcs.revision='+HEAD,'vcs.revision='+'a'*40),('vcs.time='+UTC,'vcs.time=2026-01-01T00:00:00Z'),('-race=true','-race=false')]
        for a,b in changes:
            with self.subTest(change=a),self.assertRaises(RuntimeError):Q.parse_buildinfo(raw.replace(a,b),HEAD,True,'internal/api')
        with self.assertRaises(RuntimeError):Q.parse_buildinfo(metadata(race=False),HEAD,False,'internal/api')
        with self.assertRaises(RuntimeError):Q.parse_buildinfo(raw+'build\tGOARCH=amd64\n',HEAD,True,'internal/api')
        with self.assertRaises(RuntimeError):Q.parse_buildinfo(raw+'=>\tbad\n',HEAD,True,'internal/api')
    def test_go_list_libraries_and_xtest(self):
        with tempfile.TemporaryDirectory() as td:
            R.SOURCE=Path(td)
            for target in Q.TARGETS:
                files={'GoFiles':['source.go'],'TestGoFiles':['fr095_export_bounds_test.go'] if target.endswith('/api') else [],'XTestGoFiles':['export_memory_test.go'] if target.endswith('/api') else ['fr095_bounds_test.go']}
                p=dict(files,Name=target.rsplit('/',1)[-1],ImportPath=Q.MODULE+'/'+target,Dir=str(R.SOURCE/target),Module={'Path':Q.MODULE,'Main':True,'Dir':td,'GoMod':td+'/go.mod','GoVersion':'1.26.12'})
                final={target+'/'+n:{} for names in files.values() for n in names}
                Q.validate_go_list(p,final,target)
                for field,value in [('Name','main'),('Incomplete',True),('ImportPath',Q.MODULE+'/cmd/circula')]:
                    bad=dict(p);bad[field]=value
                    with self.subTest(field=field),self.assertRaises(RuntimeError):Q.validate_go_list(bad,final,target)
    def test_cwd_and_environment_restored_on_success_and_error(self):
        with tempfile.TemporaryDirectory() as td:
            root=Path(td).resolve();(root/'internal/api').mkdir(parents=True);R.SOURCE=root;R.ENV={'GOMOD':str(root/'go.mod'),'GIT_DIR':str(root/'.git'),'GIT_WORK_TREE':str(root),'GIT_INDEX_FILE':str(root/'.git/index')};saved=dict(R.ENV)
            def fake(*args):self.assertEqual(R.SOURCE,root/'internal/api');self.assertEqual(R.ENV,saved);return 'synthetic'
            with patch.object(R,'run',side_effect=fake):self.assertEqual(Q.run_in_package('internal/api','synthetic'),'synthetic')
            self.assertEqual((R.SOURCE,R.ENV),(root,saved))
            with patch.object(R,'run',side_effect=RuntimeError('synthetic')):
                with self.assertRaises(RuntimeError):Q.run_in_package('internal/api','synthetic')
            self.assertEqual((R.SOURCE,R.ENV),(root,saved))
            def mutate(*args):R.ENV['GOMOD']='bad'
            with patch.object(R,'run',side_effect=mutate),self.assertRaises(RuntimeError):Q.run_in_package('internal/api','synthetic')
            self.assertEqual((R.SOURCE,R.ENV),(root,saved))
    def test_exact_lifecycles(self):
        summaries=[Q.validate_events(events(c),c) for c in Q.load('selection.json')['packages'].values()]
        self.assertEqual((sum(s['PASS_roots'] for s in summaries),sum(s['PASS_subtests'] for s in summaries),sum(s['terminals'] for s in summaries)),(3,5,10))
    def test_lifecycle_bad_terminals_and_diagnostics(self):
        for c in Q.load('selection.json')['packages'].values():
            good=events(c)
            for action in ('skip','fail'):
                bad=copy.deepcopy(good);bad[-2]['Action']=action
                with self.subTest(action=action),self.assertRaises(ValueError):Q.validate_events(bad,c)
            for bad in (good[:-1],good[1:],good+[good[-1]],good[:2]+[good[1]]+good[2:]):
                with self.assertRaises(ValueError):Q.validate_events(bad,c)
            bad=copy.deepcopy(good);bad[1]['Package']='foreign'
            with self.assertRaises(ValueError):Q.validate_events(bad,c)
            bad=good[:1]+[{'Action':'output','Package':c['package'],'Output':'data '},{'Action':'output','Package':c['package'],'Output':'race'}]+good[1:]
            with self.assertRaises(ValueError):Q.validate_events(bad,c)
    def test_missing_nested_child(self):
        c=Q.load('selection.json')['packages']['internal/api'];good=events(c);name=c['required_subtests'][2]
        with self.assertRaises(ValueError):Q.validate_events([e for e in good if e.get('Test')!=name],c)
    def test_vm_stat_raw_parser(self):
        raw=b'Mach Virtual Memory Statistics: (page size of 4096 bytes)\nPages free: 10.\nPages inactive: 20.\n'
        self.assertEqual(R.parse_vm_stat(raw)['memory'],122880)
        for bad in (raw.replace(b'4096',b'3'),raw+raw,raw.replace(b'20.',b'x.')):
            with self.assertRaises(RuntimeError):R.parse_vm_stat(bad)
    def test_sdk_environment(self):
        root=Path('/synthetic/source');sdk=Path('/synthetic/sdk')
        env={'GOMOD':str(root/'go.mod'),'GOROOT':str(sdk),'GOOS':'darwin','GOHOSTOS':'darwin','GOARCH':'amd64','GOHOSTARCH':'amd64','CGO_ENABLED':'1','GOVERSION':'go1.26.12','GOTOOLCHAIN':'local','GOFLAGS':'-buildvcs=true -mod=readonly -p=2','GOWORK':'off','GOTOOLDIR':str(sdk/'pkg/tool/darwin_amd64')}
        self.assertEqual(Q.validate_goenv(env,root),sdk)
        for key in ('GOMOD','GOARCH','CGO_ENABLED','GOVERSION','GOTOOLCHAIN','GOFLAGS','GOWORK'):
            bad=dict(env);bad[key]='bad'
            with self.subTest(key=key),self.assertRaises(RuntimeError):Q.validate_goenv(bad,root)
    def test_manifest_preserves_nested_cache_named_evidence(self):
        with tempfile.TemporaryDirectory() as td:
            R.OUT=Path(td);(R.OUT/'nested/cache').mkdir(parents=True);(R.OUT/'nested/cache/evidence').write_bytes(b'preserve');(R.OUT/'cache').mkdir();(R.OUT/'cache/omit').write_bytes(b'cache')
            Q.archive_manifest();m=json.loads((R.OUT/'evidence-manifest.json').read_text());self.assertIn('nested/cache/evidence',m);self.assertNotIn('cache/omit',m)
    def test_final_integrity_detects_input_drift(self):
        with tempfile.TemporaryDirectory() as td:
            R.OUT=Path(td);R.SOURCE=ROOT;R.SNAPSHOT={'inputs':{'runtime.py':'0'*64}}
            self.assertEqual(Q.final_integrity()['inputs']['mismatches'],['runtime.py'])
    def test_formatter_readiness_zero_product(self):
        c={'package':Q.READINESS_PACKAGE,'selected_roots':['TestFormatterReadiness'],'required_subtests':[]};raw='\n'.join(json.dumps(e) for e in events(c));r=Q.validate_readiness(raw)
        self.assertEqual(r['product_tests'],0)
        with self.assertRaises(RuntimeError):Q.validate_readiness(raw.replace('"pass"','"skip"',1))
    def test_canonical_retained_formatter(self):
        R.SNAPSHOT['formatter_copy']='/synthetic/formatter'
        self.assertEqual(Q.canonical_command({'command':['/synthetic/formatter','-t','-p','x']}),('go','tool','test2json','-t','-p','x'))
    def test_no_implicit_runtime_or_normal_compile(self):
        from inspect import getsource
        source=getsource(Q.main);self.assertIn("R.run('go','test','-race','-c'",source);self.assertNotIn('for race in (False,True)',source);self.assertNotIn("'-short'",source)
    def test_command_accounting_exact_and_rejections(self):
        with tempfile.TemporaryDirectory() as td:
            R.OUT=Path(td);R.SOURCE=Path('/synthetic/source');R.SNAPSHOT['formatter_copy']='/synthetic/formatter';records=[]
            def add(c,cwd=None):records.append({'command':list(c),'cwd':str(cwd or R.SOURCE)})
            for target in Q.TARGETS:
                binary=str(R.OUT/('qualified-'+target.rsplit('/',1)[-1]+'-race.test'))
                add(('go','test','-race','-c','-o',binary,'./'+target))
                roots=Q.load('selection.json')['packages'][target]['selected_roots'];pattern='^('+'|'.join(roots)+')$'
                add(('/synthetic/formatter','-t','-p',Q.MODULE+'/'+target,binary,'-test.v=test2json','-test.count=1','-test.parallel=2','-test.timeout=14m','-test.run',pattern),R.SOURCE/target)
            add(('go','run','./scripts/traceability','-head',Q.MAIN,'-check','-o',Q.TRACE))
            for i in range(3):add(('go','version','-m','synthetic'+str(i)))
            for i in range(4):add(('go','tool','-n','test2json'))
            add(('/synthetic/formatter','-t','-p',Q.READINESS_PACKAGE,'fixture'))
            R.RECEIPTS=records;Q.validate_command_accounting()
            for i,modifier in [(0,lambda r:r['command'].remove('-race')),(1,lambda r:r['command'].append('-short')),(1,lambda r:r.update(cwd='/wrong')),(4,lambda r:r['command'].remove('-check'))]:
                R.RECEIPTS=copy.deepcopy(records);modifier(R.RECEIPTS[i])
                with self.subTest(index=i),self.assertRaises(RuntimeError):Q.validate_command_accounting()
    def test_TRACE_source_proof_and_new_metadata_commitment(self):
        main,union,delta,newer=Q.maps();final=Q.validate_trace_source_proof(main,union)
        self.assertEqual((Q.tree_hash(main),Q.tree_hash(union),Q.tree_hash(final)),(Q.MAIN_TREE,Q.PRETRACE,Q.FINAL_TREE));self.assertNotEqual(Q.FINAL_TREE,Q.PRIOR_TREE)
        bad=copy.deepcopy(union);bad['go.mod']=dict(bad['go.mod'],sha='0'*40)
        with self.assertRaises(RuntimeError):Q.validate_trace_source_proof(main,bad)
    def test_composition_order_with_mocked_nochild_runtime(self):
        main,union,delta,newer=Q.maps();final=Q.validate_trace_source_proof(main,union);commands=[]
        with tempfile.TemporaryDirectory() as td:
            R.OUT=Path(td)/'out';R.OUT.mkdir();R.SOURCE=Path(td)/'source';R.SOURCE.mkdir();R.SNAPSHOT={}
            for e in delta:
                if e['main']:
                    p=R.SOURCE/e['path'];p.parent.mkdir(parents=True,exist_ok=True);p.write_bytes((ROOT/'preimages'/e['path']).read_bytes())
            (R.SOURCE/Q.TRACE).parent.mkdir(parents=True,exist_ok=True);(R.SOURCE/Q.TRACE).write_bytes(b'old')
            stages=[]
            def fakegit(*args):
                commands.append(tuple(args))
                if args[:2]==('status','--porcelain=v1'):return '\n'.join(sorted([(' M ' if e['main'] else '?? ')+e['path'] for e in delta],key=lambda x:x[3:]))
                if args[:3]==('diff','--cached','--name-status'):return '\n'.join(sorted([('M\t' if e['main'] else 'A\t')+e['path'] for e in delta],key=lambda x:x[2:]))
                if args==('write-tree',):stages.append(1);return Q.PRETRACE if len(stages)==1 else Q.FINAL_TREE
                if args==('diff','--name-only'):return Q.TRACE
                if 'commit' in args:
                    self.assertTrue((R.OUT/'observed-final-tree.json').exists());self.assertTrue((R.OUT/'derived-final-manifest-before-commit.json').exists())
                if args==('rev-parse','HEAD'):return HEAD
                return ''
            def fakemanifest(entries):return {n:{'sha256':e['sha'],'bytes':1,'git_blob':e['sha'],'git_mode':e['mode']} for n,e in entries.items()}
            def fakerun(*args,**kwargs):commands.append(tuple(args));self.assertIn('-check',args);return ''
            with patch.object(Q,'git',side_effect=fakegit),patch.object(Q,'leafmap',side_effect=lambda ref:union if ref==Q.PRETRACE else final),patch.object(Q,'manifest',side_effect=fakemanifest),patch.object(Q,'source_binding',return_value=fakemanifest(final)),patch.object(R,'run',side_effect=fakerun):
                self.assertEqual(Q.create_combination(main,union,delta,newer),(HEAD,Q.FINAL_TREE,final))
            go=[c for c in commands if c and c[0]=='go'];self.assertEqual(go,[('go','run','./scripts/traceability','-head',Q.MAIN,'-check','-o',Q.TRACE)])
            observed=json.loads((R.OUT/'observed-final-tree.json').read_text());self.assertEqual((observed['generator_write_commands'],observed['freshness_commands']),(0,1))
    def test_runtime_cooperative_bounds(self):
        self.assertEqual((R.CHILD_TIMEOUT,R.ROOT_TIMEOUT,R.OUTPUT_BUDGET),(900,1800,128<<20))
        text=(ROOT/'runtime.py').read_text();self.assertIn('time.sleep(0.2)',text);self.assertIn("GOMEMLIMIT='700MiB'",text)
    def test_formatter_primary_sources_pinned(self):
        for name in Q.FORMATTER_PINNED_SOURCES:self.assertIn('Go-primary/'+name,Q.required_inputs())
    def test_ordinary_root_commit_source(self):
        from inspect import getsource
        source=getsource(Q.create_combination);self.assertLess(source.index("R.save('observed-final-tree.json'"),source.index("'commit'"));self.assertLess(source.index("R.save('derived-final-manifest-before-commit.json'"),source.index("'commit'"));self.assertNotIn('commit-tree',source)

if __name__=='__main__':unittest.main()
