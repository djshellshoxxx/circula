"""Independent metadata source/malformed payload oracle checks; no targets."""
import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import sys
R=Path(__file__).resolve().parent;P=R/'profile';checks=[];attempts=[];sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('metadata oracle review forbids children')
sys.addaudithook(audit)
spec=importlib.util.spec_from_file_location('independent_metadata_oracles',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
def ck(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def reject(call,label):
    try:call()
    except (RuntimeError,ValueError,TypeError,KeyError,AttributeError):checks.append('rejected '+label)
    else:raise AssertionError('accepted '+label)
revision='a'*40;settings={'GOOS':'js','GOARCH':'wasm','CGO_ENABLED':'0','vcs':'git','vcs.revision':revision,'vcs.modified':'false'}
payload={'go_version':'go1.26.12','gomaxprocs':1,'settings':[{'Key':k,'Value':v} for k,v in settings.items()]}
ck(q.validate_buildinfo_payload(copy.deepcopy(payload),revision)['settings']==settings,'exact runtime metadata accepted against independently supplied HEAD')
for key in settings:
    for action in ('missing','duplicate','wrong','nonstring'):
        value=copy.deepcopy(payload);i=next(i for i,x in enumerate(value['settings']) if x['Key']==key)
        if action=='missing':value['settings'].pop(i)
        elif action=='duplicate':value['settings'].append(value['settings'][i].copy())
        else:value['settings'][i]['Value']=True if action=='nonstring' else 'wrong'
        reject(lambda v=value:q.validate_buildinfo_payload(v,revision),action+' required setting '+key)
for label,value in [('wrong Go version',dict(payload,go_version='go1.26.11')),('extra payload key',dict(payload,extra=True)),('wrong settings shape',dict(payload,settings={})),('wrong item keys',dict(payload,settings=[{'key':'GOOS','value':'js'}]))]:reject(lambda v=value:q.validate_buildinfo_payload(v,revision),label)
for expected in ('b'*40,'',None,'a'*39,'A'*40):reject(lambda e=expected:q.validate_buildinfo_payload(payload,e),'independently expected revision '+repr(expected))
extra=copy.deepcopy(payload);extra['settings'].append({'Key':'-compiler','Value':'gc'});ck(q.validate_buildinfo_payload(extra,revision)['settings']['-compiler']=='gc','unrelated unique compiler setting retained without weakening six required settings')
extra['settings'].append({'Key':'-compiler','Value':'gc'});reject(lambda:q.validate_buildinfo_payload(extra,revision),'duplicate unrelated build setting')
event={'Action':'output','Test':q.ROOTS[-1],'Package':q.PACKAGE,'Output':'    zz_qualification_buildinfo_test.go:60: QUALIFICATION_BUILDINFO_JSON '+json.dumps(payload)+'\n'}
encoded=lambda e:json.dumps(e)+'\n';raw=encoded(event)
ck(q.validate_buildinfo_marker(raw,revision)['settings']==settings,'single exact witness source marker accepted')
for key,val in [('Action','pass'),('Test',q.ROOTS[0]),('Package','unrelated')]:
    bad=dict(event);bad[key]=val;reject(lambda b=bad:q.validate_buildinfo_marker(encoded(b),revision),'wrong marker '+key)
for label,output in [('missing newline',event['Output'].rstrip()),('wrong source file',event['Output'].replace('zz_qualification_buildinfo_test.go','other.go')),('missing indentation',event['Output'].lstrip()),('trailing content',event['Output']+'extra'),('malformed JSON',event['Output'].replace('{','{BROKEN',1))]:
    bad=dict(event,Output=output);reject(lambda b=bad:q.validate_buildinfo_marker(encoded(b),revision),label)
reject(lambda:q.validate_buildinfo_marker(raw+raw,revision),'duplicate marker events');reject(lambda:q.validate_buildinfo_marker('',revision),'missing marker')
duplicate=copy.deepcopy(event);duplicate['Output']=duplicate['Output'].replace('"go_version":','"go_version":"go1.26.12","go_version":',1);reject(lambda:q.validate_buildinfo_marker(encoded(duplicate),revision),'duplicate nested JSON payload keys')
complete=[{'Action':'start','Package':q.PACKAGE},{'Action':'run','Package':q.PACKAGE,'Test':q.ROOTS[-1]},event,{'Action':'pass','Package':q.PACKAGE,'Test':q.ROOTS[-1]},{'Action':'pass','Package':q.PACKAGE}]
stream=''.join(encoded(e) for e in complete);ck(q.validate_events(stream,(q.ROOTS[-1],),())=={q.ROOTS[-1]:'pass','':'pass'},'retained explicit binary requires one metadata witness PASS and package PASS')
ck(q.validate_buildinfo_marker(stream,revision)['settings']==settings,'marker and explicit terminal oracles agree')
witness=(P/'module/zz_qualification_buildinfo_test.go').read_text()
ck(witness.count('os.Getenv(')==1 and 'os.Getenv("QUALIFICATION_EXPECTED_REVISION")' in witness and 'debug.ReadBuildInfo()' in witness,'Go witness reads only independently supplied qualification revision and runtime buildinfo')
ck('duplicate embedded build setting' in witness and 'info.GoVersion != "go1.26.12"' in witness and 't.Fatal(' in witness and 'Skip' not in witness,'Go witness strictly fails unavailable/wrong/duplicate metadata without skip')
ck(not attempts,'zero child attempts in independent metadata oracle checks')
report={'decision':'INDEPENDENT_METADATA_ORACLES_SOURCE_MOCKS_PASS_ONLY','check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'controller_sha256':hashlib.sha256((P/'qualify.py').read_bytes()).hexdigest(),'target_executed':False,'limits':'Synthetic metadata JSON/events and source review only; actual retained and implicit WASM binaries must execute successfully before target acceptance.'}
with (R/'review-buildinfo-oracles-001.json').open('x') as f:json.dump(report,f,indent=2);f.write('\n')
print(json.dumps({'decision':report['decision'],'check_count':len(checks),'real_child_attempts':attempts}))
