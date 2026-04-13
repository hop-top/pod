package domain

import "testing"

func TestEventTopics(t *testing.T) {
	topics := map[string]string{
		"pre-create":    TopicPreCreate,
		"post-create":   TopicPostCreate,
		"pre-destroy":   TopicPreDestroy,
		"post-destroy":  TopicPostDestroy,
		"pre-start":     TopicPreStart,
		"post-start":    TopicPostStart,
		"pre-stop":      TopicPreStop,
		"post-stop":     TopicPostStop,
		"status-change": TopicStatusChange,
	}
	for name, topic := range topics {
		t.Run(name, func(t *testing.T) {
			want := "pod.lifecycle." + name
			if topic != want {
				t.Errorf("%s = %q, want %q", name, topic, want)
			}
		})
	}
}
