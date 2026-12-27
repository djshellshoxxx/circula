"""Preparation contract checker, not an attester or native execution engine.

Inputs are untrusted declarations. Passing this checker proves shape and
consistency only; original source/runtime/RAW measurements need separate review.
No process, network, filesystem mutation or Windows API is used by validate().
"""
import re
from pathlib import PureWindowsPath

PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
SKIP = 'TestBackupRetentionRefusesSymlinks'
EXCLUDED = 'TestAcquireLockDoesNotFollowSymlink'


def require(condition, message):
    if not condition:
        raise ValueError(message)


def same(actual, expected):
    if type(actual) is not type(expected):
        return False
    if type(expected) is dict:
        return actual.keys() == expected.keys() and all(same(actual[k], value) for k, value in expected.items())
    if type(expected) is list:
        return len(actual) == len(expected) and all(same(a, b) for a, b in zip(actual, expected))
    return actual == expected


def validate_events(events, contract):
    require(type(events) is list and events, 'events required')
    selected = contract['selected_roots']
    subs = contract['required_subtests']
    identities = (set(selected) - {EXCLUDED}) | set(subs)
    require(len(selected) == len(set(selected)) == 36 and len(subs) == len(set(subs)) == 37, 'contract identities')
    require(all(t.rsplit('/', 1)[0] in identities for t in subs), 'subtest parent')
    started, ended, paused, outputs = set(), {}, set(), {}
    package_started = False
    package_passed = False
    output_chunks = []
    for event in events:
        require(type(event) is dict and event.get('Package') == PACKAGE, 'package identity')
        require(not package_passed, 'event after package terminal')
        action, name = event.get('Action'), event.get('Test')
        require('Test' not in event or (type(name) is str and bool(name)), 'present Test must be nonempty text')
        require(package_started or (action == 'start' and not name), 'initial package start')
        require(action != 'fail', 'failure event')
        if action == 'output':
            output = event.get('Output')
            require(type(output) is str, 'output text')
            require(not any(m in output.lower() for m in ('data race', 'fatal error:', 'panic:')), 'runtime diagnostic')
            output_chunks.append(output)
        if not name:
            if action == 'start':
                require(not package_started, 'duplicate package start')
                package_started = True
            elif action == 'pass':
                require(started == identities and set(ended) == identities and not paused, 'incomplete identities')
                package_passed = True
            else:
                require(action == 'output', 'package action')
            continue
        require(name in identities, 'unexpected or excluded identity')
        if action == 'run':
            require(name not in started, 'duplicate run')
            if '/' in name:
                parent = name.rsplit('/', 1)[0]
                require(parent in started and parent not in ended and parent not in paused, 'child lifecycle')
            started.add(name)
            continue
        require(name in started and name not in ended, 'test lifecycle')
        if action == 'output':
            outputs[name] = outputs.get(name, '') + event['Output']
        elif action in ('pass', 'skip'):
            require(name not in paused, 'terminal while paused')
            require(action == ('skip' if name == SKIP else 'pass'), 'unexpected platform disposition')
            require(not any(t.startswith(name + '/') and t not in ended for t in started), 'parent before child terminal')
            ended[name] = action
        elif action == 'pause':
            require(name not in paused, 'duplicate pause')
            paused.add(name)
        elif action == 'cont':
            require(name in paused, 'continuation without pause')
            paused.remove(name)
        else:
            raise ValueError('unexpected action')
    require(package_passed and started == identities and set(ended) == identities, 'missing package/identities')
    require(not any(m in ''.join(output_chunks).lower() for m in ('data race', 'fatal error:', 'panic:')), 'split runtime diagnostic')
    reason = 'symlink privileges vary on Windows'
    require(any(line.strip() == reason or line.strip().endswith(': ' + reason) for line in outputs.get(SKIP, '').splitlines()), 'original skip reason')
    counts = (sum('/' not in n and a == 'pass' for n, a in ended.items()),
              sum('/' in n and a == 'pass' for n, a in ended.items()),
              sum(a == 'pass' for a in ended.values()), sum(a == 'skip' for a in ended.values()), len(ended) + 1)
    require(counts == (34, 37, 71, 1, 73), 'terminal accounting')
    return {'PASS_identities': 71, 'PASS_roots': 34, 'PASS_subtests': 37, 'original_skip': 1, 'package_PASS': 1, 'terminals': 73}


