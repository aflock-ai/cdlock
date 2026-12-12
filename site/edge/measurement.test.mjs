// Tests for cdlock.dev measurement (worker.js, edge/*, public/measure.js).
// Run: node --test site/edge/measurement.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import worker from '../worker.js';
import { STORE_SCHEMA } from './store.js';

const SITE = dirname(dirname(fileURLToPath(import.meta.url)));
const ROOT = dirname(SITE);
const read = (p) => readFileSync(join(SITE, p), 'utf8');

// A stand-in for the static assets binding: the page files with text/html.
const ASSETS = {
  async fetch(req) {
    const path = new URL(req.url).pathname;
    const file = { '/': 'index.html', '/pricing': 'pricing.html', '/start': 'start.html' }[path] || path.slice(1);
    let body;
    try { body = readFileSync(join(SITE, 'public', file)); } catch { return new Response('not found', { status: 404 }); }
    const type = file.endsWith('.html') ? 'text/html; charset=utf-8' : file.endsWith('.js') ? 'text/javascript' : 'application/octet-stream';
    return new Response(body, { headers: { 'content-type': type, etag: '"x"' } });
  },
};

// A stand-in for D1 that records statements.
function fakeDB() {
  const runs = [];
  const db = {
    runs,
    prepare(sql) {
      return {
        bind(...args) {
          return {
            async run() { runs.push({ sql, args }); return { meta: { changes: 0 } }; },
            async first() { runs.push({ sql, args }); return /beacon_rate/.test(sql) ? { n: 1 } : { m: null, next_at: null }; },
          };
        },
      };
    },
    async batch(s) { return s; },
  };
  return db;
}

function ctx() {
  const waits = [];
  return { waits, waitUntil: (p) => waits.push(p) };
}

function request(path, { country, cookie, method = 'GET', body, headers = {} } = {}) {
  const req = new Request(`https://cdlock.dev${path}`, { method, body, headers: { ...headers, ...(cookie ? { cookie } : {}) } });
  Object.defineProperty(req, 'cf', { value: country ? { country } : {} });
  return req;
}

test('copied files match the pinned sha256 list', () => {
  const lines = read('edge/measurement.sha256').split('\n').filter((l) => l && !l.startsWith('#'));
  assert.ok(lines.length >= 6);
  for (const line of lines) {
    const [sum, path] = line.split(/\s+/);
    const got = createHash('sha256').update(readFileSync(join(ROOT, path))).digest('hex');
    assert.equal(got, sum, `${path} differs from its pinned copy; re-copy it from judge (site/README.md)`);
  }
});

test('the CSP allows the banner style runtime.mjs injects, by its hash', async () => {
  const m = /style\.textContent='([^']*)'/.exec(read('public/marketing/runtime.mjs'));
  assert.ok(m, 'runtime.mjs no longer sets style.textContent as one literal');
  const hash = createHash('sha256').update(m[1]).digest('base64');
  const res = await worker.fetch(request('/', { country: 'US' }), { ASSETS }, ctx());
  const csp = res.headers.get('content-security-policy');
  const style = csp.split(';').find((d) => d.trim().startsWith('style-src'));
  assert.ok(style.includes(`'sha256-${hash}'`), `style-src lacks 'sha256-${hash}'`);
  assert.ok(!csp.includes("'unsafe-inline'"));
  assert.ok(!csp.includes("'unsafe-eval'"));
});

test('each page loads measure.js before the runtime, in <head>', () => {
  for (const page of ['index.html', 'pricing.html', 'start.html']) {
    const head = read(`public/${page}`).split('</head>')[0];
    const a = head.indexOf('<script src="/measure.js"></script>');
    const b = head.indexOf('<script type="module" src="/marketing/runtime.mjs"></script>');
    assert.ok(a > 0 && b > a, page);
  }
});

test('measure.js never reads page text, form values or files', () => {
  const src = read('public/measure.js').replace(/^\s*\/\/.*$/gm, '');
  for (const word of ['textarea', '.value', 'innerText', 'textContent', 'getSelection', 'FileReader', 'try-text', 'try-upload', 'clipboard']) {
    assert.ok(!src.includes(word), `measure.js mentions ${word}`);
  }
});

test('an opt-in country gets the meta, no ids, and an uncached page', async () => {
  const res = await worker.fetch(request('/', { country: 'DE' }), { ASSETS, DB: fakeDB() }, ctx());
  const html = await res.text();
  assert.match(html, /<head><meta name="ts-country" content="DE">/);
  assert.equal(res.headers.get('set-cookie'), null);
  assert.equal(res.headers.get('cache-control'), 'private, no-store');
  assert.equal(res.headers.get('etag'), null);
});

test('an opt-in country with stale ids has them expired', async () => {
  const res = await worker.fetch(request('/pricing', { country: 'FR', cookie: 'cl_vid=00000000-0000-4000-8000-000000000000' }), { ASSETS }, ctx());
  assert.match(res.headers.get('set-cookie'), /cl_vid=; Path=\/; Max-Age=0/);
});

