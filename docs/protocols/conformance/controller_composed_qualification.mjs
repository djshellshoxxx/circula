// CPS-006 recovered composition; isolated synthetic conformance, not runtime or policy.
import { readFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import { evaluate } from './controller_math_qualification.mjs';
import { strictJSON } from './strict_json_qualification.mjs';
import { inputHash } from './controller_hash_qualification.mjs';
import { pathToFileURL } from 'node:url';
const PINS = {
  "controller-math.json": "34975284c7e8caaa05528e807351b4d7875d2e00",
  "controller-decisions.json": "7e40343d6739d0aba9a8a88f838ac933d73c02ec",
  "controller-vectors.json": "625a4b2adc6ec19b46e7a581f76cafd883b6024a",
  "controller-multicategory-vectors.json": "398c61c4442743c8591e283bb76ff75c27bc9ae8"
};
function assert(ok,msg){if(!ok)throw new Error(msg);}
const own=(o,k)=>Object.prototype.hasOwnProperty.call(o,k);
const clone=x=>JSON.parse(JSON.stringify(x));
const B=BigInt, abs=n=>n<0n?-n:n;
function canonical(x){
  if(Array.isArray(x))return x.map(canonical);
  if(x!==null&&typeof x==='object')return Object.fromEntries(Object.keys(x).sort().map(k=>[k,canonical(x[k])]));
  return x;
}
const eq=(a,b)=>JSON.stringify(canonical(a))===JSON.stringify(canonical(b));
const profile={
  observation:[['seen','cohort_sufficient'],['frozen_missing','frozen_small_cohort','update_memory']],
  smoothing:[['has_prev'],['raw','ewma']],
  window:[['below_counter_ceiling'],['increment','retain']],
  warmup:[['ready'],['frozen_warmup','calculate_movement']],
  movement:[['inside_deadband','positive_delta','suppressed'],['held_at_target','increase_blocked','moved']],
  final_reason:[['bounded','changed','moved'],['bounded','held_at_target','retain']]
};
function choose(t,f){
  assert(eq(Object.keys(f).sort(),[...t.inputs].sort())&&Object.values(f).every(v=>typeof v==='boolean'),'decision inputs');
  const hits=t.rows.filter(r=>Object.entries(r.when).every(([k,v])=>f[k]===v));
  assert(hits.length===1,'decision unique hit');
  return hits[0].result;
}
function tablesFor(m,d){
  assert(m.protocol==='CPS-006'&&d.protocol===m.protocol&&m.version==='0.1-draft'&&d.version===m.version&&m.status==='recovered-candidate'&&d.status===m.status&&d.baseline===m.baseline&&d.source_blob===m.source_blobs.controller,'source/profile mismatch');
  assert(eq(d.tables.map(t=>t.name),Object.keys(profile)),'table inventory');
  const tables=new Map();
  for(const t of d.tables){
    const [inputs,results]=profile[t.name];
    assert(eq(t.inputs,inputs),'input inventory');
    for(const r of t.rows)assert(results.includes(r.result)&&Object.entries(r.when).every(([k,v])=>inputs.includes(k)&&typeof v==='boolean'),'row profile');
    for(let mask=0;mask<2**inputs.length;mask++)choose(t,Object.fromEntries(inputs.map((k,i)=>[k,Boolean(mask&(1<<i))])));
    tables.set(t.name,t);
  }
  return tables;
}
// Trusted portable profile only. Candidate metadata is recovered from Go Step.
// Fixed comparisons include all five Candidate fields (version as a decimal string).
function compose(math,tables,p,prior,snapshot){
  const t=p.tuning,next=clone(prior),changes=[];
  const decide=(name,flags)=>choose(tables.get(name),flags);
  for(const c of p.categories){
    const m=next.categories[c.id],w=B(m.weight_bp);
    let n=w,smooth=0n,actual=0n;
    const o=own(snapshot.observed,c.id)?snapshot.observed[c.id]:undefined;
    let reason=decide('observation',{seen:o!==undefined,cohort_sufficient:o!==undefined&&o.cohort>=t.min_cohort});
    if(reason==='update_memory'){
      smooth=evaluate(math,'raw',{direction:B(c.direction),target:B(c.target_bp),observed:B(o.value_bp)}).error;
      if(decide('smoothing',{has_prev:m.has_prev})==='ewma')smooth=evaluate(math,'smooth',{alpha:B(t.alpha_num),den:B(t.alpha_den),error:smooth,previous:B(m.prev_error_bp)}).smoothed;
      if(decide('window',{below_counter_ceiling:m.windows<2147483647})==='increment')m.windows++;
      m.prev_error_bp=Number(smooth);m.has_prev=true;
      reason=decide('warmup',{ready:m.windows>=t.min_windows});
      if(reason==='calculate_movement'){
        let delta=evaluate(math,'movement',{gain:B(c.gain_bp),smoothed:smooth,weight:w,step:B(t.step_cap_bp)}).clipped_delta;
        const suppressed=snapshot.paused||c.guardrails.some(g=>own(snapshot.breached,g)&&snapshot.breached[g]);
        reason=decide('movement',{inside_deadband:abs(smooth)<B(t.deadband_bp),positive_delta:delta>0n,suppressed});
        if(reason!=='moved')delta=0n;
        const bounds=evaluate(math,'bounds',{weight:w,delta,lower:B(c.lower_bp),upper:B(c.upper_bp)});
        n=bounds.bounded;actual=bounds.actual_delta;
        assert(actual===n-w,'actual delta consistency');
        const final=decide('final_reason',{bounded:n!==bounds.target,changed:n!==w,moved:reason==='moved'});
        if(final!=='retain')reason=final;
        m.weight_bp=Number(n);
      }
    }
    changes.push({id:c.id,prior_bp:Number(w),next_bp:Number(n),delta_bp:Number(actual),reason,smoothed_error_bp:Number(smooth)});
  }
  return {policy_version:p.version,window_end:snapshot.window_end,changes,next};
}
// Direct source-derived oracle independent of the two JSON models.
function oracle(p,prior,i){
  const next=clone(prior),changes=[],t=p.tuning;
  const checked=n=>{assert(n>=-(1n<<63n)&&n<(1n<<63n),'oracle overflow');return n;};
  const q=(n,d)=>checked((n<0n?-1n:1n)*(abs(n)/d));
  const clip=(n,l,h)=>n<l?l:n>h?h:n;
  for(const c of p.categories){
    const m=next.categories[c.id],w=B(m.weight_bp);
    let n=w,smooth=0n,reason='frozen_missing';
    const o=own(i.observed,c.id)?i.observed[c.id]:undefined;
    if(o!==undefined&&o.cohort<t.min_cohort)reason='frozen_small_cohort';
    else if(o!==undefined){
      smooth=B(c.direction)*(B(c.target_bp)-B(o.value_bp));
      if(m.has_prev){const a=B(t.alpha_num),d=B(t.alpha_den);smooth=q(checked(checked(a*smooth)+checked((d-a)*B(m.prev_error_bp))),d);}
      m.prev_error_bp=Number(smooth);m.has_prev=true;if(m.windows<2147483647)m.windows++;
      reason='frozen_warmup';
      if(m.windows>=t.min_windows){
        const cap=w*B(t.step_cap_bp)/10000n;
        let delta=clip(q(B(c.gain_bp)*smooth,10000n),-cap,cap);
        reason='moved';
        if(abs(smooth)<B(t.deadband_bp)){delta=0n;reason='held_at_target';}
        if(delta>0n&&(i.paused||c.guardrails.some(g=>own(i.breached,g)&&i.breached[g]))){delta=0n;reason='increase_blocked';}
        n=clip(w+delta,B(c.lower_bp),B(c.upper_bp));
        if(n!==w+delta)reason='bounded';else if(n===w&&reason==='moved')reason='held_at_target';
        m.weight_bp=Number(n);
      }
    }
    changes.push({id:c.id,prior_bp:Number(w),next_bp:Number(n),delta_bp:Number(n-w),reason,smoothed_error_bp:Number(smooth)});
  }
  return {changes,next};
}
function qualifyComposition(math,decisions,fixtures,composeFn=compose){
  const tables=tablesFor(math,decisions);
  let fixed=0,projections=0,generated=0,categories=0;
  const reasons=new Set();
  for(const f of fixtures)for(const v of f.vectors){
    const got=composeFn(math,tables,f.policy,f.prior,v.snapshot);
    const candidate={input_hash:inputHash(f.policy,f.prior,v.snapshot),...got};
    assert(eq(candidate,{policy_version:v.expected.next.policy_version,window_end:v.snapshot.window_end,input_hash:v.expected.input_hash,changes:v.expected.changes||[v.expected.change],next:v.expected.next}),'fixed candidate '+v.id);
    fixed++;projections+=got.changes.length;
  }
  let seed=167708;
  const rand=n=>{seed=(Math.imul(seed,1664525)+1013904223)>>>0;return (seed>>>8)%n;};
  const pick=a=>a[rand(a.length)];
  for(let j=0;j<2000;j++){
    const t={step_cap_bp:pick([0,500,10000]),deadband_bp:pick([0,1,200,1000000]),alpha_num:pick([1,2,15]),alpha_den:15,min_windows:pick([1,7,2147483648]),min_cohort:20};
    const p={version:['1','9007199254740993','18446744073709551615'][j%3],tuning:t,categories:[]};
    const s={policy_version:p.version,categories:{}};
    const i={window_end:['2026-12-14','2026-12-15','2027-01-01'][Math.floor(j/3)%3],paused:!!rand(2),observed:{},breached:{g:!!rand(2),other:true}};
    for(const id of ['__proto__','b','é']){
      const lower=100,upper=pick([100,10000,50000]);
      const c={id,target_bp:10000,direction:pick([-1,1]),gain_bp:pick([0,1,10000,50000]),lower_bp:lower,upper_bp:upper,guardrails:pick([[],['g'],['__proto__']])};
      p.categories.push(c);
      Object.defineProperty(s.categories,id,{value:{weight_bp:pick([lower,upper,Math.floor((lower+upper)/2)]),prev_error_bp:pick([-9007199254740991,-200,-1,0,200,9007199254740991]),has_prev:!!rand(2),windows:pick([0,6,7,2147483646,2147483647,2147483648])},enumerable:true,writable:true,configurable:true});
      if(rand(5))Object.defineProperty(i.observed,id,{value:{value_bp:pick([0,9800,9999,10000,10001,10200,1000000]),cohort:pick([19,20,21])},enumerable:true,writable:true,configurable:true});
    }
    const before=clone([p,s,i]),got=composeFn(math,tables,p,s,i);
    assert(eq(got,{policy_version:s.policy_version,window_end:i.window_end,...oracle(p,s,i)}),'generated '+j);
    assert(eq([p,s,i],before),'input mutation');
    generated++;categories+=got.changes.length;got.changes.forEach(c=>reasons.add(c.reason));
  }
  assert(reasons.size===7,'reason coverage');
  return {fixed,projections,generated,categories,reasons:[...reasons].sort(),seed:167708};
}
function run(math,decisions,fixtures){
  const result=qualifyComposition(math,decisions,fixtures);
  let rejected=0,detected=0;
  function reject(f){let bad=false;try{f();}catch{bad=true;}assert(bad,'negative survived');rejected++;}
  for(const mutate of [
    d=>d.baseline='0'.repeat(40),d=>d.source_blob='0'.repeat(40),
    d=>d.tables[0].rows.pop(),d=>d.tables[0].rows.push(d.tables[0].rows[0]),
    d=>d.tables[4].rows[0].when.inside_deadband=1,d=>d.tables[4].rows[0].when.unknown=true
  ]){const d=clone(decisions);mutate(d);reject(()=>tablesFor(math,d));}
  for(const mutate of [
    (m,d)=>{d.tables[4].rows[1].result='moved';},
    (m,d)=>{d.tables[5].rows[0].result='retain';},
    (m,d)=>{m.stages[2].definitions[1].expression.args[1].value='1000';},
    (m,d)=>{m.stages[0].definitions[0].expression.args[1].op='add';},
    (m,d)=>{m.stages[3].definitions[2].expression.op='add';}
  ]){
    const m=clone(math),d=clone(decisions);mutate(m,d);tablesFor(m,d);
    let bad=false;try{qualifyComposition(m,d,fixtures);}catch{bad=true;}
    assert(bad,'coherent model mutation survived');detected++;
  }
  // A hash-only corruption must fail even when every arithmetic field is unchanged.
  const badFixtures=clone(fixtures);
  const first=badFixtures[0].vectors[0];
  first.expected.input_hash=(first.expected.input_hash[0]==='0'?'1':'0')+first.expected.input_hash.slice(1);
  let hashDetected=0;
  try{qualifyComposition(math,decisions,badFixtures);}catch(e){
    assert(e.message==='fixed candidate '+first.id,'unexpected hash control error');hashDetected++;
  }
  assert(hashDetected===1,'hash-only mutation survived');
  // Mutate only actual output metadata; hash and arithmetic are unchanged.
  let envelopeDetected=0;
  for(const mutate of [
    c=>{c.policy_version='0';},c=>{c.policy_version=Number(c.policy_version);},
    c=>{c.window_end='2027-01-01';},c=>{delete c.window_end;}
  ]){
    let bad=false;
    try{qualifyComposition(math,decisions,fixtures,(...args)=>{
      const got=compose(...args);mutate(got);return got;
    });}catch(e){assert(e.message==='fixed candidate '+fixtures[0].vectors[0].id,'unexpected envelope control error');bad=true;}
    assert(bad,'envelope-only mutation survived');envelopeDetected++;
  }
  return {...result,rejected,detected,hashDetected,envelopeDetected};
}
// No arbitrary input path: verify exact known Git blobs, then strictly decode bytes.
// Use controller_preflight.py --run-node for the separate schema/semantic gate.
function load(name){
  const bytes=readFileSync(new URL('../'+name,import.meta.url));
  const digest=createHash('sha1').update('blob '+bytes.length+'\0').update(bytes).digest('hex');
  assert(digest===PINS[name],'unqualified input blob '+name);
  return strictJSON(bytes);
}
if(process.argv[1] && pathToFileURL(process.argv[1]).href===import.meta.url) {
  console.log(JSON.stringify(run(load('controller-math.json'),load('controller-decisions.json'),
    ['controller-vectors.json','controller-multicategory-vectors.json'].map(load))));
}
