/* Copy buttons and the blind. The page works without this file. */
(function () {
  'use strict';
  var status = document.getElementById('copy-status');

  function fallbackCopy(text) {
    var ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    var ok = false;
    try { ok = document.execCommand('copy'); } catch (e) { ok = false; }
    ta.remove();
    return ok ? Promise.resolve() : Promise.reject(new Error('copy failed'));
  }

  document.addEventListener('click', function (ev) {
    var btn = ev.target.closest('button.copy');
    if (!btn) return;
    var text = btn.getAttribute('data-copy') || '';
    var done = navigator.clipboard && window.isSecureContext
      ? navigator.clipboard.writeText(text).catch(function () { return fallbackCopy(text); })
      : fallbackCopy(text);
    done.then(function () {
      btn.classList.add('done');
      if (status) status.textContent = 'Copied';
      setTimeout(function () { btn.classList.remove('done'); if (status) status.textContent = ''; }, 1600);
    }, function () { if (status) status.textContent = 'Copy failed; select the text instead'; });
  });

  var cord = document.querySelector('.cord');
  if (cord) cord.addEventListener('click', function () {
    var open = cord.closest('.blind').classList.toggle('open');
    cord.querySelector('span').textContent = open ? 'Close' : 'Open';
    cord.setAttribute('aria-pressed', String(open));
  });
})();
