'use strict';
// The start-up pages: sign up (4 steps), sign in, PIN, new PIN, forgot password, the reset pages, errors.
// Each page is drawn fresh into #gateCard, so no typed secret outlives its page.
(() => {
  const { $, api, h, icon, field, fieldErr, clearErrs, formMsg, pwInput, capsWarn, digitBoxes, seg, busy } = RC;
  const G = RC.gates = {};

  const BRAND = {
    signup: 'First, set up a lock only you can open.',
    signin: 'Welcome back. Sign in to open your servers.',
    pin: 'Your servers, behind a lock only you can open.',
    newpin: 'Time for a new PIN.',
    forgot: 'Locked out? Your email gets you back in.',
    reset: 'Locked out? Your email gets you back in.',
    error: 'SRT Studio',
  };

  function page(scr, kids, o) {
    o = o || {};
    const key = scr.name.startsWith('forgot') ? 'forgot' : scr.name.startsWith('reset') ? 'reset' : scr.name;
    $('brandTitle').textContent = BRAND[key] || BRAND.pin;
    const form = h('form', { class: 'auth-card', novalidate: true, autocomplete: 'off' }, kids);
    $('gateCard').replaceChildren(form);
    $('gateSafe').hidden = !!o.noSafe;
    if (o.submit) {
      form.addEventListener('submit', (e) => {
        e.preventDefault();
        const b = form.querySelector('button[type=submit]');
        busy(b, () => o.submit(form));
      });
    }
    setTimeout(() => {
      const f = o.focus || form.querySelector('input:not([type=hidden]):not([tabindex="-1"]), select');
      if (f) f.focus(); else { const t = form.querySelector('h1'); if (t) { t.tabIndex = -1; t.focus(); } }
    });
    return form;
  }
  const lead = (text) => h('p', { class: 'lead', text });
  const title = (text) => h('h1', { text });
  const note = (kind, text, hint) => h('div', { class: 'note-' + kind, role: kind === 'err' ? 'alert' : null },
    icon(kind === 'ok' ? 'check' : kind === 'info' ? 'info' : 'alert'), h('div', {}, h('b', { text }), hint ? h('p', { text: hint }) : null));
  const submit = (text, ic) => h('button', { type: 'submit', class: 'btn primary block', 'data-busy': 'Checking…' }, text, ic ? icon(ic) : null);
  const back = (fn) => h('button', { type: 'button', class: 'btn back', title: 'Previous step', onclick: fn }, icon('arrowleft'), 'Back');
  const bigIc = (name, kind) => h('div', { class: 'big-ic' + (kind ? ' ' + kind : '') }, icon(name));

  // a screen's message: at its field when it has one there, else at the top of the form
  function showMsg(form, scr, before) {
    if (!scr.msg) return;
    if (scr.field && fieldErr(form, scr.field, scr.msg)) return;
    formMsg(form, before || form.querySelector('.field, .digits-cap, .digits'), scr.msg, 'err', scr.hint);
  }

  function steps(n, at, names) {
    const dots = h('div', { class: 'steps-dots' });
    const lbl = h('ol', { class: 'steps-lbl', style: `--n:${n}` });
    names.forEach((nm, i) => {
      dots.append(h('i', { class: i <= at ? 'on' : '' }));
      lbl.append(h('li', { class: i < at ? 'done' : i === at ? 'on' : '' }, i < at ? icon('check') : null, `${i + 1} · ${nm}`));
    });
    return h('div', { class: 'steps', role: 'group', 'aria-label': `Step ${at + 1} of ${n}` }, dots, lbl);
  }

  // ---------- password: strength and rules while it is typed ----------
  function pwRules(inp, who, o) {
    o = o || {};
    const str = h('div', { class: 'strength', 'aria-hidden': 'true' }, h('i'), h('i'), h('i'), h('i'));
    const strL = h('span', { class: 'str-l', 'aria-live': 'polite' });
    const rules = [['long', 'At least 12 characters']];
    if (!o.noId) rules.push(['notId', 'Not your email or username']);
    rules.push(['notCommon', 'Not a common password']);
    const lis = rules.map(([k, t]) => h('li', { dataset: { r: k } }, icon('check'), t));
    const ul = h('ul', { class: 'rules' }, lis);
    let timer = 0, seq = 0;
    const NAMES = ['', 'Too weak', 'Fair', 'Good', 'Strong'];
    async function check() {
      const my = ++seq;
      const w = who();
      const c = await api().CheckPassword(inp.value, w.user || '', w.email || '');
      if (my !== seq) return;
      const empty = inp.value === '';
      lis.forEach((li, i) => {
        const ok = c[rules[i][0]];
        li.className = empty ? '' : ok ? 'ok' : 'bad';
        li.replaceChildren(icon(empty || ok ? 'check' : 'x'), rules[i][1]);
      });
      str.className = 'strength' + (empty ? '' : ' s' + Math.max(1, c.strength));
      strL.textContent = empty ? '' : NAMES[Math.max(1, c.strength)];
    }
    inp.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(check, 120); });
    return { str, strL, ul, check };
  }

  // ======================================================================
  // Sign up: account, questions, recovery code, PIN
  // ======================================================================
  const su = { step: 0, user: '', email: '', pw: '', pw2: '', q1: 0, q2: 1, a1: '', a2: '', last4: '', days: 3, code: '' };
  let questions = [];
  const SU_STEPS = ['Account', 'Questions', 'Recovery code', 'PIN'];
  function wipeSignUp() { Object.assign(su, { step: 0, pw: '', pw2: '', a1: '', a2: '', last4: '', code: '' }); }

  async function signup(scr) {
    if (!questions.length) questions = await api().Questions();
    if (scr.msg && scr.field) {
      su.step = ['user', 'email', 'password', 'again'].includes(scr.field) ? 0 : ['q1', 'q2', 'a1', 'a2'].includes(scr.field) ? 1
        : scr.field === 'last4' ? 2 : 3;
    }
    [suAccount, suQuestions, suCode, suPIN][su.step](scr);
  }

  function suAccount(scr) {
    if (scr.note) su.note = scr.note; // kept when Back comes here again
    const user = h('input', { class: 'inp', name: 'user', maxlength: '32', autocomplete: 'off', autocapitalize: 'off', spellcheck: 'false', value: su.user });
    const email = h('input', { class: 'inp', name: 'email', type: 'email', autocomplete: 'off', spellcheck: 'false', value: su.email });
    const pw2 = h('input', { class: 'inp', type: 'password', name: 'again', autocomplete: 'off', value: su.pw2 });
    const p = pwInput({ name: 'password', also: [pw2] });
    p.inp.value = su.pw;
    const r = pwRules(p.inp, () => ({ user: user.value, email: email.value }));
    for (const i of [user, email]) i.addEventListener('input', () => { if (p.inp.value) r.check(); });
    let days = su.days;
    const form = page(scr, [
      steps(4, 0, SU_STEPS), title('Create your account'), lead('Needed once, on first start. Nothing outside this computer is signed up.'),
      su.note ? note('info', su.note) : null,
      field('Username', user, { name: 'user' }),
      field('Email', email, { name: 'email', help: 'Your sign-in ID. Password-reset links are sent here.' }),
      field('Password', p.wrap, { name: 'password', lblRow: r.strL, extra: [r.str, r.ul, capsWarn(p.inp)] }),
      field('Type the password again', pw2, { name: 'again' }),
      h('div', { class: 'field' }, h('span', { class: 'lbl', text: 'Ask for the password again every' }),
        h('div', { class: 'row' }, seg([[3, '3 days'], [4, '4 days']], days, (v) => { days = v; }), h('span', { class: 'hint', text: 'The PIN is asked at every start.' }))),
      h('div', { class: 'acts' }, submit('Continue', 'arrowright')),
    ], {
      submit: async (f) => {
        clearErrs(f);
        Object.assign(su, { user: user.value.trim(), email: email.value.trim(), pw: p.inp.value, pw2: pw2.value, days });
        const res = await api().CheckAccountStep(su.user, su.email, su.pw, su.pw2);
        if (res.msg) { showMsg(f, res); return; }
        su.step = 1;
        suQuestions({ name: 'signup' });
      },
    });
    if (su.pw) r.check();
    showMsg(form, scr);
  }

  function qSelect(name, value) {
    const s = h('select', { class: 'inp', name });
    questions.forEach((q, i) => s.append(h('option', { value: String(i), text: q })));
    s.value = String(value);
    return s;
  }
  function suQuestions(scr) {
    const q1 = qSelect('q1', su.q1), q2 = qSelect('q2', su.q2);
    const a1 = pwInput({ name: 'a1', label: 'Answer 1' }), a2 = pwInput({ name: 'a2', label: 'Answer 2' });
    a1.inp.value = su.a1;
    a2.inp.value = su.a2;
    const form = page(scr, [
      steps(4, 1, SU_STEPS), title('Choose 2 security questions'),
      lead('Asked, with your email, before a reset link is sent. Capitals and extra spaces don\'t matter. Answers are kept only as hashes.'),
      field('Question 1', q1, { name: 'q1' }), field('Answer 1', a1.wrap, { name: 'a1' }),
      field('Question 2', q2, { name: 'q2' }), field('Answer 2', a2.wrap, { name: 'a2' }),
      h('div', { class: 'acts' }, back(() => { keep(); su.step = 0; suAccount({ name: 'signup' }); }), submit('Continue', 'arrowright')),
    ], {
      submit: async (f) => {
        clearErrs(f);
        keep();
        const res = await api().CheckQuestionsStep(su.q1, su.q2, su.a1, su.a2, su.pw);
        if (res.msg) { showMsg(f, res); return; }
        su.step = 2;
        suCode({ name: 'signup' });
      },
    });
    function keep() { Object.assign(su, { q1: +q1.value, q2: +q2.value, a1: a1.inp.value, a2: a2.inp.value }); }
    showMsg(form, scr);
  }

  function slip(code, email, when) {
    const g = code.split('-');
    const lines = g.length > 3 ? [g.slice(0, Math.ceil(g.length / 2)).join('-'), g.slice(Math.ceil(g.length / 2)).join('-')] : [code];
    return h('div', { class: 'slip' },
      h('div', { class: 'slip-h' }, h('span', {}, icon('key'), 'SRT Studio · recovery code'), h('span', { text: RC.day(when || Date.now()) })),
      h('div', { class: 'slip-code', 'aria-label': 'Recovery code' }, lines.map((l) => h('span', { text: l }))),
      h('p', { class: 'slip-f', text: `For ${email} · works only with the reset link from that email, on this computer` }));
  }
  G.slip = slip;

  async function suCode(scr) {
    if (!su.code) su.code = await api().SignUpCode();
    const last4 = h('input', { class: 'inp last4', name: 'last4', maxlength: '9', autocomplete: 'off', spellcheck: 'false', autocapitalize: 'characters', value: su.last4 });
    const form = page(scr, [
      steps(4, 2, SU_STEPS), title('Print your recovery code'),
      lead('If you forget your password, this code can stand in for your 2 answers. You see it only now, during sign-up.'),
      slip(su.code, su.email),
      h('div', { class: 'slip-acts' }, h('button', { type: 'button', class: 'btn', onclick: () => window.print() }, icon('printer'), 'Print'),
        h('span', { text: 'Or write it down. Capitals and dashes don\'t matter.' })),
      h('ul', { class: 'pts-sm' },
        h('li', {}, icon('lock'), h('span', { text: 'Keep it on paper, away from this computer. The app keeps no copy.' })),
        h('li', {}, icon('refresh'), h('span', { text: 'Lost it? Print a new one in Settings › Account. The old one stops working.' }))),
      field('Type its last 4 characters', h('div', { class: 'last4-row' }, last4, h('span', { class: 'hint', text: 'So we know you have it before you go on.' })), { name: 'last4' }),
      h('div', { class: 'acts' }, back(() => { su.last4 = last4.value; su.step = 1; suQuestions({ name: 'signup' }); }), submit('Continue', 'arrowright')),
    ], {
      focus: last4,
      submit: async (f) => {
        clearErrs(f);
        su.last4 = last4.value;
        const res = await api().CheckCodeEnd(su.last4);
        if (res.msg) { showMsg(f, res); return; }
        su.step = 3;
        suPIN({ name: 'signup' });
      },
    });
    showMsg(form, scr);
  }

  function pinRules(renew) {
    return h('ul', { class: 'pts-sm' },
      h('li', {}, icon('keypad'), h('span', { text: '6 digits, without repeats or runs like 111111 or 123456.' })),
      h('li', {}, icon('calendar'), h('span', { text: renew ? 'Not one of your last 3 PINs. You choose a new one every 30 days.' : 'Asked at every start. You choose a new one every 30 days.' })),
      h('li', {}, icon('alert'), h('span', { text: '5 wrong PINs in a row and SRT Studio asks for your password again.' })));
  }

  function suPIN(scr) {
    const p1 = digitBoxes({ secret: true, name: 'pin', label: 'New PIN, 6 digits', onFull: () => p2.focus() });
    const p2 = digitBoxes({ secret: true, name: 'pin2', label: 'The PIN again', onFull: () => form.requestSubmit() });
    const form = page(scr, [
      steps(4, 3, SU_STEPS), title('Choose your PIN'), lead('SRT Studio asks for it every time it starts or unlocks.'),
      h('p', { class: 'digits-cap', text: 'New PIN' }), h('div', { class: 'field', dataset: { f: 'pin' } }, p1.el, h('div', { class: 'err-msg', hidden: true })),
      h('p', { class: 'digits-cap', text: 'Type it again' }), h('div', { class: 'field', dataset: { f: 'pin2' } }, p2.el, h('div', { class: 'err-msg', hidden: true })),
      pinRules(false),
      h('div', { class: 'acts' }, back(() => { su.step = 2; suCode({ name: 'signup' }); }), submit('Create account', 'check')),
    ], {
      focus: p1.inp,
      submit: async (f) => {
        clearErrs(f);
        if (p1.value().length !== 6) { fieldErr(f, 'pin', 'Use 6 digits.'); p1.bad(); return; }
        const res = await api().SignUp({ user: su.user, email: su.email, password: su.pw, q1: su.q1, q2: su.q2, a1: su.a1, a2: su.a2,
          last4: su.last4, pin: p1.value(), pin2: p2.value(), days: su.days });
        if (res.name === 'signup') {
          p1.clear(); p2.clear();
          if (res.field === 'pin' || res.field === 'pin2') { showMsg(f, res); p1.focus(); return; }
          signup(res);
          return;
        }
        wipeSignUp();
        RC.show(res);
      },
    });
    showMsg(form, scr);
    if (scr.field === 'pin' || scr.field === 'pin2') p1.focus();
  }

  // ======================================================================
  // Sign in, PIN, new PIN
  // ======================================================================
  function signin(scr) {
    const email = h('input', { class: 'inp', name: 'email', type: 'email', autocomplete: 'off', spellcheck: 'false', value: G.lastEmail || '' });
    const p = pwInput({ name: 'password' });
    const days = scr.days || 3;
    const form = page(scr, [
      title('Sign in'), lead(`Your password is asked every ${days} days, and after you sign out or change it.`),
      scr.note ? note('info', scr.note) : null,
      field('Email', email, { name: 'email' }),
      field('Password', p.wrap, { name: 'password', lblRow: h('button', { type: 'button', class: 'link', text: 'Forgot password?', title: 'Reset by email', onclick: () => forgot({ name: 'forgot' }) }),
        extra: capsWarn(p.inp) }),
      h('div', { class: 'acts' }, submit('Sign in', 'arrowright')),
      h('p', { class: 'alt', text: 'Then your PIN. Both are checked on this computer only.' }),
    ], {
      focus: email.value ? p.inp : email,
      submit: async (f) => {
        clearErrs(f);
        if (!email.value.trim()) { fieldErr(f, 'email', 'Type your email.'); return; }
        if (!p.inp.value) { fieldErr(f, 'password', 'Type your password.'); return; }
        G.lastEmail = email.value.trim(); // kept in memory only, until the app closes
        const res = await api().SignIn(G.lastEmail, p.inp.value);
        p.inp.value = '';
        if (res.name === 'signin') {
          clearErrs(f);
          if (res.msg) fieldErr(f, 'password', res.msg);
          return;
        }
        RC.show(res);
      },
    });
    $('ptDays').textContent = `PIN at every start, password every ${days} days.`;
    if (scr.msg) fieldErr(form, 'password', scr.msg);
  }

  function pin(scr) {
    const d = digitBoxes({ secret: true, label: 'PIN, 6 digits', onFull: () => form.requestSubmit() });
    const msg = h('div', { class: 'err-msg', role: 'alert', hidden: !scr.msg, text: scr.msg || '', style: 'text-align:center;margin-top:10px' });
    const form = page(scr, [
      h('div', { class: 'big-ic' }, icon('lock')), title('Enter your PIN'), lead('Asked every time SRT Studio starts or unlocks.'),
      scr.note ? note('info', scr.note) : null,
      h('div', { class: 'field' }, d.el, msg),
      h('div', { class: 'acts' }, submit('Unlock', 'unlock')),
    ], {
      focus: d.inp,
      submit: async () => {
        const v = d.value();
        if (v.length !== 6) { msg.textContent = 'Use 6 digits.'; msg.hidden = false; d.bad(); return; }
        const res = await api().EnterPIN(v);
        d.clear();
        if (res.name === 'pin') {
          msg.textContent = res.msg || '';
          msg.hidden = !res.msg;
          if (res.msg) d.bad();
          return;
        }
        RC.show(res);
      },
    });
    if (scr.msg) d.el.classList.add('bad');
  }

  function newpin(scr) {
    const p1 = digitBoxes({ secret: true, name: 'pin', label: 'New PIN, 6 digits', onFull: () => p2.focus() });
    const p2 = digitBoxes({ secret: true, name: 'pin2', label: 'The new PIN again', onFull: () => form.requestSubmit() });
    const form = page(scr, [
      h('div', { class: 'big-ic warn' }, icon('calendar')), title('Choose a new PIN'),
      lead('Your PIN is 30 days old. Choose a new one to go on.'),
      scr.note ? note('info', scr.note) : null,
      h('p', { class: 'digits-cap', text: 'New PIN' }), h('div', { class: 'field', dataset: { f: 'pin' } }, p1.el, h('div', { class: 'err-msg', hidden: true })),
      h('p', { class: 'digits-cap', text: 'Type it again' }), h('div', { class: 'field', dataset: { f: 'pin2' } }, p2.el, h('div', { class: 'err-msg', hidden: true })),
      pinRules(true),
      h('div', { class: 'acts' }, submit('Save and open', 'check')),
    ], {
      focus: p1.inp,
      submit: async (f) => {
        clearErrs(f);
        const res = await api().SetNewPIN(p1.value(), p2.value());
        p1.clear(); p2.clear();
        if (res.name === 'newpin') { showMsg(f, Object.assign({}, res, { field: res.field || 'pin' })); p1.focus(); return; }
        RC.show(res);
      },
    });
    if (scr.msg) showMsg(form, Object.assign({}, scr, { field: scr.field || 'pin' }));
  }

  // ======================================================================
  // Forgot password: email -> answers or code -> check your email -> new password
  // ======================================================================
  const FORGOT = ['Email', 'Answers or code', 'Check email'];
  let forgotEmail = '';

  function forgot(scr) {
    if (scr.questions && scr.questions.length) { forgotProve(scr, 'forgot'); return; }
    const email = h('input', { class: 'inp', name: 'email', type: 'email', autocomplete: 'off', spellcheck: 'false', value: forgotEmail || G.lastEmail || '' });
    const form = page(scr, [
      steps(3, 0, FORGOT), title('Forgot your password?'),
      lead('Type your sign-in email. Then answer your 2 security questions or type your printed recovery code, and a reset link is emailed to you.'),
      field('Email', email, { name: 'email' }),
      scr.hint ? note('warn', scr.hint) : null,
      h('div', { class: 'acts' }, back(cancel), submit('Continue', 'arrowright')),
    ], {
      submit: async (f) => {
        clearErrs(f);
        forgotEmail = email.value.trim();
        if (!forgotEmail) { fieldErr(f, 'email', 'Type your email.'); return; }
        const res = await api().ForgotStart(forgotEmail);
        if (res.name === 'forgot' && !(res.questions && res.questions.length)) { forgot(res); return; }
        RC.show(res);
      },
    });
    showMsg(form, scr);
  }

  // the 2 answers, or the printed code (forgot step 2; reset-verify after a restart)
  function forgotProve(scr, kind) {
    const qs = scr.questions || [];
    let useCode = scr.field === 'code';
    const a1 = pwInput({ name: 'a1', label: 'Answer 1' }), a2 = pwInput({ name: 'a2', label: 'Answer 2' });
    const code = h('input', { class: 'inp mono', name: 'code', autocomplete: 'off', spellcheck: 'false', autocapitalize: 'characters', placeholder: 'XXXX-XXXX-XXXX-XXXX-XXXX-XXXX' });
    const answers = h('div', {}, field(qs[0] || 'Question 1', a1.wrap, { name: 'a1' }), field(qs[1] || 'Question 2', a2.wrap, { name: 'a2' }));
    const codeBox = h('div', {}, field('Recovery code', code, { name: 'code', help: 'The code you printed at sign-up. Capitals and dashes don\'t matter.' }));
    const pick = seg([[false, 'Answer my questions'], [true, 'Use my printed code']], useCode, (v) => { useCode = v; draw(); (v ? code : a1.inp).focus(); });
    function draw() { answers.hidden = useCode; codeBox.hidden = !useCode; }
    draw();
    const verify = kind === 'reset-verify';
    const form = page(scr, [
      verify ? null : steps(3, 1, FORGOT),
      title(verify ? 'Confirm it\'s you' : 'Prove it\'s you'),
      lead(verify ? 'The link is good. SRT Studio was closed after the email went out, so answer your questions or type your printed code once more.'
        : `For ${scr.email || 'your account'}. Then a one-time reset link is emailed to you.`),
      h('div', { class: 'field' }, pick), answers, codeBox,
      h('div', { class: 'acts' }, back(cancel), submit(verify ? 'Continue' : 'Email me a reset link', verify ? 'arrowright' : 'send')),
    ], {
      focus: useCode ? code : a1.inp,
      submit: async (f) => {
        clearErrs(f);
        const args = useCode ? ['', '', code.value] : [a1.inp.value, a2.inp.value, ''];
        const res = verify ? await api().ResetVerify(...args) : await api().ForgotRecover(forgotEmail, ...args);
        a1.inp.value = a2.inp.value = code.value = '';
        if (res.name === scr.name) { clearErrs(f); showMsg(f, res); return; }
        RC.show(res);
      },
    });
    showMsg(form, scr);
  }

  let resendTimer = 0;
  function forgotSent(scr) {
    clearInterval(resendTimer);
    const d = digitBoxes({ name: 'code6', label: 'The 6-digit code from the email', onFull: () => form.requestSubmit() });
    const resend = h('button', { type: 'button', class: 'btn', 'data-busy': 'Sending…' }, icon('refresh'), h('span', { text: 'Send a new link' }));
    const exp = scr.expires ? ` It works once, until ${RC.hm(new Date(scr.expires))}.` : ' It works once, for 15 minutes.';
    const failed = scr.msg && scr.field !== 'code6';
    const form = page(scr, [
      steps(3, 2, FORGOT),
      bigIc(failed ? 'alert' : 'mail', failed ? 'warn' : ''),
      title(failed ? 'The email wasn\'t sent' : 'Check your email'),
      failed ? note('err', scr.msg, scr.hint) : lead('Open the reset link in the email on this computer: it opens SRT Studio at a private page to choose a new password.' + exp),
      h('div', { class: 'sent-to' }, icon('mail'), h('span', {}, failed ? 'For ' : 'Sent to ', h('b', { text: scr.email || 'your email' }))),
      h('div', { class: 'or', text: 'or, if the link doesn\'t open the app' }),
      h('p', { class: 'digits-cap', text: 'Type the 6-digit code from the email' }),
      h('div', { class: 'field', dataset: { f: 'code6' } }, d.el, h('div', { class: 'err-msg', hidden: true, style: 'text-align:center' })),
      h('div', { class: 'acts' }, submit('Continue', 'arrowright')),
      h('div', { class: 'row', style: 'justify-content:space-between;margin-top:14px' }, resend, h('button', { type: 'button', class: 'link', text: 'Cancel the reset', onclick: cancel })),
    ], {
      focus: d.inp,
      submit: async (f) => {
        clearErrs(f);
        if (d.value().length !== 6) { fieldErr(f, 'code6', 'Type the 6 digits from the email.'); d.bad(); return; }
        const res = await api().ForgotCode(d.value());
        d.clear();
        if (res.name === 'forgot-sent') {
          if (res.field === 'code6') { fieldErr(f, 'code6', res.msg); d.bad(); return; }
          forgotSent(res);
          return;
        }
        RC.show(res);
      },
    });
    if (scr.field === 'code6' && scr.msg) { fieldErr(form, 'code6', scr.msg); d.bad(); }
    resend.addEventListener('click', () => busy(resend, async () => { RC.show(await api().ForgotResend()); }));
    const until = scr.resendAt || 0;
    const tick = () => {
      const left = Math.ceil((until - Date.now()) / 1000);
      const label = resend.querySelector('span:last-child');
      if (left > 0) {
        resend.disabled = true;
        if (label) label.textContent = `Send a new link (${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')})`;
      } else {
        clearInterval(resendTimer);
        resend.disabled = false;
        if (label) label.textContent = 'Send a new link';
      }
    };
    tick();
    resendTimer = setInterval(() => { if (!document.contains(resend)) { clearInterval(resendTimer); return; } tick(); }, 1000);
  }

  async function cancel() {
    forgotEmail = '';
    RC.show(await api().ForgotCancel());
  }

  function reset(scr) {
    const pw2 = h('input', { class: 'inp', type: 'password', name: 'again', autocomplete: 'off' });
    const p = pwInput({ name: 'password', also: [pw2] });
    const r = pwRules(p.inp, () => ({}), { noId: true });
    // a new PIN too, so a forgotten PIN is replaced as well
    const n1 = digitBoxes({ secret: true, name: 'pin', label: 'New PIN, 6 digits', onFull: () => n2.focus() });
    const n2 = digitBoxes({ secret: true, name: 'pin2', label: 'The new PIN again' });
    const form = page(scr, [
      h('div', { class: 'big-ic' }, icon('key')), title('Choose a new password and PIN'),
      lead(`For ${scr.email || 'your account'}. Your saved servers, VPN logins and notes stay as they are.`),
      field('New password', p.wrap, { name: 'password', lblRow: r.strL, extra: [r.str, r.ul, capsWarn(p.inp)] }),
      field('Type it again', pw2, { name: 'again' }),
      h('p', { class: 'digits-cap', text: 'New PIN' }), h('div', { class: 'field', dataset: { f: 'pin' } }, n1.el, h('div', { class: 'err-msg', hidden: true })),
      h('p', { class: 'digits-cap', text: 'Type it again' }), h('div', { class: 'field', dataset: { f: 'pin2' } }, n2.el, h('div', { class: 'err-msg', hidden: true })),
      pinRules(true),
      h('div', { class: 'acts' }, submit('Set the new password and PIN', 'check')),
      h('p', { class: 'alt' }, h('button', { type: 'button', class: 'link', text: 'Cancel the reset', onclick: cancel })),
    ], {
      submit: async (f) => {
        clearErrs(f);
        const res = await api().ResetPassword(p.inp.value, pw2.value, n1.value(), n2.value());
        if (res.name === 'reset') {
          if (res.field === 'pin' || res.field === 'pin2') { n1.clear(); n2.clear(); }
          showMsg(f, res);
          return;
        }
        p.inp.value = pw2.value = '';
        n1.clear(); n2.clear();
        RC.show(res);
      },
    });
    showMsg(form, scr);
  }

  function resetDone(scr) {
    page(scr, [
      bigIc('check', 'ok'), title('Password and PIN changed'),
      lead('Sign in with your new password, then your new PIN. Your saved servers, VPN logins and notes are all still here.'),
      h('div', { class: 'acts' }, h('button', { type: 'button', class: 'btn primary block', onclick: async () => { forgotEmail = ''; RC.show(await api().Start()); } }, 'Sign in', icon('arrowright'))),
    ], { noSafe: false });
  }

  function resetExpired(scr) {
    page(scr, [
      bigIc('clock', 'warn'), title('This link doesn\'t work any more'),
      scr.msg ? note('warn', scr.msg) : null,
      lead('Reset links work once, for 15 minutes, and a new link stops the older ones. Ask for a new link if you still need one.'),
      h('div', { class: 'acts' },
        h('button', { type: 'button', class: 'btn back', onclick: cancel }, icon('arrowleft'), 'Sign in'),
        h('button', { type: 'button', class: 'btn primary block', onclick: async () => { await api().ForgotCancel(); forgot({ name: 'forgot' }); } }, icon('mail'), 'Send a new link')),
    ]);
  }

  function error(scr) {
    page(scr, [
      bigIc('alert', 'err'), title('SRT Studio can\'t open'),
      note('err', scr.msg || 'Something went wrong.', scr.hint),
      h('div', { class: 'acts' }, h('button', { type: 'button', class: 'btn primary block', onclick: async () => RC.show(await api().Start()) }, icon('refresh'), 'Try again')),
    ], { noSafe: true });
  }

  const PAGES = {
    signup, signin, pin, newpin, forgot, 'forgot-sent': forgotSent, reset, 'reset-verify': (s) => forgotProve(s, 'reset-verify'),
    'reset-done': resetDone, 'reset-expired': resetExpired, error,
  };
  G.render = (scr) => {
    if (scr.name !== 'forgot-sent') clearInterval(resendTimer);
    (PAGES[scr.name] || error)(scr);
  };
  G.has = (name) => !!PAGES[name];
})();
