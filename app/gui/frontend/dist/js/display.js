'use strict';
// Remote display (M8): the server's desktop (RDP or VNC) in this computer's own viewer, through the
// server's SSH connection. RC.display.card(srv) -> {el, serverId, reload, destroy}; RC.display.open(srv, paneId)
(() => {
  const { api, h, icon, toast } = RC;
  const D = RC.display = {};
  const live = new Set();

  D.wire = () => {
    RC.on('disp:update', (serverId) => { for (const c of live) if (c.serverId === serverId) c.reload(); });
  };

  // open: start the tunnel and the viewer; the viewer asks for the desktop's password
  D.open = async (srv, paneId, btn) => {
    const run = async () => {
      try {
        const viewer = await api().OpenDisplay(paneId || '', srv.id);
        toast(`${srv.name}'s desktop is opening in ${viewer}. It asks for the desktop's password.`, 'ok', 6000);
      } catch (e) { toast(String(e), 'err', 10000); }
    };
    if (btn) await RC.busy(btn, run); else await run();
  };

  const DEF = { rdp: 3389, vnc: 5900 };

  D.edit = (srv, cur, done) => {
    let kind = (cur && cur.kind) || 'rdp';
    const port = h('input', { class: 'inp mono', inputmode: 'numeric', value: cur && cur.port ? cur.port : '', placeholder: String(DEF[kind]) });
    const host = h('input', { class: 'inp mono', value: (cur && cur.host) || 'localhost', spellcheck: 'false' });
    const user = h('input', { class: 'inp mono', value: (cur && cur.user) || '', spellcheck: 'false', autocomplete: 'off', maxlength: 64 });
    const userF = RC.field('Desktop user', user, { name: 'duser', help: 'Optional. The password is asked each time, never saved.' });
    const kindSeg = RC.seg([['rdp', 'RDP'], ['vnc', 'VNC']], kind, (v) => { kind = v; port.placeholder = String(DEF[v]); userF.hidden = v === 'vnc'; });
    userF.hidden = kind === 'vnc';
    const body = h('div', { class: 'fw-form dp-form' },
      RC.field('Kind', kindSeg, { name: 'kind', help: 'RDP: GNOME Remote Desktop, xrdp, Windows. VNC: older servers.' }),
      h('div', { class: 'fields2' },
        RC.field('Port on the server', port, { name: 'dport', help: 'Empty: the usual one.' }),
        RC.field('Host, as the server sees it', host, { name: 'dhost', help: 'localhost: the server itself.' })),
      userF);
    RC.dialog({
      title: cur && cur.set ? 'Edit remote display' : 'Set up remote display', body, cls: 'fw-dlg dp-dlg',
      actions: [{ text: 'Cancel' }, {
        text: 'Save', cls: 'primary', submit: true, fn: async (d) => {
          RC.clearErrs(d.root);
          const r = await api().SaveDisplay(srv.id, { kind, host: host.value, port: parseInt(port.value, 10) || 0, user: kind === 'vnc' ? '' : user.value });
          if (r.field || r.msg) {
            if (!(r.field && RC.fieldErr(d.root, r.field, r.msg))) toast(r.msg, 'err', 8000);
            return false;
          }
          toast('Remote display saved.');
          if (done) done(r.display);
          RC.servers.load();
          return true;
        },
      }],
    });
  };

  D.card = (srv) => {
    const paneId = 'dp-' + Math.random().toString(16).slice(2, 12);
    const box = h('div', { class: 'fw dp' });
    const c = { serverId: srv.id, el: box, reload, destroy };
    live.add(c);
    RC.sessions.owner(paneId, { name: () => srv.name, step: () => {}, show: () => {} });
    let v = null;

    function destroy() { live.delete(c); RC.sessions.unowner(paneId); }

    async function reload() {
      try { v = await api().Display(srv.id); } catch (e) { box.replaceChildren(h('p', { class: 'none', text: String(e) })); return; }
      draw();
    }
    function stateText() {
      if (!v.on) return 'Closed';
      if (v.state === 'waiting') return v.msg || 'Waiting for the connection';
      if (v.state === 'no-answer') return v.msg || 'Nothing answers on the server';
      const links = v.links ? ` · ${RC.plural(v.links, 'link')}` : ' · waiting for the viewer';
      return `Open in ${v.viewer} since ${RC.hm(new Date(v.since))}${links}`;
    }
    function draw() {
      if (!v.set) {
        box.replaceChildren(h('div', { class: 'fw-empty' }, h('b', { text: 'No remote display' }),
          h('span', { text: 'See this server\'s desktop in your RDP or VNC viewer, through its SSH connection.' }),
          h('button', { type: 'button', class: 'btn sm soft', title: 'Set up display', onclick: () => D.edit(srv, v, () => reload()) }, icon('plus'), 'Set up')));
        return;
      }
      const openB = h('button', { type: 'button', class: 'btn sm primary', title: v.on ? 'Show viewer again' : 'Open remote desktop', dataset: { dpopen: '1' } }, icon('monitor'), v.on ? 'Show' : 'Open');
      openB.addEventListener('click', () => D.open(srv, paneId, openB).then(reload));
      const closeB = v.on ? h('button', { type: 'button', class: 'btn sm', title: 'Close remote desktop', dataset: { dpclose: '1' }, onclick: async () => { await api().CloseDisplay(srv.id); reload(); } }, icon('x'), 'Close') : null;
      const more = h('button', { type: 'button', class: 'iconbtn sm', title: 'More', 'aria-label': 'More for the remote display' }, icon('dots'));
      more.addEventListener('click', () => RC.menu(more, null, [
        { text: 'Edit', icon: 'edit', fn: () => D.edit(srv, v, () => reload()) },
        { text: 'Remove', icon: 'trash', fn: () => remove() },
      ]));
      box.replaceChildren(
        h('div', { class: 'fw-row', dataset: { state: v.on ? (v.state || 'on') : 'off' } },
          h('span', { class: 'fw-dot ' + (!v.on ? 'off' : v.state === 'on' ? 'ok' : 'warn') }),
          h('span', { class: 'meta' },
            h('b', {}, h('span', { class: 'name', text: v.label + (v.user ? ' · ' + v.user : '') })),
            h('span', { class: 'mono' }, `127.0.0.1:${v.local}`, h('span', { class: 'arr', text: ' → ' }), v.target),
            h('small', { class: 'st', text: stateText() })),
          h('span', { class: 'acts' }, closeB, openB, more)),
        h('p', { class: 'hint fw-hint', text: 'Inside the SSH connection; the desktop\'s port stays closed to the network. It closes when this app locks.' }));
    }
    function remove() {
      RC.dialog({
        title: 'Remove the remote display?', body: [h('p', { text: v.on ? 'The desktop closes now.' : 'Nothing on the server changes.' })],
        actions: [{ text: 'Cancel' }, { text: 'Remove', cls: 'danger', fn: async () => {
          const r = await api().SaveDisplay(srv.id, { kind: '', host: '', port: 0, user: '' });
          if (r.msg) toast(r.msg, 'err');
          RC.servers.load();
          reload();
        } }],
      });
    }
    reload();
    return c;
  };
})();
