package httpapi

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"example.com/apple-watch-assistant/internal/service"
)

type Server struct {
	Service *service.Service
	Token   string
	Log     *slog.Logger
	Rate    int
	mu      sync.Mutex
	hits    map[string][]time.Time
}

func New(s *service.Service, token string, rate int, log *slog.Logger) *Server {
	return &Server{s, token, log, rate, sync.Mutex{}, map[string][]time.Time{}}
}
func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, msg string) {
	write(w, status, map[string]string{"error": msg})
}
func (a *Server) limited(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	recent := a.hits[host][:0]
	for _, t := range a.hits[host] {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= a.Rate {
		a.hits[host] = recent
		return true
	}
	a.hits[host] = append(recent, now)
	if len(a.hits) > 10000 {
		for k, v := range a.hits {
			if len(v) == 0 || now.Sub(v[len(v)-1]) > time.Minute {
				delete(a.hits, k)
			}
		}
	}
	return false
}
func (a *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")), []byte(a.Token)) != 1 || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			fail(w, 401, "unauthorized")
			return
		}
		if a.limited(r) {
			w.Header().Set("Retry-After", "60")
			fail(w, 429, "rate limit exceeded")
			return
		}
		next(w, r)
	}
}
func (a *Server) Handler(static http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if err := a.Service.Store.DB.PingContext(r.Context()); err != nil {
			fail(w, 503, "database unavailable")
			return
		}
		write(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/v1/tasks", a.auth(a.create))
	mux.HandleFunc("GET /api/v1/tasks/latest", a.auth(a.latest))
	mux.HandleFunc("GET /api/v1/tasks/{id}", a.auth(a.get))
	mux.HandleFunc("GET /api/v1/history", a.auth(a.history))
	mux.HandleFunc("DELETE /api/v1/history", a.auth(a.clear))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		static.ServeHTTP(w, r)
	}))
	return mux
}
func (a *Server) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var v struct {
		Mode           string `json:"mode"`
		Question       string `json:"question"`
		ConversationID string `json:"conversation_id"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		fail(w, 400, "invalid JSON")
		return
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		fail(w, 400, "unexpected JSON content")
		return
	}
	t, err := a.Service.Create(r.Context(), v.Mode, v.Question, v.ConversationID)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	w.Header().Set("Location", "/api/v1/tasks/"+t.ID)
	write(w, 202, t)
}
func (a *Server) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if len(id) != 32 {
		fail(w, 404, "not found")
		return
	}
	t, err := a.Service.Store.Get(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "not found")
		return
	}
	if err != nil {
		a.internal(w, err)
		return
	}
	write(w, 200, t)
}
func (a *Server) latest(w http.ResponseWriter, r *http.Request) {
	t, err := a.Service.Store.Latest(r.Context())
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "no tasks yet")
		return
	}
	if err != nil {
		a.internal(w, err)
		return
	}
	write(w, 200, t)
}
func (a *Server) history(w http.ResponseWriter, r *http.Request) {
	limit := 50
	offset := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > 100 {
			fail(w, 400, "limit must be 1..100")
			return
		}
		limit = n
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 0 {
			fail(w, 400, "invalid offset")
			return
		}
		offset = n
	}
	tasks, err := a.Service.Store.List(r.Context(), limit, offset)
	if err != nil {
		a.internal(w, err)
		return
	}
	write(w, 200, map[string]any{"tasks": tasks, "limit": limit, "offset": offset})
}
func (a *Server) clear(w http.ResponseWriter, r *http.Request) {
	if err := a.Service.Store.DeleteAll(r.Context()); err != nil {
		a.internal(w, err)
		return
	}
	w.WriteHeader(204)
}
func (a *Server) internal(w http.ResponseWriter, err error) {
	a.Log.Error("request failed", "error", err)
	fail(w, 500, "internal server error")
}
