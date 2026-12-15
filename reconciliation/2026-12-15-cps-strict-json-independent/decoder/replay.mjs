import fs from 'node:fs';
import assert from 'node:assert/strict';
import {strictJSON} from './source/strict_json_qualification.mjs';
const cases=JSON.parse(fs.readFileSync(new URL('./cases.json',import.meta.url),'utf8'));
const outcomes=[];
for(const c of cases){
  let value,accepted=false;
  try {value=strictJSON(Buffer.from(c.raw,'base64'));accepted=true;}catch{}
  assert.equal(accepted,c.accept,c.id);
  if(accepted && value && typeof value==='object' && Object.hasOwn(value,'__proto__')) {
    assert.equal(Object.getPrototypeOf(value),Object.prototype,c.id);
    assert.equal(Object.getOwnPropertyDescriptor(value,'__proto__').value,value.__proto__,c.id);
  }
  assert.equal({}.polluted,undefined,c.id);
  outcomes.push(accepted?{id:c.id,accepted,value}:{id:c.id,accepted});
}
console.log(JSON.stringify(outcomes));
