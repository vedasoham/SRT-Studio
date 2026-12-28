/* Remote Connect — work notes: one note per connection.
   Markup: <div class="note" data-note="aws-prod"></div>  (add data-compact for narrow places such as a side dock).
   The editor has text size, bold, italic, underline, text colour and highlight. It saves as you type.
   Nothing is ever deleted by itself: every save keeps the earlier text as a version (at most one a minute),
   versions are never pruned, and restoring an old version first keeps the current text as a version too.
   Real app: notes and versions live in the local database inside the encrypted vault.
   This mock-up keeps them in localStorage: rc-note-<id> and rc-note-<id>-versions.
   API: window.RC_NOTES.init(el), RC_NOTES.initAll(root?). Pages call init for notes they create later. */
(() => {
  const SIZES = [['Small', '12px'], ['Normal', ''], ['Large', '17px'], ['Heading', '21px']];
  // text colours: readable on white; the dark theme swaps each for a lighter twin (fusion.css)
  const COLORS = [['Default', ''], ['Violet', '#6650D6'], ['Green', '#237A56'], ['Orange', '#A4570F'],
    ['Rose', '#B3365F'], ['Blue', '#2F69B0'], ['Teal', '#1A7486']];
  const MARKS = [['None', ''], ['Yellow', '#FFF1A8'], ['Mint', '#CDEFD9'], ['Peach', '#FFDCC2'], ['Pink', '#FBD3E2'],
    ['Sky', '#D3E8FB'], ['Lavender', '#E3DCFD']];

  const Y = 'rgb(255, 241, 168)', ROSE = 'rgb(179, 54, 95)', VIO = 'rgb(102, 80, 214)', GRN = 'rgb(35, 122, 86)';
  const SEED = {
    'aws-prod': `<p><span style="font-size: 17px;"><b>Where I left off</b></span> · Dec 17, 18:40</p>
<p>Uploading <b>resnet50_v2.pt</b> to <span class="mono">~/models</span>. When it is done, <span style="background-color: ${Y};">restart the API</span> (snippet <i>Restart API</i>) and check that <u>/v1/predict</u> stays under 50 ms.</p>
<p><span style="color: ${ROSE};"><b>Do not touch /data/old_models</b></span>: ops still need them until Friday.</p>
<p><span style="color: ${VIO};">Next:</span> rotate the deploy key on Dec 20.</p>`,
    'lab-gpu-01': `<p><span style="font-size: 17px;"><b>ResNet sweep</b></span> · Dec 16</p>
<p>Run 3 of 5 is training (epoch 44/100). <span style="background-color: ${Y};">Check accuracy after epoch 60</span>, then copy the best checkpoint to aws-prod.</p>
<p><span style="color: ${GRN};">GPU 1 is free after 20:00</span> for the ViT test.</p>`,
    'lab-gpu-02': `<p><b>ViT run</b> · epoch 13 of 60. Loss falling as expected.</p>`,
    'hpc-cluster': `<p><b>Slurm</b>: sweep2 waits for 2 A100 nodes. <span style="background-color: ${Y};">Cancel it if it has not started by Friday.</span></p>
<p>Scratch is cleaned every 30 days: copy results to the lab NAS.</p>`,
    'staging-api': `<p>Mirror of aws-prod for testing. <i>Deploy here first.</i></p>`,
    'client-db': `<p><span style="color: ${ROSE};"><b>Read-only access</b></span>. Ask the client before any change. VPN code from FortiToken.</p>`,
    'lab-nas-01': `<p>Backups land in <span class="mono">/backup/lab</span> every night at 02:00.</p>`,
  };
  // earlier versions shown in the demo before anything is typed
  const SEED_VERSIONS = {
    'aws-prod': [
      { t: '2026-12-17T10:14', html: '<p><b>Where I left off</b> · Dec 17, 10:14</p><p>Latency fine (metrics.json saved). resnet50_v2.pt is ready: upload it to ~/models tonight.</p>' },
      { t: '2026-12-16T17:05', html: '<p>New config.json is live (batch size 64). Upload resnet50_v2.pt after tomorrow\u2019s latency check.</p>' },
      { t: '2026-12-14T11:45', html: '<p>Deployed model_v3.onnx, API restarted at 09:12. Watch latency for a day. Deploy key expires Dec 20.</p>' },
    ],
  };

  const R = () => window.RC;
  const now = () => (window.RC && window.RC.now ? window.RC.now() : new Date());   // the mock-up's clock (shell.js)
  const icon = (n, c) => R().icon(n, c);
  const get = k => { try { return localStorage.getItem(k); } catch { return null; } };
  const put = (k, v) => { try { localStorage.setItem(k, v); return true; } catch { return false; } };
  const hhmm = d => d.toTimeString().slice(0, 5);
  const when = t => {
    const d = new Date(t);
    const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
    return `${MON[d.getMonth()]} ${d.getDate()}, ${hhmm(d)}`;
  };
  const textOf = html => { const d = document.createElement('div'); d.innerHTML = html; return d.textContent.replace(/\s+/g, ' ').trim(); };
  const rgb = hex => `rgb(${parseInt(hex.slice(1, 3), 16)}, ${parseInt(hex.slice(3, 5), 16)}, ${parseInt(hex.slice(5, 7), 16)})`;

  function versions(id) {
    try { const v = JSON.parse(get(`rc-note-${id}-versions`) || 'null'); if (Array.isArray(v)) return v; } catch { /* unreadable: start a list */ }
    return (SEED_VERSIONS[id] || []).slice();
  }

  function init(el) {
    if (!el || el.dataset.ready) return;
    const id = el.dataset.note;
    el.dataset.ready = '1';
    el.classList.add('note');
    if (el.hasAttribute('data-compact')) el.classList.add('compact');
    let html = get(`rc-note-${id}`);
    if (html === null) html = SEED[id] || '<p></p>';
    let vers = versions(id);
    let lastSnap = 0;
    let lastSaved = now();
    let timer = 0;
    const name = id;

    el.innerHTML = `<div class="nt-bar" role="toolbar" aria-label="Text style">
        <button type="button" class="nt-b sz" data-pop="size" title="Text size">${icon('type')}<span class="lbl">Normal</span>${icon('chevdown', 'chev')}</button>
        <span class="nt-sep"></span>
        <button type="button" class="nt-b b" data-cmd="bold" title="Bold (Ctrl+B)" aria-pressed="false">B</button>
        <button type="button" class="nt-b i" data-cmd="italic" title="Italic (Ctrl+I)" aria-pressed="false">I</button>
        <button type="button" class="nt-b u" data-cmd="underline" title="Underline (Ctrl+U)" aria-pressed="false">U</button>
        <span class="nt-sep"></span>
        <button type="button" class="nt-b" data-pop="color" title="Text colour"><span class="swatch">A<i></i></span>${icon('chevdown', 'chev')}</button>
        <button type="button" class="nt-b" data-pop="mark" title="Highlight"><span class="mark">ab</span>${icon('chevdown', 'chev')}</button>
        <span class="nt-sp"></span>
        <button type="button" class="nt-b" data-pop="versions" title="Earlier versions">${icon('history')}<span class="lbl">Versions</span></button>
      </div>
      <div class="nt-body" contenteditable="true" spellcheck="true" role="textbox" aria-multiline="true" aria-label="Notes for ${name}">${html}</div>
      <div class="nt-foot"><span class="ok">${icon('check')}<span class="st">Saved ${hhmm(lastSaved)}</span></span><span class="vc"></span><span class="sp"></span><span class="keep">Kept until you delete it</span></div>`;

    const bodyEl = el.querySelector('.nt-body');
    const foot = el.querySelector('.nt-foot');
    const setFoot = (state) => {
      const ok = foot.querySelector('.ok, .warn');
      if (state === 'blocked') {
        ok.className = 'warn';
        ok.innerHTML = `${icon('alert')}<span class="st">Not saved: this browser blocks storage. Copy your text.</span>`;
      } else {
        ok.className = 'ok';
        ok.innerHTML = `${icon(state === 'saving' ? 'clock' : 'check')}<span class="st">${state === 'saving' ? 'Saving…' : 'Saved ' + hhmm(lastSaved)}</span>`;
      }
      foot.querySelector('.vc').textContent = `· ${vers.length} earlier version${vers.length === 1 ? '' : 's'}`;
    };
    setFoot('saved');

    // keep `keep` (default: the text saved last) as a version; at most one a minute unless forced
    const snapshot = (force, keep) => {
      const now = Date.now();
      if (!force && now - lastSnap < 60000) return;
      const prevHtml = keep ?? get(`rc-note-${id}`) ?? html;
      const d = now();
      if (!vers.length || vers[0].html !== prevHtml) vers.unshift({ t: new Date(d - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16), html: prevHtml });
      lastSnap = now;
      put(`rc-note-${id}-versions`, JSON.stringify(vers));
    };
    const save = () => {
      snapshot(false);
      const ok = put(`rc-note-${id}`, bodyEl.innerHTML);
      lastSaved = now();
      setFoot(ok ? 'saved' : 'blocked');
    };
    bodyEl.addEventListener('input', () => {
      setFoot('saving');
      clearTimeout(timer);
      timer = setTimeout(save, 700);
    });
    addEventListener('beforeunload', () => { if (timer) { clearTimeout(timer); save(); } });
    // paste as plain text, so pasted pages keep the note tidy
    bodyEl.addEventListener('paste', e => {
      e.preventDefault();
      document.execCommand('insertText', false, (e.clipboardData || window.clipboardData).getData('text/plain'));
    });

    /* ----- formatting ----- */
    let saved = null;   // the selection, kept while a pop-up is open
    const keepSel = () => {
      const s = getSelection();
      if (s.rangeCount && bodyEl.contains(s.anchorNode)) saved = s.getRangeAt(0).cloneRange();
    };
    const restoreSel = () => {
      bodyEl.focus();
      if (saved) { const s = getSelection(); s.removeAllRanges(); s.addRange(saved); }
    };
    const tidy = () => bodyEl.querySelectorAll('span:not([class])').forEach(x => {
      if (!x.getAttribute('style')) x.replaceWith(...x.childNodes);
    });
    const exec = (cmd, val) => {
      restoreSel();
      document.execCommand('styleWithCSS', false, true);
      document.execCommand(cmd, false, val);
      bodyEl.dispatchEvent(new Event('input'));
      refresh();
    };
    // "Default" colour and "None" highlight: mark the selection with a throwaway colour, then remove it
    const clearProp = (cmd, prop) => {
      restoreSel();
      document.execCommand('styleWithCSS', false, true);
      document.execCommand(cmd, false, '#010203');
      bodyEl.querySelectorAll('[style]').forEach(x => {
        if (x.style[prop] !== 'rgb(1, 2, 3)') return;
        x.style[prop] = '';
        x.querySelectorAll('[style]').forEach(y => { y.style[prop] = ''; });
      });
      tidy();
      bodyEl.dispatchEvent(new Event('input'));
      refresh();
    };
    const setSize = px => {
      restoreSel();
      document.execCommand('styleWithCSS', false, false);
      document.execCommand('fontSize', false, '7');
      let last = null;
      bodyEl.querySelectorAll('font[size="7"]').forEach(f => {
        const s = document.createElement('span');
        if (px) s.style.fontSize = px;
        s.innerHTML = f.innerHTML;
        s.querySelectorAll('[style*="font-size"]').forEach(x => { x.style.fontSize = ''; });
        f.replaceWith(s);
        last = s;
      });
      if (last) { const r = document.createRange(); r.selectNodeContents(last); const s = getSelection(); s.removeAllRanges(); s.addRange(r); }
      document.execCommand('styleWithCSS', false, true);
      if (!px) tidy();
      bodyEl.dispatchEvent(new Event('input'));
      refresh();
    };

    const refresh = () => {
      const s = getSelection();
      if (!s.rangeCount || !bodyEl.contains(s.anchorNode)) return;
      ['bold', 'italic', 'underline'].forEach(c => {
        const b = el.querySelector(`[data-cmd="${c}"]`);
        const on = document.queryCommandState(c);
        b.classList.toggle('on', on);
        b.setAttribute('aria-pressed', on);
      });
      const node = s.anchorNode.nodeType === 1 ? s.anchorNode : s.anchorNode.parentElement;
      const fs = parseFloat(getComputedStyle(node).fontSize);
      const lbl = fs < 13 ? 'Small' : fs < 15 ? 'Normal' : fs < 19 ? 'Large' : 'Heading';
      el.querySelector('.sz .lbl').textContent = lbl;
      const col = node.closest('[style*="color"]:not([style*="background-color"])');
      el.querySelector('.swatch i').style.setProperty('--cur', col ? getComputedStyle(col).color : 'var(--text)');
    };
    document.addEventListener('selectionchange', refresh);

    /* ----- pop-ups ----- */
    const close = () => el.querySelectorAll('.nt-pop').forEach(p => p.remove());
    const pop = (btn, inner, wide) => {
      close();
      el.insertAdjacentHTML('beforeend', `<div class="nt-pop" role="dialog">${inner}</div>`);
      const p = el.lastElementChild;
      const er = el.getBoundingClientRect(), br = btn.getBoundingClientRect();
      const z = er.width / el.offsetWidth || 1;   // the window may be scaled
      let left = (br.left - er.left) / z;
      p.style.top = `${(br.bottom - er.top) / z + 4}px`;
      p.style.left = `${Math.max(4, Math.min(left, el.offsetWidth - (wide ? 290 : 180)))}px`;
      return p;
    };
    el.querySelector('.nt-bar').addEventListener('mousedown', e => { if (e.target.closest('button')) { keepSel(); e.preventDefault(); } });
    el.addEventListener('click', e => {
      const b = e.target.closest('button');
      if (!b || !el.contains(b)) { if (!e.target.closest('.nt-pop')) close(); return; }
      if (b.dataset.cmd) { close(); exec(b.dataset.cmd); return; }
      if (b.dataset.size !== undefined) { close(); setSize(b.dataset.size); return; }
      if (b.dataset.color !== undefined) { close(); if (b.dataset.color) exec('foreColor', b.dataset.color); else clearProp('foreColor', 'color'); return; }
      if (b.dataset.mark !== undefined) { close(); if (b.dataset.mark) exec('hiliteColor', b.dataset.mark); else clearProp('hiliteColor', 'backgroundColor'); return; }
      if (b.dataset.restore !== undefined) { restore(+b.dataset.restore); return; }
      const kind = b.dataset.pop;
      if (!kind) return;
      if (el.querySelector(`.nt-pop[data-kind="${kind}"]`)) { close(); return; }
      let p;
      if (kind === 'size') {
        p = pop(b, `<div class="ttl">Text size</div>${SIZES.map(([n, px]) =>
          `<button type="button" class="opt" data-size="${px}" style="font-size:${px || '13.5px'};${n === 'Heading' ? 'font-weight:800' : ''}">${n}</button>`).join('')}`);
      } else if (kind === 'color') {
        p = pop(b, `<div class="ttl">Text colour</div><div class="sws">${COLORS.map(([n, c]) =>
          `<button type="button" class="sw2" data-color="${c}" title="${n}" style="color:${c || 'var(--text)'}">A</button>`).join('')}</div>`);
      } else if (kind === 'mark') {
        p = pop(b, `<div class="ttl">Highlight</div><div class="sws">${MARKS.map(([n, c]) =>
          `<button type="button" class="sw2" data-mark="${c}" title="${n}" style="background:${c || 'var(--surface)'};color:#2B2839">${c ? '' : icon('x')}</button>`).join('')}</div>`);
      } else if (kind === 'versions') {
        p = pop(b, `<div class="ttl">Earlier versions · never deleted by the app</div><div class="vlist">${vers.length ? vers.map((v, k) =>
          `<div class="vrow"><span><b>${when(v.t)}</b><small>${R().esc(textOf(v.html).slice(0, 70) || '(empty)')}</small></span>
            <button type="button" class="btn sm" data-restore="${k}">${icon('undo')}Restore</button></div>`).join('')
          : '<div class="hint">No earlier versions yet. One is kept each time you change the note, at most one a minute.</div>'}</div>
          <div class="hint" style="margin-top:6px">Restoring keeps the current text as a version first.</div>`, true);
        p.style.width = '290px';
      }
      p.dataset.kind = kind;
    });
    document.addEventListener('mousedown', e => { if (!el.contains(e.target)) close(); });
    document.addEventListener('keydown', e => { if (e.key === 'Escape') close(); });

    const restore = k => {
      const v = vers[k];
      if (!v) return;
      clearTimeout(timer);
      snapshot(true, bodyEl.innerHTML);   // keep what is there now, saved or not
      bodyEl.innerHTML = v.html;
      put(`rc-note-${id}`, bodyEl.innerHTML);
      lastSaved = now();
      close();
      setFoot('saved');
      if (R().toast) R().toast(`Restored the version from ${when(v.t)}. The text before it is kept as a version.`);
    };

    // swatches in the toolbar follow the theme
    el.querySelector('.mark').style.setProperty('--cur', MARKS[1][1]);
  }

  const initAll = (scope = document) => scope.querySelectorAll('[data-note]').forEach(init);
  window.RC_NOTES = { init, initAll, SEED, COLORS, MARKS, rgb };
  document.addEventListener('rc:ready', () => initAll());
})();
