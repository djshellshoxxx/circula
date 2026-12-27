"""Passive copied Git-tree byte helpers; no native or artifact imports."""
import hashlib,json,re
from pathlib import PurePosixPath,PureWindowsPath
MAIN="92e00eb4d805d62d62c84956b86c43b3b71a4350"
MAIN_TREE="4257381893b828d1a0e14989bb2c81bd3ca9cfcd"
PRETRACE="479486432b510561974c956a48d0ef79783bdd3a"
FINAL="711dadb7c09af8cb98a7990173c243b922cebc7c"
TRACE_SHA="24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67"
READINESS_PACKAGE="qualification/formatter-readiness"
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

class SourceMixin:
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
