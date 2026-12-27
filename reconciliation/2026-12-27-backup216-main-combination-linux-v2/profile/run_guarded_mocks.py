"""All local checks are stdlib-only; audit rejects every real process creation."""
import ast, copy, hashlib, importlib.util, json, os
from pathlib import Path
import platform, shutil, sys, tempfile, unittest
from unittest import mock
P=Path(__file__).resolve().parent
runs=P/'guarded-mock-runs';runs.mkdir(exist_ok=True)
i=1
while (runs/('%03d'%i)).exists():i+=1
OUT=runs/('%03d'%i);OUT.mkdir()
for name in ('qualify.py','runtime.py','native_controls.py','request.json','selection.json','workflow.yml'):
    (OUT/name).write_bytes((P/name).read_bytes())
attempts=[]
def audit(event,args):
    if event=='subprocess.Popen' or event.startswith(('os.exec','os.spawn','os.posix_spawn')) or event in {'os.fork','os.forkpty','os.system','pty.spawn'}:
        attempts.append(event);raise RuntimeError('real process forbidden: '+event)
sys.addaudithook(audit)
spec=importlib.util.spec_from_file_location('combo_under_test',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
S=json.loads((P/'selection.json').read_text());required=set(S['selected_tests'])|set(S['required_subtests'])
def events():
    out=[{'Action':'start','Package':q.PACKAGE}]
    def visit(n):
        out.append({'Action':'run','Package':q.PACKAGE,'Test':n})
        for c in S['required_subtests']:
            if c.rsplit('/',1)[0]==n:visit(c)
        out.append({'Action':'pass','Package':q.PACKAGE,'Test':n})
    for n in S['selected_tests']:visit(n)
    out.append({'Action':'pass','Package':q.PACKAGE})
    return out

def validate(ev,code=0,stderr=0):return q.validate_events('\n'.join(json.dumps(x) for x in ev),required,code,stderr)

def buildinfo(race=False):
    settings={'GOOS':'linux','GOARCH':'amd64','CGO_ENABLED':'1','vcs':'git','vcs.revision':'a'*40,'vcs.modified':'false'}
    if race:settings['-race']='true'
    return 'fixture.test: go1.26.12\n\tpath\t'+q.PACKAGE+'\n\tmod\tgithub.com/djshellshoxxx/circula\t(devel)\n'+''.join('\tbuild\t'+k+'='+v+'\n' for k,v in settings.items())

class ComboContracts(unittest.TestCase):
    def test_full_maps_payloads_and_original_main_preimages(self):
        main,union,delta,newer=q.maps();self.assertEqual(len(newer),28)
        for e in delta:
            self.assertEqual(q.blob((P/'payloads'/e['path']).read_bytes()),e['candidate']['sha'])
            if e['main']:self.assertEqual(q.blob((P/'preimages'/e['path']).read_bytes()),e['main']['sha'])
        self.assertEqual(len(set(main)-{e['path'] for e in delta}-{q.TRACE}),2695)
        self.assertEqual({n:union[n] for n in newer},newer)
    def test_readiness_all_four_roots_no_subtests(self):
        text=(P/'main-inputs/cmd/circula/ops_readiness_test.go').read_text()
        self.assertEqual(q.re.findall(r'^func (Test\w+)\(t \*testing\.T\)',text,q.re.M),S['current_main_readiness_roots'])
        self.assertNotIn('.Run(',text);self.assertEqual(len(required),62)
    def test_PREPARED_rejects_before_any_child(self):
        request=q.load('request.json')
        with self.assertRaisesRegex(RuntimeError,'PREPARED_NOT_OPEN'):q.admission_contract(request,{})
    def test_open_request_exact_contract_positive_and_corruptions(self):
        request=q.load('request.json');request.update(status='OPEN',launch_authorized=True,independent_review_sha256='b'*64)
        hashes={'request.json':'f'*64,**request['pins']}
        q.admission_contract(request,hashes)
        for field,value in [('main','f'*40),('main_tree','f'*40),('pretrace_tree','f'*40),('final_tree_policy','PREPIN'),('final_tree','f'*40),('generated_trace_sha256','f'*64),('prefix','elsewhere'),('selected_tests',[]),('required_subtests',[]),('actual_go_required','wrong'),('payload_paths',[])]:
            bad=dict(request);bad[field]=value
            with self.subTest(field=field),self.assertRaises(RuntimeError):q.admission_contract(bad,hashes)
        bad=dict(hashes);bad['qualify.py']='0'*64
        with self.assertRaises(RuntimeError):q.admission_contract(request,bad)
    def test_events_exact_positive_both_modes(self):
        for _ in (False,True):self.assertEqual(set(validate(events())['PASS_ids']),required)
    def test_events_negative_controls(self):
        original=events()
        controls=[]
        controls.append(original[1:]);controls.append(original[:-1]);controls.append(original+[original[-1]])
        controls.append(original[:1]+[dict(original[1],Test='Unknown')]+original[2:])
        for action in ('fail','skip','unknown'):
            v=copy.deepcopy(original);next(e for e in v if e.get('Test') and e['Action']=='pass')['Action']=action;controls.append(v)
        v=copy.deepcopy(original);v.insert(2,dict(v[1]));controls.append(v)
        v=copy.deepcopy(original);v[-1]['Package']='wrong';controls.append(v)
        for marker in ('panic:','fatal error:','WARNING: DATA RACE','last intact archive did not survive retention'):
            v=copy.deepcopy(original);v.insert(1,{'Action':'output','Package':q.PACKAGE,'Output':marker});controls.append(v)
        for idx,v in enumerate(controls):
            with self.subTest(control=idx),self.assertRaises(RuntimeError):validate(v)
        for code,stderr in ((1,0),(0,1)):
            with self.assertRaises(RuntimeError):validate(original,code,stderr)
    def test_buildinfo_positive_and_strict_negative_controls(self):
        for race in (False,True):q.validate_buildinfo(buildinfo(race),'a'*40,race)
        for old,new in [('go1.26.12','go1.26.11'),('GOOS=linux','GOOS=windows'),('GOARCH=amd64','GOARCH=arm64'),('CGO_ENABLED=1','CGO_ENABLED=0'),('vcs=git','vcs=none'),('vcs.revision='+'a'*40,'vcs.revision='+'b'*40),('vcs.modified=false','vcs.modified=true')]:
            with self.subTest(setting=old),self.assertRaises(RuntimeError):q.validate_buildinfo(buildinfo().replace(old,new),'a'*40,False)
        with self.assertRaises(RuntimeError):q.validate_buildinfo(buildinfo(True),'a'*40,False)
        with self.assertRaises(RuntimeError):q.validate_buildinfo(buildinfo(),'a'*40,True)
        for suffix in ('\tbuild\t-race=garbage\n','\tbuild\tGOOS=linux\n'):
            with self.assertRaises(RuntimeError):q.validate_buildinfo(buildinfo()+suffix,'a'*40,False)
        for old,new in [('\tpath\t'+q.PACKAGE,'\tpath\twrong'),('\tmod\tgithub.com/djshellshoxxx/circula','\tmod\twrong')]:
            with self.assertRaises(RuntimeError):q.validate_buildinfo(buildinfo().replace(old,new),'a'*40,False)
    def test_initialize_normal_config_explicit_module_git_and_reuse_gate(self):
        with tempfile.TemporaryDirectory(dir=OUT) as td,mock.patch.dict(os.environ,{'RUNNER_TEMP':td,'GIT_CONFIG_GLOBAL':'/do-not-use','GIT_CONFIG_NOSYSTEM':'1'}),mock.patch.object(q.R.signal,'signal'),mock.patch.object(q.R.platform,'machine',return_value='x86_64'):
            q.initialize()
            for k in ('GIT_CONFIG_GLOBAL','GIT_CONFIG_NOSYSTEM'):self.assertNotIn(k,q.R.ENV)
            for k in ('GIT_DIR','GIT_WORK_TREE','GIT_INDEX_FILE','GOMOD'):self.assertTrue(q.R.ENV[k])
            self.assertIn('-buildvcs=true',q.R.ENV['GOFLAGS'])
            (q.R.OUT/'receipts.json').write_text('[]')
            with self.assertRaisesRegex(RuntimeError,'existing attempt'):q.initialize()
    def test_existing_workflow_output_rejected(self):
        with tempfile.TemporaryDirectory(dir=OUT) as td:
            with self.assertRaisesRegex(RuntimeError,'already exists'):q.workflow_admission(P,Path(td),P/'workflow.yml')
    def test_driver_never_calls_old_main_or_execute(self):
        tree=ast.parse((P/'qualify.py').read_text())
        calls=[n.func.attr for n in ast.walk(tree) if isinstance(n,ast.Call) and isinstance(n.func,ast.Attribute) and isinstance(n.func.value,ast.Name) and n.func.value.id=='R']
        self.assertNotIn('main',calls);self.assertNotIn('execute',calls)
        self.assertEqual(hashlib.sha256((P/'runtime.py').read_bytes()).hexdigest(),'3b240ab6a7ffdbfb14f07f30382b6fc5116e0d72c1901833bb1818e853527349')
    def test_source_gate_rejects_head_tree_status_parent_drift(self):
        source={'f':{'mode':'100644','type':'blob','sha':q.blob(b'fixture')}}
        with tempfile.TemporaryDirectory(dir=OUT) as td:
            q.R.SOURCE=Path(td);(q.R.SOURCE/'f').write_bytes(b'fixture')
            def git(*a):
                return {('rev-parse','--abbrev-ref','HEAD'):'HEAD',('rev-parse','HEAD'):'a',('rev-parse','HEAD^{tree}'):'t',('write-tree',):'t',('status','--porcelain=v1','--untracked-files=all'):'',('show','-s','--format=%P','HEAD'):'p'}[a]
            with mock.patch.object(q,'git',side_effect=git),mock.patch.object(q,'leafmap',return_value=source):q.source_binding('a','t',source,'p')
            for badhead,badtree,badparent in [('b','t','p'),('a','u','p'),('a','t','x')]:
                with mock.patch.object(q,'git',side_effect=git),mock.patch.object(q,'leafmap',return_value=source),self.assertRaises(RuntimeError):q.source_binding(badhead,badtree,source,badparent)
            (q.R.SOURCE/'f').write_bytes(b'changed')
            with mock.patch.object(q,'git',side_effect=git),mock.patch.object(q,'leafmap',return_value=source),self.assertRaises(RuntimeError):q.source_binding('a','t',source,'p')
    def test_final_integrity_captures_failed_source_change(self):
        with tempfile.TemporaryDirectory(dir=OUT) as td:
            q.R.OUT=Path(td);q.R.SOURCE=Path(td);(q.R.SOURCE/'f').write_bytes(b'changed')
            q.R.SNAPSHOT={'source':{'f':{'sha256':q.sha(b'old'),'git_mode':'100644'}}}
            q.final_integrity();self.assertEqual(json.loads((q.R.OUT/'final-integrity.json').read_text())['source']['mismatches'],['f'])

    def test_bad_review_and_pin_subset_rejected(self):
        request=q.load('request.json');request.update(status='OPEN',launch_authorized=True,independent_review_sha256='b'*64)
        hashes=dict(request['pins'])
        for value in ('','wrong','A'*64,True):
            bad=dict(request);bad['independent_review_sha256']=value
            with self.assertRaises(RuntimeError):q.admission_contract(bad,hashes)
        bad=dict(request);bad['pins']={}
        with self.assertRaises(RuntimeError):q.admission_contract(bad,{})
    def test_unknown_RAW_and_blocked_outputs_cannot_be_reused(self):
        for name in ('00.stdout','00.stderr','workflow-blocked.json','unexpected'):
            with tempfile.TemporaryDirectory(dir=OUT) as td:
                folder=Path(td);(folder/name).write_text('preserve')
                self.assertFalse(q.evidence_output_reusable(folder))
                with mock.patch.dict(os.environ,{'RUNNER_TEMP':td}):
                    expected=folder/q.EVIDENCE;expected.mkdir();(expected/name).write_text('preserve')
                    with self.assertRaisesRegex(RuntimeError,'existing attempt'):q.execute()
                    self.assertEqual((expected/name).read_text(),'preserve')
                    self.assertFalse((expected/'result.json').exists())
    def test_fresh_initialization_failure_gets_zero_command_receipt(self):
        with tempfile.TemporaryDirectory(dir=OUT) as td,mock.patch.dict(os.environ,{'RUNNER_TEMP':td}),mock.patch.object(q,'initialize',side_effect=RuntimeError('fresh init failure')),mock.patch.object(q.R,'RECEIPTS',[]),mock.patch.object(q.R,'SNAPSHOT',{}):
            with self.assertRaisesRegex(RuntimeError,'fresh init'):q.execute()
            evidence=Path(td)/q.EVIDENCE;result=json.loads((evidence/'result.json').read_text())
            self.assertEqual(result['commands'],0);self.assertEqual(result['actual_test_run_events'],[])
            self.assertTrue((evidence/'final-integrity.json').is_file())
    def test_accounting_malformed_and_nonobject_runtime_RAW(self):
        with tempfile.TemporaryDirectory(dir=OUT) as td,mock.patch.object(q.R,'OUT',Path(td)),mock.patch.object(q.R,'RECEIPTS',[{'command':['go','tool','test2json'],'exit':1,'stdout':{'file':'raw'}}]):
            (Path(td)/'raw').write_bytes(b'null\n[]\n42\n{broken\n\xff\n')
            self.assertEqual(q.execution_accounting()['malformed_runtime_lines'],5)
            (Path(td)/'raw').unlink();self.assertEqual(q.execution_accounting()['malformed_runtime_lines'],1)
    def test_event_nonobject_rejected(self):
        for value in ('null','[]','42'):
            with self.assertRaises(RuntimeError):q.validate_events(value,required,0,0)
    def test_full_go_list_active_union_and_foreign_path_controls(self):
        _,union,delta,_=q.maps();excluded={'lock_windows.go','lock_other.go','fileident_link_windows.go','fileident_link_unknown.go','zz_probe_windows_controls_test.go','zz_singlelink_windows_test.go','zz_retention_windows_links_test.go','zz_singlelink_unknown_test.go'}
        names=[Path(e['path']).name for e in delta if e['path'].endswith('.go') and Path(e['path']).name not in excluded]
        with mock.patch.object(q.R,'validate_go_list'),mock.patch.object(q.R,'SOURCE',Path('/private/source')):
            target={'GoFiles':[n for n in names if not n.endswith('_test.go')]+['backup_status.go'],'TestGoFiles':[n for n in names if n.endswith('_test.go')]+['ops_readiness_test.go'],'Module':{'Path':'github.com/djshellshoxxx/circula','Main':True,'GoMod':'/private/source/go.mod'}}
            q.validate_go_list(target,union,delta)
            for field,value in [('GoFiles',['foreign.go']),('TestGoFiles',[]),('Module',{})]:
                bad=dict(target);bad[field]=value
                with self.assertRaises(RuntimeError):q.validate_go_list(bad,union,delta)

    def test_full_combination_reuses_exact_TRACE_checks_once_and_fixed_tree_before_commit(self):
        main,union,delta,newer=q.maps();calls=[];trees=iter([q.PRETRACE,q.FINAL_TREE])
        def metadata(mapping):return {n:{'bytes':1,'sha256':'a'*64,'git_blob':e['sha'],'git_mode':e['mode']} for n,e in mapping.items()}
        with tempfile.TemporaryDirectory(dir=OUT) as td,mock.patch.object(q.R,'SOURCE',Path(td)),mock.patch.object(q.R,'OUT',Path(td)/'evidence'),mock.patch.object(q.R,'SNAPSHOT',{}):
            q.R.OUT.mkdir();(q.R.SOURCE/q.TRACE).parent.mkdir(parents=True);(q.R.SOURCE/q.TRACE).write_bytes(b'main trace')
            for e in delta:
                if e['main']:
                    dst=q.R.SOURCE/e['path'];dst.parent.mkdir(parents=True,exist_ok=True);dst.write_bytes((P/'preimages'/e['path']).read_bytes())
            def git(*args):
                calls.append(('git',args))
                if args[0]=='status':return '\n'.join(sorted([(' M ' if e['main'] else '?? ')+e['path'] for e in delta],key=lambda x:x[3:]))
                if args[:2]==('diff','--cached'):return '\n'.join(sorted([('M\t' if e['main'] else 'A\t')+e['path'] for e in delta],key=lambda x:x[2:]))
                if args[0]=='diff':return q.TRACE
                if args[0]=='write-tree':return next(trees)
                if args[0]=='rev-parse':return 'c'*40
                return ''
            def run(*args):
                calls.append(('run',args))
                if '-check' not in args:(q.R.SOURCE/q.TRACE).write_bytes(b'generated trace with explicit MAIN')
                return ''
            def leafmap(tree):
                if tree==q.PRETRACE:return union
                final=dict(union);final[q.TRACE]=dict(union[q.TRACE],sha=q.blob((q.R.SOURCE/q.TRACE).read_bytes()));return final
            with mock.patch.object(q,'git',side_effect=git),mock.patch.object(q.R,'run',side_effect=run),mock.patch.object(q,'manifest',side_effect=metadata),mock.patch.object(q,'leafmap',side_effect=leafmap),mock.patch.object(q,'source_binding',side_effect=lambda h,t,f,parent:metadata(f)):
                head,tree,final=q.create_combination(main,union,delta,newer)
            generators=[args for kind,args in calls if kind=='run'];self.assertEqual(len(generators),1)
            self.assertIn('-check',generators[0])
            self.assertTrue(all(args[args.index('-head')+1]==q.MAIN for args in generators))
            self.assertEqual(len(final),2729);self.assertEqual(head,'c'*40);self.assertEqual(tree,q.FINAL_TREE)
            self.assertEqual({n:v for n,v in final.items() if n!=q.TRACE},{n:v for n,v in union.items() if n!=q.TRACE})
            observed=json.loads((q.R.OUT/'observed-final-tree.json').read_text());self.assertEqual(observed['unchanged_nontrace'],2728)
            self.assertEqual((q.R.OUT/'generated/TRACEABILITY.md').read_bytes(),(q.R.SOURCE/q.TRACE).read_bytes())
            commit_index=next(i for i,(kind,args) in enumerate(calls) if kind=='git' and 'commit' in args)
            self.assertLess(next(i for i,(kind,args) in enumerate(calls) if kind=='run' and '-check' in args),commit_index)
            # A failed read-only freshness check must preserve a complete2729 direct-hash expectation,
            # including all18 additions; absent synthetic fixture files are explicit errors.
            for e in delta:
                path=q.R.SOURCE/e['path']
                if e['main']:path.write_bytes((P/'preimages'/e['path']).read_bytes())
                else:path.unlink()
            trees=iter([q.PRETRACE]);q.R.SNAPSHOT={'source':metadata(main)}
            with mock.patch.object(q,'git',side_effect=git),mock.patch.object(q.R,'run',side_effect=RuntimeError('synthetic freshness failure')),mock.patch.object(q,'manifest',side_effect=metadata),mock.patch.object(q,'leafmap',return_value=union):
                with self.assertRaisesRegex(RuntimeError,'synthetic freshness failure'):q.create_combination(main,union,delta,newer)
            self.assertEqual(set(q.R.SNAPSHOT['source']),set(union));self.assertEqual(q.R.SNAPSHOT['source'][q.TRACE]['sha256'],q.TRACE_SHA256)
            q.final_integrity();integrity=json.loads((q.R.OUT/'final-integrity.json').read_text())['source']
            self.assertEqual(set(integrity['actual']),set(union))
            self.assertTrue(all(e['path'] in integrity['actual'] for e in delta if not e['main']))
            # A different observed index tree must fail before ordinary candidate commit.
            for e in delta:
                path=q.R.SOURCE/e['path']
                if e['main']:path.write_bytes((P/'preimages'/e['path']).read_bytes())
                else:path.unlink()
            trees=iter([q.PRETRACE,'f'*40]);q.R.SNAPSHOT={'source':metadata(main)}
            commits_before=sum(kind=='git' and 'commit' in args for kind,args in calls)
            with mock.patch.object(q,'git',side_effect=git),mock.patch.object(q.R,'run',side_effect=run),mock.patch.object(q,'manifest',side_effect=metadata),mock.patch.object(q,'leafmap',side_effect=leafmap):
                with self.assertRaisesRegex(RuntimeError,'exact native V1 final tree'):q.create_combination(main,union,delta,newer)
            self.assertEqual(sum(kind=='git' and 'commit' in args for kind,args in calls),commits_before)

    def test_package_cwd_keeps_explicit_root_environment_and_restores_after_success(self):
        with tempfile.TemporaryDirectory(dir=OUT) as td:
            root=Path(td).resolve();package=root/'cmd/circula';package.mkdir(parents=True)
            env={'GOMOD':str(root/'go.mod'),'GIT_DIR':str(root/'.git'),'GIT_WORK_TREE':str(root),'GIT_INDEX_FILE':str(root/'.git/index'),'GOFLAGS':'-buildvcs=true -mod=readonly -p=2'}
            with mock.patch.object(q.R,'SOURCE',root),mock.patch.object(q.R,'ENV',dict(env)):
                def run(*args):
                    self.assertEqual(q.R.SOURCE,package);self.assertEqual(q.R.ENV,env);return 'actual list placeholder'
                with mock.patch.object(q.R,'run',side_effect=run):self.assertEqual(q.run_in_package('fixture.test','-test.list','^Test'),'actual list placeholder')
                self.assertEqual(q.R.SOURCE,root);self.assertEqual(q.R.ENV,env)
    def test_package_cwd_finally_restores_root_on_failure_and_signal(self):
        with tempfile.TemporaryDirectory(dir=OUT) as td:
            root=Path(td).resolve();(root/'cmd/circula').mkdir(parents=True);env={'GOMOD':str(root/'go.mod'),'GIT_DIR':str(root/'.git'),'GIT_WORK_TREE':str(root),'GIT_INDEX_FILE':str(root/'.git/index')}
            for exc in (RuntimeError('target failure'),KeyboardInterrupt('synthetic interrupt')):
                with mock.patch.object(q.R,'SOURCE',root),mock.patch.object(q.R,'ENV',dict(env)),mock.patch.object(q.R,'run',side_effect=exc):
                    with self.assertRaises(type(exc)):q.run_in_package('go','tool','test2json')
                    self.assertEqual(q.R.SOURCE,root);self.assertEqual(q.R.ENV,env)
    def test_package_helper_rejects_missing_package_before_child(self):
        with tempfile.TemporaryDirectory(dir=OUT) as td,mock.patch.object(q.R,'SOURCE',Path(td)),mock.patch.object(q.R,'run') as run:
            with self.assertRaisesRegex(RuntimeError,'package working directory'):q.run_in_package('fixture')
            run.assert_not_called()
    def test_list_runtime_package_calls_and_compile_metadata_remain_root(self):
        tree=ast.parse((P/'qualify.py').read_text());main=next(n for n in tree.body if isinstance(n,ast.FunctionDef) and n.name=='main')
        calls=[n for n in ast.walk(main) if isinstance(n,ast.Call)]
        package_calls=[n for n in calls if isinstance(n.func,ast.Name) and n.func.id=='run_in_package']
        self.assertEqual(len(package_calls),2)
        self.assertTrue(any(isinstance(c.args[0],ast.Constant) and c.args[0].value=='go' for c in package_calls))
        self.assertTrue(any(isinstance(c.args[0],ast.Call) for c in package_calls))
        text=(P/'qualify.py').read_text();self.assertIn("buildinfo=R.run('go','version','-m'",text);self.assertIn("R.run('go','test','-c'",text)
    def test_TRACE_exact_reuse_provenance_and_no_generator_writes(self):
        raw=(P/'generated-TRACEABILITY.md').read_bytes();proof=q.load('trace-reuse-proof.json')
        self.assertEqual(len(raw),332920);self.assertEqual(q.sha(raw),q.TRACE_SHA256);self.assertEqual(q.blob(raw),q.TRACE_BLOB)
        self.assertEqual(proof['tree'],q.FINAL_TREE);self.assertEqual(proof['generator_write_commands'],1)
        tree=ast.parse((P/'qualify.py').read_text());create=next(n for n in tree.body if isinstance(n,ast.FunctionDef) and n.name=='create_combination')
        go_runs=[n for n in ast.walk(create) if isinstance(n,ast.Call) and isinstance(n.func,ast.Attribute) and n.func.attr=='run' and len(n.args)>2 and isinstance(n.args[0],ast.Constant) and n.args[0].value=='go']
        self.assertEqual(len(go_runs),1);self.assertTrue(any(isinstance(a,ast.Constant) and a.value=='-check' for a in go_runs[0].args))
    def test_workflow_depth_one_and_namespace_and_cwd_source_proof(self):
        w=(P/'workflow.yml').read_text();self.assertIn('fetch-depth: 1',w);self.assertNotIn('fetch-depth: 0',w);self.assertIn(q.PREFIX,w);self.assertIn(q.WORKFLOW,w);self.assertNotIn('v2-v2',w)
        self.assertIn('cmd.Dir = a.Package.Dir',(P/'cwd-proof/go-test-primary.go').read_text())
        text=(P/'cwd-proof/upgrade_test.go').read_text();self.assertIn('"..", "..", "internal", "store", "migrations", "0001_init.sql"',text)
        main,_,_,_=q.maps();self.assertEqual(q.blob(text.encode()),main['cmd/circula/upgrade_test.go']['sha'])

# Preserve and reuse unchanged helper tests except obsolete profile admission tests.
old=P/'writer-tests'
text=(old/'test_controller.py').read_text().replace("ROOT / 'qualify.py'","ROOT / 'runtime.py'")
ns={'__file__':str(P/'runtime_contract_tests.py'),'__name__':'runtime_contract_tests'}
exec(compile(text,str(old/'test_controller.py'),'exec'),ns)
suite=unittest.defaultTestLoader.loadTestsFromTestCase(ComboContracts)
for name in unittest.defaultTestLoader.getTestCaseNames(ns['ControllerTests']):
    if name not in ('test_low_capacity_workflow_admission_stops_before_sdk','test_prepared_request_stops_before_capacity_child'):
        suite.addTest(ns['ControllerTests'](name))
ns2={'__file__':str(P/'native_control_contract_tests.py'),'__name__':'native_control_contract_tests'}
exec(compile((old/'test_native_controls.py').read_text(),str(old/'test_native_controls.py'),'exec'),ns2)
suite.addTests(unittest.defaultTestLoader.loadTestsFromTestCase(ns2['NativeControlTests']))
with mock.patch.object(platform,'platform',return_value='guarded synthetic host'):
    result=unittest.TextTestRunner(verbosity=2).run(suite)
report={'status':'PASS' if result.wasSuccessful() and not attempts else 'FAIL','tests':result.testsRun,'failures':len(result.failures),'errors':len(result.errors),'skips':len(result.skipped),'actual_process_attempts':attempts,'Go_Node_SDK_browser_wrapper_executed':False,'runtime_reused_exclusions':'obsolete old-profile admissions only; new independent combination admissions tested'}
(OUT/'checks.json').write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({'run':str(OUT),'report':report},indent=2))
raise SystemExit(0 if report['status']=='PASS' else 1)
