from pathlib import Path
import hashlib,json
old=Path('/workspace/scratch/7b1543290b2c/circula-backup216-main-combination-macos-20261227/original-native-capture/original-native')
fixture=Path('/workspace/scratch/7b1543290b2c/circula-export-memory-fixture-preparation-20261227/writer/internal/api/export_memory_test.go')
blob=lambda kind,b:hashlib.sha1(kind+b' '+str(len(b)).encode()+b'\0'+b).hexdigest()
def tree(entries):
 d={}
 for path,e in entries.items():
  q=d
  for part in path.split('/')[:-1]:q=q.setdefault(part,{})
  q[path.split('/')[-1]]=(e['git_mode'],e['git_blob'])
 def fold(node):
  raw=b''
  for name,value in sorted(node.items(),key=lambda x:(x[0]+('/'if isinstance(x[1],dict)else'')).encode()):
   mode,sha=('40000',fold(value))if isinstance(value,dict)else value
   raw+=mode.encode()+b' '+name.encode()+b'\0'+bytes.fromhex(sha)
  return blob(b'tree',raw)
 return fold(d)
records={}
for file,expected in [('pretrace-manifest.json','479486432b510561974c956a48d0ef79783bdd3a'),('candidate-final-manifest.json','711dadb7c09af8cb98a7990173c243b922cebc7c')]:
 raw=(old/file).read_bytes();a=json.loads(raw);assert tree(a)==expected
 p='internal/api/export_memory_test.go';assert a[p]['git_blob']=='2b6bb913b31c2141d50945a6f21fbcbceb68e4e9';b=fixture.read_bytes();a[p]={'git_mode':'100644','git_blob':blob(b'blob',b),'bytes':len(b),'sha256':hashlib.sha256(b).hexdigest()}
 assert a[p]['git_blob']=='40e47a3434f8cac7f29ca89defdaefebd817d190'
 records[file]={'source_manifest_sha256':hashlib.sha256(raw).hexdigest(),'original_tree_recomputed':expected,'new_fixture_overlay_expected_tree':tree(a),'leaves':len(a)}
print(json.dumps({'status':'EXPECTED_SOURCE_METADATA_ONLY_NATIVE_UNEXECUTED','records':records,'TRACEpolicy':'final-tree applies ONLYif oldTRACEreuse proven and native-readonlyfreshness succeeds; no TRACEgenerator executed here','fixture_sha256':hashlib.sha256(fixture.read_bytes()).hexdigest()},indent=2))
