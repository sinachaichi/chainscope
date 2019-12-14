package blockbook

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"

	lru "github.com/hashicorp/golang-lru"
	"github.com/shopspring/decimal"
	"golang.org/x/sync/errgroup"

	"github.com/sinachaichi/chainscope/internal/chain"
)

// Pricer gives the USD price of a block.
type Pricer interface {
	BlockPrice(ctx context.Context, height int, t time.Time) (decimal.Decimal, error)
}

// Reader builds full blocks with resolved inputs.
type Reader struct {
	client  *Client
	prices  Pricer
	origins *lru.Cache
}

type origin struct {
	height int
	time   time.Time
}

// NewReader caches the origin of recently spent transactions.
func NewReader(c *Client, p Pricer) *Reader {
	cache, _ := lru.New(500000) // only fails for a size below 1
	return &Reader{client: c, prices: p, origins: cache}
}

// Block fetches the block at height with every page and input.
func (r *Reader) Block(ctx context.Context, height int) (chain.RawBlock, error) {
	first, err := r.page(ctx, height, 1)
	if err != nil {
		return chain.RawBlock{}, err
	}
	pages := make([][]Tx, first.TotalPages+1)
	pages[0] = first.Txs
	g, gctx := errgroup.WithContext(ctx)
	for n := 2; n <= first.TotalPages; n++ {
		n := n
		g.Go(func() error {
			p, err := r.page(gctx, height, n)
			pages[n-1] = p.Txs
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return chain.RawBlock{}, err
	}
	var txs []Tx
	for _, p := range pages {
		txs = append(txs, p...)
	}
	if len(txs) == 0 || len(txs) != first.TxCount {
		return chain.RawBlock{}, fmt.Errorf("block %d: got %d of %d transactions", height, len(txs), first.TxCount)
	}

	raw := chain.RawBlock{
		Height: height, Hash: first.Hash, PrevHash: first.PreviousHash,
		Time: time.Unix(first.Time, 0).UTC(), Size: first.Size, Difficulty: first.Difficulty,
		Txs: make([]chain.Tx, len(txs)),
	}
	if raw.Price, err = r.prices.BlockPrice(ctx, height, raw.Time); err != nil {
		return chain.RawBlock{}, err
	}

	g, gctx = errgroup.WithContext(ctx)
	work := make(chan int)
	g.Go(func() error {
		defer close(work)
		for i := range txs {
			select {
			case work <- i:
			case <-gctx.Done():
				return gctx.Err()
			}
		}
		return nil
	})
	for w := 0; w < cap(r.client.slots); w++ {
		g.Go(func() error {
			for i := range work {
				tx, err := r.resolve(gctx, txs[i], i == 0, raw)
				if err != nil {
					return err
				}
				raw.Txs[i] = tx
			}
			return nil
		})
	}
	return raw, g.Wait()
}

func (r *Reader) page(ctx context.Context, height, n int) (blockPage, error) {
	var p blockPage
	q := url.Values{"page": {strconv.Itoa(n)}}
	err := r.client.get(ctx, "/api/v2/block/"+strconv.Itoa(height), q, &p)
	return p, err
}

func (r *Reader) resolve(ctx context.Context, src Tx, coinbase bool, b chain.RawBlock) (chain.Tx, error) {
	tx := chain.Tx{ID: src.TxID, Coinbase: coinbase}
	for _, out := range src.Vout {
		tx.Outputs = append(tx.Outputs, chain.Output{Address: out.Address(), Value: chain.Sats(out.Value)})
	}
	if coinbase {
		return tx, nil
	}
	tx.Fees = chain.Sats(src.Fees)
	// The block endpoint omits the spent transaction ids.
	full, err := r.client.Tx(ctx, src.TxID)
	if err != nil {
		return tx, err
	}
	for _, in := range full.Vin {
		o, err := r.origin(ctx, in.TxID)
		if err != nil {
			return tx, err
		}
		price := b.Price
		if o.height != b.Height {
			if price, err = r.prices.BlockPrice(ctx, o.height, o.time); err != nil {
				return tx, err
			}
		}
		tx.Inputs = append(tx.Inputs, chain.Input{
			Output:    chain.Output{Address: in.Address(), Value: chain.Sats(in.Value)},
			CreatedAt: o.time, CreatedPrice: price,
		})
	}
	return tx, nil
}

func (r *Reader) origin(ctx context.Context, txid string) (origin, error) {
	if v, ok := r.origins.Get(txid); ok {
		return v.(origin), nil
	}
	tx, err := r.client.Tx(ctx, txid)
	if err != nil {
		return origin{}, err
	}
	o := origin{height: tx.BlockHeight, time: time.Unix(tx.BlockTime, 0).UTC()}
	r.origins.Add(txid, o)
	return o, nil
}
