# Session supervisor runtime seam

pod installs, starts and reaches the harness session supervisor
(`hsd`) inside a sandbox. pod does not contain the supervisor: it owns
the seam (start, token, bridge, publish), the supervisor owns
sessions.

Code: `internal/runtime/supervisor*.go`; registry writer:
`internal/svcreg`.

## Control

Two surfaces drive one implementation (`SupervisorService`):

- `pod supervisor up|down|status [pod]`: manual control of any pod
  (`up --recreate` rolls a new image, see
  [Upgrading](#upgrading-to-a-new-harness-image)).
  See [cli-reference](cli-reference.md#pod-supervisor-updownstatus).
- A pod created with `--supervisor` (or `supervisor: true` in its spec
  file; default off): `pod start` runs `up` after the adapter start,
  `pod stop` runs `down` before the adapter stop, `pod destroy`
  releases the supervisor's bridge helper, registry entry and token
  files before the pod is deleted. Pods without the field are
  untouched.

Both resolve the pod host and runtime the way `pod secret` does and
pass the pod's declared secrets to `up`. `status` compares the image
id of the supervisor container with the id the configured image
resolves to on the pod host (`outdated`).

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
| devvm | systemd unit `hsd` in the VM (deploy/hsd.service) | `agent` account, which the guest lacks (see below) | mechanics yes (devvm 0.1.0 on macOS, hsd built locally); harness account no |
| host | `hsd serve --insecure-same-user` in a tmux session | same user | refused without the insecure flag |

devcontainer reaches the supervisor socket (inside the container, never
published) with `docker exec -i <ctr> hsd bridge --socket
/run/hsd/hsd.sock` over ssh; a bind-mounted socket would not cross a
macOS Docker host's VM boundary. host runs `hsd bridge --socket
<pod host dir>/hsd.sock` the same way. Stop and container removal:
`docker stop`; the container and volumes stay.

devvm, checked live on devvm 0.1.0 (see [devvm](devvm.md)): the guest
is Ubuntu with systemd and cgroup v2, and the VM user has
`NOPASSWD: ALL`. With hsd installed by hand (binary at
`/usr/local/bin/hsd`, `deploy/hsd.service`, system account `hsd`) the
unit runs, `/run/hsd` and `/var/lib/hsd` are 0700 `hsd`, and `sudo -n
-u hsd hsd bridge|ready|token create` work through the VM ssh hop.
pod never installs hsd or creates accounts.

Open problems found there, not solved:

- The guest has no `agent` account (the unit's `--agent-user`). One
  made by hand cannot execute the harnesses (they sit under the VM
  user's 0750 home) and cannot write the project folder (owned by
  the VM user), so hsd-run harness sessions would fail.
- Running them as the VM user instead removes the isolation: that
  user has root through sudo and can read `/var/lib/hsd`. devvm's own
  model treats the VM as untrusted, root included.

## Credentials

A harness gets its credential in one of two ways. pod carries neither
through the supervisor API, a spec, a log or argv.

1. Login inside the sandbox (default). The harness's own flow runs as
   the harness account; its tokens land in the harness home volume and
   survive restarts. The login relay is the supervisor's, not pod's.
2. A declared secret: a static value (an API key, or the long-lived
   token from `claude setup-token` for an unattended sandbox) that pod
   writes into the sandbox as a file. The session spec names only the
   file path (`credentials: [{env, file}]`); the supervisor reads the
   file at launch.

pod never copies a rotating login into a sandbox: not `~/.claude`, not
the Keychain, not `~/.codex/auth.json`, not pi or opencode auth files.
A refresh on either side invalidates the other copy. `pod secret set`
refuses such a source (exit 2) and so does loading a declaration that
names one.

### Harness homes

Each harness keeps its login in a named volume (prefix
`pod-harness-`, see [devcontainer](devcontainer.md#container-and-volumes)),
mounted at the path the supervisor binds:

| Harness | Volume | Mount |
|---------|--------|-------|
| claude | `pod-harness-claude` | `/home/pod/.claude` |
| codex | `pod-harness-codex` | `/home/pod/.codex` |
| opencode | `pod-harness-opencode` | `/home/pod/.local/share/opencode` |
| pi | `pod-harness-pi` | `/home/pod/.pi` (agent dir: `agent` inside) |

Before the supervisor container is created or restarted, pod runs a
one-shot container off the harness image (`<sandbox>-prep`, root, no
network, only CHOWN, FOWNER and DAC_OVERRIDE) that sets each volume
root to uid 1001 and mode 0700 (`chown -R`, then `chmod 0700` on the
roots). It changes owner and mode only: contents are never deleted or
rewritten, and a volume that is already right is unchanged. A running
supervisor is left alone. A failure aborts the start, so the
supervisor never binds a home it cannot own.

Docker re-applies the image directory's mode (and owner) to an empty
volume each time a container is created, so a chmod on an empty volume
does not survive. The image therefore creates the four home mount
points `0700` owned by `pod`; a fresh volume comes up right, and the
prep covers volumes that already hold files (earlier images: uid 1000,
mode 0755).

### Upgrading to a new harness image

The default image tag is a hash of the Dockerfile, so a Dockerfile
change is a new tag. A supervisor container is bound to the image it
was created from: stopping and starting it, or starting it while it
runs, keeps that image. Only creating the container picks the new tag.

Pod never replaces a container behind your back: `pod supervisor up`
and `pod start` (on a pod created with `--supervisor`) reuse the
existing container whatever its image. When it runs an older image than
the configured one they print one note line (stderr) naming the fix;
`--quiet` and `--no-hints` silence it, and an unknown comparison
prints nothing.

To roll a pod onto the new image:

1. Stop the supervisor: `pod supervisor down <pod> --confirm=yes`, or
   `pod stop <pod>` for a `--supervisor` pod. This ends its live
   sessions.
2. Start it again with `--recreate`: `pod supervisor up <pod>
   --recreate`, or `pod start <pod> --recreate`. Pod removes the
   stopped container only (`docker rm <sandbox>`, `<sandbox>` is
   `pod-<pod>-hsd`; never a volume) and runs the normal start, which
   creates the container on the configured image. The state volume
   (`pod-hsd-state-<sandbox>`: journal, tokens, declared secrets) and
   the four home volumes stay. Set `POD_DEVCONTAINER_BUILD=1` and
   `POD_HSD_SRC` so the new image is built on the pod host when it is
   missing.

`--recreate` on a running supervisor is refused (conflict, exit 4):
stopping it would end live sessions, so run step 1 first. When the
container is already on the configured image the request is honoured
and a note says it was current. With no container it is a plain start.
`--dry-run` prints the container, the current and configured image ids
and the volumes kept, and touches nothing (for `pod start --dry-run`
the ids are not resolved: a dry run does not contact the pod host).
`--recreate` is devcontainer only; `pod start --recreate` on a pod
without the supervisor is a usage error (exit 2).

The start runs the prep container first: home roots become 1001:1001
mode 0700, nested files owned by the old uid 1000 become 1001, file
modes inside and all content are kept, and the secrets directory
(root, 0700; files 0600) is untouched. Check which image a supervisor
runs: `pod supervisor status <pod>` (`outdated: yes` when it differs
from the configured image), or `docker inspect --format
'{{.Config.Image}}' <sandbox>`.

### Declared secrets

```sh
pod secret set <pod> claude CLAUDE_CODE_OAUTH_TOKEN --from-aps ci/CLAUDE_CODE_OAUTH_TOKEN
pod secret set <pod> codex  OPENAI_API_KEY          --from-file /abs/path/key   # 0600
pod secret list <pod>
pod secret rm   <pod> claude CLAUDE_CODE_OAUTH_TOKEN
```

Sources: an aps profile secret, resolved through `aps run <profile>`
(the child writes the value to a 0600 file in a private temp dir that
is removed on return; the value is in no argv and not on aps's
stdout), or a local file that is regular, not a symlink, owned by you,
mode 0600, one line, 8 B to 8 KiB.

Provisioning (`ProvisionSecret`), through the SSH/docker exec path pod
already uses:

1. Probe `/var/lib/hsd/secrets/<harness>/<ENV>` as root in the
   supervisor container.
2. Absent, or `--rotate`: stream the value on stdin to a script that
   runs `umask 077`, creates `/var/lib/hsd/secrets` and
   `/var/lib/hsd/secrets/<harness>` as `0:0` mode 0700, writes a temp
   file in that directory, sets it `0:0` mode 0600, and renames it into
   place (`mv -n`; `mv -f` with `--rotate`). Present and not rotating:
   nothing is written.
3. Verify with `stat`: both directories `700 0:0`, the file `600 0:0`
   regular. Anything else is an error: the supervisor would refuse it.

The file lives under the supervisor state volume, owned by the
supervisor user (root in the container). The harness account (uid
1001) cannot list or read it. The value never appears in argv, a log,
a note, an error, a pod-host file or the declaration store
(`<state>/pod/secrets/<pod>.json`, 0600: harness, env, source
reference, no value). A supervisor `Start` with
`SupervisorSpec.Secrets` provisions the declared secrets
(write-if-absent) after the supervisor is ready and before the token
mint.

Accepted env names mirror hsd's per-driver specs; a name outside the
list is refused, never dropped (hsd would refuse the session):

| Harness | Env names |
|---------|-----------|
| claude | `CLAUDE_CODE_OAUTH_TOKEN`, `ANTHROPIC_API_KEY` |
| codex | `OPENAI_API_KEY` |
| opencode | `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `OPENROUTER_API_KEY`, `GEMINI_API_KEY`, `OPENCODE_API_KEY` |
| pi | `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY`, `OPENROUTER_API_KEY`, `GROQ_API_KEY`, `XAI_API_KEY`, `MISTRAL_API_KEY` |

`HSD_*` is reserved. With `POD_HSD_SRC` set, a test compares this table
with the checkout's `internal/driver/*/cred.go`.

### A session consumes a declared secret

End to end, with the secret from `pod secret set claude
CLAUDE_CODE_OAUTH_TOKEN ...` declared for the pod:

1. `SupervisorService.Start` provisions the file
   (`/var/lib/hsd/secrets/claude/CLAUDE_CODE_OAUTH_TOKEN`, `600 0:0`)
   and publishes the bridged socket and the user token file in the
   registry entry (`SupervisorInfo.Socket`, `TokenRef`).
2. `NewSessionClient(socket, tokenRef)` calls the supervisor's session
   API as that user. `Create` takes a `SessionSpec` whose `Credentials`
   come from `SessionCredentials(declared, "claude")`: env names and
   file paths, never a value. Create records intent only; nothing runs.
3. `Start` makes the supervisor read each file (regular, no symlink,
   `0600`, owner root, one line, 8 B to 8 KiB), arm the journal mask
   with the values, and spawn the harness with each value in its
   environment under the declared name. It waits for the harness
   handshake: bound it with a context (the CLI default is 150 s).
   `Stop` ends the process; both are idempotent.
4. `Events` reads the journal. What the harness printed shows with the
   value masked as `[redacted]`; the raw value is in no response.

Failures come back as `*SessionError{Status, Code, Reason, Message}`.
The message names the variable or path, never a value; a body that is
not the API's error shape is not echoed.

| Status | Code | Reason | Meaning |
|--------|------|--------|---------|
| 422 | `credentials_not_ready` | `credentials` | a declared file is missing, loose or unreadable; no process was started, the session is `failed` and restartable |
| 501 | `harness_unsupported` | `no_driver` | no driver for the harness name |
| 503 | `harness_unavailable` | `binary_not_found` | the harness binary is not on the supervisor's PATH |
| 502 | `start_failed` | `handshake`, `spawn` | the harness did not come up |
| 404 | `not_found` | | no such session |

The session's `workspace` must exist in the sandbox and be writable by
the harness account. A secret that is not provisioned yet fails at
`Start`, not at `Create`: provision first (a supervisor `Start` with
the spec's secrets does), then start the session.

Open problem found there, not solved: a session start binds the
harness home (`/home/pod/.claude`, ...) and chmods it as the
supervisor. The container keeps `CHOWN` but not `FOWNER`, and the home
is already owned by the harness uid, so the chmod is refused and the
start fails with `credentials_not_ready` before any secret is read
(the message is `chmod /home/pod/.claude: operation not permitted`).
Granting `FOWNER` makes the whole flow pass; the alternative is for the
supervisor to leave a home that already has the right owner and mode
untouched. Until one of them lands, no session with credentials starts
in a devcontainer sandbox.

### Drift check

`make check-hsd-env-table HSD_SRC=/path/to/hsd` runs that test and fails
when it skips, when a driver's `cred.go` or `AllowEnv` list is missing,
or when either side has a name the other lacks.

The `hsd-env-table` workflow runs it nightly and on changes to
`internal/runtime/credentials*.go`, against hsd `main`. hsd is private,
so the workflow needs the repository secret `HSD_READ_TOKEN`: a
fine-grained token with `Contents: read` on `hop-top/hsd` only. Without
the secret (forks) the job logs a notice and skips the check.

`runtime.SessionCredentials(declared, harness)` returns the
`[{env, file}]` list for a session spec: paths only.

Only the devcontainer runtime holds secrets out of the harness's
reach (root-only state volume). devvm and host are refused: in a devvm
VM the harness user has root through sudo, so a root-only path does not
hold anything back.

For devvm, keep logins where devvm keeps them: on the pod host, outside
the VM. There, `devvm agent login <tool>` (claude, codex, opencode; for
opencode an API key with `--api-key --provider <name>`) or
`devvm secret set claude` stores the login; the VM holds a placeholder
that devvm's per-VM proxy swaps for the real value. On macOS that store
is the Keychain, which needs a GUI session: run it at the pod host's own
terminal, not over ssh. `pod secret set --runtime devvm` names these
commands in its refusal.

## Image

See [devcontainer](devcontainer.md#image). Needs `POD_HSD_SRC` until hsd
has a release.

## Smoke test

Against a real Docker host over SSH (not in the default suite):

```sh
POD_E2E_SSH=user@host POD_E2E_HSD_SRC=/abs/hsd/checkout/on/host \
  go test -tags supervisor_e2e -run TestSupervisorE2E -v ./internal/runtime/
```

The session flow above (declared secret provisioned, session created
with `SessionCredentials`, started, value masked everywhere, stopped;
and a missing secret refused with `credentials_not_ready`) runs against
a fake `claude` baked into a test image:

```sh
POD_E2E_SSH=user@host POD_E2E_HSD_SRC=/abs/hsd/checkout/on/host \
  go test -tags supervisor_e2e -run TestSupervisorSessionConsumesSecretE2E -v ./internal/runtime/
```

The fake answers the harness handshake only (no model, no login) and
reports its environment; the test reads that from the session journal.
