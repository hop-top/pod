# Persona: Infrastructure Specialist (GPU Fleet Manager)

**Primary Role:** Responsible for managing a fleet of GPU pods,
ensuring hardware resources (VRAM, GPUs) are utilized efficiently
across multiple running models and users.

---

## Goals

- Visibility into all pods across providers and regions.
- Monitor GPU utilization and cost across the fleet.
- Standardize pod naming, config, and lifecycle across the team.
- Enforce resource limits and prevent waste.

---

## Interaction Pattern

### Fleet overview

```bash
pod ps --all --format wide
pod top my-pod --watch
pod show my-pod -r
```

### Standardized provisioning

```bash
pod config set pod.name.dict nato
pod config set pod.name.fmt "%name%-%provider%-%region%"
pod create -f specs/prod-h100x8.yaml
```

### Cleanup

```bash
pod model stop --all
pod destroy old-pod --keep-storage
pod ps --all   # verify fleet state
```

---

## Key Pain Points

- No unified view across RunPod, Lambda, AWS GPU instances.
- Each provider has different dashboards, naming, and APIs.
- Researchers forget to stop pods; GPU hours wasted.
- No standard naming makes it hard to identify pod purpose.

---

## Success Metrics

- `pod ps` shows all pods across all providers in one view.
- GPU utilization visible without SSH-ing into each pod.
- Naming convention enforced fleet-wide via config.
- Idle pods identifiable from `pod top` in < 30s.

---

## User Stories

- [[US-0101]](../../stories/US-0101-create-pod.md)
- [[US-0102]](../../stories/US-0102-destroy-pod.md)
- [[US-0103]](../../stories/US-0103-list-pods.md)
- [[US-0104]](../../stories/US-0104-start-stop-pod.md)
- [[US-0105]](../../stories/US-0105-switch-pod.md)
- [[US-0112]](../../stories/US-0112-model-status.md)
- [[US-0114]](../../stories/US-0114-model-stop.md)
- [[US-0115]](../../stories/US-0115-resource-inspection.md)
- [[US-0116]](../../stories/US-0116-live-utilization.md)
- [[US-0401]](../../stories/US-0401-config-init.md)
- [[US-0402]](../../stories/US-0402-config-get-set.md)
- [[US-0403]](../../stories/US-0403-config-dict-management.md)
- [[US-0404]](../../stories/US-0404-naming-format.md)
- [[US-0405]](../../stories/US-0405-spec-file-create.md)
- [[US-0406]](../../stories/US-0406-hardware-validation.md)
- [[US-0407]](../../stories/US-0407-vllm-build-selection.md)
- [[US-0408]](../../stories/US-0408-storage-management.md)

---

## Collaboration with Other Personas

- **AI Researcher:** primary consumer of pods this persona manages.
- **Product Engineer:** secondary consumer; needs stable endpoints.
- **Power-User Developer:** may self-serve but specialist oversees
  fleet-wide resource allocation.
