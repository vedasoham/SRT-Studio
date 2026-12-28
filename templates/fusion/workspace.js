/* Remote Connect — fused template v2: the session workspace (styles in workspace.css).
   Include:  <div data-include="workspace" data-host="aws-prod" [data-add="client-db"] [data-hash="dock"]></div>
   Load order (all defer): pages.js, ../assets/mock.js, notes.js, workspace.js, shell.js. Page scripts wait for 'rc:ws-ready'.

   Inside one .work column it builds:
   - the session tabs (shared renderer "tabs"): the tabs are the open sessions; "+" opens Quick connect,
   - one terminal header row: who and where (renderer "conn") and the terminal actions, each once:
     Find, Snippets, Split, Reconnect, and the Panel toggle (Ctrl+J),
   - the terminal: one per open session, kept while you switch tabs (a second shell when split),
   - one panel ("dock") with the tabs Telemetry, Info, Ports, History and Notes. It docks at the bottom, right, left or
     top of the terminal, two ways: the 4 position buttons in its header, or dragging its header onto an edge (drop
     zones light up). The splitter between terminal and panel resizes it. Position, size, tab and open/closed are kept
     in localStorage (RC.store 'rc-dock'). With data-hash="dock" (the Sessions page) the #hash is the panel state,
     <position>-<tab> (empty = bottom-telemetry); the hash wins over the saved layout.
   Clicking another session tab switches everything to that server. Theme and platform switches re-run the shared
   renderers; this script keeps its state in variables and re-applies it on 'rc:render'.
   Pages talk to it through window.RC_WS (see the end of this file). */
