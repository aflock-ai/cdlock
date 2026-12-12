// cdlock.dev measurement: the Google Ads tag (Consent Mode v2) and the
// first-party beacon to /cl/e. Taken from cilock.dev's page script (judge
// subtrees/rookery/site/docusaurus.config.js) without Factors, the DocSearch
// query capture and the copied-text capture.
//
// This script decides nothing. /marketing/runtime.mjs applies the shared
// consent rule (region, stored choice, Global Privacy Control) and fires
// testify:measurement-choice once when it starts and again when the visitor
// picks. This is a plain script loaded before the runtime, so the listener
// exists before the first event. Until a grant, gtag.js is not fetched and
// nothing is sent to Google or to /cl/e.
//
// Nothing here reads the browser checker's workflow text or opened files: the
// beacon sends the page path, referrer, time on page, scroll depth, viewport
// size, and the href of a clicked link.
(function () {
  var AW_ID = 'AW-16567715897';
  window.dataLayer = window.dataLayer || [];
  window.gtag = window.gtag || function () { window.dataLayer.push(arguments); };
  var gtag = window.gtag;
  gtag('consent', 'default', {
    ad_storage: 'denied', ad_user_data: 'denied', ad_personalization: 'denied',
    analytics_storage: 'denied', functionality_storage: 'denied',
    personalization_storage: 'denied', security_storage: 'granted'
  });
  gtag('set', 'ads_data_redaction', true);
  gtag('set', 'url_passthrough', true);
  gtag('js', new Date());
  gtag('config', AW_ID, { send_page_view: false });

  function getCookie(n) { var p = ('; ' + document.cookie).split('; ' + n + '='); return p.length === 2 ? p.pop().split(';')[0] : ''; }
  function gtagUpdateGranted() {
    gtag('consent', 'update', { ad_storage: 'granted', ad_user_data: 'granted', ad_personalization: 'granted', analytics_storage: 'granted', functionality_storage: 'granted', personalization_storage: 'granted' });
  }
  function gtagPageView() {
    gtag('event', 'page_view', { page_path: location.pathname + location.search, send_to: AW_ID });
  }
  function loadGtag() {
    var s = document.createElement('script'); s.async = true; s.src = 'https://www.googletagmanager.com/gtag/js?id=' + AW_ID; document.head.appendChild(s);
  }
  function startBeacon() {
    var ep = '/cl/e', now = function () { return (window.performance && performance.now) ? performance.now() : Date.now(); };
    var path = location.pathname, t0 = now(), maxScroll = 0, sent = false;
    // Campaign first touch: cl_cid or utm_campaign from the URL, kept 90 days.
    function camp() { try { var q = new URLSearchParams(location.search); var cur = (q.get('cl_cid') || q.get('utm_campaign') || '').slice(0, 64); var ex = getCookie('cl_camp'); if (cur && !ex) { document.cookie = 'cl_camp=' + encodeURIComponent(cur) + '; Path=/; Max-Age=7776000; SameSite=Lax; Secure'; } } catch (e) {} }
    camp();
    function send(type, extra) {
      try {
        var b = { t: type, p: path, r: document.referrer || '', ms: Math.round(now() - t0), sd: maxScroll, vw: window.innerWidth, vh: window.innerHeight };
        if (extra) { for (var k in extra) b[k] = extra[k]; }
        if (navigator.sendBeacon) navigator.sendBeacon(ep, JSON.stringify(b));
      } catch (e) {}
    }
    window.addEventListener('scroll', function () {
      var h = document.body.scrollHeight || 1, d = Math.round((window.scrollY + window.innerHeight) / h * 100);
      if (d > maxScroll) maxScroll = d > 100 ? 100 : d;
    }, { passive: true });
    // Link clicks: the link's href only, never page text.
    document.addEventListener('click', function (ev) {
      try {
        var a = ev.target && ev.target.closest && ev.target.closest('a[href]');
        if (a) { var href = a.getAttribute('href') || ''; if (href && href.charAt(0) !== '#') send('click', { d: href.slice(0, 200) }); }
      } catch (e) {}
    }, true);
    document.addEventListener('visibilitychange', function () { if (document.visibilityState === 'hidden' && !sent) { sent = true; send('eng'); } });
    send('pv');
  }

  var started = false;
  function enable() {
    if (started) return;
    started = true;
    gtagUpdateGranted(); loadGtag(); gtagPageView(); startBeacon();
  }
  function forget() { document.cookie = 'cl_camp=; Path=/; Max-Age=0; SameSite=Lax; Secure'; }
  // A withdrawal after measurement started: tell Google at once. runtime.mjs
  // then replaces the page, so the beacon stops with it, and the edge expires
  // cl_vid and cl_sid on the next load (they are HttpOnly).
  function withdraw() {
    forget();
    if (!started) return;
    gtag('consent', 'update', { ad_storage: 'denied', ad_user_data: 'denied', ad_personalization: 'denied', analytics_storage: 'denied', functionality_storage: 'denied', personalization_storage: 'denied' });
  }
  window.addEventListener('testify:measurement-choice', function (ev) { if (ev.detail && ev.detail.granted) enable(); else withdraw(); });
})();
