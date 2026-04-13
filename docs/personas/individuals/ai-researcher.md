# Persona: AI Researcher (Lean GPU User)

**Primary Role:** Researcher who benchmarks open-source models
(Qwen, DeepSeek, GLM) on rented GPU hardware without Kubernetes
or complex orchestration overhead.

---

## Goals

- Provision GPU pods on any provider with one command.
- Deploy models with best-tested defaults; tune when needed.
- Keep work alive across SSH disconnects.
- Minimize time from "I need GPUs" to "model is serving."

---

## Interaction Pattern

### Provision + deploy

```bash
pod create --provider lambda --gpus H100:4
pod model serve Qwen2.5-Coder-32B --context 128k
```

### Benchmark workflow

```bash
pod model serve ModelA --memory 50%
pod model serve ModelB --memory 50%
pod launch claude --model ModelA
# run evals, switch models, compare
```

### End of day

```bash
pod model stop --all
pod stop my-pod          # pause, not destroy
pod start my-pod         # resume tomorrow
```

---

## Key Pain Points

- SkyPilot YAML is verbose for simple "give me GPUs + serve model."
- vLLM flags differ per model; hard to remember best configs.
- SSH sessions die on disconnect; restart cost is high.
- Switching between providers means relearning each dashboard.

---

## Success Metrics

- Time from `pod create` to model serving < 10 min.
- Zero lost work from SSH disconnects.
- Model deploy with zero vLLM flag research for known models.

---

## User Stories

- [[US-0101]](../../stories/US-0101-create-pod.md)
- [[US-0102]](../../stories/US-0102-destroy-pod.md)
- [[US-0103]](../../stories/US-0103-list-pods.md)
- [[US-0104]](../../stories/US-0104-start-stop-pod.md)
- [[US-0105]](../../stories/US-0105-switch-pod.md)
- [[US-0106]](../../stories/US-0106-ssh-connect.md)
- [[US-0107]](../../stories/US-0107-exec-command.md)
- [[US-0108]](../../stories/US-0108-serve-model.md)
- [[US-0109]](../../stories/US-0109-model-templates.md)
- [[US-0110]](../../stories/US-0110-model-memory-split.md)
- [[US-0111]](../../stories/US-0111-model-context-scaling.md)
- [[US-0112]](../../stories/US-0112-model-status.md)
- [[US-0113]](../../stories/US-0113-model-logs.md)
- [[US-0114]](../../stories/US-0114-model-stop.md)
- [[US-0115]](../../stories/US-0115-resource-inspection.md)
- [[US-0116]](../../stories/US-0116-live-utilization.md)
- [[US-0117]](../../stories/US-0117-persistent-sessions.md)
- [[US-0118]](../../stories/US-0118-env-sync.md)

---

## Collaboration with Other Personas

- **Product Engineer:** shares provisioning + model deploy workflow;
  researcher focuses on benchmarking, engineer on integration.
- **Infrastructure Specialist:** researcher is the primary consumer
  of pods the specialist manages.
