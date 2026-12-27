"""Independent V2 passive API/log/GoList/cwd/TRACE/SDK audit. No artifact execution."""
import argparse,hashlib,json,posixpath,re
from pathlib import Path
ROOT=Path(__file__).resolve().parent
checks=[];observations={}
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def blob(b):return hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()
def js(p):return json.loads(p.read_text(encoding='utf-8'))
def ck(ok,name,detail=None):
    checks.append({'name':name,'pass':bool(ok),**({'detail':detail} if detail is not None else {})})
    if not ok:print('FAIL',name,detail)
def binding(p):return {'path':str(p.relative_to(ROOT)),'bytes':p.stat().st_size,'sha256':sha(p)}
def review(args):
    native=ROOT/'native';run=js(ROOT/'native-api-0.json');jobs=js(ROOT/'native-api-1.json');jobsnext=js(ROOT/'native-api-2.json');arts=js(ROOT/'native-api-3.json');artsnext=js(ROOT/'native-api-4.json')
    launch=args.launch;runid=args.run;jobid=args.job;artifactid=args.artifact
    ck(run['id']==runid and run['run_attempt']==1 and run['head_sha']==launch and run['head_branch']=='automation/circula-coordinator','API exact launch run/attempt1/coordinator')
    ck(run['status']=='completed' and run['conclusion']=='success' and run['event']=='push','API terminal success push')
    publication=js(ROOT/'launch-publication.json')
    ck(run['path']=='.github/workflows/circula-backup216-main-combination-linux-v2.yml' and run['head_commit']['id']==launch and run['head_commit']['tree_id']==publication['tree'] and publication['commit']==launch,'API executed V2 workflow and published launch tree')
    ck(run['head_commit']['message']=='Qualify isolated actual-main PR216 combination Linux V2 20261227','API exact guarded V2 launch message')
    ck(jobs['total_count']==1 and len(jobs['jobs'])==1 and jobsnext['total_count']==1 and jobsnext['jobs']==[],'API complete two jobs pages')
    job=jobs['jobs'][0]
    ck(job['id']==jobid and job['run_id']==runid and job['head_sha']==launch and job['run_attempt']==1 and job['status']=='completed' and job['conclusion']=='success' and job['labels']==['ubuntu-24.04'],'API exact successful native job')
    steps={e['number']:e for e in job['steps']}
    ck(all(steps[i]['conclusion']=='success' for i in (1,2,3,4,5,6,7)),'API all admission/checkouts/SDK/native/upload stages success')
    ck(arts['total_count']==1 and len(arts['artifacts'])==1 and artsnext['total_count']==1 and artsnext['artifacts']==[],'API complete two artifacts pages')
    artifact=arts['artifacts'][0];z=ROOT/'native-original.zip'
    ck(artifact['id']==artifactid and artifact['name']==f'backup216-main-combination-linux-v2-{runid}-1' and artifact['size_in_bytes']==z.stat().st_size and artifact['digest']=='sha256:'+sha(z) and artifact['expired'] is False,'API exact originalZIP artifact ID/name/size/digest')
    wr=artifact['workflow_run'];ck(wr['id']==runid and wr['head_sha']==launch and wr['head_branch']=='automation/circula-coordinator','API artifact exact workflow-run binding')
    logpath=ROOT/'native-job.log';lograw=logpath.read_bytes();log=lograw.decode('utf-8-sig','strict');lines=log.splitlines()
    ck(lograw.startswith(b'\xef\xbb\xbf') and 'Current runner version:' in lines[0] and 'Cleaning up orphan processes' in lines[-1],'full original UTF8BOM hosted log beginning/end')
    records=[]
    for line in lines:
        payload=line.split(' ',1)[1] if ' ' in line else ''
        if payload.startswith('{"command": '):records.append(json.loads(payload))
    receipts=js(native/'receipts.json');commands=[r['command'] for r in receipts]
    ck(records==receipts,'all hosted log receipts equal original artifact receipts in order')
    ck(launch in log and '92e00eb4d805d62d62c84956b86c43b3b71a4350' in log and '[command]/usr/bin/git log -1 --format=%H' in log and 'Artifact ID '+str(artifactid) in log,'hosted checkout and uploaded artifact ID binding')
    ck(sha(z) in log,'hosted uploadedZIP digest binding')
    ck('Process completed with exit code 1' not in log,'hosted native log no failure exit1')
    observations['bindings']={'ZIP':binding(z),'full_log':{**binding(logpath),'lines':len(lines)},'API_pages':[binding(ROOT/f'native-api-{i}.json') for i in range(5)]}
    inputs=native/'inputs';target=js(native/'native-go-list.json');matrix=js(inputs/'path-matrix.json');delta=[e for e in matrix if e['candidate']!=e['base'] and e['path']!='docs/TRACEABILITY.md']
    mainmap={e['path']:e for e in js(inputs/'main-tree.json')['tree'] if e['type']!='tree'}
    excluded={'lock_windows.go','lock_other.go','fileident_link_windows.go','fileident_link_unknown.go','zz_probe_windows_controls_test.go','zz_singlelink_windows_test.go','zz_retention_windows_links_test.go','zz_singlelink_unknown_test.go'}
    active=set(sum((target.get(k,[]) for k in ('GoFiles','TestGoFiles','CgoFiles','XTestGoFiles')),[]))
    expected={Path(e['path']).name for e in delta if e['path'].endswith('.go')}-excluded
    ck(expected<=active and not excluded&active,'actual GoList all Linux-active aid files and proper platform exclusions')
    source=receipts[0]['cwd'];package=source+'/cmd/circula';ck(target['Dir']==package and target['ImportPath']=='github.com/djshellshoxxx/circula/cmd/circula' and target['Module']['Path']=='github.com/djshellshoxxx/circula' and target['Module']['Main'] is True and target['Module']['GoMod']==source+'/go.mod','actual package source/module/root GOMOD binding')
    ck('ops_readiness_test.go' in target['TestGoFiles'] and 'upgrade_test.go' in target['TestGoFiles'] and 'backup_status.go' in target['GoFiles'],'actual unchanged current-main ops/helper/status source discovery')
    for kind in ('GoFiles','TestGoFiles','CgoFiles','XTestGoFiles','IgnoredGoFiles','SFiles','HFiles','CFiles','CXXFiles','MFiles','FFiles','SysoFiles','SwigFiles','SwigCXXFiles'):
        names=target.get(kind,[])
        ck(len(names)==len(set(names)) and all(Path(n).name==n and 'cmd/circula/'+n in mainmap|{e['path']:e['candidate'] for e in delta} for n in names),'actual GoList unique bound names '+kind)
    helper=(inputs/'cwd-proof/upgrade_test.go').read_bytes();baseline=js(native/'baseline-before-manifest.json');final=js(native/'candidate-final-manifest.json');helperpath='cmd/circula/upgrade_test.go';migration='internal/store/migrations/0001_init.sql'
    ck(blob(helper)==mainmap[helperpath]['sha']=='a073edde4a677b0da6662b99a90f579a7a41be2c' and baseline[helperpath]['sha256']==final[helperpath]['sha256']==sha(inputs/'cwd-proof/upgrade_test.go'),'exact unchanged main migration helper matches baseline/final bytes')
    ck(baseline[migration]==final[migration] and mainmap[migration]['sha']=='eac54d8dd17f82efd1016a6ad847130c8061584e','migration present unchanged baseline/final source')
    ck('os.ReadFile(filepath.Join("..", "..", "internal", "store", "migrations", "0001_init.sql"))' in helper.decode() and posixpath.normpath(package+'/../../'+migration)==source+'/'+migration,'unchanged fixture path resolves to bound migration from actual package cwd')
    primary=(inputs/'cwd-proof/go-test-primary.go').read_bytes();ck(blob(primary)=='1eb7905413a0d04337d574ce65591af0c14fb81e' and 'cmd.Dir = a.Package.Dir' in primary.decode(),'pinned Go1.26.12 primary standard packageDir assignment')
    packageindices=[]
    for i,r in enumerate(receipts):
        c=r['command'];ispackage=c[:3]==['go','tool','test2json'] or c[0].endswith('/qualified-normal.test') or c[0].endswith('/qualified-race.test')
        if ispackage:packageindices.append(i)
        ck(r['cwd']==(package if ispackage else source) and r['environment_overrides']=={},'actual narrow package/root cwd and no environment override '+str(i))
    ck(len(packageindices)==4,'only two discoveries/two runtimes use packageDir')
    env=js(native/'environment.json')['qualification'];tools=js(native/'tools-before.json')
    ck(env['GOMOD']==source+'/go.mod' and env['GIT_DIR']==source+'/.git' and env['GIT_WORK_TREE']==source and env['GIT_INDEX_FILE']==source+'/.git/index','explicit root module/GitDir/WorkTree/Index environment')
    goenvs=[(i,json.loads((native/r['stdout']['file']).read_text())) for i,r in enumerate(receipts) if r['command'][:3]==['go','env','-json']]
    ck(len(goenvs)==2 and goenvs[0][1]==goenvs[1][1]==tools['goenv'] and goenvs[-1][0]>max(packageindices),'actual final Goenv matches original root SDK/module/CGO/target/flags after all package commands')
    goversion=[(i,(native/r['stdout']['file']).read_text().strip()) for i,r in enumerate(receipts) if r['command']==['go','version']]
    ck(len(goversion)==2 and all(s=='go version go1.26.12 linux/amd64' for i,s in goversion) and goversion[-1][0]>max(packageindices),'actual final exact SDK Go version after all runtime commands')
    driver=(inputs/'qualify.py').read_text();a=driver.index('def run_in_package');b=driver.index('def validate_command_accounting');fn=driver[a:b]
    ck('before_env=dict(R.ENV)' in fn and 'R.SOURCE=package' in fn and 'finally:' in fn and 'R.SOURCE=root' in fn and "require(R.ENV==before_env" in fn,'exact pinned helper restores root and compares entire rootENV in finally')
    proof=(inputs/'trace-reuse-proof.json').read_bytes();v1=ROOT.parent/'circula-backup216-main-combination-linux-20261227/native'
    ck(proof==(v1/'observed-final-tree.json').read_bytes(),'V2 archived reuse proof byte-identical to original V1 native observed tree')
    generated=(native/'generated/TRACEABILITY.md').read_bytes()
    ck(generated==(inputs/'generated-TRACEABILITY.md').read_bytes()==(v1/'generated/TRACEABILITY.md').read_bytes(),'V2 full TRACE bytes verbatim original native V1 bytes')
    writes=[c for c in commands if c[:3]==['go','run','./scripts/traceability'] and '-check' not in c];fresh=[c for c in commands if c[:3]==['go','run','./scripts/traceability'] and '-check' in c]
    ck(writes==[] and len(fresh)==1,'actual V2 zero TRACE generator writes one readonly freshness')
    capacities=[json.loads(l) for l in (native/'capacity-observations.jsonl').read_text().splitlines()]
    for i,c in enumerate(capacities):
        values=re.findall(r'^MemAvailable:\s+([1-9][0-9]*)\s+kB\s*$',c['raw'],re.M)
        ck(c['error'] is None and len(values)==1 and int(values[0])*1024==c['memory']['memory'] and c['disk']>=0 and c['seconds']>=0,'retained raw MemAvailable parses to capacity observation '+str(i))
    result=js(native/'result.json');mins={k:min((c['memory']['memory'] if k=='memory' else c['disk']) for c in capacities[1:]) for k in ('disk','memory')}
    ck(result['minimum']==mins,'controller minimum accounts all controller observations excluding separate workflow sample')
    reports=js(ROOT/args.artifact_report)
    ck(reports['status']=='PASS_PASSIVE_NATIVE_ARTIFACT_REVIEW' and reports['failed_assertions']==[],'full original artifact review passed')
    observations.update({'run':runid,'job':jobid,'artifact':artifactid,'launch':launch,'source_root':source,'package_dir':package,'package_command_indices':packageindices,'raw_capacity_observations':len(capacities),'minimum':mins,'controller_commands':len(receipts),'RAW_bytes':sum(r[s]['bytes'] for r in receipts for s in ('stdout','stderr')),'stderr_bytes':sum(r['stderr']['bytes'] for r in receipts),'artifact_report':binding(ROOT/args.artifact_report)})
