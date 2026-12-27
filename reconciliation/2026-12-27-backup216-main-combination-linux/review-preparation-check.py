"""Independent guarded preparation checks. Only private Git metadata children allowed."""
from pathlib import Path
import ast,copy,hashlib,importlib.util,json,os,re,shutil,subprocess,sys,time
from unittest.mock import patch
ROOT=Path(__file__).resolve().parent
PROFILE=ROOT/"profile"
attempt=sys.argv[1] if len(sys.argv)>1 else "001"
if not re.fullmatch(r"[0-9]{3}",attempt):raise RuntimeError("review attempt must be three digits")
OUT=ROOT/("review-preparation-"+attempt)
if OUT.exists():raise RuntimeError("immutable reviewer attempt already exists")
OUT.mkdir(mode=0o700)
(OUT/"reviewer-script.py").write_bytes(Path(__file__).read_bytes())
original_profile=PROFILE
request_copy=json.loads((PROFILE/"request.json").read_text())
PROFILE=OUT/"profile";PROFILE.mkdir()
for name in ["request.json"]+sorted(request_copy["pins"]):
 destination=PROFILE/name;destination.parent.mkdir(parents=True,exist_ok=True);destination.write_bytes((original_profile/name).read_bytes())
CHECKS=[];GIT_COMMANDS=[];NATIVE_ATTEMPTS=[]
def ck(ok,msg):
 CHECKS.append(msg)
 if not ok:raise AssertionError(msg)
def rejects(fn,msg):
 try:fn()
 except (RuntimeError,AssertionError,ValueError,TypeError,KeyError,AttributeError):ck(True,msg);return
 raise AssertionError("accepted negative: "+msg)
def digest(raw):return hashlib.sha256(raw).hexdigest()
def blob(raw):return hashlib.sha1(b"blob "+str(len(raw)).encode()+b"\0"+raw).hexdigest()
def md(raw):return {"mode":"100644","type":"blob","sha":blob(raw)}
sys.dont_write_bytecode=True
ORIGINAL_POPEN=subprocess.Popen
ALLOW_GIT=False
GIT_CWD=None
def block(*args,**kwargs):NATIVE_ATTEMPTS.append(repr(args));raise AssertionError("forbidden native process")
def audit(event,args):
 if event=="subprocess.Popen":
  executable,argv,cwd,env=args
  if not (ALLOW_GIT and Path(str(executable)).name=="git" and Path(cwd).resolve()==GIT_CWD.resolve()):block(event,args)
 elif event in ("os.system","os.fork","os.forkpty","os.posix_spawn","os.exec"):block(event,args)
sys.addaudithook(audit)
for key in dir(os):
 if key in ("system","fork","forkpty","posix_spawn","posix_spawnp") or key.startswith(("exec","spawn")):
  if callable(getattr(os,key)):setattr(os,key,block)
subprocess.Popen=block
spec=importlib.util.spec_from_file_location("independent_combo_driver",PROFILE/"qualify.py")
D=importlib.util.module_from_spec(spec);sys.modules[spec.name]=D;spec.loader.exec_module(D)
R=D.R
ck(not NATIVE_ATTEMPTS,"passive driver import launches no children")
for name in ("qualify.py","runtime.py","native_controls.py","run_guarded_mocks.py"):
 ast.parse((PROFILE/name).read_text());ck(True,"Python AST "+name)
code=(PROFILE/"qualify.py").read_text();tree=ast.parse(code)
for n in ast.walk(tree):
 if isinstance(n,ast.Call) and isinstance(n.func,ast.Attribute) and isinstance(n.func.value,ast.Name):
  ck(not(n.func.value.id=="R" and n.func.attr in ("main","execute")),"no old entry point at line "+str(n.lineno))
