'use strict';
// Work notes (section 5.8): one note per server, in the vault. The same note shows on the Servers page
// and in the dock's Notes tab. It saves as you type; each change keeps the text before it as a version
// (at most one a minute), versions are never deleted by the app, and a restore keeps the current text
// first. Only you can delete a note, with the PIN.
(() => {
  const { api, h, icon, toast, dialog } = RC;
  const N = RC.notes = {};
  const SIZES = [['Small', '12px'], ['Normal', ''], ['Large', '17px'], ['Heading', '21px']];
  // text colours: readable on white; the dark theme shows a lighter twin of each (m5.css)
  const COLORS = [['Default', ''], ['Violet', '#6650D6'], ['Green', '#237A56'], ['Orange', '#A4570F'],
    ['Rose', '#B3365F'], ['Blue', '#2F69B0'], ['Teal', '#1A7486']];
  const MARKS = [['None', ''], ['Yellow', '#FFF1A8'], ['Mint', '#CDEFD9'], ['Peach', '#FFDCC2'], ['Pink', '#FBD3E2'],
    ['Sky', '#D3E8FB'], ['Lavender', '#E3DCFD']];
  const WHY = { edit: '', other: 'changed in another view', restore: 'before a restore' };
  const live = new Set(); // editors on screen

  const hm = (ms) => new Date(ms).toTimeString().slice(0, 5);
  const when = (ms) => (RC.keys && RC.keys.whenText ? RC.keys.whenText(ms) : new Date(ms).toLocaleString());

  // editor(serverId, {view, name, compact}): an element that edits the server's note
  N.editor = (serverId, o) => {
    o = o || {};
    const view = o.view || 'page';
    const ed = { serverId, view, ver: 0, saved: 0, versions: 0, dirty: false, saving: null, timer: 0, gone: false, failed: '' };
    const body = h('div', { class: 'nt-body', contenteditable: 'true', spellcheck: 'true', role: 'textbox', 'aria-multiline': 'true',
      'aria-label': `Note for ${o.name || 'this server'}` });
    const st = h('span', { class: 'ok' });
    const vc = h('span', { class: 'vc' });
    const foot = h('div', { class: 'nt-foot' }, st, vc, h('span', { class: 'sp' }), h('span', { class: 'keep', text: 'Kept until you delete it' }));
    const b = (cls, title, kids, data) => h('button', Object.assign({ type: 'button', class: 'nt-b ' + cls, title }, data || {}), ...kids);
    const szLbl = h('span', { class: 'lbl', text: 'Normal' });
    const swatch = h('i');
    const bar = h('div', { class: 'nt-bar', role: 'toolbar', 'aria-label': 'Text style' },
      b('sz', 'Text size', [icon('type'), szLbl, icon('chevdown')], { dataset: { pop: 'size' } }),
      h('span', { class: 'nt-sep' }),
      b('b', 'Bold', ['B'], { dataset: { cmd: 'bold' }, kbd: 'Ctrl+B', 'aria-pressed': 'false' }),
      b('i', 'Italic', ['I'], { dataset: { cmd: 'italic' }, kbd: 'Ctrl+I', 'aria-pressed': 'false' }),
      b('u', 'Underline', ['U'], { dataset: { cmd: 'underline' }, kbd: 'Ctrl+U', 'aria-pressed': 'false' }),
      h('span', { class: 'nt-sep' }),
      b('', 'Text colour', [h('span', { class: 'swatch' }, 'A', swatch), icon('chevdown')], { dataset: { pop: 'color' } }),
      b('', 'Highlight', [h('span', { class: 'mark', style: `--cur:${MARKS[1][1]}`, text: 'ab' }), icon('chevdown')], { dataset: { pop: 'mark' } }),
      h('span', { class: 'nt-sp' }),
      b('vers', 'Earlier versions', [icon('history'), h('span', { class: 'lbl', text: 'Versions' })], { dataset: { pop: 'versions' } }));
    const el = h('div', { class: 'note' + (o.compact ? ' compact' : ''), dataset: { note: serverId } }, bar, body, foot);
    ed.el = el;
    ed.body = body;

    const setFoot = (state) => {
      if (state === 'err') {
        st.className = 'err-t';
        st.replaceChildren(icon('alert'), h('span', { text: `Not saved: ${ed.failed}` }));
      } else if (state === 'saving') {
        st.className = 'ok';
        st.replaceChildren(icon('clock'), h('span', { text: 'Saving…' }));
      } else {
        st.className = 'ok';
        st.replaceChildren(icon('check'), h('span', { text: ed.saved ? `Saved ${hm(ed.saved)}` : 'Nothing written yet' }));
      }
      vc.textContent = `· ${RC.plural(ed.versions, 'earlier version')}`;
    };

    ed.load = async () => {
      let n;
      try { n = await api().Note(serverId); } catch (e) { ed.failed = String(e); setFoot('err'); return; }
      if (ed.gone) return;
      body.innerHTML = n.html || '';
      Object.assign(ed, { ver: n.ver, saved: n.saved, versions: n.versions, dirty: false, failed: '' });
      setFoot('saved');
    };

    const save = async () => {
      clearTimeout(ed.timer);
      ed.timer = 0;
      if (ed.saving) { await ed.saving; if (!ed.dirty) return; }
      if (!ed.dirty || !RC.state.unlocked) return;
      ed.dirty = false;
      const html = body.innerHTML;
      ed.saving = (async () => {
        try {
          const n = await api().SaveNote(serverId, html, ed.ver, view);
          Object.assign(ed, { ver: n.ver, saved: n.saved || ed.saved, versions: n.versions, failed: '' });
          if (!ed.dirty) setFoot('saved');
        } catch (e) {
          ed.dirty = true; // try again with the next change, or at flush
          ed.failed = String(e).replace(/^Error: /, '');
          setFoot('err');
        }
      })();
      await ed.saving;
      ed.saving = null;
    };
    ed.flush = () => save();
    body.addEventListener('input', () => {
      ed.dirty = true;
      setFoot('saving');
      clearTimeout(ed.timer);
      ed.timer = setTimeout(save, 700);
    });
    body.addEventListener('blur', () => { if (ed.dirty) save(); });
    // paste as plain text: pasted pages keep the note tidy, and nothing pasted can run
    body.addEventListener('paste', (e) => {
      e.preventDefault();
      const t = (e.clipboardData && e.clipboardData.getData('text/plain')) || '';
      document.execCommand('insertText', false, t);
    });
    body.addEventListener('drop', (e) => {
      e.preventDefault();
      const t = e.dataTransfer && e.dataTransfer.getData('text/plain');
      if (t) document.execCommand('insertText', false, t);
    });
    body.addEventListener('keydown', (e) => { e.stopPropagation(); if (e.key === 'Escape') closePop(); }); // the window's keys stay out of the note

    /* ----- formatting ----- */
    let sel = null; // the selection, kept while a pop-up is open
    const keepSel = () => {
      const s = getSelection();
      if (s.rangeCount && body.contains(s.anchorNode)) sel = s.getRangeAt(0).cloneRange();
    };
    const restoreSel = () => {
      body.focus();
      if (sel) { const s = getSelection(); s.removeAllRanges(); s.addRange(sel); }
    };
    const changed = () => body.dispatchEvent(new Event('input'));
    const tidy = () => body.querySelectorAll('span:not([class])').forEach((x) => { if (!x.getAttribute('style')) x.replaceWith(...x.childNodes); });
    const exec = (cmd, val) => {
      restoreSel();
      document.execCommand('styleWithCSS', false, true);
      document.execCommand(cmd, false, val);
      changed();
      refresh();
    };
    // "Default" colour and "None" highlight: mark the selection with a throwaway colour, then take it off
    const clearProp = (cmd, prop) => {
      restoreSel();
      document.execCommand('styleWithCSS', false, true);
      document.execCommand(cmd, false, '#010203');
      body.querySelectorAll('[style]').forEach((x) => {
        if (x.style[prop] !== 'rgb(1, 2, 3)') return;
        x.style[prop] = '';
        x.querySelectorAll('[style]').forEach((y) => { y.style[prop] = ''; });
      });
      tidy();
      changed();
      refresh();
    };
    const setSize = (px) => {
      restoreSel();
      document.execCommand('styleWithCSS', false, false);
      document.execCommand('fontSize', false, '7');
      let last = null;
      body.querySelectorAll('font[size="7"]').forEach((f) => {
        const s = document.createElement('span');
        if (px) s.style.fontSize = px;
        s.append(...f.childNodes);
        s.querySelectorAll('[style*="font-size"]').forEach((x) => { x.style.fontSize = ''; });
        f.replaceWith(s);
        last = s;
      });
      if (last) { const r = document.createRange(); r.selectNodeContents(last); const s = getSelection(); s.removeAllRanges(); s.addRange(r); }
      document.execCommand('styleWithCSS', false, true);
      if (!px) tidy();
      changed();
      refresh();
    };
    const refresh = () => {
      const s = getSelection();
      if (!s.rangeCount || !body.contains(s.anchorNode)) return;
      for (const c of ['bold', 'italic', 'underline']) {
        const btn = bar.querySelector(`[data-cmd="${c}"]`);
        const on = document.queryCommandState(c);
        btn.classList.toggle('on', on);
        btn.setAttribute('aria-pressed', String(on));
      }
      const node = s.anchorNode.nodeType === 1 ? s.anchorNode : s.anchorNode.parentElement;
      const fs = parseFloat(getComputedStyle(node).fontSize);
      szLbl.textContent = fs < 13 ? 'Small' : fs < 15 ? 'Normal' : fs < 19 ? 'Large' : 'Heading';
      const col = node.closest('[style*="color"]:not([style*="background-color"])');
      swatch.style.setProperty('--cur', col ? getComputedStyle(col).color : 'var(--text)');
    };
    const onSel = () => { if (el.isConnected) refresh(); };
    document.addEventListener('selectionchange', onSel);

    /* ----- pop-ups ----- */
    const closePop = () => el.querySelectorAll('.nt-pop').forEach((p) => p.remove());
    const pop = (btn, kind, kids, wide) => {
      closePop();
      const p = h('div', { class: 'nt-pop', role: 'dialog', dataset: { kind } }, ...kids);
      el.append(p);
      const er = el.getBoundingClientRect();
      const br = btn.getBoundingClientRect();
      const w = wide ? Math.min(320, el.offsetWidth - 8) : 180;
      if (wide) p.style.width = `${w}px`;
      p.style.top = `${br.bottom - er.top + 4}px`;
      p.style.left = `${Math.max(4, Math.min(br.left - er.left, el.offsetWidth - w - 4))}px`;
      return p;
    };
    bar.addEventListener('mousedown', (e) => { if (e.target.closest('button')) { keepSel(); e.preventDefault(); } });
    el.addEventListener('click', (e) => {
      const btn = e.target.closest('button');
      if (!btn || !el.contains(btn)) return;
      const d = btn.dataset;
      if (d.cmd) { closePop(); exec(d.cmd); return; }
      if (d.size !== undefined) { closePop(); setSize(d.size); return; }
      if (d.color !== undefined) { closePop(); if (d.color) exec('foreColor', d.color); else clearProp('foreColor', 'color'); return; }
      if (d.mark !== undefined) { closePop(); if (d.mark) exec('hiliteColor', d.mark); else clearProp('hiliteColor', 'backgroundColor'); return; }
      const kind = d.pop;
      if (!kind) return;
      if (el.querySelector(`.nt-pop[data-kind="${kind}"]`)) { closePop(); return; }
      if (kind === 'size') {
        pop(btn, kind, [h('div', { class: 'ttl', text: 'Text size' }), ...SIZES.map(([n, px]) =>
          h('button', { type: 'button', class: 'opt', dataset: { size: px }, style: `font-size:${px || '13.5px'};${n === 'Heading' ? 'font-weight:800' : ''}`, text: n }))]);
      } else if (kind === 'color') {
        pop(btn, kind, [h('div', { class: 'ttl', text: 'Text colour' }), h('div', { class: 'sws' }, ...COLORS.map(([n, c]) =>
          h('button', { type: 'button', class: 'sw2', title: n, dataset: { color: c }, style: `color:${c || 'var(--text)'}`, text: 'A' })))]);
      } else if (kind === 'mark') {
        pop(btn, kind, [h('div', { class: 'ttl', text: 'Highlight' }), h('div', { class: 'sws' }, ...MARKS.map(([n, c]) =>
          h('button', { type: 'button', class: 'sw2', title: n, dataset: { mark: c }, style: `background:${c || 'var(--surface)'};color:#2B2839` }, c ? null : icon('x'))))]);
      } else if (kind === 'versions') {
        versions(btn);
      }
    });
    const outside = (e) => { if (!el.contains(e.target)) closePop(); };
    document.addEventListener('mousedown', outside);

    async function versions(btn) {
      await save();
      const list = h('div', { class: 'vlist' }, h('div', { class: 'hint' }, h('span', { class: 'spin' })));
      const p = pop(btn, 'versions', [h('div', { class: 'ttl', text: 'Earlier versions · never deleted by the app' }), list,
        h('div', { class: 'vfoot' }, h('span', { class: 'hint grow', text: 'Restoring keeps the current text as a version first.' }),
          h('button', { type: 'button', class: 'btn sm ghost danger', title: 'Delete with PIN', onclick: () => { closePop(); askDelete(); } }, icon('trash'), 'Delete note'))], true);
      let vs;
      try { vs = (await api().NoteVersions(serverId)) || []; } catch (e) { list.replaceChildren(h('div', { class: 'hint', text: String(e) })); return; }
      if (!p.isConnected) return;
      if (!vs.length) {
        list.replaceChildren(h('div', { class: 'hint', text: 'No earlier versions yet. One is kept when you change the note, at most one a minute.' }));
        return;
      }
      list.replaceChildren(...vs.map((v) => h('div', { class: 'vrow', dataset: { id: v.id } },
        h('span', {}, h('b', {}, when(v.at), WHY[v.why] ? h('span', { class: 'why', text: WHY[v.why] }) : null), h('small', { text: v.preview || '(empty)' })),
        h('span', { class: 'acts' },
          h('button', { type: 'button', class: 'iconbtn sm', title: 'Look at it', onclick: () => preview(v) }, icon('eye')),
          h('button', { type: 'button', class: 'btn sm', title: 'Bring it back', onclick: () => restore(v) }, icon('undo'), 'Restore')))));
    }
    async function preview(v) {
      closePop();
      let html = '';
      try { html = await api().NoteVersion(serverId, v.id); } catch (e) { toast(String(e), 'err'); return; }
      const box = h('div', { class: 'nt-prev nt-body' });
      box.innerHTML = html || '<p class="nt-empty">(empty)</p>'; // cleaned by Go: only the editor's markup
      dialog({ title: `The note on ${when(v.at)}`, wide: true, body: [box],
        actions: [{ text: 'Close' }, { text: 'Restore this version', cls: 'primary', fn: () => restore(v) }] });
    }
    async function restore(v) {
      closePop();
      await save();
      try {
        const n = await api().RestoreNote(serverId, v.id, view);
        Object.assign(ed, { ver: n.ver, saved: n.saved, versions: n.versions, dirty: false });
        body.innerHTML = n.html || '';
        setFoot('saved');
        toast(`Restored the version from ${when(v.at)}. The text before it is kept as a version.`);
      } catch (e) { toast(String(e), 'err'); }
    }
    function askDelete() {
      const name = o.name || 'this server';
      dialog({ title: `Delete the note for ${name}?`,
        body: [h('p', { text: `The note and ${RC.plural(ed.versions, 'earlier version')} are deleted for good. Nothing else deletes a note: only you, with your PIN.` })],
        actions: [{ text: 'Keep it' }, { text: 'Delete…', cls: 'danger', fn: () => {
          setTimeout(() => RC.keys.askPIN({ title: 'Enter your PIN to delete the note', sub: name, ok: 'Delete note',
            notes: [['alert', 'The note and every version go. This can\'t be undone.']] },
          async (pin) => {
            clearTimeout(ed.timer);
            ed.dirty = false;
            const r = await api().DeleteNote(serverId, pin);
            if (r.msg) return r;
            toast(`The note for ${name} is deleted.`);
            await ed.load();
            return null;
          }));
        } }] });
    }

    ed.destroy = async () => {
      if (ed.gone) return;
      await save();
      ed.gone = true;
      live.delete(ed);
      document.removeEventListener('selectionchange', onSel);
      document.removeEventListener('mousedown', outside);
    };
    // another view saved this note: show it, unless something typed here is still to be saved
    ed.otherSaved = (ev) => {
      if (ev.server !== serverId || ev.view === view || ev.ver === ed.ver) return;
      if (ed.dirty || ed.saving || ed.timer) return; // the next save keeps the other text as a version
      if (document.activeElement === body) { ed.stale = true; return; }
      ed.load();
    };
    body.addEventListener('blur', () => { if (ed.stale && !ed.dirty) { ed.stale = false; ed.load(); } });
    live.add(ed);
    setFoot('saving');
    st.replaceChildren(h('span', { class: 'spin' }));
    ed.load();
    return ed;
  };

  N.flushAll = () => Promise.all([...live].map((e) => e.flush()));
  N.dropAll = () => { for (const e of [...live]) { e.gone = true; live.delete(e); e.body.innerHTML = ''; } };
  N.wire = () => RC.on('note:saved', (ev) => { for (const e of live) e.otherSaved(ev); });
})();
// the window losing focus (the screen locking, another app) saves what was typed at once
window.addEventListener('blur', () => { if (RC.state.unlocked) RC.notes.flushAll(); });
