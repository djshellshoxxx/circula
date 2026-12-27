"""Frozen original failure and actual closure are boundaries, never V2 results."""
import json
import os
from pathlib import Path
import unittest

ORIGINAL=Path(os.environ['CIRCULA_REVIEW_ORIGINAL'])
def load(name):return json.loads((ORIGINAL/name).read_text())

class OriginalBoundary(unittest.TestCase):
    def test_original_failed_before_candidate_or_product_work(self):
        result=load('original-native/result.json')
        self.assertEqual(result['status'],'BLOCKED_OR_UNEXPECTED_FAILURE')
        self.assertEqual(result['phase'],'sdk_binding')
        self.assertFalse(result['native_windows_qualification'])
        self.assertFalse(result['native_selected_test_body_started'])
        for key in ('test_compilations_attempted','target_runtime_commands_attempted','actual_test_run_events','actual_test_pass_events','actual_test_skip_events'):
            self.assertEqual(result[key],[])
        receipts=load('original-native/receipts.json')
        self.assertEqual(len(receipts),8)
        commands=[r['command'] for r in receipts]
        self.assertEqual(commands[-2],['go','version'])
        self.assertEqual(commands[-1][:3],['go','env','-json'])
        baseline=load('original-native/baseline-before-manifest.json')
        self.assertEqual(len(baseline),2711)
        final=load('original-native/final-integrity.json')
        self.assertEqual(final['tools']['actual'],{})
        self.assertEqual(final['binary']['actual'],{})
        self.assertEqual(final['source']['mismatches'],[])
        controls=load('original-native/native-controls/controls.json')
        self.assertEqual(list(controls),['positive','descendant','timeout','output'])

    def test_actual_closed_workflow_job_executed_zero_steps(self):
        closure=load('closure-jobs.json');proof=closure['proof']
        self.assertEqual(proof['run'],52110141070)
        self.assertEqual(proof['job'],161130999938)
        self.assertEqual(proof['head'],'085cf9bc7c3a57c069a56940ccd5a3232e45eb6c')
        self.assertEqual(proof['conclusion'],'skipped')
        self.assertIsNone(proof['runner_id'])
        self.assertEqual(proof['steps'],[])
        self.assertTrue(proof['zero_execution'])
        self.assertEqual(closure['jobs2']['jobs'],[])
        request=load('closed-request.json')
        self.assertEqual(request['status'],'CLOSED')
        self.assertFalse(request['launch_authorized'])
