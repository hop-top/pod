# Pod CLI — Story Samples

Each user story as a concrete terminal session.

---

## 1. Provisioning & Pod Lifecycle

### 1.1 Initial Setup

```bash
$ pod create --provider runpod --gpus H100:2 --storage /mnt/models
Creating pod quiet-raven on RunPod...
  GPUs:    2x H100 (CUDA 12.4 detected)
  Image:   ubuntu-22.04-cuda-12.4
  Storage: /mnt/models (NFS attached)
  vLLM:    release (v0.8.1)

Installing drivers and dependencies... done (3m 12s)
Pod quiet-raven is ready.

$ pod use quiet-raven
Active pod: quiet-raven
```

### 1.2 Hardware-Aware Installation

```bash
$ pod create --provider lambda --gpus A100:4
Creating pod brave-falcon on Lambda...
  GPUs:    4x A100 (CUDA 12.2 detected)
  Image:   ubuntu-22.04-cuda-12.2
  vLLM:    release (v0.8.1)

Installing CUDA 12.2 toolkit... done
Installing vLLM (release, cu122)... done
Pod brave-falcon is ready.
```

### 1.3 Storage Management

```bash
$ pod create --provider runpod --gpus H100:1 --storage nfs://10.0.0.5:/models
Creating pod sharp-lynx on RunPod...
  Storage: nfs://10.0.0.5:/models → /mnt/models

Mounting NFS share... done
Pod sharp-lynx is ready.

$ pod exec sharp-lynx "ls /mnt/models"
Qwen2.5-Coder-32B/
DeepSeek-V3/
GLM-4.5-9B/
```

### 1.4 Specialized Build Selection

```bash
$ pod create --provider runpod --gpus H100:2 --vllm-build nightly
Creating pod calm-otter on RunPod...
  vLLM:    nightly (2026-04-13, FP8 support)

Pod calm-otter is ready.

# Or via config for all future pods
$ pod config set vllm.build gpt-oss
$ pod create --gpus H100:4
Creating pod iron-wolf on RunPod...
  vLLM:    gpt-oss (TRT-LLM attention)

Pod iron-wolf is ready.
```

### 1.5 Pod Switching

```bash
$ pod ps
NAME           PROVIDER   GPUS       STATUS    AGE
quiet-raven    runpod     2x H100    running   2h
brave-falcon   lambda     4x A100    running   45m
sharp-lynx     runpod     1x H100    stopped   1d

$ pod use brave-falcon
Active pod: brave-falcon

$ pod use
Active pod: brave-falcon
```

### 1.6 Cleanup

```bash
$ pod destroy sharp-lynx
Destroy pod sharp-lynx? This removes all local config and
terminates the remote instance. [y/N] y

Terminating instance... done
Removing local config... done
Pod sharp-lynx destroyed.

# Keep storage, destroy compute
$ pod destroy calm-otter --keep-storage
Destroy pod calm-otter (keeping storage)? [y/N] y
Pod calm-otter destroyed. Storage preserved at nfs://10.0.0.5:/models
```

---

## 2. Model Deployment & Resource Management

### 2.1 Template-Based Starting

```bash
$ pod model serve Qwen2.5-Coder-32B
Deploying Qwen2.5-Coder-32B on quiet-raven...
  Template:  qwen-coder-32b (tool-calling, hermes parser)
  GPUs:      2x H100 (auto)
  Memory:    100%
  Context:   32k
  Port:      8741

Streaming startup logs...
[vLLM] Loading model weights... done
[vLLM] Warming up... done
[vLLM] Ready.

Endpoint:  http://localhost:8741/v1
API key:   sk-pod-a3f8x9

curl:
  curl http://localhost:8741/v1/chat/completions \
    -H "Authorization: Bearer sk-pod-a3f8x9" \
    -d '{"model":"Qwen2.5-Coder-32B","messages":[...]}'

python:
  from openai import OpenAI
  client = OpenAI(base_url="http://localhost:8741/v1",
                  api_key="sk-pod-a3f8x9")
```