selection=D.load("selection.json");roots=selection["selected_tests"];subs=selection["required_subtests"];required=set(roots)|set(subs)
ck(len(roots)==len(set(roots))==31 and len(subs)==len(set(subs))==31 and len(required)==62,"exact31roots31subs62unique")
old=json.loads((ROOT.parent/"circula-backup216-unknown-links-linux-20261226/profile/request.json").read_text())
ck(roots[:27]==old["selected_tests"] and subs==old["required_subtests"],"all old27roots31subs unchanged")
ck(roots[27:]==["TestMigratePreflight","TestCheckConfigRefusesUnloadableTLS","TestBackupStatus","TestBackupStatusUnsignedIsNotHealthy"],"all4mainroots added")
main,union,delta,newer=D.maps()
ck(len(main)==2711 and len(union)==2729 and len(delta)==33 and len(newer)==28,"driver full source maps")
for p in delta:
 ck(main.get(p["path"])==p["main"]==p["base"],"driver preimage "+p["path"])
ck(all(union[n]==e for n,e in newer.items()),"28 main-only metadata preserved")
# Exact prepared request and input admission, using a private OPEN-shaped mock only.
request=json.loads((PROFILE/"request.json").read_text())
ck(request["status"]=="PREPARED_NOT_OPEN" and request["launch_authorized"] is False and request["independent_review_sha256"]=="","frozen preparation remains unexecuted")
ck(set(request["pins"])==D.required_inputs(),"mandatory input pin inventory exact")
hashes={"request.json":digest((PROFILE/"request.json").read_bytes())}
for name,value in request["pins"].items():
 hashes[name]=digest((PROFILE/name).read_bytes());ck(hashes[name]==value,"prepared input pin "+name)
rejects(lambda:D.admission_contract(request,hashes),"PREPARED rejects before any children")
opened=copy.deepcopy(request);opened.update(status="OPEN",launch_authorized=True,independent_review_sha256="c"*64)
ck(D.admission_contract(opened,hashes)==selection,"exact OPEN-shaped contract accepted as guarded mock only")
for key,value in {"main":"0"*40,"main_tree":"0"*40,"aid_tree":"0"*40,"pretrace_tree":"0"*40,"prefix":"wrong/prefix","workflow_path":"wrong.yml","launch_message":"wrong","actual_go_required":"wrong","cgo_enabled":"0","race":False,"independent_review_sha256":"garbage","main_input_paths":[]}.items():
 altered=copy.deepcopy(opened);altered[key]=value
 rejects(lambda altered=altered:D.admission_contract(altered,hashes),"admission rejects "+key)
altered=copy.deepcopy(opened);altered["pins"].pop("qualify.py")
rejects(lambda:D.admission_contract(altered,hashes),"admission missing controller pin rejects")
wronghash=dict(hashes);wronghash["runtime.py"]="0"*64
rejects(lambda:D.admission_contract(opened,wronghash),"admission changed passive runtime rejects")
# Normal inherited config, explicit module and Git identity; no local native call.
initroot=OUT/"initialize";initroot.mkdir();source=initroot/"source";source.mkdir();runner=initroot/"runner";runner.mkdir()
saved_cwd=Path.cwd();os.chdir(source)
try:
 with patch.dict(os.environ,{"RUNNER_TEMP":str(runner),"PATH":"/fixture/path","HOME":"/fixture/home","LANG":"C","XDG_CONFIG_HOME":"/fixture/xdg","GIT_CONFIG_SYSTEM":"/fixture/system"},clear=True):
  D.initialize()
  ck(R.ENV["GOMOD"]==str(source/"go.mod"),"explicit GOMOD")
  ck(all(R.ENV[k]==str(source/v) for k,v in {"GIT_DIR":".git","GIT_WORK_TREE":".","GIT_INDEX_FILE":".git/index"}.items()),"explicit Git directory/worktree/index")
  ck("GIT_CONFIG_GLOBAL" not in R.ENV and "GIT_CONFIG_NOSYSTEM" not in R.ENV,"normal config no suppression")
  ck(R.ENV["HOME"]=="/fixture/home" and R.ENV["XDG_CONFIG_HOME"]=="/fixture/xdg" and R.ENV["GIT_CONFIG_SYSTEM"]=="/fixture/system","normal config locations retained")
  ck(R.ENV["GOFLAGS"]=="-buildvcs=true -mod=readonly -p=2" and R.ENV["CGO_ENABLED"]=="1" and R.ENV["GOTOOLCHAIN"]=="local" and R.ENV["GOOS"]=="linux" and R.ENV["GOARCH"]=="amd64","strict Go config")
  ck(R.ENV["GOCACHE"].startswith(str(runner)) and R.ENV["GOMODCACHE"].startswith(str(runner)),"private caches")
