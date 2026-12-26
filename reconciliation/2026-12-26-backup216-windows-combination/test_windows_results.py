import copy
import json
from pathlib import Path
import unittest
from windows_results import validate, PACKAGE, EXCLUDED, SKIPPED

PROFILE = json.loads(Path(__file__).with_name('windows-profile.json').read_text())


def stream():
    events = [{'Package': PACKAGE, 'Action': 'start'}]
    for root in PROFILE['selected_roots']:
        if root == EXCLUDED:
            continue
        events.append({'Package': PACKAGE, 'Action': 'run', 'Test': root})
        for name in PROFILE['required_subtests']:
            if name.startswith(root + '/'):
                events.extend([{'Package': PACKAGE, 'Action': 'run', 'Test': name},
                               {'Package': PACKAGE, 'Action': 'pass', 'Test': name}])
        if root == SKIPPED:
            events.append({'Package': PACKAGE, 'Action': 'output', 'Test': root,
                           'Output': 'symlink privileges vary on Windows\n'})
        events.append({'Package': PACKAGE, 'Action': 'skip' if root == SKIPPED else 'pass', 'Test': root})
    return events + [{'Package': PACKAGE, 'Action': 'pass'}]


class OracleTests(unittest.TestCase):
    def check(self, events):
        return validate(events, PROFILE['selected_roots'], PROFILE['required_subtests'])

    def test_positive_synthetic_stream(self):
        result = self.check(stream())
        self.assertEqual(result['applicable_top_pass'], 21)
        self.assertEqual(result['subtest_pass'], 23)
        self.assertFalse(result['native_execution_claim'])

    def test_mutations_rejected(self):
        base = stream()
        name = PROFILE['required_subtests'][-1]
        mutations = {
            'missing_subtest': [e for e in base if e.get('Test') != name],
            'missing_root': [e for e in base if e.get('Test') != 'TestLockRefusesSecondHolder'],
            'package_only': [base[-1]],
            'no_package_result': base[:-1],
            'duplicate_terminal': base[:-1]+[base[2],base[-1]],
            'missing_start': base[1:],
            'early_terminal': [base[0],base[-1]]+base[1:-1],
            'duplicate_start': [base[0]]+base,
            'excluded_executed': base + [{'Package': PACKAGE, 'Action': 'run', 'Test': EXCLUDED}],
            'failure': base + [{'Package': PACKAGE, 'Action': 'fail'}],
            'missing_skip_reason': [e for e in base if e.get('Action') != 'output'],
        }
        wrong_skip = copy.deepcopy(base)
        wrong_skip[2]['Action'] = 'skip'
        mutations['unexpected_skip'] = wrong_skip
        wrong_package = copy.deepcopy(base)
        wrong_package[0]['Package'] = 'unrelated/package'
        mutations['wrong_package'] = wrong_package
        child = next(i for i,e in enumerate(base) if '/' in e.get('Test',''))
        bad = copy.deepcopy(base)
        bad.insert(child, {'Package': PACKAGE, 'Action': 'pass', 'Test': base[child]['Test'].split('/')[0]})
        mutations['parent_ends_early'] = bad
        for label, events in mutations.items():
            with self.subTest(label=label), self.assertRaises(ValueError):
                self.check(events)

    def test_duplicate_required_rejected(self):
        duplicate = PROFILE['required_subtests'][:-1]+[PROFILE['required_subtests'][0]]
        with self.assertRaises(ValueError):
            validate(stream(), PROFILE['selected_roots'], duplicate)


if __name__ == '__main__':
    unittest.main()
