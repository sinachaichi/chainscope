package main

import (
	"context"

	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/stream"
)

func relay(ctx context.Context, a *app, _ []string) error {
	min, err := decimal.NewFromString(a.cfg.WhaleMinBTC)
	if err != nil {
		return err
	}
	bus, err := stream.OpenBus(a.cfg.RedisURL)
	if err != nil {
		return err
	}
	defer bus.Close()
	r := &stream.Relay{Asset: metric.Bitcoin, Decimals: 8, URL: a.cfg.BlockbookWSURL, Tags: a.store, Bus: bus, WhaleMin: min, Log: a.log}
	return r.Run(ctx)
}
