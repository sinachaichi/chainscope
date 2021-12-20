// Package api serves the public HTTP and WebSocket interface.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/blockbook"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

// Store is the data shared by all assets.
type Store interface {
	Ping(ctx context.Context) error
	ValidKey(ctx context.Context, key string) (bool, error)
	Tags(ctx context.Context, addrs []string) (map[string]string, error)
}

// Series reads the values of one asset.
type Series interface {
	Series(ctx context.Context, f metric.Frame, name string, q store.Query) ([]store.Point, error)
	BlockSeries(ctx context.Context, name string, q store.Query) ([]store.Point, error)
}

// Node is the part of Blockbook behind the explorer endpoints.
type Node interface {
	Status(ctx context.Context) (blockbook.Status, error)
	Raw(ctx context.Context, path string, q url.Values) (json.RawMessage, error)
}

// Asset is one coin of the API. Its routes start with its path.
type Asset struct {
	Path    string // such as bitcoin
	Title   string
	Metrics []metric.Metric
	Series  Series
	Node    Node
	UTXO    bool // the chain has unspent outputs
}

// Server builds the HTTP handler.
type Server struct {
	Store   Store
	Assets  []Asset
	Socket  http.Handler
	Origins Origins
	Log     *zap.Logger
	Now     func() time.Time
}

// Handler returns the router with all endpoints.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, s.observe, middleware.Recoverer, s.Origins.cors)

	r.Get("/healthz", s.health)
	r.Method(http.MethodGet, "/metrics", promhttp.Handler())
	r.Get("/docs", docsPage)
	r.Get("/openapi.json", s.openAPI)
	r.Method(http.MethodGet, "/ws/", s.Socket)

	for _, a := range s.Assets {
		s.routes(r, &coin{Asset: a, Server: s})
	}
	return r
}

// coin serves the endpoints of one asset.
type coin struct {
	Asset
	*Server
}

func (s *Server) routes(r chi.Router, c *coin) {
	r.Route("/"+c.Path+"/api", func(r chi.Router) {
		r.Get("/metrics", c.listMetrics)
		r.Get("/status", c.status)
		r.Group(func(r chi.Router) {
			r.Use(s.requireKey)
			r.Get("/blocks/{id}", c.block)
			r.Get("/transactions/{id}", c.transaction)
			r.Get("/addresses/{address}", c.address)
			r.Get("/balances/{address}", c.balance)
			if c.UTXO {
				r.Get("/utxos/{address}", c.utxos)
			}
			r.Get("/tickers", c.tickers)
			r.Get("/wallets/{address}", c.wallet)
			r.Get("/{metric}", c.series(false))
		})
	})
	// The free tier has daily data older than one year.
	r.Get("/"+c.Path+"/api_test/{metric}", c.series(true))
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Store.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database is not reachable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (c *coin) listMetrics(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, c.Metrics)
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// fail hides internal errors from the client and logs them.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, blockbook.ErrNotFound), errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case r.Context().Err() != nil:
		// The client is gone.
	default:
		s.Log.Error("request failed", zap.String("path", r.URL.Path), zap.Error(err),
			zap.String("request_id", middleware.GetReqID(r.Context())))
		writeError(w, http.StatusBadGateway, "the data source failed, try again later")
	}
}
