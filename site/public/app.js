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
    tryChecker();
    copyButtons();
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

  // The hero's ambient animations pause while the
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
    // Narrow screens pick the target from a native select.
    var sel = ex.querySelector('.ex-select select');
    if (sel) sel.addEventListener('change', function () {
      var t = document.getElementById('tab-' + sel.value);
      if (t) {
        select(t, false);
        var panel = document.getElementById(t.getAttribute('aria-controls'));
        if (panel) setTimeout(function () { panel.scrollIntoView({ behavior: reduce ? 'auto' : 'smooth', block: 'start' }); }, 50);
      }
    });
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
      if (focus) { t.focus(); t.scrollIntoView({ block: 'nearest' }); }
      if (sel && sel.value !== t.id.slice(4)) sel.value = t.id.slice(4);
    }
    list.forEach(function (t, i) {
      t.addEventListener('click', function () { select(t, false); });
      t.addEventListener('keydown', function (e) {
        var j = null;
        if (e.key === 'ArrowRight' || e.key === 'ArrowDown') j = (i + 1) % list.length;
        if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') j = (i - 1 + list.length) % list.length;
        if (e.key === 'Home') j = 0;
        if (e.key === 'End') j = list.length - 1;
        if (j !== null) { e.preventDefault(); select(list[j], true); }
      });
    });
  }

  // Walkthrough players. Each film is an SVG whose SMIL timeline this code
  // drives: the animations stay paused and every frame seeks them to the
  // player's clock, so pause and scrub are exact and the narration (when on)
  // is the clock. A film plays only while it is on screen in the shown tab.
  // Each film is its own file (/films/<target>.html), fetched when its tab is
  // first shown or the examples come near the screen, so the page loads light.
  function walkthroughs() {
    var slots = Array.prototype.slice.call(document.querySelectorAll('.wp-slot'));
    if (!slots.length) return;
    function mm(x) { x = Math.max(0, Math.floor(x)); return Math.floor(x / 60) + ':' + ('0' + (x % 60)).slice(-2); }
    var all = [];
    function add(el) {
      var svgs = Array.prototype.slice.call(el.querySelectorAll('svg.ghf'));
      if (!svgs.length || !svgs[0].pauseAnimations) return null;
      svgs.forEach(function (s) { s.pauseAnimations(); });
      var p = {
        el: el, svgs: svgs, total: parseFloat(el.getAttribute('data-t')) || 1,
        cues: JSON.parse(el.getAttribute('data-cues') || '[]'),
        play: el.querySelector('.wp-play'), scrub: el.querySelector('.wp-scrub'),
        time: el.querySelector('.wp-time'), cap: el.querySelector('.wp-cap'),
        cc: el.querySelector('.wp-cc'), voice: el.querySelector('.wp-voice'),
        audio: el.querySelector('.wp-audio'),
        t: 0, playing: !reduce, userPaused: reduce, onScreen: false, narrate: false, last: 0
      };
      if (reduce) p.t = Math.min(p.total, 8);
      p.play.addEventListener('click', function () { setPlaying(p, !p.playing, true); });
      p.scrub.addEventListener('input', function () { seek(p, parseFloat(p.scrub.value)); });
      p.cc.addEventListener('click', function () {
        var on = p.cc.getAttribute('aria-pressed') !== 'true';
        p.cc.setAttribute('aria-pressed', on ? 'true' : 'false');
        p.el.classList.toggle('no-cc', !on);
      });
      function narration(on, fromStart) {
        p.narrate = on;
        p.voice.setAttribute('aria-pressed', on ? 'true' : 'false');
        var label = p.voice.querySelector('.wp-voice-t');
        if (label) label.textContent = on ? 'Narration on' : 'Narration off';
        p.el.classList.toggle('narrating', on);
        if (on) {
          if (fromStart || p.t >= p.total - 0.5) p.t = 0;
          setPlaying(p, true, true);
        } else {
          p.audio.pause();
        }
      }
      p.voice.addEventListener('click', function () { narration(p.voice.getAttribute('aria-pressed') !== 'true', false); });
      // Full screen: the Fullscreen API where the browser allows it on an
      // element, otherwise (iPhone Safari) a fixed overlay with Esc to close.
      var full = el.querySelector('.wp-full');
      function overlay(on) {
        el.classList.toggle('wp-overlay', on);
        root.classList.toggle('wp-locked', on);
        full.setAttribute('aria-pressed', on ? 'true' : 'false');
      }
      if (full) full.addEventListener('click', function () {
        var fsEl = document.fullscreenElement || document.webkitFullscreenElement;
        if (fsEl) { (document.exitFullscreen || document.webkitExitFullscreen).call(document); return; }
        if (el.classList.contains('wp-overlay')) { overlay(false); return; }
        var req = el.requestFullscreen || el.webkitRequestFullscreen;
        if (req) {
          var pr = req.call(el);
          if (pr && pr.catch) pr.catch(function () { overlay(true); });
        } else {
          overlay(true);
        }
      });
      document.addEventListener('fullscreenchange', function () {
        if (full) full.setAttribute('aria-pressed', document.fullscreenElement === el ? 'true' : 'false');
        draw(p);
      });
      document.addEventListener('keydown', function (e) { if (e.key === 'Escape' && el.classList.contains('wp-overlay')) overlay(false); });
      var cta = el.querySelector('.wp-cta');
      if (cta) cta.addEventListener('click', function () { narration(true, true); });
      p.audio.addEventListener('ended', function () { if (p.narrate) { setPlaying(p, false, false); p.t = p.total; draw(p); } });
      draw(p);
      all.push(p);
      if (io) io.observe(el); else p.onScreen = true;
      return p;
    }

    // Start the narration at the film's current time. With preload="none" the
    // audio has no metadata yet, and a seek before metadata is discarded, so
    // wait for it; the film keeps its own clock until the audio is playing.
    function startAudio(p) {
      var go = function () {
        if (!p.narrate || !p.playing) return;
        p.audio.currentTime = p.t;
        var pr = p.audio.play();
        if (pr && pr.catch) pr.catch(function () {});
      };
      if (p.audio.readyState >= 1) go();
      else { p.audio.addEventListener('loadedmetadata', go, { once: true }); p.audio.load(); }
    }
    function live(p) { return p.onScreen && !document.hidden && p.el.getClientRects().length > 0; }
    function setPlaying(p, on, byUser) {
      p.playing = on;
      if (byUser) p.userPaused = !on;
      p.play.textContent = on ? 'Pause' : 'Play';
      p.play.setAttribute('aria-label', on ? 'Pause' : 'Play');
      if (p.narrate) {
        if (on && live(p)) startAudio(p);
        else p.audio.pause();
      }
      p.last = 0;
    }
    function seek(p, t) {
      p.t = Math.max(0, Math.min(p.total, t));
      if (p.narrate && p.audio.readyState >= 1) p.audio.currentTime = p.t;
      draw(p);
    }
    function draw(p) {
      p.svgs.forEach(function (s) { s.setCurrentTime(Math.min(p.t, p.total - 0.01)); });
      p.scrub.value = p.t.toFixed(2);
      p.time.textContent = mm(p.t) + ' / ' + mm(p.total);
      var cue = '';
      for (var i = 0; i < p.cues.length; i++) { if (p.t >= p.cues[i][0] && p.t < p.cues[i][1] + 0.4) { cue = p.cues[i][2]; break; } }
      if (p.cap.textContent !== cue) p.cap.textContent = cue;
    }
    function frame(now) {
      all.forEach(function (p) {
        if (!p.playing || !live(p)) { p.last = 0; return; }
        if (p.narrate && !p.audio.paused) {
          p.t = p.audio.currentTime;
        } else {
          var dt = p.last ? (now - p.last) / 1000 : 0;
          p.t += Math.min(dt, 0.1);
          if (p.t >= p.total) {
            if (p.narrate) { setPlaying(p, false, false); p.t = p.total; }
            else p.t = 0;
          }
        }
        p.last = now;
        draw(p);
      });
      requestAnimationFrame(frame);
    }
    function sync() {
      all.forEach(function (p) {
        if (p.narrate && !live(p)) p.audio.pause();
        else if (p.narrate && p.playing && live(p) && p.audio.paused) startAudio(p);
      });
    }
    // Fetch a slot's film once; a failed fetch leaves the plain link.
    var pending = {};
    function load(slot) {
      var url = slot.getAttribute('data-film');
      if (!url || pending[url]) return pending[url];
      pending[url] = fetch(url, { credentials: 'same-origin' }).then(function (r) {
        if (!r.ok) throw new Error(r.status);
        return r.text();
      }).then(function (text) {
        slot.innerHTML = text;
        var el = slot.querySelector('.wp');
        return el ? add(el) : null;
      }).catch(function () { delete pending[url]; return null; });
      return pending[url];
    }
    function shownSlot() {
      return slots.find(function (s) { return s.getClientRects().length > 0; });
    }
    function start(p) {
      if (!p) return;
      p.t = reduce ? Math.min(p.total, 8) : 0;
      if (!p.userPaused) setPlaying(p, true, false);
      draw(p);
    }
    var io = null;
    if ('IntersectionObserver' in window) {
      io = new IntersectionObserver(function (entries) {
        entries.forEach(function (e) {
          var p = all.find(function (x) { return x.el === e.target; });
          if (p) p.onScreen = e.isIntersecting;
        });
        sync();
      }, { threshold: 0.25 });
      // Load the shown tab's film when the examples come within reach.
      var near = new IntersectionObserver(function (entries) {
        if (entries.some(function (e) { return e.isIntersecting; })) {
          near.disconnect();
          var s = shownSlot();
          if (s) load(s);
        }
      }, { rootMargin: '800px 0px' });
      var section = document.getElementById('examples');
      if (section) near.observe(section);
    } else {
      var s0 = shownSlot();
      if (s0) load(s0);
    }
    // Showing a tab loads its film and starts it from the top (unless the
    // reader paused it).
    document.addEventListener('cdlock:tab', function () {
      var s = shownSlot();
      if (s && !s.querySelector('.wp')) { var pr = load(s); if (pr) pr.then(start); }
      all.forEach(function (p) {
        if (p.el.getClientRects().length > 0) {
          p.t = reduce ? Math.min(p.total, 8) : 0;
          if (!p.userPaused) setPlaying(p, true, false);
          draw(p);
        } else if (p.narrate) {
          p.audio.pause();
        }
      });
    });
    document.addEventListener('visibilitychange', sync);
    requestAnimationFrame(frame);
  }

  // Try it: the real checker (cmd/cdlock-wasm) in the browser. The WebAssembly
  // loads only when someone checks; nothing is sent anywhere.
  function tryChecker() {
    var text = document.getElementById('try-text');
    if (!text) return;
    var run = document.getElementById('try-run');
    var sample = document.getElementById('try-sample');
    var upload = document.getElementById('try-upload');
    var status = document.getElementById('try-status');
    var list = document.getElementById('try-list');
    var loading = null, samples = null;
    function load() {
      if (loading) return loading;
      status.textContent = 'Loading the checker (about 1.5 MB, once)…';
      loading = new Promise(function (resolve, reject) {
        var sc = document.createElement('script');
        sc.src = '/check/wasm_exec.js';
        sc.onload = function () {
          var go = new window.Go();
          window.addEventListener('cdlock-ready', function () { resolve(); }, { once: true });
          var f = fetch('/check/cdlock.wasm');
          var inst = WebAssembly.instantiateStreaming ? WebAssembly.instantiateStreaming(f, go.importObject)
            : f.then(function (r) { return r.arrayBuffer(); }).then(function (b) { return WebAssembly.instantiate(b, go.importObject); });
          inst.then(function (r) { go.run(r.instance); }).catch(reject);
        };
        sc.onerror = reject;
        document.head.appendChild(sc);
      });
      loading.catch(function () { loading = null; status.textContent = 'The checker could not load. Reload the page to try again, or use the CLI.'; });
      return loading;
    }
    function render(res, name) {
      list.innerHTML = '';
      if (res.error) { status.textContent = res.error; return; }
      var n = res.findings.length;
      status.innerHTML = '';
      var b = document.createElement('b');
      b.textContent = n === 0 ? 'No refusals.' : n + (n === 1 ? ' refusal' : ' refusals');
      status.appendChild(b);
      status.appendChild(document.createTextNode(n === 0 ? ' This workflow passes cdlock check -profile github.' : ' in ' + name + '. Click one to see its line.'));
      res.findings.forEach(function (f) {
        var li = document.createElement('li');
        li.setAttribute('data-line', f.line);
        li.tabIndex = 0;
        var l = document.createElement('span'); l.className = 'try-l'; l.textContent = 'line ' + f.line;
        var c = document.createElement('code'); c.className = 'try-c'; c.textContent = f.code;
        var m = document.createElement('span'); m.className = 'try-m'; m.textContent = f.message;
        li.appendChild(l); li.appendChild(c); li.appendChild(m);
        list.appendChild(li);
      });
    }
    function check(name) {
      run.disabled = true;
      load().then(function () {
        render(JSON.parse(window.cdlockCheck(text.value, name || 'deploy.yml')), name || 'your workflow');
      }).finally(function () { run.disabled = false; });
    }
    function selectLine(n) {
      var lines = text.value.split('\n'), start = 0;
      for (var i = 0; i < n - 1 && i < lines.length; i++) start += lines[i].length + 1;
      var end = start + (lines[n - 1] || '').length;
      text.focus();
      text.setSelectionRange(start, end);
      var lh = parseFloat(getComputedStyle(text).lineHeight) || 20;
      text.scrollTop = Math.max(0, (n - 4) * lh);
    }
    run.addEventListener('click', function () { check('your workflow'); });
    list.addEventListener('click', function (e) {
      var li = e.target.closest('li[data-line]');
      if (li) selectLine(parseInt(li.getAttribute('data-line'), 10));
    });
    list.addEventListener('keydown', function (e) {
      var li = e.target.closest('li[data-line]');
      if (li && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); selectLine(parseInt(li.getAttribute('data-line'), 10)); }
    });
    sample.addEventListener('change', function () {
      var label = sample.options[sample.selectedIndex].text;
      (samples ? Promise.resolve(samples) : fetch('/check/samples.json').then(function (r) { return r.json(); }).then(function (j) { samples = j; return j; }))
        .then(function (j) { text.value = j[sample.value] || ''; check('the ' + label + ' sample'); });
    });
    upload.addEventListener('change', function () {
      var f = upload.files && upload.files[0];
      if (!f) return;
      if (f.size > 1048576) { status.textContent = 'Workflow files are capped at 1 MiB.'; return; }
      f.text().then(function (t) { text.value = t; check(f.name); });
    });
  }

  // Copy buttons: data-copy names the element whose text is copied.
  function copyButtons() {
    Array.prototype.forEach.call(document.querySelectorAll('button[data-copy]'), function (b) {
      b.addEventListener('click', function () {
        var el = document.getElementById(b.getAttribute('data-copy'));
        if (!el) return;
        var text = el.textContent;
        var done = function () { var t = b.textContent; b.textContent = 'Copied'; setTimeout(function () { b.textContent = t; }, 1500); };
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(done, function () { selectText(el); });
        } else {
          selectText(el);
        }
      });
    });
    function selectText(el) {
      var r = document.createRange(); r.selectNodeContents(el);
      var sel = window.getSelection(); sel.removeAllRanges(); sel.addRange(r);
    }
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
