'use strict';
// The dock panel under (or beside) the terminal: Telemetry, Info, Ports, History, Notes. It can sit at
// the bottom, right, left or top, be resized, or be hidden; the side, size and tab are kept in Settings.
(() => {
  const { $, api, h, icon } = RC;
  const D = RC.dock = {};
  const split = $('split'), dock = $('dock'), body = $('dockBody'), resizer = $('resizer');
  const prefs = () => RC.state.prefs || {};
  let telOn = null; // the tab whose readings are coming in
  const hist = new Map(); // tab id -> {cpu: [], mem: [], rx: [], tx: [], last}
  const KEEP = 90; // samples kept for the small graphs (3 minutes at one every 2 s)

  D.shown = () => prefs().dockShown !== false;
  D.side = () => prefs().dockSide || 'bottom';
  D.tab = () => prefs().dockTab || 'telemetry';

  // ---------- layout ----------
  function layout() {
    const side = D.side();
    split.dataset.side = side;
    split.classList.toggle('nodock', !D.shown());
    dock.style.flexBasis = clampSize(prefs().dockSize || 250) + 'px';
    for (const b of dock.querySelectorAll('.dock-sides [data-side]')) b.classList.toggle('on', b.dataset.side === side);
    for (const b of dock.querySelectorAll('.dock-tabs [data-dt]')) {
      const on = b.dataset.dt === D.tab();
      b.classList.toggle('on', on);
      b.setAttribute('aria-selected', String(on));
    }
    RC.sessions.refit();
  }
  function room() {
    const r = split.getBoundingClientRect();
    return D.side() === 'left' || D.side() === 'right' ? r.width : r.height;
  }
  function clampSize(px) {
    const max = Math.max(140, Math.min(900, room() - 180));
    return Math.round(Math.max(140, Math.min(max, px)));
  }
  D.apply = () => { layout(); render(); };
  D.toggle = () => {
    RC.settings.setPrefs({ dockShown: !D.shown() });
    layout();
    render();
    RC.sessions.sessbar();
  };

  for (const b of dock.querySelectorAll('.dock-sides [data-side]')) {
    b.addEventListener('click', () => { RC.settings.setPrefs({ dockSide: b.dataset.side }); layout(); RC.sessions.sessbar(); });
  }
  $('dockHide').addEventListener('click', D.toggle);
  for (const b of dock.querySelectorAll('.dock-tabs [data-dt]')) {
    b.addEventListener('click', () => { RC.settings.setPrefs({ dockTab: b.dataset.dt }); layout(); render(); });
  }

  // drag (or arrow keys on) the bar between the terminal and the panel
  resizer.addEventListener('pointerdown', (e) => {
    if (e.button !== 0) return;
    e.preventDefault();
    resizer.setPointerCapture(e.pointerId);
    resizer.classList.add('drag');
    const r = split.getBoundingClientRect();
    const side = D.side();
    let size = prefs().dockSize || 250;
    const move = (ev) => {
      const px = side === 'bottom' ? r.bottom - 8 - ev.clientY : side === 'top' ? ev.clientY - r.top - 8 : side === 'right' ? r.right - 8 - ev.clientX : ev.clientX - r.left - 8;
      size = clampSize(px);
      dock.style.flexBasis = size + 'px';
      RC.sessions.refit();
    };
    const up = () => {
      resizer.classList.remove('drag');
      resizer.removeEventListener('pointermove', move);
      resizer.removeEventListener('pointerup', up);
      resizer.removeEventListener('pointercancel', up);
      RC.settings.setPrefs({ dockSize: size });
    };
    resizer.addEventListener('pointermove', move);
    resizer.addEventListener('pointerup', up);
    resizer.addEventListener('pointercancel', up);
  });
  resizer.addEventListener('keydown', (e) => {
    const side = D.side();
    const grow = { bottom: 'ArrowUp', top: 'ArrowDown', right: 'ArrowLeft', left: 'ArrowRight' }[side];
    const shrink = { bottom: 'ArrowDown', top: 'ArrowUp', right: 'ArrowRight', left: 'ArrowLeft' }[side];
    if (e.key !== grow && e.key !== shrink) return;
    e.preventDefault();
    const size = clampSize((prefs().dockSize || 250) + (e.key === grow ? 20 : -20));
    RC.settings.setPrefs({ dockSize: size });
    layout();
  });
  window.addEventListener('resize', () => { if (RC.state.unlocked) dock.style.flexBasis = clampSize(prefs().dockSize || 250) + 'px'; });

  // ---------- which tab's readings come in ----------
  function wantTel() {
    const t = RC.sessions.activeTab();
    if (!RC.state.unlocked || !D.shown() || D.tab() !== 'telemetry' || $('pg-sessions').hidden || document.hidden) return null;
    return t && t.state === 'open' ? t.id : null;
  }
  function syncTel() {
    const want = wantTel();
    if (want === telOn) return;
    if (telOn) api().Telemetry(telOn, false);
    telOn = want;
    if (want) api().Telemetry(want, true);
  }
  D.stopTel = () => { if (telOn) api().Telemetry(telOn, false); telOn = null; };
  document.addEventListener('visibilitychange', () => { syncTel(); });

  // the active tab changed, or its state did
  let lastKey = '';
  D.tabChanged = () => {
    const t = RC.sessions.activeTab();
    const key = t ? `${t.id}:${t.state}` : '';
    syncTel();
    if (key !== lastKey) { lastKey = key; render(); }
    for (const id of hist.keys()) if (!RC.sessions.tabs().some((x) => x.id === id)) hist.delete(id);
  };
  D.pageShown = () => { syncTel(); render(); };

  // ---------- drawing ----------
  function empty(ic, title, text, extra) {
    return h('div', { class: 'dock-empty' }, icon(ic), h('b', { text: title }), text ? h('p', {}, text) : null, extra || null);
  }
  let noteEd = null; // the dock's note editor, for the active tab's server
  function dropNote() { if (noteEd) { noteEd.destroy(); noteEd = null; } }
  D.dropNote = () => { noteEd = null; dropPorts(); };
  let portsP = null; // the Ports tab's panel, for the active tab's server
  function dropPorts() { if (portsP) { portsP.destroy(); portsP = null; } }
  function render() {
    syncTel();
    if (!D.shown() || !RC.state.unlocked) return;
    const t = RC.sessions.activeTab();
    const tab = D.tab();
    if (tab === 'ports') {
      dropNote();
      const srv = t && t.srv;
      if (!srv) {
        dropPorts();
        body.replaceChildren(empty('plug', 'No session open', 'Open a server to forward its ports (Jupyter, TensorBoard) to this computer, inside the session\'s own SSH connection.'));
        return;
      }
      if (!portsP || portsP.serverId !== srv.id) {
        dropPorts();
        portsP = RC.forwards.panel(srv, { compact: (prefs().dockSide || 'bottom') === 'left' || prefs().dockSide === 'right' });
      } else portsP.reload();
      if (!body.contains(portsP.el)) body.replaceChildren(h('div', { class: 'dock-ports' }, portsP.el));
      return;
    }
    dropPorts();
    if (tab === 'notes') {
      const srv = t && t.srv;
      if (!srv) {
        dropNote();
        body.replaceChildren(empty('note', 'No session open', 'Open a server to write its work note here. It is the same note as on the Servers page.'));
        return;
      }
      if (noteEd && noteEd.serverId === srv.id && !noteEd.gone) {
        if (!body.contains(noteEd.el)) body.replaceChildren(h('div', { class: 'dock-note' }, noteEd.el));
        return;
      }
      dropNote();
      noteEd = RC.notes.editor(srv.id, { view: 'dock', name: srv.name, compact: (prefs().dockSide || 'bottom') === 'left' || prefs().dockSide === 'right' });
      body.replaceChildren(h('div', { class: 'dock-note' }, noteEd.el));
      return;
    }
    dropNote();
    if (!t || !t.info) {
      body.replaceChildren(empty(tab === 'history' ? 'history' : tab === 'info' ? 'info' : 'activity',
        t && t.state === 'opening' ? `Opening ${t.name}…` : t && t.state === 'failed' ? `${t.name} didn't open` : 'No session open',
        t ? '' : 'Open a server to see its live telemetry, its facts and its past sessions here.'));
      return;
    }
    if (tab === 'telemetry') drawTel(t);
    else if (tab === 'info') drawInfo(t);
    else if (tab === 'history') drawHistory(t);
  }
  D.render = render;

  // ---------- telemetry ----------
  const GB = 1e9;
  const pct = (a, b) => (b > 0 ? Math.round((a / b) * 100) : 0);
  function spark(vals, max, vals2) {
    const NS = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(NS, 'svg');
    svg.setAttribute('class', 'spark');
    svg.setAttribute('viewBox', '0 0 100 40');
    svg.setAttribute('preserveAspectRatio', 'none');
    svg.setAttribute('aria-hidden', 'true');
    const n = Math.max(vals.length, 2);
    const top = Math.max(max || 0, ...vals, ...(vals2 || []), 1e-9);
    const pts = (vs) => vs.map((v, i) => [(i / (n - 1)) * 100, 38 - (Math.max(0, v) / top) * 34]);
    const line = (p) => p.map(([x, y], i) => `${i ? 'L' : 'M'}${x.toFixed(2)} ${y.toFixed(2)}`).join(' ');
    if (vals.length > 1) {
      const p = pts(vals);
      const a = document.createElementNS(NS, 'path');
      a.setAttribute('class', 'a');
      a.setAttribute('d', `${line(p)} L${p[p.length - 1][0].toFixed(2)} 40 L0 40 Z`);
      const l = document.createElementNS(NS, 'path');
      l.setAttribute('class', 'l');
      l.setAttribute('d', line(p));
      svg.append(a, l);
      if (vals2 && vals2.length > 1) {
        const l2 = document.createElementNS(NS, 'path');
        l2.setAttribute('class', 'l2');
        l2.setAttribute('d', line(pts(vals2)));
        svg.append(l2);
      }
    }
    return svg;
  }
  function card(cls, ic, name, big, kids) {
    return h('div', { class: 'tcard ' + cls }, h('div', { class: 'th' }, icon(ic), h('span', { text: name }), h('span', { class: 'big', text: big })), kids);
  }
  function bar(p) {
    return h('div', { class: 'bar' + (p >= 95 ? ' full' : p >= 80 ? ' hot' : '') }, h('i', { style: `width:${Math.min(100, Math.max(0, p))}%` }));
  }
  function drawTel(t) {
    const st = hist.get(t.id);
    if (t.state !== 'open') {
      body.replaceChildren(empty('activity', 'No live readings', 'Telemetry is read only while the session is open.'));
      return;
    }
    if (!st || !st.last) {
      body.replaceChildren(st && st.err ? empty('alert', 'No readings from this server', st.err)
        : h('div', { class: 'dock-empty' }, h('span', { class: 'spin' }), h('p', { text: `Reading ${t.name}… (every 2 s, over this session's own connection)` })));
      return;
    }
    const s = st.last;
    const cards = [];
    const load = (s.load || []).map((x) => Number(x).toFixed(2)).join(' · ');
    cards.push(card('c-cpu', 'cpu', 'CPU', s.cpu >= 0 ? `${Math.round(s.cpu)}%` : '…',
      [spark(st.cpu, 100), h('div', { class: 'tsub', text: `${s.cpus || '?'} vCPU${load ? ' · load ' + load : ''}` })]));
    const mp = pct(s.memUsed, s.memTotal);
    cards.push(card('c-mem', 'memory', 'Memory', `${(s.memUsed / GB).toFixed(1)} / ${(s.memTotal / GB).toFixed(s.memTotal >= 10 * GB ? 0 : 1)} GB`,
      [bar(mp), spark(st.mem, 100), h('div', { class: 'tsub', text: `${mp}% used · swap ${RC.bytes(s.swapUsed || 0)} of ${RC.bytes(s.swapTotal || 0)}` })]));
    const disks = (s.disks || []).slice().sort((a, b) => b.size - a.size).slice(0, 4);
    if (disks.length) {
      const worst = disks.reduce((m, d) => Math.max(m, pct(d.used, d.size)), 0);
      const big = disks[0];
      cards.push(card('c-disk', 'hdd', 'Disk space', `${worst}%`, [
        ...disks.map((d) => h('div', { class: 'tline' }, h('span', { class: 'mp', text: d.mount, title: d.mount }), bar(pct(d.used, d.size)),
          h('span', { class: 'v', text: `${RC.bytes(d.used, 0)} / ${RC.bytes(d.size, 0)}` }))),
        h('div', { class: 'tsub', text: `${RC.bytes(Math.max(0, big.size - big.used))} free on ${big.mount}` })]));
    }
    cards.push(card('c-net', 'activity', 'Network', s.rx >= 0 ? `↓ ${RC.rate(s.rx)}` : '…',
      [spark(st.rx, 0, st.tx), h('div', { class: 'tsub', text: `↑ ${s.tx >= 0 ? RC.rate(s.tx) : '…'}${t.info.route ? ' · through ' + t.info.route : ''}` })]));
    const inf = t.facts;
    cards.push(card('c-sys', 'info', 'System', '', [h('div', { class: 'tkv' },
      h('span', { text: inf && inf.os ? inf.os : t.name }), h('span', { text: s.uptime ? 'up ' + RC.dur(s.uptime) : '' }),
      h('span', { text: `${s.cpus || '?'} vCPU` }), h('span', { text: s.users >= 0 ? RC.plural(s.users, 'user') + ' logged in' : '' }),
      inf && inf.kernel ? [h('span', { text: 'Kernel' }), h('span', { text: inf.kernel })] : null)]));
    body.replaceChildren(h('div', { class: 'tele' }, cards));
    if (!t.facts && !t.factsAsked) loadFacts(t);
  }
  async function loadFacts(t) {
    t.factsAsked = true;
    try { t.facts = await api().TabInfo(t.id); } catch (_) { t.facts = null; }
    if (RC.sessions.activeTab() === t && (D.tab() === 'telemetry' || D.tab() === 'info')) render();
  }
  function onSample(id, s) {
    let st = hist.get(id);
    if (!st) { st = { cpu: [], mem: [], rx: [], tx: [], last: null, err: '' }; hist.set(id, st); }
    st.last = s;
    st.err = '';
    for (const [k, v] of [['cpu', s.cpu], ['mem', s.memTotal > 0 ? (s.memUsed / s.memTotal) * 100 : -1], ['rx', s.rx], ['tx', s.tx]]) {
      if (!(v >= 0)) continue; // the first reading has no rate yet
      st[k].push(Number(v));
      if (st[k].length > KEEP) st[k].shift();
    }
    const t = RC.sessions.activeTab();
    if (t && t.id === id && D.tab() === 'telemetry' && D.shown()) drawTel(t);
  }
  function onTelError(id, msg) {
    let st = hist.get(id);
    if (!st) { st = { cpu: [], mem: [], rx: [], tx: [], last: null, err: '' }; hist.set(id, st); }
    st.err = msg;
    st.last = null;
    const t = RC.sessions.activeTab();
    if (t && t.id === id && D.tab() === 'telemetry') drawTel(t);
  }

  // ---------- info ----------
  function kv(rows) {
    const dl = h('dl', { class: 'kv' });
    for (const [k, v, mono] of rows) if (v) dl.append(h('dt', { text: k }), h('dd', { class: mono ? 'mono' : null, text: v }));
    return dl;
  }
  function drawInfo(t) {
    const i = t.info, f = t.facts;
    const vpn = i.kind ? (RC.shell.vpnStates() || []).find((v) => v.name === i.route) : null;
    const hop = (c, ic, title, sub, st, stCls) => h('div', { class: 'hop', style: `--c:${c}` }, h('span', { class: 'pin' }, icon(ic)),
      h('span', {}, h('b', { text: title }), h('small', { text: sub })), h('span', { class: 'st ' + (stCls || ''), text: st || '' }));
    const route = h('div', { class: 'rt' }, hop('var(--accent)', 'laptop', 'This computer', 'SRT Studio'));
    if (i.kind) {
      const c = `var(--c-${RC.kindClass(i.kind)})`;
      route.append(h('div', { class: 'link', style: `--c:${c}` }, 'split tunnel: only this server\'s routes'),
        hop(c, 'shield', i.route, `${RC.kindLabel(i.kind)}${i.vpnUser ? ' · login ' + i.vpnUser : ''}`, vpn ? (vpn.up ? 'up' : vpn.activating ? 'starting' : 'down') : '', vpn && vpn.up ? 'up' : 'wait'),
        h('div', { class: 'link tun', style: `--c:${c}` }, 'SSH inside the VPN'));
    } else {
      route.append(h('div', { class: 'link', style: '--c:var(--c-lab)' }, 'same network: no VPN'));
    }
    route.append(hop(RC.serverColor(t.srv), 'server', i.name, i.addr, t.state === 'open' ? 'connected' : t.state, t.state === 'open' ? 'up' : 'wait'));
    const boxes = [
      h('div', { class: 'box' }, h('div', { class: 'label', text: 'System' }), f ? kv([['Hostname', f.hostname, true], ['OS', f.os], ['Kernel', f.kernel, true],
        ['Architecture', f.arch], ['CPU', f.cpuModel ? `${f.cpuModel} · ${f.cpus} vCPU` : f.cpus ? `${f.cpus} vCPU` : ''], ['Memory', f.memTotal ? RC.bytes(f.memTotal) : ''],
        ['Up', f.uptime ? RC.dur(f.uptime) : '']]) : h('div', { class: 'dock-empty', style: 'height:auto' },
        t.state === 'open' ? [h('span', { class: 'spin' }), h('p', { text: 'Reading the server\'s facts…' })] : h('p', { text: 'Read while the session is open.' }))),
      h('div', { class: 'box' }, h('div', { class: 'label', text: 'Session' }), kv([['Login', `${i.user}@${i.addr}`, true], ['Server', i.name],
        ['Auth', authName(t.srv.auth)], ['Host key', i.hostKeyType ? `${i.hostKeyType}` : ''], ['Fingerprint', i.hostKeyFp, true],
        ['Opened', i.since ? RC.when(i.since) : ''], ['Group', t.srv.group]])),
      h('div', { class: 'box' }, h('div', { class: 'label', text: 'Route' }), route),
    ];
    body.replaceChildren(h('div', { class: 'info-grid' }, boxes));
    if (!f && !t.factsAsked && t.state === 'open') loadFacts(t);
  }
  const authName = (a) => ({ password: 'Password', key: 'Key', prompts: 'Server prompts' }[a] || a || '');

  // ---------- history ----------
  async function drawHistory(t) {
    body.replaceChildren(h('div', { class: 'dock-empty' }, h('span', { class: 'spin' })));
    let rows = [];
    try { rows = (await api().ServerHistory(t.srv.id, 30)) || []; } catch (e) {
      body.replaceChildren(empty('alert', 'History can\'t be read', String(e)));
      return;
    }
    if (RC.sessions.activeTab() !== t || D.tab() !== 'history') return;
    body.replaceChildren(historyTable(rows, `${t.name} · last 30 days`));
  }
  D.historyTable = historyTable;
  D.spark = spark;
  function historyTable(rows, caption) {
    if (!rows.length) return empty('history', 'No sessions yet', 'Each session\'s start, end and how long it was used are kept here.');
    const total = rows.reduce((a, r) => a + (r.used || 0), 0);
    const reasons = { closed: 'Closed', quit: 'App closed', dropped: 'Dropped', failed: 'Didn\'t open', idle: 'Idle', '': 'Open' };
    const tb = h('table', { class: 'tbl' }, h('thead', {}, h('tr', {}, h('th', { text: 'Started' }), h('th', { text: 'Ended' }),
      h('th', { class: 'num', text: 'Length' }), h('th', { class: 'num', text: 'In use' }), h('th', { text: 'How it ended' }))));
    const bd = h('tbody');
    for (const r of rows) {
      const len = r.ended ? (r.ended - r.started) / 1000 : 0;
      bd.append(h('tr', {}, h('td', { text: RC.when(r.started) }), h('td', { class: 'dim', text: r.ended ? RC.when(r.ended) : 'still open' }),
        h('td', { class: 'num', text: r.ended ? RC.dur(len) : '—' }), h('td', { class: 'num', text: RC.dur(r.used || 0) }),
        h('td', { class: 'dim', text: reasons[r.reason] !== undefined ? reasons[r.reason] : r.reason })));
    }
    tb.append(bd);
    return h('div', {}, h('div', { class: 'sum' }, h('span', {}, h('b', { text: String(rows.length) }), caption ? `sessions · ${caption}` : 'sessions'),
      h('span', {}, h('b', { text: RC.dur(total) }), 'in use')), h('div', { class: 'tbl-box' }, tb));
  }

  D.wire = () => {
    RC.on('tel:sample', onSample);
    RC.on('tel:error', onTelError);
  };
})();
