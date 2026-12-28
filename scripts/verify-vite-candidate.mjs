// Fingerprint the actual distribution before Chromium, then prove the exact
// same bytes are uploaded. Infra separately verifies GitHub artifact digest.
import { readFile, readdir, writeFile, stat } from 'node:fs/promises';
import { join } from 'node:path';
import { createHash } from 'node:crypto';
import assert from 'node:assert/strict';
const [mode,receipt]=process.argv.slice(2);
assert.ok(['record','verify'].includes(mode)&&receipt);
const root='dist',names=[];
for(const entry of await readdir(root,{withFileTypes:true})){
  if(entry.isFile()&&['index.html','release-notes.json'].includes(entry.name)){names.push(entry.name);continue;}
  assert.ok(entry.isDirectory()&&entry.name==='assets','Unexpected dist entry');
  for(const file of await readdir(join(root,'assets'),{withFileTypes:true})){
    assert.ok(file.isFile()&&/^[A-Za-z0-9][A-Za-z0-9_-]{0,80}-[A-Za-z0-9_-]{8,32}\.(js|css|png|webp|woff2)$/.test(file.name),
      'Unexpected distribution asset');
    names.push('assets/'+file.name);
  }
}
assert.ok(names.includes('index.html')&&names.some(n=>n.endsWith('.js')));
if(process.env.VITE_SOURCE_SHA)assert.ok(names.includes('release-notes.json'),'Stamped candidate must contain player notes');
assert.ok(names.length<=64);
const hashes={};let total=0;
for(const name of names.sort()){
  const data=await readFile(join(root,name));
  assert.ok(data.length>0&&data.length<=(name==='release-notes.json'?4096:8*1024*1024));
  if(name==='release-notes.json'){const notes=JSON.parse(data.toString('utf8'));assert.equal(notes.schema,1);assert.equal(notes.source_sha,process.env.VITE_SOURCE_SHA);}
  total+=data.length;
  hashes[name]={bytes:data.length,sha256:createHash('sha256').update(data).digest('hex')};
}
assert.ok(total<=32*1024*1024);
const value=JSON.stringify(hashes);
if(mode==='record')await writeFile(receipt,value,{flag:'wx'});
else assert.equal(await readFile(receipt,'utf8'),value,'Built distribution changed after browser smoke');
console.log('TACTICS_VITE_CANDIDATE_'+mode.toUpperCase()+' files='+names.length);
