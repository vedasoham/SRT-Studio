#!/usr/bin/python3
"""End-to-end test of the SRT Studio window (milestone 2), run by tools/gui-smoke.sh in the builder image.

Everything is private to the container: a keyring, an sshd, a mail server (smtp-catch) with its own
certificate authority, the data folder and known_hosts. The window is the test build (smoketest tag):
the test runs small scripts in the page over a unix socket to read it and fill forms, and types the
PIN, the email code and terminal input with xdotool, like a person.

  1. Sign up in the window (4 steps, the recovery code's last 4, the PIN), then the first-run prompt.
  2. Set up the reset mail account; a test email arrives; reset links are registered with the desktop.
  3. A server added with srt; the window again: PIN, host key, terminal, telemetry, info, history,
     the dock on every side, find, 5 sessions (memory measured), Servers and Settings.
  4. Locks: Ctrl+Shift+L with a wrong PIN first, the screen-lock signal, the idle lock.
  5. Forgot password: the emailed link opened by a second start (handed to the window); the 6-digit
     code; a used link refused (opened through the desktop entry); the link after a restart.
  6. Start time, big and small windows, larger text; what the app logged and recorded.
Screenshots and logs go to /out. Every result is checked, not only pictured."""
import email
import glob
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import time
from email import policy

import pexpect

OUT, W, BIN = '/out', '/tmp/w', '/src/build/bin'
GUI = f'{BIN}/srt-studio-smoke'
EMAIL = 'you@example.com'
PW = 'correct horse battery'
PW2, PW3, PW4 = 'Lilac-harbor-37-tide!', 'Quiet-river-58-stone?', 'Amber-meadow-19-cloud.'
PIN, WRONG_PIN = '246810', '975310'
PIN2, PIN3, PIN4 = '582941', '713059', '394827'  # each email reset sets a new PIN
A1, A2 = 'Biscuit', 'Porto'
MAILER, MAILPW = 'mailer@example.com', 'mail-app-password'
SOCK = f'{W}/smoke.sock'
os.makedirs(W + '/home', exist_ok=True)
os.makedirs(W + '/mail', exist_ok=True)
os.environ['HOME'] = W + '/home'
results = []


def ok(name, cond, extra=''):
    results.append((name, bool(cond)))
    print(('PASS ' if cond else 'FAIL ') + name + (('  ' + str(extra)) if extra else ''), flush=True)
    return bool(cond)


def run(*a, **kw):
    return subprocess.run(a, check=True, **kw)


def free_port():
    s = socket.socket()
    s.bind(('127.0.0.1', 0))
    p = s.getsockname()[1]
    s.close()
    return p


# ---------------------------------------------------------------- private keyring, sshd, mail server
kr = subprocess.run(['gnome-keyring-daemon', '--unlock', '--components=secrets'], input=b'smoke', capture_output=True)
for line in kr.stdout.decode().splitlines():
    if '=' in line:
        k, v = line.split('=', 1)
        os.environ[k] = v

run('ssh-keygen', '-q', '-t', 'ed25519', '-N', '', '-f', f'{W}/hostkey')
run('ssh-keygen', '-q', '-t', 'ed25519', '-N', '', '-C', 'smoke', '-f', f'{W}/client')
shutil.copy(f'{W}/client.pub', f'{W}/authorized_keys')
PORT = free_port()
open(f'{W}/sshd_config', 'w').write(f"""Port {PORT}
ListenAddress 127.0.0.1
HostKey {W}/hostkey
PidFile {W}/sshd.pid
AuthorizedKeysFile {W}/authorized_keys .ssh/authorized_keys
PasswordAuthentication no
KbdInteractiveAuthentication no
UsePAM no
StrictModes no
MaxSessions 30
MaxStartups 30:30:60
Subsystem sftp internal-sftp
AcceptEnv LANG LC_*
AllowTcpForwarding yes
""")
sshd = subprocess.Popen(['/usr/sbin/sshd', '-D', '-e', '-f', f'{W}/sshd_config'],
                        stdout=open(f'{OUT}/sshd.log', 'w'), stderr=subprocess.STDOUT)
for _ in range(50):
    try:
        socket.create_connection(('127.0.0.1', PORT), 0.2).close()
        break
    except OSError:
        time.sleep(0.1)

MAILPORT = 2587  # below the ephemeral range, so it is never taken by a client connection
smtp = subprocess.Popen([f'{BIN}/smtp-catch', '-addr', f'127.0.0.1:{MAILPORT}', '-user', MAILER, '-pass', MAILPW,
                         '-out', f'{W}/mail', '-ca-out', f'{W}/ca.pem'],
                        stdout=subprocess.PIPE, stderr=open(f'{OUT}/smtp.log', 'w'), text=True)
ok('the test mail server starts', smtp.stdout.readline().strip() == 'ready')

# a keyring service of its own (the window and the CLI both read it), so no keyring item of the real
# app is ever replaced, even if this ran outside its container
os.environ['SRT_KEYRING_SERVICE'] = 'srt-studio-smoke'
env = dict(os.environ, SRT_DATA=f'{W}/data', SRT_KNOWN_HOSTS=f'{W}/known_hosts', NO_COLOR='1',
           TERM='xterm-256color')
clilog = open(f'{OUT}/cli.txt', 'w')


def cli(*args):
    c = pexpect.spawn(f'{BIN}/srt', list(args), env=env, encoding='utf-8', timeout=60, dimensions=(30, 110))
    c.logfile_read = clilog
    return c


def step(c, pat, send=None):
    c.expect(pat)
    if send is not None:
        c.sendline(send)


