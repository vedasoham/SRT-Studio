/* Remote Connect — start-up pages, v2: shared look and form helpers for Sign up, Sign in, Forgot password and Reset password.
   Used only by signup.html, signin.html, forgot.html and reset.html. Load order (all defer):
   pages.js, ../assets/mock.js, auth.js, shell.js; page code waits for 'rc:ready'.
   - Adds the CSS the four pages share as <style id="auth-css"> right after fusion.css (a page's own <style> still wins).
   - window.RCA: the 8 security questions, password strength and rules, show/hide password, Caps Lock hint, forms that
     check inline and submit with Enter, live steps (#hash), countdowns, code boxes, busy buttons and a mock clock.
   Mock-up only: nothing is sent anywhere. So that the four pages agree, Sign up keeps the username, the email, the 2 chosen
   questions and stand-in fingerprints of each answer and of the recovery code in localStorage (keys rc-auth-*). The real
   app keeps the password, the PIN and the answers only as salted Argon2id hashes, and doesn't keep the recovery code. */
(() => {
  'use strict';

  /* ---------- shared CSS ---------- */
  const CSS = `
/* layout: .auth (container auth) and .auth-main (container authm) are size containers set in fusion.css,
   with the brand panel's sizes and the named steps; this file adds what only these four pages need */
.auth-main > .view { display: flex; flex-direction: column; align-items: center; gap: 14px; width: 100%; }
.auth-foot { width: min(460px, 100%); line-height: 1.5; }
.auth-foot.sec { display: flex; align-items: flex-start; gap: 8px; text-align: left; }
.auth-foot.sec .ic { flex: none; width: 15px; height: 15px; margin-top: 1px; color: var(--ok); }
.auth-card h1:focus { outline: none; }
.auth-card .lead b { color: var(--text); font-weight: 700; }
.auth-brand h2, .auth-card h1, .auth-card .lead { text-wrap: balance; }
.auth-card .hint, .auth-foot, .banner .txt, .auth-brand .pts { text-wrap: pretty; }
.auth-card.center { text-align: center; }
.auth-card.center .hero-ic { margin-inline: auto; }
.sr { position: absolute; width: 1px; height: 1px; margin: -1px; padding: 0; border: 0; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }


/* fields: label rows, strength, rules, show/hide, Caps Lock */
.lbl-row { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; }
.lbl-row .link { font-size: 12px; }
.str-l { font-size: 11.5px; font-weight: 700; }
.str-l.s1 { color: var(--err); }
.str-l.s2 { color: var(--warn); }
.str-l.s3, .str-l.s4 { color: var(--ok); }
.match, .caps { display: inline-flex; align-items: center; gap: 4px; font-size: 11.5px; font-weight: 700; }
.match { color: var(--ok); }
.caps { color: var(--warn); }
.match .ic, .caps .ic { width: 13px; height: 13px; stroke-width: 2.4; }
.field .strength { margin-top: 2px; }
.field .rules { grid-template-columns: repeat(2, minmax(max-content, 1fr)); gap: 3px 14px; margin: 0; }
.rules li { min-width: 0; }
.rules .rk { display: inline-grid; place-items: center; width: 13px; height: 13px; flex: none; }
.rules .rk:empty::before { content: ""; width: 5px; height: 5px; border-radius: 50%; background: currentColor; opacity: .55; }
.rules .rk .ic { stroke-width: 2.6; }
button.iconbtn { border: 0; padding: 0; background: transparent; font: inherit; }
.inp-wrap .iconbtn:hover { color: var(--text); }
.inp:disabled { opacity: .6; cursor: not-allowed; }

/* banners, countdown, big status icon */
.banner { display: flex; align-items: flex-start; gap: 10px; margin: 0 0 18px; padding: 11px 12px; border-radius: 12px;
  background: var(--accent-soft); color: var(--text); font-size: 12.5px; line-height: 1.45; }
.banner > .ic { flex: none; width: 18px; height: 18px; margin-top: 1px; color: var(--accent-text); }
.banner .txt { flex: 1; min-width: 0; }
.banner b { display: block; font-size: 13px; }
.timer { flex: none; align-self: center; display: inline-flex; align-items: center; gap: 5px; height: 26px; padding: 0 10px; border-radius: 99px;
  background: var(--surface); border: 1px solid var(--border); color: var(--accent-text); font: 700 12px var(--mono);
  font-variant-numeric: tabular-nums; white-space: nowrap; }
.timer .ic { width: 13px; height: 13px; }
.timer.low { color: var(--warn); }
.hero-ic { display: grid; place-items: center; width: 54px; height: 54px; margin: 0 0 14px; border-radius: 16px;
  background: var(--accent-soft); color: var(--accent-text); }
.hero-ic .ic { width: 26px; height: 26px; }
.hero-ic.ok { background: var(--ok-soft); color: var(--ok); }
.hero-ic.warn { background: var(--warn-soft); color: var(--warn); }
.auth-card .note-err, .auth-card .note-warn, .auth-card .note-ok { margin-bottom: 14px; }

/* buttons */
.auth-card .btn .ic { width: 16px; height: 16px; }
.btn-row { display: flex; gap: 10px; }
.btn-row .btn { height: 42px; padding: 0 16px; font-size: 14px; justify-content: center; }
.btn-row .btn.primary { flex: 1; }
.btn.busy { pointer-events: none; }
.spin { flex: none; width: 14px; height: 14px; border-radius: 50%; border: 2px solid currentColor; border-right-color: transparent;
  animation: rca-spin .75s linear infinite; }
@keyframes rca-spin { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) { .spin { animation-duration: 2.4s; } }

/* window sizes: short windows (1280 x 720, 1366 x 768): tighter spacing, so the whole card stays in view.
   (.auth, not .auth-main: a container can't query itself, and .auth-main's own padding changes here) */
@container auth (max-height: 700px) {
  .auth-main { padding: 12px 24px; gap: 10px; }
  .auth-main > .view { gap: 10px; }
  .auth-card { padding: 20px 26px; }
  .auth-card .lead { margin-bottom: 12px; }
  .auth-card .field { margin-bottom: 10px; gap: 4px; }
  .auth-card .inp { height: 36px; }
  .auth-card .btn.block, .btn-row .btn { height: 40px; }
  .steps { margin-bottom: 12px; }
  .banner { margin-bottom: 12px; padding: 9px 12px; }
  .hero-ic { width: 46px; height: 46px; margin-bottom: 10px; }
}
/* shorter still (a 1024 x 700 window, or 1440 x 880 at a 130 % interface size): a little less air again */
@container auth (max-height: 620px) {
  .auth-main { padding-block: 8px; }
  .auth-main > .view { gap: 8px; }
  .auth-card { padding: 18px 24px; }
  .auth-card .lead { margin-bottom: 10px; }
  .auth-card .field { margin-bottom: 8px; }
  .steps { margin-bottom: 10px; }
}
/* big screens (1920 x 1080, 2560 x 1440): the form grows, at the same steps as the PIN card */
@container authm (min-width: 1000px) and (min-height: 860px) {
  .auth-main > * { zoom: 1.15; }
}
@container authm (min-width: 1400px) and (min-height: 1200px) {
  .auth-main > * { zoom: 1.3; }
}
`;
  const style = document.createElement('style');
  style.id = 'auth-css';
  style.textContent = CSS;
  const fusionCss = document.querySelector('link[href$="fusion.css"]');
  if (fusionCss) fusionCss.after(style); else document.head.append(style);

  const RCA = window.RCA = {};
  const icon = (name, cls) => window.RC.icon(name, cls);

  /* ---------- the account (sample values, shared by the four pages) ---------- */
  RCA.QUESTIONS = [
    'What was the name of your first pet?',
    'What was the first concert you went to?',
    'What is the name of the street you grew up on?',
    'What was the make and model of your first car?',
    'What was your childhood nickname?',
    'What is the middle name of your oldest sibling?',
    'What was the name of your first teacher?',
    'In what city did your parents meet?',
  ];
  // answers are compared without capitals and extra spaces
  RCA.norm = s => String(s == null ? '' : s).normalize('NFKC').trim().replace(/\s+/g, ' ').toLowerCase();
  // stand-in fingerprint so the mock can tell a right answer from a wrong one; the app stores a salted Argon2id hash
  RCA.fp = s => {
    let h = 0x811c9dc5;
    for (const ch of RCA.norm(s)) { h ^= ch.codePointAt(0); h = Math.imul(h, 0x01000193) >>> 0; }
    return h.toString(36);
  };
  const SAMPLE = { user: 'you', email: 'you@example.com', q: [0, 7], answers: ['Biscuit', 'Porto'] };
  RCA.SAMPLE = SAMPLE;
  RCA.account = () => {
    const get = k => (window.RC.store ? window.RC.store.get('rc-auth-' + k) : null);
    let saved = null;
    try { saved = JSON.parse(get('q') || 'null'); } catch { saved = null; }
    const ok = !!saved && Array.isArray(saved.i) && saved.i.length === 2 && saved.i[0] !== saved.i[1] &&
      saved.i.every(n => Number.isInteger(n) && n >= 0 && n < RCA.QUESTIONS.length) && Array.isArray(saved.fp) && saved.fp.length === 2;
    return {
      user: get('user') || SAMPLE.user,
      email: get('email') || SAMPLE.email,
      q: ok ? saved.i : SAMPLE.q,
      fp: ok ? saved.fp : SAMPLE.answers.map(RCA.fp),
      sample: !ok,
    };
  };
  RCA.saveAccount = a => {
    const s = window.RC.store;
    s.set('rc-auth-user', a.user);
    s.set('rc-auth-email', a.email);
    s.set('rc-auth-q', JSON.stringify({ i: a.q, fp: a.fp }));
  };

  /* ---------- the printed recovery code ----------
     24 characters in 6 groups of 4, from Crockford's Base32 (0–9 and A–Z without I, L, O, U): 120 random bits.
     Typing is forgiving: capitals, dashes and spaces don't matter, O counts as 0, and I or L as 1.
     The app never stores the code: it only opens a locked copy of the vault key (wrap D), and only for a password reset.
     The mock keeps a stand-in fingerprint (rc-auth-code) so Forgot password can tell the newest code from an old one. */
  const B32 = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';
  RCA.CODE_LEN = 24;
  RCA.SAMPLE_CODE = '7KQ4-M9TX-2HDP-WN6R-C8JF-3VYB';   // the mock's code at sign-up; the app makes a new random one
  RCA.normCode = s => String(s == null ? '' : s).toUpperCase().replace(/[\s-]+/g, '').replace(/O/g, '0').replace(/[IL]/g, '1');
  RCA.badCodeChars = s => RCA.normCode(s).replace(new RegExp(`[${B32}]`, 'g'), '');
  RCA.fmtCode = s => RCA.normCode(s).replace(/(.{4})(?=.)/g, '$1-');
  RCA.newCode = () => RCA.fmtCode([...crypto.getRandomValues(new Uint8Array(RCA.CODE_LEN))].map(b => B32[b & 31]).join(''));
  RCA.codeFp = s => RCA.fp(RCA.normCode(s));
  RCA.saveCode = code => window.RC.store.set('rc-auth-code', RCA.codeFp(code));
  RCA.codeOk = s => s.length > 0 && RCA.codeFp(s) === ((window.RC.store && window.RC.store.get('rc-auth-code')) || RCA.codeFp(RCA.SAMPLE_CODE));
  // a code field: upper-case, dashes every 4 characters, the caret stays after the same character
  RCA.codeInput = inp => {
    inp.addEventListener('input', () => {
      const v = inp.value, at = inp.selectionStart == null ? v.length : inp.selectionStart;
      const before = v.slice(0, at).toUpperCase().replace(/[^0-9A-Z]/g, '').length;
      const raw = v.toUpperCase().replace(/[^0-9A-Z]/g, '').slice(0, RCA.CODE_LEN);
      const out = raw.replace(/(.{4})(?=.)/g, '$1-');
      if (out === v) return;
      inp.value = out;
      const pos = Math.min(out.length, before + Math.floor(Math.max(0, before - 1) / 4));
      inp.setSelectionRange(pos, pos);
    });
  };
  RCA.mask = email => { const [l = '', d = ''] = String(email).split('@'); return `${l.slice(0, 1)}•••@${d}`; };
  RCA.isEmail = s => /^[^\s@]+@[^\s@.]+(\.[^\s@.]+)+$/.test(String(s).trim());

  /* ---------- passwords: rules and strength ---------- */
  // a short stand-in for the list of leaked passwords the app ships with
  const COMMON = new Set(('password passw0rd password1 mypassword 123456 1234567 12345678 123456789 1234567890 123123 654321 111111 000000 ' +
    'qwerty qwerty123 qwertyuiop asdfgh asdfghjkl zxcvbnm 1q2w3e4r 1qaz2wsx qazwsx abc123 letmein welcome welcome123 iloveyou ' +
    'admin administrator root toor login guest default changeme secret test testing monkey dragon football baseball soccer ' +
    'hockey sunshine princess master shadow superman batman trustno1 starwars whatever freedom hello charlie pokemon computer ' +
    'internet summer winter spring autumn remoteconnect remote connect').split(' '));
  const LEET = { 0: 'o', 1: 'i', 3: 'e', 4: 'a', 5: 's', 7: 't', 8: 'b', '@': 'a', $: 's', '!': 'i', '|': 'l' };
  const isRun = s => {   // 123456789012, abcdefghijkl, backwards too
    if (s.length < 6) return false;
    const d = s.charCodeAt(1) - s.charCodeAt(0);
    if (Math.abs(d) !== 1) return false;
    for (let k = 2; k < s.length; k++) {
      const step = s.charCodeAt(k) - s.charCodeAt(k - 1);
      const wrap = (d === 1 && s[k - 1] === '9' && s[k] === '0') || (d === -1 && s[k - 1] === '0' && s[k] === '9');
      if (step !== d && !wrap) return false;
    }
    return true;
  };
  RCA.isCommon = pw => {
    const low = String(pw).toLowerCase();
    if (!low) return false;
    if (/^(.{1,4})\1+$/.test(low) || isRun(low)) return true;
    const core = low.replace(/^[\d\W_]+|[\d\W_]+$/g, '');          // Password2024! -> password
    const leet = core.replace(/[0134578@$!|]/g, c => LEET[c]);    // p@ssw0rd -> password
    return [low, core, leet].some(w => COMMON.has(w) || (/^(.+)\1$/.test(w) && COMMON.has(w.slice(0, w.length / 2))));
  };
  // 1 too weak, 2 fair, 3 good, 4 strong (a rough guess from length, variety and repeats)
  RCA.strength = pw => {
    if (!pw) return 0;
    if (RCA.isCommon(pw)) return 1;
    let pool = 0;
    if (/[a-z]/.test(pw)) pool += 26;
    if (/[A-Z]/.test(pw)) pool += 26;
    if (/\d/.test(pw)) pool += 10;
    if (/[^A-Za-z\d]/.test(pw)) pool += 33;
    const seen = {};
    let eff = 0;
    for (const ch of pw) { seen[ch] = (seen[ch] || 0) + 1; eff += seen[ch] > 2 ? 0.4 : 1; }
    let bits = eff * Math.log2(Math.max(pool, 2));
    if ([...pw].length < 12) bits = Math.min(bits, 55);
    return bits < 40 ? 1 : bits < 60 ? 2 : bits < 80 ? 3 : 4;
  };
  RCA.rules = (pw, ctx = {}) => {
    const low = pw.toLowerCase();
    const email = String(ctx.email || '').trim().toLowerCase();
    const ids = [ctx.user, email, email.split('@')[0]].map(x => String(x || '').trim().toLowerCase()).filter(x => x.length >= 3);
    return {
      len: [...pw].length >= 12,
      id: !ids.some(x => low.includes(x)),
      common: !RCA.isCommon(pw),
      recent: !(ctx.recent || []).includes(pw),   // the app compares with the hashes of your last passwords
    };
  };
  const STRENGTH = ['', 'Too weak', 'Fair', 'Good', 'Strong'];
  /* A new-password pair: paints the meter, the rules (only those listed in the <ul>) and "Matches".
     check({all, touched}) returns errors for the fields named pw and pw2 (true = mark bad, the rules say why). */
  RCA.pwgroup = ({ pw, pw2, meter, label, rules, match, ctx }) => ({
    check({ all, touched }) {
      const v = pw.value;
      const res = RCA.rules(v, ctx ? ctx() : {});
      const listed = r => !!rules.querySelector(`li[data-r="${r}"]`);
      let score = RCA.strength(v);
      // easy to guess for someone who knows you: never shown as better than Fair
      if (!res.id || (listed('recent') && !res.recent)) score = Math.min(score, 2);
      meter.className = 'strength' + (v ? ' s' + score : '');
      label.textContent = STRENGTH[v ? score : 0];
      label.className = 'str-l' + (v ? ' s' + score : '');
      const shown = all || touched.has('pw');
      let ok = true;
      rules.querySelectorAll('li[data-r]').forEach(li => {
        const pass = res[li.dataset.r];
        if (!pass) ok = false;
        const st = !v ? '' : li.dataset.r === 'len' ? (pass ? 'ok' : shown ? 'bad' : '')
          : (v.length < 6 && !shown) ? '' : pass ? 'ok' : 'bad';
        if (li.dataset.st === st) return;
        li.dataset.st = st;
        li.className = st;
        li.querySelector('.rk').innerHTML = st ? icon(st === 'ok' ? 'check' : 'x') + `<span class="sr">${st === 'ok' ? 'Done: ' : 'Not yet: '}</span>` : '';
      });
      const w = pw2.value, same = !!w && w === v;
      if (match) match.hidden = !(same && ok);
      return {
        pw: !v ? 'Choose a password.' : ok ? '' : true,
        pw2: !w ? 'Type the password again.' : same ? '' : "The passwords don't match.",
      };
    },
  });

  /* ---------- small field helpers ---------- */
  // one button shows or hides every password field it is given (one control, one place)
  RCA.eye = (btn, inputs) => {
    const set = show => {
      inputs.forEach(i => { i.type = show ? 'text' : 'password'; });
      btn.innerHTML = icon(show ? 'eyeoff' : 'eye');
      btn.title = (show ? 'Hide ' : 'Show ') + (inputs.length > 1 ? 'passwords' : 'password');
      btn.setAttribute('aria-label', btn.title);
      btn.setAttribute('aria-pressed', String(show));
    };
    btn.addEventListener('mousedown', e => e.preventDefault());   // keep the caret in the field
    btn.addEventListener('click', () => set(inputs[0].type === 'password'));
    set(false);
    return set;
  };
  RCA.caps = (inputs, el) => {
    const upd = e => { if (e.getModifierState) el.hidden = !e.getModifierState('CapsLock'); };
    inputs.forEach(i => {
      i.addEventListener('keydown', upd);
      i.addEventListener('keyup', upd);
      i.addEventListener('blur', () => { el.hidden = true; });
    });
  };
  // show or clear a field's error; msg true marks the field without a message
  RCA.err = (field, msg) => {
    if (!field) return;
    const text = typeof msg === 'string' ? msg : '';
    field.classList.toggle('bad', !!msg);
    const em = field.querySelector('.err-msg');
    if (em) { em.textContent = text; em.hidden = !text; }
    field.querySelectorAll('.help').forEach(h => { h.hidden = !!text; });
    field.querySelectorAll('.inp').forEach(i => i.setAttribute('aria-invalid', msg ? 'true' : 'false'));
  };

  /* A form that checks itself: errors show once a field was edited and left (or after a submit try); the submit
     button stays disabled until everything is valid; Enter in any field submits, or shows what is missing.
     check({all, touched}) returns { fieldName: 'message' | true | '' } for the .field[data-f] blocks;
     blocked() (optional) keeps the button disabled without marking any field. */
  RCA.form = (form, { check, submit, blocked }) => {
    const dirty = new Set(), touched = new Set();
    const st = { all: false, touched };
    const btn = form.querySelector('button[type="submit"]');
    const keyOf = el => { const f = el && el.closest ? el.closest('.field[data-f]') : null; return f ? f.dataset.f : null; };
    const paint = () => {
      const errs = check(st) || {};
      let ok = true;
      form.querySelectorAll('.field[data-f]').forEach(f => {
        const k = f.dataset.f, msg = errs[k] || '';
        if (msg) ok = false;
        RCA.err(f, st.all || touched.has(k) ? msg : '');
      });
      if (blocked && blocked()) ok = false;   // e.g. no tries left: nothing to fix, nothing to send
      if (btn && !btn.classList.contains('busy')) btn.disabled = !ok;
      return ok;
    };
    form.addEventListener('input', e => { const k = keyOf(e.target); if (k) dirty.add(k); paint(); });
    form.addEventListener('change', e => { const k = keyOf(e.target); if (k && e.target.tagName === 'SELECT') touched.add(k); paint(); });
    form.addEventListener('focusout', e => { const k = keyOf(e.target); if (k && dirty.has(k) && !touched.has(k)) { touched.add(k); paint(); } });
    const go = () => {
      if (btn && btn.classList.contains('busy')) return;
      st.all = true;
      if (paint()) { submit(btn); return; }
      const bad = form.querySelector('.field.bad .inp:not([disabled])');
      if (bad) bad.focus();
    };
    form.addEventListener('submit', e => { e.preventDefault(); go(); });
    form.addEventListener('keydown', e => {
      if (e.key === 'Enter' && !e.isComposing && e.target.matches('input:not([type="checkbox"]):not([type="radio"])')) { e.preventDefault(); go(); }
    });
    paint();
    return { paint, go };
  };

  /* ---------- steps inside one page (#hash), countdowns, code boxes, busy buttons ---------- */
  // shows the <section data-view="name"> for the current #hash and keeps the preview bar's state buttons in step
  RCA.views = (names, onShow) => {
    let cur = null;
    const show = () => {
      const s = names.includes(window.RC.state()) ? window.RC.state() : names[0];
      if (s === cur) return;
      const prev = cur;
      cur = s;
      document.querySelectorAll('.auth-main [data-view]').forEach(v => { v.hidden = v.dataset.view !== s; });
      document.querySelectorAll('.pv .pvst a').forEach(a => a.classList.toggle('on', a.getAttribute('href') === '#' + s));
      if (onShow) onShow(s, prev);
    };
    addEventListener('hashchange', show);
    addEventListener('popstate', show);
    show();
    return { go: s => { if (window.RC.state() !== s) location.hash = s; else show(); }, get cur() { return cur; } };
  };
  // where the caret goes: on opening, the first field; after a step change, the first empty field, or else the heading
  RCA.focusIn = (view, opening) => {
    if (!view) return;
    const fields = [...view.querySelectorAll('.inp:not([disabled]), .digits input')];
    const t = opening ? fields[0] : fields.find(i => !i.value) || view.querySelector('h1');
    if (t) t.focus({ preventScroll: true });
  };
  RCA.mmss = s => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
  RCA.countdown = (secs, tick, end) => {
    const t0 = Date.now();
    let last = -1, timer = null;
    const left = () => Math.max(0, secs - Math.floor((Date.now() - t0) / 1000));
    const run = () => {
      const l = left();
      if (l === last) return;
      last = l;
      tick(l);
      if (!l) { clearInterval(timer); timer = null; if (end) end(); }
    };
    timer = setInterval(run, 250);
    run();
    return { stop() { clearInterval(timer); timer = null; }, left };
  };
  // the mock's clock: Thursday Dec 17, 2026, 18:42 when the page opened
  const T0 = Date.now(), NOW0 = new Date(2026, 11, 17, 18, 42, 0).getTime();
  RCA.now = () => NOW0 + (Date.now() - T0);
  RCA.hhmm = t => { const d = new Date(t); return `${d.getHours()}:${String(d.getMinutes()).padStart(2, '0')}`; };
  // digit boxes (.digits > input): digits only, moves on by itself, Backspace and arrows go back, paste fills them all
  RCA.digits = (box, onChange) => {
    const ins = [...box.querySelectorAll('input')];
    const val = () => ins.map(i => i.value).join('');
    const paint = () => {
      ins.forEach(i => i.classList.toggle('has', !!i.value));
      box.classList.remove('bad', 'good');
      if (onChange) onChange(val());
    };
    const fill = (from, text) => {
      const ds = String(text).replace(/\D/g, '').split('');
      let k = from;
      while (ds.length && k < ins.length) ins[k++].value = ds.shift();
      ins[Math.min(k, ins.length - 1)].focus();
      paint();
    };
    ins.forEach((inp, k) => {
      inp.setAttribute('inputmode', 'numeric');
      inp.setAttribute('autocomplete', k ? 'off' : 'one-time-code');
      inp.addEventListener('input', () => {
        const d = inp.value.replace(/\D/g, '');
        if (d.length > 1) { inp.value = ''; fill(k, d); return; }
        inp.value = d;
        if (d && k < ins.length - 1) ins[k + 1].focus();
        paint();
      });
      inp.addEventListener('keydown', e => {
        if (e.key === 'Backspace' && !inp.value && k) { e.preventDefault(); ins[k - 1].value = ''; ins[k - 1].focus(); paint(); }
        else if (e.key === 'ArrowLeft' && k) { e.preventDefault(); ins[k - 1].focus(); }
        else if (e.key === 'ArrowRight' && k < ins.length - 1) { e.preventDefault(); ins[k + 1].focus(); }
      });
      inp.addEventListener('paste', e => { e.preventDefault(); fill(k, (e.clipboardData || window.clipboardData).getData('text')); });
      inp.addEventListener('focus', () => inp.select());
    });
    return { val, inputs: ins, clear() { ins.forEach(i => { i.value = ''; }); paint(); ins[0].focus(); } };
  };
  // a button that is working: spinner + text; returns a function that puts it back
  RCA.busy = (btn, text) => {
    if (!btn) return () => {};
    const html = btn.innerHTML;
    btn.classList.add('busy');
    btn.setAttribute('aria-busy', 'true');
    btn.innerHTML = `<span class="spin" aria-hidden="true"></span>${window.RC.esc(text)}`;
    return () => { btn.classList.remove('busy'); btn.removeAttribute('aria-busy'); btn.innerHTML = html; };
  };
})();
