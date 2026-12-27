"""Independent run of frozen writer mocks, no profile writes or real children."""
import ast
import contextlib
import hashlib
import importlib.util
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock

R = Path(__file__).resolve().parent
P = R/'profile'
sys.dont_write_bytecode = True
attempts = []
def audit(event, args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event)
        raise RuntimeError('independent review forbids child: ' + event)
sys.addaudithook(audit)
before = {str(p.relative_to(P)):hashlib.sha256(p.read_bytes()).hexdigest() for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
for name in ('test_profile','test_runtime','test_native_controls'):
    spec=importlib.util.spec_from_file_location(name,P/(name+'.py'))
    m=importlib.util.module_from_spec(spec);sys.modules[name]=m;spec.loader.exec_module(m)
suite=unittest.defaultTestLoader.loadTestsFromNames(['test_profile','test_native_controls'])
runner_ast = ast.parse((P/'run_guarded_mocks.py').read_text())
runtime_names = next(ast.literal_eval(n.value) for n in runner_ast.body if isinstance(n,ast.Assign) and any(isinstance(t,ast.Name) and t.id=='runtime_names' for t in n.targets))
for name in runtime_names:
    suite.addTest(sys.modules['test_runtime'].ControllerTests(name))
original_tempdir = tempfile.TemporaryDirectory
def root_tempdir(*args, **kwargs):
    kwargs['dir'] = R
    return original_tempdir(*args, **kwargs)
with (R/'review-guarded-suite-001.stdout.raw').open('x') as out, (R/'review-guarded-suite-001.stderr.raw').open('x') as err:
    with mock.patch.object(tempfile,'TemporaryDirectory',side_effect=root_tempdir), contextlib.redirect_stdout(out):
        result=unittest.TextTestRunner(stream=err,verbosity=2).run(suite)
after = {str(p.relative_to(P)):hashlib.sha256(p.read_bytes()).hexdigest() for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
report={'scope':'independent frozen stdlib mocks, temporary directories redirected to review-owned root',
        'tests':result.testsRun,'failures':len(result.failures),'errors':len(result.errors),'skips':len(result.skipped),
        'real_child_attempts':attempts,'profile_unchanged':before==after,'runtime_methods':runtime_names,
        'target_executed':False,'static_input_count':len(before),
        'passed':result.wasSuccessful() and not attempts and before==after}
with (R/'review-guarded-suite-001.json').open('x') as out:
    json.dump(report,out,indent=2);out.write('\n')
print(json.dumps(report))
raise SystemExit(0 if report['passed'] else 1)
