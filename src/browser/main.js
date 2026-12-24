import './tacticsAppShell.css';
import { mountTacticsAppShell } from './tacticsAppShell.js';
import { createTacticsProtectedTransport, TACTICS_STAGING_ORIGIN, TACTICS_LOGIN } from './tacticsProtectedTransport.js';

// Only the reviewed staging origin may start an authorized remote campaign.
// Local builds and unregistered aliases stay unavailable.
const root = document.getElementById('app');
if (!root) throw new Error('Tactics application root missing');
const app = window.location.origin === TACTICS_STAGING_ORIGIN
  ? mountTacticsAppShell({ root, serverAuthoritative: true, loginURL: TACTICS_LOGIN,
      ...createTacticsProtectedTransport({ origin: window.location.origin }) })
  : mountTacticsAppShell({ root });
window.addEventListener('pagehide', () => app.dispose(), { once: true });
void app.start();
