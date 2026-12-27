"""Passive original-evidence verifier. Never imports or executes artifact code."""
import hashlib
import json
import math
from pathlib import Path, PurePosixPath, PureWindowsPath
import re
import struct
import zipfile

MAIN = '92e00eb4d805d62d62c84956b86c43b3b71a4350'
MAIN_TREE = '4257381893b828d1a0e14989bb2c81bd3ca9cfcd'
PRETRACE = '479486432b510561974c956a48d0ef79783bdd3a'
FINAL = '711dadb7c09af8cb98a7990173c243b922cebc7c'
WORKFLOW = '.github/workflows/circula-backup216-main-windows-controller-v2.yml'
PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
TRACE_SHA = '24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67'
EXCLUDED = 'TestAcquireLockDoesNotFollowSymlink'
SKIP = 'TestBackupRetentionRefusesSymlinks'


def require(ok, message):
    if not ok:
        raise ValueError(message)


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def normalized(name):
    require(type(name) is str and '\0' not in name, 'invalid path text')
    name = name.replace('\\', '/')
    parts = PurePosixPath(name).parts
    require(parts and not name.startswith('/') and not PureWindowsPath(name).drive and
            all(p not in ('', '.', '..') for p in parts), 'unsafe evidence path')
    return '/'.join(parts)


def object_id(kind, raw):
    return hashlib.sha1(kind.encode() + b' ' + str(len(raw)).encode() + b'\0' + raw).hexdigest()


def tree_id(entries):
    root = {}
    for name, value in entries.items():
        parts = normalized(name).split('/')
        node = root
        for part in parts[:-1]:
            node = node.setdefault(part, {})
            require(type(node) is dict, 'tree leaf collision')
        require(parts[-1] not in node, 'duplicate tree leaf')
        node[parts[-1]] = (value['mode'], value['sha'])
    def visit(node):
        rows = []
        for name, value in node.items():
            branch = type(value) is dict
            mode, oid = ('40000', visit(value)) if branch else value
            rows.append((name.encode() + (b'/' if branch else b''),
                         mode.encode() + b' ' + name.encode() + b'\0' + bytes.fromhex(oid)))
        return object_id('tree', b''.join(raw for _, raw in sorted(rows)))
    return visit(root)


def parse_pe(raw):
    require(type(raw) is bytes and 64 <= len(raw) <= 256 * 1024 ** 2 and raw[:2] == b'MZ', 'bounded DOS PE input')
    pe = struct.unpack_from('<I', raw, 60)[0]
    require(64 <= pe and pe + 24 <= len(raw) and raw[pe:pe+4] == b'PE\0\0', 'PE signature bounds')
    machine, count, _, _, _, optional, _ = struct.unpack_from('<HHIIIHH', raw, pe+4)
    opt = pe + 24
    end = opt + optional + 40 * count
    require(machine == 0x8664 and 0 < count <= 96 and optional >= 112 and end <= len(raw), 'PE32+ amd64 header')
    require(struct.unpack_from('<H', raw, opt)[0] == 0x20b, 'PE optional magic')
    base = struct.unpack_from('<Q', raw, opt+24)[0]
    ranges, eligible = [], []
    for n in range(count):
        off = opt + optional + 40*n
        virtual_size, address, size, position = struct.unpack_from('<IIII', raw, off+8)
        flags = struct.unpack_from('<I', raw, off+36)[0]
        require(position <= len(raw) and size <= len(raw)-position, 'PE raw section bounds')
        if not size:
            continue
        require(position >= end and not any(position < b and position+size > a for a, b in ranges), 'PE raw overlap')
        ranges.append((position, position+size))
        if virtual_size and address and flags & ~0x600000 == 0xc0000040:
            eligible.append((raw[position:position+min(size, virtual_size)], base+address))
    require(eligible, 'Go initialized writable data section')
    data, address = eligible[0]
    offsets, pos = [], 0
    while True:
        pos = data.find(b'\xff Go buildinf:', pos)
        if pos < 0: break
        if (address+pos) % 16 == 0: offsets.append(pos)
        pos += 1
    require(len(offsets) == 1, 'one aligned Go metadata header')
    data = data[offsets[0]:]
    require(len(data) >= 32 and data[14] == 8 and data[15] & 2 and not data[15] & ~3, 'Go inline metadata flags')
    def string(pos):
        size = 0
        for index in range(10):
            require(pos < len(data), 'metadata varint truncated')
            part = data[pos]
            pos += 1
            require(index < 9 or part <= 1, 'metadata uint64 overflow')
            size |= (part & 127) << (7*index)
            if part < 128:
                break
        else:
            raise ValueError('metadata varint overlong')
        require(size <= len(data)-pos, 'metadata string truncated')
        return data[pos:pos+size], pos+size
    version, pos = string(32)
    framed, pos = string(pos)
    require(len(framed) >= 33 and framed[-17:-16] == b'\n', 'Go module binary framing')
    return {'GoVersion': version.decode('utf-8'), 'module_text': framed[16:-16].decode('utf-8')}


def buildinfo(text, head, header=True):
    lines = text.splitlines()
    if header:
        require(lines and lines[0].endswith(': go1.26.12'), 'native SDK binary Go version')
        lines = lines[1:]
    rows, settings, paths, modules = [], {}, [], []
    for line in lines:
        line = line.strip()
        if not line:
            continue
        rows.append(line)
        fields = line.split('\t')
        if fields[0] == 'path': paths.append(fields[1:])
        if fields[0] == 'mod': modules.append(fields[1:])
        require(fields[0] != '=>', 'replacement module')
        if fields[0] == 'build':
            require(len(fields) == 2 and '=' in fields[1], 'build setting syntax')
            key, value = fields[1].split('=', 1)
            require(key not in settings, 'duplicate build setting')
            settings[key] = value
    require(len(paths) == 1 and paths[0] in ([PACKAGE], [PACKAGE+'.test']), 'binary package path')
    require(len(modules) == 1 and modules[0] and modules[0][0] == 'github.com/djshellshoxxx/circula', 'binary root module')
    expected = {'GOOS': 'windows', 'GOARCH': 'amd64', 'CGO_ENABLED': '0', 'vcs': 'git', 'vcs.revision': head, 'vcs.modified': 'false'}
    require(all(settings.get(k) == v for k, v in expected.items()) and '-race' not in settings, 'binary clean native normal stamp')
    return {'rows': rows, 'settings': settings}