finally:os.chdir(saved_cwd)
# Event oracle positives and adversarial cases are synthetic JSON only.
def ev(action,name="",**kw):return dict({"Action":action,"Package":D.PACKAGE},**({"Test":name} if name else {}),**kw)
def events_for(ids):
 out=[ev("start")]
 def walk(name):
  out.append(ev("run",name))
  for child in sorted(n for n in ids if n.rsplit("/",1)[0]==name and "/" in n):walk(child)
  out.append(ev("pass",name))
 for root in roots:walk(root)
 return out+[ev("pass")]
def raw(events):return "\n".join(json.dumps(x) for x in events)+"\n"
events=events_for(required)
ck(len(D.validate_events(raw(events),required,0,0)["PASS_ids"])==62,"complete62event oracle pass")
mutants={"empty":[],"missing-package":events[:-1],"late-event":events+[ev("output",Output="late")],"duplicate-package":[events[0],events[0]]+events[1:],"wrong-package":[dict(events[0],Package="wrong")]+events[1:],"unknown-action":[events[0],ev("build-fail")]+events[1:],"unknown-id":[events[0],ev("run","TestUnknown")]+events[1:],"duplicate-run":[events[0],events[1],events[1]]+events[2:],"nonobject":[events[0],[]]+events[1:]}
for action in ("skip","fail"):
 m=copy.deepcopy(events);m[-2]["Action"]=action;mutants[action]=m
for marker in ("WARNING: DATA RACE","panic:","fatal error:","last intact archive did not survive retention"):
 mutants[marker]=[events[0],ev("output",Output=marker)]+events[1:]
for label,items in mutants.items():rejects(lambda items=items:D.validate_events(raw(items),required,0,0),"event rejects "+label)
rejects(lambda:D.validate_events(raw(events),required,1,0),"event exit must0")
rejects(lambda:D.validate_events(raw(events),required,0,1),"event stderr mustempty")
# Strict synthetic build metadata oracle; actual SDK ELF bytes remain native work.
revision="a"*40
settings={"GOOS":"linux","GOARCH":"amd64","CGO_ENABLED":"1","vcs":"git","vcs.revision":revision,"vcs.modified":"false"}
def buildraw(values=None,path=None,version="go1.26.12",module="github.com/djshellshoxxx/circula"):
 values=settings if values is None else values
 return "qualified.test: "+version+"\n\tpath\t"+(path or D.PACKAGE)+"\n\tmod\t"+module+"\t(devel)\n"+"".join("\tbuild\t"+k+"="+v+"\n" for k,v in values.items())
ck(D.validate_buildinfo(buildraw(),revision,False)==settings,"normal strict synthetic buildinfo")
ck(D.validate_buildinfo(buildraw(dict(settings,**{"-race":"true"})),revision,True)["-race"]=="true","race strict synthetic buildinfo")
ck(D.validate_buildinfo(buildraw(path=D.PACKAGE+".test"),revision,False)==settings,"source-supported regenerated testmain path")
for key,value in {"GOOS":"darwin","GOARCH":"arm64","CGO_ENABLED":"0","vcs":"hg","vcs.revision":"b"*40,"vcs.modified":"true"}.items():
 rejects(lambda key=key,value=value:D.validate_buildinfo(buildraw(dict(settings,**{key:value})),revision,False),"buildinfo rejects wrong "+key)