### 2.2 Hardware Validation

```bash
$ pod model serve DeepSeek-V3-685B
Error: DeepSeek-V3-685B requires 8x H100 (160GB VRAM minimum).
Pod quiet-raven has 2x H100 (160GB available).

Suggestions:
  pod create --gpus H100:8 --provider lambda
  pod model serve DeepSeek-V3-685B --pod <new-pod>
```

### 2.3 Memory Optimization (Two Models on One GPU)

```bash
$ pod model serve Qwen2.5-Coder-32B --memory 50%
Deploying Qwen2.5-Coder-32B (50% GPU memory)...
  Port: 8741
  Ready.

$ pod model serve GLM-4.5-9B --memory 50%
Deploying GLM-4.5-9B (50% GPU memory)...
  Port: 8742
  Ready.

$ pod model ps
MODEL                POD           GPUS    MEM%   PORT   STATUS
Qwen2.5-Coder-32B   quiet-raven   2xH100  50%    8741   healthy
GLM-4.5-9B           quiet-raven   2xH100  50%    8742   healthy
```

### 2.4 Context Scaling

```bash
$ pod model serve Qwen2.5-Coder-32B --context 128k
Deploying Qwen2.5-Coder-32B (128k context)...
  Warning: 128k context requires ~120GB VRAM on 2x H100. Proceeding.
  Port: 8741
  Ready.
```

### 2.5 Manual GPU Selection

```bash
$ pod model serve DeepSeek-V3-685B --gpus 8
Deploying DeepSeek-V3-685B (8 GPUs, tensor parallel)...
  Port: 8741
  Ready.
```

### 2.6 Raw Passthrough

```bash
$ pod model serve Qwen2.5-Coder-32B -- \
    --max-num-batched-tokens 4096 \
    --enable-prefix-caching \
    --quantization fp8
Deploying Qwen2.5-Coder-32B (custom vLLM args)...
  Port: 8741
  Ready.
```

### 2.7 Automatic Port Assignment

Same as 2.3 — ports auto-increment (8741, 8742, ...) with no
user intervention. See `pod model ps` output in 2.3.

---

## 3. Monitoring & Operational Health

### 3.1 Status Verification

```bash
$ pod model ps
MODEL                POD           GPUS    MEM%   PORT   STATUS
Qwen2.5-Coder-32B   quiet-raven   2xH100  50%    8741   healthy
GLM-4.5-9B           quiet-raven   2xH100  50%    8742   unhealthy

$ pod top quiet-raven
POD: quiet-raven (2x H100, RunPod)

GPU0  [########..] 82%   VRAM 38.2/80.0 GB
GPU1  [######....] 61%   VRAM 29.1/80.0 GB
CPU   [###.......] 34%   MEM  12.4/64.0 GB
DISK  [##........] 18%   412G/2.0T
NET   ↓ 2.1 MB/s  ↑ 0.4 MB/s
```

### 3.2 Log Streaming

```bash
$ pod model logs Qwen2.5-Coder-32B -f
[2026-04-13 14:32:01] INFO: Received request cmpl-a8f3...
[2026-04-13 14:32:01] INFO: Prompt tokens: 1024, max_tokens: 512
[2026-04-13 14:32:03] INFO: Completed cmpl-a8f3 in 1.82s (281 tok/s)
[2026-04-13 14:32:15] WARNING: GPU memory pressure: 94% used
^C
```

### 3.3 Startup Notification

`--wait` is the default. Same output as 2.1, but highlights the
download progress bar for cold-start (model not yet cached):

```bash
$ pod model serve Qwen2.5-Coder-32B
Deploying Qwen2.5-Coder-32B on quiet-raven...
[vLLM] Downloading model... 48.2 GB [=====>    ] 52%
[vLLM] Downloading model... 48.2 GB [==========] done (4m 31s)
[vLLM] Loading weights to GPU... done (12s)
[vLLM] Warming up... done (3s)
[vLLM] Ready.

Endpoint:  http://localhost:8741/v1
API key:   sk-pod-a3f8x9
```

