import { createTacticsGameHost } from './tacticsGameHost.js';
import { createServerTacticsGameHost } from './tacticsServerHost.js';

const PARTY_NAMES = Object.freeze({ matthias: 'Matthias', rook: 'Hildegard', bishop: 'Aziz', knight: 'Faust' });

// The UI is intentionally provider-neutral. No hardcoded login, test world,
// injected public credentials, or magical "play offline" fallback.
export function mountTacticsAppShell({
  root, loadAuthorizedWorld, ports, commitTransition,
  serverAuthoritative = false, loginURL = null,
  hostFactory = serverAuthoritative ? createServerTacticsGameHost : createTacticsGameHost,
} = {}) {
  const doc = root?.ownerDocument;
  if (!doc || typeof doc.createElement !== 'function'
    || typeof root.replaceChildren !== 'function') {
    throw new TypeError('Tactics app needs a browser root element');
  }

  const node = (tag, className, content = '') => {
    const element = doc.createElement(tag);
    element.className = className;
    element.textContent = content;
    return element;
  };

  const layout = node('main', 'tactics-app');
  const header = node('header', 'tactics-app__header');
  const brand = node('span', 'tactics-app__eyebrow', 'SHADOWOPS · TACTICS');
  const heading = node('h1', 'tactics-app__title', 'Tactics of Matthias');
  const subtitle = node('p', 'tactics-app__subtitle',
    'Combate táctico isométrico. Mundo y partidas verificados por el servidor.');
  header.append(brand, heading, subtitle);

  const stage = node('section', 'tactics-app__stage');
  stage.setAttribute('aria-label', 'Tablero táctico');
  const statusPanel = node('div', 'tactics-app__status');
  statusPanel.setAttribute('role', 'status');
  statusPanel.setAttribute('aria-live', 'polite');
  const statusTitle = node('h2', 'tactics-app__status-title');
  const statusDescription = node('p', 'tactics-app__status-description');
  const retry = node('button', 'tactics-app__retry', 'Reintentar conexión');
  retry.type = 'button';
  retry.hidden = true;
  const roster = node('div', 'tactics-app__roster');
  roster.setAttribute('aria-label', 'Compañía');
  roster.hidden = true;
  const wait = node('button', 'tactics-app__wait', 'Pasar turno');
  wait.type = 'button';
  wait.hidden = true;
  const login = node('a', 'tactics-app__login', 'Entrar con ShadowOps ID');
  login.hidden = true;
  if (loginURL === 'https://id-staging.shadowops.dpdns.org/login?app=tactics')
    login.setAttribute('href', loginURL);
  statusPanel.append(statusTitle, statusDescription, roster, wait, retry, login);
  layout.append(header, stage, statusPanel);
  root.replaceChildren(layout);

  let disposed = false;
  let host = null;
  let state = 'idle';
  let startInFlight = null;

  const status = ({ kind, error = null, runStatus = null, session = null }) => {
    if (disposed) return;
    state = kind;
    layout.dataset.state = kind;
    retry.hidden = kind !== 'error';
    retry.disabled = kind !== 'error';
    login.hidden = !(kind === 'error' && [401, 403].includes(error?.status)
      && loginURL === 'https://id-staging.shadowops.dpdns.org/login?app=tactics');
    if (serverAuthoritative) {
      roster.hidden = !session?.party?.length;
      roster.replaceChildren(...(session?.party || []).map(member => {
        const name = Object.hasOwn(PARTY_NAMES, member.id) ? PARTY_NAMES[member.id] : member.id;
        const card = node('span', 'tactics-app__member',
          name + ' · ' + member.hp + '/' + member.maxHp + ' PV');
        card.dataset.active = String(session.frame?.selectedMemberId === member.id);
        card.dataset.fallen = String(member.hp === 0);
        return card;
      }));
      wait.hidden = !session?.actions?.some(action => action.kind === 'wait');
      wait.disabled = kind !== 'ready';
    }
    if (kind === 'idle') {
      statusTitle.textContent = 'Sala táctica lista para conectar';
      statusDescription.textContent = 'La partida se abrirá tras validar tu sesión.';
    } else if (kind === 'loading') {
      statusTitle.textContent = 'Preparando expedición…';
      statusDescription.textContent = 'Verificando identidad, mundo y partida.';
    } else if (kind === 'ready') {
      statusTitle.textContent = 'Tablero preparado';
      statusDescription.textContent = 'Las jugadas se validan y confirman en el servidor.';
    } else if (kind === 'submitting') {
      statusTitle.textContent = 'Confirmando jugada…';
      statusDescription.textContent = 'Esperando el resultado del servidor.';
    } else if (kind === 'finished') {
      statusTitle.textContent = runStatus === 'defeated'
        ? 'La compañía ha caído'
        : 'Expedición completada';
      statusDescription.textContent =
        'Resultado confirmado por el servidor. Esta expedición es de solo lectura.';
    } else if (kind === 'unavailable') {
      statusTitle.textContent = 'Servidor de Tactics pendiente';
      statusDescription.textContent =
        'El juego independiente aún no tiene integración autorizada. El modo actual sigue en Chronicles.';
    } else {
      statusTitle.textContent = session ? 'No se pudo confirmar la jugada' : 'No se pudo abrir la expedición';
      // Never echo a server stack, token, URL or untrusted exception text.
      statusDescription.textContent = [401, 403].includes(error?.status)
        ? 'Tu sesión no está autorizada. Accede de nuevo a ShadowOps.'
        : session ? 'Vuelve a conectar para recuperar el último checkpoint confirmado.'
          : 'No hay ningún mundo de sustitución. Comprueba la conexión y vuelve a intentarlo.';
    }
  };

  const available = typeof loadAuthorizedWorld === 'function'
    && typeof commitTransition === 'function'
    && (serverAuthoritative || (typeof ports?.hydrateState === 'function'
      && typeof ports?.projectScene === 'function'
      && Boolean(ports?.actionPorts)));

  if (available) {
    try {
      host = hostFactory({
        element: stage, loadAuthorizedWorld, ports, commitTransition,
        onStatus: status,
      });
    } catch {
      host = null;
    }
  }

  const start = () => {
    if (disposed) return Promise.reject(new Error('Tactics app is disposed'));
    if (!host) {
      status({ kind: 'unavailable' });
      return Promise.resolve(false);
    }
    // Retrying while a previous bootstrap is still verifying identity can
    // otherwise make the host abort its own authorized request. Reuse that
    // exact attempt; a later deliberate retry begins only after it settles.
    if (startInFlight) return startInFlight;
    const attempt = Promise.resolve().then(() => host.start());
    startInFlight = attempt;
    attempt.then(
      () => { if (startInFlight === attempt) startInFlight = null; },
      () => { if (startInFlight === attempt) startInFlight = null; },
    );
    return attempt;
  };
  const retryClick = () => {
    void start().catch(error => status({ kind: 'error', error }));
  };
  const waitClick = () => {
    if (!wait.disabled && !wait.hidden) void host?.dispatchAction({ kind: 'wait' });
  };
  retry.addEventListener('click', retryClick);
  wait.addEventListener('click', waitClick);
  status({ kind: host ? 'idle' : 'unavailable' });

  const dispose = () => {
    if (disposed) return;
    disposed = true;
    host?.dispose();
    retry.removeEventListener('click', retryClick);
    wait.removeEventListener('click', waitClick);
    if (root.firstChild === layout) root.replaceChildren();
    state = 'disposed';
  };
  return Object.freeze({
    start, dispose,
    get state() { return state; },
    get element() { return layout; },
  });
}
