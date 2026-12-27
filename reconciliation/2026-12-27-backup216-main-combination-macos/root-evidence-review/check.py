from pathlib import Path
import hashlib,json,zipfile,stat,collections
r=Path(__file__).resolve().parent.parent;n=r/'original-native-capture/original-native';c=n.parent
h=lambda b:hashlib.sha256(b).hexdigest()
ret=json.loads((c/'original-manifest.json').read_bytes());m=json.loads((n/'evidence-manifest.json').read_bytes())
assert len(ret['files'])==4161 and len(m)==4160
assert set(m)=={x['path']for x in ret['files']}-{"evidence-manifest.json"}
for x in ret['files']:
 p=n/x['path'];b=p.read_bytes();assert len(b)==x['bytes']and h(b)==x['sha256'];assert p.is_file()and not p.is_symlink()and stat.S_IMODE(p.stat().st_mode)==0o600
 if x['path']in m:assert m[x['path']]=={'bytes':len(b),'sha256':h(b)}
for name in ['inputs/Go-primary/src/cmd/go/internal/cache/cache.go','formatter-sdk-source/src/cmd/go/internal/cache/cache.go']:assert name in m
receipts=json.loads((n/'receipts.json').read_bytes());counts=collections.Counter();passes=[];runtime=[]
for a in receipts:
 for k in ['stdout','stderr']:
  b=(n/a[k]['file']).read_bytes();assert len(b)==a[k]['bytes']and h(b)==a[k]['sha256']
 assert a['group_empty_confirmed']and not a['cleanup_errors']
 for q in a['cleanup_journal']:counts[q.get('result')]+=1
 if '-t'in a['command']and any('qualified-'in z for z in a['command']):
  ev=[json.loads(l)for l in(n/a['stdout']['file']).read_text().splitlines()if l.strip()];ps={e['Test']for e in ev if e['Action']=='pass'and e.get('Test')};assert len(ev)==252 and len(ps)==62;assert not any(e['Action']in ['fail','skip']for e in ev);assert sum(e['Action']=='pass'and not e.get('Test')for e in ev)==1;passes.append(ps);runtime.append({'events':len(ev),'PASS_unique':len(ps),'seconds':a['seconds'],'stdout_bytes':a['stdout']['bytes'],'stderr_bytes':a['stderr']['bytes'],'exit':a['exit']})
assert len(passes)==2 and passes[0]==passes[1]
log=(c/'original-job.log').read_bytes();assert h(log)=='a9f8e18ff12880230dd7dac28fd2f9644a95528a2c993dd5e60c18e868cb20e4'
report={'status':'PASS_ROOT_ORIGINAL_ARCHIVE_MANIFEST_RAW_SELECTED_EVENTS','archive_files':len(ret['files']),'complete_native_manifest_nonself':len(m),'nested_cache_sources_included':2,'receipts':len(receipts),'receipt_RAW_files':2*len(receipts),'receipt_RAW_bytes':sum(a[k]['bytes']for a in receipts for k in ['stdout','stderr']),'receipt_stderr_bytes':sum(a['stderr']['bytes']for a in receipts),'cleanup_entries':sum(len(a['cleanup_journal'])for a in receipts),'cleanup_results':dict(counts),'runtime':runtime,'unique_product_testsubIDs_across_modes':62,'log_bytes':len(log),'log_sha256':h(log),'not_native_execution':True,'limits':['No local full unarchived checkout/fixedSDK rehash or historical host/process attestation','Product selected modes only; no fullsuite/CI/formal/protection/main/adoption','Source-identical parser helpers are shared implementation; this script uses JSON and hashes without importing them']}
print(json.dumps(report,indent=2))
