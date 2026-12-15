import importlib.util,importlib.metadata,json,sqlite3,sys
from pathlib import Path
r=Path(__file__).resolve().parent;s=r/'source/docs/protocols/conformance/reservation_qualification.py'
spec=importlib.util.spec_from_file_location('pinned_reservation',s);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
assert Path(m.__file__).resolve()==s
source=(r/'source/internal/store/sqlite_account.go').read_bytes();sql=m.source_query(source)
try:m.source_query(source+b' ')
except ValueError as e:assert str(e)=='source pin mismatch'
else:raise AssertionError('modified source accepted')
values=[];calls=[];connect=sqlite3.connect;observe=m.observe
class Cursor(sqlite3.Cursor):
 def fetchone(self):
  out=super().fetchone();values.append(out);return out
class Connection(sqlite3.Connection):
 def execute(self,sql,parameters=()):return self.cursor(factory=Cursor).execute(sql,parameters)
def traced_connect(*args,**kwargs):return connect(*args,**dict(kwargs,factory=Connection))
def traced_observe(db,query,rows,expected):
 before=len(values);error=None
 try:return observe(db,query,rows,expected)
 except Exception as e:error=type(e).__module__+'.'+type(e).__name__;raise
 finally:
  native=values[before:];assert len(native)<=1
  calls.append({'query':query,'rows':rows,'expected':expected,'native':native[0] if native else None,'error':error})
m.sqlite3.connect=traced_connect;m.observe=traced_observe
metadata={'python':sys.version.split()[0],'sqlite':sqlite3.sqlite_version,'import':str(s),'versions':{n:importlib.metadata.version(n) for n in ['jsonschema','referencing','attrs','jsonschema-specifications','rpds-py','typing_extensions']}}
print(json.dumps(metadata))
try:m.run(sql)
finally:
 p=r/'cases-private.json';p.write_text(json.dumps({'sql':sql,'calls':calls},separators=(',',':'))+'\n');p.chmod(0o600)
assert len(calls)==2027