def events_summary(events, contract):
    roots, subs = contract['selected_roots'], contract['required_subtests']
    require(len(roots) == len(set(roots)) == 36 and len(subs) == len(set(subs)) == 37, 'expected selection')
    identities = (set(roots)-{EXCLUDED}) | set(subs)
    started, ended, paused, output = set(), {}, set(), {}
    chunks, package_started, package_done = [], False, False
    for event in events:
        require(type(event) is dict and event.get('Package') == PACKAGE and not package_done, 'package event binding')
        action, name = event.get('Action'), event.get('Test')
        require('Test' not in event or type(name) is str and bool(name), 'malformed present Test')
        require(package_started or action == 'start' and 'Test' not in event, 'package start first')
        require(action != 'fail', 'failure terminal')
        if action == 'output':
            require(type(event.get('Output')) is str, 'output text')
            chunks.append(event['Output'])
        if name is None:
            if action == 'start':
                require(not package_started, 'duplicate package start')
                package_started = True
            elif action == 'pass':
                require(started == identities and set(ended) == identities and not paused, 'early package terminal')
                package_done = True
            else: require(action == 'output', 'package action')
            continue
        require(name in identities, 'unexpected/excluded test')
        if action == 'run':
            require(name not in started, 'duplicate run')
            if '/' in name:
                parent = name.rsplit('/', 1)[0]
                require(parent in started and parent not in ended and parent not in paused, 'immediate parent lifecycle')
            started.add(name)
            continue
        require(name in started and name not in ended, 'test event lifecycle')
        if action == 'output': output[name] = output.get(name, '') + event['Output']
        elif action == 'pause':
            require(name not in paused, 'duplicate pause'); paused.add(name)
        elif action == 'cont':
            require(name in paused, 'continuation without pause'); paused.remove(name)
        elif action in ('pass', 'skip'):
            require(name not in paused and action == ('skip' if name == SKIP else 'pass'), 'test disposition')
            require(not any(n.startswith(name+'/') and n not in ended for n in started), 'parent before child terminal')
            ended[name] = action
        else: raise ValueError('test action')
    require(package_done and set(ended) == identities, 'incomplete original stream')
    require(not any(mark in ''.join(chunks).lower() for mark in ('data race', 'panic:', 'fatal error:')), 'split runtime diagnostic')
    require(any(line.strip() == 'symlink privileges vary on Windows' or line.strip().endswith(': symlink privileges vary on Windows')
                for line in output.get(SKIP, '').splitlines()), 'original Windows skip reason')
    passes = [n for n, value in ended.items() if value == 'pass']
    require(sum('/' not in n for n in passes) == 34 and sum('/' in n for n in passes) == 37 and len(passes) == 71, 'PASS accounting')
    return {'PASS_roots': 34, 'PASS_subtests': 37, 'PASS_identities': 71, 'original_SKIP': 1, 'package_PASS': 1,
            'terminal_events': 73, 'pass_names': sorted(passes), 'run_names': sorted(started)}


class BaseVerifier:
    def __init__(self, evidence, expected_request, run, jobs):
        self.root = Path(evidence).resolve()
        self.expected = expected_request
        self.api_run, self.jobs = run, jobs
        self.checks, self.facts = [], {}

    def read(self, name):
        name = normalized(name)
        path = self.root.joinpath(*name.split('/'))
        require(path.is_file() and not path.is_symlink() and path.resolve().is_relative_to(self.root), 'missing/nonregular evidence: '+name)
        require(not any(p.is_symlink() for p in path.parents if p.is_relative_to(self.root)), 'symlink evidence ancestor')
        require(path.stat().st_size <= 256*1024**2, 'individual evidence read bound')
        return path.read_bytes()

    def data(self, name): return json.loads(self.read(name))

    def check(self, name, function):
        try:
            value = function()
            self.checks.append({'name': name, 'ok': True})
            if value is not None: self.facts[name] = value
        except (OSError, ValueError, KeyError, TypeError, IndexError, AttributeError, AssertionError, struct.error, zipfile.BadZipFile) as exc:
            self.checks.append({'name': name, 'ok': False, 'error': type(exc).__name__+': '+str(exc)})




    def receipt(self, receipt, prefix='', aggregate=False, expected_ok=True):
        require(type(receipt) is dict, 'receipt object')
        for stream in ('stdout', 'stderr'):
            entry = receipt[stream]
            raw = self.read((prefix+'/' if prefix else '')+entry['file'])
            require(len(raw) == entry['bytes'] and sha(raw) == entry['sha256'], 'complete RAW receipt '+stream)
        require(receipt['job_assigned'] is True and receipt['job_empty_confirmed'] is True and receipt['cleanup_errors'] == [], 'JobObject assignment/empty cleanup')
        require(receipt['spawn_assignment_window'] is True and receipt['poll_seconds'] == .2, 'honest assignment/poll bounds')
        require(receipt['admission']['disk'] >= 1<<30 and receipt['admission']['memory'] >= 7<<29, 'child admission')
        require(receipt['minima']['disk'] >= 1<<29 and receipt['minima']['memory'] >= 2<<30, 'child observed minima')
        require(receipt['final_capacity']['disk'] >= 1<<29 and receipt['final_capacity']['memory'] >= 2<<30, 'final observed capacity')
        require(type(receipt['seconds']) in (float,int) and math.isfinite(receipt['seconds']) and receipt['seconds'] >= 0, 'finite duration')
        if expected_ok:
            require(receipt['ok'] is True and receipt['exit'] == 0 and receipt['error'] is None, 'child success')
            require(receipt['stdout']['bytes']+receipt['stderr']['bytes'] <= receipt['output_budget'], 'final RAW budget')
        return receipt

    def receipts(self):
        rows = self.data('receipts.json')
        require(type(rows) is list and rows, 'command receipt list')
        for index, row in enumerate(rows):
            prefix = 'command-%03d'%index
            original = self.data(prefix+'/receipt.json')
            self.receipt(original, prefix, expected_ok=row.get('ok') is True)
            restored = dict(row)
            restored.pop('command', None); restored.pop('original_command_directory', None)
            restored = dict(restored, **{field: dict(row[field], file=PureWindowsPath(row[field]['file']).name) for field in ('stdout','stderr')})
            require(restored == original, 'aggregate/original receipt reconciliation')
            require(normalized(row['stdout']['file']) == prefix+'/stdout.raw' and normalized(row['stderr']['file']) == prefix+'/stderr.raw', 'RAW path command binding')
        self.rows = rows
        return {'commands': len(rows), 'original_receipts_and_raw_bound': True,
                'failed_commands': [i for i,r in enumerate(rows) if r.get('ok') is not True]}

    @staticmethod
    def command(row):
        command = list(row.get('command', row.get('argv',[])))
        if command and PureWindowsPath(command[0]).name.lower() == 'go.exe': command[0] = 'go'
        return command

    def raw_for(self, row): return self.read(row['stdout']['file']).decode('utf-8').rstrip('\r\n')

    def commands_matching(self, prefix):
        rows = self.rows if hasattr(self,'rows') else self.data('receipts.json')
        return [r for r in rows if self.command(r)[:len(prefix)] == list(prefix)]

    def source(self):
        request = self.expected
        main = {e['path']: {k:e[k] for k in ('mode','type','sha')} for e in self.data('inputs/main-tree.json')['tree'] if e['type'] != 'tree'}
        delta = [e for e in self.data('inputs/path-matrix.json') if e['candidate'] != e['base'] and e['path'] != 'docs/TRACEABILITY.md']
        require(len(main) == 2711 and tree_id(main) == MAIN_TREE and len(delta) == 33 and sum(e['main'] is not None for e in delta) == 15, 'complete main+delta source maps')
        union = dict(main)
        for entry in delta:
            name = entry['path']; raw = self.read('inputs/payloads/'+name)
            require(object_id('blob',raw) == entry['candidate']['sha'] and entry['main'] == entry['base'], 'payload/original-main preimage metadata')
            if entry['main']: require(object_id('blob',self.read('inputs/preimages/'+name)) == entry['main']['sha'], 'preimage blob')
            union[name] = entry['candidate']
        require(len(union) == 2729 and tree_id(union) == PRETRACE, 'preTRACE tree rederived')
        newer = self.data('inputs/union-proof.json')['main_only_changed']
        require(len(newer) == len(set(newer)) == 28 and all(union[n] == main[n] for n in newer), '28 current-main preservation')
        trace = self.read('inputs/generated-TRACEABILITY.md')
        require(len(trace) == 332920 and sha(trace) == TRACE_SHA and self.read('generated/TRACEABILITY.md') == trace, 'verbatim original TRACE')
        final = dict(union); final['docs/TRACEABILITY.md'] = dict(final['docs/TRACEABILITY.md'], sha=object_id('blob',trace))
        require(tree_id(final) == FINAL, 'final tree independently rederived')
        observed = self.data('observed-final-tree.json')
        require(observed['tree'] == FINAL and observed['generator_write_commands'] == 0 and observed['freshness_commands'] == 1 and observed['head_argument'] == MAIN, 'actual reuse0/check1 record')
        before = self.data('baseline-before-manifest.json'); pre = self.data('pretrace-manifest.json'); after = self.data('candidate-final-manifest.json')
        for values, expected in ((before,main),(pre,union),(after,final)):
            require(set(values) == set(expected), 'complete observed source manifest')
            require(all(values[n]['git_blob'] == e['sha'] and values[n]['git_mode'] == e['mode'] for n,e in expected.items()), 'observed byte-manifest Git metadata')
        for entry in delta:
            name = entry['path']; raw = self.read('inputs/payloads/'+name)
            actual = {'bytes':len(raw),'sha256':sha(raw),'git_blob':entry['candidate']['sha'],'git_mode':entry['candidate']['mode']}
            require(pre[name] == actual and after[name] == actual, 'actual changed payload source bytes in pre/final manifests')
            if entry['main']:
                old = self.read('inputs/preimages/'+name)
                require(before[name] == {'bytes':len(old),'sha256':sha(old),'git_blob':entry['main']['sha'],'git_mode':entry['main']['mode']}, 'actual baseline preimage bytes')
        require(after['docs/TRACEABILITY.md'] == {'bytes':len(trace),'sha256':sha(trace),'git_blob':object_id('blob',trace),'git_mode':final['docs/TRACEABILITY.md']['mode']}, 'actual final TRACE bytes')
        for name in self.expected['main_input_paths']:
            raw = self.read('inputs/main-inputs/'+name)
            require(before[name]['bytes'] == len(raw) and before[name]['sha256'] == sha(raw) and before[name]['git_blob'] == object_id('blob',raw), 'actual six baseline current-main input bytes')
        changed = {e['path'] for e in delta}|{'docs/TRACEABILITY.md'}
        require(all(after[n] == before[n] for n in main if n not in changed), 'all outside-delta observed byte hashes preserved')
        candidate = self.data('candidate-commit.json')
        require(candidate['tree'] == FINAL and candidate['parent'] == MAIN and candidate['published'] is False and re.fullmatch('[0-9a-f]{40}',candidate['head']), 'private MAIN child commit')
        self.head = candidate['head']; self.final_map = final
        rawmaps = []
        for row in self.commands_matching(['git','ls-tree','-r','-z']):
            entries = {}
            for entry in self.raw_for(row).split('\0'):
                if entry:
                    metadata,name = entry.split('\t',1); mode,kind,oid = metadata.split()
                    require(name not in entries,'duplicate original tree leaf');entries[name]={'mode':mode,'type':kind,'sha':oid}
            rawmaps.append(entries)
        require(main in rawmaps and final in rawmaps, 'original Git full tree stdout for MAIN and final')
        require(any(self.raw_for(r) == MAIN for r in self.commands_matching(['git','show','-s','--format=%P','HEAD'])), 'original sole-parent observation')
        return {'main_leaves':2711,'payloads':33,'preimages':15,'final_leaves':2729,'main_only_preserved':28,'final_tree':FINAL,'private_head':self.head,
                'full_source_bytes_not_uploaded':'Source byte measurements are controller manifests cross-checked with original Git stdout; verifier rederives Git trees from complete metadata and retained changed/input bytes.'}




    def controls(self):
        controls=self.data('native-controls/controls.json');require(list(controls)==['positive','descendant','timeout','output'],'four actual process controls')
        facts={}
        for mode,row in controls.items():
            prefix='native-controls/'+mode;original=self.data(prefix+'/receipt.json');require(row==original,'original control receipt')
            self.receipt(row,prefix,expected_ok=mode in ('positive','descendant'))
            raw=self.read(prefix+'/'+row['stdout']['file']);require(b'NATIVE_CONTROL_READY' in raw and row['stderr']['bytes']==0,'control helper readiness')
            if mode in ('timeout','output'):
                expected='child deadline exceeded' if mode=='timeout' else 'combined RAW output budget exceeded'
                require(row['ok'] is False and expected in (row['error'] or ''),'expected negative control reason')
            require(row['output_budget']==(1024 if mode=='output' else 128*1024**2),'control output budget')
            facts[mode]={'ok':row['ok'],'error':row['error'],'final_capacity':row['final_capacity'],'complete_stdout_bytes':row['stdout']['bytes']}
        require(self.read('native-controls/descendant-marker.txt'),'descendant readiness marker retained')
        return {'controls':facts,'descendant_postcleanup_stability':'Inferred from exact reviewed control source and successful controls artifact; no independent before/after heartbeat snapshots are emitted.',
                'terminal_only_failure_branches':'Not native-covered merely by these four controls; new final size/capacity observations are emitted, but terminal-only abort branches require separately observed native conditions.'}


