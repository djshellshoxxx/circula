import hashlib,json
from pathlib import Path
R=Path(__file__).resolve().parent; P=R/'profile'; sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest(); read=lambda p:json.loads(p.read_text()); checks=[]
def check(x,s):
 if not x:raise AssertionError(s)
 checks.append(s)
private=read(P/'private-git-fixture.json'); receipts=read(P/'git-fixture-evidence/receipts.json')
check(private['methods']==1 and private['failures']==private['errors']==private['skips']==0 and len(private['actual_git_children'])==len(receipts)==7,'separate private Git fixture1method7children success')
for i,d in enumerate(receipts):
 check(d['exit']==0 and d['stderr_bytes']==0,'privateGit exit0/no stderr: '+str(i))
 check(not any('gpgsign=false' in str(a) or 'hooksPath' in str(a) for a in d['argv']),'ordinary privateGit no signing/hooks bypass: '+str(i))
 for st in ['stdout','stderr']:
  p=P/'git-fixture-evidence'/('%02d.%s.raw'%(i,st));check(p.stat().st_size==d[st+'_bytes'] and sha(p)==d[st+'_sha256'],'privateGit exact complete RAW: '+str(i)+'/'+st)
notes=read(R/'profile-notes.json'); check(sha(R/'profile-notes.json')=='55d31f9da730ac35fb33ac42bc1376590921e3a1e5ba1645f287acb244b60fbf','final ancillary notes55d31 exact')
check(sha(R/'root-composition-proof.json')=='190a736faaf6cfc03468d1a1e790f9a12f15a4d87f93d2ed2fc8bbb9c4f03216','independent root metadata proof190a exact')
check((R/'profile-notes-precomposition-metadata-update.json').is_file() and (R/'original-composition-raw-current-manifest.json').is_file(),'prior notes and actual retained writer RAW inventory preserved')
w=(P/'workflow.yml').read_text();req=read(P/'request.json')
for marker in [req['prefix'],req['launch_message'],req['workflow_path'],req['head'],"go-version: '1.26.12'",'runs-on: ubuntu-24.04','persist-credentials: false','cancel-in-progress: false','timeout-minutes: 40','contents: read','if: always()']:
 check(marker in w,'workflow source binding: '+marker)
check(sha(P/'request.json')=='f26129531b553cd0d735bc4ac378901404bf9961942e697cbb0a6cc81047333a','final request remains frozen preparedf261')
report=read(R/'review-prelaunch.json'); report['checks']+=checks; report['check_count']=len(report['checks']);report['ancillary_notes']={'path':str(R/'profile-notes.json'),'bytes':(R/'profile-notes.json').stat().st_size,'sha256':sha(R/'profile-notes.json')};report['private_git_fixture']={'methods':1,'actual_children':7,'complete_RAW_files':14,'all_exit0':True,'distinct_from_zero_child_mocks':True};report['prelaunch_resolved_findings']=['Corrected only prepared controller diagnostic27inputs and strengthened compile command accounting to exactly1compile-nojson-norace/1normalJSON/1raceJSON with strict mode mutants; prior actual loop remained normal then race. No native failure.','Root ancillary composition filename collision replaced original writer metadata JSON37a5; its original59stdout.raw/59stderr.raw remain, root independent190a proof and own non.raw streams verified. Original JSON bytes not retained/reconstructed; current notes55d31 records limitation. Source/controller/request/runtime pins unchanged.','Reviewer-only model setup initially assumed m.SOURCE was initialized and root proof schema scalar/path order. Corrected independent synthetic model and schema/order; initial reviewer scripts and first guarded logs preserved. These were not native/controller failures.']
report['limits'].append('Original writer composition metadata JSON37a5 is not retained. Retained original streams/current inventory and independently bound root190a proof do not reconstruct or substitute a retention claim for those lost JSON bytes.')
report['frozen']=True;report['worker_finished_prelaunch']=True;report['no_known_prelaunch_blockers']=True
(R/'review-prelaunch.json').write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({'decision':report['decision'],'checks':report['check_count'],'report_bytes':(R/'review-prelaunch.json').stat().st_size,'report_sha256':sha(R/'review-prelaunch.json')}))
