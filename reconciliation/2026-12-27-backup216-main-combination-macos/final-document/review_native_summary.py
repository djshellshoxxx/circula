"""Passively reconcile summary claims with original bytes and completed reviews."""
import guard
import contextlib
import hashlib
import json
import re
import sys
import unittest
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
CAPTURE = ROOT / 'original-native-capture'
NATIVE = CAPTURE / 'original-native'

def sha(raw):
    return hashlib.sha256(raw).hexdigest()

def load(name):
    return json.loads(SNAPSHOTS[name])

class SummaryReview(unittest.TestCase):
    def test_original_identity_and_review_binding(self):
        self.assertEqual(E['original'], load('identity.json'))
        self.assertEqual(E['original']['run_id'], 52120568543)
        self.assertEqual(E['original']['job_id'], 161164240625)
        self.assertEqual(E['original']['artifact_id'], 17981502358)
        self.assertEqual(E['original']['launch_head'], '04bb6b7c53bfd95ab5a45faa6a5db2dd3e698e95')
        primary = load('primary-report.json')
        self.assertEqual(primary['status'], 'PASS_PASSIVE_ORIGINAL_MAC711_SELECTED_NORMAL_RACE')
        self.assertEqual(len(primary['checks']), E['native_review']['gates'])
        self.assertEqual(len(primary['checks']), 14)
        self.assertTrue(all(item['ok'] for item in primary['checks']))
        self.assertEqual(sha(SNAPSHOTS['primary-report.json']), E['native_review']['report_sha256'])
        self.assertEqual(load('supplemental-report.json')['primary_report_sha256'], E['native_review']['report_sha256'])
        self.assertFalse(primary['native_code_executed_by_verifier'])
        self.assertEqual(primary['forbidden_actions'], [])
        self.assertEqual(load('supplemental-report.json')['forbidden_actions'], [])
        self.assertEqual(sha((CAPTURE/'original-job.log').read_bytes()), E['original']['job_log_sha256'])
        self.assertEqual((CAPTURE/'original-job.log').stat().st_size, E['original']['job_log_bytes'])

    def test_archive_bytes_crc_and_extraction(self):
        archive = CAPTURE / 'original-original.zip'
        self.assertEqual(archive.stat().st_size, E['archive']['archive_bytes'])
        self.assertEqual(sha(archive.read_bytes()), E['archive']['sha256'])
        with zipfile.ZipFile(archive) as z:
            infos = z.infolist()
            names = [i.filename for i in infos]
            self.assertEqual(len(infos), E['archive']['unique_CRC_members'])
            self.assertEqual(len(names), len(set(names)))
            self.assertIsNone(z.testzip())
            self.assertEqual(set(names), {str(p.relative_to(NATIVE)) for p in NATIVE.rglob('*') if p.is_file()})
            for name in names:
                self.assertEqual(z.read(name), (NATIVE/name).read_bytes(), name)
        self.assertEqual(E['native_manifest']['nonself_files'], 4160)

    def test_host_and_binary_claims(self):
        env = load('environment.json')
        self.assertEqual(E['environment']['Python'], env['host']['python'])
        for key, index in [('uname_system',0), ('uname_release',2), ('uname_machine',4)]:
            self.assertEqual(E['environment'][key], env['host']['uname'][index])
        for key in ['GOOS','GOARCH','CGO_ENABLED']:
            self.assertEqual(E['environment'][key], env['qualification'][key])
        supplemental = load('supplemental-report.json')
        self.assertEqual([E['environment']['macOS'], E['environment']['macOS_build']], supplemental['host']['original_log_OS'][1:])
        self.assertEqual(E['environment']['image_version'], supplemental['host']['original_log_image'][1].split(': ',1)[1])
        for mode in ['normal', 'race']:
            binary = load(mode+'-binary.json')
            self.assertEqual(E['binaries'][mode], {k: binary[k] for k in E['binaries'][mode]})
            raw = (NATIVE/binary['retained_executable']).read_bytes()
            self.assertEqual(len(raw), binary['bytes'])
            self.assertEqual(sha(raw), binary['sha256'])
            self.assertEqual(raw[:4], b'\xcf\xfa\xed\xfe')
            self.assertEqual(binary['buildinfo']['CGO_ENABLED'], '1')
            self.assertEqual(binary['passive_MachO']['GoVersion'], E['environment']['Go'])
        binding = load('formatter-binding.json')
        self.assertEqual(E['formatter']['source_files'], len(binding['source_files']))
        self.assertEqual({k:E['formatter'][k] for k in ['bytes','sha256','executable']}, binding['original_and_copy'])
        self.assertEqual(sha((NATIVE/'retained-formatter/test2json').read_bytes()), E['formatter']['sha256'])

    def test_event_outcomes_and_selected_scope(self):
        sets = []
        for mode, rawname in [('normal','69.stdout'),('race','94.stdout')]:
            self.assertEqual(E['modes'][mode], load(mode+'-summary.json'))
            events = [json.loads(line) for line in (NATIVE/rawname).read_bytes().splitlines()]
            self.assertEqual(len(events), E[mode+'_events'])
            passes = [e['Test'] for e in events if e['Action']=='pass' and 'Test' in e]
            runs = [e['Test'] for e in events if e['Action']=='run' and 'Test' in e]
            self.assertEqual(len(passes), 62)
            self.assertEqual(len(passes), len(set(passes)))
            self.assertEqual(set(passes), set(runs))
            self.assertEqual(sum('/' not in n for n in passes), 31)
            self.assertEqual(sum('/' in n for n in passes), 31)
            self.assertEqual(sum(e['Action']=='pass' and 'Test' not in e for e in events), 1)
            self.assertFalse(any(e['Action'] in ['skip','fail'] for e in events))
            sets.append(set(passes))
        self.assertEqual(sets[0], sets[1])
        self.assertEqual(E['unique_testsub_ids_across_modes'], len(sets[0]|sets[1]))
        self.assertEqual(E['formatter_readiness'], load('formatter-readiness.json'))
        result = load('result.json')
        self.assertEqual(E['product_compilations'], len(result['test_compilations_attempted']))
        self.assertEqual(E['product_runtime_commands'], len(result['target_runtime_commands_attempted']))
        self.assertFalse(result['full_suite'])
        self.assertFalse(result['runner_local_commit_published'])
        self.assertFalse(E['candidate']['published'])
        self.assertTrue(E['candidate']['runner_local_only'])
        self.assertEqual(E['candidate']['head'], result['candidate_head'])
        self.assertEqual(E['candidate']['tree'], result['candidate_tree'])

    def test_receipt_and_capacity_accounting(self):
        receipts = load('receipts.json')
        summary = E['receipts']
        self.assertEqual(len(receipts), summary['count'])
        self.assertEqual(sum(r['control'] is None and r['exit']==0 for r in receipts), summary['ordinary_exit0'])
        self.assertEqual([{k:r[k] for k in ['control','exit','accepted_expected_control']} for r in receipts if r['control']], summary['controls'])
        self.assertEqual(sum(len(r['cleanup_journal']) for r in receipts), summary['cleanup_entries'])
        self.assertEqual(sum(r['group_empty_confirmed'] for r in receipts), summary['group_empty_confirmed'])
        self.assertEqual(sum(len(r['cleanup_errors']) for r in receipts), summary['OS_cleanup_errors'])
        self.assertEqual(sum(j['result']=='skip_sigkill_group_demonstrably_absent' for r in receipts for j in r['cleanup_journal']), summary['skipKILL_proven_absence'])
        raw = [NATIVE/r[stream]['file'] for r in receipts for stream in ['stdout','stderr']]
        self.assertEqual(len(raw), summary['RAW_files'])
        self.assertEqual(sum(p.stat().st_size for p in raw), summary['RAW_bytes'])
        self.assertEqual(sum((NATIVE/r['stderr']['file']).stat().st_size for r in receipts), summary['stderr_bytes'])
        observation_raw = list((NATIVE/'observations').glob('*.raw'))
        self.assertEqual(len(observation_raw), E['capacity']['RAW_files'])
        self.assertEqual(sum(p.stat().st_size for p in observation_raw), E['capacity']['RAW_bytes'])
        supplemental = load('supplemental-report.json')
        self.assertEqual(E['capacity']['minimum'], supplemental['observations']['minimum'])
        self.assertEqual(E['capacity']['observations'], supplemental['observations']['children'])
        self.assertEqual(E['capacity']['controller_seconds'], load('result.json')['seconds'])
        self.assertEqual(E['phase_count'], supplemental['phases'])
        self.assertEqual(E['final_group_counts'], supplemental['final_group_counts'])
        self.assertEqual(E['final_group_counts'], {k:len(v.get('actual', {})) for k,v in load('final-integrity.json').items()})
        self.assertTrue(all(not v['mismatches'] for v in load('final-integrity.json').values()))

    def test_limit_language(self):
        text = '\n'.join(E['limits'])
        for phrase in ['not fullsuite', 'not independently rehashed', 'not reservation', 'escaping descendants uncontained', 'share implementation', 'not hostile-runner attestation', 'Global source/integration owner ACTIVE/unreconciled unchanged']:
            self.assertIn(phrase, text)
        metric = E['capacity']['memory_metric']
        for phrase in ['HEURISTIC', 'not MemAvailable', 'reservation']:
            self.assertIn(phrase, metric)
        self.assertTrue(E['native_review']['shared_parser_implementation_limit'])
        self.assertFalse(E['native_review']['agent_review_is_formal'])
        self.assertTrue(all(not mode['full_suite'] for mode in E['modes'].values()))

