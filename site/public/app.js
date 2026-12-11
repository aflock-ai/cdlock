// cdlock.dev: theme toggle, hero terminal typing, scroll reveals.
// Everything degrades to a complete static page: with no JS or with reduced
// motion, every line and section is visible and the gate shows one frame.
(function () {
  var root = document.documentElement;
  var reduce = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  // Theme: dark by default; a stored choice wins.
  function store(k, v) { try { if (v === undefined) return localStorage.getItem(k); localStorage.setItem(k, v); } catch (e) { return null; } }
  var saved = store('cdlock-theme');
  if (saved === 'light') root.classList.remove('dark');

  document.addEventListener('DOMContentLoaded', function () {
    var btn = document.getElementById('theme');
    function label() {
      var dark = root.classList.contains('dark');
      if (btn) { btn.textContent = dark ? 'Light' : 'Dark'; btn.setAttribute('aria-label', dark ? 'Switch to light theme' : 'Switch to dark theme'); }
      var meta = document.querySelector('meta[name="theme-color"]');
      if (meta) meta.setAttribute('content', dark ? '#1a1d21' : '#f7f8fa');
    }
    label();
    if (btn) btn.addEventListener('click', function () {
      root.classList.toggle('dark');
      store('cdlock-theme', root.classList.contains('dark') ? 'dark' : 'light');
      label();
    });

    // Annotated workflow: hovering or focusing an addition highlights its
    // lines, and hovering a marked line highlights its addition.
    var addList = document.querySelectorAll('.add-list li[data-n]');
    var addLines = document.querySelectorAll('.add-code .al[data-n]');
    function hl(n) {
      Array.prototype.forEach.call(addLines, function (el) { el.classList.toggle('hl', el.getAttribute('data-n') === n); });
      Array.prototype.forEach.call(addList, function (el) { el.classList.toggle('hl', el.getAttribute('data-n') === n); });
    }
    Array.prototype.forEach.call(addList, function (el) {
      var n = el.getAttribute('data-n');
      el.addEventListener('mouseenter', function () { hl(n); });
      el.addEventListener('focus', function () { hl(n); });
      el.addEventListener('mouseleave', function () { hl(null); });
      el.addEventListener('blur', function () { hl(null); });
    });
    Array.prototype.forEach.call(addLines, function (el) {
      var n = el.getAttribute('data-n');
      el.addEventListener('mouseenter', function () { hl(n); });
      el.addEventListener('mouseleave', function () { hl(null); });
    });

    // Example tabs (ARIA tabs: click, arrows, Home/End).
    var ex = document.querySelector('.examples');
    if (ex) {
      var tabs = Array.prototype.slice.call(ex.querySelectorAll('[role="tab"]'));
      ex.classList.add('tabs-on');
      function select(t, focus) {
        tabs.forEach(function (o) {
          var on = o === t;
          o.setAttribute('aria-selected', on ? 'true' : 'false');
          o.tabIndex = on ? 0 : -1;
          o.classList.toggle('active', on);
          var p = document.getElementById(o.getAttribute('aria-controls'));
          if (p) p.classList.toggle('active', on);
        });
        if (focus) t.focus();
        t.scrollIntoView({ block: 'nearest', inline: 'nearest' });
      }
      tabs.forEach(function (t, i) {
        t.addEventListener('click', function () { select(t, false); });
        t.addEventListener('keydown', function (e) {
          var j = null;
          if (e.key === 'ArrowRight') j = (i + 1) % tabs.length;
          if (e.key === 'ArrowLeft') j = (i - 1 + tabs.length) % tabs.length;
          if (e.key === 'Home') j = 0;
          if (e.key === 'End') j = tabs.length - 1;
          if (j !== null) { e.preventDefault(); select(tabs[j], true); }
        });
      });
    }

    // Re-apply a #fragment after layout settles (tabs, fonts).
    if (location.hash.length > 1) {
      var target = document.getElementById(location.hash.slice(1));
      if (target) requestAnimationFrame(function () { target.scrollIntoView(); });
    }

    var gate = document.getElementById('gate');
    if (reduce) {
      // Hold the frame where the signed digest is inside the gate.
      if (gate && gate.pauseAnimations) { gate.pauseAnimations(); gate.setCurrentTime(4.9); }
      var seq = document.getElementById('broker-seq');
      if (seq && seq.pauseAnimations) { seq.pauseAnimations(); seq.setCurrentTime(9.5); }
      return;
    }

    // Hero terminal: type the refine run line by line.
    var typed = document.getElementById('typed');
    if (typed) {
      var lines = typed.querySelectorAll('.t-line');
      typed.classList.add('typing');
      var i = 0;
      (function next() {
        if (i >= lines.length) return;
        lines[i].classList.add('shown');
        var delay = i === 0 ? 900 : (lines[i].classList.contains('t-muted') ? 160 : 380);
        i++;
        setTimeout(next, delay);
      })();
    }

    // Scroll reveals. Nothing is hidden until the reader scrolls: before
    // that the page is complete (captures, previews, readers who never
    // scroll). On the first scroll, only content still below the viewport is
    // armed, and it fades up as it comes into view.
    var pending = document.querySelectorAll('.reveal');
    if (!('IntersectionObserver' in window) || !pending.length) return;
    var io = new IntersectionObserver(function (entries) {
      entries.forEach(function (e) { if (e.isIntersecting) { e.target.classList.add('in'); io.unobserve(e.target); } });
    }, { rootMargin: '0px 0px -6% 0px' });
    function arm() {
      window.removeEventListener('scroll', arm);
      Array.prototype.forEach.call(pending, function (el) {
        if (el.getBoundingClientRect().top > window.innerHeight) { el.classList.add('armed'); io.observe(el); }
      });
    }
    window.addEventListener('scroll', arm, { passive: true });
  });
})();
