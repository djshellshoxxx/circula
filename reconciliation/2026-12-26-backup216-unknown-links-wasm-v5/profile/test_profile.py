"""Guarded source/request/event tests; all children rejected by outer audit guard."""
import copy
import importlib.util
import json
from pathlib import Path
import shutil
import tempfile
import types
import unittest
from unittest import mock
P=Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('slice_controller_under_test',P/'qualify.py')
q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)


def stream(fail=None):
    result=[{'Action':'start','Package':q.PACKAGE}]
    def add(name):
        result.append({'Action':'run','Package':q.PACKAGE,'Test':name})
        for c in q.SUBS:
            if c.rsplit('/',1)[0]==name:add(c)
        if fail and '/' in name:result.append({'Action':'output','Package':q.PACKAGE,'Test':name,'Output':'x_test.go:20: '+fail+'\n'})
        result.append({'Action':'fail' if fail else 'pass','Package':q.PACKAGE,'Test':name})
    for root in ((q.ROOTS[0],) if fail else q.ROOTS):add(root)
    result.append({'Action':'fail' if fail else 'pass','Package':q.PACKAGE})
    return result


def encode(e):return '\n'.join(json.dumps(x) for x in e)+'\n'


class Profile(unittest.TestCase):
    def test_exact_source_extraction_and_prepared_request(self):
        q.validate_sources(P);q.validate_request(P,P/'workflow.yml',opened=False)
        proof=json.loads((P/'extraction-proof.json').read_text())
        self.assertEqual(proof['zero_file']['boundary']['start_line_1based'],472)
        self.assertEqual(proof['zero_file']['boundary']['end_line_1based_inclusive'],494)
        self.assertEqual(len(q.ROOTS)+len(q.SUBS),7)
    def test_prepared_stops_before_runtime_capacity(self):
        with mock.patch.object(q,'load_runtime',side_effect=AssertionError('no runtime')):
            with self.assertRaisesRegex(RuntimeError,'PREPARED_NOT_OPEN'):q.workflow_admission(P,P/'unused',P/'workflow.yml')
    def test_open_requires_review_and_exact_hashes(self):
        with tempfile.TemporaryDirectory(dir=P) as td:
            d=Path(td)
            for name in json.loads((P/'request.json').read_text())['required_inputs']:
                (d/name).parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(P/name,d/name)
            req=json.loads((P/'request.json').read_text());req.update(status='OPEN',launch_authorized=True,independent_review_sha256='0'*64)
            (d/'request.json').write_text(json.dumps(req))
            with self.assertRaises(FileNotFoundError):q.validate_request(d,d/'workflow.yml')
            (d/'prelaunch-review.json').write_text('{}\n');req['independent_review_sha256']=q.digest(d/'prelaunch-review.json');(d/'request.json').write_text(json.dumps(req))
            q.validate_request(d,d/'workflow.yml')
            (d/'module/fileident_link_unknown.go').write_text('altered')
            with self.assertRaisesRegex(RuntimeError,'SHA256 mismatch'):q.validate_request(d,d/'workflow.yml')
    def test_mutated_body_boundary_full_file_inventory_rejected(self):
        for target in ('module/zero_file_slice.go','module/zz_singlelink_unknown_test.go','source-inputs/backupcrypt.go'):
            with self.subTest(target=target),tempfile.TemporaryDirectory(dir=P) as td:
                d=Path(td)
                for name in ('module','source-inputs','reference'):shutil.copytree(P/name,d/name)
                shutil.copyfile(P/'extraction-proof.json',d/'extraction-proof.json')
                with (d/target).open('ab') as s:s.write(b'\n')
                with self.assertRaises(RuntimeError):q.validate_sources(d)
    def test_positive_exact_seven_pass_identities(self):
        self.assertEqual(len(q.validate_events(encode(stream()))),8)
    def test_each_missing_duplicate_skip_fail_extra_unknown_late_event_rejected(self):
        base=stream()
        cases=[base[:-1],base+[base[-1]],base[:2]+[base[1]]+base[2:],base[1:],[]]
        for action in ('skip','fail','build-fail','unknown'):
            e=copy.deepcopy(base);e[3]['Action']=action;cases.append(e)
        for changes in ({'Package':'other'}, {'Test':'TestInjected'}, {'Output':'panic: bad','Action':'output'}):
            e=copy.deepcopy(base);e[3].update(changes);cases.append(e)
        e=copy.deepcopy(base);e[2],e[3]=e[3],e[2];cases.append(e)
        for events in cases:
            with self.subTest(events=events), self.assertRaises((RuntimeError,ValueError)):q.validate_events(encode(events))
    def test_strict_json_duplicate_nonfinite_malformed(self):
        for raw in ('{"Action":"start","Action":"run"}','{"x":NaN}','not json','[]'):
            with self.subTest(raw=raw),self.assertRaises((RuntimeError,ValueError,TypeError)):q.validate_events(raw)
    def test_original_specific_fail_messages_and_ids(self):
        for msg in ('path predicate admitted overwrite without a supported link-count check','open-file predicate admitted overwrite without a supported link-count check','nil-file predicate admitted overwrite'):
            self.assertEqual(len(q.validate_events(encode(stream(msg)),(q.ROOTS[0],),q.SUBS,msg)),5)
            wrong=stream(msg);wrong[3]['Output']='x_test.go:20: unrelated assertion\n'
            with self.assertRaises(RuntimeError):q.validate_events(encode(wrong),(q.ROOTS[0],),q.SUBS,msg)
    def test_clean_exit1_is_only_expected_failure(self):
        base={'exit':1,'error':None,'reason':None,'group_empty_confirmed':True,'cleanup_errors':[],'stderr':{'bytes':0},'stdout':{'file':'raw'},'ok':False}
        with tempfile.TemporaryDirectory(dir=P) as td:
            d=Path(td);(d/'raw').write_text('raw')
            def controller(record):
                obj=types.SimpleNamespace(RECEIPTS=[],OUT=d)
                def run(*args):obj.RECEIPTS.append(record);raise RuntimeError('run rejected')
                obj.run=run;return obj
            old=q.R
            try:
                q.R=controller(copy.deepcopy(base));self.assertEqual(q.expected_failure(('go','test')),'raw')
                for key,value in (('exit',0),('exit',2),('exit',-15),('error','oops'),('reason','deadline_abort'),('group_empty_confirmed',False),('cleanup_errors',['EPERM']),('stderr',{'bytes':1}),('ok',True)):
                    r=copy.deepcopy(base);r[key]=value;q.R=controller(r)
                    with self.subTest(key=key,value=value),self.assertRaises(RuntimeError):q.expected_failure(('go','test'))
            finally:q.R=old
    def test_ordinary_git_config_locations_preserved_without_suppression(self):
        env={'PATH':'/synthetic/path','HOME':'/synthetic/home','LANG':'C','XDG_CONFIG_HOME':'/synthetic/xdg','GIT_CONFIG_GLOBAL':'/synthetic/global','GIT_CONFIG_SYSTEM':'/synthetic/system','GIT_CONFIG_NOSYSTEM':'1','SECRET_UNRELATED':'never copy'}
        with mock.patch.dict(q.os.environ,env,clear=True):
            kept=q.host_environment()
            self.assertEqual(set(kept),{'PATH','HOME','LANG','XDG_CONFIG_HOME','GIT_CONFIG_GLOBAL','GIT_CONFIG_SYSTEM'})
            self.assertEqual(kept['GIT_CONFIG_GLOBAL'],env['GIT_CONFIG_GLOBAL'])
            self.assertEqual(kept['GIT_CONFIG_SYSTEM'],env['GIT_CONFIG_SYSTEM'])
            self.assertNotIn('GIT_CONFIG_NOSYSTEM',kept)
            old=q.R
            try:
                with mock.patch.object(q.signal,'signal'):
                    runtime=q.configure_runtime(P/'mock-only-output')
                self.assertEqual(runtime.ENV['GIT_CONFIG_GLOBAL'],env['GIT_CONFIG_GLOBAL'])
                self.assertEqual(runtime.ENV['GIT_CONFIG_SYSTEM'],env['GIT_CONFIG_SYSTEM'])
                self.assertNotIn('GIT_CONFIG_NOSYSTEM',runtime.ENV)
                self.assertIn('-buildvcs=true',runtime.ENV['GOFLAGS'])
            finally:q.R=old
        with mock.patch.dict(q.os.environ,{'PATH':'/synthetic/path','HOME':'/synthetic/home'},clear=True):
            self.assertNotIn('GIT_CONFIG_GLOBAL',q.host_environment())
            self.assertNotIn('GIT_CONFIG_SYSTEM',q.host_environment())
        fixture=(P/'run_private_git_fixture.py').read_text()
        self.assertIn('env=q.host_environment()',fixture)
        self.assertNotIn('GIT_CONFIG_NOSYSTEM',fixture)
        self.assertNotIn('/dev/null',fixture)
    def test_exact_go_license_archived_and_sdk_boundary_failclosed(self):
        reference=P/'reference/Go-LICENSE'
        self.assertIn('reference/Go-LICENSE',q.REQUIRED_INPUTS)
        self.assertEqual(q.digest(reference),'911f8f5782931320f5b8d1160a76365b83aea6447ee6c04fa6d5591467db9dad')
        with tempfile.TemporaryDirectory(dir=P) as td:
            sdk=Path(td)
            (sdk/'LICENSE').write_bytes(reference.read_bytes())
            self.assertEqual(q.validate_sdk_license(sdk),q.digest(reference))
            with (sdk/'LICENSE').open('ab') as stream:stream.write(b'changed')
            with self.assertRaisesRegex(RuntimeError,'SDK LICENSE differs'):q.validate_sdk_license(sdk)
            (sdk/'LICENSE').unlink()
            with self.assertRaisesRegex(RuntimeError,'SDK LICENSE must be regular'):q.validate_sdk_license(sdk)
    def test_runtime_buildinfo_strict_required_settings_and_independent_revision(self):
        revision='a'*40
        wanted={'GOOS':'js','GOARCH':'wasm','CGO_ENABLED':'0','vcs':'git','vcs.revision':revision,'vcs.modified':'false'}
        payload={'go_version':'go1.26.12','gomaxprocs':1,'settings':[{'Key':k,'Value':v} for k,v in wanted.items()]}
        self.assertEqual(q.validate_buildinfo_payload(payload,revision)['settings'],wanted)
        for key in wanted:
            for mode in ('missing','duplicate','wrong'):
                bad=copy.deepcopy(payload)
                index=next(i for i,x in enumerate(bad['settings']) if x['Key']==key)
                if mode=='missing':bad['settings'].pop(index)
                elif mode=='duplicate':bad['settings'].append(copy.deepcopy(bad['settings'][index]))
                else:bad['settings'][index]['Value']='WRONG'
                with self.subTest(key=key,mode=mode),self.assertRaises(RuntimeError):q.validate_buildinfo_payload(bad,revision)
        for change in ({'go_version':'go1.26.11'},{'settings':{}},{'extra':True}):
            bad=copy.deepcopy(payload);bad.update(change)
            with self.assertRaises(RuntimeError):q.validate_buildinfo_payload(bad,revision)
        with self.assertRaises(RuntimeError):q.validate_buildinfo_payload(payload,'b'*40)
        for rev in ('',None,'a'*39,'A'*40):
            with self.assertRaises(RuntimeError):q.validate_buildinfo_payload(payload,rev)
    def test_runtime_buildinfo_exact_marker_context_and_cardinality(self):
        revision='a'*40
        settings={'GOOS':'js','GOARCH':'wasm','CGO_ENABLED':'0','vcs':'git','vcs.revision':revision,'vcs.modified':'false'}
        payload={'go_version':'go1.26.12','gomaxprocs':1,'settings':[{'Key':k,'Value':v} for k,v in settings.items()]}
        event={'Package':q.PACKAGE,'Action':'output','Test':q.ROOTS[-1],'Output':'    zz_qualification_buildinfo_test.go:60: QUALIFICATION_BUILDINFO_JSON '+json.dumps(payload)+'\n'}
        raw=json.dumps(event)+'\n'
        self.assertEqual(q.validate_buildinfo_marker(raw,revision)['settings'],settings)
        for bad in ('',raw+raw,json.dumps(dict(event,Test=q.ROOTS[0])),json.dumps(dict(event,Action='pass')),json.dumps(dict(event,Package='other')),json.dumps(dict(event,Output='QUALIFICATION_BUILDINFO_JSON '+json.dumps(payload)))):
            with self.assertRaises(RuntimeError):q.validate_buildinfo_marker(bad,revision)
        duplicate_event=dict(event,Output=event['Output'].replace('{"go_version":','{"go_version":"go1.26.12","go_version":',1))
        duplicate_json=json.dumps(duplicate_event)+'\n'
        self.assertNotEqual(duplicate_json,raw)
        with self.assertRaises((RuntimeError,ValueError)):q.validate_buildinfo_marker(duplicate_json,revision)
    def test_runtime_buildinfo_requires_observed_integer_singlethread(self):
        revision='a'*40
        settings={'GOOS':'js','GOARCH':'wasm','CGO_ENABLED':'0','vcs':'git','vcs.revision':revision,'vcs.modified':'false'}
        payload={'go_version':'go1.26.12','gomaxprocs':1,'settings':[{'Key':k,'Value':v} for k,v in settings.items()]}
        self.assertEqual(q.validate_buildinfo_payload(payload,revision)['gomaxprocs'],1)
        for value in (0,2,-1,True,1.0,'1',None):
            bad=copy.deepcopy(payload);bad['gomaxprocs']=value
            with self.subTest(value=value),self.assertRaises(RuntimeError):q.validate_buildinfo_payload(bad,revision)
        bad=copy.deepcopy(payload);bad.pop('gomaxprocs')
        with self.assertRaises(RuntimeError):q.validate_buildinfo_payload(bad,revision)
    def test_qualification_witness_reads_only_own_revision_variable(self):
        source=(P/'module/zz_qualification_buildinfo_test.go').read_text()
        self.assertEqual(source.count('os.Getenv('),1)
        self.assertIn('os.Getenv("QUALIFICATION_EXPECTED_REVISION")',source)
        self.assertIn('debug.ReadBuildInfo()',source)
        self.assertIn('runtime.GOMAXPROCS(0)',source)
        self.assertIn('targetGOMAXPROCS != 1',source)
        self.assertIn('duplicate embedded build setting',source)
        self.assertIn('QUALIFICATION_BUILDINFO_JSON ',source)
        controller=(P/'qualify.py').read_text()
        self.assertNotIn("r.run('go','version','-m'",controller)
        self.assertIn("r.ENV['QUALIFICATION_EXPECTED_REVISION'] = binding['synthetic_module_head']",controller)
        self.assertIn("('compile','link','asm','cgo')",controller)
        self.assertIn("discovery = R.run('go','tool','-n','test2json')",controller)
        self.assertIn("witness_command = (str(formatter),'-p'",controller)
    def test_runtime_and_native_fixtures_verbatim(self):
        parent=P.parent.parent
        self.assertEqual((P/'runtime.py').read_bytes(),(parent/'circula-backup216-unknown-links-linux-20261226/profile/qualify.py').read_bytes())
        self.assertEqual((P/'native_controls.py').read_bytes(),(parent/'circula-backup216-unknown-links-linux-20261226/profile/native_controls.py').read_bytes())
