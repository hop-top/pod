# Model Serving

Pod deploys models via vLLM with best-tested defaults for
known model families. The model registry resolves HuggingFace
model IDs to pre-configured templates with validated GPU
requirements, context sizes, and vLLM flags.

## Quick start

```bash
pod model serve Qwen/Qwen2.5-Coder-32B-Instruct
```

Check status:

```bash
pod model ps
```

View logs:

```bash
pod model logs <instance-id>
pod model logs <instance-id> --follow
```

Stop a model:

```bash
pod model stop <instance-id>
pod model stop --all
```

## Known templates

Pod ships with templates for tested model families. When a
model ID matches a template pattern, pod applies the template's
GPU requirements, context size, and extra vLLM args.

| Template        | Pattern          | GPUs | VRAM/GPU | Context | Tool calling |
|-----------------|------------------|------|----------|---------|--------------|
| qwen-coder-32b  | `*Qwen*Coder*32B*` | 2  | 80 GB    | 32768   | Yes (hermes) |
| qwen-coder-7b   | `*Qwen*Coder*7B*`  | 1  | 24 GB    | 32768   | Yes (hermes) |
| glm-4.5-9b      | `*GLM*9B*`         | 1  | 24 GB    | 8192    | No           |
| deepseek-v3     | `*DeepSeek*V3*`    | 8  | 80 GB    | 16384   | No           |

Unrecognized models fall back to the generic template:
1 GPU, 24 GB VRAM, 4096 context, no extra args.

Pattern matching is case-insensitive and works across path
separators (e.g. `Qwen/Qwen2.5-Coder-32B-Instruct` matches
`*Qwen*Coder*32B*`).

## Hardware requirements

### Per template

| Template       | Min hardware                        |
|----------------|-------------------------------------|
| qwen-coder-32b | 2x GPU with 80 GB VRAM each (A100) |
| qwen-coder-7b  | 1x GPU with 24 GB VRAM (A10, L4)   |
| glm-4.5-9b     | 1x GPU with 24 GB VRAM (A10, L4)   |
| deepseek-v3    | 8x GPU with 80 GB VRAM each (8xA100/H100) |

Pod validates hardware before launching. If the pod's GPU
spec doesn't meet the template's minimum, you get a clear
error:

```text
hardware error: need 2 GPU(s) with 80 GB VRAM each,
pod has 1x A10 (24 GB)
```

### Memory overcommit protection

Pod tracks GPU memory allocation across all model instances
on a pod. If total allocated memory would exceed 100%, the
serve request is rejected:

```text
hardware error: memory overcommit — 60% allocated +
50% requested = 110% (max 100%)
```

## Custom GPU count

Override the template's default GPU count:

```bash
pod model serve Qwen/Qwen2.5-Coder-32B-Instruct \
  --gpus 4
```

## Custom vLLM args

Pass extra arguments to vLLM after `--`:

```bash
pod model serve Qwen/Qwen2.5-Coder-32B-Instruct \
  -- --dtype float16 --enforce-eager
```

These are appended to the generated vLLM command line after
the template's built-in extra args.

## Multi-model memory splitting

Run multiple models on the same pod by allocating a fraction
of GPU memory to each:

```bash
# First model: 60% of GPU memory
pod model serve Qwen/Qwen2.5-Coder-32B-Instruct \
  --memory 60

# Second model: 40% of GPU memory
pod model serve Qwen/Qwen2.5-Coder-7B-Instruct \
  --memory 40
```

Pod tracks memory allocation per pod. Each model gets
`--gpu-memory-utilization` set to its fraction (e.g. `0.60`).

View all running instances and their memory allocation:

```bash
pod model ps
```

## Custom context size

Override the template's default context window:

```bash
pod model serve Qwen/Qwen2.5-Coder-32B-Instruct \
  --ctx 16384
```

## Connection snippets

After serving a model, pod generates connection examples.
Each instance gets a unique port and API key.

### curl

```bash
curl http://localhost:8000/v1/chat/completions \
  -H "Authorization: Bearer sk-pod-<key>" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "Qwen/Qwen2.5-Coder-32B-Instruct",
    "messages": [
      {"role": "user", "content": "hello"}
    ]
  }'
```

### Python (OpenAI SDK)

```python
from openai import OpenAI

client = OpenAI(
    base_url="http://localhost:8000/v1",
    api_key="sk-pod-<key>",
)
resp = client.chat.completions.create(
    model="Qwen/Qwen2.5-Coder-32B-Instruct",
    messages=[{"role": "user", "content": "hello"}],
)
print(resp.choices[0].message.content)
```

### OpenAI-compatible environment variables

```bash
export OPENAI_API_BASE=http://localhost:8000/v1
export OPENAI_API_KEY=sk-pod-<key>
export MODEL=Qwen/Qwen2.5-Coder-32B-Instruct
```

These work with any OpenAI-compatible tool or SDK.

## Troubleshooting

### Port conflicts

Each model instance gets a sequential port starting at 8000.
If a port is in use, check running instances:

```bash
pod model ps
```

Stop unused instances to free ports:

```bash
pod model stop <instance-id>
```

### Out of memory (OOM)

Symptoms: model process crashes shortly after starting.

Fixes:

- Use `--memory` to reduce GPU memory fraction
- Reduce context size with `--ctx`
- Use a smaller model (7B instead of 32B)
- Check total allocation with `pod model ps`

### Slow startup

vLLM model loading can take 2-5 minutes for large models.
Pod waits up to 5 minutes for the readiness marker. Check
progress with:

```bash
pod model logs <instance-id> --follow
```

### Model not found

vLLM downloads models from HuggingFace on first use. Ensure:

- The model ID is valid (check on huggingface.co)
- The pod has internet access
- HuggingFace credentials are configured if the model is
  gated (set `HF_TOKEN` on the remote machine)
