from pathlib import Path
import ast, hashlib, json
r=Path('/home/agent/circula-native-mac-20261203/evidence'); s=(r/'native_mac_qa.py').read_text(); tree=ast.parse(s)
ns={'MODULE':'github.com/djshellshoxxx/circula'}
funcs=[n for n in tree.body if isinstance(n,ast.FunctionDef) and n.name in ('require','parse_build_info_path')]
exec(compile(ast.Module(body=funcs,type_ignores=[]),'<pure-reader-only>','exec'),ns)
parse=ns['parse_build_info_path']; cp=ns['MODULE']+'/cmd/circula'; wp=ns['MODULE']+'/internal/web'
c=(r/'attempt2/cli-build-info.stdout.log').read_text(); w=Path('/home/agent/circula-confirmation-20261203/evidence/native-go2-race-build-info.stdout.log').read_text()
assert parse(c,'cli',cp)==cp and parse(w,'web',wp)==wp+'.test'
def mutate(text,path,new):
    assert text.count('\tpath\t'+path)==1
    return text.replace('\tpath\t'+path,'\tpath\t'+new)
def missing(text): return '\n'.join(x for x in text.splitlines() if not x.startswith('\tpath\t'))+'\n'
negative=[]
for new in ['other.example/cmd/circula',cp+'.test',ns['MODULE']+'/cmd/other',cp+'extra',cp+'/extra']:
    negative.append((mutate(c,cp,new),'cli',cp))
negative += [(missing(c),'cli',cp),(c+'\tpath\t'+cp+'\n','cli',cp),(c+'\tpath\tother/path\n','cli',cp),(mutate(c,cp,cp+'\textra'),'cli',cp),(c,'cli','other.example/cmd/circula'),(c,'other',cp)]
for new in [wp,'other.example/internal/web.test',ns['MODULE']+'/internal/other.test',wp+'.testextra']:
    negative.append((mutate(w,wp+'.test',new),'web',wp))
negative += [(missing(w),'web',wp),(w+'\tpath\t'+wp+'.test\n','web',wp)]
assert len(negative)==17
for args in negative:
    try: parse(*args)
    except RuntimeError: continue
    raise AssertionError('accepted negative')
h=ast.get_source_segment(s,next(n for n in funcs if n.name=='parse_build_info_path'))
old=s.replace(h+'\n\n','',1).replace('        build_path = parse_build_info_path(text, label, package)\n','',1).replace('                                            "build_info_path": build_path,\n','',1).replace('expected = ["go1.26.11", "-race=true"','expected = ["go1.26.11", "path\\t" + package + ".test", "-race=true"',1)
assert old.count('\n\n\n\nclass Qualification:')==1
old=old.replace('\n\n\n\nclass Qualification:','\n\n\nclass Qualification:',1)
assert hashlib.sha256(old.encode()).hexdigest()=='177a9aa75d74b74cd43f44abdbeebc5cab5e7d48ba6092ec019821ad08487730'
assert json.loads((r/'attempt2/source-before.json').read_text())==json.loads((r/'attempt2/source-after.json').read_text())
print('PASS: 2 actual-record positives; 17 independently constructed wrong-path/role/framing negatives rejected.')
print('PASS: reverse only reader delta (including separator whitespace) restores exact177a9aa7; remaining driver bytes unchanged.')
print('PASS: attempt2 prepared source-before/source-after receipts equal. No QA driver, Git apply, Go or native-test execution.')