### 3.4 Process Persistence

```bash
$ pod model serve Qwen2.5-Coder-32B
  Ready.

# Close laptop, disconnect WiFi, reconnect hours later

$ pod model ps
MODEL                PORT   STATUS
Qwen2.5-Coder-32B   8741   healthy    # still running
```

### 3.5 Bulk Shutdown

```bash
$ pod model stop --all
Stopping Qwen2.5-Coder-32B... done
Stopping GLM-4.5-9B... done
All models stopped on quiet-raven.
```

---

## 4. Developer Experience & Integration

### 4.1 Shell Access

```bash
$ pod ssh quiet-raven
[dotfiles synced: .bashrc, .vimrc, .tmux.conf]
[tmux session attached: pod-quiet-raven]
[ports forwarded: 8741→8741, 8888→8888, 6006→6006]

jadb@quiet-raven:~$ nvidia-smi
+-----------------------------------------------+
| GPU  Name        Util%   Memory                |
|  0   H100        82%     38.2 / 80.0 GB        |
|  1   H100        61%     29.1 / 80.0 GB        |
+-----------------------------------------------+

jadb@quiet-raven:~$ exit
[tmux detached — session preserved]
```

### 4.2 SSH Command Execution

```bash
$ pod exec quiet-raven "df -h"
Filesystem      Size  Used Avail Use% Mounted on
/dev/sda1       200G   42G  158G  21% /
nfs://10.0.0.5  2.0T  412G  1.6T  21% /mnt/models

$ pod exec quiet-raven "nvidia-smi --query-gpu=name,memory.used \
    --format=csv,noheader"
H100, 38200 MiB
H100, 29100 MiB
```

### 4.3 Snippet Generation

```bash
$ pod model serve Qwen2.5-Coder-32B
  Ready.

  curl:
    curl http://localhost:8741/v1/chat/completions \
      -H "Authorization: Bearer sk-pod-a3f8x9" \
      -d '{"model":"Qwen2.5-Coder-32B",
           "messages":[{"role":"user","content":"hello"}]}'

  python:
    from openai import OpenAI
    client = OpenAI(
        base_url="http://localhost:8741/v1",
        api_key="sk-pod-a3f8x9"
    )
    resp = client.chat.completions.create(
        model="Qwen2.5-Coder-32B",
        messages=[{"role": "user", "content": "hello"}]
    )
```

### 4.4 Agentic Interaction

```bash
$ pod agent quiet-raven --model Qwen2.5-Coder-32B --context ./src
Connecting to Qwen2.5-Coder-32B on quiet-raven...
Context: ./src (142 files indexed)

You: Explain the authentication middleware in src/auth/

Agent: The auth middleware in src/auth/middleware.ts validates JWT
tokens from the Authorization header. It extracts the bearer token,
verifies it against the signing key in env.JWT_SECRET, and attaches
the decoded payload to req.user...

You: /quit
```

### 4.5 Environment Parity

```bash
$ pod create --provider runpod --gpus H100:2 --env-sync
Creating pod quiet-raven on RunPod...
  Syncing env: HF_TOKEN, POD_API_KEY

Pod quiet-raven is ready.

$ pod exec quiet-raven "echo \$HF_TOKEN"
hf_abc123...

# Or configure globally
$ pod config set env.sync true
$ pod model serve Qwen2.5-Coder-32B
  Syncing env: HF_TOKEN, POD_API_KEY
  Deploying...
```

### 4.6 File Sync

```bash
$ pod sync quiet-raven push ./data /workspace/data
Pushing ./data → quiet-raven:/workspace/data...
  142 files, 2.3 GB transferred (48s)

$ pod sync quiet-raven pull /workspace/results ./results
Pulling quiet-raven:/workspace/results → ./results...
  12 files, 340 MB transferred (8s)

$ pod sync quiet-raven watch ./src /workspace/src
Watching ./src → quiet-raven:/workspace/src (Ctrl+C to stop)
  [14:32:05] synced: src/main.py (1.2 KB)
  [14:32:18] synced: src/utils.py (800 B)
^C
```