SDK_PATHS = ('VERSION','go.env','bin/go.exe','bin/gofmt.exe','pkg/tool/windows_amd64/compile.exe','pkg/tool/windows_amd64/link.exe','pkg/tool/windows_amd64/asm.exe')
READINESS_PACKAGE = 'qualification/formatter-readiness'
FORMATTER_PINS = ('src/cmd/go/internal/tool/tool.go','src/cmd/test2json/main.go','src/cmd/internal/test2json/test2json.go','src/cmd/go/internal/work/build.go','src/cmd/go/internal/cache/cache.go')


def windows_path(text):
    require(type(text) is str and text == text.strip() and text and not any(ord(c) < 32 for c in text) and '"' not in text, 'single unquoted Windows path')
    path = PureWindowsPath(text)
    require(path.is_absolute() and path.drive and not str(path).startswith('\\\\') and '..' not in path.parts, 'local absolute Windows path')
    return path


def formatter_records(text):
    rows, settings, paths = [], {}, []
    for line in text.splitlines():
        line = line.strip()
        if not line: continue
        rows.append(line); fields = line.split('\t')
        if fields[0] == 'path': paths.append(fields[1:])
        elif fields[0] == 'build':
            require(len(fields) == 2 and '=' in fields[1], 'formatter build setting syntax')
            key, value = fields[1].split('=', 1)
            require(key not in settings, 'formatter duplicate setting'); settings[key] = value
        else: raise ValueError('formatter must have only standard SDK path/build records')
    require(paths == [['cmd/test2json']], 'formatter cmd/test2json source identity')
    require(all(settings.get(k) == v for k,v in {'GOOS':'windows','GOARCH':'amd64','CGO_ENABLED':'0'}.items()) and '-race' not in settings, 'formatter native normal CGO0 mode')
    return {'rows': rows, 'settings': settings}