def validate(record, contract):
    require(type(record) is dict, 'record object')
    require(same(record.get('schema'), contract['schema']), 'schema')
    require(same(record.get('source'), contract['source']), 'exact combined source contract')
    require(same(record.get('mode'), contract['mode']), 'explicit target/mode')
    require(same(record.get('bounds'), contract['bounds']), 'cooperative bounds')
    require(same(record.get('claims'), contract['claims']), 'overbroad qualification claim')
    require(record.get('controls') == ['positive', 'descendant', 'deadline', 'output'], 'four process controls required')
    require(record.get('final_mismatches') == {'source': [], 'inputs': [], 'sdk': []}, 'integrity mismatches')
    require(record.get('exit') == 0 and type(record.get('exit')) is int and record.get('stderr_bytes') == 0 and type(record.get('stderr_bytes')) is int, 'runtime exit/stderr')
    root = PureWindowsPath(record.get('source_root', ''))
    require(root.is_absolute() and bool(root.drive) and not str(root).startswith('\\\\'), 'local absolute Windows source root')
    env = record.get('environment', {})
    bindings = {'GOMOD': root / 'go.mod', 'GIT_DIR': root / '.git', 'GIT_WORK_TREE': root, 'GIT_INDEX_FILE': root / '.git' / 'index'}
    require(all(type(env.get(k)) is str and PureWindowsPath(env[k]) == value for k, value in bindings.items()), 'root module/Git binding')
    require(env.get('GOFLAGS') == '-buildvcs=true -mod=readonly -p=2' and env.get('CGO_ENABLED') == '0' and env.get('normal_git_config') is True, 'stamping/CGO/config')
    require('GIT_CONFIG_NOSYSTEM' not in env, 'system configuration suppression')
    for key in ('GIT_CONFIG_SYSTEM', 'GIT_CONFIG_GLOBAL'):
        if key in env:
            require(type(env[key]) is str and bool(env[key]), 'configuration pointer text')
            base=env[key].replace('\\','/').rstrip('/').rsplit('/',1)[-1].rstrip(' .').split(':',1)[0].split('.',1)[0].upper()
            require(env[key].lower().replace('\\','/')!='/dev/null' and base!='NUL', 'null configuration suppression')
    require(PureWindowsPath(record.get('compile_cwd', '')) == root, 'compile cwd')
    require(PureWindowsPath(record.get('runtime_cwd', '')) == root / 'cmd' / 'circula', 'retained runtime package cwd')
    head = record.get('private_head', '')
    require(type(head) is str and re.fullmatch('[0-9a-f]{40}', head) is not None and head != contract['source']['main'], 'private head')
    build = record.get('buildinfo', {})
    require(build.get('GoVersion') == 'go1.26.12', 'Go version')
    settings = build.get('Settings', {})
    required = {'GOOS': 'windows', 'GOARCH': 'amd64', 'CGO_ENABLED': '0', 'vcs': 'git', 'vcs.revision': head, 'vcs.modified': 'false'}
    require(all(settings.get(k) == v for k, v in required.items()) and '-race' not in settings, 'normal PE metadata stamps')
    go_list = record.get('go_list', {})
    require(not go_list.get('Error') and not go_list.get('Incomplete'), 'incomplete/error GoList')
    require(go_list.get('Name') == 'main' and go_list.get('ImportPath') == PACKAGE and PureWindowsPath(go_list.get('Dir', '')) == root / 'cmd' / 'circula', 'GoList package binding')
    for field, obligations in contract['go_list'].items():
        values = go_list.get(field)
        require(type(values) is list and all(type(v) is str for v in values) and len(values) == len(set(values)), 'GoList array')
        require(set(obligations['require']).issubset(values) and not set(obligations['exclude']).intersection(values), 'GoList source selection')
    module = go_list.get('Module', {})
    require(module.get('Main') is True and module.get('Path') == 'github.com/djshellshoxxx/circula' and PureWindowsPath(module.get('Dir', '')) == root and PureWindowsPath(module.get('GoMod', '')) == root / 'go.mod' and module.get('GoVersion') == '1.26.12' and 'Replace' not in module, 'GoList module binding')
    require(same(record.get('trace'), contract['trace']), 'TRACE reuse/freshness')
    summary = validate_events(record.get('events'), contract)
    return {'status': 'CONSISTENT_DECLARATIONS_ONLY_NOT_NATIVE_QUALIFICATION', 'summary': summary, 'authenticity_verified': False, 'processes_executed': 0}
