package ingest

import (
	"context"
	"errors"
	"time"

	lru "github.com/hashicorp/golang-lru"
	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/store"
)

// PriceStore reads prices that are already stored.
type PriceStore interface {
	BlockPrice(ctx context.Context, height int) (decimal.Decimal, error)
	PriceNear(ctx context.Context, t time.Time) (decimal.Decimal, error)
}

// Ticker is a live price source.
type Ticker interface {
	PriceAt(ctx context.Context, t time.Time) (decimal.Decimal, bool, error)
}

// Prices finds the price of a block and caches it by height.
type Prices struct {
	store  PriceStore
	ticker Ticker
	cache  *lru.Cache
}

// NewPrices creates the price lookup.
func NewPrices(s PriceStore, t Ticker) *Prices {
	cache, _ := lru.New(1 << 20) // only fails for a size below 1
	return &Prices{store: s, ticker: t, cache: cache}
}

// BlockPrice tries the stored block, the node, the imported history and
// the previous block. It is zero before the coin had a price.
func (p *Prices) BlockPrice(ctx context.Context, height int, t time.Time) (decimal.Decimal, error) {
	if v, ok := p.cache.Get(height); ok {
		return v.(decimal.Decimal), nil
	}
	price, err := p.find(ctx, height, t)
	if err == nil {
		p.cache.Add(height, price)
	}
	return price, err
}

// Forget clears the cache after a reorg.
func (p *Prices) Forget() { p.cache.Purge() }

func (p *Prices) find(ctx context.Context, height int, t time.Time) (decimal.Decimal, error) {
	price, err := p.store.BlockPrice(ctx, height)
	if !errors.Is(err, store.ErrNotFound) {
		return price, err
	}
	price, ok, err := p.ticker.PriceAt(ctx, t)
	if err != nil || ok {
		return price, err
	}
	price, err = p.store.PriceNear(ctx, t)
	if !errors.Is(err, store.ErrNotFound) {
		return price, err
	}
	price, err = p.store.BlockPrice(ctx, height-1)
	if errors.Is(err, store.ErrNotFound) {
		return decimal.Zero, nil
	}
	return price, err
}
