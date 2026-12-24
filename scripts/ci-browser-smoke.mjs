// Test-only protected edge adapter: actual dist, real Chromium, actual Go
// handler and real disposable Mongo. No live site or real user session.
import { chromium } from 'playwright';
import { createHash, createHmac } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import assert from 'node:assert/strict';
import * as THREE from 'three';
import { projectConfirmedTacticsWorld } from '../src/browser/tacticsServerWorld.js';
import { createTacticsThreeScene } from '../src/render/tacticsThreeScene.js';

const ORIGIN = 'https://staging.tactics.shadowops.dpdns.org';
const ID = 'https://id-staging.shadowops.dpdns.org';
const API = new URL(process.env.TACTICS_TEST_API_URL);
const OWNER = process.env.TACTICS_TEST_OWNER;
const TOKEN = process.env.TACTICS_TEST_TOKEN;
const ORIGIN_PROOF = process.env.TACTICS_TEST_ORIGIN_PROOF;
assert.match(ORIGIN_PROOF,/^soc1_[A-Za-z0-9_-]{43}$/);
function originReceipt(method,path,body){
 const now=Math.floor(Date.now()/1000),hash=value=>createHash('sha256').update(value).digest('hex');
 const message=['shadowops:tactics:private-origin:v1',String(now),method,path,hash(TOKEN),hash(body)].join('\n');
 return 'v1.'+now+'.'+createHmac('sha256',ORIGIN_PROOF).update(message).digest('hex');
}
assert.equal(API.protocol, 'http:');
assert.equal(API.hostname, '127.0.0.1');
assert.match(OWNER, /^[a-f0-9-]{36}$/);
assert.match(TOKEN, /^browser-fixture-[a-f0-9]{32}$/);
const AUTH = 'synthetic.browser.token';
const DIST = resolve('dist');
const browser = await chromium.launch({headless:true,args:['--use-angle=swiftshader','--enable-unsafe-swiftshader']});
const errors = [];
let mutations = 0, bootstraps = 0, centralExchanges = 0;
const origins = new Set([ORIGIN, ID]);
const cors = { 'Access-Control-Allow-Origin':ORIGIN, 'Access-Control-Allow-Credentials':'true',
  'Access-Control-Allow-Methods':'POST, OPTIONS', 'Access-Control-Allow-Headers':'Content-Type, Accept' };
const json = (route, body, status=200, headers={}) => route.fulfill({ status, headers,
  contentType:'application/json', body:JSON.stringify(body) });
const receipt = () => ({subject:OWNER,identity:'tactics',expires_at:Math.floor(Date.now()/1000)+100});

async function isolatedContext(viewport){
  const context = await browser.newContext({viewport});
  await context.route('**/*',async route=>{
    const request=route.request(), url=new URL(request.url());
    if(!origins.has(url.origin)){errors.push('unexpected external request');return route.abort();}
    if(url.origin===ID){
      if(url.pathname!=='/api/identity/token')return route.abort();
      if(request.method()==='OPTIONS')return route.fulfill({status:204,headers:cors});
      if(request.method()!=='POST')return route.abort();
      centralExchanges++;
      return json(route,{token:AUTH},200,cors);
    }
    const cookie=await request.headerValue('cookie')||'';
    const authorized=cookie.split(';').some(c=>c.trim()==='__Host-tactics_ci=fixture');
    if(url.pathname==='/api/tactics/session'){
      if(request.method()==='POST'){
        assert.deepEqual(request.postDataJSON(),{token:AUTH});
        return json(route,receipt(),200,{'Set-Cookie':'__Host-tactics_ci=fixture; Path=/; Secure; HttpOnly; SameSite=Lax'});
      }
      return authorized?json(route,receipt()):json(route,{},401);
    }
    if(url.pathname==='/api/tactics/runs'||/^\/api\/tactics\/runs\/run-[a-f0-9]{64}\/(actions|bootstrap)$/.test(url.pathname)){
      if(!authorized)return json(route,{},401);
      if(url.pathname.endsWith('/actions'))mutations++;
      if(url.pathname==='/api/tactics/runs')bootstraps++;
      // Forward exact allowlisted path/body to real Go HTTP handler.
      const body=request.postData()||'';
      const res=await fetch(API.origin+url.pathname,{method:request.method(),
        headers:{Authorization:'Bearer '+TOKEN,'Content-Type':'application/json',
          'X-ShadowOps-Tactics-Origin':originReceipt(request.method(),url.pathname,body)},
        ...(body?{body}:{}),redirect:'error'});
      return route.fulfill({status:res.status,contentType:res.headers.get('content-type')||'application/json',
        body:Buffer.from(await res.arrayBuffer())});
    }
    if(url.pathname==='/'||url.pathname==='/index.html'){
      return route.fulfill({status:200,contentType:'text/html',body:await readFile(resolve(DIST,'index.html'))});
    }
    if(/^\/assets\/[A-Za-z0-9_-]+\.(js|css)$/.test(url.pathname)){
      return route.fulfill({contentType:url.pathname.endsWith('.js')?'text/javascript':'text/css',
        body:await readFile(resolve(DIST,url.pathname.slice(1)))});
    }
    return route.fulfill({status:404,body:''});
  });
  const page=await context.newPage();
  page.on('pageerror',err=>errors.push(err.name));
  return {context,page};
}

