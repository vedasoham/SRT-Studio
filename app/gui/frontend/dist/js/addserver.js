'use strict';
// Add server (and Edit server): four short steps (Address, Route, Login, Test & save) in the Servers page.
// Nothing is saved before the test passes, and Save stays locked if anything changes after it.
(() => {
  const { $, api, h, icon, toast, dialog, field, fieldErr, clearErrs, formMsg, pwInput, seg, toggle, busy } = RC;
  const A = RC.addserver = {};
  const STEPS = [['Address', 'Where the server is'], ['Route', 'A VPN, only if needed'], ['Login', 'SSH user and how to sign in'], ['Test & save', 'Test once, then save']];
  const COLORS = [['', 'Auto: the route\'s colour'], ['lavender', 'Lavender'], ['green', 'Green'], ['orange', 'Orange'], ['blue', 'Blue'], ['pink', 'Pink']];
  let f = null;       // the form (ServerForm)
  let step = 1;
  let vpns = [];
  let testId = '';
  let test = null;    // {steps, running, ok, res, hash}
  let more = false;
  let me = '';
  let orig = '';      // the form as it opened, to ask before leaving with changes
  let wantVPN = false;
  let shown = 0;      // the step on the page, to keep the focus when the same step is drawn again
  let hiddenIP = '';  // the IP for a name, kept while the address is an IP

  const blank = () => ({ id: '', name: '', host: '', port: 0, group: '', color: '', ip: '', vpn: '', askRoute: false, vpnIp: '', vpnUser: '', vpnPass: '', keepVpnPass: false,
    user: '', auth: 'password', password: '', keepPassword: false, keyPath: '', keyId: '', passphrase: '', keepPassphrase: false,
    jump: '', startDir: '', command: '', keepAlive: 0, legacy: false });
  const hash = () => JSON.stringify(f);
  const isOpen = () => !!f;
  A.isOpen = isOpen;

  let vaultKeys = [];  // SSHKeys().vault
  let keyFrom = 'file';
  // open(id, {field}): id to edit a saved server; none to add one. field: show that field (a fix from the logs)
  A.open = async (id, opts) => {
    if (f && !(await A.leave())) return;
    let form = blank();
    if (id) {
      try { form = await api().ServerFormOf(id); } catch (e) { toast(String(e), 'err'); return; }
    }
    f = form;
    step = 1;
    shown = 0;
    hiddenIP = '';
    more = !!(f.startDir || f.command || f.keepAlive || f.legacy);
    test = null;
    wantVPN = !!f.vpn;
    orig = hash();
    testId = RC.sessions.newId();
    try { vpns = (await api().VPNProfiles()) || []; } catch (_) { vpns = []; }
    try { me = await api().ThisComputer(); } catch (_) { me = ''; }
    try { vaultKeys = ((await api().SSHKeys()) || {}).vault || []; } catch (_) { vaultKeys = []; }
    keyFrom = f.keyId || (!f.keyPath && vaultKeys.length) ? 'vault' : 'file';
    RC.shell.go('servers');
    render();
    if (opts && opts.field) show(opts.field);
  };
  // show(field): open its step and put the cursor in it
  function show(name) {
    const n = FIELD_STEP[name] || 1;
    if (n === 3 && MORE.includes(name)) more = true;
    go(n, true);
    setTimeout(() => {
      const el = document.querySelector(`#pg-servers [data-f="${CSS.escape(name)}"]`) || document.querySelector(`#pg-servers [name="${CSS.escape(name)}"]`);
      if (!el) return;
      el.scrollIntoView({ block: 'center' });
      const i = el.matches('input, select, textarea, button') ? el : el.querySelector('input, select, textarea, button');
      if (i) i.focus();
      el.classList.add('hl');
      setTimeout(() => el.classList.remove('hl'), 2400);
    });
  }
  // leave(): close the wizard (asking first if something was typed). Resolves true when it's closed.
  A.leave = () => new Promise((resolve) => {
    if (!f) { resolve(true); return; }
    const close = () => { A.drop(); RC.servers.render(); resolve(true); };
    if (hash() === orig) { close(); return; }
    dialog({ title: f.id ? 'Leave without saving?' : 'Leave without adding the server?', body: [h('p', { text: 'What you typed here is forgotten.' })],
      actions: [{ text: 'Stay', fn: () => resolve(false) }, { text: 'Leave', cls: 'danger', fn: close }], onClose: (why) => { if (why !== 'Leave' && why !== 'Stay') resolve(false); } });
  });
  A.render = () => { if (f) render(); };
  A.drop = () => { if (f) { api().CancelTest(testId); RC.sessions.unowner(testId); } f = null; test = null; };

  // ---------------------------------------------------------------- the page
  function render() {
    const pg = $('pg-servers');
    const nav = h('aside', { class: 'side as-nav' }, h('div', { class: 'side-h', text: f.id ? `Edit ${f.name}` : 'Add server' }),
      h('ol', { class: 'as-steps' }, STEPS.map(([name, sub], i) => {
        const n = i + 1;
        const done = n < step;
        return h('li', { class: (n === step ? 'on' : '') + (done ? ' done' : '') },
          h('button', { type: 'button', disabled: n > step && !(test && test.ok), onclick: () => go(n) },
            h('span', { class: 'num' }, done ? icon('check') : String(n)),
            h('span', { class: 'meta' }, h('b', {}, name, n === 2 ? h('span', { class: 'badge mute', text: 'optional' }) : null), h('small', { text: summary(n) || sub }))));
      })),
      h('p', { class: 'hint as-foot', text: f.id ? 'Changes are saved after a passing test. Saved passwords stay unless you type new ones.' : 'Nothing is saved before step 4. You can change all of it later in Servers.' }));
    const main = h('form', { class: 'as-main', novalidate: true, autocomplete: 'off' });
    main.addEventListener('submit', (e) => { e.preventDefault(); next(); });
    main.addEventListener('input', (e) => {
      const fl = e.target.closest && e.target.closest('.field.bad');
      if (fl) { fl.classList.remove('bad'); const m = fl.querySelector('.err-msg'); if (m) { m.hidden = true; m.textContent = ''; } }
      changed();
    });
    const body = h('div', { class: 'as-body' });
    const head = h('div', { class: 'as-h' }, h('div', {}, h('h1', { text: TITLES[step - 1] }), h('p', { class: 'lead', text: LEADS[step - 1] })), h('span', { class: 'badge acc', text: `Step ${step} of 4` }));
    const content = [addr, route, login, finish][step - 1]();
    body.append(h('div', { class: 'as-cols' }, h('div', { class: 'as-col' }, content), h('div', { class: 'as-col side-col' }, routeCard())));
    const foot = h('div', { class: 'as-f' },
      h('button', { type: 'button', class: 'btn ghost', title: 'Leave without saving', onclick: () => A.leave() }, 'Cancel'),
      step < 4 ? h('span', { class: 'hint' }, h('span', { class: 'kbd', text: 'Enter' }), ' next step') : null, h('span', { class: 'grow' }),
      step > 1 ? h('button', { type: 'button', class: 'btn', title: 'Previous step', onclick: () => go(step - 1) }, icon('arrowleft'), 'Back') : null,
      step < 4 ? h('button', { type: 'submit', class: 'btn primary', 'data-busy': 'Checking…' }, `Next: ${STEPS[step][0]}`, icon('chevright')) : null,
      step === 4 ? h('button', { type: 'button', class: 'btn', id: 'asSave', title: test && test.ok && test.hash === hash() ? 'Save, don\'t connect' : 'Pass the test first', disabled: !(test && test.ok && test.hash === hash()), onclick: (e) => busy(e.currentTarget, () => save(false)) }, 'Save') : null,
      step === 4 ? h('button', { type: 'button', class: 'btn primary', id: 'asSaveGo', title: test && test.ok && test.hash === hash() ? 'Save and open' : 'Pass the test first', disabled: !(test && test.ok && test.hash === hash()), onclick: (e) => busy(e.currentTarget, () => save(true)) }, icon('play'), 'Save and connect') : null);
    main.append(head, body, foot);
    const fk = shown === step ? focusKey(pg) : null;
    shown = step;
    pg.replaceChildren(h('div', { class: 'srv-layout as' }, nav, main));
    if (fk && refocus(pg, fk)) return;
    setTimeout(() => { const i = main.querySelector('.as-body input:not([type=hidden]):not([readonly])'); if (i && step < 4) i.focus(); });
  }
  // the focused control, found again after the page is drawn anew (a pick by keyboard keeps its place)
  function focusKey(pg) {
    const a = document.activeElement;
    if (!a || a === document.body || !pg.contains(a)) return null;
    const at = a.closest('[data-f]');
    return { tag: a.tagName, f: at ? at.dataset.f : '', name: a.getAttribute('name') || '', text: a.tagName === 'BUTTON' ? a.textContent : '' };
  }
  function refocus(pg, k) {
    for (const e of pg.querySelectorAll(k.tag)) {
      const at = e.closest('[data-f]');
      if ((at ? at.dataset.f : '') === k.f && (e.getAttribute('name') || '') === k.name && (k.tag !== 'BUTTON' || e.textContent === k.text) && !e.disabled) {
        e.focus();
        return document.activeElement === e;
      }
    }
    return false;
  }
  const TITLES = ['Where is the server?', 'How does this computer reach it?', 'How do you sign in?', 'Test, then save'];
  const LEADS = ['The IP address or the hostname is enough. Add a port only if you were given one.',
    'A lab server on your network needs nothing. A server behind a VPN uses its own VPN login.',
    'The SSH user and how it signs in. Passwords are sealed in the vault, never shown again.',
    'Every step is tried once, for real. Save unlocks when the test passes.'];

  function summary(n) {
    if (n === 1) return f.host ? `${f.name || f.host} · ${f.host}${f.port ? ':' + f.port : ''}` : '';
    if (n === 2) {
      const v = vpns.find((x) => x.id === f.vpn);
      const name = v ? v.name : 'VPN';
      return f.vpn ? (f.askRoute ? `Office, or away via ${name}` : name) + (f.vpnUser ? ' · ' + f.vpnUser : '') : (step > 2 ? 'No VPN: same network' : '');
    }
    if (n === 3) return f.user ? `${f.user} · ${{ password: 'password', key: 'SSH key', prompts: 'one-time code' }[f.auth]}` : '';
    return test && test.ok ? 'Passed' : test && test.res ? 'Failed: fix and test again' : '';
  }

  // the form's inputs write straight into f
  function inp(name, o) {
    o = o || {};
    const e = h('input', { class: 'inp' + (o.mono ? ' mono' : ''), name, value: f[name] === 0 ? '' : String(f[name] ?? ''), spellcheck: 'false', autocapitalize: 'off', autocomplete: 'off',
      placeholder: o.placeholder || null, inputmode: o.num ? 'numeric' : null, list: o.list || null });
    e.addEventListener('input', () => { f[name] = o.num ? (parseInt(e.value, 10) || 0) : e.value; });
    return e;
  }
  function secret(name, keep, label) {
    const { wrap, inp: e } = pwInput({ name, label });
    if (f[keep]) e.placeholder = 'Saved · leave empty to keep it';
    e.value = f[name] || '';
    e.addEventListener('input', () => { f[name] = e.value; });
    return wrap;
  }
  const card = (title, ic, kids, end) => h('div', { class: 'card' }, h('div', { class: 'cardh' }, icon(ic), h('span', { text: title }), end ? h('span', { class: 'end' }, end) : null), h('div', { class: 'card-b' }, kids));

  function addr() {
    const groups = [...new Set(RC.servers.list.map((s) => s.group).filter(Boolean))].sort();
    const dl = h('datalist', { id: 'asGroups' }, groups.map((g) => h('option', { value: g })));
    const sw = h('div', { class: 'as-colors', role: 'radiogroup', 'aria-label': 'Colour' }, COLORS.map(([c, label]) => {
      const b = h('button', { type: 'button', role: 'radio', 'aria-checked': String(f.color === c), class: 'sw' + (f.color === c ? ' on' : '') + (c ? '' : ' auto'), title: label,
        style: c ? `--c:${RC.serverColor({ color: c })}` : null });
      b.addEventListener('click', () => { f.color = c; for (const x of sw.children) { x.classList.toggle('on', x === b); x.setAttribute('aria-checked', String(x === b)); } changed(); });
      return b;
    }));
    // an IP for the name, only for a hostname (an IP needs no lookup): kept aside while the address is an IP
    const ipIn = inp('ip', { mono: true, placeholder: 'Looked up as usual' });
    const ipBox = h('div', { class: 'as-ip', hidden: !isName(f.host) }, field('Fixed IP', ipIn,
      { lblRow: h('span', { class: 'badge mute', text: 'optional' }), help: 'For a hostname that needs a hosts-file line: its IP, kept with the server instead.' }));
    const hostIn = inp('host', { mono: true, placeholder: '10.20.1.5 or db.example.internal' });
    hostIn.addEventListener('input', () => {
      const name = isName(f.host);
      if (!name && !ipBox.hidden) { hiddenIP = f.ip; f.ip = ''; ipIn.value = ''; }
      if (name && ipBox.hidden && hiddenIP && !f.ip) { f.ip = hiddenIP; ipIn.value = hiddenIP; hiddenIP = ''; }
      ipBox.hidden = !name;
    });
    return [card('Address', 'globe', [
      h('div', { class: 'fields2 as-addr' }, field('IP address or hostname', hostIn, { help: 'A lab server on your network needs nothing else.' }),
        field('Port', inp('port', { num: true, mono: true, placeholder: '22' }), { lblRow: h('span', { class: 'badge mute', text: 'optional' }), help: 'Leave it empty for 22.' })),
      ipBox],
      h('small', { class: 'hint', text: 'IP or hostname · port only if you have one' })),
    card('In your list', 'note', [h('div', { class: 'as-3' },
      field('Name', inp('name', { placeholder: f.host || 'client-db' }), { help: 'Shown in the server list and on tabs.' }),
      field('Group', inp('group', { list: 'asGroups', placeholder: 'None' }), { extra: dl }),
      field('Colour', sw, { name: 'color', help: COLORS.find(([c]) => c === f.color)[1] }))], h('span', { class: 'badge mute', text: 'optional' }))];
  }

  function route() {
    const cur = !(f.vpn || wantVPN) ? '' : f.askRoute ? 'ask' : 'vpn';
    const pick = seg([['', 'No VPN'], ['vpn', 'Always VPN'], ['ask', 'Office or VPN']], cur, (v) => {
      if (!v) { f.vpn = ''; f.askRoute = false; f.vpnIp = ''; wantVPN = false; } else { wantVPN = true; f.askRoute = v === 'ask'; if (!f.vpn && vpns.length === 1) f.vpn = vpns[0].id; }
      changed(); render();
    });
    pick.setAttribute('aria-label', 'Route');
    const kids = [h('div', { class: 'card-b' }, field(null, pick, { name: 'askRoute', help: ROUTE_HELP[cur] }))];
    const want = f.vpn || wantVPN;
    if (want) {
      const list = h('div', { class: 'as-vpns', role: 'radiogroup', 'aria-label': 'VPN profile' }, vpns.map((v) => {
        const b = h('button', { type: 'button', role: 'radio', 'aria-checked': String(f.vpn === v.id), class: 'rcard' + (f.vpn === v.id ? ' on' : ''), style: `--c:var(--c-${RC.kindClass(v.kind)})` },
          h('span', { class: 'cdot' }), h('span', { class: 'meta' }, h('b', { text: v.name }), h('small', { text: `${RC.kindLabel(v.kind)}${v.file ? ' · ' + v.file : ''}${v.usedBy.length ? ' · used by ' + v.usedBy.slice(0, 3).join(', ') : ''}` })),
          f.vpn === v.id ? icon('check') : null);
        b.addEventListener('click', () => { f.vpn = v.id; changed(); render(); });
        return b;
      }), vpns.length ? null : h('p', { class: 'hint', text: 'No VPN profiles yet. Import the .ovpn file your admin gave you.' }));
      kids.push(h('div', { class: 'card-b' }, h('div', { class: 'field', dataset: { f: 'vpn' } }, h('div', { class: 'lbl-row' }, h('span', { class: 'lbl', text: 'VPN profile' }),
        h('button', { type: 'button', class: 'btn sm', title: 'Add an .ovpn file', onclick: (e) => busy(e.currentTarget, importVPN) }, icon('plus'), 'Import VPN')), list, h('div', { class: 'err-msg', role: 'alert', hidden: true })),
      h('div', { class: 'fields2' }, field('This server\'s VPN user ID', inp('vpnUser', { mono: true })), field('VPN password', secret('vpnPass', 'keepVpnPass', 'VPN password'),
        { help: 'Empty: asked when the VPN starts. A second factor (a code) is always asked then.' })),
      field('IP through the VPN', inp('vpnIp', { mono: true, placeholder: f.ip || 'The same' }), { lblRow: h('span', { class: 'badge mute', text: 'optional' }),
        help: 'Only if the server has another IP when reached through the VPN.' })));
    }
    // jump host: another saved server reached directly (one hop only), with its own route and login
    const jumps = (RC.servers.list || []).filter((s) => s.id !== f.id && !s.jump && !(RC.servers.list || []).some((x) => x.jump === f.id && f.id));
    const jsel = h('select', { class: 'inp', name: 'jump', 'aria-label': 'Jump host' },
      h('option', { value: '', text: 'None · go straight there' }),
      jumps.map((s) => h('option', { value: s.id, text: `${s.name} · ${s.user}@${s.addr}` })));
    jsel.value = f.jump || '';
    jsel.addEventListener('change', () => { f.jump = jsel.value; changed(); render(); });
    const jb = h('div', { class: 'card-b as-jump' }, field('Jump host', jsel, { name: 'jump',
      help: f.jump ? 'SSH goes to that server first, with its own route and login, then on to this one. The address above is as the jump host sees it.'
        : 'Only if this server can\'t be reached from here, even with its VPN: go through another saved server.' }));
    kids.push(jb);
    return [h('div', { class: 'card' }, h('div', { class: 'cardh' }, icon('route'), h('span', { text: 'Route' })), kids),
      h('p', { class: 'hint', text: 'OpenVPN only for now. Only the VPN\'s own routes go through it.' })];
  }
  const ROUTE_HELP = { '': 'A server on this network: straight there.', vpn: 'Always through its VPN, from anywhere.',
    ask: 'Each connect asks: Office goes straight there; Away goes through the VPN.' };
  const isName = (x) => !!x && !/^[\d.]+$/.test(x) && !x.includes(':');
  async function importVPN() {
    let path = '';
    try { path = await api().ChooseFile('vpn'); } catch (e) { toast(String(e), 'err'); return; }
    if (!path) return;
    try {
      const v = await api().ImportVPN(path);
      vpns = (await api().VPNProfiles()) || [];
      f.vpn = v.id;
      toast(`Imported ${v.name}.`);
      changed();
      render();
    } catch (e) { formMsg($('pg-servers'), document.querySelector('.as-body .card'), String(e), 'err'); }
  }

  function login() {
    const method = seg([['password', 'Password'], ['key', 'SSH key'], ['prompts', 'One-time code']], f.auth, (v) => { f.auth = v; changed(); render(); });
    const kids = [h('div', { class: 'fields2' }, field('SSH user', inp('user', { mono: true, placeholder: 'ubuntu' })), field('Sign in with', method, { name: 'auth' }))];
    if (f.auth === 'password') {
      kids.push(field('Password', secret('password', 'keepPassword', 'SSH password'), { help: f.keepPassword ? 'Saved in the vault. Type a new one to change it.' : 'Sealed in the vault. Leave it empty to be asked at each login.' }));
    } else if (f.auth === 'key' && keyFrom === 'vault') {
      const sel = h('select', { class: 'inp', name: 'keyId', 'aria-label': 'Key in the vault' },
        h('option', { value: '', text: vaultKeys.length ? 'Pick a key' : 'No keys yet: make one in Keys & passwords' }),
        vaultKeys.map((k) => h('option', { value: k.id, text: `${k.name} · ${k.type}` })));
      sel.value = f.keyId || '';
      sel.addEventListener('change', () => { f.keyId = sel.value; f.keyPath = ''; changed(); });
      kids.push(keySource(), field('Key in the vault', sel, { name: 'keyId', help: 'Sealed in the vault with your passwords. Install it on the server from Keys & passwords.' }));
    } else if (f.auth === 'key') {
      const path = inp('keyPath', { mono: true, placeholder: '~/.ssh/id_ed25519' });
      kids.push(keySource());
      kids.push(field('Key file', h('div', { class: 'as-file' }, path, h('button', { type: 'button', class: 'btn', title: 'Pick the key file', onclick: async () => {
        try { const p = await api().ChooseFile('key'); if (p) { path.value = p; f.keyPath = p; changed(); } } catch (e) { toast(String(e), 'err'); }
      } }, 'Choose…')), { name: 'keyPath', help: 'The private key (not the .pub). It stays where it is; only its path is saved.' }),
      field('Passphrase', secret('passphrase', 'keepPassphrase', 'Key passphrase'), { help: 'Only if the key has one. Empty: asked when needed.' }));
    } else {
      kids.push(h('p', { class: 'hint', text: 'Every question the server asks (a password, then a one-time code) is asked in the window at each login. Nothing is saved.' }));
    }
    const ka = seg([[0, 'Default (Settings)'], [15, '15 s'], [30, '30 s'], [60, '60 s']], f.keepAlive || 0, (v) => { f.keepAlive = v; changed(); });
    const moreBox = h('div', { class: 'as-more', hidden: !more },
      h('div', { class: 'fields2' }, field('Start folder', inp('startDir', { mono: true, placeholder: 'Home' }), { help: 'Where sessions and Files open.' }),
        field('Command after login', inp('command', { mono: true, placeholder: 'None' }), { help: 'Runs in the session\'s shell.' })),
      h('div', { class: 'srow', dataset: { f: 'keepAlive' } }, h('div', { class: 'meta' }, h('b', { text: 'Keep-alive' }), h('small', { text: 'How often an idle connection is checked.' })), h('div', { class: 'end' }, ka)),
      h('div', { class: 'srow', dataset: { f: 'legacy' } }, h('div', { class: 'meta' }, h('b', { text: 'Old algorithms' }), h('small', { text: 'Only for old servers that refuse modern SSH. Less safe.' })),
        h('div', { class: 'end' }, toggle(f.legacy, (v) => { f.legacy = v; changed(); }, 'Old algorithms'))));
    return [card('Login', 'user', kids),
      h('div', { class: 'card' }, h('button', { type: 'button', class: 'cardh as-moreh', 'aria-expanded': String(more), onclick: () => { more = !more; render(); } },
        icon(more ? 'chevdown' : 'chevright'), h('span', { text: 'More' }), h('small', { class: 'hint', text: 'start folder, command, keep-alive, old algorithms' })), more ? moreBox : null)];
  }

  function finish() {
    if (!test) {
      test = { steps: RC.sessions.stepList(), running: false, ok: false, res: null, hash: '' };
    }
    const t = test;
    const stale = t.ok && t.hash !== hash();
    const status = t.running ? h('div', { class: 'form-msg note-info' }, h('span', { class: 'spin' }), h('div', {}, h('b', { text: 'Testing…' })))
      : stale ? h('div', { class: 'form-msg note-warn' }, icon('alert'), h('div', {}, h('b', { text: 'Something changed since the test.' }), h('p', { text: 'Test again to save.' })))
        : t.ok ? h('div', { class: 'form-msg note-ok' }, icon('check'), h('div', {}, h('b', { text: 'Every step passed.' }), h('p', { text: `Files open in ${t.res.home}. Save now, or save and open a session at once (no second login).` })))
          : t.res ? h('div', { class: 'form-msg note-err' }, icon('alert'), h('div', {}, h('b', { text: t.res.step && t.steps.failed() ? `The test stopped at ${t.res.step === 'Network' ? 'the port' : t.res.step === 'Files' ? 'the file channel' : t.res.step}.` : (t.res.msg || 'The test failed.') }), t.res.hint ? h('p', { text: t.res.hint }) : null,
            t.res.field ? h('div', { style: 'margin-top:8px' }, h('button', { type: 'button', class: 'btn sm', title: 'Go to the field', onclick: () => fix(t.res.field, t.res.msg) }, icon('edit'), 'Fix it')) : null)) : null;
    return [h('div', { class: 'card' }, h('div', { class: 'cardh' }, icon('activity'), h('span', { text: 'Test' }),
      h('span', { class: 'end' }, t.running ? h('button', { type: 'button', class: 'btn sm', title: 'Stop the test', onclick: () => api().CancelTest(testId) }, 'Cancel')
        : h('button', { type: 'button', class: 'btn sm ' + (t.ok && !stale ? '' : 'primary'), title: 'Try the login', onclick: runTest }, icon(t.res ? 'refresh' : 'play'), t.res ? 'Test again' : 'Test now'))),
    h('div', { class: 'card-b' }, t.running || t.steps.rows.size ? t.steps.el : h('p', { class: 'hint', text: `${f.vpn ? 'The VPN starts with this server\'s login, then ' : ''}the address, the port, the host key, the login and the file channel (SFTP) are each tried once.` }), status)),
    h('div', { class: 'card' }, h('div', { class: 'cardh' }, icon('note'), h('span', { text: 'What is saved' })), h('dl', { class: 'kv' },
      h('dt', { text: 'Name' }), h('dd', { text: f.name || f.host }), h('dt', { text: 'Address' }), h('dd', { class: 'mono', text: `${f.user}@${f.host}:${f.port || 22}` }),
      f.ip ? h('dt', { text: 'IP' }) : null, f.ip ? h('dd', { class: 'mono', text: f.ip + (f.vpnIp ? ` · ${f.vpnIp} through the VPN` : '') }) : null,
      h('dt', { text: 'Route' }), h('dd', { text: (f.vpn ? `${f.askRoute ? 'Office (direct), or away: ' : ''}${(vpns.find((v) => v.id === f.vpn) || {}).name || 'VPN'} as ${f.vpnUser}` : 'Same network') +
        (f.jump ? ` · through ${((RC.servers.list || []).find((s) => s.id === f.jump) || {}).name || 'a jump host'}` : '') }),
      h('dt', { text: 'Sign-in' }), h('dd', { text: { password: f.password || f.keepPassword ? 'Password, sealed in the vault' : 'Password, asked each time', key: f.keyId ? 'SSH key in the vault: ' + ((vaultKeys.find((k) => k.id === f.keyId) || {}).name || '') : 'SSH key ' + (f.keyPath || ''), prompts: 'The server\'s own prompts' }[f.auth] })))];
  }

  // a key from the vault or a key file
  function keySource() {
    return field('Key from', seg([['vault', 'Vault'], ['file', 'Key file']], keyFrom, (v) => {
      keyFrom = v;
      if (v === 'vault') f.keyPath = ''; else f.keyId = '';
      changed();
      render();
    }), { name: 'keyFrom' });
  }

  // where each field lives
  const FIELD_STEP = { host: 1, port: 1, name: 1, group: 1, color: 1, ip: 1, vpn: 2, askRoute: 2, vpnIp: 2, vpnUser: 2, vpnPass: 2, jump: 2, user: 3, auth: 3, password: 3, keyPath: 3, keyId: 3, passphrase: 3, startDir: 3, command: 3, keepAlive: 3, legacy: 3 };
  const MORE = ['startDir', 'command', 'keepAlive', 'legacy'];
  function fix(fieldName, msg) {
    const n = FIELD_STEP[fieldName] || 1;
    if (n === 3 && MORE.includes(fieldName)) more = true;
    go(n, true);
    setTimeout(() => fieldErr($('pg-servers'), fieldName, msg));
  }

  async function runTest() {
    const t = test;
    if (t.running) return;
    t.steps.clear();
    t.running = true; t.ok = false; t.res = null;
    const h0 = hash();
    RC.sessions.owner(testId, { name: () => f.name || f.host, step: (a, b, c) => { t.steps.step(a, b, c); }, show: () => {} });
    render();
    let res;
    try { res = await api().TestServer(testId, f); } catch (e) { res = { ok: false, msg: String(e) }; }
    RC.sessions.unowner(testId);
    if (test !== t) return;
    t.running = false;
    t.res = res;
    t.ok = !!res.ok;
    t.hash = h0;
    if (f) render();
  }

  async function save(connect) {
    let r;
    try { r = await api().SaveServer(testId, f); } catch (e) { toast(String(e), 'err'); return; }
    const editing = !!f.id;
    f = null; test = null;
    await RC.servers.load();
    RC.servers.select(r.id);
    toast(editing ? `${r.name} saved.` : `${r.name} added.`);
    if (connect) { const s = RC.servers.byId(r.id); if (s) RC.sessions.open(s); } else RC.servers.render();
  }

  // ---------------------------------------------------------------- moving between steps
  async function next() {
    const root = $('pg-servers');
    clearErrs(root);
    if (step === 2 && wantVPN && !f.vpn) {
      fieldErr(root, 'vpn', vpns.length ? 'Choose a VPN profile.' : 'Import a VPN profile first, or choose No VPN.');
      const b = root.querySelector('.field[data-f="vpn"] .as-vpns button') || root.querySelector('.field[data-f="vpn"] button');
      if (b) b.focus();
      return;
    }
    const btn = root.querySelector('.as-f button[type=submit]');
    const r = await busy(btn, () => api().CheckServerStep(step, f));
    if (r && r.msg) {
      if (!r.field || !fieldErr(root, r.field, r.msg)) formMsg(root, root.querySelector('.as-body'), r.msg, 'err');
      return;
    }
    step += 1;
    render();
  }
  function go(n, force) {
    if (n < 1 || n > 4) return;
    if (n > step && !force && !(test && test.ok)) return; // forward only through Next, which checks the step
    step = n;
    render();
  }
  function changed() {
    const ok = test && test.ok && test.hash === hash();
    for (const id of ['asSave', 'asSaveGo']) { const b = $(id); if (b) b.disabled = !ok; }
    const rc = document.querySelector('.as .side-col');
    if (rc) rc.replaceChildren(routeCard());
  }

  // the card on the right: this computer → (VPN) → the server
  function routeCard() {
    const v = vpns.find((x) => x.id === f.vpn);
    const node = (ic, name, sub, c, cls) => h('div', { class: 'as-node' + (cls ? ' ' + cls : ''), style: c ? `--c:${c}` : null }, h('span', { class: 'srv-ico' }, icon(ic)), h('span', { class: 'meta' }, h('b', { text: name }), h('small', { class: 'mono', text: sub })));
    const notes = [];
    if (f.host) notes.push(!isName(f.host) ? ['check', `${f.host} is an IP address: no lookup needed`]
      : f.ip ? ['check', `${f.host} is ${f.ip}${f.vpnIp && f.vpn ? ` (${f.vpnIp} through the VPN)` : ''}: no hosts file needed`]
        : ['globe', `${f.host} is looked up first${f.vpn ? ', with the VPN up' : ''}`]);
    notes.push(['check', f.port ? `SSH port ${f.port}, as given` : 'SSH port 22']);
    if (f.vpn && f.askRoute) notes.push(['route', 'Each connect asks: Office (direct) or Away (VPN)']);
    if (f.vpn) notes.push(['shield', `${v ? v.name : 'The VPN'} starts with ${f.vpnUser || 'this server'}'s login${f.askRoute ? ' when away' : ''}, if it isn't up`]);
    notes.push(['clock', 'All of this is tested in step 4']);
    return h('div', { class: 'card as-route' }, h('div', { class: 'cardh' }, icon('route'), h('span', { text: 'How it connects' }),
      h('span', { class: 'end' }, f.vpn && f.askRoute ? h('span', { class: 'badge lab', text: 'Office or VPN' }) : f.vpn ? h('span', { class: 'badge ' + RC.kindClass(v && v.kind), text: v ? RC.kindLabel(v.kind) : 'VPN' }) : h('span', { class: 'badge lab', text: 'Direct' }))),
    h('div', { class: 'as-path' }, node('laptop', 'This computer', me || ''),
      f.vpn ? node('shield', v ? v.name : 'VPN', [f.askRoute ? 'away only' : '', f.vpnUser ? `as ${f.vpnUser}` : ''].filter(Boolean).join(' · '),
        `var(--c-${RC.kindClass(v && v.kind)})`, f.askRoute ? 'maybe' : '') : null,
      node('server', f.name || f.host || 'The server', f.host ? `${f.user || 'user'}@${f.host}:${f.port || 22}` : '', RC.serverColor({ color: f.color, kind: v && v.kind }))),
    h('ul', { class: 'pts-sm as-notes' }, notes.map(([ic, t]) => h('li', {}, icon(ic), h('span', { text: t })))));
  }
})();
