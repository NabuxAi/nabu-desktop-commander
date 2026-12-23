window.NabuUI = (function () {
  'use strict';
  var d = document, root = d.documentElement, no = function () {};
  // What the page gets when anything below fails: English text, no motion, no exception.
  var stub = { lang: 'en', start: no, setLang: no, onLang: no, light: no,
    t: function (k, f) { return f === undefined ? k : f; },
    num: String, date: String, dur: String, bg: { start: no, stop: no, set: no } };
  try {
    var dict = { fa: {}, en: {} }, original = new WeakMap(), subs = [], title = d.title;
    var ui = { lang: 'en' };
    var store = function (k, v) {
      try { if (v === undefined) return localStorage.getItem(k); localStorage.setItem(k, v); } catch (e) {}
      return null;
    };
    var media = function (q) { return window.matchMedia ? matchMedia(q) : { matches: false }; };
    var calm = media('(prefers-reduced-motion: reduce)'), plain = media('(prefers-reduced-transparency: reduce)');
    var locale = function () { return ui.lang === 'fa' ? 'fa-IR' : 'en-US'; };

    // ---- language ---------------------------------------------------------
    ui.t = function (key, fallback, vars) {
      var s = dict[ui.lang][key];
      if (s === undefined) s = dict.en[key];
      if (s === undefined) s = fallback === undefined ? key : fallback;
      return vars ? s.replace(/\{(\w+)\}/g, function (m, n) { return n in vars ? vars[n] : m; }) : s;
    };
    ui.num = function (n) { return new Intl.NumberFormat(locale()).format(n); };
    ui.date = function (v) {
      var x = new Date(v);
      return isNaN(x) ? '' : new Intl.DateTimeFormat(locale(), { dateStyle: 'medium', timeStyle: 'short' }).format(x);
    };
    ui.dur = function (sec) { // 65 -> 1:05, in the digits of the language
      sec = Math.max(0, Math.round(sec));
      var two = new Intl.NumberFormat(locale(), { minimumIntegerDigits: 2 });
      return ui.num(Math.floor(sec / 60)) + ':' + two.format(sec % 60);
    };
    ui.onLang = function (fn) { subs.push(fn); };
    function put(node, slot, key, get, set) {
      var was = original.get(node);
      if (!was) original.set(node, was = {});
      if (!(slot in was)) was[slot] = get();
      var s = ui.lang === 'en' ? was[slot] : ui.t(key, was[slot]);
      if (get() !== s) set(s);
    }
    ui.setLang = function (lang, keep) {
      ui.lang = lang = lang === 'fa' ? 'fa' : 'en';
      root.lang = lang;
      root.dir = lang === 'fa' ? 'rtl' : 'ltr';
      if (keep !== false) store('nabu.lang', lang);
      d.querySelectorAll('[data-i18n]').forEach(function (n) {
        put(n, 'text', n.getAttribute('data-i18n'), function () { return n.textContent; }, function (s) { n.textContent = s; });
      });
      d.querySelectorAll('[data-i18n-attr]').forEach(function (n) {
        n.getAttribute('data-i18n-attr').split(';').forEach(function (pair) {
          var i = pair.indexOf(':'), a = pair.slice(0, i).trim();
          if (i > 0) put(n, a, pair.slice(i + 1).trim(), function () { return n.getAttribute(a) || ''; }, function (s) { n.setAttribute(a, s); });
        });
      });
      d.querySelectorAll('a[data-trust]').forEach(function (a) {
        a.setAttribute('href', a.getAttribute('href').split('#')[0] + (lang === 'fa' ? '#fa' : ''));
      });
      d.title = lang === 'en' ? title : ui.t('page.title', title);
      subs.forEach(function (fn) { try { fn(lang); } catch (e) {} });
    };
    ui.start = function (o) {
      dict = { fa: o && o.fa || {}, en: o && o.en || {} };
      var q = /[?&]lang=(fa|en)(&|$)/.exec(location.search), saved = store('nabu.lang');
      // nabu-early.js made the same choice before the first paint
      var lang = q ? q[1] : saved === 'fa' || saved === 'en' ? saved : root.lang;
      ui.setLang(lang, !!q);
    };

    // ---- pointer light ----------------------------------------------------
    ui.light = function (el) {
      if (!el || calm.matches || plain.matches || !media('(pointer: fine)').matches) return;
      var x = 0, y = 0, due = 0;
      el.classList.add('nc-lit');
      el.addEventListener('pointermove', function (e) {
        x = e.clientX; y = e.clientY;
        if (!due) due = requestAnimationFrame(function () {
          var r = el.getBoundingClientRect();
          due = 0;
          el.style.setProperty('--mx', x - r.left + 'px');
          el.style.setProperty('--my', y - r.top + 'px');
          el.classList.add('nc-hot');
        });
      }, { passive: true });
      el.addEventListener('pointerleave', function () { el.classList.remove('nc-hot'); });
    };

    // ---- moving background: twelve soft blobs of colour -------------------
    var VS = 'attribute vec2 p;varying vec2 v;void main(){v=p*.5+.5;gl_Position=vec4(p,0.,1.);}';
    var FS = 'precision highp float;varying vec2 v;uniform vec3 c[12];uniform float t,a,asp,hue;' +
      'float h(vec2 p){return fract(sin(dot(p,vec2(12.9898,78.233)))*43758.5453);}' +
      'void main(){vec2 q=v-.5;q.y=-q.y;q.x*=asp;float s=sin(a),k=cos(a);q=mat2(k,s,-s,k)*q;' +
      'q+=.055*vec2(sin(q.y*3.1+t*.35)+.6*sin(q.y*5.3-t*.22),cos(q.x*2.7-t*.31)+.6*cos(q.x*4.6+t*.19));' +
      'q.x/=mix(asp,1.25,.35);vec3 sum=vec3(0.);float w=0.;' +
      'for(int i=0;i<12;i++){float n=float(i);vec2 g=vec2(-.42+.28*mod(n,4.),-.40+.40*floor(n/4.+.001));' +
      'g+=.035*vec2(sin(t*.23+n*1.7),cos(t*.27+n*2.3));vec2 e=(q-g)*vec2(1.,.86);' +
      'float f=exp(-dot(e,e)*15.)+1e-4;sum+=c[i]*c[i]*f;w+=f;}' +
      'vec3 o=sqrt(sum/w);o=mix(o,o*vec3(1.45,.7,.62),hue);' +
      'o+=(h(gl_FragCoord.xy+fract(t)*61.)-.5)/200.;gl_FragColor=vec4(o,1.);}';
    var PALETTE = '5a13923c04705e06896b0b9854089052007b43006b37025f29004e1c004010004309003c';
    var MODES = { idle: [0, 0], busy: [.5, 0], alert: [.25, 1] };
    var cv = null, gl = null, at = null, raf = 0, last = 0, acc = 0, time = 0, angle = 0, speed = 0, hue = 0;
    var goal = MODES.idle, scale = .5, frames = 0, spent = 0, lost = 0, watching = false;

    function allowed() {
      var c = navigator.connection, off = null;
      try { off = sessionStorage.getItem('nabu.bg'); } catch (e) {}
      return !calm.matches && !plain.matches && !(c && c.saveData) && !(navigator.hardwareConcurrency <= 2) &&
        !(navigator.deviceMemory <= 2) && root.getAttribute('data-theme') !== 'light' && off !== 'off';
    }
    function build() {
      gl = cv.getContext('webgl', { alpha: false, antialias: false, depth: false, stencil: false, powerPreference: 'low-power' });
      if (!gl) return false;
      var pr = gl.createProgram();
      [[gl.VERTEX_SHADER, VS], [gl.FRAGMENT_SHADER, FS]].forEach(function (x) {
        var s = gl.createShader(x[0]);
        gl.shaderSource(s, x[1]); gl.compileShader(s); gl.attachShader(pr, s);
      });
      gl.linkProgram(pr);
      if (!gl.getProgramParameter(pr, gl.LINK_STATUS)) return false;
      gl.useProgram(pr);
      gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
      gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);
      var p = gl.getAttribLocation(pr, 'p'), rgb = [];
      gl.enableVertexAttribArray(p);
      gl.vertexAttribPointer(p, 2, gl.FLOAT, false, 0, 0);
      for (var i = 0; i < PALETTE.length; i += 2) rgb.push(parseInt(PALETTE.substr(i, 2), 16) / 255);
      gl.uniform3fv(gl.getUniformLocation(pr, 'c[0]'), new Float32Array(rgb));
      at = {};
      ['t', 'a', 'asp', 'hue'].forEach(function (n) { at[n] = gl.getUniformLocation(pr, n); });
      return true;
    }
    function draw(now) {
      raf = requestAnimationFrame(draw);
      var step = last ? now - last : 0;
      last = now;
      if (step > 0 && step < 1000) { spent += step; frames++; }
      if (frames >= 60) { // too slow for this machine: smaller canvas, then no canvas
        var slow = spent / frames > 40;
        frames = spent = 0;
        if (slow && scale < .5) { try { sessionStorage.setItem('nabu.bg', 'off'); } catch (e) {} return stop(); }
        if (slow) scale = .33;
      }
      acc += Math.min(step, 100) / 1000;
      if (acc < 1 / 31 && time) return;
      var dt = acc, w = Math.max(2, Math.round(cv.clientWidth * scale)), h = Math.max(2, Math.round(cv.clientHeight * scale));
      acc = 0;
      time += dt || .001;
      speed += (goal[0] - speed) * Math.min(1, dt * 1.6);
      hue += (goal[1] - hue) * Math.min(1, dt * 3);
      angle += speed * dt;
      if (cv.width !== w || cv.height !== h) { cv.width = w; cv.height = h; gl.viewport(0, 0, w, h); }
      gl.uniform1f(at.t, time);
      gl.uniform1f(at.a, angle + .1 * Math.sin(time * .21));
      gl.uniform1f(at.asp, w / h);
      gl.uniform1f(at.hue, hue);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
    }
    function pause() { cancelAnimationFrame(raf); raf = last = frames = spent = 0; }
    function run() { if (cv && gl && !raf && !d.hidden) raf = requestAnimationFrame(draw); }
    function stop() { pause(); if (cv) cv.remove(); cv = gl = null; }
    function start() {
      if (!watching) {
        watching = true;
        d.addEventListener('visibilitychange', function () { if (d.hidden) pause(); else run(); });
        [calm, plain].forEach(function (m) { if (m.addEventListener) m.addEventListener('change', start); });
      }
      if (!allowed()) return stop();
      if (cv) return run();
      cv = d.createElement('canvas');
      cv.className = 'nc-bg';
      cv.setAttribute('aria-hidden', 'true');
      var ok = false;
      try { ok = build(); } catch (e) {}
      if (!ok) return stop();
      cv.addEventListener('webglcontextlost', function (e) { e.preventDefault(); pause(); if (cv) cv.hidden = true; });
      cv.addEventListener('webglcontextrestored', function () {
        if (!cv || lost++ || !build()) return stop();
        cv.hidden = false; run();
      });
      d.body.insertBefore(cv, d.body.firstChild);
      run();
    }
    ui.bg = { start: start, stop: stop, set: function (m) { goal = MODES[m] || MODES.idle; } };
    return ui;
  } catch (e) { return stub; }
})();
