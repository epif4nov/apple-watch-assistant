package repository

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"time"

	"example.com/apple-watch-assistant/internal/model"
	_ "modernc.org/sqlite"
)

type Store struct{ DB *sql.DB }

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		`PRAGMA journal_mode=WAL`, `PRAGMA busy_timeout=5000`,
		`CREATE TABLE IF NOT EXISTS tasks (id TEXT PRIMARY KEY, conversation_id TEXT NOT NULL, mode TEXT NOT NULL, model TEXT NOT NULL, question TEXT NOT NULL, answer TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, error TEXT NOT NULL DEFAULT '', attempts INTEGER NOT NULL DEFAULT 0, input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0, cost_usd REAL NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS tasks_conversation ON tasks(conversation_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS tasks_status ON tasks(status, created_at)`,
	} {
		if _, err = db.Exec(q); err != nil {
			db.Close()
			return nil, err
		}
	}
	return &Store{db}, nil
}

const columns = `id,conversation_id,mode,model,question,answer,status,error,attempts,input_tokens,output_tokens,cost_usd,created_at,updated_at`

func scan(s interface{ Scan(...any) error }) (model.Task, error) {
	var t model.Task
	err := s.Scan(&t.ID, &t.ConversationID, &t.Mode, &t.Model, &t.Question, &t.Answer, &t.Status, &t.Error, &t.Attempts, &t.InputTokens, &t.OutputTokens, &t.CostUSD, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}
func (s *Store) Create(ctx context.Context, t model.Task) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO tasks (`+columns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, t.ID, t.ConversationID, t.Mode, t.Model, t.Question, t.Answer, t.Status, t.Error, t.Attempts, t.InputTokens, t.OutputTokens, t.CostUSD, t.CreatedAt, t.UpdatedAt)
	return err
}
func (s *Store) Get(ctx context.Context, id string) (model.Task, error) {
	return scan(s.DB.QueryRowContext(ctx, `SELECT `+columns+` FROM tasks WHERE id=?`, id))
}
func (s *Store) Latest(ctx context.Context) (model.Task, error) {
	return scan(s.DB.QueryRowContext(ctx, `SELECT `+columns+` FROM tasks ORDER BY created_at DESC,id DESC LIMIT 1`))
}
func (s *Store) List(ctx context.Context, limit, offset int) ([]model.Task, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+columns+` FROM tasks ORDER BY created_at DESC,id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Task{}
	for rows.Next() {
		t, e := scan(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (s *Store) Context(ctx context.Context, conversation string, limit int) ([]model.Task, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+columns+` FROM (SELECT `+columns+` FROM tasks WHERE conversation_id=? AND status='completed' ORDER BY created_at DESC LIMIT ?) ORDER BY created_at ASC`, conversation, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Task{}
	for rows.Next() {
		t, e := scan(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (s *Store) DeleteAll(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM tasks`)
	return err
}
func (s *Store) Recover(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE tasks SET status='pending',updated_at=? WHERE status='processing'`, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}
func (s *Store) Claim(ctx context.Context) (model.Task, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return model.Task{}, err
	}
	defer tx.Rollback()
	t, err := scan(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM tasks WHERE status='pending' AND updated_at<=? ORDER BY created_at ASC LIMIT 1`, time.Now().UTC().Format(time.RFC3339Nano)))
	if err != nil {
		return t, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE tasks SET status='processing',attempts=attempts+1,updated_at=? WHERE id=? AND status='pending'`, time.Now().UTC().Format(time.RFC3339Nano), t.ID)
	if err != nil {
		return t, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return t, errors.New("claim conflict")
	}
	if err = tx.Commit(); err != nil {
		return t, err
	}
	t.Attempts++
	t.Status = "processing"
	return t, nil
}
func (s *Store) Finish(ctx context.Context, t model.Task) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE tasks SET answer=?,status=?,error=?,input_tokens=?,output_tokens=?,cost_usd=?,updated_at=? WHERE id=? AND status='processing'`, t.Answer, t.Status, t.Error, t.InputTokens, t.OutputTokens, t.CostUSD, time.Now().UTC().Format(time.RFC3339Nano), t.ID)
	return err
}
func (s *Store) Retry(ctx context.Context, id string, delay time.Duration, msg string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE tasks SET status='pending',error=?,updated_at=? WHERE id=? AND status='processing'`, msg, time.Now().UTC().Add(delay).Format(time.RFC3339Nano), id)
	return err
}
