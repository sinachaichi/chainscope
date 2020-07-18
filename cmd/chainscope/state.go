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

func baseline(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("baseline", flag.ContinueOnError)
	path := fs.String("file", "baseline.json", "chain state in JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	f, err := os.Open(*path)
	if err != nil {
		return err
	}
	defer f.Close()
	var in baselineFile
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return fmt.Errorf("%s: %w", *path, err)
	}
	if in.Height < 1 || in.Time.IsZero() || in.Hash == "" {
		return errors.New("baseline needs height, hash and time")
	}
	if _, _, err := a.store.FirstBlock(ctx); !errors.Is(err, store.ErrNotFound) {
		if err != nil {
			return err
		}
		return errors.New("the database already has blocks")
	}
	return a.store.SaveBaseline(ctx, chain.Block{
		Height: in.Height, Hash: in.Hash, Time: in.Time, Price: in.Price, RealizedCap: in.RealizedCap,
		ThermoCap: in.ThermoCap, Supply: chain.Supply(in.Height), Cohorts: in.Cohorts,
	})
}
