/* Remote Connect — fused template v2: the PIN pages (pin.html and pin-new.html only).
   Load order: pages.js, ../assets/mock.js, pin.js, shell.js (this file runs before shell.js so the brand headline
   can follow the state). The page's own <head> script sets html[data-pin-state] from the #hash before anything
   paints; the page CSS shows the parts of each state from it.
   - Boxes: six digit boxes that act as one field. Digits from the keyboard or the on-screen keypad fill them and
     focus moves on by itself; Backspace goes back, Escape clears, a pasted 6-digit PIN fills all six.
     Masked digits show as dots; Show swaps the dots for the digits.
   - pin.html, the lock screen at every start and after an idle lock: the demo PIN 246810 opens sessions.html,
     anything else is a wrong PIN, and after 5 wrong PINs only the password helps (state "locked").
   - pin-new.html: a new PIN every 30 days (current, new, confirm) with live rules; state "first" is the first PIN
     at the end of sign-up.
   The real app keeps only salted Argon2id hashes of the PIN and of the last 3 PINs, and checks a PIN by hashing it
   with each saved salt; the demo values below stand in for those checks. */
(() => {
  const page = document.body.dataset.page;
  if (page !== 'pin' && page !== 'pin-new') return;
  const root = document.documentElement;
  const firstState = decodeURIComponent(location.hash.replace(/^#/, ''));

  // brand panel headline for the state (shell.js fills the include after this script has run)
  const brand = document.querySelector('[data-include="auth-brand"]');
  if (brand && firstState === 'first' && brand.dataset.titleFirst) brand.dataset.title = brand.dataset.titleFirst;

  const DEMO_PIN = '246810';
  const LAST_3 = ['246810', '135790', '802461'];   // newest first: the current PIN and the 2 before it
  const TRIES = 5;

  /* ---------- small helpers ---------- */
  const $ = (sel, el = document) => el.querySelector(sel);
  const icon = (name, cls) => window.RC.icon(name, cls);
  const spinner = () => icon('sync', 'spin');
  const wait = ms => new Promise(res => setTimeout(res, ms));
  const tries = n => `${n} ${n === 1 ? 'try' : 'tries'} left`;
  const RING = '<svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="3.5"/></svg>';

  // move to another page of the mock-up and keep the look it was opened with (theme, platform, screenshot mode)
  function go(href) {
    const [file, h = ''] = href.split('#');
    const q = new URLSearchParams(location.search);
    if (q.has('theme')) q.set('theme', root.dataset.theme);
    if (q.has('os')) q.set('os', root.dataset.os);
    const qs = q.toString();
    location.href = file + (qs ? '?' + qs : '') + (h ? '#' + h : '');
  }
  document.addEventListener('click', e => {
    const a = e.target.closest && e.target.closest('.window a[href]');
    if (!a || e.defaultPrevented || e.button || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    const href = a.getAttribute('href');
    if (!/^[\w-]+\.html(#[\w-]*)?$/.test(href)) return;
    e.preventDefault();
    go(href);
  });

  // a state the page reached by itself (wrong PIN, locked): show it in the address and in the preview bar
  function markState(h) {
    root.dataset.pinState = h;
    history.replaceState(null, '', h ? '#' + h : location.pathname + location.search);
    document.querySelectorAll('.pv .pvst a').forEach(a => a.classList.toggle('on', a.getAttribute('href') === '#' + h));
  }

  // mock-up only: the values to try, next to the state links of the preview bar (hidden in screenshots)
  function demoHint(html, title) {
    const pv = document.querySelector('.pv');
    if (!pv) return;
    const at = pv.querySelector('.pvst') || pv.querySelector('.name');
    if (!at) return;
    at.insertAdjacentHTML('afterend', `<span class="pvhint" title="Mock-up only. ${title}">${icon('keypad')}<span>${html}</span></span>`);
    if (window.RC_LAYOUT) window.RC_LAYOUT();   // on narrow screens the bar wraps: place the window below it again
  }

  // PINs that are too easy to guess: one digit repeated, runs (123456, 654321, 135791), repeated pairs or
  // triples (121212, 123123) and a few well-known choices
  const COMMON = ['112233', '123321', '147258', '147852', '159357', '159753', '258456', '789456', '741852', '852963',
    '963852', '102030', '010203', '111222', '000111', '654123', '121314'];
  function isSimple(p) {
    if (/^(\d)\1{5}$/.test(p)) return true;
    const d = [...p].map(Number);
    const steps = d.slice(1).map((x, i) => (x - d[i] + 10) % 10);
    if (steps.every(s => s === steps[0])) return true;
    if (p === p.slice(0, 2).repeat(3) || p === p.slice(0, 3).repeat(2)) return true;
    return COMMON.includes(p);
  }

  /* ---------- six digit boxes that act as one field ---------- */
  class Boxes {
    constructor(el, opt = {}) {
      this.el = el;
      this.opt = opt;
      this.v = [];
      this.err = false;
      this.busy = false;
      this.live = opt.live !== false;    // the group your typing goes to: its next box is highlighted
      const name = opt.label || 'PIN';
      // no maxlength: text that arrives without a key press (on-screen keyboards, dictation, autofill) can hold
      // several digits at once, and onInput hands them out over the boxes
      el.innerHTML = [1, 2, 3, 4, 5, 6].map(i => `<input type="password" inputmode="numeric" autocomplete="off"
        autocapitalize="off" spellcheck="false" aria-label="${name}, digit ${i} of 6">`).join('');
      this.ins = [...el.querySelectorAll('input')];
      el.addEventListener('keydown', e => this.onKey(e));
      el.addEventListener('paste', e => this.onPaste(e));
      el.addEventListener('input', e => this.onInput(e));
      // digits go in order: a click on any box lands on the box that takes the next digit
      el.addEventListener('focusin', e => { const a = this.ins[this.at()]; if (e.target !== a) a.focus({ preventScroll: true }); });
      el.addEventListener('mousedown', e => { if (e.target === el) { e.preventDefault(); this.focus(); } });
      this.draw();
    }
    get value() { return this.v.join(''); }
    get full() { return this.v.length === 6; }
    // the box for the next digit; after an error the next digit starts again in the first box
    at() { return this.err ? 0 : Math.min(this.v.length, 5); }
    focus() { this.ins[this.at()].focus({ preventScroll: true }); }
    draw() {
      const a = this.at();
      const next = this.live && !this.err && !this.busy && !this.el.classList.contains('good');
      this.ins.forEach((x, i) => {
        x.value = this.v[i] || '';
        x.classList.toggle('filled', i < this.v.length);
        x.classList.toggle('on', next && i === a);
        x.tabIndex = i === a ? 0 : -1;
        x.readOnly = this.busy;
      });
      if (this.el.contains(document.activeElement) && document.activeElement !== this.ins[a]) this.ins[a].focus({ preventScroll: true });
    }
    mark(kind = '') {
      this.err = kind === 'bad';
      this.el.classList.toggle('bad', kind === 'bad');
      this.el.classList.toggle('good', kind === 'good');
      this.draw();
    }
    set(digits) { this.v = String(digits).replace(/\D/g, '').slice(0, 6).split(''); this.mark(''); }
    setBusy(b) { this.busy = b; this.el.classList.toggle('busy', b); this.draw(); }
    setLive(b) { if (this.live !== b) { this.live = b; this.draw(); } }
    setMasked(m) { this.el.classList.toggle('masked', m); this.ins.forEach(x => { x.type = m ? 'password' : 'text'; }); }
    shake() {
      if (matchMedia('(prefers-reduced-motion: reduce)').matches) return;
      this.el.classList.remove('shake');
      void this.el.offsetWidth;
      this.el.classList.add('shake');
    }
    changed() { if (this.opt.onChange) this.opt.onChange(this.value); }
    done() { if (this.full && this.opt.onComplete) this.opt.onComplete(this.value); }
    put(d) {
      if (this.busy) return;
      if (this.err) { this.v = []; this.mark(''); }
      if (this.full) return;
      this.v.push(d);
      this.el.classList.remove('good');
      this.draw();
      this.changed();
      this.done();
    }
    back() {
      if (this.busy) return;
      if (this.err) { this.v = []; this.mark(''); this.changed(); return; }
      if (!this.v.length) { if (this.opt.onEmptyBack) this.opt.onEmptyBack(); return; }
      this.v.pop();
      this.el.classList.remove('good');
      this.draw();
      this.changed();
    }
    clear() { if (this.busy) return; this.v = []; this.mark(''); this.changed(); }
    reject(text) { if (this.opt.onReject) this.opt.onReject(text); }
    tell(k) { if (this.opt.onKey) this.opt.onKey(k); }
    onKey(e) {
      if (e.ctrlKey || e.metaKey || e.altKey) return;        // Ctrl+V and other shortcuts keep working
      const k = e.key;
      if (/^\d$/.test(k)) { e.preventDefault(); this.put(k); this.tell(k); }
      else if (k === 'Backspace' || k === 'Delete') { e.preventDefault(); this.back(); this.tell('back'); }
      else if (k === 'Escape') { if (this.v.length && !this.busy) { e.preventDefault(); this.clear(); } }
      else if (k.startsWith('Arrow') || k === 'Home' || k === 'End' || k === ' ') e.preventDefault();
      else if (k.length === 1) { e.preventDefault(); this.reject('A PIN has digits only.'); }
    }
    onPaste(e) {
      e.preventDefault();
      if (this.busy) return;
      const t = ((e.clipboardData && e.clipboardData.getData('text')) || '').replace(/[\s-]/g, '');
      if (!/^\d{1,6}$/.test(t)) { this.reject(/^\d+$/.test(t) ? 'That is more than 6 digits.' : 'Only digits can be pasted.'); return; }
      if (t.length === 6 || this.err) { this.v = []; this.mark(''); }
      for (const d of t) if (!this.full) this.v.push(d);
      this.el.classList.remove('good');
      this.draw();
      this.changed();
      this.done();
    }
    // typing that did not come through keydown (input methods, on-screen keyboards, drag and drop): take only
    // the new text, put the boxes back as they were and add its digits
    onInput(e) {
      const txt = typeof e.data === 'string' ? e.data : e.target.value;
      this.draw();
      const d = txt.replace(/\D/g, '');
      if (d.length === 6) { this.v = []; this.mark(''); }   // a whole PIN at once fills all six, as a paste does
      if (d) [...d].forEach(c => this.put(c));
      else if (txt) this.reject('A PIN has digits only.');
    }
  }

  /* ---------- pin.html: the lock screen ---------- */
  function lockScreen() {
    const st = window.RC.state();
    let left = st === 'wrong' ? 3 : TRIES;       // the "wrong" state is the screen after 2 wrong PINs
    let timer = 0;
    const form = $('#pinForm'), msg = $('#pinMsg'), btn = $('#unlockBtn'), pad = $('#keypad'), eye = $('#eyeBtn');
    const HINT = msg.innerHTML, BTN = btn.innerHTML;
    const say = (html, kind = '') => { msg.className = 'pinmsg' + (kind ? ' ' + kind : ''); msg.innerHTML = html; };
    const wrong = () => say(icon('alert') + `<span>Wrong PIN. ${tries(left)}, then you must sign in with your password.</span>`, 'err');
    // back to a calm line once you type again; after a wrong PIN it keeps the count
    const calm = () => (left < TRIES ? say(icon('info') + `<span>${tries(left)}, then you must sign in with your password.</span>`) : say(HINT));

    // "How your PIN is protected" (closes again when you click elsewhere, press Escape or type the PIN)
    const whyBtn = $('#whyBtn'), pop = $('#whyPop');
    const openWhy = v => { pop.hidden = !v; whyBtn.setAttribute('aria-expanded', String(v)); };
    whyBtn.addEventListener('click', () => openWhy(pop.hidden));
    document.addEventListener('mousedown', e => { if (!pop.hidden && !pop.contains(e.target) && !whyBtn.contains(e.target)) openWhy(false); });

    const boxes = new Boxes($('#pinBoxes'), {
      label: 'PIN',
      onChange: () => { openWhy(false); if (!boxes.err) calm(); },
      onComplete: () => { clearTimeout(timer); timer = setTimeout(() => { if (boxes.full && !boxes.err) submit(); }, 220); },
      onReject: text => say(icon('info') + `<span>${text}</span>`, 'warn'),
      onKey: k => press(k),
    });

    async function submit() {
      clearTimeout(timer);
      if (boxes.busy || left <= 0) return;
      if (boxes.err) { boxes.focus(); return; }
      if (!boxes.full) { say(icon('info') + '<span>Enter all 6 digits of your PIN.</span>', 'warn'); boxes.focus(); return; }
      boxes.setBusy(true);
      btn.innerHTML = spinner() + '<span>Checking…</span>';
      await wait(450);
      if (boxes.value === DEMO_PIN) {
        boxes.mark('good');
        const lk = $('#lockCard .lk');
        lk.classList.add('ok');
        lk.innerHTML = icon('unlock');
        say(icon('check') + '<span>PIN accepted. Opening Remote Connect…</span>', 'ok');
        btn.innerHTML = icon('unlock') + '<span>Unlocked</span>';
        setTimeout(() => go('sessions.html'), 750);
        return;
      }
      left -= 1;
      boxes.setBusy(false);
      btn.innerHTML = BTN;
      if (left <= 0) { lock(true); return; }
      boxes.mark('bad');
      boxes.shake();
      wrong();
      markState('wrong');
      boxes.focus();
    }

    function lock(live) {
      left = 0;
      clearTimeout(timer);
      boxes.setBusy(true);
      markState('locked');
      if (live) $('#signinBtn').focus();
    }

    // on-screen keypad; it keeps the focus in the boxes so the keyboard goes on working
    function press(k) {
      const b = pad.querySelector(`[data-key="${k}"]`);
      if (!b) return;
      b.classList.add('press');
      setTimeout(() => b.classList.remove('press'), 130);
    }
    pad.addEventListener('mousedown', e => { if (e.target.closest('.key')) e.preventDefault(); });
    pad.addEventListener('click', e => {
      const b = e.target.closest('.key');
      if (!b || b === eye) return;
      if (b.dataset.key === 'back') boxes.back(); else boxes.put(b.dataset.key);
      if (!boxes.busy) boxes.focus();
    });
    eye.addEventListener('click', () => {
      const show = eye.getAttribute('aria-pressed') !== 'true';
      boxes.setMasked(!show);
      eye.setAttribute('aria-pressed', String(show));
      eye.setAttribute('aria-label', show ? 'Hide PIN' : 'Show PIN');
      eye.title = show ? 'Hide PIN' : 'Show PIN';
      eye.innerHTML = icon(show ? 'eyeoff' : 'eye');
    });
    form.addEventListener('submit', e => { e.preventDefault(); submit(); });

    // digits typed while the focus is somewhere else on the screen still go into the PIN
    document.addEventListener('keydown', e => {
      if (e.key === 'Escape' && !pop.hidden) { e.preventDefault(); openWhy(false); whyBtn.focus(); return; }
      if (left <= 0 || e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey) return;
      const t = e.target;
      if (t.closest && t.closest('.digits')) return;
      if (!/^\d$/.test(e.key) && e.key !== 'Backspace') return;
      if (t.matches && t.matches('input, textarea, select, [contenteditable="true"]')) return;
      e.preventDefault();
      if (e.key === 'Backspace') boxes.back(); else boxes.put(e.key);
      press(e.key === 'Backspace' ? 'back' : e.key);
      if (!boxes.busy) boxes.focus();
    });

    if (st === 'locked') lock(false);
    else {
      if (st === 'wrong') { boxes.set('246801'); boxes.mark('bad'); wrong(); }
      boxes.focus();
    }
    demoHint('Demo PIN <b>246810</b>', 'The demo PIN 246810 unlocks; any other PIN counts as wrong.');
  }

  /* ---------- pin-new.html: a new PIN every 30 days, or the first PIN ---------- */
  function newPin() {
    const st = window.RC.state();
    const first = st === 'first';
    let left = TRIES, curOk = false, checking = false, saving = false;
    const form = $('#npForm'), save = $('#saveBtn'), showBtn = $('#showBtn'), done = $('#npDone'), rules = $('#rules');
    const msgs = { cur: $('#curMsg'), neu: $('#newMsg'), conf: $('#confMsg') };
    const say = (k, html = '', kind = '') => { msgs[k].className = 'pmsg' + (kind ? ' ' + kind : ''); msgs[k].innerHTML = html; };
    const ERR = {
      hist: 'One of your last 3 PINs. Choose another.',
      simple: 'Too easy to guess. Avoid repeats and runs.',
      match: "Doesn't match the new PIN. Type it again.",
    };

    const cur = first ? null : new Boxes($('#curBoxes'), {
      label: 'Current PIN',
      onChange: () => { curOk = false; if (!cur.err) say('cur'); updLive(); },
      onComplete: () => checkCur(),
      onReject: t => say('cur', icon('info') + t, 'warn'),
    });
    const neu = new Boxes($('#newBoxes'), {
      label: first ? 'PIN' : 'New PIN',
      onChange: () => {
        if (!neu.err) say('neu');
        if (conf.v.length && (conf.err || conf.el.classList.contains('good'))) { conf.mark(''); say('conf'); }
        paint();
      },
      onComplete: () => checkNew(),
      onEmptyBack: () => cur && cur.focus(),
      onReject: t => say('neu', icon('info') + t, 'warn'),
    });
    const conf = new Boxes($('#confBoxes'), {
      label: first ? 'Confirm PIN' : 'Confirm new PIN',
      onChange: () => { if (!conf.err) say('conf'); paint(); },
      onComplete: () => checkConf(),
      onEmptyBack: () => neu.focus(),
      onReject: t => say('conf', icon('info') + t, 'warn'),
    });
    const groups = [cur, neu, conf].filter(Boolean);

    // where typing goes: the group with the focus, else the first one that still needs digits
    const target = () => groups.find(g => g.el.contains(document.activeElement)) ||
      (cur && !curOk ? cur : (!neu.full || neu.err) ? neu : conf);
    const updLive = () => { const t = target(); groups.forEach(g => g.setLive(g === t)); };
    document.addEventListener('focusin', updLive);
    document.addEventListener('focusout', () => setTimeout(updLive));

    // the rules, live: '' not yet, 'ok', 'bad', 'wait' (comparing with the hashes of the last 3 PINs)
    function verdict() {
      const v = neu.value, full = neu.full;
      return {
        len: full ? 'ok' : '',
        hist: first ? null : !full ? '' : checking ? 'wait' : LAST_3.includes(v) ? 'bad' : 'ok',
        simple: !full ? '' : isSimple(v) ? 'bad' : 'ok',
        match: full && conf.full ? (conf.value === v ? 'ok' : 'bad') : '',
      };
    }
    function paint() {
      const r = verdict();
      for (const li of rules.children) {
        const s = r[li.dataset.rule];
        if (s === null || s === undefined) continue;
        li.className = s;
        li.querySelector('.ri').innerHTML = s === 'ok' ? icon('check') : s === 'bad' ? icon('x') : s === 'wait' ? spinner() : RING;
        li.querySelector('.sr').textContent = s === 'ok' ? ' (done)' : s === 'bad' ? ' (not met)' : s === 'wait' ? ' (checking)' : '';
      }
      updLive();
      return r;
    }
    const newOk = r => r.len === 'ok' && r.simple === 'ok' && (first || r.hist === 'ok');

    async function checkCur() {
      cur.setBusy(true);
      say('cur', spinner() + 'Checking…');
      await wait(380);
      cur.setBusy(false);
      if (cur.value === DEMO_PIN) {
        curOk = true;
        cur.mark('good');
        say('cur', icon('check') + 'Current PIN is correct.', 'ok');
        neu.focus();
        updLive();
        return;
      }
      left -= 1;
      if (left <= 0) {
        saving = true;   // nothing more can be done here: the lock screen asks for the password
        cur.mark('bad');
        groups.forEach(g => g.setBusy(true));
        say('cur', icon('alert') + 'Too many wrong PINs. Sign in with your password to continue.', 'err');
        setTimeout(() => go('pin.html#locked'), 1100);
        return;
      }
      cur.mark('bad');
      cur.shake();
      say('cur', icon('alert') + `Wrong PIN. ${tries(left)}, then you must sign in with your password.`, 'err');
    }

    async function checkNew() {
      if (!first) {   // the app hashes the new PIN with the salt of each of the last 3 and compares
        checking = true;
        paint();
        await wait(320);
        checking = false;
      }
      const r = paint();
      if (!neu.full) return;
      const bad = r.hist === 'bad' ? 'hist' : r.simple === 'bad' ? 'simple' : '';
      if (bad) { neu.mark('bad'); neu.shake(); say('neu', icon('alert') + ERR[bad], 'err'); return; }
      neu.mark('good');
      if (conf.full) checkConf(); else conf.focus();
    }

    function checkConf() {
      const r = paint();
      if (!conf.full || !neu.full) return;
      if (r.match === 'bad') { conf.mark('bad'); conf.shake(); say('conf', icon('alert') + ERR.match, 'err'); return; }
      conf.mark('good');
      say('conf', icon('check') + 'Both entries match.', 'ok');
      if (newOk(r) && (first || curOk)) save.focus();
    }

    form.addEventListener('submit', async e => {
      e.preventDefault();
      if (saving || checking) return;
      if (cur && !curOk) {
        if (!cur.err) say('cur', icon('info') + (cur.full ? 'Checking your current PIN…' : 'Enter your current PIN first.'), 'warn');
        cur.focus();
        return;
      }
      if (!neu.full) { say('neu', icon('info') + 'Enter all 6 digits.', 'warn'); neu.focus(); return; }
      const r = paint();
      if (!newOk(r)) { neu.focus(); return; }
      if (!conf.full) { say('conf', icon('info') + 'Type the new PIN again to confirm it.', 'warn'); conf.focus(); return; }
      if (r.match !== 'ok') { conf.focus(); return; }
      saving = true;
      groups.forEach(g => g.setBusy(true));
      form.querySelectorAll('.np-actions .btn.ghost').forEach(x => x.classList.add('off'));
      save.innerHTML = spinner() + '<span>Saving…</span>';
      await wait(600);
      groups.forEach(g => g.mark('good'));
      save.innerHTML = icon('check') + `<span>${first ? 'PIN created' : 'Saved'}</span>`;
      done.innerHTML = icon('check') + `<span>${first ? 'Opening Remote Connect…' : 'New PIN saved. Next change due Sat, Jan 16.'}</span>`;
      setTimeout(() => go('sessions.html'), 950);
    });

    showBtn.addEventListener('click', () => {
      const show = showBtn.getAttribute('aria-pressed') !== 'true';
      groups.forEach(g => g.setMasked(!show));
      showBtn.setAttribute('aria-pressed', String(show));
      showBtn.innerHTML = icon(show ? 'eyeoff' : 'eye') + `<span>${show ? 'Hide' : 'Show'} PINs</span>`;
    });

    // digits typed while the focus is elsewhere go to the first box that still needs them
    document.addEventListener('keydown', e => {
      if (saving || e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || !/^\d$/.test(e.key)) return;
      const t = e.target;
      if (t.closest && t.closest('.digits')) return;
      if (t.matches && t.matches('input, textarea, select, [contenteditable="true"]')) return;
      e.preventDefault();
      const g = target();
      g.focus();
      g.put(e.key);
    });

    paint();
    updLive();
    if (st === 'reused') {
      cur.set(DEMO_PIN);
      cur.mark('good');
      curOk = true;
      say('cur', icon('check') + 'Current PIN is correct.', 'ok');
      neu.set(LAST_3[1]);
      neu.mark('bad');
      say('neu', icon('alert') + ERR.hist, 'err');
      paint();
      neu.focus();
    } else groups[0].focus();
    updLive();
    if (!first) demoHint('Demo PIN <b>246810</b>', 'Current PIN 246810. PINs used before: 135790 and 802461, so they count as one of your last 3.');
  }

  document.addEventListener('rc:ready', () => (page === 'pin' ? lockScreen : newPin)());
})();
