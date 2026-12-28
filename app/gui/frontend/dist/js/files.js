'use strict';
// Files: this computer on the left, one server on the right (over its shared connection: no second
// login), the transfer queue below. Drag between the panes, or from the desktop onto the server.
// Every name from a disk or a server is set with textContent.
(() => {
  const { $, api, h, icon, toast, dialog, field, fieldErr, clearErrs, busy } = RC;
  const F = RC.files = {};
  const prefs = () => RC.state.prefs || {};
  const newPane = (side) => ({ side, path: '', entries: [], sel: new Set(), anchor: '', sort: { k: 'name', d: 1 }, free: -1, total: -1, sep: '/', home: '', err: '', loading: false, seq: 0, el: null });
  const P = { local: newPane('local'), remote: newPane('remote') };
  let activeSide = 'local';
  let server = null;     // FilesHello once the server pane is connected
  let connecting = null; // {id, serverId, steps}
  let view = 'browse';   // browse or queue
  let showHidden = false;
  let filter = '';
  let places = [];
  const xfers = new Map(); // id -> Status, while queued
  let stats = null;
  const rateHist = [];
  let statTimer = 0;
  let built = false;
  let histQuery = '', histResult = '';

  const put = (el, ...kids) => { el.replaceChildren(); RC.append(el, kids); return el; };
  const visible = () => RC.state.unlocked && !$('pg-files').hidden;
  const other = (p) => P[p.side === 'local' ? 'remote' : 'local'];
  const join = (p, dir, name) => (dir.endsWith(p.sep) ? dir + name : dir + p.sep + name);
  const shown = (p) => p.entries.filter((e) => (showHidden || !e.name.startsWith('.')) && (!filter || p.side !== activeSide || e.name.toLowerCase().includes(filter)));

  // ---------------------------------------------------------------- the page
  function build() {
    if (built) return;
    built = true;
    const tools = h('div', { class: 'fx-tools' });
    const filt = h('input', { class: 'inp sm fx-filter', placeholder: 'Filter this computer', spellcheck: 'false', 'aria-label': 'Filter the active side' });
    filt.addEventListener('input', () => { filter = filt.value.trim().toLowerCase(); drawPane(P[activeSide]); });
    filt.addEventListener('keydown', (e) => { if (e.key === 'Escape') { filt.value = ''; filter = ''; drawPane(P[activeSide]); } });
    const tb = (id, ic, text, fn, title, key) => h('button', { type: 'button', class: 'btn ghost sm', id, title, kbd: key, onclick: fn }, icon(ic), text);
    tools.append(tb('fxAll', 'checksq', 'Select all', () => selectAll(P[activeSide]), 'Mark every item', 'Ctrl+A'),
      tb('fxNew', 'folderplus', 'New folder', () => newFolder(P[activeSide]), 'Make a folder', 'Ctrl+Shift+N'),
      tb('fxRen', 'edit', 'Rename', () => rename(P[activeSide]), 'Rename the item', 'F2'),
      tb('fxDel', 'trash', 'Delete', () => del(P[activeSide]), 'Delete the selection', 'Delete'),
      tb('fxEdit', 'file', 'Edit', () => editSel(), 'Edit in your editor', 'Ctrl+E'),
      h('span', { class: 'sep' }),
      h('button', { type: 'button', class: 'iconbtn sm', title: 'Reload both sides', kbd: 'F5', onclick: () => { load(P.local); if (server) load(P.remote); } }, icon('refresh')),
      h('button', { type: 'button', class: 'btn ghost sm', id: 'fxHidden', title: 'Show hidden files', 'aria-pressed': 'false', onclick: (e) => {
        showHidden = !showHidden;
        e.currentTarget.setAttribute('aria-pressed', String(showHidden));
        e.currentTarget.classList.toggle('on', showHidden);
        drawPane(P.local); drawPane(P.remote);
      } }, icon('eye'), 'Hidden files'),
      h('span', { class: 'grow' }), h('span', { class: 'fx-fwrap' }, icon('filter'), filt), h('span', { class: 'fx-selchip', id: 'fxSel', hidden: true }));
    const panes = h('div', { class: 'fx-panes' }, paneEl(P.local), paneEl(P.remote));
    const strip = h('div', { class: 'fx-strip' },
      h('div', { class: 'tcard fx-tq', id: 'fxTq' }), h('div', { class: 'tcard', id: 'fxDisk', style: '--m: var(--m-disk)' }),
      h('div', { class: 'tcard', id: 'fxMem', style: '--m: var(--m-mem)' }), h('div', { class: 'tcard', id: 'fxNet', style: '--m: var(--m-net)' }));
    const browse = h('div', { class: 'fx-browse', id: 'fxBrowse' }, panes, strip);
    const queue = h('div', { class: 'fx-queue', id: 'fxQueue', hidden: true });
    $('pg-files').replaceChildren(h('div', { class: 'fx' },
      h('aside', { class: 'side fx-places' }, h('div', { class: 'side-h' }, 'Places'), h('div', { class: 'side-list', id: 'fxPlaces' }),
        h('div', { class: 'fx-tip' }, h('b', {}, icon('checksq'), 'Select many'),
          h('div', {}, h('span', {}, h('span', { class: 'kbd', text: 'Ctrl' }), ' + click'), h('small', { text: 'add one' })),
          h('div', {}, h('span', {}, h('span', { class: 'kbd', text: 'Shift' }), ' + click'), h('small', { text: 'a range' })),
          h('div', {}, h('span', {}, h('span', { class: 'kbd', text: 'Ctrl+A' }), ' · ', h('span', { class: 'kbd', text: 'Esc' })), h('small', { text: 'all · none' })),
          h('div', {}, h('span', { text: 'Drag' }), h('small', { text: 'to the other side' })))),
      h('div', { class: 'fx-main' }, tools, browse, queue)));
    setActive('local');
  }

  function paneEl(p0) {
    // the pane's state object is replaced when a server connects: handlers look it up each time
    const side = p0.side;
    const cur = () => P[side];
    const head = h('header', { class: 'fx-ph' });
    const body = h('div', { class: 'fx-body', tabindex: '0', 'aria-label': side === 'local' ? 'This computer' : 'The server' });
    const foot = h('footer', { class: 'fx-pf' });
    const el = h('section', { class: 'fx-pane', dataset: { side } }, head, body, foot);
    p0.el = { root: el, head, body, foot };
    el.addEventListener('mousedown', () => setActive(side));
    body.addEventListener('focus', () => setActive(side));
    body.addEventListener('keydown', (e) => paneKeys(e, cur()));
    body.addEventListener('click', (e) => { if (e.target === body || e.target.classList.contains('fx-rows')) { cur().sel.clear(); drawSel(cur()); } });
    // drops from the other pane
    body.addEventListener('dragover', (e) => {
      if (!drag || drag.side === side || (side === 'remote' && !server)) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'copy';
      body.classList.add('drop');
    });
    body.addEventListener('dragleave', (e) => { if (!body.contains(e.relatedTarget)) body.classList.remove('drop'); });
    body.addEventListener('drop', (e) => {
      body.classList.remove('drop');
      if (!drag || drag.side === side) return;
      e.preventDefault();
      const p = cur();
      const row = e.target.closest && e.target.closest('.fx-row');
      const into = row && row.dataset.dir === '1' ? join(p, p.path, row.dataset.name) : p.path;
      const d = drag;
      drag = null;
      send(P[d.side], d.path, d.names, into);
    });
    return el;
  }

  function setActive(side) {
    activeSide = side;
    for (const p of Object.values(P)) if (p.el) p.el.root.classList.toggle('active', p.side === side);
    const f = document.querySelector('.fx-filter');
    if (f) {
      f.placeholder = side === 'local' ? 'Filter this computer' : `Filter ${server ? server.name : 'the server'}`;
      if (filter) { f.value = ''; filter = ''; drawPane(P.local); drawPane(P.remote); }
    }
    tools();
  }

  // ---------------------------------------------------------------- show and leave
  F.shown = async () => {
    build();
    api().FilesAway(false);
    if (!P.local.path && !P.local.loading) {
      const start = prefs().downloadDir || '';
      await load(P.local, start);
      if (P.local.err && start) await load(P.local, '');
    }
    drawPlaces();
    drawPane(P.remote);
    drawQueue();
    if (view === 'queue') drawHistory();
    startStats();
    loadEdits();
    followTick();
  };

  // ---------------------------------------------------------------- following the terminal's folder
  // The active session's tab, when it is on the server this pane shows (Settings › Files can turn it off).
  let follow = { tab: '', seen: '' };
  let followT = 0;
  function followTab() {
    if (prefs().noFollow || !server) return null;
    const t = RC.sessions.activeTab();
    return t && t.state === 'open' && t.srv && t.srv.id === server.serverId ? t : null;
  }
  async function termFolder(t) {
    let dir = '';
    try { dir = await api().TermFolder(t.id); } catch (_) { /* the tab closed */ }
    return dir || t.cwd || '';
  }
  // the pane goes where the terminal went; moving in Files yourself stays until the terminal moves again
  async function followTick() {
    clearTimeout(followT);
    if (!visible()) return;
    const t = followTab();
    if (t && view === 'browse' && !P.remote.loading) {
      const dir = await termFolder(t);
      if (dir && (follow.tab !== t.id || follow.seen !== dir)) {
        follow = { tab: t.id, seen: dir };
        if (P.remote.path !== dir && server) await load(P.remote, dir);
        else head(P.remote);
      }
    }
    followT = setTimeout(followTick, 1500);
  }
  F.followNow = followTick;

  // ---------------------------------------------------------------- editing a server file here
  const edits = new Map(); // id -> EditView
  async function loadEdits() {
    try { for (const v of (await api().Edits()) || []) edits.set(v.id, v); } catch (_) { /* locked */ }
    drawPlaces();
  }
  function editSel() {
    const p = P.remote;
    const e = p.entries.find((x) => p.sel.has(x.name));
    if (e && !e.dir) editFile(e.name);
  }
  async function editFile(name) {
    if (!server) return;
    const path = join(P.remote, P.remote.path, name);
    try {
      const v = await api().EditFile(server.serverId, path);
      edits.set(v.id, v);
      drawPlaces();
      toast(`${name} is open in your editor. Each save goes back to ${v.server}.`, 'ok', 6000);
    } catch (e) { toast(String(e), 'err', 8000); }
  }
  const EDIT_STATE = { open: 'Open', saving: 'Sending…', saved: 'Sent', waiting: 'Not sent yet', conflict: 'Changed on the server', failed: 'Not sent' };
  function editMenu(v, anchor) {
    const items = [{ text: 'Open in the editor', icon: 'file', fn: () => api().EditReopen(v.id).catch((e) => toast(String(e), 'err')) }];
    if (v.changed || v.state === 'failed' || v.state === 'waiting') items.push({ text: 'Send now', icon: 'upload', fn: () => sendEdit(v, false) });
    if (v.state === 'conflict') items.push({ text: 'Resolve the change…', icon: 'alert', fn: () => conflict(v) });
    items.push({ text: 'Done editing', icon: 'check', fn: () => doneEdit(v) });
    RC.menu(anchor, h('div', {}, h('b', { text: v.name }), h('small', { text: `${v.server}:${v.remote}` })), items);
  }
  async function sendEdit(v, replace) {
    try { const n = await api().EditSend(v.id, replace); edits.set(n.id, n); drawPlaces(); } catch (e) { toast(String(e), 'err'); }
  }
  function doneEdit(v) {
    if (!v.changed) {
      api().EditDone(v.id, false).then(() => { edits.delete(v.id); drawPlaces(); }, (e) => toast(String(e), 'err'));
      return;
    }
    dialog({
      title: `${v.name} has changes not sent`, body: [h('p', { text: `The copy here has changes ${v.server} doesn't have yet.` })],
      actions: [{ text: 'Cancel' }, { text: 'Discard them', cls: 'danger', fn: async () => { await api().EditDone(v.id, true); edits.delete(v.id); drawPlaces(); } },
        { text: 'Send, then done', cls: 'primary', fn: async () => {
          const n = await api().EditSend(v.id, false);
          if (n.state !== 'saved') { toast(n.msg || 'Not sent.', 'err', 8000); edits.set(n.id, n); drawPlaces(); return; }
          await api().EditDone(v.id, false); edits.delete(v.id); drawPlaces();
        } }],
    });
  }
  let conflictOpen = '';
  function conflict(v) {
    if (conflictOpen === v.id) return;
    conflictOpen = v.id;
    dialog({
      title: `${v.name} changed on ${v.server}`,
      body: [h('p', { text: 'Someone (or something) changed the server\'s copy since you opened it here. Your save wasn\'t sent.' }), h('div', { class: 'fp', text: v.remote })],
      onClose: () => { conflictOpen = ''; },
      actions: [{ text: 'Later' },
        { text: 'Take the server\'s copy', fn: async () => { try { const n = await api().EditTakeServer(v.id); edits.set(n.id, n); drawPlaces(); toast('The server\'s copy is here now. Reopen it in your editor.'); } catch (e) { toast(String(e), 'err'); } } },
        { text: 'Replace it with mine', cls: 'primary', fn: () => sendEdit(v, true) }],
    });
  }
  F.hidden = () => { stopStats(); clearTimeout(followT); if (RC.state.unlocked) api().FilesAway(true); };
  F.locked = () => stopStats();
  // after a sign-out: Go has closed the connection and the transfers
  F.dropAll = () => {
    server = null; connecting = null; xfers.clear(); edits.clear();
    clearTimeout(followT); follow = { tab: '', seen: '' };
    P.local = newPane('local'); P.remote = newPane('remote');
    built = false;
    $('pg-files').replaceChildren();
    statusItem();
  };
  F.openOn = async (srv) => { RC.shell.go('files'); if (!server || server.serverId !== srv.id) await connect(srv); };

  // ---------------------------------------------------------------- listing
  async function load(p, dir) {
    const my = ++p.seq;
    p.loading = true;
    if (dir === undefined) dir = p.path;
    try {
      const v = await api().ListDir(p.side, dir);
      if (my !== p.seq) return;
      const moved = v.path !== p.path;
      Object.assign(p, { path: v.path, entries: v.entries || [], free: v.free, total: v.total, sep: v.sep, home: v.home, err: '' });
      if (moved) { p.sel.clear(); p.anchor = ''; } else {
        const names = new Set(p.entries.map((e) => e.name));
        for (const n of [...p.sel]) if (!names.has(n)) p.sel.delete(n);
      }
    } catch (e) {
      if (my !== p.seq) return;
      p.err = String(e);
      if (p.side === 'remote' && /dropped|No server is open/.test(p.err)) { dropped(); }
    } finally { if (my === p.seq) p.loading = false; }
    drawPane(p);
    if (p.side === 'remote') drawPlaces();
  }
  F.reload = (side) => load(P[side]);

  function sorted(p) {
    const { k, d } = p.sort;
    const es = shown(p);
    return es.sort((a, b) => {
      if (a.dir !== b.dir) return a.dir ? -1 : 1;
      let c = 0;
      if (k === 'size') c = (a.dir ? 0 : a.size) - (b.dir ? 0 : b.size);
      else if (k === 'mtime') c = a.mtime - b.mtime;
      if (!c) c = a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' });
      return c * d;
    });
  }

  function crumbs(p) {
    const box = h('nav', { class: 'fx-crumbs', 'aria-label': 'Folder' });
    if (!p.path) return box;
    const home = p.home && (p.path === p.home || p.path.startsWith(p.home + p.sep)) ? p.home : '';
    const rest = home ? p.path.slice(home.length) : p.path;
    const parts = rest.split(p.sep).filter(Boolean);
    let acc = home || (p.sep === '/' ? '' : '');
    const add = (label, path, last) => {
      box.append(h('button', { type: 'button', class: 'cr' + (last ? ' last' : ''), title: path, onclick: () => load(p, path) }, label));
    };
    if (home) add(h('span', { class: 'home' }, icon('home'), '~'), home, !parts.length);
    else add(p.sep === '/' ? '/' : '', p.sep === '/' ? '/' : parts[0] + p.sep, false);
    parts.forEach((part, i) => {
      if (!home && p.sep !== '/' && i === 0) return;
      acc = acc + (acc.endsWith(p.sep) ? '' : p.sep) + part;
      if (i > 0 || home) box.append(h('span', { class: 'cs', text: '/' }));
      add(part, acc, i === parts.length - 1);
    });
    return box;
  }

  function fileIcon(e) {
    if (e.broken) return icon('filelink', 'fi broken');
    if (e.dir) return icon('folder', 'fi dir');
    if (e.link) return icon('filelink', 'fi');
    return icon('file', 'fi');
  }

  function head(p) {
    const H = p.el.head;
    if (p.side === 'local') {
      put(H, h('span', { class: 'fx-who' }, icon('laptop'), h('b', { text: 'This computer' })), crumbs(p),
        h('button', { type: 'button', class: 'iconbtn sm fx-send', title: server ? `Send to ${server.name}` : 'Open a server first', kbd: server ? 'Ctrl+Enter' : null, disabled: !server || !p.sel.size,
          onclick: () => sendSel(p) }, icon('upload')));
      return;
    }
    const pick = h('button', { type: 'button', class: 'fx-srv', style: server ? `--c:${RC.serverColor(RC.servers.byId(server.serverId) || server)}` : null, title: 'Change server', 'aria-haspopup': 'menu' },
      icon(server && server.kind ? 'shield' : 'server'), h('b', { text: server ? server.name : connecting ? 'Opening…' : 'Choose a server' }),
      server && server.kind ? h('span', { class: 'badge ' + RC.kindClass(server.kind) }, icon('shield'), RC.kindLabel(server.kind)) : null, icon('chevdown', 'cv'));
    pick.addEventListener('click', () => serverMenu(pick));
    if (!server) { put(H, pick); return; }
    const pinned = (server.pins || []).includes(p.path);
    const ft = followTab();
    put(H, pick, crumbs(p),
      ft ? h('span', { class: 'fx-follow' + (follow.seen === p.path ? ' on' : ''), title: 'Follows the terminal' }, icon('arrowright'), 'Terminal') : null,
      h('button', { type: 'button', class: 'iconbtn sm fx-pin' + (pinned ? ' on' : ''), title: pinned ? 'Unpin this folder' : 'Pin to Places', onclick: () => togglePin(p.path) }, icon('star')),
      h('button', { type: 'button', class: 'iconbtn sm fx-send', title: 'Copy to this computer', kbd: 'Ctrl+Enter', disabled: !p.sel.size, onclick: () => sendSel(p) }, icon('download')));
  }

  function drawPane(p) {
    if (!p.el) return;
    head(p);
    const B = p.el.body;
    B.classList.toggle('dropzone', p.side === 'remote' && !!server);
    if (p.side === 'remote' && !server) { put(B, connecting ? connectingEl() : pickServerEl()); put(p.el.foot, ); tools(); return; }
    if (p.err) {
      put(B, h('div', { class: 'fx-msg' }, icon('alert'), h('b', { text: p.err }),
        h('div', { class: 'row' }, p.path ? h('button', { type: 'button', class: 'btn sm', onclick: () => load(p, '') }, icon('home'), 'Home folder') : null,
          p.side === 'remote' && !server ? null : h('button', { type: 'button', class: 'btn sm primary', onclick: () => (p.side === 'remote' && /dropped/.test(p.err) ? reconnect() : load(p)) }, icon('refresh'), 'Try again'))));
      put(p.el.foot, );
      tools();
      return;
    }
    const es = sorted(p);
    const th = (k, label, cls) => h('button', { type: 'button', class: 'th ' + (cls || '') + (p.sort.k === k ? ' on' : ''), title: 'Sort by ' + label.toLowerCase(), onclick: () => { p.sort = { k, d: p.sort.k === k ? -p.sort.d : 1 }; drawPane(p); } },
      label, p.sort.k === k ? icon(p.sort.d > 0 ? 'chevup' : 'chevdown') : null);
    const allOn = es.length > 0 && es.every((e) => p.sel.has(e.name));
    const cbAll = h('input', { type: 'checkbox', 'aria-label': 'Select all' });
    cbAll.checked = allOn;
    cbAll.addEventListener('click', (e) => { e.stopPropagation(); if (allOn) p.sel.clear(); else for (const x of es) p.sel.add(x.name); drawSel(p); });
    const hdr = h('div', { class: 'fx-hdr' }, h('span', { class: 'cb' }, cbAll), th('name', 'Name'), th('size', 'Size', 'num'), th('mtime', 'Modified'));
    const rows = h('div', { class: 'fx-rows', role: 'listbox', 'aria-multiselectable': 'true' });
    if (p.path && p.path !== '/' && !/^[A-Za-z]:\\?$/.test(p.path)) {
      const up = h('div', { class: 'fx-row up', title: 'Parent folder', dataset: { key: 'Backspace' } }, h('span', { class: 'cb' }), h('span', { class: 'nm' }, icon('up', 'fi'), h('span', { text: '..' })), h('span'), h('span'));
      up.addEventListener('dblclick', () => goUp(p));
      rows.append(up);
    }
    for (const e of es) rows.append(rowEl(p, e));
    if (!es.length) rows.append(h('p', { class: 'none', text: p.entries.length ? (filter && p.side === activeSide ? 'Nothing matches the filter.' : 'Only hidden files here.') : 'This folder is empty.' }));
    const top = B.scrollTop;
    put(B, hdr, rows);
    B.scrollTop = top;
    foot(p, es);
    tools();
  }

  function rowEl(p, e) {
    const on = p.sel.has(e.name);
    const cb = h('input', { type: 'checkbox', tabindex: '-1', 'aria-label': 'Select ' + e.name });
    cb.checked = on;
    const xf = transferOn(p, e.name);
    const r = h('div', { class: 'fx-row' + (on ? ' on' : '') + (e.broken ? ' broken' : ''), role: 'option', 'aria-selected': String(on), draggable: 'true',
      dataset: { name: e.name, dir: e.dir ? '1' : '0' }, title: e.link ? `${e.name} → ${e.target || '?'}${e.broken ? ' (missing)' : ''}` : null },
    h('span', { class: 'cb' }, cb),
    h('span', { class: 'nm' }, fileIcon(e), h('span', { class: 'n', text: e.name }), xf ? h('span', { class: 'fx-rp' }, h('b', { text: xf }), h('span', { class: 'bar' }, h('i', { style: `width:${xf}` }))) : null),
    h('span', { class: 'num', text: e.dir ? '' : RC.bytes(e.size) }), h('span', { class: 'dim', text: e.mtime ? RC.when(e.mtime) : '' }));
    cb.addEventListener('click', (ev) => { ev.stopPropagation(); toggleSel(p, e.name); });
    r.addEventListener('click', (ev) => clickRow(p, e.name, ev));
    r.addEventListener('dblclick', () => { if (e.dir) load(p, join(p, p.path, e.name)); else if (p.side === 'remote' && server) editFile(e.name); });
    r.addEventListener('dragstart', (ev) => {
      if (!p.sel.has(e.name)) { p.sel.clear(); p.sel.add(e.name); p.anchor = e.name; drawSel(p); }
      if (p.side === 'remote' || server) {
        drag = { side: p.side, path: p.path, names: [...p.sel] };
        ev.dataTransfer.effectAllowed = 'copy';
        ev.dataTransfer.setData('text/plain', drag.names.join('\n'));
      } else ev.preventDefault();
    });
    r.addEventListener('dragend', () => { drag = null; });
    return r;
  }
  let drag = null;

  // the percentage of a running transfer that writes this item, for its row
  function transferOn(p, name) {
    for (const s of xfers.values()) {
      if (s.state !== 'running' || !s.total) continue;
      const sp = s.spec;
      const dst = sp.up ? 'remote' : 'local';
      if (p.side === dst && sp.dstDir === p.path && sp.names.includes(name)) {
        return Math.floor((s.bytes / s.total) * 100) + '%';
      }
    }
    return '';
  }

  function foot(p, es) {
    const hidden = p.entries.filter((e) => e.name.startsWith('.')).length;
    const sel = p.entries.filter((e) => p.sel.has(e.name));
    const sb = sel.filter((e) => !e.dir).reduce((a, e) => a + e.size, 0);
    put(p.el.foot, h('span', { text: RC.plural(es.length, 'item') + (!showHidden && hidden ? ` · ${hidden} hidden` : '') }),
      sel.length ? h('b', { text: `${sel.length} selected` }) : null, sel.length && sb ? h('span', { text: RC.bytes(sb) + (sel.some((e) => e.dir) ? ' + folders' : '') }) : null,
      h('span', { class: 'grow' }),
      p.free >= 0 ? h('span', { class: 'free', title: p.total > 0 ? `${RC.bytes(p.free)} free of ${RC.bytes(p.total)}` : '' }, icon('hdd'), `${RC.bytes(p.free)} free`) : null);
  }

  // ---------------------------------------------------------------- selection and keys
  function drawSel(p) {
    for (const r of p.el.body.querySelectorAll('.fx-row[data-name]')) {
      const on = p.sel.has(r.dataset.name);
      r.classList.toggle('on', on);
      r.setAttribute('aria-selected', String(on));
      const cb = r.querySelector('input');
      if (cb) cb.checked = on;
    }
    const all = p.el.body.querySelector('.fx-hdr input');
    if (all) { const es = shown(p); all.checked = es.length > 0 && es.every((e) => p.sel.has(e.name)); }
    foot(p, shown(p));
    head(p);
    tools();
  }
  function toggleSel(p, name) {
    if (p.sel.has(name)) p.sel.delete(name); else p.sel.add(name);
    p.anchor = name;
    drawSel(p);
  }
  function clickRow(p, name, ev) {
    setActive(p.side);
    if (ev.ctrlKey || ev.metaKey) { toggleSel(p, name); return; }
    if (ev.shiftKey && p.anchor) {
      const names = sorted(p).map((e) => e.name);
      const a = names.indexOf(p.anchor), b = names.indexOf(name);
      if (a >= 0 && b >= 0) {
        p.sel.clear();
        for (let i = Math.min(a, b); i <= Math.max(a, b); i++) p.sel.add(names[i]);
        drawSel(p);
        return;
      }
    }
    p.sel.clear();
    p.sel.add(name);
    p.anchor = name;
    drawSel(p);
  }
  function selectAll(p) { for (const e of shown(p)) p.sel.add(e.name); drawSel(p); }
  function goUp(p) {
    if (!p.path) return;
    const i = p.path.replace(new RegExp(`\\${p.sep}+$`), '').lastIndexOf(p.sep);
    if (i < 0) return;
    load(p, i === 0 ? p.sep : p.path.slice(0, i) + (p.sep !== '/' && i === 2 ? p.sep : ''));
  }
  function paneKeys(e, p) {
    if (e.target.tagName === 'INPUT' && e.target.type !== 'checkbox') return;
    const k = e.key;
    const es = sorted(p);
    const cur = es.findIndex((x) => x.name === p.anchor);
    const move = (i) => {
      const x = es[Math.max(0, Math.min(es.length - 1, i))];
      if (!x) return;
      if (!e.shiftKey) p.sel.clear();
      p.sel.add(x.name);
      p.anchor = x.name;
      drawSel(p);
      const r = p.el.body.querySelector(`.fx-row[data-name="${CSS.escape(x.name)}"]`);
      if (r) r.scrollIntoView({ block: 'nearest' });
    };
    if (k === 'ArrowDown') { e.preventDefault(); move(cur + 1); } else if (k === 'ArrowUp') { e.preventDefault(); move(cur < 0 ? 0 : cur - 1); } else if (k === 'Home') { e.preventDefault(); move(0); } else if (k === 'End') { e.preventDefault(); move(es.length - 1); } else if (k === 'Enter' && e.ctrlKey) { e.preventDefault(); sendSel(p); } else if (k === 'Enter') {
      const x = es[cur];
      if (x && x.dir) { e.preventDefault(); load(p, join(p, p.path, x.name)); }
    } else if (k === 'Backspace') { e.preventDefault(); goUp(p); } else if (k === 'Delete') { e.preventDefault(); del(p); } else if (k === 'F2') { e.preventDefault(); rename(p); } else if (k === 'F5') { e.preventDefault(); load(p); } else if (k === 'Escape') { p.sel.clear(); drawSel(p); } else if (k.toLowerCase() === 'a' && e.ctrlKey) { e.preventDefault(); selectAll(p); } else if (k.toLowerCase() === 'n' && e.ctrlKey && e.shiftKey) { e.preventDefault(); newFolder(p); }
  }

  function tools() {
    const p = P[activeSide];
    const ready = p.path && !p.err && (p.side === 'local' || server);
    const set = (id, on) => { const b = $(id); if (b) b.disabled = !on; };
    set('fxAll', ready);
    set('fxNew', ready);
    set('fxRen', ready && p.sel.size === 1);
    set('fxDel', ready && p.sel.size > 0);
    const one = p.sel.size === 1 && p.entries.find((e) => p.sel.has(e.name));
    set('fxEdit', ready && p.side === 'remote' && one && !one.dir);
    const chip = $('fxSel');
    if (!chip) return;
    const sel = p.entries.filter((e) => p.sel.has(e.name));
    chip.hidden = !sel.length;
    if (sel.length) {
      const sb = sel.filter((e) => !e.dir).reduce((a, e) => a + e.size, 0);
      put(chip, icon(p.side === 'local' ? 'laptop' : 'server'), h('b', { text: p.side === 'local' ? 'This computer' : (server ? server.name : '') }),
        h('span', { text: `${sel.length} selected` }), sb ? h('small', { text: RC.bytes(sb) }) : null);
    }
  }

  // ---------------------------------------------------------------- the server pane
  function pickServerEl() {
    const list = RC.servers.list;
    return h('div', { class: 'fx-msg' }, icon('server'), h('b', { text: 'Open a server here' }),
      h('p', { text: 'Its files open over the same connection as its sessions: if one is open, no second login.' }),
      list.length ? h('div', { class: 'fx-picks' }, list.slice().sort((a, b) => (b.lastStart || 0) - (a.lastStart || 0)).slice(0, 6).map((s) =>
        h('button', { type: 'button', class: 'rcard', style: `--c:${RC.serverColor(s)}`, title: 'Browse its files', onclick: () => connect(s) }, h('span', { class: 'cdot' }),
          h('span', { class: 'meta' }, h('b', { text: s.name }), h('small', { text: `${s.user}@${s.addr}` })))))
        : h('button', { type: 'button', class: 'btn primary', onclick: () => RC.addserver.open() }, icon('plus'), 'Add a server'));
  }
  function connectingEl() {
    return h('div', { class: 'fx-msg fx-conn' }, h('b', {}, h('span', { class: 'spin' }), ` Opening ${connecting.name}`), connecting.steps.el,
      connecting.fail ? h('div', { class: 'fail-box' }, h('b', { text: connecting.fail }), connecting.hint ? h('p', { text: connecting.hint }) : null) : null,
      h('div', { class: 'row' }, connecting.fail
        ? [h('button', { type: 'button', class: 'btn sm', onclick: () => { RC.sessions.unowner(connecting.id); connecting = null; drawPane(P.remote); } }, 'Close'),
          h('button', { type: 'button', class: 'btn sm primary', onclick: () => connect(connecting.srv) }, icon('refresh'), 'Try again')]
        : h('button', { type: 'button', class: 'btn sm', title: 'Stop connecting', onclick: () => api().FilesCancel() }, 'Cancel')));
  }
  function serverMenu(anchor) {
    const items = RC.servers.list.slice().sort((a, b) => a.name.localeCompare(b.name)).map((s) => ({ text: s.name + (server && server.serverId === s.id ? '  ✓' : ''), icon: s.kind ? 'shield' : 'server', fn: () => connect(s) }));
    if (server) items.push({ text: 'Close this server', icon: 'x', fn: disconnect });
    if (!items.length) items.push({ text: 'Add a server', icon: 'plus', fn: () => RC.addserver.open() });
    RC.menu(anchor, null, items);
  }
  async function connect(s) {
    if (connecting && !connecting.fail) return;
    if (connecting) RC.sessions.unowner(connecting.id);
    const id = RC.sessions.newId();
    const steps = RC.sessions.stepList();
    connecting = { id, srv: s, name: s.name, steps };
    RC.sessions.owner(id, { name: () => s.name, step: steps.step, show: () => { if ($('pg-files').hidden) RC.shell.go('files'); } });
    server = null;
    P.remote = Object.assign(newPane('remote'), { el: P.remote.el, sort: P.remote.sort });
    drawPane(P.remote);
    drawPlaces();
    try {
      const hello = await api().FilesConnect(id, s.id);
      RC.sessions.unowner(id);
      connecting = null;
      server = hello;
      lastServer = hello.serverId;
      const srv = RC.servers.byId(hello.serverId);
      if (srv) server.color = srv.color;
      setActive('remote');
      let dir = hello.start || hello.home;
      const ft = followTab();
      if (ft) {
        const td = await termFolder(ft);
        if (td) { dir = td; follow = { tab: ft.id, seen: td }; }
      }
      await load(P.remote, dir);
      if (P.remote.err && dir !== hello.home) await load(P.remote, hello.home);
      followTick();
      if (hello.reused) toast(`${hello.name}: using its open connection, no second login.`, 'info');
    } catch (e) {
      if (!connecting || connecting.id !== id) return;
      connecting.fail = String(e) === 'Cancelled.' ? 'Cancelled.' : String(e);
      drawPane(P.remote);
    }
    drawPlaces();
  }
  // the server's connection dropped: the pane opens it again when the link is back (Settings › Connections)
  let lastServer = '';
  let againT = 0;
  function dropped() {
    if (server) lastServer = server.serverId;
    server = null;
    drawPlaces();
    clearTimeout(againT);
    if (!prefs().noReconnect && lastServer) {
      againT = setTimeout(() => { const s = RC.servers.byId(lastServer); if (s && !server && !connecting && visible()) connect(s); }, 2000);
    }
  }
  F.connOpen = (id) => {
    if (server || (connecting && !connecting.fail) || id !== lastServer || prefs().noReconnect) return;
    const s = RC.servers.byId(id);
    if (s && visible()) connect(s);
  };
  function reconnect() { const s = RC.servers.byId(server ? server.serverId : '') || (connecting && connecting.srv); server = null; if (s) connect(s); else drawPane(P.remote); }
  function disconnect() {
    api().FilesDisconnect();
    server = null;
    P.remote = Object.assign(newPane('remote'), { el: P.remote.el });
    setActive('local');
    drawPane(P.remote);
    drawPlaces();
  }
  async function togglePin(dir) {
    if (!server) return;
    try { server.pins = (await api().TogglePin(server.serverId, dir)) || []; } catch (e) { toast(String(e), 'err'); return; }
    head(P.remote);
    drawPlaces();
  }

  // ---------------------------------------------------------------- places
  async function drawPlaces() {
    const box = $('fxPlaces');
    if (!box) return;
    if (!places.length) { try { places = (await api().Places()) || []; } catch (_) { places = []; } }
    const item = (ic, text, on, fn, extra, title) => h('button', { type: 'button', class: 'fx-pl' + (on ? ' on' : ''), onclick: fn, title: title || null }, icon(ic), h('span', { class: 'n', text }), extra || null);
    const kids = [h('div', { class: 'label' }, icon('laptop'), 'This computer')];
    for (const [name, path] of places) kids.push(item(name === 'Home' ? 'home' : 'folder', name, view === 'browse' && P.local.path === path, () => { view = 'browse'; showView(); load(P.local, path); }, null, path));
    if (server) {
      kids.push(h('div', { class: 'label' }, icon(server.kind ? 'shield' : 'server'), h('span', { text: server.name })));
      kids.push(item('home', 'Home', view === 'browse' && P.remote.path === server.home, () => { view = 'browse'; showView(); load(P.remote, server.home); }, null, server.home));
      for (const pin of server.pins || []) {
        const short = server.home && pin.startsWith(server.home + '/') ? '~' + pin.slice(server.home.length) : pin;
        kids.push(item('star', short, view === 'browse' && P.remote.path === pin, () => { view = 'browse'; showView(); load(P.remote, pin); }, null, pin));
      }
      if (!(server.pins || []).length) kids.push(h('p', { class: 'hint fx-plhint' }, 'Pin a server folder with ', icon('star'), ' above it.'));
    }
    if (edits.size) {
      kids.push(h('div', { class: 'label' }, icon('edit'), 'Editing'));
      for (const v of [...edits.values()].sort((a, b) => b.opened - a.opened)) {
        const st = h('span', { class: 'fx-est ' + v.state, title: v.msg || EDIT_STATE[v.state] || v.state });
        const b = item('file', v.name, false, () => editMenu(v, b), st, `${v.server}:${v.remote} · ${v.msg || EDIT_STATE[v.state] || ''}`);
        b.dataset.edit = v.id;
        kids.push(b);
      }
    }
    const n = [...xfers.values()].filter((s) => s.state !== 'done').length;
    kids.push(h('div', { class: 'label' }, icon('swap'), 'Transfers'));
    kids.push(item('history', 'Queue & history', view === 'queue', () => { view = 'queue'; showView(); }, n ? h('span', { class: 'n2', text: String(n) }) : null));
    put(box, ...kids);
  }
  function showView() {
    $('fxBrowse').hidden = view !== 'browse';
    $('fxQueue').hidden = view !== 'queue';
    document.querySelector('.fx-tools').hidden = view !== 'browse';
    drawPlaces();
    if (view === 'queue') drawHistory(); else startStats();
  }

  // ---------------------------------------------------------------- new folder, rename, delete
  function nameDialog(o) {
    const inp = h('input', { class: 'inp', name: 'name', value: o.value || '', spellcheck: 'false', autocomplete: 'off', autofocus: true });
    const dlg = dialog({ title: o.title, body: [h('p', { class: 'hint', text: o.where }), field('Name', inp)],
      actions: [{ text: 'Cancel' }, { text: o.ok, cls: 'primary', submit: true, fn: async (d) => {
        clearErrs(d.root);
        const v = inp.value.trim();
        if (!v) { fieldErr(d.root, 'name', 'Enter a name.'); return false; }
        try { await o.fn(v); } catch (e) { fieldErr(d.root, 'name', String(e)); return false; }
        return true;
      } }] });
    if (o.value) setTimeout(() => { const dot = o.value.lastIndexOf('.'); inp.setSelectionRange(0, dot > 0 && !o.dir ? dot : o.value.length); });
    return dlg;
  }
  const where = (p) => `${p.side === 'local' ? 'On this computer' : 'On ' + (server ? server.name : 'the server')}, in ${p.path}`;
  function newFolder(p) {
    if (!p.path || (p.side === 'remote' && !server)) return;
    nameDialog({ title: 'New folder', where: where(p), ok: 'Make folder', fn: async (v) => {
      await api().MakeDir(p.side, p.path, v);
      await load(p);
      p.sel.clear(); p.sel.add(v); p.anchor = v; drawSel(p);
    } });
  }
  function rename(p) {
    if (p.sel.size !== 1) return;
    const old = [...p.sel][0];
    const e = p.entries.find((x) => x.name === old);
    nameDialog({ title: `Rename ${old}`, where: where(p), value: old, dir: e && e.dir, ok: 'Rename', fn: async (v) => {
      if (v === old) return;
      await api().RenameItem(p.side, p.path, old, v);
      await load(p);
      p.sel.clear(); p.sel.add(v); p.anchor = v; drawSel(p);
    } });
  }
  async function del(p) {
    const names = [...p.sel];
    if (!names.length) return;
    const remote = p.side === 'remote';
    let m;
    try { m = await api().MeasureItems(p.side, p.path, names); } catch (e) { toast(String(e), 'err'); return; }
    const dirs = names.filter((n) => { const e = p.entries.find((x) => x.name === n); return e && e.dir && !e.link; }).length;
    const what = dirs === names.length ? RC.plural(names.length, 'folder') : dirs ? RC.plural(names.length, 'item') : RC.plural(names.length, 'file');
    const title = remote ? `Delete ${what} from ${server.name}?` : `Move ${what} to ${RC.plat.trash}?`;
    const list = h('div', { class: 'fx-dlist' }, names.slice(0, 8).map((n, i) => {
      const e = p.entries.find((x) => x.name === n) || {};
      const t = (m.each || [])[i] || {};
      const desc = e.dir && !e.link ? `${RC.plural(t.files || 0, 'file')} · ${RC.bytes(t.bytes || 0)}` : e.link ? 'a link (only the link goes)' : RC.bytes(e.size || 0);
      return h('div', { class: 'fx-di' }, fileIcon(e), h('span', { class: 'n', text: n }), h('small', { text: desc }));
    }), names.length > 8 ? h('div', { class: 'hint', text: `and ${names.length - 8} more` }) : null);
    const total = `${RC.plural(m.files, 'file')}${m.more ? ' or more' : ''} in all, ${RC.bytes(m.bytes)}.`;
    dialog({
      title,
      body: [h('p', { class: 'hint', text: `${where(p)}. ${total}` }), list,
        remote ? h('div', { class: 'form-msg note-err' }, icon('alert'), h('div', {}, h('b', { text: 'This can\'t be undone.' }), h('p', { text: 'Servers have no Trash: what you delete there is gone. Links are removed, never followed.' })))
          : h('div', { class: 'form-msg note-info' }, icon('info'), h('div', {}, h('b', { text: `They go to ${RC.plat.trash}.` }), h('p', { text: `Put them back from ${RC.plat.trash} in ${RC.plat.trashApp} if you change your mind.` })))],
      actions: [{ text: 'Cancel' }, { text: remote ? 'Delete for good' : (RC.plat.os === 'windows' ? 'Move to Recycle Bin' : 'Move to Trash'), cls: 'danger', fn: async () => {
        let r;
        try { r = await api().DeleteItems(p.side, p.path, names); } catch (e) { toast(String(e), 'err'); return; }
        await load(p);
        if (r.failed) toast((r.done ? `${RC.plural(r.done, 'item')} deleted, then: ` : '') + r.failed, 'err', 10000);
        else toast(remote ? `Deleted ${RC.plural(r.done, 'item')} from ${server.name}.` : `${RC.plural(r.done, 'item')} moved to ${RC.plat.trash}.`);
      } }],
    });
  }

  // ---------------------------------------------------------------- transfers
  function sendSel(p) {
    if (!p.sel.size) return;
    send(p, p.path, [...p.sel], other(p).path);
  }
  async function send(from, srcDir, names, dstDir) {
    if (!server) { toast('Open a server on the right first.', 'warn'); return; }
    const up = from.side === 'local';
    const to = other(from);
    if (!dstDir) { toast('The other side has no folder open.', 'warn'); return; }
    let exists = prefs().xferExists || 'ask';
    if (exists === 'ask') {
      let there = null;
      try { there = dstDir === to.path ? to.entries : ((await api().ListDir(to.side, dstDir)) || {}).entries || []; } catch (e) { toast(String(e), 'err'); return; }
      const have = new Set(there.map((e) => e.name));
      const clash = names.filter((n) => have.has(n));
      exists = clash.length ? await askExists(clash, dstDir, to) : 'keep';
      if (!exists) return;
    }
    try {
      await api().QueueTransfer({ up, serverId: server.serverId, srcDir, names, dstDir, exists, route: server.route === 'direct' ? '' : server.route });
    } catch (e) { toast(String(e), 'err'); return; }
    if (from.sel.size && srcDir === from.path) { from.sel.clear(); drawSel(from); }
  }
  function askExists(clash, dstDir, to) {
    return new Promise((resolve) => {
      let picked = null;
      const one = clash.length === 1;
      dialog({
        title: one ? `${clash[0]} is already there` : `${clash.length} items are already there`,
        body: [h('p', { class: 'hint', text: `${to.side === 'local' ? 'On this computer' : 'On ' + server.name}, in ${dstDir}` }),
          h('div', { class: 'fx-dlist' }, clash.slice(0, 6).map((n) => h('div', { class: 'fx-di' }, icon('file', 'fi'), h('span', { class: 'n', text: n }))), clash.length > 6 ? h('div', { class: 'hint', text: `and ${clash.length - 6} more` }) : null),
          h('p', { class: 'hint', text: 'Replace writes over files (folders are merged). Keep both names the new copy "name (2)". Skip leaves them as they are and sends the rest. Settings › Files & transfers can answer this for you.' })],
        actions: [{ text: 'Cancel' }, { text: 'Skip', fn: () => { picked = 'skip'; } }, { text: 'Keep both', fn: () => { picked = 'keep'; } }, { text: 'Replace', cls: 'primary', fn: () => { picked = 'replace'; } }],
        onClose: () => resolve(picked),
      });
    });
  }

  const xname = (s) => {
    const n = s.spec.names || [];
    return n.length === 1 ? n[0] : `${n[0]} and ${n.length - 1} more`;
  };
  const eta = (s) => (s.rate > 0 && s.total > s.bytes ? RC.dur((s.total - s.bytes) / s.rate) + ' left' : '');
  const pctOf = (s) => (s.total > 0 ? Math.min(100, Math.floor((s.bytes / s.total) * 100)) : 0);
  function xferLine(s, big) {
    const pct = pctOf(s);
    const off = s.state === 'offline';
    const st = off ? 'Link dropped' : s.state === 'paused' ? 'Paused' : s.state === 'waiting' ? 'Waiting' : s.phase === 'checking' ? 'Checking SHA-256' : s.phase === 'planning' ? 'Counting' : s.phase === 'finishing' ? 'Finishing' : '';
    const sub = off ? offlineText(s) : s.state === 'waiting' ? (s.total ? RC.bytes(s.total) : '') : `${RC.bytes(s.bytes)} of ${RC.bytes(s.total)}${s.filesTotal > 1 ? ` · ${s.files}/${s.filesTotal} files` : ''}${s.state === 'running' ? ' · ' + eta(s) : ''}`;
    const acts = h('span', { class: 'acts' },
      s.state === 'paused' ? h('button', { type: 'button', class: 'iconbtn sm', title: 'Resume transfer', onclick: () => api().ResumeTransfer(s.id) }, icon('play'))
        : h('button', { type: 'button', class: 'iconbtn sm', title: 'Pause transfer', onclick: () => api().PauseTransfer(s.id) }, icon('pause')),
      off ? h('button', { type: 'button', class: 'iconbtn sm', title: 'Try now', onclick: () => api().RetryTransfers(s.spec.serverId) }, icon('refresh')) : null,
      h('button', { type: 'button', class: 'iconbtn sm', title: 'Cancel transfer', onclick: () => api().CancelTransfer(s.id) }, icon('x')));
    return h('div', { class: 'fx-x ' + s.state },
      h('span', { class: 'xi' }, icon(off ? 'plug' : s.state === 'paused' ? 'pause' : s.state === 'waiting' ? 'clock' : s.spec.up ? 'upload' : 'download')),
      h('div', { class: 'xm' },
        h('div', { class: 'x1' }, h('b', { text: xname(s) }), h('small', { text: (s.spec.up ? ' to ' : ' from ') + s.spec.serverName }), h('span', { class: 'grow' }),
          st ? h('span', { class: 'xs', text: st }) : h('span', { class: 'xs' }, h('b', { text: pct + '%' }), s.rate ? ' · ' + RC.rate(s.rate) : ''), big ? acts : null),
        s.state === 'waiting' ? null : h('div', { class: 'bar' }, h('i', { style: `width:${pct}%` })),
        h('div', { class: 'x2' }, h('span', { class: 'xsub', text: sub }), s.tar ? h('span', { class: 'badge mute', text: 'one tar stream' }) : null, s.current && big ? h('span', { class: 'cur mono', text: s.current }) : null)),
      big ? null : acts);
  }
  // an offline transfer: what it waits for and when it tries next
  function offlineText(s) {
    const left = s.nextTry ? Math.max(0, Math.ceil((s.nextTry - Date.now()) / 1000)) : 0;
    const parts = [s.needs ? `Needs you: ${s.needs}` : '', s.nextTry ? (left ? `next try in ${left} s` : 'trying…') : '',
      `waiting for ${s.spec.serverName}`, `${RC.bytes(s.bytes)} of ${RC.bytes(s.total)}`].filter(Boolean);
    const t = parts.join(' · ');
    return t.charAt(0).toUpperCase() + t.slice(1);
  }
  // offline rows count down every second
  setInterval(() => { if (visible() && [...xfers.values()].some((s) => s.state === 'offline')) drawQueue(); }, 1000);
  function drawQueue() {
    const box = $('fxTq');
    if (!box) return;
    const all = [...xfers.values()];
    const n = (st) => all.filter((s) => s.state === st).length;
    const parts = [n('running') && `${n('running')} running`, n('paused') && `${n('paused')} paused`, n('waiting') && `${n('waiting')} waiting`, n('offline') && `${n('offline')} waiting for the link`].filter(Boolean);
    put(box, h('div', { class: 'th' }, icon('swap'), h('span', { text: 'Transfers' }), h('small', { text: parts.join(' · ') || 'none running' }),
      h('button', { type: 'button', class: 'link', style: 'margin-left:auto', onclick: () => { view = 'queue'; showView(); } }, 'Queue & history ', icon('arrowright'))),
    all.length ? h('div', { class: 'fx-xs' }, all.slice(0, 3).map((s) => xferLine(s, false)), all.length > 3 ? h('div', { class: 'hint', text: `and ${all.length - 3} more` }) : null)
      : h('p', { class: 'hint fx-empty', text: server ? 'Drag files between the two sides, or select some and press Ctrl+Enter.' : 'Open a server on the right to send files to it.' }));
    if (view === 'queue') drawNow();
    drawPlaces();
    statusItem();
  }
  // the status bar shows the running transfer
  function statusItem() {
    const el = $('stXfer');
    if (!el) return;
    const rail = $('railFiles');
    rail.hidden = !xfers.size;
    rail.textContent = String(xfers.size);
    if (!el.onclick) el.onclick = () => { RC.shell.go('files'); F.queue(); };
    const run = [...xfers.values()].filter((s) => s.state === 'running');
    el.hidden = !xfers.size;
    if (!xfers.size) return;
    const s = run[0];
    put(el, icon(s && !s.spec.up ? 'download' : 'upload'), s ? h('b', { text: xname(s) }) : null, s ? h('small', { text: (s.spec.up ? '→ ' : '← ') + s.spec.serverName }) : null,
      s ? h('span', { class: 'bar' }, h('i', { style: `width:${pctOf(s)}%` })) : null,
      h('span', { text: s ? `${pctOf(s)}%${s.rate ? ' · ' + RC.rate(s.rate) : ''}` : [...xfers.values()].every((x) => x.state === 'paused') ? `${RC.plural(xfers.size, 'transfer')} paused`
        : [...xfers.values()].some((x) => x.state === 'offline') ? 'Link dropped: waiting to go on' : `${RC.plural(xfers.size, 'transfer')} waiting` }));
  }
  F.count = () => [...xfers.values()].length;

  // ---------------------------------------------------------------- queue & history view
  function drawQueueView() {
    const box = $('fxQueue');
    if (box.firstChild) return;
    const q = h('input', { class: 'inp sm', placeholder: 'Find a file or server', spellcheck: 'false', 'aria-label': 'Find in the history', style: 'width:220px' });
    let t = 0;
    q.addEventListener('input', () => { clearTimeout(t); t = setTimeout(() => { histQuery = q.value.trim(); drawHistory(); }, 200); });
    const days = prefs().xferHistoryDays || 90;
    box.append(h('div', { class: 'fx-qh' }, h('button', { type: 'button', class: 'btn ghost sm', onclick: () => { view = 'browse'; showView(); } }, icon('arrowleft'), 'Back to files'),
      h('h1', { text: 'Queue & history' })),
    h('div', { class: 'card' }, h('div', { class: 'cardh' }, icon('swap'), h('span', { text: 'Now' })), h('div', { class: 'fx-now', id: 'fxNow' })),
    h('div', { class: 'card' }, h('div', { class: 'cardh' }, icon('history'), h('span', { text: 'History' }),
      h('span', { class: 'end' }, q, RC.seg([['', 'All'], ['done', 'Done'], ['failed', 'Failed']], histResult, (v) => { histResult = v; drawHistory(); }),
        h('span', { class: 'hint', text: days < 0 ? 'Kept until you clear it' : `Kept ${days} days` }),
        h('button', { type: 'button', class: 'btn sm', title: 'Empty the list', onclick: clearHistory }, icon('trash'), 'Clear history'))),
    h('div', { class: 'fx-hist', id: 'fxHist' })));
  }
  function drawNow() {
    const box = $('fxNow');
    if (!box) return;
    const all = [...xfers.values()];
    put(box, ...(all.length ? all.map((s) => xferLine(s, true)) : [h('p', { class: 'none', text: 'Nothing is being sent now.' })]));
  }
  let histSeq = 0;
  async function drawHistory() {
    drawQueueView();
    drawNow();
    const box = $('fxHist');
    const my = ++histSeq;
    let rows;
    try { rows = (await api().TransferHistory(histQuery, histResult, 300)) || []; } catch (e) { put(box, h('p', { class: 'none', text: String(e) })); return; }
    if (my !== histSeq) return;
    if (!rows.length) { put(box, h('p', { class: 'none', text: histQuery || histResult ? 'Nothing matches.' : 'No transfers yet.' })); return; }
    const res = { done: ['ok', 'Done'], failed: ['err', 'Failed'], cancelled: ['mute', 'Cancelled'] };
    put(box, h('table', { class: 'tbl' }, h('thead', {}, h('tr', {}, ['When', 'File', 'Server', 'Size', 'Took', 'Result', ''].map((x, i) => h('th', { class: i === 3 || i === 4 ? 'num' : null, text: x })))),
      h('tbody', {}, rows.map((r) => {
        if (r.unreadable) return h('tr', {}, h('td', { text: RC.when(r.ended) }), h('td', { colspan: '6', class: 'dim', text: 'This row can\'t be read: it was changed outside SRT Studio.' }));
        const [cls, label] = res[r.result] || ['mute', r.result];
        const name = (r.names || []).length === 1 ? r.names[0] : `${(r.names || [])[0] || '?'} and ${(r.names || []).length - 1} more`;
        return h('tr', {},
          h('td', { class: 'dim', text: RC.when(r.ended) }),
          h('td', { title: `${r.srcDir} → ${r.dstDir}` }, h('span', { class: 'fx-hn' }, icon(r.up ? 'upload' : 'download'), h('span', { text: name }), r.files > 1 ? h('small', { text: ` · ${r.files} files` }) : null)),
          h('td', { text: r.serverName }), h('td', { class: 'num', text: RC.bytes(r.bytes) }), h('td', { class: 'num dim', text: r.started ? RC.dur((r.ended - r.started) / 1000) : '' }),
          h('td', { class: 'fx-hr' }, h('span', { class: 'badge ' + cls, text: label }), h('small', { text: r.msg, title: r.msg })),
          h('td', {}, r.result !== 'done' ? h('button', { type: 'button', class: 'btn sm', title: 'Send it again', onclick: (e) => busy(e.currentTarget, () => retry(r)) }, icon('refresh'), 'Retry') : null));
      }))));
  }
  async function retry(r) {
    if (!server || server.serverId !== r.serverId) {
      const s = RC.servers.byId(r.serverId);
      if (!s) { toast('That server isn\'t saved any more.', 'err'); return; }
      toast(`Opening ${s.name} first…`, 'info');
      view = 'browse'; showView();
      await connect(s);
      if (!server) return;
      view = 'queue'; showView();
    }
    try { await api().RetryTransfer(r.id); toast('Queued again.'); } catch (e) { toast(String(e), 'err'); }
  }
  function clearHistory() {
    dialog({ title: 'Clear the transfer history?', body: [h('p', { text: 'Every finished transfer is removed from the list. Files themselves aren\'t touched.' })],
      actions: [{ text: 'Cancel' }, { text: 'Clear history', cls: 'danger', fn: async () => { try { await api().ClearTransferHistory(); } catch (e) { toast(String(e), 'err'); } drawHistory(); } }] });
  }

  // ---------------------------------------------------------------- the cards: disk, memory, network
  function startStats() {
    stopStats();
    if (!visible() || view !== 'browse') return;
    const tick = async () => {
      if (!visible() || view !== 'browse') return;
      try { stats = await api().Stats(P.local.path || '', server ? P.remote.path || '' : ''); } catch (_) { stats = null; }
      const run = [...xfers.values()].filter((s) => s.state === 'running');
      rateHist.push([run.filter((s) => s.spec.up).reduce((a, s) => a + (s.rate || 0), 0), run.filter((s) => !s.spec.up).reduce((a, s) => a + (s.rate || 0), 0)]);
      while (rateHist.length > 40) rateHist.shift();
      drawCards();
      statTimer = setTimeout(tick, 3000);
    };
    tick();
  }
  function stopStats() { clearTimeout(statTimer); statTimer = 0; }
  function drawCards() {
    const s = stats || {};
    const line = (ic, name, path, used, total, value) => {
      const pc = total > 0 ? Math.round((used / total) * 100) : 0;
      return h('div', { class: 'fx-cl' }, h('div', { class: 'tline' }, h('span', {}, icon(ic, 'ic-sm'), ' ', h('span', { text: name }), path ? h('small', { class: 'mono', text: ' ' + path }) : null), h('span'), h('b', { text: value })),
        h('div', { class: 'bar' + (pc > 90 ? ' full' : pc > 75 ? ' hot' : '') }, h('i', { style: `width:${pc}%` })));
    };
    const sel = P[activeSide].entries.filter((e) => P[activeSide].sel.has(e.name) && !e.dir).reduce((a, e) => a + e.size, 0);
    const dstFree = activeSide === 'local' ? s.remoteFree : s.localFree;
    put($('fxDisk'), h('div', { class: 'th' }, icon('hdd'), h('span', { text: 'Disk space' }), h('small', { style: 'margin-left:auto', text: 'free' })),
      server ? line('server', server.name, P.remote.path, s.remoteTotal - s.remoteFree, s.remoteTotal, s.remoteFree >= 0 ? RC.bytes(s.remoteFree) : '?') : null,
      line('laptop', 'This computer', '', s.localTotal - s.localFree, s.localTotal, s.localFree >= 0 ? RC.bytes(s.localFree) : '?'),
      sel && server && dstFree >= 0 ? h('div', { class: 'tsub ' + (sel <= dstFree ? 'ok-t' : 'err-t') }, `${RC.bytes(sel)} selected · ${sel <= dstFree ? 'fits on' : 'doesn\'t fit on'} ${activeSide === 'local' ? server.name : 'this computer'}`) : null);
    put($('fxMem'), h('div', { class: 'th' }, icon('memory'), h('span', { text: 'Memory (RAM)' }), h('small', { style: 'margin-left:auto', text: 'in use' })),
      server && s.remoteMemTotal > 0 ? line('server', server.name, '', s.remoteMem, s.remoteMemTotal, `${RC.bytes(s.remoteMem, 0)} / ${RC.bytes(s.remoteMemTotal, 0)}`) : null,
      s.localMemTotal > 0 ? line('laptop', 'This computer', '', s.localMem, s.localMemTotal, `${RC.bytes(s.localMem, 0)} / ${RC.bytes(s.localMemTotal, 0)}`) : null,
      h('div', { class: 'tsub', text: (s.localSwap > 0 || s.remoteSwap > 0) ? `Swap in use: ${server && s.remoteSwap > 0 ? `${server.name} ${RC.bytes(s.remoteSwap)}` : ''}${s.localSwap > 0 ? `${server && s.remoteSwap > 0 ? ', ' : ''}this computer ${RC.bytes(s.localSwap)}` : ''}` : 'No swap in use' + (server ? ' on either side' : '') }));
    const last = rateHist[rateHist.length - 1] || [0, 0];
    // the rate on a line of its own: a narrow card keeps it whole
    const netSub = server ? `${server.route && server.route !== 'direct' ? 'To ' + server.name + ' through ' + server.route : 'To ' + server.name + ', same network'}${s.rttMs > 0 ? ` · ${Math.round(s.rttMs)} ms` : ''}` : 'Open a server to see its round trip.';
    put($('fxNet'), h('div', { class: 'th' }, icon('activity'), h('span', { text: 'Network' })),
      h('div', { class: 'big fx-rate', text: (last[0] >= last[1] ? '↑ ' : '↓ ') + RC.rate(Math.max(last[0], last[1])) }),
      RC.dock.spark(rateHist.map((x) => x[0]), 0, rateHist.map((x) => x[1])),
      h('div', { class: 'tsub', text: netSub }),
      h('div', { class: 'tsub fx-leg' }, h('span', { class: 'u' }, '— up'), h('span', { class: 'd' }, '- - down')));
  }

  // ---------------------------------------------------------------- events from Go
  F.wire = () => {
    RC.on('edit:update', (v) => {
      if (v.state === 'done') edits.delete(v.id); else {
        const was = edits.get(v.id);
        edits.set(v.id, v);
        if (v.state === 'conflict' && RC.state.unlocked) conflict(v);
        if (v.state === 'saved' && was && was.state === 'saving' && RC.state.unlocked) toast(`${v.name}: saved on ${v.server}.`, 'ok', 3000);
        if (v.state === 'failed' && was && was.state !== 'failed' && RC.state.unlocked) toast(`${v.name}: ${v.msg}`, 'err', 8000);
      }
      if (built) drawPlaces();
    });
    RC.on('xfer:update', (s) => {
      if (['done', 'failed', 'cancelled'].includes(s.state)) xfers.delete(s.id); else xfers.set(s.id, s);
      if (!built) { statusItem(); return; }
      drawQueue();
      // the row of the item being written shows its percentage
      const dst = P[s.spec.up ? 'remote' : 'local'];
      if (dst.path === s.spec.dstDir && dst.el) {
        for (const n of s.spec.names) {
          const r = dst.el.body.querySelector(`.fx-row[data-name="${CSS.escape(n)}"] .fx-rp`);
          if (r) { const pct = pctOf(s) + '%'; r.firstChild.textContent = pct; r.lastChild.firstChild.style.width = pct; }
        }
      }
    });
    RC.on('xfer:end', (s) => {
      xfers.delete(s.id);
      if (built) {
        drawQueue();
        const dst = P[s.spec.up ? 'remote' : 'local'];
        if (dst.path === s.spec.dstDir && (dst.side === 'local' || server)) load(dst);
        if (view === 'queue') drawHistory();
      } else statusItem();
      if (!RC.state.unlocked) return;
      const name = xname(s);
      if (s.state === 'done') toast(`${name}: ${s.spec.up ? 'sent to' : 'brought from'} ${s.spec.serverName}. ${s.msg || ''}`.trim(), 'ok', 5000);
      else if (s.state === 'failed') toast(`${name}: ${s.msg || 'failed.'}`, 'err', 12000);
    });
    // files from the desktop, dropped on the server's side
    if (RC.rt().OnFileDrop) {
      RC.rt().OnFileDrop((x, y, paths) => {
        if (!visible() || !server || !paths || !paths.length) return;
        const el = document.elementFromPoint(x, y);
        const pane = el && el.closest && el.closest('.fx-pane');
        if (!pane || pane.dataset.side !== 'remote') return;
        const row = el.closest('.fx-row');
        const into = row && row.dataset.dir === '1' ? join(P.remote, P.remote.path, row.dataset.name) : P.remote.path;
        const byDir = new Map();
        for (const p of paths) {
          const i = p.lastIndexOf('/');
          if (i <= 0) continue;
          const d = p.slice(0, i), n = p.slice(i + 1);
          if (!byDir.has(d)) byDir.set(d, []);
          byDir.get(d).push(n);
        }
        (async () => { for (const [d, ns] of byDir) await send(P.local, d, ns, into); })();
      }, true);
    }
  };
  // go(side, dir): show a folder; paths(): where both sides are
  F.go = (side, dir) => { build(); view = 'browse'; showView(); return load(P[side], dir); };
  F.paths = () => ({ local: P.local.path, remote: P.remote.path, server: server ? server.name : '', view, queued: xfers.size, active: activeSide, sel: { local: [...P.local.sel], remote: [...P.remote.sel] } });
  F.queue = () => { build(); view = 'queue'; showView(); };
  F.keys = (e) => {
    if (view !== 'browse') return false;
    const k = e.key.toLowerCase();
    if (e.ctrlKey && !e.altKey && k === 'f') { const f = document.querySelector('.fx-filter'); if (f) f.focus(); return true; }
    if (e.ctrlKey && !e.altKey && !e.shiftKey && k === 'e' && activeSide === 'remote') { editSel(); return true; }
    if (e.key === 'Tab' && e.ctrlKey) { setActive(activeSide === 'local' ? 'remote' : 'local'); P[activeSide].el.body.focus(); return true; }
    return false;
  };
})();
