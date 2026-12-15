// Offline recovered CPS-006 arithmetic qualification. No activation or runtime dependencies.
import { readFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
function assert(condition, message) {if(!condition) throw new Error(message);}

function checked(n){assert(typeof n==="bigint"&&n>=-(1n<<63n)&&n<(1n<<63n),"signed int64 overflow");return n;}

function keys(x,expected){assert(x!==null&&typeof x==="object"&&!Array.isArray(x)&&Object.keys(x).sort().join(",")===expected.slice().sort().join(","),"unexpected fields");}

export function evaluate(model,stage,inputs){
  keys(model,["protocol","version","status","baseline","source_blobs","stages"]);
  assert(model.protocol==="CPS-006"&&model.version==="0.1-draft"&&model.status==="recovered-candidate"&&/^[0-9a-f]{40}$/.test(model.baseline),"model profile");
  assert(Array.isArray(model.stages)&&model.stages.length===4&&new Set(model.stages.map(s=>s.name)).size===4,"stage inventory");
  const s=model.stages.find(x=>x.name===stage);assert(s,"unknown stage");
  keys(s,["name","inputs","definitions"]);
  assert(Array.isArray(s.inputs)&&s.inputs.length<=16&&new Set(s.inputs).size===s.inputs.length,"input names");keys(inputs,s.inputs);
  const env=new Map(Object.entries(inputs).map(([k,v])=>[k,checked(v)])),out={};
  function expr(x,depth,counter){
    assert(depth<=16&&++counter.n<=128&&x&&typeof x==="object","expression bound");
    if(x.op==="var"){keys(x,["op","name"]);assert(env.has(x.name),"unknown variable");return env.get(x.name);}
    if(x.op==="const"){keys(x,["op","value"]);assert(typeof x.value==="string"&&/^(?:0|-?[1-9][0-9]{0,18})$/.test(x.value),"integer literal");return checked(BigInt(x.value));}
    keys(x,["op","args"]);assert(Array.isArray(x.args)&&x.args.length===2,"binary arity");
    const a=expr(x.args[0],depth+1,counter),b=expr(x.args[1],depth+1,counter);
    let n;
    switch(x.op){case "add":n=a+b;break;case "sub":n=a-b;break;case "mul":n=a*b;break;case "min":n=a<b?a:b;break;case "max":n=a>b?a:b;break;case "trunc_div":assert(b>0n,"division domain");n=a/b;break;default:throw new Error("operator");}
    assert(n>=-(1n<<256n)&&n<(1n<<256n),"intermediate bound");return n;
  }
  assert(Array.isArray(s.definitions)&&s.definitions.length>0&&s.definitions.length<=16,"definition bound");
  for(const d of s.definitions){keys(d,["name","expression"]);assert(typeof d.name==="string"&&/^[a-z][a-z0-9_]{0,47}$/.test(d.name)&&!env.has(d.name),"definition name");const v=checked(expr(d.expression,0,{n:0}));env.set(d.name,v);out[d.name]=v;}
  return out;
}

function qualify(model,fixtures){
  const B=BigInt, abs=x=>x<0n?-x:x, clip=(x,l,h)=>x<l?l:x>h?h:x;
  const eq=(a,b,label)=>assert(a===b,label+": "+a+" != "+b);
  // Independent scalar arithmetic oracle: Euclidean magnitude quotient, then restore sign.
  const q=(n,d)=>(n<0n?-1n:1n)*((abs(n)-abs(n)%d)/d);
  function projection(p,m,i,c){
    let smooth=0n,w=B(m.weight_bp),next=w,reason="frozen_missing",memory={...m};
    const o=i.observed[c.id],t=p.tuning;
    if(o&&o.cohort<t.min_cohort)reason="frozen_small_cohort";
    else if(o){
      smooth=evaluate(model,"raw",{direction:B(c.direction),target:B(c.target_bp),observed:B(o.value_bp)}).error;
      if(m.has_prev)smooth=evaluate(model,"smooth",{alpha:B(t.alpha_num),den:B(t.alpha_den),error:smooth,previous:B(m.prev_error_bp)}).smoothed;
      memory.prev_error_bp=Number(smooth);memory.has_prev=true;memory.windows+=Number(memory.windows<2147483647);reason="frozen_warmup";
      if(memory.windows>=t.min_windows){
        let delta=evaluate(model,"movement",{gain:B(c.gain_bp),smoothed:smooth,weight:w,step:B(t.step_cap_bp)}).clipped_delta;
        reason="moved";
        if(abs(smooth)<B(t.deadband_bp)){delta=0n;reason="held_at_target";}
        if(delta>0n&&(i.paused||c.guardrails.some(g=>i.breached[g]))){delta=0n;reason="increase_blocked";}
        const bounds=evaluate(model,"bounds",{weight:w,delta,lower:B(c.lower_bp),upper:B(c.upper_bp)});
        next=bounds.bounded;if(next!==bounds.target)reason="bounded";else if(next===w&&reason==="moved")reason="held_at_target";
        memory.weight_bp=Number(next);
      }
    }
    return {change:{id:c.id,prior_bp:Number(w),next_bp:Number(next),delta_bp:Number(next-w),reason,smoothed_error_bp:Number(smooth)},memory};
  }
  let fixed=0,categories=0;
  for(const f of fixtures)for(const v of f.vectors){fixed++;for(const [idx,c] of f.policy.categories.entries()){
    const got=projection(f.policy,f.prior.categories[c.id],v.snapshot,c);
    const expected=v.expected.changes?v.expected.changes[idx]:v.expected.change;
    for(const k of Object.keys(got.change))eq(got.change[k],expected[k],v.id+" "+k);
    for(const k of Object.keys(got.memory))eq(got.memory[k],v.expected.next.categories[c.id][k],v.id+" memory "+k);categories++;
  }}
  let seed=167704;function rand(n){seed=(Math.imul(seed,1664525)+1013904223)>>>0;return seed%n;}
  let generated=0;
  for(let j=0;j<4000;j++){
    const direction=rand(2)?1n:-1n,target=B(rand(1000001)),observed=B(rand(1000001)),error=direction*(target-observed),den=B(1+rand(1000)),alpha=B(1+rand(Number(den))),previous=j%5===0?-(2n**53n-1n):j%5===1?2n**53n-1n:B(rand(2000001)-1000000);
    eq(evaluate(model,"raw",{direction,target,observed}).error,error,"raw");
    const smooth=q(alpha*error+(den-alpha)*previous,den);
    eq(evaluate(model,"smooth",{alpha,den,error,previous}).smoothed,smooth,"smooth");
    const weight=B(1+rand(50000)),gain=B(rand(50001)),step=B(rand(10001)),raw=q(gain*smooth,10000n),cap=q(weight*step,10000n),delta=clip(raw,-cap,cap);
    const move=evaluate(model,"movement",{gain,smoothed:smooth,weight,step});
    eq(move.raw_delta,raw,"raw delta");eq(move.max_step,cap,"step cap");eq(move.clipped_delta,delta,"clipped");
    const lower=B(1+rand(Number(weight))),upper=weight+B(rand(50001-Number(weight))),bound=clip(weight+delta,lower,upper);
    const result=evaluate(model,"bounds",{weight,delta,lower,upper});eq(result.bounded,bound,"bound");eq(result.actual_delta,bound-weight,"delta");generated++;
  }
  let negative=0;function reject(f){let failed=false;try{f();}catch{failed=true;}assert(failed,"negative control accepted");negative++;}
  reject(()=>evaluate(model,"smooth",{alpha:1n,den:0n,error:1n,previous:0n}));
  reject(()=>evaluate(model,"smooth",{alpha:1n,den:2n,error:1n,previous:1n<<63n}));
  reject(()=>evaluate(model,"smooth",{alpha:1n,den:1000n,error:0n,previous:(1n<<63n)-1n}));
  reject(()=>evaluate(model,"movement",{gain:50000n,smoothed:(1n<<63n)-1n,weight:1n,step:0n}));
  reject(()=>evaluate(model,"bounds",{weight:1n,delta:1n,lower:1n,upper:2n,extra:0n}));
  // Explicit signed division and exact wide-product-before-division checks.
  eq(evaluate(model,"smooth",{alpha:1n,den:2n,error:-3n,previous:0n}).smoothed,-1n,"negative truncation");
  eq(evaluate(model,"movement",{gain:50000n,smoothed:9007199254740991n,weight:10000n,step:500n}).raw_delta,45035996273704955n,"wide product");
  return {fixed,categories,generated,negative,explicit:2,seed:167704};
}

if(process.argv[1] && import.meta.url===pathToFileURL(process.argv[1]).href){
const load=name=>JSON.parse(readFileSync(new URL('../'+name,import.meta.url),'utf8'));
const model=load('controller-math.json'), fixtures=['controller-vectors.json','controller-multicategory-vectors.json'].map(load);
const result=qualify(model,fixtures);
let mutants=0;
for(const mutate of [m=>m.stages[0].definitions[0].expression.args[1].op='add',m=>m.stages[1].definitions[1].expression.args[0].op='add',m=>m.stages[2].definitions[1].expression.args[1].value='1000',m=>m.stages[3].definitions[1].expression.op='min']){
 const m=JSON.parse(JSON.stringify(model));mutate(m);let failed=false;try{qualify(m,fixtures)}catch{failed=true}assert(failed,'mutation survived');mutants++;
}
console.log(JSON.stringify({...result,mutants}));

}