for value in ("false","garbage",""):
 rejects(lambda value=value:D.validate_buildinfo(buildraw(dict(settings,**{"-race":value})),revision,False),"normal rejects present race="+value)
rejects(lambda:D.validate_buildinfo(buildraw()+"\tbuild\tGOOS=linux\n",revision,False),"duplicate build setting rejects")
rejects(lambda:D.validate_buildinfo(buildraw(path="wrong/package"),revision,False),"wrong build path rejects")
rejects(lambda:D.validate_buildinfo(buildraw(module="wrong/module"),revision,False),"wrong main module rejects")
rejects(lambda:D.validate_buildinfo(buildraw(version="go1.26.11"),revision,False),"wrong Go version rejects")
rejects(lambda:D.validate_buildinfo(buildraw(),revision,True),"missing race flag rejects on race")
# Capacity source parser exercises bounded kernel-estimate handling.
ck(R.parse_meminfo(b"MemAvailable: 4096 kB\n")["memory"]==4194304,"MemAvailable exact KiB conversion")
for sample in (b"",b"MemAvailable: 0 kB\n",b"MemAvailable: -1 kB\n",b"MemAvailable: 1 MB\n",b"MemAvailable: 1 kB\nMemAvailable: 2 kB\n",b"x"*65537,b"\xff"):
 rejects(lambda sample=sample:R.parse_meminfo(sample),"malformed bounded MemAvailable "+repr(sample[:50]))
# Runtime controller mocks never construct an actual child or signal a real PG.
class Child:
 pid=987654321
 def __init__(self,code):self.returncode=code
 def poll(self):return self.returncode
 def wait(self,timeout=None):return self.returncode
runbase=OUT/"run-mocks";runbase.mkdir();R.OUT=runbase;R.SOURCE=source;R.INPUT=PROFILE;R.START=time.monotonic();R.RECEIPTS=[];R.SNAPSHOT={};R.ENV={"GOFLAGS":"-buildvcs=true -mod=readonly -p=2"}
goodcap={"disk":4<<30,"memory":8<<30}
for label,exitcode,cleanup in [("pass",0,{"group_empty_confirmed":True,"cleanup_errors":[],"cleanup_journal":[]}),("exit1",1,{"group_empty_confirmed":True,"cleanup_errors":[],"cleanup_journal":[]}),("cleanup-error",0,{"group_empty_confirmed":False,"cleanup_errors":["EPERM"],"cleanup_journal":[]})]:
 def fake(command,**kwargs):
  kwargs["stdout"].write((label+" FULL RAW\n").encode());kwargs["stderr"].write(b"");return Child(exitcode)
 with patch.object(R,"capacity",return_value=goodcap),patch.object(R.subprocess,"Popen",side_effect=fake),patch.object(R,"cleanup_process_group",return_value=cleanup):
  if label=="pass":ck(R.run("fixture-command")==label+" FULL RAW\n","run success returns complete RAW")
  else:rejects(lambda:R.run("fixture-command"),"run rejects "+label)
 rec=R.RECEIPTS[-1]
 ck((R.OUT/rec["stdout"]["file"]).read_bytes()==(label+" FULL RAW\n").encode(),"full RAW retained "+label)
 ck(rec["exit"]==exitcode and rec["environment_overrides"]=={},"receipt exact exit/env "+label)
