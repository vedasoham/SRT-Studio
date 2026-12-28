'use strict';
// VPN & logs (section 5.9): each VPN profile with its state and the servers that use it (each with its
// own VPN login), and the log: time, level, source, server, message, raw output and a fix.
(() => {
  const { $, api, h, icon, toast, dialog, menu, seg } = RC;
  const P = RC.vpnpage = {};
  let cards = null;
  const running = new Map(); // server id -> step text while Connect runs
  const f = { range: 'all', level: '', source: '', server: '', query: '' };
  let page = null;           // the last LogPage
  let rows = [];             // shown rows, newest first
  const open = new Set();    // expanded row ids
  let newCount = 0;

  const root = () => $('pg-vpn');
  const isShown = () => RC.state.unlocked && !root().hidden;

  // ---------------------------------------------------------------- jumping to a fix
  // act: {page, server, field, section} from a log line or a failed step
  RC.fixGo = (act) => {
    if (!act) return;
    if (act.page === 'server' && act.server) { RC.addserver.open(act.server, { field: act.field }); return; }
    if (act.page === 'keys') { RC.shell.go('keys'); setTimeout(() => RC.keys.focus(act.section, act.server), 300); return; }
    if (act.page === 'vpn') { RC.shell.go('vpn'); return; }
    if (act.page === 'settings') { RC.settings.open(act.section); return; }
    if (act.server) RC.addserver.open(act.server, { field: act.field });
  };
  const fixLabel = (act) => (act.page === 'server' ? (act.field ? 'Open the field' : 'Edit server') : act.page === 'keys' ? 'Open Keys & passwords'
    : act.page === 'settings' ? 'Open Settings' : act.page === 'vpn' ? 'Open VPN & logs' : 'Open');

  P.shown = () => { loadCards(); loadLogs(); newCount = 0; P.badge(); };
  P.hidden = () => {};
  P.locked = () => { rows = []; page = null; cards = null; open.clear(); };
  P.badge = () => {
    const b = $('railVpn');
    if (!b) return;
    b.hidden = newCount === 0;
    b.textContent = String(newCount);
  };

  P.render = () => {
    const r = root();
    if (!r.querySelector('.pg4')) {
      r.replaceChildren(h('div', { class: 'pg4' },
        h('div', { class: 'pg4-h' }, h('div', {}, h('h1', { text: 'VPN & logs' }),
          h('p', { text: 'Your VPN profiles and what happened on every connection. Each error says what went wrong and where to fix it.' })),
        h('div', { class: 'end' }, h('button', { type: 'button', class: 'btn soft', id: 'vpnAdd', title: 'Add an .ovpn file', onclick: importOVPN }, icon('plus'), 'Import VPN'))),
        h('div', { class: 'vgrid' }, h('div', { class: 'vcol', id: 'vpnCards', 'aria-label': 'VPN profiles' }), logsPanel())));
    }
    drawCards();
    drawLogs();
  };

  // ---------------------------------------------------------------- VPN cards
  async function loadCards() {
    try { cards = await api().VPNPage(); } catch (e) { toast(String(e), 'err'); return; }
    if (isShown()) { P.render(); }
  }
  // vpn:states: the state of each profile changed (read every few seconds): redraw without asking again
  P.states = (st) => {
    if (!cards || !isShown()) return;
    let diff = false;
    for (const c of cards) {
      const n = (st || []).find((x) => x.id === c.id);
      if (n && JSON.stringify(n) !== JSON.stringify(c.state)) { c.state = n; diff = true; }
    }
    if (diff) P.changed();
  };
  let reloadT = 0;
  P.changed = () => { clearTimeout(reloadT); reloadT = setTimeout(() => { if (isShown()) loadCards(); }, 300); };

  // OpenVPN only for now: Cisco and Fortinet come later, on Ubuntu and Windows
  async function importOVPN() {
    let path;
    try { path = await api().ChooseFile('vpn'); } catch (e) { toast(String(e), 'err'); return; }
    if (!path) return;
    try {
      const v = await api().ImportVPN(path);
      toast(`${v.name} imported. Pick it on a server's Route step.`);
      loadCards();
    } catch (e) { toast(String(e).replace(/^Error: /, ''), 'err', 9000); }
  }

  function stateOf(c) {
    const s = c.state || {};
    if (s.activating) return ['warn', 'Connecting…'];
    if (s.up) return ['ok', s.user ? `Up as ${s.user}` : 'Up'];
    if (s.known === false || s.error) return ['mute', s.error || 'State unknown'];
    return ['mute', 'Down'];
  }

  function drawCards() {
    const box = $('vpnCards');
    if (!box) return;
    if (!cards) { box.replaceChildren(h('div', { class: 'vempty' }, h('span', { class: 'spin' }))); return; }
    if (!cards.length) {
      box.replaceChildren(h('div', { class: 'vcard' }, h('div', { class: 'vempty' }, h('p', { text: 'No VPN profiles yet. Lab servers on the same network don\'t need one. OpenVPN only for now.' }),
        h('button', { type: 'button', class: 'btn', onclick: importOVPN }, icon('download'), 'Import VPN'))));
      return;
    }
    box.replaceChildren(...cards.map(card));
  }

  function card(c) {
    const [st, label] = stateOf(c);
    const up = !!(c.state && c.state.up);
    const el = h('section', { class: 'vcard' + (up ? ' up' : ''), style: `--c:var(--c-${RC.kindClass(c.kind)})`, dataset: { vpn: c.id }, 'aria-label': c.name },
      h('div', { class: 'vcard-h' }, h('span', { class: 'vic' }, icon('shield')),
        h('div', { class: 'meta' }, h('b', {}, c.name, h('span', { class: 'badge ' + RC.kindClass(c.kind), text: RC.kindLabel(c.kind) })), h('small', { text: c.file || '' })),
        h('button', { type: 'button', class: 'iconbtn sm', title: 'More', 'aria-haspopup': 'menu', onclick: (e) => menu(e.currentTarget, null, [
          { text: 'Show its log lines', icon: 'filter', fn: () => { f.source = 'vpn'; f.query = c.name; syncFilters(); loadLogs(); } },
          { text: 'Remove profile', icon: 'trash', fn: () => removeProfile(c) },
        ]) }, icon('dots'))),
      h('div', { class: 'vstate' }, h('span', { class: 'badge ' + (st === 'ok' ? 'ok' : st === 'warn' ? 'warn' : 'mute') }, h('span', { class: 'd' }), label),
        h('span', { class: 'end' }, up ? h('button', { type: 'button', class: 'btn sm', title: 'Stop this VPN', onclick: (e) => RC.busy(e.currentTarget, () => disconnect(c)) }, icon('power'), 'Disconnect') : null)));
    const used = h('div', { class: 'vused' }, h('div', { class: 'label', text: c.users.length ? `Servers using it · ${c.users.length}` : 'No server uses it yet' }));
    for (const u of c.users) {
      const run = running.get(u.id);
      used.append(h('div', { class: 'vu', style: `--c:${RC.serverColor({ color: u.color, kind: c.kind })}`, dataset: { server: u.id } },
        h('span', { class: 'who' }, h('span', { class: 'cdot' }), h('b', { text: u.name }), h('span', { class: 'mono', text: u.vpnUser ? '· ' + u.vpnUser : '· no VPN ID' }),
          u.inUse ? h('span', { class: 'badge ok', text: 'in use' }) : null),
        h('span', { class: 'acts' },
          !up || !u.inUse ? h('button', { type: 'button', class: 'btn sm', title: 'Connect with login', disabled: !!run || (c.state && c.state.activating), onclick: () => connect(c, u) },
            run ? h('span', { class: 'spin' }) : icon('play'), run ? 'Connecting' : 'Connect') : null,
          u.mark && u.mark.r === 'fail' ? h('button', { type: 'button', class: 'btn sm ghost', title: 'Edit VPN login', onclick: () => RC.addserver.open(u.id, { field: 'vpnUser' }) }, icon('edit'), 'Fix login')
            : h('button', { type: 'button', class: 'iconbtn sm', title: 'Edit VPN login', onclick: () => RC.addserver.open(u.id, { field: 'vpnUser' }) }, icon('edit'))),
        run ? h('small', { class: 'hint', text: run }) : RC.keys.mark(u.mark)));
    }
    el.append(used);
    return el;
  }

  async function connect(c, u) {
    const id = RC.sessions.newId();
    running.set(u.id, 'starting…');
    drawCards();
    RC.sessions.owner(id, { name: () => u.name, show: () => { if (root().hidden) RC.shell.go('vpn'); },
      step: (step, status, detail) => { if (status === 'start') { running.set(u.id, `${step}: ${detail || ''}`); drawCards(); } } });
    let r;
    try { r = await api().ConnectVPN(id, u.id); } catch (e) { r = { ok: false, msg: String(e) }; }
    RC.sessions.unowner(id);
    running.delete(u.id);
    if (r.ok) toast(`${c.name} is up with ${u.name}'s login.`);
    else toast(`${c.name}: ${r.step ? r.step + ': ' : ''}${r.msg}`, 'err', 9000);
    loadCards();
    loadLogs();
  }
  async function disconnect(c) {
    try { await api().DisconnectVPN(c.id); toast(`${c.name} stopped.`); } catch (e) { toast(String(e), 'err'); }
    loadCards();
  }
  function removeProfile(c) {
    if (c.users.length) { toast(`${c.users[0].name} goes through ${c.name}. Change its route first.`, 'err'); return; }
    dialog({ title: `Remove ${c.name}?`, body: [h('p', { text: 'The profile and its saved copy leave SRT Studio. On Ubuntu, its NetworkManager connection stays.' })],
      actions: [{ text: 'Cancel' }, { text: 'Remove', cls: 'danger', fn: async () => {
        try { await api().RemoveVPNProfile(c.id); toast(`${c.name} removed.`); loadCards(); } catch (e) { toast(String(e), 'err'); }
      } }] });
  }

  // ---------------------------------------------------------------- the log
  const SOURCES = [['', 'All sources'], ['vpn', 'VPN'], ['ssh', 'SSH'], ['files', 'Files'], ['account', 'Account'], ['app', 'App']];
  const SRC_ICON = { vpn: 'shield', ssh: 'terminal', files: 'folder', account: 'user', app: 'cpu' };
  const LV_ICON = { ok: 'check', info: 'info', warn: 'alert', error: 'x' };
  const LV_TEXT = { ok: 'OK', info: 'Info', warn: 'Warning', error: 'Error' };
  const RANGES = [['all', 'All'], ['1h', 'Last hour'], ['today', 'Today'], ['7d', '7 days']];

  function sinceOf() {
    const now = Date.now();
    if (f.range === '1h') return now - 3600e3;
    if (f.range === 'today') { const d = new Date(); return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime(); }
    if (f.range === '7d') return now - 7 * 86400e3;
    return 0;
  }
  const filterOf = (before) => ({ since: sinceOf(), before: before || 0, level: f.level, source: f.source, server: f.server, query: f.query, limit: 200 });

  function logsPanel() {
    const q = h('input', { class: 'inp', id: 'logQ', type: 'search', placeholder: 'Search logs', 'aria-label': 'Search the logs', value: f.query });
    let qt = 0;
    q.addEventListener('input', () => { clearTimeout(qt); qt = setTimeout(() => { f.query = q.value; loadLogs(); }, 250); });
    const src = h('select', { class: 'inp sm', id: 'logSrc', 'aria-label': 'Source' }, SOURCES.map(([v, t]) => h('option', { value: v, text: t })));
    src.addEventListener('change', () => { f.source = src.value; loadLogs(); });
    const srv = h('select', { class: 'inp sm', id: 'logSrv', 'aria-label': 'Server' });
    srv.addEventListener('change', () => { f.server = srv.value; loadLogs(); });
    const range = h('select', { class: 'inp sm', id: 'logRange', 'aria-label': 'Time' }, RANGES.map(([v, t]) => h('option', { value: v, text: t })));
    range.addEventListener('change', () => { f.range = range.value; loadLogs(); });
    return h('section', { class: 'logs', 'aria-label': 'Logs' },
      h('div', { class: 'lh' }, h('h2', {}, icon('activity'), 'Logs'), h('span', { class: 'sub', id: 'logSub' }),
        h('span', { class: 'end' }, h('label', { class: 'lsrch' }, icon('search'), q),
          h('button', { type: 'button', class: 'iconbtn sm', title: 'Copy shown lines', onclick: copyShown }, icon('copy')),
          h('button', { type: 'button', class: 'btn sm ghost', title: 'Save as text', onclick: exportLogs }, icon('download'), 'Export'))),
      h('div', { class: 'lf', id: 'logLevels' }, h('span', { id: 'logSeg' }), h('span', { class: 'vsep' }), h('span', { class: 'lsel' }, range, src, srv)),
      h('div', { class: 'lcols', 'aria-hidden': 'true' }, ...['Time', 'Level', 'Source', 'Server', 'Message', ''].map((t) => h('span', { text: t }))),
      h('div', { class: 'llist', id: 'logList', role: 'list' }),
      h('div', { class: 'lfoot', id: 'logFoot' }));
  }
  function syncFilters() {
    const set = (id, v) => { const e = $(id); if (e) e.value = v; };
    set('logQ', f.query); set('logSrc', f.source); set('logSrv', f.server); set('logRange', f.range);
  }

  let loading = 0;
  async function loadLogs() {
    const n = ++loading;
    let p;
    try { p = await api().Logs(filterOf(0)); } catch (e) { toast(String(e), 'err'); return; }
    if (n !== loading) return;
    page = p;
    rows = p.rows || [];
    if (isShown()) { if (!root().querySelector('.pg4')) P.render(); else drawLogs(); }
  }
  async function more(btn) {
    if (!rows.length) return;
    await RC.busy(btn, async () => {
      const p = await api().Logs(filterOf(rows[rows.length - 1].id));
      page.more = p.more;
      rows = rows.concat(p.rows || []);
      drawLogs();
    });
  }

  function drawLogs() {
    const list = $('logList');
    if (!list) return;
    // level chips with counts
    const segEl = seg([['', `All ${page ? page.all : ''}`], ['error', `Errors ${page ? page.errors : ''}`], ['warn', `Warnings ${page ? page.warns : ''}`]], f.level, (v) => { f.level = v; loadLogs(); });
    segEl.setAttribute('aria-label', 'Level');
    $('logSeg').replaceChildren(segEl);
    // servers in the filter
    const srv = $('logSrv');
    const names = [...new Set((RC.servers.list || []).map((s) => s.name))].sort((a, b) => a.localeCompare(b));
    if (f.server && !names.includes(f.server)) names.unshift(f.server);
    srv.replaceChildren(h('option', { value: '', text: 'All servers' }), ...names.map((n) => h('option', { value: n, text: n })));
    srv.value = f.server;
    $('logSub').textContent = page ? `${page.all} line${page.all === 1 ? '' : 's'} · kept ${page.kept} days` : '';
    if (!page) { list.replaceChildren(h('div', { class: 'lempty' }, h('span', { class: 'spin' }))); return; }
    if (!rows.length) {
      list.replaceChildren(h('div', { class: 'lempty', text: f.level || f.query || f.source || f.server || f.range !== 'all' ? 'No line matches these filters.' : 'Nothing logged yet.' }));
    } else {
      const out = [];
      let day = '';
      for (const r of rows) {
        const d = RC.day(r.ts);
        if (d !== day) { day = d; out.push(h('div', { class: 'lday', text: d })); }
        out.push(...rowEls(r));
      }
      if (page.more) out.push(h('div', { class: 'lempty' }, h('button', { type: 'button', class: 'btn sm', onclick: (e) => more(e.currentTarget) }, 'Show older lines')));
      list.replaceChildren(...out);
    }
    const fails = rows.filter((r) => r.level === 'error' && r.act).length;
    $('logFoot').replaceChildren(
      h('span', {}, icon('lock'), 'Passwords and codes are masked'),
      fails ? h('span', {}, icon('alert'), `${fails} error${fails === 1 ? '' : 's'} with a fix`) : null,
      h('span', { class: 'end', text: `${rows.length} shown` }));
  }

  function rowEls(r, fresh) {
    const isOpen = open.has(r.id);
    const row = h('div', { class: 'lrow' + (isOpen ? ' open' : '') + (fresh ? ' new' : ''), role: 'listitem', tabindex: '0', 'aria-expanded': String(isOpen), dataset: { id: String(r.id), level: r.level },
      onclick: () => { if (open.has(r.id)) open.delete(r.id); else open.add(r.id); drawLogs(); },
      onkeydown: (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); e.currentTarget.click(); } } },
    h('span', { class: 't', text: new Date(r.ts).toTimeString().slice(0, 8) }),
    h('span', { class: 'lv ' + r.level }, icon(LV_ICON[r.level] || 'info'), LV_TEXT[r.level] || r.level),
    h('span', { class: 'src' }, icon(SRC_ICON[r.source] || 'cpu'), (SOURCES.find(([v]) => v === r.source) || [0, r.source])[1]),
    h('span', { class: 'sv', text: r.server || '—' }),
    h('span', { class: 'm', title: r.msg, text: r.msg }),
    h('span', { class: 'chev' }, icon('chevdown')));
    if (!isOpen) return [row];
    const x = h('div', { class: 'lx' },
      h('div', { class: 'lmeta' }, h('span', {}, 'When ', h('b', { text: new Date(r.ts).toLocaleString() })), r.server ? h('span', {}, 'Server ', h('b', { text: r.server })) : null,
        h('span', {}, 'Source ', h('b', { text: r.source }))),
      h('pre', { text: r.msg + (r.raw ? '\n\n' + r.raw : '') }));
    if (r.fix || r.act) {
      x.append(h('div', { class: 'lfix' + (r.level === 'error' ? ' err' : '') }, icon(r.level === 'error' ? 'alert' : 'info'),
        h('span', { class: 'grow' }, h('b', { text: 'What to do:' }), r.fix || ''),
        r.act ? h('button', { type: 'button', class: 'btn sm', title: 'Open the fix', onclick: (e) => { e.stopPropagation(); RC.fixGo(r.act); } }, icon('arrowright'), fixLabel(r.act)) : null));
    }
    return [row, x];
  }

  function matches(r) {
    if (f.level && r.level !== f.level) return false;
    if (f.source && r.source !== f.source) return false;
    if (f.server && r.server !== f.server) return false;
    if (r.ts < sinceOf()) return false;
    const q = f.query.trim().toLowerCase();
    return !q || (r.msg + '\n' + (r.raw || '') + '\n' + r.server).toLowerCase().includes(q);
  }
  // a new line while the app runs
  P.added = (r) => {
    if (!RC.state.unlocked) return;
    if (!isShown()) {
      if (r.level === 'error') { newCount++; P.badge(); }
      return;
    }
    if (!page || !matches(r)) return;
    rows.unshift(r);
    page.all++;
    if (r.level === 'error') page.errors++;
    if (r.level === 'warn') page.warns++;
    drawLogs();
    const el = document.querySelector(`#logList .lrow[data-id="${r.id}"]`);
    if (el) el.classList.add('new');
    if (r.source === 'vpn') P.changed();
  };

  const lineText = (r) => `${new Date(r.ts).toLocaleString()}  ${r.level}  ${r.source}  ${r.server || '-'}  ${r.msg}${r.raw ? '\n' + r.raw.replace(/^/gm, '    | ') : ''}${r.fix ? '\n    What to do: ' + r.fix : ''}`;
  async function copyShown() {
    if (!rows.length) return;
    try { await navigator.clipboard.writeText(rows.map(lineText).join('\n')); toast(`Copied ${rows.length} line${rows.length === 1 ? '' : 's'}.`); } catch (e) { toast(String(e), 'err'); }
  }
  async function exportLogs() {
    try {
      const p = await api().ExportLogs(filterOf(0));
      if (p) toast(`Saved to ${p}.`);
    } catch (e) { toast(String(e), 'err'); }
  }
})();
