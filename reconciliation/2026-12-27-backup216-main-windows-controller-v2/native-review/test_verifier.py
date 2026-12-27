"""Synthetic data-only regressions; never original native acceptance."""
import copy
import json
import os
from pathlib import Path
import struct
import tempfile
import unittest
import zipfile
import verify_native as V

PRODUCT = json.loads(Path(os.environ['NATIVE_REVIEW_TEST_CONTRACT']).read_bytes())
FROZEN = json.loads(Path(os.environ['NATIVE_REVIEW_FROZEN_CONTRACT']).read_bytes())


def original_events():
    values = [{'Action':'start','Package':V.PACKAGE}]
    identities = set(PRODUCT['selected_roots'])-{V.EXCLUDED}|set(PRODUCT['required_subtests'])
    def visit(name):
        values.append({'Action':'run','Package':V.PACKAGE,'Test':name})
        if name == V.SKIP: values.append({'Action':'output','Package':V.PACKAGE,'Test':name,'Output':'file.go:1: symlink privileges vary on Windows\n'})
        for child in sorted(n for n in identities if '/' in n and n.rsplit('/',1)[0] == name): visit(child)
        values.append({'Action':'skip' if name == V.SKIP else 'pass','Package':V.PACKAGE,'Test':name})
    for name in PRODUCT['selected_roots']:
        if name != V.EXCLUDED: visit(name)
    values.append({'Action':'pass','Package':V.PACKAGE})
    return values


def pe_fixture(text=None):
    def length(number):
        value = bytearray()
        while number >= 128: value.append((number&127)|128); number >>= 7
        value.append(number); return bytes(value)
    version = b'go1.26.12'
    text = (text or 'path\t'+V.PACKAGE+'.test\n').encode()
    framed = b'\xff\x80'*8+text+b'\xfe\x81'*8
    info = b'\xff Go buildinf:'+b'\x08\x02'+b'\0'*16+length(len(version))+version+length(len(framed))+framed
    raw = bytearray(2048); raw[:2] = b'MZ'; struct.pack_into('<I',raw,60,128); raw[128:132] = b'PE\0\0'
    struct.pack_into('<HHIIIHH',raw,132,0x8664,1,0,0,0,240,0x22); struct.pack_into('<H',raw,152,0x20b)
    struct.pack_into('<Q',raw,176,0x140000000); struct.pack_into('<IIII',raw,400,len(info),0x2000,1536,512)
    struct.pack_into('<I',raw,428,0xc0000040); raw[512:512+len(info)] = info
    return bytes(raw), text.decode()


def readiness():
    package = V.READINESS_PACKAGE
    return [{'Action':'start','Package':package},
            {'Action':'run','Package':package,'Test':'TestFormatterReadiness'},
            {'Action':'output','Package':package,'Test':'TestFormatterReadiness','Output':'=== RUN   TestFormatterReadiness\n'},
            {'Action':'pass','Package':package,'Test':'TestFormatterReadiness'},
            {'Action':'output','Package':package,'Output':'PASS\n'},
            {'Action':'pass','Package':package}]


def raw_events(values): return ('\n'.join(json.dumps(v) for v in values)+'\n').encode()


def identity():
    return {'run_id':FROZEN['target_original_run'],'launch_head':FROZEN['target_launch_head'],'job_id':FROZEN['target_original_job'],'artifact_id':9002,'independent_review_sha256':'a'*64,'job_log_sha256':'b'*64,'job_log_bytes':1}


def api():
    i = identity()
    run = {'id':i['run_id'],'head_sha':i['launch_head'],'head_branch':'automation/circula-coordinator','run_attempt':1,'repository':{'full_name':'djshellshoxxx/circula'},'path':V.WORKFLOW,'event':'push','status':'completed','conclusion':'success'}
    job = {'id':i['job_id'],'run_id':i['run_id'],'head_sha':i['launch_head'],'status':'completed','conclusion':'success','labels':['windows-2022'],'steps':[]}
    artifact = {'id':i['artifact_id'],'name':'backup216-main-windows-controller-v2-evidence','workflow_run':{'id':i['run_id'],'head_sha':i['launch_head']}}
    return run, {'total_count':1,'jobs':[job]}, {'total_count':1,'jobs':[]}, {'total_count':1,'artifacts':[artifact]}, {'total_count':1,'artifacts':[]}