rejects(lambda:R.run("fixture",allowed=(1,)),"product exit override forbidden")
rejects(lambda:R.run("fixture",env_overrides={"GOFLAGS":""}),"percommand env override forbidden")
rejects(lambda:R.run("fixture",control="positive"),"native fixture exception exact command bound")
with patch.object(R,"capacity",return_value={"disk":1,"memory":1}):rejects(lambda:R.run("fixture"),"capacity admission abort beforechild")
ck(R.RECEIPTS[-1]["exit"] is None and R.RECEIPTS[-1]["error"],"capacity failure preserved withoutchild")
# Failure accounting accepts incomplete RAW honestly while preserving bytes.
accounting_raw=b'[]\nnull\nnot-json\n'+json.dumps(ev("run",roots[0])).encode()+b'\n'+json.dumps(ev("pass",roots[0])).encode()+b'\n'+b'\xff\n'
(R.OUT/"accounting.stdout").write_bytes(accounting_raw)
R.RECEIPTS=[{"command":["go","test","-c","./cmd/circula"],"exit":1},{"command":["go","tool","test2json","-t"],"exit":1,"stdout":{"file":"accounting.stdout"}}]
account=D.execution_accounting()
ck(len(account["test_compilations_attempted"])==1 and len(account["target_runtime_commands_attempted"])==1,"failure accounting compile/runtime attempts exact")
ck(account["actual_test_run_events"]==[roots[0]] and account["actual_test_pass_events"]==[roots[0]] and account["malformed_runtime_lines"]==4,"failure accounting partial events/nonobjects/invalidbytes")
ck((R.OUT/"accounting.stdout").read_bytes()==accounting_raw,"accounting never rewrites RAW")
# Execute must retain fresh initialization failures and refuse old attempts untouched.
R.RECEIPTS=[];R.SNAPSHOT={};fresh=OUT/"fresh-initialization-failure";fresh.mkdir()
with patch.dict(os.environ,{"RUNNER_TEMP":str(fresh)},clear=False),patch.object(D,"initialize",side_effect=RuntimeError("synthetic initialization failure")):
 rejects(D.execute,"fresh initialization failure raised")
failure=json.loads((fresh/D.EVIDENCE/"result.json").read_text())
ck(failure["commands"]==0 and failure["test_compilations_attempted"]==[] and failure["target_runtime_commands_attempted"]==[] and failure["native_selected_test_body_started"] is False,"fresh init failure exact zero native accounting")
ck((fresh/D.EVIDENCE/"final-integrity.json").is_file() and (fresh/D.EVIDENCE/"evidence-manifest.json").is_file(),"fresh init failure final evidence complete")
for label,name in (("prior-result","result.json"),("prior-raw","00.stdout"),("prior-blocked","workflow-blocked.json")):
 attempt=OUT/label;folder=attempt/D.EVIDENCE;folder.mkdir(parents=True);(folder/name).write_bytes(b"immutable prior attempt\n")
 before={str(q.relative_to(folder)):digest(q.read_bytes()) for q in folder.rglob("*") if q.is_file()}
 with patch.dict(os.environ,{"RUNNER_TEMP":str(attempt)},clear=False),patch.object(D,"initialize",side_effect=RuntimeError("must not initialize prior attempt")):
  rejects(D.execute,"reuse rejected "+label)
 after={str(q.relative_to(folder)):digest(q.read_bytes()) for q in folder.rglob("*") if q.is_file()}
 ck(before==after,"prior evidence byte inventory unchanged "+label)
# Private Git fixture: all2711 synthetic baseline leaves, actual33 payloads/preimages,
# synthetic unchanged fillers. No original commit or source-completeness claim.
fixture=OUT/"git-fixture";fixture.mkdir();fsource=fixture/"source";fsource.mkdir();finput=fixture/"inputs";finput.mkdir();fout=fixture/"evidence";fout.mkdir();hooks=fixture/"empty-hooks";hooks.mkdir()
fixture_env={k:os.environ[k] for k in ("PATH","HOME","LANG","XDG_CONFIG_HOME","GIT_CONFIG_SYSTEM") if k in os.environ}
fixture_env.update(GIT_DIR=str(fsource/".git"),GIT_WORK_TREE=str(fsource),GIT_INDEX_FILE=str(fsource/".git/index"))
def native_git(*args):
 global ALLOW_GIT,GIT_CWD
 argv=["git",*args]
 ALLOW_GIT=True;GIT_CWD=fsource
 try:
  with patch.object(subprocess,"Popen",ORIGINAL_POPEN):res=subprocess.run(argv,cwd=fsource,env=fixture_env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,check=False)
 finally:ALLOW_GIT=False
 GIT_COMMANDS.append({"command":argv,"exit":res.returncode,"stdout_sha256":digest(res.stdout),"stderr_sha256":digest(res.stderr)})
 if res.returncode:raise RuntimeError(res.stderr.decode(errors="replace"))
 return res.stdout.decode().rstrip("\n")
