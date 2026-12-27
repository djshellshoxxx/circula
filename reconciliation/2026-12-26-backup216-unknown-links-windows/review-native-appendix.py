"""Offline append-only additional native evidence checks; no child execution."""
from pathlib import Path,PureWindowsPath
import hashlib,json,zipfile
R=Path(__file__).resolve().parent;N=R/'native';P=R/'profile'
load=lambda p:json.loads(p.read_text());sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest()
checks=[]
def check(ok,label):
 assert ok,label;checks.append(label)
run=load(R/'review-native-primary-0.json');jobs=load(R/'review-native-primary-1.json');arts=load(R/'review-native-primary-3.json');a=arts['artifacts'][0];j=jobs['jobs'][0]
check(run['id']==52059264725 and run['head_sha']=='7f008e5d863942fe9954eac690b337045182e759' and run['run_attempt']==1 and run['conclusion']=='success','fresh primary exact run/launch/attempt SUCCESS')
check(len(jobs['jobs'])==1 and j['id']==160968238293 and j['conclusion']=='success' and j['labels']==['windows-2022'],'fresh primary job Windows identity SUCCESS')
check(load(R/'review-native-primary-2.json')['jobs']==[] and load(R/'review-native-primary-4.json')['artifacts']==[],'fresh primary job/artifact empty second pages')
check(len(arts['artifacts'])==1 and a['id']==17955803001 and a['digest']=='sha256:'+sha(R/'native-original.zip') and a['size_in_bytes']==(R/'native-original.zip').stat().st_size,'fresh primary artifact digest/size exact original ZIP')
req=load(N/'inputs/request.json');spec=load(N/'inputs/candidate.json')
check({x.name for x in (N/'inputs').iterdir()}==set(req['input_sha256'])|{'request.json','actual-workflow.yml'} and len(list((N/'inputs').iterdir()))==31,'exact31 archived executed inputs no extras')
check({x.name for x in (N/'preimages').iterdir()}==set(spec['preimages']) and len(spec['preimages'])==11,'exact11 archived original preimages no extras')
rs=load(N/'receipts.json');compile=rs[21]['argv'];source=PureWindowsPath(rs[0]['cwd']);target=PureWindowsPath(compile[4])
check(compile[1:4]==['test','-c','-o'] and compile[-1]=='./cmd/circula' and target.parts[-2:]==('cache','qualified.test.exe') and not target.is_relative_to(source),'explicit native package compile emits only private cache binary outside checkout')
check(sum(x['argv'][1:3]==['test','-c'] for x in rs)==1 and sum(x['argv'][1:3]==['test','-json'] for x in rs)==1,'exactly one compile and one normal JSON selection')
listing=load(N/'native-go-list.json')
check('zz_singlelink_supported_test.go' in listing['TestGoFiles'] and 'zz_singlelink_unknown_test.go' in listing['IgnoredGoFiles'] and 'fileident_link_unknown.go' in listing['IgnoredGoFiles'],'actual Windows supported helper included; unknown helpers excluded')
check((N/'inputs/zz_singlelink_supported_test.go').read_bytes()==(P/'zz_singlelink_supported_test.go').read_bytes() and b'const testHasNativeLinkCount = true' in (N/'inputs/zz_singlelink_supported_test.go').read_bytes(),'exact supported-capability constant true source executed on Windows')
with zipfile.ZipFile(R/'native-original.zip') as z:
 for info in z.infolist():check((info.external_attr>>16)&0o170000 in {0,0o100000},'ZIP member is not a symlink/special type: '+info.filename)
base=load(R/'review-native.json');oldchecks=load(R/'review-native-checks.json')
for name in ['review-native.json','review-native-checks.json']:
 out=R/name.replace('.json','-base.json');assert not out.exists();out.write_bytes((R/name).read_bytes())
base['independent_primary_API_verified']=True;base['archived_input_bindings']=31;base['archived_original_preimages']=11;base['total_archived_bindings']=42;base['compile_commands']=1;base['normal_JSON_selections']=1
base['source_scope_assessment']='Current supported test helper is required/compiled with consttrue, so supported byte-zeroing and wipe-callback positive assertions remain active. Exact source PASS outcomes bind fatal assertions; no separate per-assertion telemetry. Actual unknown-platform fallback remains ignored/unqualified.'
base['retention_note']='Base949check review, full native run001stdout/stderr, script and API snapshots retained before this appendix; earlier prelaunch reviewer138checklog/report limitation remains as recorded. No new native execution.'
base['checks_file']=str(R/'review-native-checks.json');base['appendix_script']={'path':str(Path(__file__)),'bytes':Path(__file__).stat().st_size,'sha256':sha(Path(__file__))};base['primary_API_files']={str(i):{'path':str(R/f'review-native-primary-{i}.json'),'sha256':sha(R/f'review-native-primary-{i}.json')} for i in range(5)}
oldchecks['checks']+=checks;oldchecks['count']=len(oldchecks['checks']);(R/'review-native-checks.json').write_text(json.dumps(oldchecks,indent=2)+'\n');(R/'review-native.json').write_text(json.dumps(base,indent=2)+'\n');print(json.dumps({'decision':base['decision'],'checks':oldchecks['count'],'review_sha256':sha(R/'review-native.json'),'checks_sha256':sha(R/'review-native-checks.json'),'review_bytes':(R/'review-native.json').stat().st_size}))
