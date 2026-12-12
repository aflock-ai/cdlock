// Input guards for the /cl/e beacon and the page-load capture (capture.js).
// Ported from judge subtrees/rookery/site/functions/_lib/beacon.ts. cdlock.dev's
// page script (public/measure.js) sends only pv, eng and click: it has no
// search box to report and it never reads copied text.

// Largest beacon body read. The real client sends well under 1 KiB.
export const BEACON_MAX_BYTES = 4096;

// Free-text column caps (user agent, referer, path).
export const UA_MAX = 512;
export const URLISH_MAX = 256;

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

// Accept exactly the request's own Origin, or with no Origin a browser-declared
// same-origin request, so a cross-site page cannot write through a visitor.
export function beaconFromAllowedOrigin(req) {
  const own = new URL(req.url).origin;
  const origin = req.headers.get('origin');
  if (origin !== null) return origin === own;
  return req.headers.get('sec-fetch-site') === 'same-origin';
}

// At most `max` bytes of the body as UTF-8, or null when it is larger. The
// stream is cancelled at the first byte past the cap.
export async function readBoundedBody(req, max) {
  const declared = req.headers.get('content-length');
  if (declared !== null && Number(declared) > max) return null;
  if (!req.body) return '';
  const reader = req.body.getReader();
  const chunks = [];
  let total = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    total += value.byteLength;
    if (total > max) {
      await reader.cancel().catch(() => {});
      return null;
    }
    chunks.push(value);
  }
  const buf = new Uint8Array(total);
  let off = 0;
  for (const c of chunks) { buf.set(c, off); off += c.byteLength; }
  return new TextDecoder().decode(buf);
}

// A cl_vid / cl_sid value as minted by crypto.randomUUID(), else ''.
export function boundedId(v) {
  const s = String(v ?? '').toLowerCase();
  return UUID.test(s) ? s : '';
}

export function boundedText(v, max) {
  if (v === null || v === undefined) return '';
  return String(v).slice(0, max);
}

// The event kinds public/measure.js sends.
export const BEACON_TYPES = new Set(['pv', 'eng', 'click']);

// A viewport side larger than this is not a screen.
export const VIEWPORT_MAX = 16384;

// A string with control characters dropped, then cut to `max`. Not a string: ''.
export function cleanText(v, max) {
  if (typeof v !== 'string') return '';
  return [...v].filter((ch) => { const c = ch.codePointAt(0) ?? 0; return c > 0x1f && c !== 0x7f && (c < 0x80 || c > 0x9f); })
    .join('').slice(0, max);
}

function clampInt(v, max) {
  const n = Number(v);
  return Number.isFinite(n) ? Math.max(0, Math.min(Math.round(n), max)) : 0;
}

// The fields /cl/e stores, from a closed list, or null when the body is not an
// event the page sends. `query` holds a clicked link's href for type=click.
export function beaconEvent(ev) {
  if (!ev || typeof ev !== 'object' || Array.isArray(ev)) return null;
  if (typeof ev.t !== 'string' || !BEACON_TYPES.has(ev.t)) return null;
  const type = ev.t;
  return {
    type,
    path: cleanText(ev.p, URLISH_MAX),
    query: type === 'click' ? cleanText(ev.d, 200) : '',
    referer: cleanText(ev.r, URLISH_MAX),
    dwell_ms: clampInt(ev.ms, 86400000),
    scroll: clampInt(ev.sd, 100),
    vw: clampInt(ev.vw, VIEWPORT_MAX),
    vh: clampInt(ev.vh, VIEWPORT_MAX),
  };
}

// First-party tracking cookie. Page script never reads cl_vid/cl_sid.
export function trackingCookie(name, value, maxAge) {
  return `${name}=${value}; Path=/; Max-Age=${maxAge}; SameSite=Lax; Secure; HttpOnly`;
}

// cilock.dev marks staff traffic by visits to /dash. cdlock.dev has no /dash,
// so nothing matches; the predicate is kept so the shared retention SQL in
// store.js is unchanged.
export const INTERNAL_PATH_SQL = `(path = '/dash' OR path LIKE '/dash/%')`;
