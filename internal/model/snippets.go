package model

import "fmt"

// Snippet holds a formatted connection example.
type Snippet struct {
	Label string
	Code  string
}

// ConnectionSnippets generates usage examples for a deployed
// model instance.
func ConnectionSnippets(inst ModelInstance) []Snippet {
	endpoint := fmt.Sprintf(
		"http://localhost:%d/v1", inst.Port,
	)
	return []Snippet{
		{
			Label: "curl",
			Code: fmt.Sprintf(
				`curl %s/chat/completions \
  -H "Authorization: Bearer %s" \
  -H "Content-Type: application/json" \
  -d '{"model":"%s","messages":[{"role":"user","content":"hello"}]}'`,
				endpoint, inst.APIKey, inst.ModelID,
			),
		},
		{
			Label: "python",
			Code: fmt.Sprintf(
				`from openai import OpenAI
client = OpenAI(base_url="%s", api_key="%s")
resp = client.chat.completions.create(
    model="%s",
    messages=[{"role": "user", "content": "hello"}],
)
print(resp.choices[0].message.content)`,
				endpoint, inst.APIKey, inst.ModelID,
			),
		},
		{
			Label: "openai-compatible",
			Code: fmt.Sprintf(
				`OPENAI_API_BASE=%s
OPENAI_API_KEY=%s
MODEL=%s`,
				endpoint, inst.APIKey, inst.ModelID,
			),
		},
	}
}
