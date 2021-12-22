package ethereum

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"golang.org/x/sync/errgroup"

	"github.com/sinachaichi/chainscope/internal/blockbook"
)

// Pricer gives the USD price of a block.
type Pricer interface {
	BlockPrice(ctx context.Context, height int, t time.Time) (decimal.Decimal, error)
}

// Reader joins the transactions of Blockbook with the headers of the node.
type Reader struct {
	Blockbook *blockbook.Client
	RPC       *RPC
	Prices    Pricer
	Trace     bool // also follow internal transfers
}

type page struct {
	TotalPages int      `json:"totalPages"`
	Hash       string   `json:"hash"`
	TxCount    int      `json:"txCount"`
	Txs        []pageTx `json:"txs"`
}

type pageTx struct {
	TxID           string            `json:"txid"`
	Vin            []blockbook.Party `json:"vin"`
	Vout           []blockbook.Party `json:"vout"`
	Value          decimal.Decimal   `json:"value"`
	Fees           decimal.Decimal   `json:"fees"`
	TokenTransfers []json.RawMessage `json:"tokenTransfers"`
	Ethereum       struct {
		Status int `json:"status"` // 0 is failed, below 0 is unknown
	} `json:"ethereumSpecific"`
}

// Block fetches the block at height.
func (r *Reader) Block(ctx context.Context, height int) (RawBlock, error) {
	h, err := r.RPC.header(ctx, height)
	if err != nil {
		return RawBlock{}, err
	}
	b := RawBlock{
		Height: height, Hash: h.Hash, PrevHash: h.ParentHash, Time: time.Unix(h.Time.IntPart(), 0).UTC(),
		Size: h.Size.IntPart(), Difficulty: h.Difficulty.Decimal, BaseFee: h.BaseFee.ether(),
		GasUsed: h.GasUsed.IntPart(), GasLimit: h.GasLimit.IntPart(),
		Uncles: make([]int, len(h.Uncles)),
	}
	touched := map[string]bool{}
	add := func(a string) {
		if a != "" {
			touched[strings.ToLower(a)] = true
		}
	}
	if height > 0 {
		add(h.Miner)
	}
	for i := range h.Uncles {
		u, err := r.RPC.uncle(ctx, height, i)
		if err != nil {
			return RawBlock{}, err
		}
		b.Uncles[i] = int(u.Number.IntPart())
		add(u.Miner)
	}
	if b.Price, err = r.Prices.BlockPrice(ctx, height, b.Time); err != nil {
		return RawBlock{}, err
	}
	txs, err := r.txs(ctx, height, h.Hash)
	if err != nil {
		return RawBlock{}, err
	}
	for _, src := range txs {
		tx := Tx{
			From: party(src.Vin), To: party(src.Vout), Failed: src.Ethereum.Status == 0,
			Value: src.Value.Shift(-weiDigits), Fees: src.Fees.Shift(-weiDigits),
			TokenTransfers: len(src.TokenTransfers),
		}
		add(tx.From)
		add(tx.To)
		b.Txs = append(b.Txs, tx)
	}
	if r.Trace && len(txs) > 0 {
		if err := r.RPC.trace(ctx, height, add); err != nil {
			return RawBlock{}, err
		}
	}
	b.Touched = keys(touched)
	return b, nil
}

func (r *Reader) txs(ctx context.Context, height int, hash string) ([]pageTx, error) {
	first, err := r.page(ctx, height, 1)
	if err != nil {
		return nil, err
	}
	// Both sources can be on different forks for a moment.
	if !strings.EqualFold(first.Hash, hash) {
		return nil, fmt.Errorf("block %d: Blockbook and the node do not agree yet", height)
	}
	pages := []page{first}
	if first.TotalPages > 1 {
		pages = append(pages, make([]page, first.TotalPages-1)...)
	}
	g, gctx := errgroup.WithContext(ctx)
	for n := 2; n <= first.TotalPages; n++ {
		n := n
		g.Go(func() (err error) {
			pages[n-1], err = r.page(gctx, height, n)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	var txs []pageTx
	for _, p := range pages {
		txs = append(txs, p.Txs...)
	}
	if len(txs) != first.TxCount {
		return nil, fmt.Errorf("block %d: got %d of %d transactions", height, len(txs), first.TxCount)
	}
	return txs, nil
}

func (r *Reader) page(ctx context.Context, height, n int) (page, error) {
	var p page
	body, err := r.Blockbook.Raw(ctx, "/api/v2/block/"+strconv.Itoa(height), url.Values{"page": {strconv.Itoa(n)}})
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal(body, &p)
}

// party returns the lower case address, so both sources match.
func party(ps []blockbook.Party) string {
	if len(ps) == 0 {
		return ""
	}
	return strings.ToLower(ps[0].Address())
}
