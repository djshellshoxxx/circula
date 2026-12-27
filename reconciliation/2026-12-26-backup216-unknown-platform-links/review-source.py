import hashlib,json,pathlib
r=pathlib.Path(__file__).parent
old=r.parent/'circula-backup216-windows-retention-links-20261226/native-profile'
read=lambda p:p.read_text()
info=lambda p:{'path':str(p),'bytes':p.stat().st_size,'sha256':hashlib.sha256(p.read_bytes()).hexdigest()}
checks=[]
def check(condition,label):
 assert condition,label
 checks.append(label)
p=read(r/'preimages/fileident_link_other.go'); original=read(old/'fileident_link_other.go'); s=read(r/'source/fileident_link_other.go');u=read(r/'source/fileident_link_unknown.go');t=read(r/'source/zz_singlelink_unknown_test.go')
check(p==original,'exact frozen5a955 preimage')
check(p.startswith('//go:build !windows\n'),'baseline nonWindows tag')
check(s.startswith('//go:build unix\n'),'new Unix delegate tag')
check(s[s.index('func confirmedSingleLink'):]==p[p.index('func confirmedSingleLink'):],'Unix both delegate bodies byte identical')
check(u.startswith('//go:build !unix && !windows\n'),'unknown fallback tag')
check(t.startswith('//go:build !unix && !windows\n'),'fallback tests same tag')
for body in ['func confirmedSingleLink(_ string, _ os.FileInfo) bool { return false }','func confirmedSingleLinkFile(_ *os.File, _ os.FileInfo) bool { return false }']:
 check(body in u,'explicit fallback '+body)
for unix,windows,label in [(True,False,'Unix'),(False,True,'Windows'),(False,False,'other')]:
 active={'delegate':unix,'windows':windows,'unknown':not unix and not windows}
 check(sum(active.values())==1,'normal builtin class one implementation '+label)
check(read(old/'fileident_link_windows.go').startswith('//go:build windows\n'),'frozen Windows handle helper buildtag')
for name in ['TestUnknownPlatformLinkCountRefusesOverwriteAdmission','TestUnknownPlatformZeroFilePreservesBytes']:
 check('func '+name+'(' in t,'new proposed test '+name)
for name in ['nil_info','uninspectable_info','regular_file_info']:
 check('"'+name+'"' in t,'metadata fixture '+name)
check('zeroFile(path, fi)' in t and '!bytes.Equal(got, want)' in t,'actual zeroFile call with required bytes preservation')
check('t.Skip' not in t,'no new test skip')
check('singleLink(os.FileInfo) bool { return true }' in read(old/'readback-cmd__circula__fileident_other.go'),'unchanged legacy nonUnix permissive helper documents conflict')
a=old/'readback-cmd__circula__backup_path_hardening_test.go';b=old/'zz_retention_remove_errors_test.go'
check('zeroFile(inspected, want)' in read(a) and 'the inspected file was not overwritten' in read(a),'unconditional prior positive zeroFile assertion exists')
check('if wipe && singleLink(fi)' in read(b) and 'overwrites != wantOverwrites' in read(b),'prior callback expectation uses legacy singleLink')
conflicts=[{'id':'UNKNOWN-POSITIVE-ZERO','file':info(a),'test':'TestZeroFileRefusesReplacedName','line':read(a).splitlines().index('\tzeroFile(inspected, want)')+1,'finding':'Its final unconditional all-zero byte requirement contradicts the new unsupported-platform zeroFile preservation requirement if setup reaches that assertion.','runtime_observed':False},{'id':'UNKNOWN-CALLBACK-EXPECTATION','file':info(b),'test':'TestRetentionRemovalCheckedHelper/true','line':next(i+1 for i,l in enumerate(read(b).splitlines()) if 'if wipe && singleLink(fi)' in l),'finding':'Legacy !unix singleLink returns true, so old test expects one overwrite callback. New fallback confirmedSingleLink returns false, so production invokes zero callbacks.','runtime_observed':False}]

known=read(r/'source/zz_singlelink_supported_test.go')
check(known.startswith('//go:build unix || windows\n'),'known-platform expectation tag')
check('const testHasNativeLinkCount = true' in known,'independent known-platform expectation true')
check('const testHasNativeLinkCount = false' in t,'independent unknown-platform expectation false')
for unix,windows,label in [(True,False,'Unix'),(False,True,'Windows'),(False,False,'other')]:
 check(sum([unix or windows,not unix and not windows])==1,'exactly one test expectation '+label)
