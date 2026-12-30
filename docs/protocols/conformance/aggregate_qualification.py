"""CPS-001/002 isolated aggregate replay; no production DB or writes."""
import hashlib
import json
import random
import sqlite3
import subprocess
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
PIN = "7f3c9445493242815bfb59a0d2c0d4e823e5f6f8"
LO, HI, CAP = -(1 << 63), (1 << 63) - 1, 1 << 62
HARNESS = r'''package main
import ("encoding/json"; "errors"; "fmt"; "os")
type Case struct { Values []int64; SQL int64; Mode string; Table string; Column string }
type Result struct { Value int64; Error string; Queries int; Closed int }
type txImpl struct { c Case; i, queries, closed int }
type row struct { t *txImpl }
func (t *txImpl) row(q string, args ...any) row {
    if q != "SELECT COALESCE(SUM("+t.c.Column+"),0) FROM "+t.c.Table+" WHERE network_id = ?" || len(args)!=1 || args[0]!="synthetic" { panic("unexpected sum query") }
    return row{t}
}
func (r row) Scan(v *int64) error {
    switch r.t.c.Mode {case "fast": *v=r.t.c.SQL; return nil; case "row": return errors.New("row failure")}
    return errors.New("integer overflow")
}
func (t *txImpl) query(q string,args ...any)(*txImpl,error){
    if q != "SELECT "+t.c.Column+" FROM "+t.c.Table+" WHERE network_id = ?" || len(args)!=1 || args[0]!="synthetic" {panic("unexpected fallback query")}
    t.queries++
    if t.c.Mode=="query" {return nil,errors.New("query failure")}; return t,nil
}
func (t *txImpl) Next() bool {return t.i<len(t.c.Values)}
func (t *txImpl) Scan(v *int64)error{if t.c.Mode=="scan" {return errors.New("scan failure")}; *v=t.c.Values[t.i];t.i++;return nil}
func (t *txImpl) Err()error{if t.c.Mode=="iterate" {return errors.New("iterate failure")};return nil}
func (t *txImpl) Close()error{t.closed++;return nil}
func main(){
    var cases []Case
    if err:=json.NewDecoder(os.Stdin).Decode(&cases);err!=nil{panic(err)}
    out:=[]Result{}
    for _,c:=range cases{t:=&txImpl{c:c};v,e:=t.sumSaturating(c.Table,c.Column,"synthetic");s:="";if e!=nil{s=e.Error()};out=append(out,Result{v,s,t.queries,t.closed})}
    if e:=json.NewEncoder(os.Stdout).Encode(out);e!=nil{fmt.Fprintln(os.Stderr,e);os.Exit(1)}
}
'''


def blob(data):
    return hashlib.sha1(b"blob " + str(len(data)).encode() + b"\0" + data).hexdigest()


def run():
    source = (ROOT / "internal/store/sqlite_verify.go").read_bytes()
    if blob(source) != PIN:
        raise ValueError("source pin mismatch")
    text = source.decode()
    helpers = text.split("func isIntegerOverflow(", 1)[1].split("\nfunc isPostedTxStatus(", 1)[0]
    method = text.split("func (t *txImpl) sumSaturating(", 1)[1].split("\nfunc (t *txImpl) ReversalMismatches", 1)[0]
    extracted = (
        'package main\nimport ("math"; "math/big"; "strings")\n'
        + "func isIntegerOverflow(" + helpers + "\n"
        + "func (t *txImpl) sumSaturating(" + method
    )
    rng = random.Random(167)
    fixed = [[], [0], [HI], [LO], [CAP,CAP,-CAP,-CAP], [-CAP,-CAP,-1,CAP,CAP,1], [HI,1], [LO,-1], [HI,1,-1], [LO,-1,1], [HI,HI,-HI], [CAP,-CAP,CAP,-CAP]]
    inputs = fixed + [[rng.choice([LO, HI, CAP, -CAP, 0, 1, -1, rng.randint(LO,HI)]) for _ in range(rng.randrange(1,33))] for _ in range(1000)]
    cases, expected = [], []
    db = sqlite3.connect(":memory:")
    fast = fallback = 0
    try:
        for table, col in [("accounts","balance"),("entries","amount")]:
            db.execute(f"CREATE TABLE {table}(network_id TEXT, {col} INTEGER)")
            for values in inputs:
                db.execute(f"DELETE FROM {table}")
                db.executemany(f"INSERT INTO {table} VALUES (?,?)", [("synthetic",v) for v in values]+[("other",19)])
                mode, sql = "fast", 0
                try:
                    sql = db.execute(f"SELECT COALESCE(SUM({col}),0) FROM {table} WHERE network_id = ?",("synthetic",)).fetchone()[0]
                except sqlite3.OperationalError as exc:
                    if "integer overflow" not in str(exc):
                        raise
                    mode = "overflow"
                total = sum(values)
                if mode == "fast":
                    if type(sql) is not int or sql != total:
                        raise AssertionError("SQL result mismatch")
                    fast += 1
                else:
                    selected = [v for (v,) in db.execute(f"SELECT {col} FROM {table} WHERE network_id = ?",("synthetic",))]
                    if selected != values:
                        raise AssertionError("fallback rows mismatch")
                    fallback += 1
                cases.append(dict(Values=values, SQL=sql, Mode=mode, Table=table, Column=col))
                expected.append(dict(Value=max(LO,min(HI,total)),Error="",Queries=int(mode!="fast"),Closed=int(mode!="fast")))
    finally:
        db.close()
    for mode in ("row","query","scan","iterate"):
        cases.append(dict(Values=[HI,1],SQL=0,Mode=mode,Table="accounts",Column="balance"))
        expected.append(dict(Value=0,Error=mode+" failure",Queries=int(mode!="row"),Closed=int(mode in ("scan","iterate"))))
    with tempfile.TemporaryDirectory(prefix="cps-aggregate-") as tmp:
        p = Path(tmp)
        (p/"recovered.go").write_text(extracted,encoding="utf-8")
        (p/"harness.go").write_text(HARNESS,encoding="utf-8")
        for race in (False,True):
            binary = p/"adapter"
            subprocess.run(["go","build",*(["-race"] if race else []),"-o",str(binary),str(p/"recovered.go"),str(p/"harness.go")],check=True,timeout=120)
            result = subprocess.run([str(binary)],input=json.dumps(cases),text=True,capture_output=True,check=True,timeout=30)
            if result.stderr:
                raise AssertionError(result.stderr)
            actual = json.loads(result.stdout)
            if json.dumps(actual,sort_keys=True) != json.dumps(expected,sort_keys=True):
                raise AssertionError("Go aggregate comparison mismatch")
            corrupted = [dict(x) for x in expected]
            corrupted[4]["Value"] = 1
            if json.dumps(actual,sort_keys=True) == json.dumps(corrupted,sort_keys=True):
                raise AssertionError("corrupted expected value accepted")
            print(f"race={race}: {len(cases)-4} sums, 4 error paths, 1 expected-value control passed; SQLite fast={fast}, overflow={fallback}")
    print("source blob", PIN, "SQLite", sqlite3.sqlite_version)


if __name__ == "__main__":
    run()
