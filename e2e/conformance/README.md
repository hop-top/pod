# Conformance grading (12fcc service tier)

Scenario library, recorded cassettes, and captured verdicts for the
service-graded factors of the 12-Factor AI-CLI conformance contract:
F3 Structured I/O, F4 Corrective Error Model, F5 Explicit Contracts,
F6 Previewability, F7 Idempotency, F8 State Transparency, and F11
Exit Code Semantics. The story-graded factors (F1, F2, F9, F12) and
leak scanning (F10) are covered by the `12fcc` workflow over
`e2e/stories/`.

## Layout

```text
scenarios/pod/<id>/1.0.0/scenario.yaml   graded rubric, one per scenario
stories/<id>.yaml                        user story each scenario is bound to
cassettes/<id>/                          captures from real binary runs
  manifest.yaml                          upload manifest (story hash, steps)
  story.yaml                             byte-exact copy of the story
  steps/<step-id>/result.json            exit code + duration as observed
  steps/<step-id>/stdout.txt             stdout as observed
  steps/<step-id>/stderr.txt             stderr as observed
verdicts/<id>.json                       grading service verdict, tier 3
```

Cassettes are recorded, never authored: every stdout/stderr byte and
exit code comes from executing the actual binary via `kit conformance
harness record`. Scenarios encode the spec-correct expectation even
where current behavior violates it — a failing verdict is the honest
outcome, not a broken pipeline. Re-records churn only `recorded_at`,
`binary_version`, and `duration_ms`; captures are byte-stable.

Each scenario runs in its own throwaway work dir with `HOME` and all
four XDG roots pointed inside it and `POD_*` / `KIT_*` env scrubbed,
so the pod state database a scenario writes never leaks between
scenarios or into the developer's real data.

### Why there is no `pod status` scenario

`pod status` is pod's richest state-transparency surface, but kit's
profile section reports the invoking account via `user.Current()`,
which reads the OS user database and ignores `USER`/`LOGNAME`. Its
stdout therefore cannot be captured into a committed cassette without
baking the recording host's account name into the repo. State
transparency is instead graded through `pod-state-inspection`, which
asserts on pod's own derived state (minted id, resolved provider,
lifecycle status, normalized GPU shape) — all host-independent.

## Re-running

Record fresh cassettes (builds the binary, isolates a work dir per
scenario, runs every scenario step as a real subprocess):

```sh
KIT_BIN=/path/to/kit scripts/12fcc-record.sh
```

Grade them against a locally served scenario library (requires a
`kit` binary that ships the `conformance` command group; point
`KIT_BIN` at one built from `hop.top/kit` `cmd/kit`):

```sh
KIT_BIN=/path/to/kit scripts/12fcc-grade.sh
```

The grade script boots `kit conformance svc serve` on a loopback port
with `--scenarios-root e2e/conformance`, mints a `grade:pod` token
into a throwaway claims DB, uploads every cassette at tier 3,
rewrites `verdicts/`, and prints per-scenario verdicts plus a
per-factor rollup. Grading is measurement, not a gate: the script
only fails when a cassette cannot be graded at all. Set `STRICT=1` to
also fail on `fail` verdicts.

## Badge

`.12fc.json` at the repo root — the shields.io endpoint behind the
README badge — is committed and is the source of truth for all 12
factors. CI never rewrites it: the `12fcc` workflow can only run the
story and leak leaves (F1, F2, F9, F10, F12), and the badge verdict
counts measured factors only, so a CI refresh would degrade the
truthful `12/12 pass` badge to a `5/5 pass` one. The workflow keeps
its badge commit disabled until a released `kit` can genuinely grade
cassettes in CI; the enable checklist lives in
`.github/workflows/12fcc.yaml`.

Refresh the badge locally, from measurements only:

```sh
KIT_BIN=/path/to/kit scripts/12fcc-record.sh   # re-record from the real binary
KIT_BIN=/path/to/kit scripts/12fcc-grade.sh    # tier-3 verdicts into verdicts/
KIT_BIN=/path/to/kit scripts/12fcc-badge.sh    # verify leaves + verdicts -> .12fc.json
```

Commit the resulting `.12fc.json` diff together with the re-recorded
cassettes and verdicts.

## Current verdicts

As of the captures in `cassettes/` (see `verdicts/` for full facets):

| Scenario | Verdict | Factors |
|---|---|---|
| `capabilities-surface` | pass | F1 F5 F11 |
| `computer-use-capability` | pass | F3 F4 F5 F6 F8 F11 |
| `create-conflict` | pass | F4 F7 F11 |
| `create-preview` | pass | F3 F6 F11 |
| `error-envelope-correction` | pass | F4 F11 |
| `pod-state-inspection` | pass | F3 F8 F11 |
| `use-idempotent` | pass | F7 F8 F11 |

Factor rollup: every graded factor (F1, F3, F4, F5, F6, F7, F8, F11)
passes. The behaviors that carry the verdicts:

- **F1/F5** — `pod capabilities` serves the machine-readable command
  surface built on kit's toolspec walker (side-effect and idempotency
  contracts per leaf); formats outside the declared registry are
  refused loudly rather than coerced.
- **F3** — read leaves render one JSON document on stdout; an empty
  listing is an empty array, not prose; field types are stable
  (`gpu_count` is always a number).
- **F4** — error envelopes carry `code` + `suggested_fix`: a missing
  pod echoes the failing name and names `pod ps`; usage rejections
  point at the failing leaf's own `--help`. A capability request the
  provider cannot carry is refused before anything is provisioned,
  echoing the provider at fault and naming the read-only fallback
  (`pod launch viewer --terminal`); a viewer opened on a capable pod
  with no live display stack names `pod start <name>`.
- **F5** — refusals state the limit that produced them (`e2b`
  sandboxes expose no port forwarding), so a caller can branch on the
  constraint rather than retrying blindly.
- **F6** — `create --dry-run` returns a structured plan naming the
  target pod and the single create effect, and applies nothing — the
  follow-up listing stays empty. Previewing a `--computer-use` create
  is equally inert.
- **F7** — the reissued `use` converges (clean exits both times, same
  active pod); the reissued `create` is refused as a conflict and
  leaves exactly one pod behind.
- **F8** — derived state (minted id, resolved provider, lifecycle
  status, active context, negotiated `computer_use` capability) is
  inspectable as typed fields, and the create, detail, and listing
  views agree.
- **F11** — the process honors envelope-declared exit codes and the
  kit exit-class table (USAGE=2, NOT_FOUND=3, CONFLICT=4); unknown
  commands are usage errors instead of help + exit 0.

If a regression re-introduces a defect, re-record and re-grade; the
scenario library encodes the spec-correct expectation, so the verdict
flips without rubric changes.