def main():
    p=argparse.ArgumentParser();p.add_argument('--run',type=int,required=True);p.add_argument('--job',type=int,required=True);p.add_argument('--artifact',type=int,required=True);p.add_argument('--launch',required=True);p.add_argument('--artifact-report',required=True);p.add_argument('--report',required=True);args=p.parse_args()
    fatal=None
    try:review(args)
    except Exception as e:fatal=repr(e);ck(False,'context review parsing completes',fatal)
    report={'status':'PASS_V2_API_LOG_SOURCE_CWD_TRACE_SDK_CONTEXT_REVIEW' if not fatal and all(c['pass'] for c in checks) else 'FINDINGS_OR_INCOMPLETE','assertions':len(checks),'checks':checks,'failed_assertions':[c for c in checks if not c['pass']],'observations':observations,'execution':'Python stdlib passive file parsing only. No artifact/controller/Go/SDK/Node/browser/wrapper execution or preparation re-execution.','limits':['Root-retained API/log snapshots, not independent remote API census.','Source/fullSDK not locally rehashed beyond actual archived inputs/TRACE/binaries; source/SDK boundary hashes not continuous audit.','Six SDK tools exclude separate implicit builtin test2json/full SDK/GCC/system audit.','Cooperative capacity/process/deadline/output limits; checkout/SDK setup outside continuous polling; no reservations/hardRSS-outputcaps/wholehostaudit/escapingdescendantcontainment.','Selected isolated actual-main+PR216 Linux normal/race evidence only; no fullsuite/otherplatform/browser/packagedCLI/realdata/fullCI/formal/protection/main/adoption/heldactivation acceptance. All ownership/privacy/policy holds remain.'],'review_script_sha256':sha(Path(__file__))}
    out=ROOT/args.report
    with out.open('x') as f:json.dump(report,f,indent=2,sort_keys=True);f.write('\n')
    print(json.dumps({'status':report['status'],'assertions':len(checks),'failures':report['failed_assertions'],'observations':observations,'report_sha256':sha(out)},indent=2))
    return 0 if report['status'].startswith('PASS') else 1
if __name__=='__main__':raise SystemExit(main())
