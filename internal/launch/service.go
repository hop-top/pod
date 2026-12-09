package launch

import (
	"context"
	"fmt"
	"sort"

	"hop.top/kit/go/console/output"
	kitdomain "hop.top/kit/go/runtime/domain"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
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
	// ViewerLauncher handles the viewer tool. Nil means the
	// caller wired no view support, which the viewer dispatch
	// reports rather than dereferencing.
	ViewerLauncher *ViewerLauncher
	// Note receives advisory lines about a launch — above all the
	// standing limitation that a local agent cannot drive the pod's
	// display. It writes to stderr so a --format json consumer
	// parsing stdout is unaffected. Nil silences the notes.
	Note func(format string, args ...any)
	// Runtimes is where on the pod a harness can run. Defaults to
	// runtime.Default().
	Runtimes *runtime.Registry
	// DefaultRuntime is the configured runtime (launch.runtime);
	// empty or "auto" auto-selects. LaunchOptions.Runtime wins.
	DefaultRuntime string
	// Connect opens the transport to a pod for pod-side launches.
	Connect func(
		ctx context.Context, pod *domain.Pod,
	) (domain.Connector, error)
	// Report receives the result of a pod-side launch. Nil drops
	// it.
	Report func(Report)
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
		Runtimes:  runtime.Default(),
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

	// A viewer watches a pod, not a model, so it resolves the pod
	// alone. Routing it through the model-aware resolver would make
	// a view fail on a pod that is simply serving nothing.
	if tool.Type == Viewer {
		return s.launchViewer(ctx, tool, opts)
	}

	if err := checkLaunchFlags(tool, opts); err != nil {
		return err
	}

	// A harness runs ON the pod unless --local says otherwise.
	if tool.Type == LocalAgent && tool.Harness && !opts.Local {
		return s.launchRemote(ctx, tool, opts)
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
			Out:       s.Note,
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

// checkLaunchFlags rejects flag combinations with no meaning.
func checkLaunchFlags(tool ToolConfig, opts LaunchOptions) error {
	if opts.Runtime == "" {
		return nil
	}
	if opts.Local {
		return &output.Error{
			Code:         output.CodeUsage,
			Message:      "--runtime and --local conflict: --local runs on this machine, --runtime picks a place on the pod",
			SuggestedFix: "drop one of the two",
			ExitCode:     2,
		}
	}
	if tool.Type != LocalAgent || !tool.Harness {
		return &output.Error{
			Code: output.CodeUsage,
			Message: fmt.Sprintf(
				"--runtime applies to agent harnesses, not %q", tool.Name),
			SuggestedFix: "drop --runtime",
			ExitCode:     2,
		}
	}
	return nil
}

// launchRemote runs a harness on the pod through a runtime.
func (s *Service) launchRemote(
	ctx context.Context,
	tool ToolConfig,
	opts LaunchOptions,
) error {
	podName := opts.PodName
	if opts.ModelName != "" {
		// --model only locates the pod; no model env crosses to
		// the pod (the harness logs in there on its own).
		target, err := s.Resolver.Resolve(ctx, podName, opts.ModelName)
		if err != nil {
			return err
		}
		podName = target.PodName
	}
	pod, err := s.viewerPod(ctx, podName)
	if err != nil {
		return err
	}

	l := &RemoteAgentLauncher{
		Runtimes:       s.Runtimes,
		Runner:         s.Runner,
		DefaultRuntime: s.DefaultRuntime,
		Note:           s.Note,
	}
	if !opts.DryRun {
		if s.Connect == nil {
			return fmt.Errorf(
				"pod transport not configured for pod %q", pod.Name)
		}
		conn, err := s.Connect(ctx, pod)
		if err != nil {
			return err
		}
		l.Conn = conn
	}
	rep, err := l.Launch(ctx, pod, tool, opts)
	if err != nil {
		return err
	}
	if s.Report != nil {
		s.Report(rep)
	}
	return nil
}

// launchViewer resolves the target pod and opens a view onto it.
func (s *Service) launchViewer(
	ctx context.Context,
	tool ToolConfig,
	opts LaunchOptions,
) error {
	pod, err := s.viewerPod(ctx, opts.PodName)
	if err != nil {
		return err
	}

	if opts.DryRun {
		return s.printViewerPlan(tool, pod, opts)
	}
	if s.ViewerLauncher == nil {
		return fmt.Errorf(
			"viewer support not configured for pod %q", pod.Name)
	}
	return s.ViewerLauncher.Launch(ctx, pod, opts)
}

// viewerPod returns the named pod, or the active one when no name
// was given.
func (s *Service) viewerPod(
	ctx context.Context,
	name string,
) (*domain.Pod, error) {
	if name != "" {
		return s.findPod(ctx, name)
	}
	pod, err := s.Repo.GetActive(ctx)
	if err != nil {
		return nil, fmt.Errorf(
			"no active pod; pass --pod or run `pod use <name>`: %w",
			err,
		)
	}
	return pod, nil
}

func (s *Service) printViewerPlan(
	tool ToolConfig,
	pod *domain.Pod,
	opts LaunchOptions,
) error {
	var steps []string
	switch {
	case opts.Viewer.Terminal:
		steps = []string{"Attach read-only tmux client over SSH"}
	case opts.Viewer.NoOpen:
		steps = []string{
			"Read the recorded view session",
			"Print the local view URL",
		}
	default:
		steps = []string{
			"Read the recorded view session",
			"Open the local view URL in a browser",
		}
	}
	s.reportPlan(Report{
		Pod:    pod.Name,
		Tool:   tool.Name,
		Type:   tool.Type.String(),
		DryRun: true,
		Steps:  steps,
	})
	return nil
}

// reportPlan hands a dry-run plan to the Report sink; a nil sink
// drops it.
func (s *Service) reportPlan(r Report) {
	if s.Report != nil {
		s.Report(r)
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
	var steps []string
	switch tool.Type {
	case RemoteIDE:
		steps = append(steps,
			"Upsert SSH config",
			"Install remote server",
			"Open "+tool.Binary,
		)
	case LocalAgent:
		steps = append(steps,
			fmt.Sprintf("Forward port %d", target.Port),
		)
		keys := make([]string, 0, len(tool.EnvVars))
		for k := range tool.EnvVars {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			steps = append(steps,
				fmt.Sprintf("Set %s=%s", k, tool.EnvVars[k]))
		}
		steps = append(steps, "Spawn: "+tool.Binary)
	}

	s.reportPlan(Report{
		Pod:       target.PodName,
		Tool:      tool.Name,
		Type:      tool.Type.String(),
		Model:     target.ModelID,
		DryRun:    true,
		Steps:     steps,
		ExtraArgs: opts.ExtraArgs,
	})
	return nil
}
