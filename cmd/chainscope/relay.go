package main

import (
	"context"
	"errors"

	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/stream"
)

func relay(ctx context.Context, a *app, args []string) error {
	asset, err := a.parseAsset("relay", args)
	if err != nil {
		return err
	}
	r := &stream.Relay{Asset: asset, Decimals: 8, URL: a.cfg.BlockbookWSURL, Tags: a.store, Log: a.log}
	whale := a.cfg.WhaleMinBTC
	if asset == metric.Ethereum {
		r.Decimals, r.URL, whale = 18, a.cfg.EthBlockbookWSURL, a.cfg.WhaleMinETH
		if r.URL == "" {
			return errors.New("ETH_BLOCKBOOK_WS_URL is not set")
		}
	}
	if r.WhaleMin, err = decimal.NewFromString(whale); err != nil {
		return err
	}
	bus, err := stream.OpenBus(a.cfg.RedisURL)
	if err != nil {
		return err
	}
	defer bus.Close()
	r.Bus = bus
	return r.Run(ctx)
}
