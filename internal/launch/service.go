package launch

import (
	"context"
	"fmt"

	kitdomain "hop.top/kit/go/runtime/domain"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh"
)

// LaunchService is the public interface for launching tools.
type LaunchService interface {
	Launch(ctx context.Context, opts LaunchOptions) error
	ListTools() []ToolConfig
	ResolveTarget(
		ctx context.Context,
		modelName, podName string,
	) (*ResolvedTarget, error)
}

// Compile-time check.
var _ LaunchService = (*Service)(nil)

// Service implements LaunchService.
type Service struct {
	Registry  *Registry
	Resolver  *Resolver
	Repo      domain.PodRepository
	Runner    Runner
	SSHConfig *ssh.ConfigManager
	Forwarder PortForwarder
}

// NewService creates a fully wired launch service.
func NewService(
	repo domain.PodRepository,
	modelSvc ModelLister,
	runner Runner,
	sshCfg *ssh.ConfigManager,
	forwarder PortForwarder,
) *Service {
	return &Service{
		Registry: NewRegistry(),
		Resolver: &Resolver{
			Repo:     repo,
			ModelSvc: modelSvc,
		},
		Repo:      repo,
		Runner:    runner,
		SSHConfig: sshCfg,
		Forwarder: forwarder,
	}
}

// Launch dispatches to the appropriate launcher based on
// tool type.
func (s *Service) Launch(
	ctx context.Context,
	opts LaunchOptions,
) error {
	tool, err := s.Registry.Get(opts.Tool)
	if err != nil {
		return err
	}

	target, err := s.Resolver.Resolve(
		ctx, opts.PodName, opts.ModelName,
	)
	if err != nil {
		return err
	}

	if opts.DryRun {
		return s.printPlan(tool, target, opts)
	}

	pod, err := s.findPod(ctx, target.PodName)
	if err != nil {
		return err
	}

	switch tool.Type {
	case RemoteIDE:
		launcher := &RemoteIDELauncher{
			Runner:    s.Runner,
			SSHConfig: s.SSHConfig,
		}
		return launcher.Launch(ctx, pod, tool, opts)

	case LocalAgent:
		launcher := &LocalAgentLauncher{
			Runner:    s.Runner,
			Forwarder: s.Forwarder,
		}
		return launcher.Launch(
			ctx, pod, *target, tool, opts,
		)

	default:
		return fmt.Errorf(
			"unsupported tool type: %s",
			tool.Type,
		)
	}
}

// ListTools returns all registered tools.
func (s *Service) ListTools() []ToolConfig {
	return s.Registry.List()
}

// ResolveTarget resolves pod + model for the given inputs.
func (s *Service) ResolveTarget(
	ctx context.Context,
	modelName, podName string,
) (*ResolvedTarget, error) {
	return s.Resolver.Resolve(ctx, podName, modelName)
}

func (s *Service) findPod(
	ctx context.Context,
	name string,
) (*domain.Pod, error) {
	pods, err := s.Repo.List(ctx, kitdomain.Query{})
	if err != nil {
		return nil, fmt.Errorf("list pods: %w", err)
	}
	for i := range pods {
		if pods[i].Name == name {
			return &pods[i], nil
		}
	}
	return nil, fmt.Errorf("pod %q not found", name)
}

func (s *Service) printPlan(
	tool ToolConfig,
	target *ResolvedTarget,
	opts LaunchOptions,
) error {
	fmt.Printf("Tool: %s (%s)\n", tool.Name, tool.Type)
	fmt.Printf("Pod: %s\n", target.PodName)
	if target.ModelID != "" {
		fmt.Printf("Model: %s\n", target.ModelID)
	}
	fmt.Println("Steps:")

	step := 1
	switch tool.Type {
	case RemoteIDE:
		fmt.Printf("  %d. Upsert SSH config\n", step)
		step++
		fmt.Printf(
			"  %d. Install remote server\n", step,
		)
		step++
		fmt.Printf(
			"  %d. Open %s\n", step, tool.Binary,
		)
	case LocalAgent:
		fmt.Printf(
			"  %d. Forward port %d\n",
			step, target.Port,
		)
		step++
		for k, v := range tool.EnvVars {
			fmt.Printf(
				"  %d. Set %s=%s\n", step, k, v,
			)
			step++
		}
		fmt.Printf(
			"  %d. Spawn: %s\n", step, tool.Binary,
		)
	}

	if len(opts.ExtraArgs) > 0 {
		fmt.Printf("Extra args: %v\n", opts.ExtraArgs)
	}
	return nil
}
