// OAuth2 PKCE (S256) + nonce browser SSO client & host portal bridge.
// Enforces credentials: 'omit' on token exchange and strict same-origin postMessage checks.

export interface SSOClientConfig {
  oauthAuthorizePath: string;
  oauthTokenPath: string;
  oauthClientId: string;
  oauthClientNamespace?: string;
  oauthScopes: string[];
}

interface PKCETx {
  verifier: string;
  state: string;
  nonce: string;
  redirectUri: string;
  embedded: boolean;
  returnTo: string;
}

const TOKEN_KEY = 'xijian.oauth.accessToken';
const TX_KEY = 'xijian.oauth.pkceTx';

function detectEmbedded(tx?: PKCETx | null): boolean {
  if (typeof window === 'undefined') return false;
  return (
    Boolean(tx?.embedded) ||
    new URLSearchParams(window.location.search).get('embedded') === '1' ||
    window.self !== window.top
  );
}

function b64url(bytes: Uint8Array): string {
  let bin = '';
  bytes.forEach((b) => {
    bin += String.fromCharCode(b);
  });
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function rand(len = 32): string {
  const buf = new Uint8Array(len);
  crypto.getRandomValues(buf);
  return b64url(buf);
}

async function s256(text: string): Promise<string> {
  const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text));
  return b64url(new Uint8Array(hash));
}

function readSession(key: string): string {
  try {
    return window.sessionStorage.getItem(key) || '';
  } catch {
    return '';
  }
}

function writeSession(key: string, value: string): void {
  try {
    if (value) window.sessionStorage.setItem(key, value);
    else window.sessionStorage.removeItem(key);
  } catch {
    // Degrade silently in restricted privacy storage modes.
  }
}

export async function startAuthorize(caps: SSOClientConfig, prompt = 'none'): Promise<void> {
  const verifier = rand(48);
  const challenge = await s256(verifier);
  const state = rand(24);
  const nonce = rand(24);
  const redirectUri = `${window.location.origin}${window.location.pathname}`;
  const embedded = detectEmbedded();
  const tx: PKCETx = {
    verifier,
    state,
    nonce,
    redirectUri,
    embedded,
    returnTo: window.location.pathname,
  };
  writeSession(TX_KEY, JSON.stringify(tx));

  const url = new URL(caps.oauthAuthorizePath, window.location.origin);
  url.searchParams.set('response_type', 'code');
  url.searchParams.set('client_id', caps.oauthClientId);
  if (caps.oauthClientNamespace) {
    url.searchParams.set('client_namespace', caps.oauthClientNamespace);
  }
  url.searchParams.set('redirect_uri', redirectUri);
  url.searchParams.set('scope', caps.oauthScopes.join(' '));
  url.searchParams.set('code_challenge', challenge);
  url.searchParams.set('code_challenge_method', 'S256');
  url.searchParams.set('state', state);
  url.searchParams.set('nonce', nonce);
  if (prompt) url.searchParams.set('prompt', prompt);
  window.location.replace(url.toString());
}

export async function exchangeCallback(
  caps: SSOClientConfig,
  verifyIdTokenNonce: (idToken: string, expectedNonce: string) => boolean,
): Promise<string> {
  const url = new URL(window.location.href);
  const code = url.searchParams.get('code');
  const state = url.searchParams.get('state');
  const err = url.searchParams.get('error');
  if (!code && !err) return '';

  // Remove sensitive callback parameters from the URL immediately.
  ['code', 'state', 'error', 'error_description'].forEach((k) => url.searchParams.delete(k));
  window.history.replaceState({}, document.title, url.toString());

  const rawTx = readSession(TX_KEY);
  writeSession(TX_KEY, '');
  const tx: PKCETx | null = rawTx ? (JSON.parse(rawTx) as PKCETx) : null;
  const isEmbedded = detectEmbedded(tx);

  if (err) {
    if (err === 'login_required' || err === 'interaction_required') {
      if (isEmbedded && window.parent !== window) {
        window.parent.postMessage(
          { type: 'magicplatform:auth-required', returnTo: tx?.returnTo || window.location.pathname },
          window.location.origin,
        );
        return '';
      }
      await startAuthorize(caps, '');
      return '';
    }
    throw new Error(`OAuth authorize error: ${err}`);
  }

  if (!tx || !state || tx.state !== state) {
    throw new Error('OAuth state mismatch');
  }

  const body = new URLSearchParams({
    grant_type: 'authorization_code',
    client_id: caps.oauthClientId,
    code: code || '',
    redirect_uri: tx.redirectUri,
    code_verifier: tx.verifier,
  });
  if (caps.oauthClientNamespace) {
    body.set('client_namespace', caps.oauthClientNamespace);
  }

  // Must omit cookies so Bearer/OAuth endpoints never trigger cookie rejection.
  const resp = await fetch(caps.oauthTokenPath, {
    method: 'POST',
    credentials: 'omit',
    cache: 'no-store',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body,
  });
  if (!resp.ok) throw new Error(`Token exchange failed: HTTP ${resp.status}`);
  const payload = (await resp.json()) as { access_token?: string; id_token?: string };
  if (payload.id_token && !verifyIdTokenNonce(payload.id_token, tx.nonce)) {
    throw new Error('ID token nonce mismatch');
  }
  const token = payload.access_token || '';
  writeSession(TOKEN_KEY, token);
  return token;
}

export function notifyHostReady(appKey: string): void {
  if (typeof window === 'undefined') return;
  if (window.parent !== window) {
    window.parent.postMessage({ type: 'magicplatform:ready', appKey }, window.location.origin);
  }
}

export function listenHostMessages(onContext: (data: Record<string, unknown>) => void): () => void {
  if (typeof window === 'undefined') return () => {};
  const handler = (event: MessageEvent) => {
    if (event.origin !== window.location.origin) return;
    if (!event.data || typeof event.data !== 'object') return;
    const data = event.data as Record<string, unknown>;
    if (typeof data.type !== 'string' || !data.type.startsWith('magicplatform:')) return;
    if (data.type === 'magicplatform:context') {
      onContext(data);
    }
  };
  window.addEventListener('message', handler);
  return () => window.removeEventListener('message', handler);
}
