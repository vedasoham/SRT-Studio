/* Remote Connect — fused template v2: window chrome and shared parts.
   A page sets <body data-page="id"> (and data-chrome="auth" on the start-up pages) and puts its content in
   .stage > .window > .body. Load order: pages.js, ../assets/mock.js, [notes.js], [workspace.js], shell.js, [page script].
   This script:
   - fills [data-include] blocks (built in: auth-brand; other scripts add theirs to window.RC_INCLUDES before it runs),
   - registers renderers for data-render="tabs | conn | route | osseg | telemetry",
   - adds the top bar, the left rail and the status bar (a page can bring its own <footer class="statusbar soft">,
     or set data-status="none" on body),
   - adds the preview bar (outside the mock window): page states, screen size, theme and platform,
   - lays the window out for the chosen screen size, interface size and accent colour.
   Pages read their state with RC.state() (the #hash). Changing the hash reloads the page,
   unless the page sets window.RC_HASH_LIVE = true and handles 'hashchange' itself.
   After each render mock.js fires 'rc:render' on document; once, after the first render, 'rc:ready'. */
(() => {
  const RC = window.RC;
  const PAGES = window.RC_PAGES || [];
  const { SERVERS, icon, badge, typeOf, vpnById, portOf } = RC;
  const root = document.documentElement;
  const body = document.body;
  const page = body.dataset.page;
  if (!page) return;
  const auth = body.dataset.chrome === 'auth';
  const isWin = () => root.dataset.os === 'windows';
  const srv = id => SERVERS.find(s => s.id === id);
  const params = new URLSearchParams(location.search);
  const store = {
    get: k => { try { return localStorage.getItem(k); } catch { return null; } },
    set: (k, v) => { try { localStorage.setItem(k, v); return true; } catch { return false; } },
  };
  const esc = t => String(t).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  Object.assign(RC, { store, srv, esc, PAGES, state: () => decodeURIComponent(location.hash.replace(/^#/, '')) });

  // the mock-up's clock: Thursday, Dec 17 2026, 18:42 when the page opens, then it runs
  const T0 = Date.now(), MOCK0 = new Date(2026, 11, 17, 18, 42, 0).getTime();
  RC.now = () => new Date(MOCK0 + (Date.now() - T0));
  RC.signinDaysLeft = () => (store.get('rc-signin-days') === '3' ? 2 : 3);

  root.dataset.accent = params.get('accent') || store.get('rc-accent') || 'lavender';
  RC.setAccent = a => { root.dataset.accent = a; store.set('rc-accent', a); };

  /* ---------- shared blocks, filled before the renderers run ---------- */
  const ART = `<svg class="art" viewBox="0 0 420 220" role="img" aria-label="A terminal joined to a server through a locked tunnel">
    <rect x="12" y="24" width="216" height="150" rx="16" style="fill:var(--surface);stroke:var(--border)"/>
    <circle cx="32" cy="43" r="4.5" style="fill:var(--c-forti)"/><circle cx="46" cy="43" r="4.5" style="fill:var(--c-ovpn)"/><circle cx="60" cy="43" r="4.5" style="fill:var(--c-lab)"/>
    <rect x="30" y="64" width="70" height="9" rx="4.5" style="fill:var(--c-lab)"/><rect x="106" y="64" width="92" height="9" rx="4.5" style="fill:var(--surface-3)"/>
    <rect x="30" y="84" width="124" height="9" rx="4.5" style="fill:var(--surface-3)"/>
    <rect x="30" y="104" width="54" height="9" rx="4.5" style="fill:var(--c-cisco)"/><rect x="90" y="104" width="80" height="9" rx="4.5" style="fill:var(--surface-3)"/>
    <rect x="30" y="124" width="98" height="9" rx="4.5" style="fill:var(--accent);opacity:.6"/>
    <rect x="30" y="144" width="11" height="15" rx="2" style="fill:var(--text);opacity:.5"/>
    <path d="M228 150 C 262 150, 270 134, 304 134" style="fill:none;stroke:var(--c-ovpn);stroke-width:4;stroke-dasharray:2 9;stroke-linecap:round"/>
    <g transform="translate(234 16)"><path d="M36 0 l32 13 v23 c0 21-14 36-32 42 c-18-6-32-21-32-42 v-23z" style="fill:var(--accent-soft);stroke:var(--accent);stroke-width:3"/>
      <path d="M22 38 l10 10 18-20" style="fill:none;stroke:var(--accent-text);stroke-width:5;stroke-linecap:round;stroke-linejoin:round"/></g>
    <g transform="translate(304 116)"><rect width="104" height="36" rx="9" style="fill:var(--surface);stroke:var(--border)"/><rect y="44" width="104" height="36" rx="9" style="fill:var(--surface);stroke:var(--border)"/>
      <circle cx="18" cy="18" r="4.5" style="fill:var(--c-lab)"/><circle cx="18" cy="62" r="4.5" style="fill:var(--c-lab)"/>
      <rect x="34" y="14" width="54" height="8" rx="4" style="fill:var(--surface-3)"/><rect x="34" y="58" width="42" height="8" rx="4" style="fill:var(--surface-3)"/></g>
  </svg>`;
  const INCLUDES = Object.assign({
    // left half of the start-up pages
    'auth-brand': a => `<aside class="auth-brand">
      <div class="logo"><span class="appicon">${icon('terminal')}</span>Remote Connect</div>
      <h2>${a.title || 'Your servers, behind a lock only you can open.'}</h2>
      ${ART}
      <ul class="pts">
        <li>${icon('lock')}<span><b>PIN at every start, password every 4 days.</b><br>Without them nothing opens.</span></li>
        <li>${icon('shieldcheck')}<span><b>Logins sealed in a vault.</b><br>Encrypted with AES-256-GCM. A password reset keeps them.</span></li>
        <li>${icon('mail')}<span><b>Password reset only through your email.</b><br>After your 2 security questions or your printed code. Each link works once.</span></li>
      </ul>
    </aside>`,
  }, window.RC_INCLUDES || {});
  document.querySelectorAll('[data-include]').forEach(el => {
    const f = INCLUDES[el.dataset.include];
    if (f) el.outerHTML = f(el.dataset);
    else console.warn('Remote Connect mock-up: no include named', el.dataset.include);
  });

  /* ---------- renderers ---------- */
  const EXTRA = window.RC_EXTRA = window.RC_EXTRA || {};
  const TABS = ['aws-prod', 'lab-gpu-01', 'hpc-cluster'];

  // open sessions as colour-coded tabs; data-add appends one that is still connecting; + opens Quick connect
  EXTRA.tabs = el => {
    const add = el.dataset.add;
    const list = add ? TABS.concat(add) : TABS;
    el.innerHTML = list.map(id => {
      const s = srv(id), t = typeOf(s);
      const busy = id === add ? '<span class="busy">connecting…</span>' : s.state === 'wait' ? '<span class="dot wait" title="VPN sign-in needed"></span>' : '';
      return `<span class="ctab${id === el.dataset.active ? ' active' : ''}" style="--c:var(--c-${t})" title="${s.user}@${s.host}:${portOf(s)}">
        <span class="cdot"></span><span class="nm">${id}</span>${t === 'lab' ? '' : badge(t)}${busy}<span class="x" title="Close tab">${icon('x')}</span></span>`;
    }).join('') + `<a class="iconbtn sm" href="palette.html" title="New session (Ctrl+T)">${icon('plus')}</a>`;
  };

  // who you are logged in as, where, and through which route (terminal header, files header)
  EXTRA.conn = el => {
    const s = srv(el.dataset.host), t = typeOf(s), v = s.vpn && vpnById(s.vpn);
    const chip = el.dataset.state === 'connecting'
      ? `<span class="keychip warn">${icon('clock')}Connecting</span>`
      : `<span class="keychip" title="The server's host key matches the saved one">${icon('lock')}Host key verified</span>`;
    const via = v ? badge(t, v.name) + (v.state === 'up' ? `<span class="at">${v.ping} ms</span>` : '') : badge('lab', 'Lab network');
    el.classList.add('conn');
    el.innerHTML = `${el.dataset.chip === 'no' ? '' : chip}<span class="who">${s.user}@${s.id}</span><span class="at">${s.host}:${portOf(s)}</span>${via}`;
  };

  // the route to a server as hops: this computer → VPN (with this server's own VPN login) → server
  EXTRA.route = el => {
    const s = srv(el.dataset.host), t = typeOf(s);
    const v = s.vpn && vpnById(s.vpn);
    const hop = (c, ic, name, sub, end = '') =>
      `<div class="hop" style="--c:${c}"><span class="pin">${icon(ic)}</span><span><b>${name}</b><small>${sub}</small></span>${end}</div>`;
    const link = (c, txt, tun) => `<div class="link${tun ? ' tun' : ''}" style="--c:${c}">${txt}</div>`;
    let h = hop('var(--muted)', 'laptop', isWin() ? 'This PC' : 'This computer', `192.168.1.50 · ${isWin() ? 'Windows 11' : 'Ubuntu 24.04'}`);
    if (v) {
      const c = `var(--c-${v.type})`;
      const state = el.dataset.vpn || v.state;
      const txt = { up: `encrypted · ${v.proto.split(' · ')[1]} · ${v.ping} ms`, login: 'sign-in needed first',
        off: 'off · starts when you connect', connecting: 'connecting · waiting for your code', failed: 'VPN sign-in failed' }[state];
      const st = { up: 'up', login: 'sign in', off: 'off', connecting: '…', failed: 'failed' }[state];
      h += link(c, txt, true) + hop(c, 'shield', v.name, `${v.gw} · login ${s.vpnId}`, `<span class="st ${state}">${st}</span>`);
      h += link(c, `routes ${v.routes} · SSH port ${portOf(s)}`);
    } else {
      h += link('var(--c-lab)', `lab network · direct, no VPN · SSH port ${portOf(s)}`);
    }
    h += hop(`var(--c-${t})`, 'server', s.id, `${s.user}@${s.host}:${portOf(s)}`, `<span class="dot ${el.dataset.dot || s.state}"></span>`);
    el.classList.add('rt');
    el.innerHTML = h;
  };

  // a segmented control that shows the current platform
  EXTRA.osseg = el => el.querySelectorAll('[data-os-on]').forEach(x => x.classList.toggle('on', x.dataset.osOn === root.dataset.os));

  /* live load of a server, or of this computer (data-host="local").
     data-items: any of cpu, mem, disk, net, gpu, sys (default cpu,mem,disk,net). Cards wrap to the space they get. */
  const TELE = {
    'aws-prod': { os: 'Ubuntu 22.04', up: '41 days', cores: '16 vCPU · AMD EPYC', cpu: 31, load: '2.41 · 1.98 · 1.75', mem: [22, 64], swap: '0 of 4 GB',
      disks: [['/data', 357, 500], ['/', 41, 100]], net: [3.2, 0.4], ping: 28, users: 2, seed: 3 },
    'staging-api': { os: 'Ubuntu 22.04', up: '9 days', cores: '8 vCPU', cpu: 4, load: '0.12 · 0.10 · 0.08', mem: [5.1, 32], swap: '0 of 2 GB',
      disks: [['/', 22, 100]], net: [0.1, 0.0], ping: 30, users: 0, seed: 5 },
    'lab-gpu-01': { os: 'Ubuntu 22.04', up: '12 days', cores: '32 cores · Threadripper', cpu: 64, load: '18.2 · 17.9 · 17.1', mem: [118, 256], swap: '0 of 8 GB',
      disks: [['/home', 2.1, 3.8, 'TB'], ['/', 88, 200]], net: [0.8, 12.4], ping: 1, users: 3, seed: 7,
      gpus: [['GPU 0 · RTX A6000', 87, 64, '38.2 / 48 GB'], ['GPU 1 · RTX A6000', 84, 62, '36.0 / 48 GB']] },
    'lab-gpu-02': { os: 'Ubuntu 22.04', up: '12 days', cores: '32 cores · Threadripper', cpu: 71, load: '20.4 · 19.8 · 19.6', mem: [131, 256], swap: '0 of 8 GB',
      disks: [['/home', 3.4, 3.8, 'TB'], ['/', 95, 200]], net: [0.3, 0.2], ping: 1, users: 1, seed: 9,
      gpus: [['GPU 0 · RTX A6000', 92, 69, '41.0 / 48 GB'], ['GPU 1 · RTX A6000', 88, 66, '40.2 / 48 GB']] },
    'hpc-cluster': { os: 'Rocky Linux 9', up: '64 days', cores: '64 cores · login node', cpu: 12, load: '6.1 · 5.8 · 5.9', mem: [41, 512], swap: '0 of 16 GB',
      disks: [['/scratch', 61, 100, 'TB'], ['/home/me', 38, 50]], net: [1.1, 0.2], ping: 41, users: 57, seed: 13 },
    'client-db': { os: 'Ubuntu 22.04', up: '26 days', cores: '8 vCPU · Xeon Gold', cpu: 9, load: '0.42 · 0.38 · 0.35', mem: [21.4, 32], swap: '0 of 4 GB',
      disks: [['/var/lib/postgresql', 0.62, 1, 'TB'], ['/', 18, 100]], net: [0.4, 0.1], ping: 22, users: 1, seed: 17 },
    local: { os: 'Ubuntu 24.04', winos: 'Windows 11', up: '3 days', cores: '16 threads · Ryzen 7', cpu: 12, load: '1.10 · 0.94 · 0.88', mem: [9.4, 32], swap: '0 of 8 GB',
      disks: [['/home', 212, 512]], windisks: [['C:', 182, 476], ['D:', 612, 931]], net: [0.6, 18.6], ping: 0, users: 1, seed: 11 },
  };
  RC.TELE = TELE;
  // a gentle, repeatable wave for sparklines (same picture on every load)
  const series = (seed, n, last, amp) => {
    const out = [];
    let x = seed * 7919 % 233280;
    for (let k = 0; k < n; k++) {
      x = (x * 9301 + 49297) % 233280;
      const v = last + Math.sin((k + seed) / 2.1) * amp * 0.55 + (x / 233280 - 0.5) * amp - (n - 1 - k) * 0;
      out.push(Math.max(3, Math.min(97, v)));
    }
    out[n - 1] = Math.max(3, Math.min(97, last));
    return out;
  };
  const sparkD = (vals, close) => {
    const d = vals.map((v, k) => `${k ? 'L' : 'M'}${(k * 120 / (vals.length - 1)).toFixed(1)} ${(38 - v * 0.34).toFixed(1)}`).join(' ');
    return close ? d + ' L120 40 L0 40Z' : d;
  };
  const spark = (a, b) => `<svg class="spark" viewBox="0 0 120 40" preserveAspectRatio="none" aria-hidden="true">
    <path class="a" d="${sparkD(a, true)}"/><path class="l" d="${sparkD(a)}"/>${b ? `<path class="l2" d="${sparkD(b)}"/>` : ''}</svg>`;
  const pct = (u, t) => Math.round(u / t * 100);
  const bar = (p, hot) => `<span class="bar${hot ? ' hot' : ''}"><i style="width:${p}%"></i></span>`;
  RC.spark = spark;
  RC.series = series;

  EXTRA.telemetry = el => {
    const id = el.dataset.host || 'aws-prod';
    const d = TELE[id] || TELE['aws-prod'];
    const local = id === 'local';
    const items = (el.dataset.items || 'cpu,mem,disk,net').split(',').map(x => x.trim());
    const card = (m, ic, title, big, inner, sub) => `<div class="tcard2" style="--m:var(--m-${m})">
      <div class="th">${icon(ic)}${title}<span class="big">${big}</span></div>${inner}${sub ? `<div class="tsub">${sub}</div>` : ''}</div>`;
    const disks = local && isWin() ? d.windisks : d.disks;
    const parts = {
      cpu: () => card('cpu', 'cpu', 'CPU', `${d.cpu}%`, spark(series(d.seed, 24, d.cpu, 18)), `${d.cores} · load ${d.load}`),
      mem: () => card('mem', 'memory', local ? 'Memory (RAM)' : 'Memory', `${d.mem[0]} / ${d.mem[1]} GB`,
        bar(pct(d.mem[0], d.mem[1]), pct(d.mem[0], d.mem[1]) > 85), `${pct(d.mem[0], d.mem[1])}% used · swap ${d.swap}`),
      disk: () => {
        const free = disks.map(([m, u, t, unit = 'GB']) => `${+(t - u).toFixed(1)} ${unit} free on ${m}`)[0];
        return card('disk', 'hdd', 'Disk space', `${pct(disks[0][1], disks[0][2])}%`,
          disks.map(([m, u, t, unit = 'GB']) => `<div class="tline"><span class="mono">${m}</span>${bar(pct(u, t), pct(u, t) > 85)}<span class="v">${u} / ${t} ${unit}</span></div>`).join(''),
          free);
      },
      net: () => card('net', 'activity', 'Network', `↓ ${d.net[0]} MB/s`, spark(series(d.seed + 2, 24, Math.min(90, d.net[0] * 9 + 8), 14), series(d.seed + 5, 24, Math.min(90, d.net[1] * 4 + 6), 8)),
        `↑ ${d.net[1]} MB/s${local ? ' · this computer' : d.ping > 1 ? ` · VPN ${d.ping} ms` : ' · lab network 1 ms'}`),
      gpu: () => d.gpus ? card('gpu', 'box', 'GPU', `${Math.round(d.gpus.reduce((s, g) => s + g[1], 0) / d.gpus.length)}%`,
        d.gpus.map(([n, u, temp, vram]) => `<div class="tline"><span>${n.split(' · ')[0]}</span>${bar(u, u > 90)}<span class="v">${u}% · ${temp}°C</span></div>`).join(''),
        `${d.gpus.length}× ${d.gpus[0][0].split(' · ')[1]} · memory ${d.gpus[0][3]}`) : '',
      sys: () => card('cpu', 'info', 'System', '', `<div class="tline"><span>${local && isWin() ? d.winos : d.os}</span><span></span><span class="v">up ${d.up}</span></div>
        <div class="tline"><span>${d.cores.split(' · ')[0]}</span><span></span><span class="v">${d.users} user${d.users === 1 ? '' : 's'} logged in</span></div>`, ''),
    };
    el.classList.add('tele');
    el.innerHTML = items.map(k => (parts[k] ? parts[k]() : '')).join('');
  };

  /* ---------- small helpers for pages ---------- */
  RC.toast = (text, kind = 'ok') => {
    const w = document.querySelector('.window');
    if (!w) return;
    let box = w.querySelector('.toasts');
    if (!box) { w.insertAdjacentHTML('beforeend', '<div class="toasts" aria-live="polite"></div>'); box = w.querySelector('.toasts'); }
    box.insertAdjacentHTML('beforeend', `<div class="toast ${kind}">${icon(kind === 'ok' ? 'check' : kind === 'warn' ? 'alert' : 'info')}${esc(text)}</div>`);
    const t = box.lastElementChild;
    setTimeout(() => t.remove(), 2600);
  };

  /* ---------- window chrome ---------- */
  const win = document.querySelector('.window');
  win.insertAdjacentHTML('afterbegin', auth
    ? `<header class="titlebar"><div class="tb-title"><span class="apptitle">Remote Connect</span></div><div class="tb-end"></div><div class="winctl"></div></header>`
    : `<header class="titlebar">
    <div class="tb-start"><span class="iconbtn" title="Menu"><i data-icon="menu"></i></span></div>
    <div class="tb-title"><span class="appname">Remote Connect</span><a class="cmdc" href="palette.html"><i data-icon="search"></i>Search servers, files and actions<span class="kbd">Ctrl+P</span></a></div>
    <div class="tb-end"><span class="iconbtn" title="Notifications"><i data-icon="bell"></i></span>
      <a class="iconbtn" href="pin.html" title="Lock now (Ctrl+Shift+L)"><i data-icon="lock"></i></a>
      <a class="avatar" href="settings.html" title="Account: you@example.com">Y</a></div>
    <div class="winctl"></div>
  </header>`);

  if (!auth) {
    const RAIL = [
      ['sessions', 'terminal', 'Sessions', ['palette', 'connect']],
      ['files', 'folder', 'Files', [], '3'],
      ['servers', 'server', 'Servers', ['server-new']],
      ['tunnels', 'shield', 'VPN', [], '1', 'warn'],
      ['keys', 'key', 'Keys'],
      null,
      ['settings', 'sliders', 'Settings'],
    ];
    win.querySelector('.body').insertAdjacentHTML('afterbegin', '<nav class="rail" aria-label="Pages">' + RAIL.map(r => {
      if (!r) return '<span class="grow"></span>';
      const [id, ic, label, also = [], n, cls = ''] = r;
      const on = id === page || also.includes(page);
      const full = (PAGES.find(p => p.id === id) || {}).name || label;
      return `<a href="${id}.html" class="${on ? 'on' : ''}" title="${full}"${on ? ' aria-current="page"' : ''}><i data-icon="${ic}"></i><span class="lbl">${label}</span>${n ? `<span class="n ${cls}">${n}</span>` : ''}</a>`;
    }).join('') + '</nav>');

    if (body.dataset.status !== 'none' && !win.querySelector('.statusbar')) {
      win.insertAdjacentHTML('beforeend', `<footer class="statusbar soft">
        <span class="item"><i data-icon="upload"></i><b>resnet50_v2.pt</b> → aws-prod</span>
        <span class="bar" style="width:110px"><i style="width:37%"></i></span>
        <span class="item">37% · 18.6 MB/s</span>
        <span class="sep"></span><a class="item hide-s" href="files.html#queue" title="Files › Queue &amp; history">Queued 1 · Paused 1 · Done 4</a>
        <span class="end">
          <span class="item"><span class="dot on"></span>Corp OpenVPN · 28 ms</span>
          <span class="item hide-s"><span class="dot wait"></span>Campus Cisco · sign in</span>
          <span class="item"><i data-icon="lock"></i>Signed in · ${RC.signinDaysLeft()} days left</span>
        </span>
      </footer>`);
    }
  }

  /* ---------- preview bar (outside the mock window) ---------- */
  const i = Math.max(0, PAGES.findIndex(p => p.id === page));
  const P = PAGES[i] || { name: page, desc: '', states: [] };
  const prev = PAGES[(i + PAGES.length - 1) % PAGES.length] || P;
  const next = PAGES[(i + 1) % PAGES.length] || P;
  const cur = RC.state();
  const states = (P.states || []).length > 1
    ? `<span class="pvst">${P.states.map(s => `<a href="#${s.hash}" class="${s.hash === cur ? 'on' : ''}">${s.name}</a>`).join('')}</span>` : '';
  const SCREENS = [['fit', 'Fit window'], ['1280x720', '1280 × 720'], ['1366x768', '1366 × 768'], ['1440x900', '1440 × 900'],
    ['1920x1080', '1920 × 1080'], ['2560x1440', '2560 × 1440']];
  const screen = () => params.get('screen') || store.get('rc-screen') || 'fit';
  body.insertAdjacentHTML('afterbegin', `<nav class="pv">
    <a href="../index.html"><i data-icon="grid"></i> All pages</a>
    <a href="${prev.id}.html" title="${esc(prev.name)}"><i data-icon="chevleft"></i></a>
    <span class="name"><b>${String(i + 1).padStart(2, '0')}</b>${P.name}</span>
    <a href="${next.id}.html" title="${esc(next.name)}"><i data-icon="chevright"></i></a>
    ${states}
    <span class="desc" title="${esc(P.desc)}">${P.desc}</span>
    <select class="pvsel" title="Screen size: lay the window out as on this display">${SCREENS.map(([v, l]) =>
      `<option value="${v}"${v === screen() ? ' selected' : ''}>${l}</option>`).join('')}</select>
    <span class="pvseg"><button data-k="theme" data-v="light"><i data-icon="sun"></i> Light</button><button data-k="theme" data-v="dark"><i data-icon="moon"></i> Dark</button></span>
    <span class="pvseg"><button data-k="os" data-v="ubuntu">Ubuntu</button><button data-k="os" data-v="windows">Windows</button></span>
  </nav>`);
  document.querySelectorAll('.pv .pvseg button').forEach(b => b.addEventListener('click', () => {
    root.dataset[b.dataset.k] = b.dataset.v;
    store.set('rc-' + b.dataset.k, b.dataset.v);
    RC.renderAll();
  }));
  document.querySelector('.pv .pvsel').addEventListener('change', e => {
    store.set('rc-screen', e.target.value);
    params.delete('screen');
    layout();
  });
  addEventListener('hashchange', () => { if (!window.RC_HASH_LIVE) location.reload(); });
  if (!auth) document.addEventListener('keydown', e => {
    if (e.defaultPrevented || !e.ctrlKey || !e.shiftKey || e.altKey || e.code !== 'KeyL') return;
    e.preventDefault();
    location.href = 'pin.html';
  });

  /* ---------- layout: screen size and interface size ---------- */
  const stage = document.querySelector('.stage');
  const zoom = () => +(params.get('zoom') || store.get('rc-zoom') || 100);
  function layout() {
    if (!stage) return;
    win.style.zoom = zoom() === 100 ? '' : String(zoom() / 100);
    if (root.classList.contains('shot')) { stage.style.cssText = ''; return; }
    const pv = document.querySelector('.pv');
    const top = (pv ? pv.getBoundingClientRect().bottom : 0) + 12;
    const W = innerWidth, H = innerHeight;
    let [dw, dh] = screen() === 'fit' ? [0, 0] : screen().split('x').map(Number);
    if (!dw) {
      if (W >= 900) { stage.style.cssText = `top:${top}px`; return; }
      [dw, dh] = [1280, 760];   // phones and small panes: draw the desktop window and scale it down
    }
    const s = Math.min(1, (W - 32) / dw, (H - top - 16) / dh);
    stage.style.cssText = `inset:auto;left:${Math.max(8, (W - dw * s) / 2)}px;top:${top}px;width:${dw}px;height:${dh}px;transform:scale(${s});transform-origin:0 0`;
  }
  RC.setZoom = z => { store.set('rc-zoom', String(z)); params.delete('zoom'); layout(); };
  RC.layout = layout;
  window.RC_LAYOUT = layout;   // mock.js calls it on load and on resize
})();
