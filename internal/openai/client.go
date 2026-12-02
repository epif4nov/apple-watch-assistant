package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type Result struct {
	Text                      string
	InputTokens, OutputTokens int
}
type Generator interface {
	Generate(context.Context, string, string, []Message, int) (Result, error)
}
type APIError struct {
	Status    int
	Detail    string
	Temporary bool
}

func (e *APIError) Error() string { return fmt.Sprintf("OpenAI HTTP %d: %s", e.Status, e.Detail) }

type Client struct {
	Key, BaseURL string
	HTTP         *http.Client
}

func New(key, url string, timeout time.Duration) *Client {
	return &Client{key, strings.TrimRight(url, "/"), &http.Client{Timeout: timeout}}
}
func (c *Client) Generate(ctx context.Context, model, instructions string, messages []Message, maxTokens int) (Result, error) {
	body, _ := json.Marshal(map[string]any{"model": model, "instructions": instructions, "input": messages, "max_output_tokens": maxTokens, "store": false})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/responses", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return Result{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var v struct {
			Error struct {
				Message string `json:"message"`
			}
		}
		_ = json.Unmarshal(data, &v)
		msg := v.Error.Message
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return Result{}, &APIError{resp.StatusCode, msg, resp.StatusCode == 408 || resp.StatusCode == 409 || resp.StatusCode == 429 || resp.StatusCode >= 500}
	}
	var v struct {
		Status string `json:"status"`
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage struct {
			Input  int `json:"input_tokens"`
			Output int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err = json.Unmarshal(data, &v); err != nil {
		return Result{}, err
	}
	var text []string
	for _, o := range v.Output {
		for _, p := range o.Content {
			if p.Type == "output_text" {
				text = append(text, p.Text)
			}
		}
	}
	if v.Status != "completed" || len(text) == 0 {
		return Result{}, errors.New("OpenAI returned no completed text")
	}
	return Result{strings.Join(text, "\n"), v.Usage.Input, v.Usage.Output}, nil
}
