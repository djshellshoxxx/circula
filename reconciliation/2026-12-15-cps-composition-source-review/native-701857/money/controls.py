import copy,importlib.util,json
from pathlib import Path
from jsonschema import Draft202012Validator,ValidationError
r=Path(__file__).resolve().parent
def module(name,path):
 s=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);assert Path(m.__file__).resolve()==path;return m
old=module('old_money',r/'original/conformance/money_qualification.py')
new=module('new_money',r/'current/conformance/money_qualification.py')
model=json.loads((r/'current/money-model.json').read_text())
ov=Draft202012Validator(json.loads((r/'original/money-model.schema.json').read_text()))
nv=Draft202012Validator(json.loads((r/'current/money-model.schema.json').read_text()))
accepted=refused=0
for n,b in [(0,False),(1,True)]:
 actual=[{'value':'0','ok':n}];expected=[{'value':'0','ok':b}];raw=json.dumps(actual).encode()
 assert old.strict(raw)==expected;accepted+=1
 try:new.verify_native_output(raw,expected)
 except ValueError:refused+=1
 else:raise AssertionError('type control survived')
 new.verify_native_output(json.dumps([{'ok':b,'value':'0'}]).encode(),expected)
for field in ['baseline','source_blobs']:
 m=copy.deepcopy(model)
 if field=='baseline':m[field]+='\n'
 else:m[field][next(iter(m[field]))]+='\n'
 ov.validate(m);accepted+=1
 try:nv.validate(m)
 except ValidationError:refused+=1
 else:raise AssertionError('LF control survived')
assert accepted==refused==4
print(json.dumps({'original_acceptances':accepted,'repaired_refusals':refused,'boolean_keyorder_positives':2,'exact_import_binding':True}))
