package main

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/blockbook"
	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/ingest"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/rollup"
	"github.com/sinachaichi/chainscope/internal/telemetry"
)

// follower is the sync of one asset.
type follower struct {
	step   func(context.Context) (bool, error)
	height func(context.Context) (int, error)
	series *rollup.Runner
}

func syncChain(ctx context.Context, a *app, args []string) error {
	asset, err := a.parseAsset("sync", args)
	if err != nil {
		return err
	}
	f := a.bitcoin()
	if asset == metric.Ethereum {
		if a.cfg.EthBlockbookURL == "" || a.cfg.EthRPCURL == "" {
			return errors.New("ETH_BLOCKBOOK_URL and ETH_RPC_URL are not set")
		}
		f = a.ethereum()
	}
	log := a.log.With(zap.String("asset", string(asset)))
	stored := telemetry.StoredHeight.WithLabelValues(string(asset))

	for ctx.Err() == nil {
		more, err := f.step(ctx)
		if err == nil {
			err = f.series.Run(ctx)
		}
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			log.Error("sync failed, will retry", zap.Error(err))
		} else if height, err := f.height(ctx); err == nil {
			stored.Set(float64(height))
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

func (a *app) bitcoin() follower {
	node := blockbook.NewClient(a.cfg.BlockbookURL, a.cfg.BlockbookLimit)
	prices := ingest.NewPrices(a.store, node)
	s := &ingest.Service{
		Node: node, Source: blockbook.NewReader(node, prices), Ledger: a.store, Cache: prices,
		Confirmations: a.cfg.Confirmations, Log: a.log,
	}
	return follower{
		step: s.Step,
		height: func(ctx context.Context) (int, error) {
			b, err := a.store.LastBlock(ctx)
			return b.Height, err
		},
		series: &rollup.Runner{Store: a.store, Chain: rollup.Bitcoin{BitcoinBlocks: a.store}, Lag: a.cfg.RollupLag, Log: a.log},
	}
}

func (a *app) ethereum() follower {
	node := blockbook.NewClient(a.cfg.EthBlockbookURL, a.cfg.BlockbookLimit)
	rpc, ledger := ethereum.NewRPC(a.cfg.EthRPCURL), a.store.Ethereum()
	prices := ingest.NewPrices(ledger, node)
	s := &ingest.Ethereum{
		Tip: node, Source: &ethereum.Reader{Blockbook: node, RPC: rpc, Prices: prices, Trace: a.cfg.EthTrace},
		State: rpc, Ledger: ledger, Cache: prices, Confirmations: a.cfg.EthConfirmations, Log: a.log,
	}
	return follower{
		step: s.Step,
		height: func(ctx context.Context) (int, error) {
			b, err := ledger.LastBlock(ctx)
			return b.Height, err
		},
		series: &rollup.Runner{Store: ledger, Chain: rollup.Ethereum{EthereumBlocks: ledger}, Lag: a.cfg.RollupLag, Log: a.log},
	}
}
