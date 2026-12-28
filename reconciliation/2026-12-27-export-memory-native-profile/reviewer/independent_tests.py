"""Independent inert review tests; exact source pins and rejection boundaries."""
import copy,hashlib,json,re,tempfile,time,unittest
from pathlib import Path
from unittest.mock import patch
import qualify_macos as Q
R=Q.R
ROOT=Path(__file__).resolve().parent
SNAP=Q.INPUT
HEAD='abcdef0123456789abcdef0123456789abcdef01'
UTC='2026-12-27T12:34:56Z'
VERSION='v0.0.0-20261227123456-'+HEAD[:12]
def lifecycle(contract):
 p=contract['package'];out=[{'Package':p,'Action':'start'}]
 def emit(name):
  out.append({'Package':p,'Action':'run','Test':name})
  for sub in contract['required_subtests']:
   if sub.rsplit('/',1)[0]==name:emit(sub)
  out.append({'Package':p,'Action':'pass','Test':name})
 for n in contract['selected_roots']:emit(n)
 return out+[{'Package':p,'Action':'pass'}]
class IndependentTests(unittest.TestCase):
 def setUp(self):
  self.saved=(R.OUT,R.SOURCE,copy.deepcopy(R.SNAPSHOT),list(R.RECEIPTS),dict(R.ENV),R.START,R.MINIMUM.copy())
  R.SNAPSHOT={'vcs':{'head':HEAD,'committer_utc_RFC3339':UTC,'expected_module_version':VERSION}}
 def tearDown(self):R.OUT,R.SOURCE,R.SNAPSHOT,R.RECEIPTS,R.ENV,R.START,R.MINIMUM=self.saved
 def test_canonical_claim_identity(self):
  claim=json.loads((ROOT/'baseline/claim-record.json').read_text());request=Q.load('request.json');ownership=Q.load('ownership.json')
  self.assertEqual(claim['claim_commit'],'9be351d099577bb6498ba6840adc1bed80b92966')
  self.assertEqual((SNAP/'claim-record.json').read_bytes(),(ROOT/'baseline/claim-record.json').read_bytes())
  self.assertEqual(Q.CLAIM_RECORD_SHA256,hashlib.sha256((ROOT/'baseline/claim-record.json').read_bytes()).hexdigest())
  for obj in (request,ownership):
   self.assertEqual(obj['task'],claim['task']['id']);self.assertEqual(obj['profile_owner'],claim['task']['owner']);self.assertEqual(obj['task_claim_commit'],claim['claim_commit']);self.assertEqual(obj['task_claim_state_blob'],claim['state_blob'])
   self.assertEqual((obj['global_owner_state'],obj['xSync']),('ACTIVE','UNRECONCILED'))
 def test_exact_input_and_source_inventory(self):
  request=Q.load('request.json');self.assertEqual(len(request['pins']),124);self.assertEqual(set(request['pins']),Q.required_inputs())
  for n,digest in request['pins'].items():self.assertEqual(hashlib.sha256((SNAP/n).read_bytes()).hexdigest(),digest,n)
  main,union,delta,newer=Q.maps();self.assertEqual((len(main),len(union),len(delta),sum(bool(e['main']) for e in delta),len(newer)),(2711,2729,34,16,28))
  self.assertEqual(sum(e['path'].endswith('.go') for e in delta),33)
  self.assertEqual(len(list((SNAP/'preimages').rglob('*.go'))),15)
  self.assertEqual(len([p for p in (SNAP/'preimages').rglob('*') if p.is_file()]),16)
 def test_exact_old_overlay_and_new_fixture_bytes(self):
  old=ROOT.parent.parent/'circula-backup216-main-combination-macos-20261227/writer'
  expected=ROOT/'baseline/writer/internal/api/export_memory_test.go'
  paths=[p for p in (SNAP/'payloads').rglob('*') if p.is_file()]
  self.assertEqual(len(paths),34)
  for p in paths:
   name=p.relative_to(SNAP/'payloads')
   self.assertEqual(p.read_bytes(),expected.read_bytes() if str(name)=='internal/api/export_memory_test.go' else (old/'payloads'/name).read_bytes(),str(name))
 def test_PREPARED_OPEN_authority_boundary(self):
  req=Q.load('request.json');hashes={n:hashlib.sha256((SNAP/n).read_bytes()).hexdigest() for n in req['pins']}
  self.assertEqual((req['status'],req['launch_authorized'],req['independent_review_sha256']),('PREPARED_NOT_OPEN',False,None))
  with self.assertRaises(RuntimeError):Q.admission_contract(req,hashes)
  opened=copy.deepcopy(req);opened.update(status='OPEN',launch_authorized=True,independent_review_sha256='a'*64)
  self.assertEqual({k for k in req if req[k]!=opened[k]},set(req['root_open_mutable_authority_fields']))
  Q.admission_contract(opened,hashes)
  for k,v in [('launch_authorized',False),('independent_review_sha256',None),('independent_review_sha256','a'*63),('status','PREPARED_NOT_OPEN')]:
   bad=copy.deepcopy(opened);bad[k]=v
   with self.assertRaises(RuntimeError):Q.admission_contract(bad,hashes)
 def test_library_metadata_mutants(self):
  for target in Q.TARGETS:
   raw='synthetic: go1.26.12\npath\t'+Q.MODULE+'/'+target+'.test\nmod\t'+Q.MODULE+'\t'+VERSION+'\n'
   settings={'GOOS':'darwin','GOARCH':'amd64','CGO_ENABLED':'1','-race':'true','vcs':'git','vcs.revision':HEAD,'vcs.modified':'false','vcs.time':UTC}
   raw+=''.join('build\t'+k+'='+v+'\n' for k,v in settings.items());Q.parse_buildinfo(raw,HEAD,True,target)
   mutants=[raw.replace('.test\n','\n'),raw.replace(VERSION,'(devel)'),raw.replace(VERSION,'v1.2.3'),raw.replace(HEAD,'1'*40),raw.replace(UTC,'2026-12-27T12:34:57Z'),raw.replace('CGO_ENABLED=1','CGO_ENABLED=0'),raw.replace('-race=true','-race=false'),raw.replace('vcs.modified=false','vcs.modified=true'),raw+'mod\t'+Q.MODULE+'\t'+VERSION+'\n',raw+'build\tGOOS=darwin\n']
   for i,bad in enumerate(mutants):
    with self.subTest(target=target,mutant=i),self.assertRaises(RuntimeError):Q.parse_buildinfo(bad,HEAD,True,target)
 def test_exact_product_event_contract_and_mutants(self):
  totals={'PASS_roots':0,'PASS_subtests':0,'PASS_identities':0,'terminals':0,'package_PASS':0}
  for c in Q.load('selection.json')['packages'].values():
   events=lifecycle(c);result=Q.validate_events(events,c)
   for k in totals:totals[k]+=result[k]
   mutants=[events[:-1],events[1:],events+[events[-1]],events[:2]+[events[1]]+events[2:]]
   for action in ['skip','fail']:
    bad=copy.deepcopy(events);bad[-2]['Action']=action;mutants.append(bad)
   bad=copy.deepcopy(events);bad[1]['Package']='foreign';mutants.append(bad)
   for sub in c['required_subtests']:mutants.append([e for e in events if e.get('Test')!=sub])
   for i,bad in enumerate(mutants):
    with self.subTest(mutant=i),self.assertRaises(ValueError):Q.validate_events(bad,c)
   split=events[:1]+[{'Package':c['package'],'Action':'output','Output':'DATA '},{'Package':c['package'],'Action':'output','Output':'RACE'}]+events[1:]
   with self.assertRaises(ValueError):Q.validate_events(split,c)
  self.assertEqual(totals,{'PASS_roots':3,'PASS_subtests':5,'PASS_identities':8,'terminals':10,'package_PASS':2})
 def test_error_final_integrity_revokes_synthetic_PASS(self):
  with tempfile.TemporaryDirectory() as td:
   root=Path(td);out=root/'out';out.mkdir();source=root/'source';source.mkdir();workflow=root/'workflow.yml';workflow.write_bytes(b'workflow')
   (out/'capacity-observations.jsonl').write_text('');(out/'input-hashes.json').write_text('{}');R.OUT=out;R.SOURCE=source;R.SNAPSHOT={};R.RECEIPTS=[];R.START=time.monotonic()
   def fake_main():
    path=source/'a.go';path.write_bytes(b'original');R.SNAPSHOT['source']={'a.go':{'sha256':hashlib.sha256(b'original').hexdigest(),'git_mode':'100644'}};R.save('result.json',{'status':'QUALIFIED_SYNTHETIC_ONLY'});path.write_bytes(b'drift')
   with patch.object(Q,'reusable',return_value=True),patch.object(Q,'workflow_path',return_value=workflow),patch.object(R,'initialize',return_value=None),patch.object(Q,'main',side_effect=fake_main):
    with self.assertRaisesRegex(RuntimeError,'final evidence integrity mismatch'):Q.execute(source,out)
   result=json.loads((out/'result.json').read_text());self.assertEqual(result['status'],'BLOCKED_FINAL_INTEGRITY_MISMATCH');self.assertFalse(result['native_macos_qualification'])
   self.assertEqual(result['integrity']['source']['mismatches'],['a.go']);self.assertTrue((out/'evidence-manifest.json').is_file())
 def test_manifest_excludes_only_top_level_directories(self):
  with tempfile.TemporaryDirectory() as td:
   R.OUT=Path(td)
   for name in ['cache/hidden','modules/hidden','tmp/hidden','nested/cache/keep','nested/modules/keep','nested/tmp/keep','RAW.stdout']:
    p=R.OUT/name;p.parent.mkdir(parents=True,exist_ok=True);p.write_bytes(b'RAW')
   Q.archive_manifest();self.assertEqual(set(json.loads((R.OUT/'evidence-manifest.json').read_text())),{'nested/cache/keep','nested/modules/keep','nested/tmp/keep','RAW.stdout'})
 def test_original_helper_bytes_and_runtime_only_namespace_change(self):
  old=ROOT.parent.parent/'circula-backup216-main-combination-macos-20261227/writer'
  for name in ['native_controls.py','macho_buildinfo.py','formatter_fixture.py']:self.assertEqual((SNAP/name).read_bytes(),(old/name).read_bytes())
  self.assertEqual((SNAP/'runtime.py').read_bytes(),(old/'runtime.py').read_bytes().replace(b"EVIDENCE='backup216-main-combination-macos-evidence'",b"EVIDENCE='export-memory-native-evidence'"))
 def test_formatter_readiness_and_source_count_contract(self):
  self.assertEqual(len(Q.SDK_PATHS),7)
  c={'package':Q.READINESS_PACKAGE,'selected_roots':['TestFormatterReadiness'],'required_subtests':[]}
  raw='\n'.join(json.dumps(e) for e in lifecycle(c));self.assertEqual(Q.validate_readiness(raw)['product_tests'],0)
  for bad in [raw.replace('TestFormatterReadiness','TestExportStreamsWithBoundedMemory'),raw.replace('"pass"','"skip"',1),raw+'\n'+json.dumps({'Package':Q.READINESS_PACKAGE,'Action':'pass'})]:
   with self.assertRaises(RuntimeError):Q.validate_readiness(bad)
  source=(SNAP/'qualify_macos.py').read_text();self.assertIn("require(len(result)==42",source);self.assertIn("timeout=15",source)