test('a US page load sets cl_vid and cl_sid and records the visit', async () => {
  const db = fakeDB(), c = ctx();
  const res = await worker.fetch(request('/start', { country: 'US' }), { ASSETS, DB: db }, c);
  await Promise.all(c.waits);
  assert.match(await res.text(), /<meta name="ts-country" content="US">/);
  const cookies = res.headers.get('set-cookie');
  assert.match(cookies, /cl_vid=[0-9a-f-]{36}; Path=\/; Max-Age=63072000; SameSite=Lax; Secure; HttpOnly/);
  assert.match(cookies, /cl_sid=/);
  assert.ok(db.runs.some((r) => r.sql.includes('INSERT INTO visits')));
});

test('no country is the opt-in case', async () => {
  const res = await worker.fetch(request('/'), { ASSETS }, ctx());
  assert.match(await res.text(), /<meta name="ts-country" content="">/);
  assert.equal(res.headers.get('set-cookie'), null);
});

test('a page works with no D1 and no salespot binding', async () => {
  const res = await worker.fetch(request('/', { country: 'US' }), { ASSETS }, ctx());
  assert.equal(res.status, 200);
});

test('markdown and other assets are not rewritten', async () => {
  const res = await worker.fetch(request('/measure.js', { country: 'US' }), { ASSETS }, ctx());
  assert.equal(res.headers.get('set-cookie'), null);
  assert.equal(res.headers.get('cache-control'), null);
});

test('/cl/e answers 204 and stores only a closed event', async () => {
  const beacon = (body, opts = {}) => request('/cl/e', { method: 'POST', body, country: 'US', headers: { origin: 'https://cdlock.dev' }, ...opts });
  const db = fakeDB(), c = ctx();
  let res = await worker.fetch(beacon(JSON.stringify({ t: 'pv', p: '/', r: '', ms: 1, sd: 2, vw: 3, vh: 4 })), { ASSETS, DB: db }, c);
  await Promise.all(c.waits);
  assert.equal(res.status, 204);
  assert.ok(db.runs.some((r) => r.sql.includes('INSERT INTO events')));
  for (const [body, opts, env] of [
    [JSON.stringify({ t: 'copy', d: 'secret' }), {}, { DB: fakeDB() }],
    ['not json', {}, { DB: fakeDB() }],
    [JSON.stringify({ t: 'pv' }), { country: 'DE' }, { DB: fakeDB() }],
    [JSON.stringify({ t: 'pv' }), { headers: { origin: 'https://evil.example' } }, { DB: fakeDB() }],
    [JSON.stringify({ t: 'pv' }), {}, {}],
    ['x'.repeat(5000), {}, { DB: fakeDB() }],
  ]) {
    const e = { ASSETS, ...env };
    res = await worker.fetch(beacon(body, opts), e, ctx());
    assert.equal(res.status, 204);
    assert.ok(!(e.DB?.runs || []).some((r) => r.sql.includes('INSERT INTO events')), body.slice(0, 40));
  }
  res = await worker.fetch(request('/cl/e'), { ASSETS }, ctx());
  assert.equal(res.status, 204);
});

const event = () => JSON.stringify({
  schema: 'testifysec.webjourney.v1', event_id: crypto.randomUUID(), journey_id: crypto.randomUUID(),
  property: 'cdlock.dev', type: 'page_view', journey: 'unassigned', product: 'cdlock', path: '/',
  occurred_at: new Date().toISOString(), consent_version: 1,
});
const journey = (opts = {}) => request('/api/journey', { method: 'POST', body: event(), country: 'US',
  headers: { 'content-type': 'application/json', origin: 'https://cdlock.dev', 'sec-fetch-site': 'same-origin', 'cf-connecting-ip': '192.0.2.1' }, ...opts });

test('/api/journey relays through the SALESPOT binding without a signature', async () => {
  let seen;
  const SALESPOT = {
    async fetch(target, init) {
      seen = { target, init };
      const body = JSON.parse(init.body);
      return Response.json({ accepted: true, event_id: body.event_id, evidence: 'browser_observation' }, { status: 202 });
    },
  };
  const res = await worker.fetch(journey(), { ASSETS, SALESPOT }, ctx());
  assert.equal(res.status, 202);
  assert.equal(seen.target, 'https://salespot.testifysec.com/ingest/web/journey');
  assert.equal(seen.init.headers['X-Ingest-Signature'], undefined);
  assert.equal(JSON.parse(seen.init.body).property, 'cdlock.dev');
});

test('/api/journey: unbound is 503, salespot refusing is 502, no consent is 403, GET is 405', async () => {
  assert.equal((await worker.fetch(journey(), { ASSETS }, ctx())).status, 503);
  const refusing = { fetch: async () => new Response('no key', { status: 503 }) };
  assert.equal((await worker.fetch(journey(), { ASSETS, SALESPOT: refusing }, ctx())).status, 502);
  assert.equal((await worker.fetch(journey({ country: 'DE' }), { ASSETS, SALESPOT: refusing }, ctx())).status, 403);
  assert.equal((await worker.fetch(request('/api/journey'), { ASSETS }, ctx())).status, 405);
});

test('store.js creates the same tables schema.sql does', () => {
  const schema = read('edge/schema.sql');
  for (const stmt of STORE_SCHEMA) assert.ok(schema.includes(stmt + ';'), stmt);
});
