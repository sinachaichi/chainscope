package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/glassnode"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

func backfill(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("backfill", flag.ContinueOnError)
	coin := assetFlag(fs)
	names := fs.String("metrics", "all", "comma separated metrics")
	frame := fs.String("frame", "day", "hour or day")
	since := fs.String("since", "2009-01-03", "first day")
	if err := fs.Parse(args); err != nil {
		return err
	}
	asset, err := metric.ParseAsset(*coin)
	if err != nil {
		return err
	}
	if a.cfg.GlassnodeKey == "" {
		return errors.New("GLASSNODE_API_KEY is not set")
	}
	f, err := metric.ParseFrame(*frame)
	if err != nil {
		return err
	}
	from, err := time.Parse("2006-01-02", *since)
	if err != nil {
		return err
	}
	list := strings.Split(*names, ",")
	if *names == "all" {
		list = list[:0]
		for n := range glassnode.Paths[asset] {
			list = append(list, n)
		}
		sort.Strings(list)
	}
	c := glassnode.Client{Base: a.cfg.GlassnodeURL, Key: a.cfg.GlassnodeKey, Asset: asset,
		HTTP: &http.Client{Timeout: time.Minute}}
	failed := 0
	for _, name := range list {
		points, err := c.History(ctx, name, f, from, time.Time{})
		if err != nil {
			// A plan may not include every metric, so go on.
			a.log.Error("backfill failed", zap.String("metric", name), zap.Error(err))
			failed++
			continue
		}
		if err := a.save(ctx, asset, f, name, points); err != nil {
			return err
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d metrics failed", failed, len(list))
	}
	return nil
}

func importCSV(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	coin := assetFlag(fs)
	name := fs.String("metric", "", "metric name")
	frame := fs.String("frame", "hour", "hour, 4hour or day")
	path := fs.String("file", "", "CSV file with timestamp,value")
	if err := fs.Parse(args); err != nil {
		return err
	}
	asset, err := metric.ParseAsset(*coin)
	if err != nil {
		return err
	}
	find := metric.Find
	if asset == metric.Ethereum {
		find = ethereum.Find
	}
	if _, ok := find(*name); !ok {
		return fmt.Errorf("unknown %s metric %q", asset, *name)
	}
	f, err := metric.ParseFrame(*frame)
	if err != nil {
		return err
	}
	if f == metric.FrameBlock {
		return errors.New("block data cannot be imported")
	}
	file, err := os.Open(*path)
	if err != nil {
		return err
	}
	defer file.Close()
	points, err := glassnode.ReadCSV(file)
	if err != nil {
		return fmt.Errorf("%s: %w", *path, err)
	}
	return a.save(ctx, asset, f, *name, points)
}

func (a *app) save(ctx context.Context, asset metric.Asset, f metric.Frame, name string, points []store.Point) error {
	n, err := a.store.For(asset).Import(ctx, f, name, glassnode.Source, points)
	if err == nil {
		a.log.Info("history imported", zap.String("metric", name), zap.Int("read", len(points)), zap.Int64("stored", n))
	}
	return err
}
