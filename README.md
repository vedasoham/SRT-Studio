<p align="center">
  <img src="logo/SRT-light.png" alt="SRT Studio Logo" width="300" />
</p>

<h1 align="center">SRT Studio — Secure Remote Tunneling</h1>

---

## 1. Introduction

**SRT Studio** (`srt-studio` GUI and `srt` CLI) is a cross-platform remote access and tunneling workstation designed for engineers, researchers, and administrators who manage servers across office networks, lab subnets, and VPN-gated infrastructure.

Unlike cloud-synced SSH managers, SRT Studio keeps all credentials, server topologies, SSH keys, VPN profiles, notes, and audit logs strictly **on your local machine** inside a single encrypted SQLite vault (`rc.db`), gated by an Argon2id password, a 6-digit PIN, and your OS keyring.

Key capabilities include:
- **Multi-Tab Interactive Terminals (`xterm.js`):** Direct SSH or multi-hop jump-host (`bastion`) sessions with office/away route switching.
- **Automated VPN Orchestration:** Per-server OpenVPN (2.7 Interactive Service on Windows; NetworkManager D-Bus on Ubuntu), Cisco AnyConnect, and FortiClient integration.
- **Resumable SFTP File Transfers:** Chunked transfers with tar-streamed folder sync and SHA-256 integrity verification.
- **Port &amp; Display Forwarding:** Local/remote TCP port forwards and tunneled RDP/VNC display launchers.
- **Desktop &amp; Terminal Parity:** Full Wails v2 desktop application (`srt-studio`) and scriptable terminal CLI (`srt`) sharing the same locked core.

---

## 2. System Architecture &amp; Trust Topology

<p align="center">
  <img src="docs/architecture.png" alt="SRT Studio System Architecture and Cryptographic Trust Topology" width="100%" />
</p>
<p align="center">
  <sub><b>Legend:</b> <b><i>Blue</i></b> = UI/CLI/IPC entrypoints · <b><i>Violet</i></b> = Local cryptographic trust root (Argon2id, OS Keyring, AES-256-GCM vault) · <b><i>Emerald</i></b> = VPN/SSH/SFTP transport engine · <b><i>Amber</i></b> = External servers · <b><i>Red dashed line</i></b> = Host/network trust boundary · <b><i>Arrows</i></b> = Solid (control/IPC), Dashed (cryptographic seal), Dotted (encrypted tunnel).</sub>
</p>
---

## 3. Download &amp; Install

Prebuilt binaries and installers are published on the [**GitHub Releases**](https://github.com/vedasoham/SRT-Studio/releases) page.

### Windows 10 / 11 (64-bit)
1. Download **`SRT-Studio-Setup-0.9.0.exe`** from the latest release.
2. Run the installer. It installs:
   - **`SRT Studio.exe`** (Desktop GUI, added to the Start Menu)
   - **`srt.exe`** (CLI tool, added to `PATH`)
   - **OpenVPN 2.7** Interactive Service &amp; network drivers (so VPNs can start without repeated UAC prompts)
3. Your encrypted data stays local in `%LOCALAPPDATA%\SRT Studio`.

### Ubuntu / Linux (x86_64)
1. Download **`srt-studio`** (GUI) and **`srt`** (CLI) from the latest release.
2. Make them executable and place them on your `PATH`:
   ```bash
   chmod +x srt-studio srt
   mkdir -p ~/.local/bin
   mv srt-studio srt ~/.local/bin/
   ```
3. Launch the desktop app with `srt-studio` or use the terminal CLI with `srt --help`.
4. Your encrypted data stays local in `~/.local/share/srt-studio`.

### Build from Source
Requires **Go 1.27+** (and Docker for the containerized Ubuntu GTK/WebKit2 and Windows NSIS builders):
```bash
git clone https://github.com/vedasoham/SRT-Studio.git
cd SRT-Studio/app

# Build CLI
go build -o build/bin/srt ./cmd/srt

# Build Ubuntu GUI (uses Docker builder image)
docker build -t srt-studio-builder:26.04 tools/builder
./tools/build-gui.sh

# Install Ubuntu binaries, app icon & Desktop launcher
./tools/install-ubuntu.sh

# Build Windows binaries & NSIS installer
docker build -t srt-studio-winpack:26.04 tools/builder-win
./tools/build-windows.sh
```

---

## 4. Security Guidelines

1. **Zero-Knowledge Local Vault:** Your master password, 6-digit PIN, and security answers are stored only as hashes. Secrets in `rc.db` are individually encrypted using a device secret held in your OS keyring (`GNOME Keyring` on Ubuntu, `Credential Manager` on Windows).
2. **Never Commit or Share Sensitive Artifacts:**
   - Never commit `*.db`, `*.ovpn`, `*.pem`, `*.key`, `*.p12`, or `id_rsa*`/`id_ed25519*` files (enforced in `.gitignore`).
   - Keep `rc.db` and your OS keyring paired: restoring `rc.db` onto a different machine requires an encrypted `.rcbackup` export, not a raw file copy.
3. **Host-Key Verification:** SRT Studio enforces strict SSH `known_hosts` verification. If a server's host key changes unexpectedly, connections are blocked until you verify the fingerprint with the server administrator.
4. **Recovery Preparedness:** Print or offline-store your one-time recovery code during initial setup, and configure an SMTP account in **Settings → Account** if you want signed `srtstudio://` password-reset links.
5. **Idle &amp; Sleep Locking:** Enable automatic idle locking and lock-on-sleep in Settings so open sessions are protected when stepping away from your workstation.
6. **Tamper &amp; Rollback Protection:** Every vault write increments a monotonic seal counter verified against the OS keyring. If external tampering or database rollback is detected, the app refuses to unlock until explicitly reviewed.

---

## 5. Author

- **Author:** `vedasoham`
- **Email:** [thedrsoham@gmail.com](mailto:thedrsoham@gmail.com)
- **Repository:** [github.com/vedasoham/SRT-Studio](https://github.com/vedasoham/SRT-Studio)

---

## 6. Acknowledgments

Special thanks to **Claude (Anthropic)** for supporting the development of SRT Studio and assisting in building the core framework.

