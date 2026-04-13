package launch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAgent_complete(t *testing.T) {
	resp := chatResponse{
		Choices: []chatChoice{
			{Message: chatMessage{
				Role:    "assistant",
				Content: "Hello!",
			}},
		},
	}

	srv := httptest.NewServer(
		http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/chat/completions" {
					t.Errorf("unexpected path: %s",
						r.URL.Path,
					)
				}
				if r.Header.Get("Authorization") !=
					"Bearer sk-test" {
					t.Error("missing auth header")
				}

				w.Header().Set(
					"Content-Type", "application/json",
				)
				json.NewEncoder(w).Encode(resp)
			},
		),
	)
	defer srv.Close()

	agent := NewAgent(srv.URL, "sk-test")

	history := []chatMessage{
		{Role: "user", Content: "Hi"},
	}
	reply, err := agent.complete(
		context.Background(), "test-model", history,
	)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if reply != "Hello!" {
		t.Errorf("want Hello!, got %q", reply)
	}
}

func TestAgent_complete_errorStatus(t *testing.T) {
	srv := httptest.NewServer(
		http.HandlerFunc(
			func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte("bad request"))
			},
		),
	)
	defer srv.Close()

	agent := NewAgent(srv.URL, "")

	_, err := agent.complete(
		context.Background(),
		"test",
		[]chatMessage{{Role: "user", Content: "Hi"}},
	)
	if err == nil {
		t.Fatal("expected error on bad status")
	}
}
