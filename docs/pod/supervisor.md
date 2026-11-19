# Session supervisor runtime seam

pod installs, starts and reaches the harness session supervisor
(`hsd`) inside a sandbox. pod does not contain the supervisor: it owns
the seam (start, token, bridge, publish), the supervisor owns
sessions.

Code: `internal/runtime/supervisor*.go`; registry writer:
`internal/svcreg`.

## Start

`SupervisorService.Start(rt, conn, spec)`:

1. Refuse a runtime with no supervisor support. Refuse `host` unless
   `SupervisorSpec.InsecureSameUser` is set (hsd
   `--insecure-same-user`: supervisor and harness share one account,
   so approvals and journal integrity cannot be enforced). The flag is
   ignored by isolated runtimes.
2. Require an SSH transport to the pod. The pod host needs only the
   runtime's own tools (docker for devcontainer); no socat, no curl.
3. Start hsd in the sandbox (table below); wait for `hsd ready
   --socket <sandbox socket>` (run inside the sandbox) to exit 0.
4. Mint a user token with `hsd token create --out` into a file in the
   sandbox, copy it to a pod-host file by shell redirection, download
   it with the transport's file copy, remove both copies. The secret
   never appears in a command line, a note, an error or the registry.
5. Bridge: pod starts a detached helper (`pod supervisor bridge`, an
   internal entry point of the pod binary, own session, umask 077)
   that listens on the local socket
   `<state>/pod/supervisor/pod-<pod>-hsd/hsd.sock` (mode 0600, path at
   most 103 bytes; the ssh control socket `cm` beside it must fit too).
   For each accepted connection the helper runs
   `ssh <pod host> <bridge cmd>` and pipes the connection to its
   stdio; the bridge command ends in `hsd bridge --socket <sandbox
   socket>`. ssh uses BatchMode and one multiplexed master
   (`ControlMaster=auto`, `ControlPersist=60`, control socket
   `<dir>/cm`), so a connection costs a session, not a handshake. A
   client EOF half-closes toward the supervisor; when the client is gone
   the per-connection ssh is killed (immediately on a failed write,
   after a 15 s grace otherwise), so none leaks.
6. Publish a hop registry entry; on any failure the bridge, token and
   entry are undone.

Registry entry: `tool: hsd`, `instance: <pod>/<runtime>`, `kind:
remote`, `transport: unix`, `address` = local socket, `token_ref:
file:///<state>/pod/supervisor/pod-<pod>-hsd/token` (mode 0600, never
inline), `owner: {pid: <bridge helper pid>, forwarder: ssh}`, `health: up`.
Registry file: `<state>/hop/registry/registry.json`, written under an
exclusive lock with an atomic replace, per hop's registry format.

## Stop

`SupervisorService.Stop`: remove the entry first, then stop the
bridge helper (SIGTERM; only a pid whose command line is
`supervisor bridge` on that socket is signalled; the helper kills its
in-flight ssh processes and exits the ssh master), the sandbox side and
the pod-host scratch dir, then delete the local files. Every step
runs; failures are joined. The helper's pid is the registry `owner.pid`,
so stale-entry pruning sees a dead bridge.

## Runtimes

| Runtime | Supervisor | Harness account | Verified |
|---------|------------|-----------------|----------|
| devcontainer | container `pod-<pod>-hsd`, `--user 0:0`, caps SETUID SETGID KILL CHOWN only, `no-new-privileges`, state volume `pod-hsd-state-<name>` at `/var/lib/hsd`, harness volumes mounted | `pod`, uid 1001 (hsd drops harness children to it) | yes, Linux container on an OrbStack host |
| devvm | systemd unit `hsd` in the VM (deploy/hsd.service) | VM `agent` user | no: wired with fakes; devvm is not vettable before 2026-11-27 |
| host | `hsd serve --insecure-same-user` in a tmux session | same user | refused without the insecure flag |

devcontainer reaches the supervisor socket (inside the container, never
published) with `docker exec -i <ctr> hsd bridge --socket
/run/hsd/hsd.sock` over ssh; a bind-mounted socket would not cross a
macOS Docker host's VM boundary. host runs `hsd bridge --socket
<pod host dir>/hsd.sock` the same way. Stop and container removal:
`docker stop`; the container and volumes stay.

devvm assumptions (unverified): systemd in the guest, user `hsd`
running the unit, passwordless `sudo -u hsd` for the VM user, `hsd` on
the guest PATH (`hsd ready`, `hsd bridge`; no curl or socat). pod never
installs hsd.

## Image

See [devcontainer](devcontainer.md#image). Needs `POD_HSD_SRC` until hsd
has a release.

## Smoke test

Against a real Docker host over SSH (not in the default suite):

```sh
POD_E2E_SSH=user@host POD_E2E_HSD_SRC=/abs/hsd/checkout/on/host \
  go test -tags supervisor_e2e -run TestSupervisorE2E -v ./internal/runtime/
```
