'use strict';
// Port forwards (C8): a port on this computer to a port the server can reach, inside the server's own
// SSH connection. The same panel shows in the dock's Ports tab and on the Servers page.
// RC.forwards.panel(srv, {paneId, compact}) -> {el, reload, destroy}
(() => {
  const { api, h, icon, toast } = RC;
  const F = RC.forwards = {};
  const live = new Set(); // panels on the page, told when a server's forwards change

  F.wire = () => {
    RC.on('fwd:update', (serverId) => { for (const p of live) if (p.serverId === serverId) p.reload(); });
  };

  const stateText = (f) => {
    if (!f.on) return f.running ? `Port ${f.local} is used by ${f.running}'s forward now` : 'Off';
    if (f.state === 'waiting') return f.msg || 'Waiting for the connection';
    if (f.state === 'no-answer') return f.msg || 'Nothing answers on the server';
    const n = f.open ? ` · ${RC.plural(f.open, 'link')} open` : '';
    return `On since ${RC.hm(new Date(f.since))}${n}${f.bytes ? ' · ' + RC.bytes(f.bytes) : ''}`;
  };
  const dotCls = (f) => (!f.on ? 'off' : f.state === 'on' ? 'ok' : 'warn');

  F.panel = (srv, o) => {
    o = o || {};
    const paneId = o.paneId || 'fw-' + Math.random().toString(16).slice(2, 12);
    const list = h('div', { class: 'fw-list' });
    const found = h('div', { class: 'fw-found', hidden: true });
    const addB = h('button', { type: 'button', class: 'btn sm soft', title: 'Add forward', onclick: () => edit(null) }, icon('plus'), 'Add');
    const findB = h('button', { type: 'button', class: 'btn sm', title: 'Find on server', onclick: () => find() }, icon('search'), 'Find');
    const el = h('div', { class: 'fw' + (o.compact ? ' compact' : '') },
      h('div', { class: 'fw-h' }, h('span', { class: 'fw-sub', text: `this computer → ${srv.name}` }), h('span', { class: 'end' }, findB, addB)),
      list, found,
      h('p', { class: 'hint fw-hint', text: 'A forward listens only on this computer (127.0.0.1) and runs inside the server\'s SSH connection: no second login.' }));
    let items = [];
    const p = { serverId: srv.id, el, reload, destroy };
    live.add(p);
    RC.sessions.owner(paneId, { name: () => srv.name, step: () => {}, show: () => {} });

    function destroy() { live.delete(p); RC.sessions.unowner(paneId); }

    async function reload() {
      try { items = (await api().Forwards(srv.id)) || []; } catch (e) { items = []; list.replaceChildren(h('p', { class: 'none', text: String(e) })); return; }
      draw();
    }
    function draw() {
      list.replaceChildren();
      if (!items.length) {
        list.append(h('div', { class: 'fw-empty' }, h('b', { text: 'No port forwards yet' }),
          h('span', { text: 'Add one for a web app on the server, such as Jupyter (8888) or TensorBoard (6006). Find lists what listens there.' })));
        return;
      }
      for (const f of items) {
        const sw = RC.toggle(f.on, async (v, b) => {
          b.disabled = true;
          try {
            if (v) await api().StartForward(paneId, srv.id, f.id);
            else await api().StopForward(srv.id, f.id);
          } catch (e) { toast(String(e), 'err', 8000); b.setAttribute('aria-checked', 'false'); }
          b.disabled = false;
          reload();
        }, (f.on ? 'Stop ' : 'Start ') + (f.name || f.port));
        sw.title = f.on ? 'Stop forward' : 'Start forward';
        const openB = h('button', { type: 'button', class: 'btn sm', title: 'Open in browser', dataset: { fwopen: f.id } }, icon('globe'), 'Open');
        openB.addEventListener('click', () => RC.busy(openB, async () => {
          try {
            const u = await api().OpenForward(paneId, srv.id, f.id);
            toast(`Opened ${u} in your browser.`);
          } catch (e) { toast(String(e), 'err', 8000); }
          reload();
        }));
        const more = h('button', { type: 'button', class: 'iconbtn sm', title: 'More', 'aria-label': 'More for ' + (f.name || f.port) }, icon('dots'));
        more.addEventListener('click', () => RC.menu(more, null, [
          { text: 'Copy address', icon: 'copy', fn: () => { RC.rt().ClipboardSetText(f.url); toast(`Copied ${f.url}`); } },
          { text: 'Edit', icon: 'edit', fn: () => edit(f) },
          { text: 'Remove', icon: 'trash', fn: () => remove(f) },
        ]));
        list.append(h('div', { class: 'fw-row', dataset: { fid: f.id, state: f.on ? f.state : 'off' } },
          h('span', { class: 'fw-dot ' + dotCls(f) }),
          h('span', { class: 'meta' },
            h('b', {}, h('span', { class: 'name', text: f.name || 'Port ' + f.port }), f.auto ? h('span', { class: 'fw-tag', text: 'with sessions', title: 'Starts with sessions' }) : null),
            h('span', { class: 'mono' }, `127.0.0.1:${f.local}`, h('span', { class: 'arr', text: ' → ' }), `${f.host}:${f.port}`),
            h('small', { class: 'st', text: stateText(f) })),
          h('span', { class: 'acts' }, openB, sw, more)));
      }
    }

    function edit(f, preset) {
      const v = Object.assign({ id: '', name: '', local: 0, host: 'localhost', port: 0, auto: false }, f || {}, preset || {});
      const name = h('input', { class: 'inp', value: v.name, placeholder: 'Jupyter', maxlength: 40, autofocus: true });
      const port = h('input', { class: 'inp mono', inputmode: 'numeric', value: v.port || '', placeholder: '8888' });
      const host = h('input', { class: 'inp mono', value: v.host, spellcheck: 'false' });
      const local = h('input', { class: 'inp mono', inputmode: 'numeric', value: v.local || '', placeholder: 'same' });
      const auto = RC.toggle(v.auto, () => {}, 'Start with sessions');
      const body = h('div', { class: 'fw-form' },
        RC.field('What it is', name, { name: 'name', help: 'Optional, for you.' }),
        h('div', { class: 'fields2' },
          RC.field('Port on the server', port, { name: 'port' }),
          RC.field('Host, as the server sees it', host, { name: 'host', help: 'localhost: the server itself.' })),
        RC.field('Port on this computer', local, { name: 'local', help: 'Empty: the same port, or the next free one.' }),
        h('label', { class: 'srow' }, h('span', { class: 'meta' }, h('b', { text: 'Start with sessions' }), h('small', { text: 'On by itself when a session to ' + srv.name + ' opens.' })), auto));
      const KNOWN = { 8888: 'Jupyter', 8889: 'Jupyter', 6006: 'TensorBoard', 8501: 'Streamlit', 7860: 'Gradio', 8787: 'RStudio', 8265: 'Ray dashboard' };
      port.addEventListener('input', () => { name.placeholder = KNOWN[port.value] || 'Jupyter'; });
      RC.dialog({
        title: f ? 'Edit port forward' : 'Add port forward', body, cls: 'fw-dlg',
        actions: [{ text: 'Cancel' }, {
          text: f ? 'Save' : 'Add', cls: 'primary', submit: true, fn: async (d) => {
            RC.clearErrs(d.root);
            const pn = parseInt(port.value, 10) || 0;
            let ln = parseInt(local.value, 10) || 0;
            if (!ln && pn) ln = await api().FreeLocalPort(pn >= 1024 ? pn : pn + 8000);
            const r = await api().SaveForward(srv.id, { id: v.id, name: name.value || KNOWN[pn] || '', local: ln, host: host.value, port: pn, auto: auto.getAttribute('aria-checked') === 'true' });
            if (r.field || r.msg) {
              if (!(r.field && RC.fieldErr(d.root, r.field, r.msg))) toast(r.msg, 'err', 8000);
              if (!r.id) return false;
            }
            toast(f ? 'Forward saved.' : `Forward added: 127.0.0.1:${ln} → ${host.value || 'localhost'}:${pn}.`);
            reload();
            return true;
          },
        }],
      });
    }

    function remove(f) {
      RC.dialog({
        title: 'Remove this forward?', body: [h('p', { text: `127.0.0.1:${f.local} → ${f.host}:${f.port}${f.on ? ' stops, and its open links close.' : '.'}` })],
        actions: [{ text: 'Cancel' }, { text: 'Remove', cls: 'danger', fn: async () => { try { await api().RemoveForward(srv.id, f.id); } catch (e) { toast(String(e), 'err'); } reload(); } }],
      });
    }

    async function find() {
      found.hidden = false;
      found.replaceChildren(h('div', { class: 'fw-find-h' }, h('span', { class: 'spin' }), h('span', { text: `Looking on ${srv.name}…` })));
      let ports;
      try { ports = (await api().FindPorts(srv.id)) || []; } catch (e) {
        found.replaceChildren(h('div', { class: 'fw-find-h' }, icon('info'), h('span', { text: String(e) }), closeB()));
        return;
      }
      const head = h('div', { class: 'fw-find-h' }, icon('search'), h('b', { text: ports.length ? `Listening on ${srv.name}` : `Nothing listens on ${srv.name} above port 1023` }), closeB());
      found.replaceChildren(head);
      for (const l of ports) {
        const add = h('button', { type: 'button', class: 'btn sm', disabled: l.saved, title: l.saved ? 'Already saved' : 'Add forward' }, icon(l.saved ? 'check' : 'plus'), l.saved ? 'Saved' : 'Add');
        add.addEventListener('click', async () => {
          const host = l.addr === '127.0.0.1' || l.addr === '::1' || l.addr === '*' || l.addr === '0.0.0.0' || l.addr === '::' ? 'localhost' : l.addr;
          edit(null, { name: l.guess || '', port: l.port, host, local: await api().FreeLocalPort(l.port) });
        });
        found.append(h('div', { class: 'fw-lrow', dataset: { port: l.port } }, h('span', { class: 'mono', text: String(l.port) }),
          h('span', { class: 'meta' }, h('b', { text: l.guess || l.proc || 'Unknown program' }), h('small', { text: [l.proc && l.guess ? l.proc : '', l.addr].filter(Boolean).join(' · ') })), add));
      }
    }
    function closeB() { return h('button', { type: 'button', class: 'iconbtn sm end', title: 'Close', 'aria-label': 'Close the list', onclick: () => { found.hidden = true; } }, icon('x')); }

    reload();
    return p;
  };
})();
