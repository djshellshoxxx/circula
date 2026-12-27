from pathlib import Path
import copy, hashlib, importlib.util, json, sys

sys.dont_write_bytecode = True
root = Path(__file__).resolve().parent
writer = root.parent / 'writer'
attempts = []
def guard(event, args):
    if event.startswith(('subprocess.', 'os.exec', 'os.spawn', 'os.posix_spawn')) or event in ('os.system', 'os.fork', 'os.forkpty', 'pty.spawn', 'socket.connect'):
        attempts.append(event)
        raise RuntimeError('forbidden process/network operation')
sys.addaudithook(guard)
paths = ['admission.py', 'admission-contract.json']
before = {n: hashlib.sha256((writer/n).read_bytes()).hexdigest() for n in paths}
spec = importlib.util.spec_from_file_location('reviewed_admission', writer/'admission.py')
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
c = json.loads((writer/'admission-contract.json').read_text())
old = json.loads((root/'immutable-windows-request.json').read_text())
refs = {'windows-windows-profile.json':'windows-profile.json', 'windows-qualify_windows.py':'qualify_windows.py', 'windows-windows_results.py':'windows_results.py', 'windows-windows_runtime.py':'windows_runtime.py'}
checks = []
def check(ok, name):
    checks.append({'check':name,'PASS':bool(ok)})
    if not ok: raise AssertionError(name)
for file, key in refs.items():
    check(hashlib.sha256((writer/'reference'/file).read_bytes()).hexdigest()==old['input_sha256'][key], 'independent immutable request pins '+key)
profile=json.loads((writer/'reference/windows-windows-profile.json').read_text())
ops=['TestMigratePreflight','TestCheckConfigRefusesUnloadableTLS','TestBackupStatus','TestBackupStatusUnsignedIsNotHealthy']
check(c['selected_roots']==profile['selected_roots']+ops and c['required_subtests']==profile['required_subtests'], 'exact old selection plus four main ops roots')
check(c['mode']['CGO_ENABLED']=='0' and c['mode']['race'] is False, 'explicit intended CGO0 normal mode')
rootpath=r'C:\circula-source'
events=[{'Action':'start','Package':module.PACKAGE}]
def walk(name):
    events.append({'Action':'run','Package':module.PACKAGE,'Test':name})
    for sub in sorted(c['required_subtests']):
        if sub.rsplit('/',1)[0]==name: walk(sub)
    if name==module.SKIP: events.append({'Action':'output','Package':module.PACKAGE,'Test':name,'Output':'fixture.go:1: symlink privileges vary on Windows\n'})
    events.append({'Action':'skip' if name==module.SKIP else 'pass','Package':module.PACKAGE,'Test':name})
for name in c['selected_roots']:
    if name!=module.EXCLUDED: walk(name)
events.append({'Action':'pass','Package':module.PACKAGE})
r={k:copy.deepcopy(c[k]) for k in ('schema','source','mode','claims','bounds','trace')}
r.update(controls=['positive','descendant','deadline','output'], final_mismatches={'source':[],'inputs':[],'sdk':[]},exit=0,stderr_bytes=0,source_root=rootpath,compile_cwd=rootpath,runtime_cwd=rootpath+r'\cmd\circula',private_head='a'*40,events=events)
r['environment']={'GOMOD':rootpath+r'\go.mod','GIT_DIR':rootpath+r'\.git','GIT_WORK_TREE':rootpath,'GIT_INDEX_FILE':rootpath+r'\.git\index','GOFLAGS':'-buildvcs=true -mod=readonly -p=2','CGO_ENABLED':'0','normal_git_config':True}
r['buildinfo']={'GoVersion':'go1.26.12','Settings':{'GOOS':'windows','GOARCH':'amd64','CGO_ENABLED':'0','vcs':'git','vcs.revision':'a'*40,'vcs.modified':'false'}}
r['go_list']={'Name':'main','ImportPath':module.PACKAGE,'Dir':rootpath+r'\cmd\circula','Module':{'Main':True,'Path':'github.com/djshellshoxxx/circula','Dir':rootpath,'GoMod':rootpath+r'\go.mod','GoVersion':'1.26.12'}}
for field, obligations in c['go_list'].items(): r['go_list'][field]=list(obligations['require'])
check(module.validate(r,c)['authenticity_verified'] is False,'positive synthetic declarations never attest authenticity')
def reject(name, change):
    value=copy.deepcopy(r);change(value)
    try: module.validate(value,c)
    except (ValueError,TypeError,KeyError): check(True,name);return
    check(False,name)
