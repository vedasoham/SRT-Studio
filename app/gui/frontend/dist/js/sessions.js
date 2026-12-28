'use strict';
// Sessions: one tab per open server, each with its own xterm.js terminal. Progress, questions and the
// terminal's output come from Go as events (conn:step, conn:ask, term:ready, term:out, term:end).
(() => {
  const { $, api, rt, h, icon, toast, dialog } = RC;
  const S = RC.sessions = {};
  const tabs = new Map(); // id -> tab
  let active = null;

  // ---------- the terminal's look ----------
  function termTheme() {
    const cs = getComputedStyle(document.documentElement);
    const v = (n) => cs.getPropertyValue(n).trim();
    return {
      background: v('--term-bg'), foreground: v('--term-fg'), cursor: v('--accent'), cursorAccent: v('--term-bg'), selectionBackground: v('--term-sel'),
      black: v('--t-black'), red: v('--t-red'), green: v('--t-green'), yellow: v('--t-yellow'), blue: v('--t-blue'), magenta: v('--t-magenta'),
      cyan: v('--t-cyan'), white: v('--t-white'), brightBlack: v('--tb-black'), brightRed: v('--tb-red'), brightGreen: v('--tb-green'),
      brightYellow: v('--tb-yellow'), brightBlue: v('--tb-blue'), brightMagenta: v('--tb-magenta'), brightCyan: v('--tb-cyan'), brightWhite: v('--tb-white'),
    };
  }
  const prefs = () => RC.state.prefs || {};
  function termOptions() {
    const p = prefs();
    return {
      fontFamily: '"Ubuntu Sans Mono", "Ubuntu Mono", "JetBrains Mono", "DejaVu Sans Mono", monospace',
      fontSize: p.fontSize || 14, lineHeight: 1.12, cursorBlink: p.cursorBlink !== false, cursorStyle: p.cursor || 'block',
      scrollback: p.scrollback || 5000, theme: termTheme(), minimumContrastRatio: RC.isDark() ? 1 : 3,
      drawBoldTextInBrightColors: false, allowProposedApi: true, macOptionIsMeta: true,
    };
  }
  RC.themeHooks.push(() => {
    for (const t of tabs.values()) {
      t.term.options.theme = termTheme();
      t.term.options.minimumContrastRatio = RC.isDark() ? 1 : 3;
    }
  });
  // Settings › Terminal changed (or the zoom keys)
  S.applyPrefs = () => {
    const o = termOptions();
    for (const t of tabs.values()) {
      for (const k of ['fontSize', 'cursorBlink', 'cursorStyle', 'scrollback']) {
        if (t.state === 'open' || k !== 'cursorBlink') t.term.options[k] = o[k];
      }
      fitTab(t);
    }
  };

  // ---------- tabs ----------
  S.newId = () => newId();
  function newId() {
    const a = new Uint8Array(8);
    crypto.getRandomValues(a);
    return [...a].map((b) => b.toString(16).padStart(2, '0')).join('');
  }
  const visible = () => RC.state.unlocked && !$('pg-sessions').hidden;
  function fitTab(t) {
    if (!t || t.pane.hidden || !visible()) return;
    try { t.fit.fit(); } catch (_) { /* not laid out yet */ }
  }
  // never from another page: a tab coming back in the background must not take the keys
  function focusTab(t) { if (t && t.state === 'open' && visible() && !RC.dialogOpen()) t.term.focus(); }
  S.fitActive = () => { const t = tabs.get(active); if (t) { fitTab(t); } };
  S.focusActive = () => focusTab(tabs.get(active));

  // open(server): server is a ServerView from the server list
  S.open = (srv, before) => {
    if (!srv) return;
    RC.shell.go('sessions');
    const id = newId();
    const t = { id, srv, name: srv.name, state: 'opening', inq: '', sending: false, closing: false, stepRows: new Map(), info: null };
    t.tb = h('div', { class: 'ctab', role: 'tab', 'aria-selected': 'false', dataset: { state: 'opening' }, style: `--c:${RC.serverColor(srv)}`, title: `${srv.user}@${srv.addr}` },
      h('span', { class: 'cdot' }), h('span', { class: 'nm', text: srv.name }),
      srv.kind ? h('span', { class: 'badge ' + RC.kindClass(srv.kind) }, icon('shield'), RC.kindLabel(srv.kind)) : null,
      h('span', { class: 'busy', text: 'connecting…' }));
    const x = h('button', { type: 'button', class: 'iconbtn sm x', title: 'Close tab', kbd: 'Ctrl+Shift+W', 'aria-label': 'Close ' + srv.name }, icon('x'));
    t.tb.append(x);
    t.tb.addEventListener('mousedown', (e) => { if (e.button === 0 && !x.contains(e.target)) activate(id); });
    t.tb.addEventListener('auxclick', (e) => { if (e.button === 1) closeTab(id); });
    x.addEventListener('click', (e) => { e.stopPropagation(); closeTab(id); });
    if (before && before.parentNode === $('tabs')) $('tabs').insertBefore(t.tb, before); else $('tabs').append(t.tb);

    t.pane = h('div', { class: 'tpane' });
    t.banner = h('div', { class: 'banner', hidden: true });
    t.xt = h('div', { class: 'xt' });
    t.stepList = h('div', { class: 'list' });
    t.openTitle = h('h3', {}, h('span', { class: 'spin' }), h('span', { text: `Opening ${srv.name}` }));
    t.openFoot = h('div', { class: 'row end' }, h('button', { type: 'button', class: 'btn', text: 'Cancel', title: 'Stop connecting', onclick: () => closeTab(id) }));
    t.opening = h('div', { class: 'opening' }, h('div', { class: 'card' }, t.openTitle, t.stepList, t.openFoot));
    t.pane.append(t.banner, t.xt, t.opening);
    $('panes').append(t.pane);

    t.term = new Terminal(termOptions());
    t.fit = new FitAddon.FitAddon();
    t.term.loadAddon(t.fit);
    t.search = new SearchAddon.SearchAddon();
    t.term.loadAddon(t.search);
    try { t.term.loadAddon(new Unicode11Addon.Unicode11Addon()); t.term.unicode.activeVersion = '11'; } catch (_) { /* older engine: plain widths */ }
    t.term.open(t.xt);
    t.term.onData((d) => send(t, d));
    t.term.onBinary((d) => send(t, d));
    t.term.onResize(({ cols, rows }) => { if (t.state === 'open' || t.state === 'opening') api().Resize(id, cols, rows); });
    t.term.attachCustomKeyEventHandler((e) => termKey(e, t));
    // OSC 7: a shell that says its folder (file://host/path); Files follows it when the server can't be asked
    t.term.parser.registerOscHandler(7, (data) => {
      const m = /^file:\/\/[^/]*(\/.*)$/.exec(data);
      if (m) { try { t.cwd = decodeURIComponent(m[1]); } catch (_) { t.cwd = m[1]; } }
      return true;
    });
    t.term.onSelectionChange(() => {
      if (!prefs().copyOnSelect) return;
      const s = t.term.getSelection();
      if (s) rt().ClipboardSetText(s);
    });
    t.search.onDidChangeResults((r) => { if (t.id === active) findCount(r); });
    t.xt.addEventListener('contextmenu', (e) => {
      if (!prefs().rightClickPaste) return;
      e.preventDefault();
      paste(t);
    });
    tabs.set(id, t);
    activate(id);
    fitTab(t);
    api().Open(id, srv.name, t.term.cols, t.term.rows).catch((e) => ended(t, { reason: 'failed', msg: String(e) }));
    changed();
  };

  function activate(id) {
    active = id;
    for (const t of tabs.values()) {
      const on = t.id === id;
      t.tb.classList.toggle('on', on);
      t.tb.setAttribute('aria-selected', on ? 'true' : 'false');
      t.pane.hidden = !on;
    }
    $('empty').hidden = tabs.size > 0;
    const t = tabs.get(id);
    if (t) {
      t.tb.scrollIntoView({ block: 'nearest', inline: 'nearest' });
      requestAnimationFrame(() => { fitTab(t); focusTab(t); });
    }
    closeFind();
    sessbar();
    RC.dock.tabChanged();
  }
  S.activate = activate;
  function order() {
    return [...$('tabs').children].map((tb) => [...tabs.values()].find((t) => t.tb === tb)).filter(Boolean);
  }
  function cycle(dir) {
    const ids = order().map((t) => t.id);
    if (ids.length < 2) return;
    const i = ids.indexOf(active);
    activate(ids[(i + dir + ids.length) % ids.length]);
  }

  function closeTab(id) {
    const t = tabs.get(id);
    if (!t) return;
    if (t.state === 'open' || t.state === 'opening') {
      t.closing = true;
      api().CloseTab(id);
    }
    removeTab(t);
  }
  S.closeActive = () => { if (active) closeTab(active); };
  function removeTab(t) {
    const list = order();
    const at = list.indexOf(t);
    t.term.dispose();
    t.tb.remove();
    t.pane.remove();
    tabs.delete(t.id);
    if (active === t.id) {
      active = null;
      const rest = order();
      const next = rest[Math.min(at, rest.length - 1)];
      if (next) activate(next.id);
      else { sessbar(); RC.dock.tabChanged(); }
    }
    $('empty').hidden = tabs.size > 0;
    changed();
  }
  function reopen(t) {
    const before = t.tb.nextSibling;
    const srv = (RC.servers.byId(t.srv.id)) || t.srv;
    if (t.state === 'open' || t.state === 'opening') { t.closing = true; api().CloseTab(t.id); }
    removeTab(t);
    S.open(srv, before);
  }

  // Keys go to the server one call at a time, so they arrive in the order they were typed.
  function send(t, d) {
    if (t.state !== 'open' || !RC.state.unlocked) return;
    t.inq += d;
    if (!t.sending) flushInput(t);
  }
  async function flushInput(t) {
    t.sending = true;
    try {
      while (t.inq) {
        const chunk = t.inq;
        t.inq = '';
        await api().Write(t.id, chunk);
      }
    } catch (_) {
      t.inq = '';
    } finally {
      t.sending = false;
    }
  }
  function paste(t) {
    rt().ClipboardGetText().then((s) => { if (s && t.state === 'open') t.term.paste(s); });
  }

  // keys the terminal leaves to the window
  function termKey(e, t) {
    if (e.type !== 'keydown') return true;
    const k = e.key.toLowerCase();
    if (e.ctrlKey && e.shiftKey && !e.altKey) {
      // preventDefault: otherwise the web view also runs its own copy or paste, and the text is pasted twice
      if (k === 'c') { e.preventDefault(); const s = t.term.getSelection(); if (s) rt().ClipboardSetText(s); return false; }
      if (k === 'v') { e.preventDefault(); paste(t); return false; }
      if (['w', 'l', 'f', 't', 'p'].includes(k)) return false;
    }
    if (e.ctrlKey && !e.shiftKey && !e.altKey && ['p', 'j', '=', '+', '-', '0'].includes(k)) return false;
    if (e.ctrlKey && (e.key === 'PageDown' || e.key === 'PageUp' || e.key === 'Tab')) return false;
    return true;
  }
  S.keys = (e) => {
    const k = e.key.toLowerCase();
    if (e.ctrlKey && e.shiftKey && !e.altKey) {
      if (k === 'w') { S.closeActive(); return true; }
      if (k === 'f') { openFind(); return true; }
    }
    if (e.ctrlKey && !e.altKey && (e.key === 'PageDown' || e.key === 'PageUp')) { cycle(e.key === 'PageDown' ? 1 : -1); return true; }
    if (e.ctrlKey && !e.altKey && e.key === 'Tab') { cycle(e.shiftKey ? -1 : 1); return true; }
    if (e.ctrlKey && !e.shiftKey && !e.altKey && (k === '=' || k === '+' || k === '-' || k === '0')) {
      const now = prefs().fontSize || 14;
      const size = k === '0' ? 14 : Math.max(10, Math.min(24, now + (k === '-' ? -1 : 1)));
      if (size !== now) RC.settings.setPrefs({ fontSize: size });
      return true;
    }
    return false;
  };

  // ---------- the bar above the terminal ----------
  function sessbar() {
    const bar = $('sessbar');
    const t = tabs.get(active);
    if (!t || !t.info || t.state === 'failed') { bar.hidden = true; return; }
    const i = t.info;
    const kids = [];
    if (t.state === 'open') {
      kids.push(h('span', { class: 'keychip', title: `${i.hostKeyType || ''} ${i.hostKeyFp || ''}`.trim() || null }, icon('lock'), 'Host key verified'));
    } else if (t.state === 'reconnecting') {
      kids.push(h('span', { class: 'keychip warn' }, icon('refresh'), 'Reconnecting'));
    } else {
      kids.push(h('span', { class: 'keychip ' + (t.state === 'dropped' ? 'err' : 'warn') }, icon(t.state === 'dropped' ? 'alert' : 'power'), t.state === 'dropped' ? 'Dropped' : 'Closed'));
    }
    kids.push(h('span', { class: 'who', text: `${i.user}@${i.name}` }), h('span', { class: 'at', text: i.addr }));
    if (i.kind) kids.push(h('span', { class: 'badge ' + RC.kindClass(i.kind), title: i.vpnUser ? `VPN login: ${i.vpnUser}` : null }, icon('shield'), i.route));
    const findB = h('button', { type: 'button', class: 'btn ghost', title: 'Search the output', kbd: 'Ctrl+Shift+F', onclick: openFind }, icon('search'), 'Find');
    const recB = h('button', { type: 'button', class: 'btn ghost', title: 'Log in again', onclick: () => reopen(t) }, icon('refresh'), 'Reconnect');
    const panelB = h('button', { type: 'button', class: 'btn ghost' + (RC.dock.shown() ? ' on' : ''), title: 'Show or hide panel', kbd: 'Ctrl+J', onclick: () => RC.dock.toggle() }, icon('dock' + (prefs().dockSide || 'bottom')), 'Panel');
    const dsrv = RC.servers.byId(t.srv.id) || t.srv;
    const dispB = dsrv.display && t.state === 'open'
      ? h('button', { type: 'button', class: 'btn ghost', title: 'Open remote desktop', dataset: { dpbar: '1' }, onclick: (e) => RC.display.open(dsrv, '', e.currentTarget) }, icon('monitor'), 'Display') : null;
    kids.push(h('span', { class: 'end' }, findB, dispB, t.state === 'reconnecting' ? null : recB, panelB));
    bar.replaceChildren(...kids);
    bar.hidden = false;
  }
  S.sessbar = sessbar;

  // ---------- find ----------
  const findOpts = () => ({
    decorations: { matchBackground: '#F6C87766', matchOverviewRuler: '#F6C877', activeMatchBackground: '#8C7CF099', activeMatchColorOverviewRuler: '#8C7CF0' },
  });
  function openFind() {
    const t = tabs.get(active);
    if (!t || !t.info) return;
    $('findbar').hidden = false;
    const sel = t.term.getSelection();
    if (sel && !sel.includes('\n')) $('findInp').value = sel;
    $('findInp').select();
    $('findInp').focus();
    requestAnimationFrame(() => fitTab(t));
    if ($('findInp').value) find(1, true);
  }
  function closeFind() {
    if ($('findbar').hidden) return;
    $('findbar').hidden = true;
    $('findCount').textContent = '';
    const t = tabs.get(active);
    for (const x of tabs.values()) { try { x.search.clearDecorations(); } catch (_) { /* fine */ } }
    if (t) requestAnimationFrame(() => { fitTab(t); focusTab(t); });
  }
  function find(dir, incremental) {
    const t = tabs.get(active);
    const q = $('findInp').value;
    if (!t || !q) { $('findCount').textContent = ''; return; }
    const o = Object.assign(findOpts(), { incremental: !!incremental });
    const ok = dir > 0 ? t.search.findNext(q, o) : t.search.findPrevious(q, o);
    if (!ok) $('findCount').textContent = 'No match';
  }
  function findCount(r) {
    if (!r || r.resultCount === 0) { $('findCount').textContent = $('findInp').value ? 'No match' : ''; return; }
    $('findCount').textContent = r.resultIndex >= 0 ? `${r.resultIndex + 1} of ${r.resultCount}` : `${r.resultCount} found`;
  }
  $('findInp').addEventListener('input', () => find(1, true));
  $('findInp').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') { e.preventDefault(); find(e.shiftKey ? -1 : 1); }
    if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closeFind(); }
  });
  $('findNext').addEventListener('click', () => find(1));
  $('findPrev').addEventListener('click', () => find(-1));
  $('findClose').addEventListener('click', closeFind);

  // ---------- events from Go ----------
  const STEP_IC = { ok: 'check', fail: 'x', skip: 'chevright', start: 'dots' };
  function stepRow(t, step, status, detail) {
    let r = t.stepRows.get(step);
    if (!r) {
      r = h('div', { class: 'step' }, h('span', { class: 'si' }), h('span', { class: 'sn', text: step }), h('span', { class: 'sd' }));
      t.stepList.append(r);
      t.stepRows.set(step, r);
    }
    r.dataset.s = status;
    r.children[0].replaceChildren(icon(STEP_IC[status] || 'dots'));
    r.children[2].textContent = detail || '';
  }
  function b64bytes(s) {
    const bin = atob(s);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }
  function setState(t, s) {
    t.state = s;
    t.tb.dataset.state = s;
    const busyEl = t.tb.querySelector('.busy');
    if (busyEl) busyEl.remove();
  }
  function ended(t, ev) {
    if (t.closing || !tabs.has(t.id)) return;
    clearInterval(t.retryTick);
    if (ev.reason === 'failed') {
      setState(t, 'failed');
      t.opening.hidden = false;
      t.openTitle.replaceChildren(h('span', { class: 'err-t' }, icon('alert')), h('span', { text: `Couldn't open ${t.name}` }));
      const stepSaidIt = [...t.stepRows.values()].some((r) => r.dataset.s === 'fail');
      const box = h('div', { class: 'fail-box' });
      if (!stepSaidIt || !ev.hint) box.append(h('b', { text: ev.msg || 'It failed.' }));
      if (ev.hint) box.append(h('p', { text: ev.hint }));
      t.openFoot.replaceChildren(h('button', { type: 'button', class: 'btn', text: 'Close tab', onclick: () => closeTab(t.id) }),
        h('button', { type: 'button', class: 'btn primary', onclick: () => reopen(t) }, icon('refresh'), 'Try again'));
      t.openFoot.before(box);
      changed();
      return;
    }
    const dropped = ev.reason === 'dropped';
    setState(t, dropped ? 'dropped' : 'ended');
    t.opening.hidden = true;
    t.term.options.disableStdin = true;
    t.term.options.cursorBlink = false;
    t.banner.className = 'banner' + (dropped ? ' bad' : '');
    t.banner.replaceChildren(h('b', { text: dropped ? (ev.msg || 'The connection dropped.') : 'Session closed.' }), h('span', { class: 'grow', text: dropped ? ev.hint || '' : '' }),
      h('button', { type: 'button', class: 'btn sm', text: 'Close tab', onclick: () => closeTab(t.id) }),
      h('button', { type: 'button', class: 'btn sm primary', onclick: () => reopen(t) }, icon('refresh'), 'Open again'));
    t.banner.hidden = false;
    fitTab(t);
    changed();
  }

  // The link dropped and Go reconnects by itself (Settings › Connections): the terminal keeps its
  // scrollback; a banner says what it tries, and a new shell starts below once it's back.
  function reconnecting(t, ev) {
    if (t.closing || !tabs.has(t.id)) return;
    if (t.state !== 'reconnecting') {
      setState(t, 'reconnecting');
      t.dropAt = Date.now();
      t.term.options.disableStdin = true;
      t.term.options.cursorBlink = false;
      t.stepRows.clear();
      t.stepList.replaceChildren();
      changed();
    }
    clearInterval(t.retryTick);
    const what = h('span', { class: 'grow' });
    const draw = () => {
      const parts = [];
      if (ev.step) parts.push(`${ev.step}: ${ev.msg}`);
      if (ev.next) {
        const s = Math.max(0, Math.round((ev.next - Date.now()) / 1000));
        parts.push(s > 0 ? `next try in ${s} s` : 'trying…');
      } else parts.push('trying…');
      if (ev.try) parts.push(`try ${ev.try + 1}`);
      what.textContent = parts.join(' · ');
    };
    draw();
    if (ev.next) t.retryTick = setInterval(draw, 1000);
    t.banner.className = 'banner warn';
    t.banner.replaceChildren(h('span', { class: 'spin' }), h('b', { text: `${ev.msg && !ev.step ? ev.msg + ' ' : ''}Reconnecting…` }), what,
      h('button', { type: 'button', class: 'btn sm', text: 'Close tab', title: 'Stop and close', onclick: () => closeTab(t.id) }),
      h('button', { type: 'button', class: 'btn sm primary', title: 'Try at once', onclick: () => api().RetryTab(t.id) }, icon('refresh'), 'Try now'));
    t.banner.hidden = false;
    fitTab(t);
  }
  function backAgain(t) {
    clearInterval(t.retryTick);
    const away = t.dropAt ? Math.round((Date.now() - t.dropAt) / 1000) : 0;
    const at = new Date().toTimeString().slice(0, 5);
    t.term.write(`\r\n\x1b[2m── reconnected at ${at}${away ? ` after ${RC.dur(away)}` : ''} · a new shell; the one above ended with the drop ──\x1b[0m\r\n`);
    t.term.options.disableStdin = false;
    t.term.options.cursorBlink = prefs().cursorBlink;
    t.banner.hidden = true;
    t.dropAt = 0;
  }

  function changed() {
    if (active && tabs.get(active)) sessbar();
    RC.shell.status();
    RC.dock.tabChanged();
  }
  S.counts = () => {
    const all = [...tabs.values()];
    return { open: all.filter((t) => t.state === 'open').length, opening: all.filter((t) => t.state === 'opening').length, total: all.length };
  };
  S.activeTab = () => tabs.get(active) || null;
  // after a sign-out: Go has closed every session; the tabs go too
  S.dropAll = () => {
    askQueue.length = 0;
    for (const t of [...tabs.values()]) { t.closing = true; removeTab(t); }
  };
  S.tabs = () => order();

  // ---------- other owners of connect steps and questions (the Files pane, a server test) ----------
  // owner(id, {name: () => string, step(step, status, detail), show()}); unowner(id) when done
  const owners = new Map();
  S.owner = (id, o) => owners.set(id, o);
  S.unowner = (id) => owners.delete(id);
  // stepList(): an element plus step(step, status, detail), the same rows a tab shows
  S.stepList = () => {
    const el = h('div', { class: 'steplist' });
    const rows = new Map();
    return {
      el, rows,
      clear: () => { rows.clear(); el.replaceChildren(); },
      failed: () => [...rows.values()].some((r) => r.dataset.s === 'fail'),
      step: (step, status, detail) => stepRow({ stepRows: rows, stepList: el }, step, status, detail),
    };
  };

  // ---------- questions while opening (host key, VPN login switch, server prompts) ----------
  const askQueue = [];
  let asking = null; // {q, dlg}
  S.suspendAsk = () => {
    if (asking) { askQueue.unshift(asking.q); const d = asking.dlg; asking = null; d.close('suspend'); }
  };
  function nextAsk() {
    if (asking || !RC.state.unlocked || !askQueue.length) return;
    const q = askQueue.shift();
    const own = owners.get(q.id);
    const t = tabs.get(q.id) || (own && { name: own.name() });
    if (!t) { api().Answer(q.ask, false, ''); nextAsk(); return; }
    if (own) { if (own.show) own.show(); } else activate(q.id);
    let title, body, yes, no, input = null;
    if (q.kind === 'hostkey') {
      title = `New host key for ${t.name}`;
      body = [h('p', { text: `The host key of ${q.host} is new to this computer:` }), h('div', { class: 'fp', text: `${q.keyType}  ${q.fp}` }),
        h('p', { text: 'If you can, compare it with the one the server\'s admin gives you. Trusting it saves it to known_hosts.' })];
      yes = 'Trust and save'; no = 'Don\'t trust';
    } else if (q.kind === 'switch') {
      title = `Switch ${q.vpn} to another login?`;
      body = [h('p', { text: `${q.vpn} is up with ${q.current}'s login; ${t.name} uses ${q.wanted}'s.` }),
        h('p', { text: 'Switching ends the other login: its sessions through this VPN will drop.' })];
      yes = 'Switch'; no = 'Keep it';
    } else if (q.kind === 'route') {
      title = `${t.name}: office or away?`;
      body = [h('p', { text: `Office: straight there, no VPN. Away: through ${q.vpn}.` }),
        q.last ? h('p', { class: 'hint', text: `Last time: ${q.last === 'vpn' ? 'away, through the VPN' : 'office'}.` }) : null];
    } else {
      title = `${t.name} asks`;
      input = h('input', { class: 'inp', type: q.echo ? 'text' : 'password', autocomplete: 'off', spellcheck: 'false', autofocus: true, 'aria-label': 'Answer' });
      body = [h('div', { class: 'fp', text: q.text }), input];
      yes = 'Send'; no = 'Cancel';
    }
    let answered = false;
    const answer = (ok, val) => {
      if (answered) return;
      answered = true;
      const v = val !== undefined ? val : input && ok ? input.value : '';
      if (input) input.value = '';
      api().Answer(q.ask, ok, v);
    };
    const yn = q.kind !== 'question';
    const away = q.last === 'vpn';
    const actions = q.kind === 'route'
      ? [{ text: 'Cancel', title: 'Don\'t connect', fn: () => { answer(false); } },
        { text: 'Away', icon: 'shield', cls: away ? 'primary' : '', title: 'Through the VPN', fn: () => { answer(true, 'vpn'); } },
        { text: 'Office', icon: 'building', cls: away ? '' : 'primary', title: 'Straight there, no VPN', fn: () => { answer(true, 'direct'); } }]
      : [{ text: no, fn: () => { answer(false); } }, { text: yes, cls: 'primary', submit: !yn, fn: () => { answer(true); } }];
    const dlg = dialog({
      title, body, closeable: true, actions,
      onClose: (why) => {
        if (why === 'suspend') return;
        if (asking && asking.q === q) asking = null;
        if (!answered && why !== 'unask') answer(false);
        setTimeout(nextAsk);
        if (why !== 'lock' && !own) setTimeout(() => focusTab(tabs.get(active)));
      },
    });
    asking = { q, dlg };
    // a yes to a host key or a switch needs its own click, not Enter in passing: start on the safe answer
    if (q.kind === 'route') setTimeout(() => { const b = dlg.root.querySelector('.dialog-f .btn.primary'); if (b) b.focus(); });
    else if (yn) setTimeout(() => { const b = dlg.root.querySelector('.dialog-f .btn'); if (b) b.focus(); });
  }
  S.nextAsk = nextAsk;

  S.wire = () => {
    RC.on('conn:step', (ev) => {
      const t = tabs.get(ev.id);
      if (t) {
        stepRow(t, ev.step, ev.status, ev.detail);
        const g = t.state === 'reconnecting' && t.banner.querySelector('.grow');
        if (g && ev.status !== 'skip') { clearInterval(t.retryTick); g.textContent = `${ev.step}: ${ev.detail || ev.status}`; }
        return;
      }
      const o = owners.get(ev.id);
      if (o) o.step(ev.step, ev.status, ev.detail);
    });
    RC.on('conn:ask', (q) => { askQueue.push(q); nextAsk(); });
    RC.on('conn:unask', (askId) => {
      const i = askQueue.findIndex((q) => q.ask === askId);
      if (i >= 0) askQueue.splice(i, 1);
      if (asking && asking.q.ask === askId) { const d = asking.dlg; asking = null; d.close('unask'); }
    });
    RC.on('term:dropped', (ev) => { const t = tabs.get(ev.id); if (t) reconnecting(t, { msg: ev.msg }); });
    RC.on('term:retry', (ev) => { const t = tabs.get(ev.id); if (t) reconnecting(t, ev); });
    RC.on('term:ready', (ev) => {
      const t = tabs.get(ev.id);
      if (!t || t.closing) return;
      if (t.state === 'reconnecting' || ev.again) backAgain(t);
      setState(t, 'open');
      t.info = ev;
      t.tb.title = `${ev.user}@${ev.addr}${ev.route ? ' · through ' + ev.route : ''}`;
      // the badge shows the VPN this connection went through: none in the office
      const badge = t.tb.querySelector(':scope > .badge');
      if (badge) badge.remove();
      if (ev.kind) t.tb.querySelector('.nm').after(h('span', { class: 'badge ' + RC.kindClass(ev.kind) }, icon('shield'), RC.kindLabel(ev.kind)));
      t.opening.hidden = true;
      fitTab(t);
      api().Resize(t.id, t.term.cols, t.term.rows);
      if (t.id === active) focusTab(t);
      const srv = ev.serverId && RC.servers.byId(ev.serverId);
      if (srv) { srv.lastStart = Date.now(); RC.servers.refreshDetail(); } // "Last session" without a reload
      changed();
    });
    RC.on('term:out', (id, b64) => { const t = tabs.get(id); if (t) t.term.write(b64bytes(b64)); });
    RC.on('term:end', (ev) => { const t = tabs.get(ev.id); if (t) ended(t, ev); });
  };

  // after an unlock: lay the terminal out again and go on with any question
  S.resume = () => {
    const t = tabs.get(active);
    requestAnimationFrame(() => { if (t) { fitTab(t); focusTab(t); } });
    nextAsk();
  };

  let fitQueued = false;
  S.refit = () => {
    if (fitQueued) return;
    fitQueued = true;
    requestAnimationFrame(() => { fitQueued = false; const t = tabs.get(active); if (t) fitTab(t); });
  };
  window.addEventListener('resize', S.refit);

  // ---------- the empty page: recent servers ----------
  S.renderEmpty = () => {
    const list = (RC.servers.list || []).slice().sort((a, b) => (b.lastStart || 0) - (a.lastStart || 0) || a.name.localeCompare(b.name)).slice(0, 6);
    const box = $('recent');
    box.replaceChildren();
    if (!list.length) {
      box.append(h('p', { class: 'hint', style: 'grid-column:1/-1' }, 'No servers saved yet. ', h('button', { type: 'button', class: 'link', onclick: () => RC.addserver.open() }, 'Add your first server'), '.'));
      return;
    }
    box.append(h('div', { class: 'label', text: list.some((s) => s.lastStart) ? 'Recent servers' : 'Saved servers' }));
    for (const s of list) {
      box.append(h('button', { type: 'button', class: 'rcard', style: `--c:${RC.serverColor(s)}`, onclick: () => S.open(s), title: 'Open a session' },
        h('span', { class: 'cdot' }), h('span', { class: 'meta' }, h('b', { text: s.name }), h('small', { text: `${s.user}@${s.addr}` })),
        s.kind ? h('span', { class: 'badge ' + RC.kindClass(s.kind), style: 'margin-left:auto' }, RC.kindLabel(s.kind)) : null));
    }
  };
  $('emptyOpen').addEventListener('click', () => RC.shell.quick());
  $('newTabBtn').addEventListener('click', () => RC.shell.quick());
})();
