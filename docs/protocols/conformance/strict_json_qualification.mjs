// CPS offline JSON wire profile. No runtime dependencies or policy changes.
// Raw numbers must be safe integers; wider quantities use schema-defined strings.
import assert from 'node:assert/strict';
import { pathToFileURL } from 'node:url';

export function strictJSON(bytes) {
  if (!(bytes instanceof Uint8Array) || bytes.byteLength > 1048576) throw new Error('size/type');
  const s = new TextDecoder('utf-8', {fatal:true, ignoreBOM:true}).decode(bytes);
  let i=0;
  const fail=()=>{throw new Error('invalid JSON at '+i);};
  const ws=()=>{while(i<s.length && /[ \t\r\n]/.test(s[i])) i++;};
  function string() {
    const start=i++;
    while(i<s.length) {
      const c=s[i++];
      if(c==='\\') { i++; continue; }
      if(c==='"') {
        const v=JSON.parse(s.slice(start,i));
        for(let j=0;j<v.length;j++) {
          const n=v.charCodeAt(j);
          if(n>=0xd800 && n<=0xdbff) {
            const low=v.charCodeAt(++j);
            if(!(low>=0xdc00 && low<=0xdfff)) fail();
          } else if(n>=0xdc00 && n<=0xdfff) fail();
        }
        return v;
      }
    }
    fail();
  }
  const number=/-?(?:0|[1-9][0-9]*)/y;
  function value(depth) {
    if(depth>64) fail();
    ws();
    if(s[i]==='"') return string();
    if(s[i]==='{' || s[i]==='[') {
      const object=s[i++]==='{', end=object?'}':']';
      const result=object?{}:[], keys=new Set();
      ws(); if(s[i]===end) { i++; return result; }
      while(true) {
        ws();
        if(object) {
          if(depth===64 || s[i]!=='"') fail();
          const key=string();
          if(keys.has(key)) fail();
          keys.add(key); ws(); if(s[i++]!==':') fail();
          Object.defineProperty(result,key,{value:value(depth+1),enumerable:true,writable:true,configurable:true});
        } else result.push(value(depth+1));
        ws(); if(s[i]===end) { i++; return result; }
        if(s[i++]!==',') fail();
      }
    }
    for(const [word,v] of [['true',true],['false',false],['null',null]]) {
      if(s.startsWith(word,i)) { i+=word.length; return v; }
    }
    number.lastIndex=i;
    const match=number.exec(s);
    if(!match) fail();
    i=number.lastIndex;
    const n=Number(match[0]);
    if(!Number.isSafeInteger(n)) fail();
    return n===0?0:n;
  }
  const result=value(0); ws(); if(i!==s.length) fail();
  return result;
}

function qualify() {
  const parse=s=>strictJSON(Buffer.from(s));
  const good=['null','true','false','0','-0','9007199254740991','-9007199254740991','"18446744073709551615"','"\\ud800\\udc00"','"é"','{"a":[1,true,null],"b":{}}','{"é":1,"é":2}','{"__proto__":{"x":1},"constructor":2}','["\\\\","\\\"","\\n"]',' \r\n\t{} ','['.repeat(64)+'0'+']'.repeat(64)];
  for(const s of good) {
    const expected=JSON.parse(s);
    assert.deepEqual(parse(s),Object.is(expected,-0)?0:expected);
  }
  const bad=['','{} {}','{"x":1,"x":2}','{"x":1,"\\u0078":2}','{"a":{"x":1,"x":2}}','{"__proto__":1,"__proto__":2}','{"a":1,}','[1,]','[1 2]','{"a" 1}','{"a":}','{a:1}','"\\ud800"','"\\udc00"','"\\ud800x"','"\\q"','"\n"','"unterminated','NaN','Infinity','-Infinity','1.0','1e0','01','+1','9007199254740992','-9007199254740992','truefalse','\ufeff{}','['.repeat(65)+'0'+']'.repeat(65),' '.repeat(1048577)];
  for(const s of bad) assert.throws(()=>parse(s));
  assert.throws(()=>strictJSON(Uint8Array.from([34,255,34])));
  assert.throws(()=>strictJSON('{}'));
  const proto=parse('{"__proto__":{"polluted":true}}');
  assert.equal(Object.getPrototypeOf(proto),Object.prototype);
  assert.equal(Object.hasOwn(proto,'__proto__'),true);
  assert.equal({}.polluted,undefined);
  assert.deepEqual(parse(' '.repeat(1048574)+'{}'),{});
  const deep='{"x":'.repeat(64)+'{}'+'}'.repeat(64);
  assert.deepEqual(parse(deep),JSON.parse(deep));
  assert.throws(()=>parse('{"x":'+deep+'}'));
  let seed=167711;
  const rand=n=>{seed=(Math.imul(seed,1664525)+1013904223)>>>0;return seed%n;};
  function generated(depth) {
    const choice=rand(depth?7:5);
    if(choice===0)return null;
    if(choice===1)return !!rand(2);
    if(choice===2)return rand(2000000)-1000000;
    if(choice===3)return ['é','é','𐀀','"','\\','\n','__proto__'][rand(7)];
    if(choice===4)return 9007199254740991-rand(1000);
    if(choice===5)return Array.from({length:rand(4)},()=>generated(depth-1));
    return Object.fromEntries(Array.from({length:rand(4)},(_,j)=>['k'+j,generated(depth-1)]));
  }
  for(let j=0;j<2000;j++) {
    const v=generated(5), wire=JSON.stringify(v);
    assert.deepEqual(parse(wire),v);
    assert.throws(()=>parse('{"a":'+wire+',"a":null}'));
  }
  return {accepted:good.length+2,rejected:bad.length+3,prototypeChecks:3,generated:2000,generatedDuplicateControls:2000,seed:167711};
}
if(process.argv[1] && pathToFileURL(process.argv[1]).href===import.meta.url) console.log(JSON.stringify(qualify()));
