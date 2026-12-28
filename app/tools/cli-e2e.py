#!/usr/bin/python3
"""End-to-end test of srt in a real terminal: /usr/bin/python3 tools/cli-e2e.py

Runs against a private sshd (this user, a spare port, its own host key and authorized key; ~/.ssh is
not touched). The data folder, known_hosts and keyring service are test-only, and the keyring items
are deleted at the end. Needs python3-pexpect and gir1.2-secret-1 (both in Ubuntu). Takes 2 minutes:
one check waits for the keep-alive to notice a silent drop.

SRT_E2E_WINE=path/to/srt.exe runs the Windows build under Wine instead, with its own Wine
prefix (Credential Manager items stay in it; it is deleted at the end). A check on the real Windows
is still needed: Wine is close to Windows, not the same."""
import os, re, secrets, shutil, signal, socket, sqlite3, subprocess, sys, tempfile, time
import pexpect

HERE = os.path.dirname(os.path.abspath(__file__))
T = tempfile.mkdtemp(prefix='srt-e2e-')
BIN = os.path.join(os.path.dirname(HERE), 'build', 'bin', 'srt')
WINE_EXE = os.environ.get('SRT_E2E_WINE', '')
WINESERVER = shutil.which('wineserver') or '/usr/lib/x86_64-linux-gnu/wine/wineserver'
SVC = 'srt-studio-e2e-' + secrets.token_hex(3)
PW, PIN = 'correct horse battery', '246810'
os.chmod(T, 0o700)
log = open(os.path.join(T, 'transcript.txt'), 'w')
print(f'test folder: {T} (transcript.txt has the whole terminal session)')
results = []

def ok(name, cond, extra=''):
    results.append((name, bool(cond)))
    print(('PASS ' if cond else 'FAIL ') + name + (('  ' + extra) if extra else ''), flush=True)

