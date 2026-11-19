package runtime

import (
	"context"
	"fmt"
	"strings"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// AutoName is the keyword requesting auto-selection.
const AutoName = "auto"

// Selection is the outcome of Select.
type Selection struct {
	Runtime Runtime
	// Skipped maps a runtime name tried by auto-selection to why
	// it was passed over.
	Skipped map[string]string
}

// Select picks the runtime for a launch.
//
// requested is the already-merged choice (flag over config): empty
// or "auto" walks AutoOrder (devvm, devcontainer, host) and takes
// the first available that supports tool (see [ToolFilter]); any other value forces that runtime and fails
// with its reason when it is unavailable, never falling back.
func Select(
	ctx context.Context,
	reg *Registry,
	conn domain.Connector,
	pod *domain.Pod,
	tool string,
	requested string,
) (*Selection, error) {
	if requested != "" && requested != AutoName {
		rt, err := reg.Get(requested)
		if err != nil {
			return nil, &output.Error{
				Code:         output.CodeUsage,
				Message:      err.Error(),
				SuggestedFix: "pick one of: " + strings.Join(reg.Names(), ", "),
				ExitCode:     2,
			}
		}
		if ok, why := supports(rt, tool); !ok {
			return nil, &output.Error{
				Code: output.CodeGeneric,
				Message: fmt.Sprintf(
					"runtime %q cannot run %q: %s",
					requested, tool, why),
				SuggestedFix: "drop --runtime to auto-select, or pick another runtime",
				ExitCode:     1,
			}
		}
		if ok, why := rt.Available(ctx, conn, pod); !ok {
			return nil, &output.Error{
				Code: output.CodeGeneric,
				Message: fmt.Sprintf(
					"runtime %q unavailable on this pod: %s",
					requested, why),
				SuggestedFix: "drop --runtime to auto-select, or fix the cause above",
				ExitCode:     1,
			}
		}
		return &Selection{Runtime: rt}, nil
	}

	skipped := map[string]string{}
	var tried []string
	for _, name := range AutoOrder {
		rt, err := reg.Get(name)
		if err != nil {
			continue
		}
		ok, why := supports(rt, tool)
		if ok {
			ok, why = rt.Available(ctx, conn, pod)
		}
		if ok {
			return &Selection{Runtime: rt, Skipped: skipped}, nil
		}
		skipped[name] = why
		tried = append(tried, name+": "+why)
	}
	return nil, &output.Error{
		Code: output.CodeGeneric,
		Message: "no runtime available on this pod (" +
			strings.Join(tried, "; ") + ")",
		SuggestedFix: "install tmux on the pod host, or see `pod launch --help` for runtimes",
		ExitCode:     1,
	}
}

// supports applies the optional ToolFilter; runtimes without it
// support every tool.
func supports(rt Runtime, tool string) (bool, string) {
	if f, ok := rt.(ToolFilter); ok {
		return f.Supports(tool)
	}
	return true, ""
}
