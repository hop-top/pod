# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.0-alpha.1](https://github.com/hop-top/pod/compare/v0.1.0-alpha.0...v0.1.0-alpha.1) (2026-12-17)


### Features

* **aws:** launch template + private-network placement ([ba97bbc](https://github.com/hop-top/pod/commit/ba97bbc1cce0a78fce3d0ca9245fc9c41d4b9c93))
* **placement:** shared provider-neutral placement + aws mapping ([1ae5c9f](https://github.com/hop-top/pod/commit/1ae5c9fb47928f7ecb73e64a92a05384e468419d))


### Bug Fixes

* **cli:** drop schema-version arg from EmitManifest ([4baf57f](https://github.com/hop-top/pod/commit/4baf57f751368f2a64706e6d7e85a61d6c7a15b7))
* **cli:** register wide format with kit registry ([09de769](https://github.com/hop-top/pod/commit/09de769d45c4aa8a3c1284ffe535ef0bbe22a3b8))
* **cli:** result documents for adapter install, upload, launch, implicit ssh ([1890942](https://github.com/hop-top/pod/commit/18909421d70244edabf4898d119a216d73af244c))
* **policy:** opt in to env principal for local CLI ([cc8bffa](https://github.com/hop-top/pod/commit/cc8bffab5f589570a8d58c5d4f718c601a8f3373))

## 0.1.0-alpha.0 (2026-12-08)


### ⚠ BREAKING CHANGES

* **launch:** run agent harnesses on the pod by default

### Features

* **adapter:** add exedev command builder and validation ([0f59daa](https://github.com/hop-top/pod/commit/0f59daac185c5e48a5daf599c23a5ce4f79ca291))
* **adapter:** add exedev https client ([49bc4a7](https://github.com/hop-top/pod/commit/49bc4a730987128dcd4aa71df4d7c33d5239fef2))
* **adapter:** add exedev ssh connector with port forward ([8acd3b2](https://github.com/hop-top/pod/commit/8acd3b24f2fe4ffb72341035030a73ed9c8f01ac))
* **adapter:** implement exedev lifecycle adapter ([b7770ef](https://github.com/hop-top/pod/commit/b7770ef57c56383fc77512887970e36bf440342d))
* add multi-cloud providers and resource ontology ([3573e2d](https://github.com/hop-top/pod/commit/3573e2d451bff01d17c0eda1305b14e00cac1c38))
* adopt kit/runtime/policy with a --note flag on state-changing commands ([2ed0c27](https://github.com/hop-top/pod/commit/2ed0c27a29699fcfe9dfa05023ce3b1fefcb1aae))
* **aws:** ssh connector via describe-instances ([eef35c7](https://github.com/hop-top/pod/commit/eef35c7025dd242452f2724eb37ee4774fc3ac0a))
* CLI scaffold + top-level commands ([#8](https://github.com/hop-top/pod/issues/8)) ([25710d0](https://github.com/hop-top/pod/commit/25710d0d45428f792967a2dd66597e1d5308ebde))
* **cli:** add exec, forward, upload verbs; harden SSH loopback bind, destroy policy, and start gate ([0445ca8](https://github.com/hop-top/pod/commit/0445ca80619f02eb69a39dadf81ed5017520a5b3))
* **cli:** display stack follows pod lifecycle ([8ca852e](https://github.com/hop-top/pod/commit/8ca852ece26d8995e637322da6e454636fabe8af))
* **cli:** extend pod exec with env/cwd/json and add pod cp verb ([3d9277d](https://github.com/hop-top/pod/commit/3d9277d7a96fa447934dd7b6fc95919894067a35))
* **cli:** machine-grade conformance surface ([9f51de4](https://github.com/hop-top/pod/commit/9f51de4125bbb1beb24801a171e55f72d69d8f3d))
* **cli:** pod secret set/list/rm for declared harness secrets ([9cc9655](https://github.com/hop-top/pod/commit/9cc965526602f8df1d497a7d78169344dfba4443))
* **cli:** register exedev in the adapter registry ([376ff4c](https://github.com/hop-top/pod/commit/376ff4c7afac4d8e5adf5673e047b8af2ba21989))
* **cli:** register sprites in the adapter registry ([b23ca75](https://github.com/hop-top/pod/commit/b23ca7577f07c57b46eb40d7bb5d9bc2d987086c))
* **cli:** report computer-use in show, add launch viewer ([bc80c61](https://github.com/hop-top/pod/commit/bc80c6117eb67578b7088376939afc94e5368df9))
* **cli:** supervisor verbs and opt-in pod lifecycle ([f19cfe6](https://github.com/hop-top/pod/commit/f19cfe6d66371fc11505bc4cd42d164d5d7801bb))
* **computeruse:** display stack provisioning and session state ([e4e8148](https://github.com/hop-top/pod/commit/e4e8148ea0f730c640e6f205d4dfb5801251023e))
* **computeruse:** stamp sessions with their machine, emit viewer events ([1e18921](https://github.com/hop-top/pod/commit/1e18921ee2a911777c73259f54b2d700ee6241c4))
* config subsystem + naming engine ([#3](https://github.com/hop-top/pod/issues/3)) ([49bbb63](https://github.com/hop-top/pod/commit/49bbb6318640c76ecc96e66106bd5e2f489b4d84))
* **config:** computer-use keys and connector resolution ([d37c386](https://github.com/hop-top/pod/commit/d37c38678c971c30b744a8336351448ad54918c6))
* Daytona + E2B adapters ([#4](https://github.com/hop-top/pod/issues/4)) ([f32844e](https://github.com/hop-top/pod/commit/f32844ed3757775febb7596170990de2d27bf8e3))
* dev tool launcher + agent chat ([#10](https://github.com/hop-top/pod/issues/10)) ([2ec914c](https://github.com/hop-top/pod/commit/2ec914ccd5d5884e59df16916d557b0d87d54201))
* **digitalocean:** ssh connector via doctl droplet get ([d2b7633](https://github.com/hop-top/pod/commit/d2b76332c723fe19219918ee0591ed7b6c86ba16))
* Docker adapter with nvidia-container-toolkit ([#11](https://github.com/hop-top/pod/issues/11)) ([095ded0](https://github.com/hop-top/pod/commit/095ded0b303beff33dd7a43a6f30653a65ba6f3b))
* **domain:** computer-use capability on pod spec ([0528423](https://github.com/hop-top/pod/commit/0528423f088b0d4550bdbc42d792bf7c2b112fa8))
* **domain:** register exedev provider ([b6a6cae](https://github.com/hop-top/pod/commit/b6a6caeea71adb7f824c5eabc50baa768da4185e))
* **e2b:** production HTTP client + adapter discovery ([8c0f4b1](https://github.com/hop-top/pod/commit/8c0f4b1c67e6755ebd0cb79aabb7aa0814c6b47d))
* E2E tests, user docs, README/AGENTS.md update ([#9](https://github.com/hop-top/pod/issues/9)) ([c79b69d](https://github.com/hop-top/pod/commit/c79b69df893451782076e228f8c280eef48866d5))
* file sync + port forwarding ([#6](https://github.com/hop-top/pod/issues/6)) ([ae65057](https://github.com/hop-top/pod/commit/ae650573875db2227a34bc6711505663e9c5261b))
* **gcloud:** ssh connector via instances describe ([6b27288](https://github.com/hop-top/pod/commit/6b27288ea9ed542b26dea9744a9caa2b55f79aa7))
* **hetzner:** ssh connector via hcloud server ip ([e0a2794](https://github.com/hop-top/pod/commit/e0a2794b9eda12c7072220dd28b4177e238443d4))
* **launch:** pod-side exec with display environment ([9a4656f](https://github.com/hop-top/pod/commit/9a4656f9a7ee47e210c6069633c807bad25080c6))
* **launch:** run agent harnesses on the pod by default ([2dd9145](https://github.com/hop-top/pod/commit/2dd91457333daae77024b55db4f9f4133d8b091b))
* live resource monitoring (pod top) ([#5](https://github.com/hop-top/pod/issues/5)) ([42d1ca7](https://github.com/hop-top/pod/commit/42d1ca7ed1b99aeb945a43ae864c47ec6a07c95c))
* merge adapter-modal ([d91dc48](https://github.com/hop-top/pod/commit/d91dc48301e5a3bc1ae8aaebd9a42ba58d355c03))
* merge adapter-runloop ([a669ae1](https://github.com/hop-top/pod/commit/a669ae1e5c68321fc4aa8dc0ada29dbdaefd1846))
* merge adapter-runpod ([4a84924](https://github.com/hop-top/pod/commit/4a8492479d429415030661010d8cb3dc08245966))
* merge adapter-sprites ([194b2af](https://github.com/hop-top/pod/commit/194b2afacc7c534d37b545dea341398a7b2100a8))
* **modal:** sandbox adapter over official Go SDK ([cf4c58e](https://github.com/hop-top/pod/commit/cf4c58e0b7f0285f8285dee0e67afc20b679415e))
* **openshell:** add sandbox adapter, SSH/forward connector, and Cedar policy overrides ([4f65783](https://github.com/hop-top/pod/commit/4f65783e35b2e09982fbf162905a52fbd3f208d6))
* pod-domain layer on kit/domain ([#1](https://github.com/hop-top/pod/issues/1)) ([4b9fe1b](https://github.com/hop-top/pod/commit/4b9fe1bea0c6376b4d2a2bd682e462a84d5d522b))
* **runloop:** async exec migration + measured ssh -L port forward ([b068557](https://github.com/hop-top/pod/commit/b068557d31ec4b44a019ed725880d3a4df3452ac))
* **runloop:** devbox adapter with hand-written OpenAPI client ([1ae9c34](https://github.com/hop-top/pod/commit/1ae9c3448d5ca7438ff037765e07fca92051dd53))
* **runpod:** GPU pod adapter over Runpod REST API v2 ([006bda5](https://github.com/hop-top/pod/commit/006bda549f39305da8e0f940bb5db7ad974a2d1f))
* **runtime:** declared harness secrets, harness home prep ([3a5d341](https://github.com/hop-top/pod/commit/3a5d341af21c1725e739c8765ed300628eda0dcf))
* **runtime:** devcontainer runtime on the pod host ([9b57ab6](https://github.com/hop-top/pod/commit/9b57ab601c3c821c033bc0830b8805e5c2d1d473))
* **runtime:** devvm runtime, harness in a devvm VM on the pod host ([28df319](https://github.com/hop-top/pod/commit/28df3199f1fcbcc999db8cb40c526bc4fdec7d84))
* **runtime:** optional per-tool support filter in runtime selection ([c5d2123](https://github.com/hop-top/pod/commit/c5d21231acb06170a2dcd469f6a74e18628b66cf))
* **runtime:** pod-side runtime seam + host runtime ([cf5f1b8](https://github.com/hop-top/pod/commit/cf5f1b85ed0adc73ac3e4cd5788ee459b11cf8b4))
* **runtime:** session api client over the bridged supervisor socket ([ae570e8](https://github.com/hop-top/pod/commit/ae570e8e39aa7435e8f05f6994e54524a06ae37c))
* **runtime:** supervisor bridge over ssh, no socat or curl ([dca34d5](https://github.com/hop-top/pod/commit/dca34d52c388c196681370bb1215061fd55e501f))
* **runtime:** supervisor seam, start/forward/publish ([e75cfd5](https://github.com/hop-top/pod/commit/e75cfd5ead5d85dd4db78481c5256b7fcaf32fd4))
* **showcase:** news-gathering assistant driving the pod display ([c201a53](https://github.com/hop-top/pod/commit/c201a53f2b1a420f2f923d3912320148d1d3ca6c))
* **sprites:** Fly.io Sprites sandbox adapter ([11b590d](https://github.com/hop-top/pod/commit/11b590db8fb2c8df01129372ba37199f8f23fd37))
* SSH-native remote access ([#2](https://github.com/hop-top/pod/issues/2)) ([7172df0](https://github.com/hop-top/pod/commit/7172df08c3a7a516cc1e2ce9d4008b70d1df9717))
* **ssh:** read-only tmux attach for terminal view ([37210b0](https://github.com/hop-top/pod/commit/37210b07d488bb2363ad1d974350e86ec35f81d6))
* **supervisor:** --recreate on supervisor up and start; outdated-image note ([5b5f027](https://github.com/hop-top/pod/commit/5b5f027bad0e1c5ea8ddcd08932c9dbdc11fa4e8))
* **svcreg:** minimal hop service-registry writer ([6ee1f04](https://github.com/hop-top/pod/commit/6ee1f04e1b7115571e21d0459e4f7feb08fcf374))
* **tools:** single-source provider metadata with doc renderer ([7f66e45](https://github.com/hop-top/pod/commit/7f66e45b4f02e4ca64050d21b664149b45b08cf5))
* vLLM model serving ([#7](https://github.com/hop-top/pod/issues/7)) ([c7525d6](https://github.com/hop-top/pod/commit/c7525d6b8b6ea902c3e26db04f941b5250f20545))


### Bug Fixes

* **adapter:** skip host-key prompt on exedev ssh paths ([04fb70c](https://github.com/hop-top/pod/commit/04fb70cd521f5352d9bee987b321d01892bcf9b3))
* **aws:** parse instance id from run-instances output ([05b9e2f](https://github.com/hop-top/pod/commit/05b9e2f4a634ecbc8e7b74d5a7e19eb76b369e2b))
* **cli:** e2b adapter install is config-only ([188aeee](https://github.com/hop-top/pod/commit/188aeee65c195ff0b81b313e369b1e37c9b329f4))
* **cli:** make destroy --force bypass the confirm gate ([084c3a7](https://github.com/hop-top/pod/commit/084c3a74d60ce9aee335f291202b20ce187b6879))
* **cli:** make destroy --force bypass the confirm gate ([c4b7763](https://github.com/hop-top/pod/commit/c4b7763eb747c9ed620bb129e5466f2113e2a563))
* **cli:** point computer-use fix at launch viewer surface ([63af833](https://github.com/hop-top/pod/commit/63af833f3853066c609cc0d96702f6da12e26284))
* **computer-use:** close three documented-but-unimplemented gaps ([66f2712](https://github.com/hop-top/pod/commit/66f2712f617a2452f9eef9be791293ef2569cfaa))
* **computeruse:** correct package hints in preflight envelope ([709579c](https://github.com/hop-top/pod/commit/709579cee8572a011ad9f4b8b77125764be33dc0))
* **computeruse:** gate tunnelling on forwarding, not SSH ([563e0f5](https://github.com/hop-top/pod/commit/563e0f5b14f07155124e23d6e5d0d339c5821174))
* **computeruse:** join background steps without a stray semicolon ([c59bdbb](https://github.com/hop-top/pod/commit/c59bdbb28c6d513a90c3791fdd0eb6b8f3d0ea5b))
* **computeruse:** kill the local forward instead of orphaning it ([aadd30c](https://github.com/hop-top/pod/commit/aadd30c03d243b1ff16ee70ce93b2c2ba7431918))
* **computeruse:** open the viewer without asking for a password ([2a01b6f](https://github.com/hop-top/pod/commit/2a01b6f6ca29531e4850eb52e7ae73a1abae08db))
* **computeruse:** run the display stack over the pod connector ([4ffedbf](https://github.com/hop-top/pod/commit/4ffedbf2e2b2e9e0a1f232ba0a068c6f22e489cf))
* **daytona,skypilot:** daytona no ssh transport, skypilot alias-only ([1c9c77c](https://github.com/hop-top/pod/commit/1c9c77caaf8205890303a21c3af106eee0ac9a1e))
* **daytona:** port adapter to sandbox-centric CLI verbs ([afcf540](https://github.com/hop-top/pod/commit/afcf540dc1b614f3307f285453c47c1c3153b597))
* **daytona:** skip nil options instead of calling them ([044592d](https://github.com/hop-top/pod/commit/044592da6d329662a893391ff7a12067cfaf911d))
* **devvm:** first-run fix names the headless create; recorded transcripts ([acddda3](https://github.com/hop-top/pod/commit/acddda3b5d56af3d4ba275fac12489cadb4f4ba4))
* **digitalocean:** real create path, ssh-ready wait, mapped errors ([3bd1540](https://github.com/hop-top/pod/commit/3bd154085778d8d88f8d57454c72744172c68cbb))
* **docker:** bind the local forward to loopback ([7fcf04f](https://github.com/hop-top/pod/commit/7fcf04fc024322816f12212424ebae34c13f9375))
* **docker:** configure the nvidia runtime only for GPU pods ([fa66cbb](https://github.com/hop-top/pod/commit/fa66cbba1ae4a493be34e464858d216647f34de5))
* **gcloud:** fail cleanly from Connect instead of returning nil,nil ([f3572ba](https://github.com/hop-top/pod/commit/f3572baababbd616c351c33995f20f7adbbf4dd5))
* **gcloud:** resolve instance zone before destroy/start/stop ([61ce124](https://github.com/hop-top/pod/commit/61ce124d93a950fe1b45e99e353907f62035cfeb))
* **gcloud:** thread gcp.project override into mutation verbs ([a46672c](https://github.com/hop-top/pod/commit/a46672c88d8923be0946b33bdcece5dd95beb724))
* **hetzner:** real create path, ssh-ready wait, mapped errors ([3318b64](https://github.com/hop-top/pod/commit/3318b64435fa04f919ac637d4fcc6de20c4b7e0d))
* **image:** harness home mount points 0700 so empty volumes keep the mode ([d9c21e7](https://github.com/hop-top/pod/commit/d9c21e7f67c57d48179da33d05feaa5908dc4e2a))
* **runloop:** SSHConfig carries TLS ProxyCommand ([969257c](https://github.com/hop-top/pod/commit/969257c33fe697ea4a0dc35147848b84e9598b1a))
* **runtime:** read /proc/&lt;pid&gt;/cmdline before ps in SSHBridge.Stop ([9e7f8c8](https://github.com/hop-top/pod/commit/9e7f8c869838818eda4e41e6f9d3c4a01d1c999b))
* **scripts:** build story path list from a glob, not ls ([6b21430](https://github.com/hop-top/pod/commit/6b21430dfd85187ba7c2c9fadb7ffccfcac5f2b5))
* **scripts:** measure F10 for real in the badge pipeline ([6399603](https://github.com/hop-top/pod/commit/6399603b34b7e9abf7417ee03ccd81ce2bcc2589))
* **secret:** devvm refusal names devvm's host-side login commands ([5da4552](https://github.com/hop-top/pod/commit/5da455254471b06575fc9c2a16f4d26b660b1fd2))
* **skypilot:** emit --infra and --disk-size for sky 0.13 ([e9ea5c6](https://github.com/hop-top/pod/commit/e9ea5c6befee20ca19934dd803386032c49ec4c9))
* **sprites:** route around drifted SDK control channel; bound every op ([fdbbc64](https://github.com/hop-top/pod/commit/fdbbc64ec1b904dc3f62ea3b1753d1581019242a))
* **ssh:** alias-only user-less destinations, ProxyCommand in SSHConfig ([1e8232b](https://github.com/hop-top/pod/commit/1e8232b66bdd4d08071823e9225ec6b5768d004c))
* **sshconn:** pin host keys per instance, drop unverified ssh ([5c63d64](https://github.com/hop-top/pod/commit/5c63d642e1daee16cdd81c9f40d4369aeb025c08))
* **sshonly:** register the ssh adapter by giving it a real pinger ([6bd0aff](https://github.com/hop-top/pod/commit/6bd0aff06c30a9aa09d2f4659608875e0eaa11e5))
* **ssh:** pin host keys in runpod, runloop, exedev; drop unverified fallback ([2e8a8e7](https://github.com/hop-top/pod/commit/2e8a8e79c316adc372c66e32b5abe75e45620d5c))

## [Unreleased]

### Added

- OpenShell adapter (`--provider openshell`, `internal/adapter/openshell`):
  CLI shell-out targeting `openshell` `>= v0.1.10` with sandbox
  lifecycle (`create`/`start`/`stop`/`delete`), exec (`--no-tty
  --no-login-shell`), upload/download, loopback port forwarding
  (`forward service --local 127.0.0.1:<port>`), host-key-pinned
  SSH via `sandbox ssh-config` + `ssh-proxy`, Cedar policy
  (`openshell.cedar_policy`, file or mode-0600 temp file),
  explicit provider binding (`openshell.providers`), template/from
  and gateway overrides, and explicit exclusion of OpenShell
  workspace overrides.
- `pod supervisor up --recreate` and `pod start --recreate`: roll a
  supervisor onto the configured harness image. Removes the stopped
  container only (homes, hsd state and secrets volumes stay); a running
  supervisor is refused (exit 4); `--dry-run` shows the container, both
  image ids and the volumes kept; devcontainer only, and
  `pod start --recreate` on a pod without the supervisor is a usage
  error. Without it an existing container is still reused, and an
  outdated one now prints a one-line note (`--quiet` / `--no-hints`
  silence it).
- `pod supervisor up|down|status`: manual control of a pod's session
  supervisor (write, destructive and read tiers; `--dry-run` on up and
  down; `down` gated by `--confirm`; `status --format json`). Reports
  the container image against the configured image (`outdated`).
  The root command cap is now 13.
- Opt-in supervisor lifecycle: `pod create --supervisor` (or
  `supervisor: true` in a spec file, default off) makes `pod start`
  bring the supervisor up after the adapter start, `pod stop` bring it
  down before, and `pod destroy` release its bridge, registry entry and
  token files. `pod show` reports a `supervisor` block for such pods.
  See [docs/pod/supervisor.md](docs/pod/supervisor.md#control).
- `pod secret set|list|rm`: declared harness secrets for the session
  supervisor. Sources: an aps profile secret or a local 0600 file.
  Written into the sandbox over stdin as a root-owned 0600 file under
  the supervisor state volume (write-if-absent, `--rotate` to
  replace); the session spec carries only the path. Env names are
  allowlisted per harness (refused, not dropped). Rotating logins
  (`~/.claude`, `~/.codex/auth.json`, Keychain, pi/opencode auth) are
  refused as sources. The root command cap is now 12.
- Harness home volumes are prepared (uid 1001, mode 0700, no wipe)
  before the supervisor container starts;
  `DevcontainerConfig.VolumePrefix` for test volumes.
  See [docs/pod/supervisor.md](docs/pod/supervisor.md#credentials).
- Session supervisor seam (`internal/runtime`): start the hsd
  supervisor in a devcontainer (devvm wired, unverified; host only
  with an explicit insecure flag), wait for ready, mint a token to a
  0600 file, bridge its socket over SSH (a detached pod helper runs
  `ssh <host> <hsd bridge>` per connection; no socat, curl or `ssh -L`
  on the pod host) to a 0600 local socket and publish/remove a hop
  service-registry entry (`internal/svcreg`).
  See [docs/pod/supervisor.md](docs/pod/supervisor.md).
- Harness image: supervisor binary (readiness via `hsd ready`, no
  socat), harness account uid 1001, root-only
  `/var/lib/hsd`; `POD_HSD_SRC` points the image build at an hsd
  checkout on the pod host.

- `--note|-n` flag on every state-changing pod subcommand
  (`create`, `destroy`, `stop`, `start`). The value is plumbed
  into ctx via `policy.ContextAttrsKey` so the runtime policy
  engine can read it during pre-event veto.
- `kit/runtime/policy` adoption: pod constructs a single
  in-memory `kit/runtime/bus` per process, attaches it to
  `domain.Service` as the publisher, and subscribes a
  policy.Engine on the veto-able pre-* topics. Default rules:
  - `delete-requires-note` — every pod destroy needs `--note`.
  - `delete-prod-vm-requires-admin` — pods tagged `prod` can only
    be deleted by `principal.role == "admin"`.
  - `cross-region-launch-requires-note` — `pod create --region`
    needs `--note` for the audit trail.
  Default policy file: `$XDG_CONFIG_HOME/pod/policies.yaml`,
  override with `POD_POLICY_FILE`.
- `--region` and repeatable `--tag` flags on `pod create` plus
  `region:` / `tags:` keys in `pod.yaml`. Surfaces in CEL as
  `resource.fields.Spec.Region` and `resource.fields.Spec.Tags`
  for region-gating and prod-VM-protection rules.
- `docs/pod/policies.md` — policy authoring reference, anatomy,
  worked examples (region allow-list, role gating, prod-VM stop
  guard), context vocabulary, exit codes, troubleshooting.
- `docs/pod/policy-migration.md` — ops-facing guide for CI workflow
  updates: `KIT_POLICY_ROLE=cibot`, exception authoring, override
  recipes, incident bypass.
- `docs/pod/cli-reference.md` — per-subcommand flag tables
  including the new `--note` rows.

### Fixed

- Upgrade path of a pod on an older harness image documented
  ([docs/pod/supervisor.md](docs/pod/supervisor.md#upgrading-to-a-new-harness-image)):
  homes from the old image (uid 1000, 0755, nested content) end up
  1001:1001 0700 with content and secrets intact; the supervisor
  container keeps its image until it is removed and started again.
  Covered by an upgrade e2e (`supervisor_e2e` tag).

- DigitalOcean and Hetzner `Create`: current defaults (droplet
  `ubuntu-24-04-x64` / `s-2vcpu-4gb`, server `ubuntu-24.04` / `cx23`
  instead of removed `cx11`/`cx21`; size from CPU/RAM via real slug
  tables), a required `do.ssh_keys` / `hetzner.ssh_keys` with a clear
  error, return only once the VM is ssh-reachable (bounded by
  `*.ready_timeout`, default 5m, cancel-aware, host key pinned; an
  unreachable VM is destroyed), the new id parsed from JSON output
  (it was empty), CLI failures mapped to errors with the provider
  message and a suggested fix, and `Destroy` treating an already-gone
  VM as success.

### Security

- Runloop, Runpod and exe.dev connectors pin SSH host keys per
  instance (trust-on-first-use, `accept-new`) in
  `<state>/ssh/known_hosts/<provider>-<id>` instead of disabling
  host-key checking; a changed key is refused, with the pin file
  named in the error. Destroy (and Runpod stop, which wipes the
  sshd key) deletes the pin after the provider call succeeds.
  exe.dev scp previously carried no host-key options at all.
- The unverified `StrictHostKeyChecking=no` /
  `UserKnownHostsFile=/dev/null` fallback is removed: an
  `SSHConfig` without a pin (SSH-only, SkyPilot alias) adds no
  host-key options, so the user's known_hosts and ssh config
  apply. Generated ssh_config entries no longer write them.

### Changed

- `LifecycleRepository.Update` now dispatches `adapter.Stop`
  / `adapter.Start` on a state-delta (Status flip), so policy
  guards on `kit.runtime.entity.pre_persisted` apply uniformly
  across Create, Delete, Stop, and Start. `internal/cli/stop.go`
  and `internal/cli/start.go` no longer call the adapter directly;
  they flip Status and rely on `Service.Update`.
- Pod CLI exit code 4 reserved for policy denials. Other failures
  continue to exit 1. The numeric code mirrors HTTP 409.

### Note for operators

Default policies block destructive commands without `--note` and
prod-VM deletes for non-admin roles. See
[docs/pod/policy-migration.md](docs/pod/policy-migration.md) for
recipes covering CI workflows, exception authoring, and incident
bypass. Existing CI pipelines that call `pod destroy` MUST add
`--note` and either run as `KIT_POLICY_ROLE=admin` (humans) or
`KIT_POLICY_ROLE=cibot` (with a custom rule that allow-lists the
cibot role).
