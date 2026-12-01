# Open Turkey

A command-line productivity blocker for **Linux** and **Windows**, backed by a system service.

Open Turkey is an open-source alternative to [Cold Turkey](https://getcoldturkey.com/): it blocks distracting websites and applications and keeps them blocked, even against your own attempts to undo it on impulse. It is free, built in Go, and enforces blocking the way each operating system actually enforces policy.

It organizes blocking into **blocks** — named groups of:

- **Sites** (domains, e.g. `youtube.com`)
- **Apps** (process names, e.g. `discord`, `telegram`)

When you **activate** a block, a daemon continuously ensures the blocking layers stay applied.

## How it works — 4 enforcement layers

Open Turkey doesn't rely on a single, easily-bypassed mechanism. Each active block is enforced on four independent layers, and a system service re-applies them every 5 seconds if anything is tampered with:

| Layer | Linux | Windows |
|---|---|---|
| 1. **Hosts file** | `/etc/hosts` → `0.0.0.0` | `%SystemRoot%\System32\drivers\etc\hosts` → `0.0.0.0`, plus `ipconfig /flushdns` |
| 2. **Firewall** | `iptables` chain | Windows Defender Firewall outbound rules (`netsh advfirewall`) |
| 3. **Browser policies** | JSON in `/etc/{firefox,chromium,brave,...}` | Registry policies under `HKLM\Software\Policies\...` |
| 4. **Process kill** | `/proc` + `SIGKILL` | Toolhelp32 + `TerminateProcess` |

Layer 1 affects every program, not just browsers. Layers 2 and 3 sit below the browser, so blocking still works for browsers installed via Snap/Flatpak and cannot be disabled from inside the browser — not even in private/incognito mode.

Browser policies cover **Firefox, Chromium, Google Chrome and Brave** on both platforms, and additionally **Microsoft Edge** on Windows (it is the Windows default browser).

## Installation

### Linux

Prerequisites:

- Linux with `systemd`
- `iptables` available
- Go (to build), at `/usr/local/go/bin` or otherwise on your `PATH`

Recommended:

```bash
sudo ./install.sh
```

This:

- compiles the binary (`CGO_ENABLED=0`, pure-Go SQLite via `modernc.org/sqlite`)
- installs `open-turkey` (a wrapper) and `open-turkey-bin` (the real binary) into `/usr/local/bin`
- adds a rule in `/etc/sudoers.d/open-turkey` so it runs without a password prompt
- installs and starts the `systemd` service `open-turkey.service`
- creates the database at `/var/lib/open-turkey/open-turkey.db`

### Windows

Prerequisites:

- Windows 10 or later
- Go on your `PATH` (to build)
- An **Administrator** terminal

Recommended, from an Administrator PowerShell:

```powershell
powershell -ExecutionPolicy Bypass -File install.ps1
```

This:

- compiles the binary into `dist\open-turkey.exe`
- installs it to `C:\Program Files\open-turkey\`
- creates `C:\ProgramData\open-turkey\` with restricted ACLs (the equivalent of a root-owned `/var/lib`)
- registers the `OpenTurkey` service with **automatic start** and **restart-on-failure** (the equivalent of `Restart=always`)
- registers the Event Log source and adds the install directory to the machine `PATH`

The installed program is independent of the source directory — once installed, you can remove the project folder and it keeps working.

Notes:

- The executable embeds a `requireAdministrator` UAC manifest, so each command prompts for elevation. This replaces the Linux `sudo` wrapper.
- Windows cannot replace a running `.exe`, so `install.ps1` stops and removes the service before copying files. Re-running the installer is safe.
- Some endpoint protection may flag hosts-file edits and repeated process termination. An exclusion for `open-turkey.exe` may be required.

## Concepts

- **Block**: a set of sites/apps you want to block together.
- **Active**: a block that is currently in effect (the system is enforcing it).
- **Lock (`--lock`)**: when enabled, prevents deactivation via `stop`. The only way to deactivate a locked block is `unlock`, which requires completing a typing challenge — deliberate friction to outlast an impulse.

## Commands

### 1) Create and configure a block

```bash
open-turkey block create social-media
open-turkey block add-site social-media instagram.com x.com facebook.com
open-turkey block add-app  social-media discord telegram
```

Show details:

```bash
open-turkey block info social-media
```

List all blocks:

```bash
open-turkey block list
```

### 2) Activate / deactivate

Activate:

```bash
open-turkey start social-media
```

Activate with a lock:

```bash
open-turkey start social-media --lock
```

Show status:

```bash
open-turkey status
```

Deactivate (only if not locked):

```bash
open-turkey stop social-media
```

Unlock a locked block (this also **deactivates** it):

```bash
open-turkey unlock social-media
```

### 3) Editing a block's lists

Remove a domain from a block:

```bash
open-turkey block remove-site social-media instagram.com
```

Notes:

- If the block is **active**, Open Turkey re-applies the layers so the change takes effect immediately.
- If the block is **active and locked**, you **cannot** edit its sites/apps. Add/remove operations are rejected with an error at the database layer, so no command can edit a locked block. Run `open-turkey unlock <block>` first (which deactivates it), make your changes, then activate again.
- Emptying a block deactivates it, so the layers can be removed. This shortcut is **disabled for locked blocks**: a locked block can only be deactivated through `unlock`.

Remove an app (process) from a block:

```bash
open-turkey block remove-app social-media discord
```

Remove an entire block (must be inactive):

```bash
open-turkey block remove social-media
```

### 4) Emergency cleanup

`cleanup` is a hidden command that removes the hosts section, the firewall rules and the browser policies without consulting the database. It exists for the uninstaller and for recovering a machine whose database was deleted while layers were still applied.

```bash
open-turkey cleanup             # requires the typing challenge if a locked block is active
open-turkey cleanup --force     # skips the challenge (see below)
```

Because "remove every layer" would otherwise be the cheapest way out of a locked block, cleanup is lock-aware:

- **No locked active block** (including no database at all): cleanup runs silently. Normal uninstall and recovery keep working unattended.
- **Any locked active block**: cleanup first requires the **same typing challenge as `unlock`**. A locked block cannot be removed for free.
- **`--force`** (alias `--for-uninstall`) skips the challenge. It is documented as **equivalent to unlocking** and exists only so the uninstall scripts never wedge waiting for input nobody can type. It grants no capability the machine's administrator lacks anyway: that same administrator can edit the hosts file, reset the firewall, or delete the install directory by hand. The lock is friction against an impulse, not a defence against a determined administrator.

## Service (daemon) and logs

The daemon is managed by the system service manager.

Linux:

```bash
systemctl status open-turkey
systemctl restart open-turkey
journalctl -u open-turkey -f
```

Windows (PowerShell):

```powershell
Get-Service OpenTurkey
Restart-Service OpenTurkey
Get-EventLog -LogName Application -Source "Open Turkey" -Newest 20
```

To debug without the service, run `open-turkey daemon` directly in an Administrator
terminal. On Windows it detects that it was not started by the Service Control Manager
and falls back to console mode, where `Ctrl+C` stops it.

## Uninstall

Linux:

```bash
sudo make uninstall
```

Windows (Administrator PowerShell):

```powershell
powershell -ExecutionPolicy Bypass -File uninstall.ps1
```

Both stop the service first, then remove the blocking layers (hosts section, firewall
rules, browser policies), and only then delete the binary. The order matters: the binary
is what knows how to undo its own changes.

To also delete the database on Windows, add `-PurgeData`.

## License

MIT — see [LICENSE](LICENSE).
