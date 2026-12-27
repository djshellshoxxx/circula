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
report={'decision':'BLOCKED_SOURCE_TEST_CONTRACT_CONFLICT','safe_failclosed_production_source':True,'complete_source_test_acceptance':False,'native_executed':False,'formal_acceptance':False,'checks':checks,'check_count':len(checks),'normal_tag_domain':'Boolean evaluation of normal builtin classes Unix/nonWindows, Windows/nonUnix, neither. Not actual Go build-constraint parsing/compiler execution; custom contradictory unix+windows tags excluded.','files':[info(p) for p in sorted((r/'source').glob('*.go'))],'preimage':info(r/'preimages/fileident_link_other.go'),'conflicts':conflicts,'limits':['No Go/gofmt/parser/compiler/test/native runtime execution.','Existing zeroFile preservation test can return early before the fallback on some unknown targets; direct predicate tests establish separate refusal source expectations.','No full tree proof yet; root must provide exact candidate/unchanged metadata before any complete tree acceptance.','Neither conflict is a newly observed runtime failure. Do not waive, skip, or weaken original assertions; reconcile changed unsupported-platform behavior in a separately owned extended scope.']}
(r/'review-source.json').write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({'decision':report['decision'],'checks':len(checks),'conflict_lines':[(x['test'],x['line']) for x in conflicts]}))
