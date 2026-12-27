from pathlib import Path
import hashlib,json,re

root=Path(__file__).resolve().parent
writer=root.parent/'writer'
recovered=root.parent.parent/'circula-backup216-evidence-recovery-20261227T1000Z/v2-native/inputs'
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
checks=[]
def check(ok,name):
    checks.append({'check':name,'PASS':bool(ok)})
    if not ok:raise AssertionError(name)
independent=json.loads((root/'review-002-report.json').read_text())
check(len(independent['checks'])==39 and all(x['PASS'] for x in independent['checks']),'39 independent synthetic and reference checks passed')
check(not independent['forbidden_attempts'],'zero forbidden independent process/network attempts')
for name,h in independent['source_hashes'].items():check(digest(writer/name)==h,'final unchanged independent-reviewed source '+name)
manifest=json.loads((writer/'public-files.json').read_text())
for name,meta in manifest['files'].items():
    p=writer/name;check(p.stat().st_size==meta['bytes'] and digest(p)==meta['sha256'],'frozen public file '+name)
inputs=json.loads((writer/'source-input-manifest.json').read_text())
for item in inputs:
    p=writer/item['path'] if item['path'].startswith('reference/') else recovered/item['path']
    check(p.stat().st_size==item['bytes'] and digest(p)==item['sha256'],'source input '+item['path'])
c=json.loads((writer/'admission-contract.json').read_text());request=json.loads((recovered/'request.json').read_text())
for ck,rk in [('main','main'),('main_tree','main_tree'),('aid_tree','aid_tree'),('pretrace_tree','pretrace_tree'),('final_tree','final_tree')]:check(c['source'][ck]==request[rk],'same archived Linux source identity '+ck)
trace=(recovered/'generated-TRACEABILITY.md').read_bytes();check(len(trace)==c['trace']['bytes'] and hashlib.sha256(trace).hexdigest()==c['trace']['sha256'],'actual recovered original TRACE bound')
ops=(recovered/'main-inputs/cmd/circula/ops_readiness_test.go').read_text();names=re.findall(r'^func (Test\w+)\(',ops,re.M)
check(names==['TestMigratePreflight','TestCheckConfigRefusesUnloadableTLS','TestBackupStatus','TestBackupStatusUnsignedIsNotHealthy'] and '.Run(' not in ops,'four new untagged ops roots no literal subtests')
for name,tag in [('fileident_link_windows.go','windows'),('zz_singlelink_supported_test.go','unix || windows'),('fileident_link_unknown.go','!unix && !windows'),('zz_singlelink_unknown_test.go','!unix && !windows')]:
    body=(recovered/'payloads/cmd/circula'/name).read_text();check(body.startswith('//go:build '+tag+'\n'),'specific source build tag '+name)
guarded=json.loads((writer/'attempts/001/report.json').read_text());check(guarded['status']=='PASS' and guarded['unittest_methods']==9 and guarded['failures']==guarded['errors']==guarded['skipped']==0 and guarded['forbidden_process_or_native_library_attempts']==[],'writer nine guarded Python methods only')
for n,h in guarded['input_sha256'].items():check(digest(writer/n)==h and digest(writer/'attempts/001/inputs'/n)==h,'actual guarded input snapshot '+n)
readme=(writer/'README.md').read_text();check('not a native qualification profile' in readme and 'CGO1' in readme and 'NEW obligations' in readme and 'not inherited' in readme,'source/preparation and mode/new-obligation limits explicit')
check('edited in place' in readme and 'LF-normalized' in readme,'working-draft and normalized-copy provenance limits explicit')
report={'status':'APPROVED_SOURCE_PREPARATION_ONLY_NATIVE_WINDOWS_UNEXECUTED','findings_open':[],'independent_checks':39,'final_binding_checks':len(checks),'final_bindings':checks,'hashes':{'README.md':digest(writer/'README.md'),'public-files.json':digest(writer/'public-files.json'),'admission.py':digest(writer/'admission.py'),'admission-contract.json':digest(writer/'admission-contract.json'),'check-002.py':digest(root/'check-002.py'),'review-002-report.json':digest(root/'review-002-report.json'),'finalizer':digest(Path(__file__))},'source_facts':{'future_selected_roots':36,'future_pass_roots':34,'future_pass_subtests':37,'future_unique_pass_identities':71,'unchanged_original_skip':1,'Unix_build_exclusion':1,'package_pass_terminal':1,'future_terminal_events':73,'target':'711dadb7c09af8cb98a7990173c243b922cebc7c Windows2022 Go1.26.12/windowsamd64/CGO0 normal only'},'review_repairs':'GoList module/error/Name binding, malformed present Test, normal configuration pointers and accumulated runtime diagnostic checks repaired before writer first guarded run. No native/product failure or assertion waiver. Independent check001 fixture omitted newly required Name and failed before positive validation; check002 corrected only reviewer fixture, passed39. Scripts and tool outputs retained; source-read and independent stdout/stderr are in original tool responses, not separately captured filesystem RAW; no reconstruction claimed.','limits':['Declaration consistency only; no authenticity, native runtime, Go discovery/parse/compile, dependency portability, environment readiness, fullsuite, CI, formal/protection/main/adoption qualification.','OldWindows801b source/runtime guarantees cannot transfer to new711 composition; retained PE metadata and cwd obligations are new.','Expected target counts are source derived, not newly discovered/executed Go tests; package terminal is not a test.','Contract must be pinned by a separate reviewed future evidence adapter; attacker-selected contracts are not a trust claim.','Root fresh mainCGO1 baseline CI and actualsource/sourceinput references are separate; intended CGO0 contract refusesCGO1.','Only one immutable Windows request independently fetched fresh; old reference files bound by its pins and writer original API-text record; recovered Linux input hashes directly verified.','Old local roots remain inaccessible; no lost RAW/reviews/cache reconstructed, no closed profile edited or rerun.','JobObject assignment gap and cooperative resource/SDK boundary limits remain unchanged; no process-control execution in review.','Root publication/final census/ref/ownership guards remain separate.'], 'reviewer_explicitly_finished':True}
with (root/'review-final.json').open('x') as f:f.write(json.dumps(report,indent=2)+'\n')
print(json.dumps({'status':report['status'],'independent_checks':39,'final_binding_checks':len(checks),'findings':0,'report_sha256':digest(root/'review-final.json'),'README_sha256':digest(writer/'README.md')}))
