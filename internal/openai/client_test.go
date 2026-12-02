package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGenerate(t *testing.T) {
	c := New("test-key", "https://example.test", time.Second)
	c.HTTP.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/responses" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected request")
			return nil, nil
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["store"] != false || body["model"] != "test-model" {
			t.Errorf("unexpected payload: %v", body)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Hello"}]}],"usage":{"input_tokens":7,"output_tokens":3}}`)), Header: make(http.Header)}, nil
	})
	r, err := c.Generate(context.Background(), "test-model", "short", []Message{{"user", "Hi"}}, 50)
	if err != nil || r.Text != "Hello" || r.InputTokens != 7 || r.OutputTokens != 3 {
		t.Fatalf("result=%+v err=%v", r, err)
	}
}

func TestTemporaryError(t *testing.T) {
	c := New("test-key", "https://example.test", time.Second)
	c.HTTP.Transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"try later"}}`)), Header: make(http.Header)}, nil
	})
	_, err := c.Generate(context.Background(), "model", "", nil, 20)
	a, ok := err.(*APIError)
	if !ok || !a.Temporary || a.Status != 429 {
		t.Fatalf("error=%v", err)
	}
}
