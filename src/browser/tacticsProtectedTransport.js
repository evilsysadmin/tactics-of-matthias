import { TacticsApiError } from './tacticsRunApi.js';

export const TACTICS_STAGING_ORIGIN = 'https://staging.tactics.shadowops.dpdns.org';
const IDENTITY = 'https://id-staging.shadowops.dpdns.org';
export const TACTICS_LOGIN = IDENTITY + '/login?app=tactics';
const SESSION = '/api/tactics/session';
const RUNS = '/api/tactics/runs';
// An explicit default campaign slot, not a credential. The server hashes
// (verified owner, slot) to derive a unique ID. Same account, any browser,
// same campaign. Changing this slot would intentionally create another run.
const DEFAULT_SLOT = '6172636869766f2d73656c6c61646f31';
const SUBJECT = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
const RUN_ID = /^run-[0-9a-f]{64}$/;
const MEMBER = /^[A-Za-z0-9_-]{1,128}$/;
const MAX_RESPONSE = 1024 * 1024;

async function json(response, limit) {
  if (!response?.ok) throw new TacticsApiError('http', response?.status ?? null);
  if (!response.headers.get('content-type')?.toLowerCase().startsWith('application/json')
    || Number(response.headers.get('content-length')) > limit || !response.body) {
    throw new TacticsApiError('invalid-response');
  }
  const reader = response.body.getReader();
  const decoder = new TextDecoder('utf-8', { fatal: true });
  let size = 0, text = '';
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      size += value.byteLength;
      if (size > limit) { await reader.cancel(); throw Error(); }
      text += decoder.decode(value, { stream: true });
    }
    text += decoder.decode();
    return JSON.parse(text);
  } catch {
    throw new TacticsApiError('invalid-response');
  } finally { reader.releaseLock(); }
}

function session(value, now) {
  if (value?.identity !== 'tactics' || typeof value.subject !== 'string'
    || !SUBJECT.test(value.subject) || !Number.isSafeInteger(value.expires_at)
    || value.expires_at <= now || value.expires_at > now + 125) {
    throw new TacticsApiError('invalid-session');
  }
  return value.subject;
}

async function expectedRun(subject, crypto) {
  const digest = new Uint8Array(await crypto.subtle.digest('SHA-256',
    new TextEncoder().encode('shadowops:tactics:campaign-v1\0' + subject + '\0' + DEFAULT_SLOT)));
  return 'run-' + Array.from(digest, n => n.toString(16).padStart(2, '0')).join('');
}

function checkedWorld(value, id, version = null) {
  if (value?.source !== 'remote' || value.runId !== id
    || !['active', 'completed', 'defeated'].includes(value.runStatus)
    || !Number.isSafeInteger(value.worldVersion) || value.worldVersion < 0
    || (version !== null && value.worldVersion !== version))
    throw new TacticsApiError('invalid-world');
  return value;
}

function checkedAction(action) {
  if (!MEMBER.test(action?.memberId || '')) throw new TacticsApiError('invalid-action');
  if (action.kind === 'wait') return { kind: 'wait', memberId: action.memberId };
  if (action.kind === 'move' && Number.isSafeInteger(action.x) && action.x >= 0
    && Number.isSafeInteger(action.y) && action.y >= 0 && action.x < 256 && action.y < 256)
    return { kind: 'move', memberId: action.memberId, x: action.x, y: action.y };
  if (action.kind === 'attack' && MEMBER.test(action.enemyId || ''))
    return { kind: 'attack', memberId: action.memberId, enemyId: action.enemyId };
  throw new TacticsApiError('invalid-action');
}

// Browser only talks to its exact protected staging origin and the central
// Identity token exchange. The signed token lives only inside renew(), is
// immediately exchanged for the edge's HttpOnly cookie, and is never stored
// or sent as an Authorization header from browser JS.
export function createTacticsProtectedTransport({
  origin, fetchImpl = globalThis.fetch, crypto = globalThis.crypto,
  now = () => Math.floor(Date.now() / 1000),
} = {}) {
  if (origin !== TACTICS_STAGING_ORIGIN || typeof fetchImpl !== 'function'
    || !crypto?.subtle?.digest || typeof now !== 'function') throw new TypeError('Unapproved Tactics browser origin');
  let active = null;
  const request = async (url, method, body, signal, limit = MAX_RESPONSE) => {
    const central = url === IDENTITY + '/api/identity/token';
    if (!central && !url.startsWith(origin + '/')) throw new TacticsApiError('invalid-origin');
    let response;
    const timeout = AbortSignal.timeout(12000);
    try {
      response = await fetchImpl(url, {
        method, signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
        cache: 'no-store', credentials: central ? 'include' : 'same-origin',
        redirect: 'error', referrerPolicy: 'no-referrer',
        headers: { Accept: 'application/json', ...(body ? { 'Content-Type': 'application/json' } : {}) },
        ...(body ? { body: JSON.stringify(body) } : {}),
      });
    } catch { throw new TacticsApiError('network'); }
    return json(response, limit);
  };
  const cookieSession = async signal => session(await request(origin + SESSION, 'GET', null, signal, 4096), now());
  const renew = async signal => {
    const issued = await request(IDENTITY + '/api/identity/token', 'POST', {}, signal, 16384);
    if (typeof issued?.token !== 'string' || issued.token.length > 8192
      || !/^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$/.test(issued.token))
      throw new TacticsApiError('invalid-token', 401);
    const exchanged = session(await request(origin + SESSION, 'POST', { token: issued.token }, signal, 4096), now());
    const verified = await cookieSession(signal);
    if (exchanged !== verified) throw new TacticsApiError('identity-changed', 401);
    return verified;
  };
  const obtain = async signal => {
    try { return await cookieSession(signal); }
    catch (error) { if (error.status !== 401) throw error; return renew(signal); }
  };
  const protectedRequest = async (path, body, subject, signal) => {
    try { return await request(origin + path, 'POST', body, signal); }
    catch (error) {
      // Only a definitive 401 can trigger one retry. The registered API
      // denies unauthorized requests before any writes. Network/503/409
      // can be ambiguous and MUST stop commands until re-bootstrap.
      if (error.status !== 401) throw error;
      if (await renew(signal) !== subject) throw new TacticsApiError('identity-changed', 401);
      return request(origin + path, 'POST', body, signal);
    }
  };
  return Object.freeze({
    async loadAuthorizedWorld({ signal } = {}) {
      active = null;
      const subject = await obtain(signal);
      const id = await expectedRun(subject, crypto);
      const value = await protectedRequest(RUNS, { requestId: DEFAULT_SLOT }, subject, signal);
      const world = checkedWorld(value, id);
      if (signal?.aborted) throw new TacticsApiError('aborted');
      active = Object.freeze({ subject, id });
      return world;
    },
    async commitTransition({ previous, action, signal } = {}) {
      const bound = active;
      if (!bound || previous?.runId !== bound.id || !RUN_ID.test(previous.runId)
        || previous.runStatus !== 'active' || !Number.isSafeInteger(previous.worldVersion)
        || previous.worldVersion < 0) throw new TacticsApiError('invalid-run');
      const value = await protectedRequest(RUNS + '/' + bound.id + '/actions', {
        expectedWorldVersion: previous.worldVersion, action: checkedAction(action),
      }, bound.subject, signal);
      if (signal?.aborted || active !== bound) throw new TacticsApiError('aborted');
      return checkedWorld(value, bound.id, previous.worldVersion + 1);
    },
  });
}