h=read(r/'source/backup_path_hardening_test.go'); m=read(r/'source/zz_retention_remove_errors_test.go')
check(read(r/'preimages/backup_path_hardening_test.go')==read(a),'exact frozen hardening test preimage')
check(read(r/'preimages/zz_retention_remove_errors_test.go')==read(b),'exact frozen callback test preimage')
check(m==read(b).replace('if wipe && singleLink(fi)', 'if wipe && testHasNativeLinkCount'),'callback test only independent expected-capability substitution')
check('else if testHasNativeLinkCount {' in h,'known-platform positive zeroing assertion remains selected')
check('!bytes.Equal(b, make([]byte, len("keep this data")))' in h and 'the inspected file was not overwritten: %q' in h,'original known-platform allzero assertion preserved')
check('else if string(b) != "keep this data"' in h,'unknown-platform strict original bytes assertion')
check('if b, err := os.ReadFile(inspected); err != nil' in h and '\n\t\tt.Fatal(err)' in h,'read failure explicitly fatal')
check(h[:h.index('\tzeroFile(inspected, want)')]==read(a)[:read(a).index('\tzeroFile(inspected, want)')],'all prior negative zeroFile controls unchanged')
check(h[h.index('\n// AUD4-D02: a file with another hard link'):]==read(a)[read(a).index('\n// AUD4-D02: a file with another hard link'):],'all later hardening tests unchanged')
proof=json.loads(read(r/'tree-v2-proof.json'))
for i,c in enumerate(proof['commands']):
 check(c['exit']==0,'root native Git command exit0 '+str(i))
 for stream in ['stdout','stderr']:
  data=(r/('tree-v2-%02d.'%i+stream)).read_bytes()
  check(hashlib.sha256(data).hexdigest()==c[stream+'_sha256'],'root complete Git RAW hash '+str(i)+stream)
def leaf(p):
 out={}
 for line in p.read_text().splitlines():
  meta,path=line.split('\t',1);out[path]=meta
 return out
baseline=leaf(r/'tree-v2-00.stdout');candidate=leaf(r/'tree-v2-15.stdout')
check(len(baseline)==2711 and len(candidate)==2714,'full native tree leaf counts')
expected={'cmd/circula/'+p.name for p in (r/'source').glob('*.go')}
delta={k for k in baseline.keys()|candidate.keys() if baseline.get(k)!=candidate.get(k)}
check(delta==expected and len(delta)==6,'exact sixpath tree metadata delta')
check(sum(k not in candidate for k in baseline)==0,'no removed baseline entries')
check(sum(k not in baseline for k in candidate)==3,'exact three added entries')
check(sum(baseline[k]==candidate.get(k) for k in baseline)==2708,'2708 other entries exact')
for p in sorted((r/'source').glob('*.go')):
 data=p.read_bytes();blob=hashlib.sha1(b'blob '+str(len(data)).encode()+b'\0'+data).hexdigest()
 check(candidate['cmd/circula/'+p.name]=='100644 blob '+blob,'candidate exactsource blob '+p.name)
check(proof['candidate']=='801bffd8d25ba35a7e30454c21bdae743f8e6476','exact V2 tree bound')
report={'decision':'APPROVED_SOURCE_TREE_ONLY_NATIVE_UNEXECUTED','safe_failclosed_production_source':True,'source_test_contract_review_complete':True,'native_executed':False,'formal_acceptance':False,'candidate_tree':proof['candidate'],'candidate_paths':2714,'baseline':proof['baseline'],'baseline_paths':2711,'modified':3,'added':3,'preserved_other_entries':2708,'checks':checks,'check_count':len(checks),'normal_tag_domain':'Boolean evaluation of normal builtin Unix/nonWindows, Windows/nonUnix, neither classes; not actualGo build-constraint parser/compiler execution. Contradictory custom Unix+Windows excluded.','files':[info(p) for p in sorted((r/'source').glob('*.go'))],'preimages':[info(p) for p in sorted((r/'preimages').glob('*.go'))],'prior_findings':[dict(c,status='resolved in sixpath V2 before any native execution',resolution='independent complementary compile-time expectations preserve known-platform positive assertions and require exact bytes/callback0 on unknown platforms; no skips or predicate-derived expected result') for c in conflicts],'tree_proof':info(r/'tree-v2-proof.json'),'limits':['No Go/gofmt/parser/compiler/test/native runtime executed; proposed2newroots/3subs are source-derived only.','Unknown-platform zeroFile test may return early before fallback; separate directpredicate controls assert fallback refusal. No per-assertion native telemetry exists.','Tree proof permits missing unchanged blob bodies; it is not full checkout/originalancestry/whole-source runtime qualification.','No platform support expansion, unlink restriction, hostile-parent/pathrace/hardlink actualOS qualification, erasure, rollback, transaction or universal filesystem guarantee.','Original supported-platform positive zeroing and callback expectations remain; unknown expectations intentionally follow changed conservative behavior. Initial conflicts were source findings, never observed runtime failures.']}
(r/'review-source.json').write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({'decision':report['decision'],'checks':len(checks),'candidate':proof['candidate'],'files':len(report['files'])}))
