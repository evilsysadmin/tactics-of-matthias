import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { projectConfirmedTacticsWorld, selectConfirmedTacticsAction } from '../src/browser/tacticsServerWorld.js';
import { createServerTacticsGameHost } from '../src/browser/tacticsServerHost.js';

// Actual authored expedition seed; action/response examples are TEST ONLY.
const root = new URL('../content/expeditions/archivo-sellado/', import.meta.url);
const seed = JSON.parse(readFileSync(new URL('campaign-start.json', root)));
const authoredMap = JSON.parse(readFileSync(new URL('archivo-sellado.json', root)));
function world() {
  return { source: 'remote', runId: 'test-campaign', worldVersion: 1, runStatus: 'active',
    currentMapId: seed.mapId, map: { id: seed.mapId, title: seed.title, grid: authoredMap.grid },
    state: structuredClone(seed.state),
    legalActions: { memberId: 'matthias', moves: [{ kind: 'move', memberId: 'matthias', x: 2, y: 1 }], attacks: [], wait: false } };
}
function combat() {
  const w = world();
  w.worldVersion = 2;
  w.state.phase = 'combat';
  w.state.party[0].hp = 3;
  w.state.initiative = { order: [{ kind: 'party', id: 'rook' }], cursor: 0 };
  w.state.partyPositions = { matthias: { x: 2, y: 1 }, rook: { x: 3, y: 1 },
    bishop: { x: 2, y: 2 }, knight: { x: 3, y: 2 } };
  w.legalActions = { memberId: 'rook', moves: [{ kind: 'move', memberId: 'rook', x: 4, y: 1 }],
    attacks: [{ kind: 'attack', memberId: 'rook', enemyId: 'centinela' }], wait: true };
  return w;
}
test('confirmed authored exploration and combat frames use exact health/actor/actions', () => {
  const first = projectConfirmedTacticsWorld(world());
  assert.equal(first.frame.map.id, seed.mapId);
  assert.equal(first.frame.partyFormation, 'explore-compact');
  assert.equal(first.frame.party.length, 4);
  assert.equal(first.actions.length, 1);
  assert.equal(selectConfirmedTacticsAction(first, { kind: 'move', x: 1, y: 2 }), null);
  const next = projectConfirmedTacticsWorld(combat(), first);
  assert.equal(next.frame.partyFormation, 'combat-grid');
  assert.equal(next.frame.selectedMemberId, 'rook');
  assert.equal(next.frame.party[0].hpRatio, 3 / 7);
  assert.deepEqual(next.frame.interaction.legalTargets, [{ x: 5, y: 1, enemyId: 'centinela' }]);
  assert.deepEqual(selectConfirmedTacticsAction(next, { kind: 'wait' }), { kind: 'wait', memberId: 'rook' });
  assert.equal(selectConfirmedTacticsAction(next, { kind: 'attack', memberId: 'matthias', enemyId: 'centinela' }), null);
});
test('projection rejects incomplete, wrong actor, dead targets, impossible hp, duplicate and replayed world', () => {
  for (const change of [
    w => { delete w.state.partyMaxHp; },
    w => { w.state.party[0].hp = 8; },
    w => { w.legalActions.memberId = 'rook'; },
    w => { w.legalActions.wait = true; },
    w => { w.legalActions.moves[0].x = 0; },
    w => { w.legalActions.moves.push(w.legalActions.moves[0]); },
    w => { w.legalActions.attacks.push({kind: 'attack', memberId: 'matthias', enemyId: 'unknown'}); },
  ]) {
    const w=world(); change(w); assert.throws(() => projectConfirmedTacticsWorld(w), /Tactics/i);
  }
  const dead=combat(); dead.state.enemies[0].hp=0;
  assert.throws(() => projectConfirmedTacticsWorld(dead), /Tactics/i);
  assert.throws(() => projectConfirmedTacticsWorld(world(), projectConfirmedTacticsWorld(world())), /Tactics/i);
});
function setup(commit, loader=async () => world()) {
  const views=[], statuses=[], intents=[];
  const host=createServerTacticsGameHost({ element:{}, loadAuthorizedWorld:loader,
    commitTransition: request => { intents.push(request); return commit(request); },
    viewportFactory({frame,onAction}) {
      const view={frame,onAction,count:0, disposed:false, updateFrame(next){this.frame=next;this.count++;},
        dispose(){this.disposed=true;}};
      views.push(view);return view;
    }, onStatus: event => statuses.push(event) });
  return { host,views,statuses,intents };
}
test('no local prediction; one in-flight intent, exact actor, next confirmed frame', async () => {
  let finish;
  const h=setup(() => new Promise(resolve => {finish=resolve;}));
  assert.equal(await h.host.start(),true);
  assert.equal(await h.host.dispatchAction({kind:'move',x:1,y:2}),false);
  const pending=h.host.dispatchAction({kind:'move',x:2,y:1});
  assert.equal(h.host.status,'submitting');
  assert.equal(h.views[0].count,0);
  assert.equal(await h.host.dispatchAction({kind:'move',x:2,y:1}),false);
  assert.deepEqual(h.intents[0].action,{kind:'move',memberId:'matthias',x:2,y:1});
  finish(combat());
  assert.equal(await pending,true);
  assert.equal(h.views[0].count,1);
  assert.equal(h.host.session.worldVersion,2);
  assert.equal(h.host.status,'ready');
  h.host.dispose();
});
test('ambiguous writes stop input until reloading; stale completion after teardown ignored', async () => {
  const h=setup(async () => {throw Error('network');});
  await h.host.start();
  assert.equal(await h.host.dispatchAction({kind:'move',x:2,y:1}),false);
  assert.equal(h.host.status,'error');
  assert.equal(h.views[0].count,0);
  assert.equal(await h.host.dispatchAction({kind:'move',x:2,y:1}),false);
  assert.equal(h.intents.length,1);
  h.host.dispose();
  let resolve;
  const late=setup(() => new Promise(r=>{resolve=r;}));
  await late.host.start();
  const pending=late.host.dispatchAction({kind:'move',x:2,y:1});
  late.host.dispose();resolve(combat());
  assert.equal(await pending,false);
  assert.equal(late.views[0].count,0);
});
test('confirmed terminal result disables game commands and destroys viewport', async () => {
  const done=combat();
  done.worldVersion=3;done.runStatus='completed';done.state.phase='completed';
  done.state.enemies.forEach(e=>{e.hp=0;});
  delete done.legalActions;
  const h=setup(async()=>done,async()=>combat());
  await h.host.start();
  assert.equal(await h.host.dispatchAction({kind:'wait'}),true);
  assert.equal(h.host.status,'finished');
  assert.equal(h.views[0].disposed,true);
  assert.equal(await h.host.dispatchAction({kind:'wait'}),false);
  h.host.dispose();
});

test('definitive owner denial clears previous account frame and roster', async () => {
  const h=setup(async()=>{throw {status:401};});
  await h.host.start();
  assert.equal(await h.host.dispatchAction({kind:'move',x:2,y:1}),false);
  assert.equal(h.views[0].disposed,true);
  assert.equal(h.host.session,null);
  assert.equal(h.host.status,'error');
  h.host.dispose();
});
