import assert from 'node:assert/strict';
import test from 'node:test';
import { mountTacticsAppShell } from '../src/browser/tacticsAppShell.js';

// Tiny DOM implementation for shell event lifecycle; not a fake game runtime.
function createDocument() {
  const doc = { createElement };
  function createElement(tag) {
    const listeners = new Map();
    return {
      tag, ownerDocument: doc, children: [], dataset: {}, attributes: {},
      hidden: false, disabled: false, textContent: '', className: '',
      append(...items) { this.children.push(...items); },
      replaceChildren(...items) { this.children = [...items]; },
      get firstChild() { return this.children[0] || null; },
      setAttribute(key, value) { this.attributes[key] = value; },
      addEventListener(key, fn) { listeners.set(key, fn); },
      removeEventListener(key, fn) {
        if (listeners.get(key) === fn) listeners.delete(key);
      },
      click() { listeners.get('click')?.(); },
    };
  }
  return { doc, root: doc.createElement('div') };
}
function find(element, className) {
  if (element.className === className) return element;
  return element.children.flatMap(child => {
    const match = find(child, className);
    return match ? [match] : [];
  })[0] || null;
}

test('without authorized providers, shell shows honest unavailability and never starts', async () => {
  const { root } = createDocument();
  const app = mountTacticsAppShell({ root });
  assert.equal(app.state, 'unavailable');
  assert.equal(await app.start(), false);
  assert.match(find(root, 'tactics-app__status-title').textContent, /pendiente/i);
  assert.equal(find(root, 'tactics-app__retry').hidden, true);
  assert.equal(find(root, 'tactics-app__stage').children.length, 0);
  app.dispose();
  assert.equal(root.children.length, 0);
});

test('authorized loader mounts only through host; loading, ready and errors are reflected safely', async () => {
  const { root } = createDocument();
  let callbacks = null;
  let starts = 0;
  let disposals = 0;
  const app = mountTacticsAppShell({
    root, loadAuthorizedWorld: async () => ({}), commitTransition: async () => true,
    ports: { hydrateState: () => ({}), projectScene: () => ({}), actionPorts: {} },
    hostFactory({ element, onStatus }) {
      callbacks = { element, onStatus };
      return {
        async start() {
          starts++;
          onStatus({ kind: 'loading' });
          onStatus({ kind: 'ready' });
          return true;
        },
        dispose() { disposals++; },
      };
    },
  });
  assert.equal(callbacks.element, find(root, 'tactics-app__stage'));
  assert.equal(await app.start(), true);
  assert.equal(starts, 1);
  assert.equal(app.state, 'ready');
  assert.equal(find(root, 'tactics-app__retry').hidden, true);
  callbacks.onStatus({ kind: 'error', error: { message: 'SECRET_TOKEN=abc', status: 403 } });
  assert.equal(app.state, 'error');
  assert.equal(find(root, 'tactics-app__retry').hidden, false);
  assert.match(find(root, 'tactics-app__status-description').textContent, /ShadowOps/);
  assert.doesNotMatch(find(root, 'tactics-app__status-description').textContent, /SECRET_TOKEN/);
  find(root, 'tactics-app__retry').click();
  await Promise.resolve();
  assert.equal(starts, 2);
  app.dispose();
  app.dispose();
  assert.equal(disposals, 1);
  assert.equal(root.children.length, 0);
});

test('overlapping shell starts share one authorized bootstrap instead of aborting it', async () => {
  const { root } = createDocument();
  let starts = 0;
  let resolveStart;
  const app = mountTacticsAppShell({
    root, loadAuthorizedWorld: async () => ({}), commitTransition: async () => true,
    ports: { hydrateState: () => ({}), projectScene: () => ({}), actionPorts: {} },
    hostFactory() {
      return {
        start() {
          starts++;
          if (starts > 1) return Promise.resolve(true);
          return new Promise(resolve => { resolveStart = resolve; });
        },
        dispose() {},
      };
    },
  });
  const first = app.start();
  const second = app.start();
  assert.equal(first, second);
  await Promise.resolve();
  assert.equal(starts, 1);
  resolveStart(true);
  assert.equal(await first, true);
  assert.equal(await app.start(), true);
  assert.equal(starts, 2);
  app.dispose();
});

