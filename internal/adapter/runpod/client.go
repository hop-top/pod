// Package runpod implements the pod adapter for Runpod GPU/CPU
// pods (https://docs.runpod.io) as a pure-Go HTTP client against
// the published REST API v2 — no vendor SDK.
//
// Contract provenance: the request/response shapes in this
// package are hand-derived from Runpod's published OpenAPI
// document,
//
//	https://api.runpod.io/v2/openapi.json
//	fetched 2026-08-22, openapi 3.1.0, info.version 2.0.0,
//	34 paths, sha256
//	b8bce61c5a2290d28a7cb2ed53173637166817249986cb18b101b2fd651fd313
//
// v2 is the current surface: the older REST v1
// (rest.runpod.io/v1) is deprecated with a published retirement
// date of 2026-11-15, and the GraphQL API predates both. The
// official github.com/runpod/go-sdk targets that GraphQL surface
// and last saw a mainline commit in March 2024, which is why the
// client here is hand-written.
//
// The adapter consumes 5 of the 34 paths (pod create/get/list,
// the consolidated action endpoint, and terminate). A codegen
// pass over the full spec would drag in ~29 unused operations
// (serverless, clusters, templates, billing, ...) worth of types
// to review and keep in sync. Re-fetch the spec and diff the hash
// above when Runpod behavior drifts; re-record test shapes on
// change.
//
// Verbs with no API surface: v2 exposes NO exec, file-transfer,
// or tunnel endpoint. Everything interactive rides SSH — see
// connector.go for the proxy-vs-direct split that follows from
// Runpod's own documentation.
package runpod

import "context"

// Pod statuses, verbatim from the spec's PodStatus enum. The
// adapter treats PROVISIONING and STARTING as "still in flight".
const (
	StatusProvisioning = "PROVISIONING"
	StatusStarting     = "STARTING"
	StatusRunning      = "RUNNING"
	StatusExited       = "EXITED"
	StatusError        = "ERROR"
	StatusTerminated   = "TERMINATED"
)

// Pod actions, verbatim from the spec's PodAction enum. terminate
// also exists but the adapter uses DELETE /v2/pods/{id}, its
// documented equivalent, so Destroy and the action share one code
// path server-side.
const (
	ActionStart = "start"
	ActionStop  = "stop"
)

// GPU is the spec's GpuConfig: the GPU type attached to a pod.
// IDs are catalog identifiers like "NVIDIA GeForce RTX 4090"
// (GET /v2/catalog/gpus lists them); they pass through verbatim.
type GPU struct {
	ID    string `json:"id"`
	Count int    `json:"count"`
}

// CPU is the spec's CpuConfig subset the adapter reads back. On
// create only id + vcpuCount are sent (CreateCpuConfig); the
// response adds memory.
type CPU struct {
	ID        string `json:"id"`
	VCPUCount int    `json:"vcpuCount"`
	MemoryGB  int    `json:"memory"`
}

// SSHEndpoint is the spec's PodSshEndpoint: one way to reach the
// pod's SSH surface, with the equivalent ssh(1) invocation
// included by the API itself.
type SSHEndpoint struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Command  string `json:"command"`
}

// SSH is the spec's PodSsh block. The two variants differ in
// capability, per the spec's own field documentation:
//
//   - Proxy rides Runpod's SSH gateway (ssh.runpod.io). It needs
//     no exposed port and no public IP, but carries an
//     interactive shell only — SCP, SFTP, rsync, and port
//     forwarding all need Direct. Null until the pod has a
//     machine assignment.
//   - Direct connects straight to the pod's sshd over its
//     published 22/tcp mapping and supports the full SSH feature
//     set. Null unless "22/tcp" is in ports and the running pod
//     has been assigned a public port for it — absent while the
//     pod is provisioning or stopped.
type SSH struct {
	Proxy  *SSHEndpoint `json:"proxy"`
	Direct *SSHEndpoint `json:"direct"`
}

// PersistentMount is the spec's PersistentMount: host-local
// persistent storage ("volume disk"). Survives stop/start;
// destroyed on terminate; pinned to the pod's host machine.
// Upstream enforces a 10 GB floor on size.
type PersistentMount struct {
	SizeGB int    `json:"size"`
	Path   string `json:"path"`
}

// Mounts is the spec's Mounts subset the adapter threads
// (network volumes are not threaded yet).
type Mounts struct {
	Persistent *PersistentMount `json:"persistent,omitempty"`
}

