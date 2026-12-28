'use strict';
// The window's frame: which page shows (start-up pages or the app), the rail, the top bar, quick connect
// (Ctrl+P), the status bar, the idle clock and the keys that work everywhere. Loaded last: it starts the app.
(() => {
  const { $, api, h, icon, toast, dialog, menu } = RC;
  const SH = RC.shell = {};
  let page = 'sessions';
  let vpns = [];
  let signedInUntil = 0;
  let mailNagged = false;

  // ---------- start-up pages or the app ----------
  RC.show = (scr) => {
    if (!scr) return;
    if (scr.name === 'open') { openApp(scr); return; }
    if (RC.state.unlocked) leaveApp();
    $('app').hidden = true;
    $('gate').hidden = false;
    RC.gates.render(scr);
  };

  function openApp(scr) {
    const first = !RC.state.unlocked;
    Object.assign(RC.state, { unlocked: true, user: scr.user || '', email: scr.email || '', mailSet: !!scr.mailSet });
    if (scr.prefs) RC.state.prefs = scr.prefs;
    RC.applyTheme((RC.state.prefs || {}).theme || 'system');
    $('gateCard').replaceChildren(); // nothing typed at the gate stays in the page
    $('gate').hidden = true;
    $('app').hidden = false;
    SH.who();
    RC.dock.apply();
    go(page);
    RC.servers.load();
    refreshSignIn();
    readVPNs();
    RC.keys.load();
    lastTouch = 0;
    touch();
    RC.sessions.resume();
    SH.mailBadge(RC.state.mailSet);
    if (first && scr.firstRun) {
      setTimeout(firstRun, 300);
    } else if (first && !RC.state.mailSet && !mailNagged) {
      mailNagged = true;
      setTimeout(() => toast('Password reset by email isn\'t set up yet. Settings › Account & sign-in.', 'warn', 9000), 800);
    }
  }
  function leaveApp() {
    RC.sessions.suspendAsk();
    RC.addserver.drop(); // typed passwords don't stay in the page behind the lock
    RC.files.locked();
    RC.keys.locked();
    RC.notes.dropAll(); // no note text stays in the page behind the lock
    RC.servers.dropParts();
    RC.dock.dropNote();
    RC.vpnpage.locked();
    RC.closeDialogs();
    RC.dock.stopTel();
    RC.state.unlocked = false;
    $('app').hidden = true;
    if (document.activeElement && $('app').contains(document.activeElement)) document.activeElement.blur();
  }

  function firstRun() {
    dialog({
      title: 'One more step: password reset by email',
      body: [h('p', { text: 'If you forget your password, SRT Studio emails you a one-time reset link, after your security questions or your printed code.' }),
        h('p', { text: 'For that it needs a mail account to send from (for Gmail, an app password). Without it, a forgotten password can\'t be reset on this computer.' })],
      actions: [{ text: 'Later' }, { text: 'Set up now', cls: 'primary', fn: () => { RC.settings.open('account'); setTimeout(RC.settings.mailSetup, 50); } }],
    });
  }

  // ---------- pages ----------
  const PAGES = ['sessions', 'files', 'servers', 'vpn', 'keys', 'settings'];
  function go(p) {
    if (!PAGES.includes(p)) return;
    const was = page;
    page = p;
    for (const a of document.querySelectorAll('.rail a[data-page]')) a.classList.toggle('on', a.dataset.page === p);
    for (const id of PAGES) $('pg-' + id).hidden = id !== p;
    if (!RC.state.unlocked) return;
    if (was === 'files' && p !== 'files') RC.files.hidden();
    if (was === 'keys' && p !== 'keys') RC.keys.hidden();
    if (was === 'vpn' && p !== 'vpn') RC.vpnpage.hidden();
    if (p === 'files') RC.files.shown();
    if (p === 'sessions') { RC.sessions.fitActive(); RC.dock.pageShown(); requestAnimationFrame(RC.sessions.focusActive); }
    else RC.dock.pageShown();
    if (p === 'servers') RC.servers.render();
    if (p === 'vpn') { RC.vpnpage.render(); RC.vpnpage.shown(); }
    if (p === 'keys') { RC.keys.render(); RC.keys.shown(); }
    if (p === 'settings') RC.settings.render();
  }
  SH.go = go;
  for (const a of document.querySelectorAll('.rail a[data-page]')) {
    a.addEventListener('click', (e) => {
      e.preventDefault();
      if (a.classList.contains('off')) { toast(a.title, 'info'); return; }
      go(a.dataset.page);
    });
  }

  // ---------- top bar ----------
  SH.who = () => {
    $('avatarBtn').textContent = (RC.state.user || 'Y').trim().charAt(0).toUpperCase() || 'Y';
    $('avatarBtn').setAttribute('aria-label', `Account: ${RC.state.user}`);
  };
  function themeIcon() { $('themeBtn').replaceChildren(icon(RC.isDark() ? 'sun' : 'moon')); }
  RC.themeHooks.push(themeIcon);
  $('themeBtn').addEventListener('click', () => {
    RC.settings.setPrefs({ theme: RC.isDark() ? 'light' : 'dark' });
    if (page === 'settings') RC.settings.render();
    RC.sessions.focusActive();
  });
  SH.lock = async () => {
    if (!RC.state.unlocked) return;
    await Promise.all([RC.settings.flush(), RC.notes.flushAll()]);
    RC.show(await api().Lock());
  };
  $('lockBtn').addEventListener('click', SH.lock);
  SH.signOut = () => {
    const n = RC.sessions.counts();
    dialog({
      title: 'Sign out?',
      body: [h('p', { text: (n.total ? `${RC.plural(n.total, 'session')} will close. ` : '') + 'Next time, SRT Studio asks for your email and password, then your PIN.' })],
      actions: [{ text: 'Cancel' }, { text: 'Sign out', cls: 'danger', fn: async () => {
        await Promise.all([RC.settings.flush(), RC.notes.flushAll()]);
        const scr = await api().SignOut();
        RC.sessions.dropAll();
        RC.files.dropAll();
        RC.show(scr);
      } }],
    });
  };
  $('avatarBtn').addEventListener('click', () => {
    menu($('avatarBtn'), [h('b', { text: RC.state.user }), h('small', { text: RC.state.email })], [
      { text: 'Account & sign-in', icon: 'user', fn: () => RC.settings.open('account') },
      { text: 'PIN & lock', icon: 'keypad', fn: () => RC.settings.open('pin') },
      { text: 'Lock now', icon: 'lock', kbd: 'Ctrl+Shift+L', fn: SH.lock },
      { text: 'Sign out', icon: 'logout', fn: SH.signOut },
    ]);
  });

  // ---------- quick connect (Ctrl+P) ----------
  SH.quick = () => {
    if (!RC.state.unlocked || RC.dialogOpen()) return;
    const inp = h('input', { class: 'inp', placeholder: 'Open a server, or type an action', spellcheck: 'false', autocomplete: 'off', autofocus: true, 'aria-label': 'Search servers and actions' });
    const list = h('div', { class: 'qc-list', role: 'listbox' });
    let items = [], at = 0;
    const ACTIONS = [
      ['Servers', 'server', () => go('servers')], ['Add server', 'plus', () => RC.addserver.open()], ['Files', 'folder', () => go('files')],
      ['Queue & history (transfers)', 'history', () => { go('files'); RC.files.queue(); }], ['Settings', 'sliders', () => go('settings')],
      ['Show or hide the panel', 'dockbottom', () => { go('sessions'); RC.dock.toggle(); }],
      ['Light or dark', 'moon', () => $('themeBtn').click()], ['Lock now', 'lock', SH.lock], ['Sign out', 'logout', SH.signOut],
    ];
    function draw() {
      const q = inp.value.trim().toLowerCase();
      const srv = RC.servers.list.filter((s) => !q || [s.name, s.addr, s.group, s.route, s.user].some((x) => (x || '').toLowerCase().includes(q)))
        .sort((a, b) => (b.lastStart || 0) - (a.lastStart || 0) || a.name.localeCompare(b.name));
      const acts = ACTIONS.filter(([name]) => q && name.toLowerCase().includes(q));
      items = [...srv.map((s) => ({ kind: 's', s })), ...acts.map((a) => ({ kind: 'a', a }))];
      at = Math.min(at, Math.max(0, items.length - 1));
      list.replaceChildren();
      if (srv.length) list.append(h('div', { class: 'label', text: q ? 'Servers' : 'Servers, most recent first' }));
      items.forEach((it, i) => {
        if (it.kind === 'a' && (i === 0 || items[i - 1].kind !== 'a')) list.append(h('div', { class: 'label', text: 'Actions' }));
        const b = it.kind === 's'
          ? h('button', { type: 'button', class: 'qc-item' + (i === at ? ' on' : ''), role: 'option', style: `--c:${RC.serverColor(it.s)}` },
            h('span', { class: 'srv-ico' }, icon(it.s.kind ? 'shield' : 'server')),
            h('span', { class: 'meta' }, h('b', { text: it.s.name }), h('small', { text: `${it.s.user}@${it.s.addr}${it.s.kind ? ' · ' + it.s.route : ''}` })),
            i === at ? h('span', { class: 'kbd', text: 'Enter' }) : null)
          : h('button', { type: 'button', class: 'qc-item' + (i === at ? ' on' : ''), role: 'option' }, icon(it.a[1]), h('span', { class: 'meta' }, h('b', { text: it.a[0] })));
        b.addEventListener('click', () => pick(i));
        b.addEventListener('mousemove', () => { if (at !== i) { at = i; draw(); } });
        list.append(b);
      });
      if (!items.length) list.append(h('p', { class: 'none', text: RC.servers.list.length ? 'Nothing matches.' : 'No servers yet: type "add" for Add server.' }));
      const on = list.querySelector('.qc-item.on');
      if (on) on.scrollIntoView({ block: 'nearest' });
    }
    function pick(i) {
      const it = items[i];
      if (!it) return;
      dlg.close('pick');
      if (it.kind === 's') RC.sessions.open(it.s); else it.a[2]();
    }
    inp.addEventListener('input', () => { at = 0; draw(); });
    inp.addEventListener('keydown', (e) => {
      if (e.key === 'ArrowDown') { e.preventDefault(); at = Math.min(items.length - 1, at + 1); draw(); }
      if (e.key === 'ArrowUp') { e.preventDefault(); at = Math.max(0, at - 1); draw(); }
      if (e.key === 'Enter') { e.preventDefault(); pick(at); }
    });
    const dlg = dialog({ cls: 'qc', scrimCloses: true, body: [h('div', { class: 'qc-inp' }, icon('search'), inp), list,
      h('div', { class: 'qc-foot' }, h('span', {}, h('span', { class: 'kbd', text: '↑ ↓' }), ' move'), h('span', {}, h('span', { class: 'kbd', text: 'Enter' }), ' open in a new tab'),
        h('span', {}, h('span', { class: 'kbd', text: 'Esc' }), ' close'))],
    onClose: (why) => { if (why !== 'pick') RC.sessions.focusActive(); } });
    draw();
  };
  $('quickBtn').addEventListener('click', SH.quick);

  // ---------- status bar ----------
  SH.status = () => {
    const n = RC.sessions.counts();
    let s = n.open === 0 ? 'No sessions' : RC.plural(n.open, 'session');
    if (n.opening) s += ` · opening ${n.opening}`;
    $('stSessions').lastChild.textContent = s;
    $('railSessions').hidden = n.open === 0;
    $('railSessions').textContent = String(n.open);
    drawVPNs();
  };
  function drawVPNs() {
    const used = new Set(RC.sessions.tabs().filter((t) => t.info && t.info.route && (t.state === 'open')).map((t) => t.info.route));
    const show = vpns.filter((v) => v.up || v.activating || used.has(v.name));
    $('stVPN').replaceChildren(...show.map((v) => h('span', { class: 'vpn', title: v.error || (v.user ? `${v.user}'s login` : '') },
      h('span', { class: 'dot ' + (v.up ? 'on' : v.activating ? 'wait' : 'err') }),
      h('span', { text: `${v.name} · ${v.up ? 'up' : v.activating ? 'starting' : 'down'}` }))));
  }
  SH.vpnStates = () => vpns;
  async function readVPNs() {
    try { vpns = (await api().VPNStates()) || []; } catch (_) { return; }
    SH.status();
  }
  async function refreshSignIn() {
    try { const a = await api().Account(); signedInUntil = a.signedInUntil || 0; SH.mailBadge(!!a.mail); } catch (_) { return; }
    drawSignIn();
  }
  function drawSignIn() {
    const left = signedInUntil - Date.now();
    const el = $('stSignIn').lastChild;
    if (!signedInUntil) { el.textContent = 'Signed in'; return; }
    const d = Math.floor(left / 86400000);
    el.textContent = left <= 0 ? 'Sign-in ended: password at the next lock' : d >= 1 ? `Signed in · ${RC.plural(d, 'day')} left` : `Signed in · ${RC.dur(left / 1000)} left`;
    $('stSignIn').classList.toggle('warn-t', left < 86400000);
  }
  setInterval(() => { if (RC.state.unlocked) drawSignIn(); }, 60000);
  SH.mailBadge = (ok) => { RC.state.mailSet = ok; $('railSettings').hidden = ok; RC.tip($('railSettings'), ok ? '' : 'Reset email not set'); };

  // ---------- idle: tell Go the person is here, at most every 5 s (Go does the locking) ----------
  let lastTouch = 0;
  function touch() {
    if (!RC.state.unlocked) return;
    const now = Date.now();
    if (now - lastTouch < 5000) return;
    lastTouch = now;
    api().Touch();
  }
  for (const ev of ['keydown', 'pointerdown', 'pointermove', 'wheel']) document.addEventListener(ev, touch, { capture: true, passive: true });

  // ---------- keys that work everywhere ----------
  document.addEventListener('keydown', (e) => {
    if (!RC.state.unlocked) return;
    const k = e.key.toLowerCase();
    if (e.ctrlKey && e.shiftKey && !e.altKey && k === 'l') { e.preventDefault(); SH.lock(); return; }
    if (RC.dialogOpen()) return;
    if (e.ctrlKey && !e.shiftKey && !e.altKey && k === 'p') { e.preventDefault(); SH.quick(); return; }
    if (e.ctrlKey && e.shiftKey && !e.altKey && k === 't') { e.preventDefault(); SH.quick(); return; }
    if (e.ctrlKey && !e.shiftKey && !e.altKey && k === ',') { e.preventDefault(); go('settings'); return; }
    if (page === 'sessions') {
      if (e.ctrlKey && !e.shiftKey && !e.altKey && k === 'j') { e.preventDefault(); RC.dock.toggle(); return; }
      if (RC.sessions.keys(e)) e.preventDefault();
    }
    if (page === 'files' && RC.files.keys(e)) e.preventDefault();
  }, true);

  // ---------- events from Go ----------
  function wire() {
    RC.sessions.wire();
    RC.files.wire();
    RC.dock.wire();
    RC.notes.wire();
    RC.forwards.wire();
    RC.display.wire();
    RC.on('servers:changed', () => { if (RC.state.unlocked) { RC.servers.load(); RC.keys.load(); } });
    RC.on('app:screen', (scr) => RC.show(scr));
    // the app locks by itself (the screen locks, sleep): typed notes are saved first, then Go is told;
    // never more than about 900 ms
    RC.on('app:willlock', async () => {
      const saved = Promise.all([RC.notes.flushAll(), RC.settings.flush()]).catch(() => {});
      await Promise.race([saved, new Promise((r) => setTimeout(r, 900))]);
      const a = window.go && window.go.main && window.go.main.App;
      if (a && typeof a.LockReady === 'function') { try { await a.LockReady(); } catch (_) { /* it locks anyway */ } }
    });
    RC.on('app:notice', (msg) => toast(msg, 'info', 8000));
    RC.on('vpn:states', (st) => {
      vpns = st || [];
      SH.status();
      RC.settings.vpnChanged();
      RC.vpnpage.states(vpns);
      if (RC.dock.tab() === 'info') RC.dock.render();
    });
    RC.on('vpn:changed', () => { readVPNs(); RC.vpnpage.changed(); });
    RC.on('log:new', (r) => RC.vpnpage.added(r));
    RC.on('health:changed', () => { RC.keys.changed(); RC.vpnpage.changed(); });
    RC.on('conn:open', (id) => { RC.vpnpage.changed(); RC.files.connOpen(id); });
  }
  window.addEventListener('focus', () => { if (RC.state.unlocked) { RC.servers.load(); refreshSignIn(); } });

  async function boot(tries) {
    if (!window.go || !window.runtime) {
      if (tries < 200) setTimeout(() => boot(tries + 1), 25);
      return;
    }
    RC.initialTheme();
    RC.fillIcons();
    themeIcon();
    wire();
    try { RC.plat = await api().Platform(); } catch (_) { /* the defaults */ }
    document.documentElement.dataset.os = RC.plat.os;
    RC.show(await api().Start());
  }
  boot(0);
})();