fm={}
for e in delta:
 name=e["path"]
 dest=finput/"payloads"/name;dest.parent.mkdir(parents=True,exist_ok=True);dest.write_bytes((PROFILE/"payloads"/name).read_bytes())
 if e["main"]:
  pre=(PROFILE/"preimages"/name).read_bytes();q=finput/"preimages"/name;q.parent.mkdir(parents=True,exist_ok=True);q.write_bytes(pre);fm[name]=md(pre)
for n in newer:
 original=PROFILE/"main-inputs"/n
 fm[n]=md(original.read_bytes() if original.is_file() else ("synthetic preserved main "+n+"\n").encode())
fm[D.TRACE]=md(b"synthetic original TRACE\n")
fm["go.mod"]=md((PROFILE/"main-inputs/go.mod").read_bytes())
fm["go.sum"]=md((PROFILE/"main-inputs/go.sum").read_bytes())
for i in range(2711-len(fm)):fm["fixture-fillers/f%04d.txt"%i]=md(("synthetic filler %d\n"%i).encode())
for name,metadata in fm.items():
 path=fsource/name;path.parent.mkdir(parents=True,exist_ok=True)
 if name in {e["path"] for e in delta if e["main"]}:data=(finput/"preimages"/name).read_bytes()
 elif name in newer:
  original=PROFILE/"main-inputs"/name;data=original.read_bytes() if original.is_file() else ("synthetic preserved main "+name+"\n").encode()
 elif name==D.TRACE:data=b"synthetic original TRACE\n"
 elif name in ("go.mod","go.sum"):data=(PROFILE/"main-inputs"/name).read_bytes()
 else:data=("synthetic filler %d\n"%int(Path(name).stem[1:])).encode()
 path.write_bytes(data);ck(blob(data)==metadata["sha"],"fixture baseline "+name)
native_git("init","--initial-branch=fixture-main")
native_git("add","--",".")
native_git("-c","user.name=Independent reviewer","-c","user.email=review@invalid","commit","-m","Synthetic metadata baseline")
fmain=native_git("rev-parse","HEAD");native_git("checkout","--detach",fmain)
fu=dict(fm)
for e in delta:fu[e["path"]]=e["candidate"]
# Native index prediction only; source untouched while building the expected tree.
indexlines="".join(e["mode"]+" "+e["sha"]+"\t"+n+"\n" for n,e in fu.items())
# Ensure actual payload blobs exist before index-info via hash-object writes.
for e in delta:
 native_git("hash-object","-w",str(finput/"payloads"/e["path"]))
# Private temporary index gets union independently of driver's write path.
fixture_env["GIT_INDEX_FILE"]=str(fsource/".git/predicted-index")
native_git("read-tree",fmain)
for e in delta:native_git("update-index","--add","--cacheinfo",e["candidate"]["mode"],e["candidate"]["sha"],e["path"])
fpre=native_git("write-tree");fixture_env["GIT_INDEX_FILE"]=str(fsource/".git/index")
D.INPUT=finput;D.MAIN=fmain;D.MAIN_TREE=native_git("rev-parse","HEAD^{tree}");D.PRETRACE=fpre;D.git=native_git
R.SOURCE=fsource;R.OUT=fout;R.INPUT=finput;R.SNAPSHOT={};R.RECEIPTS=[]
fcalls=[]
def generator_mock(*command,**kw):
 fcalls.append(command)
 if command==("go","run","./scripts/traceability","-head",fmain,"-o",D.TRACE):(fsource/D.TRACE).write_text("synthetic generated TRACE explicit head "+fmain+"\n")
 elif command==("go","run","./scripts/traceability","-head",fmain,"-check","-o",D.TRACE):pass
 else:raise AssertionError("unexpected non-Git fixture command: "+repr(command))
 return ""
