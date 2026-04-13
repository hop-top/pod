package launch

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

// Agent provides interactive chat with a model endpoint.
type Agent struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
}

// NewAgent creates an agent targeting a model endpoint.
func NewAgent(baseURL, apiKey string) *Agent {
	return &Agent{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		APIKey:     apiKey,
		HTTPClient: http.DefaultClient,
	}
}

// chatMessage is a single message in the conversation.
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// chatRequest is the request body for /v1/chat/completions.
type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
}

// chatChoice is one choice in the response.
type chatChoice struct {
	Message chatMessage `json:"message"`
}

// chatResponse is the response body.
type chatResponse struct {
	Choices []chatChoice `json:"choices"`
}

// Chat runs an interactive stdin/stdout chat loop.
func (a *Agent) Chat(
	ctx context.Context,
	modelID string,
	contextFiles []string,
) error {
	history := make([]chatMessage, 0, 16)

	// Inject context files as system message.
	if len(contextFiles) > 0 {
		content, err := a.loadContext(contextFiles)
		if err != nil {
			return fmt.Errorf("load context: %w", err)
		}
		history = append(history, chatMessage{
			Role:    "system",
			Content: content,
		})
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(
		make([]byte, 0, 64*1024), 1024*1024,
	)
	fmt.Print("> ")

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			fmt.Print("> ")
			continue
		}
		if line == "/quit" || line == "/exit" {
			break
		}

		history = append(history, chatMessage{
			Role:    "user",
			Content: line,
		})

		reply, err := a.complete(ctx, modelID, history)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			fmt.Print("> ")
			continue
		}

		history = append(history, chatMessage{
			Role:    "assistant",
			Content: reply,
		})
		fmt.Println(reply)
		fmt.Print("> ")
	}

	return scanner.Err()
}

// complete sends a chat completion request and returns
// the assistant reply.
func (a *Agent) complete(
	ctx context.Context,
	modelID string,
	history []chatMessage,
) (string, error) {
	body, err := json.Marshal(chatRequest{
		Model:    modelID,
		Messages: history,
	})
	if err != nil {
		return "", fmt.Errorf("marshal: %w", err)
	}

	url := a.BaseURL + "/v1/chat/completions"
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, url, bytes.NewReader(body),
	)
	if err != nil {
		return "", fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if a.APIKey != "" {
		req.Header.Set(
			"Authorization", "Bearer "+a.APIKey,
		)
	}

	resp, err := a.HTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf(
			"status %d: %s",
			resp.StatusCode, string(b),
		)
	}

	var chatResp chatResponse
	if err := json.NewDecoder(resp.Body).Decode(
		&chatResp,
	); err != nil {
		return "", fmt.Errorf("decode: %w", err)
	}

	if len(chatResp.Choices) == 0 {
		return "", fmt.Errorf("no choices in response")
	}

	return chatResp.Choices[0].Message.Content, nil
}

// loadContext reads files and returns a concatenated
// context string for the system prompt.
func (a *Agent) loadContext(
	paths []string,
) (string, error) {
	var sb strings.Builder
	sb.WriteString("Context files:\n\n")

	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", p, err)
		}
		sb.WriteString("--- " + p + " ---\n")
		sb.Write(data)
		sb.WriteString("\n\n")
	}

	return sb.String(), nil
}