def readiness_events(raw):
    require(type(raw) is bytes and len(raw) <= 16384, 'bounded readiness RAW')
    events = [json.loads(line) for line in raw.decode().splitlines()]
    require(0 < len(events) <= 16, 'bounded readiness event count')
    ran = passed = package = False; chunks = []
    for index, event in enumerate(events):
        require(type(event) is dict and event.get('Package') == READINESS_PACKAGE and not package, 'readiness package/lifecycle')
        action, name = event.get('Action'), event.get('Test')
        require('Test' not in event or name == 'TestFormatterReadiness', 'readiness fixture identity')
        if action == 'start': require(index == 0 and name is None, 'readiness initial start')
        else:
            require(index > 0 and events[0].get('Action') == 'start', 'readiness start first')
            if action == 'run': require(not ran and name == 'TestFormatterReadiness', 'readiness run'); ran = True
            elif action == 'output':
                require(type(event.get('Output')) is str and (not name or ran and not passed), 'readiness output lifecycle'); chunks.append(event['Output'])
            elif action == 'pass':
                if name: require(ran and not passed, 'readiness test PASS'); passed = True
                else: require(ran and passed, 'readiness package PASS'); package = True
            else: raise ValueError('readiness unknown/failure action')
    require(ran and passed and package and not any(s in ''.join(chunks).lower() for s in ('panic:','fatal error:','data race')), 'readiness complete diagnostic-free lifecycle')
    return {'status':'FORMATTER_FUNCTIONAL_READY','fixture_test_PASS':1,'package_PASS':1,'product_tests':0,'events':len(events)}