### 4.7 Port Forwarding

```bash
$ pod forward quiet-raven 3000:3000
Forwarding localhost:3000 → quiet-raven:3000

$ pod forward quiet-raven --auto
Detected ports:
  8741 → 8741  (vLLM)
  8888 → 8888  (Jupyter)
  6006 → 6006  (TensorBoard)
Forwarding all... done

$ pod forward quiet-raven --list
PORT     REMOTE   SERVICE
8741     8741     vLLM
8888     8888     Jupyter
6006     6006     TensorBoard
3000     3000     (manual)
```

### 4.8 Continuous Resource Monitoring

```bash
$ pod top quiet-raven --watch
POD: quiet-raven (2x H100, RunPod)     [refreshing every 2s]

GPU0  [########..] 82%   VRAM 38.2/80.0 GB   Temp 72C
GPU1  [######....] 61%   VRAM 29.1/80.0 GB   Temp 68C
CPU   [###.......] 34%   MEM  12.4/64.0 GB
DISK  [##........] 18%   412G/2.0T
NET   ↓ 2.1 MB/s  ↑ 0.4 MB/s
^C
```

---

## 5. Cross-Cutting Workflows

### 5.1 Full Lifecycle: Zero to Coding

```bash
$ pod create --provider lambda --gpus H100:4
Creating pod delta-20260413-lambda...
Pod ready.

$ pod model serve Qwen2.5-Coder-32B
Ready. Endpoint: http://localhost:8741/v1

$ pod launch claude --model Qwen2.5-Coder-32B
Forwarding port 8741... done
Setting OPENAI_BASE_URL=http://localhost:8741/v1
Launching Claude Code...

claude> Ready. Using Qwen2.5-Coder-32B on delta-20260413-lambda.
```

### 5.2 Full Lifecycle: GUI Editor

```bash
$ pod create --provider runpod --gpus A100:2
Pod fuzzy-tiger ready.

$ pod launch cursor --pod fuzzy-tiger
Updating SSH config... done
Installing Cursor remote server... done
Opening Cursor → fuzzy-tiger:/workspace
```

### 5.3 Multi-Model Workflow

```bash
$ pod model serve Qwen2.5-Coder-32B --memory 50%
  Port: 8741. Ready.

$ pod model serve GLM-4.5-9B --memory 50%
  Port: 8742. Ready.

$ pod launch claude --model Qwen2.5-Coder-32B
# Coding agent uses the coder model

$ pod agent --model GLM-4.5-9B --context ./docs
# Chat agent uses the general model
```

### 5.4 Naming Customization

```bash
$ pod config set pod.name.dict nato
$ pod config set pod.name.fmt "%name%-%date%-%provider%"

$ pod create --provider runpod --gpus H100:2
Pod charlie-20260413-runpod ready.

$ pod config dict add gh:jadb/pod-dicts/cyberpunk.txt
Installed: cyberpunk (89 words)

$ pod create --dict cyberpunk --provider lambda
Pod netrunner-20260413-lambda ready.
```

### 5.5 Resource Inspection

```bash
$ pod show quiet-raven
Name:      quiet-raven
Provider:  runpod
Region:    us-east-1
GPUs:      2x H100 (80GB each)
Image:     ubuntu-22.04-cuda-12.4
Storage:   nfs://10.0.0.5:/models → /mnt/models
vLLM:      release (v0.8.1)
Status:    running
Uptime:    4h 32m
Cost:      $12.40 ($2.73/hr)

$ pod show quiet-raven -r
GPUs:      2x H100 (80GB each, CUDA 12.4)
CPU:       32 cores (AMD EPYC 7763)
Memory:    64 GB
Disk:      200 GB SSD + 2.0 TB NFS
Network:   25 Gbps

$ pod top quiet-raven --gpus-only
GPU0  [########..] 82%   VRAM 38.2/80.0 GB   Temp 72C
GPU1  [######....] 61%   VRAM 29.1/80.0 GB   Temp 68C
```
