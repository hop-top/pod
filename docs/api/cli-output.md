# Pod CLI JSON Output Schemas

- **Author:** jadb
- **Date:** 2026-04-13
- **Status:** Draft

---

All list/show commands support `--format json`. These schemas define
the JSON output structure for scripting and tool integration.

Schemas locked at version 1.0. Breaking changes require a major
version bump.

## Table of Contents

- [pod.list](#podlist)
- [pod.show](#podshow)
- [pod.top](#podtop)
- [model.list](#modellist)
- [model.serve](#modelserve)
- [config.list](#configlist)
- [config.dict.list](#configdictlist)
- [forward.list](#forwardlist)

---

## pod.list

**Command:** `pod ps --format json`

Array of pod summary objects. Includes running pods by default;
add `--all` for stopped.

```json
[
  {
    "name": "quiet-raven",
    "id": "pod_8f3a2c1e",
    "provider": "runpod",
    "region": "us-east-1",
    "gpus": {
      "type": "H100",
      "count": 2
    },
    "image": "ubuntu-22.04-cuda-12.4",
    "status": "running",
    "age": "2h",
    "cost_per_hr": 2.73
  },
  {
    "name": "brave-falcon",
    "id": "pod_d4e71b3a",
    "provider": "lambda",
    "region": "us-west-2",
    "gpus": {
      "type": "A100",
      "count": 4
    },
    "image": "ubuntu-22.04-cuda-12.2",
    "status": "running",
    "age": "45m",
    "cost_per_hr": 4.12
  },
  {
    "name": "sharp-lynx",
    "id": "pod_c9f20e5b",
    "provider": "runpod",
    "region": "us-east-1",
    "gpus": {
      "type": "H100",
      "count": 1
    },
    "image": "ubuntu-22.04-cuda-12.4",
    "status": "stopped",
    "age": "1d",
    "cost_per_hr": 1.37
  }
]
```

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Human-readable pod name |
| `id` | string | Unique pod identifier (`pod_` prefix) |
| `provider` | string | Cloud provider (runpod, lambda, aws, gcp) |
| `region` | string | Cloud region |
| `gpus.type` | string | GPU model (H100, A100, etc.) |
| `gpus.count` | int | Number of GPUs |
| `image` | string | Base image name |
| `status` | string | `running` or `stopped` |
| `age` | string | Human-readable uptime since creation |
| `cost_per_hr` | float | Hourly cost in USD |

---

## pod.show

**Command:** `pod show <name> --format json`

Full pod detail including hardware spec. Fixed attributes only;
use `pod.top` for live utilization.

```json
{
  "name": "quiet-raven",
  "id": "pod_8f3a2c1e",
  "provider": "runpod",
  "region": "us-east-1",
  "gpus": {
    "type": "H100",
    "count": 2,
    "vram_gb": 80
  },
  "image": "ubuntu-22.04-cuda-12.4",
  "storage": "nfs://10.0.0.5:/models",
  "vllm_build": "release (v0.8.1)",
  "status": "running",
  "uptime_s": 16320,
  "cost_total": 12.40,
  "cost_per_hr": 2.73,
  "cpu": {
    "cores": 32,
    "model": "AMD EPYC 7763"
  },
  "memory_gb": 64,
  "disk_gb": 200,
  "network_gbps": 25
}
```

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Human-readable pod name |
| `id` | string | Unique pod identifier |
| `provider` | string | Cloud provider |
| `region` | string | Cloud region |
| `gpus.type` | string | GPU model |
| `gpus.count` | int | Number of GPUs |
| `gpus.vram_gb` | int | VRAM per GPU in GB |
| `image` | string | Base image name |
| `storage` | string | Network storage URI; `null` if none |
| `vllm_build` | string | vLLM build descriptor |
| `status` | string | `running` or `stopped` |
| `uptime_s` | int | Uptime in seconds |
| `cost_total` | float | Accumulated cost in USD |
| `cost_per_hr` | float | Hourly cost in USD |
| `cpu.cores` | int | CPU core count |
| `cpu.model` | string | CPU model name |
| `memory_gb` | int | System RAM in GB |
| `disk_gb` | int | Local disk in GB |
| `network_gbps` | int | Network bandwidth in Gbps |

---

## pod.top

**Command:** `pod top <name> --format json`

Point-in-time resource utilization snapshot.

```json
{
  "pod_name": "quiet-raven",
  "timestamp": "2026-04-13T14:32:01.003Z",
  "gpus": [
    {
      "id": 0,
      "util_pct": 82,
      "vram_used_gb": 38.2,
      "vram_total_gb": 80.0,
      "temp_c": 72
    },
    {
      "id": 1,
      "util_pct": 61,
      "vram_used_gb": 29.1,
      "vram_total_gb": 80.0,
      "temp_c": 68
    }
  ],
  "cpu_pct": 34,
  "memory_used_gb": 12.4,
  "memory_total_gb": 64.0,
  "disk_used_gb": 412,
  "disk_total_gb": 2000,
  "net_rx_mbps": 2.1,
  "net_tx_mbps": 0.4
}
```

| Field | Type | Description |
|-------|------|-------------|
| `pod_name` | string | Pod name |
| `timestamp` | string | ISO 8601 UTC sample time |
| `gpus` | array | Per-GPU utilization entries |
| `gpus[].id` | int | GPU device index |
| `gpus[].util_pct` | int | GPU compute utilization % |
| `gpus[].vram_used_gb` | float | VRAM in use (GB) |
| `gpus[].vram_total_gb` | float | Total VRAM (GB) |
| `gpus[].temp_c` | int | GPU temperature in Celsius |
| `cpu_pct` | int | CPU utilization % |
| `memory_used_gb` | float | System RAM in use (GB) |
| `memory_total_gb` | float | Total system RAM (GB) |
| `disk_used_gb` | int | Disk in use (GB) |
| `disk_total_gb` | int | Total disk (GB) |
| `net_rx_mbps` | float | Network receive in MB/s |
| `net_tx_mbps` | float | Network transmit in MB/s |

---

## model.list

**Command:** `pod model ps --format json`

Array of deployed models across all pods (or active pod).

```json
[
  {
    "model_id": "Qwen2.5-Coder-32B",
    "pod_name": "quiet-raven",
    "gpus": "2xH100",
    "memory_pct": 50,
    "port": 8741,
    "status": "healthy",
    "endpoint": "http://localhost:8741/v1",
    "api_key": "sk-pod-a3f8x9"
  },
  {
    "model_id": "GLM-4.5-9B",
    "pod_name": "quiet-raven",
    "gpus": "2xH100",
    "memory_pct": 50,
    "port": 8742,
    "status": "unhealthy",
    "endpoint": "http://localhost:8742/v1",
    "api_key": "sk-pod-b7d2e4"
  }
]
```

| Field | Type | Description |
|-------|------|-------------|
| `model_id` | string | Model identifier |
| `pod_name` | string | Hosting pod name |
| `gpus` | string | GPU allocation summary |
| `memory_pct` | int | GPU memory limit % |
| `port` | int | Listening port |
| `status` | string | `healthy` or `unhealthy` |
| `endpoint` | string | OpenAI-compatible base URL |
| `api_key` | string | Bearer token for auth |

---

## model.serve

**Command:** `pod model serve <model-id>` (output as JSON)

Returned after model reaches ready state. Provides connection
details for scripting and tool integration.

```json
{
  "model_id": "Qwen2.5-Coder-32B",
  "pod_name": "quiet-raven",
  "port": 8741,
  "endpoint": "http://localhost:8741/v1",
  "api_key": "sk-pod-a3f8x9",
  "template_applied": "qwen-coder-32b",
  "vllm_args": [
    "--tensor-parallel-size", "2",
    "--chat-template", "hermes",
    "--enable-auto-tool-choice",
    "--tool-call-parser", "hermes",
    "--gpu-memory-utilization", "1.0",
    "--max-model-len", "32768"
  ]
}
```

| Field | Type | Description |
|-------|------|-------------|
| `model_id` | string | Model identifier |
| `pod_name` | string | Hosting pod name |
| `port` | int | Assigned port |
| `endpoint` | string | OpenAI-compatible base URL |
| `api_key` | string | Bearer token for auth |
| `template_applied` | string | Known-model template name; `null` if custom |
| `vllm_args` | string[] | Resolved vLLM arguments passed to server |

---

## config.list

**Command:** `pod config list --format json`

Flat object of key-value pairs. Values are always strings.

```json
{
  "pod.name.dict": "docker",
  "pod.name.fmt": "%name%",
  "launch.tool": "claude",
  "vllm.build": "release",
  "env.sync": "false"
}
```

| Field | Type | Description |
|-------|------|-------------|
| `<key>` | string | Config key (dot-delimited path) |
| `<value>` | string | Config value |

---

## config.dict.list

**Command:** `pod config dict list --format json`

Array of installed name dictionaries (builtin + remote).

```json
[
  {
    "name": "docker",
    "style": "adjective-noun",
    "source": "builtin",
    "word_count": 200
  },
  {
    "name": "nato",
    "style": "phonetic alphabet",
    "source": "builtin",
    "word_count": 26
  },
  {
    "name": "pokemon",
    "style": "pokemon names",
    "source": "builtin",
    "word_count": 151
  },
  {
    "name": "cyberpunk",
    "style": "cyberpunk nouns",
    "source": "remote",
    "word_count": 89,
    "url": "gh:jadb/pod-dicts/cyberpunk.txt"
  }
]
```

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Dictionary name |
| `style` | string | Word style description |
| `source` | string | `builtin` or `remote` |
| `word_count` | int | Number of words in dictionary |
| `url` | string | Source URL; present only for `remote` dicts |

---

## forward.list

**Command:** `pod forward --list --format json`

Array of active port forwards on the current/specified pod.

```json
[
  {
    "local_port": 8741,
    "remote_port": 8741,
    "service": "vLLM",
    "pod_name": "quiet-raven"
  },
  {
    "local_port": 8888,
    "remote_port": 8888,
    "service": "Jupyter",
    "pod_name": "quiet-raven"
  },
  {
    "local_port": 6006,
    "remote_port": 6006,
    "service": "TensorBoard",
    "pod_name": "quiet-raven"
  },
  {
    "local_port": 3000,
    "remote_port": 3000,
    "service": null,
    "pod_name": "quiet-raven"
  }
]
```

| Field | Type | Description |
|-------|------|-------------|
| `local_port` | int | Local port number |
| `remote_port` | int | Remote port number |
| `service` | string | Detected service name; `null` for manual forwards |
| `pod_name` | string | Pod name the forward targets |
