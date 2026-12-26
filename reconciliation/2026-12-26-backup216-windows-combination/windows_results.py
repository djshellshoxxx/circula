"""Strict prepared Windows Go JSON oracle; synthetic self-tests are not Go execution."""
import json
import sys
from pathlib import Path

PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
EXCLUDED = 'TestAcquireLockDoesNotFollowSymlink'
SKIPPED = 'TestBackupRetentionRefusesSymlinks'


def validate(events, selected, required_subtests):
    expected = set(selected) - {EXCLUDED, SKIPPED}
    if len(selected) != 23 or len(set(selected)) != 23 or len(expected) != 21:
        raise ValueError('wrong prepared selection')
    if len(required_subtests) != 23 or len(set(required_subtests)) != 23:
        raise ValueError('duplicate required identities')
    started, ended, outputs = set(), {}, {}
    package_started = False
    package_passes = 0
    for event in events:
        if event.get('Package') != PACKAGE:
            raise ValueError('unexpected package')
        if package_passes:
            raise ValueError('events after package terminal')
        action, test = event.get('Action'), event.get('Test')
        if not package_started and (test or action != 'start'):
            raise ValueError('missing initial package start')
        if action == 'fail':
            raise ValueError('failure event')
        if not test:
            if action == 'start':
                if package_started:
                    raise ValueError('duplicate package start')
                package_started = True
            elif action == 'pass':
                if started != set(ended):
                    raise ValueError('premature package terminal')
                package_passes += 1
            elif action != 'output':
                raise ValueError('unexpected package action')
            continue
        root = test.split('/')[0]
        if root not in expected | {SKIPPED}:
            raise ValueError('unexpected or Unix-excluded test')
        if action == 'run':
            if '/' in test and (root not in started or root in ended):
                raise ValueError('child outside parent lifecycle')
            if test in started:
                raise ValueError('duplicate run')
            started.add(test)
        elif action == 'output':
            outputs[test] = outputs.get(test, '') + event.get('Output', '')
        elif action in ('pass', 'skip'):
            if test not in started or test in ended:
                raise ValueError('terminal without unique run')
            if (test == SKIPPED and action != 'skip') or (test != SKIPPED and action != 'pass'):
                raise ValueError('unexpected skip or platform disposition')
            if any(t.startswith(test + '/') and t not in ended for t in started):
                raise ValueError('parent terminal before child')
            ended[test] = action
        elif action not in ('pause', 'cont'):
            raise ValueError('unexpected test action')
    if started != set(ended) or package_passes != 1:
        raise ValueError('incomplete stream or package result')
    if {test for test in ended if '/' not in test} != expected | {SKIPPED}:
        raise ValueError('missing applicable root or expected platform skip')
    if 'symlink privileges vary on Windows' not in outputs.get(SKIPPED, ''):
        raise ValueError('missing original explicit Windows skip reason')
    if len(required_subtests) != 23 or {t for t in ended if '/' in t} != set(required_subtests):
        raise ValueError('missing or unexpected source-bound subtests')
    return {'applicable_top_pass': 21, 'explicit_platform_skip': SKIPPED,
            'unix_excluded': EXCLUDED, 'subtest_pass': sum('/' in t for t in ended),
            'package_pass': 1, 'native_execution_claim': False}


if __name__ == '__main__':
    profile = json.loads(Path(sys.argv[1]).read_text())
    events = [json.loads(line) for line in Path(sys.argv[2]).read_text().splitlines()]
    print(json.dumps(validate(events, profile['selected_roots'], profile['required_subtests']), indent=2))
