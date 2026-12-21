// CPS-006 recovered canonical hash; trusted offline portable fixture profile.
import { readFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import { pathToFileURL } from 'node:url';
import assert from 'node:assert/strict';

const own = (o,k) => Object.prototype.hasOwnProperty.call(o,k);
const tuning = ['step_cap_bp','deadband_bp','alpha_num','alpha_den','min_windows','min_cohort'];
const category = ['target_bp','direction','gain_bp','lower_bp','upper_bp'];
const pins = {
  'controller-vectors.json': '625a4b2adc6ec19b46e7a581f76cafd883b6024a',
  'controller-multicategory-vectors.json': '398c61c4442743c8591e283bb76ff75c27bc9ae8'
};

// Encoding only, not policy/state validation. Call on prevalidated inputs.
export function inputHash(p, prior, snapshot) {
  const h = createHash('sha256');
  function bits(n) {
    const b = Buffer.alloc(8);
    b.writeBigUInt64BE(BigInt.asUintN(64,n));
    h.update(b);
  }
  function put(n) {
    assert(Number.isSafeInteger(n),'safe integer profile');
    bits(BigInt(n));
  }
  function str(s) {
    assert(typeof s === 'string','string profile');
    const b = Buffer.from(s,'utf8');
    assert(b.toString('utf8') === s,'Unicode scalar profile');
    put(b.length); h.update(b);
  }
  function flag(b) {
    assert(typeof b === 'boolean','boolean profile');
    put(b ? 1 : 0);
  }
  assert(typeof p.version === 'string' && /^(0|[1-9][0-9]{0,19})$/.test(p.version) && !/\s/.test(p.version),'version profile');
  const version = BigInt(p.version);
  assert(version < 2n**64n,'uint64 version');
  str('econ.input.v2'); bits(version);
  for (const k of tuning) put(p.tuning[k]);
  str(snapshot.window_end); flag(snapshot.paused);
  for (const c of p.categories) {
    str(c.id);
    for (const k of category) put(c[k]);
    put(c.guardrails.length);
    for (const g of c.guardrails) str(g);
    assert(own(prior.categories,c.id),'missing memory');
    const m = prior.categories[c.id];
    put(m.weight_bp); put(m.prev_error_bp); flag(m.has_prev); put(m.windows);
    const seen = own(snapshot.observed,c.id);
    flag(seen);
    put(seen ? snapshot.observed[c.id].value_bp : 0);
    put(seen ? snapshot.observed[c.id].cohort : 0);
  }
  const names = Object.keys(snapshot.breached).filter(k => {
    assert(typeof snapshot.breached[k] === 'boolean','breach flag profile');
    return snapshot.breached[k];
  });
  names.sort((a,b) => Buffer.compare(Buffer.from(a,'utf8'),Buffer.from(b,'utf8')));
  put(names.length);
  for (const k of names) str(k);
  return h.digest('hex');
}

function load(name) {
  const bytes = readFileSync(new URL('../'+name,import.meta.url));
  const digest = createHash('sha1').update('blob '+bytes.length+'\0').update(bytes).digest('hex');
  assert.equal(digest,pins[name],'unqualified fixture blob');
  return JSON.parse(bytes.toString('utf8'));
}
function* permutations(a) {
  if (!a.length) { yield []; return; }
  for (let i=0;i<a.length;i++) for (const tail of permutations(a.filter((_,j)=>j!==i))) yield [a[i],...tail];
}
function qualify() {
  const fixtures = Object.keys(pins).map(load);
  let fixed=0, orders=0, preserved=0, changed=0, rejected=0;
  for (const f of fixtures) for (const v of f.vectors) {
    const {policy:p,prior:s}=f, i=v.snapshot, expected=v.expected.input_hash;
    assert.equal(inputHash(p,s,i),expected); fixed++;
    for (const entries of permutations(Object.entries(s.categories))) {
      const prior={...s,categories:Object.fromEntries(entries)};
      const snapshot={...i,observed:Object.fromEntries(Object.entries(i.observed).reverse()),breached:Object.fromEntries(Object.entries(i.breached).reverse())};
      assert.equal(inputHash(p,prior,snapshot),expected); orders++;
    }
    // Recovered exclusions, not a claim of full-input identity.
    for (const mutate of [x=>{x.observed.unlisted={value_bp:1,cohort:1};},x=>{x.breached.unlisted=false;}]) {
      const x=structuredClone(i); mutate(x); assert.equal(inputHash(p,s,x),expected); preserved++;
    }
    for (const mutate of [x=>{x.window_end+='x';},x=>{x.paused=!x.paused;},x=>{x.breached.unlisted=true;}]) {
      const x=structuredClone(i); mutate(x); assert.notEqual(inputHash(p,s,x),expected); changed++;
    }
  }
  const f=fixtures[0], v=f.vectors[0], expected=v.expected.input_hash;
  // Signed memory, guardrail order, and absent vs present zero are encoded.
  for (const mutate of [
    (p,s,i)=>{s.categories.participation.prev_error_bp=-1;},
    (p,s,i)=>{p.categories[0].guardrails.reverse();},
    (p,s,i)=>{p.version='18446744073709551615';s.policy_version=p.version;}
  ]) {
    const [p,s,i]=structuredClone([f.policy,f.prior,v.snapshot]); mutate(p,s,i);
    assert.notEqual(inputHash(p,s,i),expected); changed++;
  }
  const missing=f.vectors.find(v=>v.id==='missing');
  const zero=structuredClone(missing.snapshot); zero.observed.participation={value_bp:0,cohort:0};
  assert.notEqual(inputHash(f.policy,f.prior,zero),missing.expected.input_hash); changed++;
  for (const mutate of [
    (p,s,i)=>{p.version='18446744073709551616';},(p,s,i)=>{p.version='1\n';},
    (p,s,i)=>{p.version=1;},(p,s,i)=>{p.tuning.alpha_num=1.5;},
    (p,s,i)=>{s.categories.participation.prev_error_bp=2**53;},
    (p,s,i)=>{i.window_end='\ud800';},(p,s,i)=>{i.paused=1;},
    (p,s,i)=>{i.breached.budget=1;},(p,s,i)=>{delete s.categories.participation;}
  ]) {
    const [p,s,i]=structuredClone([f.policy,f.prior,v.snapshot]); mutate(p,s,i);
    assert.throws(()=>inputHash(p,s,i)); rejected++;
  }
  return {fixed,orders,preserved,changed,rejected};
}
if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) console.log(JSON.stringify(qualify()));
