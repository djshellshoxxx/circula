from pathlib import Path
import shutil,json,pprint,hashlib
OUT=Path(__file__).parent
OLD=OUT.parent.parent/'circula-backup216-windows-retention-links-20261226/native-profile'
SRC=OUT.parent.parent/'circula-backup216-unknown-links-linux-20261226/profile'
for p in OLD.iterdir():
    if p.is_file() and (p.suffix=='.py' or p.name.startswith('readback-')) and p.name not in ['writer-checks.py']:
        shutil.copyfile(p,OUT/p.name)
spec=json.loads((SRC/'candidate.json').read_text())
for name in spec['payloads']:shutil.copyfile(SRC/name,OUT/name)
(OUT/'preimages').mkdir()
for name in spec['preimages']:shutil.copyfile(SRC/'preimages'/name,OUT/'preimages'/name)
(OUT/'candidate.json').write_text(json.dumps(spec,indent=2)+'\n')
profile=json.loads((OLD/'windows-profile.json').read_text());profile['candidate_tree']=spec['candidate_tree'];profile['native_go_list_required']['TestGoFiles']=['zz_singlelink_supported_test.go'] if isinstance(profile.get('native_go_list_required'),dict) else profile.get('native_go_list_required')
(OUT/'windows-profile.json').write_text(json.dumps(profile,indent=2)+'\n')
s=(OLD/'qualify_windows.py').read_text();a=s.index('MODIFIED = ');b=s.index('PAYLOADS = ',a)
s=s[:a]+'MODIFIED = '+pprint.pformat(tuple(spec['modified']),width=100)+'\nADDED = '+pprint.pformat(spec['added'],width=100,sort_dicts=False)+'\n'+s[b:]
s=s.replace('5a955b8fd67ada5f69a5470e76da0b2cd6dbd0de',spec['candidate_tree']).replace('reconciliation/2026-12-26-backup216-windows-retention-links/native-profile','reconciliation/2026-12-26-backup216-unknown-links-windows/profile').replace('.github/workflows/circula-backup216-windows-retention-links-native.yml','.github/workflows/circula-backup216-unknown-links-windows.yml').replace('Qualify isolated PR216 native Windows retention link controls 20261226','Qualify isolated PR216 unknown-link repair Windows 20261226').replace('2711','2714').replace("spec['payload_count'] == 18","spec['payload_count'] == 22").replace("'PASS_SELECTED_RETENTION_LINKS_WINDOWS_NATIVE_NORMAL'","'PASS_SELECTED_UNKNOWN_LINK_CALLERS_WINDOWS_NATIVE_NORMAL'")
s=s.replace("not {'lock_unix.go', 'lock_other.go', 'fileident_link_other.go'} & set(gofiles)","not {'lock_unix.go', 'lock_other.go', 'fileident_link_other.go', 'fileident_link_unknown.go'} & set(gofiles)")
s=s.replace("{'lock_unix.go', 'lock_other.go', 'fileident_link_other.go', 'lock_symlink_unix_test.go'} <= set(ignored)","{'lock_unix.go', 'lock_other.go', 'fileident_link_other.go', 'lock_symlink_unix_test.go', 'fileident_link_unknown.go', 'zz_singlelink_unknown_test.go'} <= set(ignored)")
s=s.replace("'zz_retention_windows_links_test.go'} <= set(tests)","'zz_retention_windows_links_test.go', 'zz_singlelink_supported_test.go'} <= set(tests)")
s=s.replace("'lock_symlink_unix_test.go' not in tests", "not {'lock_symlink_unix_test.go', 'zz_singlelink_unknown_test.go'} & set(tests)")
(OUT/'qualify_windows.py').write_text(s)
w=(OLD/'workflow.yml').read_text().replace('reconciliation/2026-12-26-backup216-windows-retention-links/native-profile','reconciliation/2026-12-26-backup216-unknown-links-windows/profile').replace('.github/workflows/circula-backup216-windows-retention-links-native.yml','.github/workflows/circula-backup216-unknown-links-windows.yml').replace('Qualify isolated PR216 native Windows retention link controls 20261226','Qualify isolated PR216 unknown-link repair Windows 20261226').replace('retention link qualification','unknown-link repair qualification').replace('retention-links','unknown-links').replace('windows216-retention-links','windows216-unknown-links')
(OUT/'workflow.yml').write_text(w)
t=(OLD/'test_qualify_windows.py').read_text().replace('), 18)', '), 22)').replace(')), 10)', ')), 11)')
t=t.replace("*[name for name in q.ADDED.values() if name.endswith('_test.go')]", "*[name for name in q.ADDED.values() if name.endswith('_test.go') and name != 'zz_singlelink_unknown_test.go']")
t=t.replace("'fileident_link_other.go', 'lock_symlink_unix_test.go']}","'fileident_link_other.go', 'lock_symlink_unix_test.go', 'fileident_link_unknown.go', 'zz_singlelink_unknown_test.go']}")
(OUT/'test_qualify_windows.py').write_text(t)
# Pin only frozen inputs; request itself is an independently preserved admission snapshot.
ns={};exec(compile(s[:s.index('def digest(')],'<constants-only>','exec'),ns)
request={'status':'PREPARED_NOT_OPEN','launch_authorized':False,'source':ns['HEAD'],'source_tree':ns['TREE'],'candidate_tree':ns['CANDIDATE'],'main_observed':ns['MAIN'],'prefix':ns['PREFIX'],'workflow':ns['WORKFLOW'],'launch_message':ns['MESSAGE'],'input_sha256':{n:hashlib.sha256((OUT/n).read_bytes()).hexdigest() for n in sorted(ns['INPUTS'])},'scope':'NEW exact801b/2714 Windows2022 Go1.26.12windowsamd64CGO0 NORMAL ONLY;67required test/subPASS identities pluspackagePASS+originalWindowsSKIP=69terminals/oneUnixbuildexclusion. Unknown-platform fallback is ignored and NOTqualified. No race/Mac/fullsuite/formal/protection/main/adoption claim.'}
body=json.dumps(request,indent=2)+'\n';(OUT/'request.json').write_text(body);(OUT/'prepared-request.json').write_text(body)
