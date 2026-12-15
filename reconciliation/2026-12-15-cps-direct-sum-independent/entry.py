import importlib.util,json,sqlite3,sys
from pathlib import Path
r=Path(__file__).resolve().parent;s=r/'source/docs/protocols/conformance/direct_sum_qualification.py'
spec=importlib.util.spec_from_file_location('pinned_direct_sum',s);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
assert Path(m.__file__).resolve()==s
sqls=m.queries((r/'source/internal/store/sqlite_verify.go').read_bytes())
rows=[];calls=[];connect=sqlite3.connect;observe=m.observe
class Cursor(sqlite3.Cursor):
 def execute(self,sql,parameters=()):
  self.sql=sql
  return super().execute(sql,parameters)
 def fetchall(self):
  out=super().fetchall()
  if self.sql in sqls:rows.append(out)
  return out
class Connection(sqlite3.Connection):
 def execute(self,sql,parameters=()):return self.cursor(factory=Cursor).execute(sql,parameters)
def traced_connect(*args,**kwargs):return connect(*args,**dict(kwargs,factory=Connection))
def traced_observe(db,sql,index,values,cached,status):
 before=len(rows);out=observe(db,sql,index,values,cached,status)
 actual=rows[before:];assert len(actual)==int(out=='exact')
 calls.append({'index':index,'values':values,'cached':cached,'status':status,'outcome':out,'rows':actual[0] if actual else None})
 return out
m.sqlite3.connect=traced_connect;m.observe=traced_observe
print(json.dumps({'python':sys.version.split()[0],'sqlite':sqlite3.sqlite_version,'import':str(s)}))
try:m.run()
finally:
 p=r/'cases-private.json';p.write_text(json.dumps({'sql':sqls,'calls':calls},separators=(',',':'))+'\n');p.chmod(0o600)
assert len(calls)==3022