with patch.object(R,"run",side_effect=generator_mock):head,ftree,final=D.create_combination(fm,fu,delta,{n:fm[n] for n in newer})
ck(len(fcalls)==2,"one mocked TRACE generation plus one readonly freshness")
ck(native_git("show","-s","--format=%P","HEAD")==fmain,"fixture ordinary candidate sole parent")
ck(native_git("status","--porcelain=v1","--untracked-files=all")=="","fixture source clean")
ck(len(final)==2729 and len(D.manifest(final))==2729,"fixture complete final source bytes modes metadata")
ck(all(final[n]==fu[n] for n in fu if n!=D.TRACE),"fixture all2728 nonTRACE exact")
ck((fout/"generated/TRACEABILITY.md").read_bytes()==(fsource/D.TRACE).read_bytes(),"complete generated TRACE archived")
# Failure fixtures retain every declared addition after staged union and mark missing files.
source_failures=[]
for label in ("generator-failure","missing-added-generator-failure"):
 native_git("reset","--hard",fmain)
 R.OUT=fixture/("evidence-"+label);R.OUT.mkdir();R.SNAPSHOT={"source":D.manifest(fm)};R.RECEIPTS=[]
 added=[e["path"] for e in delta if e["main"] is None]
 def failing_generator(*command,**kw):
  ck(command==("go","run","./scripts/traceability","-head",fmain,"-o",D.TRACE),"failure fixture exact sole generator command "+label)
  ck(all((fsource/n).is_file() for n in added),"all18 added source files present before generator failure "+label)
  if label.startswith("missing"):(fsource/added[0]).unlink()
  raise RuntimeError("synthetic generator failure before any target tests")
 with patch.object(R,"run",side_effect=failing_generator):rejects(lambda:D.create_combination(fm,fu,delta,{n:fm[n] for n in newer}),"generator failure retained "+label)
 D.final_integrity();after=json.loads((R.OUT/"final-integrity.json").read_text())["source"]
 ck(len(after["actual"])==2729 and set(added)<=set(after["actual"]),"failure hashes include all2729 declarations18 additions "+label)
 if label.startswith("missing"):ck(added[0] in after["mismatches"] and "error" in after["actual"][added[0]],"missing added source recorded explicitly")
 ck(native_git("rev-parse","HEAD")==fmain,"no candidate commit after generator failure "+label)
 source_failures.append({"kind":label,"observed_expected_paths":len(after["actual"]),"mismatches":after["mismatches"]})
ck(not NATIVE_ATTEMPTS,"zero forbidden native attempts")
report={"status":"PASS_INDEPENDENT_GUARDED_PREPARATION_CHECKS","checks":len(CHECKS),"checks_log":CHECKS,"profile_hashes":{str(p.relative_to(PROFILE)):digest(p.read_bytes()) for p in PROFILE.rglob("*") if p.is_file() and not any(x in p.relative_to(PROFILE).parts for x in ("__pycache__","mock-runs","preparation-runs","git-fixture-runs"))},"git_commands":GIT_COMMANDS,"fixture":{"synthetic_main":fmain,"synthetic_pretrace":fpre,"synthetic_final":ftree,"synthetic_candidate":head,"main_leaves":2711,"final_leaves":2729,"original_payloads":33,"mocked_generator_calls":[list(c) for c in fcalls]},"source_failure_fixtures":source_failures,"forbidden_native_children":0,"native_sdk_go_node_wrapper_browser_execution":False,"limits":"Guarded stdlib mocks and private Git metadata fixture with synthetic unchanged source leaves and mocked generator; no original-main checkout/runtime/fullqualification/formal/adoption."}
path=OUT/"report.json";path.write_text(json.dumps(report,sort_keys=True,indent=2)+"\n")
print(json.dumps({"report":str(path),"sha256":digest(path.read_bytes()),"checks":len(CHECKS),"Git_metadata_children":len(GIT_COMMANDS),"forbidden_native_children":0}))
