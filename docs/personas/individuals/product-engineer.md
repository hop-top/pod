# Persona: Product Engineer (AI-Native App Builder)

**Primary Role:** Engineer building an AI-native application who
needs a private, high-performance, OpenAI-compatible API endpoint
cheaper and faster than managed providers.

---

## Goals

- Stand up a private model endpoint for app development.
- Use familiar tools (Claude Code, Cursor, VS Code) against
  the pod's model.
- Iterate fast: deploy model, code against it, redeploy.
- Keep costs predictable — own hardware hours, not per-token.

---

## Interaction Pattern

### Setup + code

```bash
pod create --provider runpod --gpus H100:2
pod model serve Qwen2.5-Coder-32B
pod launch cursor --model Qwen2.5-Coder-32B
# or
pod launch claude --model Qwen2.5-Coder-32B
```

### Integration testing

```bash
pod model serve Qwen2.5-Coder-32B
# use endpoint in app's .env
# OPENAI_BASE_URL=http://localhost:8741/v1
pod exec my-pod "cd /workspace && npm test"
```

### File sync for local dev

```bash
pod sync my-pod watch ./src /workspace/src
```

---

## Key Pain Points

- Managed API providers (OpenAI, Anthropic) cost too much at
  dev-loop volume.
- Setting up vLLM + SSH tunnel + IDE connection is 5+ manual
  steps each time.
- Port forwarding breaks on reconnect; IDE loses connection.
- No single command to "open my editor connected to this model."

---

## Success Metrics

- `pod launch cursor` opens IDE with model connection in < 30s.
- OpenAI-compatible endpoint works as drop-in for existing code.
- File sync keeps local and remote in parity without manual scp.

---

## User Stories

- [[US-0101]](../../stories/US-0101-create-pod.md)
- [[US-0102]](../../stories/US-0102-destroy-pod.md)
- [[US-0103]](../../stories/US-0103-list-pods.md)
- [[US-0106]](../../stories/US-0106-ssh-connect.md)
- [[US-0107]](../../stories/US-0107-exec-command.md)
- [[US-0108]](../../stories/US-0108-serve-model.md)
- [[US-0109]](../../stories/US-0109-model-templates.md)
- [[US-0115]](../../stories/US-0115-resource-inspection.md)
- [[US-0117]](../../stories/US-0117-persistent-sessions.md)
- [[US-0118]](../../stories/US-0118-env-sync.md)
- [[US-0201]](../../stories/US-0201-launch-local-agent.md)
- [[US-0202]](../../stories/US-0202-launch-remote-ide.md)
- [[US-0203]](../../stories/US-0203-launch-dry-run.md)
- [[US-0204]](../../stories/US-0204-snippet-generation.md)
- [[US-0301]](../../stories/US-0301-file-sync-push.md)
- [[US-0302]](../../stories/US-0302-file-sync-pull.md)
- [[US-0303]](../../stories/US-0303-file-sync-watch.md)
- [[US-0304]](../../stories/US-0304-port-forwarding.md)
- [[US-0305]](../../stories/US-0305-auto-port-detection.md)

---

## Collaboration with Other Personas

- **AI Researcher:** shares provisioning workflow; engineer focuses
  on integration, researcher on evaluation.
- **Infrastructure Specialist:** engineer consumes pods; specialist
  ensures fleet efficiency.
