"""Independent exact Go SDK primary-source method review. No children."""
import hashlib
import json
from pathlib import Path
import sys
R=Path(__file__).resolve().parent
checks=[];attempts=[]
def audit(event,args):
    if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('primary review forbids children')
sys.addaudithook(audit)
def ck(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def read(p):return json.loads(p.read_text())
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
live=read(R/'review-live-primary-001.json')
source=[]
for i,row in enumerate(live['primary']):
    ck(row['status']=='fulfilled' and row['value']['isError'] is False,'primary fetch succeeded '+str(i))
    item=row['value']['structuredContent'];raw=item['content'].encode()
    ck(hashlib.sha1(b'blob '+str(len(raw)).encode()+b'\0'+raw).hexdigest()==item['sha'],'primary exact Git blob '+str(i))
    ck('/go1.26.12/' in item['display_url'],'exact Go1.26.12 primary '+str(i));source.append(item['content'])
main,tool=source
converter_item=read(R/'review-converter-primary-001.json')['structuredContent'];converter=converter_item['content'];raw=converter.encode()
ck(hashlib.sha1(b'blob '+str(len(raw)).encode()+b'\0'+raw).hexdigest()==converter_item['sha'],'converter exact primary Git blob')
for text,label in [('cfg.ForceHost()','builtin tool uses host target'),('loaderstate.RootMode = modload.NoRoot','builtin tool ignores source module as tool root'),('a1.CacheExecutable = true','builtin tool caches executable'),('b.Do(ctx, a)','builtin tool performs bounded-invocation build action'),('linkAction.CachedExecutable()','minus-n uses actual cached executable'),('fmt.Println(strings.Join(cmdline, " "))','minus-n prints exact command path')]:ck(text in tool,label)
ck('if toolN {' in tool and 'return nil' in tool[tool.index('func runBuiltTool'):],'minus-n returns before tool process execution')
ck('exec.Command(args[0], args[1:]...)' in main and 'cmd.Run()' in main,'formatter dispatches exact supplied child command')
ck('cmd.Stdout = w' in main and 'cmd.Stderr = w' in main,'formatter converts both child streams into event output')
ck('c.Exited(err)' in main and 'defer c.Close()' in main,'formatter records child outcome and closes converter')
ck('c.writeEvent(&event{Action: "start"})' in converter,'converter emits initial package start')
exited=converter[converter.index('func (c *Converter) Exited'):converter.index('// SetFailedBuild')]
ck('if err == nil {' in exited and 'c.result = "pass"' in exited and 'c.result = "fail"' in exited,'converter maps nil child outcome to package pass')
close=converter[converter.index('func (c *Converter) Close'):converter.index('// writeOutputEvent')]
ck('if c.result != ""' in close and 'e := &event{Action: c.result}' in close and 'c.writeEvent(e)' in close,'converter closes with exact result event')
ck('e.Elapsed = &dt' in close,'timestamp mode includes terminal elapsed')
write=converter[converter.index('func (c *Converter) writeEvent'):converter.index('// A lineBuffer')]
ck('e.Package = c.pkg' in write and 'e.Time = &t' in write and 'e.Test = c.testName' in write,'event package and timestamps originate from converter; no test when unnamed')
ck('os.Exit(2)' in main[main.index('func usage()'):main.index('// ignoreSignals')],'unused help draft correctly classified exit2 source-specific assumption')
state=json.loads(live['state']['structuredContent']['content']);task=next(t for t in state['tasks'] if t['id']=='CORE-backup216-unknown-links-wasm-20261226')
ck(task['status']=='active_v4_sdk_readiness_repair' and task['workers_finished'] is False,'live owned task active V4')
ck(state['workers_finished'] is False and state['status']=='active','global active ownership retained')
ck(not attempts,'zero real child attempts')
report={'decision':'PRIMARY_SOURCE_METHOD_FEASIBLE_ONLY','checks':checks,'check_count':len(checks),'real_child_attempts':attempts,'Go_Node_formatter_native_or_wrapper_executed':False,'primary_inputs':{n:sha(R/n) for n in ('review-live-primary-001.json','review-converter-primary-001.json')},'readiness':'Resolved SDK formatter -p PACKAGE.formatter-readiness -t sys.executable -I -c pass: expect only exact package start/pass, zero test IDs; host functional readiness only.','limits':'Static exact upstream source only. Actual SDK discovery/readiness and both strict metadata target observations plus original tests and fault controls remain mandatory.'}
with (R/'review-primary-method-001.json').open('x') as f:json.dump(report,f,indent=2);f.write('\n')
print(json.dumps({'decision':report['decision'],'check_count':len(checks),'real_child_attempts':attempts}))
