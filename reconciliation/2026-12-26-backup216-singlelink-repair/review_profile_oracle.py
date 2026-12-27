"""Independent synthetic event-order controls; no Go/native execution."""
import copy
import importlib.util
import json
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parent
PROFILE = ROOT / 'native-profile'
PLAN = json.loads((ROOT.parent / 'circula-backup216-removal-linux-native-20261226'
                   / 'consolidation/windows-next-plan.json').read_text())
SELECTION = PLAN['source_derived_selection']
ROOTS = SELECTION['selected_roots'] + [
    'TestZeroFileRefusesReplacedName', 'TestZeroFileLeavesWindowsHardLinkedDataIntact']
SUBS = SELECTION['required_subtests']
PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
SKIP = 'TestBackupRetentionRefusesSymlinks'
EXCLUDED = 'TestAcquireLockDoesNotFollowSymlink'
PARENT = 'TestRetentionRemovalStopsAtEveryArtifactFailure/plaintext'
LEAF = PARENT + '/old.sqlite-wal'


def event(action, test=None, **extra):
    result = {'Package': PACKAGE, 'Action': action, **extra}
    if test is not None:
        result['Test'] = test
    return result


def valid_stream():
    """Emit an independently specified depth-first traversal of source identities."""
    events = [event('start')]
    identities = set(ROOTS) | set(SUBS)

    def visit(test):
        events.append(event('run', test))
        for child in sorted(identities):
            if '/' in child and child.rsplit('/', 1)[0] == test:
                visit(child)
        if test == SKIP:
            events.append(event('output', test, Output='symlink privileges vary on Windows\n'))
        events.append(event('skip' if test == SKIP else 'pass', test))

    for root in ROOTS:
        if root != EXCLUDED:
            visit(root)
    return events + [event('pass')]


