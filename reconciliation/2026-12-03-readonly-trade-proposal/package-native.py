from pathlib import Path
import json,hashlib,tarfile,gzip,io,re
r=Path('/home/agent/circula-readonly-trade-proposal-20261203');d=r/'native-evidence';s=json.loads((d/'PUBLIC-native-summary.json').read_text());assert s['success'] and s['private_runtime_removed'] and s['real_index_config_head_unchanged'] and len(s['commands'])==63 and all(c['cleanup']['absent'] for c in s['commands']);files={}
for p in sorted(d.iterdir()):
 assert p.is_file() and not p.is_symlink() and re.fullmatch(r'PUBLIC-[A-Za-z0-9-]+\.(json|jsonl|log)',p.name);files[p.name]=p.read_bytes()
manifest={n:{'bytes':len(b),'sha256':hashlib.sha256(b).hexdigest()} for n,b in files.items()};payload=dict(files);payload['manifest.json']=(json.dumps(manifest,indent=2)+'\n').encode();out=r/'evidence/native-evidence.tar.gz'
with out.open('wb') as raw:
 with gzip.GzipFile(fileobj=raw,mode='wb',mtime=0) as gz:
  with tarfile.open(fileobj=gz,mode='w') as t:
   for n,b in sorted(payload.items()):
    i=tarfile.TarInfo(n);i.size=len(b);i.mode=0o644;i.mtime=0;t.addfile(i,io.BytesIO(b))
with tarfile.open(out) as t:
 assert len(t.getmembers())==len(payload)
 for m in t.getmembers():assert m.isfile() and t.extractfile(m).read()==payload[m.name]
b=out.read_bytes();result={'bytes':len(b),'sha256':hashlib.sha256(b).hexdigest(),'payloads':len(files),'members':len(payload),'all_readback_exact':True,'scope':'Actual first local native35-caseRED/GREENnormal/race/format/vet. SDK/cache/binaries/SQLite/privatecaptures excluded. Same35repeated,not70unique/fullsuite/main/practical/platform/browser/formal qualification.'};(r/'evidence/native-component.json').write_text(json.dumps(result,indent=2)+'\n');print(json.dumps(result))
