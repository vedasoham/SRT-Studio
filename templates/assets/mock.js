/* Remote Connect — GUI templates
   Shared sample data, icons and renderers. Templates mark places to fill with
   data-render="servers|vpns|terminal|files|path|transfers" and icons with <i data-icon="name">.
   URL options: ?theme=light|dark  &os=ubuntu|windows  &shot=1 (hides the preview bar). */
(() => {
  const TEMPLATES = [
    { file: '01-classic-stack.html', name: 'Classic Stack', accent: '#2563EB', accent2: '#06B6D4',
      desc: 'Server list on the left, terminal on top, local and remote files below. Closest to MobaXterm.' },
    { file: '02-side-by-side.html', name: 'Side by Side', accent: '#7C3AED', accent2: '#EC4899',
      desc: 'Terminal and remote files next to each other; servers grouped by VPN; transfer queue at the bottom.' },
    { file: '03-home-dashboard.html', name: 'Home Dashboard', accent: '#F97316', accent2: '#EAB308',
      desc: 'Start screen with colourful server cards, VPN cards and a big quick-connect box.' },
    { file: '04-commander.html', name: 'Commander', accent: '#16A34A', accent2: '#0EA5E9',
      desc: 'Files first: two big file panes and function keys, with the terminal in a drawer below.' },
    { file: '05-focus.html', name: 'Focus', accent: '#DB2777', accent2: '#8B5CF6',
      desc: 'Full-window terminal with almost no chrome; everything else through a Ctrl+K command palette.' },
    { file: '06-browser-tabs.html', name: 'Browser Tabs', accent: '#D97706', accent2: '#DC2626',
      desc: 'Colour-coded tabs in the title bar, an address bar per session, and a server info side panel.' },
    { file: '07-activity-rail.html', name: 'Activity Rail', accent: '#0891B2', accent2: '#2563EB',
      desc: 'Code-editor style: icon rail, explorer tree, terminal and remote files as tabs, bottom panel.' },
    { file: '08-grid-wall.html', name: 'Grid Wall', accent: '#65A30D', accent2: '#0D9488',
      desc: 'Four live terminals in a grid, with broadcast typing to watch and control many servers at once.' },
    { file: '09-tunnel-map.html', name: 'Tunnel Map', accent: '#4F46E5', accent2: '#06B6D4',
      desc: 'VPN-first: OpenVPN, Cisco and Fortinet tunnels, a route map, and the servers behind each tunnel.' },
    { file: '10-quick-launcher.html', name: 'Quick Launcher', accent: '#0D9488', accent2: '#F43F5E',
      desc: 'A small launcher on a hotkey plus a tray menu; no big window until you need one.' },
  ];

  /* ---------------- sample data ---------------- */
  const VPNS = [
    { id: 'corp-ovpn', name: 'Corp OpenVPN', type: 'ovpn', kind: 'OpenVPN', proto: 'OpenVPN · UDP 1194',
      tool: 'NetworkManager + openvpn', auth: 'Certificate + password', state: 'up', ping: 28,
      gw: 'vpn.corp.example', routes: '10.0.0.0/16' },
    { id: 'campus-cisco', name: 'Campus Cisco', type: 'cisco', kind: 'Cisco AnyConnect', proto: 'AnyConnect · TLS + DTLS',
      tool: 'NetworkManager + openconnect', auth: 'SAML sign-in + Duo push', state: 'login',
      gw: 'vpn.campus.example', routes: '172.16.0.0/12' },
    { id: 'client-forti', name: 'Client Fortinet', type: 'forti', kind: 'Fortinet SSL VPN', proto: 'FortiGate SSL · TCP 443',
      tool: 'NetworkManager + openfortivpn', auth: 'Password + FortiToken code', state: 'off',
      gw: 'sslvpn.client.example', routes: '10.20.0.0/16' },
  ];
  const SERVERS = [
    { id: 'lab-gpu-01', host: '192.168.1.100', hostname: 'lab-gpu-01.lab.local', user: 'me', state: 'on', note: '2× RTX A6000' },
    { id: 'lab-gpu-02', host: '192.168.1.101', hostname: 'lab-gpu-02.lab.local', user: 'me', state: 'on', note: '2× RTX A6000' },
    { id: 'lab-nas-01', host: '192.168.1.10', hostname: 'lab-nas-01.lab.local', user: 'me', state: 'off', note: 'Storage' },
    { id: 'aws-prod', host: '10.0.15.42', hostname: 'api-prod-1.corp.internal', user: 'deploy', vpn: 'corp-ovpn', vpnId: 'prod-ops-07',
      state: 'on', note: 'Inference API' },
    { id: 'staging-api', host: '10.0.22.8', hostname: 'api-stage-1.corp.internal', user: 'deploy', vpn: 'corp-ovpn', vpnId: 'stage-ops-07',
      state: 'off', note: 'Staging' },
    { id: 'hpc-cluster', host: '172.16.4.20', hostname: 'login1.hpc.campus.example', user: 'me', vpn: 'campus-cisco',
      vpnId: 'me@campus.example', state: 'wait', note: 'Slurm login node' },
    { id: 'client-db', host: '10.20.1.5', hostname: 'db-primary.client.internal', port: 2222, user: 'ops', vpn: 'client-forti',
      vpnId: 'ops-me', state: 'off', note: 'PostgreSQL' },
  ];
  /* SSH port: servers without one use 22 (a port is optional when you add a server) */
  const portOf = s => s.port || 22;
  const SHORT = { lab: 'Direct', ovpn: 'OpenVPN', cisco: 'Cisco', forti: 'Fortinet' };
  const vpnById = id => VPNS.find(v => v.id === id);
  const typeOf = s => (s.vpn ? vpnById(s.vpn).type : 'lab');
  const REMOTE_PATH = { 'lab-gpu-01': '/home/me/runs', 'lab-gpu-02': '/home/me/runs', 'aws-prod': '/home/deploy/models',
    'hpc-cluster': '/scratch/me/sweeps' };

  const FILES = {
    remote: [
      ['datasets', 'dir', '—', '2026-11-20 10:14', 'drwxr-xr-x'],
      ['logs', 'dir', '—', '2026-12-14 18:32', 'drwxr-xr-x'],
      ['checkpoints', 'dir', '—', '2026-12-16 18:40', 'drwxr-xr-x'],
      ['resnet50_v2.pt', 'model', '382.5 MB', '2026-12-16 18:44', '-rw-r--r--', 37],
      ['run_inference.sh', 'script', '4.2 KB', '2026-12-12 09:45', '-rwxr-xr-x'],
      ['config.json', 'json', '1.8 KB', '2026-12-08 11:15', '-rw-r--r--'],
      ['train.py', 'py', '9.6 KB', '2026-12-10 16:02', '-rw-r--r--'],
      ['README.md', 'doc', '12.0 KB', '2026-11-25 15:20', '-rw-r--r--'],
    ],
    local: [
      ['dataset_v1', 'dir', '—', '2026-12-10 14:00'],
      ['local_logs', 'dir', '—', '2026-12-14 18:12'],
      ['resnet50_v2.pt', 'model', '382.5 MB', '2026-12-15 11:22'],
      ['config.json', 'json', '1.8 KB', '2026-12-15 11:15'],
      ['test_inference.py', 'py', '12.4 KB', '2026-12-12 09:30'],
      ['notes.md', 'doc', '3.1 KB', '2026-12-11 17:48'],
    ],
  };
  const TYPE_LABEL = { dir: 'Folder', model: 'PyTorch model', script: 'Shell script', json: 'JSON', py: 'Python', doc: 'Markdown' };
  const FILE_ICON = { dir: 'folder', model: 'box', script: 'terminal', json: 'file', py: 'code', doc: 'file' };

  const TRANSFERS = [
    { name: 'resnet50_v2.pt', to: 'aws-prod', dir: 'up', pct: 37, info: '142 of 382 MB · 18.6 MB/s · 12 s left' },
    { name: 'dataset_v1/', to: 'lab-gpu-01', dir: 'up', pct: 0, state: 'queued', info: '4.8 GB · as one tar stream' },
    { name: 'logs.tar.gz', to: 'lab-gpu-01', dir: 'down', pct: 100, state: 'done', info: '96 MB · done in 4 s' },
  ];

  /* ---------------- icons ---------------- */
  const c = (x, y, r) => `M${x - r} ${y}a${r} ${r} 0 1 0 ${2 * r} 0a${r} ${r} 0 1 0 ${-2 * r} 0`;
  const SHIELD = 'M12 3l7.5 3v5.5c0 4.8-3.2 8.2-7.5 9.5-4.3-1.3-7.5-4.7-7.5-9.5V6z';
  const ICONS = {
    terminal: 'M4 5h16v14H4z M7.5 9.5l3 2.5-3 2.5 M12.5 15h4',
    server: 'M4 4.5h16v6H4z M4 13.5h16v6H4z M7.5 7.5h.01 M7.5 16.5h.01',
    folder: 'M3 7.5A1.5 1.5 0 0 1 4.5 6H9l2 2h8.5A1.5 1.5 0 0 1 21 9.5v8a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5z',
    file: 'M6.5 3h7.5l4.5 4.5V21h-12z M14 3v4.5h4.5',
    code: 'M6.5 3h7.5l4.5 4.5V21h-12z M14 3v4.5h4.5 M10.5 12l-2 2 2 2 M13.5 12l2 2-2 2',
    box: 'M12 3l8 4.5v9L12 21l-8-4.5v-9z M4 7.5l8 4.5 8-4.5 M12 12v9',
    shield: SHIELD,
    shieldcheck: SHIELD + ' M9 12l2 2 4-4',
    upload: 'M12 15V4 M7.5 8.5L12 4l4.5 4.5 M5 20h14',
    download: 'M12 4v11 M7.5 10.5L12 15l4.5-4.5 M5 20h14',
    plus: 'M12 5v14 M5 12h14',
    search: c(11, 11, 6.5) + ' M20 20l-4.2-4.2',
    sliders: 'M4 7h9 M17 7h3 M4 17h3 M11 17h9 ' + c(15, 7, 2) + ' ' + c(9, 17, 2),
    sun: c(12, 12, 4) + ' M12 2.5v2 M12 19.5v2 M2.5 12h2 M19.5 12h2 M5.3 5.3l1.4 1.4 M17.3 17.3l1.4 1.4 M5.3 18.7l1.4-1.4 M17.3 6.7l1.4-1.4',
    moon: 'M19.5 14.5A7.5 7.5 0 0 1 9.5 4.5a7.5 7.5 0 1 0 10 10z',
    key: c(8, 15.5, 3.5) + ' M10.5 13L19 4.5 M15.5 8l2 2 M13.5 10l1.5 1.5',
    refresh: 'M19.5 12a7.5 7.5 0 1 1-2.2-5.3 M19.5 4.5v4h-4',
    grid: 'M4 4h7v7H4z M13 4h7v7h-7z M4 13h7v7H4z M13 13h7v7h-7z',
    menu: 'M4 6.5h16 M4 12h16 M4 17.5h16',
    bolt: 'M13 2.5L4.5 13.5H11l-1 8 8.5-11H12z',
    lock: 'M6 11h12v9.5H6z M8.5 11V8a3.5 3.5 0 0 1 7 0v3',
    chevdown: 'M6.5 9.5l5.5 5.5 5.5-5.5',
    chevright: 'M9.5 6.5l5.5 5.5-5.5 5.5',
    chevleft: 'M14.5 6.5L9 12l5.5 5.5',
    x: 'M6.5 6.5l11 11 M17.5 6.5l-11 11',
    home: 'M4 11l8-7 8 7 M6.5 9.5V20h11V9.5',
    swap: 'M7 4v15 M3.5 7.5L7 4l3.5 3.5 M17 20V5 M13.5 16.5L17 20l3.5-3.5',
    globe: c(12, 12, 8.5) + ' M3.5 12h17 M12 3.5c2.5 2.6 3.6 5.4 3.6 8.5s-1.1 5.9-3.6 8.5 M12 3.5C9.5 6.1 8.4 8.9 8.4 12s1.1 5.9 3.6 8.5',
    edit: 'M4 20h4.5L19.5 9 15 4.5 4 15.5z M13 6.5l4.5 4.5',
    copy: 'M9 9h11v11H9z M5 15H4V4h11v1',
    printer: 'M7 9V3.5h10V9 M7 17.5H4.5V9h15v8.5H17 M7 14h10v6.5H7z M16.5 11.75h.01',
    play: 'M7.5 4.5l12 7.5-12 7.5z',
    power: 'M12 3.5v8 M6.6 6.6a7.5 7.5 0 1 0 10.8 0',
    check: 'M5 12.5l4.5 4.5L19 7.5',
    phone: 'M8 2.5h8a1 1 0 0 1 1 1v17a1 1 0 0 1-1 1H8a1 1 0 0 1-1-1v-17a1 1 0 0 1 1-1z M11 18.5h2',
    cpu: 'M7 7h10v10H7z M10 3.5V7 M14 3.5V7 M10 17v3.5 M14 17v3.5 M3.5 10H7 M3.5 14H7 M17 10h3.5 M17 14h3.5',
    split: 'M4 4h16v16H4z M12 4v16',
    splith: 'M4 4h16v16H4z M4 12h16',
    bell: 'M6 16.5V11a6 6 0 0 1 12 0v5.5l1.5 1.5h-15z M10 20.5h4',
    plug: 'M9 3.5v4 M15 3.5v4 M6.5 7.5h11v3a5.5 5.5 0 0 1-11 0z M12 16v4.5',
    broadcast: c(12, 12, 2) + ' M7.8 7.8a6 6 0 0 0 0 8.4 M16.2 7.8a6 6 0 0 1 0 8.4 M5 5a10 10 0 0 0 0 14 M19 5a10 10 0 0 1 0 14',
    maximize: 'M4.5 9.5v-5h5 M19.5 9.5v-5h-5 M4.5 14.5v5h5 M19.5 14.5v5h-5',
    filter: 'M4 5h16l-6 7.5V19l-4-2v-4.5z',
    clock: c(12, 12, 8.5) + ' M12 7.5V12l3 2',
    trash: 'M4.5 7h15 M9.5 7V4.5h5V7 M6.5 7l1 13h9l1-13',
    eye: 'M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z ' + c(12, 12, 3),
    link: 'M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1 M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1',
    arrowright: 'M4.5 12h15 M14 6.5l5.5 5.5-5.5 5.5',
    arrowleft: 'M19.5 12h-15 M10 6.5L4.5 12l5.5 5.5',
    arrowup: 'M12 19.5v-15 M6.5 10L12 4.5l5.5 5.5',
    pause: 'M8.5 5v14 M15.5 5v14',
    route: 'M6 19a2 2 0 1 0 0-.01 M18 5a2 2 0 1 0 0-.01 M8 19h7.5a3.5 3.5 0 0 0 0-7h-7a3.5 3.5 0 0 1 0-7H16',
    laptop: 'M5 6h14v9.5H5z M3 18.5h18',
    activity: 'M3 12h4l2.5-6 5 12 2.5-6h4',
    hdd: 'M3.5 13.5L6 5h12l2.5 8.5v5h-17z M3.5 13.5h17 M16.5 16h.01',
    dots: 'M6 12h.01 M12 12h.01 M18 12h.01',
    star: 'M12 3.5l2.6 5.4 5.9.8-4.3 4.1 1 5.8L12 16.8l-5.2 2.8 1-5.8-4.3-4.1 5.9-.8z',
    user: c(12, 8, 4) + ' M4.5 20.5a7.5 7.5 0 0 1 15 0',
    mail: 'M3.5 6h17v12h-17z M3.5 6.5l8.5 6.5 8.5-6.5',
    history: 'M3.8 12A8.2 8.2 0 1 0 6.2 6.2 M3.5 3.5v3.8h3.8 M12 7.5V12l3 2',
    grip: 'M9 6h.01 M15 6h.01 M9 12h.01 M15 12h.01 M9 18h.01 M15 18h.01',
    dockbottom: 'M4 4.5h16v15H4z M4 14.5h16 M7 17h5',
    docktop: 'M4 4.5h16v15H4z M4 9.5h16 M7 7h5',
    dockleft: 'M4 4.5h16v15H4z M9.5 4.5v15 M6.75 8v4',
    dockright: 'M4 4.5h16v15H4z M14.5 4.5v15 M17.25 8v4',
    chevup: 'M6.5 14.5L12 9l5.5 5.5',
    alert: 'M12 3.5l9 16H3z M12 10v4 M12 17h.01',
    info: c(12, 12, 8.5) + ' M12 11v5 M12 8h.01',
    question: c(12, 12, 8.5) + ' M9.6 9.5a2.5 2.5 0 1 1 3.4 2.3c-.6.3-1 .8-1 1.5v.7 M12 17h.01',
    eyeoff: 'M3.5 3.5l17 17 M10.6 5.6A9.7 9.7 0 0 1 12 5.5c6 0 9.5 6.5 9.5 6.5a17 17 0 0 1-2.9 3.7 M6.4 6.4C3.9 8.1 2.5 12 2.5 12S6 18.5 12 18.5c1.8 0 3.3-.5 4.6-1.3 M9.9 9.9a3 3 0 0 0 4.2 4.2',
    undo: 'M9 5L4.5 9.5 9 14 M4.5 9.5H14a5.5 5.5 0 0 1 0 11h-3',
    marker: 'M14.5 4.5l5 5-8 8h-5v-5z M4 20.5h7',
    type: 'M4 7V5h11v2 M9.5 5v14 M7.5 19h4 M14 12v-1.5h6V12 M17 10.5V19 M15.8 19h2.4',
    logout: 'M10 4.5H5.5v15H10 M14 8l4 4-4 4 M18 12H8.5',
    unlock: 'M6 11h12v9.5H6z M8.5 11V8a3.5 3.5 0 0 1 6.8-1.2',
    shieldx: SHIELD + ' M9.5 9.5l5 5 M14.5 9.5l-5 5',
    calendar: 'M4 6h16v14H4z M4 10h16 M8 3.5v4 M16 3.5v4',
    note: 'M5 4h14v10l-6 6H5z M13 20v-6h6',
    keypad: 'M6.5 5h.01 M12 5h.01 M17.5 5h.01 M6.5 10h.01 M12 10h.01 M17.5 10h.01 M6.5 15h.01 M12 15h.01 M17.5 15h.01 M12 20h.01',
    send: 'M4 12l16-8-6 16-2.5-6.5z M11.5 13.5L20 4',
    tag: 'M3.5 12.5V4.5h8l9 9-8 8z M8 8.5h.01',
    list: 'M8.5 6.5h11 M8.5 12h11 M8.5 17.5h11 M4.5 6.5h.01 M4.5 12h.01 M4.5 17.5h.01',
    rename: 'M4 7h8 M4 12h5 M4 17h8 M17 5v14 M15 5h4 M15 19h4',
    folderplus: 'M3 7.5A1.5 1.5 0 0 1 4.5 6H9l2 2h8.5A1.5 1.5 0 0 1 21 9.5v8a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5z M12 11v5 M9.5 13.5h5',
    checksq: 'M4.5 4.5h15v15h-15z M8 12l3 3 5-6',
    memory: 'M3.5 7.5h17v9h-17z M7 7.5v9 M10.5 7.5v9 M14 7.5v9 M17.5 7.5v9 M6 19.5v-3 M18 19.5v-3',
    gauge: 'M4.5 16.5a7.5 7.5 0 1 1 15 0 M12 16.5l3.5-5',
    sync: 'M4.5 12a7.5 7.5 0 0 1 12.8-5.3 M19.5 12a7.5 7.5 0 0 1-12.8 5.3 M17.5 3v4h-4 M6.5 21v-4h4',
    min: 'M6 12h12',
    max: 'M7 7h10v10H7z',
    close: 'M7 7l10 10 M17 7L7 17',
  };
  const icon = (name, cls = '') =>
    `<svg class="ic ${cls}" viewBox="0 0 24 24" aria-hidden="true"><path d="${ICONS[name] || ICONS.dots}"/></svg>`;

  /* ---------------- small builders ---------------- */
  const badge = (type, text) =>
    `<span class="badge ${type}">${type === 'lab' ? '' : icon('shield', 'ic-xs')}${text ?? SHORT[type]}</span>`;
  const vpnState = v => ({ up: `Connected · ${v.ping} ms`, login: 'Sign-in needed', off: 'Off' }[v.state]);

  function srvItem(s, active, opt = {}) {
    const t = typeOf(s);
    const right = opt.badges === false || !s.vpn ? '' : badge(t);
    return `<div class="srv-item${s.id === active ? ' active' : ''}" style="--c:var(--c-${t})">
      <span class="srv-ico">${icon('server')}</span>
      <span class="meta"><span class="nm">${s.id}</span><span class="host">${opt.note ? s.note : s.host}</span></span>
      ${right}<span class="dot ${s.state}"></span></div>`;
  }

  function renderServers(el) {
    const v = el.dataset.variant || 'list';
    const active = el.dataset.active || 'lab-gpu-01';
    const lab = SERVERS.filter(s => !s.vpn);
    const ext = SERVERS.filter(s => s.vpn);
    if (v === 'list') {
      el.innerHTML =
        `<div class="label">${icon('home', 'ic-xs')} Lab · direct<span class="end">${lab.length}</span></div>` +
        lab.map(s => srvItem(s, active)).join('') +
        `<div class="label">${icon('shield', 'ic-xs')} External · via VPN<span class="end">${ext.length}</span></div>` +
        ext.map(s => srvItem(s, active)).join('');
    } else if (v === 'by-vpn' || v === 'tree') {
      const tree = v === 'tree';
      const head = (type, name, extra, open = true) =>
        `<div class="grp-h">${tree ? icon(open ? 'chevdown' : 'chevright') : ''}<span class="badge ${type}">${type === 'lab' ? icon('home', 'ic-xs') : icon('shield', 'ic-xs')}${SHORT[type]}</span>${name}<span class="end">${extra}</span></div>`;
      let html = head('lab', 'Lab network', `${lab.length}`) + lab.map(s => srvItem(s, active, { badges: false })).join('');
      for (const vp of VPNS) {
        const list = SERVERS.filter(s => s.vpn === vp.id);
        const st = `<span class="st ${vp.state}">${vp.state === 'up' ? '● ' + vp.ping + ' ms' : vp.state === 'login' ? 'sign in' : 'off'}</span>`;
        html += head(vp.type, vp.name, st) + list.map(s => srvItem(s, active, { badges: false })).join('');
      }
      el.innerHTML = html;
    }
  }

  function renderVpns(el) {
    const v = el.dataset.variant || 'rows';
    if (v === 'rows') {
      el.innerHTML = VPNS.map(vp => `<div class="vpn-row c-${vp.type}">
        <span class="vpn-logo">${icon('shield')}</span>
        <span class="meta"><span class="nm">${vp.name}</span><span class="st ${vp.state}">${SHORT[vp.type]} · ${vpnState(vp)}</span></span>
        <span class="switch${vp.state === 'up' ? ' on' : ''}"></span></div>`).join('');
    }
  }

  /* terminal scripts: [class, text] pairs; one array per line */
  const P = (u, h, path, cmd) => [['t-g', `${u}@${h}`], ['', ':'], ['t-b', path], ['', `$ ${cmd}`]];
  const SCRIPTS = {
    'lab-gpu-01': [
      P('me', 'lab-gpu-01', '~/runs', 'nvidia-smi --query-gpu=utilization.gpu,temperature.gpu --format=csv'),
      [['t-d', 'utilization.gpu [%], temperature.gpu [C]']],
      [['', '87 %, 64 C']], [['', '84 %, 62 C']],
      P('me', 'lab-gpu-01', '~/runs', 'tail -n 3 logs/train.log'),
      [['t-d', '[18:40:12] '], ['', 'epoch 42/100 | loss '], ['t-y', '0.142'], ['', ' | acc '], ['t-g', '0.954']],
      [['t-d', '[18:41:00] '], ['', 'epoch 43/100 | loss '], ['t-y', '0.138'], ['', ' | acc '], ['t-g', '0.957']],
      [['t-d', '[18:41:47] '], ['', 'epoch 44/100 | loss '], ['t-y', '0.135'], ['', ' | acc '], ['t-g', '0.959']],
      P('me', 'lab-gpu-01', '~/runs', 'ls'),
      [['t-b', 'checkpoints  datasets  logs'], ['', '  config.json  README.md  '], ['t-g', 'run_inference.sh'], ['', '  train.py']],
      P('me', 'lab-gpu-01', '~/runs', 'cursor'),
    ],
    'lab-gpu-02': [
      P('me', 'lab-gpu-02', '~', 'nvidia-smi --query-gpu=name,utilization.gpu --format=csv,noheader'),
      [['', 'NVIDIA RTX A6000, '], ['t-y', '92 %']], [['', 'NVIDIA RTX A6000, '], ['t-y', '88 %']],
      P('me', 'lab-gpu-02', '~', 'tail -n 2 runs/vit/train.log'),
      [['t-d', '[18:41:10] '], ['', 'epoch 12/60 | loss '], ['t-y', '0.611'], ['', ' | acc '], ['t-g', '0.812']],
      [['t-d', '[18:42:03] '], ['', 'epoch 13/60 | loss '], ['t-y', '0.588'], ['', ' | acc '], ['t-g', '0.821']],
      P('me', 'lab-gpu-02', '~', 'cursor'),
    ],
    'aws-prod': [
      [['t-d', 'Corp OpenVPN up (28 ms) · connecting to 10.0.15.42 … '], ['t-g', 'connected']],
      P('deploy', 'aws-prod', '~', 'systemctl status api --no-pager | head -3'),
      [['t-g', '●'], ['', ' api.service - Inference API']],
      [['', '     Loaded: loaded (/etc/systemd/system/api.service; enabled)']],
      [['', '     Active: '], ['t-g', 'active (running)'], ['', ' since Mon 2026-12-14 09:12:01 UTC']],
      P('deploy', 'aws-prod', '~', 'df -h /data'),
      [['t-d', 'Filesystem      Size  Used Avail Use% Mounted on']],
      [['', '/dev/nvme1n1    500G  357G  143G  '], ['t-y', '72%'], ['', ' /data']],
      P('deploy', 'aws-prod', '~', 'tail -n 2 /var/log/api/access.log'),
      [['', '10.0.3.17 "POST /v1/predict" '], ['t-g', '200'], ['', ' 41 ms']],
      [['', '10.0.3.22 "POST /v1/predict" '], ['t-g', '200'], ['', ' 38 ms']],
      P('deploy', 'aws-prod', '~', 'cursor'),
    ],
    'hpc-cluster': [
      [['t-d', 'Campus Cisco: signed in (SAML + Duo) · tunnel up · 41 ms']],
      P('me', 'hpc-login', '~', 'squeue -u me'),
      [['t-d', '  JOBID PARTITION    NAME  ST     TIME NODES']],
      [['', ' 481516  gpu-a100  sweep1   '], ['t-g', 'R'], ['', '  2:14:07     2']],
      [['', ' 481517  gpu-a100  sweep2  '], ['t-y', 'PD'], ['', '     0:00     2']],
      P('me', 'hpc-login', '~', 'cursor'),
    ],
  };
  function renderTerminal(el) {
    const lines = SCRIPTS[el.dataset.host || 'lab-gpu-01'];
    const max = +el.dataset.lines || lines.length;
    el.classList.add('term');
    el.innerHTML = lines.slice(-max).map(line => line.map(([cls, txt]) => {
      if (txt === '$ cursor') return '$ <span class="cursor"></span>';
      const safe = txt.replace(/&/g, '&amp;').replace(/</g, '&lt;');
      return cls ? `<span class="${cls}">${safe}</span>` : safe;
    }).join('')).join('\n');
  }

  const isWin = () => document.documentElement.dataset.os === 'windows';
  function pathOf(side, host) {
    if (side === 'local') return isWin() ? ['D:', 'Projects', 'lab-weights'] : ['~', 'Projects', 'lab-weights'];
    return ['', ...(REMOTE_PATH[host] || '/home/me/runs').split('/').filter(Boolean)];
  }
  function renderPath(el) {
    const parts = pathOf(el.dataset.side || 'remote', el.dataset.host || 'lab-gpu-01');
    const sep = isWin() && el.dataset.side === 'local' ? '\\' : '/';
    el.classList.add('pathbar');
    const crumbs = parts.map((p, i) => `<span class="crumb${i === parts.length - 1 ? ' last' : ''}">${p || '/'}</span>`);
    el.innerHTML = (el.dataset.icon !== 'none' ? icon(el.dataset.side === 'local' ? 'laptop' : 'globe') + ' ' : '') +
      crumbs.join(`<span class="sep">${sep}</span>`).replace(`<span class="crumb">/</span><span class="sep">/</span>`, '<span class="crumb">/</span>');
  }

  function renderFiles(el) {
    const side = el.dataset.side || 'remote';
    const cols = el.dataset.cols || 'full';
    const sel = el.dataset.select ?? (side === 'remote' ? 'resnet50_v2.pt' : '');
    const rows = FILES[side];
    const remote = side === 'remote';
    const head = { full: remote ? ['Name', 'Size', 'Type', 'Modified', 'Permissions'] : ['Name', 'Size', 'Type', 'Modified'],
      compact: ['Name', 'Size', 'Modified'], short: ['Name', 'Size', 'Modified'], perm: ['Name', 'Size', 'Modified', 'Permissions'],
      min: ['Name', 'Size'] }[cols];
    const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
    const when = d => cols === 'short' ? `${MON[+d.slice(5, 7) - 1]} ${+d.slice(8, 10)} ${d.slice(11)}` : d;
    const th = head.map(h => `<th class="${h === 'Size' ? 'num' : ''}">${h}</th>`).join('');
    const body = rows.map(([n, t, size, date, perm, pct]) => {
      const name = `<td><span class="fname">${icon(FILE_ICON[t], 'fi-' + t)}${n}${t === 'dir' ? '/' : ''}${pct && cols !== 'min' && cols !== 'short' ? `<span class="bar mini"><i style="width:${pct}%"></i></span>` : ''}</span></td>`;
      const cells = { Name: name, Size: `<td class="num">${size}</td>`, Type: `<td class="date">${TYPE_LABEL[t]}</td>`,
        Modified: `<td class="date">${when(date)}</td>`, Permissions: `<td class="perm">${perm || ''}</td>` };
      return `<tr class="${n === sel ? 'sel' : ''}">${head.map(h => cells[h]).join('')}</tr>`;
    }).join('');
    const up = `<tr>${head.map((h, i) => i === 0 ? `<td><span class="fname">${icon('folder', 'fi-dir')}..</span></td>` : '<td></td>').join('')}</tr>`;
    el.classList.add('fscroll');
    el.innerHTML = `<table class="ftable"><thead><tr>${th}</tr></thead><tbody>${el.dataset.up === 'no' ? '' : up}${body}</tbody></table>`;
  }

  function renderTransfers(el) {
    const n = +el.dataset.count || TRANSFERS.length;
    el.innerHTML = TRANSFERS.slice(0, n).map(t => `<div class="xfer ${t.state || ''}">
      <span class="dir">${icon(t.state === 'done' ? 'check' : t.dir === 'up' ? 'upload' : 'download')}</span>
      <span class="nm">${t.name}<small>${t.dir === 'up' ? 'to' : 'from'} ${t.to}</small></span>
      <span class="bar"><i style="width:${t.pct}%"></i></span>
      <span class="info">${t.state === 'queued' ? 'Queued · ' : ''}${t.info}</span></div>`).join('');
  }

  /* ---------------- page setup ---------------- */
  const root = document.documentElement;
  const params = new URLSearchParams(location.search);
  const saved = k => { try { return localStorage.getItem(k); } catch { return null; } };
  const save = (k, v) => { try { localStorage.setItem(k, v); } catch { /* file:// may refuse */ } };
  root.dataset.theme = params.get('theme') || saved('rc-theme') ||
    (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
  root.dataset.os = params.get('os') || saved('rc-os') || 'ubuntu';
  if (params.has('shot')) root.classList.add('shot');

  const RENDER = { servers: renderServers, vpns: renderVpns, terminal: renderTerminal, files: renderFiles,
    path: renderPath, transfers: renderTransfers };

  function renderAll() {
    const extra = window.RC_EXTRA || {};
    document.querySelectorAll('[data-render]').forEach(el => (RENDER[el.dataset.render] || extra[el.dataset.render])(el));
    document.querySelectorAll('i[data-icon]').forEach(el => {
      el.outerHTML = icon(el.dataset.icon, el.className);
    });
    document.querySelectorAll('.titlebar').forEach(tb => {
      if (!tb.querySelector('.appicon')) tb.insertAdjacentHTML('afterbegin', `<span class="appicon">${icon('terminal')}</span>`);
      const ctl = tb.querySelector('.winctl');
      if (ctl) ctl.innerHTML = `<span>${icon('min')}</span><span>${icon('max')}</span><span class="close">${icon('close')}</span>`;
    });
    document.querySelectorAll('[data-os-text]').forEach(el => {
      const [u, w] = el.dataset.osText.split('|');
      el.textContent = isWin() ? w : u;
    });
    document.querySelectorAll('.pv .pvseg button').forEach(b => {
      b.classList.toggle('on', root.dataset[b.dataset.k] === b.dataset.v);
    });
    document.dispatchEvent(new CustomEvent('rc:render'));
  }

  function previewBar() {
    const id = document.body.dataset.template;
    if (!id) return;
    const i = TEMPLATES.findIndex(t => t.file.startsWith(id));
    const t = TEMPLATES[i];
    const prev = TEMPLATES[(i + TEMPLATES.length - 1) % TEMPLATES.length];
    const next = TEMPLATES[(i + 1) % TEMPLATES.length];
    document.body.insertAdjacentHTML('afterbegin', `<nav class="pv">
      <a href="index.html">${icon('grid')} All templates</a>
      <a href="${prev.file}" title="${prev.name}">${icon('chevleft')}</a>
      <span class="name"><b>${id}</b>${t.name}</span>
      <a href="${next.file}" title="${next.name}">${icon('chevright')}</a>
      <span class="desc">${t.desc}</span>
      <span class="pvseg"><button data-k="theme" data-v="light">${icon('sun')} Light</button><button data-k="theme" data-v="dark">${icon('moon')} Dark</button></span>
      <span class="pvseg"><button data-k="os" data-v="ubuntu">Ubuntu</button><button data-k="os" data-v="windows">Windows</button></span>
    </nav>`);
    document.querySelectorAll('.pv .pvseg button').forEach(b => b.addEventListener('click', () => {
      root.dataset[b.dataset.k] = b.dataset.v;
      save('rc-' + b.dataset.k, b.dataset.v);
      renderAll();
    }));
  }

  // Narrow screens (phone, small pane): lay the mock out at desktop size and scale it to fit.
  function fit() {
    if (window.RC_LAYOUT) return window.RC_LAYOUT();
    const st = document.querySelector('.stage');
    if (!st || root.classList.contains('shot')) return;
    const W = innerWidth, H = innerHeight, D = +st.dataset.w || 1280, DH = +st.dataset.h || 800;
    if (W >= D - 180) { st.style.cssText = ''; return; }
    const pv = document.querySelector('.pv');
    const top = (pv ? pv.getBoundingClientRect().bottom : 0) + 12;
    const s = Math.min((W - 16) / D, Math.max(0.2, (H - top - 8) / DH));
    st.style.cssText = `inset:auto;left:${(W - D * s) / 2}px;top:${top}px;width:${D}px;height:${DH}px;transform:scale(${s});transform-origin:0 0`;
  }

  window.RC = { TEMPLATES, VPNS, SERVERS, SHORT, FILES, FILE_ICON, TYPE_LABEL, TRANSFERS, REMOTE_PATH, ICONS,
    icon, badge, typeOf, vpnById, vpnState, portOf, srvItem, pathOf, isWin, renderAll };
  document.addEventListener('DOMContentLoaded', () => {
    previewBar(); renderAll(); fit();
    document.dispatchEvent(new CustomEvent('rc:ready'));
  });
  addEventListener('resize', fit);
})();
