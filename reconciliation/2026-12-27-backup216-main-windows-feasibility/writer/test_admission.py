"""Synthetic contract tests; no Go, processes, OS metadata or Windows calls."""
import copy
import json
from pathlib import Path, PureWindowsPath
import unittest
from admission import validate, PACKAGE, SKIP, EXCLUDED

CONTRACT = json.loads(Path(__file__).with_name('admission-contract.json').read_text())


def fixture():
    c = CONTRACT
    root = PureWindowsPath('C:/fixture/source')
    head = '1234567890abcdef1234567890abcdef12345678'
    events = [{'Package': PACKAGE, 'Action': 'start'}]
    children = {}
    for sub in c['required_subtests']:
        children.setdefault(sub.rsplit('/', 1)[0], []).append(sub)
    def emit(name):
        events.append({'Package': PACKAGE, 'Action': 'run', 'Test': name})
        if name == SKIP:
            events.append({'Package': PACKAGE, 'Action': 'output', 'Test': name, 'Output': 'file.go:1: symlink privileges vary on Windows\n'})
        for child in children.get(name, []): emit(child)
        events.append({'Package': PACKAGE, 'Action': 'skip' if name == SKIP else 'pass', 'Test': name})
    for name in c['selected_roots']:
        if name != EXCLUDED: emit(name)
    events.append({'Package': PACKAGE, 'Action': 'pass'})
    return {'schema': 1, 'source': copy.deepcopy(c['source']), 'mode': copy.deepcopy(c['mode']), 'bounds': copy.deepcopy(c['bounds']), 'claims': copy.deepcopy(c['claims']), 'trace': copy.deepcopy(c['trace']), 'controls': ['positive', 'descendant', 'deadline', 'output'], 'final_mismatches': {'source': [], 'inputs': [], 'sdk': []}, 'source_root': str(root), 'environment': {'GOMOD': str(root/'go.mod'), 'GIT_DIR': str(root/'.git'), 'GIT_WORK_TREE': str(root), 'GIT_INDEX_FILE': str(root/'.git'/'index'), 'CGO_ENABLED':'0', 'GOFLAGS':'-buildvcs=true -mod=readonly -p=2', 'normal_git_config':True}, 'compile_cwd': str(root), 'runtime_cwd':str(root/'cmd'/'circula'), 'private_head':head, 'buildinfo':{'GoVersion':'go1.26.12','Settings':{'GOOS':'windows','GOARCH':'amd64','CGO_ENABLED':'0','vcs':'git','vcs.revision':head,'vcs.modified':'false'}}, 'go_list':{'Name':'main','ImportPath':PACKAGE,'Dir':str(root/'cmd'/'circula'),'Module':{'Main':True,'Path':'github.com/djshellshoxxx/circula','Dir':str(root),'GoMod':str(root/'go.mod'),'GoVersion':'1.26.12'}, **{field:list(v['require']) for field,v in c['go_list'].items()}}, 'events':events, 'exit':0, 'stderr_bytes':0}


