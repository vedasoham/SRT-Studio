# SRT Studio: the app

Go 1.27, Wails 2 (system web view: WebKitGTK on Ubuntu, WebView2 on Windows) and xterm.js. The design and
the plan are in `../Requirements.pdf`.

| Path | What it is |
|---|---|
| `cmd/srt` | The command line: `srt`, `srt NAME`, `srt add`, `vpn`, `logs`, `usage`, `pin`, `code`, `check`, `signout` |
| `gui` | The window (Wails). `gui/frontend/dist` is plain HTML, CSS and JS; xterm.js and its add-ons are copied in by `gui/frontend/vendor.sh` |
| `internal/secure` | Argon2id, AES-256-GCM, HKDF, HMAC; the recovery code format |
| `internal/store` | The SQLite data file, its seal, encrypted log lines, usage rows |
| `internal/account` | Sign-up, sign-in, the PIN, recovery, the reset email's link and code; the four wraps of the vault key |
| `internal/vault` | Encrypted entries (server and VPN profiles, settings, notes) |
| `internal/notes` | One work note per server and its versions, kept in the vault; every saved note is cleaned so nothing in it can run; notes as Markdown for export |
| `internal/backup` | The encrypted back-up file (Argon2id from its own password, AES-256-GCM over the gzipped contents) |
| `internal/prefs` | Settings (lock time, theme, terminal, dock), kept in the vault so a file edit can't switch off the lock |
| `internal/mail` | Sends the reset email; TLS or STARTTLS only, never a password in clear text |
| `internal/telemetry` | The dock's Telemetry: CPU, memory, disks and network, read over the tab's own SSH connection |
| `internal/keyring`, `internal/logs`, `internal/usage` | OS keyring items (GNOME Keyring, Windows Credential Manager); masked, encrypted logs; session usage |
| `internal/private` | Private folders: 0700 on Ubuntu; on Windows an access list with only you and SYSTEM |
| `internal/winsetup` | The Windows installer's own steps: the signed-in user may start VPNs through OpenVPN's service; srt on PATH |
| `internal/servers`, `internal/sshx`, `internal/vpn` | Profiles and SSH keys kept in the vault; SSH with known_hosts, keep-alive and changed host keys; VPNs: NetworkManager over D-Bus on Ubuntu, OpenVPN's Interactive Service and management interface on Windows; .ovpn files kept whole in the vault |
| `internal/core` | Opening a server step by step (VPN, address, network or jump host, host key, login), with a fix for each failed step; the window's connection pool: one SSH connection per server, shared by its tabs, Files and transfers |
| `internal/display` | Remote display: picks this computer's viewer (Remmina; Remote Desktop Connection; TigerVNC or TightVNC) and writes its connection file, with no password in it |
| `internal/files` | Folder listings and file operations on this computer and over SFTP; delete here goes to the freedesktop Trash or the Recycle Bin; server names Windows can't keep get look-alike characters |
| `internal/xfer` | The transfer queue: uploads and downloads, SHA-256 on both sides, folders of small files as one tar stream, pause, cancel, speed limit; after a drop it waits and goes on from the `.part` file |
| `tools/build-gui.sh`, `tools/builder` | The window's build, in a container |
| `tools/build-windows.sh`, `tools/builder-win`, `tools/winres`, `tools/windows` | The Windows build: both programs, their icon and manifest, and the installer (NSIS, in a container) with OpenVPN inside |
| `tools/cli-e2e.py`, `tools/gui-smoke.sh` | The end-to-end tests (below) |
| `tools/smtp-catch` | A local mail server for the tests: it keeps each email as a `.eml` file and sends nothing on |

## Build

```sh
go build -o build/bin/srt ./cmd/srt   # the command line
tools/build-gui.sh                              # the window, built in a container (see below)
```

The window needs the GTK and WebKit `-dev` packages. Until they are installed here
(`sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev`), it is built in an
Ubuntu 26.04 container made once with `docker build -t srt-studio-builder:26.04 tools/builder`
(1.3 GB; remove it with `docker rmi srt-studio-builder:26.04`). With the packages installed:

```sh
gui/frontend/vendor.sh
go build -tags desktop,production,webkit2_41 -trimpath -ldflags "-s -w" -o build/bin/srt-studio ./gui
```