class Verifier(BaseVerifier):
    def __init__(self, evidence, expected_request_bytes, run, jobs, jobs_page2,
                 artifacts, artifacts_page2, identity, contract, archive, log):
        require(type(expected_request_bytes) is bytes, 'exact expected OPEN request bytes required')
        super().__init__(evidence, json.loads(expected_request_bytes), run, jobs)
        self.expected_bytes = expected_request_bytes
        self.jobs_page2, self.artifacts, self.artifacts_page2 = jobs_page2, artifacts, artifacts_page2
        self.identity, self.contract = identity, contract
        self.archive, self.log = Path(archive), Path(log)

    def api(self):
        ident, run = self.identity, self.api_run
        require(ident['run_id'] == self.contract['target_original_run'] and ident['launch_head'] == self.contract['target_launch_head'], 'frozen new V2 original launch/run')
        require(ident['job_id'] == self.contract['target_original_job'], 'frozen original V2 Windows job')
        require(type(ident['run_id']) is int and type(ident['job_id']) is int and type(ident['artifact_id']) is int and re.fullmatch('[0-9a-f]{40}',ident['launch_head']), 'explicit expected original native identities')
        require(run['id'] == ident['run_id'] and run['head_sha'] == ident['launch_head'] and run['head_branch'] == 'automation/circula-coordinator' and run['run_attempt'] == 1, 'original run identity/head/branch/attempt')
        require(run['repository']['full_name'] == 'djshellshoxxx/circula' and run['path'].split('@',1)[0] == WORKFLOW and run['event'] == 'push' and run['status'] == 'completed', 'original terminal run repository/workflow/event')
        require(self.jobs['total_count'] == len(self.jobs['jobs']) == 1 and self.jobs_page2['total_count'] == 1 and self.jobs_page2['jobs'] == [], 'complete original jobs pages')
        job = self.jobs['jobs'][0]
        require(job['id'] == ident['job_id'] and job['run_id'] == run['id'] and job['head_sha'] == run['head_sha'] and job['status'] == 'completed' and job['labels'] == ['windows-2022'], 'original terminal Windows job binding')
        require(self.artifacts['total_count'] == len(self.artifacts['artifacts']) == 1 and self.artifacts_page2['total_count'] == 1 and self.artifacts_page2['artifacts'] == [], 'complete original artifact pages')
        artifact = self.artifacts['artifacts'][0]
        require(artifact['id'] == ident['artifact_id'] and artifact['name'] == 'backup216-main-windows-controller-v2-evidence' and artifact['workflow_run']['id'] == run['id'] and artifact['workflow_run']['head_sha'] == run['head_sha'], 'original artifact/run binding')
        self.artifact = artifact
        self.facts['api_conclusion'], self.facts['job_conclusion'] = run.get('conclusion'), job.get('conclusion')
        self.facts['api_execution_step_success'] = any(s.get('name') == 'Execute exact native CGO0 retained normal selection' and s.get('conclusion') == 'success' for s in job.get('steps',[]))
        self.facts['api_upload_step_success'] = any(s.get('name') == 'Preserve all original evidence including failed attempts and retained PE' and s.get('conclusion') == 'success' for s in job.get('steps',[]))
        return {'run_id':run['id'],'head_sha':run['head_sha'],'job_id':job['id'],'artifact_id':artifact['id'],'conclusion':run.get('conclusion'),'status':'original terminal API data bound'}

    def transport(self):
        require(hasattr(self,'artifact'), 'verified original artifact API required')
        require(self.archive.is_file() and not self.archive.is_symlink() and self.archive.stat().st_size <= 512 << 20, 'bounded original ZIP')
        raw = self.archive.read_bytes()
        require(len(raw) == self.artifact['size_in_bytes'] and self.artifact['digest'] == 'sha256:' + sha(raw), 'original ZIP bytes/API digest')
        with zipfile.ZipFile(self.archive) as archive:
            entries = archive.infolist()
            require(len(entries) <= 10000 and all(not e.is_dir() and not (e.external_attr >> 16) & 0o170000 == 0o120000 for e in entries), 'bounded non-symlink file-only ZIP')
            names = [normalized(e.filename) for e in entries]
            require(len(set(names)) == len(names) and len({n.casefold() for n in names}) == len(names), 'unique normalized and Windows-case ZIP names')
            require(sum(e.file_size for e in entries) <= 1 << 30 and all(e.file_size <= 256 << 20 for e in entries), 'bounded ZIP expansion')
            require(archive.testzip() is None, 'original ZIP member CRC')
            require(set(names) == {str(p.relative_to(self.root)).replace('\\','/') for p in self.root.rglob('*') if p.is_file()}, 'original ZIP exact extraction inventory')
            require(all(archive.read(e) == self.read(normalized(e.filename)) for e in entries), 'original ZIP exact extracted bytes')
        retention_path = self.archive.parent/'original-manifest.json'
        require(retention_path.is_file() and retention_path.stat().st_size <= 4 << 20, 'bounded original retention manifest')
        retention_raw = retention_path.read_bytes(); retention = json.loads(retention_raw)
        require(retention['original_artifact_redownload'] is True and retention['not_RAW_reconstruction'] is True and retention['archive_bytes'] == len(raw) and retention['sha256'] == sha(raw) and retention['unique_CRC_members'] == len(names), 'original retention archive identity')
        retained = {normalized(e['path']):{k:e[k] for k in ('bytes','sha256')} for e in retention['files']}
        require(len(retention['files']) == len(retained) == len(names) and set(retained) == set(names), 'complete original retention manifest inventory')
        for name,value in retained.items():
            member = self.read(name); require(value == {'bytes':len(member),'sha256':sha(member)}, 'all original retention file hashes/bytes')
        require(self.log.is_file() and self.log.stat().st_size <= 16 << 20, 'bounded original job log')
        lograw = self.log.read_bytes()
        require(sha(lograw) == self.identity['job_log_sha256'] and len(lograw) == self.identity['job_log_bytes'], 'original job log exact expected identity')
        lines = lograw.decode('utf-8-sig').splitlines()
        require(any('qualify_windows.py source tools/' + self.expected['prefix'] in line for line in lines), 'log literal V2 controller invocation')
        require(any('go version go1.26.12 windows/amd64' in line for line in lines), 'log actual setup Go version')
        require(any('successfully finalized. Artifact ID ' + str(self.identity['artifact_id']) in line for line in lines), 'log original artifact finalization')
        return {'archive_sha256':sha(raw),'archive_bytes':len(raw),'members':len(names),'original_retention_manifest_sha256':sha(retention_raw),'original_retention_manifest_files':len(retained),'all_ZIP_extraction_retention_bytes_independently_hashed':True,'log_sha256':sha(lograw),'log_bytes':len(lograw),'log_lines':len(lines),'full_RAW_log_published':False}

    def manifest(self):
        value = self.data('evidence-manifest.json')
        observed = {normalized(n):v for n,v in value.items()}
        require(len(observed) == len(value), 'normalized manifest unique')
        actual = {str(p.relative_to(self.root)).replace('\\','/') for p in self.root.rglob('*') if p.is_file()} - {'evidence-manifest.json'}
        # The frozen controller excludes ANY path component named cache/modules/tmp,
        # not just the large output-root directories. Two legitimate source records
        # are therefore omitted from its native manifest although retained in ZIP.
        # Permit only those exact known paths, and independently bind BOTH bytes to
        # the frozen official input pin; do not silently ignore other omissions.
        omitted = {'inputs/Go-primary/src/cmd/go/internal/cache/cache.go',
                   'formatter-sdk-source/src/cmd/go/internal/cache/cache.go'}
        require(actual - set(observed) == omitted and not set(observed) - actual, 'exact original native-manifest two-cache-source omission policy')
        require(not any(n.split('/')[0] in ('cache','modules','tmp') for n in actual), 'excluded output-root directories absent')
        official = self.contract['pins']['Go-primary/src/cmd/go/internal/cache/cache.go']
        supplemental = {}
        for name in sorted(omitted):
            raw = self.read(name); require(sha(raw) == official, 'independent frozen official hash for omitted SDK cache source')
            supplemental[name] = {'bytes':len(raw),'sha256':sha(raw)}
        for name, item in observed.items():
            raw = self.read(name); require(item == {'bytes':len(raw),'sha256':sha(raw)}, 'native manifest exact bytes/hash: '+name)
        return {'original_native_manifest_files':len(observed),'sha256':sha(self.read('evidence-manifest.json')),
                'total_retained_files_including_manifest':len(actual)+1,'native_manifest_complete':False,
                'exact_source_derived_omissions_independently_bound':supplemental,
                'reviewer_complete_inventory_and_original_ZIP_cover_all_files':True}

    def inputs(self):
        require(self.read('inputs/request.json') == self.expected_bytes, 'exact executed OPEN request bytes')
        request, frozen = self.expected, self.contract
        require(sha(self.expected_bytes) == frozen['target_OPEN_request_sha256'], 'exact root-frozen executed OPEN bytes')
        require(frozen['schema'] == 'passive-v2-frozen-contract-1' and len(frozen['pins']) == 85, 'frozen final V2 verifier contract')
        require(request['status'] == 'OPEN' and request['launch_authorized'] is True and request['independent_review_sha256'] == self.identity['independent_review_sha256'] and re.fullmatch('[0-9a-f]{64}',request['independent_review_sha256']), 'reviewed explicit OPEN authorization')
        mutable = set(frozen['mutable_open_fields'])
        require(set(request) == set(frozen['prepared_request']) and all(request[k] == v for k,v in frozen['prepared_request'].items() if k not in mutable) and request['pins'] == frozen['pins'], 'only root-authorized OPEN authority fields differ from final frozen preparation')
        hashes = {'request.json':sha(self.expected_bytes)}
        for name, value in frozen['pins'].items():
            hashes[name] = sha(self.read('inputs/'+normalized(name))); require(hashes[name] == value, 'frozen original input: '+name)
        require(self.data('input-hashes.json') == hashes, 'exact 86 observed input hashes')
        actual_inputs = {str(p.relative_to(self.root/'inputs')).replace('\\','/') for p in (self.root/'inputs').rglob('*') if p.is_file()}
        require(actual_inputs == set(hashes) | {'actual-workflow.yml'}, 'exact admitted input inventory')
        workflow = self.read('inputs/actual-workflow.yml'); workflow_sha = sha(workflow)
        require(workflow == self.read('inputs/workflow.yml') and workflow_sha == frozen['workflow_sha256'], 'actual reviewed V2 workflow bytes')
        require(self.data('request-observation.json') == {'bytes':len(self.expected_bytes),'sha256':hashes['request.json']}, 'original request observation')
        require(self.data('workflow-observation.json') == {'bytes':len(workflow),'expected_sha256':workflow_sha,'observed_sha256':workflow_sha,'status':'MATCH'}, 'original workflow observation')
        wad = self.data('workflow-admission.json')
        require(wad['request_sha256'] == hashes['request.json'] and wad['workflow_sha256'] == workflow_sha, 'workflow admission identities')
        for value in (wad['capacity'],self.data('admission.json')):
            require(value['disk'] >= 1 << 30 and value['memory'] >= 7 << 29, 'original admission minima')
        return {'pins':85,'observed_inputs':86,'request_sha256':hashes['request.json'],'actual_workflow_sha256':workflow_sha,'controller_sha256':hashes['qualify_windows.py']}

    def sdk(self):
        sdk = self.data('sdk-before.json'); env = sdk['goenv']; root = windows_path(env['GOMOD']).parent
        sdkroot = windows_path(env['GOROOT'])
        require(all(env.get(k) == v for k,v in {'GOVERSION':'go1.26.12','GOOS':'windows','GOHOSTOS':'windows','GOARCH':'amd64','GOHOSTARCH':'amd64','CGO_ENABLED':'0','GOTOOLCHAIN':'local','GOWORK':'off','GOFLAGS':'-buildvcs=true -mod=readonly -p=2'}.items()), 'actual native SDK environment')
        require({windows_path(n) for n in sdk['files']} == {sdkroot/n for n in SDK_PATHS} and PureWindowsPath(env['GOTOOLDIR']) == sdkroot/'pkg/tool/windows_amd64', 'exact seven fixed SDK files')
        require(any(self.raw_for(r) == 'go version go1.26.12 windows/amd64' for r in self.commands_matching(['go','version'])) and sum(json.loads(self.raw_for(r)) == env for r in self.commands_matching(['go','env','-json'])) == 2, 'initial and final original SDK version/environment')
        observed = self.data('environment.json'); qenv = observed['qualification']
        require(observed['normal_git_configuration'] is True and observed['config_contents_read'] is False and type(observed['benign_config_pointer_names']) is list and set(observed['benign_config_pointer_names']) <= {'GIT_CONFIG_SYSTEM','GIT_CONFIG_GLOBAL'}, 'normal Git configuration observation')
        require(all(PureWindowsPath(qenv[k]) == v for k,v in {'GOMOD':root/'go.mod','GIT_DIR':root/'.git','GIT_WORK_TREE':root,'GIT_INDEX_FILE':root/'.git/index'}.items()), 'ROOT module/Git bindings')
        require(all(qenv.get(k) == v for k,v in {'GOOS':'windows','GOARCH':'amd64','CGO_ENABLED':'0','GOFLAGS':'-buildvcs=true -mod=readonly -p=2','GOTOOLCHAIN':'local','GOWORK':'off','GOENV':'off','GOMAXPROCS':'2','GOMEMLIMIT':'700MiB'}.items()), 'normal CGO0 qualification environment')
        final = self.data('final-integrity.json')
        require(set(final['tools']['actual']) == set(sdk['files']) and all(final['tools']['actual'][n]['sha256'] == value and final['tools']['actual'][n]['regular_nonreparse'] is True and final['tools']['actual'][n]['bytes'] > 0 for n,value in sdk['files'].items()), 'final seven fixed SDK hashes/regular files')
        self.sdkroot, self.source_root, self.qenv = sdkroot, root, qenv
        return {'GoVersion':'go1.26.12','target':'windows/amd64','CGO_ENABLED':'0','fixed_sdk_files':7,'fixed_sdk_executables':5,'sdk_metadata_files':2,'fixed_SDK_bytes_not_uploaded':True,'source_root':str(root)}

    def golist(self):
        require(hasattr(self,'source_root') and hasattr(self,'final'), 'source and SDK bindings required')
        package = self.data('native-go-list.json'); module = package['Module']; root = self.source_root
        require(package['Name'] == 'main' and package['ImportPath'] == PACKAGE and PureWindowsPath(package['Dir']) == root/'cmd/circula' and not package.get('Error') and not package.get('Incomplete'), 'actual GoList root package')
        require(module['Main'] is True and module['Path'] == 'github.com/djshellshoxxx/circula' and PureWindowsPath(module['Dir']) == root and PureWindowsPath(module['GoMod']) == root/'go.mod' and module['GoVersion'] == '1.26.12' and 'Replace' not in module and not module.get('Error'), 'actual GoList root module')
        contract = self.data('inputs/admission-contract.json')
        for field in ('GoFiles','TestGoFiles','CgoFiles','XTestGoFiles','IgnoredGoFiles','SFiles','HFiles','CFiles','CXXFiles','MFiles','FFiles','SysoFiles','SwigFiles','SwigCXXFiles'):
            values = package.get(field,[])
            require(type(values) is list and len(values) == len(set(values)) and all(type(v) is str and v and '/' not in v and '\\' not in v and 'cmd/circula/'+v in self.final_map for v in values), 'GoList actual bound source names')
            if field in contract['go_list']:
                rule = contract['go_list'][field]; require(set(rule['require']) <= set(values) and not set(rule['exclude']) & set(values), 'GoList Windows selection '+field)
        require(not package.get('CgoFiles') and not package.get('XTestGoFiles'), 'GoList CGO0 source scope')
        delta = [e for e in self.data('inputs/path-matrix.json') if e['candidate'] != e['base'] and e['path'].endswith('.go')]
        aid = {PurePosixPath(e['path']).name for e in delta}; excluded = {'fileident_link_other.go','fileident_link_unknown.go','lock_other.go','lock_unix.go','zz_singlelink_unknown_test.go'}
        active = set(package.get('GoFiles',[])+package.get('TestGoFiles',[])); ignored = set(package.get('IgnoredGoFiles',[]))
        require(len(aid) == 32 and aid-excluded <= active and excluded <= ignored and not excluded & active, 'all32 Windows aid selection')
        rows = self.commands_matching(['go','list','-json','./cmd/circula']); require(len(rows) == 1 and json.loads(self.raw_for(rows[0])) == package, 'original GoList RAW')
        return {'full_Windows_selection_checked':True,'active_aid_Go_payloads':27,'ignored_aid_Go_payloads':5}

    def formatter(self):
        require(hasattr(self,'sdkroot'), 'SDK verification required')
        binding = self.data('formatter-binding.json'); before = self.data('formatter-source-before.json')
        sdkroot = self.sdkroot; copy = windows_path(binding['retained_copy']); origin = windows_path(binding['original_resolved_path']); cache = windows_path(self.qenv['GOCACHE'])
        output_root = windows_path(self.qenv['GOCACHE']).parent
        require(copy == output_root/'retained-formatter/test2json.exe' and origin.name.lower() == 'test2json.exe' and origin.is_relative_to(cache) and not origin.is_relative_to(sdkroot) and origin != copy, 'actual private-cache formatter plus retained copy paths')
        require(PureWindowsPath(binding['SDK_GOROOT']) == sdkroot and binding['product_tests'] == 0 and binding['discovery_command'] == ['go','tool','-n','test2json'], 'separate discovered formatter binding')
        sdk = self.data('sdk-before.json'); require(binding['SDK_go_sha256'] == sdk['files'][str(sdkroot/'bin/go.exe')], 'formatter discovery bound SDK Go hash')
        require(before == binding['source_files'] and before, 'original SDK formatter source inventory')
        archived_names = set()
        for absolute, value in before.items():
            path = windows_path(absolute); require(path.is_relative_to(sdkroot), 'formatter source inside actual SDK')
            relative = path.relative_to(sdkroot).as_posix()
            require(relative in FORMATTER_PINS or relative.startswith(('src/cmd/test2json/','src/cmd/internal/test2json/')), 'formatter exact driver/source directory scope')
            raw = self.read('formatter-sdk-source/'+relative); require(value == {'bytes':len(raw),'sha256':sha(raw)}, 'retained actual SDK source bytes/hash')
            archived_names.add(relative)
        require(set(FORMATTER_PINS) <= archived_names, 'all five official actual SDK formatter source references')
        actual_names = {str(p.relative_to(self.root/'formatter-sdk-source')).replace('\\','/') for p in (self.root/'formatter-sdk-source').rglob('*') if p.is_file()}
        require(actual_names == archived_names, 'full observed formatter/driver source inventory archive')
        require(all(self.read('formatter-sdk-source/'+n) == self.read('inputs/Go-primary/'+n) for n in FORMATTER_PINS), 'actual source bytes equal five frozen official Go1.26.12 references')
        raw = self.read('retained-formatter/test2json.exe'); require(0 < len(raw) <= 64 << 20 and binding['original_and_copy'] == {'bytes':len(raw),'sha256':sha(raw)}, 'actual retained formatter bytes and origin/copy observation')
        passive = parse_pe(raw); require(passive['GoVersion'] == 'go1.26.12', 'formatter independent passive PE32+ amd64 Go version')
        records = formatter_records(passive['module_text'])
        require(binding['buildinfo'] == records['settings'] and binding['passive_PE']['GoVersion'] == passive['GoVersion'] and binding['passive_PE']['module_text'] == passive['module_text'], 'formatter passive metadata and stored binding')
        rows = [r for r in self.commands_matching(['go','version','-m']) if self.command(r)[3:] == [str(copy)]]
        require(len(rows) == 1, 'one formatter original native buildinfo receipt')
        lines = self.raw_for(rows[0]).splitlines(); require(lines[0] == str(copy)+': go1.26.12' and formatter_records('\n'.join(lines[1:])) == records, 'complete native/passive formatter metadata agreement')
        discoveries = self.commands_matching(['go','tool','-n','test2json'])
        require(len(discoveries) == 3 and all(self.raw_for(r) == str(origin) for r in discoveries), 'initial pre-runtime final original formatter rediscoveries')
        expected = dict(before); expected[str(origin)] = dict(binding['original_and_copy']); expected[str(copy)] = dict(binding['original_and_copy'])
        final = self.data('final-integrity.json')['formatter']
        require(set(final['actual']) == set(expected) and not final['mismatches'] and all(final['actual'][n] == dict(v,regular_nonreparse=True) for n,v in expected.items()), 'final original/cache/copy/source hashes and regular nonreparse observations')
        self.formatter_copy, self.formatter_map = copy, expected
        return {'origin':str(origin),'retained_copy':str(copy),'sha256':sha(raw),'bytes':len(raw),'observed_source_files':len(before),'source_bytes_archived':True,'discoveries':3,'product_tests':0,'metadata':records['settings']}

    def readiness(self):
        require(hasattr(self,'formatter_copy'), 'formatter binding required')
        rows = [r for r in self.rows if self.command(r) and PureWindowsPath(self.command(r)[0]) == self.formatter_copy and READINESS_PACKAGE in self.command(r)]
        require(len(rows) == 1, 'one separately labeled readiness fixture')
        row = rows[0]; command = self.command(row)
        inputroot = self.source_root.parent/'tools'/self.expected['prefix']
        host_python = self.data('environment.json')['host']['executable']
        require(command == [str(self.formatter_copy),'-t','-p',READINESS_PACKAGE,host_python,'-u',str(inputroot/'formatter_fixture.py')] and PureWindowsPath(row['cwd']) == self.source_root, 'literal readiness argv/root cwd')
        self.receipt(row); require(row['stderr']['bytes'] == 0, 'readiness successful original receipt and stderr')
        observed = readiness_events(self.read(row['stdout']['file']))
        require(self.data('formatter-readiness.json') == observed, 'readiness original events/summary agreement')
        self.readiness_row = row
        return dict(observed,deadline_seconds_from_frozen_source=15,observed_seconds=row['seconds'],product_accounting_excluded=True)

    def retained(self):
        require(hasattr(self,'head') and hasattr(self,'formatter_copy'), 'candidate and formatter bindings required')
        raw = self.read('qualified-normal.test.exe'); metadata = self.data('normal-binary.json')
        require(metadata['sha256'] == sha(raw) and metadata['bytes'] == len(raw), 'retained product PE bytes')
        passive = parse_pe(raw); require(passive['GoVersion'] == 'go1.26.12', 'independent product PE Go version')
        rows = [r for r in self.commands_matching(['go','version','-m']) if PureWindowsPath(self.command(r)[3]).name == 'qualified-normal.test.exe']
        require(len(rows) == 1 and metadata['go_version_m_receipt'] == self.rows.index(rows[0]), 'original product PE metadata receipt')
        native = buildinfo(self.raw_for(rows[0]),self.head); independent = buildinfo(passive['module_text'],self.head,header=False)
        require(native == independent and native['settings'] == metadata['buildinfo'] and metadata['passive_PE']['module_text'] == passive['module_text'] and metadata['passive_PE']['GoVersion'] == passive['GoVersion'], 'complete native/passive product metadata records/stamps')
        output_root = windows_path(self.qenv['GOCACHE']).parent
        target = output_root/'qualified-normal.test.exe'
        require(self.raw_for(rows[0]).splitlines()[0] == str(target)+': go1.26.12', 'literal product PE buildinfo path')
        require(self.data('compiled-PE-before-metadata.json') == {str(target):{'sha256':sha(raw),'bytes':len(raw)}}, 'before-metadata product PE hash')
        roots = self.data('inputs/selection.json')['selected_roots']; listed = self.data('normal-test-list.json'); pattern = '^('+'|'.join(roots)+')$'
        require(len(listed) == len(set(listed)) == 35 and set(listed) == set(roots)-{EXCLUDED}, 'retained product actual discovery roots')
        discovery = [r for r in self.rows if self.command(r) == [str(target),'-test.list',pattern]]
        require(len(discovery) == 1 and self.raw_for(discovery[0]).splitlines() == listed and PureWindowsPath(discovery[0]['cwd']) == self.source_root/'cmd/circula' and discovery[0]['stderr']['bytes'] == 0, 'original product discovery argv/cwd/RAW')
        self.target = target
        return {'sha256':sha(raw),'bytes':len(raw),'GoVersion':passive['GoVersion'],'metadata_agreement':True,'actual_discovery_roots':35}

    def runtime(self):
        require(hasattr(self,'target') and hasattr(self,'readiness_row'), 'product PE and readiness bindings required')
        roots = self.data('inputs/selection.json')['selected_roots']; pattern = '^('+'|'.join(roots)+')$'
        expected = [str(self.formatter_copy),'-t','-p',PACKAGE,str(self.target),'-test.v=test2json','-test.count=1','-test.parallel=2','-test.timeout=14m','-test.run',pattern]
        rows = [r for r in self.rows if self.command(r) == expected]
        require(len(rows) == 1, 'one literal retained formatter/product runtime argv')
        row = rows[0]; self.receipt(row)
        require(PureWindowsPath(row['cwd']) == self.source_root/'cmd/circula' and row['stderr']['bytes'] == 0, 'product runtime cwd/empty stderr')
        summary = events_summary([json.loads(line) for line in self.raw_for(row).splitlines()],self.data('inputs/admission-contract.json'))
        compiles = self.commands_matching(['go','test']); require(len(compiles) == 1 and self.command(compiles[0]) == ['go','test','-c','-o',str(self.target),'./cmd/circula'] and PureWindowsPath(compiles[0]['cwd']) == self.source_root, 'one exact normal compile, no implicit runtime')
        go_commands = [r for r in self.rows if self.command(r) and self.command(r)[0] == 'go']
        require(len(go_commands) == 15 and all(PureWindowsPath(r['cwd']) == self.source_root for r in go_commands), 'exact fifteen SDK Go commands all in ROOT cwd')
        for command in (['go','mod','download'],['go','mod','verify'],['go','build','-p=1','modernc.org/sqlite']):
            require(sum(self.command(r) == command for r in go_commands) == 1, 'original dependencies/module verification/SQLite build')
        trace = self.commands_matching(['go','run','./scripts/traceability']); require(len(trace) == 1 and self.command(trace[0]) == ['go','run','./scripts/traceability','-head',MAIN,'-check','-o','docs/TRACEABILITY.md'], 'zero generation/one read-only freshness')
        formats = [r for r in self.rows if self.command(r) and PureWindowsPath(self.command(r)[0]).name.lower() == 'gofmt.exe']
        payloads = [e['path'] for e in self.data('inputs/path-matrix.json') if e['candidate'] != e['base'] and e['path'].endswith('.go')]
        inputroot = self.source_root.parent/'tools'/self.expected['prefix']
        require(len(formats) == 1 and PureWindowsPath(self.command(formats[0])[0]) == self.sdkroot/'bin/gofmt.exe' and self.command(formats[0])[1] == '-l' and {PureWindowsPath(v) for v in self.command(formats[0])[2:]} == {inputroot/'payloads'/v for v in payloads} and len(self.command(formats[0])[2:]) == 32 and self.raw_for(formats[0]) == '' and formats[0]['stderr']['bytes'] == 0, 'strict read-only all32 Goformat')
        require(not self.commands_matching(['go','tool','test2json']), 'no substituted implicit formatter runtime')
        require(len(self.commands_matching(['go','version','-m'])) == 2, 'formatter and product metadata commands only')
        result = self.data('result.json')
        require(sorted(result['actual_test_pass_events']) == summary['pass_names'] and sorted(result['actual_test_run_events']) == summary['run_names'] and result['actual_test_skip_events'] == [SKIP] and result['malformed_runtime_lines'] == 0 and result['native_selected_test_body_started'] is True, 'actual product result vs RAW events')
        require(result['test_compilations_attempted'] == [{'command':self.command(compiles[0]),'exit':0}] and result['target_runtime_commands_attempted'] == [{'command':expected,'classification':['go','tool','test2json'],'exit':0}], 'literal original runtime argv and separate classification accounting')
        self.product_row = row
        return dict(summary,readiness_PASS_not_counted=True,literal_runtime_argv=expected)

    def phases(self):
        require(hasattr(self,'formatter_map') and hasattr(self,'target'), 'formatter and PE bindings required')
        sdk = self.data('sdk-before.json')['files']; names = ('01-before-combination','01b-formatter-ready','02-final-tree-before-tests','03-after-modules','04-before-runtime','05-after-runtime','06-final')
        binary = self.data('compiled-PE-before-metadata.json')
        for index,name in enumerate(names):
            phase = self.data('phase-binding-'+name+'.json')
            require(phase['sdk'] == sdk and phase['inputs'] == self.data('input-hashes.json') and phase['workflow']['sha256'] == self.expected['pins']['workflow.yml'], 'seven SDK/input/workflow phase bindings')
            require(phase['formatter'] == ({} if index == 0 else self.formatter_map) and phase['formatter_copy'] == (None if index == 0 else str(self.formatter_copy)), 'formatter phase source/cache/copy binding')
            require(phase['binary'] == ({} if index < 4 else binary), 'product binary phase binding')
        return {'fixed_sdk_phases':list(names),'formatter_phases':6,'product_binary_phases':3}

    def partial_accounting(self):
        rows = self.data('receipts.json'); facts = {'compilations_attempted':[],'product_runtime_commands_attempted':[],'readiness_commands_attempted':[],'original_test_RUN_events':[],'original_test_PASS_events':[],'original_test_SKIP_events':[],'original_test_FAIL_events':[],'package_terminals':[],'malformed_lines':[]}
        for index,row in enumerate(rows):
            command = self.command(row)
            receipt_fact = {'receipt':index,'literal_argv':list(row.get('command',row.get('argv',[]))),'exit':row.get('exit'),'ok':row.get('ok'),'pid_observed':row.get('pid')}
            if command[:2] == ['go','test']: facts['compilations_attempted'].append(receipt_fact)
            if command and PureWindowsPath(command[0]).name.lower() == 'test2json.exe' and READINESS_PACKAGE in command:
                facts['readiness_commands_attempted'].append(receipt_fact); continue
            if not command or PureWindowsPath(command[0]).name.lower() != 'test2json.exe' or PACKAGE not in command: continue
            facts['product_runtime_commands_attempted'].append(receipt_fact)
            try: lines = self.raw_for(row).splitlines()
            except (OSError,ValueError) as exc: facts['malformed_lines'].append({'receipt':index,'error':str(exc)}); continue
            for number,line in enumerate(lines,1):
                try:
                    event = json.loads(line); require(type(event) is dict and event.get('Package') == PACKAGE, 'product package event')
                    name = event.get('Test'); require('Test' not in event or type(name) is str and name, 'present Test name')
                except (ValueError,TypeError) as exc: facts['malformed_lines'].append({'receipt':index,'line':number,'error':str(exc)}); continue
                action = event.get('Action')
                if name and action in ('run','pass','skip','fail'): facts['original_test_'+action.upper()+'_events'].append(name)
                if not name and action in ('pass','skip','fail'): facts['package_terminals'].append(action)
        facts['selected_test_body_started_from_original_RUN_events'] = bool(facts['original_test_RUN_events'])
        facts['readiness_is_never_product_tests'] = True
        facts['partial_counts_do_not_imply_qualification'] = True
        try: facts['original_result_declarations_not_standalone_proof'] = {k:v for k,v in self.data('result.json').items() if k in ('status','phase','error','native_windows_executed','native_windows_qualification','native_selected_test_body_started')}
        except (OSError,ValueError): facts['original_result_declarations_not_standalone_proof'] = {'status':'UNAVAILABLE'}
        return facts

    def final(self):
        require(hasattr(self,'product_row'), 'all product runtime verification required')
        result = self.data('result.json')
        require(result['status'] == 'QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_WINDOWS_NORMAL' and result['main'] == MAIN and result['candidate_tree'] == FINAL and result['candidate_head'] == self.head and result['leaves'] == 2729, 'original native selected source result')
        expected = {'native_windows_executed':True,'retained_PE_executed':True,'retained_formatter_executed':True,'formatter_readiness_product_tests':0,'race_executed':False,'full_suite':False,'runner_local_commit_published':False,'assignment_gap_contained':False,'hard_resource_caps':False}
        require(all(type(result.get(k)) is type(v) and result[k] == v for k,v in expected.items()), 'bounded original qualification declarations')
        require(type(result['seconds']) in (int,float) and math.isfinite(result['seconds']) and 0 <= result['seconds'] < 1800, 'root duration')
        integrity = self.data('final-integrity.json'); require(set(integrity) == {'inputs','tools','source','binary','formatter','workflow'} and all(v['mismatches'] == [] for v in integrity.values()), 'all six final integrity groups')
        hashes = self.data('input-hashes.json')
        require(set(integrity['inputs']['actual']) == set(hashes) and all(integrity['inputs']['actual'][n] == {'bytes':len(self.read('inputs/'+normalized(n))),'sha256':value} for n,value in hashes.items()), 'final 86 actual input bytes/hashes')
        source = self.data('candidate-final-manifest.json')
        require(len(source) == 2729 and integrity['source']['actual'] == {n:{k:v[k] for k in ('bytes','sha256')} for n,v in source.items()}, 'complete final2729 byte/hash manifest')
        require(integrity['binary']['actual'] == {str(self.target):{'bytes':len(self.read('qualified-normal.test.exe')),'sha256':sha(self.read('qualified-normal.test.exe'))}}, 'final product PE identity')
        require(self.facts.get('api_conclusion') == self.facts.get('job_conclusion') == 'success' and self.facts.get('api_execution_step_success') is True and self.facts.get('api_upload_step_success') is True, 'original native API execution/upload success')
        require(all(r.get('ok') is True for r in self.rows), 'all original controller command receipts successful')
        return {'status':result['status'],'selected_normal_CGO0_only':True,'readiness_product_tests':0,'original_closure_is_separate_provenance':True}

    def verify(self):
        for name in ('api','transport','manifest','inputs','receipts','partial_accounting','source','sdk','golist','formatter','readiness','retained','runtime','phases','controls','final'):
            self.check(name,getattr(self,name))
        passed = all(c['ok'] for c in self.checks)
        return {'status':'PASS_INDEPENDENT_PASSIVE_SELECTED_NATIVE_V2_EVIDENCE' if passed else 'NOT_QUALIFIED_PARTIAL_OR_FAILED_EVIDENCE',
                'run':self.identity.get('run_id'),'launch':self.identity.get('launch_head'),'checks':self.checks,'facts':self.facts,
                'original_closure_provenance_separate':self.contract.get('root_supplied_original_closure'),
                'limits':['No retained/native/controller/SDK code executes. No rerun or external action occurs.',
                          'Fixed SDK/full source byte observations remain controller measurements; complete fixed SDK and full source contents are not uploaded. Changed source and actual formatter source/PE bytes are independently rehashed.',
                          'Windows regular/nonreparse and original cache existence are original controller observations; the passive host cannot re-attest the historical Windows filesystem.',
                          'Readiness proves only formatter protocol functionality with a tiny synthetic fixture; its PASS never contributes to the 71 product PASS identities or 73 product terminals.',
                          'JobObject assignment window remains uncontained. Limits are cooperative, not hard resource reservations or whole-host isolation.',
                          'All source integration/ownership/governance/privacy holds remain; selected evidence is not full-suite, E2E, formal, protection, deployment or main integration acceptance.']}




