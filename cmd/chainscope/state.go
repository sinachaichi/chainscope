package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/chain"
	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

func migrate(ctx context.Context, a *app, _ []string) error {
	n, err := a.store.Migrate(ctx)
	if err == nil {
		a.log.Info("database is up to date", zap.Int("applied", n))
	}
	return err
}

// baselineFile is the chain state right after a block. Supply is in satoshi.
type baselineFile struct {
	Height      int             `json:"height"`
	Hash        string          `json:"hash"`
	Time        time.Time       `json:"time"`
	Price       decimal.Decimal `json:"price"`
	RealizedCap decimal.Decimal `json:"realizedCap"`
	ThermoCap   decimal.Decimal `json:"thermoCap"`
	chain.Cohorts
}

// ethereumBaseline uses ether for all amounts.
type ethereumBaseline struct {
	Height      int                                     `json:"height"`
	Hash        string                                  `json:"hash"`
	Time        time.Time                               `json:"time"`
	Price       decimal.Decimal                         `json:"price"`
	ThermoCap   decimal.Decimal                         `json:"thermoCap"`
	TotalSupply decimal.Decimal                         `json:"totalSupply"`
	Counts      [ethereum.CountCohorts]int64            `json:"counts"`
	Supply      [ethereum.SupplyCohorts]decimal.Decimal `json:"supply"`
}

func baseline(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("baseline", flag.ContinueOnError)
	coin := assetFlag(fs)
	path := fs.String("file", "baseline.json", "chain state in JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	asset, err := metric.ParseAsset(*coin)
	if err != nil {
		return err
	}
	if asset == metric.Ethereum {
		return a.baselineEthereum(ctx, *path)
	}
	var in baselineFile
	if err := readJSON(*path, &in); err != nil {
		return err
	}
	if err := checkBaseline(ctx, a.store, in.Height, in.Hash, in.Time); err != nil {
		return err
	}
	return a.store.SaveBaseline(ctx, chain.Block{
		Height: in.Height, Hash: in.Hash, Time: in.Time, Price: in.Price, RealizedCap: in.RealizedCap,
		ThermoCap: in.ThermoCap, Supply: chain.Supply(in.Height), Cohorts: in.Cohorts,
	})
}

func (a *app) baselineEthereum(ctx context.Context, path string) error {
	var in ethereumBaseline
	if err := readJSON(path, &in); err != nil {
		return err
	}
	st := a.store.Ethereum()
	if err := checkBaseline(ctx, st, in.Height, in.Hash, in.Time); err != nil {
		return err
	}
	return st.SaveBaseline(ctx, ethereum.Block{
		Height: in.Height, Hash: in.Hash, Time: in.Time, Price: in.Price, ThermoCap: in.ThermoCap,
		Supply: in.TotalSupply, Cohorts: ethereum.Cohorts{Counts: in.Counts, Supply: in.Supply},
	})
}

type firstBlocker interface {
	FirstBlock(ctx context.Context) (int, time.Time, error)
}

func checkBaseline(ctx context.Context, st firstBlocker, height int, hash string, at time.Time) error {
	if height < 1 || at.IsZero() || hash == "" {
		return errors.New("baseline needs height, hash and time")
	}
	_, _, err := st.FirstBlock(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("the database already has blocks")
}

func readJSON(path string, dst interface{}) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
