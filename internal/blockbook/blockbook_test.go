package blockbook

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sinachaichi/chainscope/internal/chain"
)

type fixedPrice map[int]int64

func (p fixedPrice) BlockPrice(_ context.Context, h int, _ time.Time) (decimal.Decimal, error) {
	return decimal.New(p[h], 0), nil
}

func server(t *testing.T, routes map[string]string) (*Client, func()) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.RequestURI()]
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			body = `{"error":"not found"}`
		}
		fmt.Fprint(w, body)
	}))
	c := NewClient(srv.URL, 4)
	c.delay = time.Millisecond
	return c, srv.Close
}

const head = `"totalPages":2,"hash":"h","previousBlockHash":"p","height":100,"size":9,"time":1600000000,"difficulty":"17.5","txCount":2`

func TestBlockReadsAllPagesAndInputs(t *testing.T) {
	c, stop := server(t, map[string]string{
		"/api/v2/block/100?page=1": `{` + head + `,"txs":[{"txid":"cb","vin":[{"n":0,"isAddress":false}],
			"vout":[{"value":"625000500","isAddress":true,"addresses":["miner"]}],"value":"625000500","fees":"0"}]}`,
		"/api/v2/block/100?page=2": `{` + head + `,"txs":[{"txid":"t1","vin":[{"value":"1000"}],
			"vout":[{"value":"500","isAddress":true,"addresses":["bob"]},{"value":"0","isAddress":false,"addresses":["OP_RETURN"]}],"value":"500","fees":"500"}]}`,
		"/api/v2/tx/t1": `{"txid":"t1","vin":[{"txid":"t0","value":"1000","isAddress":true,"addresses":["alice"]}]}`,
		"/api/v2/tx/t0": `{"txid":"t0","blockHeight":50,"blockTime":1500000000}`,
	})
	defer stop()

	b, err := NewReader(c, fixedPrice{100: 10000, 50: 2000}).Block(context.Background(), 100)
	require.NoError(t, err)
	assert.Equal(t, "17.5", b.Difficulty.String())
	assert.Equal(t, "10000", b.Price.String())
	require.Len(t, b.Txs, 2)
	assert.True(t, b.Txs[0].Coinbase)
	assert.Empty(t, b.Txs[0].Inputs)
	assert.Equal(t, chain.Sats(500), b.Txs[1].Fees)
	assert.Equal(t, "", b.Txs[1].Outputs[1].Address)

	in := b.Txs[1].Inputs[0]
	assert.Equal(t, "alice", in.Address)
	assert.Equal(t, "2000", in.CreatedPrice.String())
	assert.Equal(t, int64(1500000000), in.CreatedAt.Unix())
}

func TestBlockRejectsMissingTransactions(t *testing.T) {
	c, stop := server(t, map[string]string{
		"/api/v2/block/7?page=1": `{"totalPages":1,"txCount":2,"difficulty":"1","txs":[{"txid":"cb"}]}`,
	})
	defer stop()
	_, err := NewReader(c, fixedPrice{}).Block(context.Background(), 7)
	assert.Error(t, err)
}

func TestBalanceBefore(t *testing.T) {
	c, stop := server(t, map[string]string{
		"/api/v2/address/a?details=basic":                                     `{"balance":"900","txs":3}`,
		"/api/v2/balancehistory/a?fiatcurrency=usd&from=1600000000&groupBy=1": `[{"txs":2,"received":"500","sent":"100"}]`,
	})
	defer stop()
	v, seen, err := c.BalanceBefore(context.Background(), "a", time.Unix(1600000000, 0))
	require.NoError(t, err)
	assert.Equal(t, chain.Sats(500), v)
	assert.True(t, seen)
}

func TestPriceAt(t *testing.T) {
	c, stop := server(t, map[string]string{
		"/api/v2/tickers/?currency=usd&timestamp=1": `{"rates":{"usd":-1}}`,
		"/api/v2/tickers/?currency=usd&timestamp=2": `{"ts":3600,"rates":{"usd":61234.5}}`,
		"/api/v2/tickers/?currency=usd&timestamp=3": `{"ts":1367107200,"rates":{"usd":134.21}}`,
	})
	defer stop()
	_, ok, err := c.PriceAt(context.Background(), time.Unix(1, 0))
	require.NoError(t, err)
	assert.False(t, ok)
	p, ok, err := c.PriceAt(context.Background(), time.Unix(2, 0))
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "61234.5", p.String())
	_, ok, err = c.PriceAt(context.Background(), time.Unix(3, 0))
	require.NoError(t, err)
	assert.False(t, ok, "a ticker from years later is not a price")
}

func TestRetry(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls++; calls < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		fmt.Fprint(w, `{"blockbook":{"bestHeight":7}}`)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, 1)
	c.delay = time.Millisecond
	s, err := c.Status(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 7, s.Blockbook.BestHeight)
	assert.Equal(t, 3, calls)
}

func TestNotFoundIsNotRetried(t *testing.T) {
	c, stop := server(t, nil)
	defer stop()
	_, err := c.Tx(context.Background(), "missing")
	assert.True(t, errors.Is(err, ErrNotFound))
}
