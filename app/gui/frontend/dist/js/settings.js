'use strict';
// Settings: Account & sign-in, PIN & lock, Appearance, Terminal, Connections, Files & transfers, Notes & data. App settings are kept in
// the vault (so the idle lock can't be turned off by editing a file); the theme is also mirrored to
// localStorage so the start-up pages can use it before the vault opens.
(() => {
  const { $, api, h, icon, toast, dialog, field, fieldErr, clearErrs, formMsg, pwInput, digitBoxes, seg, toggle, busy } = RC;
  const T = RC.settings = {};
  let section = 'account';
  let acct = null;      // AccountView
  let activity = [];    // recent account lines

  // ---------- app settings ----------
  let saveTimer = 0, saving = Promise.resolve();
  T.setPrefs = (part) => {
    const p = Object.assign({}, RC.state.prefs || {}, part);
    RC.state.prefs = p;
    if ('theme' in part) RC.applyTheme(p.theme);
    if (['fontSize', 'scrollback', 'cursor', 'cursorBlink'].some((k) => k in part)) RC.sessions.applyPrefs();
    clearTimeout(saveTimer);
    saveTimer = setTimeout(() => {
      saving = saving.then(async () => {
        if (!RC.state.unlocked) return;
        try {
          const stored = await api().SavePrefs(RC.state.prefs);
          // the stored values were put in range; keep any change made since this save started
          for (const k of Object.keys(stored)) if (!(k in part) || RC.state.prefs[k] === p[k]) RC.state.prefs[k] = stored[k];
        } catch (e) { toast('Settings couldn\'t be saved: ' + e, 'err'); }
      });
    }, 350);
  };
  T.flush = () => { if (saveTimer) { clearTimeout(saveTimer); saveTimer = 0; return api().SavePrefs(RC.state.prefs).catch(() => {}); } return saving; };

  // ---------- the page ----------
  const NAV = [
    ['Security', [['account', 'user', 'Account & sign-in'], ['pin', 'lock', 'PIN & lock']]],
    ['App', [['appearance', 'sun', 'Appearance'], ['terminal', 'terminal', 'Terminal'], ['connections', 'link', 'Connections'], ['files', 'folder', 'Files & transfers'], ['data', 'hdd', 'Notes & data']]],
  ];
  T.open = (sec) => { if (sec) section = sec; RC.shell.go('settings'); };
  T.render = async () => {
    const pg = $('pg-settings');
    let nav = pg.querySelector('.set-nav');
    if (!nav) {
      nav = h('nav', { class: 'set-nav', 'aria-label': 'Settings' });
      pg.replaceChildren(h('div', { class: 'set-layout' }, nav, h('div', { class: 'set-main' })));
    }
    nav.replaceChildren(h('div', { class: 'side-h', style: 'padding-left:16px' }, 'Settings'));
    for (const [grp, items] of NAV) {
      nav.append(h('div', { class: 'label', text: grp }));
      for (const [id, ic, name] of items) {
        nav.append(h('button', { type: 'button', class: section === id ? 'on' : '', onclick: () => { section = id; T.render(); } }, icon(ic), h('span', { text: name }),
          id === 'account' && acct && !acct.mail ? h('span', { class: 'warn-dot', title: 'Reset email not set' }) : null));
      }
    }
    nav.append(h('div', { class: 'foot' }, 'Settings are kept in the vault, in ', h('span', { class: 'mono', text: RC.plat.os === 'windows' ? RC.plat.dataDir : '~/.local/share/srt-studio' }), '.'));
    await refresh();
    draw();
  };
  async function refresh() {
    try { acct = await api().Account(); } catch (_) { acct = null; }
    try { activity = (await api().Activity(60)) || []; } catch (_) { activity = []; }
    RC.shell.mailBadge(acct ? !!acct.mail : true);
  }
  T.refresh = async () => { await refresh(); if (!$('pg-settings').hidden) draw(); };
  function draw() {
    const main = $('pg-settings').querySelector('.set-main');
    if (!acct) { main.replaceChildren(h('p', { class: 'none', text: 'Settings can\'t be read now.' })); return; }
    const top = main.scrollTop;
    main.replaceChildren(...({ account, pin, appearance, terminal, connections, files, data }[section] || account)());
    main.scrollTop = top;
  }

  const card = (title, ic, kids, end) => h('div', { class: 'card' }, h('div', { class: 'cardh' }, icon(ic), h('span', { text: title }), end ? h('span', { class: 'end' }, end) : null), kids);
  const srow = (title, sub, end, cls) => h('div', { class: 'srow' + (cls ? ' ' + cls : '') }, h('div', { class: 'meta' }, h('b', { text: title }), sub ? h('small', {}, sub) : null), end ? h('div', { class: 'end' }, end) : null);
  const btn = (text, ic, fn, cls) => h('button', { type: 'button', class: 'btn ' + (cls || ''), onclick: fn }, ic ? icon(ic) : null, text);
  const daysLeft = (ms) => Math.max(0, Math.ceil((ms - Date.now()) / 86400000));

  // ======================================================================
  // Account & sign-in
  // ======================================================================
  function account() {
    const a = acct;
    const initial = (a.user || 'Y').trim().charAt(0).toUpperCase() || 'Y';
    const acc = card('Account', 'user', [
      h('div', { class: 'who-row' }, h('span', { class: 'avatar', text: initial }), h('div', {}, h('b', { text: a.user }), h('small', {}, a.email, ' · sign-in ID')),
        h('span', { class: 'end' }, btn('Change email', 'mail', changeEmail))),
      srow('Password', a.pwChanged ? `Last changed ${RC.ago(a.pwChanged)} · ${RC.day(a.pwChanged)}` : 'Set at sign-up', btn('Change password', 'lock', changePassword)),
      srow('Security questions', '2 chosen from a list of 8 · asked before a reset link is sent', btn('Change questions', 'question', changeQuestions)),
      h('div', { class: 'qlist' }, a.questions.map((q, i) => h('div', { class: 'qrow' }, h('span', { class: 'n', text: String(i + 1) }), h('span', { class: 'grow', text: q }),
        h('span', { class: 'hint' }, icon('lock'), ' Answer hidden')))),
      srow('Recovery code', `${a.codeMade ? 'Printed ' + RC.day(a.codeMade) : 'Printed at sign-up'} · stands in for your 2 answers in a reset`, btn('Print a new code', 'printer', newCode)),
    ]);
    const m = a.mail;
    const mailBadge = !m ? h('span', { class: 'badge warn', text: 'Not set up' }) : m.tested ? h('span', { class: 'badge ok', text: 'Works' }) : h('span', { class: 'badge warn', text: 'Not tested' });
    const mailKids = [h('div', { class: 'card-b' }, h('p', { text: 'Forgot your password? Type your email, answer your 2 security questions or type your printed recovery code, and a reset link is emailed to you. Links work once and stop after 15 minutes.' }),
      !m ? h('div', { class: 'note-warn' }, icon('alert'), h('div', {}, h('b', { text: 'Not set up yet: a forgotten password can\'t be reset on this computer.' }),
        h('p', { text: 'The email is sent from a mail account you choose (for Gmail, with an app password). It is set up only here, while you are signed in.' })))
        : h('dl', { class: 'mailkv' },
          h('dt', { text: 'Sent through' }), h('dd', { class: 'mono', text: `${m.host}:${m.port} · ${m.security === 'tls' ? 'SSL/TLS' : 'STARTTLS'}` }),
          h('dt', { text: 'Sent from' }), h('dd', { text: m.from || m.user }),
          h('dt', { text: 'Mail password' }), h('dd', { text: 'In the system keyring, outside the vault, so a link can be sent while you\'re signed out' }),
          h('dt', { text: 'Last test' }), h('dd', { text: m.tested ? `Test email sent ${RC.when(m.tested)}` : 'Not tested yet' }),
          h('dt', { text: 'Reset links' }), h('dd', {}, a.linksOpenApp ? h('span', { class: 'ok-t', text: 'Open SRT Studio' })
            : h('span', {}, h('span', { class: 'warn-t', text: 'Don\'t open SRT Studio yet. ' }), 'The 6-digit code in the email still works.'))))];
    const mailFoot = h('div', { class: 'card-f' });
    if (m) mailFoot.append(btn('Send test email', 'send', testMail, 'soft'), btn('Edit mail account', 'edit', mailSetup));
    else mailFoot.append(btn('Set up mail account', 'mail', mailSetup, 'primary'));
    if (!a.linksOpenApp) mailFoot.append(btn('Make links open SRT Studio', 'link', registerLinks));
    mailKids.push(mailFoot);
    const mail = card('Password reset by email', 'mail', mailKids, mailBadge);

    const left = Math.max(0, a.signedInUntil - Date.now());
    const sign = card('Sign-in on this computer', 'laptop', [
      srow('Stay signed in for', 'Then you sign in again with your email and password. The PIN is still asked at every start.',
        seg([[3, '3 days'], [4, '4 days']], a.signInDays, async (v) => {
          const r = await api().SetSignInDays(v);
          if (!r.ok) toast(r.msg || 'Not changed.', 'err'); else { toast(`From your next sign-in, it lasts ${v} days.`); T.refresh(); }
        })),
      srow('This sign-in', a.signedInAt ? `Since ${RC.when(a.signedInAt)} · ends ${RC.when(a.signedInUntil)}` : 'Started before this version of the app',
        h('b', { class: 'big-days', style: 'font-size:14px', text: left > 86400000 ? RC.plural(Math.floor(left / 86400000), 'day') + ' left' : RC.dur(left / 1000) + ' left' })),
      srow('Sign out', 'Ends this sign-in now. Open sessions close; the password is needed next time.', btn('Sign out', 'logout', () => RC.shell.signOut(), 'danger')),
      h('div', { class: 'label', text: 'Recent sign-ins and changes' }),
      actList(activity.slice(0, 14)),
    ]);
    const prot = card('How your sign-in is protected', 'shieldcheck', [
      h('div', { class: 'prot' }, h('span', { class: 'pi' }, icon('lock')), h('div', {}, h('b', { text: 'No account, no access' }),
        h('p', { text: `Email and password every ${a.signInDays} days, and your PIN at every start. There is no other way in.` }))),
      h('div', { class: 'prot' }, h('span', { class: 'pi' }, icon('shield')), h('div', {}, h('b', { text: 'Hashed, never stored as typed' }),
        h('p', { text: 'Your app password, PIN and security answers are stored only as salted Argon2id hashes. They can\'t be read back — not even by SRT Studio.' }))),
      h('div', { class: 'prot' }, h('span', { class: 'pi' }, icon('key')), h('div', {}, h('b', { text: 'Logins sealed in a vault' }),
        h('p', { text: 'Saved server and VPN logins are encrypted with AES-256-GCM. A change made outside the app stops it from opening.' }))),
      h('div', { style: 'height:6px' }),
    ]);
    return [h('h1', { text: 'Account & sign-in' }), h('p', { class: 'lead', text: 'SRT Studio opens only after you sign in and enter your PIN. Here you manage both, and how to get back in if you forget your password.' }),
      h('div', { class: 'set-cols' }, h('div', { class: 'set-col' }, acc, mail), h('div', { class: 'set-col' }, sign, prot))];
  }

  function actIcon(r) {
    const m = r.msg.toLowerCase();
    if (r.level === 'error') return ['error', 'x'];
    if (r.level === 'warn' || m.includes('wrong')) return ['warn', 'alert'];
    if (m.startsWith('locked')) return ['lock', 'lock'];
    return ['', 'check'];
  }
  function actList(rows) {
    if (!rows.length) return h('p', { class: 'none', text: 'Nothing yet.' });
    return h('div', { class: 'acts-list' }, rows.map((r) => {
      const [cls, ic] = actIcon(r);
      return h('div', { class: 'act' }, h('span', { class: 'ai ' + cls }, icon(ic)), h('time', { text: RC.when(r.at) }), h('span', { text: r.msg }));
    }));
  }

  // a dialog with fields; send(form) returns a Result
  function formDialog(o) {
    let dlg;
    dlg = dialog({
      title: o.title, wide: o.wide, body: o.body,
      actions: [{ text: 'Cancel' }, { text: o.ok || 'Save', cls: 'primary', submit: true, fn: async () => {
        clearErrs(dlg.root);
        const r = await o.send();
        if (r && r.ok) { if (o.done) o.done(r); return true; }
        if (r) {
          const fieldName = r.field && (o.fieldMap ? o.fieldMap(r.field) : r.field);
          if (!(fieldName && fieldErr(dlg.root, fieldName, r.msg))) formMsg(dlg.root.querySelector('.dialog-b'), null, r.msg || 'Not changed.', 'err');
          if (r.gate) { dlg.close('gate'); RC.show(r.gate); return true; }
        }
        return false;
      } }],
    });
    return dlg;
  }

  function appPw(name, label) {
    const p = pwInput({ name: name || 'password', label: label || 'Your app password' });
    return { p, f: field(label || 'Your app password', p.wrap, { name: name || 'password', extra: RC.capsWarn(p.inp) }) };
  }

  function changeEmail() {
    const email = h('input', { class: 'inp', type: 'email', name: 'email', autocomplete: 'off', spellcheck: 'false', autofocus: true });
    const pw = appPw();
    formDialog({
      title: 'Change your sign-in email', ok: 'Change email',
      body: [h('p', { text: 'Reset links go to the new address from now on. You sign in with it next time.' }),
        field('New email', email, { name: 'email' }), pw.f],
      send: () => api().ChangeEmail(pw.p.inp.value, email.value.trim()),
      done: () => { toast('Sign-in email changed.'); RC.state.email = email.value.trim(); RC.shell.who(); T.refresh(); },
    });
  }

  function changePassword() {
    const cur = pwInput({ name: 'current', label: 'Current password' });
    const again = h('input', { class: 'inp', type: 'password', name: 'again', autocomplete: 'off' });
    const pw = pwInput({ name: 'password', label: 'New password', also: [again] });
    formDialog({
      title: 'Change your password', ok: 'Change password',
      body: [h('p', { text: 'Then SRT Studio locks and asks you to sign in with the new password. Open sessions stay open behind the lock.' }),
        field('Current password', cur.wrap, { name: 'current', extra: RC.capsWarn(cur.inp) }),
        field('New password', pw.wrap, { name: 'password', help: 'At least 12 characters; not your email or username; not a common password.' }),
        field('Type the new password again', again, { name: 'again' })],
      send: () => api().ChangePassword(cur.inp.value, pw.inp.value, again.value),
      done: (r) => { if (r.gate) RC.show(r.gate); },
    });
  }

  async function changeQuestions() {
    const qs = await api().Questions();
    const sel = (name, v) => { const s = h('select', { class: 'inp', name }); qs.forEach((q, i) => s.append(h('option', { value: String(i), text: q }))); s.value = String(v); return s; };
    const q1 = sel('q1', acct.questionIds[0]), q2 = sel('q2', acct.questionIds[1]);
    const a1 = pwInput({ name: 'a1', label: 'Answer 1' }), a2 = pwInput({ name: 'a2', label: 'Answer 2' });
    const pw = appPw();
    formDialog({
      title: 'Change your security questions', ok: 'Save questions', wide: true,
      body: [h('p', { text: 'Asked before a reset link is sent. Capitals and extra spaces don\'t matter. The old answers stop working.' }),
        h('div', { class: 'fields2' }, field('Question 1', q1, { name: 'q1' }), field('Answer 1', a1.wrap, { name: 'a1' }),
          field('Question 2', q2, { name: 'q2' }), field('Answer 2', a2.wrap, { name: 'a2' })), pw.f],
      send: () => api().ChangeQuestions(pw.p.inp.value, +q1.value, +q2.value, a1.inp.value, a2.inp.value),
      done: () => { toast('Security questions changed.'); T.refresh(); },
    });
  }

  function newCode() {
    const pw = appPw();
    formDialog({
      title: 'Print a new recovery code', ok: 'Make a new code',
      body: [h('p', { text: 'The new code replaces the old one once you confirm it: the old code then stops working. You see the new code only once.' }), pw.f],
      send: () => api().NewRecoveryCode(pw.p.inp.value),
      done: (r) => showNewCode(r.code),
    });
  }
  function showNewCode(code) {
    const last4 = h('input', { class: 'inp last4', name: 'last4', maxlength: '9', autocomplete: 'off', spellcheck: 'false', autocapitalize: 'characters', autofocus: true });
    formDialog({
      title: 'Your new recovery code', ok: 'Done: use the new code',
      body: [RC.gates.slip(code, acct.email),
        h('div', { class: 'slip-acts' }, btn('Print', 'printer', () => window.print()), h('span', { text: 'Or write it down. Keep it away from this computer.' })),
        field('Type its last 4 characters', h('div', { class: 'last4-row' }, last4, h('span', { class: 'hint', text: 'So we know you have it.' })), { name: 'last4' })],
      send: () => api().ConfirmRecoveryCode(last4.value),
      done: () => { toast('New recovery code saved. The old one no longer works.'); T.refresh(); },
    });
  }

  // ---------- the mail account that sends reset links ----------
  const PRESETS = [
    ['Gmail', { host: 'smtp.gmail.com', port: 587, security: 'starttls' }, 'Gmail needs an app password: Google Account › Security › 2-Step Verification › App passwords.'],
    ['Fastmail', { host: 'smtp.fastmail.com', port: 465, security: 'tls' }, 'Fastmail needs an app password: Settings › Privacy & Security › App passwords.'],
    ['Yahoo', { host: 'smtp.mail.yahoo.com', port: 465, security: 'tls' }, 'Yahoo needs an app password: Account security › Generate app password.'],
  ];
  function mailSetup() {
    const m = acct.mail || { host: '', port: 587, security: 'starttls', user: acct.email, from: '' };
    const host = h('input', { class: 'inp', name: 'host', spellcheck: 'false', autocomplete: 'off', value: m.host || '', placeholder: 'smtp.example.com', autofocus: true });
    const port = h('input', { class: 'inp', name: 'port', inputmode: 'numeric', autocomplete: 'off', value: String(m.port || 587) });
    let security = m.security || 'starttls';
    const secSeg = h('div');
    const drawSec = () => secSeg.replaceChildren(seg([['starttls', 'STARTTLS (587)'], ['tls', 'SSL/TLS (465)']], security, (v) => {
      security = v;
      if (v === 'tls' && port.value === '587') port.value = '465';
      if (v === 'starttls' && port.value === '465') port.value = '587';
    }));
    drawSec();
    const user = h('input', { class: 'inp', name: 'user', spellcheck: 'false', autocomplete: 'off', value: m.user || '' });
    const from = h('input', { class: 'inp', name: 'from', type: 'email', spellcheck: 'false', autocomplete: 'off', value: m.from || '', placeholder: 'The login, if it is an email address' });
    const mpw = pwInput({ name: 'mail_password', label: 'Mail password', placeholder: acct.mail ? 'Leave empty to keep the saved one' : '' });
    const pw = appPw('password', 'Your SRT Studio password');
    const tip = h('p', { class: 'hint', style: 'margin:0 0 12px' });
    const presets = h('div', { class: 'presets' }, PRESETS.map(([name, cfg, help]) => h('button', { type: 'button', class: 'chip', onclick: () => {
      host.value = cfg.host; port.value = String(cfg.port); security = cfg.security; drawSec(); tip.textContent = help;
      if (!user.value) user.value = acct.email;
    } }, name)));
    formDialog({
      title: acct.mail ? 'Edit the mail account' : 'Set up password reset by email', ok: 'Save mail account', wide: true,
      body: [h('p', { text: 'Reset links are sent from this account to your sign-in email. Its password is kept in the system keyring so a link can be sent while you\'re signed out. It can only be set up here, while you\'re signed in.' }),
        presets, tip,
        h('div', { class: 'fields2' }, field('Mail server (SMTP)', host, { name: 'mail_host' }), field('Port', port, { name: 'mail_port' })),
        field('Security', secSeg, { name: 'mail_security' }),
        h('div', { class: 'fields2', style: 'grid-template-columns:1fr 1fr' }, field('Login', user, { name: 'mail_user' }), field('Send from', from, { name: 'mail_from' })),
        field('Mail password', mpw.wrap, { name: 'mail_password', help: 'For Gmail, Fastmail or Yahoo: an app password, not your normal one.' }),
        pw.f],
      send: () => api().SaveMail(pw.p.inp.value, { host: host.value.trim(), port: parseInt(port.value, 10) || 0, security, user: user.value.trim(), from: from.value.trim() }, mpw.inp.value),
      done: async () => {
        toast('Mail account saved. Sending a test email…', 'info');
        await T.refresh();
        testMail();
      },
    });
  }
  async function testMail() {
    const r = await api().TestMail();
    if (r.ok) toast(`Test email sent to ${acct ? acct.email : 'your email'}. Check that it arrived.`);
    else toast(r.msg || 'The test email couldn\'t be sent.', 'err', 12000);
    T.refresh();
  }
  async function registerLinks() {
    const r = await api().RegisterLinks();
    if (r.ok) toast('Reset links now open SRT Studio.');
    else toast(r.msg || 'Links couldn\'t be set up.', 'err', 10000);
    T.refresh();
  }
  T.mailSetup = async () => { if (!acct) await refresh(); if (acct) mailSetup(); };

  // ======================================================================
  // PIN & lock
  // ======================================================================
  function pin() {
    const a = acct, p = RC.state.prefs || {};
    const due = a.pinDueAt ? daysLeft(a.pinDueAt) : 0;
    const pinCard = card('PIN', 'keypad', [
      srow('New PIN due', a.pinSet ? `Set ${RC.day(a.pinSet)} · a new one every 30 days` : 'Every 30 days',
        h('b', { class: 'big-days', text: a.pinDueAt ? (due > 0 ? RC.plural(due, 'day') : 'at next start') : '—' })),
      srow('Change PIN', 'Your last 3 PINs can\'t be used again.', btn('Change PIN', 'edit', changePIN)),
      h('div', { class: 'card-b' }, h('ul', { class: 'pts-sm', style: 'margin:6px 0 0' },
        h('li', {}, icon('keypad'), h('span', { text: '6 digits, without repeats or runs like 111111 or 123456.' })),
        h('li', {}, icon('alert'), h('span', { text: '5 wrong PINs in a row end the sign-in: then your email and password, and your PIN again.' })),
        a.wrongPin ? h('li', {}, icon('alert'), h('span', { class: 'warn-t', text: `${RC.plural(a.wrongPin, 'wrong PIN')} since the last right one.` })) : null)),
    ]);
    const lockCard = card('Lock', 'lock', [
      srow('Lock after idle', 'No key press or mouse move in the window for this long. The PIN unlocks it.',
        (() => {
          const s = h('select', { class: 'inp sm', style: 'width:130px', 'aria-label': 'Lock after' });
          for (const m of [5, 10, 15, 30]) s.append(h('option', { value: String(m), text: `${m} minutes` }));
          s.value = String(p.lockMinutes || 15);
          s.addEventListener('change', () => { T.setPrefs({ lockMinutes: +s.value }); toast(`SRT Studio locks after ${s.value} idle minutes.`); setTimeout(T.refresh, 800); });
          return s;
        })()),
      srow('Lock when the computer sleeps or the screen locks', 'Recommended. Sessions keep running behind the lock.',
        toggle(p.lockOnSleep !== false, (v) => { T.setPrefs({ lockOnSleep: v }); setTimeout(T.refresh, 800); }, 'Lock on sleep or screen lock')),
      srow('Lock now', h('span', {}, 'Or press ', h('span', { class: 'kbd', text: 'Ctrl+Shift+L' })), btn('Lock', 'lock', () => RC.shell.lock())),
    ]);
    const rows = activity.filter((r) => /pin|lock|unlock|signed in/i.test(r.msg)).slice(0, 16);
    return [h('h1', { text: 'PIN & lock' }), h('p', { class: 'lead', text: 'The PIN is asked at every start and after every lock. Nothing in the app can be seen or typed into while it is locked.' }),
      h('div', { class: 'set-cols' }, h('div', { class: 'set-col' }, pinCard, lockCard),
        h('div', { class: 'set-col' }, card('Unlock activity', 'history', [actList(rows)])))];
  }
  function changePIN() {
    const cur = digitBoxes({ secret: true, name: 'current', label: 'Current PIN', onFull: () => p1.focus() });
    const p1 = digitBoxes({ secret: true, name: 'pin', label: 'New PIN', onFull: () => p2.focus() });
    const p2 = digitBoxes({ secret: true, name: 'pin2', label: 'New PIN again' });
    const wrap = (name, title, d) => h('div', { class: 'field', dataset: { f: name } }, h('p', { class: 'digits-cap', text: title }), d.el, h('div', { class: 'err-msg', hidden: true, style: 'text-align:center' }));
    const dlg = formDialog({
      title: 'Change your PIN', ok: 'Change PIN',
      body: [wrap('current', 'Current PIN', cur), wrap('pin', 'New PIN', p1), wrap('pin2', 'Type the new PIN again', p2)],
      send: async () => {
        const r = await api().ChangePIN(cur.value(), p1.value(), p2.value());
        if (!r.ok) { cur.clear(); p1.clear(); p2.clear(); }
        return r;
      },
      done: () => { toast('PIN changed. The next one is due in 30 days.'); T.refresh(); },
    });
    setTimeout(() => cur.focus());
    return dlg;
  }

  // ======================================================================
  // Appearance, Terminal, Connections
  // ======================================================================
  function appearance() {
    const p = RC.state.prefs || {};
    const pick = h('div', { class: 'theme-pick', role: 'radiogroup' });
    for (const [v, name] of [['light', 'Light'], ['dark', 'Dark'], ['system', 'Same as the system']]) {
      pick.append(h('button', { type: 'button', role: 'radio', 'aria-checked': String((p.theme || 'system') === v), class: (p.theme || 'system') === v ? 'on' : '',
        onclick: () => { T.setPrefs({ theme: v }); draw(); } }, h('span', { class: 'pv ' + v }, h('i'), h('b')), name));
    }
    return [h('h1', { text: 'Appearance' }), h('p', { class: 'lead', text: `Pastel colours, light or dark. Text size follows the system: ${RC.plat.textSize}, or the display's scale.` }),
      h('div', { class: 'set-cols' }, h('div', { class: 'set-col' }, card('Theme', 'sun', [pick]),
        card('Terminal colours', 'terminal', [h('div', { class: 'card-b' }, h('p', { text: 'The terminal follows the theme. In the light theme, text the server colours too faintly is darkened so it stays readable.' }))])))];
  }

  function terminal() {
    const p = RC.state.prefs || {};
    const size = h('input', { class: 'inp sm num-inp', type: 'number', min: '10', max: '24', value: String(p.fontSize || 14), 'aria-label': 'Font size' });
    size.addEventListener('change', () => { const v = Math.max(10, Math.min(24, parseInt(size.value, 10) || 14)); size.value = String(v); T.setPrefs({ fontSize: v }); prev(); });
    const sb = h('select', { class: 'inp sm', style: 'width:150px', 'aria-label': 'Scrollback' });
    for (const n of [1000, 5000, 10000, 50000, 100000]) sb.append(h('option', { value: String(n), text: `${n.toLocaleString('en')} lines` }));
    sb.value = String([1000, 5000, 10000, 50000, 100000].includes(p.scrollback) ? p.scrollback : 5000);
    // xterm.js keeps every line at the terminal's full width, 12 bytes a character
    const sbHint = h('span');
    const sbCost = () => {
      const cols = ((RC.sessions.activeTab() || {}).term || {}).cols || 140;
      const mb = Math.max(1, Math.round((+sb.value * (cols * 12 + 100)) / 1e6));
      sbHint.textContent = `Per session, in memory only. Full, they take about ${mb} MB a session at ${cols} columns.`;
    };
    sbCost();
    sb.addEventListener('change', () => { T.setPrefs({ scrollback: +sb.value }); sbCost(); });
    const preview = h('div', { class: 'term-prev' });
    function prev() {
      const q = RC.state.prefs || {};
      preview.style.fontSize = `${q.fontSize || 14}px`;
      preview.replaceChildren(h('span', { class: 'g', text: 'you@lab-gpu-01' }), ':', h('span', { class: 'b', text: '~' }), '$ nvidia-smi --query-gpu=name --format=csv\n',
        'name\nNVIDIA A100-SXM4-80GB\n', h('span', { class: 'g', text: 'you@lab-gpu-01' }), ':', h('span', { class: 'b', text: '~' }), '$ ', h('span', { class: 'cur ' + (q.cursor || 'block') }));
    }
    prev();
    const tcard = card('Text and cursor', 'type', [
      srow('Font size', h('span', {}, 'Also ', h('span', { class: 'kbd', text: 'Ctrl +' }), ' ', h('span', { class: 'kbd', text: 'Ctrl −' }), ' ', h('span', { class: 'kbd', text: 'Ctrl 0' }), ' in a session'), size),
      srow('Cursor', '', seg([['block', 'Block'], ['bar', 'Bar'], ['underline', 'Underline']], p.cursor || 'block', (v) => { T.setPrefs({ cursor: v }); prev(); })),
      srow('Blinking cursor', '', toggle(p.cursorBlink !== false, (v) => T.setPrefs({ cursorBlink: v }), 'Blinking cursor')),
      preview,
    ]);
    const ccard = card('Copy, paste and history', 'copy', [
      srow('Lines kept to scroll back', sbHint, sb),
      srow('Copy when text is selected', h('span', {}, 'Otherwise ', h('span', { class: 'kbd', text: 'Ctrl+Shift+C' }), '.'), toggle(!!p.copyOnSelect, (v) => T.setPrefs({ copyOnSelect: v }), 'Copy on select')),
      srow('Paste with the right mouse button', h('span', {}, 'Otherwise ', h('span', { class: 'kbd', text: 'Ctrl+Shift+V' }), '.'), toggle(!!p.rightClickPaste, (v) => T.setPrefs({ rightClickPaste: v }), 'Right-click paste')),
    ]);
    return [h('h1', { text: 'Terminal' }), h('p', { class: 'lead', text: 'How sessions look and how copy and paste work. Changes apply to open sessions at once.' }),
      h('div', { class: 'set-cols' }, h('div', { class: 'set-col' }, tcard), h('div', { class: 'set-col' }, ccard))];
  }

  function connections() {
    const p = RC.state.prefs || {};
    const states = RC.shell.vpnStates() || [];
    const keep = h('select', { class: 'inp sm', style: 'width:170px', 'aria-label': 'Keep an unused connection open' },
      [[10, '10 minutes'], [60, '1 hour'], [1440, '1 day'], [-1, 'Until I quit']].map(([v, t]) => h('option', { value: String(v), text: t })));
    keep.value = String(p.keepOpen || 10);
    keep.addEventListener('change', () => T.setPrefs({ keepOpen: +keep.value }));
    const ccard = card('Connections', 'link', [
      srow('Keep an unused connection open', 'Sessions, Files and transfers share one login. Unused, it closes after this; at once with "Stop a VPN" on.', keep),
      srow('Keep-alive', 'How often the link is checked. A server can have its own.',
        seg([[15, '15 s'], [30, '30 s'], [60, '60 s'], [-1, 'Off']], p.keepAlive || 30, (v) => T.setPrefs({ keepAlive: v }))),
      srow('Reconnect by itself', 'The VPN, then the server. Tabs and transfers go on.',
        toggle(!p.noReconnect, (v) => T.setPrefs({ noReconnect: !v }), 'Reconnect by itself')),
      srow('Give up after', 'How long a server has to answer and log in.',
        seg([[10, '10 s'], [20, '20 s'], [40, '40 s']], p.giveUp || 10, (v) => T.setPrefs({ giveUp: v }))),
    ]);
    const vcard = card('VPN', 'shield', [
      srow('Stop a VPN when its last session closes', 'Only VPNs this app started.',
        toggle(!!p.stopVPN, (v) => T.setPrefs({ stopVPN: v }), 'Stop the VPN after the last session')),
      h('div', { class: 'label', text: 'VPN profiles now' }),
      states.length ? h('div', { class: 'acts-list' }, states.map((v) => h('div', { class: 'act' },
        h('span', { class: 'ai ' + (v.up ? '' : v.activating ? 'warn' : 'lock') }, icon(v.up ? 'check' : v.activating ? 'dots' : 'power')),
        h('time', { text: v.up ? 'Up' : v.activating ? 'Starting' : 'Down' }),
        h('span', {}, h('span', { class: 'badge ' + RC.kindClass(v.kind), style: 'margin-right:8px' }, RC.kindLabel(v.kind)), v.name, v.up && v.user ? ` · ${v.user}'s login` : '', v.error ? ` · ${v.error}` : ''))))
        : h('p', { class: 'none', text: 'No VPN profiles yet. Import one in VPN & logs.' }),
    ]);
    const jcard = card('Jump hosts and port forwards', 'plug', [h('div', { class: 'card-b' }, h('ul', { class: 'pts-sm', style: 'margin:4px 0 0' },
      h('li', {}, icon('route'), h('span', { text: 'A server can go through another saved server first: Edit server › Route › Jump host.' })),
      h('li', {}, icon('plug'), h('span', { text: 'Port forwards live with each server: the dock\'s Ports tab, or the Servers page. They listen only on this computer.' }))))]);
    return [h('h1', { text: 'Connections' }), h('p', { class: 'lead', text: 'VPNs start when a server needs one, with that server\'s own VPN login, and only its routes go through them.' }),
      h('div', { class: 'set-cols' }, h('div', { class: 'set-col' }, ccard, vcard), h('div', { class: 'set-col' }, jcard))];
  }

  function files() {
    const p = RC.state.prefs || {};
    const sel = (opts, val, label, fn, w) => {
      const s = h('select', { class: 'inp sm', style: `width:${w || 150}px`, 'aria-label': label }, opts.map(([v, t]) => h('option', { value: String(v), text: t })));
      s.value = String(val);
      s.addEventListener('change', () => fn(s.value));
      return s;
    };
    const limitOn = (p.xferLimit || 0) > 0;
    const lim = h('input', { class: 'inp sm num-inp', type: 'number', min: '1', max: '1000', value: String(p.xferLimit || 10), disabled: !limitOn, 'aria-label': 'Speed limit, MB/s' });
    lim.addEventListener('change', () => { const v = Math.max(1, Math.min(1000, parseInt(lim.value, 10) || 10)); lim.value = String(v); T.setPrefs({ xferLimit: v }); });
    const dl = h('span', { class: 'mono hint', text: p.downloadDir || '~/Downloads (or your home folder)' });
    const tcard = card('Transfers', 'swap', [
      srow('Transfers at a time', 'More at once shares the link; one at a time finishes each sooner.', seg([[1, '1'], [2, '2'], [3, '3']], p.xferAtATime || 1, (v) => T.setPrefs({ xferAtATime: v }))),
      srow('Keep running when I leave Files', 'Off: transfers pause while you are on another page, and go on when you come back.', toggle(!p.xferPauseAway, (v) => T.setPrefs({ xferPauseAway: !v }), 'Keep running')),
      srow('Resume after a VPN drop', 'A transfer waits for the link and goes on from where it stopped: nothing is sent twice. Off: it stops, and Retry sends the rest.',
        toggle(!p.xferNoResume, (v) => T.setPrefs({ xferNoResume: !v }), 'Resume after a drop')),
      srow('Verify with SHA-256', 'Each file is checked on both sides after it arrives; a copy that doesn\'t match is removed.', toggle(!p.xferNoVerify, (v) => T.setPrefs({ xferNoVerify: !v }), 'Verify checksums')),
      srow('Speed limit', 'For each transfer, in MB/s. Leaves room for your sessions.', h('span', { class: 'row' }, lim, toggle(limitOn, (v) => { lim.disabled = !v; T.setPrefs({ xferLimit: v ? Math.max(1, parseInt(lim.value, 10) || 10) : 0 }); }, 'Speed limit'))),
      srow('Pack folders of many small files', 'A folder of 50 or more small files goes as one tar stream: much faster. Needs tar on the server.', toggle(!p.xferNoPack, (v) => T.setPrefs({ xferNoPack: !v }), 'Pack small files')),
    ]);
    const fcard = card('Files', 'folder', [
      srow('When a file is already there', 'Replace writes over files and merges folders. A file and a folder never replace each other.',
        sel([['ask', 'Ask me'], ['replace', 'Replace'], ['keep', 'Keep both'], ['skip', 'Skip']], p.xferExists || 'ask', 'When a file is already there', (v) => T.setPrefs({ xferExists: v }))),
      srow('This computer\'s side opens in', dl, h('span', { class: 'row' },
        p.downloadDir ? Object.assign(btn('Reset', null, () => { T.setPrefs({ downloadDir: '' }); setTimeout(draw, 400); }, 'sm ghost'), { title: 'Use the default' }) : null,
        btn('Change…', null, async () => {
          let d = '';
          try { d = await api().ChooseFolder('The folder Files opens in', p.downloadDir || ''); } catch (e) { toast(String(e), 'err'); return; }
          if (d) { T.setPrefs({ downloadDir: d }); dl.textContent = d; }
        }, 'sm'))),
      srow('Files follow the terminal\'s folder', 'The server side opens where the active session is, and goes along when you cd there.',
        toggle(!p.noFollow, (v) => T.setPrefs({ noFollow: !v }), 'Follow the terminal\'s folder')),
      srow('Edit server files with', 'A command, such as code or gedit; the file is added at the end. Empty: the system\'s app for the file.', (() => {
        const ed = h('input', { class: 'inp sm mono', style: 'width:170px', value: p.editor || '', placeholder: 'System default', spellcheck: 'false', 'aria-label': 'Editor command' });
        ed.addEventListener('change', () => { T.setPrefs({ editor: ed.value.trim() }); toast(ed.value.trim() ? `Server files open with ${ed.value.trim()}.` : 'Server files open with the system\'s app.'); });
        return ed;
      })()),
      srow('Keep the transfer history', 'Names and folders are encrypted, like the logs.',
        sel([[30, '30 days'], [90, '90 days'], [365, '1 year'], [-1, 'Until I clear it']], p.xferHistoryDays || 90, 'Keep the transfer history', (v) => T.setPrefs({ xferHistoryDays: +v }))),
      h('div', { class: 'card-b' }, h('p', { class: 'hint', style: 'margin-top:10px', text: `Deleting on this computer moves things to ${RC.plat.trash}. Servers have none: deleting there is for good, after a question that lists what goes.` })),
    ]);
    return [h('h1', { text: 'Files & transfers' }), h('p', { class: 'lead', text: 'How files are sent, checked and kept. Changes apply to the next transfer.' }),
      h('div', { class: 'set-cols' }, h('div', { class: 'set-col' }, tcard), h('div', { class: 'set-col' }, fcard))];
  }
  // ======================================================================
  // Notes & data: exports and the encrypted back-up
  // ======================================================================
  let lastBackup = 0;
  const stamp = () => new Date().toISOString().slice(0, 10);
  function data() {
    api().BackupInfo().then((t) => { if (t !== lastBackup) { lastBackup = t; if (section === 'data') draw(); } }, () => {});
    const ecard = card('Export', 'download', [
      srow('Usage as CSV', 'Every session of every server: when it started and ended, how long, the time in use, how it ended. One server: its Usage card.',
        btn('Export…', 'download', () => T.exportUsage(''), 'sm')),
      srow('Notes as Markdown files', 'One file per server with the latest text, in a new folder. Anyone who can open that folder can read them: the PIN first.',
        btn('Export…', 'download', exportNotes, 'sm')),
    ]);
    const bcard = card('Back-up', 'hdd', [
      srow('Back up now', `An encrypted file with your servers and their logins, SSH keys, VPN profiles, every note with all its versions, usage and host keys. For a new computer. Last back-up: ${lastBackup ? RC.when(lastBackup) : 'never'}.`,
        btn('Back up…', 'hdd', makeBackup, 'sm soft')),
      srow('Restore from a back-up', 'Adds what is in it to this computer. Nothing here is replaced or deleted: a note here keeps its text, and the back-up\'s becomes one of its versions.',
        btn('Restore…', 'upload', restoreBackup, 'sm')),
      h('div', { class: 'card-b' }, h('ul', { class: 'pts-sm', style: 'margin:6px 0 0' },
        h('li', {}, icon('key'), h('span', { text: 'The back-up has its own password: at least 12 characters. Without it the file can\'t be opened, by anyone.' })),
        h('li', {}, icon('lock'), h('span', { text: 'Your account (password, PIN, answers) isn\'t in it: the new computer has its own.' })))),
    ]);
    return [h('h1', { text: 'Notes & data' }), h('p', { class: 'lead', text: 'Take your usage and notes out of the app, or move everything to a new computer. Notes are never deleted by themselves.' }),
      h('div', { class: 'set-cols' }, h('div', { class: 'set-col' }, ecard), h('div', { class: 'set-col' }, bcard))];
  }
  T.exportUsage = async (serverId, name) => {
    let path = '';
    try { path = await api().PickPath('csv', `srt-studio-usage${name ? '-' + name.replace(/[^\w.-]+/g, '-') : ''}-${stamp()}.csv`); } catch (e) { toast(String(e), 'err'); return; }
    if (!path) return;
    const r = await api().ExportUsage(serverId, path);
    if (r.msg) toast(r.msg, 'err', 8000); else toast(`Exported ${RC.plural(r.count, 'session')} to ${r.path}.`, 'ok', 6000);
  };
  async function exportNotes() {
    let dir = '';
    try { dir = await api().PickPath('folder', ''); } catch (e) { toast(String(e), 'err'); return; }
    if (!dir) return;
    RC.keys.askPIN({ title: 'Enter your PIN to export the notes', sub: `Into a new folder in ${dir}`, ok: 'Export notes',
      notes: [['alert', 'The files are plain text: anyone who can open the folder can read them.']] }, async (pin) => {
      const r = await api().ExportNotes(dir, pin);
      if (r.field === 'pin' || r.signOut) return r;
      if (r.msg) { toast(r.msg, 'err', 8000); return null; }
      toast(`Exported ${RC.plural(r.count, 'note')} to ${r.path}.`, 'ok', 6000);
      return null;
    });
  }
  function makeBackup() {
    const pw = pwInput({ name: 'password', label: 'Back-up password', autocomplete: 'new-password' });
    const again = pwInput({ name: 'again', label: 'Again', autocomplete: 'new-password' });
    dialog({
      title: 'Back up to a file', icon: true,
      body: [h('p', { class: 'hint', text: 'Choose a password for this back-up. Keep it apart from the file: on paper, or in your password manager.' }),
        field('Back-up password', pw.wrap, { name: 'password', help: 'At least 12 characters; not a common one.' }), field('Type it again', again.wrap, { name: 'again' })],
      actions: [{ text: 'Cancel' }, { text: 'Next', cls: 'primary', submit: true, fn: async (d) => {
        clearErrs(d.root);
        const a = pw.inp.value, b = again.inp.value;
        const c = await api().CheckPassword(a, RC.state.user || '', RC.state.email || '');
        if (c.msg) { fieldErr(d.root, 'password', c.msg); return false; }
        if (a !== b) { fieldErr(d.root, 'again', 'The two passwords aren\'t the same.'); return false; }
        let path = '';
        try { path = await api().PickPath('backup', `srt-studio-${stamp()}.rcbackup`); } catch (e) { toast(String(e), 'err'); return false; }
        if (!path) return false;
        setTimeout(() => RC.keys.askPIN({ title: 'Enter your PIN to make the back-up', sub: path, ok: 'Back up',
          notes: [['hdd', 'Servers, logins, keys, VPN profiles, notes and versions, usage, host keys.']] }, async (pin) => {
          const r = await api().MakeBackup(path, a, b, pin);
          if (r.field === 'pin' || r.signOut) return r;
          if (r.msg) { toast(r.msg, 'err', 8000); return null; }
          const n = r.counts || {};
          toast(`Backed up ${RC.plural(n.server || 0, 'server')}, ${RC.plural(n.note || 0, 'note')} and ${RC.plural(n.notever || 0, 'earlier version')} to ${r.path}.`, 'ok', 8000);
          lastBackup = Date.now();
          if (section === 'data') draw();
          return null;
        }));
        return true;
      } }],
    });
  }
  async function restoreBackup() {
    let path = '';
    try { path = await api().PickPath('open-backup', ''); } catch (e) { toast(String(e), 'err'); return; }
    if (!path) return;
    T.restoreFrom(path);
  }
  T.restoreFrom = async (path) => {
    let made = 0;
    try { made = await api().PeekBackup(path); } catch (e) { toast(String(e), 'err', 8000); return; }
    const pw = pwInput({ name: 'password', label: 'Back-up password', autocomplete: 'off' });
    dialog({
      title: 'Restore from a back-up', icon: true,
      body: [h('p', { class: 'hint', text: `Made ${RC.when(made)} · ${path}` }), field('The back-up\'s password', pw.wrap, { name: 'password' }),
        h('p', { class: 'hint', text: 'What is in it is added. Nothing here is replaced or deleted.' })],
      actions: [{ text: 'Cancel' }, { text: 'Next', cls: 'primary', submit: true, fn: async (d) => {
        const a = pw.inp.value;
        if (!a) { fieldErr(d.root, 'password', 'Type the back-up\'s password.'); return false; }
        setTimeout(() => RC.keys.askPIN({ title: 'Enter your PIN to restore', sub: path, ok: 'Restore' }, async (pin) => {
          const r = await api().RestoreBackup(path, a, pin);
          if (r.field === 'pin' || r.signOut) return r;
          if (r.msg) { toast(r.msg, 'err', 10000); if (r.field === 'password') setTimeout(() => T.restoreFrom(path), 50); return null; }
          const n = r.counts || {};
          const line = (k, one) => (n[k] ? RC.plural(n[k], one) : null);
          const got = [line('servers', 'server'), line('keys', 'SSH key'), line('vpns', 'VPN profile'), line('notes', 'note'), line('versions', 'earlier version'), line('sessions', 'past session'), line('hostKeys', 'host key')].filter(Boolean);
          dialog({ title: 'Restored', body: [h('p', { text: got.length ? 'Added: ' + got.join(', ') + '.' : 'Everything in it was here already.' }),
            n.kept ? h('p', { class: 'hint', text: `${RC.plural(n.kept, 'item')} already here stayed as they were.` }) : null,
            ...(r.notes || []).map((t) => h('p', { class: 'hint', text: t }))], actions: [{ text: 'Done', cls: 'primary' }] });
          RC.servers.load();
          return null;
        }));
        return true;
      } }],
    });
  };
  T.vpnChanged = () => { if (!$('pg-settings').hidden && section === 'connections') draw(); };
  T.section = () => section;
})();
