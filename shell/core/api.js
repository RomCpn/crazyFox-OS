// Client de l'API foxd. Mêmes URL relatives en natif (crazyfox://) et en développement (http://).

const BASE = '/api';

class ApiError extends Error {
  constructor(code, key) { super(code); this.code = code; this.key = key; }
}

async function request(method, path, body) {
  let res;
  try {
    res = await fetch(BASE + path, {
      method,
      headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError('offline', 'errors.offline');
  }
  const json = await res.json().catch(() => null);
  if (!json?.ok) throw new ApiError(json?.error?.code ?? 'internal', json?.error?.message_key ?? 'errors.internal');
  return json.data;
}

export const get = (path) => request('GET', path);
export const post = (path, body = {}) => request('POST', path, body);

let live = null;
/** Session live (clé USB) : ne change pas pendant la session, demandé une seule fois par vue. */
export const isLive = () => (live ??= get('/system/info').then((i) => !!i?.live, () => { live = null; return false; }));

// --- Événements temps réel (format SSE lu via fetch : fonctionne aussi sur crazyfox://) ---

const listeners = new Map();

/** Abonne fn aux événements du type donné ; renvoie la fonction de désabonnement. */
export function on(type, fn) {
  if (!listeners.has(type)) listeners.set(type, new Set());
  listeners.get(type).add(fn);
  return () => listeners.get(type).delete(fn);
}

const emit = (type, data) => listeners.get(type)?.forEach((fn) => fn(data));

function dispatch(block) {
  let type = 'message', data = '';
  for (const line of block.split('\n')) {
    if (line.startsWith('event: ')) type = line.slice(7);
    else if (line.startsWith('data: ')) data += line.slice(6);
  }
  if (!data) return;
  try { emit(type, JSON.parse(data)); } catch { /* événement mal formé : ignoré */ }
}

let started = false;

export async function startEvents() {
  if (started) return;
  started = true;
  // CrazyFox : foxshell relaie lui-même le flux de foxd (une connexion pour toutes les surfaces).
  if (globalThis.webkit?.messageHandlers?.foxshell) {
    globalThis.foxEvent = (type, data) => emit(type, data);
    emit('connection', true); // état initial : chargé par la page au démarrage
    return;
  }
  let delay = 1000;
  for (;;) {
    try {
      const res = await fetch(`${BASE}/events`);
      if (!res.ok || !res.body) throw new Error('events');
      delay = 1000;
      emit('connection', true);
      const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
      let buf = '';
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        buf += value;
        let i;
        while ((i = buf.indexOf('\n\n')) >= 0) {
          dispatch(buf.slice(0, i));
          buf = buf.slice(i + 2);
        }
      }
    } catch { /* foxd indisponible : on réessaie */ }
    emit('connection', false);
    await new Promise((r) => setTimeout(r, delay));
    delay = Math.min(delay * 2, 15000);
  }
}
