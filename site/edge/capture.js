// First-party measurement at the edge for cdlock.dev, ported from cilock.dev
// (judge subtrees/rookery/site/functions/_middleware.ts and cl/e.ts):
//
// capturePage runs on every full page load. When the shared consent rule
// allows it (signals.js mayMeasure) it sets the first-party cl_vid (2 years)
// and cl_sid (30 minutes) cookies and records the load: address, network
// class, bot class, TLS fingerprint, country, path, referer and user agent.
// When the rule says no, it sets nothing and expires any cl_vid/cl_sid the
// visitor still carries (they are HttpOnly, so the page cannot).
//
// handleBeacon answers POST /cl/e from public/measure.js (pv, eng, click),
// always with 204. Writes past 120 a minute from one address are dropped.
//
// Rows go to the D1 database cdlock-analytics (binding DB, schema.sql), to
// Workers Analytics Engine when an ANALYTICS binding exists, and to the log.
// Neither path reads page content: the browser checker's workflow text and
// opened files are never part of a request.
import { classifyNetwork, classifyBot, tlsFp, mayMeasure, readCookie } from './signals.js';
import { BEACON_MAX_BYTES, INTERNAL_PATH_SQL, UA_MAX, URLISH_MAX, beaconEvent, beaconFromAllowedOrigin, boundedId, readBoundedBody, boundedText, trackingCookie } from './beacon.js';
import { beaconAllowed, maybePrune } from './store.js';

export const BEACON_PATH = '/cl/e';

const waitUntil = (ctx, p) => { if (ctx && typeof ctx.waitUntil === 'function') ctx.waitUntil(p); };

