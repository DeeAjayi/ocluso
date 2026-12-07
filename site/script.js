/* tokenward landing page: copy-to-clipboard + terminal typing demo. No dependencies. */
(function () {
  'use strict';

  var status = document.getElementById('copy-status');

  function fallbackCopy(text) {
    var ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    var ok = false;
    try { ok = document.execCommand('copy'); } catch (e) { ok = false; }
    document.body.removeChild(ta);
    return ok ? Promise.resolve() : Promise.reject(new Error('copy failed'));
  }

  function copyText(text) {
    if (navigator.clipboard && window.isSecureContext) {
      return navigator.clipboard.writeText(text).catch(function () { return fallbackCopy(text); });
    }
    return fallbackCopy(text);
  }

  document.addEventListener('click', function (ev) {
    var btn = ev.target.closest && ev.target.closest('button.copy');
    if (!btn) return;
    var text = btn.getAttribute('data-copy') || '';
    copyText(text).then(function () {
      btn.classList.add('done');
      if (status) status.textContent = 'Copied to clipboard';
      setTimeout(function () {
        btn.classList.remove('done');
        if (status) status.textContent = '';
      }, 1600);
    }, function () {
      if (status) status.textContent = 'Copy failed; select the text manually';
    });
  });

  /* ---- Terminal demo ---- */
  var term = document.querySelector('.term[data-animate]');
  if (!term) return;
  var reduce = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  var lines = Array.prototype.slice.call(term.querySelectorAll('.ln'));
  var replay = term.querySelector('.replay');

  // Remember each typed command's full text so it can be retyped on replay.
  lines.forEach(function (ln) {
    var c = ln.querySelector('.c');
    if (c) c.setAttribute('data-full', c.textContent);
  });

  if (reduce) {
    if (replay) replay.hidden = true;
    return;
  }

  var timer = null;
  var run = 0;

  function wait(ms, id) {
    return new Promise(function (resolve, reject) {
      timer = setTimeout(function () { id === run ? resolve() : reject(); }, ms);
    });
  }

  function typeInto(el, text, id) {
    el.textContent = '';
    var i = 0;
    function step() {
      if (id !== run) return Promise.reject();
      if (i >= text.length) return Promise.resolve();
      el.textContent += text.charAt(i++);
      return wait(28 + Math.random() * 45, id).then(step);
    }
    return step();
  }

  function play() {
    clearTimeout(timer);
    var id = ++run;
    term.classList.add('running');
    lines.forEach(function (ln) {
      ln.classList.remove('shown');
      var c = ln.querySelector('.c');
      if (c) c.textContent = c.getAttribute('data-full');
    });

    var chain = wait(350, id);
    lines.forEach(function (ln) {
      chain = chain.then(function () {
        ln.classList.add('shown');
        var c = ln.querySelector('.c');
        if (ln.getAttribute('data-type') === 'cmd' && c) {
          return typeInto(c, c.getAttribute('data-full'), id).then(function () { return wait(380, id); });
        }
        return wait(ln.classList.contains('sep') ? 600 : 140, id);
      });
    });
    chain.catch(function () { /* superseded by a replay */ });
  }

  if (replay) replay.addEventListener('click', play);

  // Start when the terminal scrolls into view (it is above the fold on most screens).
  if ('IntersectionObserver' in window) {
    var io = new IntersectionObserver(function (entries) {
      if (entries.some(function (e) { return e.isIntersecting; })) {
        io.disconnect();
        play();
      }
    }, { threshold: 0.25 });
    io.observe(term);
  } else {
    play();
  }
})();
