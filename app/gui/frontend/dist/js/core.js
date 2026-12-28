'use strict';
// SRT Studio window: shared helpers. Calls Go through Wails (window.go.main.App) and listens to its
// events. Every piece of text from a server, a file or the user is set with textContent, never as HTML.
window.RC = (() => {
  const $ = (id) => document.getElementById(id);
  const api = () => window.go.main.App;
  const rt = () => window.runtime;

  // ---------- elements ----------
  // h('div', {class: 'x', text: 'y', onclick: fn, 'aria-label': 'z'}, child, 'text', [more])
  function h(tag, props, ...kids) {
    const e = document.createElement(tag);
    if (props) {
      for (const [k, v] of Object.entries(props)) {
        if (v === undefined || v === null || v === false) continue;
        if (k === 'class') e.className = v;
        else if (k === 'text') e.textContent = v;
        else if (k === 'style') e.style.cssText = v;
        else if (k.startsWith('on') && typeof v === 'function') e.addEventListener(k.slice(2), v);
        else if (k === 'dataset') Object.assign(e.dataset, v);
        else if (k === 'value') e.value = v;
        else if (k === 'kbd') e.dataset.key = v;
        else e.setAttribute(k, v === true ? '' : String(v));
      }
    }
    append(e, kids);
    return e;
  }
  function append(e, kids) {
    for (const k of kids.flat(Infinity)) {
      if (k === undefined || k === null || k === false) continue;
      e.append(k instanceof Node ? k : String(k));
    }
    return e;
  }

  // ---------- hover labels ----------
  // Any element with a title (2-3 words) gets a small label after a short pause; data-key adds a shortcut chip.
  // The title moves to data-tip on first hover so the system's own tooltip never shows as well.
  const tip = (() => {
    let box = null, el = null, timer = 0, lastHide = 0;
    function target(n) {
      const e = n && n.closest ? n.closest('[title],[data-tip]') : null;
      if (!e) return null;
      const t = e.getAttribute('title');
      if (t !== null) {
        e.removeAttribute('title');
        if (t) e.dataset.tip = t; else delete e.dataset.tip;
        if (t && !e.hasAttribute('aria-label') && !e.textContent.trim()) e.setAttribute('aria-label', t);
      }
      return e.dataset.tip ? e : null;
    }
    function place() {
      if (!box || !el || !el.isConnected) return hide();
      box.replaceChildren(el.dataset.tip);
      if (el.dataset.key) box.append(h('span', { class: 'kbd', text: el.dataset.key }));
      box.hidden = false;
      const r = el.getBoundingClientRect(), b = box.getBoundingClientRect();
      const W = innerWidth, H = innerHeight;
      let top = r.bottom + 6;
      if (top + b.height > H - 4) top = r.top - b.height - 6;
      const left = Math.min(Math.max(4, r.left + r.width / 2 - b.width / 2), W - b.width - 4);
      box.style.transform = `translate(${Math.round(left)}px,${Math.round(Math.max(4, top))}px)`;
      box.classList.add('on');
    }
    function show(e) {
      clearTimeout(timer);
      if (e === el && box && !box.hidden) return;
      hide(true);
      el = e;
      if (!box) { box = h('div', { class: 'tipbox', role: 'tooltip', hidden: true }); document.body.append(box); }
      timer = setTimeout(place, Date.now() - lastHide < 400 ? 0 : 450);
    }
    function hide(quiet) {
      clearTimeout(timer);
      if (box && !box.hidden) { box.hidden = true; box.classList.remove('on'); if (!quiet) lastHide = Date.now(); }
      el = null;
    }
    document.addEventListener('mouseover', (ev) => { const e = target(ev.target); if (e) show(e); else if (el) hide(); }, true);
    document.addEventListener('mouseout', (ev) => { if (el && !(ev.relatedTarget && el.contains(ev.relatedTarget))) hide(); }, true);
    document.addEventListener('focusin', (ev) => { const e = target(ev.target); if (e && e.matches(':focus-visible')) show(e); }, true);
    document.addEventListener('focusout', () => hide(), true);
    for (const t of ['mousedown', 'keydown', 'wheel', 'scroll']) document.addEventListener(t, () => hide(true), true);
    window.addEventListener('blur', () => hide(true));
    // Change an element's label later (works before and after its first hover).
    return (e, text, key) => {
      e.removeAttribute('title');
      if (text) e.dataset.tip = text; else delete e.dataset.tip;
      if (key !== undefined) { if (key) e.dataset.key = key; else delete e.dataset.key; }
      if (e === el && box && !box.hidden) place();
    };
  })();

  const SHIELD = 'M12 3l7.5 3v5.5c0 4.8-3.2 8.2-7.5 9.5-4.3-1.3-7.5-4.7-7.5-9.5V6z';
  const c = (x, y, r) => `M${x - r} ${y}a${r} ${r} 0 1 0 ${2 * r} 0a${r} ${r} 0 1 0 ${-2 * r} 0`;
  const ICONS = {
    terminal: 'M4 5h16v14H4z M7.5 9.5l3 2.5-3 2.5 M12.5 15h4',
    server: 'M4 4.5h16v6H4z M4 13.5h16v6H4z M7.5 7.5h.01 M7.5 16.5h.01',
    folder: 'M3 7.5A1.5 1.5 0 0 1 4.5 6H9l2 2h8.5A1.5 1.5 0 0 1 21 9.5v8a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5z',
    building: 'M4 21V5a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v16 M16 9h2a2 2 0 0 1 2 2v10 M3 21h18 M8 7h4 M8 11h4 M8 15h4',
    shield: SHIELD, shieldcheck: SHIELD + ' M9 12l2 2 4-4', shieldx: SHIELD + ' M9.5 9.5l5 5 M14.5 9.5l-5 5',
    plus: 'M12 5v14 M5 12h14', search: c(11, 11, 6.5) + ' M20 20l-4.2-4.2',
    sliders: 'M4 7h9 M17 7h3 M4 17h3 M11 17h9 ' + c(15, 7, 2) + ' ' + c(9, 17, 2),
    sun: c(12, 12, 4) + ' M12 2.5v2 M12 19.5v2 M2.5 12h2 M19.5 12h2 M5.3 5.3l1.4 1.4 M17.3 17.3l1.4 1.4 M5.3 18.7l1.4-1.4 M17.3 6.7l1.4-1.4',
    moon: 'M19.5 14.5A7.5 7.5 0 0 1 9.5 4.5a7.5 7.5 0 1 0 10 10z',
    key: c(8, 15.5, 3.5) + ' M10.5 13L19 4.5 M15.5 8l2 2 M13.5 10l1.5 1.5',
    refresh: 'M19.5 12a7.5 7.5 0 1 1-2.2-5.3 M19.5 4.5v4h-4',
    lock: 'M6 11h12v9.5H6z M8.5 11V8a3.5 3.5 0 0 1 7 0v3', unlock: 'M6 11h12v9.5H6z M8.5 11V8a3.5 3.5 0 0 1 6.8-1.2',
    chevdown: 'M6.5 9.5l5.5 5.5 5.5-5.5', chevup: 'M6.5 14.5L12 9l5.5 5.5', chevright: 'M9.5 6.5l5.5 5.5-5.5 5.5',
    x: 'M6.5 6.5l11 11 M17.5 6.5l-11 11',
    globe: c(12, 12, 8.5) + ' M3.5 12h17 M12 3.5c2.5 2.6 3.6 5.4 3.6 8.5s-1.1 5.9-3.6 8.5 M12 3.5C9.5 6.1 8.4 8.9 8.4 12s1.1 5.9 3.6 8.5',
    edit: 'M4 20h4.5L19.5 9 15 4.5 4 15.5z M13 6.5l4.5 4.5', copy: 'M9 9h11v11H9z M5 15H4V4h11v1',
    printer: 'M7 9V3.5h10V9 M7 17.5H4.5V9h15v8.5H17 M7 14h10v6.5H7z M16.5 11.75h.01',
    play: 'M7.5 4.5l12 7.5-12 7.5z', check: 'M5 12.5l4.5 4.5L19 7.5',
    cpu: 'M7 7h10v10H7z M10 3.5V7 M14 3.5V7 M10 17v3.5 M14 17v3.5 M3.5 10H7 M3.5 14H7 M17 10h3.5 M17 14h3.5',
    plug: 'M9 3.5v4 M15 3.5v4 M6.5 7.5h11v3a5.5 5.5 0 0 1-11 0z M12 16v4.5',
    clock: c(12, 12, 8.5) + ' M12 7.5V12l3 2', trash: 'M4.5 7h15 M9.5 7V4.5h5V7 M6.5 7l1 13h9l1-13',
    eye: 'M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z ' + c(12, 12, 3),
    eyeoff: 'M3.5 3.5l17 17 M10.6 5.6A9.7 9.7 0 0 1 12 5.5c6 0 9.5 6.5 9.5 6.5a17 17 0 0 1-2.9 3.7 M6.4 6.4C3.9 8.1 2.5 12 2.5 12S6 18.5 12 18.5c1.8 0 3.3-.5 4.6-1.3 M9.9 9.9a3 3 0 0 0 4.2 4.2',
    link: 'M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1 M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1',
    arrowright: 'M4.5 12h15 M14 6.5l5.5 5.5-5.5 5.5', arrowleft: 'M19.5 12h-15 M10 6.5L4.5 12l5.5 5.5',
    route: 'M6 19a2 2 0 1 0 0-.01 M18 5a2 2 0 1 0 0-.01 M8 19h7.5a3.5 3.5 0 0 0 0-7h-7a3.5 3.5 0 0 1 0-7H16',
    laptop: 'M5 6h14v9.5H5z M3 18.5h18', monitor: 'M3.5 4.5h17v11h-17z M9 19.5h6 M12 15.5v4', activity: 'M3 12h4l2.5-6 5 12 2.5-6h4',
    hdd: 'M3.5 13.5L6 5h12l2.5 8.5v5h-17z M3.5 13.5h17 M16.5 16h.01', dots: 'M6 12h.01 M12 12h.01 M18 12h.01',
    user: c(12, 8, 4) + ' M4.5 20.5a7.5 7.5 0 0 1 15 0', mail: 'M3.5 6h17v12h-17z M3.5 6.5l8.5 6.5 8.5-6.5',
    history: 'M3.8 12A8.2 8.2 0 1 0 6.2 6.2 M3.5 3.5v3.8h3.8 M12 7.5V12l3 2',
    grip: 'M9 6h.01 M15 6h.01 M9 12h.01 M15 12h.01 M9 18h.01 M15 18h.01',
    dockbottom: 'M4 4.5h16v15H4z M4 14.5h16 M7 17h5', docktop: 'M4 4.5h16v15H4z M4 9.5h16 M7 7h5',
    dockleft: 'M4 4.5h16v15H4z M9.5 4.5v15 M6.75 8v4', dockright: 'M4 4.5h16v15H4z M14.5 4.5v15 M17.25 8v4',
    alert: 'M12 3.5l9 16H3z M12 10v4 M12 17h.01', info: c(12, 12, 8.5) + ' M12 11v5 M12 8h.01',
    question: c(12, 12, 8.5) + ' M9.6 9.5a2.5 2.5 0 1 1 3.4 2.3c-.6.3-1 .8-1 1.5v.7 M12 17h.01',
    logout: 'M10 4.5H5.5v15H10 M14 8l4 4-4 4 M18 12H8.5', calendar: 'M4 6h16v14H4z M4 10h16 M8 3.5v4 M16 3.5v4',
    note: 'M5 4h14v10l-6 6H5z M13 20v-6h6', send: 'M4 12l16-8-6 16-2.5-6.5z M11.5 13.5L20 4',
    keypad: 'M6.5 5h.01 M12 5h.01 M17.5 5h.01 M6.5 10h.01 M12 10h.01 M17.5 10h.01 M6.5 15h.01 M12 15h.01 M17.5 15h.01 M12 20h.01',
    memory: 'M3.5 7.5h17v9h-17z M7 7.5v9 M10.5 7.5v9 M14 7.5v9 M17.5 7.5v9 M6 19.5v-3 M18 19.5v-3',
    type: 'M4 7V5h11v2 M9.5 5v14 M7.5 19h4 M14 12v-1.5h6V12 M17 10.5V19 M15.8 19h2.4',
    file: 'M6 3.5h8l4 4v13H6z M14 3.5v4h4', filelink: 'M6 3.5h8l4 4v13H6z M14 3.5v4h4 M9.5 15.5l5-5 M11 10.5h3.5V14',
    upload: 'M12 15.5V4 M7 8.5l5-5 5 5 M4.5 15v4.5h15V15', download: 'M12 3.5V15 M7 10l5 5 5-5 M4.5 15v4.5h15V15',
    star: 'M12 3.5l2.6 5.4 5.9.8-4.3 4.1 1 5.8-5.2-2.8-5.2 2.8 1-5.8-4.3-4.1 5.9-.8z',
    pause: 'M8 5v14 M16 5v14', minus: 'M6 12h12', undo: 'M9 14L4 9l5-5 M4 9h10.5a5.5 5.5 0 0 1 0 11H11', chevleft: 'M14.5 6.5L9 12l5.5 5.5', list: 'M9 6h11 M9 12h11 M9 18h11 M4.5 6h.01 M4.5 12h.01 M4.5 18h.01', filter: 'M4 5h16l-6.2 7.5v6l-3.6 1.8v-7.8z', folderplus: 'M3 7.5A1.5 1.5 0 0 1 4.5 6H9l2 2h8.5A1.5 1.5 0 0 1 21 9.5v8a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5z M12 11v5 M9.5 13.5h5',
    checksq: 'M4.5 4.5h15v15h-15z M8 12l3 3 5-6', swap: 'M7 4.5L3.5 8 7 11.5 M3.5 8H17 M17 12.5l3.5 3.5-3.5 3.5 M20.5 16H7',
    up: 'M12 19.5v-15 M6.5 10L12 4.5l5.5 5.5', home: 'M4 11l8-7 8 7 M6 9.5v10h12v-10',
    bolt: 'M13 2.5L4.5 13.5H11l-1 8 8.5-11H12z', power: 'M12 3.5v8 M6.6 6.6a7.5 7.5 0 1 0 10.8 0',
  };
  const SVGNS = 'http://www.w3.org/2000/svg';
  function icon(name, cls) {
    const s = document.createElementNS(SVGNS, 'svg');
    s.setAttribute('class', 'ic' + (cls ? ' ' + cls : ''));
    s.setAttribute('viewBox', '0 0 24 24');
    s.setAttribute('aria-hidden', 'true');
    const p = document.createElementNS(SVGNS, 'path');
    p.setAttribute('d', ICONS[name] || ICONS.dots);
    s.append(p);
    return s;
  }
  // <span data-icon="lock"></span> in the page gets its icon once
  function fillIcons(root) {
    for (const e of (root || document).querySelectorAll('[data-icon]')) {
      if (!e.firstChild || e.firstChild.nodeName !== 'svg') e.prepend(icon(e.dataset.icon));
    }
  }

  // ---------- errors and events ----------
  function report(msg) { try { api().ReportError(String(msg)); } catch (_) { /* not ready */ } }
  window.addEventListener('error', (e) => report(`${e.message} (${e.filename}:${e.lineno})`));
  window.addEventListener('unhandledrejection', (e) => report('promise: ' + (e.reason && e.reason.stack ? e.reason + '\n' + e.reason.stack : e.reason)));
  const on = (name, fn) => rt().EventsOn(name, (...a) => {
    try { fn(...a); } catch (e) { report(`${name}: ${(e && e.stack) || e}`); }
  });

  // ---------- toasts, dialogs, menus ----------
  function toast(msg, kind, ms) {
    const t = h('div', { class: 'toast ' + (kind || 'ok'), role: kind === 'err' ? 'alert' : 'status' },
      icon(kind === 'warn' ? 'alert' : kind === 'err' ? 'x' : kind === 'info' ? 'info' : 'check'), h('span', { text: msg }));
    $('toasts').append(t);
    setTimeout(() => t.remove(), ms || (kind === 'err' || kind === 'warn' ? 7000 : 3500));
  }

  // dialog({title, body: [nodes], actions: [{text, cls, fn, submit}], wide, onClose, closeable}) -> {close, root, form}
  // An action's fn may return false to keep the dialog open (or a promise of false).
  const openDialogs = [];
  function dialog(o) {
    const form = h('form', { class: 'dialog' + (o.wide ? ' wide' : '') + (o.cls ? ' ' + o.cls : ''), role: 'dialog', 'aria-modal': 'true', novalidate: true, autocomplete: 'off' });
    const scrim = h('div', { class: 'scrim' }, form);
    let done = false;
    const close = (why) => {
      if (done) return;
      done = true;
      scrim.remove();
      const i = openDialogs.indexOf(api_);
      if (i >= 0) openDialogs.splice(i, 1);
      if (o.onClose) o.onClose(why);
      if (prevFocus && document.contains(prevFocus)) prevFocus.focus();
    };
    const prevFocus = document.activeElement;
    const api_ = { close, root: form, scrim };
    if (o.title !== undefined) {
      const hd = h('div', { class: 'dialog-h' }, o.icon ? h('span', { class: 'big-ic sm' }) : null, h('h2', { text: o.title }));
      if (o.closeable !== false) hd.append(h('button', { type: 'button', class: 'iconbtn', title: 'Close', kbd: 'Esc', 'aria-label': 'Close', onclick: () => close('x') }, icon('x')));
      form.append(hd);
    }
    const body = h('div', { class: 'dialog-b' });
    append(body, [o.body || []]);
    form.append(body);
    const foot = h('div', { class: 'dialog-f' });
    let submitBtn = null;
    for (const a of o.actions || []) {
      const b = h('button', { type: a.submit ? 'submit' : 'button', class: 'btn ' + (a.cls || ''), title: a.title || null }, a.icon ? icon(a.icon) : null, a.text);
      if (a.submit) submitBtn = b;
      if (!a.submit) b.addEventListener('click', () => run(a, b));
      a.el = b;
      foot.append(b);
    }
    if (foot.childNodes.length) form.append(foot);
    async function run(a, b) {
      if (!a.fn) { close(a.text); return; }
      const keep = await busy(b, () => a.fn(api_));
      if (keep !== false) close(a.text);
    }
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      const a = (o.actions || []).find((x) => x.submit);
      if (a && submitBtn && !submitBtn.disabled) run(a, submitBtn);
    });
    form.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && o.closeable !== false) { e.preventDefault(); e.stopPropagation(); close('escape'); }
    });
    scrim.addEventListener('mousedown', (e) => { if (e.target === scrim && o.closeable !== false && o.scrimCloses) close('scrim'); });
    $('layer').append(scrim);
    openDialogs.push(api_);
    setTimeout(() => {
      const f = form.querySelector('[autofocus]') || form.querySelector('.dialog-b input:not([type=hidden]), .dialog-b select, .dialog-b textarea') || submitBtn;
      if (f) f.focus();
    });
    return api_;
  }
  const dialogOpen = () => openDialogs.length > 0;
  function closeDialogs() { for (const d of [...openDialogs]) d.close('lock'); closeMenu(); }

  let menuEl = null;
  function closeMenu() { if (menuEl) { menuEl.remove(); menuEl = null; } }
  // menu(anchor, {head: [nodes]}, [{text, icon, kbd, fn}])
  function menu(anchor, head, items) {
    closeMenu();
    const m = h('div', { class: 'menu', role: 'menu' });
    if (head) m.append(h('div', { class: 'mh' }, head));
    for (const it of items) {
      m.append(h('button', { type: 'button', role: 'menuitem', onclick: () => { closeMenu(); it.fn(); } },
        it.icon ? icon(it.icon) : null, h('span', { text: it.text }), it.kbd ? h('span', { class: 'kbd', text: it.kbd }) : null));
    }
    document.body.append(m);
    const r = anchor.getBoundingClientRect();
    m.style.top = `${r.bottom + 6}px`;
    m.style.left = `${Math.max(8, Math.min(r.right - m.offsetWidth, innerWidth - m.offsetWidth - 8))}px`;
    menuEl = m;
    const first = m.querySelector('button');
    if (first) first.focus();
    m.addEventListener('keydown', (e) => {
      const bs = [...m.querySelectorAll('button')];
      const i = bs.indexOf(document.activeElement);
      if (e.key === 'Escape') { e.preventDefault(); closeMenu(); anchor.focus(); }
      if (e.key === 'ArrowDown') { e.preventDefault(); bs[(i + 1) % bs.length].focus(); }
      if (e.key === 'ArrowUp') { e.preventDefault(); bs[(i - 1 + bs.length) % bs.length].focus(); }
    });
    setTimeout(() => document.addEventListener('mousedown', function off(e) {
      if (menuEl && !menuEl.contains(e.target)) closeMenu();
      document.removeEventListener('mousedown', off);
    }));
  }

  // busy(button, async fn): one run at a time, with a spinner
  async function busy(btn, fn) {
    if (btn && btn.disabled) return false;
    let kids = null;
    if (btn) {
      kids = [...btn.childNodes];
      btn.disabled = true;
      btn.replaceChildren(h('span', { class: 'spin' }), h('span', { text: btn.dataset.busy || 'Working…' }));
    }
    try { return await fn(); } finally {
      if (btn) { btn.replaceChildren(...kids); btn.disabled = false; }
    }
  }

  // ---------- form helpers ----------
  // field(label, input, {help, id, row}) -> .field with an .err-msg
  let uid = 0;
  function field(label, input, o) {
    o = o || {};
    const inp = input.matches && input.matches('input, select, textarea') ? input : input.querySelector('input, select, textarea');
    if (inp && !inp.id) inp.id = 'f' + (++uid);
    const err = h('div', { class: 'err-msg', role: 'alert', hidden: true });
    const f = h('div', { class: 'field', dataset: { f: o.name || (inp && inp.name) || '' } },
      label ? (o.lblRow ? h('div', { class: 'lbl-row' }, h('label', { class: 'lbl', for: inp && inp.id, text: label }), o.lblRow) : h('label', { for: inp && inp.id, text: label })) : null,
      input, o.help ? h('div', { class: 'help', text: o.help }) : null, o.extra || null, err);
    return f;
  }
  function fieldErr(root, name, msg) {
    const f = root.querySelector(`.field[data-f="${CSS.escape(name)}"]`);
    if (!f) return false;
    f.classList.add('bad');
    const e = f.querySelector('.err-msg');
    e.textContent = msg;
    e.hidden = false;
    const inp = f.querySelector('input, select, textarea');
    if (inp) inp.focus();
    return true;
  }
  function clearErrs(root) {
    for (const f of root.querySelectorAll('.field.bad')) f.classList.remove('bad');
    for (const e of root.querySelectorAll('.field .err-msg')) { e.hidden = true; e.textContent = ''; }
    for (const e of root.querySelectorAll('.form-msg')) e.remove();
    for (const d of root.querySelectorAll('.digits.bad')) d.classList.remove('bad');
  }
  // formMsg(root, before, text, kind): a message at the top of a form, for errors without a field
  function formMsg(root, before, text, kind, hint) {
    for (const e of root.querySelectorAll('.form-msg')) e.remove();
    if (!text) return;
    const m = h('div', { class: 'form-msg note-' + (kind || 'err'), role: 'alert' }, icon(kind === 'info' ? 'info' : kind === 'ok' ? 'check' : 'alert'),
      h('div', {}, h('b', { text }), hint ? h('p', { text: hint }) : null));
    if (before && before.parentNode) before.parentNode.insertBefore(m, before); else root.prepend(m);
  }
  // a show/hide eye for one or more password inputs
  function eye(...inputs) {
    const b = h('button', { type: 'button', class: 'iconbtn sm', title: 'Show password', 'aria-label': 'Show password', 'aria-pressed': 'false' }, icon('eye'));
    b.addEventListener('click', () => {
      const show = inputs[0].type === 'password';
      for (const i of inputs) i.type = show ? 'text' : 'password';
      b.replaceChildren(icon(show ? 'eyeoff' : 'eye'));
      b.setAttribute('aria-pressed', String(show));
      tip(b, show ? 'Hide password' : 'Show password');
    });
    return b;
  }
  function pwInput(o) {
    o = o || {};
    const inp = h('input', { class: 'inp', type: 'password', name: o.name || 'password', autocomplete: 'off', spellcheck: 'false', autocapitalize: 'off',
      'aria-label': o.label || 'Password', placeholder: o.placeholder || null });
    const wrap = h('div', { class: 'inp-wrap' }, inp);
    if (o.eye !== false) wrap.append(eye(inp, ...(o.also || [])));
    return { wrap, inp };
  }
  // Caps Lock warning under a password field
  function capsWarn(inp) {
    const w = h('div', { class: 'caps', hidden: true }, icon('alert'), 'Caps Lock is on');
    const f = (e) => { if (e.getModifierState) w.hidden = !e.getModifierState('CapsLock'); };
    inp.addEventListener('keydown', f);
    inp.addEventListener('keyup', f);
    inp.addEventListener('blur', () => { w.hidden = true; });
    return w;
  }
  // 6 boxes over one hidden input. secret: dots instead of digits.
  function digitBoxes(o) {
    o = o || {};
    const inp = h('input', { type: o.secret ? 'password' : 'text', inputmode: 'numeric', maxlength: '6', autocomplete: 'off', spellcheck: 'false',
      'aria-label': o.label || 'PIN, 6 digits', name: o.name || 'pin' });
    const boxes = Array.from({ length: 6 }, () => h('span'));
    const wrap = h('div', { class: 'digits' + (o.secret ? ' secret' : '') }, boxes, inp);
    const draw = () => {
      const v = inp.value;
      boxes.forEach((b, i) => {
        b.classList.toggle('filled', i < v.length);
        b.textContent = o.secret ? '' : (v[i] || '');
        b.classList.toggle('on', document.activeElement === inp && (i === v.length || (v.length === 6 && i === 5)));
      });
    };
    inp.addEventListener('input', () => {
      const v = inp.value.replace(/\D/g, '').slice(0, 6);
      if (v !== inp.value) inp.value = v;
      wrap.classList.remove('bad');
      draw();
      if (v.length === 6 && o.onFull) o.onFull(v);
    });
    inp.addEventListener('focus', draw);
    inp.addEventListener('blur', draw);
    inp.addEventListener('keyup', draw);
    return {
      el: wrap, inp,
      value: () => inp.value,
      clear: () => { inp.value = ''; draw(); },
      focus: () => inp.focus(),
      bad: () => { wrap.classList.add('bad'); inp.value = ''; draw(); inp.focus(); },
    };
  }
  function seg(options, value, onPick) {
    const s = h('div', { class: 'seg', role: 'radiogroup' });
    for (const [v, label] of options) {
      const b = h('button', { type: 'button', role: 'radio', 'aria-checked': String(v === value), class: v === value ? 'on' : '', text: label });
      b.addEventListener('click', () => {
        for (const x of s.children) { x.classList.toggle('on', x === b); x.setAttribute('aria-checked', String(x === b)); }
        onPick(v);
      });
      s.append(b);
    }
    return s;
  }
  function toggle(on, onChange, label) {
    const b = h('button', { type: 'button', class: 'switch', role: 'switch', 'aria-checked': String(!!on), 'aria-label': label || null });
    b.addEventListener('click', () => {
      const v = b.getAttribute('aria-checked') !== 'true';
      b.setAttribute('aria-checked', String(v));
      onChange(v, b);
    });
    return b;
  }

  // ---------- numbers and times ----------
  const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  const pad = (n) => String(n).padStart(2, '0');
  const hm = (d) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  const sameDay = (a, b) => a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
  function when(ms) {
    if (!ms) return '—';
    const d = new Date(ms), now = new Date();
    if (sameDay(d, now)) return 'Today ' + hm(d);
    const y = new Date(now); y.setDate(now.getDate() - 1);
    if (sameDay(d, y)) return 'Yesterday ' + hm(d);
    return `${MON[d.getMonth()]} ${d.getDate()}${d.getFullYear() !== now.getFullYear() ? ' ' + d.getFullYear() : ''}, ${hm(d)}`;
  }
  function day(ms) {
    if (!ms) return '—';
    const d = new Date(ms);
    return `${MON[d.getMonth()]} ${d.getDate()}, ${d.getFullYear()}`;
  }
  function ago(ms) {
    if (!ms) return 'never';
    const s = Math.max(0, (Date.now() - ms) / 1000);
    if (s < 60) return 'just now';
    if (s < 3600) return `${Math.floor(s / 60)} min ago`;
    if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
    const d = Math.floor(s / 86400);
    return d === 1 ? 'yesterday' : `${d} days ago`;
  }
  function dur(sec) {
    sec = Math.max(0, Math.round(sec));
    if (sec < 60) return `${sec} s`;
    const m = Math.floor(sec / 60);
    if (m < 60) return `${m} min`;
    const hh = Math.floor(m / 60);
    if (hh < 48) return `${hh} h ${pad(m % 60)} min`;
    return `${Math.floor(hh / 24)} days ${hh % 24} h`;
  }
  function bytes(n, digits) {
    if (!(n >= 0)) return '—';
    const u = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
    let i = 0;
    while (n >= 1000 && i < u.length - 1) { n /= 1000; i++; }
    const d = digits !== undefined ? digits : n >= 100 || i === 0 ? 0 : 1;
    return `${n.toFixed(d)} ${u[i]}`;
  }
  const rate = (n) => bytes(n) + '/s';
  function plural(n, one, many) { return `${n} ${n === 1 ? one : many || one + 's'}`; }

  // ---------- VPN kinds and server colours ----------
  const KIND = { openvpn: ['OpenVPN', 'ovpn'], anyconnect: ['Cisco', 'cisco'], fortinet: ['Fortinet', 'forti'] };
  const kindLabel = (k) => (KIND[k] ? KIND[k][0] : 'VPN');
  const kindClass = (k) => (KIND[k] ? KIND[k][1] : 'lab');
  const NAMED = { lavender: 'var(--accent)', green: 'var(--c-lab)', mint: 'var(--c-lab)', orange: 'var(--c-ovpn)', peach: 'var(--c-ovpn)',
    blue: 'var(--c-cisco)', sky: 'var(--c-cisco)', pink: 'var(--c-forti)', rose: 'var(--c-forti)', red: 'var(--err)', yellow: 'var(--warn-fill)' };
  function serverColor(s) {
    const c0 = (s && s.color || '').trim().toLowerCase();
    if (NAMED[c0]) return NAMED[c0];
    if (/^#[0-9a-f]{3,8}$/.test(c0)) return c0;
    return s && s.kind ? `var(--c-${kindClass(s.kind)})` : 'var(--c-lab)';
  }

  // ---------- theme ----------
  const themeHooks = [];
  let themePref = 'system';
  const mq = matchMedia('(prefers-color-scheme: dark)');
  function resolved() { return themePref === 'system' ? (mq.matches ? 'dark' : 'light') : themePref; }
  function applyTheme(pref) {
    if (pref) themePref = pref === 'light' || pref === 'dark' ? pref : 'system';
    const t = resolved();
    document.documentElement.dataset.theme = t;
    try { localStorage.setItem('rc-theme', themePref); } catch (_) { /* fine */ }
    for (const f of themeHooks) f(t);
  }
  mq.addEventListener('change', () => { if (themePref === 'system') applyTheme(); });
  function initialTheme() {
    let p = 'system';
    try { p = localStorage.getItem('rc-theme') || 'system'; } catch (_) { /* fine */ }
    applyTheme(p);
  }

  return {
    $, api, rt, h, append, tip, icon, fillIcons, report, on, toast, dialog, dialogOpen, closeDialogs, menu, closeMenu, busy,
    field, fieldErr, clearErrs, formMsg, eye, pwInput, capsWarn, digitBoxes, seg, toggle,
    when, day, ago, dur, bytes, rate, plural, hm, kindLabel, kindClass, serverColor,
    applyTheme, initialTheme, themeHooks, themePref: () => themePref, isDark: () => resolved() === 'dark',
    state: { unlocked: false, user: '', email: '', prefs: null, mailSet: false },
    // how this system names things (Go's Platform): set at boot
    plat: { os: 'linux', trash: 'the Trash', trashApp: 'Files', textSize: 'GNOME Settings › Accessibility › Large Text', keyring: 'GNOME Keyring', dataDir: '~/.local/share/srt-studio' },
  };
})();
