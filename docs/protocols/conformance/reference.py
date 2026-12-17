"""Draft CPS reference checks; no production dependencies."""
import json
import re
from pathlib import Path

MIN, MAX = -(2**63), 2**63-1

def strict_json(raw):
    if len(raw)>1024*1024: raise ValueError("size")
    def pairs(items):
        result={}
        for k,v in items:
            if k in result: raise ValueError("duplicate key")
            result[k]=v
        return result
    def bad(value): raise ValueError("nonfinite")
    def walk(v, depth=0):
        if depth>64: raise ValueError("depth")
        if isinstance(v,str): v.encode("utf-8","strict")
        elif isinstance(v,list):
            for x in v: walk(x,depth+1)
        elif isinstance(v,dict):
            for k,x in v.items(): walk(k,depth+1); walk(x,depth+1)
        elif isinstance(v,float): raise ValueError("fractional number")
    try:
        v=json.loads(raw.decode("utf-8","strict"),object_pairs_hook=pairs,parse_constant=bad)
        walk(v)
        return v
    except (RecursionError,UnicodeError) as e: raise ValueError("invalid JSON") from e

def integer(s):
    if not isinstance(s,str) or not re.fullmatch(r"0|-?[1-9][0-9]{0,18}",s): raise ValueError("integer syntax")
    n=int(s)
    if not MIN<=n<=MAX: raise ValueError("integer range")
    return n

def reward(i):
    keys={"base","weight_bp","privacy_bp","quality_bp","member_remaining","category_remaining","budget_remaining"}
    if set(i)!=keys: raise ValueError("fields")
    b=integer(i["base"])
    factors=[i[k] for k in ("weight_bp","privacy_bp","quality_bp")]
    caps=[integer(i[k+"_remaining"]) for k in ("member","category","budget")]
    if any(type(f) is not int or abs(f)>2**53-1 for f in factors): raise ValueError("factor encoding")
    if b<0 or any(not 0<=f<=50000 for f in factors): return {"error":"input"}
    u=b*factors[0]*factors[1]*factors[2]//10**12
    if u>MAX: return {"error":"overflow"}
    a=min([u]+[max(0,c) for c in caps])
    binding="" if a==u else ("member","category","budget")[[max(0,c) for c in caps].index(a)]
    return dict(uncapped=str(u),amount=str(a),binding=binding)

def check_model(m):
    states=set(m["states"])
    if len(states)!=len(m["states"]) or m["initial"] not in states or not set(m["terminal"])<=states: raise ValueError("states")
    seen=set()
    for t in m["transitions"]:
        if set(t)!={"from","event","to","effect"}: raise ValueError("transition fields")
        key=(t["from"],t["event"])
        if key in seen or t["from"] not in states or t["to"] not in states or t["from"] in m["terminal"]: raise ValueError("transition")
        seen.add(key)
    reachable={m["initial"]}
    for _ in states:
        reachable.update(t["to"] for t in m["transitions"] if t["from"] in reachable)
    if reachable!=states: raise ValueError("unreachable state")

def main():
    root=Path(__file__).resolve().parent.parent
    count=0
    ids=set()
    for name in ("reward-vectors.json","reward-boundary-vectors.json"):
        data=strict_json((root/name).read_bytes())
        if set(data)!={"protocol","version","vectors"} or data["protocol"]!="CPS-007" or data["version"]!="0.1-draft" or not data["vectors"]: raise ValueError("envelope")
        for v in data["vectors"]:
            if set(v)!={"id","input","expected"} or not isinstance(v["id"],str) or not v["id"] or v["id"] in ids: raise ValueError("vector")
            ids.add(v["id"])
            if reward(v["input"])!=v["expected"]: raise ValueError("mismatch: "+v["id"])
            count+=1
    check_model(strict_json((root/"transaction-model.json").read_bytes()))
    print(json.dumps({"reward_vectors_passed":count,"transaction_model_semantic_check":"pass","schema_validation":"not_run","go_conformance":"not_run"}))
if __name__=="__main__": main()
