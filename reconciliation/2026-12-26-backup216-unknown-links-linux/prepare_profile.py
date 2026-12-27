from pathlib import Path
import ast,hashlib,json,shutil,re
base=Path('/workspace/scratch/7b1543290b2c');old=base/'circula-backup216-singlelink-repair-20261226/linux-profile-v2';win=base/'circula-backup216-windows-retention-links-20261226/native-profile';fix=base/'circula-backup216-unknown-platform-links-20261226';out=base/'circula-backup216-unknown-links-linux-20261226/profile';out.mkdir(exist_ok=True)
for p in old.iterdir():
 if p.is_file() and (p.suffix=='.py' or p.name in ['prior-linux-v1-23.stdout.raw']):shutil.copyfile(p,out/p.name)
oldspec=json.loads((old/'candidate.json').read_text());spec=json.loads((win/'candidate.json').read_text())
for n in spec['payloads']:shutil.copyfile(win/n,out/n)
for p in (fix/'source').glob('*.go'):shutil.copyfile(p,out/p.name)
spec['modified'].append('backup_path_hardening_test.go')
for n in ['fileident_link_unknown.go','zz_singlelink_unknown_test.go','zz_singlelink_supported_test.go']:spec['added'][n]=n
sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest()
spec.update(candidate_tree='801bffd8d25ba35a7e30454c21bdae743f8e6476',tracked_paths=2714,payload_count=22,bounds='Exact unchanged801b unknown-platform source repair; native Linux normal+race selected qualification pending. Fallback and Windows code excluded; no actualunknownOS/Windows/Mac/fullsuite qualification.')
spec['payloads']={n:sha(out/n) for n in spec['modified']+list(spec['added'])}
(out/'preimages').mkdir(exist_ok=True)
for p in (old/'preimages').glob('*.go'):shutil.copyfile(p,out/'preimages'/p.name)
shutil.copyfile(fix/'preimages/backup_path_hardening_test.go',out/'preimages/backup_path_hardening_test.go');spec['preimages']={n:sha(out/'preimages'/n) for n in spec['modified']}
(out/'candidate.json').write_text(json.dumps(spec,indent=2)+'\n')
request=json.loads((old/'prepared-request.json').read_text())
oldprefix='reconciliation/2026-12-26-backup216-singlelink-repair/linux-profile-v2';prefix='reconciliation/2026-12-26-backup216-unknown-links-linux/profile'
oldwf='.github/workflows/circula-backup216-singlelink-linux-native-v2.yml';wf='.github/workflows/circula-backup216-unknown-links-linux.yml'
oldmsg='Qualify isolated PR216 confirmed link callers Linux V2 20261226';msg='Qualify isolated PR216 unknown-link repair Linux 20261226'
controller=(old/'qualify.py').read_text().replace(oldprefix,prefix).replace(oldwf,wf).replace(oldmsg,msg).replace('942eb30bec25c5a236aaeb8d6af31b91702f837a',spec['candidate_tree']).replace('backup216-singlelink-linux-native-v2','backup216-unknown-links-linux')
node=next(n for n in ast.parse(controller).body if isinstance(n,ast.Assign) and any(isinstance(t,ast.Name) and t.id=='PAYLOADS' for t in n.targets));oldpayload=ast.literal_eval(node.value)
payload=[x for x in oldpayload[:10]]+[('cmd/circula/backup_path_hardening_test.go','backup_path_hardening_test.go','backup_path_hardening_test_sha256')]+list(oldpayload[10:])
for n in ['zz_retention_windows_links_test.go','fileident_link_unknown.go','zz_singlelink_unknown_test.go','zz_singlelink_supported_test.go']:payload.append(('cmd/circula/'+n,n,n.removesuffix('.go')+'_sha256'))
assert len(payload)==22
lines=controller.splitlines(True);lines[node.lineno-1:node.end_lineno]=['PAYLOADS = '+repr(tuple(payload))+'\n'];controller=''.join(lines)
controller=controller.replace('PAYLOADS[:10]','PAYLOADS[:11]').replace('PAYLOADS[10:]','PAYLOADS[11:]').replace('2710','2714').replace('seventeen','twenty-two').replace('seventeen-path','twenty-two-path').replace('ten modified/seven added','eleven modified/eleven added').replace('beyond ten allowlisted','beyond eleven allowlisted').replace('twenty-one receipt inputs','twenty-six receipt inputs')
controller=controller.replace("'fileident_link_windows.go'} & set(gofiles)","'fileident_link_windows.go', 'fileident_link_unknown.go'} & set(gofiles)")
controller=controller.replace("'zz_retention_remove_errors_test.go'} <= set(testfiles)","'zz_retention_remove_errors_test.go', 'zz_singlelink_supported_test.go'} <= set(testfiles)")
controller=controller.replace("{'zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go'} & set(testfiles)","{'zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go', 'zz_retention_windows_links_test.go', 'zz_singlelink_unknown_test.go'} & set(testfiles)")
controller=controller.replace("'zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go'} <= set(ignored)","'zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go', 'zz_retention_windows_links_test.go', 'fileident_link_unknown.go', 'zz_singlelink_unknown_test.go'} <= set(ignored)")
# candidate.json is an executed, archived source composition input, not advisory metadata.
controller=controller.replace("'native_controls.py') + tuple", "'native_controls.py', 'candidate.json') + tuple")
controller=controller.replace("('native_controls.py', 'native_controls_sha256')) + tuple", "('native_controls.py', 'native_controls_sha256'), ('candidate.json', 'candidate_sha256')) + tuple")
(out/'qualify.py').write_text(controller)
w=(old/'workflow.yml').read_text().replace(oldprefix,prefix).replace(oldwf,wf).replace(oldmsg,msg).replace('backup216-singlelink-linux-native-v2','backup216-unknown-links-linux').replace('PR 216 isolated native Linux confirmed link caller qualification','PR 216 isolated native Linux unknown-link repair qualification');(out/'workflow.yml').write_text(w)
request.update(status='PREPARED_NOT_OPEN',launch_authorized=False,prefix=prefix,workflow_path=wf,launch_message=msg,candidate_tree=spec['candidate_tree'],candidate_tracked_files=2714,blockers=['Prepared source-bound profile; independent prelaunch review and root OPEN authorization required. No native execution authorized. Actual fallback/Windows/Mac excluded.'])
request['candidate_paths']=[p for p,_,_ in payload];request['modified_paths']=request['candidate_paths'][:11];request['added_paths']=request['candidate_paths'][11:]
for _,name,key in payload:request[key]=sha(out/name)
for name in spec['modified']:request[name.removesuffix('.go')+'_preimage_sha256']=sha(out/'preimages'/name)
request['controller_sha256']=sha(out/'qualify.py');request['workflow_sha256']=sha(out/'workflow.yml');request['native_controls_sha256']=sha(out/'native_controls.py');request['candidate_sha256']=sha(out/'candidate.json')
for n in ['request.json','prepared-request.json']:(out/n).write_text(json.dumps(request,indent=2)+'\n')
for name in ['test_controller.py','test_native_controls.py','test_profile_bindings.py','test_candidate_inventory.py']:
 s=(out/name).read_text().replace(oldprefix,prefix).replace(oldwf,wf).replace(oldmsg,msg).replace('PAYLOADS[:10]','PAYLOADS[:11]')
 if name=='test_profile_bindings.py':
  s=s.replace("'zz_retention_remove_errors_test.go'],","'zz_retention_remove_errors_test.go', 'zz_singlelink_supported_test.go'],")
  s=s.replace("'zz_singlelink_windows_test.go']}","'zz_singlelink_windows_test.go', 'zz_retention_windows_links_test.go', 'fileident_link_unknown.go', 'zz_singlelink_unknown_test.go']}")
  s=s.replace("'fileident_link_windows.go']:","'fileident_link_windows.go', 'fileident_link_unknown.go']:")
  s=s.replace("['zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go']:","['zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go', 'zz_retention_windows_links_test.go', 'zz_singlelink_unknown_test.go']:")
  s=s.replace('test_all_twenty_input_pin_mutations','test_all_twenty_six_input_pin_mutations').replace('len(m.INPUT_PINS), 20','len(m.INPUT_PINS), 26')
 if name=='test_candidate_inventory.py':
  s=s.replace("raw = (ROOT / 'prior-linux-v1-23.stdout.raw').read_bytes()\n        self.assertEqual(hashlib.sha256(raw).hexdigest(), PRIOR_RAW_SHA256)\n        return raw.decode('utf-8')", "# Current22path synthetic tracked-then-untracked fixture, not historical native RAW.\n        return '\\n'.join(sorted(' M ' + p for p in m.REPAIR_PATHS) + sorted('?? ' + p for p in m.TEST_PATHS)) + '\\n'")
  s=s.replace('test_retained_native_v1_status_reaches','test_synthetic_current_inventory_reaches').replace('len(lines), 17','len(lines), 22').replace("line.startswith(' M ') for line in lines), 10","line.startswith(' M ') for line in lines), 11").replace("line.startswith('?? ') for line in lines), 7","line.startswith('?? ') for line in lines), 11")
  s=s.replace("self.assertEqual(status['stdout_sha256'], PRIOR_RAW_SHA256)","self.assertEqual(status['stdout_sha256'], hashlib.sha256(self.retained().encode()).hexdigest())")
  s=s.replace("'-c', 'commit.gpgsign=false', ", '').replace('synthetic ten-file baseline, exact seventeen candidate payload copies','synthetic eleven-file baseline, exact twenty-two candidate payload copies').replace('Not actual source942 tree/native Go qualification','Not actual source801b tree/native Go qualification').replace("'retained_native_status_sha256': PRIOR_RAW_SHA256", "'synthetic_current_status_sha256': hashlib.sha256(self.retained().encode()).hexdigest()").replace("'actual_status_matches_retained_native_bytes': True", "'actual_status_matches_synthetic_current_bytes': True")
  marker='    def test_duplicate_missing_wrong_status_and_rogue_path_refuse_before_staging(self):'
  test="""    def test_historical_seventeen_path_inventory_is_preserved_and_rejected_for_new_scope(self):
        raw = (ROOT / 'prior-linux-v1-23.stdout.raw').read_bytes()
        self.assertEqual(hashlib.sha256(raw).hexdigest(), PRIOR_RAW_SHA256)
        with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
            source = Path(tmp)
            baseline(source)
            calls, error = self.exercise(source, raw.decode())
            self.assertIsInstance(error, RuntimeError)
            self.assertEqual(calls, [('status', '--porcelain=v1', '--untracked-files=all')])

"""
  s=s.replace(marker,test+marker)
 (out/name).write_text(s)
print(json.dumps({'paths':len(payload),'preimages':len(spec['preimages']),'candidate':spec['candidate_tree'],'request_status':request['status']}))
