import importlib.util,importlib.metadata,json,sys
from pathlib import Path
r=Path(__file__).resolve().parent;s=r/'source/docs/protocols/conformance/capacity_qualification.py';root=s.parent.parent
spec=importlib.util.spec_from_file_location('pinned_capacity',s);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
assert Path(m.__file__).resolve()==s
evaluate=m.evaluate;refuse=m.refuse;calls=[];controls=[]
def traced_evaluate(v):
 out=None;error=None
 try:out=evaluate(v);return out
 except Exception as e:error=type(e).__module__+'.'+type(e).__name__;raise
 finally:calls.append({'input':v,'output':out,'error':error})
def traced_refuse(fn):
 def call():
  error=None
  try:return fn()
  except Exception as e:error=type(e).__module__+'.'+type(e).__name__;raise
  finally:controls.append({'error':error})
 return refuse(call)
m.evaluate=traced_evaluate;m.refuse=traced_refuse
print(json.dumps({'python':sys.version.split()[0],'import':str(s),'versions':{n:importlib.metadata.version(n) for n in ['jsonschema','referencing','attrs','jsonschema-specifications','rpds-py','typing_extensions']}}))
try:m.run(root)
finally:
 p=r/'cases-private.json';p.write_text(json.dumps({'calls':calls,'controls':controls},separators=(',',':'))+'\n');p.chmod(0o600)
assert len(calls)==2019 and len(controls)==14
