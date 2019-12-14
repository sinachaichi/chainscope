// Package blockbook reads the Bitcoin chain through a Trezor Blockbook node.
package blockbook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/chain"
)

const (
	maxAttempts  = 4
	maxBody      = 256 << 20
	maxTickerGap = 48 * time.Hour
)

// ErrNotFound means the node does not know the requested object.
var ErrNotFound = errors.New("blockbook: not found")

// Client is a REST client. It is safe for concurrent use.
type Client struct {
	base  string
	http  *http.Client
	slots chan struct{}
	delay time.Duration
}

// NewClient limits the node to limit parallel requests.
func NewClient(base string, limit int) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConnsPerHost = limit
	return &Client{
		base:  base,
		http:  &http.Client{Transport: tr, Timeout: 60 * time.Second},
		slots: make(chan struct{}, limit),
		delay: 200 * time.Millisecond,
	}
}

// Status returns the node state.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var s Status
	err := c.get(ctx, "/api", nil, &s)
	return s, err
}

// Tx returns one transaction.
func (c *Client) Tx(ctx context.Context, id string) (Tx, error) {
	var tx Tx
	err := c.get(ctx, "/api/v2/tx/"+url.PathEscape(id), nil, &tx)
	return tx, err
}

// BalanceBefore returns the balance of an address just before t,
// and whether it had any transaction by then.
func (c *Client) BalanceBefore(ctx context.Context, addr string, t time.Time) (chain.Sats, bool, error) {
	path := url.PathEscape(addr)
	var info addressInfo
	if err := c.get(ctx, "/api/v2/address/"+path, url.Values{"details": {"basic"}}, &info); err != nil {
		return 0, false, err
	}
	var later []historyItem
	q := url.Values{"from": {strconv.FormatInt(t.Unix(), 10)}, "groupBy": {"1"}, "fiatcurrency": {"usd"}}
	if err := c.get(ctx, "/api/v2/balancehistory/"+path, q, &later); err != nil {
		return 0, false, err
	}
	balance, txs := info.Balance, info.Txs
	for _, h := range later {
		balance -= h.Received - h.Sent
		txs -= h.Txs
	}
	return chain.Sats(balance), txs > 0, nil
}

// PriceAt returns the USD price near t, or false when the node has none.
func (c *Client) PriceAt(ctx context.Context, t time.Time) (decimal.Decimal, bool, error) {
	var tk ticker
	q := url.Values{"currency": {"usd"}, "timestamp": {strconv.FormatInt(t.Unix(), 10)}}
	err := c.get(ctx, "/api/v2/tickers/", q, &tk)
	if errors.Is(err, ErrNotFound) {
		return decimal.Zero, false, nil
	}
	if err != nil {
		return decimal.Zero, false, err
	}
	// Blockbook answers with the next known ticker, which can be years later.
	gap := time.Unix(tk.Time, 0).Sub(t)
	if tk.Time > 0 && (gap > maxTickerGap || gap < -maxTickerGap) {
		return decimal.Zero, false, nil
	}
	// A missing rate is -1.
	p := tk.Rates["usd"]
	return p, p.IsPositive(), nil
}

// Raw returns the untouched JSON of an API path.
func (c *Client) Raw(ctx context.Context, path string, q url.Values) (json.RawMessage, error) {
	var m json.RawMessage
	err := c.get(ctx, path, q, &m)
	return m, err
}

func (c *Client) get(ctx context.Context, path string, q url.Values, dst interface{}) error {
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var err error
	for i := 0; i < maxAttempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(c.delay << uint(i-1)):
			}
		}
		var retry bool
		if retry, err = c.try(ctx, u, dst); err == nil || !retry {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	return nil
}

func (c *Client) try(ctx context.Context, u string, dst interface{}) (retry bool, err error) {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return ctx.Err() == nil, err
	}
	defer res.Body.Close()
	body, err := ioutil.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return ctx.Err() == nil, err
	}
	switch {
	case res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests:
		return true, fmt.Errorf("status %d", res.StatusCode)
	case res.StatusCode >= 400:
		// Blockbook answers 400 for unknown blocks, transactions and addresses.
		return false, ErrNotFound
	}
	return false, json.Unmarshal(body, dst)
}
