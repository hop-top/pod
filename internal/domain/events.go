package domain

// Event topics for pod lifecycle hooks. Published via
// domain.Service[Pod] WithPublisher middleware.
const (
	TopicPreCreate     = "pod.lifecycle.pre-create"
	TopicPostCreate    = "pod.lifecycle.post-create"
	TopicPreDestroy    = "pod.lifecycle.pre-destroy"
	TopicPostDestroy   = "pod.lifecycle.post-destroy"
	TopicPreStart      = "pod.lifecycle.pre-start"
	TopicPostStart     = "pod.lifecycle.post-start"
	TopicPreStop       = "pod.lifecycle.pre-stop"
	TopicPostStop      = "pod.lifecycle.post-stop"
	TopicStatusChange  = "pod.lifecycle.status-change"
)

// CreateEvent is published before/after pod creation.
type CreateEvent struct {
	Spec PodSpec
}

// PodEvent carries a full pod snapshot.
type PodEvent struct {
	Pod Pod
}

// DestroyedEvent carries only the ID of a destroyed pod.
type DestroyedEvent struct {
	ID string
}

// StatusChangeEvent records a state transition.
type StatusChangeEvent struct {
	Pod       Pod
	OldStatus PodStatus
	NewStatus PodStatus
}
