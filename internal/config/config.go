package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr, DBPath, APIKey, OpenAIKey, OpenAIURL, FastModel, DeepModel string
	Workers, MaxAttempts, RatePerMinute                              int
	RequestTimeout                                                   time.Duration
	FastInputPrice, FastOutputPrice, DeepInputPrice, DeepOutputPrice float64
}

func get(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
func integer(k string, def int) int {
	v, e := strconv.Atoi(get(k, ""))
	if e != nil || v < 1 {
		return def
	}
	return v
}
func decimal(k string) float64 { v, _ := strconv.ParseFloat(get(k, "0"), 64); return v }
func Load() (Config, error) {
	c := Config{Addr: get("LISTEN_ADDR", "127.0.0.1:8080"), DBPath: get("DB_PATH", "data/assistant.db"), APIKey: os.Getenv("APP_BEARER_TOKEN"), OpenAIKey: os.Getenv("OPENAI_API_KEY"), OpenAIURL: get("OPENAI_BASE_URL", "https://api.openai.com/v1"), FastModel: get("FAST_MODEL", "gpt-6-luna"), DeepModel: get("DEEP_MODEL", "gpt-6.2-astra"), Workers: integer("WORKERS", 2), MaxAttempts: integer("MAX_ATTEMPTS", 3), RatePerMinute: integer("RATE_PER_MINUTE", 30), RequestTimeout: time.Duration(integer("OPENAI_TIMEOUT_SECONDS", 180)) * time.Second, FastInputPrice: decimal("FAST_INPUT_USD_PER_M"), FastOutputPrice: decimal("FAST_OUTPUT_USD_PER_M"), DeepInputPrice: decimal("DEEP_INPUT_USD_PER_M"), DeepOutputPrice: decimal("DEEP_OUTPUT_USD_PER_M")}
	if len(strings.TrimSpace(c.APIKey)) < 32 || len(strings.TrimSpace(c.OpenAIKey)) < 20 || strings.HasPrefix(c.APIKey, "replace-with-") || strings.HasPrefix(c.OpenAIKey, "replace-with-") {
		return c, errors.New("APP_BEARER_TOKEN (>=32 chars) and OPENAI_API_KEY are required")
	}
	return c, nil
}
