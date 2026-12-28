/* Remote Connect — fused template v2: the Files page (files.html).
   Two panes, this computer | a server, with ONE toolbar that acts on the active pane:
   select (click, Ctrl/Cmd-click, Shift-click, Ctrl+A, Esc), new folder and rename inline, delete with a confirm,
   refresh, hidden files and a filter. Upload / download are small round buttons in the pane headers.
   Below: a short transfer queue and telemetry for transfers (disk, memory, network).
   Queue & history (Places › Transfers, the queue's header button or the status bar) swaps the toolbar, panes and band
   for every transfer: what is moving now and the history. Transfers are no longer a page of their own; the list is
   shared with the queue and the status bar through RC.xfer (queue.js).
   States (#hash, see pages.js): '' select · rename · newfolder · delete · queue. */
(() => {
  const RC = window.RC;
  if (!RC || document.body.dataset.page !== 'files') return;
  const { icon, esc } = RC;
  const X = RC.xfer;
  const isWin = () => document.documentElement.dataset.os === 'windows';

  /* ---------- sizes and dates ---------- */
  const KB = 1024, MB = KB * 1024, GB = MB * 1024, TB = GB * 1024;
  const UNIT = { B: 1, KB, MB, GB, TB };
  const parse = s => { const m = /([\d.]+)\s*(B|KB|MB|GB|TB)\b/.exec(s || ''); return m ? Math.round(+m[1] * UNIT[m[2]]) : 0; };
  const one = x => x.toFixed(1).replace(/\.0$/, '');
  const fmt = b => b >= TB ? `${one(b / TB)} TB` : b >= GB ? `${one(b / GB)} GB` : b >= MB ? `${one(b / MB)} MB` : b >= KB ? `${one(b / KB)} KB` : `${b} B`;
  const num = n => n.toLocaleString('en-US');
  const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  const NOW = '2026-12-17 18:42';
  const UP_START = '2026-12-17 18:12';   // the running upload (resnet50_v2.pt) started with this session
  const when = d => d.slice(0, 10) === NOW.slice(0, 10) ? `Today, ${d.slice(11)}` : `${MON[+d.slice(5, 7) - 1]} ${+d.slice(8, 10)}, ${d.slice(11)}`;
  const daysBack = (d, n) => {
    const t = new Date(Date.UTC(+d.slice(0, 4), +d.slice(5, 7) - 1, +d.slice(8, 10)) - n * 864e5);
    return `${t.toISOString().slice(0, 10)} ${d.slice(11)}`;
  };
  const files = n => `${num(n)} file${n === 1 ? '' : 's'}`;
  const items = n => `${num(n)} item${n === 1 ? '' : 's'}`;

  /* ---------- file types ---------- */
  const TYPE = Object.assign({}, RC.TYPE_LABEL, { log: 'Log file', arc: 'Archive', iso: 'Disk image', cert: 'VPN profile', csv: 'CSV table',
    pdf: 'PDF document', txt: 'Text', img: 'JPEG image', bin: 'Data file', exe: 'Program' });
  const ICON = Object.assign({}, RC.FILE_ICON, { log: 'list', arc: 'box', iso: 'hdd', cert: 'key', csv: 'grid', pdf: 'file', txt: 'file', img: 'file', bin: 'file', exe: 'box' });
  const ICLS = t => 'fi-' + (['dir', 'model', 'script', 'json', 'py'].includes(t) ? t : 'doc');

  /* ---------- sample folders ---------- */
  // a folder knows its totals (files, bytes) even before it is opened; a file knows its size
  const D = (name, date, nfiles, bytes, x = {}) => ({ name, t: 'dir', date, files: nfiles, bytes, perm: 'drwxr-xr-x', ...x });
  const F = (name, t, size, date, x = {}) => ({ name, t, bytes: typeof size === 'number' ? size : parse(size), date,
    perm: t === 'script' ? '-rwxr-xr-x' : '-rw-r--r--', ...x });
  const H = { hidden: true };
  const DIRMETA = {   // totals of the sample folders from mock.js
    datasets: [1202, 2.6 * GB], logs: [38, 214 * MB], checkpoints: [12, 4.1 * GB],
    dataset_v1: [1284, 4.8 * GB], local_logs: [9, 18.2 * MB],
  };
  const fromMock = (rows, remote) => rows.map(([n, t, size, date, perm, pct]) => t === 'dir'
    ? D(n, date, ...(DIRMETA[n] || [0, 0]), { perm: perm || 'drwxr-xr-x' })
    : F(n, t, size, remote && pct ? UP_START : date, { perm: perm || '-rw-r--r--', ...(remote && pct ? { pct } : {}) }));
  const sumOf = list => list.reduce((a, i) => [a[0] + (i.t === 'dir' ? i.files : 1), a[1] + i.bytes], [0, 0]);

  // contents of a folder we only know by its totals: real-looking names, the same totals, never more than 40 rows
  function gen(dir) {
    const n = dir.files || 0, b = dir.bytes || 0;
    if (!n) return [];
    if (n > 40) {
      const parts = Math.min(10, Math.ceil(n / 40));
      return Array.from({ length: parts }, (_, k) => {
        const f = Math.floor(n / parts) + (k < n % parts ? 1 : 0);
        return D(`part_${String(k + 1).padStart(2, '0')}`, daysBack(dir.date, parts - 1 - k), f, Math.round(b * f / n));
      });
    }
    const nm = dir.name.toLowerCase();
    const each = Math.round(b / n);
    return Array.from({ length: n }, (_, k) => {
      const d = daysBack(dir.date, n - 1 - k);
      if (nm.includes('checkpoint')) return F(`epoch_${String((k + 1) * 10).padStart(3, '0')}.pt`, 'model', each, d);
      if (nm.includes('log')) return F(`api-${d.slice(0, 10)}.log`, 'log', each, d);
      if (/image|imagenet|coco|dataset|part_/.test(nm)) return F(`img_${String(k + 1).padStart(5, '0')}.jpg`, 'img', each, d);
      return F(`${dir.name}_${String(k + 1).padStart(3, '0')}.bin`, 'bin', each, d);
    });
  }

  // a server's folders, keyed by absolute path
  function remoteTree(host) {
    const s = RC.srv(host);
    const home = `/home/${s.user}`;
    const main = RC.REMOTE_PATH[host] || `${home}/runs`;
    const mainName = main.split('/').pop();
    const models = fromMock(RC.FILES.remote, host === 'aws-prod').concat(
      D('.cache', '2026-12-16 18:44', 3, 24 * KB, H), F('.gitignore', 'txt', '0.1 KB', '2026-11-20 10:14', H));
    const [mf, mb] = sumOf(models);
    const md = host === 'aws-prod' ? UP_START : '2026-12-16 18:44';   // a new file changes its folder's date
    const T = {
      '/': [D('home', '2026-10-01 08:00', 0, 0), D('tmp', NOW, 0, 0), D('var', '2026-10-01 08:00', 0, 0)],
      '/home': [D(s.user, md, mf + 5, mb + 9 * KB)],
      [home]: [D(mainName, md, mf, mb), D('.ssh', '2026-11-02 09:30', 3, 6 * KB, { ...H, perm: 'drwx------' }),
        F('.bashrc', 'txt', '3.7 KB', '2026-10-01 08:00', H), F('.profile', 'txt', '0.8 KB', '2026-10-01 08:00', H),
        F('deploy.sh', 'script', '2.4 KB', '2026-12-14 09:10')],
      [main]: models,
      '/tmp': [],
      '/var': [D('log', NOW, 41, 62 * MB)],
      '/var/log': [D('api', NOW, 3, 50.4 * MB), F('syslog', 'log', '9.6 MB', NOW), F('auth.log', 'log', '2.1 MB', '2026-12-17 18:31')],
      '/var/log/api': [F('access.log', 'log', '41.3 MB', NOW), F('error.log', 'log', '2.3 MB', '2026-12-17 17:58'),
        F('access.log.1.gz', 'arc', '6.8 MB', '2026-12-16 23:59')],
    };
    if (host === 'aws-prod') {
      T['/'].unshift(D('data', '2026-12-15 22:10', 1227, 281 * GB));
      T['/data'] = [D('datasets_raw', '2026-12-02 13:05', 1180, 212 * GB), D('exports', '2026-12-15 22:10', 12, 3.9 * GB),
        D('models_archive', '2026-11-28 16:40', 34, 65 * GB), F('README.txt', 'txt', '2.0 KB', '2026-10-03 11:00')];
      T['/home/deploy/models/datasets'] = [D('imagenet_val_subset', '2026-11-20 10:14', 1000, 1.9 * GB), D('coco_mini', '2026-11-20 10:12', 200, 0.7 * GB),
        F('labels.csv', 'csv', '1.2 MB', '2026-11-20 10:14'), F('README.md', 'doc', '4.0 KB', '2026-11-20 10:09')];
    }
    return T;
  }

  // this computer, as Ubuntu or as Windows (paths use "/" inside; Windows shows "\")
  function localTree(win) {
    const lw = fromMock(RC.FILES.local, false).concat(D('.venv', '2026-12-10 13:52', 3912, 1.1 * GB, H));
    const [lf, lb] = sumOf(lw);
    const proj = [D('lab-weights', '2026-12-15 11:22', lf, lb), D('thesis', '2026-12-13 21:04', 41, 220 * MB), D('website', '2026-11-30 17:15', 86, 12.4 * MB)];
    const dl = [F('corp.ovpn', 'cert', '4.1 KB', '2026-12-02 10:31'), F('report_q4.pdf', 'pdf', '2.3 MB', '2026-12-15 16:08')];
    if (win) {
      return {
        'C:': [D('Users', '2026-09-14 10:00', 0, 0)],
        'C:/Users': [D('you', '2026-12-17 09:12', 0, 0)],
        'C:/Users/you': [D('AppData', '2026-12-17 09:12', 0, 0, H), D('Desktop', '2026-12-16 08:30', 2, 3.3 * KB), D('Documents', '2026-12-12 19:40', 14, 38 * MB),
          D('Downloads', '2026-12-15 16:08', 2, 2.3 * MB + 4.1 * KB), F('NTUSER.DAT', 'bin', '2.5 MB', '2026-12-17 09:12', H)],
        'C:/Users/you/Downloads': dl,
        'D:': [D('Backups', '2026-12-01 03:00', 3, 120 * GB), D('Projects', '2026-12-15 11:22', lf + 127, lb + 232 * MB)],
        'D:/Projects': proj,
        'D:/Projects/lab-weights': lw,
      };
    }
    return {
      '~': [D('.config', '2026-12-17 09:12', 0, 0, H), D('.ssh', '2026-12-02 10:35', 4, 9 * KB, H), F('.bashrc', 'txt', '3.9 KB', '2026-10-20 20:11', H),
        D('Desktop', '2026-12-16 08:30', 2, 3.3 * KB), D('Documents', '2026-12-12 19:40', 14, 38 * MB),
        D('Downloads', '2026-12-15 16:08', 3, 5.8 * GB), D('Projects', '2026-12-15 11:22', lf + 127, lb + 232 * MB)],
      '~/Projects': proj,
      '~/Projects/lab-weights': lw,
      '~/Downloads': dl.concat(F('ubuntu-24.04.1-desktop-amd64.iso', 'iso', '5.8 GB', '2026-11-28 12:45')),
      '~/Desktop': [F('todo.txt', 'txt', '1.1 KB', '2026-12-16 08:30'), F('meeting-notes.md', 'doc', '2.2 KB', '2026-12-15 10:02')],
    };
  }
  const LW = () => isWin() ? 'D:/Projects/lab-weights' : '~/Projects/lab-weights';
  const HOME = () => isWin() ? 'C:/Users/you' : '~';

  // places in the side panel
  const LOCAL_PLACES = () => isWin()
    ? [['home', 'Home', 'C:/Users/you'], ['folder', 'Projects', 'D:/Projects'], ['download', 'Downloads', 'C:/Users/you/Downloads'],
      ['hdd', 'Local Disk (C:)', 'C:', 'C:'], ['hdd', 'Data (D:)', 'D:', 'D:']]
    : [['home', 'Home', '~'], ['folder', 'Projects', '~/Projects'], ['download', 'Downloads', '~/Downloads']];
  const BOOKMARKS = {
    'aws-prod': ['/home/deploy/models', '/data', '/var/log/api'],
    'lab-gpu-01': ['/home/me/runs', '/home/me', '/tmp'],
    'lab-gpu-02': ['/home/me/runs', '/home/me', '/tmp'],
  };
  const OPEN = ['aws-prod', 'lab-gpu-01'];   // servers with an open session: files ride on the same connection

  /* ---------- state ---------- */
  const osKey = () => isWin() ? 'windows' : 'ubuntu';
  const FS = { local: {}, remote: {} };
  const paneState = (side, path, host) => ({ side, path, host, sel: new Set(), anchor: null, cur: null, filter: '', hidden: false, sort: ['name', 1] });
  const P = { local: paneState('local', LW()), remote: paneState('remote', '/home/deploy/models', 'aws-prod') };
  let active = 'remote';
  let edit = null;      // inline name input: { side, kind: 'rename' | 'new', name, value, err, caret: [start, end] }
  let dlg = null;       // delete confirm: { side, names }
  let menu = false;     // server picker open
  let lastOs = osKey();
  const treeOf = side => side === 'local' ? (FS.local[osKey()] ||= localTree(isWin())) : (FS.remote[P.remote.host] ||= remoteTree(P.remote.host));
  const localName = () => isWin() ? 'This PC' : 'This computer';
  const localLower = () => isWin() ? 'this PC' : 'this computer';
  const paneName = side => side === 'local' ? localName() : P.remote.host;
  const trashName = () => isWin() ? 'Recycle Bin' : 'Trash';

  /* ---------- paths ---------- */
  const parentOf = (side, path) => {
    if (side === 'remote') return path === '/' ? null : path.slice(0, path.lastIndexOf('/')) || '/';
    const i = path.lastIndexOf('/');
    return i < 0 ? null : path.slice(0, i);
  };
  const join = (side, path, name) => side === 'remote' && path === '/' ? '/' + name : `${path}/${name}`;
  const baseOf = path => path === '/' ? '/' : path.slice(path.lastIndexOf('/') + 1);
  const crumbsOf = (side, path) => {
    if (side === 'remote') {
      let acc = '';
      return [['/', '/']].concat(path.split('/').filter(Boolean).map(p => [p, acc += '/' + p]));
    }
    let acc = '';
    return path.split('/').map((p, k) => [p, acc = k ? `${acc}/${p}` : p]);
  };
  const remoteShort = path => {
    const h = `/home/${RC.srv(P.remote.host).user}`;
    return path === h ? '~' : path.startsWith(h + '/') ? '~' + path.slice(h.length) : path;
  };
  const shown = (side, path = P[side].path) => side === 'remote' ? remoteShort(path)
    : isWin() ? path.replace(/\//g, '\\') + (/^[A-Z]:$/.test(path) ? '\\' : '') : path;

  /* ---------- listings, totals, disks ---------- */
  function listing(side, path = P[side].path) {
    const T = treeOf(side);
    if (!T[path]) {
      const par = parentOf(side, path);
      const it = par != null && (T[par] || []).find(i => i.name === baseOf(path) && i.t === 'dir');
      T[path] = it ? gen(it) : [];
    }
    return T[path];
  }
  // [files, bytes] inside a folder: counted from its listing when we have one, else from what the folder told us
  function tot(side, path, item) {
    const L = treeOf(side)[path];
    if (!L) return [item.files || 0, item.bytes || 0];
    return L.reduce((a, i) => {
      const [f, b] = i.t === 'dir' ? tot(side, join(side, path, i.name), i) : [1, i.bytes];
      return [a[0] + f, a[1] + b];
    }, [0, 0]);
  }
  const sizeOf = (side, i, path = P[side].path) => i.t === 'dir' ? tot(side, join(side, path, i.name), i) : [1, i.bytes];
  const byName = (side, n) => listing(side).find(i => i.name === n);
  const selItems = side => [...P[side].sel].map(n => byName(side, n)).filter(Boolean);
  const totals = (side, items) => items.reduce((a, i) => {
    const [f, b] = sizeOf(side, i);
    return { n: a.n + 1, files: a.files + f, bytes: a.bytes + b, dirs: a.dirs + (i.t === 'dir' ? 1 : 0) };
  }, { n: 0, files: 0, bytes: 0, dirs: 0 });
  const sortKey = (side, i, k) => k === 'size' ? sizeOf(side, i)[1] : k === 'mod' ? i.date : k === 'type' ? (TYPE[i.t] || '') : k === 'perm' ? i.perm : '';
  function visible(side) {
    const p = P[side], f = p.filter.trim().toLowerCase(), [k, dir] = p.sort;
    const nm = i => i.name.replace(/^\./, '');
    return listing(side).filter(i => (p.hidden || !i.hidden) && (!f || i.name.toLowerCase().includes(f))).sort((a, b) => {
      if ((a.t === 'dir') !== (b.t === 'dir')) return a.t === 'dir' ? -1 : 1;
      if (k !== 'name') {
        const va = sortKey(side, a, k), vb = sortKey(side, b, k);
        if (va !== vb) return (va < vb ? -1 : 1) * dir;
      }
      return nm(a).localeCompare(nm(b), 'en', { numeric: true, sensitivity: 'base' }) * (k === 'name' ? dir : 1);
    });
  }
  // the disk that holds the folder a pane shows
  function diskOf(side) {
    const T = RC.TELE;
    let x;
    if (side === 'local') {
      x = isWin() ? (T.local.windisks.find(w => w[0] === P.local.path.slice(0, 2)) || T.local.windisks[0]) : T.local.disks[0];
    } else {
      const d = T[P.remote.host] || T['aws-prod'], path = P.remote.path;
      x = d.disks.filter(([m]) => m === '/' || path === m || path.startsWith(m + '/')).sort((a, b) => b[0].length - a[0].length)[0] || d.disks[0];
    }
    const [m, u, t, unit = 'GB'] = x;
    return { m, u, t, unit, free: +(t - u).toFixed(1), pct: Math.round(u / t * 100), freeBytes: (t - u) * UNIT[unit] };
  }

  /* ---------- places ---------- */
  function placesHTML() {
    const best = (paths, path) => paths.filter(k => path === k || path.startsWith(k === '/' ? '/' : k + '/')).sort((a, b) => b.length - a.length)[0];
    const LP = LOCAL_PLACES();
    const lOn = view === 'files' && best(LP.map(x => x[2]), P.local.path);
    const host = P.remote.host, bms = BOOKMARKS[host] || (BOOKMARKS[host] = []);
    const rOn = view === 'files' && best(bms, P.remote.path);
    const marked = bms.includes(P.remote.path);
    const disks = RC.TELE.local.windisks;
    const qc = X.counts(), qv = view === 'queue';
    const transfers = `<div class="grp-h">${icon('swap')}Transfers</div>
      <div class="tn${qv ? ' on' : ''}" role="button" tabindex="0" data-view="queue"${qv ? ' aria-current="page"' : ''}
        title="Queue &amp; history: ${qc.run} running, ${qc.paused} paused, ${qc.waiting} waiting · every transfer ${X.R.keep ? `of the last ${X.R.keep === 365 ? 'year' : X.R.keep + ' days'}` : 'until you clear it'}">
        ${icon('history')}<span class="nm">Queue &amp; history</span>${qc.all ? `<span class="qn">${qc.all}</span>` : ''}</div>`;
    return `<div class="side-h">Places</div>
      <div class="grp-h">${icon('laptop')}${localName()}</div>
      ${LP.map(([ic, label, path, drive]) => {
        const dk = drive && disks.find(d => d[0] === drive);
        return `<div class="tn${path === lOn ? ' on' : ''}" role="button" tabindex="0" data-place="local" data-path="${path}" title="${esc(shown('local', path))}">
          ${icon(ic, ic === 'folder' ? 'fi-dir' : '')}<span class="nm">${label}</span>${dk ? `<small title="${dk[2] - dk[1]} GB free of ${dk[2]} GB">${dk[2] - dk[1]} GB</small>` : ''}</div>`;
      }).join('')}
      <div class="grp-h">${icon('server')}${host}<span class="end"><button class="iconbtn sm star${marked ? ' on' : ''}" id="bm" aria-pressed="${marked}"
        title="${marked ? 'Remove the bookmark for' : 'Bookmark'} ${esc(remoteShort(P.remote.path))}">${icon('star')}</button></span></div>
      ${bms.length ? bms.map(path => `<div class="tn mono${path === rOn ? ' on' : ''}" role="button" tabindex="0" data-place="remote" data-path="${esc(path)}" title="${esc(path)}">
          ${icon('star')}<span class="nm">${esc(remoteShort(path))}</span></div>`).join('')
        : '<div class="tn"><span class="nm hint">No bookmarks yet</span></div>'}
      ${transfers}
      ${qv ? `<div class="tips"><b>${icon('info')}Queue &amp; history</b>
        <span class="kl"><span>${X.R.bg ? 'Keeps going' : 'Stops'}</span><span>${X.R.bg ? 'on other pages' : 'when you leave'}</span></span>
        <span class="kl"><span>Rules</span><span>in Settings</span></span>
        <span class="kl"><span><span class="kbd">Esc</span></span><span>back to files</span></span></div>`
      : `<div class="tips"><b>${icon('checksq')}Select many</b>
        <span class="kl"><span><span class="kbd">Ctrl</span> + click</span><span>add one</span></span>
        <span class="kl"><span><span class="kbd">Shift</span> + click</span><span>a range</span></span>
        <span class="kl"><span><span class="kbd">Ctrl+A</span> · <span class="kbd">Esc</span></span><span>all · none</span></span></div>`}`;
  }

  /* ---------- a pane ---------- */
  const COLS = side => [['name', 'Name'], ['size', 'Size'], ['type', 'Type'], ['mod', 'Modified']].concat(side === 'remote' ? [['perm', 'Permissions']] : []);
  function paneHTML(side) {
    const p = P[side], local = side === 'local';
    const s = RC.srv(P.remote.host), t = RC.typeOf(s), v = s.vpn && RC.vpnById(s.vpn);
    const n = p.sel.size;
    const head = local
      ? `<span class="ph-ic">${icon('laptop')}</span><span class="ph-name">${localName()}</span>`
      : `<button class="pick" id="pick" aria-haspopup="menu" aria-expanded="${menu}" style="--c:var(--c-${t})"
          title="Server: ${s.id} · ${v ? `through ${v.name} · ${v.ping} ms` : 'lab network, direct'}">${icon('server', 'srv')}${s.id}${t === 'lab' ? RC.badge('lab', 'Direct') : RC.badge(t)}${icon('chevdown', 'chev')}</button>`;
    const cr = crumbsOf(side, p.path);
    const crumbs = cr.map(([label, path], k) => {
      const last = k === cr.length - 1;
      const sep = k === 0 || (side === 'remote' && k === 1) ? '' : `<span class="sp">${local && isWin() ? '\\' : '/'}</span>`;
      return `${sep}<span class="cr${last ? ' last' : ''}"${last ? '' : ` data-path="${esc(path)}" title="Open ${esc(shown(side, path))}"`}>${esc(label)}</span>`;
    }).join('');
    const xfer = local
      ? `<button class="rbtn" data-act="up" ${n ? '' : 'disabled'} title="${n ? `Upload selected to ${P.remote.host}` : `Select files on ${localLower()} to upload`}" aria-label="Upload selected to ${P.remote.host}">${icon('upload')}</button>`
      : `<button class="rbtn" data-act="down" ${n ? '' : 'disabled'} title="${n ? 'Download selected to this computer' : `Select files on ${p.host} to download`}" aria-label="Download selected to this computer">${icon('download')}</button>`;
    const cols = COLS(side);
    const th = `<th class="ck" aria-label="Selected"></th>` + cols.map(([k, label]) =>
      `<th class="c-${k}" data-sort="${k}" title="Sort by ${label.toLowerCase()}">${label}${p.sort[0] === k ? icon(p.sort[1] > 0 ? 'chevup' : 'chevdown') : ''}</th>`).join('');
    const ed = edit && edit.side === side ? edit : null;
    const input = `<input class="ren${ed && ed.err ? ' bad' : ''}" type="text" spellcheck="false" autocomplete="off" aria-label="${ed && ed.kind === 'new' ? 'New folder name' : 'New name'}">`;
    const cells = (i, name, sel, editing) => {
      const [f, b] = i.fresh ? [0, 0] : sizeOf(side, i);
      const size = i.t === 'dir' ? (f ? fmt(b) : 'empty') : fmt(i.bytes);
      const xa = !local && !editing && i.pct ? live(P.remote.host, i.name) : null;   // the upload still writing this file
      return `<td class="ck"><span class="check${sel ? ' on' : ''}">${sel ? icon('check') : ''}</span></td>
        <td class="c-name"><span class="fname${i.hidden ? ' hid' : ''}">${icon(ICON[i.t] || 'file', ICLS(i.t))}${editing ? input : `<span class="nm">${esc(name)}</span>`}${xa
          ? `<span class="up${xa.st === 'hold' ? ' held' : ''}" title="${xa.st === 'hold' ? 'Upload paused' : 'Uploading now'} · ${xa.pct}%">${xa.st === 'hold' ? 'Paused ' : ''}${xa.pct}%<span class="bar"><i style="width:${xa.pct}%"></i></span></span>` : ''}</span></td>
        <td class="c-size"${i.t === 'dir' && f ? ` title="${files(f)}"` : ''}>${size}</td><td class="c-type">${TYPE[i.t] || 'File'}</td>
        <td class="c-mod" title="${i.date}">${when(i.date)}</td>${local ? '' : `<td class="c-perm">${i.perm}</td>`}`;
    };
    const vis = visible(side);
    let rows = vis.map(i => {
      const sel = p.sel.has(i.name), editing = ed && ed.kind === 'rename' && ed.name === i.name;
      return `<tr class="${sel ? 'sel' : ''}${p.cur === i.name ? ' cur' : ''}${editing ? ' editing' : ''}" data-n="${esc(i.name)}" aria-selected="${sel}"
        title="${esc(i.name)}${i.t === 'dir' ? ' · double-click to open' : ''}">${cells(i, i.name, sel, editing)}</tr>`;
    }).join('');
    if (ed && ed.kind === 'new') rows = `<tr class="sel editing">${cells({ t: 'dir', date: NOW, perm: 'drwxr-xr-x', fresh: true }, '', true, true)}</tr>` + rows;
    const empty = !rows ? `<div class="empty">${icon(p.filter ? 'filter' : 'folder')}${p.filter ? `Nothing here matches “${esc(p.filter)}”.` : 'This folder is empty.'}</div>` : '';
    return `<div class="pane-h">${head}<span class="actpill">Active</span><span class="crumbs" aria-label="Path">${crumbs}</span>${xfer}</div>
      ${!local && menu ? menuHTML() : ''}
      <div class="fscroll"><table class="ftable" role="grid" aria-multiselectable="true" aria-label="${esc(paneName(side))} ${esc(shown(side))}">
        <thead><tr>${th}</tr></thead><tbody>${rows}</tbody></table>${empty}</div>
      ${footHTML(side)}`;
  }
  function footHTML(side) {
    const p = P[side];
    if (edit && edit.side === side) {
      return edit.err ? `<div class="pf err">${icon('alert')}${esc(edit.err)}</div>`
        : `<div class="pf edit">${edit.kind === 'new' ? 'Name the new folder' : `Renaming ${esc(edit.name)}`}<span class="sp">·</span><span class="kbd">Enter</span> saves<span class="sp">·</span><span class="kbd">Esc</span> cancels</div>`;
    }
    const all = listing(side), shownAll = all.filter(i => p.hidden || !i.hidden), vis = visible(side);
    const hid = all.length - shownAll.length;
    const sel = totals(side, selItems(side));
    const k = diskOf(side);
    return `<div class="pf"><span>${vis.length === shownAll.length ? items(vis.length) : `${vis.length} of ${items(shownAll.length)}`}${hid && !p.hidden ? ` · ${hid} hidden` : ''}</span>
      ${sel.n ? `<span class="sp">·</span><b>${sel.n} selected</b><span>${sel.bytes ? fmt(sel.bytes) : 'empty'}</span>` : ''}
      <span class="end" title="${k.u} of ${k.t} ${k.unit} used on ${k.m}">${icon('hdd')}${k.free} ${k.unit} free on ${k.m}</span></div>`;
  }
  function menuHTML() {
    const host = P.remote.host;
    const item = s => {
      const t = RC.typeOf(s), open = OPEN.includes(s.id);
      const why = s.id === host ? 'shown' : open ? 'open' : s.state === 'on' && !s.vpn ? 'connect' : s.state === 'wait' ? 'VPN sign-in' : 'off';
      return `<button class="mi${s.id === host ? ' on' : ''}${open || why === 'connect' ? '' : ' off'}" role="menuitem" data-host="${s.id}" style="--c:var(--c-${t})">
        <span class="srv-ico">${icon('server')}</span>${s.id}${t === 'lab' ? '' : RC.badge(t)}<small>${why}</small></button>`;
    };
    return `<div class="menu" role="menu" aria-label="Choose the server">
      <div class="mh">Open sessions</div>${RC.SERVERS.filter(s => OPEN.includes(s.id)).map(item).join('')}
      <div class="mh">Other servers</div>${RC.SERVERS.filter(s => !OPEN.includes(s.id)).map(item).join('')}</div>`;
  }

  /* ---------- toolbar (acts on the active pane) ---------- */
  function renderTool() {
    const p = P[active], vis = visible(active);
    const n = vis.filter(i => p.sel.has(i.name)).length;
    const all = document.getElementById('t-all');
    const state = !n ? 'false' : n === vis.length ? 'true' : 'mixed';
    all.setAttribute('aria-checked', state);
    all.querySelector('.check').className = 'check' + (state === 'true' ? ' on' : state === 'mixed' ? ' mid' : '');
    all.querySelector('.check').innerHTML = state === 'true' ? icon('check') : state === 'mixed' ? icon('min') : '';
    all.title = `${state === 'true' ? 'Select none' : 'Select all'} in ${paneName(active)} (Ctrl+A)`;
    const busy = !!edit;
    document.getElementById('t-new').disabled = busy;
    document.getElementById('t-new').title = `New folder in ${shown(active)} (Ctrl+Shift+N)`;
    document.getElementById('t-ren').disabled = busy || p.sel.size !== 1;
    document.getElementById('t-ren').title = p.sel.size === 1 ? `Rename ${[...p.sel][0]} (F2)` : 'Rename: select one file or folder (F2)';
    document.getElementById('t-del').disabled = busy || !p.sel.size;
    document.getElementById('t-del').title = p.sel.size ? `Delete ${p.sel.size} selected (Delete key)` : 'Delete: select files or folders first';
    document.getElementById('t-ref').title = `Refresh ${paneName(active)} (F5)`;
    const hid = document.getElementById('t-hid');
    hid.classList.toggle('on', p.hidden);
    hid.setAttribute('aria-pressed', p.hidden);
    hid.title = `${p.hidden ? 'Hide' : 'Show'} hidden files in ${paneName(active)} (Ctrl+H)`;
    hid.querySelector('.ic').outerHTML = icon(p.hidden ? 'eye' : 'eyeoff');
    const filt = document.getElementById('t-filt');
    if (document.activeElement !== filt) filt.value = p.filter;
    filt.placeholder = `Filter ${paneName(active)}`;
    document.getElementById('t-clr').hidden = !p.filter;
    const sel = totals(active, vis.filter(i => p.sel.has(i.name)));
    const sum = document.getElementById('t-sum');
    sum.classList.toggle('has', !!sel.n);
    sum.innerHTML = `${icon(active === 'local' ? 'laptop' : 'server')}<span class="who">${esc(paneName(active))}</span><span class="whosep">·</span>${sel.n
      ? `<b>${sel.n} selected</b> · ${sel.bytes ? fmt(sel.bytes) : 'empty'}` : items(vis.length)}`;
  }

  /* ---------- transfer queue (short: the first 3 of the list in queue.js; all of it in Queue & history) ---------- */
  let view = 'files';   // 'files' | 'queue' (Queue & history)
  const live = (host, name) => X.NOW.find(a => a.srv === host && a.name === name && (a.st === 'run' || a.st === 'hold'));
  function queueHTML() {
    const c = X.counts(), list = X.sorted();
    const row = a => {
      const v = X.vpnOf(a.srv), size = `${a.done} of ${a.total} ${a.unit}`;
      const kind = a.st === 'run' ? 'run' : a.st === 'blocked' ? 'queued blocked' : a.st === 'wait' ? 'queued' : 'paused';
      const ic = a.st === 'run' || a.st === 'hold' ? (a.dir === 'up' ? 'upload' : 'download') : a.st === 'vpn' ? 'pause' : 'clock';
      let right, lo;
      if (a.st === 'run') {
        right = `<b>${a.pct}%</b> · <span class="qspd">${X.speedOf(a).toFixed(1)} MB/s</span><button class="iconbtn" data-act="pause" data-id="${a.id}" title="Pause ${esc(a.name)}">${icon('pause')}</button>`;
        lo = `<span class="bar"><i style="width:${a.pct}%"></i></span><span>${size} · ${X.leftOf(a)} left</span>`;
      } else if (a.st === 'hold') {
        right = `<span class="warn-t">Paused</span><button class="iconbtn" data-act="resume" data-id="${a.id}" title="Resume ${esc(a.name)}">${icon('play')}</button>`;
        lo = `<span class="bar"><i style="width:${a.pct}%"></i></span><span>${size} · continues from ${a.pct}%</span>`;
      } else if (a.st === 'vpn') {
        right = `<span class="warn-t">Paused · VPN</span>`;
        lo = `<span class="bar"><i style="width:${a.pct}%"></i></span><span>${size} · ${a.why === 'drop' && !X.R.resume ? 'resume it yourself'
          : X.needsSwitch(a) ? `waits for ${a.srv}'s own VPN login` : `resumes when ${v.name} is back`}</span>`;
      } else if (a.st === 'blocked') {
        right = `<span class="err-t">VPN login failed</span>`;
        lo = `<span>${a.total} ${a.unit} · fix ${a.srv}'s VPN login, then it starts</span>`;
      } else {
        const r = X.running()[0];
        right = 'Waiting';
        lo = `<span>${a.total} ${a.unit}${a.tar ? ' · as one tar stream' : ''} · ${X.needsSwitch(a) ? `waits for ${a.srv}'s VPN login` : r ? `after ${esc(r.name)}` : 'next'}</span>`;
      }
      return `<div class="qrow ${kind}"><span class="dir">${icon(ic)}</span>
        <span class="nm" title="${esc(a.name)} · ${a.dir === 'up' ? 'to' : 'from'} ${a.srv}">${esc(a.name)} <small>${a.dir === 'up' ? 'to' : 'from'} ${a.srv}</small></span>
        <span class="r">${right}</span><span class="lo">${lo}</span></div>`;
    };
    const more = list.length - 3;
    return `<div class="qh">${icon('swap')}Transfers<span class="sub">${c.run} running · ${c.paused} paused · ${c.waiting} waiting<span class="dt"> · ${c.done} done today</span></span>
        <a href="#queue" data-view="queue" title="Everything that is moving, and the history">${more > 0 ? `+${more} · ` : ''}Queue &amp; history${icon('arrowright')}</a></div>
      ${list.length ? list.slice(0, 3).map(row).join('') : `<div class="qnone">${icon('check')}Nothing is moving. Pick files and use the round button in a pane header.</div>`}`;
  }

  /* ---------- telemetry for transfers: disk space, memory, network (and CPU on big screens) ---------- */
  const scale = mbs => Math.min(92, mbs * 4 + 8);
  const L0 = RC.TELE.local;
  // live speed history per server: a server has traffic while a transfer to or from it runs (at first only aws-prod)
  const NET = {};
  let netK = 0;
  const flow = h => X.running().find(a => a.srv === h);
  const netOf = h => NET[h] || (NET[h] = h === 'aws-prod'
    ? { up: RC.series(L0.seed + 2, 24, scale(L0.net[1]), 10), dn: RC.series(L0.seed + 5, 24, scale(L0.net[0]), 4), now: [L0.net[1], L0.net[0]] }
    : { up: Array(24).fill(3), dn: Array(24).fill(3), now: [0, 0] });
  const settle = () => {   // after pause, resume, cancel: the speeds jump to the new state at once, then move with tick()
    X.running().forEach(a => netOf(a.srv));
    for (const [h, n] of Object.entries(NET)) {
      const a = flow(h), s = a ? X.speedOf(a) : 0;
      n.now = [a && a.dir === 'up' ? s : 0, a && a.dir === 'down' ? s : h === 'aws-prod' ? L0.net[0] : 0];
    }
  };
  const flowing = () => { const a = flow(P.remote.host); return a && a.name === 'resnet50_v2.pt'; };
  function teleHTML() {
    const host = P.remote.host, d = RC.TELE[host] || RC.TELE['aws-prod'];
    const s = RC.srv(host), v = s.vpn && RC.vpnById(s.vpn);
    const kl = diskOf('local'), kr = diskOf('remote');
    const line = (ic, who, mnt, val, pct, title) => `<div class="mline" title="${esc(title)}"><span class="who">${icon(ic)}${who}${mnt
      ? ` <span class="mnt">${mnt}</span>` : ''}</span><span class="v">${val}</span><span class="bar${pct > 85 ? ' hot' : ''}"><i style="width:${pct}%"></i></span></div>`;
    // will the selection fit on the other side?
    const other = active === 'local' ? 'remote' : 'local';
    const pick = [active, other].find(sd => totals(sd, selItems(sd)).bytes > 0);
    let fit;
    if (pick) {
      const b = totals(pick, selItems(pick)).bytes, k = pick === 'local' ? kr : kl, to = pick === 'local' ? host : localLower();
      const fb = fmt(b).replace(' ', '\u00a0');
      fit = b < k.freeBytes ? `<div class="tsub ok-t">${icon('check')}${fb} selected · fits on ${to}</div>`
        : `<div class="tsub warn-t">${icon('alert')}${fb} selected · more than ${to} has free</div>`;
    } else if (flowing()) {
      fit = `<div class="tsub ok-t">${icon('check')}resnet50_v2.pt needs 240\u00a0MB more · fits</div>`;
    } else fit = `<div class="tsub">${host} ${kr.m} is ${kr.pct}% full</div>`;
    const swap0 = /^0 /.test(d.swap) && /^0 /.test(L0.swap);
    const net = netOf(host), [up, dn] = net.now;
    return `<div class="tcard2 disk" style="--m:var(--m-disk)"><div class="th">${icon('hdd')}Disk space<span class="ctx">free</span></div>
        ${line('server', host, kr.m, `<b>${kr.free} ${kr.unit}</b>`, kr.pct, `${host} ${kr.m}: ${kr.u} of ${kr.t} ${kr.unit} used, ${kr.free} ${kr.unit} free`)}
        ${line('laptop', localName(), kl.m, `<b>${kl.free} ${kl.unit}</b>`, kl.pct, `${localName()} ${kl.m}: ${kl.u} of ${kl.t} ${kl.unit} used, ${kl.free} ${kl.unit} free`)}
        ${fit}</div>
      <div class="tcard2 mem" style="--m:var(--m-mem)"><div class="th">${icon('memory')}Memory (RAM)<span class="ctx">in use</span></div>
        ${line('server', host, '', `<b>${d.mem[0]}</b> / ${d.mem[1]} GB`, Math.round(d.mem[0] / d.mem[1] * 100), `${host}: ${d.mem[0]} of ${d.mem[1]} GB in use · swap ${d.swap}`)}
        ${line('laptop', localName(), '', `<b>${L0.mem[0]}</b> / ${L0.mem[1]} GB`, Math.round(L0.mem[0] / L0.mem[1] * 100), `${localName()}: ${L0.mem[0]} of ${L0.mem[1]} GB in use · swap ${L0.swap}`)}
        <div class="tsub">${swap0 ? 'No swap in use on either side' : `swap ${d.swap} on ${host}`}</div></div>
      <div class="tcard2 net" style="--m:var(--m-net)" title="Live speed between ${esc(localLower())} and ${host}"><div class="th">${icon('activity')}Network<span class="big">↑ ${up.toFixed(1)} MB/s</span></div>
        ${RC.spark(net.up, net.dn)}
        <div class="lg"><span><i></i>up</span><span><i class="dn"></i>down ${dn.toFixed(1)} MB/s</span></div>
        <div class="tsub">${up < 0.05 ? 'Idle · ' : ''}To ${host} ${(v ? `via ${v.name} · ${v.ping} ms` : 'on the lab network, direct · 1 ms').replace(/ (?=\S+ ms$)|(?<=\d) (?=ms)| · /g, m => m.replace(/ /g, '\u00a0'))}</div></div>
      <div class="tcard2 cpu" style="--m:var(--m-cpu)"><div class="th">${icon('cpu')}CPU<span class="ctx">busy</span></div>
        ${line('server', host, '', `<b>${d.cpu}%</b>`, d.cpu, `${host}: ${d.cores} · load ${d.load}`)}
        ${line('laptop', localName(), '', `<b>${L0.cpu}%</b>`, L0.cpu, `${localName()}: ${L0.cores}`)}
        <div class="tsub">load ${d.load} on ${host}</div></div>`;
  }
  // the network line moves a little every 2 s (only while the upload runs)
  function tick() {
    netK++;
    const wob = (s, k) => +(s + Math.sin(netK * 1.7 + k) * s * 0.05 + Math.sin(netK * 0.6 + k) * s * 0.03).toFixed(1);
    for (const [h, n] of Object.entries(NET)) {
      const a = flow(h), s = a ? wob(X.speedOf(a), h.length) : 0;
      const up = a && a.dir === 'up' ? s : 0;
      const dn = a && a.dir === 'down' ? s : h === 'aws-prod' ? +(0.6 + Math.sin(netK * 1.1) * 0.15).toFixed(1) : 0;
      n.now = [up, dn];
      n.up = n.up.slice(1).concat(up ? scale(up) : 3);
      n.dn = n.dn.slice(1).concat(dn ? scale(dn) : 3);
    }
    const run = X.running()[0], rn = run && netOf(run.srv).now[run.dir === 'up' ? 0 : 1];
    const sp = document.querySelector('#sbar .spd');
    if (sp && run) sp.textContent = `${run.pct}% · ${rn.toFixed(1)} MB/s`;
    const qs = document.querySelector('#queue .qrow.run .qspd');
    if (qs && run) qs.textContent = `${rn.toFixed(1)} MB/s`;
    const card = document.querySelector('#ftele .net');
    if (!card) return;
    const n = netOf(P.remote.host), [up, dn] = n.now;
    card.querySelector('.big').textContent = `↑ ${up.toFixed(1)} MB/s`;
    card.querySelector('.spark').outerHTML = RC.spark(n.up, n.dn);
    card.querySelector('.lg span:last-child').innerHTML = `<i class="dn"></i>down ${dn.toFixed(1)} MB/s`;
  }

  /* ---------- status bar: the same summary as on other pages, but it follows this page (pause, new uploads) ---------- */
  function sbarHTML() {
    const run = X.running()[0] || X.NOW.find(a => a.st === 'hold'), c = X.counts();
    const spd = !run ? '' : run.st === 'hold' ? `Paused at ${run.pct}%` : `${run.pct}% · ${netOf(run.srv).now[run.dir === 'up' ? 0 : 1].toFixed(1)} MB/s`;
    return `${run ? `<span class="item">${icon(run.st === 'hold' ? 'pause' : run.dir === 'up' ? 'upload' : 'download')}<b>${esc(run.name)}</b> ${run.dir === 'up' ? '→' : '←'} ${run.srv}</span>
        <span class="bar" style="width:110px"><i style="width:${run.pct}%"></i></span><span class="item spd">${spd}</span>`
        : `<span class="item">${icon('pause')}<b>No transfer running</b></span>`}<span class="sep"></span>
      <a class="item hide-s" href="#queue" data-view="queue" title="Queue &amp; history">Queued ${c.waiting} · Paused ${c.paused} · Done ${c.done}</a>
      <span class="end"><span class="item"><span class="dot on"></span>Corp OpenVPN · ${X.corpAs() === 'staging-api' ? 30 : 28} ms</span>
        <span class="item hide-s"><span class="dot wait"></span>Campus Cisco · sign in</span>
        <span class="item">${icon('lock')}Signed in · ${RC.signinDaysLeft ? RC.signinDaysLeft() : 3} days left</span></span>`;
  }

  /* ---------- delete confirm ---------- */
  function dlgHTML() {
    const side = dlg.side, local = side === 'local', host = P.remote.host;
    const items = dlg.names.map(n => byName(side, n)).filter(Boolean);
    const T = totals(side, items);
    const nf = items.length - T.dirs;
    const what = T.dirs && nf ? `${items.length} items` : T.dirs ? (T.dirs === 1 ? `the folder “${items[0].name}”` : `${T.dirs} folders`)
      : nf === 1 ? `“${items[0].name}”` : `${nf} files`;
    const btn = T.dirs && nf ? `${items.length} items` : T.dirs ? (T.dirs === 1 ? 'folder' : `${T.dirs} folders`) : nf === 1 ? 'file' : `${nf} files`;
    const li = items.slice(0, 6).map(i => {
      const [f, b] = sizeOf(side, i);
      return `<li>${icon(ICON[i.t] || 'file', ICLS(i.t))}<b>${esc(i.name)}</b><span class="sz">${fmt(b)}</span>${i.t === 'dir'
        ? `<small>${f ? `the folder and everything inside it (${files(f)}, ${fmt(b)})` : 'an empty folder'}</small>` : ''}</li>`;
    }).join('') + (items.length > 6 ? `<li class="more">and ${items.length - 6} more</li>` : '');
    return `<div class="scrim" data-act="cancel"></div>
      <div class="dialog del" role="alertdialog" aria-modal="true" aria-labelledby="del-t" aria-describedby="del-n">
        <div class="dh"><span class="dic">${icon('trash')}</span><div>
          <h2 id="del-t">${local ? `Move ${what} to the ${trashName()}?` : `Delete ${what} from ${host}?`}</h2>
          <p>${esc(shown(side))} · ${files(T.files)} · ${fmt(T.bytes)} in total</p></div></div>
        <ul>${li}</ul>
        ${local
          ? `<div class="note-warn" id="del-n">${icon('info')}<span>They go to the ${trashName()} on ${localLower()}, so you can restore them from there.</span></div>`
          : `<div class="note-err" id="del-n">${icon('alert')}<span><b>This can't be undone.</b> Files deleted on the server cannot be brought back: SFTP has no trash, and Remote Connect keeps no copy.</span></div>`}
        <div class="df"><button class="btn" data-act="cancel">Cancel</button>
          <button class="btn danger" data-act="confirm">${icon('trash')}${local ? `Move to ${trashName()}` : `Delete ${btn}`}</button></div>
      </div>`;
  }

  /* ---------- render everything from the state ---------- */
  let quiet = false;
  function render() {
    quiet = true;
    for (const side of ['local', 'remote']) {
      const p = P[side];
      const vis = new Set(visible(side).map(i => i.name));
      p.sel = new Set([...p.sel].filter(n => vis.has(n)));   // selection only holds rows you can see
      if (p.cur && !vis.has(p.cur)) p.cur = null;
      const el = document.getElementById('pane-' + side);
      const sc = el.querySelector('.fscroll');
      const top = sc ? sc.scrollTop : 0;
      el.classList.toggle('act', side === active);
      el.setAttribute('aria-label', `${paneName(side)}${side === active ? ' (active)' : ''}`);
      el.tabIndex = 0;
      el.innerHTML = paneHTML(side);
      el.querySelector('.fscroll').scrollTop = top;
    }
    document.getElementById('places').innerHTML = placesHTML();
    const fx = document.getElementById('fx');
    fx.classList.toggle('qv', view === 'queue');
    document.getElementById('xq').hidden = view !== 'queue';
    document.getElementById('queue').innerHTML = queueHTML();
    const badge = document.querySelector('.rail a[href="files.html"] .n'), all = X.counts().all;   // the rail counts what is in the queue
    if (badge) { badge.textContent = all; badge.hidden = !all; }
    document.getElementById('ftele').innerHTML = teleHTML();
    document.getElementById('sbar').innerHTML = sbarHTML();
    renderTool();
    const win = document.querySelector('.window');
    win.querySelectorAll(':scope > .scrim, :scope > .dialog.del').forEach(x => x.remove());
    if (dlg) win.insertAdjacentHTML('beforeend', dlgHTML());
    if (edit) {
      const inp = document.querySelector(`#pane-${edit.side} .ren`);
      if (inp) {
        inp.value = edit.value;
        inp.focus({ preventScroll: true });
        inp.setSelectionRange(...(edit.caret || [edit.value.length, edit.value.length]));
        inp.closest('tr').scrollIntoView({ block: 'nearest' });
      }
    }
    quiet = false;
  }

  /* ---------- actions ---------- */
  const fold = (side, n) => side === 'local' && isWin() ? n.toLowerCase() : n;
  const where = side => side === 'remote' ? ` on ${P.remote.host}` : '';
  function unstate() {   // the page left its preview state (#rename, #delete…): drop the hash without reloading
    if (!location.hash) return;
    history.replaceState(null, '', location.pathname + location.search);
    document.querySelectorAll('.pv .pvst a').forEach(a => a.classList.toggle('on', a.getAttribute('href') === '#'));
  }
  function setActive(side) { if (active !== side) { active = side; menu = false; } }
  // Queue & history takes the place of the toolbar, panes and band; '#queue' keeps it when the page reloads
  function setView(v) {
    if (v === view) return;
    view = v; edit = null; dlg = null; menu = false;
    if (v === 'queue') {
      history.replaceState(null, '', location.pathname + location.search + '#queue');
      document.querySelectorAll('.pv .pvst a').forEach(a => a.classList.toggle('on', a.getAttribute('href') === '#queue'));
    } else unstate();
    render();
    if (v === 'queue') $id('xq').focus({ preventScroll: true });
    else $id('pane-' + active).focus({ preventScroll: true });
  }
  function go(side, path) {
    if (view !== 'files') { view = 'files'; unstate(); }
    const p = P[side];
    p.path = path; p.sel = new Set(); p.anchor = p.cur = null; p.filter = '';
    setActive(side);
    render();
    const sc = document.querySelector(`#pane-${side} .fscroll`);
    if (sc) sc.scrollTop = 0;
  }
  function openItem(side, name) {
    const i = byName(side, name);
    if (!i) return;
    if (i.t === 'dir') return go(side, join(side, P[side].path, name));
    RC.toast(side === 'remote' ? `Opening ${name}: a temporary copy comes down first` : `Opening ${name} in its default app`, 'info');
  }
  function clickRow(side, name, e) {
    const p = P[side];
    setActive(side);
    const vis = visible(side).map(i => i.name);
    const add = e.ctrlKey || e.metaKey || !!e.target.closest('.ck');
    if (e.shiftKey && p.anchor && vis.includes(p.anchor)) {
      const a = vis.indexOf(p.anchor), b = vis.indexOf(name);
      if (!add) p.sel = new Set();
      vis.slice(Math.min(a, b), Math.max(a, b) + 1).forEach(n => p.sel.add(n));
    } else if (add) {
      if (p.sel.has(name)) p.sel.delete(name); else p.sel.add(name);
      p.anchor = name;
    } else {
      p.sel = new Set([name]);
      p.anchor = name;
    }
    p.cur = name;
    render();
  }
  function selectAll(toggle) {
    const p = P[active], vis = visible(active).map(i => i.name);
    const all = vis.length && vis.every(n => p.sel.has(n));
    p.sel = toggle && all ? new Set() : new Set(vis);
    p.anchor = p.sel.size ? vis[0] : null;
    render();
  }
  function clearSel() {
    const p = P[active];
    if (!p.sel.size) return false;
    p.sel = new Set(); p.anchor = null;
    render();
    return true;
  }
  function moveCursor(delta, shift, end) {
    const p = P[active], vis = visible(active).map(i => i.name);
    if (!vis.length) return;
    let k = vis.indexOf(p.cur);
    k = end != null ? (end < 0 ? vis.length - 1 : 0) : k < 0 ? (delta > 0 ? 0 : vis.length - 1) : Math.max(0, Math.min(vis.length - 1, k + delta));
    const name = vis[k];
    if (shift) {
      if (!p.anchor || !vis.includes(p.anchor)) p.anchor = p.cur && vis.includes(p.cur) ? p.cur : name;
      const a = vis.indexOf(p.anchor);
      p.sel = new Set(vis.slice(Math.min(a, k), Math.max(a, k) + 1));
    } else {
      p.sel = new Set([name]);
      p.anchor = name;
    }
    p.cur = name;
    render();
    const tr = document.querySelector(`#pane-${active} tr.cur`);
    if (tr) tr.scrollIntoView({ block: 'nearest' });
  }
  function uniqueName(side, base) {
    const names = new Set(listing(side).map(i => fold(side, i.name)));
    let n = base, k = 2;
    while (names.has(fold(side, n))) n = `${base} ${k++}`;
    return n;
  }
  function newFolder() {
    if (edit || dlg) return;
    const p = P[active], v = uniqueName(active, 'New folder');
    p.sel = new Set(); p.filter = '';
    edit = { side: active, kind: 'new', name: '', value: v, err: '', caret: [0, v.length] };
    render();
    const sc = document.querySelector(`#pane-${active} .fscroll`);
    if (sc) sc.scrollTop = 0;
  }
  function startRename() {
    const p = P[active];
    if (edit || dlg || p.sel.size !== 1) return;
    const name = [...p.sel][0], i = byName(active, name);
    const dot = i.t === 'dir' || name.lastIndexOf('.') <= 0 ? -1 : name.lastIndexOf('.');
    edit = { side: active, kind: 'rename', name, value: name, err: '', caret: [0, dot > 0 ? dot : name.length] };
    p.cur = name;
    render();
  }
  function checkName(side, v, except) {
    if (!v) return edit && edit.kind === 'new' ? 'Type a name for the new folder.' : 'The name can’t be empty.';
    if (v === '.' || v === '..') return `“${v}” can’t be used as a name.`;
    if (v.includes('/')) return 'Names can’t contain “/”.';
    if (side === 'local' && isWin() && /[\\:*?"<>|]/.test(v)) return 'Windows names can’t contain \\ : * ? " < > |';
    if (v.length > 255) return 'That name is too long (255 characters at most).';
    if (listing(side).some(i => i.name !== except && fold(side, i.name) === fold(side, v))) return `“${v}” already exists in ${shown(side)}.`;
    return '';
  }
  function rekey(side, from, to) {
    const T = treeOf(side);
    for (const k of Object.keys(T)) if (k === from || k.startsWith(from + '/')) { T[to + k.slice(from.length)] = T[k]; delete T[k]; }
  }
  function endEdit() { edit = null; render(); unstate(); document.getElementById('pane-' + active).focus({ preventScroll: true }); }
  function commitEdit() {
    if (!edit) return;
    const { side, kind, name } = edit, v = edit.value.trim(), p = P[side], L = listing(side);
    if (kind === 'rename' && v === name) return endEdit();
    const err = checkName(side, v, kind === 'rename' ? name : null);
    if (err) { edit.err = err; render(); return; }
    if (kind === 'new') {
      L.push(D(v, NOW, 0, 0));
      treeOf(side)[join(side, p.path, v)] = [];
      RC.toast(`Created the folder “${v}”${where(side)}`);
    } else {
      const i = L.find(x => x.name === name);
      if (i.t === 'dir') rekey(side, join(side, p.path, name), join(side, p.path, v));
      i.name = v;
      RC.toast(`Renamed “${name}” to “${v}”${where(side)}`);
    }
    p.sel = new Set([v]); p.anchor = p.cur = v;
    endEdit();
  }
  function askDelete() {
    const p = P[active];
    if (edit || dlg || !p.sel.size) return;
    menu = false;
    dlg = { side: active, names: visible(active).filter(i => p.sel.has(i.name)).map(i => i.name) };
    render();
    document.querySelector('.dialog.del [data-act="cancel"]').focus();
  }
  function closeDlg() { dlg = null; render(); unstate(); document.getElementById('pane-' + active).focus({ preventScroll: true }); }
  function doDelete() {
    const { side, names } = dlg, p = P[side], T = treeOf(side), L = listing(side);
    const items = names.map(n => byName(side, n)).filter(Boolean);
    const t = totals(side, items);
    for (const i of items) {
      L.splice(L.indexOf(i), 1);
      if (i.t === 'dir') rekey(side, join(side, p.path, i.name), '\u0000gone');
    }
    Object.keys(T).filter(k => k.startsWith('\u0000gone')).forEach(k => delete T[k]);
    const what = items.length === 1 ? `“${items[0].name}”` : `${items.length} items`;
    RC.toast(side === 'local' ? `Moved ${what} to the ${trashName()}` : `Deleted ${what} from ${P.remote.host} · ${fmt(t.bytes)}`);
    p.sel = new Set(); p.anchor = p.cur = null;
    closeDlg();
  }
  function transfer(dir) {
    const side = dir === 'up' ? 'local' : 'remote';
    const items = selItems(side);
    if (!items.length) return;
    const t = totals(side, items), host = P.remote.host;
    const name = items.length === 1 ? items[0].name + (items[0].t === 'dir' ? '/' : '') : `${items.length} items`;
    const into = dir === 'up' ? remoteShort(P.remote.path) : shown('local');
    const a = X.add({ dir, name, extra: items.length > 1 || t.dirs ? files(t.files) : '', host, path: into, bytes: t.bytes });
    RC.toast(`${dir === 'up' ? `Upload to ${host}` : 'Download'} ${a.st === 'run' ? 'started' : 'queued'}: ${name} · ${fmt(t.bytes)}`);
  }
  function pickServer(id) {
    const s = RC.srv(id);
    menu = false;
    if (id === P.remote.host) return render();
    if (!OPEN.includes(id) && !(s.state === 'on' && !s.vpn)) {
      render();
      return RC.toast(s.state === 'wait' ? `${id} needs the ${RC.vpnById(s.vpn).name} sign-in first (VPN page)` : `${id} isn't connected. Open it from Sessions first.`, 'warn');
    }
    if (!OPEN.includes(id)) { OPEN.push(id); RC.toast(`Opened a file session to ${id} · lab network, direct`); }
    if (edit && edit.side === 'remote') edit = null;
    P.remote = paneState('remote', RC.REMOTE_PATH[id] || `/home/${s.user}`, id);
    active = 'remote';
    render();
  }
  function toggleBookmark() {
    const host = P.remote.host, b = BOOKMARKS[host] || (BOOKMARKS[host] = []), path = P.remote.path, k = b.indexOf(path);
    if (k >= 0) { b.splice(k, 1); RC.toast(`Removed the bookmark ${remoteShort(path)}`, 'info'); }
    else { b.push(path); RC.toast(`Bookmarked ${remoteShort(path)} on ${host}`); }
    render();
  }
  function toggleHidden() { P[active].hidden = !P[active].hidden; render(); }
  function refresh() {
    const b = document.getElementById('t-ref');
    b.classList.remove('spin'); void b.offsetWidth; b.classList.add('spin');
    render();
  }

  /* ---------- events ---------- */
  const $id = id => document.getElementById(id);
  let pointer = false;
  document.addEventListener('mousedown', () => { pointer = true; setTimeout(() => { pointer = false; }, 0); }, true);
  // a click anywhere outside the name input saves it (an invalid name keeps the input open); a click outside the picker closes it
  document.addEventListener('click', e => {
    if (e.target.closest('.pv')) return;   // the preview bar (theme, platform, states) is outside the mock-up
    if (edit && !e.target.closest('.ren')) {
      e.stopPropagation(); e.preventDefault();
      commitEdit();
      return;
    }
    if (menu && !e.target.closest('.menu, #pick')) { menu = false; render(); if (!e.target.closest('.panes')) e.stopPropagation(); }
  }, true);

  const panes = document.querySelector('.panes');
  panes.addEventListener('click', e => {
    const pe = e.target.closest('.fpane');
    if (!pe || dlg) return;
    const side = pe.dataset.side, t = e.target;
    if (t.closest('.ren')) return;
    const act = t.closest('.rbtn');
    if (act) return transfer(act.dataset.act);
    if (t.closest('#pick')) { const was = menu; setActive('remote'); menu = !was; return render(); }
    const mi = t.closest('.mi');
    if (mi) return pickServer(mi.dataset.host);
    const cr = t.closest('.cr[data-path]');
    if (cr) return go(side, cr.dataset.path);
    const th = t.closest('th[data-sort]');
    if (th) {
      const p = P[side], k = th.dataset.sort;
      p.sort = p.sort[0] === k ? [k, -p.sort[1]] : [k, 1];
      setActive(side);
      return render();
    }
    const tr = t.closest('tr[data-n]');
    // a double click opens a folder (the first click already re-drew the row, so use the click count, not 'dblclick')
    if (tr && e.detail === 2 && !e.shiftKey && !e.ctrlKey && !e.metaKey && !t.closest('.ck')) return openItem(side, tr.dataset.n);
    if (tr) return clickRow(side, tr.dataset.n, e);
    if (t.closest('.fscroll')) { P[side].sel = new Set(); P[side].anchor = null; }   // empty space: select none
    setActive(side);
    render();
  });
  panes.addEventListener('focusin', e => {   // Tab into a pane makes it the active one
    const pe = e.target.closest('.fpane');
    if (pointer || !pe || edit || dlg || pe.dataset.side === active) return;
    active = pe.dataset.side;
    render();
  });
  // typing in the name input: keep its text, and say at once when a name can't be used
  document.addEventListener('input', e => {
    if (!edit || !e.target.classList.contains('ren')) return;
    const t = e.target;
    edit.value = t.value;
    edit.caret = [t.selectionStart, t.selectionEnd];
    const v = t.value.trim();
    edit.err = v ? checkName(edit.side, v, edit.kind === 'rename' ? edit.name : null) : '';
    t.classList.toggle('bad', !!edit.err);
    const pf = t.closest('.fpane').querySelector('.pf');
    if (pf) pf.outerHTML = footHTML(edit.side);
  });
  ['keyup', 'mouseup', 'select'].forEach(ev => document.addEventListener(ev, e => {
    if (edit && e.target.classList && e.target.classList.contains('ren')) edit.caret = [e.target.selectionStart, e.target.selectionEnd];
  }));

  $id('places').addEventListener('click', e => {
    if (e.target.closest('#bm')) return toggleBookmark();
    const tn = e.target.closest('[data-place]');
    if (tn) go(tn.dataset.place, tn.dataset.path);
  });
  $id('places').addEventListener('keydown', e => {
    const tv = e.target.closest('.tn[data-view]');
    if (tv && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); e.stopPropagation(); return setView(tv.dataset.view); }
    const tn = e.target.closest('[data-place]');
    if (tn && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); e.stopPropagation(); go(tn.dataset.place, tn.dataset.path); }
  });
  $id('t-all').addEventListener('click', () => selectAll(true));
  $id('t-new').addEventListener('click', newFolder);
  $id('t-ren').addEventListener('click', startRename);
  $id('t-del').addEventListener('click', askDelete);
  $id('t-ref').addEventListener('click', refresh);
  $id('t-hid').addEventListener('click', toggleHidden);
  $id('t-filt').addEventListener('input', e => { P[active].filter = e.target.value; render(); });
  $id('t-clr').addEventListener('click', () => { P[active].filter = ''; render(); $id('t-filt').focus(); });
  $id('queue').addEventListener('click', e => {
    const b = e.target.closest('button[data-act][data-id]');
    if (b) X.act(b.dataset.id, b.dataset.act);
  });
  // Places › Queue & history, the queue's header button, the status bar and the view's own Files button
  document.addEventListener('click', e => {
    const v = e.target.closest('[data-view]');
    if (!v || dlg) return;
    e.preventDefault();
    setView(v.dataset.view);
  });
  // the list changed (here, in the view, or by a new upload): the queue, status bar, places and pane badges follow
  X.on((what, a) => {
    if (what === 'cancel' && a.dir === 'up') {   // the partial file goes away on the server
      const T = FS.remote[a.srv];
      if (T) for (const L of Object.values(T)) { const k = L.findIndex(i => i.pct && i.name === a.name); if (k >= 0) L.splice(k, 1); }
    }
    settle();
    if (ready) render();
  });
  document.querySelector('.window').addEventListener('click', e => {
    const a = e.target.closest('.dialog.del [data-act], .scrim[data-act]');
    if (!a || !dlg) return;
    if (a.dataset.act === 'confirm') doDelete(); else closeDlg();
  });

  document.addEventListener('keydown', e => {
    const k = e.key, mod = e.ctrlKey || e.metaKey, t = e.target;
    if (dlg) {
      if (k === 'Escape') { e.preventDefault(); closeDlg(); }
      else if (k === 'Tab') {
        const b = [...document.querySelectorAll('.dialog.del button')], i = b.indexOf(document.activeElement);
        e.preventDefault();
        b[(i + (e.shiftKey ? -1 : 1) + b.length) % b.length].focus();
      }
      return;
    }
    if (view === 'queue') {   // the file shortcuts sleep here: Esc goes back to the files, Ctrl+F searches the history
      if (k === 'Escape' && !(t.matches && t.matches('input, textarea, select') && t.value)) { e.preventDefault(); setView('files'); }
      else if (mod && k.toLowerCase() === 'f') { e.preventDefault(); X.search().focus(); }
      return;
    }
    if (t.classList && t.classList.contains('ren')) {
      if (k === 'Enter' || k === 'Tab') { e.preventDefault(); commitEdit(); }
      else if (k === 'Escape') { e.preventDefault(); endEdit(); }
      return;
    }
    if (menu && k === 'Escape') { menu = false; render(); $id('pick').focus(); return; }
    if (t.id === 't-filt') {
      if (k === 'Escape') { e.preventDefault(); if (t.value) { P[active].filter = ''; t.value = ''; render(); } else t.blur(); }
      else if (k === 'Enter' || k === 'ArrowDown') { e.preventDefault(); $id('pane-' + active).focus({ preventScroll: true }); if (k === 'ArrowDown') moveCursor(1, false); }
      return;
    }
    if (t.matches && t.matches('input, textarea, select, [contenteditable="true"]')) return;
    if (edit) return;
    const lk = k.length === 1 ? k.toLowerCase() : k;
    const onBtn = t.closest && t.closest('button, a[href], [role="button"]');
    if (mod && lk === 'a') { e.preventDefault(); selectAll(false); }
    else if (mod && e.shiftKey && lk === 'n') { e.preventDefault(); newFolder(); }
    else if (mod && lk === 'h') { e.preventDefault(); toggleHidden(); }
    else if (mod && lk === 'f') { e.preventDefault(); $id('t-filt').focus(); }
    else if (k === 'F5' || (mod && lk === 'r')) { e.preventDefault(); refresh(); }
    else if (mod || e.altKey) return;
    else if (k === 'Escape') { if (clearSel()) e.preventDefault(); }
    else if (k === 'F2') { e.preventDefault(); startRename(); }
    else if (k === 'Delete') { e.preventDefault(); askDelete(); }
    else if (k === 'ArrowDown' || k === 'ArrowUp') { e.preventDefault(); moveCursor(k === 'ArrowDown' ? 1 : -1, e.shiftKey); }
    else if (k === 'Home' || k === 'End') { e.preventDefault(); moveCursor(0, e.shiftKey, k === 'End' ? -1 : 0); }
    else if (onBtn) return;
    else if (k === 'Enter') { if (P[active].cur) openItem(active, P[active].cur); }
    else if (k === ' ') {
      const p = P[active];
      if (!p.cur) return;
      e.preventDefault();
      if (p.sel.has(p.cur)) p.sel.delete(p.cur); else p.sel.add(p.cur);
      p.anchor = p.cur;
      render();
    } else if (k === 'Backspace') {
      const par = parentOf(active, P[active].path);
      if (par != null) { e.preventDefault(); go(active, par); }
    }
  });

  /* ---------- states and re-renders ---------- */
  let ready = false;
  document.addEventListener('rc:render', () => {   // theme or platform switched in the preview bar
    if (osKey() !== lastOs) {
      lastOs = osKey();
      const old = P.local, same = /lab-weights$/.test(old.path);
      P.local = paneState('local', LW());
      if (same) Object.assign(P.local, { sel: old.sel, anchor: old.anchor, cur: old.cur, hidden: old.hidden, sort: old.sort, filter: old.filter });
      if (edit && edit.side === 'local') edit = null;
      if (dlg && dlg.side === 'local') dlg = null;
    }
    if (ready) render();
  });
  document.addEventListener('rc:ready', () => {
    const st = RC.state(), R = P.remote;
    X.mount($id('xq'));
    if (st === 'queue') view = 'queue';
    if (st === 'rename') {
      R.sel = new Set(['train.py']); R.anchor = R.cur = 'train.py';
      edit = { side: 'remote', kind: 'rename', name: 'train.py', value: 'train_v2.py', err: '', caret: [8, 8] };
    } else if (st === 'newfolder') {
      active = 'local';
      edit = { side: 'local', kind: 'new', name: '', value: 'New folder', err: '', caret: [0, 10] };
    } else if (st === 'delete') {
      R.sel = new Set(['checkpoints', 'logs']); R.anchor = 'checkpoints'; R.cur = 'logs';
      dlg = { side: 'remote', names: ['checkpoints', 'logs'] };
    } else {
      R.sel = new Set(['resnet50_v2.pt', 'config.json', 'train.py']); R.anchor = 'resnet50_v2.pt'; R.cur = 'train.py';
    }
    ready = true;
    render();
    if (dlg) document.querySelector('.dialog.del [data-act="cancel"]').focus();
    else if (view === 'queue') $id('xq').focus({ preventScroll: true });
    else if (!edit) $id('pane-' + active).focus({ preventScroll: true });
    setTimeout(() => setInterval(tick, 2000), 2500);
  });
})();
