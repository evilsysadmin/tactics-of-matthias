import journal from './player-release-journal.json' with { type: 'json' };
const SHA = /^[0-9a-f]{40}$/;
const ID = /^[a-z0-9][a-z0-9-]{0,63}$/;
const KINDS = ['new', 'improvement', 'fix'];
const ORIGIN = 'https://staging.tactics.shadowops.dpdns.org';
const KNOWN = new Set(journal.map(row => row.id));
export const MAX_BYTES = 4096;

export function validateEntries(entries) {
  if (!Array.isArray(entries) || entries.length > 12) return false;
  const ids = new Set();
  for (const row of entries) {
    if (!row || Object.keys(row).sort().join(',') !== 'id,kind,text' || typeof row.id !== 'string' || !ID.test(row.id) || ids.has(row.id) || !KINDS.includes(row.kind) || typeof row.text !== 'string' || row.text.trim() !== row.text || !row.text.length || [...row.text].length > 160 || /[<>\p{C}]|:\/\//u.test(row.text)) return false;
    ids.add(row.id);
  }
  return true;
}
export function validRelease(value,current) {
  return value?.environment === 'staging' && value.authentication?.provider === 'shadowops-id' && value.authentication?.audience === 'tactics' && value.authentication?.required === true && typeof value.build === 'string' && SHA.test(value.build) && value.build !== current;
}
export async function readBounded(path, limit, fetcher=fetch) {
  const abort=new AbortController(); const timer=setTimeout(()=>abort.abort(),8000);
  try {
    const response=await fetcher(path,{credentials:'same-origin',cache:'no-store',redirect:'error',signal:abort.signal});
    if (!response.ok || !response.body) throw new Error('Unavailable');
    const reader=response.body.getReader(), chunks=[]; let size=0;
    try { for (;;) { const {done,value}=await reader.read(); if(done) break; size+=value.byteLength; if(size>limit) throw new Error('Oversized'); chunks.push(value); } }
    finally { await reader.cancel().catch(()=>{}); }
    const bytes=new Uint8Array(size); let off=0; for(const chunk of chunks){bytes.set(chunk,off);off+=chunk.byteLength;} return bytes;
  } finally {clearTimeout(timer);}
}
const parse=bytes=>JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(bytes));
export async function newNotes(release,known=KNOWN,fetcher=fetch) {
  try {
    const receipt=release.files?.['release-notes.json'];
    if (!receipt || !Number.isInteger(receipt.bytes) || receipt.bytes<1 || receipt.bytes>MAX_BYTES || !/^[0-9a-f]{64}$/.test(receipt.sha256)) return [];
    const bytes=await readBounded('/release-notes.json',receipt.bytes,fetcher);
    if(bytes.length!==receipt.bytes) return [];
    const hash=[...new Uint8Array(await crypto.subtle.digest('SHA-256',bytes))].map(x=>x.toString(16).padStart(2,'0')).join('');
    if(hash!==receipt.sha256) return [];
    const body=parse(bytes);
    if(body.schema!==1 || body.source_sha!==release.build || Object.keys(body).sort().join(',')!=='entries,schema,source_sha' || !validateEntries(body.entries)) return [];
    return body.entries.filter(row=>!known.has(row.id));
  } catch {return [];}
}

export function mountReleaseNotice({current,origin=location.origin,doc=document,fetcher=fetch,reload=()=>location.reload(),confirmReload=()=>window.confirm('Se recargará el juego. Espera a que termine cualquier acción en curso. ¿Actualizar ahora?')}={}) {
  if(origin!==ORIGIN || !SHA.test(current||'')) return ()=>{};
  let busy=false,disposed=false,snooze=0,announced='',panel;
  const node=(tag,text)=>{const el=doc.createElement(tag);if(text)el.textContent=text;return el;};
  function display(entries,build){
    panel?.remove(); panel=node('aside'); panel.className='tactics-release-notice'; panel.setAttribute('aria-label','Nueva versión');
    panel.append(node('h2','Nueva versión disponible'));
    if(entries.length){
      const body=node('div');body.className='tactics-release-notes';
      const list=node('ul');for(const entry of entries.slice(0,3))list.append(node('li',entry.text));body.append(list);
      if(entries.length>3){const more=node('details'),rest=node('ul');more.append(node('summary','Más novedades'));for(const entry of entries.slice(3))rest.append(node('li',entry.text));more.append(rest);body.append(more);}
      panel.append(body);
    }
    const actions=node('div');actions.className='tactics-release-actions';const apply=node('button','Actualizar'),later=node('button','Ahora no');
    apply.type=later.type='button';apply.onclick=()=>{if(confirmReload())reload();};later.onclick=()=>{snooze=Date.now()+30*60000;panel?.remove();panel=undefined;};
    actions.append(apply,later);panel.append(actions);doc.body.append(panel);announced=build;
  }
  async function check(){
    if(disposed||busy||doc.hidden||Date.now()<snooze)return;busy=true;
    try{const release=parse(await readBounded('/release.json',8192,fetcher));if(!validRelease(release,current)||(panel&&announced===release.build))return;const notes=await newNotes(release,KNOWN,fetcher);if(!disposed)display(notes,release.build);}catch{/* Optional update check: no reauthentication or state changes. */}finally{busy=false;}
  }
  const initial=setTimeout(check,10000),timer=setInterval(check,60000);doc.addEventListener('visibilitychange',check);
  return ()=>{disposed=true;clearTimeout(initial);clearInterval(timer);doc.removeEventListener('visibilitychange',check);panel?.remove();};
}