# ---------------------------------------------------------------- the window and its helpers
xvfb = subprocess.Popen(['Xvfb', ':99', '-screen', '0', '2560x1440x24', '-nolisten', 'tcp'],
                        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
time.sleep(1)
genv = dict(env, DISPLAY=':99', GDK_BACKEND='x11', NO_AT_BRIDGE='1', LIBGL_ALWAYS_SOFTWARE='1',
            WEBKIT_DISABLE_COMPOSITING_MODE='1',
            # the web view's own sandbox can't make namespaces inside this container; test only
            WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS='1',
            SSL_CERT_FILE=f'{W}/ca.pem',  # trust the test mail server's authority (the window only)
            SRT_SMOKE_SOCK=SOCK, SRT_SMOKE_IDLE_UNIT_MS='2000', SRT_TIMING='1')
genv.pop('NO_COLOR', None)
# a browser and an editor that only write down what they were given (milestone 6); other links still go
# to the real xdg-open (the reset link through the desktop entry)
os.makedirs(f'{W}/bin', exist_ok=True)
open(f'{W}/bin/xdg-open', 'w').write(f'#!/bin/sh\ncase "$1" in http*) printf "%s\\n" "$1" > {W}/opened.txt ;; *) exec /usr/bin/xdg-open "$@" ;; esac\n')
open(f'{W}/bin/fake-editor', 'w').write(f'#!/bin/sh\nprintf "%s\\n" "$1" >> {W}/editor.log\n')
os.chmod(f'{W}/bin/xdg-open', 0o755)
os.chmod(f'{W}/bin/fake-editor', 0o755)
genv['PATH'] = f'{W}/bin:' + genv.get('PATH', '/usr/bin:/bin')
for kv in os.environ.get('SMOKE_WINDOW_ENV', '').split():  # extra settings for the window, to compare them
    genv[kv.split('=', 1)[0]] = kv.split('=', 1)[1]
gui = None
wid = ''
wlog = open(f'{OUT}/window.log', 'a')
nshot = 0


def x(*a):
    subprocess.run(['xdotool', *a], env=genv, check=False)


def start_window(*args, extra_env=None, size=(1240, 780)):
    global gui, wid
    if os.path.exists(SOCK):
        os.remove(SOCK)
    e = dict(genv, **(extra_env or {}))
    t0 = time.time()
    gui = subprocess.Popen([GUI, *args], env=e, stdout=wlog, stderr=subprocess.STDOUT)
    wid = ''
    for _ in range(150):
        r = subprocess.run(['xdotool', 'search', '--name', '^SRT Studio$'], capture_output=True, text=True, env=genv)
        if r.stdout.strip():
            wid = r.stdout.split()[0]
            break
        time.sleep(0.1)
    for _ in range(150):
        if os.path.exists(SOCK):
            break
        time.sleep(0.1)
    if wid:
        x('windowsize', wid, str(size[0]), str(size[1]))
        x('windowmove', wid, '0', '0')
        x('windowfocus', '--sync', wid)
    wait('window.RC && RC.state && document.querySelector("#gateCard h1, #app:not([hidden])")', 30, 'the first page')
    return time.time() - t0


def js(code, timeout=30):
    s = socket.socket(socket.AF_UNIX)
    s.settimeout(timeout + 5)
    s.connect(SOCK)
    s.sendall((json.dumps({'js': code, 'timeout': timeout}) + '\n').encode())
    buf = b''
    while not buf.endswith(b'\n'):
        part = s.recv(65536)
        if not part:
            break
        buf += part
    s.close()
    r = json.loads(buf.decode() or '{"ok":false,"e":"no answer"}')
    if not r.get('ok'):
        raise RuntimeError(r.get('e'))
    return r.get('v')


def wait(cond, timeout=20, what=''):
    end = time.time() + timeout
    last = None
    while time.time() < end:
        try:
            if js(f'return !!({cond});', 10):
                return True
        except Exception as e:  # the page may be busy or reloading
            last = e
        time.sleep(0.25)
    print(f'   (waited {timeout}s for {what or cond}{": " + str(last) if last else ""})', flush=True)
    return False


def shot(name):
    global nshot
    nshot += 1
    time.sleep(0.5)
    subprocess.run(['import', '-window', wid, f'{OUT}/{nshot:02d}-{name}.png'], env=genv, check=False)


def h1():
    return js('const e = document.querySelector("#gate:not([hidden]) #gateCard h1"); return e ? e.textContent : "";')


def at_gate(title, timeout=20):
    return wait(f'(document.querySelector("#gate:not([hidden]) #gateCard h1") || {{}}).textContent === {json.dumps(title)}', timeout, title)


def unlocked(timeout=20):
    return wait('RC.state.unlocked && !document.getElementById("app").hidden', timeout, 'the app to open')


def fill(sel, val, root='document'):
    return js(f"""const e = {root}.querySelector({json.dumps(sel)});
      if (!e) throw new Error('no ' + {json.dumps(sel)});
      e.focus(); e.value = {json.dumps(val)};
      e.dispatchEvent(new Event('input', {{ bubbles: true }})); e.dispatchEvent(new Event('change', {{ bubbles: true }}));
      return true;""")


def press(text, root='document'):
    """Clicks the visible button whose text starts with text."""
    return js(f"""const want = {json.dumps(text)};
      const b = [...{root}.querySelectorAll('button')].find(b => b.offsetParent !== null && !b.disabled &&
        b.textContent.replace(/\\s+/g, ' ').trim().startsWith(want));
      if (!b) throw new Error('no button ' + want);
      b.click(); return true;""")


def dlg_title():
    return js('const e = document.querySelector(".dialog h2"); return e ? e.textContent : "";')


def field_error(name):
    return js(f'const f = document.querySelector(\'.field[data-f="{name}"]\'); return f ? f.querySelector(".err-msg").textContent : "";')


def type_keys(text, delay=40):
    x('type', '--delay', str(delay), text)


def term_text():
    return js('const r = document.querySelector(".tpane:not([hidden]) .xterm-rows"); return r ? r.textContent : "";')


def term_focus():
    js('const t = document.querySelector(".tpane:not([hidden]) .xterm-helper-textarea"); if (t) t.focus(); return !!t;')


def quit_window():
    try:
        js('setTimeout(() => window.runtime.Quit(), 50); return true;', 5)
    except Exception:
        pass
    try:
        gui.wait(15)
    except subprocess.TimeoutExpired:
        gui.kill()
        gui.wait(5)


def mails():
    return sorted(glob.glob(f'{W}/mail/*.eml'))


def read_mail(path):
    m = email.message_from_bytes(open(path, 'rb').read(), policy=policy.default)
    body = m.get_body(preferencelist=('plain',)).get_content()
    return m, body


def wait_mail(n, timeout=30):
    end = time.time() + timeout
    while time.time() < end:
        if len(mails()) >= n:
            return mails()[n - 1]
        time.sleep(0.25)
    return None


def reset_parts(body):
    link = re.search(r'srtstudio://reset/[A-Za-z0-9_-]{43}', body)
    code = re.search(r'type this code[^\n]*\n\s*\n\s*(\d{3}) (\d{3})', body)
    return (link.group(0) if link else ''), (code.group(1) + code.group(2) if code else '')


def tree(pid):
    kids = {}
    for d in glob.glob('/proc/[0-9]*/stat'):
        try:
            f = open(d).read()
            ppid = int(f[f.rindex(')') + 2:].split()[1])
            kids.setdefault(ppid, []).append(int(d.split('/')[2]))
        except (OSError, ValueError):
            pass
    out, todo = [], [pid]
    while todo:
        p = todo.pop()
        out.append(p)
        todo.extend(kids.get(p, []))
    return out


def pss_kb(pid):
    try:
        for line in open(f'/proc/{pid}/smaps_rollup'):
            if line.startswith('Pss:'):
                return int(line.split()[1])
    except OSError:
        pass
    return 0


def comm(pid):
    try:
        return open(f'/proc/{pid}/comm').read().strip()
    except OSError:
        return '?'


def gomem(free=False):
    """The window's Go memory figures in KiB, through the test hook."""
    s = socket.socket(socket.AF_UNIX)
    s.settimeout(20)
    s.connect(SOCK)
    s.sendall((json.dumps({'go': 'free' if free else 'mem'}) + '\n').encode())
    buf = b''
    while not buf.endswith(b'\n'):
        part = s.recv(65536)
        if not part:
            break
        buf += part
    s.close()
    return json.loads(buf.decode()).get('v') or {}


def rollup(pid):
    d = {}
    try:
        for line in open(f'/proc/{pid}/smaps_rollup'):
            p = line.split()
            if len(p) >= 2 and p[0].endswith(':') and p[1].isdigit():
                d[p[0][:-1]] = int(p[1])
    except OSError:
        pass
    return d


def top_maps(pid, n=8):
    groups, cur = {}, None
    try:
        for line in open(f'/proc/{pid}/smaps'):
            p = line.split()
            if re.match(r'^[0-9a-f]+-[0-9a-f]+ ', line):
                cur = (os.path.basename(p[5]) if p[5].startswith('/') else p[5]) if len(p) > 5 else '[anon]'
            elif p and p[0] == 'Pss:':
                groups[cur] = groups.get(cur, 0) + int(p[1])
    except OSError:
        pass
    return sorted(groups.items(), key=lambda kv: -kv[1])[:n]


memlog = []


def mem_report(label):
    """PSS of the window and its web processes, with what makes it up; kept for memory.txt."""
    procs = [p for p in tree(gui.pid) if pss_kb(p)]
    total = sum(pss_kb(p) for p in procs)
    # private memory: what the processes alone hold, close to the "Memory" column of GNOME's System Monitor
    priv = sum(rollup(p).get('Private_Clean', 0) + rollup(p).get('Private_Dirty', 0) for p in procs)
    lines = [f'{label}: {total // 1024} MB PSS, {priv // 1024} MB private']
    for p in procs:
        r = rollup(p)
        lines.append(f'  {comm(p)}: {r.get("Pss", 0) // 1024} MB (anon {r.get("Pss_Anon", 0) // 1024}, '
                     f'files {r.get("Pss_File", 0) // 1024}, shared memory {r.get("Pss_Shmem", 0) // 1024}; '
                     f'private {(r.get("Private_Clean", 0) + r.get("Private_Dirty", 0)) // 1024})')
        lines.append('    ' + ', '.join(f'{k} {v // 1024}' for k, v in top_maps(p) if v >= 1024))
    try:
        g = gomem()
        lines.append(f'  Go: heap in use {g["heapInuse"] // 1024} MB, idle {g["heapIdle"] // 1024} MB '
                     f'(returned {g["heapReleased"] // 1024} MB), from the OS {g["sys"] // 1024} MB, {g["gc"]} GCs')
    except Exception as e:  # noqa: BLE001
        lines.append(f'  Go: {e}')
    memlog.append('\n'.join(lines))
    print('\n'.join('   ' + line for line in lines), flush=True)
    return total, procs, priv


# ================================================================ 1. sign up in the window
start_window()
ok('the window opens at the sign-up page', at_gate('Create your account'))
shot('signup-account')
fill('#gateCard input[name=user]', 'you')
fill('#gateCard input[name=email]', EMAIL)
fill('#gateCard input[name=password]', 'password1234')
ok('the password rules react while typing', wait('document.querySelectorAll("#gateCard .rules li.bad").length >= 1', 5))
fill('#gateCard input[name=password]', PW)
fill('#gateCard input[name=again]', PW)
ok('a good password passes every rule', wait('document.querySelectorAll("#gateCard .rules li.ok").length === 3', 5))
press('Continue')
ok('sign-up step 2: questions', at_gate('Choose 2 security questions'))
js('const s = document.querySelectorAll("#gateCard select"); s[0].value = "0"; s[1].value = "7"; return true;')
fill('#gateCard input[name=a1]', A1)
fill('#gateCard input[name=a2]', A2)
shot('signup-questions')
press('Continue')
ok('sign-up step 3: the recovery code', at_gate('Print your recovery code'))
CODE = js('return [...document.querySelectorAll("#gateCard .slip-code span")].map(s => s.textContent).join("-");')
ok('the recovery code has 6 groups of 4', re.fullmatch(r'([0-9A-Z]{4}-){5}[0-9A-Z]{4}', CODE or ''), CODE and CODE[:4] + '…')
fill('#gateCard input[name=last4]', 'ZZZZ')
press('Continue')
ok('a wrong last 4 is refused at its field', wait('document.querySelector(\'.field[data-f="last4"].bad\')', 8))
fill('#gateCard input[name=last4]', CODE[-4:].lower())
shot('signup-code')
press('Continue')
ok('sign-up step 4: the PIN', at_gate('Choose your PIN'))
time.sleep(0.5)
type_keys(PIN)
type_keys(PIN)
ok('sign-up opens the app', unlocked(30))
ok('the first-run prompt asks for the reset mail account', wait('(document.querySelector(".dialog h2") || {}).textContent === "One more step: password reset by email"', 10))
shot('first-run')

# ================================================================ 2. the mail account for reset links
press('Set up now')
ok('the mail account dialog opens', wait('(document.querySelector(".dialog h2") || {}).textContent === "Set up password reset by email"', 10))
D = 'document.querySelector(".dialog")'
fill('input[name=host]', '127.0.0.1', D)
fill('input[name=port]', str(MAILPORT), D)
fill('input[name=user]', MAILER, D)
fill('input[name=mail_password]', MAILPW, D)
fill('input[name=password]', 'not my password', D)
shot('mail-setup')
press('Save mail account', D)
ok('a wrong app password is refused at its field', wait('document.querySelector(\'.dialog .field[data-f="password"].bad\')', 15))
fill('input[name=password]', PW, D)
press('Save mail account', D)
ok('the mail account is saved', wait('!document.querySelector(".dialog")', 20))
path = wait_mail(1, 60)
if ok('the test email arrives', path):
    m, body = read_mail(path)
    ok('test email: subject, sender and recipient', m['Subject'] == 'SRT Studio: test email' and EMAIL in m['To'] and MAILER in m['From'],
       f"{m['Subject']} / {m['From']} / {m['To']}")
ok('Settings shows the mail account works', wait('[...document.querySelectorAll("#pg-settings .badge")].some(b => b.textContent === "Works")', 20))
shot('settings-account')
press('Make links open SRT Studio')
desk = f'{W}/home/.local/share/applications/srt-studio.desktop'
ok('reset links are registered with the desktop', wait('[...document.querySelectorAll("#pg-settings .ok-t")].some(e => e.textContent === "Open SRT Studio")', 15)
   and os.path.exists(desk) and f'Exec={GUI} %u' in open(desk).read())
q = subprocess.run(['xdg-mime', 'query', 'default', 'x-scheme-handler/srtstudio'], capture_output=True, text=True, env=genv)
ok('xdg-mime names SRT Studio for srtstudio links', q.stdout.strip() == 'srt-studio.desktop', q.stdout.strip())
quit_window()
ok('the window quits cleanly', gui.returncode == 0, gui.returncode)

# ================================================================ 3. sessions, the dock, servers, settings
c = cli('add')
step(c, 'PIN: ', PIN)
step(c, 'IP address or hostname:', '127.0.0.1')
step(c, 'Port', str(PORT))
step(c, 'Name', 'lab-1')
step(c, 'Group', 'lab')
step(c, 'Choose:', '')
step(c, 'User:', 'ubuntu')
step(c, 'Log in with:', '2')
step(c, 'Key file:', f'{W}/client')
step(c, 'Key passphrase', '')
step(c, 'Test it now', 'n')
step(c, r'Save it\?', 'y')
step(c, 'Saved "lab-1"')
c.expect(pexpect.EOF)
ok('a server added with srt', True)

start_window()
ok('the next start asks for the PIN', at_gate('Enter your PIN'))
shot('pin')
time.sleep(0.4)
type_keys(PIN)
ok('the PIN opens the app', unlocked())
time.sleep(3)
mem_report('After the PIN, no sessions')
ok('the status bar shows the sign-in time left', wait('/Signed in · 3 days left|Signed in · 2 days left/.test(document.getElementById("stSignIn").textContent)', 10),
   js('return document.getElementById("stSignIn").textContent;'))
shot('sessions-empty')
x('key', 'ctrl+p')
ok('Ctrl+P opens quick connect', wait('document.querySelector(".qc")', 5))
type_keys('lab')
x('key', 'Return')
ok('a new server asks about its host key', wait('(document.querySelector(".dialog h2") || {}).textContent === "New host key for lab-1"', 20))
shot('host-key')
x('key', 'Tab')  # from "Don't trust" (the default) to "Trust and save"
x('key', 'Return')
ok('the session opens', wait('(document.querySelector(".ctab.on") || {dataset: {}}).dataset.state === "open"', 20))
kh = open(f'{W}/known_hosts').read() if os.path.exists(f'{W}/known_hosts') else ''
ok('the host key is saved, hashed, after "Trust and save"', kh.startswith('|1|'))
term_focus()
type_keys('echo hello-$((6*7)) from $(hostname); tput cols lines\n')
ok('typing reaches the server and back', wait('(document.querySelector(".tpane:not([hidden]) .xterm-rows") || {}).textContent.includes("hello-42")', 10))
ok('the session bar shows the verified host key and the login', js('return document.getElementById("sessbar").textContent;').startswith('Host key verified'))
ok('telemetry shows 5 cards', wait('document.querySelectorAll("#dockBody .tcard").length === 5', 15))
ok('telemetry has a CPU reading', wait('/^\\d+%$/.test((document.querySelector("#dockBody .c-cpu .big") || {}).textContent)', 15),
   js('return (document.querySelector("#dockBody .c-cpu .big") || {}).textContent;'))
shot('sessions-telemetry')
js('document.querySelector(\'.dock-tabs [data-dt="info"]\').click(); return true;')
ok('Info shows the server\'s facts and route', wait('/Hostname/.test(document.getElementById("dockBody").textContent) && document.querySelector("#dockBody .rt")', 15))
js('document.querySelector(\'.dock-sides [data-side="right"]\').click(); return true;')
ok('the panel docks on the right', wait('document.getElementById("split").dataset.side === "right"', 5))
shot('sessions-right-info')
js('document.querySelector(\'.dock-sides [data-side="left"]\').click(); document.querySelector(\'.dock-tabs [data-dt="history"]\').click(); return true;')
ok('History lists this session', wait('document.querySelectorAll("#dockBody tbody tr").length >= 1', 10))
shot('sessions-left-history')
js('document.querySelector(\'.dock-sides [data-side="top"]\').click(); document.querySelector(\'.dock-tabs [data-dt="notes"]\').click(); return true;')
shot('sessions-top-notes')
js('document.querySelector(\'.dock-sides [data-side="bottom"]\').click(); document.querySelector(\'.dock-tabs [data-dt="telemetry"]\').click(); return true;')
term_focus()
x('key', 'ctrl+j')
ok('Ctrl+J hides the panel', wait('document.getElementById("split").classList.contains("nodock")', 5))
x('key', 'ctrl+j')
ok('Ctrl+J shows it again', wait('!document.getElementById("split").classList.contains("nodock")', 5))
term_focus()
x('key', 'ctrl+shift+f')
ok('Ctrl+Shift+F opens find', wait('!document.getElementById("findbar").hidden', 5))
type_keys('hello-42')
ok('find counts the matches', wait('/of|found/.test(document.getElementById("findCount").textContent)', 5), js('return document.getElementById("findCount").textContent;'))
x('key', 'Escape')
ok('Escape closes find', wait('document.getElementById("findbar").hidden', 5))
ok('the dock\'s place is kept in the settings', wait('RC.state.prefs.dockSide === "bottom" && RC.state.prefs.dockTab === "telemetry"', 5))

for i in range(4):
    x('key', 'ctrl+p')
    wait('document.querySelector(".qc")', 5)
    type_keys('lab')
    x('key', 'Return')
    wait(f'document.querySelectorAll(\'.ctab[data-state="open"]\').length === {i + 2}', 20)
ok('5 sessions open', wait('document.querySelectorAll(\'.ctab[data-state="open"]\').length === 5', 20))
ok('the status bar counts them', '5 sessions' in js('return document.getElementById("stSessions").textContent;'))
for i in range(5):  # a little work in each, then let it settle
    term_focus()
    type_keys('ls -la /etc | tail -n 40; seq 1 400\n', 5)
    x('key', 'ctrl+Page_Down')
    time.sleep(0.6)
time.sleep(6)
total, procs, priv = mem_report('5 sessions, telemetry on')
parts = ', '.join(f'{comm(p)} {pss_kb(p) // 1024} MB' for p in procs)
# the target (decided 18 Dec): under 250 MB of the app's own memory, as System Monitor shows it; PSS is
# reported too (in this container nothing else shares the libraries, so it is an upper bound)
ok("5 sessions stay under 250 MB of the app's own memory", priv < 250 * 1024,
   f'{priv // 1024} MB private ({total // 1024} MB PSS: {parts})')
shot('sessions-5')

# a long day: every terminal's scrollback full (11,000 lines of 140 characters), and how fast it goes
took = []
for i in range(0 if os.environ.get('SMOKE_QUICK') else 5):
    term_focus()
    t0 = time.time()
    type_keys("seq -f '%0140.0f' 11000\n", 5)
    wait('RC.sessions.activeTab().term.buffer.normal.length >= RC.sessions.activeTab().term.options.scrollback && '
         '/\\$ $/.test((document.querySelector(".tpane:not([hidden]) .xterm-rows") || {}).textContent.trimEnd() + " ")', 120)
    took.append(round(time.time() - t0, 1))
    x('key', 'ctrl+Page_Down')
    time.sleep(0.5)
ok('11,000 long lines reach the terminal within 2 s', os.environ.get('SMOKE_QUICK') or max(took) < 2, f'{took} s for each of the 5')
memlog.append(f'11,000 lines of 140 characters in each terminal took {took} s')
time.sleep(0 if os.environ.get('SMOKE_QUICK') else 15)  # let the garbage of 55,000 lines be collected
n = js('return RC.sessions.activeTab().term.options.scrollback;')
total, procs, priv = mem_report(f'5 sessions, each with a full scrollback ({n:,} lines)')
ok("... and with every scrollback full", priv < 250 * 1024, f'{priv // 1024} MB private ({total // 1024} MB PSS)')
open(f'{OUT}/memory.txt', 'w').write('\n\n'.join(memlog) + '\n')
if os.environ.get('SMOKE_UNTIL') == 'memory':  # tools/gui-smoke.sh with SMOKE_UNTIL=memory: stop here
    quit_window()
    for p in (sshd, smtp, xvfb):
        p.terminate()
    print(f"\n{sum(r for _, r in results)}/{len(results)} passed (stopped after the memory check)")
    sys.exit(0 if all(r for _, r in results) else 1)

js('document.querySelector(\'.rail a[data-page="servers"]\').click(); return true;')
ok('Servers shows lab-1 with its sessions', wait('(document.querySelector(".hcard h1") || {}).textContent === "lab-1" && document.querySelectorAll("#pg-servers tbody tr").length >= 5', 15))
shot('servers')
js('document.querySelector(\'.rail a[data-page="settings"]\').click(); return true;')
wait('document.querySelector("#pg-settings .set-main h1")', 10)
for sec, title in [('PIN & lock', 'pin'), ('Appearance', 'appearance'), ('Terminal', 'terminal'), ('Connections', 'connections')]:
    js(f'[...document.querySelectorAll(".set-nav button")].find(b => b.textContent === {json.dumps(sec)}).click(); return true;')
    wait(f'(document.querySelector("#pg-settings .set-main h1") || {{}}).textContent === {json.dumps(sec)}', 10)
    shot('settings-' + title)
js('[...document.querySelectorAll(".set-nav button")].find(b => b.textContent === "Terminal").click(); return true;')
wait('document.querySelector(".num-inp")', 5)
ok('the scrollback is 5,000 lines by default, with its memory cost shown',
   js('const s = document.querySelector(\'select[aria-label="Scrollback"]\'); '
      'return s.value === "5000" && /about \\d+ MB a session at \\d+ columns/.test(s.closest(".srow").textContent);'))
fill('.num-inp', '16')
ok('Terminal settings apply and are saved', wait('RC.state.prefs.fontSize === 16', 5))
js('document.getElementById("themeBtn").click(); return true;')
ok('the theme switches to dark', wait('document.documentElement.dataset.theme === "dark"', 5))
js('document.querySelector(\'.rail a[data-page="sessions"]\').click(); return true;')
shot('sessions-dark')
js('document.getElementById("themeBtn").click(); return true;')
wait('document.documentElement.dataset.theme === "light"', 5)

# Hover labels: a real pointer over the lock button shows a short label with its shortcut, and no long text.
r = js('const b = document.getElementById("lockBtn").getBoundingClientRect(); return [Math.round(b.left + b.width / 2), Math.round(b.top + b.height / 2)];')
x('mousemove', '--window', wid, str(r[0]), str(r[1]))
ok('hovering a button shows a 2-3 word label with its shortcut',
   wait('(() => { const t = document.querySelector(".tipbox.on"); return t && !t.hidden && t.textContent === "Lock nowCtrl+Shift+L"; })()', 5))
ok('the label goes away when the pointer leaves', (x('mousemove', '--window', wid, '600', '400'), wait('!document.querySelector(".tipbox.on")', 5))[1])
long_tips = js('const long = []; for (const e of document.querySelectorAll("[title],[data-tip]")) { const t = e.getAttribute("title") || e.dataset.tip || ""; '
               'if (t.split(/\\s+/).length > 4 && !/[@\\/]/.test(t)) long.push(t); } return long;')
ok('every hover label is short (at most 4 words)', long_tips == [], long_tips)

# ================================================================ 3b. Add server, Files and transfers
import filecmp
import hashlib


def sha(path):
    hh = hashlib.sha256()
    with open(path, 'rb') as fh:
        for b in iter(lambda: fh.read(1 << 20), b''):
            hh.update(b)
    return hh.hexdigest()


def count_files(d):
    return sum(len(fs) for _, _, fs in os.walk(d))


def same_tree(a, b):
    c = filecmp.dircmp(a, b)
    if c.left_only or c.right_only or c.diff_files or c.funny_files:
        return False
    _, mism, errs = filecmp.cmpfiles(a, b, c.common_files, shallow=False)
    return not mism and not errs and all(same_tree(os.path.join(a, d), os.path.join(b, d)) for d in c.common_dirs)


LOC, REM = f'{W}/local', f'{W}/remote'
os.makedirs(f'{LOC}/small/sub', exist_ok=True)
os.makedirs(REM, exist_ok=True)
with open(f'{LOC}/big.bin', 'wb') as fh:
    fh.write(os.urandom(96 * 1024 * 1024))
for i in range(2000):
    with open(f'{LOC}/small/{"sub/" if i % 5 == 0 else ""}f{i:04d}.txt', 'wb') as fh:
        fh.write(os.urandom(200 + (i * 37) % 3000))
open(f'{LOC}/notes.txt', 'w').write('a note\n')


def toast_has(text, timeout=20):
    return wait(f'[...document.querySelectorAll(".toast")].some(t => t.textContent.includes({json.dumps(text)}))', timeout, text)


def rows(side):
    return js(f'return [...document.querySelectorAll(\'.fx-pane[data-side="{side}"] .fx-row[data-name]\')].map(r => r.dataset.name);') or []


def select(side, *names):
    js(f"""const want = {json.dumps(list(names))};
      document.querySelector('.fx-pane[data-side="{side}"] .fx-body').focus();
      const rs = [...document.querySelectorAll('.fx-pane[data-side="{side}"] .fx-row[data-name]')];
      let first = true;
      for (const n of want) {{
        const r = rs.find(r => r.dataset.name === n);
        if (!r) throw new Error('no row ' + n);
        r.dispatchEvent(new MouseEvent('click', {{ bubbles: true, ctrlKey: !first }}));
        first = false;
      }}
      return true;""")


def js_hist(n, timeout):
    end = time.time() + timeout
    while time.time() < end:
        try:
            h = js('return window.go.main.App.TransferHistory("", "", 50);')
            if h is not None and len(h) >= n:
                return h
        except Exception:  # noqa: BLE001
            pass
        time.sleep(0.5)
    return js('return window.go.main.App.TransferHistory("", "", 50);') or []


# The test drives the page with scripts, which the idle lock doesn't count as a person being there
# (a minute is 2 s in this test): tell the window someone is here while this part runs.
import threading
section_done = threading.Event()


def _here():
    while not section_done.wait(3):
        try:
            js('window.go.main.App.Touch(); return true;', 5)
        except Exception:  # noqa: BLE001
            pass


threading.Thread(target=_here, daemon=True).start()
js('window.__errs = []; window.addEventListener("error", e => __errs.push(e.message + " @" + e.lineno)); '
   'window.addEventListener("unhandledrejection", e => __errs.push("promise: " + ((e.reason && e.reason.stack) || e.reason))); return true;')


def diag():
    return js('return {toasts: [...document.querySelectorAll(".toast")].map(t => t.textContent), errs: window.__errs, '
              'dialog: (document.querySelector(".dialog") || {}).textContent || "", page: [...document.querySelectorAll(".page")].filter(p => !p.hidden).map(p => p.id), '
              'files: RC.files.paths(), focus: document.activeElement && (document.activeElement.className || document.activeElement.tagName)};')

# ---- Add server: a wrong port, then a wrong user, then right; saved and connected
js('document.querySelector(\'.rail a[data-page="servers"]\').click(); return true;')
wait('document.querySelector("#pg-servers .side-foot .btn")', 10)
press('Add server')
ok('Add server opens at step 1', wait('(document.querySelector(".as-h h1") || {}).textContent === "Where is the server?"', 10))
fill('.as-body input[name=host]', '127.0.0.1')
fill('.as-body input[name=port]', str(free_port()))  # nothing listens there
fill('.as-body input[name=name]', 'lab-1')
press('Next: Route')
ok('a name in use is refused at its field', wait('document.querySelector(\'.field[data-f="name"].bad\')', 10), field_error('name'))
fill('.as-body input[name=name]', 'lab-2')
fill('.as-body input[name=group]', 'lab')
shot('add-address')
press('Next: Route')
ok('step 2: route (no VPN by default)', wait('(document.querySelector(".as-h h1") || {}).textContent === "How does this computer reach it?"', 10))
shot('add-route')
press('Next: Login')
ok('step 3: login', wait('(document.querySelector(".as-h h1") || {}).textContent === "How do you sign in?"', 10))
fill('.as-body input[name=user]', 'nobody-here')
press('SSH key')
wait('document.querySelector(".as-body input[name=keyPath]")', 5)
fill('.as-body input[name=keyPath]', f'{W}/client.pub')
press('Next: Test')
ok('a public key is refused at its field', wait('document.querySelector(\'.field[data-f="keyPath"].bad\')', 10), field_error('keyPath'))
fill('.as-body input[name=keyPath]', f'{W}/client')
shot('add-login')
press('Next: Test')
ok('step 4: test, with Save locked', wait('(document.querySelector(".as-h h1") || {}).textContent === "Test, then save"', 10)
   and js('return document.getElementById("asSave").disabled && document.getElementById("asSaveGo").disabled;'))
press('Test now')
ok('the wrong port fails at the Network step', wait('[...document.querySelectorAll(".as-body .step")].some(r => r.dataset.s === "fail" && r.textContent.startsWith("Network"))', 30),
   js('return document.querySelector(".as-body .card-b").textContent;'))
ok('... and Save stays locked', js('return document.getElementById("asSave").disabled;'))
shot('add-test-port')
press('Fix it')
ok('"Fix it" goes to the port, with the reason', wait('document.querySelector(\'.field[data-f="port"].bad\')', 10), field_error('port'))
fill('.as-body input[name=port]', str(PORT))
press('Next: Route'); wait('document.querySelector(".as-seg, .seg")', 5)
press('Next: Login'); wait('document.querySelector(".as-body input[name=user]")', 5)
press('Next: Test'); wait('(document.querySelector(".as-h h1") || {}).textContent === "Test, then save"', 10)
press('Test again')
ok('a wrong user fails at the Login step', wait('[...document.querySelectorAll(".as-body .step")].some(r => r.dataset.s === "fail" && r.textContent.startsWith("Login"))', 30),
   js('return document.querySelector(".as-body .card-b").textContent;'))
ok('... after the address, port and host key passed', js('return ["Network", "Host key"].every(n => [...document.querySelectorAll(".as-body .step")].some(r => r.dataset.s === "ok" && r.textContent.startsWith(n)));'))
press('Fix it')
ok('"Fix it" goes to the user', wait('document.querySelector(\'.field[data-f="user"].bad\')', 10))
fill('.as-body input[name=user]', 'ubuntu')
press('Next: Test'); wait('(document.querySelector(".as-h h1") || {}).textContent === "Test, then save"', 10)
press('Test again')
ok('the test passes, through the file channel', wait('[...document.querySelectorAll(".as-body .step")].some(r => r.dataset.s === "ok" && r.textContent.startsWith("Files"))', 30)
   and wait('!document.getElementById("asSaveGo").disabled', 5), js('return document.querySelector(".as-body .card-b").textContent;'))
shot('add-test-ok')
press('Back')
fill('.as-body input[name=user]', 'root')
press('Next: Test'); wait('(document.querySelector(".as-h h1") || {}).textContent === "Test, then save"', 10)
ok('a change after the test locks Save again', js('return document.getElementById("asSaveGo").disabled && /Something changed since the test/.test(document.querySelector(".as-body").textContent);'))
press('Back')
fill('.as-body input[name=user]', 'ubuntu')
press('Next: Test'); wait('(document.querySelector(".as-h h1") || {}).textContent === "Test, then save"', 10)
ok('... and undoing the change unlocks it', wait('!document.getElementById("asSaveGo").disabled', 5))
press('Save and connect')
ok('"Save and connect" opens a session on lab-2', wait('[...document.querySelectorAll(".ctab")].some(t => t.dataset.state === "open" && t.textContent.includes("lab-2"))', 20), diag())
ok('... over the tested connection: no second login', js('return [...document.querySelectorAll(".tpane:not([hidden]) .step")].some(r => /lab-2: no second login/.test(r.textContent));'),
   js('return [...document.querySelectorAll(".tpane:not([hidden]) .step")].map(r => r.textContent).join(" | ");'))
ok('lab-2 is in the server list', js('return RC.servers.list.some(s => s.name === "lab-2" && s.group === "lab");'))

# ---- Files: two panes over lab-1's open connection
js('document.querySelector(\'.rail a[data-page="files"]\').click(); return true;')
ok('Files opens with this computer on the left', wait('document.querySelector(\'.fx-pane[data-side="local"] .fx-hdr\')', 15))
js(f'RC.files.go("local", {json.dumps(LOC)}); return true;')
ok('the local side lists the test folder', wait('[...document.querySelectorAll(\'.fx-pane[data-side="local"] .fx-row\')].some(r => r.dataset.name === "big.bin")', 10))
js('RC.files.openOn(RC.servers.byName("lab-1")); return true;')
ok('lab-1 opens on the right, using its open connection', wait('RC.files.paths().server === "lab-1"', 30)
   and toast_has('no second login', 10))
js(f'RC.files.go("remote", {json.dumps(REM)}); return true;')
wait(f'RC.files.paths().remote === {json.dumps(REM)}', 10)
shot('files')

# upload: a big file and a folder of 2,000 small files (as one tar stream), both checked with SHA-256
select('local', 'big.bin', 'small')
ok('the selection is counted in the toolbar', wait('/2 selected/.test(document.getElementById("fxSel").textContent)', 5))
x('key', 'ctrl+Return')
ok('the upload shows in the queue', wait('RC.files.paths().queued > 0 || document.querySelectorAll(".fx-tq .fx-x").length > 0', 10))
shot('files-upload')
h = js_hist(1, 240)
ok('the upload finishes', h and h[0]['result'] == 'done', h and h[0])
ok('... with SHA-256 on both sides, the folder as one tar stream', h and 'SHA-256 matches on both sides' in h[0]['msg'] and h[0]['tar'], h and h[0]['msg'])
ok('the big file arrived intact', os.path.exists(f'{REM}/big.bin') and sha(f'{REM}/big.bin') == sha(f'{LOC}/big.bin'))
ok('the 2,000 small files arrived intact', count_files(f'{REM}/small') == 2000 and same_tree(f'{LOC}/small', f'{REM}/small'), count_files(f'{REM}/small'))
ok('no .part or staging files are left', not [f for f in glob.glob(f'{REM}/**/*', recursive=True) + glob.glob(f'{REM}/**/.*', recursive=True) if '.part' in f or '.rc-part' in f])
ok('the server side lists them', wait('["big.bin", "small"].every(n => [...document.querySelectorAll(\'.fx-pane[data-side="remote"] .fx-row\')].some(r => r.dataset.name === n))', 10))

# download into a folder where it already is: the question, then "Keep both"
select('remote', 'small')
x('key', 'ctrl+Return')
ok('a name already there asks first', wait('/already there/.test((document.querySelector(".dialog h2") || {}).textContent)', 10), diag())
shot('files-exists')
press('Keep both', 'document.querySelector(".dialog")')
h = js_hist(2, 240)
ok('the download keeps both: "small (2)"', h and h[0]['result'] == 'done' and os.path.isdir(f'{LOC}/small (2)') and same_tree(f'{LOC}/small', f'{LOC}/small (2)'), h and h[0])

# new folder, rename, delete on the server; delete here goes to the Trash
js('document.querySelector(\'.fx-pane[data-side="remote"] .fx-body\').focus(); return true;')
press('New folder')
wait('document.querySelector(".dialog input[name=name]")', 5)
fill('input[name=name]', 'made-here', 'document.querySelector(".dialog")')
press('Make folder', 'document.querySelector(".dialog")')
ok('New folder makes it on the server', wait('!document.querySelector(".dialog")', 10) and os.path.isdir(f'{REM}/made-here'))
press('Rename')
wait('document.querySelector(".dialog input[name=name]")', 5)
fill('input[name=name]', 'bad/name', 'document.querySelector(".dialog")')
press('Rename', 'document.querySelector(".dialog")')
ok('a name with a slash is refused', wait('document.querySelector(\'.dialog .field[data-f="name"].bad\')', 5), field_error('name'))
fill('input[name=name]', 'renamed', 'document.querySelector(".dialog")')
press('Rename', 'document.querySelector(".dialog")')
ok('Rename renames it', wait('!document.querySelector(".dialog")', 10) and os.path.isdir(f'{REM}/renamed') and not os.path.exists(f'{REM}/made-here'))
select('remote', 'renamed', 'small')
press('Delete')
ok('deleting on the server says what goes, and that it is for good', wait('(document.querySelector(".dialog h2") || {}).textContent === "Delete 2 folders from lab-1?"', 10)
   and js('return /2,?000 files|2000 files/.test(document.querySelector(".dialog").textContent) && /can\'t be undone/.test(document.querySelector(".dialog").textContent);'),
   js('return (document.querySelector(".dialog") || {}).textContent;'))
shot('files-delete')
press('Delete for good', 'document.querySelector(".dialog")')
ok('they are deleted from the server', wait('!document.querySelector(".dialog")', 20) and not os.path.exists(f'{REM}/renamed') and not os.path.exists(f'{REM}/small'))
select('local', 'notes.txt')
press('Delete')
ok('deleting here offers the Trash', wait('(document.querySelector(".dialog h2") || {}).textContent === "Move 1 file to the Trash?"', 10), dlg_title())
press('Move to Trash', 'document.querySelector(".dialog")')
trash = f'{W}/home/.local/share/Trash'
ok('the file is in the Trash, with its way back', wait('!document.querySelector(".dialog")', 10) and os.path.exists(f'{trash}/files/notes.txt')
   and f'Path={LOC}/notes.txt' in open(f'{trash}/info/notes.txt.trashinfo').read() and not os.path.exists(f'{LOC}/notes.txt'))

# pause, cancel (nothing half-written stays), then Retry from the history
js('RC.settings.setPrefs({ xferLimit: 8 }); return true;')
time.sleep(1)
select('local', 'big.bin')
x('key', 'ctrl+Return')
wait('/already there/.test((document.querySelector(".dialog h2") || {}).textContent)', 10)
press('Replace', 'document.querySelector(".dialog")')
ok('a limited transfer runs', wait('document.querySelector(".fx-tq .fx-x.running")', 15))
time.sleep(2)
js('document.querySelector(".fx-tq .fx-x.running .acts button[title=\'Pause transfer\']").click(); return true;')
ok('Pause pauses it', wait('document.querySelector(".fx-tq .fx-x.paused")', 10))
shot('files-paused')
js('RC.files.queue(); return true;')
ok('Queue & history shows it under Now', wait('document.querySelector("#fxNow .fx-x.paused")', 10))
js('document.querySelector("#fxNow .fx-x .acts button[title^=Cancel]").click(); return true;')
h = js_hist(3, 30)
ok('Cancel ends it as cancelled', h and h[0]['result'] == 'cancelled', h and h[0])
ok('... the old file is untouched and no .part is left', sha(f'{REM}/big.bin') == sha(f'{LOC}/big.bin') and not glob.glob(f'{REM}/*.part') and not glob.glob(f'{REM}/.*part*'))
js('RC.settings.setPrefs({ xferLimit: 0 }); return true;')
time.sleep(1)
wait('document.querySelectorAll("#fxHist tbody tr").length >= 3', 10)
shot('files-history')
press('Retry')
h = js_hist(4, 120)
ok('Retry sends it again', h and h[0]['result'] == 'done' and sha(f'{REM}/big.bin') == sha(f'{LOC}/big.bin'), h and h[0])
fill('#fxQueue input', 'small')
ok('the history can be searched', wait('document.querySelectorAll("#fxHist tbody tr").length === 2', 10),
   js('return document.querySelectorAll("#fxHist tbody tr").length;'))
press('Back to files')
js('document.querySelector(".fx-pin").click(); return true;')
ok('a pinned server folder shows in Places', wait(f'[...document.querySelectorAll(".fx-pl")].some(b => b.title === {json.dumps(REM)})', 10))
ok('the cards show disk space and memory for both sides', wait('/lab-1/.test(document.getElementById("fxDisk").textContent) && /This computer/.test(document.getElementById("fxMem").textContent)', 15))
ok('the round trip to the server is measured', wait('/\\d+ ms/.test(document.getElementById("fxNet").textContent)', 15), js('return document.getElementById("fxNet").textContent;'))
shot('files-done')
js('document.querySelector(\'.rail a[data-page="settings"]\').click(); return true;')
wait('document.querySelector("#pg-settings .set-main h1")', 10)
js('[...document.querySelectorAll(".set-nav button")].find(b => b.textContent === "Files & transfers").click(); return true;')
ok('Settings › Files & transfers: ask when a file is there, 90 days of history',
   wait('(document.querySelector("#pg-settings .set-main h1") || {}).textContent === "Files & transfers"', 10)
   and js('return document.querySelector(\'select[aria-label="When a file is already there"]\').value === "ask" && document.querySelector(\'select[aria-label="Keep the transfer history"]\').value === "90";'))
shot('settings-files')
js('[...document.querySelectorAll(".set-nav button")].find(b => b.textContent === "Connections").click(); return true;')
ok('Settings › Connections: an unused connection stays 10 minutes', wait('(document.querySelector(\'select[aria-label="Keep an unused connection open"]\') || {}).value === "10"', 10))
# Servers: edit and remove
js('document.querySelector(\'.rail a[data-page="servers"]\').click(); return true;')
js('[...document.querySelectorAll(".srv-item")].find(b => b.textContent.includes("lab-2")).click(); return true;')
wait('(document.querySelector(".hcard h1") || {}).textContent === "lab-2"', 10)
js('document.querySelector(".hcard button[title=\'Edit server\']").click(); return true;')
ok('Edit opens the wizard with the saved values', wait('(document.querySelector(".as-body input[name=host]") || {}).value === "127.0.0.1"', 10))
press('Cancel')
wait('document.querySelector(".hcard")', 10)
js('document.querySelector(".hcard button[title=\'Remove server\']").click(); return true;')
ok('Remove asks first', wait('(document.querySelector(".dialog h2") || {}).textContent === "Remove lab-2?"', 10))
press('Remove', 'document.querySelector(".dialog")')
ok('lab-2 is removed', wait('!RC.servers.list.some(s => s.name === "lab-2")', 10))
# ================================================================ 3b. milestone 4: drops, logs, keys & passwords
# lab-p reaches the same sshd through a proxy the test can cut, like a VPN dropping.
class Proxy:
    def __init__(self, target):
        self.target, self.up, self.conns, self.sent = target, True, [], 0
        self.lock = threading.Lock()
        self.srv = socket.socket()
        self.srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        self.srv.bind(('127.0.0.1', 0))
        self.srv.listen(50)
        self.port = self.srv.getsockname()[1]
        threading.Thread(target=self._accept, daemon=True).start()

    def _accept(self):
        while True:
            c, _ = self.srv.accept()
            if not self.up:
                c.close()
                continue
            try:
                s = socket.create_connection(('127.0.0.1', self.target), 5)
            except OSError:
                c.close()
                continue
            with self.lock:
                self.conns += [c, s]
            threading.Thread(target=self._pipe, args=(c, s, True), daemon=True).start()
            threading.Thread(target=self._pipe, args=(s, c, False), daemon=True).start()

    def _pipe(self, a, b, up):
        try:
            while True:
                d = a.recv(65536)
                if not d:
                    break
                if up:
                    with self.lock:
                        self.sent += len(d)
                b.sendall(d)
        except OSError:
            pass
        for s in (a, b):
            try:
                s.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass
            s.close()

    def cut(self):
        self.up = False
        with self.lock:
            cs, self.conns = self.conns, []
        for s in cs:
            try:
                s.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass
            s.close()

    def restore(self):
        self.up = True


prox = Proxy(PORT)
# a second client key with a passphrase (saved in the vault, to show with the PIN)
run('ssh-keygen', '-q', '-t', 'ed25519', '-N', 'pp-secret-42', '-C', 'smoke2', '-f', f'{W}/client2')
with open(f'{W}/authorized_keys', 'a') as fh:
    fh.write(open(f'{W}/client2.pub').read())
hostpub = open(f'{W}/hostkey.pub').read().split()
with open(f'{W}/known_hosts', 'a') as fh:
    fh.write(f'[127.0.0.1]:{prox.port} {hostpub[0]} {hostpub[1]}\n')
REM2 = f'{W}/remote2'
os.makedirs(REM2, exist_ok=True)
form = dict(id='', name='lab-p', host='127.0.0.1', port=prox.port, group='lab', color='', vpn='', vpnUser='', vpnPass='', keepVpnPass=False,
            user='ubuntu', auth='key', password='', keepPassword=False, keyPath=f'{W}/client2', keyId='', passphrase='pp-secret-42',
            keepPassphrase=False, startDir='', command='', keepAlive=15, legacy=False)
r = js(f'''const f = {json.dumps(form)};
  const t = await window.go.main.App.TestServer("smoke-m4", f);
  if (!t.ok) return t;
  await window.go.main.App.SaveServer("smoke-m4", f);
  await RC.servers.load();
  return {{ ok: RC.servers.list.some(s => s.name === "lab-p") }};''', 60)
ok('lab-p is saved, through the proxy, with a key passphrase in the vault', r and r.get('ok'), r)

# ---- a transfer pauses when the link drops and goes on by itself, nothing sent twice
js('RC.settings.setPrefs({ xferLimit: 8 }); return true;')
time.sleep(1)
js('document.querySelector(\'.rail a[data-page="files"]\').click(); return true;')
js('RC.files.openOn(RC.servers.byName("lab-p")); return true;')
ok('Files opens lab-p', wait('RC.files.paths().server === "lab-p"', 30), diag())
js(f'RC.files.go("remote", {json.dumps(REM2)}); return true;')
wait(f'RC.files.paths().remote === {json.dumps(REM2)}', 10)
js(f'RC.files.go("local", {json.dumps(LOC)}); return true;')
wait('[...document.querySelectorAll(\'.fx-pane[data-side="local"] .fx-row\')].some(r => r.dataset.name === "big.bin")', 10)
sent0 = prox.sent
nh = len(js('return window.go.main.App.TransferHistory("", "", 50);') or [])
select('local', 'big.bin')
x('key', 'ctrl+Return')
ok('the upload to lab-p runs', wait('document.querySelector(".fx-tq .fx-x.running")', 15), diag())
def part_size():
    # parts are hidden and named for their transfer: .big.bin.rc-<tag>-<hash>.part
    for f in glob.glob(f'{REM2}/.big.bin.rc-*.part'):
        try:
            return os.path.getsize(f)
        except OSError:
            pass
    return 0


end = time.time() + 30
while time.time() < end and part_size() < 30 << 20:
    time.sleep(0.2)
part = part_size()
prox.cut()
ok('pulling the link mid-transfer pauses it: "Link dropped"', wait('document.querySelector(".fx-tq .fx-x.offline")', 15), diag())
ok('... and says what it waits for', wait('/waiting for lab-p/.test(document.querySelector(".fx-tq .fx-x.offline").textContent)', 5),
   js('return (document.querySelector(".fx-tq .fx-x") || {}).textContent;'))
shot('m4-offline')
time.sleep(4)
prox.restore()
h = js_hist(nh + 1, 120)
ok('when the link is back it goes on by itself and finishes', h and h[0]['result'] == 'done', h and h[0])
ok('... the file is intact (SHA-256)', os.path.exists(f'{REM2}/big.bin') and sha(f'{REM2}/big.bin') == sha(f'{LOC}/big.bin'))
ok('... it says it went on after the drop', h and 'went on after 1 drop' in h[0]['msg'], h and h[0]['msg'])
sent = prox.sent - sent0
ok('... nothing was sent twice: it went on from where it stopped', part > 0 and sent < (96 << 20) + (12 << 20), f'{sent >> 20} MiB through the proxy, {part >> 20} MiB there at the drop')
ok('... no .part file is left', not glob.glob(f'{REM2}/*.part') and not glob.glob(f'{REM2}/.*part*'))
js('RC.settings.setPrefs({ xferLimit: 0 }); return true;')

# ---- a session tab reconnects by itself: scrollback kept, a new shell below a line
js('document.querySelector(\'.rail a[data-page="sessions"]\').click(); return true;')
first_tab = js('return (RC.sessions.activeTab() || {}).id || "";')
js('RC.sessions.open(RC.servers.byName("lab-p")); return true;')
ok('a session opens on lab-p', wait('[...document.querySelectorAll(".ctab")].some(t => t.dataset.state === "open" && t.textContent.includes("lab-p"))', 20), diag())
time.sleep(0.5)
term_focus()
type_keys('echo before-the-drop\n')
wait('(document.querySelector(".tpane:not([hidden]) .xterm-rows") || {}).textContent.includes("before-the-drop")', 10)
prox.cut()
ok('pulling the link: the tab shows it is reconnecting', wait('[...document.querySelectorAll(".ctab")].some(t => t.dataset.state === "reconnecting" && t.textContent.includes("lab-p"))', 20), diag())
shot('m4-tab-reconnecting')
time.sleep(3)
prox.restore()
ok('the link back: the tab reconnects by itself', wait('[...document.querySelectorAll(".ctab")].some(t => t.dataset.state === "open" && t.textContent.includes("lab-p"))', 60), diag())
ok('... the scrollback stays, with a line where the new shell starts',
   wait('(document.querySelector(".tpane:not([hidden]) .xterm-rows") || {}).textContent.includes("reconnected at")', 10)
   and 'before-the-drop' in (term_text() or ''), term_text())
term_focus()
type_keys('echo after-the-drop\n')
ok('... and the new shell works', wait('(document.querySelector(".tpane:not([hidden]) .xterm-rows") || {}).textContent.includes("after-the-drop")', 10))
js('await window.runtime.ClipboardSetText("echo pasted-$((40+2))"); return true;')
term_focus()
x('key', 'ctrl+shift+v')
time.sleep(0.8)
type_keys('\n')
ok('Ctrl+Shift+V pastes once', wait('(document.querySelector(".tpane:not([hidden]) .xterm-rows") || {}).textContent.includes("pasted-42")', 10)
   and (term_text() or '').count('echo pasted-$((40+2))') == 1, term_text())
shot('m4-tab-back')

# ---- VPN & logs: every failure names its step and a fix that opens the field
js('document.querySelector(\'.rail a[data-page="vpn"]\').click(); return true;')
ok('VPN & logs opens, with the log', wait('document.querySelectorAll("#logList .lrow").length > 0', 15), diag())
ok('the drop is logged as an error for lab-p, with a fix',
   wait('[...document.querySelectorAll("#logList .lrow")].some(r => r.dataset.level === "error" && r.textContent.includes("lab-p"))', 10),
   js('return [...document.querySelectorAll("#logList .lrow")].slice(0, 12).map(r => r.textContent).join(" | ");'))
js('[...document.querySelectorAll(".seg button")].find(b => /^Errors/.test(b.textContent)).click(); return true;')
ok('"Errors" shows only errors', wait('document.querySelectorAll("#logList .lrow").length > 0 && [...document.querySelectorAll("#logList .lrow")].every(r => r.dataset.level === "error")', 10))
js('[...document.querySelectorAll("#logList .lrow")].find(r => r.textContent.includes("lab-p")).click(); return true;')
ok('opening the line shows its raw output and what to do', wait('document.querySelector("#logList .lx pre") && document.querySelector("#logList .lfix")', 5),
   js('return (document.querySelector("#logList .lx") || {}).textContent;'))
shot('m4-logs')
fixbtn = js('const b = document.querySelector("#logList .lfix button"); return b ? b.textContent : "";')
ok('the fix has a button to the place to fix it', bool(fixbtn), js('return (document.querySelector("#logList .lfix") || {}).textContent;'))
if fixbtn:
    js('document.querySelector("#logList .lfix button").click(); return true;')
    ok('... which opens lab-p at that field', wait('!document.getElementById("pg-servers").hidden && document.querySelector("#pg-servers .hl") && (document.querySelector(".as-body input[name=name]") || {}).value !== undefined', 10), diag())
    press('Cancel')
    wait('!document.querySelector(".as-body")', 5)
    if js('return !!document.querySelector(".dialog");'):
        press('Leave', 'document.querySelector(".dialog")')
js('document.querySelector(\'.rail a[data-page="vpn"]\').click(); return true;')
fill('#logQ', 'lab-p')
ok('the log can be searched', wait('document.querySelectorAll("#logList .lrow").length > 0 && [...document.querySelectorAll("#logList .lrow")].every(r => /lab-p/.test(r.textContent))', 10),
   js('return document.getElementById("logList").textContent.slice(0, 300);'))
fill('#logQ', '')
js('[...document.querySelectorAll(".seg button")].find(b => /^All/.test(b.textContent)).click(); return true;')
ok('no VPN profile: the page says so', wait('/No VPN profiles yet/.test(document.getElementById("vpnCards").textContent)', 10))

# ---- Keys & passwords: logins with their last test; showing a saved secret needs the PIN
js('document.querySelector(\'.rail a[data-page="keys"]\').click(); return true;')
ok('Keys & passwords lists every login', wait('["lab-1", "lab-p"].every(n => document.querySelector(`#kTable tr[data-server="${RC.servers.byName(n).id}"]`))', 15), diag())
ok('lab-p\'s login shows "Works" from its last connect', wait(f'/Works/.test(document.querySelector(`#kTable tr[data-server="${{RC.servers.byName("lab-p").id}}"]`).textContent)', 10),
   js('return document.getElementById("kTable").textContent.slice(0, 400);'))
shot('m4-keys')
js('document.querySelector(`#kTable tr[data-server="${RC.servers.byName("lab-p").id}"] button[title="Show with PIN"]`).click(); return true;')
ok('the eye asks for the PIN', wait('/Enter your PIN to show this password/.test((document.querySelector(".dialog h2") || {}).textContent)', 10), dlg_title())
time.sleep(0.4)
type_keys(WRONG_PIN)
x('key', 'Return')
ok('a wrong PIN is refused, with the tries left', wait('/left|wrong/i.test((document.querySelector(".dialog .err-msg:not([hidden])") || {}).textContent)', 10),
   js('return (document.querySelector(".dialog") || {}).textContent;'))
js('const d = document.querySelector(".dialog input"); if (d) d.focus(); return true;')
time.sleep(0.3)
type_keys(PIN)
x('key', 'Return')
ok('the right PIN shows the saved passphrase', wait('(document.querySelector("#kTable .sec .shown") || {}).textContent === "pp-secret-42"', 10),
   js('return document.getElementById("kTable").textContent.slice(0, 400);'))
ok('... with 30 seconds left on it', wait('/^(30|29|28) s$/.test((document.querySelector("#kTable .sec .left") || {}).textContent)', 3))
shot('m4-reveal')
js('document.querySelector("#kTable button[title^=\'Copy\']").click(); return true;')
ok('Copy says the clipboard is cleared in 30 seconds', toast_has('cleared in 30 seconds', 10))
t0 = time.time()
ok('it hides itself after 30 seconds', wait('!document.querySelector("#kTable .sec .shown")', 40), f'{time.time() - t0:.0f} s')

# a new ED25519 key in the vault
js('document.getElementById("keysNew").click(); return true;')
wait('/Make a new SSH key/.test((document.querySelector(".dialog h2") || {}).textContent)', 5)
fill('.dialog input', 'smoke key')
press('Make key', 'document.querySelector(".dialog")')
ok('New key makes an ED25519 key in the vault', wait('[...document.querySelectorAll(".kk")].some(k => /smoke key/.test(k.textContent) && /ssh-ed25519|ED25519/i.test(k.textContent))', 10),
   js('return [...document.querySelectorAll(".kk")].map(k => k.textContent).join(" | ");'))

# install it on lab-p, then log in with it alone
js('[...document.querySelectorAll(".kk")].find(k => /smoke key/.test(k.textContent)).querySelector("button[title=More]").click(); return true;')
press('Install on a server', 'document.querySelector(".menu")')
ok('Install asks which server', wait('/Install smoke key on a server/.test((document.querySelector(".dialog h2") || {}).textContent)', 5), dlg_title())
js('const s = document.querySelector(".dialog select"); s.value = RC.servers.byName("lab-p").id; s.dispatchEvent(new Event("change")); return true;')
press('Install', 'document.querySelector(".dialog")')
ok('the key is installed and a key-only login works', wait('/Log in to lab-p with smoke key/.test((document.querySelector(".dialog h2") || {}).textContent)', 30), diag())
ok('... it was added to the server\'s authorized_keys', 'srt-studio@' in open('/home/ubuntu/.ssh/authorized_keys').read() if os.path.exists('/home/ubuntu/.ssh/authorized_keys') else False)
press('Use the key', 'document.querySelector(".dialog")')
ok('lab-p logs in with the vault key now', wait('RC.servers.list.some(s => s.name === "lab-p") && /smoke key/.test(document.querySelector(`#kTable tr[data-server="${RC.servers.byName("lab-p").id}"]`).textContent)', 10),
   js('return document.getElementById("kTable").textContent.slice(0, 500);'))

# a changed host key: refused, flagged, compared, then trusted with the PIN
pid_ = js('return RC.servers.byName("lab-p").id;')
run('ssh-keygen', '-q', '-t', 'ed25519', '-N', '', '-f', f'{W}/otherhost')
other = open(f'{W}/otherhost.pub').read().split()
kh = open(f'{W}/known_hosts').read().replace(f'[127.0.0.1]:{prox.port} {hostpub[0]} {hostpub[1]}', f'[127.0.0.1]:{prox.port} {other[0]} {other[1]}')
open(f'{W}/known_hosts', 'w').write(kh)
r = js(f'return await window.go.main.App.TestLogin("smoke-hk", {json.dumps(pid_)}, false);', 60)
ok('a changed host key is refused at the Host key step', r and not r.get('ok') and r.get('step') == 'Host key', r)
js('RC.keys.load(); return true;')
ok('Keys & passwords flags it', wait('/lab-p has a new host key/.test((document.querySelector(".hkwarn") || {}).textContent)', 10),
   js('return (document.getElementById("kHostKeys") || {}).textContent;'))
ok('... and the rail shows it', wait('!document.getElementById("railKeys").hidden', 5))
shot('m4-hostkey')
press('Compare fingerprints', 'document.querySelector(".hkwarn")')
ok('Compare shows the known and the new fingerprint', wait('document.querySelector(".dialog .fpcmp") && /SHA256:/.test(document.querySelector(".dialog .fpcmp").textContent)', 5))
press('Trust the new key…', 'document.querySelector(".dialog")')
ok('trusting it asks for the PIN', wait('/Enter your PIN to trust the new key/.test((document.querySelector(".dialog h2") || {}).textContent)', 10), dlg_title())
time.sleep(0.4)
js('const d = document.querySelector(".dialog input"); if (d) d.focus(); return true;')
type_keys(PIN)
x('key', 'Return')
ok('the PIN trusts it: known_hosts has the new key, the warning goes', wait('!document.querySelector(".hkwarn")', 10)
   and other[1] not in open(f'{W}/known_hosts').read(), diag())
r = js(f'return await window.go.main.App.TestLogin("smoke-hk2", {json.dumps(pid_)}, false);', 60)
ok('... and lab-p logs in again', r and r.get('ok'), r)

# ================================================================ 3c. milestone 5: usage charts and notes
# lab-u: a fresh server with a week of sessions written into the data file, one a day
form_u = dict(form, name='lab-u', port=PORT, keyPath=f'{W}/client', passphrase='', keepAlive=0)
r = js(f'''const f = {json.dumps(form_u)};
  const t = await window.go.main.App.TestServer("smoke-m5", f);
  if (!t.ok) return t;
  await window.go.main.App.SaveServer("smoke-m5", f);
  await RC.servers.load();
  const s = RC.servers.byName("lab-u");
  return {{ ok: !!s, id: s && s.id }};''', 60)
ok('lab-u is saved', r and r.get('ok'), r)
luid = r and r.get('id')
import sqlite3
now_ms = int(time.time() * 1000)
seeded = []
for k in range(7):
    st = now_ms - k * 86400000 - 3 * 3600000
    ln = (60 + 10 * k) * 60000
    seeded.append((st, st + ln))
db = sqlite3.connect(f'{W}/data/rc.db', timeout=10)
db.executemany('INSERT INTO usage(server, started, ended, used, reason) VALUES (?, ?, ?, ?, ?)',
               [(luid, a, b, (b - a) // 1000, 'closed') for a, b in seeded])
db.commit()
db.close()


def local_ms(y, m, d):
    return int(time.mktime((y, m, d, 0, 0, 0, 0, 0, -1)) * 1000)


lt = time.localtime()
week_a = local_ms(lt.tm_year, lt.tm_mon, lt.tm_mday - lt.tm_wday)
week_b = local_ms(lt.tm_year, lt.tm_mon, lt.tm_mday - lt.tm_wday + 7)
year_a, year_b = local_ms(lt.tm_year, 1, 1), local_ms(lt.tm_year + 1, 1, 1)
today_a, today_b = local_ms(lt.tm_year, lt.tm_mon, lt.tm_mday), local_ms(lt.tm_year, lt.tm_mon, lt.tm_mday + 1)


def over(a, b):
    return sum(max(0, min(e, b) - max(s, a)) for s, e in seeded) / 60000


def dur_text(m):
    m = round(m)
    if m < 60:
        return f'{m} min'
    return f'{m // 60} h {m % 60} min' if m % 60 else f'{m // 60} h'


week_days = sum(1 for d in range(7) if over(local_ms(lt.tm_year, lt.tm_mon, lt.tm_mday - lt.tm_wday + d), local_ms(lt.tm_year, lt.tm_mon, lt.tm_mday - lt.tm_wday + d + 1)) > 0)
js('document.querySelector(\'.rail a[data-page="servers"]\').click(); return true;')
js('[...document.querySelectorAll(".srv-item")].find(b => b.textContent.includes("lab-u")).click(); return true;')
ok('the Servers page shows lab-u with its usage and its note', wait('(document.querySelector(".hcard h1") || {}).textContent === "lab-u" && document.querySelector(".sv-usage .u-plot svg") && document.querySelector(".sv-notes .nt-body")', 15), diag())
js('[...document.querySelectorAll(".sv-usage .seg button")].find(b => b.textContent === "Week").click(); return true;')
ok('this week: a bar for each day with a session', wait(f'document.querySelectorAll(".sv-usage .u-plot .bar").length === {week_days}', 10),
   f'{week_days} expected, ' + str(js('return document.querySelectorAll(".sv-usage .u-plot .bar").length;')))
ok('... and its total', wait(f'(document.querySelector(".sv-usage .u-sum .hero b") || {{}}).textContent === {json.dumps(dur_text(over(week_a, week_b)))}', 5),
   f'{dur_text(over(week_a, week_b))} expected, ' + str(js('return document.querySelector(".sv-usage .u-sum").textContent;')))
shot('m5-usage-week')
if min(a for a, _ in seeded) >= week_a:
    # every seeded day is in this week (the test runs on a Sunday): nothing earlier to go to
    ok('the arrow back is off: nothing before the first session', js('const b = document.querySelector(".sv-usage [data-nav=\'-1\']"); return b.disabled && b.title === "Nothing earlier";'),
       js('const b = document.querySelector(".sv-usage [data-nav=\'-1\']"); return b.disabled + " " + b.title;'))
else:
    js('document.querySelector(".sv-usage [data-nav=\'-1\']").click(); return true;')
    prev_total = over(week_a - 7 * 86400000, week_a)
    ok('the arrow goes to the week before, with its total', wait(f'(document.querySelector(".sv-usage .u-sum .hero b") || {{}}).textContent === {json.dumps(dur_text(prev_total))} && !document.querySelector(".sv-usage .u-cur:not([hidden])")', 10),
       js('return document.querySelector(".sv-usage .u-h").textContent + " | " + document.querySelector(".sv-usage .u-sum").textContent;'))
    js('document.querySelector(".sv-usage .u-jump").click(); return true;')
    wait('!document.querySelector(".sv-usage .u-cur").hidden', 5)
js('[...document.querySelectorAll(".sv-usage .seg button")].find(b => b.textContent === "Year").click(); return true;')
ok('this year: the whole week counts', wait(f'(document.querySelector(".sv-usage .u-sum .hero b") || {{}}).textContent === {json.dumps(dur_text(over(year_a, year_b)))}', 10),
   f'{dur_text(over(year_a, year_b))} expected, ' + str(js('return document.querySelector(".sv-usage .u-sum").textContent;')))
js('document.querySelector(".sv-usage .u-tbl").click(); return true;')
ok('... and as a table, one row a month', wait('document.querySelectorAll(".sv-usage .u-table tbody tr").length === 12', 5))
js('document.querySelector(".sv-usage .u-tbl").click(); return true;')
js('[...document.querySelectorAll(".sv-usage .seg button")].find(b => b.textContent === "Day").click(); return true;')
today_n = sum(1 for s, e in seeded if e > today_a and s < today_b)
ok('today: each session from login to disconnect', wait(f'document.querySelectorAll(".sv-usage .u-plot .seslane").length === {today_n}', 10),
   js('return document.querySelectorAll(".sv-usage .u-plot .seslane").length;'))
shot('m5-usage-day')
js('[...document.querySelectorAll(".sv-usage .seg button")].find(b => b.textContent === "Week").click(); return true;')

# the note: formatting, saved in the vault, never sent as script
js('const b = document.querySelector(".sv-notes .nt-body"); b.focus(); return true;')
time.sleep(0.3)
type_keys('Where I left off')
x('key', 'ctrl+a')
x('key', 'ctrl+b')
x('key', 'End')
type_keys(' then more')
ok('the note saves as you type', wait('/Saved \\d\\d:\\d\\d/.test(document.querySelector(".sv-notes .nt-foot").textContent)', 10),
   js('return document.querySelector(".sv-notes .nt-foot").textContent;'))
t_first = time.time()


def note_has(sid, pat, timeout=10):
    end = time.time() + timeout
    while time.time() < end:
        n = js(f'return (await window.go.main.App.Note({json.dumps(sid)})).html;')
        if n and re.search(pat, n):
            return True
        time.sleep(0.3)
    return False


ok('... in the vault, with its bold', note_has(luid, r'(<b>|font-weight: (bold|700))Where I left off then more'),
   js(f'return (await window.go.main.App.Note({json.dumps(luid)})).html;'))
js('document.activeElement && document.activeElement.blur(); return true;')
c0 = js(f'return (await window.go.main.App.Note({json.dumps(luid)})).versions;')
r = js(f'''const n = await window.go.main.App.Note({json.dumps(luid)});
  const v = await window.go.main.App.SaveNote({json.dumps(luid)}, n.html + '<p>x<img src=x onerror="window.__xss=1"><script>window.__xss=2</script></p>', n.ver - 1, "test");
  return v.html;''')
ok('markup that could run is taken out before it is saved', r and '<img' not in r and '<script' not in r and 'onerror' not in r, r)
ok('... and the open note shows the change made elsewhere, without running anything', wait('/x$/.test(document.querySelector(".sv-notes .nt-body").textContent.trim()) && window.__xss === undefined', 10),
   js('return [document.querySelector(".sv-notes .nt-body").innerHTML, window.__xss];'))
vs = js(f'return await window.go.main.App.NoteVersions({json.dumps(luid)});')
ok('a change from another view keeps the text before it as a version', vs and len(vs) == c0 + 1 and vs[0]['why'] == 'other' and vs[0]['preview'] == 'Where I left off then more', vs)

# the same note in the dock of a session on lab-u
js('RC.sessions.open(RC.servers.byName("lab-u")); return true;')
ok('a session opens on lab-u', wait('[...document.querySelectorAll(".ctab")].some(t => t.dataset.state === "open" && t.textContent.includes("lab-u"))', 20), diag())
js('if (!RC.dock.shown()) RC.dock.toggle(); document.querySelector(\'.dock-tabs [data-dt="notes"]\').click(); return true;')
ok('the dock\'s Notes tab shows the same note', wait('/Where I left off/.test((document.querySelector(".dock-note .nt-body") || {}).textContent)', 10), diag())
js('const b = document.querySelector(".dock-note .nt-body"); b.focus(); const r = document.createRange(); r.selectNodeContents(b); r.collapse(false); getSelection().removeAllRanges(); getSelection().addRange(r); return true;')
type_keys(' written in the dock')
ok('writing there saves it', wait('/written in the dock/.test(document.querySelector(".dock-note .nt-foot").textContent) || /Saved/.test(document.querySelector(".dock-note .nt-foot").textContent)', 10)
   and note_has(luid, 'written in the dock'))
shot('m5-dock-note')
js('document.querySelector(\'.dock-tabs [data-dt="telemetry"]\').click(); return true;')
js('document.querySelector(\'.rail a[data-page="servers"]\').click(); return true;')
ok('the Servers page shows what was written in the dock', wait('/written in the dock/.test((document.querySelector(".sv-notes .nt-body") || {}).textContent)', 10),
   js('return (document.querySelector(".sv-notes .nt-body") || {}).textContent;'))

# a version a minute later, then bring an old one back
left = 62 - (time.time() - t_first)
if left > 0:
    time.sleep(left)
js('const b = document.querySelector(".sv-notes .nt-body"); b.focus(); const r = document.createRange(); r.selectNodeContents(b); r.collapse(false); getSelection().removeAllRanges(); getSelection().addRange(r); return true;')
type_keys(' and a minute later')
note_has(luid, 'a minute later')
ok('a minute later, a change keeps a version again', wait(f'/{c0 + 2} earlier versions/.test(document.querySelector(".sv-notes .nt-foot").textContent)', 10),
   js('return document.querySelector(".sv-notes .nt-foot").textContent;'))
js('document.querySelector(".sv-notes .nt-b.vers").dispatchEvent(new MouseEvent("mousedown", { bubbles: true })); document.querySelector(".sv-notes .nt-b.vers").click(); return true;')
ok('Versions lists them, newest first', wait(f'document.querySelectorAll(".sv-notes .nt-pop .vrow").length === {c0 + 2}', 10),
   js('return (document.querySelector(".sv-notes .nt-pop") || {}).textContent;'))
shot('m5-versions')
js('[...document.querySelectorAll(".sv-notes .nt-pop .vrow")].find(r => /changed in another view/.test(r.textContent)).querySelector("button[title=\'Bring it back\']").click(); return true;')
ok('Restore brings back the text from before the other view\'s change', wait('document.querySelector(".sv-notes .nt-body").textContent.trim() === "Where I left off then more"', 10),
   js('return document.querySelector(".sv-notes .nt-body").textContent;'))
ok('... and keeps the text it replaced as a version', wait(f'/{c0 + 3} earlier versions/.test(document.querySelector(".sv-notes .nt-foot").textContent)', 10),
   js('return document.querySelector(".sv-notes .nt-foot").textContent;'))
restored = js(f'return (await window.go.main.App.Note({json.dumps(luid)})).html;')

# deleting a note needs the PIN (lab-p's, written for this)
pidp = js('return RC.servers.byName("lab-p").id;')
js(f'await window.go.main.App.SaveNote({json.dumps(pidp)}, "<p>to be deleted</p>", 0, "test"); return true;')
js('[...document.querySelectorAll(".srv-item")].find(b => b.textContent.includes("lab-p")).click(); return true;')
wait('/to be deleted/.test((document.querySelector(".sv-notes .nt-body") || {}).textContent)', 10)
js('document.querySelector(".sv-notes .nt-b.vers").click(); return true;')
wait('document.querySelector(".sv-notes .nt-pop .vfoot button")', 10)
js('document.querySelector(".sv-notes .nt-pop .vfoot button").click(); return true;')
ok('Delete note asks first', wait('/Delete the note for lab-p/.test((document.querySelector(".dialog h2") || {}).textContent)', 5), dlg_title())
press('Delete…', 'document.querySelector(".dialog")')
ok('... then for the PIN', wait('/Enter your PIN to delete the note/.test((document.querySelector(".dialog h2") || {}).textContent)', 5), dlg_title())
time.sleep(0.4)
js('const d = document.querySelector(".dialog input"); if (d) d.focus(); return true;')
type_keys(PIN)
x('key', 'Return')
ok('the PIN deletes it', wait('!document.querySelector(".dialog") && document.querySelector(".sv-notes .nt-body").textContent.trim() === ""', 10), diag())
n = js(f'return await window.go.main.App.Note({json.dumps(pidp)});')
ok('... and its versions', n and n['html'] == '' and n['versions'] == 0, n)
ok('lab-u\'s note is untouched', js(f'return (await window.go.main.App.Note({json.dumps(luid)})).html;') == restored)

# ================================================================ 3d. milestone 6: forwards, jump hosts, editing, exports
import http.server
import pwd
import threading as _th
import urllib.request

# a stand-in Jupyter on the "server" (the same container): it answers only with its token, and
# leaves the runtime file a real Jupyter writes, where the app finds the token
JPORT, JTOKEN = free_port(), 'tok-' + os.urandom(6).hex()


class _Jup(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        okk = ('token=' + JTOKEN) in self.path
        self.send_response(200 if okk else 403)
        self.end_headers()
        self.wfile.write(b'jupyter-ok' if okk else b'no token')

    def log_message(self, *a):
        pass


jsrv = http.server.ThreadingHTTPServer(('127.0.0.1', JPORT), _Jup)
_th.Thread(target=jsrv.serve_forever, daemon=True).start()
rhome = pwd.getpwuid(os.getuid()).pw_dir
rt_dir = f'{rhome}/.local/share/jupyter/runtime'
os.makedirs(rt_dir, exist_ok=True)
json.dump({'port': JPORT, 'token': JTOKEN, 'base_url': '/', 'pid': 4242}, open(f'{rt_dir}/jpserver-4242.json', 'w'))

js('RC.sessions.activate([...RC.sessions.tabs()].find(t => t.srv && t.srv.name === "lab-u" && t.state === "open").id); return true;')
js('document.querySelector(\'.rail a[data-page="sessions"]\').click(); return true;')
js('if (!RC.dock.shown()) RC.dock.toggle(); document.querySelector(\'.dock-tabs [data-dt="ports"]\').click(); return true;')
ok('the dock\'s Ports tab shows lab-u\'s forwards (none yet)', wait('/No port forwards yet/.test((document.querySelector(".dock-ports") || {}).textContent)', 10), diag())
press('Find', 'document.querySelector(".dock-ports")')
ok('Find lists what listens on the server, Jupyter named from its runtime file',
   wait(f'/Jupyter/.test((document.querySelector(\'.dock-ports .fw-lrow[data-port="{JPORT}"]\') || {{}}).textContent)', 15),
   js('return (document.querySelector(".dock-ports .fw-found") || {}).textContent;'))
shot('m6-find')
js(f'document.querySelector(\'.dock-ports .fw-lrow[data-port="{JPORT}"] button\').click(); return true;')
ok('Add opens the form, filled in', wait('/Add port forward/.test(document.querySelector(".dialog h2") ? document.querySelector(".dialog h2").textContent : "")', 5)
   and js('return document.querySelector(".fw-dlg input").value;') == 'Jupyter', dlg_title())
LPORT = int(js('return document.querySelectorAll(".fw-dlg input")[3].value;') or 0)
ok('... with a free port on this computer (the server\'s own is taken here)', LPORT and LPORT != JPORT, LPORT)
press('Add', 'document.querySelector(".dialog")')
ok('the forward is saved, off', wait('document.querySelector(".dock-ports .fw-row[data-state=\\"off\\"]")', 10), diag())
opened = f'{W}/opened.txt'
if os.path.exists(opened):
    os.remove(opened)
js('document.querySelector(".dock-ports .fw-row [data-fwopen]").click(); return true;')
for _ in range(60):
    if os.path.exists(opened) and open(opened).read().strip():
        break
    time.sleep(0.25)
url = open(opened).read().strip() if os.path.exists(opened) else ''
ok('Open starts it and opens the browser on 127.0.0.1, signed in with Jupyter\'s token: one click',
   url.startswith(f'http://127.0.0.1:{LPORT}/') and JTOKEN in url, url.replace(JTOKEN, '<token>'))
try:
    body = urllib.request.urlopen(url, timeout=10).read()
except Exception as e:  # noqa: BLE001
    body = str(e).encode()
ok('... and that page is Jupyter on the server, through the SSH connection', body == b'jupyter-ok', body[:80])
ok('the forward shows on, with its link', wait('/On since/.test((document.querySelector(".dock-ports .fw-row[data-state=\\"on\\"]") || {}).textContent)', 10), diag())
fw = js(f'return await window.go.main.App.Forwards({json.dumps(luid)});')
ok('... and it listens only on this computer', fw and fw[0]['on'] and fw[0]['total'] >= 1 and fw[0]['url'].startswith('http://127.0.0.1:'), fw)
shot('m6-ports')
js('document.querySelector(".dock-ports .fw-row .switch").click(); return true;')
ok('the switch stops it', wait('document.querySelector(".dock-ports .fw-row[data-state=\\"off\\"]")', 10))
try:
    urllib.request.urlopen(f'http://127.0.0.1:{LPORT}/', timeout=3)
    closed = False
except Exception:  # noqa: BLE001
    closed = True
ok('... and the port on this computer closes', closed)
r = js(f'''const f = (await window.go.main.App.Forwards({json.dumps(luid)}))[0];
  const r2 = await window.go.main.App.SaveForward({json.dumps(luid)}, {{ id: "", name: "Clash", local: {JPORT}, host: "localhost", port: 22, auto: false }});
  let e2 = ""; try {{ await window.go.main.App.StartForward("", {json.dumps(luid)}, r2.id); }} catch (e) {{ e2 = String(e); }}
  await window.go.main.App.RemoveForward({json.dumps(luid)}, r2.id);
  const r3 = await window.go.main.App.SaveForward({json.dumps(luid)}, {{ id: "", name: "", local: 80, host: "localhost", port: 22 }});
  await window.go.main.App.SaveForward({json.dumps(luid)}, {{ id: f.id, name: f.name, local: f.local, host: f.host, port: f.port, auto: true }});
  return {{ busy: e2, low: r3.field + ":" + r3.msg }};''')
ok('a port this computer already uses is named, with the fix', r and 'used by another program' in r['busy'], r)
ok('a port below 1024 here is refused', r and r['low'].startswith('local:'), r)
js('RC.sessions.open(RC.servers.byName("lab-u")); return true;')
auto_on = False
for _ in range(80):
    fl = js(f'return await window.go.main.App.Forwards({json.dumps(luid)});') or []
    if fl and fl[0]['on']:
        auto_on = True
        break
    time.sleep(0.25)
ok('a forward marked "with sessions" starts with the next session', auto_on, fl)
js(f'const f = (await window.go.main.App.Forwards({json.dumps(luid)}))[0]; await window.go.main.App.StopForward({json.dumps(luid)}, f.id); return true;')
js('RC.sessions.closeActive(); return true;')

# a server through a jump host (lab-1), with a start folder and a command after login
for d in ('startdir', 'follow1', 'follow2'):
    os.makedirs(f'{W}/{d}', exist_ok=True)
l1 = js('return RC.servers.byName("lab-1").id;')
form_j = dict(form_u, name='lab-j', jump=l1, startDir=f'{W}/startdir', command='echo after-login-$((6*7))')
r = js(f'''const f = {json.dumps(form_j)};
  const t = await window.go.main.App.TestServer("smoke-m6", f);
  if (!t.ok) return t;
  await window.go.main.App.SaveServer("smoke-m6", f);
  await RC.servers.load();
  const s = RC.servers.byName("lab-j");
  return {{ ok: !!s, id: s && s.id, jump: s && s.jumpName }};''', 60)
ok('lab-j is tested and saved, through the jump host lab-1', r and r.get('ok') and r.get('jump') == 'lab-1', r)
ljid = r and r.get('id')
js('RC.sessions.open(RC.servers.byName("lab-j")); return true;')
ok('a session opens on lab-j through lab-1', wait('(RC.sessions.activeTab() || {}).state === "open" && RC.sessions.activeTab().info.jump === "lab-1"', 30), diag())
ok('the command after login ran, in the start folder', wait('/after-login-42/.test(document.querySelector(".tpane:not([hidden]) .xterm-rows").textContent)', 15), term_text()[-300:])
term_focus()
type_keys(f'cd {W}/follow1\n')
time.sleep(1)
lj_tab = js('return RC.sessions.activeTab().id;')
ok('removing a jump host others use is refused', 'go through this server' in (js(f'try {{ await window.go.main.App.RemoveServer({json.dumps(l1)}); return ""; }} catch (e) {{ return String(e); }}') or ''))

# Files follows the terminal's folder, then a server file is edited here
js('RC.files.openOn(RC.servers.byName("lab-j")); return true;')
ok('Files opens lab-j in the terminal\'s folder (not its start folder)', wait(f'RC.files.paths().remote === {json.dumps(W + "/follow1")}', 20), js('return RC.files.paths();'))
ok('... and says it follows the terminal', wait('document.querySelector(".fx-follow.on")', 5))
js(f'await window.go.main.App.Write({json.dumps(lj_tab)}, "cd {W}/follow2\\n"); return true;')
ok('a cd in the terminal moves the server side, while Files is open', wait(f'RC.files.paths().remote === {json.dumps(W + "/follow2")}', 10), js('return RC.files.paths();'))
open(f'{W}/follow2/edit-me.txt', 'w').write('line one\n')
js('RC.files.reload("remote"); return true;')
wait('[...document.querySelectorAll(\'.fx-pane[data-side="remote"] .fx-row[data-name]\')].some(r => r.dataset.name === "edit-me.txt")', 10)
js(f'RC.settings.setPrefs({{ editor: {json.dumps(W + "/bin/fake-editor")} }}); await RC.settings.flush(); return true;')
time.sleep(0.5)
select('remote', 'edit-me.txt')
press('Edit', 'document.querySelector(".fx-tools")')
for _ in range(40):
    if os.path.exists(f'{W}/editor.log') and open(f'{W}/editor.log').read().strip():
        break
    time.sleep(0.25)
local_copy = open(f'{W}/editor.log').read().strip().splitlines()[-1] if os.path.exists(f'{W}/editor.log') else ''
ok('Edit opens a private copy in the editor', local_copy.endswith('/edit-me.txt') and '/edits/' in local_copy and open(local_copy).read() == 'line one\n', local_copy)
ok('... and Files lists it under Editing', wait('/edit-me.txt/.test((document.querySelector("#fxPlaces") || {}).textContent) && /Editing/.test(document.querySelector("#fxPlaces").textContent)', 5))
open(local_copy, 'a').write('line two\n')
for _ in range(40):
    if open(f'{W}/follow2/edit-me.txt').read() == 'line one\nline two\n':
        break
    time.sleep(0.25)
ok('a save in the editor goes back to the server by itself', open(f'{W}/follow2/edit-me.txt').read() == 'line one\nline two\n')
ok('... and says so', toast_has('edit-me.txt: saved on lab-j', 10))
shot('m6-files-edit')
open(f'{W}/follow2/edit-me.txt', 'w').write('changed on the server\n')
os.utime(f'{W}/follow2/edit-me.txt', (time.time() - 3600, time.time() - 3600))
open(local_copy, 'a').write('line three\n')
ok('a file changed on the server meanwhile is not overwritten: it asks', wait('/edit-me.txt changed on lab-j/.test((document.querySelector(".dialog h2") || {}).textContent)', 15), dlg_title())
ok('... and the server keeps its copy until you choose', open(f'{W}/follow2/edit-me.txt').read() == 'changed on the server\n')
press('Replace it with mine', 'document.querySelector(".dialog")')
for _ in range(40):
    if 'line three' in open(f'{W}/follow2/edit-me.txt').read():
        break
    time.sleep(0.25)
ok('Replace sends this copy', open(f'{W}/follow2/edit-me.txt').read() == 'line one\nline two\nline three\n')
ev = js('return await window.go.main.App.Edits();')
r = js(f'try {{ await window.go.main.App.EditDone({json.dumps(ev[0]["id"])}, false); return ""; }} catch (e) {{ return String(e); }}')
ok('Done editing removes the copy here, once the server has everything', r == '' and not os.path.exists(os.path.dirname(local_copy)), r)

# exports and the back-up
r = js(f'return await window.go.main.App.ExportUsage("", {json.dumps(W + "/usage.csv")});')
csv_rows = open(f'{W}/usage.csv').read().splitlines() if os.path.exists(f'{W}/usage.csv') else []
ok('usage exports as CSV, every session of every server', r and not r.get('msg') and len(csv_rows) == r['count'] + 1 and r['count'] >= 7
   and csv_rows[0].startswith('Server,Started,Ended') and sum(1 for l in csv_rows if l.startswith('lab-u,')) >= 7, (r, csv_rows[:2]))
os.makedirs(f'{W}/exp', exist_ok=True)
r = js(f'return await window.go.main.App.ExportNotes({json.dumps(W + "/exp")}, {json.dumps(PIN)});')
mds = [f for f in os.listdir(r['path'])] if r and r.get('path') else []
ok('notes export as Markdown files, one per server (the PIN first)', 'lab-u.md' in mds
   and 'Where I left off' in open(f'{r["path"]}/lab-u.md').read() and open(f'{r["path"]}/lab-u.md').read().startswith('# lab-u'), (r, mds))
r = js(f'return await window.go.main.App.MakeBackup({json.dumps(W + "/b.rcbackup")}, "short", "short", {json.dumps(PIN)});')
ok('a weak back-up password is refused', r and r.get('field') == 'password', r)
BPW = 'Saffron-ledger-62-quay'
r = js(f'return await window.go.main.App.MakeBackup({json.dumps(W + "/b.rcbackup")}, {json.dumps(BPW)}, {json.dumps(BPW)}, {json.dumps(PIN)});', 60)
raw = open(f'{W}/b.rcbackup', 'rb').read() if os.path.exists(f'{W}/b.rcbackup') else b''
ok('the back-up is made: servers, notes and their versions', r and not r.get('msg') and r['counts']['server'] >= 4 and r['counts']['notever'] >= 3, r)
ok('... and nothing in the file can be read without its password', raw.startswith(b'RCBACKUP 1\n') and b'lab-u' not in raw and b'Where I left' not in raw)
js(f'await window.go.main.App.RemoveServer({json.dumps(ljid)}); await RC.servers.load(); return true;')
r = js(f'return await window.go.main.App.RestoreBackup({json.dumps(W + "/b.rcbackup")}, "not it", {json.dumps(PIN)});', 60)
ok('a wrong back-up password doesn\'t open it', r and r.get('field') == 'password', r)
r = js(f'return await window.go.main.App.RestoreBackup({json.dumps(W + "/b.rcbackup")}, {json.dumps(BPW)}, {json.dumps(PIN)});', 60)
ok('restoring adds back what is gone (lab-j), and keeps what is here', r and not r.get('msg') and r['counts'].get('servers') == 1 and r['counts'].get('kept', 0) >= 3, r)
ok('... lab-j comes back with its jump host and forwards', js('await RC.servers.load(); const s = RC.servers.byName("lab-j"); return s ? s.jumpName : "";') == 'lab-1')
ok('... and lab-u\'s note is as it was', js(f'return (await window.go.main.App.Note({json.dumps(luid)})).html;') == restored)
js('RC.settings.open("data"); return true;')
ok('Settings › Notes & data shows the last back-up', wait('/Last back-up: today/i.test(document.querySelector("#pg-settings").textContent)', 10),
   js('return document.querySelector("#pg-settings .set-main").textContent.slice(0, 300);'))
shot('m6-settings-data')
js('document.querySelector(\'.rail a[data-page="servers"]\').click(); return true;')
js('[...document.querySelectorAll(".srv-item")].find(b => b.textContent.includes("lab-u")).click(); return true;')
ok('the Servers page lists lab-u\'s forward', wait('/Jupyter/.test((document.querySelector(".sv-fwd") || {}).textContent)', 10))
shot('m6-server-forwards')
jsrv.shutdown()

# ================================================================ 3e. milestone 8: remote display through the SSH tunnel
# a stand-in desktop on the "server": it answers one line, then stays connected like an RDP server
DPORT = free_port()
desk_ev = []
dsock = socket.socket()
dsock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
dsock.bind(('127.0.0.1', DPORT))
dsock.listen(8)


def _desk():
    while True:
        try:
            c, _ = dsock.accept()
        except OSError:
            return

        def one(c=c):
            try:
                if c.recv(100):
                    c.sendall(b'desktop-ok\n')
                while c.recv(4096):
                    pass
                desk_ev.append('eof')
            except OSError as e:
                desk_ev.append('err ' + str(e))
            c.close()
        _th.Thread(target=one, daemon=True).start()


_th.Thread(target=_desk, daemon=True).start()
# a stand-in Remmina (with its RDP plugin next to it): it writes down its connection file, connects
# where the file says, and stays connected until the far end closes, like a viewer window
RLOG = f'{W}/remmina.log'
os.makedirs(f'{W}/lib/remmina/plugins', exist_ok=True)
open(f'{W}/lib/remmina/plugins/remmina-plugin-rdp.so', 'w').close()
open(f'{W}/bin/remmina', 'w').write(f"""#!/usr/bin/python3
import json, re, socket, sys, time
log = lambda **k: open({RLOG!r}, 'a').write(json.dumps(k) + '\\n')
f = sys.argv[sys.argv.index('-c') + 1]
txt = open(f).read()
log(ev='start', args=sys.argv[1:], file=txt)
port = int(re.search(r'server=127\\.0\\.0\\.1:(\\d+)', txt).group(1))
s = socket.create_connection(('127.0.0.1', port), 10)
s.sendall(b'hello-desktop\\n')
log(ev='reply', data=s.recv(100).decode())
s.settimeout(None)
while True:
    try:
        b = s.recv(4096)
    except OSError:
        b = b''
    if not b:
        break
log(ev='closed', t=time.time())
""")
os.chmod(f'{W}/bin/remmina', 0o755)


def rlog():
    return [json.loads(x) for x in open(RLOG)] if os.path.exists(RLOG) else []


def rcount(ev):
    return sum(1 for e in rlog() if e.get('ev') == ev)


def disp():
    return js(f'return await window.go.main.App.Display({json.dumps(luid)});') or {}


ok('lab-u has no remote display yet; the card offers to set one up',
   wait('/No remote display/.test((document.querySelector(".sv-disp") || {}).textContent)', 10), diag())
ok('... and no Display button on its page', js('return !document.querySelector("[data-dphead]");'))
press('Set up', 'document.querySelector(".sv-disp")')
ok('Set up opens the form', wait('/Set up remote display/.test((document.querySelector(".dialog h2") || {}).textContent)', 5), dlg_title())
ok('... RDP is chosen, and its usual port is shown', js('return document.querySelector(".dp-dlg .seg .on").textContent === "RDP" && document.querySelectorAll(".dp-dlg input")[0].placeholder === "3389";'))
js('const i = document.querySelectorAll(".dp-dlg input"); i[2].value = "-oProxyCommand=x"; return true;')
press('Save', 'document.querySelector(".dialog")')
ok('a user name that could pass as an option is refused at its field', wait('document.querySelector(\'.dp-dlg .field[data-f="duser"].bad\')', 5), diag())
fill('.dp-dlg input', str(DPORT))
js('const i = document.querySelectorAll(".dp-dlg input"); i[2].value = "ana"; return true;')
press('Save', 'document.querySelector(".dialog")')
ok('the display is saved: RDP to the server\'s own port, through a port on this computer',
   wait(f'/RDP · ana/.test((document.querySelector(".sv-disp") || {{}}).textContent) && /localhost:{DPORT}/.test(document.querySelector(".sv-disp").textContent)', 10),
   js('return (document.querySelector(".sv-disp") || {}).textContent;'))
d0 = disp()
ok('... with a free port on this computer kept for it (13389 or next)', d0.get('set') and d0.get('local', 0) >= 13389 and not d0.get('on'), d0)
ok('the server\'s page now has a Display button', wait('document.querySelector("[data-dphead]")', 10))
shot('m8-display-set')
js('document.querySelector(".sv-disp [data-dpopen]").click(); return true;')
for _ in range(80):
    if rcount('reply'):
        break
    time.sleep(0.25)
ev = rlog()
start = next((e for e in ev if e['ev'] == 'start'), {})
ftxt = start.get('file', '')
ok('Open starts Remmina with a connection file to 127.0.0.1 only', f'server=127.0.0.1:{d0.get("local")}\n' in ftxt and 'protocol=RDP\n' in ftxt
   and 'username=ana\n' in ftxt, ftxt)
ok('... which has no password, and tells Remmina not to keep one', 'password=\n' in ftxt and 'disablepasswordstoring=1\n' in ftxt
   and not re.search(r'password=.+', ftxt), ftxt)
ok('... and the viewer reaches the desktop on the server, through the SSH connection',
   any(e['ev'] == 'reply' and e['data'] == 'desktop-ok\n' for e in rlog()), rlog())
ok('the card shows it open in Remmina, with its link', wait('/Open in Remmina since .* 1 link/.test((document.querySelector(".sv-disp") || {}).textContent)', 10),
   js('return (document.querySelector(".sv-disp") || {}).textContent;'))
cfile = (start.get('args') or ['', ''])[1]
ok('the connection file is in the app\'s private folder, readable only by you', cfile.startswith(f'{W}/data/') and os.path.exists(cfile)
   and (os.stat(cfile).st_mode & 0o077) == 0 and (os.stat(os.path.dirname(cfile)).st_mode & 0o077) == 0, cfile)
def _reach(ip, port):
    try:
        socket.create_connection((ip, port), 1).close()
        return True
    except OSError:
        return False


_u = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
try:
    _u.connect(('10.255.255.255', 1))  # no packet is sent: it only picks this machine's outward address
    my_ip = _u.getsockname()[0]
except OSError:
    my_ip = ''
_u.close()
ok('the tunnel listens only on 127.0.0.1', _reach('127.0.0.1', d0['local']) and (not my_ip or my_ip.startswith('127.') or not _reach(my_ip, d0['local'])), my_ip)
shot('m8-display-open')
js('document.querySelector(".sv-disp [data-dpclose]").click(); return true;')
for _ in range(40):
    if rcount('closed') >= 1:
        break
    time.sleep(0.25)
ok('Close closes the tunnel, and the desktop with it', rcount('closed') >= 1 and not disp().get('on'), rlog()[-2:])
ok('... and the card says closed', wait('/Closed/.test((document.querySelector(".sv-disp .st") || {}).textContent)', 10))

# a desktop that isn't on: the error says so, and no tunnel is left
dead = free_port()
r = js(f'return await window.go.main.App.SaveDisplay({json.dumps(luid)}, {{ kind: "rdp", host: "localhost", port: {dead}, user: "ana" }});')
n0 = rcount('start')
e = js(f'try {{ await window.go.main.App.OpenDisplay("", {json.dumps(luid)}); return ""; }} catch (e) {{ return String(e); }}')
ok('a desktop that isn\'t turned on: the message says what to do', 'Nothing answers on localhost:%d' % dead in (e or '') and 'Remote Desktop' in e, e)
ok('... no viewer was started, and no tunnel is left', rcount('start') == n0 and not disp().get('on')
   and not js(f'return (await window.go.main.App.Forwards({json.dumps(luid)})).some(f => f.local === {d0["local"]} && f.on);'))
r = js(f'return await window.go.main.App.SaveDisplay({json.dumps(luid)}, {{ kind: "rdp", host: "localhost", port: {DPORT}, user: "ana" }});')
ok('changing the display keeps its port on this computer (the viewer remembers the certificate by it)',
   r and r.get('display', {}).get('local') == d0.get('local'), r)

# the viewer goes away: the tunnel closes by itself
js(f'await window.go.main.App.OpenDisplay("", {json.dumps(luid)}); return true;')
for _ in range(60):
    if rcount('reply') >= 2:
        break
    time.sleep(0.25)
ok('Display opens again', disp().get('on') and rcount('reply') >= 2, disp())
killed = []
for p in os.listdir('/proc'):
    try:
        if p.isdigit() and f'{W}/bin/remmina'.encode() in open(f'/proc/{p}/cmdline', 'rb').read():
            os.kill(int(p), 15)
            killed.append(p)
    except OSError:
        pass
t0 = time.time()
while time.time() - t0 < 15 and disp().get('on'):
    time.sleep(0.5)
ok('when the viewer disconnects, the tunnel closes by itself (after 2 s in this test build)', not disp().get('on'),
   (f'{time.time() - t0:.1f} s', killed, desk_ev, disp()))
dlogs = js('return JSON.stringify(await window.go.main.App.Logs({ query: "remote display" }));') or ''
ok('the log has the display opened and closed, with why', 'Remote display opened in Remmina' in dlogs and 'the viewer disconnected' in dlogs, dlogs[:400])

js('RC.sessions.activate([...RC.sessions.tabs()].find(t => t.srv && t.srv.name === "lab-u" && t.state === "open").id); return true;')
js('document.querySelector(\'.rail a[data-page="sessions"]\').click(); return true;')
ok('the session bar of lab-u\'s tab has a Display button', wait('document.querySelector("#sessbar [data-dpbar]")', 10), diag())
js('document.querySelector(\'.rail a[data-page="servers"]\').click(); return true;')

# ================================================================ 3f. milestone 9: office or VPN, a name's IP kept in the app
# db.office.test only resolves through a hosts-file line: the app keeps its IP instead. The server
# asks at each connect: Office goes straight there; Away goes through its VPN (a stand-in profile:
# this container has no NetworkManager, so Away stops at the VPN step, which proves the route).
vid = js('return await window.go.main.App.SmokeVPN("office-vpn");')
ok('a stand-in VPN profile for the test', bool(vid), vid)
js('document.querySelector(\'.rail a[data-page="servers"]\').click(); return true;')
wait('document.querySelector("#pg-servers .side-foot .btn")', 10)
press('Add server')
wait('(document.querySelector(".as-h h1") || {}).textContent === "Where is the server?"', 10)
fill('.as-body input[name=host]', 'db.office.test')
fill('.as-body input[name=port]', str(PORT))
fill('.as-body input[name=name]', 'lab-o')
fill('.as-body input[name=ip]', '127.0.0')
press('Next: Route')
ok('m9: a wrong IP is refused at its field', wait('document.querySelector(\'.field[data-f="ip"].bad\')', 10), field_error('ip'))
fill('.as-body input[name=ip]', '127.0.0.1')
shot('m9-address-ip')
press('Next: Route')
ok('m9: step 2 offers No VPN, Always VPN and Office or VPN',
   wait('["No VPN", "Always VPN", "Office or VPN"].every(t => [...document.querySelectorAll(".as-body button")].some(b => b.textContent.trim() === t))', 10))
press('Office or VPN')
ok('m9: ... Office or VPN shows the VPN fields and says what it does',
   wait('document.querySelector(".as-body input[name=vpnUser]") && document.querySelector(".as-body input[name=vpnIp]") && /Office goes straight there/.test(document.querySelector(".as-body").textContent)', 10))
fill('.as-body input[name=vpnUser]', 'ann')
fill('.as-body input[name=vpnIp]', 'nope')
press('Next: Login')
ok('m9: a wrong VPN IP is refused at its field', wait('document.querySelector(\'.field[data-f="vpnIp"].bad\')', 10), field_error('vpnIp'))
fill('.as-body input[name=vpnIp]', '')
ok('m9: the route card says it asks, and that no hosts file is needed',
   js('const t = document.querySelector(".as-route").textContent; return /Office \\(direct\\) or Away \\(VPN\\)/.test(t) && /db.office.test is 127.0.0.1: no hosts file needed/.test(t);'),
   js('return document.querySelector(".as-route").textContent;'))
shot('m9-route-ask')
press('Next: Login')
wait('document.querySelector(".as-body input[name=user]")', 5)
fill('.as-body input[name=user]', 'ubuntu')
press('SSH key')
if wait('document.querySelector(".as-body input[name=keyPath]") || [...document.querySelectorAll(".as-body button")].some(b => b.textContent.trim() === "Key file")', 5) \
        and not js('return !!document.querySelector(".as-body input[name=keyPath]");'):
    press('Key file')  # the vault has keys by now: it offers them first
wait('document.querySelector(".as-body input[name=keyPath]")', 5)
fill('.as-body input[name=keyPath]', f'{W}/client')
press('Next: Test')
wait('(document.querySelector(".as-h h1") || {}).textContent === "Test, then save"', 10)
press('Test now')
ok('m9: the test asks office or away', wait('/office or away\\?/.test((document.querySelector(".dialog h2") || {}).textContent || "")', 15), dlg_title())
ok('m9: ... Office is the default, and each choice says what it does in a few words',
   js('const bs = [...document.querySelectorAll(".dialog-f .btn")]; const p = document.querySelector(".dialog-f .btn.primary");'
      ' return !!p && p.textContent.trim() === "Office" && document.activeElement === p && bs.length === 3 && bs.every(b => { const t = b.title || b.dataset.tip || ""; return t && t.split(/\\s+/).length <= 4; });'),
   js('return [...document.querySelectorAll(".dialog-f .btn")].map(b => b.textContent.trim() + "=" + (b.title || b.dataset.tip || "") + (b.classList.contains("primary") ? "*" : "")).join(", ");'))
shot('m9-ask')
press('Office', 'document.querySelector(".dialog")')
# a new name, so a new host key: trusted once (saved under the name, not the IP)
ok('m9: the host key is asked for under the name', wait('/New host key/.test((document.querySelector(".dialog h2") || {}).textContent || "") && /db.office.test/.test(document.querySelector(".dialog").textContent)', 20), dlg_title())
press('Trust and save', 'document.querySelector(".dialog")')
ok('m9: Office goes straight there, to the IP kept with the server, and the test passes',
   wait('[...document.querySelectorAll(".as-body .step")].some(r => r.dataset.s === "ok" && r.textContent.startsWith("Files"))', 30)
   and js('const t = document.querySelector(".as-body .card-b").textContent; return /Office: straight there, no VPN/.test(t) && /db.office.test is 127.0.0.1 \\(saved with this server\\)/.test(t);'),
   js('return document.querySelector(".as-body .card-b").textContent;'))
shot('m9-test-office')
press('Save')
ok('m9: lab-o is saved: asks each time, with its IP', wait('RC.servers.list.some(s => s.name === "lab-o" && s.routeKind === "ask" && s.ip === "127.0.0.1")', 10),
   js('return JSON.stringify(RC.servers.list.find(s => s.name === "lab-o"));'))
ok('m9: its page says it asks', wait('/Asks each time: office \\(direct\\) or away \\(office-vpn\\)/.test((document.getElementById("pg-servers") || {}).textContent || "")', 10))
shot('m9-server-page')

# right after saving, a tab uses the test's open connection (Office): nothing to ask
js('RC.sessions.open(RC.servers.byName("lab-o")); return true;')
ok('m9: a tab right after saving uses the test\'s connection, without asking',
   wait('[...document.querySelectorAll(".ctab")].some(t => t.dataset.state === "open" && t.textContent.includes("lab-o"))', 20)
   and not js('return !!document.querySelector(".dialog");'), diag())
js('RC.sessions.closeActive(); return true;')
time.sleep(0.5)


def drop_idle(name):
    """Closes a server's unused connection now, instead of after Keep open's minutes."""
    for _ in range(20):
        if js(f'return await window.go.main.App.SmokeDropIdle({json.dumps(name)});'):
            break
        time.sleep(0.25)
    time.sleep(0.5)


drop_idle('lab-o')
# a tab: Away goes to the VPN step (and fails here, with no NetworkManager)
js('RC.sessions.open(RC.servers.byName("lab-o")); return true;')
ok('m9: a tab asks office or away', wait('/office or away\\?/.test((document.querySelector(".dialog h2") || {}).textContent || "")', 15), diag())
ok('m9: ... saying the last choice', js('return /Last time: office/.test(document.querySelector(".dialog").textContent);'))
press('Away', 'document.querySelector(".dialog")')
ok('m9: Away goes through the VPN: the tab stops at the VPN step',
   wait('[...document.querySelectorAll(".ctab")].some(t => t.dataset.state === "failed" && t.textContent.includes("lab-o"))', 30)
   and js('return [...document.querySelectorAll(".tpane:not([hidden]) .step")].some(r => r.dataset.s === "fail" && r.textContent.startsWith("VPN"));'),
   js('return [...document.querySelectorAll(".tpane:not([hidden]) .step")].map(r => r.dataset.s + ":" + r.textContent).join(" | ");'))
js('RC.sessions.closeActive(); return true;')
# again: Away is now the default; Office opens it
js('RC.sessions.open(RC.servers.byName("lab-o")); return true;')
ok('m9: the next tab asks again, with Away first this time',
   wait('/office or away\\?/.test((document.querySelector(".dialog h2") || {}).textContent || "")', 15)
   and js('const p = document.querySelector(".dialog-f .btn.primary"); return !!p && p.textContent.trim() === "Away" && /Last time: away/.test(document.querySelector(".dialog").textContent);'),
   js('return document.querySelector(".dialog") && document.querySelector(".dialog").textContent;'))
press('Office', 'document.querySelector(".dialog")')
ok('m9: Office opens the session', wait('[...document.querySelectorAll(".ctab")].some(t => t.dataset.state === "open" && t.textContent.includes("lab-o"))', 20), diag())
# a second tab shares the open connection: no question
js('RC.sessions.open(RC.servers.byName("lab-o")); return true;')
ok('m9: a second tab uses the open connection, without asking',
   wait('[...document.querySelectorAll(".ctab")].filter(t => t.dataset.state === "open" && t.textContent.includes("lab-o")).length === 2', 20)
   and not js('return !!document.querySelector(".dialog");'), diag())
js('RC.sessions.closeActive(); return true;')
time.sleep(0.5)
js('RC.sessions.closeActive(); return true;')
time.sleep(1.0)
drop_idle('lab-o')
# Cancel: nothing opens, and the tab says why
js('RC.sessions.open(RC.servers.byName("lab-o")); return true;')
wait('/office or away\\?/.test((document.querySelector(".dialog h2") || {}).textContent || "")', 15)
press('Cancel', 'document.querySelector(".dialog")')
ok('m9: Cancel stops the tab, saying office or away wasn\'t chosen',
   wait('[...document.querySelectorAll(".ctab")].some(t => t.dataset.state === "failed" && t.textContent.includes("lab-o"))', 15)
   and js('return /office or away wasn.t chosen/.test(document.querySelector(".tpane:not([hidden])").textContent);'),
   js('return document.querySelector(".tpane:not([hidden])").textContent.slice(0, 300);'))
js('RC.sessions.closeActive(); return true;')
js('document.querySelector(\'.rail a[data-page="servers"]\').click(); return true;')

# back to lab-1's tab for the lock tests
if first_tab:
    js(f'RC.sessions.activate({json.dumps(first_tab)}); return true;')

js('document.querySelector(\'.rail a[data-page="sessions"]\').click(); return true;')
section_done.set()

# ================================================================ 4. locks
# a remote display is open when the app locks: its window is outside the lock, so it closes
js(f'await window.go.main.App.OpenDisplay("", {json.dumps(luid)}); return true;')
nclosed = rcount('closed')
for _ in range(60):
    if disp().get('links'):
        break
    time.sleep(0.25)
ok('a remote display is open before the lock', disp().get('links') == 1, disp())
term_focus()
x('key', 'ctrl+shift+l')
ok('Ctrl+Shift+L locks', at_gate('Enter your PIN', 10))
for _ in range(40):
    if rcount('closed') > nclosed:
        break
    time.sleep(0.25)
ok('... and the lock closes the remote display at once', rcount('closed') > nclosed, rlog()[-1:])
ok('nothing of the app is shown while locked', js('return document.getElementById("app").hidden && !RC.state.unlocked;'))
shot('locked')
time.sleep(0.4)
type_keys(WRONG_PIN)
ok('a wrong PIN is refused', wait('/wrong/i.test(document.querySelector("#gateCard .err-msg").textContent)', 10),
   js('return document.querySelector("#gateCard .err-msg").textContent;'))
shot('wrong-pin')
time.sleep(0.4)
type_keys(PIN)
ok('the right PIN unlocks', unlocked())
ok('... and the display stays closed after it', not disp().get('on'), disp())
term_focus()
type_keys('echo still-here-after-the-lock\n')
ok('sessions go on behind the lock', wait('(document.querySelector(".tpane:not([hidden]) .xterm-rows") || {}).textContent.includes("still-here-after-the-lock")', 10))

subprocess.run(['dbus-send', '--session', '--type=signal', '/org/gnome/ScreenSaver', 'org.gnome.ScreenSaver.ActiveChanged', 'boolean:true'], env=genv)
ok('the screen-lock signal locks the app', at_gate('Enter your PIN', 10))
time.sleep(0.4)
type_keys(PIN)
ok('the PIN unlocks after the screen lock', unlocked())

js('RC.settings.setPrefs({ lockMinutes: 5 }); return true;')
ok('the idle time is saved', wait('RC.state.prefs.lockMinutes === 5', 5))
time.sleep(1.5)
t0 = time.time()
ok('the app locks itself after 5 idle "minutes" (2 s each in this test build)', at_gate('Enter your PIN', 30), f'{time.time() - t0:.0f} s')
time.sleep(0.4)
type_keys(PIN)
ok('the PIN unlocks after the idle lock', unlocked())
js('RC.settings.setPrefs({ lockMinutes: 30 }); return true;')
wait('RC.state.prefs.lockMinutes === 30', 5)
time.sleep(1)

# ================================================================ 5. forgot password: link, code, used link, restart
js('RC.shell.signOut(); return true;')
wait('(document.querySelector(".dialog h2") || {}).textContent === "Sign out?"', 5)
press('Sign out', 'document.querySelector(".dialog")')
ok('signing out closes the sessions and asks for the password', at_gate('Sign in', 15) and js('return document.querySelectorAll(".ctab").length;') == 0)
shot('signin')


def forgot_to_mail(n, use_code=False):
    """From the sign-in page: forgot -> email -> answers or code -> the email arrives. Returns (link, code)."""
    press('Forgot password?')
    at_gate('Forgot your password?')
    fill('#gateCard input[name=email]', EMAIL)
    press('Continue')
    at_gate("Prove it's you")
    if use_code:
        press('Use my printed code')
        fill('#gateCard input[name=code]', CODE.replace('-', ' ').lower())
    else:
        fill('#gateCard input[name=a1]', A1.lower())
        fill('#gateCard input[name=a2]', '  ' + A2.upper())
    press('Email me a reset link')
    sent = at_gate('Check your email', 60)
    p = wait_mail(n, 30)
    if not p:
        return sent, '', ''
    m, body = read_mail(p)
    link, code = reset_parts(body)
    ok(f'reset email {n - 1}: subject and recipient', m['Subject'] == 'Your SRT Studio reset link' and EMAIL in m['To'])
    return sent, link, code


def new_pins(pin, again=None):
    """Types the new PIN twice on the reset page, like a person."""
    js('document.querySelector(\'#gateCard input[name="pin"]\').focus(); return true;')
    time.sleep(0.2)
    type_keys(pin)  # a full first PIN moves on to the second
    time.sleep(0.2)
    type_keys(again or pin)


def sign_in(pw):
    at_gate('Sign in')
    fill('#gateCard input[name=email]', EMAIL)
    fill('#gateCard input[name=password]', pw)
    press('Sign in')
    at_gate('Enter your PIN', 15)
    time.sleep(0.4)
    type_keys(PIN)
    return unlocked()


sent, link1, code1 = forgot_to_mail(2)
ok('answers (any case and spacing) send a reset link', sent and link1 and len(code1) == 6, link1[:30])
shot('forgot-sent')
t0 = time.time()
r = subprocess.run([GUI, link1], env=genv, stdout=wlog, stderr=subprocess.STDOUT, timeout=30)
ok('a second start hands the link to the open window and ends', r.returncode == 0 and time.time() - t0 < 10, f'{time.time() - t0:.1f} s')
ok('the link opens the private reset page', at_gate('Choose a new password and PIN', 15))
fill('#gateCard input[name=password]', PW2)
fill('#gateCard input[name=again]', PW2)
new_pins(PIN)
shot('reset')
press('Set the new password and PIN')
ok('the reset refuses one of the last 3 PINs', wait('document.querySelector(\'.field[data-f="pin"].bad\')', 10))
new_pins(PIN2, PIN3)
press('Set the new password and PIN')
ok('the reset refuses two PINs that differ', wait('document.querySelector(\'.field[data-f="pin2"].bad\')', 10))
new_pins(PIN2)
press('Set the new password and PIN')
ok('the new password and PIN are set', at_gate('Password and PIN changed', 15))
shot('reset-done')
OLD_PIN, PIN = PIN, PIN2
press('Sign in')
at_gate('Sign in')
fill('#gateCard input[name=email]', EMAIL)
fill('#gateCard input[name=password]', PW2)
press('Sign in')
at_gate('Enter your PIN', 15)
time.sleep(0.4)
type_keys(OLD_PIN)
ok('the forgotten PIN no longer opens it', wait('/wrong/i.test(document.querySelector("#gateCard .err-msg").textContent)', 10))
time.sleep(0.4)
type_keys(PIN)
ok('the new password signs in, then the new PIN', unlocked())
ok('a reset keeps the saved servers', wait('RC.servers.list.some(s => s.name === "lab-1")', 10))

js('RC.shell.signOut(); return true;')
wait('document.querySelector(".dialog")', 5)
press('Sign out', 'document.querySelector(".dialog")')
at_gate('Sign in', 15)
r = subprocess.run(['xdg-open', link1], env=genv, stdout=wlog, stderr=subprocess.STDOUT, timeout=30)
ok('a used link, opened through the desktop entry, is refused', at_gate("This link doesn't work any more", 20), f'xdg-open {r.returncode}')
shot('reset-expired')
press('Sign in')
at_gate('Sign in', 10)

sent, link2, code2 = forgot_to_mail(3, use_code=True)
ok('the printed recovery code sends a reset link', sent and len(code2) == 6)
time.sleep(0.4)
type_keys('000000' if code2 != '000000' else '111111')
ok('a wrong email code is refused', wait('document.querySelector(\'.field[data-f="code6"].bad\')', 10))
time.sleep(0.3)
type_keys(code2)
ok('the 6-digit code from the email opens the reset page', at_gate('Choose a new password and PIN', 15))
fill('#gateCard input[name=password]', PW3)
fill('#gateCard input[name=again]', PW3)
new_pins(PIN3)
press('Set the new password and PIN')
ok('the password and PIN are reset with the code', at_gate('Password and PIN changed', 15))
PIN = PIN3
press('Sign in')
ok('the newest password signs in', sign_in(PW3))

js('RC.shell.signOut(); return true;')
wait('document.querySelector(".dialog")', 5)
press('Sign out', 'document.querySelector(".dialog")')
at_gate('Sign in', 15)
sent, link3, code3 = forgot_to_mail(4)
quit_window()
start_window(link3)
ok('after a restart the link asks for the answers again', at_gate("Confirm it's you", 20))
shot('reset-verify')
fill('#gateCard input[name=a1]', A1)
fill('#gateCard input[name=a2]', A2)
press('Continue')
ok('then the reset page', at_gate('Choose a new password and PIN', 15))
fill('#gateCard input[name=password]', PW4)
fill('#gateCard input[name=again]', PW4)
new_pins(PIN4)
press('Set the new password and PIN')
at_gate('Password and PIN changed', 15)
PIN = PIN4
press('Sign in')
ok('the password reset after a restart signs in', sign_in(PW4))
ok('the note survives the restarts and the resets, as it was restored', js(f'return (await window.go.main.App.Note({json.dumps(luid)})).html;') == restored,
   js(f'return (await window.go.main.App.Note({json.dumps(luid)})).html;'))
quit_window()

# ================================================================ 6. start time, sizes, larger text
dt = start_window(size=(1280, 720))
at_gate('Enter your PIN')
shot('pin-1280x720')
time.sleep(0.4)
type_keys(PIN)
unlocked()
x('key', 'ctrl+p')
wait('document.querySelector(".qc")', 5)
type_keys('lab')
x('key', 'Return')
wait('(document.querySelector(".ctab.on") || {dataset: {}}).dataset.state === "open"', 20)
wait('document.querySelectorAll("#dockBody .tcard").length === 5', 15)
shot('sessions-1280x720')
x('windowsize', wid, '2560', '1440')
time.sleep(1.5)
shot('sessions-2560x1440')
js('document.querySelector(\'.rail a[data-page="settings"]\').click(); return true;')
wait('document.querySelector("#pg-settings .set-main h1")', 10)
shot('settings-2560x1440')
quit_window()
start_window(extra_env={'GDK_DPI_SCALE': '1.5'}, size=(1280, 720))
at_gate('Enter your PIN')
shot('pin-larger-text')
time.sleep(0.4)
type_keys(PIN)
unlocked()
js('document.querySelector(\'.rail a[data-page="settings"]\').click(); return true;')
wait('document.querySelector("#pg-settings .set-main h1")', 10)
shot('settings-larger-text')
quit_window()

wlog.flush()
times = [int(t) for t in re.findall(r'timing: window ready (\d+) ms after start', open(f'{OUT}/window.log').read())]
ok('the window is ready within 2 s of starting', times and max(times) < 2000, f'{times} ms')

# ================================================================ what the app logged and recorded
home = os.environ['HOME']
ok("the web view's files are kept apart from the data folder",
   os.path.isdir(f'{home}/.local/share/srt-studio-window') and not os.path.exists(f'{home}/.local/share/srt-studio'))
ok('the data folder is private (0700)', oct(os.stat(f'{W}/data').st_mode & 0o777) == '0o700')
c = cli('logs', '-n', '200')
step(c, 'PIN: ', PIN)
c.expect(pexpect.EOF)
out = c.before
open(f'{OUT}/logs.txt', 'w').write(out)
ok('log: sessions through the core', 'Logged in to 127.0.0.1' in out)
ok('log: the lock reasons', all(s in out for s in ['Locked with the lock button', 'Locked: the screen was locked', 'Locked after 5 minutes idle']))
ok('log: a wrong PIN', 'Wrong PIN' in out)
ok('log: reset links emailed and used', 'Reset link emailed' in out and 'Password and PIN reset by email' in out)
secrets = [s for s in [link1, link2, link3, code1, code2, code3, MAILPW, PW, PW2, PW3, PW4, CODE] if s]
secrets += [link1.rsplit('/', 1)[-1]] if link1 else []
ok('log: no link, code or password is written', not any(s in out for s in secrets))
ok('log: no script errors from the window', 'Window:' not in out, '' if 'Window:' not in out else
   [line for line in out.splitlines() if 'Window:' in line][0][:200])
c = cli('usage')
step(c, 'PIN: ', PIN)
c.expect(pexpect.EOF)
open(f'{OUT}/usage.txt', 'w').write(c.before)
ok('usage: the sessions were recorded', c.before.count('lab-1') >= 1)
wtxt = open(f'{OUT}/window.log').read()
ok('the window printed no script errors', 'window:' not in wtxt, '' if 'window:' not in wtxt else
   [line for line in wtxt.splitlines() if 'window:' in line][0][:200])

for p in (sshd, smtp, xvfb):
    p.terminate()
print(f"\n{sum(r for _, r in results)}/{len(results)} passed")
sys.exit(0 if all(r for _, r in results) else 1)
