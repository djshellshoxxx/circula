"""Strict source-bound Windows Go JSON oracle; synthetic tests are not native execution."""
import json
import sys
from pathlib import Path

PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
EXCLUDED = 'TestAcquireLockDoesNotFollowSymlink'
SKIPPED = 'TestBackupRetentionRefusesSymlinks'
SKIP_REASON = 'symlink privileges vary on Windows'


def validate(events, selected, required_subtests):
    expected = set(selected) - {EXCLUDED, SKIPPED}
    subs = set(required_subtests)
    if len(selected) != 29 or len(set(selected)) != 29 or len(expected) != 27:
        raise ValueError('wrong prepared selection')
    if len(required_subtests) != 35 or len(subs) != 35:
        raise ValueError('duplicate or wrong required identities')
    identities = expected | {SKIPPED} | subs
    if any('/' not in t or t.rsplit('/', 1)[0] not in identities for t in subs):
        raise ValueError('required subtest lacks immediate parent')
    started, ended, paused, outputs = set(), {}, set(), {}
    package_started = False
    package_passes = 0
    for event in events:
        if not isinstance(event, dict) or event.get('Package') != PACKAGE:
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
                if started != identities or set(ended) != identities:
                    raise ValueError('premature package terminal')
                package_passes += 1
            elif action != 'output':
                raise ValueError('unexpected package action')
            continue
        if test not in identities:
            raise ValueError('unexpected or Unix-excluded test')
        if action == 'run':
            if test in started:
                raise ValueError('duplicate run')
            if '/' in test:
                parent = test.rsplit('/', 1)[0]
                if parent not in started or parent in ended or parent in paused:
                    raise ValueError('child outside immediate parent lifecycle')
            started.add(test)
        else:
            if test not in started or test in ended:
                raise ValueError('event outside active test lifecycle')
            if action == 'output':
                if not isinstance(event.get('Output'), str):
                    raise ValueError('invalid test output')
                outputs[test] = outputs.get(test, '') + event['Output']
            elif action in ('pass', 'skip'):
                if test in paused:
                    raise ValueError('terminal while paused')
                if (test == SKIPPED and action != 'skip') or (test != SKIPPED and action != 'pass'):
                    raise ValueError('unexpected skip or platform disposition')
                if any(t.startswith(test + '/') and t not in ended for t in started):
                    raise ValueError('parent terminal before child')
                ended[test] = action
            elif action == 'pause':
                if test in paused:
                    raise ValueError('duplicate pause')
                paused.add(test)
            elif action == 'cont':
                if test not in paused:
                    raise ValueError('cont without pause')
                paused.remove(test)
            else:
                raise ValueError('unexpected test action')
    if started != identities or set(ended) != identities or package_passes != 1:
        raise ValueError('incomplete stream or package result')
    if SKIP_REASON not in outputs.get(SKIPPED, '').splitlines() and not any(
            line.strip().endswith(': ' + SKIP_REASON) for line in outputs.get(SKIPPED, '').splitlines()):
        raise ValueError('missing original explicit Windows skip reason')
    roots_pass = sum('/' not in t and a == 'pass' for t, a in ended.items())
    subs_pass = sum('/' in t and a == 'pass' for t, a in ended.items())
    pass_identities = sum(a == 'pass' for a in ended.values())
    skip_count = sum(a == 'skip' for a in ended.values())
    terminals = len(ended) + package_passes
    if (roots_pass, subs_pass, pass_identities, skip_count, terminals) != (27, 35, 62, 1, 64):
        raise ValueError('independent terminal accounting mismatch')
    return {'applicable_top_pass': roots_pass, 'explicit_platform_skip': SKIPPED,
            'unix_excluded': EXCLUDED, 'subtest_pass': subs_pass,
            'pass_test_identities': pass_identities, 'skip_test_identities': skip_count,
            'package_pass': package_passes, 'terminal_events': terminals,
            'native_execution_claim': False}


if __name__ == '__main__':
    profile = json.loads(Path(sys.argv[1]).read_text())
    events = [json.loads(line) for line in Path(sys.argv[2]).read_text().splitlines()]
    print(json.dumps(validate(events, profile['selected_roots'], profile['required_subtests']), indent=2))
