package model

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// readyMarker is the log line vLLM prints when it starts
// accepting requests.
const readyMarker = "Uvicorn running on"

// defaultTimeout is how long Serve waits for readiness.
const defaultTimeout = 5 * time.Minute

// validModelID matches safe model identifiers only.
var validModelID = regexp.MustCompile(
	`^[a-zA-Z0-9._/-]+$`,
)

// Serve deploys a vLLM model on the pod via the connector.
func (s *Service) Serve(
	ctx context.Context,
	modelID string,
	opts ServeOpts,
) (*ModelInstance, error) {
	if !validModelID.MatchString(modelID) {
		return nil, fmt.Errorf(
			"invalid model ID %q: "+
				"must match [a-zA-Z0-9._/-]+",
			modelID,
		)
	}

	tmpl, matched := s.registry.Resolve(modelID)

	if opts.MemoryPct <= 0 {
		opts.MemoryPct = 100
	}

	existing := s.listForPod(s.pod.Name)
	allocated := AllocatedMemory(existing)

	gpuCount := tmpl.MinGPUs
	if opts.GPUs > 0 {
		gpuCount = opts.GPUs
	}

	if err := ValidateHardware(
		s.pod.Spec.GPUs, tmpl, allocated, opts.MemoryPct,
	); err != nil {
		return nil, err
	}

	instID, err := generateInstanceID()
	if err != nil {
		return nil, fmt.Errorf(
			"generate instance ID: %w", err,
		)
	}
	port := s.ports.Assign(instID)

	apiKey, err := generateAPIKey()
	if err != nil {
		s.ports.Free(port)
		return nil, fmt.Errorf(
			"generate API key: %w", err,
		)
	}

	ctxSize := tmpl.DefaultCtx
	if opts.ContextSize > 0 {
		ctxSize = opts.ContextSize
	}

	innerCmd := buildVLLMCommand(
		modelID, port, apiKey, gpuCount,
		opts.MemoryPct, ctxSize, tmpl, matched,
		opts.ExtraArgs,
	)

	logFile := fmt.Sprintf(
		"/tmp/vllm-%s.log", instID,
	)
	cmd := fmt.Sprintf(
		"nohup %s > %s 2>&1 & echo PID:$!",
		innerCmd, logFile,
	)

	inst := &ModelInstance{
		ID:        instID,
		ModelID:   modelID,
		PodName:   s.pod.Name,
		Port:      port,
		MemoryPct: opts.MemoryPct,
		GPUs:      gpuCount,
		Status:    StatusStarting,
		APIKey:    apiKey,
		StartedAt: time.Now().UTC(),
	}
	s.instances[instID] = inst

	stdout, stderr, execErr := s.conn.Exec(ctx, cmd)
	if execErr != nil {
		inst.Status = StatusError
		s.ports.Free(port)
		return inst, fmt.Errorf(
			"vLLM exec failed: %w\nstderr: %s",
			execErr, stderr,
		)
	}

	inst.PID = parsePID(stdout)

	if opts.Wait {
		if strings.Contains(stdout, readyMarker) {
			inst.Status = StatusReady
		}
	}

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
		"python", "-m",
		"vllm.entrypoints.openai.api_server",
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
			strconv.FormatFloat(
				frac, 'f', 2, 64,
			),
		)
	}

	if matched {
		args = append(args, tmpl.ExtraArgs...)
	}

	for _, a := range extraArgs {
		args = append(args, shellEscape(a))
	}

	return strings.Join(args, " ")
}

// shellEscape wraps a value in single quotes, escaping
// any embedded single quotes.
func shellEscape(s string) string {
	escaped := strings.ReplaceAll(s, "'", "'\\''")
	return "'" + escaped + "'"
}

// generateInstanceID creates a short random instance ID.
func generateInstanceID() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "mdl-" + hex.EncodeToString(b), nil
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
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "PID:") {
			parts := strings.Fields(trimmed)
			if len(parts) >= 2 {
				pid, err := strconv.Atoi(
					parts[len(parts)-1],
				)
				if err == nil {
					return pid
				}
			}
		}
	}
	return 0
}

// listForPod returns instances running on a specific pod.
func (s *Service) listForPod(
	podName string,
) []ModelInstance {
	var out []ModelInstance
	for _, inst := range s.instances {
		if inst.PodName == podName {
			out = append(out, *inst)
		}
	}
	return out
}
