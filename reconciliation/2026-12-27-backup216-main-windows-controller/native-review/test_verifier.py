"""Synthetic passive-verifier regressions, never native qualification."""
import copy
import json
import os
from pathlib import Path
import struct
import tempfile
import unittest
import verify_native as V

CONTRACT=json.loads(Path(os.environ['NATIVE_REVIEW_TEST_CONTRACT']).read_bytes())


def original_events():
    values=[{'Action':'start','Package':V.PACKAGE}]
    identities=set(CONTRACT['selected_roots'])-{V.EXCLUDED}|set(CONTRACT['required_subtests'])
    def visit(name):
        values.append({'Action':'run','Package':V.PACKAGE,'Test':name})
        if name==V.SKIP:values.append({'Action':'output','Package':V.PACKAGE,'Test':name,'Output':'file.go:1: symlink privileges vary on Windows\n'})
        for child in sorted(n for n in identities if '/' in n and n.rsplit('/',1)[0]==name):visit(child)
        values.append({'Action':'skip' if name==V.SKIP else 'pass','Package':V.PACKAGE,'Test':name})
    for name in CONTRACT['selected_roots']:
        if name!=V.EXCLUDED:visit(name)
    values.append({'Action':'pass','Package':V.PACKAGE})
    return values


def pe_fixture():
    def length(n):
        output=bytearray()
        while n>=128:output.append((n&127)|128);n>>=7
        output.append(n);return bytes(output)
    version=b'go1.26.12';text=b'path\t'+V.PACKAGE.encode()+b'.test\n'
    framed=b'\xff\x80'*8+text+b'\xfe\x81'*8
    info=b'\xff Go buildinf:'+b'\x08\x02'+b'\0'*16+length(len(version))+version+length(len(framed))+framed
    raw=bytearray(1024);raw[:2]=b'MZ';struct.pack_into('<I',raw,60,128);raw[128:132]=b'PE\0\0'
    struct.pack_into('<HHIIIHH',raw,132,0x8664,1,0,0,0,240,0x22);struct.pack_into('<H',raw,152,0x20b)
    struct.pack_into('<Q',raw,176,0x140000000);struct.pack_into('<IIII',raw,400,len(info),0x2000,512,512)
    struct.pack_into('<I',raw,428,0xc0000040);raw[512:512+len(info)]=info
    return bytes(raw),text.decode()


def api():
    return {'id':V.RUN,'head_sha':V.LAUNCH,'head_branch':'automation/circula-coordinator',
            'repository':{'full_name':'djshellshoxxx/circula'},'path':V.WORKFLOW,'event':'push','status':'completed','conclusion':'success'}


class PassiveVerifier(unittest.TestCase):
    def test_unsafe_artifact_paths_refused(self):
        for name in ('../outside','/absolute','C:\\absolute','a/../../b','a\0b'):
            with self.subTest(name=name),self.assertRaises(ValueError):V.normalized(name)
        self.assertEqual(V.normalized('command-000\\stdout.raw'),'command-000/stdout.raw')

    def test_binary_sentinels_and_bad_pe_never_execute(self):
        raw,text=pe_fixture();self.assertEqual(V.parse_pe(raw),{'GoVersion':'go1.26.12','module_text':text})
        for value in (raw[:60],raw[:700],b'ELF'+raw[3:]):
            with self.assertRaises(ValueError):V.parse_pe(value)
        changed=bytearray(raw);struct.pack_into('<H',changed,132,0x14c)
        with self.assertRaises(ValueError):V.parse_pe(bytes(changed))

    def test_original_event_count_and_malformed_or_diagnostic_negatives(self):
        events=original_events();summary=V.events_summary(events,CONTRACT)
        self.assertEqual((summary['PASS_identities'],summary['terminal_events']),(71,73))
        for value in (False,None,0,''):
            changed=copy.deepcopy(events);changed[0]['Test']=value
            with self.assertRaises(ValueError):V.events_summary(changed,CONTRACT)
        changed=copy.deepcopy(events);changed[1:1]=[{'Action':'output','Package':V.PACKAGE,'Output':s} for s in ('pa','nic:')]
        with self.assertRaises(ValueError):V.events_summary(changed,CONTRACT)
        with self.assertRaises(ValueError):V.events_summary(events[:-1],CONTRACT)

    def test_api_head_binding_and_nonterminal_refusal(self):
        jobs={'jobs':[{'run_id':V.RUN,'head_sha':V.LAUNCH,'conclusion':'success','steps':[]}]}
        with tempfile.TemporaryDirectory(dir=os.environ['NATIVE_REVIEW_TEST_TEMP']) as folder:
            self.assertEqual(V.Verifier(folder,{},api(),jobs).api()['run_id'],V.RUN)
            for field,value in (('head_sha','a'*40),('id',1),('status','queued'),('path','.github/workflows/other.yml')):
                altered=api();altered[field]=value
                with self.assertRaises(ValueError):V.Verifier(folder,{},altered,jobs).api()

    def test_partial_artifact_or_result_declaration_never_qualifies(self):
        with tempfile.TemporaryDirectory(dir=os.environ['NATIVE_REVIEW_TEST_TEMP']) as folder:
            root=Path(folder);(root/'result.json').write_text(json.dumps({'status':'QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_WINDOWS_NORMAL'}))
            report=V.Verifier(root,{},api(),{'jobs':[]}).verify()
            self.assertEqual(report['status'],'NOT_QUALIFIED_PARTIAL_OR_FAILED_EVIDENCE')
            self.assertTrue(any(not c['ok'] for c in report['checks']))

    def test_complete_raw_hash_and_final_capacity_are_independently_checked(self):
        with tempfile.TemporaryDirectory(dir=os.environ['NATIVE_REVIEW_TEST_TEMP']) as folder:
            root=Path(folder);(root/'stdout.raw').write_bytes(b'complete synthetic raw');(root/'stderr.raw').write_bytes(b'')
            receipt={'stdout':{'file':'stdout.raw','bytes':22,'sha256':V.sha(b'complete synthetic raw')},
                     'stderr':{'file':'stderr.raw','bytes':0,'sha256':V.sha(b'')},'job_assigned':True,'job_empty_confirmed':True,
                     'cleanup_errors':[],'spawn_assignment_window':True,'poll_seconds':.2,'admission':{'disk':1<<40,'memory':1<<40},
                     'minima':{'disk':1<<40,'memory':1<<40},'final_capacity':{'disk':1<<40,'memory':1<<40},
                     'seconds':1.0,'ok':True,'exit':0,'error':None,'output_budget':128<<20}
            verifier=V.Verifier(root,{},api(),{})
            verifier.receipt(receipt)
            changed=copy.deepcopy(receipt);changed['final_capacity']['memory']=1
            with self.assertRaises(ValueError):verifier.receipt(changed)
            (root/'stdout.raw').write_bytes(b'truncated')
            with self.assertRaises(ValueError):verifier.receipt(receipt)

