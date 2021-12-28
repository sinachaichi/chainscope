package main

import (
	"context"
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/api"
	"github.com/sinachaichi/chainscope/internal/blockbook"
	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/stream"
)

func serve(ctx context.Context, a *app, _ []string) error {
	bus, err := stream.OpenBus(a.cfg.RedisURL)
	if err != nil {
		return err
	}
	defer bus.Close()
	origins := api.Origins(a.cfg.AllowedOrigins)
	hub := stream.NewHub(origins.Allowed)
	go bus.Listen(ctx, hub.Broadcast)

	assets := []api.Asset{{
		Path: "bitcoin", Title: "Bitcoin", Metrics: metric.All(), Series: a.store, UTXO: true,
		Node: blockbook.NewClient(a.cfg.BlockbookURL, a.cfg.BlockbookLimit),
	}}
	if a.cfg.EthBlockbookURL != "" {
		assets = append(assets, api.Asset{
			Path: "ethereum", Title: "Ethereum", Metrics: ethereum.Metrics(), Series: a.store.Ethereum(),
			Node: blockbook.NewClient(a.cfg.EthBlockbookURL, a.cfg.BlockbookLimit),
		})
	}
	s := &api.Server{
		Store:   a.store,
		Assets:  assets,
		Socket:  hub,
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
	hub.Close()
	grace, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(grace)
}
