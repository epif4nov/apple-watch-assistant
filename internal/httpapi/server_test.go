package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"example.com/apple-watch-assistant/internal/config"
	"example.com/apple-watch-assistant/internal/openai"
	"example.com/apple-watch-assistant/internal/repository"
	"example.com/apple-watch-assistant/internal/service"
)

type fakeAI struct{}

func (fakeAI) Generate(_ context.Context, _ string, _ string, _ []openai.Message, _ int) (openai.Result, error) {
	return openai.Result{Text: "Тестовый ответ", InputTokens: 12, OutputTokens: 6}, nil
}
func TestTaskLifecycle(t *testing.T) {
	store, err := repository.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.DB.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cfg := config.Config{FastModel: "fast", DeepModel: "deep", Workers: 1, MaxAttempts: 2, RatePerMinute: 50, FastInputPrice: 1, FastOutputPrice: 2}
	svc := service.New(store, fakeAI{}, cfg, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err = svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); svc.Wait() }()
	token := "12345678901234567890123456789012"
	h := New(svc, token, 50, svc.Log).Handler(http.NotFoundHandler())
	req := httptest.NewRequest("POST", "/api/v1/tasks", bytes.NewBufferString(`{"mode":"fast","question":"Привет"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	r := httptest.NewRecorder()
	h.ServeHTTP(r, req)
	if r.Code != 202 {
		t.Fatalf("create: %d %s", r.Code, r.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err = json.Unmarshal(r.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		got, e := store.Get(ctx, created.ID)
		if e != nil {
			t.Fatal(e)
		}
		if got.Status == "completed" {
			if got.Answer != "Тестовый ответ" || got.InputTokens != 12 || got.CostUSD <= 0 {
				t.Fatalf("bad result: %+v", got)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
	unauth := httptest.NewRecorder()
	h.ServeHTTP(unauth, httptest.NewRequest("GET", "/api/v1/history", nil))
	if unauth.Code != 401 {
		t.Fatalf("unauthorized: %d", unauth.Code)
	}
	clear := httptest.NewRequest("DELETE", "/api/v1/history", nil)
	clear.Header.Set("Authorization", "Bearer "+token)
	r = httptest.NewRecorder()
	h.ServeHTTP(r, clear)
	if r.Code != 204 {
		t.Fatalf("clear: %d", r.Code)
	}
}
