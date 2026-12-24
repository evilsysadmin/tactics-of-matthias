import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createHash, webcrypto } from 'node:crypto';
import { createTacticsProtectedTransport, TACTICS_STAGING_ORIGIN as origin } from '../src/browser/tacticsProtectedTransport.js';

const identity='https://id-staging.shadowops.dpdns.org/api/identity/token';
const A='11111111-1111-4111-8111-111111111111', B='22222222-2222-4222-8222-222222222222';
const NOW=1800000000;
const token='synthetic.jwt.fixture';
const runId=(owner,slot)=>'run-'+createHash('sha256').update('shadowops:tactics:campaign-v1\0'+owner+'\0'+slot).digest('hex');
const response=(body,status=200)=>new Response(JSON.stringify(body),{status,headers:{'Content-Type':'application/json'}});
const session=(subject=A)=>response({subject,identity:'tactics',expires_at:NOW+100});
const world=(id,version=0)=>response({source:'remote',runId:id,worldVersion:version,runStatus:'active',state:{}});
function harness(script){
  const calls=[];
  const client=createTacticsProtectedTransport({origin,crypto:webcrypto,now:()=>NOW,
    fetchImpl:async(url,options)=>{
      const body=options.body?JSON.parse(options.body):null;
      assert.equal(options.redirect,'error');
      assert.equal(options.cache,'no-store');
      assert.equal(options.credentials,url===identity?'include':'same-origin');
      assert.equal(options.headers.Authorization,undefined);
      calls.push({url,method:options.method,body});
      const next=script.shift();assert.ok(next,'unexpected request '+url);
      return next(url,options,body);
    }});
  return {client,calls,script};
}
const getSession=(subject=A)=>(url,options)=>{
  assert.equal(url,origin+'/api/tactics/session');assert.equal(options.method,'GET');return session(subject);
};
const start=(subject=A)=>(url,options,body)=>{
  assert.equal(url,origin+'/api/tactics/runs');assert.equal(options.method,'POST');
  assert.match(body.requestId,/^[a-f0-9]{32}$/);
  assert.deepEqual(Object.keys(body),['requestId']);
  return world(runId(subject,body.requestId));
};
const renewSteps=(subject=A)=>[
  (url,options,body)=>{assert.equal(url,identity);assert.deepEqual(body,{});return response({token});},
  (url,options,body)=>{assert.equal(url,origin+'/api/tactics/session');assert.deepEqual(body,{token});return session(subject);},
  getSession(subject),
];
const action={kind:'wait',memberId:'rook'};
test('same verified account resumes one default campaign across browser instances, no token storage',async()=>{
  const first=harness([getSession(),start()]);
  const second=harness([getSession(),start()]);
  const w1=await first.client.loadAuthorizedWorld(),w2=await second.client.loadAuthorizedWorld();
  assert.equal(w1.runId,w2.runId);
  assert.deepEqual(first.calls,second.calls);
  const other=harness([getSession(B),start(B)]);
  assert.notEqual((await other.client.loadAuthorizedWorld()).runId,w1.runId);
});
test('expired edge cookie renews silently, verifies retained cookie and uses real creation route',async()=>{
  const h=harness([()=>response({},401),...renewSteps(),start()]);
  await h.client.loadAuthorizedWorld();
  assert.deepEqual(h.calls.map(x=>x.method),['GET','POST','POST','GET','POST']);
  assert.equal(h.script.length,0);
});
test('one definitive action 401 permits one same-account retry with unchanged version and intent',async()=>{
  const h=harness([getSession(),start(),()=>response({},401),...renewSteps(),
    (url,options,body)=>{assert.deepEqual(body,{expectedWorldVersion:0,action});return world(url.split('/').at(-2),1);}]);
  const previous=await h.client.loadAuthorizedWorld();
  assert.equal((await h.client.commitTransition({previous,action})).worldVersion,1);
  assert.deepEqual(h.calls[2].body,h.calls.at(-1).body);
});
test('identity change while restoring session prevents wrong-account retry',async()=>{
  const h=harness([getSession(),start(),()=>response({},401),...renewSteps(B)]);
  const previous=await h.client.loadAuthorizedWorld();
  await assert.rejects(h.client.commitTransition({previous,action}),e=>e.code==='identity-changed');
  assert.equal(h.script.length,0);
  assert.equal(h.calls.filter(c=>c.url.endsWith('/actions')).length,1);
});
test('network/503/409 paths never retry writes or turn temporary failure into login',async()=>{
  for(const status of [503,409]){
    const h=harness([getSession(),start(),()=>response({},status)]);
    const previous=await h.client.loadAuthorizedWorld();
    await assert.rejects(h.client.commitTransition({previous,action}),e=>e.status===status);
    assert.equal(h.calls.length,3);
  }
  const h=harness([getSession(),start(),()=>{throw Error('offline');}]);
  const previous=await h.client.loadAuthorizedWorld();
  await assert.rejects(h.client.commitTransition({previous,action}),e=>e.code==='network');
  assert.equal(h.calls.length,3);
});
test('wrong run id, non-staging origin, wrong audience and repeated 401 fail closed',async()=>{
  assert.throws(()=>createTacticsProtectedTransport({origin:'https://alias.pages.dev'}),/origin/i);
  const wrong=harness([getSession(),()=>world('run-'+'0'.repeat(64))]);
  await assert.rejects(wrong.client.loadAuthorizedWorld(),e=>e.code==='invalid-world');
  const h=harness([getSession(),start(),()=>response({},401),...renewSteps(),()=>response({},401)]);
  const previous=await h.client.loadAuthorizedWorld();
  await assert.rejects(h.client.commitTransition({previous,action}),e=>e.status===401);
  assert.equal(h.calls.filter(c=>c.url.endsWith('/actions')).length,2);
});
test('invalid acknowledgement or subsequent conflict cannot confirm a predicted turn',async()=>{
  const h=harness([getSession(),start(),(url)=>world(url.split('/').at(-2),0)]);
  const previous=await h.client.loadAuthorizedWorld();
  await assert.rejects(h.client.commitTransition({previous,action}),e=>e.code==='invalid-world');
});

test('wrong audience is a malformed receipt, not permission to refresh or start a run',async()=>{
  const h=harness([()=>response({subject:A,identity:'other-game',expires_at:NOW+100})]);
  await assert.rejects(h.client.loadAuthorizedWorld(),e=>e.code==='invalid-session');
  assert.equal(h.calls.length,1);
});
