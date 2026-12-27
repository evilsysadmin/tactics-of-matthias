import { defineConfig } from 'vite';
import { readFileSync } from 'node:fs';
import { validateEntries } from './src/browser/playerReleaseNotes.js';
export default defineConfig({plugins:[{
  name:'player-release-notes',apply:'build',generateBundle(){
    const source=process.env.VITE_SOURCE_SHA;
    if(!source)return; // Local development still works; CI stamps the exact candidate.
    if(!/^[a-f0-9]{40}$/.test(source))throw new Error('Exact source SHA required');
    const entries=JSON.parse(readFileSync(new URL('./src/browser/player-release-journal.json',import.meta.url),'utf8'));
    if(!validateEntries(entries))throw new Error('Invalid player release journal');
    const data=JSON.stringify({schema:1,source_sha:source,entries})+'\n';
    if(Buffer.byteLength(data)>4096)throw new Error('Player notes size exceeded');
    this.emitFile({type:'asset',fileName:'release-notes.json',source:data});
  }
}]});
