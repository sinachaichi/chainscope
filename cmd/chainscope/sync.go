package main

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/blockbook"
	"github.com/sinachaichi/chainscope/internal/ingest"
	"github.com/sinachaichi/chainscope/internal/rollup"
	"github.com/sinachaichi/chainscope/internal/telemetry"
)

func syncChain(ctx context.Context, a *app, _ []string) error {
	node := blockbook.NewClient(a.cfg.BlockbookURL, a.cfg.BlockbookLimit)
	prices := ingest.NewPrices(a.store, node)
	blocks := &ingest.Service{
		Node: node, Source: blockbook.NewReader(node, prices), Ledger: a.store, Cache: prices,
		Confirmations: a.cfg.Confirmations, Log: a.log,
	}
	series := &rollup.Runner{Store: a.store, Chain: rollup.Bitcoin{BitcoinBlocks: a.store}, Lag: a.cfg.RollupLag, Log: a.log}

	for ctx.Err() == nil {
		more, err := blocks.Step(ctx)
		if err == nil {
			err = series.Run(ctx)
		}
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			a.log.Error("sync failed, will retry", zap.Error(err))
		} else if last, err := a.store.LastBlock(ctx); err == nil {
			telemetry.StoredHeight.Set(float64(last.Height))
		}
		if err != nil || !more {
			select {
			case <-ctx.Done():
			case <-time.After(a.cfg.PollInterval):
			}
		}
	}
	return nil
}
