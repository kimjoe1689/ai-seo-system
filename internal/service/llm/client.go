// Package llm contains an OpenAI-compatible chat client (works with OpenAI,
// DeepSeek, Claude through a compatible gateway, or any "relay" station), the
// SEO prompt templates and the article generation pipeline.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Setting keys under which the admin dashboard persists the LLM config.
const (
	KeyBaseURL     = "llm.base_url"
	KeyAPIKey      = "llm.api_key"
	KeyModel       = "llm.model"
	KeyTemperature = "llm.temperature"
	KeyMaxTokens   = "llm.max_tokens"
)

const (
	DefaultBaseURL = "https://api.openai.com/v1"
	DefaultModel   = "gpt-4o-mini"
)

type Config struct {
	BaseURL     string  `json:"base_url"`
	APIKey      string  `json:"api_key"`
	Model       string  `json:"model"`
	Temperature float64 `json:"temperature"`
	MaxTokens   int     `json:"max_tokens"`
}

// ConfigFromSettings builds a Config from a key/value lookup (the settings
// table), falling back to LLM_* environment variables and sane defaults.
func ConfigFromSettings(get func(key string) (string, bool)) Config {
	val := func(key, envKey, def string) string {
		if v, ok := get(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			return v
		}
		return def
	}
	cfg := Config{
		BaseURL:     val(KeyBaseURL, "LLM_BASE_URL", DefaultBaseURL),
		APIKey:      val(KeyAPIKey, "LLM_API_KEY", ""),
		Model:       val(KeyModel, "LLM_MODEL", DefaultModel),
		Temperature: 0.7,
	}
	if t, err := strconv.ParseFloat(val(KeyTemperature, "LLM_TEMPERATURE", "0.7"), 64); err == nil {
		cfg.Temperature = t
	}
	if n, err := strconv.Atoi(val(KeyMaxTokens, "LLM_MAX_TOKENS", "0")); err == nil {
		cfg.MaxTokens = n
	}
	return cfg
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Client struct {
	cfg  Config
	http *http.Client
}

var ErrNotConfigured = errors.New("llm: API key is not configured (Settings -> LLM)")

func NewClient(cfg Config) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: 5 * time.Minute}}
}

// Endpoint returns the final chat completions URL.
func (c *Client) Endpoint() string {
	base := strings.TrimRight(strings.TrimSpace(c.cfg.BaseURL), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	return base + "/chat/completions"
}

type chatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
	Stream      bool      `json:"stream"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

var thinkRe = regexp.MustCompile(`(?s)<think>.*?</think>`)

// Chat sends one non-streaming chat completion request, retrying on 429 / 5xx
// and transport errors with exponential backoff.
func (c *Client) Chat(ctx context.Context, msgs []Message) (string, error) {
	if strings.TrimSpace(c.cfg.APIKey) == "" {
		return "", ErrNotConfigured
	}
	body, err := json.Marshal(chatRequest{
		Model: c.cfg.Model, Messages: msgs, Temperature: c.cfg.Temperature, MaxTokens: c.cfg.MaxTokens,
	})
	if err != nil {
		return "", err
	}

	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(time.Duration(1<<attempt) * time.Second):
			}
		}
		out, retry, err := c.do(ctx, body)
		if err == nil {
			return out, nil
		}
		lastErr = err
		if !retry {
			break
		}
	}
	return "", lastErr
}

func (c *Client) do(ctx context.Context, body []byte) (out string, retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint(), bytes.NewReader(body))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", ctx.Err() == nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", true, err
	}

	var parsed chatResponse
	_ = json.Unmarshal(raw, &parsed)

	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(raw))
		if parsed.Error != nil && parsed.Error.Message != "" {
			msg = parsed.Error.Message
		}
		if len(msg) > 500 {
			msg = msg[:500]
		}
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return "", retryable, fmt.Errorf("llm: HTTP %d: %s", resp.StatusCode, msg)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", false, fmt.Errorf("llm: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return "", true, errors.New("llm: empty response (no choices)")
	}
	text := strings.TrimSpace(thinkRe.ReplaceAllString(parsed.Choices[0].Message.Content, ""))
	if text == "" {
		return "", true, errors.New("llm: empty completion")
	}
	return text, false, nil
}

// Ask is a convenience wrapper for a system + user prompt pair.
func (c *Client) Ask(ctx context.Context, system, user string) (string, error) {
	return c.Chat(ctx, []Message{{Role: "system", Content: system}, {Role: "user", Content: user}})
}