test('retry absorbs unexpected host rejections into the safe shell error state', async () => {
  const { root } = createDocument();
  let report;
  const app = mountTacticsAppShell({
    root, loadAuthorizedWorld: async () => ({}), commitTransition: async () => true,
    ports: { hydrateState: () => ({}), projectScene: () => ({}), actionPorts: {} },
    hostFactory({ onStatus }) {
      report = onStatus;
      return {
        start: async () => { throw { status: 403, message: 'SECRET_TOKEN=abc' }; },
        dispose() {},
      };
    },
  });
  report({ kind: 'error', error: { status: 500 } });
  find(root, 'tactics-app__retry').click();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(app.state, 'error');
  const description = find(root, 'tactics-app__status-description').textContent;
  assert.match(description, /autorizada/i);
  assert.doesNotMatch(description, /SECRET_TOKEN/);
  app.dispose();
});

test('disposing an outdated shell does not erase a newer mount or accept late callbacks', async () => {
  const { root } = createDocument();
  let update;
  const app = mountTacticsAppShell({
    root, loadAuthorizedWorld: async () => ({}), commitTransition: async () => true,
    ports: { hydrateState: () => ({}), projectScene: () => ({}), actionPorts: {} },
    hostFactory({ onStatus }) {
      update = onStatus;
      return { start: async () => true, dispose() {} };
    },
  });
  const newLayout = root.ownerDocument.createElement('article');
  root.replaceChildren(newLayout);
  app.dispose();
  update({ kind: 'ready' });
  assert.equal(root.firstChild, newLayout);
  assert.equal(app.state, 'disposed');
  await assert.rejects(app.start(), /disposed/);
});

test('server-confirmed terminal result is shown without exposing internal errors or retry', async () => {
  const { root } = createDocument();
  let report;
  const app = mountTacticsAppShell({
    root, loadAuthorizedWorld: async () => ({}),
    commitTransition: async () => ({}),
    ports: { hydrateState: () => ({}), projectScene: () => ({}), actionPorts: {} },
    hostFactory: ({ onStatus }) => {
      report = onStatus;
      return { start: async () => true, dispose() {} };
    },
  });
  report({ kind: 'finished', runStatus: 'defeated' });
  assert.equal(app.state, 'finished');
  assert.match(find(root, 'tactics-app__status-title').textContent, /caído/);
  assert.match(find(root, 'tactics-app__status-description').textContent, /servidor/);
  assert.equal(find(root, 'tactics-app__retry').hidden, true);
  app.dispose();
});

test('explicit server mode displays confirmed roster and exposes wait only when offered', async () => {
  const { root } = createDocument();
  let callback, waits=0;
  const session={party:[{id:'rook',hp:6,maxHp:10},{id:'bishop',hp:0,maxHp:6}],
    frame:{selectedMemberId:'rook'},actions:[{kind:'wait',memberId:'rook'}]};
  const app=mountTacticsAppShell({root,serverAuthoritative:true,
    loadAuthorizedWorld:async()=>({}),commitTransition:async()=>({}),
    hostFactory({onStatus}){
      callback=onStatus;
      return {async start(){callback({kind:'ready',session});return true;},
        dispatchAction(action){assert.deepEqual(action,{kind:'wait'});waits++;},dispose(){}};
    }});
  await app.start();
  const roster=find(root,'tactics-app__roster'),wait=find(root,'tactics-app__wait');
  assert.equal(roster.hidden,false);
  assert.equal(roster.children[0].textContent,'Hildegard · 6/10 PV');
  assert.equal(roster.children[0].dataset.active,'true');
  assert.equal(roster.children[1].dataset.fallen,'true');
  wait.click();assert.equal(waits,1);
  callback({kind:'submitting',session});
  assert.equal(wait.disabled,true);wait.click();assert.equal(waits,1);
  callback({kind:'ready',session:{...session,actions:[]}});
  assert.equal(wait.hidden,true);
  app.dispose();
});

test('reauthentication CTA is offered only for definitive authentication failure',()=>{
  const {root}=createDocument();let notify;
  const app=mountTacticsAppShell({root,serverAuthoritative:true,
    loginURL:'https://id-staging.shadowops.dpdns.org/login?app=tactics',
    loadAuthorizedWorld:async()=>({}),commitTransition:async()=>({}),
    hostFactory({onStatus}){notify=onStatus;return {start:async()=>true,dispose(){}};}});
  const login=find(root,'tactics-app__login');
  notify({kind:'error',error:{status:503}});assert.equal(login.hidden,true);
  notify({kind:'error',error:{status:401}});assert.equal(login.hidden,false);
  assert.equal(login.attributes.href,'https://id-staging.shadowops.dpdns.org/login?app=tactics');
  app.dispose();
});
