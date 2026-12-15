import base64,json,random
from pathlib import Path
root=Path(__file__).resolve().parent
cases=[]
def add(name,raw,accept=True,python_accept=None):
    if isinstance(raw,str): raw=raw.encode('utf-8')
    cases.append(dict(id=name,raw=base64.b64encode(raw).decode(),accept=accept,python_accept=accept if python_accept is None else python_accept))
for n in [-9007199254740991,-1,0,1,9007199254740991]: add('safe-'+str(n),str(n))
add('negative-zero','-0')
for n in [-9007199254740992,9007199254740992,9223372036854775807]: add('unsafe-'+str(n),str(n),False,True)
for n in [0,1,8,9,10,13,31,32,34,92,127,128,0x7ff,0x800,0xd7ff,0xe000,0xffff,0x10000,0x10ffff]:
    for escaped in [True,False]: add('scalar-'+str(n)+'-'+str(escaped),json.dumps(chr(n),ensure_ascii=escaped))
for n in range(32): add('raw-control-'+str(n),b'"'+bytes([n])+b'"',False)
for j,b in enumerate([b'\xc0\x80',b'\xc1\xbf',b'\xed\xa0\x80',b'\xf4\x90\x80\x80',b'\xf5\x80\x80\x80',b'\xff',b'\x80',b'\xe2\x82',b'\xf0\x90\x80']): add('bad-utf8-'+str(j),b'"'+b+b'"',False)
for j,s in enumerate(['"\\ud800"','"\\udfff"','"\\ud800\\u0041"','"\\udc00\\ud800"','"\\x41"','"\\u000"','"\\uGGGG"','\ufeff{}','{}\ufeff','[1]true','01','-01','1.0','1e2','1E+2','NaN','Infinity','[0,]','{"a":0,}','{"a" 0}','[0 1]']): add('syntax-'+str(j),s,False)
for d in [63,64,65]:
    for leaf in ['0','[]','{}','"x"']:
        add('array-depth-'+str(d)+'-'+leaf,'['*d+leaf+']'*d,d<=64)
    add('object-empty-depth-'+str(d),'{"a":'*d+'{}'+'}'*d,d<=64)
    add('object-value-depth-'+str(d),'{"a":'*d+'0'+'}'*d,d<=64)
add('object-key-too-deep','['*64+'{"a":0}'+']'*64,False)
for key in ['__proto__','constructor','prototype','hasOwnProperty','toString','é','é','𐀀']:
    add('key-'+key,'{'+json.dumps(key)+':{"polluted":true}}')
    add('dup-key-'+key,'{'+json.dumps(key,ensure_ascii=False)+':0,'+json.dumps(key,ensure_ascii=True)+':1}',False)
add('limit-at',b' '*1048574+b'{}')
add('limit-over',b' '*1048575+b'{}',False)
r=random.Random(167715)
def generated(depth):
    choice=r.randrange(7 if depth else 5)
    if choice==0:return None
    if choice==1:return bool(r.randrange(2))
    if choice==2:return r.randrange(-9007199254740991,9007199254740992)
    if choice==3:return r.choice(['é','é','𐀀','\x00','"','\\','__proto__',''])
    if choice==4:return r.choice([0,9007199254740991,-9007199254740991])
    if choice==5:return [generated(depth-1) for _ in range(r.randrange(4))]
    return {r.choice(['__proto__','constructor','a','é'])+str(j):generated(depth-1) for j in range(r.randrange(4))}
for j in range(500):
    wire=json.dumps(generated(5),ensure_ascii=bool(j%2),separators=(',',':'))
    add('generated-'+str(j),wire)
    if j<50:add('generated-duplicate-'+str(j),'{"a":'+wire+',"\\u0061":null}',False)
assert len({x['id'] for x in cases})==len(cases)
(root/'cases.json').write_text(json.dumps(cases,separators=(',',':'))+'\n')
print(json.dumps({'cases':len(cases),'js_accept':sum(x['accept'] for x in cases),'js_reject':sum(not x['accept'] for x in cases),'declared_unsafe_divergences':sum(x['accept']!=x['python_accept'] for x in cases),'seed':167715}))
