package model

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hop.top/pod/internal/domain"
)

// readyMarker is the log line vLLM prints when it starts
// accepting requests.
const readyMarker = "Uvicorn running on"

// defaultTimeout is how long Serve waits for readiness.
const defaultTimeout = 5 * time.Minute

// Service implements ModelService by wrapping a Connector
// for remote command execution.
type Service struct {
	registry  *ModelRegistry
	ports     *PortAllocator
	instances map[string]*ModelInstance // keyed by instance ID
}

// NewService creates a new model service.
func NewService(registry *ModelRegistry) *Service {
	return &Service{
		registry:  registry,
		ports:     NewPortAllocator(),
		instances: make(map[string]*ModelInstance),
	}
}

// Serve deploys a vLLM model on a pod via the given connector.
func (s *Service) Serve(
	ctx context.Context,
	modelID string,
	opts ServeOpts,
	pod *domain.Pod,
	conn domain.Connector,
) (*ModelInstance, error) {
	tmpl, matched := s.registry.Resolve(modelID)

	if opts.MemoryPct <= 0 {
		opts.MemoryPct = 100
	}

	existing := s.listForPod(pod.Name)
	allocated := AllocatedMemory(existing)

	gpuCount := tmpl.MinGPUs
	if opts.GPUs > 0 {
		gpuCount = opts.GPUs
	}

	if err := ValidateHardware(
		pod.Spec.GPUs, tmpl, allocated, opts.MemoryPct,
	); err != nil {
		return nil, err
	}

	instID := generateInstanceID()
	port := s.ports.Assign(instID)

	apiKey, err := generateAPIKey()
	if err != nil {
		s.ports.Free(port)
		return nil, fmt.Errorf("generate API key: %w", err)
	}

	ctxSize := tmpl.DefaultCtx
	if opts.ContextSize > 0 {
		ctxSize = opts.ContextSize
	}

	cmd := buildVLLMCommand(
		modelID, port, apiKey, gpuCount,
		opts.MemoryPct, ctxSize, tmpl, matched, opts.ExtraArgs,
	)

	inst := &ModelInstance{
		ID:        instID,
		ModelID:   modelID,
		PodName:   pod.Name,
		Port:      port,
		MemoryPct: opts.MemoryPct,
		GPUs:      gpuCount,
		Status:    StatusStarting,
		APIKey:    apiKey,
		StartedAt: time.Now().UTC(),
	}
	s.instances[instID] = inst

	stdout, stderr, execErr := conn.Exec(ctx, cmd)
	if execErr != nil {
		inst.Status = StatusError
		s.ports.Free(port)
		return inst, fmt.Errorf(
			"vLLM exec failed: %w\nstderr: %s", execErr, stderr,
		)
	}

	if strings.Contains(stdout, readyMarker) {
		inst.Status = StatusReady
	}

	// Extract PID from output if available.
	inst.PID = parsePID(stdout)

	return inst, nil
}

// buildVLLMCommand assembles the vLLM serve command line.
func buildVLLMCommand(
	modelID string,
	port int,
	apiKey string,
	gpus int,
	memoryPct int,
	ctxSize int,
	tmpl ModelTemplate,
	matched bool,
	extraArgs []string,
) string {
	args := []string{
		"python", "-m", "vllm.entrypoints.openai.api_server",
		"--model", modelID,
		"--port", strconv.Itoa(port),
		"--api-key", apiKey,
		"--tensor-parallel-size", strconv.Itoa(gpus),
		"--max-model-len", strconv.Itoa(ctxSize),
	}

	if memoryPct < 100 {
		frac := float64(memoryPct) / 100.0
		args = append(args,
			"--gpu-memory-utilization",
			strconv.FormatFloat(frac, 'f', 2, 64),
		)
	}

	if matched {
		args = append(args, tmpl.ExtraArgs...)
	}

	args = append(args, extraArgs...)

	return strings.Join(args, " ")
}

// generateInstanceID creates a short random instance ID.
func generateInstanceID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "mdl-" + hex.EncodeToString(b)
}

// generateAPIKey creates a random API key.
func generateAPIKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "sk-pod-" + hex.EncodeToString(b), nil
}

// parsePID extracts a PID from vLLM startup output.
func parsePID(stdout string) int {
	// Look for "PID: <number>" in output.
	for _, line := range strings.Split(stdout, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "PID:") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				pid, err := strconv.Atoi(parts[len(parts)-1])
				if err == nil {
					return pid
				}
			}
		}
	}
	return 0
}

// listForPod returns instances running on a specific pod.
func (s *Service) listForPod(podName string) []ModelInstance {
	var out []ModelInstance
	for _, inst := range s.instances {
		if inst.PodName == podName {
			out = append(out, *inst)
		}
	}
	return out
}
