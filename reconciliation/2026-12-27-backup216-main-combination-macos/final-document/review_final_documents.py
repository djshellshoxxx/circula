"""Freeze final root documents and check their native/closure/report boundaries."""
import guard
import contextlib
import hashlib
import json
import sys
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent

def sha(raw):
    return hashlib.sha256(raw).hexdigest()

def load(name):
    return json.loads(SNAPSHOTS[name])

class FinalDocumentReview(unittest.TestCase):
    def test_compact_consolidation_summary_preserves_all_noncheck_facts(self):
        summary = load('consolidation-summary.json')
        report = load('consolidation-report.json')
        additional = {'publication','full_report_bytes','full_report_sha256','input_hashes_sha256','script_sha256'}
        self.assertEqual({k:v for k,v in summary.items() if k not in additional}, {k:v for k,v in report.items() if k!='checks'})
        self.assertEqual(summary['full_report_bytes'], len(SNAPSHOTS['consolidation-report.json']))
        self.assertEqual(summary['full_report_sha256'], sha(SNAPSHOTS['consolidation-report.json']))
        self.assertEqual(summary['input_hashes_sha256'], sha(SNAPSHOTS['consolidation-input-hashes.json']))
        self.assertEqual(summary['script_sha256'], sha(SNAPSHOTS['consolidate.py']))
        self.assertEqual(sha(SNAPSHOTS['consolidation-summary.json']), 'd0f4989c6edd21669f8057d6ace1d4e5a7f5e23d9fa989b0b49e044ccdc5d9e6')
        self.assertIn('retained privately, not reconstructed', summary['publication'])

    def test_exact_frozen_final_documents(self):
        self.assertEqual(len(SNAPSHOTS['README.md']), 11476)
        self.assertEqual(sha(SNAPSHOTS['README.md']), '8a24800e3cc870f93c6d7506840870cb571265cca148aad17738ca5e67306101')
        self.assertEqual(len(SNAPSHOTS['native-evidence.json']), 7253)
        self.assertEqual(sha(SNAPSHOTS['native-evidence.json']), '29078867be3c2effe178892f22c197dede2a04df38c388a4fa9edde15c7fe2da')
        self.assertEqual(load('native-summary-report.json')['status'], 'PASS')
        self.assertEqual(load('native-summary-report.json')['input_sha256']['native-evidence.json'], sha(SNAPSHOTS['native-evidence.json']))

    def test_final_review_and_consolidation_bindings(self):
        evidence = load('native-evidence.json')
        native = evidence['native_review']
        for key, name in [('report_sha256','primary-report.json'),('actual_review_sha256','actual-review.json'),('actual_prose_sha256','actual-review.md'),('supplemental_sha256','supplemental-report.json'),('current_verifier_sha256','verify_native.py'),('source_helpers_sha256','source_helpers.py')]:
            self.assertEqual(native[key], sha(SNAPSHOTS[name]))
        consolidation = evidence['consolidation']
        self.assertEqual(consolidation['report_sha256'], sha(SNAPSHOTS['consolidation-report.json']))
        self.assertEqual(consolidation['prose_sha256'], sha(SNAPSHOTS['consolidation-REPORT.md']))
        report = load('consolidation-report.json')
        self.assertEqual(report['status'], 'FINISHED_PASS_INDEPENDENT_CONSOLIDATION')
        self.assertEqual(consolidation['assertions'], report['passed_checks'])
        self.assertEqual(report['passed_checks'], len(report['checks']))
        self.assertEqual(consolidation['hashed_inputs'], report['input_count'])
        self.assertEqual(consolidation['forbidden_actions'], len(report['forbidden_actions']))
        self.assertEqual(report['retained_source_definition_roots'], 30)
        self.assertIn('30 of31', evidence['retained_source_body_limit'])
        self.assertIn('body unarchived', evidence['retained_source_body_limit'])
        self.assertEqual(load('actual-review.json')['primary'], load('primary-report.json'))
        self.assertEqual(load('actual-review.json')['supplemental'], load('supplemental-report.json'))

    def test_readme_native_facts_and_selected_limits(self):
        for text in ['run52120568543/job161164240625/art17981502358',
            'exact launch04bb6b7c53bfd95ab5a45faa6a5db2dd3e698e95',
            'macOS15.8.3/build24H241', 'separate uname reports Darwin24.6.0/x86_64',
            '31roots+31subtests=62unique product PASS identities plus package PASS',
            'SAME62identities, not124distinct tests', 'counts zero product tests',
            'fullsuite/fullCI/formal approval/protections/actual-main/adoption remain separate',
            'Full unarchived checkout/fixedSDK bodies remain historical runner measurements',
            'unchanged TestAcquireLockDoesNotFollowSymlink', 'not an invented archived body',
            'Free+inactive is a HEURISTIC, not MemAvailable/immediately available RAM/reservation',
            'No hard RSS/output caps/reservations/wholehost audit', 'escaping descendants uncontained',
            'Source-identical passive MachO/event/vm parsers share implementation',
            'not a third comprehensive decoder or hostile-runner attestation',
            'Agent review is not formal approval']:
            self.assertIn(text, README)

    def test_readme_report_identity_and_original_retention(self):
        evidence = load('native-evidence.json')
        for digest in [evidence['archive']['sha256'], evidence['original']['job_log_sha256'],
            evidence['binaries']['normal']['sha256'], evidence['binaries']['race']['sha256'],
            evidence['formatter']['sha256'], evidence['native_review']['report_sha256'],
            evidence['native_review']['supplemental_sha256'], evidence['consolidation']['report_sha256']]:
            self.assertIn(digest, README)
        for text in ['All initial failed review attempts remain preserved',
            'not raw wire bytes', 'hashes/public SOURCE are not lostRAW reconstruction',
            'Preserve ALL accessible originals', 'Old unavailable private RAW/preparation/cache/source/Git records remain unavailable']:
            self.assertIn(text, README)
        for path in ['native-review/attempts/001/report.json','native-review/attempts/002/report.json',
            'native-review/supplemental-attempts/001/report.json','consolidation/attempt001/report.json',
            'consolidation/attempt002/report.json','consolidation/attempt003/report.json']:
            self.assertTrue((ROOT/path).is_file(), path)

    def test_closure_binding_and_limits(self):
        evidence = load('native-evidence.json')['closure']
        publication = load('closure-publication.json')
        jobs = load('closure-jobs.json')
        job = jobs['jobs_page1']['jobs'][0]
        for key in ['head','parent','tree']:
            self.assertEqual(evidence[key], publication[key])
            self.assertIn(evidence[key], README)
        self.assertEqual(evidence['run'], jobs['run']['id'])
        self.assertEqual(evidence['job'], job['id'])
        for key in ['status','conclusion','runner_id','steps']:
            self.assertEqual(evidence[key], job[key])
        self.assertEqual(evidence['jobs_page2'], jobs['jobs_page2']['jobs'])
        self.assertTrue(evidence['zero_execution'])
        self.assertFalse(evidence['second_qualification'])
        self.assertEqual(evidence['CLOSED_sha256'], sha(SNAPSHOTS['closed-request.json']))
        self.assertEqual(evidence['workflow_sha256'], sha(SNAPSHOTS['closure-workflow.yml']))
        self.assertTrue(evidence['guard_exact_original_launch_only'])
        for text in ['COMPLETEDSKIPPED/nullrunner/steps[]/emptyjobs2/zeroexec',
            'not second qualification or historical manual-rerun authority',
            'No nativeGitCLI completepublicationMerkle/independentpublication claim']:
            self.assertIn(text, README)
        self.assertFalse(publication['independent_publication_claim'])
        self.assertEqual(load('published-closure-report.json')['status'], 'PASS')
        self.assertIn('This prepublication document review does not verify final checkpoint publication; post-publication checks belong to the final root receipt.', README)

    def test_global_owner_and_all_hold_limits(self):
        for text in ['Globalcodex-autonomous-01a2318d-20261201 remains ACTIVE/workers_finished=false/xSyncUNRECONCILED',
            'not foreign termination or source/integration transfer',
            'Zero own product branches/productrefs/PRchanges/closures/merges/activation/deployment',
            'satisfies full current CI/formal/protection/serialized merge plus separate actual-main checks',
            'Coreunfinished/UX047partial/taskenabled/scheduleunchanged',
            'AllSEC026/GOV021/recovery/audit/177defaults/15futuremodules/SDK-econ-governance-AG/CPS/practicalmail/privacy holds remain',
            'protection403UNKNOWN/notretried', 'Latest actual-main CI52093015560 remains FAILURE',
            'slownesscause unproved, no memory/OOM/race finding/fix/rerun/qualification transfer']:
            self.assertIn(text, README)
        request = load('closed-request.json')
        self.assertEqual(request['global_owner_state'], 'ACTIVE')
        self.assertEqual(request['xSync'], 'UNRECONCILED')
        self.assertFalse(request['workers_finished'])

