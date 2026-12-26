"""Strict JSON oracle for the seven new supplemental Windows identities."""
PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'


def validate(events, roots, subtests):
    if len(roots) != 3 or len(set(roots)) != 3 or len(subtests) != 4 or len(set(subtests)) != 4:
        raise ValueError('wrong unique identity profile')
    expected = set(roots) | set(subtests)
    started, passed = set(), set()
    package_started = package_passed = False
    for e in events:
        if package_passed or e.get('Package') != PACKAGE:
            raise ValueError('wrong package or events after completion')
        action, test = e.get('Action'), e.get('Test')
        if not package_started:
            if action != 'start' or test:
                raise ValueError('missing package start')
            package_started = True
            continue
        if action in ('skip', 'fail'):
            raise ValueError('no skips or failures allowed')
        if not test:
            if action == 'pass':
                if started != expected or passed != expected:
                    raise ValueError('missing test identities')
                package_passed = True
            elif action != 'output':
                raise ValueError('unexpected package action')
            continue
        if test not in expected:
            raise ValueError('unexpected test')
        if action == 'run':
            parent = test.split('/')[0]
            if test in started or ('/' in test and (parent not in started or parent in passed)):
                raise ValueError('invalid test lifecycle')
            started.add(test)
        elif action == 'pass':
            if test not in started or test in passed or any(t.startswith(test + '/') and t not in passed for t in started):
                raise ValueError('invalid terminal lifecycle')
            passed.add(test)
        elif action not in ('output', 'pause', 'cont'):
            raise ValueError('unexpected test action')
    if not package_passed:
        raise ValueError('incomplete package')
    return {'top_pass': 3, 'sub_pass': 4, 'skip': 0, 'package_pass': 1,
            'native_execution_claim': False}