class AdmissionTests(unittest.TestCase):
    def test_positive_shape_only(self):
        result = validate(fixture(), CONTRACT)
        self.assertEqual(result['summary']['PASS_identities'],71)
        self.assertFalse(result['authenticity_verified'])
        self.assertEqual(result['processes_executed'],0)

    def test_benign_config_pointer_allowed(self):
        r=fixture();r['environment']['GIT_CONFIG_GLOBAL']='C:/fixture/global.gitconfig'
        self.assertIn('CONSISTENT_DECLARATIONS', validate(r,CONTRACT)['status'])

    def test_source_and_mode_mutants(self):
        mutations=[('source','main','0'*40),('source','final_tree',CONTRACT['source']['aid_tree']),('source','private_parent','0'*40),('source','final_leaves',2714),('mode','CGO_ENABLED','1'),('mode','race',True),('mode','GOOS','linux'),('trace','generator_writes',1),('trace','readonly_freshness_checks',0),('trace','sha256','0'*64),('bounds','process_control','universal containment'),('bounds','poll_seconds',1.0)]
        for field,key,value in mutations:
            with self.subTest(field=field,key=key):
                r=fixture();r[field][key]=value
                with self.assertRaises(ValueError):validate(r,CONTRACT)

    def test_claims_and_boolean_types(self):
        for key in CONTRACT['claims']:
            for bad in [True,0]:
                with self.subTest(key=key,bad=bad):
                    r=fixture();r['claims'][key]=bad
                    with self.assertRaises(ValueError):validate(r,CONTRACT)
        r=fixture();r['schema']=True
        with self.assertRaises(ValueError):validate(r,CONTRACT)

    def test_binding_metadata_mutants(self):
        changes=[('environment','GOMOD','C:/other/go.mod'),('environment','GIT_DIR','C:/other/.git'),('environment','CGO_ENABLED','1'),('environment','GOFLAGS','-buildvcs=false'),('environment','GIT_CONFIG_GLOBAL','NUL'),('environment','GIT_CONFIG_SYSTEM','/dev/null'),('environment','GIT_CONFIG_NOSYSTEM','1'),('buildinfo','GoVersion','go1.26.11')]
        for field,key,value in changes:
            with self.subTest(field=field,key=key):
                r=fixture();r[field][key]=value
                with self.assertRaises(ValueError):validate(r,CONTRACT)
        for field,value in [('compile_cwd','C:/other'),('runtime_cwd','C:/fixture/source'),('private_head',CONTRACT['source']['main']),('exit',False),('stderr_bytes',1)]:
            r=fixture();r[field]=value
            with self.assertRaises(ValueError):validate(r,CONTRACT)
        for key,value in [('vcs.modified','true'),('vcs.revision','f'*40),('-race','true'),('CGO_ENABLED','1')]:
            r=fixture();r['buildinfo']['Settings'][key]=value
            with self.assertRaises(ValueError):validate(r,CONTRACT)

    def test_golist_mutants(self):
        for key,value in [('Error',{'Err':'bad'}),('Incomplete',True),('Name','other'),('ImportPath','wrong'),('Dir','C:/other')]:
            r=fixture();r['go_list'][key]=value
            with self.assertRaises(ValueError):validate(r,CONTRACT)
        for key,value in [('Main',False),('Path','wrong'),('Dir','C:/other'),('GoMod','C:/other/go.mod'),('GoVersion','1.26.11'),('Replace',None)]:
            r=fixture();r['go_list']['Module'][key]=value
            with self.assertRaises(ValueError):validate(r,CONTRACT)
        for field,obligation in CONTRACT['go_list'].items():
            r=fixture();r['go_list'][field].pop()
            with self.assertRaises(ValueError):validate(r,CONTRACT)
            r=fixture();r['go_list'][field].append(r['go_list'][field][0])
            with self.assertRaises(ValueError):validate(r,CONTRACT)
            for excluded in obligation['exclude']:
                r=fixture();r['go_list'][field].append(excluded)
                with self.assertRaises(ValueError):validate(r,CONTRACT)

    def test_event_loss_duplicate_bad_terminal(self):
        for value in [False,0,None,'']:
            r=fixture();r['events'][-1]['Test']=value
            with self.assertRaises(ValueError):validate(r,CONTRACT)
        r=fixture();r['events'].pop()
        with self.assertRaises(ValueError):validate(r,CONTRACT)
        r=fixture();r['events'].insert(2,copy.deepcopy(r['events'][1]))
        with self.assertRaises(ValueError):validate(r,CONTRACT)
        r=fixture();r['events'].append({'Package':PACKAGE,'Action':'output','Output':'after'})
        with self.assertRaises(ValueError):validate(r,CONTRACT)
        r=fixture();r['events'][1]['Package']='other'
        with self.assertRaises(ValueError):validate(r,CONTRACT)

    def test_event_disposition_and_diagnostics(self):
        for action in ['skip','fail']:
            r=fixture();e=next(e for e in r['events'] if e.get('Test')=='TestMigratePreflight' and e['Action']=='pass');e['Action']=action
            with self.assertRaises(ValueError):validate(r,CONTRACT)
        r=fixture();next(e for e in r['events'] if e.get('Test')==SKIP and e['Action']=='output')['Output']='different reason'
        with self.assertRaises(ValueError):validate(r,CONTRACT)
        r=fixture();next(e for e in r['events'] if e.get('Test')==SKIP and e['Action']=='skip')['Action']='pass'
        with self.assertRaises(ValueError):validate(r,CONTRACT)
        r=fixture();r['events'].insert(1,{'Package':PACKAGE,'Action':'run','Test':EXCLUDED})
        with self.assertRaises(ValueError):validate(r,CONTRACT)
        r=fixture();r['events'].insert(1,{'Package':PACKAGE,'Action':'output','Output':'WARNING: DATA RACE'})
        with self.assertRaises(ValueError):validate(r,CONTRACT)
        for first,second in [('DATA ','RACE'),('fatal err','or: crash')]:
            r=fixture();r['events'][1:1]=[{'Package':PACKAGE,'Action':'output','Output':first},{'Package':PACKAGE,'Action':'output','Output':second}]
            with self.assertRaises(ValueError):validate(r,CONTRACT)

    def test_resource_controls_integrity(self):
        for field,value in [('controls',['positive']),('final_mismatches',{'source':['x'],'inputs':[],'sdk':[]})]:
            r=fixture();r[field]=value
            with self.assertRaises(ValueError):validate(r,CONTRACT)


if __name__ == '__main__':
    unittest.main()
