package ethereum

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const (
	batchSize   = 200
	rpcAttempts = 4
	weiDigits   = 18
)

// RPC calls the JSON-RPC API of an Ethereum node.
type RPC struct {
	url   string
	http  *http.Client
	delay time.Duration
}

// NewRPC creates a client.
func NewRPC(url string) *RPC {
	return &RPC{url: url, http: &http.Client{Timeout: 2 * time.Minute}, delay: 200 * time.Millisecond}
}

type call struct {
	Version string        `json:"jsonrpc"`
	ID      int           `json:"id"`
	Method  string        `json:"method"`
	Params  []interface{} `json:"params"`
}

type reply struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// quantity decodes 0x numbers of any size.
type quantity struct{ decimal.Decimal }

func (q *quantity) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	n, ok := new(big.Int).SetString(strings.TrimPrefix(s, "0x"), 16)
	if !ok || !strings.HasPrefix(s, "0x") {
		return fmt.Errorf("invalid quantity %q", s)
	}
	q.Decimal = decimal.NewFromBigInt(n, 0)
	return nil
}

func (q quantity) ether() decimal.Decimal { return q.Shift(-weiDigits) }

type header struct {
	Hash       string   `json:"hash"`
	ParentHash string   `json:"parentHash"`
	Miner      string   `json:"miner"`
	Number     quantity `json:"number"`
	Time       quantity `json:"timestamp"`
	Size       quantity `json:"size"`
	Difficulty quantity `json:"difficulty"`
	GasUsed    quantity `json:"gasUsed"`
	GasLimit   quantity `json:"gasLimit"`
	BaseFee    quantity `json:"baseFeePerGas"` // missing before London
	Uncles     []string `json:"uncles"`
}

func (c *RPC) header(ctx context.Context, height int) (header, error) {
	var h *header
	if err := c.one(ctx, &h, "eth_getBlockByNumber", hex(height), false); err != nil {
		return header{}, err
	}
	if h == nil {
		return header{}, fmt.Errorf("the node has no block %d", height)
	}
	return *h, nil
}

func (c *RPC) uncle(ctx context.Context, height, index int) (header, error) {
	var h *header
	if err := c.one(ctx, &h, "eth_getUncleByBlockNumberAndIndex", hex(height), hex(index)); err != nil {
		return header{}, err
	}
	if h == nil {
		return header{}, fmt.Errorf("the node has no uncle %d of block %d", index, height)
	}
	return *h, nil
}

// Balances returns the ether of each address after the block at height.
func (c *RPC) Balances(ctx context.Context, addrs []string, height int) ([]decimal.Decimal, error) {
	out, err := c.perAddress(ctx, "eth_getBalance", addrs, height)
	for i := range out {
		out[i] = out[i].Shift(-weiDigits)
	}
	return out, err
}

// Nonces returns the number of transactions sent by each address.
func (c *RPC) Nonces(ctx context.Context, addrs []string, height int) ([]decimal.Decimal, error) {
	return c.perAddress(ctx, "eth_getTransactionCount", addrs, height)
}

func (c *RPC) perAddress(ctx context.Context, method string, addrs []string, height int) ([]decimal.Decimal, error) {
	out := make([]decimal.Decimal, len(addrs))
	for from := 0; from < len(addrs); from += batchSize {
		to := from + batchSize
		if to > len(addrs) {
			to = len(addrs)
		}
		calls := make([]call, to-from)
		for i := range calls {
			calls[i] = call{"2.0", i, method, []interface{}{addrs[from+i], hex(height)}}
		}
		replies, err := c.send(ctx, calls)
		if err != nil {
			return nil, fmt.Errorf("%s at block %d: %w", method, height, err)
		}
		for i, r := range replies {
			var q quantity
			if err := json.Unmarshal(r, &q); err != nil {
				return nil, fmt.Errorf("%s: %w", method, err)
			}
			out[from+i] = q.Decimal
		}
	}
	return out, nil
}

type frame struct {
	From  string   `json:"from"`
	To    string   `json:"to"`
	Value string   `json:"value"`
	Calls []*frame `json:"calls"`
}

func (f *frame) collect(add func(string)) {
	if f == nil {
		return
	}
	if f.Value != "" && f.Value != "0x0" {
		add(f.From)
		add(f.To)
	}
	for _, c := range f.Calls {
		c.collect(add)
	}
}

// trace passes the addresses of all internal ether transfers to add.
func (c *RPC) trace(ctx context.Context, height int, add func(string)) error {
	var txs []struct {
		Result *frame `json:"result"`
		Error  string `json:"error"`
	}
	opts := map[string]string{"tracer": "callTracer", "timeout": "60s"}
	if err := c.one(ctx, &txs, "debug_traceBlockByNumber", hex(height), opts); err != nil {
		return err
	}
	for i, tx := range txs {
		if tx.Error != "" {
			return fmt.Errorf("trace transaction %d: %s", i, tx.Error)
		}
		tx.Result.collect(add)
	}
	return nil
}

func (c *RPC) one(ctx context.Context, dst interface{}, method string, params ...interface{}) error {
	replies, err := c.send(ctx, []call{{"2.0", 0, method, params}})
	if err == nil {
		err = json.Unmarshal(replies[0], dst)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	return nil
}

// send posts a batch and returns the results in the order of calls.
func (c *RPC) send(ctx context.Context, calls []call) ([]json.RawMessage, error) {
	body, err := json.Marshal(calls)
	if err != nil {
		return nil, err
	}
	var replies []reply
	for i := 0; i < rpcAttempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(c.delay << uint(i-1)):
			}
		}
		if replies, err = c.post(ctx, body); err == nil {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	out := make([]json.RawMessage, len(calls))
	for _, r := range replies {
		if r.Error != nil {
			return nil, fmt.Errorf("node error %d: %s", r.Error.Code, r.Error.Message)
		}
		if r.ID >= 0 && r.ID < len(out) {
			out[r.ID] = r.Result
		}
	}
	for i := range out {
		if out[i] == nil {
			return nil, fmt.Errorf("the node did not answer call %d of %d", i+1, len(out))
		}
	}
	return out, nil
}

func (c *RPC) post(ctx context.Context, body []byte) ([]reply, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	// A node answers a rejected batch with a single object.
	if raw = bytes.TrimSpace(raw); len(raw) > 0 && raw[0] == '{' {
		raw = append(append([]byte{'['}, raw...), ']')
	}
	var replies []reply
	return replies, json.Unmarshal(raw, &replies)
}

func hex(n int) string { return fmt.Sprintf("0x%x", n) }
