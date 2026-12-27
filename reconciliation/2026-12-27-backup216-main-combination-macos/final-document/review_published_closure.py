"""Review retained closure publication metadata and original skipped-job JSON."""
import guard
import contextlib
import hashlib
import json
import sys
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
HEAD = 'e02cb21511caae3c890cc3d1f1468a9463387582'
PARENT = '5c83f803a86c01b8a1c9994f02d3437e276d2305'
TREE = '4998c6008fd56c8e115e786880de0a4b798923cc'
LAUNCH = '04bb6b7c53bfd95ab5a45faa6a5db2dd3e698e95'

def sha(raw):
    return hashlib.sha256(raw).hexdigest()

def load(name):
    return json.loads(SNAPSHOTS[name])

def blob(raw):
    return hashlib.sha1(b'blob '+str(len(raw)).encode()+b'\0'+raw).hexdigest()

class PublishedClosureReview(unittest.TestCase):
    def test_closure_publication_record(self):
        p = load('closure-publication.json')
        self.assertEqual([p[k] for k in ['head','parent','tree']], [HEAD,PARENT,TREE])
        expected_paths = {'state.json',
            'reconciliation/2026-12-27-backup216-main-combination-macos/profile/request.json',
            '.github/workflows/circula-backup216-main-combination-macos.yml',
            'reconciliation/2026-12-27-backup216-main-combination-macos/closed-request.json',
            'reconciliation/2026-12-27-backup216-main-combination-macos/closure-workflow.yml'}
        self.assertEqual({x['path'] for x in p['fullreadbacks']}, expected_paths)
        self.assertEqual(len(p['fullreadbacks']), 5)
        self.assertEqual(p['changedpaths_exact'], 5)
        for row in p['fullreadbacks']:
            self.assertTrue(row['fulltext_exact'])
            if row['path'].endswith('request.json'):
                self.assertEqual(row['sha'], blob(SNAPSHOTS['closed-request.json']))
            elif row['path'].endswith('.yml'):
                self.assertEqual(row['sha'], blob(SNAPSHOTS['closure-workflow.yml']))
        for key in ['foreign_state_raw_preserved','whole_state_postexact','expected_head_force_false','main_PR216_headbase_unchanged']:
            self.assertTrue(p[key])
        self.assertFalse(p['nativeGitCLI_completepublicationMerkle'])
        self.assertFalse(p['independent_publication_claim'])

    def test_actual_original_closure_run_is_skipped(self):
        j = load('closure-jobs.json')
        run = j['run']
        self.assertEqual(run['id'], 52125350868)
        self.assertEqual(run['head_sha'], HEAD)
        self.assertEqual(run['head_commit']['tree_id'], TREE)
        self.assertEqual(run['run_attempt'], 1)
        self.assertEqual(run['status'], 'completed')
        self.assertEqual(run['conclusion'], 'skipped')
        self.assertEqual(run['event'], 'push')
        self.assertEqual(run['path'], '.github/workflows/circula-backup216-main-combination-macos.yml')
        self.assertEqual(j['jobs_page1']['total_count'], 1)
        self.assertEqual(j['jobs_page2'], {'total_count':1,'jobs':[]})
        self.assertEqual(len(j['jobs_page1']['jobs']), 1)
        job = j['jobs_page1']['jobs'][0]
        self.assertEqual(job['id'], 161179560224)
        self.assertEqual(job['run_id'], run['id'])
        self.assertEqual(job['head_sha'], HEAD)
        self.assertEqual(job['status'], 'completed')
        self.assertEqual(job['conclusion'], 'skipped')
        self.assertEqual(job['steps'], [])
        for key in ['runner_id','runner_name','runner_group_id','runner_group_name']:
            self.assertIsNone(job[key])
        self.assertTrue(j['zero_execution'])
        self.assertFalse(j['second_qualification'])

    def test_exact_guarded_closure_is_preserved(self):
        opened, closed = load('executed-request.json'), load('closed-request.json')
        self.assertEqual(set(opened), set(closed))
        self.assertEqual({k:[opened[k],closed[k]] for k in opened if opened[k]!=closed[k]}, {'status':['OPEN','CLOSED'],'launch_authorized':[True,False]})
        old = "github.ref == 'refs/heads/automation/circula-coordinator' && github.event.head_commit.message"
        new = "github.ref == 'refs/heads/automation/circula-coordinator' && github.sha == '"+LAUNCH+"' && github.event.head_commit.message"
        self.assertEqual(SNAPSHOTS['closure-workflow.yml'].decode(), SNAPSHOTS['original-workflow.yml'].decode().replace(old,new,1))
        self.assertNotEqual(HEAD, LAUNCH)
        self.assertEqual(closed['global_owner_state'], 'ACTIVE')
        self.assertEqual(closed['xSync'], 'UNRECONCILED')
        self.assertFalse(closed['workers_finished'])
        self.assertFalse(load('preparation.json')['historical_manual_reruns_authorized_or_revoked'])

    def test_actual_review_complete_and_bound(self):
        review = load('actual-review.json')
        self.assertEqual(review['status'], 'FINISHED_PASSIVE_ORIGINAL_MAC711_SELECTED_NORMAL_RACE')
        self.assertEqual(review['actual_review_sha256'], sha(SNAPSHOTS['actual-review.md']))
        self.assertEqual(review['global_owner'], 'ACTIVE')
        self.assertEqual(review['xSync'], 'UNRECONCILED')
        self.assertTrue(review['holds_unchanged'])
        self.assertFalse(review['formal_approval'])
        self.assertFalse(review['native_code_executed'])
        self.assertEqual(review['forbidden_actions'], [])