class IndependentOracleReview(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        spec = importlib.util.spec_from_file_location('reviewed_windows_results', PROFILE / 'windows_results.py')
        cls.module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(cls.module)

    def validate(self, events, roots=None, subs=None):
        return self.module.validate(events, ROOTS if roots is None else roots,
                                    SUBS if subs is None else subs)

    def test_source_identity_counts(self):
        self.assertEqual((len(ROOTS), len(set(ROOTS))), (31, 31))
        self.assertEqual((len(SUBS), len(set(SUBS))), (35, 35))
        self.assertEqual(len(set(ROOTS) - {SKIP, EXCLUDED}), 29)
        terminals = [e for e in valid_stream() if e['Action'] in ('pass', 'skip')]
        self.assertEqual(len(terminals), 66)
        self.assertEqual(sum(e['Action'] == 'pass' and 'Test' in e for e in terminals), 64)

    def test_valid_depth_first_stream(self):
        self.validate(valid_stream())

    def test_invalid_source_identity_metadata(self):
        variants = [
            (ROOTS[:-1], SUBS),
            (ROOTS[:-1] + [ROOTS[0]], SUBS),
            (ROOTS[:-1] + ['TestUnknownReplacement'], SUBS),
            (ROOTS, SUBS[:-1]),
            (ROOTS, SUBS[:-1] + [SUBS[0]]),
            (ROOTS, SUBS[:-1] + ['TestRetentionRemovalStopsAtEveryArtifactFailure/plaintext/unknown']),
        ]
        for roots, subs in variants:
            with self.subTest(roots=roots[-1], subs=subs[-1]), self.assertRaises((ValueError, RuntimeError)):
                self.validate(valid_stream(), roots, subs)

    def test_adversarial_event_streams(self):
        base = valid_stream()

        def index(action, test):
            return next(i for i, e in enumerate(base) if e['Action'] == action and e.get('Test') == test)

        parent_run, parent_end = index('run', PARENT), index('pass', PARENT)
        leaf_run, leaf_end = index('run', LEAF), index('pass', LEAF)
        root = PARENT.split('/')[0]
        root_end = index('pass', root)
        mutations = {
            'leaf_before_immediate_parent': base[:parent_run] + base[leaf_run:leaf_end + 1]
                + base[parent_run:leaf_run] + base[leaf_end + 1:],
            'leaf_after_immediate_parent_end': base[:leaf_run] + base[leaf_end + 1:parent_end + 1]
                + base[leaf_run:leaf_end + 1] + base[parent_end + 1:],
            'parent_ends_with_active_leaf': base[:leaf_end] + [base[parent_end]]
                + base[leaf_end:parent_end] + base[parent_end + 1:],
            'root_ends_with_active_parent': base[:parent_run + 1] + [base[root_end]]
                + base[parent_run + 1:root_end] + base[root_end + 1:],
            'missing_leaf': [e for e in base if e.get('Test') != LEAF],
            'missing_intermediate_parent': [e for e in base if e.get('Test') != PARENT],
            'duplicate_leaf_run': base[:leaf_run] + [base[leaf_run]] + base[leaf_run:],
            'duplicate_leaf_terminal': base[:leaf_end] + [base[leaf_end]] + base[leaf_end:],
            'duplicate_intermediate_run': base[:parent_run] + [base[parent_run]] + base[parent_run:],
            'duplicate_intermediate_terminal': base[:parent_end] + [base[parent_end]] + base[parent_end:],
            'leaf_terminal_without_run': base[:leaf_run] + base[leaf_run + 1:],
            'leaf_has_no_terminal': base[:leaf_end] + base[leaf_end + 1:],
            'missing_root': [e for e in base if e.get('Test') != 'TestLockRefusesSecondHolder'],
            'unknown_root': base[:-1] + [event('run', 'TestUnknown'), event('pass', 'TestUnknown'), base[-1]],
            'unknown_subtest': base[:parent_end] + [event('run', PARENT + '/unknown'),
                event('pass', PARENT + '/unknown')] + base[parent_end:],
            'unix_excluded': base[:-1] + [event('run', EXCLUDED), event('pass', EXCLUDED), base[-1]],
            'missing_expected_skip': [e for e in base if e.get('Test') != SKIP],
            'wrong_skip_reason': [dict(e, Output='fixture unavailable') if e.get('Test') == SKIP
                and e['Action'] == 'output' else e for e in base],
            'expected_skip_passes': [dict(e, Action='pass') if e.get('Test') == SKIP
                and e['Action'] == 'skip' else e for e in base],
            'extra_skip': [dict(e, Action='skip') if i == leaf_end else e for i, e in enumerate(base)],
            'leaf_fail': [dict(e, Action='fail') if i == leaf_end else e for i, e in enumerate(base)],
            'wrong_package_on_nested_leaf': [dict(e, Package='wrong/package') if i == leaf_run else e
                for i, e in enumerate(base)],
            'package_terminal_while_tests_active': base[:leaf_run] + [base[-1]] + base[leaf_run:],
            'package_terminal_before_all_roots': base[:root_end + 1] + [base[-1]] + base[root_end + 1:],
            'missing_package_terminal': base[:-1],
            'missing_package_start': base[1:],
            'duplicate_package_start': [base[0]] + base,
            'duplicate_package_terminal': base + [base[-1]],
            'event_after_package_terminal': base + [event('output', Output='late output')],
            'unexpected_package_skip': base[:-1] + [event('skip')],
            'unexpected_action': base[:leaf_run] + [event('surprise', LEAF)] + base[leaf_run:],
            'output_before_run': base[:leaf_run] + [event('output', LEAF, Output='early')] + base[leaf_run:],
            'output_after_terminal': base[:leaf_end + 1] + [event('output', LEAF, Output='late')] + base[leaf_end + 1:],
            'continue_without_pause': base[:leaf_end] + [event('cont', LEAF)] + base[leaf_end:],
            'terminal_while_paused': base[:leaf_end] + [event('pause', LEAF)] + base[leaf_end:],
            'duplicate_pause': base[:leaf_end] + [event('pause', LEAF), event('pause', LEAF)]
                + base[leaf_end:],
            'child_starts_during_parent_pause': base[:parent_run + 1] + [event('pause', PARENT)]
                + base[parent_run + 1:],
        }
        for required in ['TestZeroFileRefusesReplacedName',
                         'TestZeroFileLeavesWindowsHardLinkedDataIntact']:
            mutations['missing_' + required] = [e for e in base if e.get('Test') != required]
            for replacement in ['skip', 'fail']:
                mutations[replacement + required] = [
                    dict(e, Action=replacement) if e.get('Test') == required and e['Action'] == 'pass' else e
                    for e in base]
        for label, events in mutations.items():
            with self.subTest(label=label), self.assertRaises((ValueError, RuntimeError)):
                self.validate(events)


if __name__ == '__main__':
    unittest.main(verbosity=2)
