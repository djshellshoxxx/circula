"""Synthetic Go JSON fixtures; never native Windows or Go execution."""
import copy
import json
from pathlib import Path
import unittest
from windows_results import validate, PACKAGE, EXCLUDED, SKIPPED, SKIP_REASON

PROFILE = json.loads(Path(__file__).with_name('windows-profile.json').read_text())
NESTED_PARENT = 'TestRetentionRemovalStopsAtEveryArtifactFailure/plaintext'
NESTED_LEAF = NESTED_PARENT + '/old.sqlite-wal'


def event(action, test=None, **extra):
    return {'Package': PACKAGE, 'Action': action, **({'Test': test} if test else {}), **extra}


def stream():
    events = [event('start')]
    identities = set(PROFILE['required_subtests'])

    def emit(name):
        events.append(event('run', name))
        # Only immediate children are emitted here. Recursion establishes intermediate
        # plaintext/encrypted parents before any artifact grandchild is started.
        for child in PROFILE['required_subtests']:
            if child.rsplit('/', 1)[0] == name:
                emit(child)
        if name == SKIPPED:
            events.append(event('output', name, Output='    backup_retention_test.go:311: ' + SKIP_REASON + '\n'))
        events.append(event('skip' if name == SKIPPED else 'pass', name))

    for root in PROFILE['selected_roots']:
        if root != EXCLUDED:
            emit(root)
    return events + [event('pass')]