if __name__ == '__main__':
    attempt = sys.argv[1]
    if not attempt.isalnum():
        raise ValueError('fresh alphanumeric attempt required')
    folder = HERE/'published-closure-attempts'/attempt
    folder.mkdir(parents=True,exist_ok=False)
    inputs = folder/'inputs'
    inputs.mkdir()
    sources = {'closure-publication.json':ROOT/'closure-publication.json',
        'closure-jobs.json':ROOT/'closure-jobs.json',
        'executed-request.json':ROOT/'executed-request.json',
        'closed-request.json':ROOT/'closure-preparation/closed-request.json',
        'closure-workflow.yml':ROOT/'closure-preparation/closure-workflow.yml',
        'preparation.json':ROOT/'closure-preparation/preparation.json',
        'original-workflow.yml':ROOT/'writer/workflow.yml',
        'actual-review.md':ROOT/'native-review/actual-review.md',
        'actual-review.json':ROOT/'native-review/actual-review.json',
        'guard.py':HERE/'guard.py','review_published_closure.py':Path(__file__)}
    SNAPSHOTS = {n:p.read_bytes() for n,p in sources.items()}
    for name,raw in SNAPSHOTS.items():
        (inputs/name).write_bytes(raw)
    pins = load('executed-request.json')['pins']
    before = {n:sha((ROOT/'writer'/n).read_bytes()) for n in pins}
    with (folder/'stdout.raw').open('x') as out, (folder/'stderr.raw').open('x') as err, contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        result = unittest.TextTestRunner(stream=err,verbosity=2).run(unittest.defaultTestLoader.loadTestsFromTestCase(PublishedClosureReview))
    after = {n:sha((ROOT/'writer'/n).read_bytes()) for n in pins}
    report = {'status':'PASS' if result.wasSuccessful() and not guard.denied and before==after==pins else 'FAIL',
        'unittest_methods':result.testsRun,'errors':len(result.errors),'failures':len(result.failures),'skips':len(result.skipped),
        'forbidden_actions':guard.denied,'all_92_pins_unchanged':before==after==pins,
        'input_sha256':{n:sha(raw) for n,raw in SNAPSHOTS.items()},
        'native_code_executed':False,'remote_mutations':False,'final_readme_review':'OUTSTANDING',
        'scope':'Retained publication summary and original closure jobs JSON; no second independent full remote publication Merkle validation or historical manual-rerun authority.'}
    (folder/'report.json').write_text(json.dumps(report,indent=2,sort_keys=True)+'\n')
    print(json.dumps(report,sort_keys=True))
    raise SystemExit(0 if report['status']=='PASS' else 1)
