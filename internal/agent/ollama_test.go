package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (fn transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestOllamaProtocol(t *testing.T) {
	client, err := NewOllama("http://127.0.0.1:11434/", "demo-model")
	if err != nil {
		t.Fatal(err)
	}
	client.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.Path != "/api/chat" {
			t.Fatalf("unexpected model request: %s %s", r.Method, r.URL)
		}
		var body struct {
			Model  string            `json:"model"`
			Stream bool              `json:"stream"`
			Format json.RawMessage   `json:"format"`
			Tools  []json.RawMessage `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "demo-model" ||
			body.Stream || len(body.Tools) != 0 || !json.Valid(body.Format) {
			t.Fatalf("invalid structured request: %+v, %v", body, err)
		}
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader(`{"done":true,"message":{"role":"assistant","content":"{}"}}`)),
		}, nil
	})
	reply, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "demo"}}, nil, findingSchema)
	if err != nil || reply.Content != "{}" {
		t.Fatalf("unexpected reply: %+v %v", reply, err)
	}
}
