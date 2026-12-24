import { mountTacticsThreeViewport } from '../render/tacticsThreeViewport.js';
import { projectConfirmedTacticsWorld, selectConfirmedTacticsAction } from './tacticsServerWorld.js';

// No optimistic movement, client-side damage, or local persistence. The
// viewport receives a new frame only after the actual server checkpoint.
export function createServerTacticsGameHost({
  element, loadAuthorizedWorld, commitTransition,
  viewportFactory = mountTacticsThreeViewport, onStatus = () => {},
} = {}) {
  if (!element || typeof loadAuthorizedWorld !== 'function'
    || typeof commitTransition !== 'function' || typeof viewportFactory !== 'function'
    || typeof onStatus !== 'function') throw new TypeError('Missing authorized Tactics host ports');
  let session = null, view = null, controller = null, generation = 0;
  let disposed = false, busy = false, status = 'idle';
  const notify = (kind, error = null) => {
    status = kind;
    onStatus(Object.freeze({ kind, error, session, busy, runStatus: session?.runStatus ?? null }));
  };
  const clear = () => {
    controller?.abort(); controller = null;
    view?.dispose(); view = null;
    session = null; busy = false;
  };
  const current = (value, signal) => !disposed && generation === value && !signal.aborted;
  const dispatchAction = async intent => {
    if (disposed || status !== 'ready' || busy || !view || !session) return false;
    const action = selectConfirmedTacticsAction(session, intent);
    if (!action) return false;
    const before = session, mine = generation, signal = controller.signal;
    busy = true;
    notify('submitting');
    try {
      const confirmedWorld = await commitTransition({ previous: before, action, signal });
      if (!current(mine, signal)) return false;
      const next = projectConfirmedTacticsWorld(confirmedWorld, before);
      if (next.runStatus === 'active') view.updateFrame(next.frame);
      else { view.dispose(); view = null; }
      session = next;
      busy = false;
      notify(next.runStatus === 'active' ? 'ready' : 'finished');
      return true;
    } catch (error) {
      if (current(mine, signal)) {
        // An explicitly denied/absent owner-scoped run must not remain
        // visible after another account takes over the browser.
        if ([401, 403, 404].includes(error?.status)) clear();
        busy = false; notify('error', error);
      }
      return false;
    }
  };
  const start = async () => {
    if (disposed) throw new Error('Tactics host disposed');
    const mine = ++generation;
    clear();
    controller = new AbortController();
    const { signal } = controller;
    notify('loading');
    try {
      const world = await loadAuthorizedWorld({ signal });
      if (!current(mine, signal)) return false;
      const next = projectConfirmedTacticsWorld(world);
      if (next.runStatus === 'active') {
        const mounted = viewportFactory({ element, frame: next.frame,
          onAction: intent => { void dispatchAction(intent); } });
        if (!current(mine, signal)) { mounted.dispose(); return false; }
        view = mounted;
      }
      session = next;
      notify(next.runStatus === 'active' ? 'ready' : 'finished');
      return true;
    } catch (error) {
      if (current(mine, signal)) { clear(); notify('error', error); }
      return false;
    }
  };
  const dispose = () => {
    if (disposed) return;
    disposed = true; generation++;
    clear(); status = 'disposed';
  };
  return Object.freeze({ start, dispatchAction, dispose,
    get status() { return status; }, get session() { return session; } });
}
