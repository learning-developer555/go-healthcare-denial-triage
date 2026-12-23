package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxModelResponse = 1 << 20

type Ollama struct {
	endpoint string
	model    string
	client   *http.Client
}

func NewOllama(baseURL, model string) (*Ollama, error) {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("OLLAMA_URL must be an HTTP(S) base URL without credentials, query, or fragment")
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return nil, fmt.Errorf("OLLAMA_MODEL is required")
	}
	return &Ollama{
		endpoint: u.JoinPath("api", "chat").String(),
		model:    model,
		client: &http.Client{
			Timeout:       95 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type ollamaTool struct {
	Type     string         `json:"type"`
	Function map[string]any `json:"function"`
}

func (o *Ollama) Chat(ctx context.Context, messages []Message, tools []Tool, format json.RawMessage) (Message, error) {
	var available []ollamaTool
	for _, tool := range tools {
		available = append(available, ollamaTool{Type: "function", Function: map[string]any{
			"name": tool.Name, "description": tool.Description,
			"parameters": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		}})
	}
	data, err := json.Marshal(struct {
		Model     string          `json:"model"`
		Messages  []Message       `json:"messages"`
		Tools     []ollamaTool    `json:"tools,omitempty"`
		Format    json.RawMessage `json:"format,omitempty"`
		Stream    bool            `json:"stream"`
		Think     bool            `json:"think"`
		KeepAlive string          `json:"keep_alive"`
		Options   map[string]any  `json:"options"`
	}{o.model, messages, available, format, false, false, "2m", map[string]any{
		"temperature": 0, "num_predict": 384, "num_ctx": 8192,
	}})
	if err != nil {
		return Message{}, fmt.Errorf("encode model request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint, bytes.NewReader(data))
	if err != nil {
		return Message{}, fmt.Errorf("%w: construct chat request: %w", ErrModelUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.client.Do(req)
	if err != nil {
		return Message{}, fmt.Errorf("%w: chat request failed: %w", ErrModelUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Message{}, fmt.Errorf("%w: chat returned HTTP %d", ErrModelUnavailable, resp.StatusCode)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, maxModelResponse+1))
	if err != nil {
		return Message{}, fmt.Errorf("%w: read chat response: %w", ErrModelUnavailable, err)
	}
	if len(data) > maxModelResponse {
		return Message{}, fmt.Errorf("%w: response exceeds size limit", ErrInvalidFinding)
	}
	var result struct {
		Message Message `json:"message"`
		Done    bool    `json:"done"`
	}
	if err := json.Unmarshal(data, &result); err != nil || !result.Done || result.Message.Role != "assistant" {
		return Message{}, fmt.Errorf("%w: incomplete or malformed chat response", ErrInvalidFinding)
	}
	return result.Message, nil
}
