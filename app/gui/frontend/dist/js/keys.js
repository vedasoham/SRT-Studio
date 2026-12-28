'use strict';
// Keys & passwords (section 5.10): every connection's VPN and SSH login with its last test; showing a
// saved password needs the PIN and hides after 30 s; SSH keys in the vault; known host keys.
(() => {
  const { $, api, rt, h, icon, toast, dialog, menu, busy, field, digitBoxes } = RC;
  const K = RC.keys = {};
  let view = null;      // Logins()
  let keys = null;      // SSHKeys()
  let hostkeys = null;  // HostKeys()
  let filter = 'all';   // all, ok, fail, none
  const shownSecrets = new Map(); // "id:which" -> {secret, until}
  const testing = new Map();      // server id -> step text while its test runs
  let testAll = null;             // {n, of, stop}
  let tick = 0;

  const page = () => $('pg-keys');
  const isShown = () => RC.state.unlocked && !page().hidden;

  function whenText(ms) {
    if (!ms) return '';
    const d = new Date(ms);
    const now = new Date();
    const hm = d.toTimeString().slice(0, 5);
    const day0 = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
    if (ms >= day0) return 'today ' + hm;
    if (ms >= day0 - 86400000) return 'yesterday ' + hm;
    return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' }) + ', ' + hm;
  }
  K.whenText = whenText;

  // a login's last test as a small mark: Works · Failed · Not tested
  function mark(m, blockedWhy) {
    if (m && m.r === 'ok') return h('span', { class: 'mark ok' }, icon('check'), 'Works', h('small', { text: ' · ' + whenText(m.at) }));
    if (m && m.r === 'fail') return h('span', {}, h('span', { class: 'mark fail' }, icon('x'), 'Failed', h('small', { text: ' · ' + whenText(m.at) })),
      m.why ? h('span', { class: 'why', text: m.why }) : null);
    const why = m && m.r === 'blocked' ? m.why || blockedWhy : '';
    return h('span', {}, h('span', { class: 'mark none' }, icon('minus'), 'Not tested'), why ? h('span', { class: 'why dim', text: 'Blocked: ' + why }) : null);
  }
  K.mark = mark;
  const markOf = (m) => (m && m.r === 'ok' ? 'ok' : m && m.r === 'fail' ? 'fail' : 'none');

  K.load = async () => {
    try {
      [view, keys, hostkeys] = await Promise.all([api().Logins(), api().SSHKeys(), api().HostKeys()]);
    } catch (e) { toast(String(e), 'err'); return; }
    K.badge();
    if (isShown()) K.render();
  };
  K.shown = () => { K.load(); clearInterval(tick); tick = setInterval(ticks, 1000); };
  K.hidden = () => { clearInterval(tick); shownSecrets.clear(); };
  K.locked = () => { shownSecrets.clear(); if (testAll) testAll.stop = true; };

  // the rail's badge: failed logins and changed host keys
  K.badge = () => {
    if (!view || !hostkeys) return;
    const n = view.failed + hostkeys.rows.filter((r) => r.changed).length;
    const b = $('railKeys');
    b.hidden = n === 0;
    b.textContent = String(n);
  };
  let reloadT = 0;
  K.changed = () => { clearTimeout(reloadT); reloadT = setTimeout(() => { if (RC.state.unlocked) K.load(); }, 400); };

  function ticks() {
    const now = Date.now();
    let gone = false;
    for (const [k, v] of shownSecrets) if (v.until <= now) { shownSecrets.delete(k); gone = true; }
    if (gone) drawTable();
    for (const el of page().querySelectorAll('[data-until]')) {
      el.textContent = `${Math.max(0, Math.ceil((Number(el.dataset.until) - now) / 1000))} s`;
    }
  }

  // ---------------------------------------------------------------- the page
  K.render = () => {
    if (!view) { K.load(); return; }
    const root = page();
    let pg = root.querySelector('.pg4');
    if (!pg) {
      pg = h('div', { class: 'pg4' });
      root.replaceChildren(pg);
    }
    const allBtn = testAll
      ? h('button', { type: 'button', class: 'btn', title: 'Stop testing', onclick: () => { testAll.stop = true; } }, h('span', { class: 'spin' }), `Testing ${testAll.n} of ${testAll.of}…`)
      : h('button', { type: 'button', class: 'btn soft', id: 'keysTestAll', title: 'Test every login', disabled: !view.all, onclick: runAll }, icon('refresh'), 'Test all');
    pg.replaceChildren(
      h('div', { class: 'pg4-h' },
        h('div', {}, h('h1', { text: 'Keys & passwords' }),
          h('p', { text: 'Every connection keeps its own VPN and SSH login, sealed in the vault. The last test shows which logins work and which don\'t.' })),
        h('div', { class: 'end' }, view.lastAll ? h('small', { text: 'Last full test ' + whenText(view.lastAll) }) : null, allBtn)),
      h('div', { class: 'kgrid' },
        h('section', { class: 'card', 'aria-label': 'Logins per connection' },
          h('div', { class: 'cardh' }, icon('key'), h('span', { text: 'Logins per connection' }), h('span', { class: 'chips', id: 'kChips' })),
          h('div', { id: 'kTable' })),
        h('div', { class: 'kside' }, keysCard(), hostKeysCard(), howCard())));
    drawChips();
    drawTable();
  };

  function drawChips() {
    const box = $('kChips');
    if (!box) return;
    const c = [['all', 'All', view.all, 'var(--accent)'], ['ok', 'Works', view.works, 'var(--ok)'], ['fail', 'Failed', view.failed, 'var(--err)'], ['none', 'Not tested', view.notTested, 'var(--faint)']];
    box.replaceChildren(...c.map(([k, label, n, col]) => h('button', { type: 'button', class: 'chip' + (filter === k ? ' on' : ''), style: `--c:${col}`,
      title: k === 'all' ? 'Show every login' : 'Show only these', onclick: () => { filter = k; drawChips(); drawTable(); } }, k !== 'all' ? h('span', { class: 'd' }) : null, label, h('small', { text: String(n) }))));
  }

  function drawTable() {
    const box = $('kTable');
    if (!box) return;
    if (!view.groups.length) {
      box.replaceChildren(h('div', { class: 'vempty' }, h('p', { text: 'No servers yet: their logins show here once you add one.' }),
        h('button', { type: 'button', class: 'btn primary', onclick: () => RC.addserver.open() }, icon('plus'), 'Add server')));
      return;
    }
    const tb = h('tbody');
    for (const g of view.groups) {
      const rows = [];
      for (const r of g.rows) {
        const logins = [];
        if (r.vpn) logins.push(['vpn', r]);
        logins.push(['ssh', r]);
        const keep = logins.filter(([w]) => filter === 'all' || markOf(w === 'vpn' ? r.vpnMark : r.sshMark) === filter);
        keep.forEach(([w], i) => rows.push(loginRow(r, w, i === 0 ? keep.length : 0)));
      }
      if (!rows.length) continue;
      const col = g.vpn ? `var(--c-${RC.kindClass(g.kind)})` : 'var(--c-lab)';
      tb.append(h('tr', { class: 'grp', style: `--c:${col}` }, h('td', { colspan: '6' },
        h('span', { class: 'badge ' + (g.vpn ? RC.kindClass(g.kind) : 'lab') }, icon(g.vpn ? 'shield' : 'server'), g.vpn ? g.name : 'Lab network'),
        h('small', { text: g.vpn ? `${RC.kindLabel(g.kind)}${g.file ? ' · ' + g.file : ''}${g.rows.length > 1 ? ` · ${g.rows.length} servers, each with its own VPN login` : ''}` : 'same network, no VPN' }))));
      tb.append(...rows);
    }
    if (!tb.children.length) {
      box.replaceChildren(h('p', { class: 'vempty', text: 'No login matches this filter.' }));
      return;
    }
    box.replaceChildren(h('table', { class: 'ktbl' },
      h('thead', {}, h('tr', {}, ...['Server', 'Login', 'ID', 'Secret', 'Last test', ''].map((t) => h('th', { text: t })))), tb));
  }

  function loginRow(r, which, span) {
    const tr = h('tr', { dataset: { server: r.id, login: which } });
    if (span) {
      tr.append(h('td', { class: 'srv', rowspan: String(span) }, h('b', { text: r.name }), h('small', { text: r.addr })));
    }
    const vpnRow = which === 'vpn';
    const icn = vpnRow ? 'shield' : r.auth === 'key' ? 'key' : r.auth === 'prompts' ? 'question' : 'lock';
    const label = vpnRow ? 'VPN login' : r.auth === 'key' ? 'SSH key' : r.auth === 'prompts' ? 'SSH, asked each time' : 'SSH password';
    const sub = vpnRow ? 'own VPN ID and password' : r.auth === 'key' ? (r.keyType || 'key') : r.auth === 'prompts' ? 'password and codes asked' : '';
    tr.append(h('td', {}, h('span', { class: 'lg' }, h('span', { class: 'li' }, icon(icn)), h('span', {}, label, sub ? h('small', { text: sub }) : null))));
    tr.append(h('td', { class: 'mono', text: vpnRow ? r.vpnUser || '—' : r.user }));
    // the secret
    const which2 = vpnRow ? 'vpnPass' : r.auth === 'key' ? 'passphrase' : 'password';
    const saved = vpnRow ? r.vpnSecret : !!r.sshSecret;
    const key = `${r.id}:${which2}`;
    const sec = h('td');
    if (!vpnRow && r.auth === 'key' && !shownSecrets.has(key)) {
      sec.append(h('span', { class: 'sec' }, h('span', { class: 'chipk', text: r.key || 'key' }), r.sshSecret ? h('small', { class: 'hint', text: '+ passphrase' }) : null));
    } else if (!saved) {
      sec.append(h('span', { class: 'hint', text: 'nothing saved' }));
    } else if (shownSecrets.has(key)) {
      const s = shownSecrets.get(key);
      sec.append(h('span', { class: 'sec' }, h('span', { class: 'shown', text: s.secret }), h('span', { class: 'left', dataset: { until: String(s.until) }, text: '30 s' })));
    } else {
      sec.append(h('span', { class: 'sec' }, h('span', { class: 'dots', text: '••••••••••' })));
    }
    tr.append(sec);
    const m = vpnRow ? r.vpnMark : r.sshMark;
    const run = testing.get(r.id);
    tr.append(h('td', {}, run ? h('span', { class: 'mark none' }, h('span', { class: 'spin' }), h('small', { text: run })) : mark(m)));
    // actions
    const acts = h('td', { class: 'acts' });
    acts.append(h('button', { type: 'button', class: 'btn sm', title: 'Try this login', disabled: !!run || !!testAll, onclick: () => testOne(r) }, 'Test'));
    // the show / copy / hide buttons keep one width, so Test lines up on every row
    const rev = h('span', { class: 'rev' });
    acts.append(rev);
    if (saved && (vpnRow || r.auth !== 'prompts')) {
      if (shownSecrets.has(key)) {
        rev.append(h('button', { type: 'button', class: 'iconbtn sm', title: 'Copy for 30 s', onclick: () => copySecret(r, which2) }, icon('copy')),
          h('button', { type: 'button', class: 'iconbtn sm', title: 'Hide now', onclick: () => { shownSecrets.delete(key); drawTable(); } }, icon('eyeoff')));
      } else {
        rev.append(h('button', { type: 'button', class: 'iconbtn sm', title: 'Show with PIN', onclick: () => reveal(r, which2) }, icon('eye')));
      }
    }
    acts.append(h('button', { type: 'button', class: 'iconbtn sm', title: 'Edit login', onclick: () => RC.addserver.open(r.id, { field: vpnRow ? 'vpnUser' : 'user' }) }, icon('edit')));
    tr.append(acts);
    return tr;
  }

  // ---------------------------------------------------------------- tests
  async function testOne(r, all) {
    const id = RC.sessions.newId();
    testing.set(r.id, 'starting…');
    drawTable();
    RC.sessions.owner(id, { name: () => r.name, show: () => { if (page().hidden) RC.shell.go('keys'); },
      step: (step, status, detail) => { if (status === 'start') { testing.set(r.id, `${step}: ${detail || ''}`); drawTable(); } } });
    let res;
    try { res = await api().TestLogin(id, r.id, !!all); } catch (e) { res = { ok: false, msg: String(e) }; }
    RC.sessions.unowner(id);
    testing.delete(r.id);
    if (!all) {
      if (res.ok) toast(`${r.name}: every login works.`);
      else toast(`${r.name}: ${res.step ? res.step + ': ' : ''}${res.msg}`, 'err', 8000);
    }
    return res;
  }
  async function runAll() {
    const list = view.groups.flatMap((g) => g.rows);
    if (!list.length) return;
    testAll = { n: 0, of: list.length, stop: false, failed: 0 };
    K.render();
    for (const r of list) {
      if (testAll.stop || !RC.state.unlocked) break;
      testAll.n++;
      K.render();
      const res = await testOne(r, true);
      if (!res.ok) testAll.failed++;
      try { view = await api().Logins(); } catch (_) { /* keep the old one */ }
      if (isShown()) K.render();
    }
    const t = testAll;
    testAll = null;
    await K.load();
    if (!t.stop) toast(t.failed ? `${RC.plural(t.failed, 'server')} with a login that fails.` : 'Every login works.', t.failed ? 'err' : 'ok');
  }

  // ---------------------------------------------------------------- the PIN, then 30 seconds
  // askPIN({title, sub, notes, ok}, async (pin) => {msg, signOut} | null): wrong PINs stay in the dialog
  K.askPIN = (o, fn) => {
    const digits = digitBoxes({ secret: true, label: 'Your PIN, 6 digits' });
    const msg = h('p', { class: 'err-msg', role: 'alert', hidden: true });
    const notes = h('ul', { class: 'pinnotes' }, ...(o.notes || []).map(([ic, t]) => h('li', {}, icon(ic), t)));
    let okA;
    const submit = async () => {
      const pin = digits.value();
      if (pin.length !== 6) { msg.textContent = 'Use 6 digits.'; msg.hidden = false; digits.bad(); return false; }
      const r = await fn(pin);
      if (r && r.signOut) return true;
      if (r && r.msg) { msg.textContent = r.msg; msg.hidden = false; digits.bad(); return false; }
      return true;
    };
    okA = { text: o.ok || 'Continue', cls: 'primary', submit: true, fn: submit };
    const d = dialog({ title: o.title, icon: true, body: [o.sub ? h('p', { class: 'hint', text: o.sub }) : null, h('div', { class: 'pinrow' }, digits.el), msg, notes],
      actions: [{ text: 'Cancel' }, okA] });
    const big = d.root.querySelector('.big-ic');
    if (big) big.append(icon('lock'));
    setTimeout(() => digits.focus());
    return d;
  };

  function reveal(r, which) {
    const what = { password: 'SSH password', vpnPass: 'VPN password', passphrase: 'key passphrase' }[which];
    K.askPIN({ title: 'Enter your PIN to show this password', sub: `${what} · ${r.name}${which === 'vpnPass' && r.vpnUser ? ' · VPN ID ' + r.vpnUser : ''}`, ok: 'Show password',
      notes: [['clock', 'Shown for 30 seconds, then hidden again.'], ['copy', 'Copying clears the clipboard after 30 seconds.'], ['alert', 'After 5 wrong PINs, you must sign in with your password.']] },
    async (pin) => {
      const res = await api().RevealSecret(r.id, which, pin);
      if (res.secret) {
        shownSecrets.set(`${r.id}:${which}`, { secret: res.secret, until: res.until });
        drawTable();
        return null;
      }
      return res;
    });
  }
  async function copySecret(r, which) {
    try { await api().CopySecret(r.id, which); toast('Copied. The clipboard is cleared in 30 seconds.'); } catch (e) { toast(String(e), 'err'); }
  }

  // ---------------------------------------------------------------- SSH keys
  function keysCard() {
    const list = h('div');
    const vk = (keys && keys.vault) || [];
    const fk = (keys && keys.files) || [];
    for (const k of vk) {
      list.append(h('div', { class: 'kk' }, h('span', { class: 'li' }, icon('key')),
        h('div', { class: 'meta' }, h('b', {}, k.name, h('span', { class: 'badge mute', text: 'vault' })),
          h('small', { class: 'mono', text: `${k.type} · ${k.fp}` }),
          h('small', { text: k.usedBy.length ? 'Used by ' + k.usedBy.join(', ') : 'Not used by a server yet' })),
        h('button', { type: 'button', class: 'iconbtn sm', title: 'Copy public key', onclick: async () => {
          try { await api().CopyPublicKey(k.id); toast('Public key copied.'); } catch (e) { toast(String(e), 'err'); }
        } }, icon('copy')),
        h('button', { type: 'button', class: 'iconbtn sm', title: 'More', 'aria-haspopup': 'menu', onclick: (e) => menu(e.currentTarget, null, [
          { text: 'Install on a server…', icon: 'upload', fn: () => installKey(k) },
          { text: 'Remove from the vault', icon: 'trash', fn: () => removeKey(k) },
        ]) }, icon('dots'))));
    }
    for (const k of fk) {
      list.append(h('div', { class: 'kk' }, h('span', { class: 'li' }, icon('file')),
        h('div', { class: 'meta' }, h('b', { text: k.name }), h('small', { class: 'mono', text: `${k.type || 'key'}${k.fp ? ' · ' + k.fp : ''} · file on this computer` }),
          h('small', { text: 'Used by ' + k.usedBy.join(', ') }))));
    }
    if (!vk.length && !fk.length) list.append(h('p', { class: 'hint', style: 'padding:0 14px 12px', text: 'No keys yet. Make one here, then install it on a server to stop typing its password.' }));
    return h('section', { class: 'card', 'aria-label': 'SSH keys' },
      h('div', { class: 'cardh' }, icon('key'), h('span', { text: 'SSH keys' }), h('span', { class: 'end' },
        h('button', { type: 'button', class: 'btn sm ghost', title: 'Import key file', onclick: importKey }, icon('download'), 'Import'),
        h('button', { type: 'button', class: 'btn sm soft', id: 'keysNew', title: 'New ED25519 key', onclick: newKey }, icon('plus'), 'New key'))),
      list);
  }

  function newKey() {
    const inp = h('input', { class: 'inp', value: 'SRT Studio key', maxlength: '64', 'aria-label': 'Key name' });
    dialog({ title: 'Make a new SSH key', body: [h('p', { class: 'hint', text: 'An ED25519 key, kept in the vault. Install it on a server to log in without its password.' }), field('Name', inp)],
      actions: [{ text: 'Cancel' }, { text: 'Make key', cls: 'primary', submit: true, fn: async () => {
        try { const k = await api().NewSSHKey(inp.value); toast(`${k.name} is ready.`); await K.load(); } catch (e) { RC.fieldErr(inp.closest('.dialog'), null, String(e)); toast(String(e), 'err'); return false; }
        return true;
      } }] });
  }

  async function importKey() {
    let path;
    try { path = await api().ChooseFile('key'); } catch (e) { toast(String(e), 'err'); return; }
    if (!path) return;
    const go = async (pass) => {
      const r = await api().ImportSSHKey(path, '', pass || '');
      if (r.passphrase) { askPhrase(); return; }
      if (r.msg) { toast(r.msg, 'err', 8000); return; }
      toast(`${r.key.name} is in the vault now.`);
      await K.load();
    };
    const askPhrase = () => {
      const p = RC.pwInput('passphrase', 'Key passphrase');
      dialog({ title: 'This key has a passphrase', body: [h('p', { class: 'hint', text: 'It is used once, to read the key. From then on the vault protects it.' }), field('Passphrase', p.wrap)],
        actions: [{ text: 'Cancel' }, { text: 'Import', cls: 'primary', submit: true, fn: async () => {
          const r = await api().ImportSSHKey(path, '', p.inp.value);
          p.inp.value = '';
          if (r.msg) { toast(r.msg, 'err'); return false; }
          if (r.passphrase) return false;
          toast(`${r.key.name} is in the vault now.`);
          await K.load();
          return true;
        } }] });
    };
    go('');
  }

  function removeKey(k) {
    dialog({ title: `Remove ${k.name}?`, body: [h('p', { text: k.usedBy.length ? `${k.usedBy.join(', ')} logs in with it. Change that login first.` : 'It leaves the vault. Servers where you installed it still accept it until you remove it there.' })],
      actions: [{ text: 'Cancel' }, k.usedBy.length ? null : { text: 'Remove', cls: 'danger', fn: async () => {
        try { await api().RemoveSSHKey(k.id); toast(`${k.name} removed.`); await K.load(); } catch (e) { toast(String(e), 'err'); }
      } }].filter(Boolean) });
  }

  function installKey(k) {
    const list = (RC.servers.list || []).slice().sort((a, b) => a.name.localeCompare(b.name));
    if (!list.length) { toast('Add a server first.', 'info'); return; }
    const sel = h('select', { class: 'inp', 'aria-label': 'Server' }, list.map((s) => h('option', { value: s.id, text: `${s.name} · ${s.user}@${s.addr}` })));
    const steps = RC.sessions.stepList();
    const id = RC.sessions.newId();
    const d = dialog({ title: `Install ${k.name} on a server`, wide: true,
      body: [h('p', { class: 'hint', text: 'It is added to ~/.ssh/authorized_keys on the server (over its usual login), then SRT Studio logs in with the key alone to prove it works.' }),
        field('Server', sel), steps.el],
      actions: [{ text: 'Close' }, { text: 'Install', cls: 'primary', submit: true, fn: async () => {
        const srv = list.find((s) => s.id === sel.value);
        steps.clear();
        RC.sessions.owner(id, { name: () => srv.name, step: steps.step, show: () => {} });
        let r;
        try { r = await api().InstallKey(id, srv.id, k.id); } catch (e) { r = { ok: false, msg: String(e) }; }
        RC.sessions.unowner(id);
        if (!r.ok) { toast(r.msg, 'err', 8000); return false; }
        d.close('done');
        useKey(srv, k);
        return true;
      } }] });
  }

  function useKey(srv, k) {
    let forget = true;
    const row = view && view.groups.flatMap((g) => g.rows).find((r) => r.id === srv.id);
    const hasPw = row && row.sshSecret === 'password';
    dialog({ title: `Log in to ${srv.name} with ${k.name}?`,
      body: [h('p', { text: `The key works on ${srv.name}. From now on its login can use the key instead of the password.` }),
        hasPw ? h('div', { class: 'srow' }, h('div', { class: 'meta' }, h('b', { text: 'Forget the saved password' }), h('small', { text: 'It leaves the vault. The server may still accept it until its admin turns passwords off.' })),
          h('div', { class: 'end' }, RC.toggle(true, (v) => { forget = v; }, 'Forget the saved password'))) : null],
      actions: [{ text: 'Not now' }, { text: 'Use the key', cls: 'primary', fn: async () => {
        try { await api().UseKey(srv.id, k.id, hasPw && forget); toast(`${srv.name} logs in with ${k.name} now.`); await RC.servers.load(); await K.load(); } catch (e) { toast(String(e), 'err'); }
      } }] });
  }

  // ---------------------------------------------------------------- known host keys
  function hostKeysCard() {
    const rows = (hostkeys && hostkeys.rows) || [];
    const box = h('section', { class: 'card', id: 'kHostKeys', 'aria-label': 'Known host keys' },
      h('div', { class: 'cardh' }, icon('shieldcheck'), h('span', { text: 'Known host keys' }),
        h('span', { class: 'end hint', text: rows.length ? `${hostkeys.match} of ${rows.length} match` : '' })));
    for (const r of rows) {
      if (r.changed) {
        box.append(h('div', { class: 'hkwarn', dataset: { server: r.server } }, h('b', {}, icon('alert'), ` ${r.name} has a new host key since ${whenText(r.changed.at)}`),
          h('span', { text: 'It may have been reinstalled. Check with its admin before you trust it. Until then SRT Studio doesn\'t log in to it.' }),
          h('div', { class: 'row' }, h('button', { type: 'button', class: 'btn sm', title: 'See both keys', onclick: () => compare(r) }, 'Compare fingerprints'))));
      }
    }
    for (const r of rows) {
      if (r.changed) continue;
      const k = r.known[0];
      box.append(h('div', { class: 'hk' }, h('b', { text: r.name }), k ? h('span', { class: 'mono', title: k.fp, text: `${k.type.replace('ssh-', '').toUpperCase()} ${k.fp}` })
        : h('span', { class: 'mono', text: 'not seen yet: asked at the first login' })));
    }
    if (!rows.length) box.append(h('p', { class: 'hint', style: 'padding:0 14px 12px', text: 'Saved servers show here with the host key known_hosts has for them.' }));
    return box;
  }
  K.focus = (section, serverId) => {
    if (section === 'hostkeys') {
      const el = $('kHostKeys');
      if (el) el.scrollIntoView({ block: 'center' });
      const r = hostkeys && hostkeys.rows.find((x) => x.server === serverId && x.changed);
      if (r) compare(r);
    }
  };

  function compare(r) {
    const c = r.changed;
    dialog({ title: `Compare ${r.name}'s host keys`, wide: true,
      body: [h('p', { text: `${r.name} (${r.addr}) showed a different host key on ${whenText(c.at)}. Ask its admin for the fingerprint of its new key, and compare it with the new one below. If they don't match, someone may be listening in between: don't trust it.` }),
        h('div', { class: 'fpcmp' }, h('b', { text: 'Known' }), h('span', { class: 'mono', text: `${c.oldType} ${c.oldFp}` }), h('b', { text: 'Now' }), h('span', { class: 'mono', text: `${c.newType} ${c.newFp}` }))],
      actions: [{ text: 'Not now' }, { text: 'Trust the new key…', cls: 'danger', fn: () => {
        setTimeout(() => K.askPIN({ title: 'Enter your PIN to trust the new key', sub: `${r.name} · ${c.newFp}`, ok: 'Trust new key',
          notes: [['alert', 'The old key leaves known_hosts; the new one is saved.']] },
        async (pin) => {
          const res = await api().TrustHostKey(r.server, pin);
          if (res.msg) return res;
          toast(`${r.name}'s new host key is trusted.`);
          await K.load();
          return null;
        }));
      } }] });
  }

  function howCard() {
    const item = (ic, t, p) => h('div', { class: 'hw' }, icon(ic), h('div', {}, h('b', { text: t }), h('p', { text: p })));
    // closed at first: open it to read how
    return h('details', { class: 'card how-d' },
      h('summary', { class: 'cardh' }, icon('chevright', 'chev'), icon('shield'), h('span', { text: 'How your secrets are stored' })),
      h('div', { class: 'how' },
        item('lock', 'Encrypted: server and VPN passwords', 'Sent when you connect, so encrypted (AES-256-GCM) with a key only your password and PIN unlock, on this computer only.'),
        item('shieldcheck', 'Hashed: your own secrets', 'App password, PIN and security answers: salted Argon2id hashes only. The recovery code isn\'t stored. None can be read back.'),
        item('key', 'Sealed vault', 'If the vault file is edited outside the app, it is refused.')));
  }
})();
