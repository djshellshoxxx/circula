"""Passive original-evidence verifier. Never imports or executes artifact code."""
import hashlib
import json
import math
from pathlib import Path, PurePosixPath, PureWindowsPath
import re
import struct

RUN = 52104475708
LAUNCH = '5faffc2dca6bb9a51dedee76d7224abb09db1d8c'
MAIN = '92e00eb4d805d62d62c84956b86c43b3b71a4350'
MAIN_TREE = '4257381893b828d1a0e14989bb2c81bd3ca9cfcd'
PRETRACE = '479486432b510561974c956a48d0ef79783bdd3a'
FINAL = '711dadb7c09af8cb98a7990173c243b922cebc7c'
WORKFLOW = '.github/workflows/circula-backup216-main-windows-controller.yml'
PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
TRACE_SHA = '24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67'
EXCLUDED = 'TestAcquireLockDoesNotFollowSymlink'
SKIP = 'TestBackupRetentionRefusesSymlinks'
REVIEW_SHA = 'df1b9af92b4ffdd90fba10ba2206d52f5c947fc489f01dd8466aee74aec80b6c'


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


class Verifier:
    def __init__(self, evidence, expected_request, run, jobs):
        self.root = Path(evidence).resolve()
        self.expected = expected_request
        self.api_run, self.jobs = run, jobs
        self.checks, self.facts = [], {}

    def read(self, name):
        name = normalized(name)
        path = self.root.joinpath(*name.split('/'))
        require(path.is_file() and not path.is_symlink() and path.resolve().is_relative_to(self.root), 'missing/nonregular evidence: '+name)
        require(path.stat().st_size <= 256*1024**2, 'individual evidence read bound')
        return path.read_bytes()

    def data(self, name): return json.loads(self.read(name))

    def check(self, name, function):
        try:
            value = function()
            self.checks.append({'name': name, 'ok': True})
            if value is not None: self.facts[name] = value
        except (OSError, ValueError, KeyError, TypeError, IndexError, AttributeError, AssertionError, struct.error) as exc:
            self.checks.append({'name': name, 'ok': False, 'error': type(exc).__name__+': '+str(exc)})

    def api(self):
        run = self.api_run
        require(run['id'] == RUN and run['head_sha'] == LAUNCH and run['head_branch'] == 'automation/circula-coordinator', 'run identity/head/branch')
        require(run['repository']['full_name'] == 'djshellshoxxx/circula' and run['path'].split('@',1)[0] == WORKFLOW and run['event'] == 'push', 'run repo/workflow/event')
        require(run['status'] == 'completed', 'run not terminal')
        jobs = self.jobs['jobs'] if type(self.jobs) is dict else self.jobs
        require(type(jobs) is list and len(jobs) == 1 and jobs[0]['run_id'] == RUN and jobs[0]['head_sha'] == LAUNCH, 'one original bound job')
        self.facts['api_conclusion'] = run.get('conclusion')
        self.facts['job_conclusion'] = jobs[0].get('conclusion')
        self.facts['api_execution_step_success'] = any(s.get('name') == 'Execute exact native CGO0 retained normal selection' and s.get('conclusion') == 'success' for s in jobs[0].get('steps',[]))
        self.facts['api_upload_step_success'] = any(s.get('name') == 'Preserve all original evidence including failed attempts and retained PE' and s.get('conclusion') == 'success' for s in jobs[0].get('steps',[]))
        return {'run_id': RUN, 'head_sha': LAUNCH, 'workflow': WORKFLOW, 'status': run['status'], 'conclusion': run.get('conclusion'),
                'steps': [{'name': s.get('name'), 'status': s.get('status'), 'conclusion': s.get('conclusion')} for s in jobs[0].get('steps',[])]}

    def manifest(self):
        manifest = self.data('evidence-manifest.json')
        normalized_manifest = {normalized(k): value for k, value in manifest.items()}
        require(len(normalized_manifest) == len(manifest), 'manifest normalized duplicate')
        actual = {str(p.relative_to(self.root)).replace('\\','/') for p in self.root.rglob('*') if p.is_file() and p.name != 'evidence-manifest.json'
                  and not any(x in p.relative_to(self.root).parts for x in ('cache','modules','tmp'))}
        require(set(normalized_manifest) == actual, 'complete evidence manifest file inventory')
        for name, value in normalized_manifest.items():
            raw = self.read(name)
            require(len(raw) == value['bytes'] and sha(raw) == value['sha256'], 'manifest bytes/hash '+name)
        return {'files': len(manifest), 'manifest_sha256': sha(self.read('evidence-manifest.json'))}

    def inputs(self):
        request = self.data('inputs/request.json')
        require(request == self.expected and request['status'] == 'OPEN' and request['launch_authorized'] is True and request['independent_review_sha256'] == REVIEW_SHA, 'actual reviewed OPEN request')
        require(len(request['pins']) == 79, '79 exact pins')
        hashes = {'request.json': sha(self.read('inputs/request.json'))}
        for name, value in request['pins'].items():
            hashes[name] = sha(self.read('inputs/'+normalized(name)))
            require(hashes[name] == value, 'actual pinned input '+name)
        require(self.data('input-hashes.json') == hashes, 'actual input hash observation')
        workflow = self.read('inputs/actual-workflow.yml')
        require(sha(workflow) == request['pins']['workflow.yml'] and workflow == self.read('inputs/workflow.yml'), 'actual workflow exact bytes')
        require(self.data('workflow-observation.json')['status'] == 'MATCH', 'workflow observation')
        for name in ('workflow-admission.json', 'admission.json'):
            value = self.data(name)
            if 'capacity' in value: value = value['capacity']
            require(value['disk'] >= 1<<30 and value['memory'] >= 7<<29, 'admission capacity')
        return {'pins': 79, 'request_sha256': hashes['request.json'], 'actual_workflow_sha256': sha(workflow)}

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
        return [r for r in getattr(self,'rows',self.data('receipts.json')) if self.command(r)[:len(prefix)] == list(prefix)]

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
        changed = {e['path'] for e in delta}|{'docs/TRACEABILITY.md'}
        require(all(after[n] == before[n] for n in main if n not in changed), 'all outside-delta observed byte hashes preserved')
        candidate = self.data('candidate-commit.json')
        require(candidate['tree'] == FINAL and candidate['parent'] == MAIN and candidate['published'] is False and re.fullmatch('[0-9a-f]{40}',candidate['head']), 'private MAIN child commit')
        self.head = candidate['head']; self.final = final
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

    def sdk(self):
        sdk = self.data('sdk-before.json'); env = sdk['goenv']; root = PureWindowsPath(env['GOMOD']).parent
        require(env['GOVERSION'] == 'go1.26.12' and env['GOOS'] == env['GOHOSTOS'] == 'windows' and env['GOARCH'] == env['GOHOSTARCH'] == 'amd64' and env['CGO_ENABLED'] == '0' and env['GOTOOLCHAIN'] == 'local' and env['GOWORK'] == 'off' and env['GOFLAGS'] == '-buildvcs=true -mod=readonly -p=2', 'native SDK goenv')
        sdkroot=PureWindowsPath(env['GOROOT'])
        sdkpaths=('VERSION','go.env','bin/go.exe','bin/gofmt.exe','pkg/tool/windows_amd64/compile.exe','pkg/tool/windows_amd64/link.exe','pkg/tool/windows_amd64/asm.exe','pkg/tool/windows_amd64/test2json.exe')
        require({PureWindowsPath(n) for n in sdk['files']} == {sdkroot/n for n in sdkpaths}, 'exact eight SDK paths')
        require(PureWindowsPath(env['GOTOOLDIR']) == sdkroot/'pkg/tool/windows_amd64','native SDK tool directory')
        require(any(self.raw_for(r) == 'go version go1.26.12 windows/amd64' for r in self.commands_matching(['go','version'])), 'actual original SDK version')
        require(any(json.loads(self.raw_for(r)) == env for r in self.commands_matching(['go','env','-json'])), 'actual original Goenv stdout')
        observed_env = self.data('environment.json')
        qenv = observed_env['qualification']; require(observed_env['normal_git_configuration'] is True and observed_env['config_contents_read'] is False, 'normal Git config evidence')
        bindings={'GOMOD':root/'go.mod','GIT_DIR':root/'.git','GIT_WORK_TREE':root,'GIT_INDEX_FILE':root/'.git/index'}
        require(all(PureWindowsPath(qenv[k]) == v for k,v in bindings.items()), 'ROOT module/Git environment')
        require(all(qenv.get(k)==v for k,v in {'GOOS':'windows','GOARCH':'amd64','CGO_ENABLED':'0','GOFLAGS':'-buildvcs=true -mod=readonly -p=2','GOTOOLCHAIN':'local','GOWORK':'off','GOENV':'off','GOMAXPROCS':'2','GOMEMLIMIT':'700MiB'}.items()),'native command environment mode/bounds')
        package = self.data('native-go-list.json'); module = package['Module']
        require(package['ImportPath'] == PACKAGE and package['Name'] == 'main' and PureWindowsPath(package['Dir']) == root/'cmd/circula' and not package.get('Error') and not package.get('Incomplete'), 'native GoList package')
        require(module['Main'] is True and module['Path'] == 'github.com/djshellshoxxx/circula' and PureWindowsPath(module['Dir']) == root and PureWindowsPath(module['GoMod']) == root/'go.mod' and module['GoVersion'] == '1.26.12' and 'Replace' not in module and not module.get('Error'), 'native GoList module')
        contract=self.data('inputs/admission-contract.json')
        for field, rule in contract['go_list'].items():
            values=package.get(field,[]);require(type(values) is list and len(values)==len(set(values)) and set(rule['require'])<=set(values) and not set(rule['exclude'])&set(values),'native GoList selection '+field)
        require(not package.get('CgoFiles') and not package.get('XTestGoFiles'),'native CGO0 source scope')
        delta=[e for e in self.data('inputs/path-matrix.json') if e['candidate']!=e['base'] and e['path'].endswith('.go')]
        aid={PurePosixPath(e['path']).name for e in delta}
        excluded={'fileident_link_other.go','fileident_link_unknown.go','lock_other.go','lock_unix.go','zz_singlelink_unknown_test.go'}
        active=set(package.get('GoFiles',[])+package.get('TestGoFiles',[]));ignored=set(package.get('IgnoredGoFiles',[]))
        require(len(aid)==32 and aid-excluded<=active and excluded<=ignored and not excluded&active,'all32 aid Go payload selection')
        require(any(json.loads(self.raw_for(r)) == package for r in self.commands_matching(['go','list','-json','./cmd/circula'])), 'actual original GoList stdout')
        final=self.data('final-integrity.json')
        require(set(final['tools']['actual'])==set(sdk['files']) and all(final['tools']['actual'][n]['sha256']==v for n,v in sdk['files'].items()),'actual final SDK file hashes')
        phases=[]
        for name in ('01-before-combination','02-final-tree-before-tests','03-after-modules','04-before-runtime','05-after-runtime','06-final'):
            phase=self.data('phase-binding-'+name+'.json');require(phase['sdk']==sdk['files'] and phase['inputs']==self.data('input-hashes.json') and phase['workflow']['sha256']==self.expected['pins']['workflow.yml'],'SDK/input/workflow phase binding');phases.append(name)
        self.source_root=root
        return {'GoVersion':'go1.26.12','target':'windows/amd64','CGO_ENABLED':'0','sdk_files':8,'phases':phases,'root':str(root)}

    def retained(self):
        require(hasattr(self,'head'),'candidate commit verification required')
        raw=self.read('qualified-normal.test.exe');metadata=self.data('normal-binary.json')
        require(sha(raw)==metadata['sha256'] and len(raw)==metadata['bytes'],'retained original PE bytes')
        passive=parse_pe(raw);require(passive['GoVersion']=='go1.26.12','independent PE GoVersion')
        rows=self.commands_matching(['go','version','-m']);require(len(rows)==1,'one original native go-version-m')
        sdk=buildinfo(self.raw_for(rows[0]),self.head);independent=buildinfo(passive['module_text'],self.head,header=False)
        require(sdk==independent and sdk['settings']==metadata['buildinfo'],'complete native/passive PE metadata agreement')
        compiled=self.data('compiled-PE-before-metadata.json');require(len(compiled)==1 and next(iter(compiled.values()))=={'sha256':sha(raw),'bytes':len(raw)},'compiled PE before/final hash')
        roots=self.data('inputs/selection.json')['selected_roots'];listed=self.data('normal-test-list.json')
        require(len(listed)==len(set(listed))==35 and set(listed)==set(roots)-{EXCLUDED},'actual retained discovery roots')
        discovery=[r for r in getattr(self,'rows',[]) if PureWindowsPath(self.command(r)[0]).name=='qualified-normal.test.exe' and '-test.list' in self.command(r)]
        require(len(discovery)==1 and self.raw_for(discovery[0]).splitlines()==listed and discovery[0]['stderr']['bytes']==0,'original retained discovery stdout')
        return {'retained_PE_sha256':sha(raw),'bytes':len(raw),'GoVersion':passive['GoVersion'],'native_and_independent_records_match':True,'discovered_roots':35}

    def runtime(self):
        rows=self.commands_matching(['go','tool','test2json']);require(len(rows)==1,'one retained selected runtime')
        row=rows[0];self.receipt(row,expected_ok=True);require(row['stderr']['bytes']==0,'runtime empty stderr')
        require(PureWindowsPath(row['cwd'])==self.source_root/'cmd/circula','runtime package cwd')
        command=self.command(row);require(PureWindowsPath(command[6]).name=='qualified-normal.test.exe' and '-test.v=test2json' in command and '-test.count=1' in command and '-test.parallel=2' in command and '-test.timeout=14m' in command,'exact retained binary runtime command')
        original_events=[json.loads(line) for line in self.read(row['stdout']['file']).decode('utf-8').splitlines()]
        summary=events_summary(original_events,self.data('inputs/admission-contract.json'))
        compiles=self.commands_matching(['go','test']);require(len(compiles)==1 and '-c' in self.command(compiles[0]) and '-json' not in self.command(compiles[0]) and '-race' not in self.command(compiles[0]),'one normal compile no implicit runtime')
        trace=self.commands_matching(['go','run','./scripts/traceability']);require(len(trace)==1 and self.command(trace[0])==['go','run','./scripts/traceability','-head',MAIN,'-check','-o','docs/TRACEABILITY.md'],'zero generator/one readonly check original command')
        formats=[r for r in getattr(self,'rows',[]) if PureWindowsPath(self.command(r)[0]).name.lower()=='gofmt.exe']
        require(len(formats)==1 and self.command(formats[0])[1]=='-l' and len(self.command(formats[0])[2:])==32 and not self.read(formats[0]['stdout']['file']) and formats[0]['stderr']['bytes']==0,'actual strict32 Goformat')
        result=self.data('result.json');require(sorted(result['actual_test_pass_events'])==summary['pass_names'] and sorted(result['actual_test_run_events'])==summary['run_names'] and result['actual_test_skip_events']==[SKIP],'result vs original event accounting')
        return summary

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

    def final(self):
        result=self.data('result.json');require(result['status']=='QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_WINDOWS_NORMAL' and result['main']==MAIN and result['candidate_tree']==FINAL and result['candidate_head']==self.head and result['leaves']==2729,'native result source scope')
        require(result['native_windows_executed'] is True and result['retained_PE_executed'] is True and result['race_executed'] is False and result['full_suite'] is False and result['assignment_gap_contained'] is False and result['hard_resource_caps'] is False,'bounded native claims')
        require(result['seconds']<1800,'controller root duration')
        integrity=self.data('final-integrity.json');require(set(integrity)=={'inputs','tools','source','binary','workflow'} and all(v['mismatches']==[] for v in integrity.values()),'complete final integrity groups')
        input_hashes=self.data('input-hashes.json')
        require(set(integrity['inputs']['actual'])==set(input_hashes) and all(integrity['inputs']['actual'][n]['sha256']==v for n,v in input_hashes.items()),'actual final input hashes')
        source_manifest=self.data('candidate-final-manifest.json')
        require(set(integrity['source']['actual'])==set(source_manifest) and all(integrity['source']['actual'][n]=={'sha256':v['sha256'],'bytes':v['bytes']} for n,v in source_manifest.items()),'actual final source hashes and bytes')
        require(len(integrity['source']['actual'])==2729 and len(integrity['binary']['actual'])==1,'complete final source/PE observation')
        binary=next(iter(integrity['binary']['actual'].values()));require(binary['sha256']==sha(self.read('qualified-normal.test.exe')),'final PE hash')
        require(self.facts.get('api_conclusion')=='success' and self.facts.get('job_conclusion')=='success','API native run success')
        require(self.facts.get('api_execution_step_success') is True and self.facts.get('api_upload_step_success') is True,'original API execution/upload steps successful')
        require(all(r.get('ok') is True for r in getattr(self,'rows',[])),'all controller command receipts successful')
        return {'status':result['status'],'native_selected_only':True,'assignment_window_uncontained':True,'cooperative_limits_no_reservations':True}

    def partial_accounting(self):
        rows=self.data('receipts.json');compiles=[];runtime=[];runs=[];passes=[];skips=[];fails=[];malformed=[];package_terminals=[]
        for index,row in enumerate(rows):
            command=self.command(row)
            if command[:2]==['go','test']:
                compiles.append({'receipt':index,'argv':command,'exit':row.get('exit'),'ok':row.get('ok'),'pid_observed':row.get('pid')})
            if command[:3]!=['go','tool','test2json']:continue
            runtime.append({'receipt':index,'argv':command,'exit':row.get('exit'),'ok':row.get('ok'),'pid_observed':row.get('pid')})
            try:lines=self.read(row['stdout']['file']).decode('utf-8').splitlines()
            except (OSError,ValueError,UnicodeError) as exc:malformed.append({'receipt':index,'error':str(exc)});continue
            for line_number,line in enumerate(lines,1):
                try:
                    event=json.loads(line);require(type(event) is dict,'event object')
                    require(event.get('Package')==PACKAGE,'package identity')
                    name=event.get('Test');require('Test' not in event or type(name) is str and bool(name),'present Test malformed')
                except (ValueError,TypeError) as exc:
                    malformed.append({'receipt':index,'line':line_number,'error':str(exc)});continue
                action=event.get('Action')
                if 'Test' not in event and action in ('pass','skip','fail'):package_terminals.append(action)
                if name:
                    if action=='run':runs.append(name)
                    if action=='pass':passes.append(name)
                    if action=='skip':skips.append(name)
                    if action=='fail':fails.append(name)
        try:
            result=self.data('result.json')
            declared={k:result[k] for k in ('status','phase','error','native_windows_executed','native_windows_qualification','native_selected_test_body_started') if k in result}
        except (OSError,ValueError):declared={'status':'ORIGINAL_RESULT_UNAVAILABLE'}
        return {'original_result_declarations_not_standalone_proof':declared,'compilations_attempted':compiles,'runtime_commands_attempted':runtime,
                'original_test_RUN_events':runs,'original_test_PASS_events':passes,'original_test_SKIP_events':skips,'original_test_FAIL_events':fails,
                'package_terminals':package_terminals,'malformed_lines':malformed,'selected_test_body_started_from_original_RUN_events':bool(runs),
                'these_partial_counts_do_not_imply_full_pass':True}

    def verify(self):
        for name in ('api','manifest','inputs','receipts','partial_accounting','source','sdk','retained','runtime','controls','final'):
            self.check(name,getattr(self,name))
        passed=all(c['ok'] for c in self.checks)
        return {'status':'PASS_INDEPENDENT_PASSIVE_SELECTED_NATIVE_EVIDENCE' if passed else 'NOT_QUALIFIED_PARTIAL_OR_FAILED_EVIDENCE',
                'run':RUN,'launch':LAUNCH,'checks':self.checks,'facts':self.facts,
                'limits':'Reads original API/artifact bytes only; does not execute artifact/controller/PE/Go/SDK/Windows DLL code. This is selected normal CGO0 evidence only, not full suite, formal approval, integration, source adoption, protection or E2E acceptance. Root retains publishing authority; all prior holds remain.'}