// Pod is the subset of the spec's Pod view the adapter consumes.
type Pod struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Image  string `json:"image"`
	Status string `json:"status"`

	// Actions lists the state transitions valid for the current
	// status, published by the API itself.
	Actions []string `json:"actions"`

	// GPU is present for GPU pods, nil for CPU pods. After a
	// resume, Count can legitimately be 0: Runpod documents that
	// a stopped pod's GPUs may have been rented out, in which
	// case start succeeds with zero GPUs attached.
	GPU *GPU `json:"gpu"`

	// CPU is present for CPU pods, nil for GPU pods.
	CPU *CPU `json:"cpu"`

	SSH          *SSH    `json:"ssh"`
	Cloud        string  `json:"cloud"`
	DataCenterID string  `json:"dataCenterId"`
	Mounts       *Mounts `json:"mounts"`

	// CostPerHr is the current cost in USD per hour; the API
	// reports 0.0 when the pod is EXITED or TERMINATED, which is
	// the measurable form of "stopped pods bill storage only".
	CostPerHr float64 `json:"cost"`
}

// CreateParams is the subset of the spec's CreatePodRequest the
// adapter threads through. Exactly one of GPUTypeID or
// CPUFlavorID must be set — the API demands exactly one of
// gpu/cpu — and the adapter validates this before any request is
// built.
type CreateParams struct {
	// Name is required by the v2 API.
	Name string

	// Image is the container image. Required by the API unless
	// TemplateID supplies one.
	Image string

	// TemplateID bases the pod on a Runpod template; body fields
	// override the template's.
	TemplateID string

	// GPUTypeID selects the GPU catalog type (gpu.id), verbatim.
	GPUTypeID string
	// GPUCount is gpu.count; zero is normalized to 1 by the
	// adapter before it gets here.
	GPUCount int

	// CPUFlavorID selects a CPU flavor (cpu.id) and makes this a
	// CPU pod, the cheapest thing Runpod rents.
	CPUFlavorID string
	// VCPUCount is cpu.vcpuCount; the API requires a power of
	// two valid for the flavor.
	VCPUCount int

	// CloudType is SECURE or COMMUNITY; empty leaves the
	// server-side default (SECURE).
	CloudType string

	// ContainerDiskGB is the ephemeral container disk (spec
	// field "disk"); wiped on stop. Zero omits the field.
	ContainerDiskGB int

	// VolumeGB attaches host-local persistent storage mounted at
	// VolumePath. Zero omits the mount.
	VolumeGB   int
	VolumePath string

	// DataCenterID pins placement to one data center; empty
	// lets the scheduler choose.
	DataCenterID string

	// Ports are exposed ports as "port/protocol" entries. The
	// adapter always includes "22/tcp" so the direct (full
	// feature) SSH endpoint can exist.
	Ports []string

	// Env sets environment variables. The adapter injects
	// PUBLIC_KEY (sshd authorized_keys convention honored by
	// Runpod official images) and SSH_PUBLIC_KEY (per-pod proxy
	// auth override) when local key material is found.
	Env map[string]string

	// StartSSH asks the provisioner to set up SSH access. With
	// Env["PUBLIC_KEY"] unset it injects the account's
	// registered keys instead; with no registered keys it does
	// nothing.
	StartSSH bool
}

// RunpodClient abstracts the Runpod v2 pod API for testability.
// Production code provides an HTTP-backed implementation; tests
// supply a fake.
type RunpodClient interface {
	// CreatePod provisions a pod. The returned pod is typically
	// still PROVISIONING; poll GetPod to observe readiness.
	CreatePod(
		ctx context.Context, params CreateParams,
	) (*Pod, error)

	// GetPod fetches a pod by ID.
	GetPod(ctx context.Context, id string) (*Pod, error)

	// ListPods returns pods owned by the authenticated user.
	ListPods(ctx context.Context) ([]Pod, error)

	// PodAction triggers a state transition (start/stop) and
	// returns the updated pod. Requesting an action invalid for
	// the pod's current status yields HTTP 409.
	PodAction(
		ctx context.Context, id, action string,
	) (*Pod, error)

	// TerminatePod permanently deletes the pod (HTTP 204).
	// Compute is released and persistent (host-local) storage is
	// destroyed with it.
	TerminatePod(ctx context.Context, id string) error
}