// capturePage returns the Set-Cookie values for this page load and records it.
// It never throws: measurement must not break a page.
export function capturePage(req, env, ctx) {
  try {
    const cookieHeader = req.headers.get('cookie');
    if (!mayMeasure(req)) {
      return ['cl_vid', 'cl_sid'].filter((name) => readCookie(cookieHeader, name) !== undefined)
        .map((name) => trackingCookie(name, '', 0));
    }
    const cf = req.cf || {};
    let vid = boundedId(readCookie(cookieHeader, 'cl_vid'));
    const returning = !!vid;
    if (!vid) vid = crypto.randomUUID();
    let sid = boundedId(readCookie(cookieHeader, 'cl_sid'));
    const newSession = !sid;
    if (!sid) sid = crypto.randomUUID();

    const ip = req.headers.get('cf-connecting-ip') || '';
    const ua = req.headers.get('user-agent') || '';
    const networkClass = classifyNetwork(cf, ip);
    const botClass = classifyBot(cf, ua, !!req.headers.get('sec-ch-ua'), networkClass);
    const fp = tlsFp(cf);
    const visit = {
      ts: Date.now(),
      type: 'pageload',
      visitor_id: vid,
      session_id: sid,
      returning: returning ? 1 : 0,
      ip,
      asn: cf.asn ?? null,
      as_org: cf.asOrganization ?? null,
      country: cf.country ?? null,
      region: cf.regionCode ?? null,
      city: cf.city ?? null,
      network_class: networkClass,
      bot_class: botClass,
      tls_fp: fp,
      bot_score: cf.botManagement?.score ?? null,
      path: boundedText(new URL(req.url).pathname, URLISH_MAX),
      referer: boundedText(req.headers.get('referer'), URLISH_MAX) || null,
      user_agent: boundedText(ua, UA_MAX) || null,
    };
    console.log(`VISIT ${JSON.stringify(visit)}`);

    if (env.ANALYTICS) {
      env.ANALYTICS.writeDataPoint({
        blobs: ['pageload', visit.path, visit.visitor_id, visit.session_id, visit.country || '',
          visit.region || '', visit.as_org || '', networkClass, botClass, fp, visit.referer || '', visit.user_agent || ''],
        doubles: [visit.asn || 0, visit.returning, visit.bot_score ?? -1],
        indexes: [visit.path.slice(0, 96)],
      });
    }
    if (env.DB) {
      waitUntil(ctx, env.DB.prepare(
        `INSERT INTO visits (ts, visitor_id, session_id, is_returning, ip, asn, as_org, country, region, city, network_class, bot_class, tls_fp, bot_score, path, referer, user_agent)
         VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
      ).bind(visit.ts, visit.visitor_id, visit.session_id, visit.returning, visit.ip, visit.asn,
        visit.as_org, visit.country, visit.region, visit.city, networkClass, botClass, fp,
        visit.bot_score, visit.path, visit.referer, visit.user_agent)
        .run()
        .catch((e) => console.log(`VISIT_DB_ERR ${String(e)}`)));
      // Retention: page loads start the job; it runs at most once an hour.
      const prune = maybePrune(env.DB, visit.ts, INTERNAL_PATH_SQL);
      if (prune) waitUntil(ctx, prune);
    }
    const cookies = [trackingCookie('cl_vid', vid, 63072000)];
    if (newSession) cookies.push(trackingCookie('cl_sid', sid, 1800));
    return cookies;
  } catch (e) {
    console.log(`VISIT_ERR ${String(e)}`);
    return [];
  }
}

const noContent = () => new Response(null, { status: 204, headers: { 'cache-control': 'no-store' } });

export async function handleBeacon(req, env, ctx) {
  try {
    if (req.method !== 'POST') return noContent();
    // Only this site's pages may write through a visitor's browser.
    if (!beaconFromAllowedOrigin(req)) return noContent();
    // The page script only sends when allowed; this checks again.
    if (!mayMeasure(req)) return noContent();
    // Per-address write limit, counted in D1: no database, nothing written.
    if (!(await beaconAllowed(env.DB, req, Date.now()))) return noContent();
    let parsed;
    try {
      const body = await readBoundedBody(req, BEACON_MAX_BYTES);
      if (body === null) return noContent();
      parsed = JSON.parse(body);
    } catch { return noContent(); }
    const ev = beaconEvent(parsed);
    if (!ev) return noContent();

    const cf = req.cf || {};
    const cookieHeader = req.headers.get('cookie');
    const rawUa = req.headers.get('user-agent') || '';
    const ip = req.headers.get('cf-connecting-ip') || '';
    const networkClass = classifyNetwork(cf, ip);
    const botClass = classifyBot(cf, rawUa, !!req.headers.get('sec-ch-ua'), networkClass);
    const rec = {
      ...ev,
      visitor_id: boundedId(readCookie(cookieHeader, 'cl_vid')),
      session_id: boundedId(readCookie(cookieHeader, 'cl_sid')),
      country: cf.country || '',
      region: cf.regionCode || '',
      as_org: cf.asOrganization || '',
      network_class: networkClass,
      bot_class: botClass,
      tls_fp: tlsFp(cf),
      ua: boundedText(rawUa, UA_MAX),
    };
    console.log(`EVENT ${JSON.stringify(rec)}`);
    if (env.ANALYTICS) {
      env.ANALYTICS.writeDataPoint({
        blobs: [rec.type, rec.path, rec.query, rec.visitor_id, rec.session_id, rec.country,
          rec.region, rec.as_org, rec.network_class, rec.bot_class, rec.tls_fp, rec.referer, rec.ua],
        doubles: [rec.dwell_ms, rec.scroll, rec.vw, rec.vh, cf.asn || 0],
        indexes: [rec.path.slice(0, 96)],
      });
    }
    waitUntil(ctx, env.DB.prepare(
      `INSERT INTO events (ts, visitor_id, session_id, type, path, query, dwell_ms, scroll, vw, vh, country, network_class, bot_class, referer, ua)
       VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
    ).bind(Date.now(), rec.visitor_id, rec.session_id, rec.type, rec.path, rec.query, rec.dwell_ms,
      rec.scroll, rec.vw, rec.vh, rec.country, rec.network_class, rec.bot_class, rec.referer, rec.ua)
      .run()
      .catch((e) => console.log(`EVENT_DB_ERR ${String(e)}`)));
  } catch (e) {
    console.log(`EVENT_ERR ${String(e)}`);
  }
  return noContent();
}
