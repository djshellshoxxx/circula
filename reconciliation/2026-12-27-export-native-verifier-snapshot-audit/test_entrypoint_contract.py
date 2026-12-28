"""Source-AST entrypoint contract checks, not native evidence or runner execution."""
import ast,hashlib,json,os,sys,unittest
from pathlib import Path
sys.path.insert(0,str(Path(__file__).parent/'snapshot/native-review'))
import guard

ROOT=Path(__file__).resolve().parent
BASE=(ROOT/'snapshot/native-review/run_review.py').read_bytes()
CANDIDATE=(ROOT/'repair/run_review.py').read_bytes()
VERIFIER=(ROOT/'snapshot/native-review/verify_native.py').read_bytes()
PASS='PASS_PASSIVE_ORIGINAL_EXPORT_MEMORY_MAC_RACE'
OLD='PASS_PASSIVE_ORIGINAL_MAC711_SELECTED_NORMAL_RACE'

def consumer(raw):
    module=ast.parse(raw)
    main=next(n for n in module.body if isinstance(n,ast.FunctionDef) and n.name=='main')
    returns=[n for n in ast.walk(main) if isinstance(n,ast.Return)]
    if len(returns)!=1:raise ValueError('single main return required')
    value=returns[0].value
    if not isinstance(value,ast.IfExp) or ast.dump(value.body)!=ast.dump(ast.Constant(0)) or ast.dump(value.orelse)!=ast.dump(ast.Constant(1)):
        raise ValueError('exact zero-on-success, one-on-failure branch')
    c=value.test
    if not isinstance(c,ast.Compare) or len(c.ops)!=1 or not isinstance(c.ops[0],ast.Eq) or len(c.comparators)!=1:
        raise ValueError('exact equality only')
    if ast.dump(c.left)!=ast.dump(ast.Subscript(value=ast.Name(id='report',ctx=ast.Load()),slice=ast.Constant('status'),ctx=ast.Load())):
        raise ValueError('exact report status lookup')
    if not isinstance(c.comparators[0],ast.Constant) or type(c.comparators[0].value) is not str:
        raise ValueError('literal success label')
    return c.comparators[0].value

def producer(raw):
    module=ast.parse(raw)
    cls=next(n for n in module.body if isinstance(n,ast.ClassDef) and n.name=='Verifier')
    method=next(n for n in cls.body if isinstance(n,ast.FunctionDef) and n.name=='verify')
    returns=[n for n in ast.walk(method) if isinstance(n,ast.Return)]
    if len(returns)!=1:raise ValueError('single verify return')
    call=returns[0].value
    if not isinstance(call,ast.Call) or not isinstance(call.func,ast.Name) or call.func.id!='dict':
        raise ValueError('explicit report constructor')
    status=next(k.value for k in call.keywords if k.arg=='status')
    if not isinstance(status,ast.IfExp) or not isinstance(status.body,ast.Constant) or type(status.body.value) is not str:
        raise ValueError('literal positive status')
    if not isinstance(status.orelse,ast.Constant) or status.orelse.value!='NOT_QUALIFIED_PARTIAL_OR_FAILED':
        raise ValueError('explicit negative status')
    return status.body.value

class EntryContract(unittest.TestCase):
    def test_producer_label(self):
        self.assertEqual(producer(VERIFIER),PASS)
    def test_consumer_matches_current_producer(self):
        self.assertEqual(consumer(Path(sys.argv[1]).read_bytes()),producer(VERIFIER))
    def test_candidate_only_replaces_one_status_literal(self):
        self.assertEqual(BASE.count(OLD.encode()),1)
        self.assertEqual(CANDIDATE,BASE.replace(OLD.encode(),PASS.encode()))
        self.assertEqual(CANDIDATE.replace(PASS.encode(),OLD.encode()),BASE)
        before=ast.parse(BASE);after=ast.parse(CANDIDATE)
        for node in ast.walk(before):
            if isinstance(node,ast.Constant) and node.value==OLD:node.value=PASS
        self.assertEqual(ast.dump(before),ast.dump(after))
    def test_candidate_rejects_other_result_labels(self):
        accepted=consumer(CANDIDATE)
        for status in (OLD,'NOT_QUALIFIED_PARTIAL_OR_FAILED','NOT_QUALIFIED_ENTRYPOINT_ERROR','NOT_QUALIFIED_FORBIDDEN_ACTION','PASS',None,False,0):
            self.assertNotEqual(status,accepted)
    def test_status_comparison_requires_equality(self):
        for raw in (CANDIDATE.replace(b"report['status']==",b"report['status']!="),CANDIDATE.replace(b"return 0 if",b"return 1 if"),CANDIDATE.replace(b"report['status']",b"report['other']")):
            with self.assertRaises(ValueError):consumer(raw)
    def test_prepared_binding_still_unbound(self):
        c=json.loads((ROOT/'snapshot/native-review/frozen-contract.json').read_bytes())
        self.assertTrue(c['qualification_requires_authoritative_bindings'])
        for key in ('target_original_run','target_original_job','target_launch_head','target_OPEN_request_sha256','independent_prelaunch_review_sha256'):
            self.assertIsNone(c[key])
        r=c['prepared_request'];self.assertEqual(r['status'],'PREPARED_NOT_OPEN');self.assertIs(r['launch_authorized'],False);self.assertIsNone(r['independent_review_sha256'])
        self.assertEqual(len(c['pins']),124)
    def test_guard_and_no_imported_controller(self):
        self.assertEqual(guard.denied,[])
        self.assertTrue(sys.dont_write_bytecode)
        self.assertFalse(any(n in sys.modules for n in ('runtime','qualify_macos','native_controls','formatter_fixture','macho_buildinfo')))

if __name__=='__main__':
    selected=Path(sys.argv[1]);attempt=Path(sys.argv[2])
    attempt.mkdir(exist_ok=False)
    for name,path in {'test_entrypoint_contract.py':Path(__file__),'selected-run-review.py':selected,'verify_native.py':ROOT/'snapshot/native-review/verify_native.py','guard.py':ROOT/'snapshot/native-review/guard.py'}.items():
        (attempt/name).write_bytes(path.read_bytes())
    import contextlib
    with (attempt/'stdout.raw').open('x') as out,(attempt/'stderr.raw').open('x') as err,contextlib.redirect_stdout(out),contextlib.redirect_stderr(err):
        result=unittest.TextTestRunner(stream=err,verbosity=2).run(unittest.defaultTestLoader.loadTestsFromTestCase(EntryContract))
    report=dict(status='PASS' if result.wasSuccessful() and not guard.denied else 'FAIL',methods=result.testsRun,errors=len(result.errors),failures=len(result.failures),skips=len(result.skipped),forbidden_actions=guard.denied,source_AST_contract_only=True,review_entrypoint_executed=False,native_evidence_verified=False,native_artifact_created=False,inputs={p.name:hashlib.sha256(p.read_bytes()).hexdigest() for p in attempt.glob('*.py')})
    (attempt/'report.json').write_text(json.dumps(report,indent=2,sort_keys=True)+'\n')
    print(json.dumps({k:v for k,v in report.items() if k!='inputs'}))
    raise SystemExit(0 if report['status']=='PASS' else 1)