(() => {
  const NOW = '18:42';                                    // the sample "now": Thursday, Dec 17, 2026
  const CUR = '<span class="cursor"></span>';
  const TABS = ['aws-prod', 'lab-gpu-01', 'hpc-cluster'];  // the open sessions, as shell.js draws them
  const SCRIPTED = ['aws-prod', 'lab-gpu-01', 'lab-gpu-02', 'hpc-cluster'];   // servers with a terminal script in mock.js
  const DTABS = [['telemetry', 'activity', 'Telemetry'], ['info', 'info', 'Info'], ['ports', 'plug', 'Ports'],
    ['history', 'history', 'History'], ['notes', 'note', 'Notes']];
  const POS = [['left', 'Dock on the left'], ['bottom', 'Dock at the bottom'], ['right', 'Dock on the right'], ['top', 'Dock at the top']];
  const POS_IDS = POS.map(p => p[0]);
  const TAB_IDS = DTABS.map(t => t[0]);
  const DEF = { pos: 'bottom', tab: 'telemetry', f: 0, w: 0, open: true };   // f / w = 0: the default size for this window
  const MIN_H = 180, MAX_H = 0.7, MIN_W = 280, MAX_W = 0.5, PAD = 8;
  // default panel size: about a third of the height (at most 300 px, so a big screen gives the terminal the room),
  // and 27 % of the width at the side (360 to 480 px: wider notes on a big screen)
  const autoH = h => Math.min(300, Math.round(h * 0.34));
  const autoW = w => Math.min(480, Math.max(360, Math.round(w * 0.27)));
  const NARROW = 940;   // below this work-area width a left/right panel is shown at the bottom (the terminal keeps ~80 columns)

  const T = (c, t) => `<span class="${c}">${t}</span>`;
  const DF = T('t-d', 'Filesystem      Size  Used Avail Use% Mounted on');

  /* ---------- sample data per server (consistent with mock.js, shell.js and notes.js) ---------- */
  const HOSTS = {
    'aws-prod': {
      os: 'Ubuntu 22.04.4 LTS', kernel: '5.15.0-112-generic', cpu: '16 vCPU · AMD EPYC 7R13', mem: '64 GB · swap 4 GB',
      disks: '/ 100 GB · /data 500 GB NVMe', up: '41 days · since Nov 6', key: ['ED25519', 'SHA256:Qm4b7nE0r2vZ1xHk9pT3sYwC8aLdF5gJ6uI0oP2eRtU'],
      login: 'SSH key id_ed25519', added: 'Mar 10, 2025',
      ports: [
        { lp: 8000, to: 'localhost:8000', label: 'API docs', on: true, url: 'http://localhost:8000/docs' },
        { lp: 9090, to: 'localhost:9090', label: 'Prometheus', on: false, url: 'http://localhost:9090' },
        { lp: 5432, to: '10.0.30.4:5432', label: 'Database, reached through aws-prod', on: false },
      ],
      hist: [
        { d: 0, from: '18:12', did: ['term', ['up', 'resnet50_v2.pt · 37 %']], what: 'Uploading the new model' },
        { d: 0, from: '09:40', to: '10:15', end: 'closed', did: ['term', ['down', 'metrics.json · 412 KB']], what: 'Checked /v1/predict latency' },
        { d: 1, from: '16:05', to: '17:07', end: 'closed', did: ['term', 'files', ['up', 'config.json']], what: 'New batch size in config.json' },
        { d: 3, from: '09:05', to: '11:48', end: 'closed', did: ['term', 'files', ['up', 'model_v3.onnx · 1.4 GB']], what: 'Deployed v1.9 and restarted the API' },
        { d: 5, from: '10:00', to: '10:06', end: 'vpn', did: ['term'], what: 'Checked when the deploy key expires' },
      ],
      snippets: [
        ['Restart API', 'sudo systemctl restart api && systemctl is-active api', [T('t-g', 'active')]],
        ['Follow access log', 'tail -f /var/log/api/access.log', [`10.0.3.17 "POST /v1/predict" ${T('t-g', '200')} 39 ms`,
          `10.0.3.22 "POST /v1/predict" ${T('t-g', '200')} 42 ms`, `10.0.3.17 "GET /v1/health" ${T('t-g', '200')} 2 ms`, T('t-d', '^C')]],
        ['Disk usage', 'df -h /data /', [DF, `/dev/nvme1n1    500G  357G  143G  ${T('t-y', '72%')} /data`, '/dev/nvme0n1p1  100G   41G   59G  41% /']],
      ],
    },
    'lab-gpu-01': {
      os: 'Ubuntu 22.04.5 LTS', kernel: '6.5.0-41-generic', cpu: '32 cores · Threadripper PRO 5975WX', mem: '256 GB · swap 8 GB',
      gpu: '2× RTX A6000 · 48 GB each', disks: '/home 3.8 TB · / 200 GB', up: '12 days · since Dec 5',
      key: ['ED25519', 'SHA256:9fTz2Lw8QmV4kR7xN1cB6hJ3pY0sD5aG8uE2oXiKq4M'], login: 'SSH key id_ed25519', added: 'Mar 6, 2023',
      ports: [
        { lp: 6006, to: 'localhost:6006', label: 'TensorBoard', on: true, url: 'http://localhost:6006' },
        { lp: 8888, to: 'localhost:8888', label: 'Jupyter Lab', on: false, url: 'http://localhost:8888/lab' },
      ],
      hist: [
        { d: 0, from: '14:05', did: ['term', ['down', 'logs.tar.gz · 96 MB']], what: 'Watching training run 3' },
        { d: 0, from: '08:40', to: '12:55', end: 'closed', did: ['term'], what: 'Started run 3 of 5' },
        { d: 1, from: '14:30', to: '19:45', end: 'closed', did: ['term'], what: 'Run 2 finished; compared the curves' },
        { d: 1, from: '08:55', to: '13:10', end: 'closed', did: ['term'], what: 'Cleaned up old checkpoints' },
        { d: 3, from: '17:50', to: '18:40', end: 'closed', did: ['term', ['down', 'logs/ · 640 MB']], what: 'Saved the logs of runs 1 and 2' },
      ],
      snippets: [
        ['GPU status', 'nvidia-smi --query-gpu=utilization.gpu,temperature.gpu --format=csv', [T('t-d', 'utilization.gpu [%], temperature.gpu [C]'), '87 %, 64 C', '84 %, 62 C']],
        ['Follow training log', 'tail -f logs/train.log', [`${T('t-d', '[18:42:35] ')}epoch 45/100 | loss ${T('t-y', '0.131')} | acc ${T('t-g', '0.961')}`, T('t-d', '^C')]],
        ['Disk usage', 'df -h /home /', [DF, '/dev/md0        3.8T  2.1T  1.7T  55% /home', '/dev/nvme0n1p2  200G   88G  112G  44% /']],
      ],
    },
    'lab-gpu-02': {
      os: 'Ubuntu 22.04.5 LTS', kernel: '6.5.0-41-generic', cpu: '32 cores · Threadripper PRO 5975WX', mem: '256 GB · swap 8 GB',
      gpu: '2× RTX A6000 · 48 GB each', disks: '/home 3.8 TB · / 200 GB', up: '12 days · since Dec 5',
      key: ['ED25519', 'SHA256:Lm2xQ8vT4kN7pR1zW9cH6bJ3sY0dF5aG2uE8oXiPq6V'], login: 'SSH key id_ed25519', added: 'Jun 19, 2023',
      ports: [{ lp: 6007, to: 'localhost:6006', label: 'TensorBoard for the ViT run', on: false, url: 'http://localhost:6007' }],
      hist: [
        { d: 0, from: '17:20', to: '17:45', end: 'closed', did: ['term', ['up', 'train.py · 9.6 KB']], what: 'Checked the ViT run' },
        { d: 0, from: '10:30', to: '11:05', end: 'closed', did: ['term'], what: 'Read the evaluation results' },
        { d: 1, from: '18:20', to: '18:48', end: 'closed', did: ['files', ['up', 'vit_base.pt · 330 MB']], what: 'Sent the ViT base weights' },
      ],
      snippets: [
        ['GPU status', 'nvidia-smi --query-gpu=name,utilization.gpu --format=csv,noheader', [`NVIDIA RTX A6000, ${T('t-y', '92 %')}`, `NVIDIA RTX A6000, ${T('t-y', '88 %')}`]],
        ['Follow training log', 'tail -f runs/vit/train.log', [`${T('t-d', '[18:42:58] ')}epoch 14/60 | loss ${T('t-y', '0.571')} | acc ${T('t-g', '0.829')}`, T('t-d', '^C')]],
        ['Disk usage', 'df -h /home /', [DF, `/dev/md0        3.8T  3.4T  400G  ${T('t-y', '90%')} /home`, '/dev/nvme0n1p2  200G   95G  105G  48% /']],
      ],
    },
    'hpc-cluster': {
      os: 'Rocky Linux 9.4', kernel: '5.14.0-427.el9', cpu: '64 cores · Xeon Platinum 8358 · login node', mem: '512 GB · swap 16 GB',
      disks: '/scratch 100 TB · /home/me 50 GB', up: '64 days · since Oct 14',
      key: ['ED25519', 'SHA256:Hc7pV2xQ9kL4tN8wR1zM6bF3sJ0dY5aG2uE8oXi0Qe'], login: 'SSH key id_ed25519, then a Duo push', added: 'Nov 3, 2025',
      ports: [{ lp: 8889, to: 'gpu-a100-07:8888', label: 'Jupyter on a compute node, through the login node', on: false }],
      hist: [
        { d: 0, from: '06:05', to: '18:05', end: 'signout', did: ['term'], what: 'Watched sweep1; sweep2 still waits for nodes' },
        { d: 1, from: '09:41', to: '12:30', end: 'closed', did: ['term', ['down', 'results_dec15/ · 1.2 GB']], what: 'Checked that sweep1 started' },
        { d: 2, from: '13:10', to: '13:40', end: 'closed', did: ['term', 'files', ['up', 'sweep.yaml']], what: 'Submitted sweep1 and sweep2' },
        { d: 8, from: '15:00', to: '15:25', end: 'closed', did: ['term'], what: 'Checked the scratch quota' },
      ],
      snippets: [
        ['My jobs', 'squeue -u me', [T('t-d', '  JOBID PARTITION    NAME  ST     TIME NODES'), ` 481516  gpu-a100  sweep1   ${T('t-g', 'R')}  2:14:31     2`]],
        ['Scratch quota', 'lfs quota -h -u me /scratch', ['Disk quotas for usr me: /scratch 61.2T used of 100T']],
        ['Disk usage', 'du -sh /scratch/me/sweeps', ['1.9T    /scratch/me/sweeps']],
      ],
    },
    'client-db': {
      os: 'Ubuntu 22.04.4 LTS', kernel: '5.15.0-105-generic', cpu: '8 vCPU · Xeon Gold 6338', mem: '32 GB · swap 4 GB',
      disks: '/ 100 GB · /var/lib/postgresql 1 TB', up: '23 days on Dec 14', seen: 'Mon, Dec 14',
      key: ['ED25519', 'SHA256:Cd5sW4nT8zL2vR7kX1mC9hB6pJ3sY0dF5aG2uE8o8q'], login: 'password from the vault', added: 'May 7, 2025',
      ports: [{ lp: 5433, to: 'localhost:5432', label: 'PostgreSQL, read-only', on: false }],
      hist: [
        { d: 3, from: '15:10', to: '15:52', end: 'closed', did: ['term'], what: 'Checked the nightly backup' },
        { d: 14, from: '11:05', to: '11:30', end: 'closed', did: ['term'], what: 'Read-only check for the client' },
      ],
      snippets: [
        ['Database size', 'psql -Atc "select pg_size_pretty(pg_database_size(\'clientapp\'))"', ['587 GB']],
        ['Open connections', 'psql -Atc "select count(*) from pg_stat_activity"', ['23']],
        ['Disk usage', 'df -h /var/lib/postgresql', [DF, '/dev/sdb1       1.0T  620G  404G  61% /var/lib/postgresql']],
      ],
      tele: { os: 'Ubuntu 22.04', up: '26 days', cores: '8 vCPU · Xeon Gold', cpu: 9, load: '0.42 · 0.38 · 0.35', mem: [21.4, 32], swap: '0 of 4 GB',
        disks: [['/var/lib/postgresql', 0.62, 1, 'TB'], ['/', 18, 100]], net: [0.4, 0.1], ping: 22, users: 1, seed: 17 },
    },
    'staging-api': {
      os: 'Ubuntu 22.04.4 LTS', kernel: '5.15.0-112-generic', cpu: '8 vCPU · AMD EPYC 7R13', mem: '32 GB · swap 2 GB', disks: '/ 100 GB',
      up: '9 days · since Dec 8', key: ['ED25519', 'SHA256:7hWcN2qX8mT4kL7zR1wB9pJ6sY3dF0aG5uE2oQiV9a'], login: 'SSH key id_ed25519', added: 'Mar 24, 2025',
      ports: [{ lp: 8001, to: 'localhost:8000', label: 'Staging API docs', on: false, url: 'http://localhost:8001/docs' }],
      hist: [
        { d: 1, from: '22:30', to: '22:47', end: 'vpn', did: ['files', ['down', 'db_dump_dec16.sql.gz · paused at 61 %']], what: 'Nightly database dump' },
        { d: 2, from: '14:40', to: '15:22', end: 'closed', did: ['term'], what: 'Tried v1.9 before production' },
      ],
      snippets: [
        ['Restart API', 'sudo systemctl restart api && systemctl is-active api', [T('t-g', 'active')]],
        ['Follow access log', 'tail -f /var/log/api/access.log', [`10.0.3.40 "GET /v1/health" ${T('t-g', '200')} 3 ms`, T('t-d', '^C')]],
        ['Disk usage', 'df -h /', [DF, '/dev/nvme0n1p1  100G   22G   78G  22% /']],
      ],
    },
  };
  const END = { closed: 'you closed it', vpn: 'VPN dropped', signout: 'VPN signed you out' };

  /* ---------- small helpers ---------- */
  const RC = () => window.RC;
  const icon = (n, c) => window.RC.icon(n, c);
  const esc = t => String(t).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  const srv = id => window.RC.SERVERS.find(s => s.id === id);
  const clamp = (v, a, b) => Math.min(Math.max(v, a), b);
  const toMin = t => +t.slice(0, 2) * 60 + +t.slice(3, 5);
  const dur = m => (m < 60 ? `${m} min` : `${Math.floor(m / 60)} h${m % 60 ? ` ${m % 60} min` : ''}`);
  const DOW = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
  const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  const dayLabel = d => {
    if (d === 0) return 'Today';
    if (d === 1) return 'Yesterday';
    const x = new Date(2026, 11, 17 - d);
    return `${DOW[x.getDay()]}, ${MON[x.getMonth()]} ${x.getDate()}`;
  };
  const node = html => { const t = document.createElement('template'); t.innerHTML = html.trim(); return t.content.firstElementChild; };
  const parseHash = h => {
    const m = /^(left|right|top|bottom)-(telemetry|info|ports|history|notes)$/.exec(h || '');
    return m ? { pos: m[1], tab: m[2] } : null;
  };
  const teleItems = id => (/^lab-gpu/.test(id) ? 'cpu,gpu,mem,disk,net,sys' : 'cpu,mem,disk,net,sys');

  /* ---------- state ---------- */
  const S = {
    host: 'aws-prod', active: 'aws-prod', sess: [], mru: [], D: { ...DEF }, hash: false, narrow: false,
    base: {}, blocks: {}, split: new Set(), focus: {}, ports: {}, find: { open: false, q: '', i: 0 },
    ready: false, el: {},
  };
  const sess = id => S.sess.find(x => x.id === id);
  const isLive = x => !!x && (x.st === 'live' || x.st === 'reconnecting');
  Object.keys(HOSTS).forEach(id => { S.ports[id] = HOSTS[id].ports.map(p => ({ ...p })); });

  function loadDock(useHash) {
    let saved = null;
    try { saved = JSON.parse(RC().store.get('rc-dock') || 'null'); } catch { saved = null; }
    const D = { ...DEF, ...(saved && typeof saved === 'object' ? saved : {}) };
    if (useHash) { const m = parseHash(RC().state()); if (m) Object.assign(D, m, { open: true }); }
    if (!POS_IDS.includes(D.pos)) D.pos = DEF.pos;
    if (!TAB_IDS.includes(D.tab)) D.tab = DEF.tab;
    D.f = +D.f ? clamp(+D.f, 0.1, MAX_H) : 0;
    D.w = +D.w ? clamp(+D.w, MIN_W, 2000) : 0;
    D.open = D.open !== false;
    return D;
  }
  const save = () => RC().store.set('rc-dock', JSON.stringify(S.D));

  /* ---------- markup ---------- */
  const actBtn = (act, ic, label, title, attrs = '', chev = false) =>
    `<button type="button" class="ta" data-act="${act}" title="${title}" ${attrs}>${icon(ic)}<span class="lbl">${label}</span>${chev ? icon('chevdown', 'chev') : ''}</button>`;

  const groupHtml = (id, on) => `<div class="tgroup" data-host="${id}"${on ? '' : ' hidden'}>
      <div class="tp main focus"><div class="term" tabindex="0" aria-label="Terminal on ${id}"${SCRIPTED.includes(id) ? ` data-render="terminal" data-host="${id}"` : ''}></div></div>
      <div class="tp second"><div class="term" tabindex="0" aria-label="Second shell on ${id}"></div></div>
    </div>`;

  const chip = d => {
    if (d === 'term') return `<span class="dchip">${icon('terminal')}Terminal</span>`;
    if (d === 'files') return `<span class="dchip">${icon('folder')}Files</span>`;
    return `<span class="dchip" title="${d[0] === 'up' ? 'Upload' : 'Download'}: ${esc(d[1])}">${icon(d[0] === 'up' ? 'upload' : 'download')}${esc(d[1])}</span>`;
  };

  function historyHtml(id) {
    const h = (HOSTS[id] || {}).hist || [];
    if (!h.length) return '<div class="pf-none">No sessions yet.</div>';
    const week = h.filter(e => e.d <= 3);
    const total = week.reduce((n, e) => n + toMin(e.to || NOW) - toMin(e.from), 0);
    const rows = h.map(e => {
      const m = toMin(e.to || NOW) - toMin(e.from);
      const end = e.to
        ? `<span class="t2">${e.to} · </span>${e.end === 'signout' ? `<span class="warn-t">${END[e.end]}</span>` : END[e.end]}`
        : '<span class="ok-t">still connected</span>';
      return `<div class="hr${e.to ? '' : ' now'}" role="row">
        <span class="day" role="cell">${dayLabel(e.d)}</span>
        <span class="t" role="cell">${e.from}<span class="lbl2"> – ${e.to || 'now'}</span></span>
        <span class="end" role="cell">${end}</span>
        <span class="dur" role="cell">${dur(m)}</span>
        <span class="did" role="cell">${e.did.map(chip).join('')}<span class="what">${esc(e.what)}</span></span>
      </div>`;
    }).join('');
    return `<div class="h-sum">${icon('calendar')}<span>This week: <b>${week.length} session${week.length === 1 ? '' : 's'}</b> · <b>${dur(total)}</b> on ${id}</span>
        <a href="servers.html" title="Time connected per day, week, month and year">Usage on the Servers page${icon('arrowright')}</a></div>
      <div class="hist" role="table" aria-label="Sessions on ${id}">
        <div class="hr hh" role="row"><span role="columnheader">Day</span><span role="columnheader">Logged in</span><span role="columnheader">Disconnected</span><span role="columnheader">Duration</span><span role="columnheader">What you did</span></div>
        ${rows}</div>`;
  }

  function routeAttrs(id) {
    const x = sess(id), s = srv(id);
    const st = x ? x.st : 'live';
    if (st === 'failed') return ' data-vpn="failed" data-dot="err"';
    if (st === 'connecting' || st === 'opening') return `${s.vpn ? ' data-vpn="connecting"' : ''} data-dot="wait"`;
    if (st === 'paused' || st === 'reconnecting') return ' data-dot="wait"';
    return ' data-dot="on"';
  }
  function routeBadge(id) {
    const st = (sess(id) || {}).st;
    if (st === 'failed') return '<span class="badge err">Failed</span>';
    if (st === 'paused') return '<span class="badge warn">Sign-in needed</span>';
    if (st === 'connecting' || st === 'opening' || st === 'reconnecting') return '<span class="badge warn">Connecting</span>';
    return '<span class="badge ok">Healthy</span>';
  }

  function infoHtml(id) {
    const s = srv(id), h = HOSTS[id] || {}, x = sess(id);
    const src = isLive(x) ? 'live' : x && x.st === 'paused' ? 'as of 18:05' : `from your last visit${h.seen ? `, ${h.seen}` : ''}`;
    const row = (k, v, cls = '') => `<dt>${k}</dt><dd${cls ? ` class="${cls}"` : ''}>${v == null ? '—' : v}</dd>`;
    const key = h.key ? `<dt>Host key</dt><dd class="mono fp"><span><small>${h.key[0]}</small>${h.key[1]}</span><button type="button" data-act="copy-fp" title="Copy the fingerprint">${icon('copy')}</button></dd>` : '';
    return `<div class="info-grid">
      <section class="box ib"><div class="cardh">${icon('cpu')}System<span class="end">${src}</span></div>
        <dl class="kv">${row('OS', h.os)}${row('Kernel', h.kernel, 'mono')}${row('CPU', h.cpu)}${row('Memory', h.mem)}${h.gpu ? row('GPU', h.gpu) : ''}${row('Disks', h.disks)}${row('Uptime', h.up)}</dl></section>
      <section class="box ib"><div class="cardh">${icon('server')}Server</div>
        <dl class="kv">${row('Hostname', s.hostname, 'mono')}${row('Address', `${s.host}:${RC().portOf(s)}`, 'mono')}${key}${row('Login', `${s.user} · ${h.login || '—'}`)}${row('Added', h.added)}</dl></section>
      <section class="box ib"><div class="cardh">${icon('route')}Route<span class="end">${routeBadge(id)}</span></div>
        <div data-render="route" data-host="${id}"${routeAttrs(id)}></div></section>
    </div>`;
  }

  function pfRow(id, p, k) {
    const x = sess(id);
    const st = !p.on ? 'off' : isLive(x) ? `<span class="ok-t">listening on 127.0.0.1:${p.lp}</span>` : `starts when ${id} is connected`;
    return `<div class="pf${p.on ? ' on' : ''}" data-k="${k}">
      <span class="switch${p.on ? ' on' : ''}" role="switch" tabindex="0" aria-checked="${p.on}" aria-label="Forward port ${p.lp}" title="${p.on ? 'Stop' : 'Start'} this forward"></span>
      <span class="map"><b>${p.lp} <span class="ar">→</span> ${esc(p.to)}</b><small>${esc(p.label || 'No label')} · ${st}</small></span>
      <span class="acts">${p.url && p.on && isLive(x) ? `<button type="button" data-act="pf-open" title="Open ${esc(p.url)} in your browser">${icon('globe')}Open</button>` : ''}<button type="button" data-act="pf-del" title="Remove this forward" aria-label="Remove the forward on port ${p.lp}">${icon('trash')}</button></span>
    </div>`;
  }
  function portsHtml(id) {
    const list = S.ports[id] || [];
    return `<div class="pf-top"><span class="hint">${icon('lock')}<span>Forwards travel inside this SSH connection and listen only on 127.0.0.1, so other computers can't reach them.</span></span>
        <button type="button" class="btn sm soft" data-act="pf-add">${icon('plus')}Add forward</button></div>
      <form class="pf-form" hidden novalidate>
        <label>Local port<input class="inp mono" name="lp" inputmode="numeric" placeholder="8080" autocomplete="off"></label>
        <label>Forward to, as seen from ${id}<input class="inp mono" name="to" placeholder="localhost:8080" autocomplete="off"></label>
        <label class="lab">Label<input class="inp" name="label" placeholder="What it is (optional)" autocomplete="off"></label>
        <span class="row"><button type="submit" class="btn sm primary">${icon('check')}Save</button><button type="button" class="btn sm" data-act="pf-cancel">Cancel</button></span>
        <span class="err-msg" role="alert"></span>
      </form>
      <div class="pf-list">${list.length ? list.map((p, k) => pfRow(id, p, k)).join('') : '<div class="pf-none">No port forwards yet.</div>'}</div>`;
  }

  function lastHtml(id) {
    const e = ((HOSTS[id] || {}).hist || []).find(x => x.to);
    if (!e) return '';
    return `${icon('history')}<span>Last time: <b>${dayLabel(e.d)}, ${e.from} – ${e.to}</b> · ${dur(toMin(e.to) - toMin(e.from))} · ${esc(e.what)}</span>`;
  }

  function teleHtml(id) {
    return `<div class="pane-note" hidden></div>
      <div class="ws-tele" data-render="telemetry" data-host="${RC().TELE && RC().TELE[id] ? id : 'aws-prod'}" data-items="${teleItems(id)}"></div>
      <div class="pane-wait" hidden></div>`;
  }

  /* the include: everything inside .work */
  const INCL = window.RC_INCLUDES = window.RC_INCLUDES || {};
  INCL.workspace = a => {
    S.host = S.active = a.host || 'aws-prod';
    S.hash = a.hash === 'dock';
    if (S.hash) window.RC_HASH_LIVE = true;      // the panel state changes the #hash without reloading
    S.sess = TABS.map(id => ({ id, st: srv(id).state === 'wait' ? 'paused' : 'live' }));
    if (a.add && !sess(a.add)) S.sess.push({ id: a.add, st: 'connecting' });
    if (!sess(S.active)) S.sess.push({ id: S.active, st: 'live' });
    S.mru = [S.active, ...S.sess.map(x => x.id).filter(x => x !== S.active)];   // most recently used first
    const D = S.D = loadDock(S.hash);
    const id = S.active;
    const tabs = DTABS.map(([k, ic, label]) => `<button type="button" class="dtab" role="tab" id="dt-${k}" data-tab="${k}" aria-controls="dp-${k}"
        aria-selected="${k === D.tab}" tabindex="${k === D.tab ? 0 : -1}" title="${label}">${icon(ic)}<span class="lbl">${label}</span>${k === 'ports' ? '<span class="count"></span>' : ''}</button>`).join('');
    const pos = POS.map(([p, t]) => `<button type="button" data-pos="${p}" aria-pressed="${p === D.pos}" title="${t}">${icon('dock' + p)}</button>`).join('');
    const pane = (k, inner, cls = '') => `<div class="dk-pane${cls}" id="dp-${k}" data-pane="${k}" role="tabpanel" aria-labelledby="dt-${k}"${k === D.tab ? '' : ' hidden'}>${inner}</div>`;
    return `<div class="work ws" data-host="${id}">
  <div class="strip" data-render="tabs" data-active="${id}"${a.add ? ` data-add="${a.add}"` : ''} role="tablist" aria-label="Open sessions"></div>
  <div class="ws-area${D.open ? '' : ' no-dock'}" data-pos="${D.pos}">
    <section class="ws-term" aria-label="Terminal">
      <header class="ws-th">
        <div class="ws-conn" data-render="conn" data-host="${id}"></div>
        <div class="ws-acts" role="toolbar" aria-label="Terminal actions">
          ${actBtn('find', 'search', 'Find', 'Find in the terminal (Ctrl+Shift+F)', 'aria-pressed="false"')}
          <span class="ta-wrap">${actBtn('snippets', 'bolt', 'Snippets', 'Snippets: saved commands for this server', 'aria-haspopup="menu" aria-expanded="false"', true)}<div class="ws-menu" role="menu" aria-label="Snippets" hidden></div></span>
          ${actBtn('split', 'split', 'Split', 'Split: a second shell on this server, side by side', 'aria-pressed="false"')}
          ${actBtn('reconnect', 'refresh', 'Reconnect', 'Reconnect this session')}
          <span class="ta-sep" aria-hidden="true"></span>
          ${actBtn('panel', 'dock' + D.pos, 'Panel', 'Show or hide the panel (Ctrl+J)', `aria-pressed="${D.open}" aria-controls="ws-dock"`)}
        </div>
      </header>
      <div class="ws-find" role="search" hidden>${icon('search')}<input type="text" aria-label="Find in the terminal" placeholder="Find in the terminal" spellcheck="false">
        <span class="cnt" aria-live="polite"></span>
        <button type="button" data-act="find-prev" title="Previous match (Shift+Enter)">${icon('chevup')}</button>
        <button type="button" data-act="find-next" title="Next match (Enter)">${icon('chevdown')}</button><span class="kbd" title="Close with Esc">Esc</span></div>
      <div class="ws-terms">${S.sess.map(x => groupHtml(x.id, x.id === id)).join('')}</div>
    </section>
    <div class="ws-split" role="separator" tabindex="0" aria-label="Resize the panel" aria-controls="ws-dock" title="Drag to resize · double-click for the default size"></div>
    <section class="dock" id="ws-dock" aria-label="Panel">
      <header class="dock-h">
        <span class="dk-grip" title="Drag the panel to another side of the terminal">${icon('grip')}</span>
        <div class="dk-tabs" role="tablist" aria-label="Panel">${tabs}</div>
        <span class="dk-sp" title="Drag the panel to another side of the terminal"></span>
        <div class="dk-pos" role="group" aria-label="Dock the panel">${pos}</div>
      </header>
      <div class="dk-body">
        ${pane('telemetry', teleHtml(id), ' tele-pane')}
        ${pane('info', infoHtml(id))}
        ${pane('ports', portsHtml(id))}
        ${pane('history', historyHtml(id))}
        ${pane('notes', `<div class="nt-last">${lastHtml(id)}</div><div class="nt-host"><div class="note" data-note="${id}"></div></div>`, ' notes-pane')}
      </div>
    </section>
    <div class="ws-empty" hidden><div><span class="ei">${icon('terminal')}</span><b>No open sessions</b>
      <p>Open a server with <span class="kbd">+</span> next to the tabs or <span class="kbd">Ctrl+P</span>.</p></div></div>
    <div class="ws-drop" hidden aria-hidden="true"><div class="dz-prev"><span></span></div>
      ${POS.map(([p]) => `<span class="dz" data-zone="${p}">${icon('dock' + p)}</span>`).join('')}
      <span class="ws-ghost">${icon('grip')}<span></span></span></div>
  </div>
</div>`;
  };

  /* ---------- terminals ---------- */
  const group = id => S.el.terms.querySelector(`.tgroup[data-host="${id}"]`);
  const prompt = id => `${T('t-g', `${srv(id).user}@${id}`)}:${T('t-b', '~')}$ `;

  // terminal text for a server without a script in mock.js: the connect log, then a prompt once connected
  function staticTerm(id, st) {
    const s = srv(id), v = s.vpn && RC().vpnById(s.vpn), port = RC().portOf(s);
    const D = t => T('t-d', t);
    const L = [D(`Opening ${id} (${s.user}@${s.host}:${port})`)];
    if (v && v.type === 'forti') {
      L.push(D(`Route: this computer → ${v.name} (${v.gw}:443) → ${s.host}`));
      L.push(`${T('t-c', '[1/3]')} ${v.name} is off · starting it with ${id}'s own VPN login (${s.vpnId})`);
      if (st === 'failed') {
        L.push(`${T('t-c', '[1/3]')} ${T('t-r', `Fortinet: login failed. The VPN ID or password saved for ${id} was rejected.`)}`);
        L.push(D('[2/3] FortiToken code · skipped   [3/3] SSH · skipped'));
        return L.join('\n');
      }
      L.push(`${T('t-c', '[1/3]')} VPN password from the vault · accepted`);
      if (st !== 'live') return L.concat(`${T('t-c', '[2/3]')} ${T('t-y', 'Waiting for your FortiToken code')} ${CUR}`).join('\n');
      L.push(`${T('t-c', '[2/3]')} FortiToken code accepted · ${T('t-g', 'tunnel up')} · ${v.ping || 22} ms`);
      L.push(`${T('t-c', '[3/3]')} SSH ${s.user}@${s.host}:${port} · host key verified · ${T('t-g', 'connected')}`);
      L.push('', 'Welcome to Ubuntu 22.04.4 LTS (GNU/Linux 5.15.0-105-generic x86_64)', D('Last login: Mon Dec 14 15:10:42 2026 from 10.20.250.7'));
    } else if (v) {
      L.push(D(`${v.name} up (${v.ping || 28} ms) · connecting to ${s.host} … `) + (st === 'live' ? T('t-g', 'connected') : ''));
      if (st !== 'live') return L.join('') + CUR;
    } else {
      L.push(D(`Lab network · direct · connecting to ${s.host} … `) + (st === 'live' ? T('t-g', 'connected') : ''));
      if (st !== 'live') return L.join('\n') + CUR;
    }
    return L.join('\n') + '\n' + prompt(id) + CUR;
  }

  // the text before the cursor on the last line: the prompt the next command is typed after
  const promptOf = html => {
    const i = html.lastIndexOf(CUR);
    const head = i < 0 ? html : html.slice(0, i);
    return head.slice(head.lastIndexOf('\n') + 1);
  };
  // the base text (from the renderer or staticTerm) plus what happened since: commands, notes, an end line
  function compose(base, blocks) {
    if (!blocks || !blocks.length) return base;
    const i = base.lastIndexOf(CUR);
    let out = i < 0 ? base : base.slice(0, i);
    const p = promptOf(base);
    let cursor = i >= 0;
    for (const b of blocks) {
      if (b.end) { out += '\n' + b.lines.join('\n'); cursor = false; continue; }
      if (b.wait) { out += '\n' + b.lines.join('\n') + ' '; cursor = true; continue; }
      if (b.cmd != null) out += esc(b.cmd) + '\n' + (b.lines.length ? b.lines.join('\n') + '\n' : '') + p;
      else out += '\n' + b.lines.join('\n') + '\n' + p;
      cursor = true;
    }
    return out + (cursor ? CUR : '');
  }

  function paint(id) {
    const g = group(id);
    if (!g) return;
    ['main', 'second'].forEach(w => {
      const k = `${id}|${w}`, el = g.querySelector(`.tp.${w} .term`);
      if (S.base[k] == null) { el.innerHTML = ''; return; }
      el.innerHTML = compose(S.base[k], S.blocks[k]);
      el.scrollTop = el.scrollHeight;
    });
    g.classList.toggle('split', S.split.has(id));
    g.querySelectorAll('.tp').forEach(tp => tp.classList.toggle('focus', tp.classList.contains(S.focus[id] || 'main')));
    banner(id);
    if (S.find.open && id === S.active) runFind(false);
  }

  // a paused session (VPN signed out) says why, with the way back
  function banner(id) {
    const g = group(id), x = sess(id), main = g.querySelector('.tp.main');
    let b = main.querySelector('.tbanner');
    if (!x || x.st !== 'paused') { if (b) b.remove(); return; }
    if (b) return;
    const s = srv(id), v = s.vpn && RC().vpnById(s.vpn);
    main.insertAdjacentHTML('beforeend', `<div class="tbanner" role="status">${icon('alert')}<span><b>${v ? v.name : 'The VPN'} signed you out at 18:05</b> (12-hour limit), so this SSH session is disconnected. Slurm jobs keep running on the cluster.</span>
      <a class="btn sm" href="tunnels.html">${icon('shield')}Sign in on the VPN page</a></div>`);
  }

  function setStatic(id) {
    if (SCRIPTED.includes(id)) return;
    S.base[`${id}|main`] = staticTerm(id, (sess(id) || {}).st || 'live');
  }

  function ensureGroup(id) {
    let g = group(id);
    if (g) return g;
    S.el.terms.insertAdjacentHTML('beforeend', groupHtml(id, false));
    g = group(id);
    if (SCRIPTED.includes(id)) RC().renderAll();     // fills the new terminal, then 'rc:render' paints it
    else { setStatic(id); paint(id); }
    return g;
  }

  /* ---------- find ---------- */
  function clearHits(root) {
    root.querySelectorAll('mark.hit').forEach(m => m.replaceWith(document.createTextNode(m.textContent)));
    root.querySelectorAll('.term').forEach(t => t.normalize());
  }
  function runFind(reset) {
    const g = group(S.active), cnt = S.el.find.querySelector('.cnt');
    if (!g) return;
    clearHits(g);
    const q = S.find.q.toLowerCase();
    const hits = [];
    if (q) {
      g.querySelectorAll('.tp .term').forEach(term => {
        if (term.closest('.tp').offsetParent === null) return;
        const tw = document.createTreeWalker(term, NodeFilter.SHOW_TEXT);
        const list = [];
        while (tw.nextNode()) list.push(tw.currentNode);
        list.forEach(n => {
          const s = n.nodeValue, low = s.toLowerCase();
          let i = low.indexOf(q);
          if (i < 0) return;
          const frag = document.createDocumentFragment();
          let last = 0;
          while (i >= 0) {
            frag.append(s.slice(last, i));
            const m = document.createElement('mark');
            m.className = 'hit';
            m.textContent = s.slice(i, i + q.length);
            frag.append(m);
            hits.push(m);
            last = i + q.length;
            i = low.indexOf(q, last);
          }
          frag.append(s.slice(last));
          n.replaceWith(frag);
        });
      });
    }
    if (reset) S.find.i = hits.length ? hits.length - 1 : 0;       // the newest match first, like a terminal
    S.find.i = hits.length ? (S.find.i + hits.length) % hits.length : 0;
    const cur = hits[S.find.i];
    if (cur) {
      cur.classList.add('cur');
      const term = cur.closest('.term');
      term.scrollTop = clamp(cur.offsetTop - term.clientHeight / 2, 0, term.scrollHeight);
    }
    cnt.textContent = !q ? '' : hits.length ? `${S.find.i + 1} of ${hits.length}` : 'No results';
    cnt.classList.toggle('none', !!q && !hits.length);
    S.find.n = hits.length;
  }
  function setFind(open) {
    S.find.open = open;
    S.el.find.hidden = !open;
    S.el.acts.querySelector('[data-act="find"]').setAttribute('aria-pressed', open);
    const inp = S.el.find.querySelector('input');
    if (open) { inp.value = S.find.q; inp.focus(); inp.select(); runFind(true); }
    else { S.el.terms.querySelectorAll('.tgroup').forEach(clearHits); }
  }
  const stepFind = d => { if (!S.find.n) return; S.find.i += d; runFind(false); };

  /* ---------- snippets, split, reconnect ---------- */
  function setMenu(open) {
    const m = S.el.menu, b = S.el.acts.querySelector('[data-act="snippets"]');
    if (open) {
      const id = S.active, list = (HOSTS[id] || {}).snippets || [];
      const where = S.split.has(id) ? `the ${S.focus[id] === 'second' ? 'second' : 'first'} shell` : 'the terminal';
      m.innerHTML = `<div class="mh">Snippets for ${id}</div>${list.map((sn, k) => `<button type="button" class="mi" role="menuitem" data-k="${k}">${icon('play')}<span>${sn[0]}</span><small>${esc(sn[1])}</small></button>`).join('')}
        <div class="mf">Typed into ${where} as if you typed it.</div>`;
    }
    m.hidden = !open;
    b.setAttribute('aria-expanded', open);
    if (open) { const f = m.querySelector('.mi'); if (f) f.focus(); }
  }
  function runSnippet(k) {
    const id = S.active, sn = ((HOSTS[id] || {}).snippets || [])[k];
    if (!sn || !isLive(sess(id))) return;
    const w = S.split.has(id) ? (S.focus[id] || 'main') : 'main';
    (S.blocks[`${id}|${w}`] = S.blocks[`${id}|${w}`] || []).push({ cmd: sn[1], lines: sn[2] });
    setMenu(false);
    paint(id);
    const t = group(id).querySelector(`.tp.${w} .term`);
    if (t) t.focus({ preventScroll: true });
  }
  function toggleSplit() {
    const id = S.active;
    if (!isLive(sess(id))) return;
    if (S.split.has(id)) {
      S.split.delete(id);
      delete S.base[`${id}|second`];
      delete S.blocks[`${id}|second`];
      S.focus[id] = 'main';
    } else {
      S.split.add(id);
      S.base[`${id}|second`] = `${T('t-d', `Shell 2 on ${id} · opened ${NOW}`)}\n${promptOf(S.base[`${id}|main`] || prompt(id) + CUR)}${CUR}`;
      S.focus[id] = 'second';
    }
    paint(id);
    updateActions();
  }
  function reconnect() {
    const id = S.active, x = sess(id), s = srv(id);
    if (!x || x.st !== 'live') return;
    x.st = 'reconnecting';
    const k = `${id}|main`;
    const blk = { wait: true, lines: [T('t-d', `Reconnecting to ${s.host}:${RC().portOf(s)} …`)] };
    (S.blocks[k] = S.blocks[k] || []).push(blk);
    paint(id); renderConn(); updateActions(); fillInfo(id);
    setTimeout(() => {
      x.st = 'live';
      blk.wait = false;
      blk.lines = [T('t-d', `Reconnecting to ${s.host}:${RC().portOf(s)} … `) + T('t-g', 'connected') + T('t-d', ' · host key verified · 0.8 s')];
      paint(id); renderConn(); updateActions(); fillInfo(id);
      RC().toast(`Reconnected to ${id} in 0.8 s`);
    }, 1100);
  }

  /* ---------- session tabs ---------- */
  const tabHtml = id => {
    const s = srv(id), t = RC().typeOf(s);
    return `<span class="ctab" style="--c:var(--c-${t})" title="${s.user}@${s.host}:${RC().portOf(s)}"><span class="cdot"></span><span class="nm">${id}</span>${t === 'lab' ? '' : RC().badge(t)}<span class="x" title="Close tab">${icon('x')}</span></span>`;
  };
  // the renderer draws the base tabs; this makes them match the open sessions (closed, added, connecting, failed)
  function decorateTabs() {
    const strip = S.el.strip, plus = strip.querySelector(':scope > a');
    if (!plus) return;
    const got = {};
    strip.querySelectorAll('.ctab').forEach(t => { got[t.querySelector('.nm').textContent] = t; t.remove(); });
    S.sess.forEach(x => {
      const t = got[x.id] || node(tabHtml(x.id));
      const on = x.id === S.active;
      t.classList.toggle('active', on);
      t.querySelectorAll('.busy').forEach(b => b.remove());
      const busy = { connecting: 'connecting…', opening: 'connecting…', reconnecting: 'reconnecting…', failed: 'failed' }[x.st];
      if (busy) t.querySelector('.x').insertAdjacentHTML('beforebegin', `<span class="busy${x.st === 'failed' ? ' err' : ''}">${busy}</span>`);
      t.setAttribute('role', 'tab');
      t.setAttribute('aria-selected', on);
      t.tabIndex = on ? 0 : -1;
      const xb = t.querySelector('.x');
      xb.setAttribute('role', 'button');
      xb.setAttribute('aria-label', `Close ${x.id}`);
      strip.insertBefore(t, plus);
    });
  }
  function renderConn() {
    const c = S.el.conn, x = sess(S.active);
    if (!x) return;
    c.dataset.host = x.id;
    if (['connecting', 'opening', 'reconnecting'].includes(x.st)) c.dataset.state = 'connecting'; else delete c.dataset.state;
    window.RC_EXTRA.conn(c);
    const k = c.querySelector('.keychip');
    if (!k) return;
    if (x.st === 'reconnecting') k.innerHTML = `${icon('refresh')}Reconnecting`;
    if (x.st === 'failed') k.outerHTML = `<span class="keychip err" title="Nothing reached ${x.id}: the VPN step failed">${icon('shieldx')}Not connected</span>`;
    if (x.st === 'paused') k.outerHTML = `<span class="keychip warn" title="The VPN signed you out; sign in again to reconnect">${icon('alert')}VPN sign-in needed</span>`;
  }
  function updateActions() {
    const x = sess(S.active), live = !!x && x.st === 'live';
    const why = !x ? '' : x.st === 'paused' ? ' (sign in to the VPN first)' : x.st === 'failed' ? ' (not connected)' : !live ? ' (connecting…)' : '';
    const set = (act, on, title) => {
      const b = S.el.acts.querySelector(`[data-act="${act}"]`);
      b.disabled = !on;
      b.title = title + (on ? '' : why);
    };
    set('snippets', live, 'Snippets: saved commands for this server');
    set('split', live, 'Split: a second shell on this server, side by side');
    set('reconnect', live, 'Reconnect this session');
    S.el.acts.querySelector('[data-act="split"]').setAttribute('aria-pressed', S.split.has(S.active));
    if (!live) setMenu(false);
    // Ports tab: how many forwards are running
    const n = isLive(x) ? (S.ports[S.active] || []).filter(p => p.on).length : 0;
    const c = S.el.dock.querySelector('.dtab .count');
    c.textContent = n ? String(n) : '';
    c.title = n ? `${n} forward${n === 1 ? '' : 's'} running` : '';
  }

  /* ---------- panel contents for the chosen server ---------- */
  function fillTele(id) {
    const pane = S.el.panes.telemetry, el = pane.querySelector('.ws-tele'), note = pane.querySelector('.pane-note'), wait = pane.querySelector('.pane-wait');
    const x = sess(id), s = srv(id), v = s.vpn && RC().vpnById(s.vpn);
    const known = !!(RC().TELE && RC().TELE[id]);
    const show = known && (isLive(x) || (x && x.st === 'paused'));
    el.dataset.host = known ? id : 'aws-prod';
    el.dataset.items = teleItems(id);
    el.hidden = !show;
    pane.classList.toggle('stale', !!x && x.st === 'paused');
    note.hidden = !(x && x.st === 'paused');
    if (!note.hidden) note.innerHTML = `${icon('clock')}<span>Last values from 18:05. Live again after you sign in to ${v ? v.name : 'the VPN'}.</span>`;
    wait.hidden = show;
    wait.classList.toggle('err', !!x && x.st === 'failed');
    if (!show) {
      wait.innerHTML = x && x.st === 'failed'
        ? `<div><span class="ei">${icon('shieldx')}</span><b>Not connected</b>The VPN sign-in failed, so there is nothing to measure yet.</div>`
        : `<div><span class="ei">${icon('activity')}</span><b>Telemetry starts once ${id} is connected</b>CPU, memory, disk and network appear here a few seconds later.</div>`;
    } else window.RC_EXTRA.telemetry(el);
  }
  function fillInfo(id) {
    const p = S.el.panes.info;
    p.innerHTML = infoHtml(id);
    p.querySelectorAll('[data-render="route"]').forEach(r => window.RC_EXTRA.route(r));
  }
  function fillPorts(id) { S.el.panes.ports.innerHTML = portsHtml(id); }
  function fillHistory(id) { S.el.panes.history.innerHTML = historyHtml(id); }
  function fillNotes(id) {
    const host = S.el.panes.notes.querySelector('.nt-host');
    S.el.panes.notes.querySelector('.nt-last').innerHTML = lastHtml(id);
    let n = host.querySelector(`.note[data-note="${id}"]`);
    if (!n) {
      host.insertAdjacentHTML('beforeend', `<div class="note" data-note="${id}"></div>`);
      n = host.lastElementChild;
      if (window.RC_NOTES) window.RC_NOTES.init(n);
    }
    host.querySelectorAll('.note').forEach(x => { x.hidden = x !== n; });
  }
  function fillAll(id) { fillTele(id); fillInfo(id); fillPorts(id); fillHistory(id); fillNotes(id); }

  /* ---------- switching sessions ---------- */
  function switchTo(id) {
    if (!sess(id)) return;
    S.mru = [id, ...S.mru.filter(x => x !== id)];
    if (S.active === id) { decorateTabs(); return; }
    S.active = id;
    S.el.root.dataset.host = id;
    S.el.strip.dataset.active = id;
    ensureGroup(id);
    S.el.terms.querySelectorAll('.tgroup').forEach(g => { g.hidden = g.dataset.host !== id; });
    setMenu(false);
    decorateTabs();
    renderConn();
    fillAll(id);
    updateActions();
    paint(id);
  }
  function setState(id, st) {
    const x = sess(id);
    if (!x) return;
    x.st = st;
    if (st === 'live') {
      const s = srv(id), v = s.vpn && RC().vpnById(s.vpn);
      if (v && v.state !== 'up') Object.assign(v, { state: 'up', ping: v.ping || 22 });   // the VPN came up on the way
      if (s.state !== 'on') s.state = 'on';
      if (HOSTS[id] && HOSTS[id].tele && RC().TELE && !RC().TELE[id]) RC().TELE[id] = HOSTS[id].tele;
    }
    setStatic(id);
    decorateTabs();
    paint(id);
    if (id === S.active) { renderConn(); fillAll(id); updateActions(); }
  }
  function openSession(id) {
    if (sess(id)) { switchTo(id); return; }
    const s = srv(id);
    if (!s) return;
    S.sess.push({ id, st: 'opening' });
    switchTo(id);
    setTimeout(() => { setState(id, 'live'); RC().toast(`Connected to ${id}`); }, 900);
  }
  function closeSession(id, opt = {}) {
    const i = S.sess.findIndex(x => x.id === id);
    if (i < 0) return;
    S.sess.splice(i, 1);
    S.mru = S.mru.filter(x => x !== id);
    S.split.delete(id);
    Object.keys(S.blocks).forEach(k => { if (k.startsWith(id + '|')) delete S.blocks[k]; });
    delete S.base[`${id}|second`];
    if (S.el.strip.dataset.add === id) delete S.el.strip.dataset.add;
    const g = group(id);
    if (g) g.hidden = true;
    if (!S.sess.length) {
      S.el.area.classList.add('empty');
      S.el.root.querySelector('.ws-empty').hidden = false;
      setFind(false);
      decorateTabs();
      if (!opt.quiet) RC().toast(`Closed ${id}`, 'info');
      return;
    }
    if (S.active === id) {
      const next = S.mru.find(x => sess(x)) || S.sess[Math.min(i, S.sess.length - 1)].id;   // back to the tab used before
      S.active = null;
      switchTo(next);
    } else decorateTabs();
    if (!opt.quiet) RC().toast(`Closed ${id}. Open it again from Quick connect (Ctrl+P).`, 'info');
  }

  /* ---------- the panel: position, size, tab, open ---------- */
  const effPos = () => (S.narrow && (S.D.pos === 'left' || S.D.pos === 'right') ? 'bottom' : S.D.pos);
  const vertical = p => p === 'bottom' || p === 'top';
  const inner = () => ({ w: S.el.area.clientWidth - 2 * PAD, h: S.el.area.clientHeight - 2 * PAD });
  const sizeOf = p => {
    const r = inner();
    return vertical(p)
      ? clamp(Math.round(S.D.f ? S.D.f * r.h : autoH(r.h)), MIN_H, Math.max(MIN_H, Math.floor(r.h * MAX_H)))
      : clamp(Math.round(S.D.w || autoW(r.w)), MIN_W, Math.max(MIN_W, Math.floor(r.w * MAX_W)));
  };
  function applySize() {
    const p = effPos(), px = sizeOf(p), r = inner();
    S.el.dock.style.flex = `0 0 ${px}px`;
    const sp = S.el.split;
    sp.setAttribute('aria-orientation', vertical(p) ? 'horizontal' : 'vertical');
    sp.setAttribute('aria-valuemin', vertical(p) ? MIN_H : MIN_W);
    sp.setAttribute('aria-valuemax', Math.round(vertical(p) ? r.h * MAX_H : r.w * MAX_W));
    sp.setAttribute('aria-valuenow', px);
  }
  function layout() {
    const p = effPos();
    S.el.area.dataset.pos = p;
    S.el.area.classList.toggle('no-dock', !S.D.open);
    S.el.dock.querySelectorAll('.dk-pos button').forEach(b => {
      const chosen = b.dataset.pos === S.D.pos;
      b.setAttribute('aria-pressed', b.dataset.pos === p);
      b.title = POS.find(x => x[0] === b.dataset.pos)[1] + (chosen && p !== S.D.pos ? ' · moves back when the window is wider' : '');
    });
    const pb = S.el.acts.querySelector('[data-act="panel"]');
    pb.setAttribute('aria-pressed', S.D.open);
    pb.querySelector('.ic').outerHTML = icon('dock' + p);
    applySize();
  }
  function syncHash() {
    if (!S.hash) return;
    const h = S.D.pos === 'bottom' && S.D.tab === 'telemetry' ? '' : `${S.D.pos}-${S.D.tab}`;
    if (RC().state() !== h) history.replaceState(null, '', h ? `#${h}` : location.pathname + location.search);
    document.querySelectorAll('.pv .pvst a').forEach(a => a.classList.toggle('on', a.getAttribute('href') === `#${h}`));
  }
  function setPos(p) {
    if (!POS_IDS.includes(p)) return;
    if (S.narrow && (p === 'left' || p === 'right')) RC().toast(`The window is narrow, so the panel stays at the bottom. It moves to the ${p} when the window is wider.`, 'info');
    const moved = p !== S.D.pos || !S.D.open;
    S.D.pos = p;
    S.D.open = true;
    layout(); save(); syncHash();
    if (moved) { S.el.dock.classList.remove('arrive'); void S.el.dock.offsetWidth; S.el.dock.classList.add('arrive'); }
  }
  function setTab(t, focus) {
    if (!TAB_IDS.includes(t)) return;
    S.D.tab = t;
    S.el.dock.querySelectorAll('.dtab').forEach(b => {
      const on = b.dataset.tab === t;
      b.setAttribute('aria-selected', on);
      b.tabIndex = on ? 0 : -1;
      if (on && focus) b.focus();
    });
    Object.entries(S.el.panes).forEach(([k, pane]) => { pane.hidden = k !== t; });
    if (!S.D.open) { S.D.open = true; layout(); }
    save(); syncHash();
  }
  function setOpen(open) {
    S.D.open = open;
    layout(); save();
    if (!open && S.el.dock.contains(document.activeElement)) S.el.acts.querySelector('[data-act="panel"]').focus();
  }

  /* resize with the splitter (mouse, touch or arrow keys) */
  function sizeFromPointer(x, y) {
    const a = S.el.area, r = a.getBoundingClientRect(), k = r.width / a.offsetWidth || 1, p = effPos();
    const lx = (x - r.left) / k, ly = (y - r.top) / k, half = 4;
    const px = { bottom: a.offsetHeight - PAD - ly - half, top: ly - PAD - half, right: a.offsetWidth - PAD - lx - half, left: lx - PAD - half }[p];
    setSize(p, px);
  }
  function setSize(p, px) {
    const r = inner();
    if (vertical(p)) S.D.f = clamp(px, MIN_H, Math.max(MIN_H, r.h * MAX_H)) / r.h;
    else S.D.w = Math.round(clamp(px, MIN_W, Math.max(MIN_W, r.w * MAX_W)));
    applySize();
  }
  function wireSplitter() {
    const sp = S.el.split;
    sp.addEventListener('pointerdown', e => {
      if (e.button !== 0) return;
      e.preventDefault();
      sp.setPointerCapture(e.pointerId);
      sp.classList.add('drag');
      S.el.area.classList.add('resizing');
      const move = ev => sizeFromPointer(ev.clientX, ev.clientY);
      const up = () => {
        sp.classList.remove('drag');
        S.el.area.classList.remove('resizing');
        sp.removeEventListener('pointermove', move);
        sp.removeEventListener('pointerup', up);
        sp.removeEventListener('pointercancel', up);
        save();
      };
      sp.addEventListener('pointermove', move);
      sp.addEventListener('pointerup', up);
      sp.addEventListener('pointercancel', up);
    });
    sp.addEventListener('dblclick', () => {
      if (vertical(effPos())) S.D.f = 0; else S.D.w = 0;   // back to the default size
      applySize(); save();
    });
    sp.addEventListener('keydown', e => {
      const p = effPos(), grow = { bottom: 'ArrowUp', top: 'ArrowDown', right: 'ArrowLeft', left: 'ArrowRight' }[p];
      const shrink = { bottom: 'ArrowDown', top: 'ArrowUp', right: 'ArrowRight', left: 'ArrowLeft' }[p];
      if (e.key !== grow && e.key !== shrink) return;
      e.preventDefault();
      setSize(p, sizeOf(p) + (e.key === grow ? 16 : -16));
      save();
    });
  }

  /* move the panel by dragging its header onto an edge of the work area */
  function zoneAt(x, y) {
    const r = S.el.area.getBoundingClientRect();
    const fx = (x - r.left) / r.width, fy = (y - r.top) / r.height;
    const d = { left: fx, right: 1 - fx, top: fy, bottom: 1 - fy };
    if (S.narrow) { delete d.left; delete d.right; }
    const best = Object.entries(d).sort((a, b) => a[1] - b[1])[0];
    return best && best[1] <= 0.36 && fx > -0.05 && fx < 1.05 && fy > -0.05 && fy < 1.05 ? best[0] : null;
  }
  function wireDrag() {
    const head = S.el.dock.querySelector('.dock-h'), drop = S.el.root.querySelector('.ws-drop');
    const prev = drop.querySelector('.dz-prev'), ghost = drop.querySelector('.ws-ghost');
    let st = null;
    const label = { left: 'Dock on the left', right: 'Dock on the right', top: 'Dock at the top', bottom: 'Dock at the bottom' };
    const show = (x, y) => {
      const a = S.el.area, r = a.getBoundingClientRect(), k = r.width / a.offsetWidth || 1;
      const z = zoneAt(x, y);
      st.zone = z;
      drop.querySelectorAll('.dz').forEach(d => {
        d.classList.toggle('on', d.dataset.zone === z);
        d.hidden = S.narrow && (d.dataset.zone === 'left' || d.dataset.zone === 'right');
      });
      prev.classList.toggle('on', !!z);
      if (z) prev.dataset.z = z;
      if (z) {
        const W = a.offsetWidth, H = a.offsetHeight, size = sizeOf(z);
        const g = { left: [PAD, PAD, size, H - 2 * PAD], right: [W - PAD - size, PAD, size, H - 2 * PAD],
          top: [PAD, PAD, W - 2 * PAD, size], bottom: [PAD, H - PAD - size, W - 2 * PAD, size] }[z];
        Object.assign(prev.style, { left: `${g[0]}px`, top: `${g[1]}px`, width: `${g[2]}px`, height: `${g[3]}px` });
        prev.querySelector('span').textContent = label[z];
      }
      const gx = clamp((x - r.left) / k + 14, 4, a.offsetWidth - ghost.offsetWidth - 4);
      const gy = clamp((y - r.top) / k + 14, 4, a.offsetHeight - 34);
      ghost.style.transform = `translate(${gx}px, ${gy}px)`;
    };
    const finish = commit => {
      if (!st) return;
      const { zone, on, pid } = st;
      st = null;
      try { head.releasePointerCapture(pid); } catch { /* already released */ }
      document.removeEventListener('keydown', onKey, true);
      if (on) {
        drop.hidden = true;
        S.el.area.classList.remove('dragging');
        if (commit && zone) setPos(zone);
      }
    };
    const onKey = e => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); finish(false); } };
    head.addEventListener('pointerdown', e => {
      if (e.button !== 0 || e.target.closest('button')) return;
      e.preventDefault();
      st = { x: e.clientX, y: e.clientY, on: false, zone: null, pid: e.pointerId };
      head.setPointerCapture(e.pointerId);
      document.addEventListener('keydown', onKey, true);
    });
    head.addEventListener('pointermove', e => {
      if (!st) return;
      if (!st.on) {
        if (Math.hypot(e.clientX - st.x, e.clientY - st.y) < 5) return;
        st.on = true;
        setMenu(false);
        ghost.querySelector('span').textContent = `Panel · ${DTABS.find(t => t[0] === S.D.tab)[2]}`;
        drop.hidden = false;
        S.el.area.classList.add('dragging');
      }
      show(e.clientX, e.clientY);
    });
    head.addEventListener('pointerup', () => finish(true));
    head.addEventListener('pointercancel', () => finish(false));
    head.addEventListener('lostpointercapture', () => finish(false));
  }

  /* ---------- wiring ---------- */
  function wire() {
    const E = S.el;
    // session tabs
    E.strip.addEventListener('click', e => {
      const t = e.target.closest('.ctab');
      if (!t) return;
      const id = t.querySelector('.nm').textContent;
      if (e.target.closest('.x')) closeSession(id); else switchTo(id);
    });
    E.strip.addEventListener('auxclick', e => {
      const t = e.target.closest('.ctab');
      if (t && e.button === 1) { e.preventDefault(); closeSession(t.querySelector('.nm').textContent); }
    });
    E.strip.addEventListener('keydown', e => {
      const t = e.target.closest('.ctab');
      if (!t) return;
      const id = t.querySelector('.nm').textContent;
      const tabs = [...E.strip.querySelectorAll('.ctab')];
      const i = tabs.indexOf(t);
      if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); switchTo(id); }
      else if (e.key === 'Delete') { e.preventDefault(); closeSession(id); }
      else if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
        e.preventDefault();
        const n = tabs[(i + (e.key === 'ArrowRight' ? 1 : -1) + tabs.length) % tabs.length];
        if (n) n.focus();
      }
    });
    // terminal actions
    E.acts.addEventListener('click', e => {
      const b = e.target.closest('button[data-act]');
      if (!b || b.disabled) return;
      const act = b.dataset.act;
      if (act === 'find') setFind(!S.find.open);
      else if (act === 'snippets') setMenu(E.menu.hidden);
      else if (act === 'split') toggleSplit();
      else if (act === 'reconnect') reconnect();
      else if (act === 'panel') setOpen(!S.D.open);
    });
    E.menu.addEventListener('click', e => { const m = e.target.closest('.mi'); if (m) runSnippet(+m.dataset.k); });
    E.menu.addEventListener('keydown', e => {
      const items = [...E.menu.querySelectorAll('.mi')], i = items.indexOf(document.activeElement);
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        items[(i + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length].focus();
      } else if (e.key === 'Escape' || e.key === 'Tab') {
        if (e.key === 'Escape') e.preventDefault();
        setMenu(false);
        if (e.key === 'Escape') E.acts.querySelector('[data-act="snippets"]').focus();
      }
    });
    document.addEventListener('pointerdown', e => {
      if (!E.menu.hidden && !e.target.closest('.ta-wrap')) setMenu(false);
    });
    // find
    const inp = E.find.querySelector('input');
    inp.addEventListener('input', () => { S.find.q = inp.value; runFind(true); });
    inp.addEventListener('keydown', e => {
      if (e.key === 'Enter') { e.preventDefault(); stepFind(e.shiftKey ? -1 : 1); }
      else if (e.key === 'Escape') { e.preventDefault(); setFind(false); E.acts.querySelector('[data-act="find"]').focus(); }
    });
    E.find.addEventListener('click', e => {
      const b = e.target.closest('button[data-act]');
      if (b) stepFind(b.dataset.act === 'find-next' ? 1 : -1);
    });
    // which shell is in focus when split
    E.terms.addEventListener('pointerdown', e => {
      const tp = e.target.closest('.tp'), g = tp && tp.closest('.tgroup');
      if (!tp || !g.classList.contains('split')) return;
      S.focus[g.dataset.host] = tp.classList.contains('second') ? 'second' : 'main';
      g.querySelectorAll('.tp').forEach(x => x.classList.toggle('focus', x === tp));
    });
    // panel header: tabs and position
    const dh = E.dock.querySelector('.dock-h');
    dh.addEventListener('click', e => {
      const t = e.target.closest('.dtab');
      if (t) { setTab(t.dataset.tab); return; }
      const p = e.target.closest('.dk-pos button');
      if (p) setPos(p.dataset.pos);
    });
    E.dock.querySelector('.dk-tabs').addEventListener('keydown', e => {
      if (!['ArrowRight', 'ArrowLeft', 'Home', 'End'].includes(e.key)) return;
      e.preventDefault();
      const i = TAB_IDS.indexOf(S.D.tab);
      const n = e.key === 'Home' ? 0 : e.key === 'End' ? TAB_IDS.length - 1 : (i + (e.key === 'ArrowRight' ? 1 : -1) + TAB_IDS.length) % TAB_IDS.length;
      setTab(TAB_IDS[n], true);
    });
    // panel contents
    E.dock.querySelector('.dk-body').addEventListener('click', e => {
      const b = e.target.closest('[data-act], .pf .switch');
      if (!b) return;
      const id = S.active, row = b.closest('.pf'), list = S.ports[id] || [];
      const p = row ? list[+row.dataset.k] : null;
      if (b.classList.contains('switch')) togglePort(id, p);
      else if (b.dataset.act === 'pf-open' && p) RC().toast(`Opening ${p.url} in your browser`, 'info');
      else if (b.dataset.act === 'pf-del' && p) {
        list.splice(list.indexOf(p), 1);
        fillPorts(id); updateActions();
        RC().toast(`Removed the forward on port ${p.lp}`, 'info');
      } else if (b.dataset.act === 'pf-add') showPortForm(true);
      else if (b.dataset.act === 'pf-cancel') showPortForm(false);
      else if (b.dataset.act === 'copy-fp') {
        const h = HOSTS[id];
        try { navigator.clipboard.writeText(`${h.key[0]} ${h.key[1]}`).catch(() => {}); } catch { /* clipboard refused */ }
        RC().toast(`Copied the host key fingerprint of ${id}`);
      }
    });
    E.dock.querySelector('.dk-body').addEventListener('keydown', e => {
      const sw = e.target.closest('.pf .switch');
      if (sw && (e.key === ' ' || e.key === 'Enter')) { e.preventDefault(); sw.click(); }
    });
    E.dock.querySelector('.dk-body').addEventListener('submit', e => { e.preventDefault(); addPort(e.target); });
    // shortcuts: Ctrl+J panel, Ctrl+Shift+F find, Ctrl+P or Ctrl+T quick connect (the + says Ctrl+T), Ctrl+Shift+L lock (as the lock button in the top bar says)
    document.addEventListener('keydown', e => {
      const modal = document.querySelector('.window > .scrim:not([hidden])');
      const k = e.key.toLowerCase();
      if (e.ctrlKey && e.shiftKey && !e.altKey && (k === 'l' || e.code === 'KeyL')) { e.preventDefault(); location.href = 'pin.html'; return; }
      if (e.ctrlKey && !e.altKey && !e.shiftKey && (k === 'p' || e.code === 'KeyP' || k === 't' || e.code === 'KeyT')) {
        e.preventDefault();
        if (typeof window.RC_PALETTE === 'function') window.RC_PALETTE(); else if (!modal) location.href = 'palette.html';
        return;
      }
      if (modal || S.el.area.classList.contains('empty')) return;
      if (e.ctrlKey && !e.altKey && !e.shiftKey && (k === 'j' || e.code === 'KeyJ')) { e.preventDefault(); setOpen(!S.D.open); }
      else if (e.ctrlKey && e.shiftKey && (k === 'f' || e.code === 'KeyF')) { e.preventDefault(); setFind(!S.find.open || document.activeElement !== inp); }
      else if (e.key === 'Escape' && !E.menu.hidden) { setMenu(false); }
    });
    addEventListener('hashchange', () => {
      if (!S.hash) return;
      const h = RC().state();
      const m = parseHash(h) || (h === '' ? { pos: 'bottom', tab: 'telemetry' } : null);
      if (!m) return;
      S.D.pos = m.pos;
      S.D.open = true;
      layout();
      setTab(m.tab);
    });
    wireSplitter();
    wireDrag();
    new ResizeObserver(() => {
      const n = S.el.area.clientWidth < NARROW;
      if (n !== S.narrow) { S.narrow = n; layout(); } else applySize();
    }).observe(E.area);
  }

  /* ---------- ports ---------- */
  function togglePort(id, p) {
    if (!p) return;
    p.on = !p.on;
    fillPorts(id); updateActions();
    const live = isLive(sess(id));
    RC().toast(p.on ? (live ? `Forwarding 127.0.0.1:${p.lp} → ${p.to} through ${id}` : `Port ${p.lp} starts when ${id} is connected`) : `Stopped the forward on port ${p.lp}`, p.on ? 'ok' : 'info');
    const sw = S.el.panes.ports.querySelector(`.pf[data-k="${(S.ports[id] || []).indexOf(p)}"] .switch`);
    if (sw) sw.focus();
  }
  function showPortForm(open) {
    const f = S.el.panes.ports.querySelector('.pf-form'), add = S.el.panes.ports.querySelector('[data-act="pf-add"]');
    f.hidden = !open;
    add.hidden = open;
    if (open) { f.reset(); f.querySelector('.err-msg').textContent = ''; f.querySelectorAll('.inp').forEach(i => i.classList.remove('bad')); f.querySelector('[name="lp"]').focus(); }
    else add.focus();
  }
  function addPort(f) {
    const id = S.active, list = S.ports[id] = S.ports[id] || [];
    const lpI = f.querySelector('[name="lp"]'), toI = f.querySelector('[name="to"]'), err = f.querySelector('.err-msg');
    const lp = +lpI.value.trim(), to = toI.value.trim(), label = f.querySelector('[name="label"]').value.trim();
    let msg = '', bad = null;
    if (!/^\d+$/.test(lpI.value.trim()) || lp < 1 || lp > 65535) { msg = 'Enter a local port from 1024 to 65535.'; bad = lpI; }
    else if (lp < 1024) { msg = 'Ports below 1024 need admin rights on this computer. Choose 1024 to 65535.'; bad = lpI; }
    else if (list.some(p => p.lp === lp)) { msg = `Port ${lp} is already forwarded above.`; bad = lpI; }
    else if (!/^[A-Za-z0-9.-]+:\d{1,5}$/.test(to) || +to.split(':')[1] > 65535 || +to.split(':')[1] < 1) { msg = 'Write the destination as host:port, for example localhost:8080.'; bad = toI; }
    f.querySelectorAll('.inp').forEach(i => i.classList.toggle('bad', i === bad));
    err.innerHTML = msg ? `${icon('alert')}${msg}` : '';
    if (bad) { bad.focus(); return; }
    list.push({ lp, to, label: label || 'Port forward', on: true });
    fillPorts(id); updateActions();
    RC().toast(isLive(sess(id)) ? `Forwarding 127.0.0.1:${lp} → ${to} through ${id}` : `Saved. Port ${lp} starts when ${id} is connected`);
  }

  /* ---------- start, and every re-render ---------- */
  function init() {
    const root = document.querySelector('.work.ws');
    if (!root) return false;
    const E = S.el;
    E.root = root;
    E.strip = root.querySelector('.strip');
    E.area = root.querySelector('.ws-area');
    E.conn = root.querySelector('.ws-conn');
    E.acts = root.querySelector('.ws-acts');
    E.menu = root.querySelector('.ws-menu');
    E.find = root.querySelector('.ws-find');
    E.terms = root.querySelector('.ws-terms');
    E.split = root.querySelector('.ws-split');
    E.dock = root.querySelector('.dock');
    E.panes = {};
    root.querySelectorAll('.dk-pane').forEach(p => { E.panes[p.dataset.pane] = p; });
    // what the session already shows: the paused session says why it stopped
    S.sess.forEach(x => {
      if (x.st === 'paused') S.blocks[`${x.id}|main`] = [{ end: true, lines: [T('t-y', `${RC().vpnById(srv(x.id).vpn).name} signed you out at 18:05 (12-hour session limit) · SSH disconnected`)] }];
      setStatic(x.id);
    });
    S.narrow = E.area.clientWidth < NARROW;
    wire();
    layout();
    syncHash();
    S.ready = true;
    return true;
  }
  function onRender() {
    if (!S.ready && !init()) return;
    S.el.root.querySelectorAll('.tp.main .term[data-render="terminal"]').forEach(t => { S.base[`${t.dataset.host}|main`] = t.innerHTML; });
    decorateTabs();
    renderConn();
    S.sess.forEach(x => paint(x.id));
    fillTele(S.active);
    updateActions();
  }
  document.addEventListener('rc:render', onRender);
  document.addEventListener('rc:ready', () => {
    if (!S.ready) return;
    fillNotes(S.active);
    document.dispatchEvent(new CustomEvent('rc:ws-ready'));
  });

  /* ---------- for pages ---------- */
  window.RC_WS = {
    get active() { return S.active; },
    sessions: () => S.sess.map(x => ({ ...x })),
    state: id => (sess(id) || {}).st,
    switchTo, open: openSession, close: closeSession, setState,
    dock: { setPos, setTab, setOpen, get: () => ({ ...S.D, shown: effPos() }) },
    hosts: HOSTS,
  };
})();
