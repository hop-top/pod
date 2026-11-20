# devvm runtime

`pod launch --runtime devvm` runs the harness in a
[devvm](https://devvm.dev) VM (one Lima VM per project folder) on the
pod host, inside a tmux session in the VM. Auto selection prefers it
over `devcontainer` and `host` (ADR-007).

## Pinned version

**devvm 0.1.0** (2026-11-06, stable). Every check below ran on it.

| Release | State | Why not |
|---------|-------|---------|
| 0.1.0 | stable, Homebrew `devvmhq/tap/devvm` | pinned |
| 0.1.1-rc.1 to rc.3 | prerelease (`devvmhq/tap/devvm-rc`) | not checked live; rc.3 lists breaking changes to layers and a rebuild of base and all images on upgrade; pod needs none of what it adds (pi, cursor, custom secrets) |

Move the pin to 0.1.1 once it is stable and the checks in
[Verified](#verified-on-devvm-010) pass on it. The dependency age
rule does not apply: devvm is a developer tool, not a pod dependency.

## Vetting

| Item | Finding |
|------|---------|
| Source, license | github.com/devvmhq/devvm, MIT, Go |
| Maintainers | one main author (about 750 of 760 commits); org and repo created 2026-11-06; 700+ stars, 38 forks; young project |
| Release integrity | `SHA256SUMS` signed with minisign (key in `SECURITY.md`); the 0.1.0 darwin-arm64 archive checksum matches the Homebrew formula and the installed binary is byte-identical to the archive's |
| Host writes | `~/.local/share/devvm` (images, tools, VM disks, per-VM proxy state, `ssh_config`, logins, logs; mode 0700; about 5 GiB after one VM) and `~/.config/devvm`. Lima runs with its own home under `~/.local/share/devvm/lima`, so other Lima instances are untouched |
| `~/.ssh/config` | never written under `--no-input`: devvm prints the `Include` line and says it did not add it. Checksum unchanged across the whole run |
| Network | downloads Ubuntu's cloud image, mise tools and agent releases on first use; each VM runs behind a host proxy (default tier `allowlist`). No telemetry or analytics endpoint found in the source URLs or docs; devvm switches each agent's telemetry and self-update off in the VM. This is a read of the source, not a full audit |
| Credentials | devvm keeps secrets and agent logins on the host (macOS Keychain, else 0600 files under `~/.local/share/devvm`). A VM holds placeholders; the per-VM proxy swaps them for the real value only on requests to the secret's hosts. Its own model treats the VM, root included, as untrusted |

## What the pod host needs

- `devvm` and `ssh` on a login-shell PATH, and Lima (`limactl`;
  Homebrew's devvm formula depends on it).
- macOS (Apple Virtualization) or Linux with `/dev/kvm` readable and
  writable.
- OpenSSH 8.7 or newer (devvm's ssh entries use `PermitRemoteOpen`).
- Disk and memory for one VM per project folder (a base image and
  tools, a few GiB; the VM's own size is devvm's, `devvm size`).
- A VM for the pod's project folder. `devvm host` never creates one
  (below), so create it once on the pod host.

## How pod drives it

- Project folder: `~/.pod/devvm/<pod>` on the pod host (or the
  launch workdir). Pod runs `devvm host --here --no-input` there:
  readies the VM, starts it if stopped, writes `ssh_config`, prints
  the host name and the folder in the VM.
- First run: with no VM `devvm host` exits 1 with `There's no VM for
  <dir>. Run devvm to make one.` Create it headless:
  `cd <dir> && devvm --here --no-input --agents claude,codex,opencode`
  (minutes on the first VM: it builds the base image and tools; add
  `--tools`, `--layers`, `--network` as needed). Bare `devvm` asks
  questions and fails without a terminal.
- Reaching the VM: `ssh -F ${XDG_DATA_HOME:-~/.local/share}/devvm/ssh_config
  <alias>`, alias parsed from `Connect with ssh <host>`. Pod passes
  `-F` always and never edits the pod's `~/.ssh/config`.
- Session: `tmux new-session -d -s <name> -c <folder>` in the VM
  through `bash -lc`; attach and read-only attach (`-r`) are tmux's.
- Stop: ends the tmux session only; the VM stays up.
- Credentials: pod moves none; log in with `devvm agent login
  <tool>` on the pod host (devvm keeps the login). A VM with no login
  still starts; `devvm host` warns and exits 0.
- Harnesses: `claude`, `codex`, `opencode`, the set `devvm --agents`
  takes in 0.1.0 (`--agents pi` is refused). rc.2 adds `pi`, rc.3
  `cursor`; pod widens the set when a stable release has them.

## Verified on devvm 0.1.0

macOS 27 (Apple silicon, Virtualization), Lima 2.3.0, Ubuntu 26.04
guest, 2 vCPU 3 GiB VM, tier `allowlist`.

| Assumption | Result |
|------------|--------|
| `devvm host --here --no-input` headless, no terminal | works; exit 0 on a ready or stopped VM (starts it); exit 1 with no VM; exit 2 on a refused flag |
| `Connect with ssh {host}` and `The project folder in the VM is {dir}` lines | present on stdout; devvm warnings go to stderr, pod merges both. 0.1.0 omits rc.3's `or Cursor`; the parse covers both |
| Alias | `devvm-<folder>` for a plain folder name |
| `Include` prompt under `--no-input` | declined with a printed hint; `~/.ssh/config` unchanged |
| Stopped VM | no `ssh_config` entry: `ssh: Could not resolve hostname`, exit 255; pod's Stop treats it as gone |
| tmux in the VM | `/usr/bin/tmux`; a session survives the ssh hop closing and is found again; `attach -r` is read-only (typed input not delivered), plain attach is read-write (checked over a pty) |
| Harness binaries on the VM login PATH | `claude` (`~/.local/bin`), `codex` and `opencode` (mise shims); `--version` runs for all three |
| Session folder | the pane starts in the project folder, same path as the host on macOS |
| Idle VM | keeps running with no session or login until `devvm stop`; no idle shutdown found in source or observed |
| Guest init | systemd 1, cgroup v2 (`cpuset cpu io memory pids`), VM user with `NOPASSWD: ALL`, in group `systemd-journal`; no `hsd` or `agent` account, no `/run/hsd` |
| Supervisor mechanics | `hsd` built for linux/arm64 from a local checkout and installed by hand with `deploy/hsd.service`: unit active, `/run/hsd` and `/var/lib/hsd` 0700 `hsd`, `sudo -n -u hsd hsd bridge` reaches `/ready`, `ready`, `token create`, token fetch and `journalctl -u hsd` run through the VM ssh hop (`devvm_e2e` tests) |
| Transcripts in unit tests | recorded from this run, scrubbed: `internal/runtime/testdata/devvm/` |

Run the live tests against a VM you made:

```sh
POD_E2E_DEVVM_DIR=/abs/project/folder \
  go test -tags devvm_e2e -run TestDevvmE2E -v ./internal/runtime/
# with hsd installed in that VM:
POD_E2E_DEVVM_DIR=... POD_E2E_DEVVM_HSD=1 \
  go test -tags devvm_e2e -run TestDevvmSupervisorE2E -v ./internal/runtime/
```

The session runs `sleep`, never a harness: nothing authenticates.

## Not verified

- Linux with `/dev/kvm`: no such host was available. The `Available`
  probe, the `/dev/kvm` check, devvm's Linux backend and the
  path-in-VM equality on Linux are unchecked.
- A real harness session (`pod launch claude --runtime devvm`):
  starting one needs a login; the proxy would inject the host's real
  login. Only a non-harness command ran.
- Slug and alias rules beyond a plain folder name (collisions, long
  or odd names); the alias is parsed, the slug fallback is from
  source.
- Secrets through devvm (`devvm secret set`): saving over ssh to the
  macOS host failed (`Saving the claude secret in the Keychain
  failed`), a Keychain that needs an unlocked login session. Placeholder
  injection was not observed.
- Supervisor harness account: see [supervisor](supervisor.md#runtimes).
- devvm 0.1.1-rc.x.