if __name__ == '__main__':
    attempt = sys.argv[1]
    if not attempt.isalnum():
        raise ValueError('fresh alphanumeric attempt required')
    folder = HERE/'native-summary-attempts'/attempt
    folder.mkdir(parents=True, exist_ok=False)
    inputs = folder/'inputs'
    inputs.mkdir()
    sources = {'native-evidence.json':ROOT/'native-evidence.json',
        'primary-report.json':ROOT/'native-review/attempts/003/report.json',
        'supplemental-report.json':ROOT/'native-review/supplemental-attempts/002/report.json',
        'identity.json':CAPTURE/'identity.json', 'guard.py':HERE/'guard.py',
        'review_native_summary.py':Path(__file__)}
    for name in ['environment.json','result.json','normal-summary.json','race-summary.json','normal-binary.json','race-binary.json','formatter-binding.json','formatter-readiness.json','receipts.json','final-integrity.json']:
        sources[name] = NATIVE/name
    SNAPSHOTS = {n:p.read_bytes() for n,p in sources.items()}
    for name,raw in SNAPSHOTS.items():
        (inputs/name).write_bytes(raw)
    E = load('native-evidence.json')
    request = json.loads((ROOT/'executed-request.json').read_bytes())
    before = {n:sha((ROOT/'writer'/n).read_bytes()) for n in request['pins']}
    with (folder/'stdout.raw').open('x') as out, (folder/'stderr.raw').open('x') as err, contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        result = unittest.TextTestRunner(stream=err, verbosity=2).run(unittest.defaultTestLoader.loadTestsFromTestCase(SummaryReview))
    after = {n:sha((ROOT/'writer'/n).read_bytes()) for n in request['pins']}
    report = {'status':'PASS' if result.wasSuccessful() and not guard.denied and before==after==request['pins'] else 'FAIL',
        'unittest_methods':result.testsRun,'errors':len(result.errors),'failures':len(result.failures),'skips':len(result.skipped),
        'forbidden_actions':guard.denied,'all_92_pins_unchanged':before==after==request['pins'],
        'input_sha256':{n:sha(b) for n,b in SNAPSHOTS.items()},
        'native_code_executed':False,'remote_mutations':False,'root_readme_final_review':'OUTSTANDING',
        'scope':'Summary cross-check, original archive extraction/CRC/hash, event JSON and selected raw accounting; not an independent second full native decoder implementation.'}
    (folder/'report.json').write_text(json.dumps(report,indent=2,sort_keys=True)+'\n')
    print(json.dumps(report,sort_keys=True))
    raise SystemExit(0 if report['status']=='PASS' else 1)
