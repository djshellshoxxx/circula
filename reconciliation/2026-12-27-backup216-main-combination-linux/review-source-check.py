"""Independent metadata/source preparation review; no native execution."""
from pathlib import Path
import hashlib,json,re,sys,os,subprocess
ROOT=Path(__file__).resolve().parent
COUNT=0
def ck(ok,message):
 global COUNT
 COUNT+=1
 if not ok:raise AssertionError(message)
def h(raw):return hashlib.sha256(raw).hexdigest()
def blob(raw):return hashlib.sha1(b"blob "+str(len(raw)).encode()+b"\0"+raw).hexdigest()
def tree(entries):
 root={}
 for path,v in entries.items():
  d=root;parts=path.split("/")
  for name in parts[:-1]:d=d.setdefault(name,{})
  d[parts[-1]]=(v["mode"],v["sha"])
 def walk(d):
  raw=b""
  for name,v in sorted(d.items(),key=lambda kv:(kv[0]+("/" if isinstance(kv[1],dict) else "")).encode()):
   mode,sha=("40000",walk(v)) if isinstance(v,dict) else v
   raw+=mode.encode()+b" "+name.encode()+b"\0"+bytes.fromhex(sha)
  return hashlib.sha1(b"tree "+str(len(raw)).encode()+b"\0"+raw).hexdigest()
 return walk(root)
def load(name):return json.loads((ROOT/name).read_text())
def blocked(*args,**kwargs):raise AssertionError("native process attempt forbidden")
for key in dir(os):
 if key in ("system","fork","forkpty","posix_spawn","posix_spawnp") or key.startswith(("exec","spawn")):
  if callable(getattr(os,key)):setattr(os,key,blocked)
subprocess.Popen=blocked
s=ROOT/"staging"
a=load("staging/main-tree.json")
ck(a["truncated"] is False,"truncated main")
m={x["path"]:{k:x[k] for k in ("mode","type","sha")} for x in a["tree"] if x["type"]!="tree"}
c=load("staging/candidate-tree.json");p=load("staging/path-matrix.json")
ck(len(m)==2711 and tree(m)=="4257381893b828d1a0e14989bb2c81bd3ca9cfcd","actual main tree")
ck(len(c)==2714 and tree(c)=="801bffd8d25ba35a7e30454c21bdae743f8e6476","full candidate tree")
ck(len(p)==33 and len({x["path"] for x in p})==33,"33 unique payloads")
ck(sum(x["main"] is not None for x in p)==15,"15 preimages")
ck(sum(x["main"] is None for x in p)==18,"18 adds")
u=dict(m)
for row in p:
 path=row["path"];raw=(s/"payloads"/path).read_bytes()
 ck(blob(raw)==row["candidate"]["sha"],"payload blob "+path)
 ck(m.get(path)==row["main"]==row["base"],"main/base preimage "+path)
 ck(c[path]==row["candidate"],"candidate metadata "+path)
 if row["main"]:
  ck(blob((s/"preimages"/path).read_bytes())==row["main"]["sha"],"preimage bytes "+path)
 u[path]=row["candidate"]
ck(len(u)==2729 and tree(u)=="479486432b510561974c956a48d0ef79783bdd3a","preTRACE union")
ck(u["docs/TRACEABILITY.md"]==m["docs/TRACEABILITY.md"],"temporary main TRACE")
changed={x["path"] for x in p}
ck(all(u[k]==v for k,v in m.items() if k not in changed),"all2696 main paths outside33")
proof=load("staging/union-proof.json")
ck(len(proof["main_only_changed"])==28,"28 newer main paths")
for path in proof["main_only_changed"]:ck(u[path]==m[path],"preserved main "+path)
manifest=load("staging/staging-manifest.json")
ck(len(manifest)==54,"54 staged bytes")
for item in manifest:
 raw=(s/item["path"]).read_bytes()
 ck(len(raw)==item["bytes"] and h(raw)==item["sha256"] and blob(raw)==item["git_blob"],"staging "+item["path"])
ops=(s/"main-inputs/cmd/circula/ops_readiness_test.go").read_text()
roots=re.findall(r"^func (Test\w+)\(t \*testing\.T\)",ops,re.M)
ck(roots==["TestMigratePreflight","TestCheckConfigRefusesUnloadableTLS","TestBackupStatus","TestBackupStatusUnsignedIsNotHealthy"],"four current-main roots")
ck("t.Run(" not in ops,"no main readiness subtests")
old=ROOT.parent/"circula-backup216-unknown-links-linux-20261226/profile"
for current,oldname in [("runtime.py","qualify.py"),("native_controls.py","native_controls.py")]:
 ck((ROOT/"profile"/current).read_bytes()==(old/oldname).read_bytes(),"unchanged passive helper "+current)
for q in (s/"main-inputs").rglob("*"):
 if q.is_file():
  rel=q.relative_to(s/"main-inputs").as_posix()
  ck(blob(q.read_bytes())==m[rel]["sha"],"main input "+rel)
report={"status":"PASS_INITIAL_SOURCE_METADATA_ONLY","checks":COUNT,"main":{"tree":tree(m),"leaves":len(m)},"candidate":{"tree":tree(c),"leaves":len(c)},"pretrace_union":{"tree":tree(u),"leaves":len(u)},"payloads":33,"modified":15,"added":18,"main_preserved_paths":28,"current_main_roots":roots,"native_children":0,"limits":"Saved source metadata and selected bytes only; no independently refreshed API, full checkout, native Go/SDK/runtime/formal/main qualification or adoption."}
out=ROOT/"review-initial-source-report.json"
ck(not out.exists(),"review output exists")
out.write_text(json.dumps(report,sort_keys=True,indent=2)+"\n")
print(json.dumps({"report":str(out),"sha256":h(out.read_bytes()),"checks":COUNT}))
