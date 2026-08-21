# US-0121 — GUI Screenshare

**ID**: US-0121
**Feature**: SSH & Remote Access
**Persona**: [Power-User Dev](../personas/individuals/power-user-dev.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P1

## Story

As a Power-User Developer, I want to watch my agent's GUI screen
on a pod from my browser so that I can see what it is doing
without interrupting it.

## Acceptance Scenarios

1. **Given** an agent is running on pod `my-rig`,
   **When** I run `pod share my-rig`,
   **Then** the display stack starts on the pod, the noVNC port
   is SSH-forwarded, and my browser opens
   `http://localhost:<port>/vnc.html` view-only.

2. **Given** `my-rig` is the active pod (`pod use my-rig`),
   **When** I run `pod share`,
   **Then** the pod auto-resolves.

3. **Given** any share,
   **When** I run `pod share my-rig --no-open`,
   **Then** the local URL is printed instead of opening a browser.

4. **Given** local port 6080 is busy,
   **When** I run `pod share my-rig --port 6090`,
   **Then** the forward binds 6090 and the URL uses it.

5. **Given** pod runs on an adapter without GUI support (e.g.
   ephemeral sandbox),
   **When** I run `pod share`,
   **Then** error: GUI screenshare not supported on this
   adapter; suggests `--terminal`.

## Tests

### E2E

- `tests/e2e/share_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/share/share_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Display stack + forward + browser | — | Planned |
| 2 | Auto-resolve active pod | — | Planned |
| 3 | `--no-open` prints URL | — | Planned |
| 4 | `--port` override | — | Planned |
| 5 | Unsupported adapter error | — | Planned |
