"""Independent synthetic formatter path/readiness oracles, no ELF execution."""
import copy
import hashlib
import importlib.util
import json
import math
import os
from pathlib import Path
import stat
import sys
import tempfile
from unittest import mock
R=Path(__file__).resolve().parent;P=R/'profile';checks=[];attempts=[]
sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('formatter oracle forbids children')
sys.addaudithook(audit)
spec=importlib.util.spec_from_file_location('independent_v4_formatter',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
def ck(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def reject(call,label):
    try:call()
    except (RuntimeError,ValueError,TypeError,KeyError,AttributeError,OSError):checks.append('rejected '+label)
    else:raise AssertionError('accepted '+label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
before={str(p.relative_to(P)):sha(p) for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
with tempfile.TemporaryDirectory(prefix='review-formatter-001-',dir=R) as folder:
    root=Path(folder);cache=root/'cache';cache.mkdir();binary=cache/'observed-test2json';header=bytearray(64)
    header[:7]=b'\x7fELF\x02\x01\x01';header[16:18]=(2).to_bytes(2,'little');header[18:20]=(62).to_bytes(2,'little')
    body=bytes(header)+b'synthetic-not-executed'
    binary.write_bytes(body);binary.chmod(0o700)
    path,manifest=q.validate_formatter_path(str(binary)+'\n',cache)
    ck(path==binary and manifest['bytes']==len(body) and manifest['sha256']==sha(binary),'synthetic ELF path accepted only as inert filesystem fixture')
    for label,raw in [('missing newline',str(binary)),('extra newline',str(binary)+'\n\n'),('empty',''),('relative','cache/tool\n'),('carriage return',str(binary)+'\r\n'),('NUL',str(binary)+'\0\n'),('quoted','"'+str(binary)+'"\n'),('space',str(binary)+' --flag\n'),('traversal',str(cache)+'/../cache/'+binary.name+'\n'),('double separator',str(cache)+'//'+binary.name+'\n'),('two paths',str(binary)+' '+str(binary)+'\n')]:reject(lambda raw=raw:q.validate_formatter_path(raw,cache),label)
    outside=root/'outside';outside.write_bytes(body);outside.chmod(0o700)
    reject(lambda:q.validate_formatter_path(str(outside)+'\n',cache),'outside private cache')
    link=cache/'link';link.symlink_to(binary)
    reject(lambda:q.validate_formatter_path(str(link)+'\n',cache),'final symlink even inside cache')
    nested=cache/'nested';nested.mkdir();(cache/'alias').symlink_to(nested,target_is_directory=True);child=nested/'tool';child.write_bytes(body);child.chmod(0o700)
    reject(lambda:q.validate_formatter_path(str(cache/'alias/tool')+'\n',cache),'symlink parent even inside cache')
    reject(lambda:q.validate_formatter_path(str(cache)+'\n',cache),'cache directory as executable')
    reject(lambda:q.validate_formatter_path(str(cache/'missing')+'\n',cache),'missing executable')
    binary.chmod(0o600);reject(lambda:q.validate_formatter_path(str(binary)+'\n',cache),'non-executable');binary.chmod(0o700)
    for label,bad in [('empty',b''),('short ELF',bytes(header[:63])),('WASM',b'\0asm\1\0\0\0'+b'x'*80),('wrong class',body[:4]+b'\x01'+body[5:]),('wrong endian',body[:5]+b'\x02'+body[6:]),('wrong machine',body[:18]+b'\x03\0'+body[20:]),('not executable ELF',body[:16]+b'\x01\0'+body[18:])]:
        binary.write_bytes(bad);reject(lambda:q.validate_formatter_path(str(binary)+'\n',cache),label)
    binary.write_bytes(body)
    with binary.open('r+b') as out:out.truncate(q.FORMATTER_LIMIT+1)
    reject(lambda:q.validate_formatter_path(str(binary)+'\n',cache),'oversize sparse ELF rejected before hashing')
    binary.write_bytes(body)
    out=root/'retained';out.mkdir();(out/'formatter.native').write_bytes(body)
    runtime=type('Runtime',(),{'ENV':{'GOCACHE':str(cache)},'OUT':out})()
    with mock.patch.object(q,'R',runtime):
        ck(q.formatter_integrity(binary,manifest)==manifest,'actual synthetic cache fixture and retained copy hash agree')
        (out/'formatter.native').write_bytes(body+b'changed');reject(lambda:q.formatter_integrity(binary,manifest),'retained formatter changed')
        (out/'formatter.native').write_bytes(body);binary.write_bytes(body+b'changed');reject(lambda:q.formatter_integrity(binary,manifest),'cache executable changed')
        binary.write_bytes(body)
pkg=q.PACKAGE+'.formatter-readiness'
events=[{'Time':'2026-12-26T23:00:00Z','Action':'start','Package':pkg},{'Time':'2026-12-26T23:00:00.123456789Z','Action':'pass','Package':pkg,'Elapsed':0.001}]
encode=lambda events:'\n'.join(json.dumps(e) for e in events)+'\n'
ck(q.validate_formatter_readiness(encode(events))==events,'exact host readiness package start/pass accepted; zero Go test IDs')
for label,change in [('one event',lambda e:e.pop()),('extra event',lambda e:e.append(e[-1].copy())),('reverse order',lambda e:e.reverse()),('skip',lambda e:e[-1].update(Action='skip')),('fail',lambda e:e[-1].update(Action='fail')),('wrong package',lambda e:e[-1].update(Package='other')),('empty Test key',lambda e:e[-1].update(Test='')),('named test',lambda e:e[-1].update(Test='TestMadeUp')),('output key',lambda e:e[-1].update(Output='')),('unexpected key',lambda e:e[0].update(extra=True)),('start elapsed',lambda e:e[0].update(Elapsed=0)),('missing elapsed',lambda e:e[-1].pop('Elapsed')),('missing timestamp',lambda e:e[0].pop('Time'))]:
    bad=copy.deepcopy(events);change(bad);reject(lambda bad=bad:q.validate_formatter_readiness(encode(bad)),label)
for value in (-1,True,None,'0',math.inf,math.nan):
    bad=copy.deepcopy(events);bad[-1]['Elapsed']=value;reject(lambda bad=bad:q.validate_formatter_readiness(encode(bad)),'elapsed '+repr(value))
for value in ('','2026-12-26T23:00:00','not-time','2026-13-26T23:00:00Z','2026-12-26T23:00:00.1234567890Z',None,42):
    bad=copy.deepcopy(events);bad[0]['Time']=value;reject(lambda bad=bad:q.validate_formatter_readiness(encode(bad)),'timestamp '+repr(value))
for label,raw in [('duplicate Action key',encode(events).replace('"Action": "start"','"Action": "start", "Action": "start"',1)),('blank line',encode(events)+'\n'),('nonobject',encode(events).splitlines()[0]+'\n[]\n'),('truncated JSON',encode(events)[:-2])]:reject(lambda raw=raw:q.validate_formatter_readiness(raw),label)
after={str(p.relative_to(P)):sha(p) for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
ck(before==after,'frozen profile unchanged');ck(not attempts,'zero real child attempts or native fixture execution')
report={'decision':'INDEPENDENT_FORMATTER_SYNTHETIC_ORACLES_PASS_ONLY','check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'profile_unchanged':before==after,'controller_sha256':sha(P/'qualify.py'),'target_executed':False,'synthetic_ELF_executed':False,'limits':'Filesystem-only synthetic ELF headers and synthetic readiness JSON. These checks do not establish actual SDK formatter discovery, host readiness, Go/WASM tests or target metadata.'}
with (R/'review-formatter-oracles-001.json').open('x') as f:json.dump(report,f,indent=2);f.write('\n')
print(json.dumps({'decision':report['decision'],'check_count':len(checks),'real_child_attempts':attempts}))