### Windows

```sh
docker build -t srt-studio-winpack:26.04 tools/builder-win   # once (120 MB): NSIS for the installer
tools/build-windows.sh       # build/bin/windows: SRT Studio.exe, srt.exe, Remote-Connect-Setup-0.9.0.exe
NO_INSTALLER=1 tools/build-windows.sh   # just the two programs
```

Go builds both programs here without a C compiler. The installer carries the official OpenVPN 2.7.10
installer, downloaded once into `~/.cache/srt-studio-builder/windows` and packed only if its SHA-256
is the one in the script (the file signed by OpenVPN's security key).

## Test

```sh
go test -race ./internal/...   # unit tests; the vpn tests only read from NetworkManager
tools/cli-e2e.py               # srt in a real terminal against a private sshd (26 checks, 2 minutes)
tools/gui-smoke.sh [OUT]       # the window end to end, in the container (260 checks, about 7 minutes)
```

The Windows build, under Wine (wine 10 from Ubuntu; each run makes its own Wine prefix):

```sh
GOOS=windows go test -exec wine ./internal/...      # unit tests: Credential Manager, the Recycle Bin, the VPN service's pipe
SRT_E2E_WINE=$PWD/build/bin/windows/srt.exe tools/cli-e2e.py   # srt.exe in a terminal (23 checks)
```

Wine keeps no access lists and its console doesn't follow the terminal's size: those checks are skipped
there and need a real Windows 10 or 11. The window (WebView2) and real VPNs need one too.

`gui-smoke.sh` builds a separate test window, `build/bin/srt-studio-smoke` (tag `smoketest`), that
lets the test run JavaScript in the page over a private socket; the normal build has no such hook. It
runs under Xvfb with its own D-Bus, keyring, sshd, mail server and data folder, and goes through a day's
work: sign-up in the window, the mail account (a wrong password first, then a test email), links opening
the app, 5 sessions (their memory, light and with every scrollback full, goes in `OUT/memory.txt`),
Telemetry and the dock on each side, find, the Servers page and Settings; Add server (a wrong port, then a
wrong user, then saved and connected over the tested connection); Files (a 96 MB file and a 2,000-file
folder up and back with SHA-256, the folder as one tar stream, a name already there, new folder, rename,
delete on the server and to the Trash here, pause, cancel, retry, a pinned folder); drops (a proxy cuts
the link mid-upload and mid-session: the upload goes on with nothing sent twice, the tab reconnects by
itself), VPN & logs (an error's fix opens its field), Keys & passwords (a saved passphrase shown with
the PIN for 30 s, a new key made and installed on a server, a changed host key flagged and trusted with
the PIN); usage and notes (a week of seeded sessions in the chart by week, day and year, and as a
table; the note written in the Servers page and the dock, markup that could run taken out, an old
version restored, a note deleted with the PIN); M6 (a port forward found on the server, added, and opened in the
browser with Jupyter's token; one that starts by itself; a server reached through a jump host with a start
folder and a command after login; Files following the terminal's folder; a server file edited in a local
editor, each save sent, a change on both sides asked about; usage as CSV, notes as Markdown, a back-up made
and restored with nothing here replaced); M8 (a remote display set up on a server's page, opened in a
stand-in Remmina that reaches a stand-in desktop on the server through the SSH tunnel, with no password in
its file; a desktop that isn't on, named as such; the tunnel closing when the viewer goes and when the app
locks); M9 (a server by a name only a hosts-file line knows, with its IP kept in the app; a route that asks
office or away: Office straight there, Away to the VPN step, the last choice offered first, Cancel naming why,
a second tab sharing the connection without asking); a lock 3 ways (the button, the
screen locking, idle time), and 3 password resets by email (the link, the 6-digit code, a link opened
after a restart; the restored note is still there). Screenshots and logs go in
`OUT` (default `build/smoke`). `SMOKE_UNTIL=memory tools/gui-smoke.sh` stops after the memory check;
`SMOKE_QUICK=1` skips the full-scrollback test;
`SMOKE_WINDOW_ENV="K=V …"` adds settings to the window's environment, to compare them.

The memory target (250 MB) is the app's own memory, the figure GNOME System Monitor shows: private pages
of the window and its WebKit processes, not the system libraries they share. The last run: 127 MB after
the PIN, 164 MB with 5 sessions, 228 MB with every scrollback full (5,000 lines each). `memory.txt` also
gives PSS (213, 252 and 317 MB in the container, where nothing else shares the libraries).

None of them uses your data folder, `known_hosts` or `~/.ssh`: each makes its own. `cli-e2e.py` puts 3
items in your keyring under a test-only service name (`srt-studio-e2e-…`) and deletes them at the end;
the other two never touch it.

## Run

- `build/bin/srt-studio` opens the window. On first start it makes the account (4 steps), then asks
  for the PIN; `srt` can do the same in a terminal.
- **Password reset by email**: Settings › Account › Password reset by email › Set up. Give the mail
  account the email is sent from; for Gmail that is `smtp.gmail.com`, port 587, and an app password
  (Google Account › Security › 2-Step Verification › App passwords), not your Google password. A test
  email checks it. Until it is set up, a forgotten password can't be reset: your answers or printed
  code prove it's you, and then the emailed link (or its 6-digit code) is the only way to a new password.
  The reset page also asks for a new PIN (not one of your last 3), since a forgotten password often
  comes with a forgotten PIN; saved servers, VPN logins and notes are kept.
- **Make links open SRT Studio** (same page) writes `~/.local/share/applications/srt-studio.desktop`,
  so the link in the email opens the app. If the window is already open, the link goes to it:
  `srt-studio srtstudio://reset/…` hands the link over and exits.
- **Add server** (Servers page, or `srt add`): address, route (a VPN only if needed; import an
  OpenVPN file there), login, then a real test of every step. The route is one of three: *No VPN* (same
  network), *Always VPN* (servers in other places), or *Office or VPN* (M9): each connect asks *Office*,
  straight there, or *Away*, through the VPN; `srt -office NAME` or `-away` answers it ahead. A
  hostname that needs a hosts-file line can have its IP under *IP for this name*: the app connects to it
  and keeps the name for the host key, so the computer's hosts file stays as it is; *IP through the VPN*
  is for a server with another address there. Save unlocks only when the test passes
  and nothing changed since; "Save and connect" keeps the tested connection, so there is no second login.
- **Files**: this computer on the left, a server on the right over its shared connection. Drag between
  the sides (or from the desktop onto the server), or select and press Ctrl+Enter. Every file is
  checked with SHA-256 on both sides. Deleting here moves to the Trash; deleting on a server is for
  good, after a question that lists what goes. Settings › Files & transfers has the rules.
- **Drops**: Settings › Connections has the keep-alive (15, 30 or 60 s), *Reconnect by itself* and *Give
  up after*. A tab that drops says *Reconnecting…* with the next try counted down (or *Try now*), keeps its
  scrollback and starts a new shell under a line. A transfer shows *Link dropped* and goes on by itself.
- **VPN & logs**: each VPN profile with the servers that use it (Connect with one server's own login,
  Disconnect), and every log line: filter by time, level, source and server, search, open a line for its
  raw output and what to do, with a button to the field to fix. Export saves the shown lines (masked).
- **Keys & passwords**: every login with its last test (Test, Test all). The eye shows a saved password
  after the PIN, for 30 s; Copy clears the clipboard after 30 s. SSH keys: New key (ED25519), Import, and
  *Install on a server*, which adds it to the server's `~/.ssh/authorized_keys`, proves a key-only login,
  then offers to forget the password. Known host keys: a changed one is flagged, and trusted only with the PIN.
- **Jump hosts and port forwards**: Add server › Route › *Jump host* opens a server through another
  saved server (one hop). The Servers page and the dock's Ports tab list a server's port forwards:
  *Find* shows the programs listening on the server, *Open* starts the forward and opens it in the
  browser (for Jupyter with its token, read from the server's runtime files). Forwards listen only on
  127.0.0.1 and can start with the first session. Edit server also has a start folder and a command
  run after login.
- **Remote display** (M8): a server's page has a *Remote display* card. *Set up* chooses RDP or VNC, the
  port and the host as the server sees it (localhost: the server itself), and the desktop's user. *Display*
  (on the page and on the session bar) opens a tunnel on 127.0.0.1 inside the server's SSH connection,
  checks that the desktop answers, and starts Remmina (Ubuntu: `sudo apt install remmina
  remmina-plugin-rdp`) or Remote Desktop Connection (Windows). The viewer asks for the desktop's password;
  it is never saved. Locking the app, signing out or quitting closes the desktop; so does closing the
  viewer (after 30 s). On the server: GNOME's Settings › System › Remote Desktop, xrdp, or Windows' Remote
  Desktop; then block its port to the network (`sudo ufw deny 3389/tcp`): the tunnel still gets through.
- **Edit a server file**: select it in Files and press Edit (Ctrl+E) or double-click it. It opens in your
  editor (Settings › Files; empty uses the desktop's default) and each save is sent back. If the server's
  copy changed too, you choose. Copies wait in the data folder's `edits/` until sent, also after a restart.
  Files follows the terminal's folder (Settings › Files to switch it off).
- **Notes & data** (Settings): usage as CSV, notes as Markdown files (with the PIN), and a back-up for a
  new computer: servers, VPN profiles, keys, notes with versions, usage and known host keys, encrypted
  with a password of its own. Restore adds what is missing and replaces nothing; VPNs are imported again.
- **Windows**: run `Remote-Connect-Setup-0.9.0.exe` once (it asks for admin rights). It installs the two
  programs in Program Files, puts `srt` on PATH, installs OpenVPN 2.7's service and drivers (not
  OpenVPN GUI) unless OpenVPN's own is there already, and adds you to its "OpenVPN Administrators"
  group, so a VPN starts without admin rights afterwards. Some VPN programs (Sophos Connect) install a
  service under OpenVPN's name: then OpenVPN isn't added, and the app says so at the VPN step. Connect
  with that program, and use such servers without a route. A VPN start gives up after 90 seconds, and
  its log lines are kept in VPN & logs, also after a Cancel. Data: `%LOCALAPPDATA%\SRT Studio` (only you and
  SYSTEM can open it); keyring items in Windows Credential Manager. Uninstalling keeps your data and
  OpenVPN. A VPN profile imported on Ubuntu comes along in a back-up and starts on Windows (and the other
  way round); one imported before this version needs importing again where its copy is missing.
- Data: `~/.local/share/srt-studio/rc.db` (sealed; secrets, names, settings and log lines
  encrypted). Keyring items: service `srt-studio` (device secret, seal, sign-in token, and
  `mail-password` once the reset email is set up).
- For a second, separate profile: `SRT_DATA`, `SRT_KEYRING_SERVICE` and `SRT_KNOWN_HOSTS`.
  Each data folder has its own window: a second start with the same folder brings the first one forward.

## What the protection covers

- **Covered:** someone at this computer without your PIN (and, every 3 or 4 days, your password) can't
  open the app, its data file or `srt`; 5 wrong PINs end the sign-in. A copy of the data file on
  another computer, or a hand edit of it, opens nothing: it is sealed, and its key is in this computer's
  keyring. Back-ups have their own password.
- **Not covered:** a program that already runs as you, while you are signed in to your desktop, can read
  your keyring like any app you run; with the data file too, it could try PINs without the 5-try limit.
  Each try costs about half a second and 256 MiB of memory (Argon2id), but a 6-digit PIN is then a
  matter of days or weeks, not years. Keep the computer locked when you leave it, and don't run
  programs you don't trust.
- **Limits on tries:** 5 wrong PINs end the sign-in; wrong passwords (also in Settings and for a new
  recovery code) start a wait that doubles; 10 wrong email codes, over all reset links, pause reset
  links for 24 hours. A PIN changes at most once a day in Settings (so the "not one of the last 3"
  rule can't be cycled through), unless it is due; a PIN you change after its 30 days is never held up.
- **Signing up again:** if the data file is missing, sign-up says so and keeps this computer's key, so
  the old file still opens if you put it back.
- **Reset email:** the password that sends reset links is kept in the keyring. Use a sending account
  that can only send (a separate address, or an SMTP-only app password), not the mailbox that receives
  the links.
