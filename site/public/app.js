// cdlock.dev: theme toggle, the tour player, pointer-driven 3D tilt, example
// tabs, additions highlighting and scroll reveals. Everything degrades to a
// complete static page: with no JS the tour shows its first scene, and with
// reduced motion every scene is static and changes only when asked.
//
// Cost: only transform and opacity animate. The tilt runs one
// requestAnimationFrame per pointer move, and every animation in the stage
// pauses while it is off screen or the tab is hidden.
(function () {
  var root = document.documentElement;
  var reduce = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  function store(k, v) { try { if (v === undefined) return localStorage.getItem(k); localStorage.setItem(k, v); } catch (e) { return null; } }
  if (store('cdlock-theme') === 'light') root.classList.remove('dark');

  document.addEventListener('DOMContentLoaded', function () {
    // Theme.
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

    tour();
    quietWhenHidden();
    tilt();
    tabs();
    walkthroughs();
    additions();
    reveals();

    if (location.hash.length > 1) {
      var target = document.getElementById(location.hash.slice(1));
      if (target) requestAnimationFrame(function () { target.scrollIntoView(); });
    }
  });

  // The tour: five chapters. Entering a chapter re-plays its CSS
  // choreography by re-setting data-ch after a reflow.
  function tour() {
    var film = document.getElementById('film');
    var stage = document.getElementById('stage');
    var player = document.querySelector('.player');
    var playBtn = document.getElementById('play');
    var hudN = document.getElementById('hud-n');
    var hudT = document.getElementById('hud-t');
    var caps = Array.prototype.map.call(document.querySelectorAll('#captions li'), function (li) { return li.textContent; });
    var buttons = Array.prototype.slice.call(document.querySelectorAll('#chapters button'));
    if (!film || !buttons.length) return;
    var DUR = 6500;
    var ch = 1, playing = !reduce, visible = true, timer = null, started = 0, left = DUR;

    var films = Array.prototype.slice.call(document.querySelectorAll('.film'));
    function show(n) {
      ch = n;
      films.forEach(function (f) { f.removeAttribute('data-ch'); });
      void film.getBoundingClientRect(); // restart transitions and animations
      films.forEach(function (f) { f.setAttribute('data-ch', String(n)); });
      if (hudN) hudN.textContent = '0' + n;
      if (hudT && caps[n - 1]) hudT.textContent = caps[n - 1];
      buttons.forEach(function (b, i) {
        var on = i + 1 === n;
        if (on) b.setAttribute('aria-current', 'step'); else b.removeAttribute('aria-current');
        b.parentNode.classList.toggle('done', i + 1 < n);
        if (on) { var bar = b.querySelector('.bar i'); bar.style.animation = 'none'; void bar.offsetWidth; bar.style.animation = ''; }
      });
      left = DUR;
      schedule();
    }
    function schedule() {
      clearTimeout(timer);
      if (!playing || !visible) return;
      started = Date.now();
      timer = setTimeout(function () { show(ch % 5 + 1); }, left);
    }
    function freeze() {
      var frozen = !playing || !visible;
      stage.classList.toggle('frozen', frozen);
      player.classList.toggle('paused', frozen);
      if (frozen) { clearTimeout(timer); if (started) left = Math.max(0, left - (Date.now() - started)); started = 0; }
      else schedule();
    }
    function setPlaying(p) {
      playing = p;
      playBtn.innerHTML = p ? '<span class="i-pause" aria-hidden="true"></span>' : '<span class="i-play" aria-hidden="true"></span>';
      playBtn.setAttribute('aria-label', p ? 'Pause the tour' : 'Play the tour');
      freeze();
    }
    buttons.forEach(function (b) {
      b.addEventListener('click', function () { show(Number(b.getAttribute('data-ch'))); });
    });
    playBtn.addEventListener('click', function () { setPlaying(!playing); });
    document.addEventListener('visibilitychange', function () { visible = !document.hidden && onScreen; freeze(); });
    var onScreen = true;
    if ('IntersectionObserver' in window) {
      new IntersectionObserver(function (es) {
        onScreen = es[0].isIntersecting;
        visible = onScreen && !document.hidden;
        freeze();
      }, { threshold: 0.15 }).observe(stage);
    }
    setPlaying(playing);
    show(1);
  }

  // The hero's ambient animations (aurora, headline shimmer) pause while the
  // hero is off screen. (A hidden tab renders no frames, so it costs nothing.)
  function quietWhenHidden() {
    var hero = document.querySelector('.hero2');
    if (!hero || !('IntersectionObserver' in window)) return;
    new IntersectionObserver(function (es) {
      hero.classList.toggle('quiet', !es[es.length - 1].isIntersecting);
    }).observe(hero.querySelector('.hero2-copy'));
  }

  // Pointer tilt for the stage and the cards. One rAF per move, and only
  // CSS variables change, so the compositor does the rest.
  function tilt() {
    if (reduce || !window.matchMedia('(pointer: fine)').matches) return;
    var rig = document.getElementById('rig');
    var stage = document.getElementById('stage');
    if (rig && stage) {
      rig.classList.add('idle');
      var raf = 0, px = 0, py = 0;
      stage.addEventListener('pointermove', function (e) {
        var r = stage.getBoundingClientRect();
        px = (e.clientX - r.left) / r.width - 0.5;
        py = (e.clientY - r.top) / r.height - 0.5;
        if (raf) return;
        raf = requestAnimationFrame(function () {
          raf = 0;
          rig.classList.remove('idle');
          rig.style.setProperty('--ry', (px * 12).toFixed(2) + 'deg');
          rig.style.setProperty('--rx', (8 - py * 10).toFixed(2) + 'deg');
        });
      });
      stage.addEventListener('pointerleave', function () {
        rig.style.removeProperty('--rx');
        rig.style.removeProperty('--ry');
        rig.classList.add('idle');
      });
    }
    Array.prototype.forEach.call(document.querySelectorAll('.card3d'), function (c) {
      var raf = 0, px = 0, py = 0;
      c.addEventListener('pointermove', function (e) {
        var r = c.getBoundingClientRect();
        px = (e.clientX - r.left) / r.width - 0.5;
        py = (e.clientY - r.top) / r.height - 0.5;
        if (raf) return;
        raf = requestAnimationFrame(function () {
          raf = 0;
          c.style.setProperty('--ty', (px * 14).toFixed(2) + 'deg');
          c.style.setProperty('--tx', (-py * 14).toFixed(2) + 'deg');
        });
      });
      c.addEventListener('pointerleave', function () { c.style.removeProperty('--tx'); c.style.removeProperty('--ty'); });
    });
  }

  // Example tabs (ARIA tabs: click, arrows, Home/End).
  function tabs() {
    var ex = document.querySelector('.examples');
    if (!ex) return;
    var list = Array.prototype.slice.call(ex.querySelectorAll('[role="tab"]'));
    ex.classList.add('tabs-on');
    function select(t, focus) {
      list.forEach(function (o) {
        var on = o === t;
        o.setAttribute('aria-selected', on ? 'true' : 'false');
        o.tabIndex = on ? 0 : -1;
        o.classList.toggle('active', on);
        var p = document.getElementById(o.getAttribute('aria-controls'));
        if (p) p.classList.toggle('active', on);
      });
      document.dispatchEvent(new CustomEvent('cdlock:tab'));
      if (focus) t.focus();
      t.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    }
    list.forEach(function (t, i) {
      t.addEventListener('click', function () { select(t, false); });
      t.addEventListener('keydown', function (e) {
        var j = null;
        if (e.key === 'ArrowRight') j = (i + 1) % list.length;
        if (e.key === 'ArrowLeft') j = (i - 1 + list.length) % list.length;
        if (e.key === 'Home') j = 0;
        if (e.key === 'End') j = list.length - 1;
        if (j !== null) { e.preventDefault(); select(list[j], true); }
      });
    });
  }

  // Walkthrough films (SMIL, from recordings). A film plays only while it is
  // on screen in the shown tab; showing a tab starts its film from the top.
  // With reduced motion every film rests on its last frame.
  function walkthroughs() {
    var films = Array.prototype.slice.call(document.querySelectorAll('svg.exw, svg.ghf'));
    if (!films.length || !films[0].pauseAnimations) return;
    var seen = new Set();
    function end(f) { return Math.max(parseFloat(f.getAttribute('data-t')) - 1, 0); }
    function shown(f) { return f.getClientRects().length > 0; }
    function sync() {
      films.forEach(function (f) {
        if (reduce) { f.pauseAnimations(); f.setCurrentTime(end(f)); return; }
        if (seen.has(f) && shown(f) && !document.hidden) f.unpauseAnimations();
        else f.pauseAnimations();
      });
    }
    if ('IntersectionObserver' in window) {
      var io = new IntersectionObserver(function (entries) {
        entries.forEach(function (e) { if (e.isIntersecting) seen.add(e.target); else seen.delete(e.target); });
        sync();
      });
      films.forEach(function (f) { io.observe(f); });
    } else {
      films.forEach(function (f) { seen.add(f); });
    }
    document.addEventListener('cdlock:tab', function () {
      films.forEach(function (f) { if (shown(f)) f.setCurrentTime(0); });
      sync();
    });
    document.addEventListener('visibilitychange', sync);
    window.addEventListener('resize', sync, { passive: true });
    sync();
  }

  // Annotated workflow: hovering or focusing an addition highlights its lines.
  function additions() {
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
  }

  // Scroll reveals: nothing is hidden until the reader scrolls.
  function reveals() {
    if (reduce) return;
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
  }
})();
