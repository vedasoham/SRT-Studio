/* Remote Connect — fused template v2: transfers, part of the Files page (files.html). There is no Transfers page any more.
   One list feeds three places: the short queue under the panes, the status bar, and the Queue & history view
   (files.html#queue): what is moving now (it keeps going after you leave Files) and a history to search and retry from.
   The rules are set in Settings › Files & transfers and kept in localStorage (rc-xfer-rules); this view only shows them.
   Corp OpenVPN holds one login at a time: a transfer for another server behind it waits for that server's own login.
   files.js reads RC.xfer: the list, its counts, actions (add, pause, resume, cancel…) and mount(), which draws the view. */
(() => {
  const RC = window.RC;
  if (!RC || document.body.dataset.page !== 'files') return;
  const { icon, esc, srv } = RC;
  const vpnOf = id => { const s = srv(id); return s.vpn ? RC.vpnById(s.vpn) : null; };
  const colour = id => `var(--c-${RC.typeOf(srv(id))})`;
  const pad = n => String(n).padStart(2, '0');
  const hhmm = () => { const d = RC.now(); return `${pad(d.getHours())}:${pad(d.getMinutes())}`; };

  /* ---------- the rules, from Settings › Files & transfers ---------- */
  const R = { bg: true, resume: true, sha: true, limit: false, lim: 10, at: 1, keep: 90 };
  try { Object.assign(R, JSON.parse(RC.store.get('rc-xfer-rules') || '{}')); } catch { /* keep the defaults */ }
  const keptText = () => R.keep ? (R.keep === 365 ? '1 year' : R.keep + ' days') : '';

  /* ---------- what is moving now, and what moved before ---------- */
  let corpAs = 'aws-prod';   // whose VPN login Corp OpenVPN is signed in with
  let seq = 1;
  const NOW = [
    { id: 'a1', st: 'run', n: 1, dir: 'up', name: 'resnet50_v2.pt', srv: 'aws-prod', path: '~/models', pct: 37, done: 142, total: 382.5, unit: 'MB', speed: 18.6, left: '12 s' },
    { id: 'a2', st: 'vpn', why: 'drop', dir: 'down', name: 'db_dump_dec16.sql.gz', srv: 'staging-api', path: '/var/backups/pg', pct: 61, done: 1.3, total: 2.1, unit: 'GB', speed: 9.8, left: '1 min 24 s' },
    { id: 'a3', st: 'wait', dir: 'up', name: 'dataset_v1/', extra: '1,532 files', srv: 'lab-gpu-01', path: '~/runs/data', pct: 0, done: 0, total: 4.8, unit: 'GB', speed: 11.2, left: '7 min', tar: true },
  ];
  const HIST = [
    { id: 'h1', d: 0, t: '18:22', dir: 'down', name: 'logs.tar.gz', srv: 'lab-gpu-01', size: '96 MB', took: '4 s', res: 'ok', note: 'SHA-256 matches' },
    { id: 'h2', d: 0, t: '17:58', dir: 'up', name: 'sweep_configs/', extra: '214 files', srv: 'hpc-cluster', size: '3.1 MB', took: '2 s', res: 'ok', note: 'sent as one tar stream' },
    { id: 'h3', d: 0, t: '17:24', dir: 'up', name: 'train.py', srv: 'lab-gpu-02', size: '9.6 KB', took: '< 1 s', res: 'ok' },
    { id: 'h4', d: 0, t: '10:02', dir: 'down', name: 'metrics.json', srv: 'aws-prod', size: '412 KB', took: '< 1 s', res: 'ok' },
    { id: 'h5', d: 1, t: '21:04', dir: 'up', name: 'pg_hba.conf', srv: 'client-db', path: '/etc/postgresql/16/main', size: '4.6 KB', took: '—', res: 'fail', note: 'wrong VPN password', full: "Client Fortinet refused ops-me's VPN password" },
    { id: 'h6', d: 1, t: '18:30', dir: 'up', name: 'vit_base.pt', srv: 'lab-gpu-02', size: '330 MB', took: '14 s', res: 'ok' },
    { id: 'h10', d: 1, t: '16:20', dir: 'up', name: 'config.json', srv: 'aws-prod', size: '1.8 KB', took: '< 1 s', res: 'ok', note: 'new batch size' },
    { id: 'h7', d: 1, t: '11:02', dir: 'down', name: 'results_dec15/', extra: '38 files', srv: 'hpc-cluster', size: '1.2 GB', took: '51 s', res: 'ok' },
    { id: 'h11', d: 3, t: '18:32', dir: 'down', name: 'logs/', extra: '1,204 files', srv: 'lab-gpu-01', size: '640 MB', took: '31 s', res: 'ok', note: 'sent as one tar stream' },
    { id: 'h9', d: 3, t: '11:20', dir: 'down', name: 'api.log', srv: 'aws-prod', size: '18 MB', took: '2 s', res: 'ok' },
    { id: 'h8', d: 3, t: '10:16', dir: 'up', name: 'model_v3.onnx', srv: 'aws-prod', size: '1.4 GB', took: '1 min 52 s', res: 'ok', note: 'resumed after a VPN drop', full: 'Corp OpenVPN dropped at 61 %; the upload resumed by itself when it was back, and nothing was sent twice' },
  ];
  const DAYS = ['Today · Thursday, Dec 17', 'Yesterday · Wednesday, Dec 16', 'Tuesday, Dec 15', 'Monday, Dec 14'];
  let hseq = HIST.length, aseq = NOW.length;

  const ORDER = { run: 0, hold: 1, vpn: 1, wait: 2, blocked: 2 };
  const sorted = () => NOW.slice().sort((x, y) => ORDER[x.st] - ORDER[y.st]);
  const running = () => NOW.filter(a => a.st === 'run');
  const limited = a => R.limit && R.lim < a.speed;
  const speedOf = a => (limited(a) ? R.lim : a.speed);
  const leftOf = a => {
    if (a.left && !limited(a)) return a.left;
    const s = Math.max(1, Math.round((a.total - a.done) * (a.unit === 'GB' ? 1024 : a.unit === 'KB' ? 1 / 1024 : 1) / speedOf(a)));
    return s < 60 ? `${s} s` : `${s / 60 | 0} min ${s % 60} s`;
  };
  // a server behind the same VPN as the login Corp OpenVPN holds now, but not that server: it has to wait for its own login
  const needsSwitch = a => { const v = vpnOf(a.srv); return !!v && v === vpnOf(corpAs) && a.srv !== corpAs; };
  const counts = () => {
    const c = (...s) => NOW.filter(a => s.includes(a.st)).length;
    return { all: NOW.length, run: c('run'), paused: c('hold', 'vpn'), waiting: c('wait', 'blocked'),
      done: HIST.filter(h => h.d === 0 && h.res === 'ok').length };
  };

  const subs = [];
  const changed = (what, a) => { subs.forEach(f => f(what, a)); draw(); };

  /* ---------- actions ---------- */
  function trim(keep, quiet) {   // more running than the rule allows: the newest ones wait again
    let run = running().sort((x, y) => y.n - x.n);
    while (run.length > R.at) {
      const x = run.find(a => a !== keep);
      if (!x) break;
      x.st = 'wait';
      run = run.filter(a => a !== x);
      if (!quiet) RC.toast(`${x.name} waits again: ${R.at} at a time`, 'info');
    }
  }
  function fill(quiet) {   // a place is free: the next one in line starts
    for (const a of NOW) {
      if (running().length >= R.at) break;
      if (a.st !== 'wait' || needsSwitch(a)) continue;
      a.st = 'run'; a.n = ++seq;
      if (!a.pct) { a.pct = 1; a.done = +(a.total / 100).toFixed(2); }
      if (!quiet) RC.toast(`${a.name} started`);
    }
  }
  function cancel(a) {
    NOW.splice(NOW.indexOf(a), 1);
    HIST.unshift({ id: 'h' + (++hseq), d: 0, t: hhmm(), dir: a.dir, name: a.name, extra: a.extra, srv: a.srv, size: `${a.total} ${a.unit}`,
      took: '—', res: 'cancel', note: a.pct ? `by you at ${a.pct} % · the partial file was removed` : 'by you before it started' });
    RC.toast(`Cancelled ${a.name}`, 'info');
    fill();
  }
  function switchTo(a) {
    const v = vpnOf(a.srv);
    NOW.forEach(x => { if (x !== a && x.st === 'run' && vpnOf(x.srv) === v) { x.st = 'vpn'; x.why = 'switch'; } });
    corpAs = a.srv;
    Object.assign(a, { asking: false, st: 'run', n: ++seq, why: null });
    trim(a);
    fill();
    RC.toast(`${v.name} now uses ${srv(a.srv).vpnId} · ${a.name} continues from ${a.pct} %`);
  }
  function act(id, what) {
    const a = NOW.find(x => x.id === id);
    if (!a) return;
    if (what === 'pause') { a.st = 'hold'; RC.toast(`Paused ${a.name} · it continues from ${a.pct} %`, 'info'); fill(); }
    else if (what === 'resume') { Object.assign(a, { st: 'run', n: ++seq }); trim(a); RC.toast(`${a.name} continues from ${a.pct} %`); }
    else if (what === 'cancel') cancel(a);
    else if (what === 'ask') {
      if (!needsSwitch(a)) { Object.assign(a, { st: 'run', n: ++seq, why: null }); trim(a); RC.toast(`${a.name} continues from ${a.pct} %`); }
      else a.asking = true;
    } else if (what === 'noask') a.asking = false;
    else if (what === 'switch') switchTo(a);
    changed(what, a);
  }
  // a new upload or download from the pane buttons: it waits in line, or starts if a place is free
  function add({ dir, name, extra, host, path, bytes }) {
    const u = bytes >= 1024 ** 3 ? 'GB' : bytes >= 1024 ** 2 ? 'MB' : 'KB';
    const total = Math.max(0.1, +(bytes / 1024 ** { KB: 1, MB: 2, GB: 3 }[u]).toFixed(1));
    const a = { id: 'a' + (++aseq), st: 'wait', dir, name, extra, srv: host, path, pct: 0, done: 0, total, unit: u, speed: vpnOf(host) ? 9.8 : 11.2, left: '' };
    NOW.push(a);
    fill(true);
    changed('add', a);
    return a;
  }
  function retry(id) {
    const h = HIST.find(x => x.id === id);
    if (!h) return;
    h.res = 'again';
    NOW.push({ id: 'a' + (++aseq), st: 'blocked', dir: h.dir, name: h.name, srv: h.srv, path: h.path, pct: 0, done: 0, total: 4.6, unit: 'KB', speed: 9.8 });
    RC.toast(`${h.name} is back in line · it starts once Client Fortinet connects`, 'info');
    changed('retry', h);
  }
  function clearHistory() {
    HIST.length = 0;
    RC.toast('History cleared');
    changed('clear');
  }
  trim(null, true);   // the rules may allow fewer or more at a time than the sample list has running
  fill(true);

  /* ---------- the Queue & history view ---------- */
  let root = null;
  const $ = s => root.querySelector(s);
  const HF = { q: '', res: 'all' };
  const btn = (act, ic, label, cls = '') => `<button class="btn sm ${cls}" data-act="${act}">${ic ? icon(ic) : ''}${label}</button>`;
  function askPanel(a) {
    const v = vpnOf(a.srv), others = NOW.filter(x => x !== a && x.st === 'run' && vpnOf(x.srv) === v).map(x => x.name);
    const what = [`${corpAs}'s terminal`].concat(others).join(' and ');
    return `<div class="ask"><div class="note-warn">${icon('alert')}<span>${v.name} is signed in with ${corpAs}'s login (${srv(corpAs).vpnId}) now. Resuming switches it to ${a.srv}'s own login (${srv(a.srv).vpnId}); ${what} pause until it switches back.</span></div>
      ${btn('switch', 'sync', 'Switch and resume', 'primary')}${btn('noask', '', 'Not now', 'ghost')}</div>`;
  }
  function arow(a) {
    const v = vpnOf(a.srv), size = `${a.done} of ${a.total} ${a.unit}`;
    const to = `${a.dir === 'up' ? 'to' : 'from'} ${a.srv} · ${a.path} · ${v ? `through ${v.name} as ${srv(a.srv).vpnId}` : 'lab network'}`;
    let cls = (a.dir === 'down' ? 'down' : 'up') + (a.st === 'run' ? ' run' : ''), ic = a.dir === 'up' ? 'upload' : 'download', nums, state = '', acts;
    if (a.st === 'run') {
      nums = `<b>${a.pct} %</b> · ${size} · ${limited(a) ? R.lim + ' MB/s (limit)' : a.speed + ' MB/s'} · ${leftOf(a)} left`;
      state = `<span class="state">${icon(R.sha ? 'shieldcheck' : 'shield')}<span>${R.sha ? 'Checked with SHA-256 on both sides when it ends' : 'Not checked after copying: Verify checksums is off in Settings'}</span></span>`;
      acts = btn('pause', 'pause', 'Pause') + btn('cancel', 'x', 'Cancel');
    } else if (a.st === 'hold') {
      cls += ' paused'; ic = 'pause';
      nums = `<b>${a.pct} %</b> · ${size}`;
      state = `<span class="state">${icon('pause')}<b>Paused by you</b><span class="mt">· it continues from ${a.pct} %, nothing is sent twice</span></span>`;
      acts = btn('resume', 'play', 'Resume') + btn('cancel', 'x', 'Cancel');
    } else if (a.st === 'vpn') {
      cls += ' paused'; ic = 'pause';
      nums = `<b>${a.pct} %</b> · ${size} kept`;
      const busy = a.why === 'drop' && R.resume && needsSwitch(a);   // the VPN is back, but signed in for another server
      const head = a.why === 'drop' ? (!R.resume ? 'Stopped: VPN dropped — resume it yourself'
          : busy ? `Paused: VPN dropped — ${v.name} is back, but with ${corpAs}'s login` : `Paused: VPN dropped — resumes when ${v.name} is back`)
        : `Paused: ${v.name} now uses ${corpAs}'s login — resumes when it is back for ${a.srv}`;
      const tail = a.why === 'drop' ? (busy ? `· it waits for ${a.srv}'s own login · since Dec 16, 22:47` : '· since Dec 16, 22:47') : '';
      state = `<span class="state warn-t">${icon('alert')}<b>${head}</b><span class="mt">${tail}</span></span>`;
      acts = btn('ask', 'play', 'Resume now') + btn('cancel', 'x', 'Cancel');
    } else if (a.st === 'wait') {
      cls += ' queued'; ic = 'clock';
      const r = running()[0];
      nums = '';
      const why = needsSwitch(a) ? `waits for ${a.srv}'s own login on ${v.name}` : `starts when ${r ? esc(r.name) + ' is done' : 'a place is free'} (${R.at} at a time)`;
      state = `<span class="state">${icon('clock')}<span>Waiting · ${why} · ${a.total} ${a.unit}${a.tar ? ' as one tar stream' : ''}</span></span>`;
      acts = btn('cancel', 'x', 'Cancel');
    } else {
      cls += ' queued'; ic = 'clock';
      nums = '';
      state = `<span class="state err-t">${icon('alert')}<span>Waiting for ${v ? v.name : 'the VPN'}: ${a.srv}'s VPN login failed · fix it in <a class="link" href="tunnels.html">VPN &amp; logs</a></span></span>`;
      acts = btn('cancel', 'x', 'Cancel');
    }
    return `<div class="arow ${cls}" data-id="${a.id}"><span class="di">${icon(ic)}</span><div class="mid">
      <div class="top"><b>${esc(a.name)}</b>${a.extra ? `<small class="ex">${a.extra}</small>` : ''}<small>${to}</small></div>
      ${nums ? `<div class="prog"><span class="bar"><i style="width:${a.pct}%"></i></span><span class="nums">${nums}</span></div>` : ''}${state}</div>
      <div class="acts">${a.asking ? '' : acts}</div>${a.asking ? askPanel(a) : ''}</div>`;
  }
  function rulesHTML() {
    const chip = (ic, text, cls = '') => `<span class="rl ${cls}">${icon(ic)}${text}</span>`;
    return chip('list', `${R.at} at a time`)
      + chip(R.resume ? 'sync' : 'pause', R.resume ? 'Resumes after a VPN drop' : 'Stops at a VPN drop', R.resume ? 'o2' : 'o2 off')
      + chip(R.sha ? 'shieldcheck' : 'shield', R.sha ? 'SHA-256 check' : 'No checksum', R.sha ? 'o3' : 'o3 off')
      + chip('gauge', R.limit ? `${R.lim} MB/s limit` : 'No speed limit', 'o4');
  }
  function drawNow() {
    const c = counts();
    $('#xq-now').innerHTML = NOW.length ? sorted().map(arow).join('')
      : '<div class="nowempty">Nothing is moving right now. Pick files and use the round upload or download button in a pane header.</div>';
    $('#xq-n').textContent = c.all;
    $('#xq-nsub').textContent = R.bg ? 'they keep going while you work elsewhere' : 'they stop when you leave Files (Settings)';
    $('#xq-sum').innerHTML = `<span class="dot ${c.run ? 'on' : 'off'}"></span><b>${c.run}</b> running · <b>${c.paused}</b> paused · <b>${c.waiting}</b> waiting<span class="dt"> · <b>${c.done}</b> done today</span>`;
    $('#xq-rules').innerHTML = rulesHTML();
  }

  /* history */
  const hl = s => {
    const q = HF.q.trim();
    if (!q) return esc(s);
    const lo = s.toLowerCase(), ql = q.toLowerCase();
    let out = '', i = 0, j;
    while ((j = lo.indexOf(ql, i)) >= 0) { out += esc(s.slice(i, j)) + `<mark>${esc(s.slice(j, j + q.length))}</mark>`; i = j + q.length; }
    return out + esc(s.slice(i));
  };
  const failed = h => h.res === 'fail' || h.res === 'again';
  const hit = h => !HF.q.trim() || `${h.name} ${h.extra || ''} ${h.srv} ${h.note || ''} ${h.full || ''}`.toLowerCase().includes(HF.q.trim().toLowerCase());
  const tip = h => (h.full || h.note ? ` title="${esc(h.full || h.note)}"` : '');
  const RES = {
    ok: h => `<span class="res ok-t"${tip(h)}>${icon('check')}<b>Done</b>${h.note ? `<small>· ${esc(h.note)}</small>` : ''}</span>`,
    fail: h => `<span class="res err-t"${tip(h)}>${icon('x')}<b>Failed</b><small>· ${esc(h.note)}</small></span>`,
    again: () => `<span class="res warn-t" title="Waits for Client Fortinet to connect with client-db's VPN login">${icon('clock')}<b>In line again</b><small>· waits for VPN</small></span>`,
    cancel: h => `<span class="res cancel"${tip(h)}>${icon('x')}<b>Cancelled</b><small>· ${esc(h.note)}</small></span>`,
  };
  const hrow = h => `<div class="hrow" data-id="${h.id}"><span class="t">${h.t}</span>
    <span class="f"><span class="dirb ${h.dir}" title="${h.dir === 'up' ? 'Upload' : 'Download'}">${icon(h.dir === 'up' ? 'upload' : 'download')}</span><span class="nm">${hl(h.name)}</span>${h.extra ? `<small>${h.extra}</small>` : ''}</span>
    <span class="s" style="--c:${colour(h.srv)}"><span class="sq"></span><span>${hl(h.srv)}</span></span>
    <span class="n r size">${h.size}</span><span class="n r took">${h.took}</span>${RES[h.res](h)}
    <span class="a">${h.res === 'fail' ? `<button class="btn sm" data-retry="${h.id}">${icon('refresh')}Retry</button>` : ''}</span></div>`;
  let clearArm = 0;
  function drawHist() {
    const base = HIST.filter(hit), list = base.filter(h => HF.res === 'all' || (HF.res === 'ok' ? h.res === 'ok' : failed(h)));
    $('#xq-seg').innerHTML = [['all', 'All', base.length], ['ok', 'Done', base.filter(h => h.res === 'ok').length], ['fail', 'Failed', base.filter(failed).length]]
      .map(([k, l, n]) => `<span class="${k}${HF.res === k ? ' on' : ''}" data-res="${k}" role="button" tabindex="0" aria-pressed="${HF.res === k}">${l}<span class="n">${n}</span></span>`).join('');
    let h = '', d = -1;
    for (const x of list) {
      if (x.d !== d) { d = x.d; const c = list.filter(y => y.d === d).length; h += `<div class="hday">${DAYS[d]}<small>${c} ${c === 1 ? 'transfer' : 'transfers'}</small></div>`; }
      h += hrow(x);
    }
    $('#xq-list').innerHTML = h || (HIST.length ? `<div class="hempty">${icon('search')}<span>No transfers match.</span></div>`
      : `<div class="hempty">${icon('history')}<span>The history is empty. Finished transfers appear here.</span></div>`);
    const kept = keptText();
    $('#xq-hsub').textContent = kept ? `every transfer of the last ${R.keep === 365 ? 'year' : kept}` : 'every transfer, until you clear it';
    $('#xq-foot').innerHTML = `<span>Showing <b>${list.length}</b> of ${HIST.length}</span><span class="opt">${icon('clock')}${kept ? 'Kept ' + kept : 'Kept until you clear it'}</span>
      <span class="opt">${icon('lock')}Names, sizes and times only, never file contents</span>
      <span class="end"><button class="btn sm ${clearArm ? 'danger' : 'ghost'}" id="xq-clear"${HIST.length ? '' : ' disabled'}>${icon('trash')}${clearArm ? `Click again to clear ${HIST.length}` : 'Clear history'}</button></span>`;
  }
  function draw() { if (root) { drawNow(); drawHist(); } }

  function mount(el) {
    root = el;
    el.innerHTML = `<div class="qtool" role="toolbar" aria-label="Queue and history">
        <button class="btn ghost" data-view="files" title="Back to the files (Esc)">${icon('arrowleft')}<span class="lbl">Files</span></button>
        <span class="tsep"></span>
        <span class="qt">${icon('swap')}Queue &amp; history</span>
        <span class="qsum" id="xq-sum" aria-live="polite"></span>
        <span class="grow"></span>
        <span class="qrules" id="xq-rules" title="The rules for every transfer"></span>
        <a class="btn ghost" href="settings.html#files" title="Change the rules in Settings › Files &amp; transfers">${icon('sliders')}<span class="lbl">Rules</span></a>
      </div>
      <section class="box now" aria-label="Running, paused and waiting transfers">
        <div class="hd"><h2>${icon('swap')}Now<span class="count" id="xq-n"></span></h2><span class="sub" id="xq-nsub"></span></div>
        <div id="xq-now"></div>
      </section>
      <section class="box hist" aria-label="History">
        <div class="hd"><h2>${icon('history')}History</h2><span class="sub" id="xq-hsub"></span>
          <span class="end">
            <label class="srch">${icon('search')}<input class="inp" id="xq-q" type="search" placeholder="Search the history" aria-label="Search the history"></label>
            <span class="seg" id="xq-seg" role="group" aria-label="Result"></span>
          </span>
        </div>
        <div class="hcols" aria-hidden="true"><span>When</span><span>File</span><span>Server</span><span class="r size">Size</span><span class="r took">Took</span><span>Result</span><span></span></div>
        <div class="hlist" id="xq-list"></div>
        <div class="hfoot" id="xq-foot"></div>
      </section>`;
    el.addEventListener('click', e => {
      const b = e.target.closest('.arow button[data-act]');
      if (b) return act(b.closest('.arow').dataset.id, b.dataset.act);
      const r = e.target.closest('[data-retry]');
      if (r) return retry(r.dataset.retry);
      const s = e.target.closest('#xq-seg [data-res]');
      if (s) { HF.res = s.dataset.res; drawHist(); $(`[data-res="${HF.res}"]`).focus({ preventScroll: true }); return; }
      if (e.target.closest('#xq-clear')) {
        if (!HIST.length) return;
        if (!clearArm) { clearArm = setTimeout(() => { clearArm = 0; drawHist(); }, 4000); return drawHist(); }
        clearTimeout(clearArm);
        clearArm = 0;
        clearHistory();
      }
    });
    el.addEventListener('keydown', e => {
      if ((e.key === 'Enter' || e.key === ' ') && e.target.matches('[data-res]')) { e.preventDefault(); e.target.click(); }
    });
    $('#xq-q').addEventListener('input', e => { HF.q = e.target.value; drawHist(); });
    draw();
  }

  RC.xfer = {
    NOW, HIST, R, sorted, running, counts, speedOf, leftOf, needsSwitch, vpnOf,
    corpAs: () => corpAs, act, add, mount,
    on: f => subs.push(f),
    search: () => root && $('#xq-q'),
  };
})();