def verifier(root):
    request = dict(FROZEN['prepared_request']); request.update(status='OPEN',launch_authorized=True,independent_review_sha256='a'*64)
    return V.Verifier(root,json.dumps(request).encode(),*api(),identity(),FROZEN,root/'original.zip',root/'original.log')


class PassivePreparation(unittest.TestCase):
    def temporary(self): return tempfile.TemporaryDirectory(dir=os.environ['NATIVE_REVIEW_TEST_TEMP'])

    def test_safe_evidence_paths_and_symlink_parent(self):
        for name in ('../outside','/absolute','C:\\absolute','a/../../b','a\0b'):
            with self.subTest(name=name),self.assertRaises(ValueError): V.normalized(name)
        self.assertEqual(V.normalized('command-000\\stdout.raw'),'command-000/stdout.raw')
        with self.temporary() as folder:
            root = Path(folder); (root/'outside').mkdir(); (root/'outside/data').write_bytes(b'x'); (root/'alias').symlink_to(root/'outside',target_is_directory=True)
            with self.assertRaises(ValueError): verifier(root).read('alias/data')

    def test_windows_formatter_paths_preserve_spaces_and_reject_alias_text(self):
        self.assertEqual(V.windows_path('C:\\private cache\\test2json.exe').name,'test2json.exe')
        for value in (' C:\\cache\\test2json.exe','C:\\cache\\test2json.exe\n','"C:\\cache\\test2json.exe"','\\\\server\\cache\\test2json.exe','C:\\cache\\..\\test2json.exe','relative.exe'):
            with self.subTest(value=value),self.assertRaises(ValueError): V.windows_path(value)

    def test_passive_pe_and_bad_architecture_never_load(self):
        raw, text = pe_fixture(); self.assertEqual(V.parse_pe(raw),{'GoVersion':'go1.26.12','module_text':text})
        for value in (raw[:60],raw[:700],b'ELF'+raw[3:]):
            with self.assertRaises(ValueError): V.parse_pe(value)
        altered = bytearray(raw); struct.pack_into('<H',altered,132,0x14c)
        with self.assertRaises(ValueError): V.parse_pe(bytes(altered))

    def test_formatter_complete_metadata_no_replacements_or_cgo_race(self):
        text = 'path\tcmd/test2json\nbuild\tGOOS=windows\nbuild\tGOARCH=amd64\nbuild\tCGO_ENABLED=0\n'
        raw, _ = pe_fixture(text); records = V.formatter_records(V.parse_pe(raw)['module_text']); self.assertEqual(records['settings']['CGO_ENABLED'],'0')
        for value in (text+'dep\tfake\n',text+'build\t-race=true\n',text+'build\tGOOS=windows\n',text.replace('CGO_ENABLED=0','CGO_ENABLED=1'),text.replace('cmd/test2json','another/package')):
            with self.assertRaises(ValueError): V.formatter_records(value)

    def test_exact_product_71_pass_73_terminal(self):
        summary = V.events_summary(original_events(),PRODUCT)
        self.assertEqual((summary['PASS_roots'],summary['PASS_subtests'],summary['PASS_identities'],summary['terminal_events']),(34,37,71,73))

    def test_product_events_reject_diagnostics_malformed_skips_and_readiness(self):
        values = original_events()
        for value in (False,None,0,''):
            altered = copy.deepcopy(values); altered[0]['Test'] = value
            with self.assertRaises(ValueError): V.events_summary(altered,PRODUCT)
        altered = copy.deepcopy(values); altered[1:1] = [{'Action':'output','Package':V.PACKAGE,'Output':v} for v in ('pa','nic:')]
        with self.assertRaises(ValueError): V.events_summary(altered,PRODUCT)
        with self.assertRaises(ValueError): V.events_summary(values[:-1],PRODUCT)
        with self.assertRaises(ValueError): V.events_summary(readiness()+values,PRODUCT)
        altered = copy.deepcopy(values)
        for item in altered:
            if 'Output' in item: item['Output'] = item['Output'].replace('symlink privileges vary on Windows','different reason')
        with self.assertRaises(ValueError): V.events_summary(altered,PRODUCT)

    def test_readiness_is_only_fixture_and_zero_product(self):
        summary = V.readiness_events(raw_events(readiness())); self.assertEqual(summary['product_tests'],0); self.assertEqual(summary['fixture_test_PASS'],1)
        for changed in (readiness()[:-1], readiness()+[{'Action':'pass','Package':V.READINESS_PACKAGE}], original_events()):
            with self.assertRaises(ValueError): V.readiness_events(raw_events(changed))

    def test_readiness_bounded_and_diagnostic_split_refused(self):
        with self.assertRaises(ValueError): V.readiness_events(b'x'*16385)
        with self.assertRaises(ValueError): V.readiness_events(raw_events([readiness()[0]]*17))
        altered = readiness(); altered[2]['Output'] = 'pa'; altered.insert(3,dict(altered[2],Output='nic:'))
        with self.assertRaises(ValueError): V.readiness_events(raw_events(altered))

    def test_terminal_api_original_identity_full_pages(self):
        with self.temporary() as folder:
            current = verifier(Path(folder)); self.assertEqual(current.api()['run_id'],FROZEN['target_original_run'])
            for field,value in (('status','queued'),('head_sha','f'*40),('run_attempt',2),('id',1)):
                current = verifier(Path(folder)); current.api_run[field] = value
                with self.assertRaises(ValueError): current.api()
            current = verifier(Path(folder)); current.jobs_page2['jobs'] = [current.jobs['jobs'][0]]
            with self.assertRaises(ValueError): current.api()
            current = verifier(Path(folder)); current.artifacts_page2['artifacts'] = [current.artifacts['artifacts'][0]]
            with self.assertRaises(ValueError): current.api()

    def test_result_declaration_without_originals_never_qualifies(self):
        with self.temporary() as folder:
            root = Path(folder); (root/'result.json').write_text(json.dumps({'status':'QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_WINDOWS_NORMAL'}))
            report = verifier(root).verify()
            self.assertEqual(report['status'],'NOT_QUALIFIED_PARTIAL_OR_FAILED_EVIDENCE')
            self.assertTrue(any(not c['ok'] for c in report['checks']))

    def test_unchanged_exact_freeze_and_seven_fixed_files(self):
        self.assertEqual(len(FROZEN['pins']),85)
        self.assertEqual(FROZEN['controller_sha256'],'2722d816a8cab1c0571e86230bc6ce620cc96f4310d2884800977d90a6fd4cda')
        self.assertEqual(len(V.SDK_PATHS),7)
        self.assertNotIn('pkg/tool/windows_amd64/test2json.exe',V.SDK_PATHS)
        self.assertEqual(len(V.FORMATTER_PINS),5)

    def test_partial_accounting_preserves_literal_runtime_and_excludes_fixture(self):
        with self.temporary() as folder:
            root = Path(folder); product = original_events(); fixture = readiness()
            (root/'p.raw').write_bytes(raw_events(product)); (root/'f.raw').write_bytes(raw_events(fixture))
            argv = ['C:\\retained\\test2json.exe','-t','-p',V.PACKAGE,'C:\\product.test.exe']
            rows = [{'argv':['C:\\sdk\\go.exe','test','-c'],'exit':0}, {'argv':['C:\\retained\\test2json.exe','-t','-p',V.READINESS_PACKAGE,'python'],'stdout':{'file':'f.raw'},'exit':0}, {'argv':argv,'stdout':{'file':'p.raw'},'exit':0}]
            (root/'receipts.json').write_text(json.dumps(rows)); facts = verifier(root).partial_accounting()
            self.assertEqual(len(facts['readiness_commands_attempted']),1); self.assertEqual(facts['product_runtime_commands_attempted'][0]['literal_argv'],argv)
            self.assertEqual(len(facts['original_test_PASS_events']),71); self.assertNotIn('TestFormatterReadiness',facts['original_test_PASS_events'])

    def test_complete_raw_and_final_capacity_checks(self):
        with self.temporary() as folder:
            root = Path(folder); raw = b'complete synthetic raw'; (root/'stdout.raw').write_bytes(raw); (root/'stderr.raw').write_bytes(b'')
            receipt = {'stdout':{'file':'stdout.raw','bytes':len(raw),'sha256':V.sha(raw)},'stderr':{'file':'stderr.raw','bytes':0,'sha256':V.sha(b'')},'job_assigned':True,'job_empty_confirmed':True,'cleanup_errors':[],'spawn_assignment_window':True,'poll_seconds':.2,'admission':{'disk':1<<40,'memory':1<<40},'minima':{'disk':1<<40,'memory':1<<40},'final_capacity':{'disk':1<<40,'memory':1<<40},'seconds':1.0,'ok':True,'exit':0,'error':None,'output_budget':128<<20}
            current = verifier(root); current.receipt(receipt)
            altered = copy.deepcopy(receipt); altered['final_capacity']['memory'] = 1
            with self.assertRaises(ValueError): current.receipt(altered)
            (root/'stdout.raw').write_bytes(b'truncated')
            with self.assertRaises(ValueError): current.receipt(receipt)

    def test_tree_reconstruction_and_collision(self):
        self.assertEqual(V.tree_id({}),'4b825dc642cb6eb9a060e54bf8d69288fbee4904')
        entry = {'mode':'100644','sha':'a'*40}
        with self.assertRaises((ValueError,AttributeError)): V.tree_id({'x':entry,'x/y':entry})

    def test_zip_crc_or_manifest_declarations_cannot_substitute_original_bytes(self):
        with self.temporary() as folder:
            root = Path(folder); current = verifier(root); current.api()
            (root/'original.zip').write_bytes(b'not zip')
            current.artifact.update(size_in_bytes=7,digest='sha256:'+V.sha(b'not zip'))
            with self.assertRaises(zipfile.BadZipFile): current.transport()
            (root/'evidence-manifest.json').write_text(json.dumps({'missing':{'bytes':0,'sha256':V.sha(b'')}}))
            with self.assertRaises(ValueError): current.manifest()

    def test_actual_formatter_evidence_shape_and_mutation_rejections(self):
        with self.temporary() as folder:
            root = Path(folder); current = verifier(root)
            sdk = V.PureWindowsPath('C:/SDK'); origin = V.PureWindowsPath('C:/out/cache/build hash/test2json.exe'); retained = V.PureWindowsPath('C:/out/retained-formatter/test2json.exe')
            current.sdkroot = sdk; current.source_root = V.PureWindowsPath('C:/repo/source'); current.qenv = {'GOCACHE':'C:\\out\\cache'}
            def save(name, value):
                path = root/name; path.parent.mkdir(parents=True,exist_ok=True); path.write_text(json.dumps(value))
            sources = {}
            for index,name in enumerate(V.FORMATTER_PINS):
                raw = ('synthetic observed SDK source %d\n'%index).encode()
                for prefix in ('formatter-sdk-source','inputs/Go-primary'):
                    path = root/prefix/name; path.parent.mkdir(parents=True,exist_ok=True); path.write_bytes(raw)
                sources[str(sdk/name)] = {'bytes':len(raw),'sha256':V.sha(raw)}
            text = 'path\tcmd/test2json\nbuild\tGOOS=windows\nbuild\tGOARCH=amd64\nbuild\tCGO_ENABLED=0\n'
            raw, _ = pe_fixture(text); observed = {'bytes':len(raw),'sha256':V.sha(raw)}
            path = root/'retained-formatter/test2json.exe'; path.parent.mkdir(); path.write_bytes(raw)
            records = V.formatter_records(text)
            binding = {'retained_copy':str(retained),'original_resolved_path':str(origin),'SDK_GOROOT':str(sdk),'product_tests':0,'discovery_command':['go','tool','-n','test2json'],'SDK_go_sha256':'a'*64,'source_files':sources,'original_and_copy':observed,'buildinfo':records['settings'],'passive_PE':V.parse_pe(raw)}
            save('formatter-binding.json',binding); save('formatter-source-before.json',sources); save('sdk-before.json',{'files':{str(sdk/'bin/go.exe'):'a'*64}})
            expected = dict(sources); expected[str(origin)] = observed; expected[str(retained)] = observed
            integrity = {'formatter':{'actual':{name:dict(value,regular_nonreparse=True) for name,value in expected.items()},'mismatches':[]}}
            save('final-integrity.json',integrity)
            rows = []
            for number,stdout in enumerate([str(origin)]*3+[str(retained)+': go1.26.12\n'+text]):
                filename = 'receipt-%d.raw'%number; (root/filename).write_text(stdout)
                rows.append({'command':['C:\\SDK\\bin\\go.exe']+(['tool','-n','test2json'] if number < 3 else ['version','-m',str(retained)]),'stdout':{'file':filename}})
            current.rows = rows
            self.assertEqual(current.formatter()['discoveries'],3)
            changed = copy.deepcopy(integrity); changed['formatter']['actual'][str(origin)]['regular_nonreparse'] = False; save('final-integrity.json',changed)
            with self.assertRaises(ValueError): current.formatter()
            save('final-integrity.json',integrity)
            (root/'receipt-2.raw').write_text('C:\\out\\cache\\other\\test2json.exe')
            with self.assertRaises(ValueError): current.formatter()
            (root/'receipt-2.raw').write_text(str(origin))
            (root/'formatter-sdk-source'/V.FORMATTER_PINS[0]).write_bytes(b'changed source')
            with self.assertRaises(ValueError): current.formatter()

    def test_literal_product_runtime_shape_fifteen_go_commands_and_readiness_exclusion(self):
        with self.temporary() as folder:
            root = Path(folder); current = verifier(root)
            source = V.PureWindowsPath('C:/repo/source'); sdk = V.PureWindowsPath('C:/SDK'); target = V.PureWindowsPath('C:/out/qualified-normal.test.exe'); formatter = V.PureWindowsPath('C:/out/retained-formatter/test2json.exe')
            current.source_root = source; current.sdkroot = sdk; current.target = target; current.formatter_copy = formatter; current.readiness_row = {}
            roots = PRODUCT['selected_roots']; pattern = '^('+'|'.join(roots)+')$'
            argv = [str(formatter),'-t','-p',V.PACKAGE,str(target),'-test.v=test2json','-test.count=1','-test.parallel=2','-test.timeout=14m','-test.run',pattern]
            raw = raw_events(original_events()); (root/'product.raw').write_bytes(raw); (root/'empty.raw').write_bytes(b'')
            runtime = {'command':argv,'cwd':str(source/'cmd/circula'),'stdout':{'file':'product.raw','bytes':len(raw),'sha256':V.sha(raw)},'stderr':{'file':'empty.raw','bytes':0,'sha256':V.sha(b'')},'job_assigned':True,'job_empty_confirmed':True,'cleanup_errors':[],'spawn_assignment_window':True,'poll_seconds':.2,'admission':{'disk':1<<40,'memory':1<<40},'minima':{'disk':1<<40,'memory':1<<40},'final_capacity':{'disk':1<<40,'memory':1<<40},'seconds':1.0,'ok':True,'exit':0,'error':None,'output_budget':128<<20}
            commands = [['version'],['version'],['env','-json'],['env','-json']]+[['tool','-n','test2json']]*3+[['version','-m',str(target)],['version','-m',str(formatter)],['run','./scripts/traceability','-head',V.MAIN,'-check','-o','docs/TRACEABILITY.md'],['mod','download'],['mod','verify'],['build','-p=1','modernc.org/sqlite'],['list','-json','./cmd/circula'],['test','-c','-o',str(target),'./cmd/circula']]
            rows = [{'command':[str(sdk/'bin/go.exe')]+command,'cwd':str(source)} for command in commands]
            payloads = [n for n in FROZEN['prepared_request']['payload_paths'] if n.endswith('.go')]
            inputroot = source.parent/'tools'/FROZEN['prepared_request']['prefix']
            rows.append({'command':[str(sdk/'bin/gofmt.exe'),'-l']+[str(inputroot/'payloads'/n) for n in payloads],'stdout':{'file':'empty.raw'},'stderr':{'bytes':0}})
            rows.append(runtime); current.rows = rows
            def save(name, value):
                path = root/name; path.parent.mkdir(parents=True,exist_ok=True); path.write_text(json.dumps(value))
            save('inputs/selection.json',{'selected_roots':roots}); save('inputs/admission-contract.json',PRODUCT)
            save('inputs/path-matrix.json',[{'path':n,'base':{'sha':'a'*40},'candidate':{'sha':'b'*40}} for n in payloads])
            events = original_events()
            result = {'actual_test_pass_events':[e['Test'] for e in events if e['Action'] == 'pass' and 'Test' in e],'actual_test_run_events':[e['Test'] for e in events if e['Action'] == 'run'],'actual_test_skip_events':[V.SKIP],'malformed_runtime_lines':0,'native_selected_test_body_started':True,'test_compilations_attempted':[{'command':['go','test','-c','-o',str(target),'./cmd/circula'],'exit':0}],'target_runtime_commands_attempted':[{'command':argv,'classification':['go','tool','test2json'],'exit':0}]}
            save('result.json',result)
            summary = current.runtime(); self.assertEqual(summary['terminal_events'],73); self.assertTrue(summary['readiness_PASS_not_counted'])
            changed = copy.deepcopy(result); changed['target_runtime_commands_attempted'][0]['command'] = ['go','tool','test2json']+argv[1:]; save('result.json',changed)
            with self.assertRaises(ValueError): current.runtime()

    def test_exact_native_manifest_cache_source_gap_requires_both_frozen_hashes(self):
        with self.temporary() as folder:
            root = Path(folder); current = verifier(root); current.contract = copy.deepcopy(FROZEN)
            raw = b'synthetic official SDK cache source\n'
            current.contract['pins']['Go-primary/src/cmd/go/internal/cache/cache.go'] = V.sha(raw)
            for name in ('inputs/Go-primary/src/cmd/go/internal/cache/cache.go','formatter-sdk-source/src/cmd/go/internal/cache/cache.go'):
                path = root/name; path.parent.mkdir(parents=True,exist_ok=True); path.write_bytes(raw)
            (root/'evidence-manifest.json').write_text('{}')
            report = current.manifest(); self.assertFalse(report['native_manifest_complete']); self.assertEqual(len(report['exact_source_derived_omissions_independently_bound']),2)
            (root/'formatter-sdk-source/src/cmd/go/internal/cache/cache.go').write_bytes(b'mutated')
            with self.assertRaises(ValueError): current.manifest()
            (root/'formatter-sdk-source/src/cmd/go/internal/cache/cache.go').write_bytes(raw)
            path = root/'inputs/other/cache/unbound.go'; path.parent.mkdir(parents=True); path.write_bytes(b'extra unbound omission')
            with self.assertRaises(ValueError): current.manifest()

    def test_source_tree_state_cannot_shadow_final_verification_method(self):
        with self.temporary() as folder:
            current = verifier(Path(folder)); current.final_map = {}
            self.assertTrue(callable(current.final))


if __name__ == '__main__': unittest.main()
