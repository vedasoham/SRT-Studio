/* Remote Connect — fused template v2: the Servers page.
   The side list picks one server; the page then shows that server only: who and where it is, its actions
   (Connect, Files, Edit, More), and tabs. Overview holds what matters most:
   - Usage: time connected per day, week, month or year, with earlier periods (prev / next),
   - Sessions: when you logged in, when you disconnected (and why, if it was not you), how long, what for, the route,
   - Notes: this server's own rich-text notes (notes.js; saved on this computer, every change kept as a version),
   - System facts and live load (smaller).
   Route, Login, Port forwards and Snippets each live in their own tab, once.
   Usage data is made up but repeatable: a seeded generator per server and day (no Math.random), plus fixed sessions
   this week so the story matches the other pages: aws-prod and lab-gpu-01 are connected now, hpc-cluster lost its
   Campus Cisco sign-in at 13:20, and the resnet50_v2.pt upload to aws-prod resumed today after yesterday's VPN drop.
   Page states (#hash) are the usage period: '' week, #day, #month, #year. They switch live (RC_HASH_LIVE). */
(() => {
  const RC = window.RC;
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const esc = t => String(t).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  const icon = (n, c) => RC.icon(n, c);

  /* ---------- dates: whole days since 1970 (UTC), so nothing moves with the time zone ---------- */
  const DAY = 864e5;
  const dn = (y, m, d) => Math.round(Date.UTC(y, m - 1, d) / DAY);
  const parts = n => { const t = new Date(n * DAY); return { y: t.getUTCFullYear(), m: t.getUTCMonth() + 1, d: t.getUTCDate(), w: (t.getUTCDay() + 6) % 7 }; };
  const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  const MONTH = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
  const WD = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
  const TODAY = dn(2026, 12, 17);          // Thursday
  const NOW = 18 * 60 + 42;                // 18:42
  const T = (h, m = 0) => h * 60 + m;
  const p2 = v => String(v).padStart(2, '0');
  const clock = m => `${p2(Math.floor(m / 60))}:${p2(m % 60)}`;
  const dur = m => {
    m = Math.max(0, Math.round(m));
    if (m < 60) return `${m} min`;
    const h = Math.floor(m / 60), r = m % 60;
    return h >= 100 || !r ? `${h} h` : `${h} h ${p2(r)} min`;
  };
  const durH = m => (m >= 20 * 60 ? `${Math.round(m / 60)} h` : dur(m));     // chart labels: whole hours once it is long
  const yr = q => (q.y === 2026 ? '' : `, ${q.y}`);
  const dayShort = n => (n === TODAY ? 'Today' : n === TODAY - 1 ? 'Yesterday' : (q => `${MON[q.m - 1]} ${q.d}${yr(q)}`)(parts(n)));
  const dayLong = n => (q => `${WD[q.w]}, ${MON[q.m - 1]} ${q.d}${yr(q)}`)(parts(n));
  const dayFull = n => (q => `${MON[q.m - 1]} ${q.d}, ${q.y}`)(parts(n));

  /* ---------- a small seeded random generator: the same numbers on every load ---------- */
  const hash = s => { let h = 2166136261; for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 16777619); } return h >>> 0; };
  const rng = seed => () => {
    seed = (seed + 0x6D2B79F5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };

  /* ---------- per-server sample data ---------- */
  // added: first day; last: last session (servers not used since); wd / we: chance of a session on a weekday / weekend day;
  // max: sessions a day; first: first login window; dur: session length; gap: pause between sessions (minutes);
  // files: chance a session is file work; xfer: chance it moves files
  const PROFILE = {
    'lab-gpu-01': { added: dn(2023, 3, 6), wd: .93, we: .45, max: 3, first: [T(8, 10), T(10, 30)], dur: [40, 300], gap: [30, 150], files: .12, xfer: .35 },
    'lab-gpu-02': { added: dn(2023, 6, 19), wd: .72, we: .2, max: 2, first: [T(8, 40), T(11)], dur: [25, 220], gap: [40, 200], files: .15, xfer: .3 },
    'lab-nas-01': { added: dn(2023, 3, 6), last: dn(2026, 12, 12), wd: .34, we: .05, max: 1, first: [T(9), T(17)], dur: [8, 45], gap: [60, 240], files: .85, xfer: .7 },
    'aws-prod': { added: dn(2025, 3, 10), wd: .88, we: .18, max: 3, first: [T(8, 45), T(10, 40)], dur: [20, 150], gap: [45, 260], files: .15, xfer: .25 },
    'staging-api': { added: dn(2025, 3, 24), last: dn(2026, 12, 16), wd: .42, we: .04, max: 2, first: [T(9, 30), T(15)], dur: [12, 80], gap: [60, 240], files: .1, xfer: .2 },
    'hpc-cluster': { added: dn(2025, 11, 3), wd: .62, we: .16, max: 2, first: [T(9), T(12)], dur: [35, 210], gap: [60, 240], files: .1, xfer: .3 },
    'client-db': { added: dn(2025, 5, 7), last: dn(2026, 12, 14), wd: .2, we: 0, max: 1, first: [T(9, 30), T(16)], dur: [15, 85], gap: [60, 240], files: .05, xfer: .1 },
  };
  // fixed sessions that tell this week's story (e: null = still connected)
  const S = (s, e, use, more = {}) => Object.assign({ s, e, use }, more);
  // days with no sessions, so this page agrees with the History tab on Sessions
  const none = (m, d1, d2) => Object.fromEntries(Array.from({ length: d2 - d1 + 1 }, (_, k) => [dn(2026, m, d1 + k), []]));
  const PINS = {
    'aws-prod': {
      [dn(2026, 12, 12)]: [S(T(10, 0), T(10, 6), ['terminal'], { end: 'vpn' })],
      [dn(2026, 12, 13)]: [],
      [dn(2026, 12, 14)]: [S(T(9, 5), T(11, 48), ['terminal', 'files', 'transfers'], { x: '1 upload · 1.4 GB · 1 download · 18 MB', xl: 'Deployed v1.9 · model_v3.onnx resumed by itself after a VPN drop · api.log' })],
      [dn(2026, 12, 15)]: [],
      [dn(2026, 12, 16)]: [S(T(16, 5), T(17, 7), ['terminal', 'files', 'transfers'], { x: '1 upload · 1.8 KB', xl: 'config.json · new batch size' })],
      [dn(2026, 12, 17)]: [S(T(9, 40), T(10, 15), ['terminal', 'transfers'], { x: '1 download · 412 KB', xl: 'metrics.json' }),
        S(T(18, 12), null, ['terminal', 'transfers'], { x: '1 upload', xl: 'resnet50_v2.pt · running · 37% · 18.6 MB/s' })],
    },
    'lab-gpu-01': {
      [dn(2026, 12, 14)]: [S(T(17, 50), T(18, 40), ['terminal', 'transfers'], { x: '1 download · 640 MB', xl: 'logs/ · 1,204 files as one tar stream' })],
      [dn(2026, 12, 15)]: [],
      [dn(2026, 12, 16)]: [S(T(8, 55), T(13, 10), ['terminal']), S(T(14, 30), T(19, 45), ['terminal'])],
      [dn(2026, 12, 17)]: [S(T(8, 40), T(12, 55), ['terminal']),
        S(T(14, 5), null, ['terminal', 'transfers'], { x: '1 download · 96 MB', xl: 'logs.tar.gz · 96 MB · done in 4 s' })],
    },
    'lab-gpu-02': {
      [dn(2026, 12, 16)]: [S(T(18, 20), T(18, 48), ['files', 'transfers'], { x: '1 upload · 330 MB', xl: 'vit_base.pt' })],
      [dn(2026, 12, 17)]: [S(T(10, 30), T(11, 5), ['terminal']), S(T(17, 20), T(17, 45), ['terminal', 'transfers'], { x: '1 upload · 9.6 KB', xl: 'train.py' })],
    },
    'hpc-cluster': {
      [dn(2026, 12, 9)]: [S(T(15, 0), T(15, 25), ['terminal'])],
      ...none(12, 10, 14),
      [dn(2026, 12, 15)]: [S(T(13, 10), T(13, 40), ['terminal', 'files', 'transfers'], { x: '1 upload · 2 KB', xl: 'sweep.yaml · submitted sweep1 and sweep2' })],
      [dn(2026, 12, 16)]: [S(T(9, 41), T(12, 30), ['terminal', 'transfers'], { x: '1 download · 1.2 GB', xl: 'results_dec15/ · 38 files' })],
      [dn(2026, 12, 17)]: [S(T(6, 5), T(18, 5), ['terminal', 'transfers'], { end: 'sso', x: '1 upload · 3.1 MB', xl: 'sweep_configs/ · 214 files' })],
    },
    'staging-api': {
      [dn(2026, 12, 15)]: [S(T(14, 40), T(15, 22), ['terminal'])],
      [dn(2026, 12, 16)]: [S(T(22, 30), T(22, 47), ['files', 'transfers'], { x: '1 download · paused at 61%', xl: 'db_dump_dec16.sql.gz · paused when Corp OpenVPN dropped', end: 'vpn' })],
    },
    'lab-nas-01': { [dn(2026, 12, 12)]: [S(T(11), T(11, 18), ['files', 'transfers'], { x: '3 uploads · 1.2 GB' })] },
    'client-db': {
      [dn(2026, 12, 3)]: [S(T(11, 5), T(11, 30), ['terminal'])],
      ...none(12, 4, 13),
      [dn(2026, 12, 14)]: [S(T(15, 10), T(15, 52), ['terminal'])],
    },
  };
  const FACTS = {
    'lab-gpu-01': { os: 'Ubuntu 22.04.5 LTS', kernel: '6.5.0-41-generic', cpu: '32 cores · Threadripper PRO 5975WX', mem: '256 GB', gpu: '2× RTX A6000 · 48 GB each',
      disks: '/home 3.8 TB · / 200 GB', sw: 'CUDA 12.4 · driver 550 · Python 3.11', key: 'ED25519 · SHA256:9fTz…Kq4M', since: dn(2023, 3, 6) },
    'lab-gpu-02': { os: 'Ubuntu 22.04.5 LTS', kernel: '6.5.0-41-generic', cpu: '32 cores · Threadripper PRO 5975WX', mem: '256 GB', gpu: '2× RTX A6000 · 48 GB each',
      disks: '/home 3.8 TB · / 200 GB', sw: 'CUDA 12.4 · driver 550 · Python 3.11', key: 'ED25519 · SHA256:Lm2x…Pq6V', since: dn(2023, 6, 19) },
    'lab-nas-01': { os: 'TrueNAS SCALE 24.04', kernel: '6.6.20-production', cpu: '8 cores · Xeon E-2378', mem: '64 GB ECC', disks: '/mnt/tank 48 TB · RAID-Z2',
      sw: 'ZFS 2.2 · NFS · SMB', key: 'ED25519 · SHA256:Vb3k…P0w', since: dn(2025, 6, 2), why: 'on Dec 15 the server showed a new key, SHA256:Rr8T…m2A; check it in Keys & passwords' },
    'aws-prod': { os: 'Ubuntu 22.04.4 LTS', kernel: '5.15.0-112-generic', cpu: '16 vCPU · AMD EPYC 7R13', mem: '64 GB', disks: '/ 100 GB · /data 500 GB NVMe',
      sw: 'Python 3.11 · Docker 26.1', key: 'ED25519 · SHA256:Qm4b…eRtU', since: dn(2026, 9, 12), why: 'the server was rebuilt that day' },
    'staging-api': { os: 'Ubuntu 22.04.4 LTS', kernel: '5.15.0-112-generic', cpu: '8 vCPU · AMD EPYC 7R13', mem: '32 GB', disks: '/ 100 GB',
      sw: 'Python 3.11 · Docker 26.1', key: 'ED25519 · SHA256:7hWc…QiV9a', since: dn(2025, 3, 24) },
    'hpc-cluster': { os: 'Rocky Linux 9.4', kernel: '5.14.0-427.el9', cpu: '64 cores · login node', mem: '512 GB', disks: '/scratch 100 TB · /home/me 50 GB',
      sw: 'Slurm 23.11 · Lmod 8.7', key: 'ED25519 · SHA256:Hc7p…Xi0Qe', since: dn(2025, 11, 3) },
    'client-db': { os: 'Ubuntu 22.04.4 LTS', kernel: '5.15.0-105-generic', cpu: '8 vCPU', mem: '32 GB', disks: '/ 100 GB · /var/lib/postgresql 1 TB',
      sw: 'PostgreSQL 16', key: 'ED25519 · SHA256:Cd5s…E8o8q', since: dn(2025, 5, 7) },
  };
  const LOGIN = {
    'lab-gpu-01': { ssh: 'Key · id_ed25519', pw: false },
    'lab-gpu-02': { ssh: 'Key · id_ed25519', pw: false },
    'lab-nas-01': { ssh: 'Key · id_rsa_legacy (RSA 4096), passphrase in the vault', pw: true },
    'aws-prod': { ssh: 'Key · id_ed25519', vpn: 'Certificate and password', pw: true },
    'staging-api': { ssh: 'Key · id_ed25519', vpn: 'Certificate and password', pw: true },
    'hpc-cluster': { ssh: 'Key · id_ed25519, then a Duo push', vpn: 'Nothing. You sign in with SAML and Duo each time.', pw: false },
    'client-db': { ssh: 'Password, saved in the vault', vpn: 'Password. The FortiToken code is asked each time.', pw: true },
  };
  const VPN_FILE = { 'corp-ovpn': 'corp.ovpn' };
  // port forwards: [local port, target as the server sees it, what it is, on]
  const FWD = {
    'lab-gpu-01': [[6006, 'localhost:6006', 'TensorBoard', true], [8888, 'localhost:8888', 'Jupyter Lab', false]],
    'lab-gpu-02': [[6007, 'localhost:6006', 'TensorBoard for the ViT run', false]],
    'lab-nas-01': [],
    'aws-prod': [[8000, 'localhost:8000', 'API docs · open in the browser', true], [9090, 'localhost:9090', 'Prometheus', false],
      [5432, '10.0.30.4:5432', 'Database, reached through aws-prod', false]],
    'staging-api': [[8001, 'localhost:8000', 'Staging API docs', false]],
    'hpc-cluster': [[8889, 'gpu-a100-07:8888', 'Jupyter on a compute node', false]],
    'client-db': [[5433, 'localhost:5432', 'PostgreSQL, read-only', false]],
  };
  const SNIP = {
    'lab-gpu-01': [['GPU status', 'nvidia-smi'], ['Training log', 'tail -f ~/runs/logs/train.log'], ['Disk space', 'df -h /home']],
    'lab-gpu-02': [['GPU status', 'nvidia-smi'], ['ViT log', 'tail -f ~/runs/vit/train.log']],
    'lab-nas-01': [['Pool health', 'zpool status tank'], ['Last backups', 'ls -lt /backup/lab | head']],
    'aws-prod': [['Restart API', 'sudo systemctl restart api'], ['Follow access log', 'tail -f /var/log/api/access.log'], ['Disk space on /data', 'df -h /data']],
    'staging-api': [['Deploy from main', './deploy.sh staging'], ['API status', 'systemctl status api --no-pager']],
    'hpc-cluster': [['My jobs', 'squeue -u me'], ['Cancel sweep2', 'scancel 481517'], ['Scratch quota', 'lfs quota -u me /scratch']],
    'client-db': [['Replication lag', 'psql -c "select now() - pg_last_xact_replay_timestamp();"'], ['Open connections', 'psql -c "select count(*) from pg_stat_activity;"']],
  };
  const USE = { terminal: ['terminal', 'Terminal'], files: ['folder', 'Files'], transfers: ['swap', 'Transfers'] };
  const PING = { lab: [1, 2], ovpn: [24, 35], cisco: [36, 50], forti: [17, 27] };
  const vpnOf = id => { const s = RC.srv(id); return s.vpn ? RC.vpnById(s.vpn) : null; };
  const endText = (x, vpn) => ({ you: 'Closed by you', app: 'App closed', vpn: `${vpn ? vpn.name : 'VPN'} dropped`,
    sso: `${vpn ? vpn.name : 'VPN'} sign-in expired`, net: 'Network lost', srv: 'Server restarted' })[x.end];
  const endShort = x => ({ app: 'App closed', vpn: 'VPN dropped', sso: 'Sign-in expired', net: 'Network lost', srv: 'Server restarted' })[x.end] || '';

  /* ---------- sessions: generated per server and day, cached ---------- */
  const size = mb => (mb >= 1000 ? `${(mb / 1000).toFixed(1)} GB` : `${mb} MB`);
  const cache = new Map();
  function sessionsOn(id, n) {
    const key = `${id}|${n}`;
    if (!cache.has(key)) cache.set(key, makeDay(id, n).map((x, k) => Object.assign({ id, day: n, k }, x)));
    return cache.get(key);
  }
  function makeDay(id, n) {
    const P = PROFILE[id], type = RC.typeOf(RC.srv(id));
    if (!P || n < P.added || n > TODAY || (P.last && n > P.last)) return [];
    const r = rng(hash(`${id}|${n}`));
    const ping = () => Math.round(PING[type][0] + r() * (PING[type][1] - PING[type][0]));
    const pin = PINS[id] && PINS[id][n];
    if (pin) return pin.map(x => Object.assign({ end: 'you', x: '', ping: ping() }, x));
    if (n === TODAY) return [];
    const q = parts(n);
    let chance = q.w < 5 ? P.wd : P.we;
    chance *= .72 + .56 * rng(hash(`${id}|${q.y}-${q.m}`))();            // busier and quieter months
    if (q.m === 8) chance *= .5;                                          // summer holidays
    if ((q.m === 12 && q.d >= 23) || (q.m === 1 && q.d <= 2)) chance *= .2;   // year-end break
    if (r() >= chance) return [];
    const out = [];
    const k = 1 + Math.floor(r() * P.max);
    let t = P.first[0] + r() * (P.first[1] - P.first[0]);
    for (let i = 0; i < k; i++) {
      const s = Math.round(t);
      const e = s + Math.round(P.dur[0] + Math.pow(r(), 1.4) * (P.dur[1] - P.dur[0]));
      if (e > T(23, 45)) break;
      const use = [r() < P.files ? 'files' : 'terminal'];
      let x = '';
      if (r() < P.xfer) {
        use.push('transfers');
        const up = r() < .55, c = 1 + Math.floor(r() * 4), mb = Math.round(3 + Math.pow(r(), 2.2) * 1400);
        x = `${c} ${up ? 'upload' : 'download'}${c > 1 ? 's' : ''} · ${size(mb)}`;
      }
      const v = r();
      const end = v < .8 ? 'you' : v < .9 ? 'app' : type === 'lab' ? (v < .97 ? 'net' : 'srv')
        : type === 'cisco' && v < .95 ? 'sso' : v < .96 ? 'vpn' : v < .98 ? 'net' : 'srv';
      out.push({ s, e, use, x, end, ping: ping() });
      t = e + P.gap[0] + r() * (P.gap[1] - P.gap[0]);
    }
    return out;
  }
  const len = x => (x.e ?? NOW) - x.s;
  const total = list => list.reduce((t, x) => t + len(x), 0);
  const first = id => PROFILE[id].added;
  function sessionsIn(id, a, b) {
    const out = [];
    for (let n = Math.max(a, first(id)); n <= Math.min(b, TODAY); n++) out.push(...sessionsOn(id, n));
    return out;
  }
  const liveNow = id => sessionsOn(id, TODAY).find(x => x.e == null);
  // the latest session before day n (for "the last one was on …")
  function lastBefore(id, n) {
    for (let d = Math.min(n - 1, TODAY); d >= first(id); d--) { const ss = sessionsOn(id, d); if (ss.length) return ss[ss.length - 1]; }
    return null;
  }

  /* ---------- periods ---------- */
  const view = { id: 'aws-prod', p: 'week', ref: TODAY, table: false, all: false, tab: 'overview' };
  const NOUN = { day: 'day', week: 'week', month: 'month', year: 'year' };
  const THIS = { day: 'Today', week: 'This week', month: 'This month', year: 'This year' };
  const PREV = { day: 'Day before', week: 'Week before', month: 'Month before', year: 'Year before' };
  const HASH = { week: '', day: 'day', month: 'month', year: 'year' };
  function span(p, ref) {
    const q = parts(ref);
    if (p === 'day') return [ref, ref];
    if (p === 'week') return [ref - q.w, ref - q.w + 6];
    if (p === 'month') return [dn(q.y, q.m, 1), dn(q.y, q.m + 1, 1) - 1];
    return [dn(q.y, 1, 1), dn(q.y, 12, 31)];
  }
  const isCur = (p, ref) => { const [a, b] = span(p, ref); return TODAY >= a && TODAY <= b; };
  // the reference day of the period k steps away (today, when that period holds today)
  function step(p, ref, k) {
    const q = parts(ref);
    const n = p === 'day' ? ref + k : p === 'week' ? ref + 7 * k : p === 'month' ? dn(q.y, q.m + k, 1) : dn(q.y + k, 1, 1);
    return isCur(p, n) ? TODAY : n;
  }
  function clampRef(p, ref, id = view.id) {
    if (ref >= TODAY || isCur(p, ref)) return TODAY;
    if (span(p, ref)[1] < first(id)) return isCur(p, first(id)) ? TODAY : first(id);
    return ref;
  }
  const canPrev = () => span(view.p, step(view.p, view.ref, -1))[1] >= first(view.id);
  const canNext = () => span(view.p, view.ref)[1] < TODAY;
  function periodLabel(p, ref) {
    const [a, b] = span(p, ref), A = parts(a), B = parts(b);
    if (p === 'day') return `${WD[A.w]}, ${MON[A.m - 1]} ${A.d}, ${A.y}`;
    if (p === 'week') {
      if (A.y !== B.y) return `${MON[A.m - 1]} ${A.d}, ${A.y} – ${MON[B.m - 1]} ${B.d}, ${B.y}`;
      if (A.m !== B.m) return `${MON[A.m - 1]} ${A.d} – ${MON[B.m - 1]} ${B.d}, ${A.y}`;
      return `${MON[A.m - 1]} ${A.d} – ${B.d}, ${A.y}`;
    }
    return p === 'month' ? `${MONTH[A.m - 1]} ${A.y}` : String(A.y);
  }

  // everything the usage card and the sessions log show for the chosen server and period
  function buildModel() {
    const { id, p, ref } = view;
    const [a, b] = span(p, ref);
    const added = first(id);
    const list = sessionsIn(id, a, b);
    const buckets = [];
    if (p === 'week' || p === 'month') {
      for (let n = a; n <= b; n++) {
        const ss = sessionsOn(id, n);
        buckets.push({ key: n, day: n, q: parts(n), ss, n: ss.length, v: n > TODAY || n < added ? null : total(ss),
          fut: n > TODAY, pre: n < added, today: n === TODAY });
      }
    } else if (p === 'year') {
      const y = parts(a).y;
      for (let m = 1; m <= 12; m++) {
        const ma = dn(y, m, 1), mb = dn(y, m + 1, 1) - 1;
        const ss = sessionsIn(id, ma, mb);
        buckets.push({ key: `${y}-${m}`, y, m, a: ma, b: mb, ss, n: ss.length, v: ma > TODAY || mb < added ? null : total(ss),
          fut: ma > TODAY, pre: mb < added, today: TODAY >= ma && TODAY <= mb, days: new Set(ss.map(x => x.day)).size });
      }
    }
    const counted = buckets.filter(x => x.v != null);
    const longest = list.reduce((m, x) => (!m || len(x) > len(m) ? x : m), null);
    const ended = list.filter(x => x.e != null);
    const pr = step(p, ref, -1), [pa, pb] = span(p, pr);
    return { id, p, ref, a, b, added, list, buckets, longest, total: total(list),
      avg: counted.length ? counted.reduce((t, x) => t + x.v, 0) / counted.length : 0,
      last: list[list.length - 1] || null, lastEnd: ended[ended.length - 1] || null,
      prevTotal: pb >= added ? total(sessionsIn(id, pa, pb)) : null, cur: isCur(p, ref) };
  }

  /* ---------- chart helpers ---------- */
  let ctx2d;
  const tw = (t, px = 11, wt = 400) => {
    ctx2d = ctx2d || document.createElement('canvas').getContext('2d');
    ctx2d.font = `${wt} ${px}px ${getComputedStyle(document.body).fontFamily}`;
    return ctx2d.measureText(t).width;
  };
  const STEPS = [.5, 1, 2, 3, 4, 5, 6, 8, 10, 12, 15, 20, 25, 30, 40, 50, 60, 80, 100, 120, 150, 200, 250, 300, 400, 500];
  const niceScale = hMax => {
    const st = STEPS.find(s => hMax / s <= 4) || 1000;
    const top = Math.max(st, Math.ceil(hMax / st - 1e-9) * st);
    const ticks = [];
    for (let k = 0; k * st <= top + 1e-9; k++) ticks.push(+(k * st).toFixed(2));
    return { top, ticks };
  };
  const tickText = h => (h === 0 ? '0' : h < 1 ? `${Math.round(h * 60)} min` : `${h} h`);
  const f1 = v => Math.round(v * 10) / 10;
  const barPath = (x, y, w, y0) => {
    const r = Math.min(4, w / 2, y0 - y);
    return `M${f1(x)} ${f1(y0)}V${f1(y + r)}A${f1(r)} ${f1(r)} 0 0 1 ${f1(x + r)} ${f1(y)}H${f1(x + w - r)}A${f1(r)} ${f1(r)} 0 0 1 ${f1(x + w)} ${f1(y + r)}V${f1(y0)}Z`;
  };
  const usesText = x => x.use.map(u => USE[u][1]).join(' + ').replace(' + Transfers', ' + transfers').replace(' + Files', ' + files');
  const mkey = n => (q => `${q.y}-${q.m}`)(parts(n));

  let M = null;           // the model on screen
  let marks = [];         // what each hit target stands for: { kind, b (bucket) or x (session), top, cx }

  function svgOpen(W, H, label) {
    return `<svg width="${W}" height="${H}" viewBox="0 0 ${W} ${H}" role="group" aria-label="${esc(label)}">`;
  }

  // week, month, year: one bar per day or month, hours on one axis
  function drawBars(host) {
    const W = host.clientWidth, H = host.clientHeight;
    const B = M.buckets, n = B.length;
    const sc = niceScale(Math.max(1, ...B.map(b => (b.v || 0) / 60), M.avg / 60));
    const tl = sc.ticks.map(tickText);
    const padL = Math.ceil(Math.max(...tl.map(t => tw(t)))) + 10, padR = 4, padT = 28, padB = 24;
    const pw = W - padL - padR, ph = H - padT - padB, y0 = padT + ph;
    const Y = m => y0 - m / (sc.top * 60) * ph;
    const slot = pw / n, bw = Math.max(3, Math.min(24, slot * (n > 20 ? .62 : .5)));
    const unit = M.p === 'year' ? 'month' : 'day';
    let back = '', grid = '', bars = '', labels = '', hits = '', over = '';
    marks = [];
    // the part of the period before the server was added
    const pre = B.filter(b => b.pre).length;
    if (pre) {
      const w = slot * pre;
      back += `<rect class="prez" x="${f1(padL)}" y="${padT}" width="${f1(w)}" height="${f1(ph)}" rx="6"/>`;
      const q = parts(M.added);
      const t = [`Added ${dayShort(M.added)}`, `Added ${MON[q.m - 1]} ${q.d}`, 'Not added yet'].find(x => tw(x, 11, 600) + 12 < w);
      if (t) over += `<text class="ax" x="${f1(padL + w / 2)}" y="${f1(padT + ph / 2)}" text-anchor="middle" font-weight="600">${t}</text>`;
    }
    sc.ticks.forEach((t, k) => {
      const y = Math.round(Y(t * 60)) + .5;
      grid += `<line class="gl" x1="${padL}" x2="${W - padR}" y1="${y}" y2="${y}"/><text class="ax" x="${padL - 8}" y="${y + 4}" text-anchor="end">${tl[k]}</text>`;
    });
    const lab = xLabels(slot);
    let peak = -1;
    B.forEach((b, i) => {
      const cx = padL + slot * (i + .5);
      const top = b.v > 0 ? Y(b.v) : y0;
      if (b.v > 0) bars += `<path class="bar" data-i="${i}" d="${barPath(cx - bw / 2, top, bw, y0)}"/>`;
      if (b.v > 0 && (peak < 0 || b.v > B[peak].v)) peak = i;
      if (lab[i]) labels += `<text class="ax ${lab[i].c}" x="${f1(cx)}" y="${H - 7}" text-anchor="middle">${lab[i].t}</text>`;
      if (!b.fut && !b.pre) {
        marks[i] = { b, top, cx };
        hits += `<rect class="hit" data-i="${i}" x="${f1(padL + slot * i)}" y="${padT - 8}" width="${f1(slot)}" height="${f1(ph + 8 + padB)}" tabindex="0" role="button" aria-label="${esc(ariaBucket(b))}"/>`;
      }
    });
    // average: a dashed reference line, named by a small key in the top corner (never on top of the bars)
    let avgSvg = '', peakSvg = '';
    const pk = peak >= 0 ? { t: durH(B[peak].v), x: padL + slot * (peak + .5), y: Y(B[peak].v) - 7 } : null;
    if (pk) pk.w = tw(pk.t, 10.5, 700);
    if (M.avg > 0 && counted(B) > 1) {
      const y = Y(M.avg), t = `average ${durH(M.avg)} a ${unit}`, w = tw(t, 10.5, 600) + 24;
      let x0 = W - padR - w;                                    // key on the right…
      if (pk && pk.y - 11 < 18 && pk.x + pk.w / 2 > x0 - 4) x0 = padL + 2;   // …or on the left when the tallest bar's label is there
      avgSvg = `<line class="avg" x1="${padL}" x2="${W - padR}" y1="${f1(y)}" y2="${f1(y)}"/>` +
        `<line class="avgk" x1="${f1(x0)}" x2="${f1(x0 + 18)}" y1="9.5" y2="9.5"/><text class="avgl" x="${f1(x0 + 24)}" y="13">${t}</text>`;
    }
    if (pk) peakSvg = `<text class="peak halo" x="${f1(Math.min(Math.max(pk.x, padL + pk.w / 2), W - padR - pk.w / 2))}" y="${f1(pk.y)}" text-anchor="middle">${pk.t}</text>`;
    if (!M.list.length && M.b >= M.added) {          // nothing in this period: say so, and when the last session was
      const before = lastBefore(M.id, M.a);
      const cy = padT + ph / 2;
      over += `<text class="empty b halo" x="${f1(padL + pw / 2)}" y="${f1(cy - 4)}" text-anchor="middle">No sessions in this ${NOUN[M.p]}</text>` +
        `<text class="empty halo" x="${f1(padL + pw / 2)}" y="${f1(cy + 15)}" text-anchor="middle">${before ? `The last one was on ${dayLong(before.day)}, ${clock(before.s)}.` : `${esc(M.id)} has no sessions yet.`}</text>`;
    }
    const label = `Time connected to ${M.id} per ${unit}, ${periodLabel(M.p, M.ref)}. Total ${dur(M.total)} in ${M.list.length} sessions.`;
    host.innerHTML = `${svgOpen(W, H, label)}${back}${grid}${bars}${avgSvg}${peakSvg}${labels}${over}${hits}</svg><div class="u-tip" hidden></div>`;
  }
  const counted = B => B.filter(b => b.v != null).length;
  function xLabels(slot) {
    const B = M.buckets;
    const cls = b => (b.today ? 'today' : b.fut ? 'fut' : b.pre ? 'pre' : '');
    if (M.p === 'week') return B.map(b => ({ t: b.today ? 'Today' : slot >= 50 ? `${WD[b.q.w]} ${b.q.d}` : WD[b.q.w], c: cls(b) }));
    if (M.p === 'year') return B.map(b => ({ t: slot >= 26 ? MON[b.m - 1] : MON[b.m - 1][0], c: cls(b) }));
    const ti = B.findIndex(b => b.today), every = slot * 5 >= 30 ? 5 : 10;
    return B.map((b, i) => {
      if (i === ti) return { t: String(b.q.d), c: 'today' };
      if (ti >= 0 && Math.abs(i - ti) <= 2) return null;
      return b.q.d === 1 || b.q.d % every === 0 ? { t: String(b.q.d), c: cls(b) } : null;
    });
  }
  function ariaBucket(b) {
    const name = M.p === 'year' ? `${MONTH[b.m - 1]} ${b.y}` : dayLong(b.day);
    return `${name}: ${dur(b.v)} in ${b.n} session${b.n === 1 ? '' : 's'}. Press Enter to open this ${M.p === 'year' ? 'month' : 'day'}.`;
  }

  // a single day: every session as a bar from login to disconnect on a 24-hour line
  function drawDay(host) {
    const W = host.clientWidth, H = host.clientHeight;
    const day = M.a, isToday = day === TODAY, ss = sessionsOn(M.id, day);
    const padL = 14, padR = 14, padT = isToday ? 26 : 14, padB = 24;
    const pw = W - padL - padR, ph = H - padT - padB, y0 = padT + ph;
    const X = m => padL + m / 1440 * pw;
    let back = '', grid = '', bars = '', labels = '', hits = '', over = '';
    marks = [];
    if (isToday) back += `<rect class="later" x="${f1(X(NOW))}" y="${padT}" width="${f1(X(1440) - X(NOW))}" height="${f1(ph)}" rx="6"/>`;
    const every = pw < 470 ? 6 : 3;
    for (let h = 0; h <= 24; h += every) {
      const x = Math.round(X(h * 60)) + .5;
      grid += `<line class="gl" x1="${x}" x2="${x}" y1="${padT}" y2="${y0}"/>`;
      labels += `<text class="ax" x="${x}" y="${H - 7}" text-anchor="${h === 0 ? 'start' : h === 24 ? 'end' : 'middle'}">${p2(h)}:00</text>`;
    }
    if (!ss.length) {
      const cy = padT + ph / 2;
      const before = day < M.added ? null : lastBefore(M.id, day);
      const why = day < M.added ? `${M.id} was added on ${dayLong(M.added)}.`
        : before ? `The last one before was on ${dayLong(before.day)}, ${clock(before.s)}.` : `Nothing was connected to ${M.id} that day.`;
      over += `<text class="empty b halo" x="${f1(W / 2)}" y="${f1(cy - 4)}" text-anchor="middle">No sessions</text>` +
        `<text class="empty halo" x="${f1(W / 2)}" y="${f1(cy + 15)}" text-anchor="middle">${esc(why)}</text>`;
    }
    const n = ss.length;
    const laneH = Math.min(46, ph / Math.max(n, 3));
    const bh = Math.max(10, Math.min(22, laneH - 14));
    const top0 = padT + (ph - laneH * n) / 2;
    ss.forEach((x, i) => {
      const yc = top0 + laneH * (i + .5);
      const x1 = X(x.s), x2 = Math.max(X(x.e ?? NOW), x1 + 3);
      bars += `<rect class="seslane" data-i="${i}" x="${f1(x1)}" y="${f1(yc - bh / 2)}" width="${f1(x2 - x1)}" height="${f1(bh)}" rx="${f1(Math.min(4, bh / 2))}"/>`;
      if (x.e == null) bars += `<circle class="live" cx="${f1(x2)}" cy="${f1(yc)}" r="5"/>`;
      const t1 = `${clock(x.s)} → ${x.e == null ? 'now' : clock(x.e)}`, t2 = ` · ${dur(len(x))}`;
      const w = tw(t1 + t2, 11) + 2, gap = x.e == null ? 13 : 8;
      let lx = null, anchor = 'start';
      const nowX = isToday ? X(NOW) : Infinity;
      const right = x2 + gap + w <= W - padR && !(x2 < nowX - 2 && x2 + gap + w > nowX - 4);   // keep clear of the "now" line
      const left = x1 - 8 - w >= padL;
      if (right) lx = x2 + gap;
      else if (left) { lx = x1 - 8; anchor = 'end'; }
      else if (x2 + gap + w <= W - padR) lx = x2 + gap;
      if (lx != null) labels += `<text class="sl halo" x="${f1(lx)}" y="${f1(yc + 4)}" text-anchor="${anchor}">${t1}<tspan class="dim">${t2}</tspan></text>`;
      marks[i] = { x, top: yc - bh / 2, cx: (x1 + x2) / 2 };
      const hx = Math.min(x1 - 6, x2 - 24), hw = Math.max(x2 - x1 + 12, 30);
      hits += `<rect class="hit" data-i="${i}" x="${f1(Math.max(0, hx))}" y="${f1(yc - laneH / 2)}" width="${f1(hw)}" height="${f1(laneH)}" tabindex="0" role="button"` +
        ` aria-label="${esc(`${usesText(x)}, ${clock(x.s)} to ${x.e == null ? 'now, still connected' : clock(x.e)}, ${dur(len(x))}`)}"/>`;
    });
    if (isToday) {
      const x = Math.round(X(NOW)) + .5, t = `now ${clock(NOW)}`, w = tw(t, 10.5, 700);
      over += `<line class="nowl" x1="${x}" x2="${x}" y1="${padT - 4}" y2="${y0}"/>` +
        `<text class="nowt" x="${f1(Math.min(Math.max(x, padL + w / 2), W - padR - w / 2))}" y="${padT - 9}" text-anchor="middle">${t}</text>`;
    }
    const label = `Sessions on ${dayLong(day)} with ${M.id}, from login to disconnect. Total ${dur(M.total)}.`;
    host.innerHTML = `${svgOpen(W, H, label)}${back}${grid}${over}${bars}${labels}${hits}</svg><div class="u-tip" hidden></div>`;
  }

  // the same numbers as a table (week, month and year)
  function drawTable(host) {
    const head = M.p === 'year' ? 'Month' : 'Day';
    const rows = M.buckets.map(b => {
      const name = M.p === 'year' ? `${MONTH[b.m - 1]} ${b.y}` : dayLong(b.day);
      const v = b.fut ? '<span class="dim">later</span>' : b.pre ? '<span class="dim">not added yet</span>' : dur(b.v) + (b.today ? ' <span class="dim">so far</span>' : '');
      return `<tr${b.today ? ' class="now"' : ''}><td>${name}</td><td class="num">${v}</td><td class="num">${b.fut || b.pre ? '' : b.n}</td></tr>`;
    }).join('');
    host.innerHTML = `<div class="u-table"><table class="stbl"><thead><tr><th>${head}</th><th class="num">Time connected</th><th class="num">Sessions</th></tr></thead><tbody>${rows}</tbody></table></div>`;
    marks = [];
  }

  function drawChart() {
    const host = $('.u-plot');
    if (!M || !host || !host.clientWidth || !host.clientHeight) return;
    if (M.p === 'day') drawDay(host);
    else if (view.table) drawTable(host);
    else drawBars(host);
  }

  /* ---------- tooltip and the link between chart and sessions log ---------- */
  function tipHtml(i) {
    const m = marks[i];
    if (!m) return '';
    const vpn = vpnOf(M.id);
    if (m.x) {
      const x = m.x, live = x.e == null;
      return `<div class="v">${dur(len(x))}${live ? ' so far' : ''}</div><div class="t">${usesText(x)}</div>` +
        `<div class="s">${clock(x.s)} → ${live ? 'still connected' : clock(x.e)}</div>` +
        (x.x ? `<div class="s">${esc(x.xl || x.x)}</div>` : '') +
        `<div class="s">${live ? `${vpn ? vpn.name : 'Lab network'} · ${x.ping} ms` : esc(endText(x, vpn))}</div>`;
    }
    const b = m.b;
    const name = M.p === 'year' ? `${MONTH[b.m - 1]} ${b.y}` : dayLong(b.day) + (b.today ? ' · today' : '');
    let more = `${b.n} session${b.n === 1 ? '' : 's'}`;
    if (M.p === 'year') more += b.n ? ` on ${b.days} day${b.days === 1 ? '' : 's'}` : '';
    else if (b.n) more += ': ' + b.ss.slice(0, 3).map(x => `${clock(x.s)}–${x.e == null ? 'now' : clock(x.e)}`).join(', ') + (b.n > 3 ? ', …' : '');
    const live = b.ss.some(x => x.e == null);
    return `<div class="v">${M.p === 'year' ? durH(b.v) : dur(b.v)}${b.today ? ' so far' : ''}</div><div class="t">${name}</div><div class="s">${more}</div>` +
      (live ? '<div class="s ok-t">Still connected</div>' : '') +
      `<div class="k">Click to open this ${M.p === 'year' ? 'month' : 'day'}</div>`;
  }
  function mark(i, withTip) {
    const host = $('.u-plot');
    $$('.bar.hot, .seslane.hot', host).forEach(e => e.classList.remove('hot'));
    host.classList.toggle('hovering', i >= 0 && !!marks[i] && M.p !== 'day');
    const tip = $('.u-tip', host);
    $$('.sv-log tr.hot').forEach(r => r.classList.remove('hot'));
    if (i < 0 || !marks[i]) { if (tip) tip.hidden = true; return; }
    $$(`[data-i="${i}"]`, host).forEach(e => { if (!e.classList.contains('hit')) e.classList.add('hot'); });
    // the matching rows in the sessions log
    const m = marks[i];
    const sel = m.x ? `tr[data-day="${m.x.day}"][data-k="${m.x.k}"]` : M.p === 'year' ? `tr[data-m="${m.b.key}"]` : `tr[data-day="${m.b.day}"]`;
    $$(`.sv-log ${sel}`).forEach(r => r.classList.add('hot'));
    if (!withTip || !tip) { if (tip) tip.hidden = true; return; }
    tip.innerHTML = tipHtml(i);
    tip.hidden = false;
    const W = host.clientWidth, w = tip.offsetWidth, h = tip.offsetHeight;
    let top = m.top - h - 10;
    if (top < -6) top = Math.min(m.top + 26, host.clientHeight - h);
    tip.style.left = `${Math.max(0, Math.min(W - w, m.cx - w / 2))}px`;
    tip.style.top = `${top}px`;
  }
  function drill(i) {
    const m = marks[i];
    if (!m) return;
    if (m.x) {                                   // a session in the day view: point at its row in the log
      const r = $(`.sv-log tr[data-day="${m.x.day}"][data-k="${m.x.k}"]`);
      if (r) { r.scrollIntoView({ block: 'nearest', behavior: 'smooth' }); r.classList.add('hot'); }
      return;
    }
    if (M.p === 'year') setPeriod('month', m.b.a);
    else setPeriod('day', m.b.day);
    const hit = $('.u-plot .hit');
    if (hit && document.activeElement && document.activeElement.closest('.u-plot')) hit.focus();
  }

  /* ---------- the usage card ---------- */
  function renderSum() {
    const live = M.last && M.last.e == null;
    const when = (n, m) => `${dayShort(n)} ${clock(m)}`;
    $('.u-sum').innerHTML = `<div class="hero"><span class="l">Total time${M.cur ? ' so far' : ''}</span><b>${dur(M.total)}</b>
        <span class="vs">${M.prevTotal == null ? `Added ${dayShort(M.added)}` : `${PREV[M.p]}: ${dur(M.prevTotal)}`}</span></div>
      <dl>
        <div><dt>Sessions</dt><dd>${M.list.length}</dd></div>
        <div><dt>Average session</dt><dd>${M.list.length ? dur(M.total / M.list.length) : '—'}</dd></div>
        <div><dt>Longest session</dt><dd>${M.longest ? `${dur(len(M.longest))} <small>${M.p === 'day' ? clock(M.longest.s) : dayShort(M.longest.day)}</small>` : '—'}</dd></div>
        <div><dt>Last login</dt><dd>${M.last ? when(M.last.day, M.last.s) + (live ? ' <small class="ok-t">connected</small>' : '') : '—'}</dd></div>
        <div><dt>Last disconnect</dt><dd>${M.lastEnd ? when(M.lastEnd.day, M.lastEnd.e) : '—'}</dd></div>
      </dl>`;
  }
  function renderUsage() {
    M = buildModel();
    const { p, ref } = view;
    $$('.u-seg [data-p]').forEach(s => {
      const on = s.dataset.p === p;
      s.classList.toggle('on', on);
      s.setAttribute('aria-checked', on);
      s.tabIndex = on ? 0 : -1;
    });
    $('.u-label').textContent = periodLabel(p, ref);
    const cur = $('.u-cur'), jump = $('.u-jump');
    cur.textContent = THIS[p]; cur.hidden = !M.cur;
    jump.textContent = `Back to ${THIS[p].toLowerCase()}`; jump.hidden = M.cur;
    const prev = $('[data-nav="-1"]'), next = $('[data-nav="1"]');
    prev.disabled = !canPrev(); next.disabled = !canNext();
    prev.title = prev.disabled ? `Nothing earlier: ${view.id} was added on ${dayFull(first(view.id))}` : `Earlier ${NOUN[p]}`;
    next.title = next.disabled ? `This is the current ${NOUN[p]}` : `Later ${NOUN[p]}`;
    prev.setAttribute('aria-label', `Earlier ${NOUN[p]}`);
    next.setAttribute('aria-label', `Later ${NOUN[p]}`);
    const tb = $('.u-tbl');
    tb.hidden = p === 'day';
    tb.classList.toggle('on', view.table);
    tb.setAttribute('aria-pressed', String(view.table));
    tb.title = view.table ? 'Show as a chart' : 'Show as a table';
    renderSum();
    drawChart();
    renderLog();
  }
  function setPeriod(p, ref = view.ref, fromHash) {
    view.p = p;
    view.ref = clampRef(p, ref);
    view.all = false;
    if (!fromHash) syncHash();
    else syncPreviewBar();
    renderUsage();
  }
  function syncPreviewBar() {
    const h = HASH[view.p];
    $$('.pv .pvst a').forEach(a => a.classList.toggle('on', a.getAttribute('href') === `#${h}`));
  }
  function syncHash() {
    const h = HASH[view.p];
    history.replaceState(null, '', h ? `#${h}` : location.pathname + location.search);
    syncPreviewBar();
  }

  /* ---------- sessions log: the sessions of the chosen period, newest first ---------- */
  const LIMIT = 6, MAX = 120;
  function renderLog() {
    const id = M.id, vpn = vpnOf(id), type = RC.typeOf(RC.srv(id));
    const rows = M.list.slice().reverse();
    $('.lg-sub').textContent = `${periodLabel(M.p, M.ref)} · ${rows.length} session${rows.length === 1 ? '' : 's'}`;
    const route = `<span class="rdot" style="--c:var(--c-${type})"></span>${vpn ? RC.SHORT[type] : 'Direct'}`;
    const tr = x => {
      const live = x.e == null;
      const why = !live && x.end !== 'you' ? `<span class="lg-why ${x.end === 'app' ? 'dim' : 'warn-t'}" title="${esc(endText(x, vpn))}">${endShort(x)}</span>` : '';
      const uses = x.use.map(u => (u === 'transfers' && x.x
        ? `<span class="lg-use x" title="${esc(x.xl || x.x)}">${icon('swap')}${esc(x.x.split(' · ')[0])}</span>`
        : `<span class="lg-use">${icon(USE[u][0])}${USE[u][1]}</span>`)).join('');
      return `<tr class="${live ? 'now' : ''}" data-day="${x.day}" data-k="${x.k}" data-m="${mkey(x.day)}">
        <td class="lg-when"><span class="dim">${dayShort(x.day)}</span> <b>${clock(x.s)}</b></td>
        <td>${live ? '<span class="lg-st"><span class="dot on"></span>Still connected</span>' : `${clock(x.e)}${why}`}</td>
        <td class="num">${dur(len(x))}</td>
        <td>${uses}</td>
        <td class="rt-c">${route}<span class="dim"> · ${x.ping} ms</span></td></tr>`;
    };
    const shown = rows.slice(0, view.all ? MAX : LIMIT);
    const empty = `<tr class="none"><td colspan="5">${M.b < M.added ? `${esc(id)} was added on ${dayFull(M.added)}.`
      : `No sessions ${M.p === 'day' ? 'on this day' : `in this ${NOUN[M.p]}`}.`}</td></tr>`;
    let more = '';
    if (rows.length > LIMIT) {
      more = view.all
        ? `<button type="button" class="lt-more">${icon('chevup')}Show the latest ${LIMIT} only</button>`
        : `<button type="button" class="lt-more">${icon('chevdown')}Show all ${rows.length} sessions${rows.length > MAX ? ` (latest ${MAX} here)` : ''}</button>`;
    }
    const note = view.all && rows.length > MAX
      ? `<tr class="none"><td colspan="5">Showing the latest ${MAX} of ${rows.length}. More › Export usage as CSV has them all.</td></tr>` : '';
    $('.sv-log .lt').innerHTML = `<table class="stbl"><thead><tr><th>Logged in</th><th>Disconnected</th><th class="num">Duration</th><th>Used for</th><th class="rt-c">Route</th></tr></thead>
      <tbody>${shown.length ? shown.map(tr).join('') : empty}${note}</tbody></table>${more}`;
  }

  /* ---------- header, system, live load, notes ---------- */
  function renderHead() {
    const id = view.id, s = RC.srv(id), type = RC.typeOf(s), vpn = vpnOf(id), live = liveNow(id);
    const head = $('.sv-head');
    head.style.setProperty('--c', `var(--c-${type})`);
    $('.sv-name').textContent = id;
    const st = live ? ['ok', `Connected · since ${clock(live.s)}`]
      : s.state === 'on' ? ['ok', `Online · ${RC.TELE[id] ? RC.TELE[id].ping : 1} ms`]
        : s.state === 'wait' ? ['warn', 'VPN sign-in needed'] : ['off', 'Not connected'];
    $('.sv-badges').innerHTML = (vpn ? RC.badge(type, vpn.name) : RC.badge('lab', 'Lab network')) + `<span class="badge ${st[0]}">${st[1]}</span>`;
    $('.sv-sub').innerHTML = `<span class="mono">${s.user}@${s.host}:${RC.portOf(s)}</span><span class="sep">·</span><span class="mono">${s.hostname}</span><span class="sep">·</span>${esc(s.note)}`;
    // a VPN that is off starts in the Connect via VPN flow; a session tab waiting for VPN sign-in is in Sessions
    const go = $('.sv-go'), vpnOff = vpn && vpn.state === 'off', signIn = vpn && vpn.state === 'login';
    go.href = vpnOff ? 'connect.html' : 'sessions.html';
    $('.lbl', go).textContent = live ? 'Open session' : 'Connect';
    go.title = live ? `Go to the open ${id} session`
      : vpnOff ? `Starts ${vpn.name} with ${id}'s own VPN login, then SSH`
        : signIn ? `Opens the ${id} tab in Sessions, where ${vpn.name} asks you to sign in again`
          : vpn ? `Connects through ${vpn.name} with ${id}'s own VPN login (${s.vpnId}), then SSH` : `Open an SSH session to ${id}`;
    $('[data-count="forwards"]').textContent = FWD[id].length;
    $('[data-count="snippets"]').textContent = SNIP[id].length;
    setEditLink();
  }
  function setEditLink() {
    const a = $('.sv-edit');
    a.href = `server-new.html${view.tab === 'route' ? '#route' : view.tab === 'login' ? '#login' : ''}`;
    a.title = `Edit ${view.id}${view.tab === 'route' ? ': route' : view.tab === 'login' ? ': login' : ''}`;
  }
  function renderSys() {
    const id = view.id, s = RC.srv(id), F = FACTS[id], t = RC.TELE[id], P = PROFILE[id];
    const up = t && s.state === 'on' ? t.up : t && s.state === 'wait' ? `${t.up} (as of 13:20)` : '—';
    const rows = [['OS', F.os], ['Kernel', F.kernel, 1], ['CPU', F.cpu], ['Memory', F.mem]]
      .concat(F.gpu ? [['GPUs', F.gpu]] : [], [['Disks', F.disks], ['Uptime', up], ['Software', F.sw], ['Host key', F.key, 1], ['Added', dayFull(P.added)]]);
    $('.sv-sys .kv').innerHTML = rows.map(([k, v, mono]) => `<dt>${k}</dt><dd${mono ? ' class="mono"' : ''}>${esc(v)}</dd>`).join('');
    $('.sys-when').textContent = s.state === 'on' ? 'checked 1 min ago' : s.state === 'wait' ? 'last checked today at 13:20'
      : `last checked ${dayShort(P.last || TODAY)}`;
  }
  function renderLive() {
    const id = view.id, s = RC.srv(id), t = RC.TELE[id], vpn = vpnOf(id);
    const has = !!t && s.state !== 'off';
    const tele = $('.sv-live [data-render="telemetry"]');
    $('.sv-live').classList.toggle('stale', s.state === 'wait');
    tele.hidden = !has;
    if (has) {
      tele.dataset.host = id;
      tele.dataset.items = t.gpus ? 'cpu,mem,disk,net,gpu' : 'cpu,mem,disk,net';
      window.RC_EXTRA.telemetry(tele);
    }
    $('.lv-state').innerHTML = s.state === 'on' ? '<span class="badge ok">Live · every 5 s</span>' : s.state === 'wait' ? '<span class="badge warn">Paused</span>' : '';
    const note = $('.lv-note');
    note.hidden = s.state !== 'wait';
    note.textContent = s.state === 'wait' ? `Last known values from 13:20, when the ${vpn.name} sign-in expired. Live load comes back after you sign in again.` : '';
    const empty = $('.lv-empty');
    empty.hidden = has;
    empty.innerHTML = has ? '' : `${icon('plug')}<span><b>Not connected.</b> CPU, memory, disk and network show here while a session to ${esc(id)} is open.</span>`;
  }
  const noteEls = {};
  function showNote(id) {
    const card = $('.sv-notes');
    let el = noteEls[id] || card.querySelector(`.note[data-note="${id}"]`);
    if (!el) {
      el = document.createElement('div');
      el.className = 'note';
      el.dataset.note = id;
      card.appendChild(el);
      if (window.RC_NOTES) window.RC_NOTES.init(el);
    }
    noteEls[id] = el;
    $$('.note', card).forEach(x => { x.hidden = x !== el; });
    $('.for', card).textContent = id;
  }

  /* ---------- the other tabs ---------- */
  function renderRoute() {
    const id = view.id, s = RC.srv(id), type = RC.typeOf(s), vpn = vpnOf(id);
    const others = vpn ? RC.SERVERS.filter(o => o.vpn === s.vpn && o.id !== id) : [];
    const st = vpn ? { up: ['ok', `VPN up · ${vpn.ping} ms`], login: ['warn', 'VPN sign-in needed'], off: ['off', 'VPN off · starts when you connect'] }[vpn.state] : ['ok', 'Direct'];
    const pane = $('[data-pane="route"] .tp');
    pane.innerHTML = `<div class="tp-grid">
      <section class="box"><div class="cardh">${icon('route')}How you reach ${esc(id)}<span class="end"><span class="badge ${st[0]}">${st[1]}</span></span></div>
        <div data-render="route" data-host="${id}"></div></section>
      ${vpn ? `<section class="box"><div class="cardh">${icon('shield')}${vpn.name}<span class="end">${RC.badge(type)}</span></div>
        <dl class="kv"><dt>Kind</dt><dd>${vpn.kind} · ${vpn.proto.split(' · ')[1]}</dd><dt>Gateway</dt><dd class="mono">${vpn.gw}</dd>
          ${VPN_FILE[vpn.id] ? `<dt>Profile file</dt><dd class="mono">${VPN_FILE[vpn.id]}</dd>` : ''}<dt>Routes</dt><dd class="mono">${vpn.routes}</dd>
          <dt>Runs with</dt><dd>${vpn.tool}</dd></dl>
        <p class="hint">${others.length ? `${others.map(o => esc(o.id)).join(', ')} goes through the same VPN${VPN_FILE[vpn.id] ? ` and profile file` : ''}, with its own VPN login.` : 'No other server uses this VPN.'}</p>
        <div class="foot"><a class="btn sm" href="tunnels.html">${icon('shield')}Open VPN &amp; logs</a></div></section>`
      : `<section class="box"><div class="cardh">${icon('home')}Lab network</div>
        <dl class="kv"><dt>Route</dt><dd>Direct, no VPN</dd><dt>Network</dt><dd class="mono">192.168.1.0/24</dd><dt>This computer</dt><dd class="mono">192.168.1.50</dd>
          <dt>Needs</dt><dd>The address and the SSH login only</dd></dl>
        <p class="hint">Reachable while this computer is on the lab network.</p></section>`}
    </div>`;
    window.RC_EXTRA.route($('[data-render="route"]', pane));
  }
  function renderLogin() {
    const id = view.id, s = RC.srv(id), vpn = vpnOf(id), L = LOGIN[id], F = FACTS[id];
    $('[data-pane="login"] .tp').innerHTML = `<div class="tp-grid">
      <section class="box"><div class="cardh">${icon('terminal')}SSH login</div>
        <dl class="kv"><dt>User</dt><dd class="mono">${s.user}</dd>
          <dt>Port</dt><dd class="mono">${RC.portOf(s)}${s.port ? ' <span class="hint">(not the usual 22)</span>' : ''}</dd><dt>Signs in with</dt><dd>${L.ssh}</dd>
          <dt>Host key</dt><dd class="mono">${F.key}</dd><dt>Trusted since</dt><dd>${dayFull(F.since)}${F.why ? ` <span class="hint">(${F.why})</span>` : ''}</dd></dl></section>
      ${vpn ? `<section class="box"><div class="cardh">${icon('shield')}VPN login · ${vpn.name}</div>
        <dl class="kv"><dt>VPN ID</dt><dd class="mono">${esc(s.vpnId)}</dd><dt>Signs in with</dt><dd>${vpn.auth}</dd><dt>In the vault</dt><dd>${L.vpn}</dd></dl>
        <p class="hint">This VPN login belongs to ${esc(id)} only, even when another server uses the same VPN.</p></section>` : ''}
      <section class="box wide"><div class="cardh">${icon('lock')}How these logins are kept</div>
        <div class="note-ok">${icon('shieldcheck')}<span>Server and VPN passwords have to be sent when you connect, so they can't be hashed. They're encrypted with AES-256-GCM using a key that only your password and PIN can unlock.</span></div>
        <div class="foot">${L.pw ? `<a class="btn sm" href="keys.html#reveal">${icon('eye')}Show saved password</a><span class="hint">Needs your PIN. Shown for 30 seconds.</span>`
          : `<span class="hint">No password is saved for ${esc(id)}: it signs in with your key${vpn ? ` and ${vpn.name} asks you each time` : ''}.</span>`}</div></section>
    </div>`;
  }
  function renderForwards() {
    const id = view.id, list = FWD[id], live = !!liveNow(id) || RC.srv(id).state === 'on';
    const rows = list.length ? list.map(([l, to, what, on], i) => `<div class="frow"><span class="ico2">${icon('plug')}</span>
        <span class="meta"><b><span class="mono">${l}</span> → <span class="mono">${esc(to)}</span></b><small>${esc(what)}</small></span>
        <span class="switch${on ? ' on' : ''}" role="switch" tabindex="0" aria-checked="${on}" data-fwd="${i}" title="${on ? 'Stop' : 'Start'} this forward" aria-label="${esc(what)}"></span></div>`).join('')
      : `<div class="empty-row">No port forwards for ${esc(id)} yet.</div>`;
    $('[data-pane="forwards"] .tp').innerHTML = `<div class="tp-grid"><section class="box wide" style="max-width:760px">
      <div class="cardh">${icon('plug')}Port forwards<span class="sub">this computer → ${esc(id)}</span><span class="end"><button type="button" class="btn sm soft" data-act="fwd-add">${icon('plus')}Add forward</button></span></div>
      ${rows}
      <p class="hint" style="margin:10px 14px 12px">A forward runs while a session to ${esc(id)} is open${live ? '' : ' (not connected now)'}, through the same route. It never opens a port to other computers.</p>
    </section></div>`;
  }
  function renderSnippets() {
    const id = view.id, list = SNIP[id];
    $('[data-pane="snippets"] .tp').innerHTML = `<div class="tp-grid"><section class="box wide" style="max-width:760px">
      <div class="cardh">${icon('bolt')}Snippets<span class="sub">commands you use on ${esc(id)}</span><span class="end"><button type="button" class="btn sm soft" data-act="snip-add">${icon('plus')}New snippet</button></span></div>
      ${list.map(([name, cmd], i) => `<div class="frow"><span class="ico2">${icon('bolt')}</span><span class="meta"><b>${esc(name)}</b><span class="mono">${esc(cmd)}</span></span>
        <button type="button" class="btn sm" data-run="${i}">${icon('play')}Run</button></div>`).join('')}
      <p class="hint" style="margin:10px 14px 12px">Run types the command into the ${esc(id)} terminal and waits for you to press Enter.</p>
    </section></div>`;
  }

  /* ---------- side list: decorate after each render, filter by route and text ---------- */
  const filt = { type: 'all', q: '' };
  function decorateList() {
    const list = $('.sv-list');
    if (!list) return;
    let type = null;
    [...list.children].forEach(el => {
      if (el.classList.contains('grp-h')) {
        type = ['lab', 'ovpn', 'cisco', 'forti'].find(t => el.querySelector(`.badge.${t}`));
        el.dataset.type = type;
        // the route name may be long in a narrow list: let it shorten with an ellipsis, keep the state visible
        [...el.childNodes].filter(c => c.nodeType === 3 && c.textContent.trim()).forEach(c => {
          const sp = document.createElement('span');
          sp.className = 'gname';
          sp.textContent = c.textContent;
          sp.title = c.textContent.trim();
          c.replaceWith(sp);
        });
        return;
      }
      if (!el.classList.contains('srv-item')) return;
      const id = $('.nm', el).textContent.trim(), s = RC.srv(id);
      el.dataset.id = id;
      el.dataset.type = type;
      el.tabIndex = 0;
      el.setAttribute('role', 'button');
      el.setAttribute('aria-current', id === view.id ? 'true' : 'false');
      el.title = `${s.user}@${s.host}:${RC.portOf(s)} · ${s.note}`;
      el.classList.toggle('active', id === view.id);
    });
    applyFilter();
  }
  function applyFilter() {
    const list = $('.sv-list'), q = filt.q.trim().toLowerCase();
    let shown = 0;
    $$('.srv-item', list).forEach(el => {
      const s = RC.srv(el.dataset.id), v = s.vpn ? RC.vpnById(s.vpn) : null;
      const hay = [s.id, s.host, s.hostname, s.note, s.user, s.vpnId || '', v ? v.name : 'lab network direct'].join(' ').toLowerCase();
      const ok = (filt.type === 'all' || el.dataset.type === filt.type) && (!q || hay.includes(q));
      el.hidden = !ok;
      if (ok) shown++;
    });
    $$('.grp-h', list).forEach(h => {
      let any = false;
      for (let n = h.nextElementSibling; n && !n.classList.contains('grp-h'); n = n.nextElementSibling) if (n.classList.contains('srv-item') && !n.hidden) any = true;
      h.hidden = !any;
    });
    let none = $('.none', list);
    if (!shown) {
      if (!none) { none = document.createElement('div'); none.className = 'none'; list.appendChild(none); }
      const route = { lab: 'Direct', ovpn: 'OpenVPN', cisco: 'Cisco', forti: 'Fortinet' }[filt.type];
      none.textContent = q ? `No ${route ? `${route} ` : ''}server matches “${filt.q.trim()}”.${route ? ' Pick All to search every route.' : ''}` : 'No servers on this route.';
    } else if (none) none.remove();
    $('.sv-count').textContent = shown === RC.SERVERS.length ? String(shown) : `${shown} of ${RC.SERVERS.length}`;
    $('.sv-find .clr').hidden = !filt.q;
  }

  /* ---------- switching server ---------- */
  function select(id) {
    if (!PROFILE[id] || !RC.srv(id)) return;
    view.id = id;
    view.all = false;
    view.ref = clampRef(view.p, view.ref, id);
    $('.sv-list').dataset.active = id;
    decorateList();
    renderServer();
  }
  function renderServer() {
    renderHead();
    renderUsage();
    renderSys();
    renderLive();
    showNote(view.id);
    renderRoute();
    renderLogin();
    renderForwards();
    renderSnippets();
  }
  function openTab(name, focus) {
    view.tab = name;
    $$('.sv-tabs [data-tab]').forEach(t => {
      const on = t.dataset.tab === name;
      t.classList.toggle('on', on);
      t.setAttribute('aria-selected', on);
      t.tabIndex = on ? 0 : -1;
      if (on && focus) t.focus();
    });
    $$('.sv-pane').forEach(p => { p.hidden = p.dataset.pane !== name; });
    setEditLink();
    if (name === 'overview') drawChart();
  }

  /* ---------- More menu ---------- */
  function toggleMenu(open) {
    const menu = $('.sv-menu'), btn = $('.sv-more');
    menu.hidden = !open;
    btn.setAttribute('aria-expanded', String(open));
    btn.classList.toggle('on', open);
    if (open) $('button', menu).focus();
  }
  function exportCsv() {
    const m = buildModel(), vpn = vpnOf(m.id);
    const q = (v) => (/[",\n]/.test(String(v)) ? `"${String(v).replace(/"/g, '""')}"` : String(v));
    const iso = n => (d => `${d.y}-${p2(d.m)}-${p2(d.d)}`)(parts(n));
    const lines = [['server', 'logged_in', 'disconnected', 'minutes', 'used_for', 'route', 'ping_ms', 'ended']]
      .concat(m.list.map(x => [m.id, `${iso(x.day)} ${clock(x.s)}`, x.e == null ? 'still connected' : `${iso(x.day)} ${clock(x.e)}`, len(x),
        usesText(x) + (x.x ? ` (${x.xl || x.x})` : ''), vpn ? vpn.name : 'Lab network', x.ping, x.e == null ? '' : endText(x, vpn)]));
    const csv = lines.map(r => r.map(q).join(',')).join('\n') + '\n';
    const a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob([csv], { type: 'text/csv' }));
    a.download = `${m.id}-usage-${HASH[m.p] || 'week'}-${iso(m.a)}.csv`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 5000);
    RC.toast(`Exported ${m.list.length} session${m.list.length === 1 ? '' : 's'} (${periodLabel(m.p, m.ref)}) as ${a.download}`);
  }
  function menuAction(k) {
    const id = view.id, s = RC.srv(id), vpn = vpnOf(id);
    if (k === 'dup') RC.toast(`Add server opens with ${id}'s address and route filled in. Logins are not copied.`, 'info');
    else if (k === 'csv') exportCsv();
    else if (k === 'ssh') {
      const cmd = `ssh ${RC.portOf(s) !== 22 ? `-p ${RC.portOf(s)} ` : ''}${s.user}@${s.host}`;
      const done = ok => RC.toast(ok ? `Copied: ${cmd}${vpn ? ` (works while ${vpn.name} is up)` : ''}` : `Could not reach the clipboard here. The command is: ${cmd}`, ok ? 'ok' : 'warn');
      try { navigator.clipboard.writeText(cmd).then(() => done(true), () => done(false)); } catch { done(false); }
    } else if (k === 'rm') RC.toast(`Removing asks you first. ${id}'s notes and usage history stay until you delete them yourself.`, 'warn');
  }

  /* ---------- wiring ---------- */
  let ready = false;
  function wire() {
    // side list
    const list = $('.sv-list');
    list.addEventListener('click', e => { const it = e.target.closest('.srv-item'); if (it) select(it.dataset.id); });
    list.addEventListener('keydown', e => {
      const it = e.target.closest('.srv-item');
      if (!it) return;
      if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); select(it.dataset.id); return; }
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        const items = $$('.srv-item:not([hidden])', list), i = items.indexOf(it);
        const n = items[Math.max(0, Math.min(items.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))];
        if (n) n.focus();
      }
    });
    $('.sv-chips').addEventListener('click', e => {
      const c = e.target.closest('.chip');
      if (!c) return;
      filt.type = c.dataset.f;
      $$('.sv-chips .chip').forEach(x => { x.classList.toggle('on', x === c); x.setAttribute('aria-checked', String(x === c)); });
      applyFilter();
    });
    const find = $('.sv-find .inp');
    find.addEventListener('input', () => { filt.q = find.value; applyFilter(); });
    find.addEventListener('keydown', e => {
      if (e.key === 'Escape' && find.value) { e.preventDefault(); find.value = ''; filt.q = ''; applyFilter(); }
      if (e.key === 'Enter') { const it = $('.sv-list .srv-item:not([hidden])'); if (it) select(it.dataset.id); }
      if (e.key === 'ArrowDown') { const it = $('.sv-list .srv-item:not([hidden])'); if (it) { e.preventDefault(); it.focus(); } }
    });
    $('.sv-find .clr').addEventListener('click', () => { find.value = ''; filt.q = ''; applyFilter(); find.focus(); });

    // header: More
    $('.sv-more').addEventListener('click', e => { e.stopPropagation(); toggleMenu($('.sv-menu').hidden); });
    $('.sv-menu').addEventListener('click', e => { const b = e.target.closest('button'); if (!b) return; toggleMenu(false); menuAction(b.dataset.m); });
    $('.sv-menu').addEventListener('keydown', e => {
      const items = $$('.sv-menu button'), i = items.indexOf(document.activeElement);
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); items[(i + (e.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length].focus(); }
    });
    document.addEventListener('click', e => { if (!$('.sv-menu').hidden && !e.target.closest('.sv-menu, .sv-more')) toggleMenu(false); });
    document.addEventListener('keydown', e => { if (e.key === 'Escape' && !$('.sv-menu').hidden) { toggleMenu(false); $('.sv-more').focus(); } });

    // tabs
    const tabs = $('.sv-tabs');
    tabs.addEventListener('click', e => { const t = e.target.closest('[data-tab]'); if (t) openTab(t.dataset.tab); });
    tabs.addEventListener('keydown', e => {
      const all = $$('[data-tab]', tabs), i = all.findIndex(t => t.dataset.tab === view.tab);
      if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') { e.preventDefault(); openTab(all[(i + (e.key === 'ArrowRight' ? 1 : all.length - 1)) % all.length].dataset.tab, true); }
      if (e.key === 'Enter' || e.key === ' ') { const t = e.target.closest('[data-tab]'); if (t) { e.preventDefault(); openTab(t.dataset.tab, true); } }
    });

    // usage: period, earlier / later, back to now, table view
    const seg = $('.u-seg');
    seg.addEventListener('click', e => { const s = e.target.closest('[data-p]'); if (s && s.dataset.p !== view.p) setPeriod(s.dataset.p); });
    seg.addEventListener('keydown', e => {
      const ps = ['day', 'week', 'month', 'year'], i = ps.indexOf(view.p);
      let n = -1;
      if (e.key === 'ArrowRight' || e.key === 'ArrowDown') n = Math.min(3, i + 1);
      if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') n = Math.max(0, i - 1);
      if (e.key === 'Home') n = 0;
      if (e.key === 'End') n = 3;
      if (n < 0) return;
      e.preventDefault();
      if (n !== i) setPeriod(ps[n]);
      $(`.u-seg [data-p="${ps[n]}"]`).focus();
    });
    $$('[data-nav]').forEach(b => b.addEventListener('click', () => setPeriod(view.p, step(view.p, view.ref, +b.dataset.nav))));
    $('.u-jump').addEventListener('click', () => setPeriod(view.p, TODAY));
    $('.u-tbl').addEventListener('click', () => { view.table = !view.table; renderUsage(); });
    const plot = $('.u-plot');
    plot.addEventListener('pointerover', e => { const h = e.target.closest('.hit'); if (h) mark(+h.dataset.i, true); });
    plot.addEventListener('pointerleave', () => mark(-1));
    plot.addEventListener('focusin', e => { const h = e.target.closest('.hit'); if (h) mark(+h.dataset.i, true); });
    plot.addEventListener('focusout', () => mark(-1));
    plot.addEventListener('click', e => { const h = e.target.closest('.hit'); if (h) drill(+h.dataset.i); });
    plot.addEventListener('keydown', e => {
      const h = e.target.closest('.hit');
      if (!h || (e.key !== 'Enter' && e.key !== ' ')) return;
      e.preventDefault();
      drill(+h.dataset.i);
      // the chart was drawn again for the new period: keep the keyboard in it
      if (!document.contains(h)) { const f = $('.u-plot .hit') || $('.u-seg .on'); if (f) f.focus(); }
    });
    if (window.ResizeObserver) new ResizeObserver(() => drawChart()).observe(plot);

    // sessions log: point at the matching day, month or session in the chart; show all
    const log = $('.sv-log');
    log.addEventListener('mouseover', e => {
      const r = e.target.closest('tr[data-day]');
      if (!r || !M) return;
      const day = +r.dataset.day, k = +r.dataset.k;
      const i = marks.findIndex(m => m && (m.x ? m.x.day === day && m.x.k === k : M.p === 'year' ? m.b.key === r.dataset.m : m.b.day === day));
      mark(i, false);
      r.classList.add('hot');
    });
    log.addEventListener('mouseleave', () => mark(-1));
    log.addEventListener('click', e => { if (e.target.closest('.lt-more')) { view.all = !view.all; renderLog(); } });

    // port forwards and snippets
    const fw = $('[data-pane="forwards"]');
    const flip = sw => {
      const f = FWD[view.id][+sw.dataset.fwd];
      f[3] = !f[3];
      sw.classList.toggle('on', f[3]);
      sw.setAttribute('aria-checked', String(f[3]));
      sw.title = `${f[3] ? 'Stop' : 'Start'} this forward`;
      const live = !!liveNow(view.id) || RC.srv(view.id).state === 'on';
      RC.toast(f[3] ? (live ? `localhost:${f[0]} now reaches ${f[1]} on ${view.id}` : `localhost:${f[0]} starts with the next ${view.id} session`) : `Stopped localhost:${f[0]}`, f[3] ? 'ok' : 'info');
    };
    fw.addEventListener('click', e => {
      const sw = e.target.closest('[data-fwd]');
      if (sw) flip(sw);
      if (e.target.closest('[data-act="fwd-add"]')) RC.toast('Asks for a local port and the target the server should reach.', 'info');
    });
    fw.addEventListener('keydown', e => { const sw = e.target.closest('[data-fwd]'); if (sw && (e.key === ' ' || e.key === 'Enter')) { e.preventDefault(); flip(sw); } });
    $('[data-pane="snippets"]').addEventListener('click', e => {
      const b = e.target.closest('[data-run]');
      if (b) {
        const [name] = SNIP[view.id][+b.dataset.run];
        if (liveNow(view.id)) RC.toast(`Typed “${name}” into the ${view.id} terminal. Press Enter there to run it.`);
        else RC.toast(`Connect to ${view.id} first: snippets go into its terminal.`, 'warn');
      }
      if (e.target.closest('[data-act="snip-add"]')) RC.toast('Asks for a name and the command. Snippets never run by themselves.', 'info');
    });

    // page states: the preview bar links and the browser's back / forward
    addEventListener('hashchange', () => {
      const h = RC.state();
      setPeriod(['day', 'month', 'year'].includes(h) ? h : 'week', TODAY, true);
    });
  }

  document.addEventListener('rc:ready', () => {
    const h = RC.state();
    view.p = ['day', 'month', 'year'].includes(h) ? h : 'week';
    const want = new URLSearchParams(location.search).get('server');
    if (want && PROFILE[want] && RC.srv(want)) view.id = want;
    $('.sv-list').dataset.active = view.id;
    wire();
    ready = true;
    decorateList();
    renderServer();
    syncPreviewBar();
  });
  // theme or platform switched: renderers ran again, so mark the list and redraw the chart (fonts change with the platform)
  document.addEventListener('rc:render', () => {
    if (!ready) return;
    decorateList();
    renderLive();
    drawChart();
  });
})();
