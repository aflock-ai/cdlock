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

    var gate = document.getElementById('gate');
    if (reduce) {
      // Hold the frame where the signed digest is inside the gate.
      if (gate && gate.pauseAnimations) { gate.pauseAnimations(); gate.setCurrentTime(4.9); }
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
