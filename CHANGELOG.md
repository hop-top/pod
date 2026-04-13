# Changelog

All notable changes to this project will be documented in
this file.

The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [0.1.0] - 2026-04-13

### Added

- Pod domain layer on kit/domain (Entity, Repository[T],
  Service[T], StateMachine)
- 5 adapters: SkyPilot, SSH-only, Mock, Daytona, E2B
- Connector interface for transport abstraction
- CLI scaffold with 7 lifecycle commands + adapter management
- SSH-native remote access (dotfiles, tmux, port-forward,
  config)
- File sync (push/pull/watch) and port forwarding with
  auto-detect
- vLLM model serving with known-model registry + hardware
  validation
- Live resource monitoring (GPU/CPU/memory/disk/network)
- Config subsystem with 7 built-in naming dictionaries
- 19 naming format tokens
- Auto-install prompt for missing adapter binaries
