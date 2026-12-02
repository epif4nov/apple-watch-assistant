package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"example.com/apple-watch-assistant/internal/config"
	"example.com/apple-watch-assistant/internal/model"
	"example.com/apple-watch-assistant/internal/openai"
	"example.com/apple-watch-assistant/internal/repository"
)

type Service struct {
	Store  *repository.Store
	AI     openai.Generator
	Config config.Config
	Log    *slog.Logger
	wake   chan struct{}
	wg     sync.WaitGroup
}

func New(s *repository.Store, ai openai.Generator, c config.Config, log *slog.Logger) *Service {
	return &Service{s, ai, c, log, make(chan struct{}, 1), sync.WaitGroup{}}
}
func id() string { b := make([]byte, 16); _, _ = rand.Read(b); return hex.EncodeToString(b) }
func (s *Service) Create(ctx context.Context, mode, question, conversation string) (model.Task, error) {
	question = strings.TrimSpace(question)
	if mode != "fast" && mode != "deep" {
		return model.Task{}, errors.New("mode must be fast or deep")
	}
	if question == "" || len([]rune(question)) > 4000 {
		return model.Task{}, errors.New("question must contain 1–4000 characters")
	}
	if conversation == "" {
		conversation = id()
	}
	if len(conversation) > 100 {
		return model.Task{}, errors.New("conversation_id is too long")
	}
	m := s.Config.FastModel
	if mode == "deep" {
		m = s.Config.DeepModel
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	t := model.Task{ID: id(), ConversationID: conversation, Mode: mode, Model: m, Question: question, Status: "pending", CreatedAt: now, UpdatedAt: now}
	if err := s.Store.Create(ctx, t); err != nil {
		return t, err
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return t, nil
}
func (s *Service) Start(ctx context.Context) error {
	if err := s.Store.Recover(ctx); err != nil {
		return err
	}
	for i := 0; i < s.Config.Workers; i++ {
		s.wg.Add(1)
		go s.worker(ctx)
	}
	return nil
}
func (s *Service) Wait() { s.wg.Wait() }
func (s *Service) worker(ctx context.Context) {
	defer s.wg.Done()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.wake:
		}
		for ctx.Err() == nil {
			t, err := s.Store.Claim(ctx)
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			if err != nil {
				s.Log.Error("claim task", "error", err)
				break
			}
			s.run(ctx, t)
		}
	}
}
func (s *Service) run(ctx context.Context, t model.Task) {
	history, err := s.Store.Context(ctx, t.ConversationID, 10)
	if err != nil {
		s.Log.Error("load context", "error", err)
	}
	messages := make([]openai.Message, 0, len(history)*2+1)
	for _, h := range history {
		if h.ID == t.ID {
			continue
		}
		messages = append(messages, openai.Message{Role: "user", Content: h.Question}, openai.Message{Role: "assistant", Content: h.Answer})
	}
	messages = append(messages, openai.Message{Role: "user", Content: t.Question})
	instructions := "Answer in the user's language. Be concise, plain text, suitable for a small Apple Watch screen."
	max := 500
	if t.Mode == "deep" {
		instructions = "Answer in the user's language. Solve carefully and explain clearly in plain text."
		max = 4000
	}
	result, err := s.AI.Generate(ctx, t.Model, instructions, messages, max)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		var api *openai.APIError
		temporary := !errors.As(err, &api) || api.Temporary
		if temporary && t.Attempts < s.Config.MaxAttempts {
			delay := time.Duration(1<<min(t.Attempts, 5)) * time.Second
			_ = s.Store.Retry(ctx, t.ID, delay, "temporary upstream error")
			s.Log.Warn("task retry", "task_id", t.ID, "attempt", t.Attempts)
			return
		}
		t.Status = "failed"
		t.Error = "Generation failed. Check server configuration."
		if errors.As(err, &api) {
			t.Error = fmt.Sprintf("OpenAI request failed (HTTP %d). Check model and account.", api.Status)
			s.Log.Error("task failed", "task_id", t.ID, "upstream_status", api.Status)
		} else {
			s.Log.Error("task failed", "task_id", t.ID, "kind", "transport_or_response")
		}
		_ = s.Store.Finish(ctx, t)
		return
	}
	t.Status = "completed"
	t.Answer = result.Text
	t.Error = ""
	t.InputTokens = result.InputTokens
	t.OutputTokens = result.OutputTokens
	in, out := s.Config.FastInputPrice, s.Config.FastOutputPrice
	if t.Mode == "deep" {
		in, out = s.Config.DeepInputPrice, s.Config.DeepOutputPrice
	}
	t.CostUSD = (float64(t.InputTokens)*in + float64(t.OutputTokens)*out) / 1e6
	if err = s.Store.Finish(ctx, t); err != nil {
		s.Log.Error("finish task", "task_id", t.ID, "error", err)
	}
}
