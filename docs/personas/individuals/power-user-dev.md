# Persona: Power-User Developer (YOLO Dev)

**Primary Role:** Developer who wants to chat with 400B+ parameter
models or use a specialized coding agent with their own keys and
private codebase context.

---

## Goals

- Deploy large models (DeepSeek-V3, Llama 405B) on own hardware.
- Use local AI coding tools (Claude Code, Codex, OpenCode) against
  self-hosted models.
- Pass raw vLLM flags for low-level tuning.
- Chat with deployed models with local codebase context.

---

## Interaction Pattern

### Large model deploy

```bash
pod create --provider lambda --gpus H100:8
pod model serve DeepSeek-V3-685B --gpus 8
pod launch claude --model DeepSeek-V3-685B
```

### Raw vLLM tuning

```bash
pod model serve Qwen2.5-Coder-32B -- \
    --max-num-batched-tokens 4096 \
    --enable-prefix-caching \
    --quantization fp8
```

### Agent chat with codebase

```bash
pod agent my-pod --model DeepSeek-V3-685B --context ./src
```

---

## Key Pain Points

- Large models need 8+ GPUs; manual tensor-parallel setup is
  error-prone.
- No tool combines "deploy model" + "point my AI editor at it."
- Raw vLLM flags needed but hard to combine with pod lifecycle.
- Codebase-aware chat requires manual context pipeline setup.

---

## Success Metrics

- 8-GPU tensor-parallel deploy with one command.
- `pod launch claude` connects to self-hosted model in < 10s.
- Raw vLLM passthrough works without pod abstractions breaking.
- `pod agent` indexes local codebase and chats coherently.

---

## User Stories

- [[US-0101]](../../stories/US-0101-create-pod.md)
- [[US-0102]](../../stories/US-0102-destroy-pod.md)
- [[US-0108]](../../stories/US-0108-serve-model.md)
- [[US-0109]](../../stories/US-0109-model-templates.md)
- [[US-0110]](../../stories/US-0110-model-memory-split.md)
- [[US-0111]](../../stories/US-0111-model-context-scaling.md)
- [[US-0119]](../../stories/US-0119-vllm-passthrough.md)
- [[US-0120]](../../stories/US-0120-gpu-selection.md)
- [[US-0201]](../../stories/US-0201-launch-local-agent.md)
- [[US-0203]](../../stories/US-0203-launch-dry-run.md)
- [[US-0501]](../../stories/US-0501-agent-chat.md)
- [[US-0502]](../../stories/US-0502-agent-codebase-context.md)
- [[US-0406]](../../stories/US-0406-hardware-validation.md)

---

## Collaboration with Other Personas

- **AI Researcher:** overlaps on large model deploy; power user
  focuses on coding integration, researcher on benchmarks.
- **Product Engineer:** shares `pod launch` workflow; power user
  pushes hardware limits further.
