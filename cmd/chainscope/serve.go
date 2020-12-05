package main

import (
	"context"
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/api"
	"github.com/sinachaichi/chainscope/internal/blockbook"
)

func serve(ctx context.Context, a *app, _ []string) error {
	origins := api.Origins(a.cfg.AllowedOrigins)

	s := &api.Server{
		Store:   a.store,
		Node:    blockbook.NewClient(a.cfg.BlockbookURL, a.cfg.BlockbookLimit),
		Origins: origins,
		Log:     a.log,
		Now:     time.Now,
	}
	srv := &http.Server{
		Addr:              a.cfg.HTTPAddr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	a.log.Info("api listening", zap.String("addr", a.cfg.HTTPAddr))
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	grace, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(grace)
}