if __name__ == '__main__':
    attempt = sys.argv[1]
    if not attempt.isalnum():
        raise ValueError('fresh alphanumeric attempt required')
    folder = HERE/'final-attempts'/attempt
    folder.mkdir(parents=True, exist_ok=False)
    inputs = folder/'inputs'
    inputs.mkdir()
    sources = {'README.md':ROOT/'README.md', 'native-evidence.json':ROOT/'native-evidence.json',
        'native-summary-report.json':HERE/'native-summary-attempts/002/report.json',
        'published-closure-report.json':HERE/'published-closure-attempts/001/report.json',
        'primary-report.json':ROOT/'native-review/attempts/003/report.json',
        'supplemental-report.json':ROOT/'native-review/supplemental-attempts/002/report.json',
        'actual-review.md':ROOT/'native-review/actual-review.md',
        'actual-review.json':ROOT/'native-review/actual-review.json',
        'verify_native.py':ROOT/'native-review/verify_native.py',
        'source_helpers.py':ROOT/'native-review/source_helpers.py',
        'consolidation-report.json':ROOT/'consolidation/attempt004/report.json',
        'consolidation-REPORT.md':ROOT/'consolidation/REPORT.md',
        'consolidation-summary.json':ROOT/'consolidation/summary.json',
        'consolidation-input-hashes.json':ROOT/'consolidation/attempt004/input-hashes.json',
        'consolidate.py':ROOT/'consolidation/attempt004/consolidate.py',
        'closure-publication.json':ROOT/'closure-publication.json',
        'closure-jobs.json':ROOT/'closure-jobs.json',
        'closed-request.json':ROOT/'closure-preparation/closed-request.json',
        'closure-workflow.yml':ROOT/'closure-preparation/closure-workflow.yml',
        'guard.py':HERE/'guard.py', 'review_final_documents.py':Path(__file__)}
    SNAPSHOTS = {n:p.read_bytes() for n,p in sources.items()}
    for name,raw in SNAPSHOTS.items():
        (inputs/name).write_bytes(raw)
    README = SNAPSHOTS['README.md'].decode()
    pins = load('closed-request.json')['pins']
    before = {n:sha((ROOT/'writer'/n).read_bytes()) for n in pins}
    with (folder/'stdout.raw').open('x') as out, (folder/'stderr.raw').open('x') as err, contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        result = unittest.TextTestRunner(stream=err, verbosity=2).run(unittest.defaultTestLoader.loadTestsFromTestCase(FinalDocumentReview))
    after = {n:sha((ROOT/'writer'/n).read_bytes()) for n in pins}
    unchanged_documents = all(p.read_bytes()==SNAPSHOTS[n] for n,p in sources.items())
    passed = result.wasSuccessful() and not guard.denied and before==after==pins and unchanged_documents
    report = {'status':'FINISHED_PASS_FINAL_DOCUMENT_REVIEW' if passed else 'FAIL_FINAL_DOCUMENT_REVIEW',
        'unittest_methods':result.testsRun,'errors':len(result.errors),'failures':len(result.failures),'skips':len(result.skipped),
        'forbidden_actions':guard.denied,'all_92_pins_unchanged':before==after==pins,
        'reviewed_document_bytes_unchanged':unchanged_documents,
        'input_sha256':{n:sha(raw) for n,raw in SNAPSHOTS.items()},
        'native_code_executed':False,'remote_mutations':False,
        'findings':[], 'root_owns_publication':True,
        'limits':['Final checkpoint publication/post-release report is root work after this review; reviewed closure proof remains summary-bound.',
            'No second independent complete remote publication/Merkle or historical manual-rerun authority claim.',
            'External census, protection and main-CI context are root observations; this review checks document scope, not new remote state.',
            'Native archive/event/summary checks are passive and retain the full-source/SDK historical-byte and shared-parser limitations.']}
    (folder/'report.json').write_text(json.dumps(report,indent=2,sort_keys=True)+'\n')
    print(json.dumps(report,sort_keys=True))
    raise SystemExit(0 if passed else 1)
