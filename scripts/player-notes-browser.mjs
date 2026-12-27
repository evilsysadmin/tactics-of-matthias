// Isolated browser probe: no game API, credentials, or live network.
import {chromium} from 'playwright';
import {readFile} from 'node:fs/promises';
import {createHash} from 'node:crypto';
import assert from 'node:assert/strict';
const base='https://staging.tactics.shadowops.dpdns.org',current='a'.repeat(40),next='b'.repeat(40);
const root=new URL('../src/browser/',import.meta.url),
  source=await readFile(new URL('playerReleaseNotes.js',root)),journal=await readFile(new URL('player-release-journal.json',root)),css=await readFile(new URL('playerReleaseNotes.css',root));
const browser=await chromium.launch();
try {
 for(const [width,height,scenario] of [[1440,900,'valid'],[390,844,'valid'],[730,280,'valid'],[390,844,'corrupt'],[390,844,'unauthorized']]){
  const page=await browser.newPage({viewport:{width,height}});await page.clock.install();
  const entries=[{id:'tactics-update-notes',kind:'new',text:'Ya instalado'},...Array.from({length:4},(_,i)=>({id:`new-${i+1}`,kind:'improvement',text:`Novedad ${i+1}`}))];
  const bytes=Buffer.from(JSON.stringify({schema:1,source_sha:next,entries}));
  const release={build:next,environment:'staging',authentication:{provider:'shadowops-id',audience:'tactics',required:true},files:{'release-notes.json':{bytes:bytes.length,sha256:createHash('sha256').update(bytes).digest('hex')}}};let loads=0,requests=0;
  await page.route('**/*',async route=>{const path=new URL(route.request().url()).pathname;
   if(route.request().url()===base+'/'){loads++;return route.fulfill({contentType:'text/html',body:`<!doctype html><link rel="stylesheet" href="/playerReleaseNotes.css"><main>Fixture</main><script type="module">import {mountReleaseNotice} from '/playerReleaseNotes.js';mountReleaseNotice({current:'${current}'});</script>`});}
   if(path==='/playerReleaseNotes.js')return route.fulfill({contentType:'text/javascript',body:source});
   if(path==='/player-release-journal.json')return route.fulfill({contentType:'application/json',body:journal});
   if(path==='/playerReleaseNotes.css')return route.fulfill({contentType:'text/css',body:css});
   if(path==='/release.json')return route.fulfill({status:scenario==='unauthorized'?401:200,contentType:'application/json',json:release});
   if(path==='/release-notes.json'){requests++;return route.fulfill({contentType:'application/json',body:scenario==='corrupt'?'{}':bytes});}
   return route.abort();});
  await page.goto(base+'/');await page.clock.fastForward(11000);const button=page.getByRole('button',{name:'Actualizar'});
  if(scenario==='unauthorized'){await page.waitForTimeout(100);assert.equal(await button.count(),0);assert.equal(requests,0);}
  else{await button.waitFor();assert.equal(await page.getByText('Ya instalado').count(),0);
   if(scenario==='valid'){assert.ok(await page.getByText('Novedad 1').isVisible());const more=page.locator('.tactics-release-notice details > summary');assert.equal(await more.count(),1);await more.click();assert.ok(await page.getByText('Novedad 4').isVisible());}
   else assert.equal(await page.getByText('Novedad 1').count(),0);
   const box=await button.boundingBox();assert.ok(box&&box.x>=0&&box.y>=0&&box.x+box.width<=width&&box.y+box.height<=height);
   page.on('dialog',d=>d.dismiss());await button.click();assert.equal(loads,1);await page.getByRole('button',{name:'Ahora no'}).click();assert.equal(await button.count(),0);await page.clock.fastForward(62000);assert.equal(await button.count(),0);}
  await page.close();console.log(`TACTICS_PLAYER_NOTES_BROWSER_OK ${width}x${height} ${scenario}`);
 }
}finally{await browser.close();}
