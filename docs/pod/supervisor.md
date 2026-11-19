# Session supervisor runtime seam

pod installs, starts and reaches the harness session supervisor
(`hsd`) inside a sandbox. pod does not contain the supervisor: it owns
the seam (start, token, forward, publish), the supervisor owns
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
2. Require an SSH transport to the pod, and `socat` on the pod host for
   runtimes whose socket lives inside the sandbox.
3. Start hsd in the sandbox (table below); wait for `GET /ready`.
4. Mint a user token with `hsd token create --out` into a file in the
   sandbox, copy it to a pod-host file by shell redirection, download
   it with the transport's file copy, remove both copies. The secret
   never appears in a command line, a note, an error or the registry.
5. Forward: a detached `ssh -N -L <local>:<pod host socket>` (umask 077,
   own session, outlives the pod CLI). Local socket:
   `<state>/pod/supervisor/pod-<pod>-hsd/hsd.sock`, mode 0600, path at
   most 103 bytes.
6. Publish a hop registry entry; on any failure the forward, token,
   relay and entry are undone.

Registry entry: `tool: hsd`, `instance: <pod>/<runtime>`, `kind:
remote`, `transport: unix`, `address` = local socket, `token_ref:
file:///<state>/pod/supervisor/pod-<pod>-hsd/token` (mode 0600, never
inline), `owner: {pid: <ssh pid>, forwarder: ssh}`, `health: up`.
Registry file: `<state>/hop/registry/registry.json`, written under an
exclusive lock with an atomic replace, per hop's registry format.

## Stop

`SupervisorService.Stop`: remove the entry first, then stop the
forwarder (only a pid whose command line is an ssh on that socket is
signalled), the relay and the sandbox side, then delete the local
files. Every step runs; failures are joined.

## Runtimes

| Runtime | Supervisor | Harness account | Verified |
|---------|------------|-----------------|----------|
| devcontainer | container `pod-<pod>-hsd`, `--user 0:0`, caps SETUID SETGID KILL CHOWN only, `no-new-privileges`, state volume `pod-hsd-state-<name>` at `/var/lib/hsd`, harness volumes mounted | `pod`, uid 1001 (hsd drops harness children to it) | yes, Linux container on an OrbStack host |
| devvm | systemd unit `hsd` in the VM (deploy/hsd.service) | VM `agent` user | no: wired with fakes; devvm is not vettable before 2026-11-27 |
| host | `hsd serve --insecure-same-user` in a tmux session | same user | refused without the insecure flag |

devcontainer reaches the supervisor socket (inside the container, never
published) by a relay on the pod host: `socat UNIX-LISTEN:<pod host
dir>/hsd.sock` running `docker exec -i <ctr> socat - UNIX-CONNECT:...`.
A bind-mounted socket would not cross a macOS Docker host's VM
boundary. Stop and container removal: `docker stop`; the container and
volumes stay.

devvm assumptions (unverified): systemd in the guest, user `hsd`
running the unit, passwordless `sudo -u hsd` for the VM user, `curl`
and `socat` in the guest, `hsd` on the guest PATH. pod never installs
hsd.

## Image

See [devcontainer](devcontainer.md#image). Needs `POD_HSD_SRC` until hsd
has a release.

## Smoke test

Against a real Docker host over SSH (not in the default suite):

```sh
POD_E2E_SSH=user@host POD_E2E_HSD_SRC=/abs/hsd/checkout/on/host \
  go test -tags supervisor_e2e -run TestSupervisorE2E -v ./internal/runtime/
```
