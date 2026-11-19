# aws emulator tests

The aws adapter shells out to the `aws` CLI. Its unit tests use a fake
runner; the emulator tests run the real CLI against
[aws-emulator](https://github.com/aws/aws-emulator) 1.0.523, an
in-memory AWS API on local HTTPS. No AWS account, no credentials, no
cloud resources.

Covered: Create (image from the Amazon Linux SSM parameter, instance
type override), instance-id parse, Connect address resolution, Stop,
Start, Destroy.

Not covered, because the emulator does not implement them:
`ModifyInstanceCpuOptions` (501) and `NestedVirtualization` (accepted on
any type, never echoed in `CpuOptions`). Only Amazon Linux public SSM
parameters exist; there are no Canonical Ubuntu paths.

## Run

```sh
make test-aws-emulator
```

Build tag `aws_emulator_e2e`. The harness is
`internal/adapter/aws/awsemu`; the test is
`internal/adapter/aws/emulator_e2e_test.go`.

Backend, chosen automatically (force with `AWSEMU_MODE=native|docker`);
the test skips when neither works:

| Backend | Needs | How |
|---|---|---|
| native | `aws-emulator` and `aws` on `PATH` | emulator on a free `127.0.0.1` port, CLI on the host |
| docker | a reachable Docker daemon | builds `pod-emu-test:1.0.523` once; CLI runs inside the container via `docker exec`, container has `--network none` and no published port |

The vendor publishes no image. The harness builds one from the embedded
`internal/adapter/aws/awsemu/Dockerfile` (Amazon Linux 2023, emulator
rpm, `awscli-2`), so the first run needs network. A remote daemon works:
`DOCKER_HOST=ssh://host make test-aws-emulator`.

Cleanup: containers are named `pod-emu-test-<pid>-<n>` and removed by
exact name when the test ends. The image stays as a cache; remove it
with `docker rmi pod-emu-test:1.0.523`.

## CI

`.github/workflows/aws-emulator.yaml` installs the pinned Linux package
and runs the same target (native backend). Package URLs:
`https://downloads.aws.com/aws-emulator/packages/aws-emulator/LTS/aws-emulator-1.0.523-1-<x86_64|aarch64>.rpm`
and the matching `.deb`.

## Safety

- Telemetry is off twice: `--telemetry off` and `EMULATOR_TELEMETRY=off`.
- The aws CLI environment is built from scratch. Every `AWS_*` variable
  of the caller is dropped; the CLI gets only the emulator's endpoint,
  credentials file, config file and CA bundle.
- The test process gets an empty `HOME` and no `AWS_*` variables.