class OracleTests(unittest.TestCase):
    def check(self, events):
        return validate(events, PROFILE['selected_roots'], PROFILE['required_subtests'])

    def test_positive_recursive_stream_and_independent_accounting(self):
        base = stream()
        result = self.check(base)
        # Count fixture observations independently of the oracle summary/profile counts.
        passed = [e['Test'] for e in base if e['Action'] == 'pass' and e.get('Test')]
        self.assertEqual(sum('/' not in name for name in passed), 30)
        self.assertEqual(sum('/' in name for name in passed), 37)
        self.assertEqual(len(passed), 67)
        self.assertEqual(sum(e['Action'] in ('pass', 'skip') for e in base), 69)
        self.assertEqual(sum(e['Action'] == 'skip' for e in base), 1)
        self.assertEqual(result['applicable_top_pass'], 30)
        self.assertEqual(result['subtest_pass'], 37)
        self.assertEqual(result['pass_test_identities'], 67)
        self.assertEqual(result['terminal_events'], 69)
        self.assertFalse(result['native_execution_claim'])

    def test_retention_link_identities_are_required_and_cannot_skip_or_duplicate(self):
        base = stream()
        new = [name for name in PROFILE['selected_roots'] + PROFILE['required_subtests']
               if name.startswith('TestRetentionWindowsRefusesRealSymlinks')]
        self.assertEqual(new, ['TestRetentionWindowsRefusesRealSymlinks',
                              'TestRetentionWindowsRefusesRealSymlinks/real_regular_target',
                              'TestRetentionWindowsRefusesRealSymlinks/dangling_target'])
        for name in new:
            with self.subTest(identity=name, mutation='missing'), self.assertRaises(ValueError):
                self.check([e for e in base if e.get('Test') != name])
            for action in ('run', 'pass'):
                index = next(i for i, e in enumerate(base) if e.get('Test') == name and e['Action'] == action)
                changed = base[:index] + [copy.deepcopy(base[index])] + base[index:]
                with self.subTest(identity=name, mutation='duplicate_' + action), self.assertRaises(ValueError):
                    self.check(changed)
            changed = copy.deepcopy(base)
            next(e for e in changed if e.get('Test') == name and e['Action'] == 'pass')['Action'] = 'skip'
            with self.subTest(identity=name, mutation='skip'), self.assertRaises(ValueError):
                self.check(changed)

    def test_nested_child_requires_started_immediate_parent(self):
        base = stream()
        parent = next(i for i, e in enumerate(base) if e.get('Test') == NESTED_PARENT and e['Action'] == 'run')
        leaf = next(e for e in base if e.get('Test') == NESTED_LEAF and e['Action'] == 'run')
        base.insert(parent, copy.deepcopy(leaf))
        with self.assertRaisesRegex(ValueError, 'immediate parent lifecycle'):
            self.check(base)

    def test_nested_child_requires_unterminated_immediate_parent(self):
        base = stream()
        leaf = next(i for i, e in enumerate(base) if e.get('Test') == NESTED_LEAF and e['Action'] == 'run')
        base.insert(leaf, event('pass', NESTED_PARENT))
        with self.assertRaisesRegex(ValueError, 'immediate parent lifecycle'):
            self.check(base)

    def test_nested_parent_cannot_end_with_active_leaf(self):
        base = stream()
        leaf = next(i for i, e in enumerate(base) if e.get('Test') == NESTED_LEAF and e['Action'] == 'run')
        base.insert(leaf + 1, event('pass', NESTED_PARENT))
        with self.assertRaisesRegex(ValueError, 'parent terminal before child'):
            self.check(base)

    def test_missing_duplicate_unknown_and_platform_events(self):
        base = stream()
        mutations = {
            'missing_leaf': [e for e in base if e.get('Test') != NESTED_LEAF],
            'missing_intermediate_parent': [e for e in base if e.get('Test') != NESTED_PARENT],
            'missing_root': [e for e in base if e.get('Test') != 'TestLockRefusesSecondHolder'],
            'missing_original_zeroing': [e for e in base if e.get('Test') != 'TestZeroFileRefusesReplacedName'],
            'missing_direct_hardlink': [e for e in base if e.get('Test') != 'TestZeroFileLeavesWindowsHardLinkedDataIntact'],
            'package_only': [base[0], base[-1]],
            'no_package_terminal': base[:-1],
            'missing_package_start': base[1:],
            'early_package_terminal': [base[0], base[-1]] + base[1:-1],
            'duplicate_package_start': [base[0]] + base,
            'duplicate_package_terminal': base + [base[-1]],
            'excluded_executed': base[:-1] + [event('run', EXCLUDED)] + base[-1:],
            'unexpected_root': base[:-1] + [event('run', 'TestUnknown')] + base[-1:],
            'unexpected_subtest': base[:-1] + [event('run', NESTED_PARENT + '/unknown')] + base[-1:],
            'failure': base[:-1] + [event('fail')] + base[-1:],
            'missing_skip_reason': [e for e in base if e['Action'] != 'output'],
            'unknown_package_action': [event('build')] + base,
            'unknown_test_action': base[:2] + [event('unknown', base[1]['Test'])] + base[2:],
        }
        for identity in (NESTED_LEAF, NESTED_PARENT):
            for action in ('run', 'pass'):
                index = next(i for i, e in enumerate(base) if e.get('Test') == identity and e['Action'] == action)
                mutations['duplicate_' + action + identity] = base[:index] + [base[index]] + base[index:]
        for name, test, action in [('skip_new_root', 'TestRetentionRemovalFullPositiveControl', 'skip'),
                                   ('skip_leaf', NESTED_LEAF, 'skip'),
                                   ('skip_original_zeroing', 'TestZeroFileRefusesReplacedName', 'skip'),
                                   ('skip_direct_hardlink', 'TestZeroFileLeavesWindowsHardLinkedDataIntact', 'skip'),
                                   ('original_skip_passed', SKIPPED, 'pass')]:
            changed = copy.deepcopy(base)
            next(e for e in changed if e.get('Test') == test and e['Action'] in ('pass', 'skip'))['Action'] = action
            mutations[name] = changed
        for index in (0, 1, len(base) - 1):
            changed = copy.deepcopy(base)
            changed[index]['Package'] = 'unrelated/package'
            mutations['wrong_package_' + str(index)] = changed
        for name, events in mutations.items():
            with self.subTest(name=name), self.assertRaises(ValueError):
                self.check(events)

    def test_output_pause_cont_require_active_lifecycle(self):
        base = stream()
        for action in ('output', 'pause', 'cont'):
            extra = {'Output': 'synthetic\n'} if action == 'output' else {}
            for offset in (1, len(base) - 1):
                changed = base[:offset] + [event(action, NESTED_LEAF, **extra)] + base[offset:]
                with self.subTest(action=action, offset=offset), self.assertRaisesRegex(ValueError, 'active test lifecycle'):
                    self.check(changed)
        parent_run = next(i for i, e in enumerate(base) if e.get('Test') == NESTED_PARENT and e['Action'] == 'run')
        changed = base[:parent_run+1] + [event('pause', NESTED_PARENT)] + base[parent_run+1:]
        with self.assertRaisesRegex(ValueError, 'immediate parent lifecycle'):
            self.check(changed)

    def test_valid_pause_cont_and_output_in_active_lifecycle(self):
        base = stream()
        index = next(i for i, e in enumerate(base) if e.get('Test') == NESTED_LEAF and e['Action'] == 'run')
        additions = [event('output', NESTED_LEAF, Output='synthetic output\n'),
                     event('pause', NESTED_LEAF), event('cont', NESTED_LEAF)]
        self.check(base[:index+1] + additions + base[index+1:])

    def test_identity_contract_rejects_duplicate_and_missing_intermediate_parent(self):
        for roots, subs in [
            (PROFILE['selected_roots'][:-1] + [PROFILE['selected_roots'][0]], PROFILE['required_subtests']),
            (PROFILE['selected_roots'], PROFILE['required_subtests'][:-1] + [PROFILE['required_subtests'][0]]),
            (PROFILE['selected_roots'], [t if t != NESTED_PARENT else 'TestUnknown/parent' for t in PROFILE['required_subtests']]),
        ]:
            with self.assertRaises(ValueError):
                validate(stream(), roots, subs)


if __name__ == '__main__':
    unittest.main()
