package report

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGroqClientGenerate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer test-groq-key" {
			t.Errorf("unexpected request method or authorization")
		}
		var body struct {
			Model    string                           `json:"model"`
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body.Model != defaultModel || len(body.Messages) != 2 || body.Messages[1].Content != "summary" {
			t.Errorf("unexpected request: %+v", body)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Ringkasan Groq"}}]}`))
	}))
	defer server.Close()
	client := NewGroqClientWithEndpoint("test-groq-key", "", server.URL, server.Client())
	content, err := client.Generate(context.Background(), "summary")
	if err != nil || content != "Ringkasan Groq" || client.Model() != defaultModel {
		t.Fatalf("content=%q model=%q err=%v", content, client.Model(), err)
	}
}

func TestGroqClientUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	for _, tt := range []struct {
		key  string
		want error
	}{
		{"", ErrAIUnconfigured}, {"test-groq-key", ErrAIUnavailable},
	} {
		client := NewGroqClientWithEndpoint(tt.key, "custom-model", server.URL, server.Client())
		if _, err := client.Generate(context.Background(), "summary"); !errors.Is(err, tt.want) {
			t.Fatalf("key configured=%v: err=%v", tt.key != "", err)
		}
	}
}
