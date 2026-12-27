"""Synthetic filesystem/JSON/readiness orchestration only; rejects all children."""
import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import sys
from unittest import mock
P=Path(__file__).resolve().parent
OUT=P/'formatter-regression-runs';OUT.mkdir(exist_ok=True)
n=1
while (OUT/('%03d'%n)).exists():n+=1
OUT=OUT/('%03d'%n);OUT.mkdir(mode=0o700)
attempts=[]
def audit(event,args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('actual child forbidden in formatter regression: '+event)
sys.addaudithook(audit)
spec=importlib.util.spec_from_file_location('formatter_controller',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
checks=[]
def require(value,label):
    checks.append({'check':label,'ok':bool(value)})
    if not value:raise RuntimeError(label)
def rejected(call,label):
    try:call()
    except (RuntimeError,OSError,ValueError,TypeError,AttributeError):require(True,label)
    else:raise RuntimeError('accepted negative formatter fixture: '+label)
header=bytearray(64);header[:7]=b'\x7fELF\x02\x01\x01';header[16:18]=(2).to_bytes(2,'little');header[18:20]=(62).to_bytes(2,'little')
cache=OUT/'cache';cache.mkdir(mode=0o700)
exe=cache/'formatter.fixture';exe.write_bytes(header);exe.chmod(0o700)
actual,manifest=q.validate_formatter_path(str(exe)+'\n',cache)
require(actual==exe and manifest['bytes']==64 and manifest['sha256']==hashlib.sha256(header).hexdigest(),'synthetic owned cache ELF/path/hash accepted without execution')
for raw in (str(exe),str(exe)+'\n\n',str(exe)+' extra\n','"'+str(exe)+'"\n','relative/path\n','/not/present\n',str(exe)+'\r\n',str(cache/'../cache/formatter.fixture')+'\n'):
    rejected(lambda raw=raw:q.validate_formatter_path(raw,cache),'reject malformed/noncanonical discovery '+repr(raw))
outside=OUT/'outside';outside.write_bytes(header);outside.chmod(0o700)
rejected(lambda:q.validate_formatter_path(str(outside)+'\n',cache),'reject ELF outside private cache')
link=cache/'link';link.symlink_to(exe)
rejected(lambda:q.validate_formatter_path(str(link)+'\n',cache),'reject executable symlink')
parentlink=OUT/'cache-link';parentlink.symlink_to(cache,target_is_directory=True)
rejected(lambda:q.validate_formatter_path(str(parentlink/'formatter.fixture')+'\n',cache),'reject parent symlink spelling')
rejected(lambda:q.validate_formatter_path(str(cache)+'\n',cache),'reject directory as formatter')
for name,data,mode in (('wrong-magic',b'x'*64,0o700),('wrong-machine',bytes(header[:18])+b'\x03\x00'+bytes(header[20:]),0o700),('short',bytes(header[:20]),0o700),('nonexec',bytes(header),0o600),('empty',b'',0o700)):
    path=cache/name;path.write_bytes(data);path.chmod(mode)
    rejected(lambda path=path:q.validate_formatter_path(str(path)+'\n',cache),'reject '+name)
with mock.patch.object(q,'FORMATTER_LIMIT',63):rejected(lambda:q.validate_formatter_path(str(exe)+'\n',cache),'reject bounded size overflow')
package=q.PACKAGE+'.formatter-readiness'
events=[{'Time':'2026-12-26T00:00:00.000000001Z','Action':'start','Package':package},{'Time':'2026-12-26T00:00:00.01Z','Action':'pass','Package':package,'Elapsed':0.01}]
def encode(x):return '\n'.join(json.dumps(y) for y in x)+'\n'
raw=encode(events)
require(len(q.validate_formatter_readiness(raw))==2,'exact functional package start/pass accepted')
cases=[[],events[:1],events+events,events[::-1]]
for key,value in (('Test','TestInjected'),('Output','injected'),('unknown',True),('Action','fail'),('Action','skip'),('Package','wrong'),('Time','not-a-time'),('Elapsed',False),('Elapsed',-1),('Elapsed',float('inf'))):
    mutated=copy.deepcopy(events);mutated[1][key]=value;cases.append(mutated)
for index,case in enumerate(cases):rejected(lambda case=case:q.validate_formatter_readiness(encode(case)),'reject bad functional readiness event fixture '+str(index))
rejected(lambda:q.validate_formatter_readiness(raw.replace('"Action": "start"','"Action":"start","Action":"start"',1)),'reject duplicate readiness JSON key')
sdk=OUT/'sdk'
for folder in ('src/cmd/test2json','src/cmd/internal/test2json','src/cmd/go/internal/tool'):(sdk/folder).mkdir(parents=True,exist_ok=True)
shutil.copyfile(P/'reference/go-tool-primary.go',sdk/'src/cmd/go/internal/tool/tool.go')
shutil.copyfile(P/'reference/test2json-main.go',sdk/'src/cmd/test2json/main.go')
(sdk/'src/cmd/internal/test2json/fixture.go').write_text('package test2json\n')
sources=q.formatter_source_inventory(sdk)
require(len(sources)==3,'small exact synthetic SDK source map accepted')
(sdk/'src/cmd/test2json/main.go').write_bytes(b'altered')
rejected(lambda:q.formatter_source_inventory(sdk),'reject official formatter main byte mismatch')
shutil.copyfile(P/'reference/test2json-main.go',sdk/'src/cmd/test2json/main.go')
class FakeRuntime:
    OUT=OUT
    ENV={'GOCACHE':str(cache)}
    RECEIPTS=[]
    def save(self,name,value):(self.OUT/name).write_text(json.dumps(value,sort_keys=True,indent=2)+'\n')
    def save_bytes(self,name,value):(self.OUT/name).write_bytes(value)
    def run(self,*command):
        self.RECEIPTS.append({'command':command,'stderr':{'bytes':0}})
        if len(self.RECEIPTS)==1:
            require(command==('go','tool','-n','test2json'),'exact discovery command orchestration')
            return str(exe)+'\n'
        require(command==(str(exe),'-p',package,'-t',sys.executable,'-I','-c','pass'),'exact observed formatter/Pythonpass readiness command orchestration')
        return raw
old=q.R;q.R=FakeRuntime()
try:
    tool,bound,before=q.prepare_formatter(sdk)
    require(tool==exe and bound==manifest and before==sources,'mocked formatter prepare preserves actual observed boundary')
    require((OUT/'formatter.native').read_bytes()==exe.read_bytes(),'retained formatter copy byte exact')
    q.formatter_phase_binding(sdk,exe,manifest,sources)
    (OUT/'formatter.native').write_bytes(b'mutated')
    rejected(lambda:q.formatter_integrity(exe,manifest),'reject retained binary copy mutation')
    (OUT/'formatter.native').write_bytes(header)
    exe.write_bytes(bytes(header)+b'changed')
    rejected(lambda:q.formatter_integrity(exe,manifest),'reject actual executable mutation')
    exe.write_bytes(header)
    (sdk/'src/cmd/internal/test2json/fixture.go').write_text('package changed\n')
    rejected(lambda:q.formatter_phase_binding(sdk,exe,manifest,sources),'reject formatter source boundary mutation')
finally:q.R=old
require(attempts==[],'zero actual child attempts; no fixture ELF execution')
report={'status':'PASS_FORMATTER_FILESYSTEM_JSON_AND_MOCK_READINESS_ONLY','count':len(checks),'checks':checks,'real_process_attempts':attempts,'Go_Node_SDK_formatter_wrapper_native_executed':False,'scope':'synthetic ELF bytes never executed; SDK build/functional dispatch fully mocked; actual hosted readiness remains required'}
for name in ('checks.json','stdout.raw'):(OUT/name).write_text(json.dumps(report,sort_keys=True,indent=2)+'\n')
(OUT/'stderr.raw').write_bytes(b'')
print(json.dumps({'run':str(OUT),'status':report['status'],'checks':len(checks),'children':len(attempts)}))
