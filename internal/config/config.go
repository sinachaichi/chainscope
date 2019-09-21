// Package config loads settings from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime settings.
type Config struct {
	HTTPAddr       string
	DatabaseURL    string
	RedisURL       string
	LogLevel       string
	AllowedOrigins []string

	BlockbookURL   string
	BlockbookWSURL string
	BlockbookLimit int

	GlassnodeURL string
	GlassnodeKey string

	Confirmations int
	PollInterval  time.Duration
	RollupLag     time.Duration
	WhaleMinBTC   string
}

// Load reads the environment and applies defaults.
func Load() (Config, error) {
	r := reader{}
	c := Config{
		HTTPAddr:       r.str("HTTP_ADDR", ":7070"),
		DatabaseURL:    r.str("DATABASE_URL", ""),
		RedisURL:       r.str("REDIS_URL", "redis://localhost:6379/1"),
		LogLevel:       r.str("LOG_LEVEL", "info"),
		AllowedOrigins: r.list("ALLOWED_ORIGINS", "*"),
		BlockbookURL:   strings.TrimRight(r.str("BLOCKBOOK_URL", "http://localhost:9130"), "/"),
		BlockbookWSURL: r.str("BLOCKBOOK_WS_URL", "ws://localhost:9130/websocket"),
		BlockbookLimit: r.integer("BLOCKBOOK_CONCURRENCY", 32),
		GlassnodeURL:   strings.TrimRight(r.str("GLASSNODE_URL", "https://api.glassnode.com"), "/"),
		GlassnodeKey:   r.str("GLASSNODE_API_KEY", ""),
		Confirmations:  r.integer("CONFIRMATIONS", 1),
		PollInterval:   r.duration("POLL_INTERVAL", 10*time.Second),
		RollupLag:      r.duration("ROLLUP_LAG", time.Hour),
		WhaleMinBTC:    r.str("WHALE_MIN_BTC", "1"),
	}
	if c.DatabaseURL == "" {
		r.fail("DATABASE_URL", "is required")
	}
	if c.BlockbookLimit < 1 {
		r.fail("BLOCKBOOK_CONCURRENCY", "must be at least 1")
	}
	if c.Confirmations < 0 {
		r.fail("CONFIRMATIONS", "must not be negative")
	}
	if c.PollInterval <= 0 {
		r.fail("POLL_INTERVAL", "must be positive")
	}
	if len(r.errs) > 0 {
		return Config{}, fmt.Errorf("config: %s", strings.Join(r.errs, "; "))
	}
	return c, nil
}

// reader collects every problem so the user can fix them at once.
type reader struct{ errs []string }

func (r *reader) fail(key, msg string) { r.errs = append(r.errs, key+" "+msg) }

func (r *reader) str(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func (r *reader) list(key, def string) []string {
	var out []string
	for _, p := range strings.Split(r.str(key, def), ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (r *reader) integer(key string, def int) int {
	n, err := strconv.Atoi(r.str(key, strconv.Itoa(def)))
	if err != nil {
		r.fail(key, "must be an integer")
	}
	return n
}

func (r *reader) duration(key string, def time.Duration) time.Duration {
	d, err := time.ParseDuration(r.str(key, def.String()))
	if err != nil {
		r.fail(key, "must be a duration such as 10s")
	}
	return d
}