# ---- a private sshd ----
def sh(*a):
    subprocess.run(a, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
sh('ssh-keygen', '-q', '-t', 'ed25519', '-N', '', '-f', f'{T}/hostkey')
sh('ssh-keygen', '-q', '-t', 'ed25519', '-N', '', '-C', 'rc-e2e', '-f', f'{T}/client')
shutil.copy(f'{T}/client.pub', f'{T}/authorized_keys')
s = socket.socket(); s.bind(('127.0.0.1', 0)); PORT = s.getsockname()[1]; s.close()
open(f'{T}/sshd_config', 'w').write(f"""Port {PORT}
ListenAddress 127.0.0.1
HostKey {T}/hostkey
PidFile {T}/sshd.pid
AuthorizedKeysFile {T}/authorized_keys
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
UsePAM no
StrictModes no
Subsystem sftp internal-sftp
LogLevel VERBOSE
""")
sshd = subprocess.Popen(['/usr/sbin/sshd', '-D', '-e', '-f', f'{T}/sshd_config'],
                        stdout=open(f'{T}/sshd.log', 'w'), stderr=subprocess.STDOUT)
for _ in range(50):
    try:
        socket.create_connection(('127.0.0.1', PORT), 0.2).close(); break
    except OSError:
        time.sleep(0.1)
else:
    print(open(f'{T}/sshd.log').read()); sys.exit('sshd did not start')

def wp(p):
    """a path as the program sees it: under Wine, the Z: drive is /"""
    return 'Z:' + p.replace('/', '\\') if WINE_EXE else p
env = dict(os.environ, SRT_DATA=wp(f'{T}/data'), SRT_KEYRING_SERVICE=SVC,
           SRT_KNOWN_HOSTS=wp(f'{T}/known_hosts'), TERM='xterm-256color', NO_COLOR='1')
if WINE_EXE:
    env.update(WINEPREFIX=f'{T}/wine', WINEDEBUG='-all')
    print('running the Windows build under Wine:', WINE_EXE)

def run(*args, timeout=40):
    if WINE_EXE:
        c = pexpect.spawn('wine', [WINE_EXE] + list(args), env=env, encoding='utf-8', timeout=timeout + 30, dimensions=(30, 110))
        # Wine's console moves the cursor instead of writing a prompt's last space
        orig = c.expect
        strip = lambda p: p.rstrip(' ') if isinstance(p, str) else p
        c.expect = lambda pat, *a, **k: orig([strip(x) for x in pat] if isinstance(pat, list) else strip(pat), *a, **k)
    else:
        c = pexpect.spawn(BIN, list(args), env=env, encoding='utf-8', timeout=timeout, dimensions=(30, 110))
    c.logfile_read = log
    log.write(f'\n\n===== srt {" ".join(args)} =====\n')
    return c

def line(c, text):
    """types a line and Enter (a carriage return on the Windows console)"""
    c.send(text + ('\r' if WINE_EXE else '\n'))

def step(c, pat, send=None):
    c.expect(pat)
    if send is not None:
        line(c, send)

def finish(c):
    c.expect(pexpect.EOF)
    c.close()
    return c.exitstatus

try:
    # ---- A: first start = sign-up ----
    c = run()
    step(c, 'Username: ', 'you')
    step(c, r'Email \(your sign-in ID\): ', 'you@example.com')
    step(c, 'Password: ', 'Password2024!')                       # common: refused
    step(c, 'too common')
    step(c, 'Password: ', PW)
    step(c, 'Password again: ', PW)
    step(c, r'First question \(1-8\):', '1')
    step(c, 'Answer: ', 'Biscuit')
    step(c, r'Second question \(1-8\):', '1')                     # same question: refused
    step(c, 'Pick a different question')
    step(c, r'Second question \(1-8\):', '8')
    step(c, 'Answer: ', 'Porto')
    c.expect(r'([0-9A-Z]{4}-[0-9A-Z]{4}-[0-9A-Z]{4})\S*\s+(?:\x1b\[[0-9;]*m)?([0-9A-Z]{4}-[0-9A-Z]{4}-[0-9A-Z]{4})')
    code = c.match.group(1) + '-' + c.match.group(2)
    ok('sign-up shows a 24-character recovery code', len(code.replace('-', '')) == 24, code[:4] + '-…')
    step(c, 'Type its last 4 characters: ', 'ZZZZ')
    step(c, "That isn't how the code ends")
    step(c, 'Type its last 4 characters: ', code[-4:].lower())
    step(c, 'New PIN: ', '123456')                                # simple: refused
    step(c, 'Too easy to guess')
    step(c, 'New PIN: ', PIN)
    step(c, 'New PIN again: ', PIN)
    step(c, 'Your account is ready')
    ok('sign-up finishes and opens', finish(c) == 0)

    # ---- B: add a server, with the test before saving ----
    c = run('add')
    step(c, 'PIN: ', PIN)
    step(c, 'IP address or hostname:', '127.0.0.1')
    step(c, 'Port', str(PORT))
    step(c, 'Name', 'lab-1')
    step(c, 'Group', 'lab')
    step(c, 'Choose:', '')
    step(c, 'User:', os.environ['USER'])
    step(c, 'Log in with:', '2')
    step(c, 'Key file:', f'{T}/client')
    step(c, 'Key passphrase', '')
    step(c, r'Test it now', 'y')
    step(c, 'is new to this computer')
    step(c, r'Trust it and save it to known_hosts\?', 'y')
    i = c.expect(['Every check passed', 'Save it?'])
    ok('add: every check passes (no VPN, address, host key, login)', i == 0)
    step(c, r'Save it\?', '')
    step(c, 'Saved "lab-1"')
    ok('add: saved', finish(c) == 0)
    kh = open(f'{T}/known_hosts').read()
    ok('host key saved hashed to known_hosts', kh.startswith('|1|') and '127.0.0.1' not in kh)

    # ---- C: list ----
    c = run('ls')
    step(c, 'PIN: ', PIN)
    c.expect(pexpect.EOF); out = c.before
    ok('ls shows the server', f'127.0.0.1:{PORT}' in out and 'lab-1' in out and 'direct' in out)

    # ---- D: open it: a real shell over SSH ----
    c = run('lab-1')
    step(c, 'PIN: ', PIN)
    step(c, r'VPN\s+no VPN: same network')
    step(c, f'127.0.0.1:{PORT} answers')
    step(c, 'logged in as')
    time.sleep(1.0)
    line(c, 'echo rc-$((6*7))-ok cols=$(tput cols)')
    c.expect(r'rc-42-ok cols=(\d+)')
    if WINE_EXE:  # Wine's console takes the terminal's size late and doesn't follow it: checked on Windows
        print('SKIP the remote terminal has our width (Wine)  cols=' + c.match.group(1))
    else:
        ok('shell runs commands; the remote terminal has our width', c.match.group(1) == '110', 'cols=' + c.match.group(1))
    c.setwinsize(40, 132)
    time.sleep(0.5)
    line(c, 'echo cols=$(tput cols)')
    c.expect(r'cols=(\d+)')
    if WINE_EXE:
        print('SKIP resizing the window resizes the remote terminal (Wine)  cols=' + c.match.group(1))
    else:
        ok('resizing the window resizes the remote terminal', c.match.group(1) == '132', 'cols=' + c.match.group(1))
    line(c, 'exit')
    step(c, 'Closed lab-1')
    ok('session closes cleanly', finish(c) == 0)

    # ---- D2 (M9): a name only a hosts-file line knows, with its IP kept in the app ----
    c = run('add')
    step(c, 'PIN: ', PIN)
    step(c, 'IP address or hostname:', 'db.office.test')
    step(c, 'Port', str(PORT))
    step(c, 'IP for this name', '10.0.0')                     # not an IP: asked again
    step(c, 'Enter an IP address')
    step(c, 'IP for this name', '127.0.0.1')
    step(c, 'Name', 'lab-n')
    step(c, 'Group', '')
    step(c, 'Choose:', '')
    step(c, 'User:', os.environ['USER'])
    step(c, 'Log in with:', '2')
    step(c, 'Key file:', f'{T}/client')
    step(c, 'Key passphrase', '')
    step(c, r'Test it now', 'y')
    step(c, r'db\.office\.test is 127\.0\.0\.1 \(saved with this server\)')
    step(c, r'host key of \S*db\.office\.test\S* is new')
    step(c, r'Trust it and save it to known_hosts\?', 'y')
    i = c.expect(['Every check passed', 'Save it?'])
    ok('m9 add: a name with its IP kept here passes every check', i == 0)
    step(c, r'Save it\?', '')
    step(c, 'Saved "lab-n"')
    ok('m9 add: saved', finish(c) == 0)
    c = run('-office', 'lab-n')
    step(c, 'PIN: ', PIN)
    step(c, r'db\.office\.test is 127\.0\.0\.1')
    step(c, 'logged in as')
    time.sleep(1.0)
    line(c, 'exit')
    step(c, 'Closed lab-n')
    ok('m9: srt -office NAME opens it (the flag is taken out of the name)', finish(c) == 0)

    # ---- E: wrong PINs, logs, usage, status ----
    c = run('logs')
    step(c, 'PIN: ', '975310')
    step(c, r'Wrong PIN\. 4 tries left')
    step(c, 'PIN: ', PIN)
    c.expect(pexpect.EOF); out = c.before
    ok('logs: connect steps, wrong PIN and session are logged', 'Logged in to 127.0.0.1' in out and 'Wrong PIN' in out
       and 'Session closed: open under a minute, in use 1 minute' in out)
    c = run('logs', '-server', 'LAB-1')
    step(c, 'PIN: ', PIN)
    c.expect(pexpect.EOF); out = c.before
    ok('logs -server: only that server\'s lines', 'Logged in to 127.0.0.1' in out and 'Wrong PIN' not in out
       and 'Unlocked with PIN' not in out)
    c = run('usage')
    step(c, 'PIN: ', PIN)
    c.expect(pexpect.EOF); out = c.before
    ok('usage: one session for lab-1, ended "closed"', 'lab-1' in out and 'closed' in out)
    c = run('status')
    step(c, 'PIN: ', PIN)
    c.expect(pexpect.EOF); out = c.before
    ok('status: account, sign-in and PIN dates', 'you@example.com' in out and 'a new one is due' in out)

    # ---- H: 5 wrong PINs, sign-in, PIN change, sign-out, new code, a dropped link ----
    c = run('ls')
    for left in [4, 3, 2, 1]:
        step(c, 'PIN: ', '975310')
        step(c, rf'Wrong PIN\. {left} tr')
    step(c, 'PIN: ', '975310')
    step(c, 'Too many wrong PINs. Sign in with your password')
    step(c, 'Email: ', 'someone@example.com')
    step(c, 'Password: ', PW)
    step(c, "That email and password don't match")
    step(c, 'Email: ', 'You@Example.com')
    step(c, 'Password: ', PW)
    step(c, 'PIN: ', PIN)
    c.expect(pexpect.EOF)
    ok('5 wrong PINs end the sign-in; email + password + PIN get back in', 'lab-1' in c.before)
    c = run('pin')
    step(c, 'PIN: ', PIN)
    step(c, 'less than a day ago')
    ok('PIN change on the day the PIN was set is refused (once a day; the last-3 rule is in the unit tests)', finish(c) != 0)
    PIN2 = PIN
    c = run('signout')
    step(c, 'Signed out')
    finish(c)
    c = run('ls')
    i = c.expect(['Email: ', 'PIN: '])
    ok('after sign-out the email and password are asked, not just the PIN', i == 0)
    line(c, 'you@example.com')
    step(c, 'Password: ', PW)
    step(c, 'PIN: ', PIN)
    c.expect(pexpect.EOF)
    ok('signed in again with email, password and PIN', 'lab-1' in c.before)
    c = run('code')
    step(c, 'PIN: ', PIN2)
    step(c, 'Password: ', PW)
    c.expect(r'([0-9A-Z]{4}-[0-9A-Z]{4}-[0-9A-Z]{4})\S*\s+(?:\x1b\[[0-9;]*m)?([0-9A-Z]{4}-[0-9A-Z]{4}-[0-9A-Z]{4})')
    code2 = c.match.group(1) + '-' + c.match.group(2)
    step(c, 'Type its last 4 characters: ', code2[-4:])
    step(c, 'New recovery code saved')
    ok('new recovery code made and confirmed', finish(c) == 0 and code2 != code)
    def descendants(pid):
        kids = {}
        for line in subprocess.run(['ps', '-e', '-o', 'pid=,ppid='], capture_output=True, text=True).stdout.splitlines():
            a, b = map(int, line.split())
            kids.setdefault(b, []).append(a)
        out, todo = [], [pid]
        while todo:
            for k in kids.get(todo.pop(), []):
                out.append(k); todo.append(k)
        return out
    # a silent drop (the VPN or Wi-Fi goes): the server side stops answering; only the keep-alive can tell
    c = run('lab-1')
    step(c, 'PIN: ', PIN2)
    step(c, 'logged in as')
    time.sleep(1.0)
    kids = descendants(sshd.pid)
    for k in kids:
        os.kill(k, signal.SIGSTOP)
    t0 = time.time()
    i = c.expect(['dropped', pexpect.EOF], timeout=100)
    took = time.time() - t0
    ok('a silent drop is noticed by the keep-alive (30-60 s)', i == 0 and 25 <= took <= 70, f'{took:.0f}s, {len(kids)} server processes stopped')
    st = finish(c)
    ok('  ... and reported as a drop, not a close', st != 0)
    for k in kids:
        os.kill(k, signal.SIGKILL)
    # a closed connection (the server restarts): noticed at once
    c = run('lab-1')
    step(c, 'PIN: ', PIN2)
    step(c, 'logged in as')
    time.sleep(1.0)
    for k in descendants(sshd.pid):
        os.kill(k, signal.SIGKILL)
    t0 = time.time()
    i = c.expect(['dropped', pexpect.EOF], timeout=30)
    took = time.time() - t0
    ok('a closed connection is noticed at once', i == 0 and took < 5, f'{took:.1f}s')
    finish(c)
    c = run('usage')
    step(c, 'PIN: ', PIN2)
    c.expect(pexpect.EOF)
    ok('usage: both broken sessions ended "dropped"', c.before.count('dropped') >= 2)
    c = run('logs', '-errors')
    step(c, 'PIN: ', PIN2)
    c.expect(pexpect.EOF)
    log.write('\n[logs -errors]\n')

    # ---- F: nothing secret is readable in the data file ----
    con = sqlite3.connect(f'{T}/data/rc.db'); con.execute('PRAGMA wal_checkpoint(TRUNCATE)'); con.close()
    raw = b''.join(open(os.path.join(f'{T}/data', f), 'rb').read() for f in os.listdir(f'{T}/data'))
    leaks = [w for w in [PW, PIN, 'Biscuit', 'biscuit', 'Porto', 'porto', code.replace('-', ''), 'lab-1', f'{T}/client',
                         'you@example.com', 'example.com', '127.0.0.1', os.environ['USER'], 'Logged in', 'PIN']
             if w.encode() in raw]
    ok('control: the scan reads the real bytes', b'signin_days' in raw and b'"who"' in raw)
    ok('nothing secret or personal readable in the data file (secrets, email, servers, addresses, log text)',
       not leaks, ','.join(leaks))
    if not WINE_EXE:  # on Windows the folder's access list keeps it private (internal/private, checked on Windows)
        mode = oct(os.stat(f'{T}/data/rc.db').st_mode & 0o777)
        ok('data file is private (0600)', mode == '0o600', mode)

    # ---- G: check, then edit the file "through the backend" ----
    c = run('check')
    step(c, 'seal is intact')
    finish(c)
    con = sqlite3.connect(f'{T}/data/rc.db')
    con.execute("UPDATE account SET data = CAST(replace(CAST(data AS TEXT), '\"wrong_pin\":0', '\"wrong_pin\":1') AS BLOB)")
    con.commit(); con.close()
    c = run('ls')
    i = c.expect(['changed outside the app', 'PIN: '])
    ok('a hand edit of the data file is caught before the PIN is even asked', i == 0)
    finish(c)
except Exception as e:  # a step that never came: a failure, named, and the clean-up below still runs
    import traceback
    traceback.print_exc()
    results.append((f'the run stopped early: {type(e).__name__}', False))
finally:
    sshd.terminate()
    log.close()
    if WINE_EXE:
        subprocess.run([WINESERVER, '-k'], env=env)
        shutil.rmtree(f'{T}/wine', ignore_errors=True)
        print('the Wine prefix, with its Credential Manager items, is deleted')
    # the test keyring items
    import gi
    gi.require_version('Secret', '1')
    from gi.repository import Secret
    schema = Secret.Schema.new('org.freedesktop.Secret.Generic', Secret.SchemaFlags.DONT_MATCH_NAME,
                               {'service': Secret.SchemaAttributeType.STRING, 'username': Secret.SchemaAttributeType.STRING})
    found = []
    for name in ['device-secret', 'seal', 'signin-token']:
        if Secret.password_lookup_sync(schema, {'service': SVC, 'username': name}, None) is not None:
            found.append(name)
        Secret.password_clear_sync(schema, {'service': SVC, 'username': name}, None)
    left = [n for n in ['device-secret', 'seal', 'signin-token']
            if Secret.password_lookup_sync(schema, {'service': SVC, 'username': n}, None) is not None]
    print(f'keyring items made in GNOME Keyring: {found}; left after clean-up: {left}')
    # sweep leftovers of earlier test runs (service names srt-studio-e2e-*), attributes only
    svc = Secret.Service.get_sync(Secret.ServiceFlags.LOAD_COLLECTIONS, None)
    swept = 0
    for col in svc.get_collections() or []:
        col.load_items_sync(None)
        for it in col.get_items() or []:
            if it.get_attributes().get('service', '').startswith('srt-studio-e2e-'):
                it.delete_sync(None); swept += 1
    print(f'leftover test items swept: {swept}')

print(f"\n{sum(r for _, r in results)}/{len(results)} passed")
sys.exit(0 if all(r for _, r in results) else 1)
