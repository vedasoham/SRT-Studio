'use strict';
// Servers: the saved servers, grouped, with their route and past sessions. Opening one starts a tab.
(() => {
  const { $, api, h, icon, toast, dialog } = RC;
  const V = RC.servers = { list: [] };
  let selected = '';
  let query = '';
  let kindFilter = '';
  let days = 30;
  let noteEd = null;   // the note editor of the server shown (kept while its detail redraws)
  let usageCard = null;
  // the note and the chart belong to one server: a new server gets new ones
  function partsFor(s) {
    if (noteEd && noteEd.serverId !== s.id) { noteEd.destroy(); noteEd = null; }
    if (!noteEd || noteEd.gone) noteEd = RC.notes.editor(s.id, { view: 'page', name: s.name });
    if (!usageCard || usageCard.id !== s.id) usageCard = Object.assign(RC.usage.card(s), { id: s.id });
    else usageCard.reload();
    if (fwdPanel && fwdPanel.serverId !== s.id) { fwdPanel.destroy(); fwdPanel = null; }
    if (!fwdPanel) fwdPanel = RC.forwards.panel(s);
    else fwdPanel.reload();
    if (dispCard && dispCard.serverId !== s.id) { dispCard.destroy(); dispCard = null; }
    if (!dispCard) dispCard = RC.display.card(s);
    else dispCard.reload();
    return [noteEd, usageCard, fwdPanel, dispCard];
  }
  let fwdPanel = null;
  let dispCard = null;
  V.dropParts = () => {
    if (noteEd) noteEd.destroy(); noteEd = null; usageCard = null;
    if (fwdPanel) fwdPanel.destroy(); fwdPanel = null;
    if (dispCard) dispCard.destroy(); dispCard = null;
  };

  V.byId = (id) => V.list.find((s) => s.id === id) || null;
  V.byName = (name) => V.list.find((s) => s.name.toLowerCase() === String(name).toLowerCase()) || null;

  V.load = async () => {
    try { V.list = (await api().Servers()) || []; } catch (_) { return; }
    V.list.sort((a, b) => a.name.localeCompare(b.name));
    if (!selected && V.list.length) selected = V.list[0].id;
    RC.sessions.renderEmpty();
    if (!$('pg-servers').hidden && !RC.addserver.isOpen()) V.render();
  };

  const KINDS = [['', 'All'], ['direct', 'Same network'], ['openvpn', 'OpenVPN'], ['anyconnect', 'Cisco'], ['fortinet', 'Fortinet']];
  function matches(s) {
    if (kindFilter === 'direct' && s.kind) return false;
    if (kindFilter && kindFilter !== 'direct' && s.kind !== kindFilter) return false;
    if (!query) return true;
    return [s.name, s.addr, s.host, s.ip, s.vpnIp, s.group, s.route, s.user].some((x) => (x || '').toLowerCase().includes(query));
  }

  V.select = (id) => { selected = id; };
  V.render = () => {
    if (RC.addserver.isOpen()) { RC.addserver.render(); return; }
    const pg = $('pg-servers');
    let layout = pg.querySelector('.srv-layout:not(.as)'); // not the Add server wizard's
    if (!layout) {
      const find = h('input', { class: 'inp sm find', placeholder: 'Find a server', spellcheck: 'false', 'aria-label': 'Find a server' });
      find.addEventListener('input', () => { query = find.value.trim().toLowerCase(); drawList(); });
      find.addEventListener('keydown', (e) => {
        if (e.key === 'Enter') { const first = V.list.find(matches); if (first) RC.sessions.open(first); }
      });
      layout = h('div', { class: 'srv-layout' },
        h('aside', { class: 'side' },
          h('div', { class: 'side-h' }, h('span', { text: 'Servers' }), h('small', { class: 'count' }),
            h('span', { class: 'end' }, h('button', { type: 'button', class: 'iconbtn sm', title: 'Reload the list', onclick: () => V.load() }, icon('refresh')))),
          find, h('div', { class: 'chips' }), h('div', { class: 'side-list', role: 'list' }),
          h('div', { class: 'side-foot' }, h('button', { type: 'button', class: 'btn primary', onclick: () => RC.addserver.open() }, icon('plus'), 'Add server'))),
        h('section', { class: 'detail' }));
      pg.replaceChildren(layout);
    }
    drawList();
    drawDetail();
  };

  function drawList() {
    const pg = $('pg-servers');
    pg.querySelector('.side-h .count').textContent = V.list.length ? String(V.list.length) : '';
    const chips = pg.querySelector('.chips');
    chips.replaceChildren();
    const present = new Set(V.list.map((s) => s.kind || 'direct'));
    for (const [k, label] of KINDS) {
      if (k && !present.has(k)) continue;
      const n = k ? V.list.filter((s) => (s.kind || 'direct') === k).length : V.list.length;
      const c = k === 'direct' ? 'var(--c-lab)' : k ? `var(--c-${RC.kindClass(k)})` : 'var(--accent)';
      chips.append(h('button', { type: 'button', class: 'chip' + (kindFilter === k ? ' on' : ''), style: `--c:${c}`, title: k ? 'Show only these' : 'Show every server', onclick: () => { kindFilter = k; drawList(); } },
        k ? h('span', { class: 'd' }) : null, label, h('small', { text: String(n) })));
    }
    if (present.size < 2) chips.hidden = true; else chips.hidden = false;
    const list = pg.querySelector('.side-list');
    list.replaceChildren();
    if (!V.list.length) {
      list.append(h('p', { class: 'none', text: 'No servers yet. Add your first one below.' }));
      return;
    }
    const shown = V.list.filter(matches);
    if (!shown.length) { list.append(h('p', { class: 'none', text: 'No server matches.' })); return; }
    const groups = new Map();
    for (const s of shown) {
      const g = s.group || '';
      if (!groups.has(g)) groups.set(g, []);
      groups.get(g).push(s);
    }
    const names = [...groups.keys()].sort((a, b) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b)));
    for (const g of names) {
      if (names.length > 1 || g !== '') list.append(h('div', { class: 'grp-h' }, icon('folder'), h('span', { text: g || 'Other' }), h('small', { text: String(groups.get(g).length) })));
      for (const s of groups.get(g)) {
        const b = h('button', { type: 'button', class: 'srv-item' + (s.id === selected ? ' on' : ''), role: 'listitem', style: `--c:${RC.serverColor(s)}`,
          title: 'Double-click to open' },
        h('span', { class: 'srv-ico' }, icon(s.kind ? 'shield' : 'server')),
        h('span', { class: 'meta' }, h('span', { class: 'nm', text: s.name }), h('span', { class: 'host', text: s.addr })),
        s.kind ? h('span', { class: 'badge ' + RC.kindClass(s.kind), text: RC.kindLabel(s.kind) }) : null);
        b.addEventListener('click', () => { selected = s.id; drawList(); drawDetail(); });
        b.addEventListener('dblclick', () => RC.sessions.open(s));
        b.addEventListener('keydown', (e) => { if (e.key === 'Enter' && e.ctrlKey) RC.sessions.open(s); });
        list.append(b);
      }
    }
  }

  let drawSeq = 0;
  async function drawDetail() {
    const pg = $('pg-servers');
    const det = pg.querySelector('.srv-layout:not(.as) .detail');
    if (!det) return; // Add server is open in its place: it draws again when that closes
    const s = V.byId(selected);
    if (!s) {
      det.replaceChildren(h('div', { class: 'dock-empty' }, icon('server'), h('b', { text: V.list.length ? 'Pick a server' : 'No servers yet' }),
        V.list.length ? null : h('p', { text: 'Add one: its address, a VPN if it needs one, and how you sign in. It is tested before it is saved.' }),
        V.list.length ? null : h('button', { type: 'button', class: 'btn primary', onclick: () => RC.addserver.open() }, icon('plus'), 'Add server')));
      return;
    }
    const my = ++drawSeq;
    const openTabs = RC.sessions.tabs().filter((t) => t.srv.id === s.id && (t.state === 'open' || t.state === 'opening'));
    const vpn = s.kind ? (RC.shell.vpnStates() || []).find((v) => v.id === s.vpn) : null;
    const head = h('div', { class: 'hcard', style: `--c:${RC.serverColor(s)}` },
      h('span', { class: 'srv-ico' }, icon(s.kind ? 'shield' : 'server')),
      h('div', {}, h('h1', { text: s.name }), h('div', { class: 'sub' }, h('span', { text: `${s.user}@${s.addr}` }),
        s.kind ? h('span', { class: 'badge ' + RC.kindClass(s.kind) }, icon('shield'), s.routeKind === 'ask' ? `Office or ${s.route}` : s.route) : h('span', { class: 'badge lab', text: 'Same network' }),
        openTabs.length ? h('span', { class: 'badge ok', text: `${RC.plural(openTabs.length, 'session')} open` }) : null)),
      h('div', { class: 'end' },
        h('button', { type: 'button', class: 'iconbtn', title: 'Edit server', 'aria-label': 'Edit ' + s.name, onclick: () => RC.addserver.open(s.id) }, icon('edit')),
        h('button', { type: 'button', class: 'iconbtn', title: 'Remove server', 'aria-label': 'Remove ' + s.name, onclick: () => remove(s) }, icon('trash')),
        h('button', { type: 'button', class: 'btn', title: 'Browse its files', onclick: () => RC.files.openOn(s) }, icon('folder'), 'Files'),
        s.display ? h('button', { type: 'button', class: 'btn', title: 'Open remote desktop', dataset: { dphead: '1' }, onclick: (e) => RC.display.open(s, '', e.currentTarget) }, icon('monitor'), 'Display') : null,
        openTabs.length ? h('button', { type: 'button', class: 'btn', title: 'Show the open tab', onclick: () => { RC.shell.go('sessions'); RC.sessions.activate(openTabs[0].id); } }, icon('terminal'), 'Go to session') : null,
        h('button', { type: 'button', class: 'btn primary', title: 'New terminal tab', onclick: () => RC.sessions.open(s) }, icon('play'), openTabs.length ? 'Open another' : 'Open session')));
    const facts = h('dl', { class: 'kv' });
    const add = (k, v, mono) => { if (v) facts.append(h('dt', { text: k }), h('dd', { class: mono ? 'mono' : null, text: v })); };
    add('Address', s.addr, true);
    add('IP', s.ip, true);
    add('IP through the VPN', s.vpnIp, true);
    add('Login', s.user, true);
    add('Sign-in', { password: 'Password, sealed in the vault', key: 'Key', prompts: 'The server\'s own prompts' }[s.auth] || s.auth);
    add('Key', s.keyFile, true);
    add('Jump host', s.jumpName);
    add('Start folder', s.startDir, true);
    add('After login', s.command, true);
    add('Group', s.group);
    add('Route', s.kind ? (s.routeKind === 'ask' ? `Asks each time: office (direct) or away (${s.route})` : `${s.route} (${RC.kindLabel(s.kind)})`) : 'Same network: no VPN');
    add('VPN login', s.vpnUser);
    add('VPN now', vpn ? (vpn.up ? `Up${vpn.user ? ' with ' + vpn.user + '\'s login' : ''}` : vpn.activating ? 'Starting' : 'Down') : '');
    add('Added', s.created ? RC.day(s.created) : '');
    add('Last session', s.lastStart ? RC.when(s.lastStart) : 'Never');
    const histBox = h('div', { class: 'card-b' }, h('div', { class: 'dock-empty', style: 'height:auto' }, h('span', { class: 'spin' })));
    const pick = RC.seg([[7, '7 days'], [30, '30 days'], [90, '90 days']], days, (v) => { days = v; drawDetail(); });
    const [ed, uc, fp, dc] = partsFor(s);
    // moving the editor drops its focus: keep the cursor where it was
    const typing = ed.el.contains(document.activeElement);
    // plain offsets: a live range collapses when its nodes leave the page
    let at = null;
    if (typing && getSelection().rangeCount) {
      const g = getSelection().getRangeAt(0);
      at = [g.startContainer, g.startOffset, g.endContainer, g.endOffset];
    }
    det.replaceChildren(head, h('div', { class: 'sv-ov' },
      h('div', { class: 'sv-left' }, uc.el,
        h('div', { class: 'card' }, h('div', { class: 'cardh' }, icon('history'), 'Sessions', h('span', { class: 'end' }, pick)), histBox),
        h('div', { class: 'card sv-fwd' }, h('div', { class: 'cardh' }, icon('plug'), 'Port forwards'), fp.el),
        h('div', { class: 'card sv-disp' }, h('div', { class: 'cardh' }, icon('monitor'), 'Remote display'), dc.el),
        h('div', { class: 'card' }, h('div', { class: 'cardh' }, icon('server'), 'Connection'), facts)),
      h('section', { class: 'card sv-notes', 'aria-label': 'Notes' },
        h('div', { class: 'cardh' }, icon('note'), 'Notes', h('span', { class: 'for', text: s.name })),
        h('p', { class: 'hint nhint', text: 'On this computer only, in the vault. Earlier versions are kept; nothing is deleted by itself.' }),
        ed.el)));
    if (typing) {
      ed.body.focus();
      if (at) {
        try {
          const r = document.createRange(); r.setStart(at[0], at[1]); r.setEnd(at[2], at[3]);
          const sl = getSelection(); sl.removeAllRanges(); sl.addRange(r);
        } catch (_) { /* the text changed under it: the cursor stays at the start */ }
      }
    }
    let rows = [];
    try { rows = (await api().ServerHistory(s.id, days)) || []; } catch (e) { rows = null; }
    if (my !== drawSeq) return;
    histBox.replaceChildren(rows ? RC.dock.historyTable(rows, `last ${days} days`) : h('p', { class: 'none', text: 'The history can\'t be read now.' }));
  }
  function remove(s) {
    const open = RC.sessions.tabs().filter((t) => t.srv.id === s.id && t.state === 'open').length;
    dialog({ title: `Remove ${s.name}?`,
      body: [h('p', { text: 'The server and its saved logins (password, passphrase, VPN password) are removed from the vault. Its work note, past sessions and transfers stay on this computer.' }),
        open ? h('p', { class: 'hint', text: `${RC.plural(open, 'open session')} go on until you close them.` }) : null],
      actions: [{ text: 'Cancel' }, { text: 'Remove', cls: 'danger', fn: async () => {
        try { await api().RemoveServer(s.id); } catch (e) { toast(String(e), 'err'); return false; }
        if (selected === s.id) { selected = ''; V.dropParts(); }
        toast(`${s.name} removed.`);
        await V.load();
        V.render();
        return true;
      } }] });
  }
  V.refreshDetail = () => { if (!$('pg-servers').hidden && !RC.addserver.isOpen()) drawDetail(); };
})();
