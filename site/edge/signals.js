// Edge signals for the page-load capture and the /cl/e beacon (capture.js).
// Ported from judge subtrees/rookery/site/functions/_lib/signals.ts (cilock.dev),
// with the property changed to cdlock.dev. Everything here comes from request
// headers and the request.cf fields Cloudflare gives on every plan.
import { decide, requestChoice, sellsOrShares } from './consent.generated.js';

export function readCookie(header, name) {
  if (!header) return undefined;
  return header.split('; ').find((c) => c.startsWith(`${name}=`))?.split('=')[1];
}

// The consent rule every TestifySec property applies (consent.generated.js), on
// the country Cloudflare observed for this request: in the opt-in region (or
// with no country) only a stored ts_measurement=granted; elsewhere measurement
// is on unless the visitor declined, or is a US visitor sending Global Privacy
// Control (cdlock.dev loads the Google Ads tag, so it sells or shares).
export function mayMeasure(req) {
  const choice = requestChoice(req.headers.get('cookie'), req.url);
  const country = req.cf?.country;
  return decide({ country, choice, gpc: req.headers.get('sec-gpc') === '1', sellsOrShares: sellsOrShares('cdlock.dev') }).measure;
}

const DATACENTER = ['amazon','aws','google cloud','googleusercontent','microsoft','azure','digitalocean','ovh','hetzner','linode','vultr','oracle','fastly','akamai','scaleway','leaseweb','contabo','choopa','alibaba','tencent','m247','datacamp','hostroyale'];
const MOBILE = ['wireless','mobile','cellular','t-mobile','verizon wireless','at&t mobility','vodafone','orange','telefonica','jio','airtel','sprint'];
const RESIDENTIAL = ['comcast','cox','charter','spectrum','verizon','at&t','centurylink','lumen','frontier','cablevision','optimum','mediacom','windstream','telmex','uninet','metronet','bell','rogers','telus','sky broadband','virgin media','deutsche telekom','broadband','comunicaciones','telecom','telecomunica'];

function inCgnat(ip) {
  const m = ip.split('.');
  if (m.length !== 4) return false;
  const a = +m[0], b = +m[1];
  return a === 100 && b >= 64 && b <= 127; // 100.64.0.0/10
}

// Network class from the AS organization. 'unknown' rather than a guess.
export function classifyNetwork(cf, ip) {
  const org = (cf.asOrganization || '').toLowerCase();
  if (ip && inCgnat(ip)) return 'cgnat';
  if (org.includes('private relay')) return 'apple_relay';
  if (org.includes(' tor ') || org.includes('tor exit')) return 'tor';
  if (DATACENTER.some((k) => org.includes(k))) return 'datacenter';
  if (cf.botManagement?.corporateProxy === true) return 'corporate';
  if (MOBILE.some((k) => org.includes(k))) return 'mobile';
  if (RESIDENTIAL.some((k) => org.includes(k))) return 'residential';
  return 'unknown';
}

const BOT_UA = /(bot|crawl|spider|slurp|bingpreview|facebookexternalhit|headlesschrome|phantomjs|python-requests|python\/|curl\/|wget|go-http|java\/|okhttp|axios|node-fetch|libwww|scrapy)/i;

// human | verified_crawler | crawler | suspected_bot.
export function classifyBot(cf, ua, hasClientHints, networkClass) {
  if (cf.botManagement?.verifiedBot) return 'verified_crawler';
  if (ua && BOT_UA.test(ua)) return 'crawler';
  if (typeof cf.botManagement?.score === 'number' && cf.botManagement.score < 30) return 'suspected_bot';
  if (networkClass === 'datacenter' && !hasClientHints) return 'suspected_bot';
  return 'human';
}

// A TLS fingerprint from the all-plans cf.tls* fields (sorted extension hash).
// A cohort and bot signal, not a person identifier.
export function tlsFp(cf) {
  const v = (cf.tlsVersion || '?').replace('TLSv', 't');
  const proto = cf.httpProtocol || '?';
  const ciph = (cf.tlsClientCiphersSha1 || '').slice(0, 12);
  const ext = (cf.tlsClientExtensionsSha1Le || '').slice(0, 12);
  return `${v}_${proto}_${ciph}_${ext}`;
}