async function start(page){
  const candidate=page.waitForResponse(r=>r.url()===ORIGIN+'/api/tactics/runs'&&r.ok());
  await page.goto(ORIGIN+'/',{waitUntil:'domcontentloaded'});
  const world=await (await candidate).json();
  await page.locator('.tactics-app[data-state="ready"] canvas').waitFor();
  assert.ok(await page.locator('.tactics-app__roster').isVisible());
  return world;
}

// Project a point on a REAL ring and verify Three's raycaster hits that
// offered move before clicking the actual Chromium canvas.
async function clickMove(page,world){
  const state=projectConfirmedTacticsWorld(world);
  const scene=createTacticsThreeScene(state.frame);
  try{
    const box=await page.locator('canvas').boundingBox();
    assert.ok(box?.width&&box.height);
    scene.camera.aspect=box.width/box.height;scene.camera.updateProjectionMatrix();
    scene.scene.updateMatrixWorld(true);scene.camera.updateMatrixWorld(true);
    for(const move of state.actions.filter(a=>a.kind==='move')){
      const obj=scene.root.getObjectByName('tactics-move-'+move.x+'-'+move.y);
      for(let i=0;i<16;i++){
        const angle=i*Math.PI/8, radius=scene.plan.cellSize*.33*.89;
        const p=obj.position.clone().add(new THREE.Vector3(Math.cos(angle)*radius,0,Math.sin(angle)*radius));
        p.project(scene.camera);
        if(Math.abs(p.x)>=1||Math.abs(p.y)>=1)continue;
        const ray=new THREE.Raycaster();ray.setFromCamera(new THREE.Vector2(p.x,p.y),scene.camera);
        const hit=scene.pick(ray.intersectObjects(scene.root.children,true));
        if(hit?.kind!=='move'||hit.x!==move.x||hit.y!==move.y)continue;
        const response=page.waitForResponse(r=>r.url().endsWith('/actions')&&r.ok());
        await page.mouse.click(box.x+(p.x+1)*box.width/2,box.y+(1-p.y)*box.height/2);
        return (await response).json();
      }
    }
    throw new Error('No offered real move ring is clickable');
  }finally{scene.dispose();}
}
try{
  const {context,page}=await isolatedContext({width:1280,height:800});
  const first=await start(page);
  assert.equal(first.worldVersion,0);
  assert.equal(first.currentMapId,'archivo-sellado');
  assert.equal(first.state.party.length,4);
  const next=await clickMove(page,first);
  assert.equal(next.worldVersion,first.worldVersion+1);
  assert.equal(next.runId,first.runId);
  await page.locator('.tactics-app[data-state="ready"] canvas').waitFor();
  await context.close();
  // Same native account in a completely new mobile browser context, no
  // local storage or previous cookies, must see the real Mongo checkpoint.
  const second=await isolatedContext({width:390,height:844});
  const resumed=await start(second.page);
  assert.equal(resumed.runId,next.runId);
  assert.equal(resumed.worldVersion,next.worldVersion);
  assert.deepEqual(resumed.state,next.state);
  assert.equal(await second.page.evaluate(()=>localStorage.length),0);
  assert.equal(mutations,1);
  assert.equal(bootstraps,2);
  assert.equal(centralExchanges,2);
  assert.deepEqual(errors,[]);
  await second.context.close();
  console.log('TACTICS_BROWSER_MONGO_OK desktop=1280 mobile=390 persisted_checkpoint=1 same_account=true');
}finally{await browser.close();}
