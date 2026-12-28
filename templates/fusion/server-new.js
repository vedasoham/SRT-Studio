/* Remote Connect — fused template v2: the Add server wizard (server-new.html).
   Steps: 1 Address · 2 Route (optional VPN, with this server's own VPN login) · 3 Login · 4 Test & save.
   States (pages.js): '' step 1 filled in · 'route' · 'login' · 'test-error' (VPN login rejected) · 'test-ok'.
   The wizard switches steps live: window.RC_HASH_LIVE is set, the hash follows the step (history.replaceState)
   and the preview bar's state links re-apply their state without a reload.
   The test is simulated but follows the form: no VPN for an address inside a VPN's routes times out, port 22 on
   client-db is refused, and a VPN login that was rejected stays rejected until its ID or password changes. */
(() => {
  window.RC_HASH_LIVE = true;
  const RC = window.RC;
  if (!RC || !RC.esc || document.body.dataset.page !== 'server-new') return;
  const { icon, esc, badge } = RC;
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const sleep = ms => new Promise(res => setTimeout(res, ms));

  /* ---------- sample data ---------- */
  const VPN_FILE = { 'corp-ovpn': 'corp.ovpn', 'campus-cisco': 'campus-anyconnect.xml', 'client-forti': 'client-forti.conf' };
  const KIND = { ovpn: 'OpenVPN', cisco: 'Cisco AnyConnect', forti: 'Fortinet SSL VPN' };
  const FACTOR_FOR = { ovpn: 'none', cisco: 'duo', forti: 'forti' };
  const FACTOR_HELP = { none: 'The ID and password are enough.', forti: 'Asked each time the VPN starts. Codes are never saved.',
    duo: 'You approve a push on your phone each time.', totp: 'Asked each time the VPN starts. Codes are never saved.' };
  const METHOD = { password: 'password', key: 'SSH key', keyphrase: 'key + passphrase', otp: 'one-time code' };
  const COLOURS = [['auto', 'Auto'], ['lav', 'Lavender', '--m-cpu'], ['mint', 'Mint', '--c-lab'], ['peach', 'Peach', '--c-ovpn'],
    ['sky', 'Sky', '--c-cisco'], ['rose', 'Rose', '--c-forti']];
  const FP = 'ED25519 · SHA256:Cd5sW4nT8zL2vR7kX1mC9hB6pJ3sY0dF5aG2uE8o8q';
  const KNOWN = Object.fromEntries(RC.SERVERS.map(s => [s.hostname, s.host]));
  const EITHER = 'Either one is enough; give both if you have them. A lab server on your network needs nothing else.';

  const BASE = { name: 'client-db', ip: '10.20.1.5', host: 'db-primary.client.internal', port: '2222', group: 'client', color: 'auto',
    route: 'none', vpn: '', vpnUser: '', vpnPass: '', factor: 'none', jump: '',
    user: '', method: 'password', pass: '', key: 'id_ed25519', phrase: '',
    start: '', cmd: '', keep: '30', prompt: 'none', promptText: '', promptAns: '', legacy: false };
  const VPN_LOGIN = { route: 'vpn', vpn: 'client-forti', vpnUser: 'ops-me', vpnPass: 'Clientvpn#2026', factor: 'forti' };
  const SSH_LOGIN = { user: 'ops', method: 'password', pass: 'pg-ops-Atlas-7' };
  const PRESETS = {
    '': { step: 1, data: {} },
    route: { step: 2, data: VPN_LOGIN },
    login: { step: 3, data: { ...VPN_LOGIN, ...SSH_LOGIN } },
    'test-error': { step: 4, data: { ...VPN_LOGIN, vpnPass: 'Clientvpn#2025', ...SSH_LOGIN }, vpnBad: true, at: '18:42' },
    'test-ok': { step: 4, data: { ...VPN_LOGIN, ...SSH_LOGIN }, trusted: true, at: '18:43' },
  };
  const COSMETIC = ['name', 'group', 'color'];

  let d = { ...BASE };
  const ui = { step: 1, max: 1, test: null, running: false, run: 0, waiter: null, code: [], trusted: false, vpnBad: false, imported: [] };

  /* ---------- helpers ---------- */
  const ip4 = s => {
    const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(s || '');
    if (!m) return null;
    const p = m.slice(1).map(Number);
    return p.every(x => x <= 255) ? p : null;
  };
  const ip6 = s => /^[0-9a-f:]+$/i.test(s) && (s.match(/:/g) || []).length >= 2;
  const HOST_RE = /^(?=.{1,253}$)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*\.?$/i;
  const toInt = p => ((p[0] << 24) >>> 0) + (p[1] << 16) + (p[2] << 8) + p[3];
  const inCidr = (ip, cidr) => {
    const p = ip4(ip), [net, bits] = String(cidr).split('/'), n = ip4(net);
    if (!p || !n || bits === undefined) return false;
    const mask = +bits === 0 ? 0 : (0xFFFFFFFF << (32 - bits)) >>> 0;
    return ((toInt(p) & mask) >>> 0) === ((toInt(n) & mask) >>> 0);
  };
  const vpnFor = ip => RC.VPNS.find(v => inCidr(ip, v.routes));
  const profiles = () => RC.VPNS.map(v => ({ ...v, file: VPN_FILE[v.id] })).concat(ui.imported);
  const prof = () => (d.route === 'vpn' && profiles().find(p => p.id === d.vpn)) || null;
  const proto = p => (p.proto || '').split(' · ')[1] || '';
  const ip = () => d.ip.trim();
  const hostname = () => d.host.trim();
  const addr = () => ip() || hostname();
  const portOk = () => { const p = d.port.trim(); return !p || (/^\d{1,5}$/.test(p) && +p >= 1 && +p <= 65535); };
  const port = () => (d.port.trim() && portOk() ? +d.port.trim() : 22);
  const nameOf = () => d.name.trim() || (hostname() ? hostname().split('.')[0] : ip()) || 'new server';
  const userOf = () => d.user.trim();
  const and = l => (l.length < 2 ? l.join('') : l.slice(0, -1).join(', ') + ' and ' + l[l.length - 1]);
  const usersOf = p => RC.SERVERS.filter(s => s.vpn === p.id && s.id !== nameOf());
  const resolved = () => {
    if (ip()) return ip();
    const h = hostname().toLowerCase();
    if (!h) return '';
    if (KNOWN[h]) return KNOWN[h];
    const p = prof();
    return p && !p.imported ? p.routes.split('.').slice(0, 2).join('.') + '.4.17' : '192.168.1.23';
  };
  const colourVar = () => {
    const c = COLOURS.find(x => x[0] === d.color);
    if (c && c[2]) return `var(${c[2]})`;
    const p = prof();
    return `var(--c-${p ? p.type : 'lab'})`;
  };
  const T = s => `18:42:${String(s).padStart(2, '0')}`;

  /* ---------- the test plan: what each check does with what is in the form ---------- */
  function vpnFail(p) {
    const L = {
      forti: { tool: RC.isWin() ? 'openconnect' : 'openfortivpn', msg: 'Fortinet: login failed. The VPN ID or password was rejected (code -12).',
        log: [['INFO', 'Connected to gateway.'], ['ERROR', 'Could not authenticate to gateway (code -12). Please check the password, client certificate, etc.'],
          ['INFO', 'Closed connection to gateway.']] },
      ovpn: { tool: 'openvpn', msg: 'OpenVPN: login failed. The VPN ID or password was rejected (AUTH_FAILED).',
        log: [['INFO', `Peer Connection Initiated with [AF_INET]${p.gw}:1194`], ['ERROR', 'AUTH: Received control message: AUTH_FAILED'],
          ['INFO', 'SIGTERM[soft,auth-failure] received, process exiting']] },
      cisco: { tool: 'openconnect', msg: 'Cisco AnyConnect: login failed. The VPN ID or password was rejected.',
        log: [['INFO', `Connected to ${p.gw}:443`], ['ERROR', 'Login failed.'], ['ERROR', 'Failed to complete authentication']] },
    }[p.type];
    return { ...L, hint: ` Check the VPN user ID (${d.vpnUser.trim()}) and the VPN password for ${nameOf()}.`,
      fix: { step: 2, label: 'Edit VPN login', short: 'VPN login rejected', fields: ['vpnUser', 'vpnPass'], focus: 'f-vpass',
        msg: `${p.name} rejected this ID or password${p.type === 'forti' ? ' (code -12)' : ''}. Check both, then test again.` } };
  }

  function plan() {
    const p = prof(), to = resolved(), pt = port(), name = nameOf(), user = userOf() || 'user', h = hostname();
    const C = [];
    C.push({ id: 'resolve', title: 'Address resolves', t: 0.1, run: 'Looking up the address…',
      ok: ip() ? `${ip()} · IP given` + (h ? (p ? ' · the hostname is checked once the VPN is up' : ` · ${h} points to it`) : '')
        : `${h} → ${to}` + (p ? ` · through ${p.name}'s DNS` : '') });
    if (p) {
      const f = d.factor;
      C.push({ id: 'vpnStart', title: 'VPN starts', t: 0.9, run: `Starting ${p.name}…`,
        ok: `${p.name} · ${p.imported ? 'the gateway in ' + p.file : p.gw} answered${proto(p) ? ' on ' + proto(p) : ''}` });
      C.push({ id: 'vpnLogin', title: 'VPN login', t: 2.4, run: `Signing in as ${d.vpnUser.trim()}…`,
        pause: f === 'forti' || f === 'totp' ? 'code' : f === 'duo' ? 'push' : '',
        ask: f === 'forti' ? `${p.name} asks for your FortiToken code.` : `${p.name} asks for your authenticator code.`,
        ok: `${d.vpnUser.trim()} signed in · ` + { none: 'password accepted', forti: 'password and FortiToken code accepted',
          duo: 'password accepted, Duo push approved', totp: 'password and authenticator code accepted' }[f],
        fail: ui.vpnBad ? vpnFail(p) : null });
    } else {
      C.push({ id: 'vpnStart', title: 'VPN starts', na: 'Not needed: no VPN on this route' });
      C.push({ id: 'vpnLogin', title: 'VPN login', na: 'Not needed: no VPN on this route' });
    }
    const near = !p && ip4(to) && vpnFor(to);
    const outside = p && !p.imported && ip4(to) && !inCidr(to, p.routes);
    let fail = null;
    if (near) {
      fail = { tool: 'ssh', msg: `No route to ${to}:${pt}. The connection timed out after 10 s.`,
        hint: ` ${to} is inside ${near.name}'s routes (${near.routes}), so it probably needs that VPN.`,
        log: [['ERROR', `ssh: connect to host ${to} port ${pt}: Connection timed out`]],
        fix: { step: 2, label: 'Edit route', short: 'Needs a VPN?', fields: ['route'],
          msg: `Nothing answered on your network. ${to} is inside ${near.name}'s routes: choose Through a VPN.` } };
    } else if (outside) {
      const v = vpnFor(to);
      fail = { tool: 'ssh', msg: `No route to ${to}:${pt} through ${p.name}. The connection timed out after 10 s.`,
        hint: ` ${to} is outside ${p.name}'s routes (${p.routes})` + (v ? `; it is inside ${v.name}'s.` : '.'),
        log: [['INFO', `${p.name} is up · routes ${p.routes}`], ['ERROR', `ssh: connect to host ${to} port ${pt}: Connection timed out`]],
        fix: { step: 2, label: 'Edit VPN profile', short: 'Wrong VPN?', fields: ['vpn'], msg: `${to} is outside ${p.name}'s routes. Pick the VPN that reaches it.` } };
    } else if (to === '10.20.1.5' && pt !== 2222) {
      fail = { tool: 'ssh', msg: `Port ${pt} refused the connection on ${to}.`,
        hint: d.port.trim() ? ' Check the port number you were given.' : ' No port was given, so 22 was tried. If you have a port number, add it in step 1.',
        log: [['ERROR', `ssh: connect to host ${to} port ${pt}: Connection refused`]],
        fix: { step: 1, label: 'Edit port', short: `Port ${pt} refused`, fields: ['port'], focus: 'f-port', msg: `Nothing answers on port ${pt}. Enter the port you were given.` } };
    }
    C.push({ id: 'route', title: `Route to ${to}:${pt}`, t: 0.3, run: `Opening ${to}:${pt}…`, fail,
      ok: p ? `Reached through ${p.name} in 31 ms` + (ip() && h ? ` · ${h} points here` : '') : 'Reached on your network in 1 ms' });
    C.push({ id: 'ssh', title: 'SSH handshake and host key', t: 0.4, run: 'Checking the server\'s host key…', pause: ui.trusted ? '' : 'hostkey',
      ok: 'OpenSSH 9.6 · host key trusted', key: true });
    const otp = d.method === 'otp' || d.prompt === 'otp';
    C.push({ id: 'login', title: `Login as ${user}`, t: 0.6, run: `Logging in as ${user}…`, pause: otp ? 'code' : '',
      ask: d.method === 'otp' ? `${name} asks for a one-time code.` : `${name} asks: “${d.promptText.trim() || 'Verification code:'}”`,
      ok: { password: 'Password accepted', key: `Key ${d.key} accepted`, keyphrase: `Key ${d.key} and its passphrase accepted`, otp: 'One-time code accepted' }[d.method]
        + (d.prompt === 'otp' && d.method !== 'otp' ? ' · one-time code accepted' : d.prompt === 'fixed' ? ' · saved answer accepted' : '') });
    C.push({ id: 'sftp', title: 'Files (SFTP) ready', t: 0.2, run: 'Opening the file channel…',
      ok: `SFTP ready · opens in ${d.start.trim() || (user === 'root' ? '/root' : '/home/' + user)}` });
    return C;
  }

  // a finished test without the animation (the 'test-error' and 'test-ok' states)
  function instant(at) {
    const checks = plan().map(c => ({ ...c, state: c.na ? 'na' : 'wait' }));
    let failAt = null;
    for (const c of checks) {
      if (c.state === 'na') continue;
      if (failAt) c.state = 'skip';
      else if (c.fail) { c.state = 'fail'; failAt = c; }
      else c.state = 'pass';
    }
    return { checks, done: true, ok: !failAt, failAt, at };
  }

  /* ---------- drawing ---------- */
  const STEPS = [[1, 'Address', 'IP, hostname, port'], [2, 'Route', 'VPN only if needed', true], [3, 'Login', 'SSH user and password'], [4, 'Test & save', 'Test once, then save']];
  const FAILED_AT = { resolve: 'the address', vpnStart: 'VPN start', vpnLogin: 'VPN login', route: 'the route', ssh: 'the SSH handshake', login: 'SSH login', sftp: 'files' };
  const HEAD = {
    1: ['Where is the server?', 'The IP or the hostname is enough for a lab server. Add a port only if you were given one.'],
    2: ['Does it need a VPN?', 'Optional. Servers on your own network don\'t. Through a VPN, this server gets its own VPN login.'],
    3: ['How do you log in?', 'Usually a user and a password. Anything else your server asks for goes under More.'],
    4: ['Test, then save', 'Every part is checked once, in order. If something fails, the error shows what to fix.'],
  };

  function summary(n) {
    const t = ui.test;
    if (n === 1) return addr() ? `${nameOf()} · ${addr()}${d.port.trim() ? ':' + d.port.trim() : ''}` : 'Address needed';
    if (n === 2) {
      const p = prof(), j = d.jump ? ` · via ${d.jump}` : '';
      return (p ? `${p.name} · ID ${d.vpnUser.trim() || '—'}` : d.route === 'vpn' ? 'Through a VPN · pick a profile' : 'No VPN · same network') + j;
    }
    if (n === 3) return userOf() ? `${userOf()} · ${METHOD[d.method]}` : 'SSH user needed';
    if (!t) return 'Test once, then save';
    if (!t.done) return 'Testing…';
    return t.ok ? `All ${t.checks.filter(c => c.state === 'pass').length} checks passed` : `Failed at ${FAILED_AT[t.failAt.id]}`;
  }

  function drawSteps() {
    const t = ui.test, failed = !!(t && t.done && !t.ok), fixStep = failed ? t.failAt.fail.fix.step : 0;
    $('#wzSteps').innerHTML = STEPS.map(([n, title, todo, opt]) => {
      const cur = n === ui.step, seen = n <= ui.max;
      const err = n === fixStep || (n === 4 && failed);
      const passed = n === 4 && !!(t && t.done && t.ok);
      const done = !cur && seen && !err && (n < 4 || passed);
      const cls = ['wz-st', cur && 'on', done && 'done', err && 'err', passed && 'passed', !cur && seen && 'can'].filter(Boolean).join(' ');
      const mark = err ? icon('alert') : done || passed ? icon('check') : n;
      const sub = err && n !== 4 ? t.failAt.fail.fix.short : seen || cur ? summary(n) : todo;
      const attrs = cur ? ' aria-current="step"' : seen ? ` role="button" tabindex="0" data-go="${n}" title="Go to step ${n}: ${title}"` : '';
      return `<li class="${cls}"${attrs}><span class="n">${mark}</span><b>${title}${opt ? '<span class="opt">optional</span>' : ''}</b><small>${esc(sub)}</small></li>`;
    }).join('');
  }

  function drawHead() {
    $('#wzTitle').textContent = HEAD[ui.step][0];
    $('#wzLead').textContent = HEAD[ui.step][1];
    $('#wzStepN').textContent = `Step ${ui.step} of 4`;
    $('#f-name').placeholder = (hostname() ? hostname().split('.')[0] : ip()) || 'for example lab-nas-02';
    $$('.wz-step').forEach(s => { s.hidden = +s.dataset.step !== ui.step; });
  }

  function drawSwatches() {
    $('#wzSw').innerHTML = COLOURS.map(([id, label, v]) => `<button type="button" class="sw${id === 'auto' ? ' auto' : ''}${d.color === id ? ' on' : ''}"
      role="radio" aria-checked="${d.color === id}" data-sw="${id}" aria-label="${label}" title="${label}${id === 'auto' ? ': follows the route colour' : ''}"${v ? ` style="--c:var(${v})"` : ''}></button>`).join('');
  }

  function drawRouteStep() {
    const p = prof(), to = resolved(), near = ip4(to) && vpnFor(to);
    $$('.wz-way').forEach(b => {
      const on = b.dataset.route === d.route;
      b.classList.toggle('on', on);
      b.setAttribute('aria-checked', on);
      b.querySelector('.tick').innerHTML = on ? icon('check') : '';
      if (b.dataset.route === 'vpn') b.style.setProperty('--c', p ? `var(--c-${p.type})` : 'var(--accent)');
    });
    $('#wzVpn').hidden = d.route !== 'vpn';
    const sugg = $('#wzSugg');
    sugg.hidden = d.route === 'vpn';
    if (d.route !== 'vpn') {
      sugg.className = 'wz-hint ' + (near ? 'warn' : 'ok');
      sugg.innerHTML = near
        ? `${icon('info')}<span>${esc(to)} is inside ${esc(near.name)}'s routes (${near.routes}). If the server isn't on your network, choose Through a VPN.</span>`
        : `${icon('check')}<span>Same network: Remote Connect connects straight to ${esc(addr() || 'the address')}.</span>`;
    }
    $('#wzProfs').innerHTML = profiles().map(x => {
      const users = usersOf(x), on = !!p && p.id === x.id;
      const used = x.imported ? 'imported · saved with this server' : users.length ? `used by ${and(users.map(s => s.id))}` : 'no other server yet';
      const fits = !x.imported && ip4(to) && inCidr(to, x.routes);
      return `<button type="button" class="wz-prof${on ? ' on' : ''}" style="--c:var(--c-${x.type})" role="radio" aria-checked="${on}" data-vpn="${x.id}">
        <span class="vpn-logo">${icon('shield')}</span>
        <span class="meta"><span class="t"><b>${esc(x.name)}</b>${badge(x.type)}${fits ? `<span class="badge ok" title="${esc(to)} is inside ${x.routes}">fits ${esc(to)}</span>` : ''}</span>
          <small><span class="mono">${esc(x.file)}</span> · ${esc(used)}</small></span>
        <span class="gw mono">${esc(x.gw)}</span><span class="tick">${on ? icon('check') : ''}</span></button>`;
    }).join('');
    $('#wzVpnH').textContent = `VPN login for ${nameOf()}`;
    $('#f-factor-help').textContent = FACTOR_HELP[d.factor] || '';
    const own = $('#wzOwn');
    own.hidden = !p;
    if (p) {
      const users = usersOf(p);
      own.innerHTML = `${icon('info')}<span><b>${esc(nameOf())} keeps its own VPN login</b>, even when the VPN file is shared. ` +
        (users.length ? `On ${esc(p.file)}: ${users.map(s => `${s.id} signs in as <span class="mono">${esc(s.vpnId)}</span>`).join(', ')}.`
          : `Servers you add to ${esc(p.name)} later get their own login too.`) + '</span>';
    }
  }

  function drawLoginStep() {
    $$('#wzSeg > span').forEach(s => {
      const on = s.dataset.m === d.method;
      s.classList.toggle('on', on);
      s.setAttribute('aria-checked', on);
      s.tabIndex = on ? 0 : -1;
    });
    $$('#wzForm [data-mp]').forEach(el => { el.hidden = !el.dataset.mp.split(' ').includes(d.method); });
    $$('#wzForm [data-pp]').forEach(el => { el.hidden = !el.dataset.pp.split(' ').includes(d.prompt); });
    $('#f-key-help').textContent = `${RC.isWin() ? 'C:\\Users\\you\\.ssh\\' : '~/.ssh/'}${d.key} stays on this computer; the server only has its public key.`;
    const sw = $('#wzLegacy');
    sw.classList.toggle('on', !!d.legacy);
    sw.setAttribute('aria-checked', !!d.legacy);
  }

  const STT = { wait: 'waiting', run: 'running', pass: 'passed', fail: 'failed', skip: 'skipped', na: 'not needed' };
  const CIC = { wait: 'clock', pass: 'check', fail: 'x', skip: 'min', na: 'min' };
  const ASK = { code: ['keypad', 'your code'], push: ['phone', 'approve on phone'], hostkey: ['key', 'check the key'] };
  const logHtml = f => f.log.map(([lv, txt], i) => `<span class="tm">${T(7 + i)}</span>  ${f.tool}  <span class="lv-${lv}">${lv}:</span> ${esc(txt)}`).join('\n');

  function row(c) {
    const st = c.waiting ? 'ask' : c.state;
    const ic = c.waiting ? icon(ASK[c.waiting][0]) : c.state === 'run' ? '' : icon(CIC[c.state]);
    const label = c.waiting ? ASK[c.waiting][1] : c.state === 'pass' ? `passed · ${c.t} s` : STT[c.state];
    let dt = '', x = '';
    if (c.state === 'na') dt = c.na;
    else if (c.state === 'pass') dt = c.ok;
    else if (c.state === 'run' && !c.waiting) dt = c.run;
    if (c.state === 'pass' && c.key) x = `<div class="wz-fp"><span class="mono">${FP}</span><span class="keychip">${icon('lock')}Trusted</span></div>`;
    if (c.state === 'fail') {
      const f = c.fail;
      x = `<div class="note-err">${icon('alert')}<span><b>${esc(f.msg)}</b>${esc(f.hint)}</span>
        <button type="button" class="btn sm" data-fix>${icon('edit')}${f.fix.label}</button></div><pre class="wz-log">${logHtml(f)}</pre>`;
    }
    if (c.waiting === 'code') {
      x = `<div class="wz-ask"><p>${esc(c.ask)}</p><div class="digits wz-dg" role="group" aria-label="6-digit code">${[0, 1, 2, 3, 4, 5].map(i =>
        `<input inputmode="numeric" autocomplete="one-time-code" aria-label="Digit ${i + 1}" value="${ui.code[i] || ''}">`).join('')}</div>
        <span class="hint">Never saved · a new code each time</span></div>`;
    }
    if (c.waiting === 'push') {
      x = `<div class="wz-ask"><p>${esc(prof() ? prof().name : 'The VPN')} sent a Duo push to your phone. Approve it there.</p><span class="hint">Waiting for you · nothing to type here</span></div>`;
    }
    if (c.waiting === 'hostkey') {
      x = `<div class="wz-ask"><p>First connection to ${esc(nameOf())}. Compare this key with the one your admin gave you.</p>
        <div class="wz-fp"><span class="mono">${FP}</span></div>
        <button type="button" class="btn sm primary" data-trust>${icon('check')}Trust this key</button>
        <span class="hint">Remote Connect remembers it and warns you if it ever changes.</span></div>`;
    }
    return `<li class="tc ${st}"><span class="ci">${ic}</span><b>${esc(c.title)}</b><span class="stt">${label}</span>` +
      (dt ? `<span class="dt">${esc(dt)}</span>` : '') + (x ? `<div class="x">${x}</div>` : '') + '</li>';
  }

  function drawTest() {
    const t = ui.test;
    $('#wzTestFor').textContent = `${nameOf()} · ${resolved() || addr()}:${port()}`;
    $('#wzTestBadge').innerHTML = !t ? '<span class="badge">Not run</span>' : !t.done ? '<span class="badge warn">Testing…</span>'
      : t.ok ? `<span class="badge ok">Passed · ${t.at}</span>` : `<span class="badge err">Failed · ${t.at}</span>`;
    $('#wzRetest').disabled = ui.running;
    const list = $('#wzChecks'), a = document.activeElement;
    const keep = a && a.matches && a.matches('.wz-dg input') ? $$('.wz-dg input').indexOf(a) : -1;
    list.innerHTML = (t ? t.checks : plan().map(c => ({ ...c, state: c.na ? 'na' : 'wait' }))).map(row).join('');
    if (keep >= 0) focusDigit(keep);
  }

  function vpnHopState(t) {
    if (!t) return '';
    const s = id => (t.checks.find(c => c.id === id) || {}).state;
    if (s('vpnLogin') === 'pass') return 'up';
    if (s('vpnLogin') === 'fail' || s('vpnStart') === 'fail') return 'failed';
    if (['run', 'pass'].includes(s('vpnStart')) || s('vpnLogin') === 'run') return 'connecting';
    return 'off';
  }
  function serverDot(t) {
    if (!t) return 'off';
    const late = ['route', 'ssh', 'login', 'sftp'];
    if (t.done) return t.ok ? 'on' : late.includes(t.failAt.id) ? 'err' : 'off';
    return t.checks.some(c => late.includes(c.id) && ['run', 'pass'].includes(c.state)) ? 'wait' : 'off';
  }

  function drawPreview() {
    const p = prof(), t = ui.step === 4 ? ui.test : null, w = RC.isWin(), pt = port(), to = resolved() || 'address';
    // sub: the parts of the grey line; each part stays on one line, the line breaks between parts
    const hop = (c, ic, name, sub, end = '') => `<div class="hop" style="--c:${c}"><span class="pin">${icon(ic)}</span><span><b>${esc(name)}</b>` +
      `<small>${[].concat(sub).map(x => `<span class="nw">${esc(x)}</span>`).join(' · ')}</small></span>${end}</div>`;
    const link = (c, txt, tun) => `<div class="link${tun ? ' tun' : ''}" style="--c:${c}">${esc(txt)}</div>`;
    let h = hop('var(--muted)', 'laptop', w ? 'This PC' : 'This computer', ['192.168.1.50', w ? 'Windows 11' : 'Ubuntu 24.04']);
    if (p) {
      const c = `var(--c-${p.type})`, vs = vpnHopState(t);
      const txt = { up: `encrypted · ${proto(p) || 'tunnel up'}`, failed: 'VPN sign-in failed', connecting: 'starting · signing in',
        off: 'off · not started', '': `encrypted · ${proto(p) ? proto(p) + ' · ' : ''}starts when you connect` }[vs];
      h += link(c, txt, true);
      h += hop(c, 'shield', p.name, [p.imported ? p.file : p.gw, `login ${d.vpnUser.trim() || '—'}`],
        vs ? `<span class="st ${vs}">${{ up: 'up', failed: 'failed', connecting: '…', off: 'off' }[vs]}</span>` : '');
      h += link(c, `routes ${p.routes} · SSH port ${pt}`);
    } else if (d.route === 'vpn') {
      h += link('var(--accent)', 'through a VPN · pick a profile', true);
    } else {
      h += link('var(--c-lab)', `${ui.max < 2 ? 'route chosen in step 2' : 'your network · direct, no VPN'} · SSH port ${pt}`);
    }
    const j = d.jump && RC.srv(d.jump);
    if (j) h += hop('var(--accent)', 'server', j.id, ['jump host', `${j.user}@${j.host}`]) + link('var(--accent)', `SSH on to ${to}:${pt}`);
    h += hop(colourVar(), 'server', nameOf(), `${userOf() || 'user'}@${to}:${pt}`, `<span class="dot ${serverDot(t)}"></span>`);
    $('#wzRt').innerHTML = h;
    $('#wzRouteBadge').innerHTML = p ? badge(p.type, p.name) : d.route === 'vpn' ? badge('acc', 'VPN') : badge('lab', 'Direct');

    const notes = $('#wzNotes');
    notes.hidden = ui.step === 4;
    if (ui.step < 4) {
      const n = [];
      if (!addr()) n.push(['todo', 'globe', 'Add the IP or the hostname in step 1']);
      else if (d.route === 'vpn' && !p) n.push(['todo', 'shield', 'Pick a VPN profile or import a VPN file']);
      else if (p && p.imported) n.push(['info', 'info', `Routes are read from ${p.file} when the VPN starts`]);
      else if (p && ip4(to)) n.push(inCidr(to, p.routes) ? ['ok', 'check', `${to} is inside ${p.routes}, the VPN's routes`]
        : ['warn', 'alert', `${to} is outside ${p.name}'s routes (${p.routes}). The test shows if it can be reached.`]);
      else if (!ip()) n.push(['info', 'info', 'The hostname is looked up when you test']);
      else {
        const v = vpnFor(to);
        n.push(v ? ['warn', 'alert', `${to} is inside ${v.name}'s routes, so it may need that VPN`] : ['ok', 'check', 'Same network: the address is all it needs']);
      }
      n.push(!portOk() ? ['warn', 'alert', `${d.port.trim()} is not a port number; fix it in step 1`]
        : d.port.trim() ? ['ok', 'check', `SSH port ${d.port.trim()}, as given`] : ['info', 'info', 'SSH port 22, the default (no port given)']);
      if (p && d.factor !== 'none') {
        n.push(['info', 'key', { forti: 'FortiToken code asked at each VPN start', duo: 'Duo push approved at each VPN start',
          totp: 'Authenticator code asked at each VPN start' }[d.factor]]);
      }
      n.push(['todo', 'clock', 'All of this is tested in step 4']);
      notes.innerHTML = n.map(([c, ic, txt]) => `<li class="${c}"><span class="ci">${icon(ic)}</span><span>${esc(txt)}</span></li>`).join('');
    }

    const passed = ui.step === 4 && !!(ui.test && ui.test.done && ui.test.ok);
    $('#wzVault').hidden = passed || ui.step === 1 || (ui.step === 2 && d.route !== 'vpn');
    const ok = $('#wzOk');
    ok.hidden = !passed;
    if (passed) ok.innerHTML = okHtml();
  }

  function okHtml() {
    const p = prof(), t = ui.test, user = userOf(), name = nameOf();
    const n = t.checks.filter(c => c.state === 'pass').length, na = t.checks.filter(c => c.state === 'na').length;
    const works = '<span class="w">works</span>';
    const li = (ic, title, sub, cls = '') => `<li class="${cls}">${icon(ic)}<span><b>${title}</b><small>${esc(sub)}</small></span></li>`;
    const items = [];
    if (p) items.push(li('shield', `VPN password ${works}`, `${d.vpnUser.trim()} · ${p.name}`));
    if (d.method !== 'otp') {
      items.push(li('key', { password: `SSH password ${works}`, key: `SSH key ${works}`, keyphrase: `SSH key and passphrase ${works}` }[d.method],
        d.method === 'password' ? `${user}@${name}` : `${d.key} · ${user}@${name}`));
    }
    const ask = d.method === 'otp' ? `<p>The SSH login asks for a one-time code each time; nothing is saved for it.</p>` : '';
    return `<div class="cardh">${icon('shieldcheck')}${esc(name)} is ready to use</div>
      <p class="lead">All ${n} checks passed${na ? ` (${na} not needed)` : ''}. ${items.length ? 'These logins work:' : ''}</p>
      ${items.length ? `<ul class="wz-works">${items.join('')}</ul>` : ''}${ask}
      <p>They are sealed in the vault when you save. Server and VPN passwords have to be sent when you connect, so they can't be hashed. They're encrypted with AES-256-GCM using a key that only your password and PIN can unlock.</p>`;
  }

  function drawFoot() {
    const s = ui.step, t = ui.test, ok = !!(t && t.done && t.ok);
    $('#wzBack').disabled = s === 1;
    const next = $('#wzNext');
    next.hidden = s === 4;
    next.firstElementChild.textContent = `Next: ${['', 'Route', 'Login', 'Test'][s] || ''}`;
    $('#wzSave').hidden = $('#wzSaveGo').hidden = s !== 4;
    $('#wzSave').disabled = $('#wzSaveGo').disabled = !ok;
    $('#wzFootHint').innerHTML = s < 4 ? '<span class="kbd">Enter</span>next step'
      : !t || !t.done ? `${icon('clock')}Testing… Save unlocks when every check passes.`
        : t.ok ? `${icon('check')}Tested. Nothing is saved until you press Save.`
          : `${icon('alert')}Fix what failed, then test again. Save unlocks when the test passes.`;
  }

  function draw() { drawSteps(); drawHead(); drawSwatches(); drawRouteStep(); drawLoginStep(); drawTest(); drawPreview(); drawFoot(); }

  /* ---------- form values ---------- */
  function setEye(b, show) {
    const inp = document.getElementById(b.dataset.eye);
    if (!inp) return;
    inp.type = show ? 'text' : 'password';
    b.innerHTML = icon(show ? 'eyeoff' : 'eye');
    const what = (b.getAttribute('aria-label') || 'Show password').replace(/^(Show|Hide) /, '');
    b.title = `${show ? 'Hide' : 'Show'} ${what}`;
    b.setAttribute('aria-label', b.title);
  }
  function fill() {
    $('#f-jump').innerHTML = '<option value="">None · go straight there</option>' +
      RC.SERVERS.filter(s => s.id !== nameOf()).map(s => `<option value="${s.id}">${s.id} · ${s.user}@${s.host}</option>`).join('');
    $$('#wzForm [data-k]').forEach(el => { el.value = d[el.dataset.k] ?? ''; });
    $$('#wzForm [data-eye]').forEach(b => setEye(b, false));
    $('#wzJump').open = !!d.jump;
    $('#wzMore').open = !!(d.start || d.cmd || d.keep !== '30' || d.prompt !== 'none' || d.legacy);
  }
  function changed(k) {
    if (k === 'vpnUser' || k === 'vpnPass' || k === 'vpn') ui.vpnBad = false;
    if (k === 'ip' || k === 'host') ui.trusted = false;
    if (!ui.running && !COSMETIC.includes(k)) ui.test = null;
  }

  /* ---------- errors next to the field ---------- */
  const target = f => $(`#wzForm [data-f="${f}"]`);
  function mark(f, msg) {
    const el = target(f);
    if (!el) return;
    el.classList.add('bad');
    if (f === 'either') { el.textContent = msg; return; }
    let m = el.querySelector(':scope > .err-msg');
    if (!msg) { if (m) m.remove(); return; }
    if (!m) { el.insertAdjacentHTML('beforeend', '<p class="err-msg" role="alert"></p>'); m = el.lastElementChild; }
    m.textContent = msg;
  }
  function unmark(f) {
    const el = target(f);
    if (!el || !el.classList.contains('bad')) return;
    el.classList.remove('bad');
    if (f === 'either') { el.textContent = EITHER; return; }
    const m = el.querySelector(':scope > .err-msg');
    if (m) m.remove();
  }
  const clearAll = () => $$('#wzForm [data-f].bad').forEach(el => unmark(el.dataset.f));
  function showErrors(list) {
    list.forEach(([f, msg]) => mark(f, msg));
    const first = list.map(([f]) => target(f)).find(el => el && el.querySelector('input, select, button'));
    if (first) first.querySelector('input, select, button').focus();
  }
  function validate(n) {
    const e = [];
    if (n === 1) {
      if (!ip() && !hostname()) e.push(['ip', ''], ['host', ''], ['either', 'Enter the IP address, the hostname, or both.']);
      if (ip() && !ip4(ip()) && !ip6(ip())) e.push(['ip', 'This is not an IP address. Example: 10.20.1.5']);
      if (hostname() && !HOST_RE.test(hostname())) e.push(['host', 'Use letters, digits, dots and dashes. Example: db-primary.client.internal']);
      if (!portOk()) e.push(['port', 'A port is a number from 1 to 65535. Leave it empty to use 22.']);
    } else if (n === 2 && d.route === 'vpn') {
      if (!prof()) e.push(['vpn', 'Pick a VPN profile, or import a VPN file.']);
      if (!d.vpnUser.trim()) e.push(['vpnUser', 'Enter the VPN user ID for this server.']);
      if (!d.vpnPass) e.push(['vpnPass', 'Enter the VPN password for this ID.']);
    } else if (n === 3) {
      if (!userOf()) e.push(['user', 'Enter the user you log in with, for example ops.']);
      if (d.method === 'password' && !d.pass) e.push(['pass', 'Enter the password, or pick another sign-in method.']);
      if (d.method === 'keyphrase' && !d.phrase) e.push(['phrase', 'Enter the passphrase of this key.']);
    }
    return e;
  }

  /* ---------- steps, hash and the test run ---------- */
  function hashNow() {
    if (ui.step < 4) return ['', '', 'route', 'login'][ui.step];
    const t = ui.test;
    return t && t.done ? (t.ok ? 'test-ok' : 'test-error') : RC.state();
  }
  const markPv = h => $$('.pv .pvst a').forEach(a => a.classList.toggle('on', a.getAttribute('href') === '#' + h));
  function setHash(h) {
    if (RC.state() !== h) history.replaceState(null, '', location.pathname + location.search + (h ? '#' + h : ''));
    markPv(h);
  }
  function stopTest() {
    if (!ui.running) return;
    ui.run++;
    Object.assign(ui, { running: false, waiter: null, test: null });
  }
  function goStep(n, focus = true) {
    if (n !== 4) stopTest();
    ui.step = n;
    ui.max = Math.max(ui.max, n);
    draw();
    $('#wzForm').scrollTop = 0;
    setHash(hashNow());
    if (focus && n < 4) {
      const f = $(`.wz-step[data-step="${n}"]`).querySelector('input:not([type=file]), select, .wz-way');
      if (f) f.focus({ preventScroll: true });
    }
  }
  function next() {
    if (ui.step >= 4) return;
    const e = validate(ui.step);
    if (e.length) { showErrors(e); return; }
    if (ui.step < 3) { goStep(ui.step + 1); return; }
    goStep(4);
    if (!(ui.test && ui.test.done && ui.test.ok)) runTest();
  }
  const back = () => { if (ui.step > 1) goStep(ui.step - 1); };
  function jump(n) {
    if (n === ui.step || n > ui.max) return;
    for (let k = ui.step; k < n; k++) {
      const e = validate(k);
      if (e.length) { if (k !== ui.step) goStep(k, false); showErrors(e); return; }
    }
    goStep(n);
    if (n === 4 && !ui.test) runTest();
  }
  function fixIt() {
    const t = ui.test;
    if (!t || !t.failAt) return;
    const fx = t.failAt.fail.fix;
    goStep(fx.step, false);
    clearAll();
    fx.fields.forEach((f, i) => mark(f, i === fx.fields.length - 1 ? fx.msg : ''));
    const el = fx.focus ? document.getElementById(fx.focus) : (target(fx.fields[0]) || document).querySelector('input, select, button');
    if (el) {
      el.focus();
      if (el.select) el.select();
      el.scrollIntoView({ block: 'nearest' });
    }
  }
  const resolveWait = () => { const w = ui.waiter; if (w) { ui.waiter = null; w(); } };
  async function runTest() {
    const my = ++ui.run;
    const checks = plan().map(c => ({ ...c, state: c.na ? 'na' : 'wait' }));
    ui.test = { checks, done: false, ok: false, failAt: null, at: '' };
    ui.running = true;
    ui.code = [];
    draw();
    for (const c of checks) {
      if (c.state === 'na') continue;
      c.state = 'run';
      draw();
      await sleep(220 + c.t * 200);
      if (my !== ui.run) return;
      if (c.pause) {
        c.waiting = c.pause;
        ui.code = [];
        draw();
        if (c.pause === 'code') focusDigit(0);
        await new Promise(res => {
          ui.waiter = res;
          if (c.pause === 'push') setTimeout(() => { if (ui.waiter === res) resolveWait(); }, 1900);
        });
        if (my !== ui.run) return;
        c.waiting = '';
        draw();
        await sleep(450);
        if (my !== ui.run) return;
      }
      if (c.fail) {
        c.state = 'fail';
        ui.test.failAt = c;
        checks.forEach(x => { if (x.state === 'wait') x.state = 'skip'; });
        break;
      }
      c.state = 'pass';
    }
    Object.assign(ui.test, { done: true, ok: !ui.test.failAt, at: 'just now' });
    Object.assign(ui, { running: false, waiter: null });
    draw();
    setHash(hashNow());
  }
  function save(go) {
    const t = ui.test;
    if (!(t && t.done && t.ok)) return;
    $('#wzSave').disabled = $('#wzSaveGo').disabled = true;
    $('#wzFootHint').innerHTML = `${icon('check')}Saved · ${go ? 'connecting…' : 'opening Servers…'}`;
    RC.toast(go ? `${nameOf()} saved · connecting…` : `${nameOf()} saved · it is in Servers now`, 'ok');
    setTimeout(() => { location.href = go ? 'connect.html' : 'servers.html'; }, 1200);
  }

  /* ---------- the code boxes (FortiToken, authenticator, one-time code) ---------- */
  function focusDigit(i) { const el = $$('.wz-dg input')[i]; if (el) el.focus(); }
  function fillDigits(el, digits) {
    const ins = $$('.wz-dg input');
    let i = ins.indexOf(el);
    if (i < 0) return;
    if (!digits) { el.value = ''; ui.code[i] = ''; return; }
    for (const ch of digits.slice(0, 6 - i)) { ins[i].value = ch; ui.code[i] = ch; i++; }
    if (ins.every(x => x.value)) { ins.forEach(x => x.blur()); setTimeout(resolveWait, 250); }
    else focusDigit(Math.min(i, 5));
  }

  /* ---------- choices ---------- */
  const focusSel = s => { const el = $(s); if (el) el.focus({ preventScroll: true }); };
  function setRoute(r) {
    if (d.route !== r) {
      d.route = r;
      if (r === 'vpn' && !d.vpn) {
        const v = ip4(resolved()) && vpnFor(resolved());
        if (v) { d.vpn = v.id; d.factor = FACTOR_FOR[v.type]; $('#f-factor').value = d.factor; }
      }
      changed('route');
    }
    unmark('route');
    draw();
    focusSel(`[data-route="${r}"]`);
  }
  function setVpn(id) {
    const p = profiles().find(x => x.id === id);
    if (!p) return;
    if (d.vpn !== id || d.route !== 'vpn') {
      d.route = 'vpn';
      d.vpn = id;
      d.factor = FACTOR_FOR[p.type];
      $('#f-factor').value = d.factor;
      changed('vpn');
    }
    unmark('vpn');
    draw();
    focusSel(`[data-vpn="${id}"]`);
  }
  function setMethod(m) {
    if (d.method !== m) { d.method = m; changed('method'); unmark('pass'); unmark('phrase'); }
    draw();
    focusSel(`#wzSeg [data-m="${m}"]`);
  }

  /* ---------- states from the hash ---------- */
  function applyPreset(h) {
    const key = h in PRESETS ? h : '';
    const p = PRESETS[key];
    ui.run++;
    d = { ...BASE, ...p.data };
    Object.assign(ui, { step: p.step, max: p.step, running: false, waiter: null, code: [], trusted: !!p.trusted, vpnBad: !!p.vpnBad, imported: [], test: null });
    if (p.at) ui.test = instant(p.at);
    clearAll();
    fill();
    draw();
    markPv(key);
    $('#wzForm').scrollTop = 0;
  }

  /* ---------- events ---------- */
  document.addEventListener('input', e => {
    const el = e.target;
    if (el.matches('.wz-dg input')) { fillDigits(el, el.value.replace(/\D/g, '')); return; }
    const k = el.dataset && el.dataset.k;
    if (!k || !(k in d) || !el.closest('#wzForm')) return;
    d[k] = el.value;
    changed(k);
    const f = el.closest('[data-f]');
    if (f) unmark(f.dataset.f);
    if (k === 'ip' || k === 'host') ['ip', 'host', 'either'].forEach(unmark);
    if (k === 'vpnUser' || k === 'vpnPass') ['vpnUser', 'vpnPass'].forEach(unmark);
    draw();
  });
  document.addEventListener('paste', e => {
    if (!e.target.matches || !e.target.matches('.wz-dg input')) return;
    e.preventDefault();
    fillDigits(e.target, (e.clipboardData.getData('text') || '').replace(/\D/g, ''));
  });
  document.addEventListener('focusin', e => { if (e.target.matches && e.target.matches('.wz-dg input')) e.target.select(); });
  document.addEventListener('click', e => {
    const t = e.target.closest('button, [data-go], #wzSeg > span, .pv .pvst a');
    if (!t) return;
    if (t.matches('.pv .pvst a')) {
      const h = t.getAttribute('href').slice(1);
      if (h === RC.state()) { e.preventDefault(); applyPreset(h); }
      return;
    }
    if (t.dataset.go) { jump(+t.dataset.go); return; }
    if (t.dataset.m) { setMethod(t.dataset.m); return; }
    if (t.dataset.route) { setRoute(t.dataset.route); return; }
    if (t.dataset.vpn) { setVpn(t.dataset.vpn); return; }
    if (t.dataset.sw) { d.color = t.dataset.sw; draw(); focusSel(`[data-sw="${d.color}"]`); return; }
    if (t.dataset.eye) { setEye(t, document.getElementById(t.dataset.eye).type === 'password'); return; }
    if (t.hasAttribute('data-fix')) { fixIt(); return; }
    if (t.hasAttribute('data-trust')) { ui.trusted = true; resolveWait(); return; }
    switch (t.id) {
      case 'wzImport': $('#wzFile').click(); break;
      case 'wzLegacy': d.legacy = !d.legacy; changed('legacy'); draw(); break;
      case 'wzNext': next(); break;
      case 'wzBack': back(); break;
      case 'wzRetest': runTest(); break;
      case 'wzSave': save(false); break;
      case 'wzSaveGo': save(true); break;
      default: break;
    }
  });
  document.addEventListener('keydown', e => {
    const el = e.target;
    if (!el.matches) return;
    if (el.matches('.wz-dg input')) {
      if (e.key === 'Backspace' && !el.value) {
        const ins = $$('.wz-dg input'), i = ins.indexOf(el);
        if (i > 0) { ins[i - 1].value = ''; ui.code[i - 1] = ''; ins[i - 1].focus(); e.preventDefault(); }
      }
      return;
    }
    if (el.matches('#wzSeg > span') && (e.key === 'ArrowRight' || e.key === 'ArrowLeft')) {
      const ms = Object.keys(METHOD), i = ms.indexOf(d.method);
      setMethod(ms[(i + (e.key === 'ArrowRight' ? 1 : ms.length - 1)) % ms.length]);
      e.preventDefault();
      return;
    }
    if ((e.key === 'Enter' || e.key === ' ') && el.matches('[data-go], #wzSeg > span')) { e.preventDefault(); el.click(); return; }
    if (e.key === 'Enter' && ui.step < 4 && el.closest('#wzForm') && el.matches('input:not([type=file])')) { e.preventDefault(); next(); }
  });
  $('#wzFile').addEventListener('change', e => {
    const f = e.target.files && e.target.files[0];
    e.target.value = '';
    if (!f) return;
    const type = { ovpn: 'ovpn', xml: 'cisco', conf: 'forti' }[(f.name.split('.').pop() || '').toLowerCase()];
    if (!type) { RC.toast(`${f.name} is not a VPN file (.ovpn, .xml or .conf)`, 'warn'); return; }
    const id = 'imp-' + (ui.imported.length + 1);
    ui.imported.push({ id, name: f.name.replace(/\.[^.]+$/, ''), type, kind: KIND[type], file: f.name, gw: 'gateway from the file', routes: 'from the file', proto: '', imported: true });
    setVpn(id);
    RC.toast(`Imported ${f.name} · ${KIND[type]}`, 'ok');
  });
  addEventListener('hashchange', () => applyPreset(RC.state()));
  document.addEventListener('rc:render', draw);

  applyPreset(RC.state());
})();
