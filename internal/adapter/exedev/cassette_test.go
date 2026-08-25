package exedev

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"

	xrr "hop.top/xrr"
	xrrhttp "hop.top/xrr/adapters/http"

	poddomain "hop.top/pod/internal/domain"
)

// cassetteClient routes Client.Exec through an xrr session with
// the http adapter. Requests are built from method+URL+body only
// — the Authorization header never reaches the session, so
// neither the fingerprint nor the stored exchange can carry the
// bearer token.
type cassetteClient struct {
	sess    *xrr.FileSession
	adapter *xrrhttp.Adapter

	// live is the real control-plane client; nil outside record
	// mode (replay never invokes do()).
	live Client
}

func (c *cassetteClient) Exec(
	ctx context.Context, cmd string,
) ([]byte, error) {
	req := &xrrhttp.Request{
		Method: http.MethodPost,
		URL:    httpDefaultBaseURL + "/exec",
		Body:   cmd,
	}
	resp, err := c.sess.Record(
		ctx, c.adapter, req,
		func() (xrr.Response, error) {
			if c.live == nil {
				return nil, fmt.Errorf(
					"no live client: refusing network call",
				)
			}
			out, execErr := c.live.Exec(ctx, cmd)
			if execErr != nil {
				return nil, execErr
			}
			return &xrrhttp.Response{
				Status: http.StatusOK,
				Body:   string(out),
			}, nil
		},
	)
	if err != nil {
		return nil, err
	}
	// Replay returns *xrr.RawResponse (untyped payload); only
	// record/passthrough return the adapter's typed response.
	switch r := resp.(type) {
	case *xrrhttp.Response:
		return []byte(r.Body), nil
	case *xrr.RawResponse:
		body, _ := r.Payload["body"].(string)
		return []byte(body), nil
	default:
		return nil, fmt.Errorf(
			"unexpected xrr response type %T", resp,
		)
	}
}

// TestCassetteControlPlane drives the three control-plane
// exchanges — `new --name pod-xrr-cassette --json`, `ls --json`,
// `rm pod-xrr-cassette --json` — through cassettes/ recorded
// once against the live API.
//
// Modes via XRR_MODE:
//   - record: wraps the package's real HTTPClient (token from
//     EXE_DEV_API_KEY) and re-records cassettes/ against live.
//     Creates and then deletes a real VM named pod-xrr-cassette.
//   - replay (default): serves from the committed cassettes with
//     zero network and zero credentials.
func TestCassetteControlPlane(t *testing.T) {
	const vmName = "pod-xrr-cassette"
	const dir = "cassettes"

	mode := xrr.ModeReplay
	var live Client
	switch os.Getenv("XRR_MODE") {
	case "record":
		mode = xrr.ModeRecord
		token := os.Getenv("EXE_DEV_API_KEY")
		if token == "" {
			t.Fatal("XRR_MODE=record requires EXE_DEV_API_KEY")
		}
		hc, err := NewHTTPClient(token)
		if err != nil {
			t.Fatalf("NewHTTPClient: %v", err)
		}
		live = hc
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		// Best-effort live cleanup if recording dies between
		// create and rm. Bypasses the session so no extra
		// exchange lands in cassettes/.
		t.Cleanup(func() {
			if !t.Failed() {
				return
			}
			_, _ = live.Exec(
				context.Background(), "rm "+vmName+" --json",
			)
		})
	case "", "replay":
		// Hermetic default: committed cassettes only.
	default:
		t.Fatalf(
			"unsupported XRR_MODE %q", os.Getenv("XRR_MODE"),
		)
	}

	c := &cassetteClient{
		sess:    xrr.NewSession(mode, xrr.NewFileCassette(dir)),
		adapter: xrrhttp.NewAdapter(),
		live:    live,
	}
	ctx := context.Background()

	// Create: new --name pod-xrr-cassette --json
	info, err := newVM(ctx, c, poddomain.PodSpec{Name: vmName})
	if err != nil {
		t.Fatalf("newVM: %v", err)
	}
	if info.VMName != vmName {
		t.Fatalf(
			"created vm_name = %q, want %q", info.VMName, vmName,
		)
	}
	if info.SSHHost == "" {
		t.Fatal("create response missing ssh_host")
	}

	// List while the VM exists: ls --json
	vms, err := listVMs(ctx, c)
	if err != nil {
		t.Fatalf("listVMs: %v", err)
	}
	var row *vmInfo
	for i := range vms {
		if vms[i].VMName == vmName {
			row = &vms[i]
			break
		}
	}
	if row == nil {
		t.Fatalf("ls: %q not among %d vms", vmName, len(vms))
	}
	if row.Status != "running" {
		t.Fatalf("ls: status = %q, want %q", row.Status, "running")
	}
	if row.SSHHost == "" {
		t.Fatal("ls row missing ssh_host")
	}

	// Destroy: rm pod-xrr-cassette --json. removeVM errors
	// unless the response reports the name deleted.
	if err := removeVM(ctx, c, vmName); err != nil {
		t.Fatalf("removeVM: %v", err)
	}
}
