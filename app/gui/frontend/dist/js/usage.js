'use strict';
// The usage chart on the Servers page (section 5.8, requirement U2): time connected to a server per
// day (each session from login to disconnect), week and month (per day) or year (per month), with
// arrows to earlier periods, totals, and the same numbers as a table.
(() => {
  const { api, h, icon } = RC;
  const U = RC.usage = {};
  const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  const MONTH = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
  const WD = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
  const NOUN = { day: 'day', week: 'week', month: 'month', year: 'year' };
  const THIS = { day: 'Today', week: 'This week', month: 'This month', year: 'This year' };
  const PREV = { day: 'Day before', week: 'Week before', month: 'Month before', year: 'Year before' };
  const END = { closed: 'you closed it', dropped: 'the link dropped', locked: 'the app locked', quit: 'the app quit', failed: 'it didn\'t start' };
  const state = { p: 'week', ref: null, table: false }; // kept while the app runs, for every server
  const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', '\'': '&#39;' }[c]));

  // ---- periods, in local time; weeks start on Monday
  const day0 = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate());
  const addDays = (d, n) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
  const wd = (d) => (d.getDay() + 6) % 7;
  function span(p, ref) {
    const d = day0(ref);
    if (p === 'day') return [d, addDays(d, 1)];
    if (p === 'week') { const a = addDays(d, -wd(d)); return [a, addDays(a, 7)]; }
    if (p === 'month') return [new Date(d.getFullYear(), d.getMonth(), 1), new Date(d.getFullYear(), d.getMonth() + 1, 1)];
    return [new Date(d.getFullYear(), 0, 1), new Date(d.getFullYear() + 1, 0, 1)];
  }
  function step(p, ref, k) {
    const d = day0(ref);
    if (p === 'day') return addDays(d, k);
    if (p === 'week') return addDays(d, 7 * k);
    if (p === 'month') return new Date(d.getFullYear(), d.getMonth() + k, 1);
    return new Date(d.getFullYear() + k, 0, 1);
  }
  const holds = (p, ref, t) => { const [a, b] = span(p, ref); return t >= a.getTime() && t < b.getTime(); };
  function label(p, ref) {
    const [a, b0] = span(p, ref);
    const b = addDays(b0, -1);
    if (p === 'day') return `${WD[wd(a)]}, ${MON[a.getMonth()]} ${a.getDate()}, ${a.getFullYear()}`;
    if (p === 'week') {
      if (a.getFullYear() !== b.getFullYear()) return `${MON[a.getMonth()]} ${a.getDate()}, ${a.getFullYear()} – ${MON[b.getMonth()]} ${b.getDate()}, ${b.getFullYear()}`;
      if (a.getMonth() !== b.getMonth()) return `${MON[a.getMonth()]} ${a.getDate()} – ${MON[b.getMonth()]} ${b.getDate()}, ${a.getFullYear()}`;
      return `${MON[a.getMonth()]} ${a.getDate()} – ${b.getDate()}, ${a.getFullYear()}`;
    }
    return p === 'month' ? `${MONTH[a.getMonth()]} ${a.getFullYear()}` : String(a.getFullYear());
  }
  const dayLong = (d) => `${WD[wd(d)]}, ${MON[d.getMonth()]} ${d.getDate()}`;
  const clock = (ms) => new Date(ms).toTimeString().slice(0, 5);
  const shortWhen = (ms) => { const d = new Date(ms); return `${MON[d.getMonth()]} ${d.getDate()} ${clock(ms)}`; };
  // durations from minutes
  function dur(min) {
    min = Math.round(min);
    if (min < 1) return '0 min';
    if (min < 60) return `${min} min`;
    const hh = Math.floor(min / 60), mm = min % 60;
    return mm ? `${hh} h ${mm} min` : `${hh} h`;
  }
  const durH = (min) => (min < 60 ? dur(min) : `${Math.round(min / 6) / 10} h`);
  const overlap = (s, a, b) => Math.max(0, Math.min(s.ended, b) - Math.max(s.started, a)) / 60000;

  // ---- the model for one period
  function model(srv, v, prev, p, ref) {
    const [A, B] = span(p, ref);
    const a = A.getTime(), b = B.getTime(), now = v.now;
    const list = v.sessions.filter((s) => s.ended > a && s.started < b);
    const buckets = [];
    if (p === 'week' || p === 'month') {
      for (let d = A; d < B; d = addDays(d, 1)) {
        const x = d.getTime(), y = addDays(d, 1).getTime();
        const ss = list.filter((s) => s.ended > x && s.started < y);
        buckets.push({ a: x, b: y, d, ss, v: x > now || y <= v.added ? null : ss.reduce((t, s) => t + overlap(s, x, y), 0),
          fut: x > now, pre: y <= v.added, today: now >= x && now < y });
      }
    } else if (p === 'year') {
      for (let m = 0; m < 12; m++) {
        const x = new Date(A.getFullYear(), m, 1).getTime(), y = new Date(A.getFullYear(), m + 1, 1).getTime();
        const ss = list.filter((s) => s.ended > x && s.started < y);
        buckets.push({ a: x, b: y, m, y: A.getFullYear(), ss, v: x > now || y <= v.added ? null : ss.reduce((t, s) => t + overlap(s, x, y), 0),
          fut: x > now, pre: y <= v.added, today: now >= x && now < y, days: new Set(ss.map((s) => day0(new Date(s.started)).getTime())).size });
      }
    }
    const total = list.reduce((t, s) => t + overlap(s, a, b), 0);
    const counted = buckets.filter((x) => x.v != null);
    const longest = list.reduce((m, s) => (!m || s.ended - s.started > m.ended - m.started ? s : m), null);
    const ended = list.filter((s) => !s.open);
    const prevTotal = prev ? prev.sessions.reduce((t, s) => t + overlap(s, ...span(p, step(p, ref, -1)).map((d) => d.getTime())), 0) : null;
    return { srv, p, ref, a, b, now, added: v.added, before: v.before, list, buckets, total, longest,
      avg: counted.length ? counted.reduce((t, x) => t + x.v, 0) / counted.length : 0, counted: counted.length,
      last: list[list.length - 1] || null, lastEnd: ended[ended.length - 1] || null, prevTotal, cur: now >= a && now < b };
  }

  // ---- drawing
  const STEPS = [0.5, 1, 2, 3, 4, 5, 6, 8, 10, 12, 15, 20, 25, 30, 40, 50, 60, 80, 100, 120, 150, 200, 250, 300, 400, 500, 600, 800];
  function niceScale(hMax) {
    const st = STEPS.find((s) => hMax / s <= 4) || 1000;
    const top = Math.max(st, Math.ceil(hMax / st - 1e-9) * st);
    const ticks = [];
    for (let k = 0; k * st <= top + 1e-9; k++) ticks.push(+(k * st).toFixed(2));
    return { top, ticks };
  }
  const tickText = (x) => (x === 0 ? '0' : x < 1 ? `${Math.round(x * 60)} min` : `${x} h`);
  const f1 = (v) => Math.round(v * 10) / 10;
  const barPath = (x, y, w, y0) => {
    const r = Math.min(4, w / 2, y0 - y);
    return `M${f1(x)} ${f1(y0)}V${f1(y + r)}A${f1(r)} ${f1(r)} 0 0 1 ${f1(x + r)} ${f1(y)}H${f1(x + w - r)}A${f1(r)} ${f1(r)} 0 0 1 ${f1(x + w)} ${f1(y + r)}V${f1(y0)}Z`;
  };

  function drawBars(host, M) {
    const W = host.clientWidth, H = host.clientHeight, B = M.buckets, n = B.length;
    const sc = niceScale(Math.max(1, ...B.map((x) => (x.v || 0) / 60), M.avg / 60));
    const padL = 46, padR = 4, padT = 24, padB = 22;
    const pw = W - padL - padR, ph = H - padT - padB, y0 = padT + ph;
    const Y = (m) => y0 - (m / (sc.top * 60)) * ph;
    const slot = pw / n, bw = Math.max(3, Math.min(26, slot * (n > 20 ? 0.62 : 0.5)));
    let s = '';
    const pre = B.filter((x) => x.pre).length;
    if (pre) s += `<rect class="prez" x="${f1(padL)}" y="${padT}" width="${f1(slot * pre)}" height="${f1(ph)}" rx="6"/>`;
    for (const t of sc.ticks) {
      const y = Math.round(Y(t * 60)) + 0.5;
      s += `<line class="gl" x1="${padL}" x2="${W - padR}" y1="${y}" y2="${y}"/><text class="ax" x="${padL - 8}" y="${y + 4}" text-anchor="end">${tickText(t)}</text>`;
    }
    const marks = [];
    B.forEach((x, i) => {
      const cx = padL + slot * (i + 0.5);
      const top = x.v > 0 ? Y(x.v) : y0;
      if (x.v > 0) s += `<path class="bar" data-i="${i}" d="${barPath(cx - bw / 2, top, bw, y0)}"/>`;
      let lab = '';
      if (M.p === 'week') lab = x.today ? 'Today' : slot >= 56 ? `${WD[wd(x.d)]} ${x.d.getDate()}` : WD[wd(x.d)];
      else if (M.p === 'year') lab = slot >= 26 ? MON[x.m] : MON[x.m][0];
      else { const dd = x.d.getDate(); lab = x.today || dd === 1 || dd % (slot * 5 >= 30 ? 5 : 10) === 0 ? String(dd) : ''; }
      if (lab) s += `<text class="ax${x.today ? ' today' : x.fut || x.pre ? ' fut' : ''}" x="${f1(cx)}" y="${H - 6}" text-anchor="middle">${lab}</text>`;
      if (!x.fut && !x.pre) marks[i] = { x, top, cx, hx: padL + slot * i, hw: slot };
    });
    if (M.avg > 0 && M.counted > 1) {
      const y = Y(M.avg), t = `average ${durH(M.avg)} a ${M.p === 'year' ? 'month' : 'day'}`;
      s += `<line class="avg" x1="${padL}" x2="${W - padR}" y1="${f1(y)}" y2="${f1(y)}"/><text class="avgl" x="${W - padR}" y="12" text-anchor="end">— — ${t}</text>`;
    }
    if (!M.list.length) s += emptyText(M, padL + pw / 2, padT + ph / 2);
    marks.forEach((m, i) => { if (m) s += `<rect class="hit" data-i="${i}" x="${f1(m.hx)}" y="${padT - 6}" width="${f1(m.hw)}" height="${f1(ph + 6 + padB)}" tabindex="0" role="button" aria-label="${esc(ariaBucket(M, m.x))}"/>`; });
    host.innerHTML = `<svg width="${W}" height="${H}" viewBox="0 0 ${W} ${H}" role="group" aria-label="${esc(`Time connected to ${M.srv.name} per ${M.p === 'year' ? 'month' : 'day'}, ${label(M.p, M.ref)}. Total ${dur(M.total)} in ${M.list.length} sessions.`)}">${s}</svg><div class="u-tip" hidden></div>`;
    return marks;
  }
  function emptyText(M, cx, cy) {
    const why = M.b <= M.added ? `${M.srv.name} wasn't added yet.` : M.before && M.before < M.a ? `The last one before was on ${shortWhen(M.before)}.` : `${M.srv.name} has no sessions yet.`;
    return `<text class="empty b halo" x="${f1(cx)}" y="${f1(cy - 4)}" text-anchor="middle">No sessions in this ${NOUN[M.p]}</text>` +
      `<text class="empty halo" x="${f1(cx)}" y="${f1(cy + 15)}" text-anchor="middle">${esc(why)}</text>`;
  }
  const ariaBucket = (M, x) => `${M.p === 'year' ? `${MONTH[x.m]} ${x.y}` : dayLong(x.d)}: ${dur(x.v)} in ${RC.plural(x.ss.length, 'session')}. Enter opens this ${M.p === 'year' ? 'month' : 'day'}.`;

  // a single day: each session from login to disconnect on a 24-hour line
  function drawDay(host, M) {
    const W = host.clientWidth, H = host.clientHeight, ss = M.list;
    const padL = 14, padR = 14, padT = M.cur ? 24 : 12, padB = 22;
    const pw = W - padL - padR, ph = H - padT - padB, y0 = padT + ph;
    const X = (t) => padL + Math.max(0, Math.min(1, (t - M.a) / (M.b - M.a))) * pw;
    let s = '';
    if (M.cur) s += `<rect class="later" x="${f1(X(M.now))}" y="${padT}" width="${f1(X(M.b) - X(M.now))}" height="${f1(ph)}" rx="6"/>`;
    const every = pw < 470 ? 6 : 3;
    for (let hh = 0; hh <= 24; hh += every) {
      const x = Math.round(padL + (hh / 24) * pw) + 0.5;
      s += `<line class="gl" x1="${x}" x2="${x}" y1="${padT}" y2="${y0}"/><text class="ax" x="${x}" y="${H - 6}" text-anchor="${hh === 0 ? 'start' : hh === 24 ? 'end' : 'middle'}">${String(hh).padStart(2, '0')}:00</text>`;
    }
    if (!ss.length) s += emptyText(M, W / 2, padT + ph / 2);
    const n = ss.length, laneH = Math.min(46, ph / Math.max(n, 3)), bh = Math.max(8, Math.min(22, laneH - 14)), top0 = padT + (ph - laneH * n) / 2;
    const marks = [];
    ss.forEach((x, i) => {
      const yc = top0 + laneH * (i + 0.5), x1 = X(x.started), x2 = Math.max(X(x.ended), x1 + 3);
      s += `<rect class="seslane" data-i="${i}" x="${f1(x1)}" y="${f1(yc - bh / 2)}" width="${f1(x2 - x1)}" height="${f1(bh)}" rx="${f1(Math.min(4, bh / 2))}"/>`;
      if (x.open) s += `<circle class="live" cx="${f1(x2)}" cy="${f1(yc)}" r="5"/>`;
      const t = `${clock(x.started)} → ${x.open ? 'now' : clock(x.ended)} · ${dur((x.ended - x.started) / 60000)}`;
      const right = x2 + 10 + t.length * 6 <= W - padR;
      if (laneH >= 16) s += `<text class="sl halo" x="${f1(right ? x2 + (x.open ? 12 : 8) : x1 - 8)}" y="${f1(yc + 4)}" text-anchor="${right ? 'start' : 'end'}">${t}</text>`;
      marks[i] = { s: x, top: yc - bh / 2, cx: (x1 + x2) / 2 };
      s += `<rect class="hit" data-i="${i}" x="${f1(Math.max(0, x1 - 6))}" y="${f1(yc - laneH / 2)}" width="${f1(Math.max(x2 - x1 + 12, 30))}" height="${f1(laneH)}" tabindex="0" role="button" aria-label="${esc(t)}"/>`;
    });
    if (M.cur) {
      const x = Math.round(X(M.now)) + 0.5;
      s += `<line class="nowl" x1="${x}" x2="${x}" y1="${padT - 4}" y2="${y0}"/><text class="nowt" x="${Math.min(Math.max(x, padL + 30), W - padR - 30)}" y="${padT - 9}" text-anchor="middle">now ${clock(M.now)}</text>`;
    }
    host.innerHTML = `<svg width="${W}" height="${H}" viewBox="0 0 ${W} ${H}" role="group" aria-label="${esc(`Sessions with ${M.srv.name} on ${label(M.p, M.ref)}. Total ${dur(M.total)}.`)}">${s}</svg><div class="u-tip" hidden></div>`;
    return marks;
  }
  function drawTable(host, M) {
    const rows = M.buckets.map((x) => h('tr', { class: x.today ? 'now' : null },
      h('td', { text: M.p === 'year' ? `${MONTH[x.m]} ${x.y}` : dayLong(x.d) }),
      h('td', { class: 'num', text: x.fut ? 'later' : x.pre ? 'not added yet' : dur(x.v) + (x.today ? ' so far' : '') }),
      h('td', { class: 'num', text: x.fut || x.pre ? '' : String(x.ss.length) })));
    host.replaceChildren(h('div', { class: 'u-table' }, h('table', { class: 'stbl' },
      h('thead', {}, h('tr', {}, h('th', { text: M.p === 'year' ? 'Month' : 'Day' }), h('th', { class: 'num', text: 'Time connected' }), h('th', { class: 'num', text: 'Sessions' }))),
      h('tbody', {}, ...rows))));
    return [];
  }

  function tipFor(M, m) {
    if (m.s) {
      const x = m.s;
      return [h('div', { class: 'v', text: dur((x.ended - x.started) / 60000) + (x.open ? ' so far' : '') }),
        h('div', { class: 's', text: `${clock(x.started)} → ${x.open ? 'still connected' : clock(x.ended)}` }),
        h('div', { class: 's', text: `${dur(x.used / 60)} with activity` }),
        x.open ? null : h('div', { class: 's', text: x.guess ? 'The app stopped without saying: ended about then' : `Ended: ${END[x.reason] || x.reason}` })];
    }
    const x = m.x;
    const name = M.p === 'year' ? `${MONTH[x.m]} ${x.y}` : dayLong(x.d) + (x.today ? ' · today' : '');
    let more = RC.plural(x.ss.length, 'session');
    if (M.p === 'year' && x.ss.length) more += ` on ${RC.plural(x.days, 'day')}`;
    else if (x.ss.length) more += ': ' + x.ss.slice(0, 3).map((s) => `${clock(s.started)}–${s.open ? 'now' : clock(s.ended)}`).join(', ') + (x.ss.length > 3 ? ', …' : '');
    return [h('div', { class: 'v', text: (M.p === 'year' ? durH(x.v) : dur(x.v)) + (x.today ? ' so far' : '') }), h('div', { class: 't', text: name }),
      h('div', { class: 's', text: more }), h('div', { class: 'k', text: `Click to open this ${M.p === 'year' ? 'month' : 'day'}` })];
  }

  // card(srv): the usage card for a server; it loads by itself
  U.card = (srv) => {
    if (!state.ref) state.ref = new Date();
    const plot = h('div', { class: 'u-plot' });
    const sum = h('div', { class: 'u-sum' });
    const lab = h('span', { class: 'u-label', 'aria-live': 'polite' });
    const cur = h('span', { class: 'u-cur' });
    const prevB = h('button', { type: 'button', class: 'iconbtn sm', dataset: { nav: '-1' }, onclick: () => go(step(state.p, state.ref, -1)) }, icon('chevleft'));
    const nextB = h('button', { type: 'button', class: 'iconbtn sm', dataset: { nav: '1' }, onclick: () => go(step(state.p, state.ref, 1)) }, icon('chevright'));
    const jump = h('button', { type: 'button', class: 'btn sm ghost u-jump', onclick: () => go(new Date()) });
    const segBox = h('span');
    const tbl = h('button', { type: 'button', class: 'iconbtn sm u-tbl', 'aria-pressed': 'false', onclick: () => { state.table = !state.table; draw(); } }, icon('list'));
    const el = h('section', { class: 'card sv-usage', 'aria-label': 'Usage' },
      h('div', { class: 'cardh u-h' }, icon('clock'), h('span', { text: 'Usage' }), h('span', { class: 'u-nav' }, prevB, lab, nextB, cur, jump),
        h('span', { class: 'end' }, segBox, tbl, h('button', { type: 'button', class: 'iconbtn sm u-csv', title: 'Export as CSV', 'aria-label': 'Export usage as CSV',
          onclick: () => RC.settings.exportUsage(srv.id, srv.name) }, icon('download')))),
      h('div', { class: 'u-body' }, plot, sum));
    let M = null, marks = [], seq = 0;
    const go = (ref) => { state.ref = ref; load(); };
    async function load() {
      const my = ++seq;
      const [A, B] = span(state.p, state.ref);
      const [PA, PB] = span(state.p, step(state.p, state.ref, -1));
      let v, pv;
      try {
        [v, pv] = await Promise.all([api().Usage(srv.id, A.getTime(), B.getTime()), api().Usage(srv.id, PA.getTime(), PB.getTime())]);
      } catch (e) { if (my === seq) plot.replaceChildren(h('p', { class: 'none', text: 'Usage can\'t be read now.' })); return; }
      if (my !== seq || !el.isConnected) return;
      M = model(srv, v, PB.getTime() > v.added ? pv : null, state.p, state.ref);
      draw();
    }
    function draw() {
      if (!M) return;
      const p = state.p;
      segBox.replaceChildren(RC.seg([['day', 'Day'], ['week', 'Week'], ['month', 'Month'], ['year', 'Year']], p, (v) => { state.p = v; load(); }));
      segBox.firstChild.setAttribute('aria-label', 'Show time connected per');
      lab.textContent = label(p, state.ref);
      cur.textContent = THIS[p];
      cur.hidden = !M.cur;
      jump.textContent = `Back to ${THIS[p].toLowerCase()}`;
      jump.hidden = M.cur;
      prevB.disabled = M.a <= M.added;
      nextB.disabled = M.cur || M.b > M.now;
      prevB.title = prevB.disabled ? 'Nothing earlier' : `Earlier ${NOUN[p]}`;
      nextB.title = nextB.disabled ? `Current ${NOUN[p]}` : `Later ${NOUN[p]}`;
      tbl.hidden = p === 'day';
      tbl.classList.toggle('on', state.table);
      tbl.setAttribute('aria-pressed', String(state.table));
      tbl.title = state.table ? 'Show as chart' : 'Show as table';
      const live = M.last && M.last.open;
      const row = (k, v) => h('div', {}, h('dt', { text: k }), h('dd', {}, ...[].concat(v)));
      sum.replaceChildren(
        h('div', { class: 'hero' }, h('span', { class: 'l', text: 'Total time' + (M.cur ? ' so far' : '') }), h('b', { text: dur(M.total) }),
          h('span', { class: 'vs', text: M.prevTotal == null ? `Added ${shortWhen(M.added)}` : `${PREV[p]}: ${dur(M.prevTotal)}` })),
        h('dl', {},
          row('Sessions', String(M.list.length)),
          row('Average session', M.list.length ? dur(M.list.reduce((t, s) => t + (s.ended - s.started) / 60000, 0) / M.list.length) : '—'),
          row('Longest session', M.longest ? [dur((M.longest.ended - M.longest.started) / 60000), h('small', { text: ' ' + (p === 'day' ? clock(M.longest.started) : shortWhen(M.longest.started).slice(0, -6)) })] : '—'),
          row('Last login', M.last ? [shortWhen(M.last.started), live ? h('small', { class: 'ok-t', text: ' connected' }) : null] : '—'),
          row('Last disconnect', M.lastEnd ? shortWhen(M.lastEnd.ended) : '—')));
      if (!plot.clientWidth) { requestAnimationFrame(draw); return; }
      marks = p === 'day' ? drawDay(plot, M) : state.table ? drawTable(plot, M) : drawBars(plot, M);
    }
    // hover, keys and clicks on the chart
    const tipShow = (i) => {
      const tip = plot.querySelector('.u-tip');
      plot.querySelectorAll('.bar.hot, .seslane.hot').forEach((e) => e.classList.remove('hot'));
      plot.classList.toggle('hovering', i >= 0 && !!marks[i] && M.p !== 'day');
      if (!tip) return;
      if (i < 0 || !marks[i]) { tip.hidden = true; return; }
      plot.querySelectorAll(`[data-i="${i}"]:not(.hit)`).forEach((e) => e.classList.add('hot'));
      tip.replaceChildren(...tipFor(M, marks[i]).filter(Boolean));
      tip.hidden = false;
      const m = marks[i], w = tip.offsetWidth, hh = tip.offsetHeight;
      let top = m.top - hh - 10;
      if (top < -6) top = Math.min(m.top + 26, plot.clientHeight - hh);
      tip.style.left = `${Math.max(0, Math.min(plot.clientWidth - w, m.cx - w / 2))}px`;
      tip.style.top = `${top}px`;
    };
    const drill = (i) => {
      const m = marks[i];
      if (!m || m.s) return;
      state.p = M.p === 'year' ? 'month' : 'day';
      go(new Date(m.x.a));
    };
    plot.addEventListener('mousemove', (e) => { const t = e.target.closest('.hit'); tipShow(t ? +t.dataset.i : -1); });
    plot.addEventListener('mouseleave', () => tipShow(-1));
    plot.addEventListener('focusin', (e) => { const t = e.target.closest('.hit'); if (t) tipShow(+t.dataset.i); });
    plot.addEventListener('focusout', () => tipShow(-1));
    plot.addEventListener('click', (e) => { const t = e.target.closest('.hit'); if (t) drill(+t.dataset.i); });
    plot.addEventListener('keydown', (e) => { const t = e.target.closest('.hit'); if (t && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); drill(+t.dataset.i); } });
    new ResizeObserver(() => { if (M && el.isConnected) draw(); }).observe(plot);
    if (!holds(state.p, state.ref, Date.now()) && state.ref > new Date()) state.ref = new Date();
    load();
    return { el, reload: load };
  };
})();