for field,value in [('Main',False),('Path','wrong'),('Dir',r'C:\other'),('GoMod',r'C:\other\go.mod'),('GoVersion','1.26.11'),('Replace',{})]:
    reject('wrong/replaced module '+field, lambda x,f=field,v=value:x['go_list']['Module'].__setitem__(f,v))
for field,value in [('Error',{'Err':'synthetic'}),('Incomplete',True)]: reject('package '+field,lambda x,f=field,v=value:x['go_list'].__setitem__(f,v))
for bad in [False,0,None,'']:
    reject('malformed package Test '+repr(bad),lambda x,v=bad:x['events'][-1].__setitem__('Test',v))
for bad in ['windows-wrong','linux']:
    reject('wrong GOOS '+bad,lambda x,v=bad:x['mode'].__setitem__('GOOS',v))
reject('CGO1 is distinct mode',lambda x:x['mode'].__setitem__('CGO_ENABLED','1'))
reject('race not this mode',lambda x:x['buildinfo']['Settings'].__setitem__('-race','true'))
reject('retained runtime ROOT cwd',lambda x:x.__setitem__('runtime_cwd',rootpath))
reject('wrong GOMOD',lambda x:x['environment'].__setitem__('GOMOD',r'C:\other\go.mod'))
reject('dirty binary stamp',lambda x:x['buildinfo']['Settings'].__setitem__('vcs.modified','true'))
reject('missing package pass',lambda x:x['events'].pop())
reject('extra event after terminal',lambda x:x['events'].append({'Action':'output','Package':module.PACKAGE,'Output':'late'}))
reject('duplicate run',lambda x:x['events'].insert(2,copy.deepcopy(x['events'][1])))
reject('substituted unexpected identity',lambda x:x['events'][1].__setitem__('Test','TestSyntheticRogue'))
reject('missing ignore source',lambda x:x['go_list']['IgnoredGoFiles'].remove('zz_singlelink_unknown_test.go'))
reject('skip waived to pass',lambda x:next(e for e in x['events'] if e.get('Test')==module.SKIP and e['Action']=='skip').__setitem__('Action','pass'))
reject('native claim false integer',lambda x:x['claims'].__setitem__('native_qualification',0))
reject('boolean exit',lambda x:x.__setitem__('exit',False))
reject('regenerated TRACE',lambda x:x['trace'].__setitem__('generator_writes',1))
def fragments(x):
    x['events'][-1:-1]=[{'Action':'output','Package':module.PACKAGE,'Output':'DATA RA'},{'Action':'output','Package':module.PACKAGE,'Output':'CE\n'}]
reject('diagnostic split across output chunks',fragments)
benign=copy.deepcopy(r);benign['environment']['GIT_CONFIG_GLOBAL']=r'C:\config\gitconfig';check(module.validate(benign,c)['authenticity_verified'] is False,'benign global config pointer retained')
check(not attempts,'zero forbidden process/network attempts')
check(before=={n:hashlib.sha256((writer/n).read_bytes()).hexdigest() for n in paths},'source unchanged through independent checks')
report={'status':'PASS_SOURCE_AND_SYNTHETIC_DECLARATION_REVIEW_ONLY','checks':checks,'source_hashes':before,'forbidden_attempts':attempts,'limits':['No native Windows, Go, SDK, wrapper, controller, PR/ref or workflow execution.','Synthetic declarations are shape/consistency controls, not actual evidence measurements or authenticity proof.','Historical Windows immutable request freshly fetched independently; other source files checked against its pins and supplied recovered inputs.','Contract must be separately pinned/reviewed by any future controller; passing with an attacker-chosen contract is not a trust claim.','Initial source findings and writer repairs are preparation defects, not native/product failures.']}
with (root/'review-002-report.json').open('x') as f:f.write(json.dumps(report,indent=2)+'\n')
print(json.dumps({'status':report['status'],'checks':len(checks),'forbidden_attempts':attempts,'source_hashes':before}))
