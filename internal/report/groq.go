package report

import (
	"net/http"
	"strings"
	"time"
)

const groqEndpoint = "https://api.groq.com/openai/v1/chat/completions"

func NewGroqClient(apiKey, model string) *ChatClient {
	return NewGroqClientWithEndpoint(apiKey, model, groqEndpoint, &http.Client{Timeout: 45 * time.Second})
}

func NewGroqClientWithEndpoint(apiKey, model, endpoint string, client *http.Client) *ChatClient {
	model = strings.TrimSpace(model)
	if model == "" {
		model = defaultModel
	}
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}
	return &ChatClient{apiKey: strings.TrimSpace(apiKey), model: model, endpoint: endpoint, provider: "Groq", client: client}
}
