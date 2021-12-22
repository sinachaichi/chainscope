package ethereum

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sinachaichi/chainscope/internal/blockbook"
	"github.com/sinachaichi/chainscope/internal/chain"
	"github.com/sinachaichi/chainscope/internal/metric"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestIssuance(t *testing.T) {
	pow := dec("1")
	assert.Equal(t, "0", Issuance(0, pow, nil).String())
	assert.Equal(t, "5", Issuance(byzantium-1, pow, nil).String())
	assert.Equal(t, "3", Issuance(byzantium, pow, nil).String())
	assert.Equal(t, "2", Issuance(constantinople, pow, nil).String())
	assert.Equal(t, "0", Issuance(16000000, decimal.Zero, nil).String(), "proof of stake")
	// An uncle one block back earns 7/8 and its includer 1/32.
	assert.Equal(t, "3.8125", Issuance(13000000, pow, []int{12999999}).String())
}

func TestCohorts(t *testing.T) {
	var c Cohorts
	c.Move(decimal.Zero, dec("32"))
	c.Move(decimal.Zero, dec("0.0005"))
	assert.Equal(t, [CountCohorts]int64{2, 1, 1, 1, 1, 1, 0, 0, 0}, c.Counts)
	assert.Equal(t, "32", c.Supply[5].String())
	c.Move(dec("32"), decimal.Zero)
	assert.Equal(t, [CountCohorts]int64{1}, c.Counts)
	assert.True(t, c.Supply[5].IsZero())
}

func TestProcess(t *testing.T) {
	at := time.Unix(1640000000, 0)
	prev := Block{Height: 13999999, Time: at.Add(-13 * time.Second), Supply: dec("100")}
	b := Process(prev, RawBlock{
		Height: 14000000, Time: at, Difficulty: dec("1300"), Price: dec("4000"),
		GasUsed: 50000, GasLimit: 100000, BaseFee: dec("0.0000001"),
		Txs: []Tx{
			{From: "a", To: "b", Value: dec("30"), Fees: dec("0.004"), TokenTransfers: 2},
			{From: "a", To: "c", Value: dec("9"), Fees: dec("0.002"), Failed: true, TokenTransfers: 1},
			{From: "d", Fees: dec("0.001")},
		},
	}, []Delta{{Address: "b", After: dec("30"), New: true}})

	assert.Equal(t, "30", b.Volume.String(), "failed transactions move nothing")
	assert.Equal(t, []int{3, 1, 1, 2, 1}, []int{b.TxCount, b.FailedTxs, b.Creations, b.TokenTransfers, b.LargeTxCount})
	assert.Equal(t, []int{2, 1, 3, 1}, []int{b.SenderCount, b.ReceiverCount, b.ActiveCount, b.NewAddresses})
	assert.Equal(t, "0.005", b.Burned.String())
	assert.Equal(t, "101.995", b.Supply.String())
	assert.Equal(t, "2.002", b.Revenue().String())
	assert.Equal(t, "8000", b.ThermoCap.String())

	w := NewWindow(0, Block{}, []Block{b})
	for name, want := range map[string]string{
		"hash_rate": "100", "gas_utilization": "0.5", "gas_price_avg": "140", "base_fee": "100",
		"net_issuance": "1.995", "interval": "13", "nonezero": "1", chain.SupplyNames[5]: "30",
	} {
		v, ok := Value(name, w)
		if assert.True(t, ok, name) {
			assert.Equal(t, want, v.String(), name)
		}
	}
}

func TestCatalog(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range Metrics() {
		assert.False(t, seen[m.Name], m.Name)
		seen[m.Name] = true
		assert.NotEmpty(t, m.Unit, m.Name)
		assert.NotPanics(t, func() { Value(m.Name, NewWindow(time.Hour, Block{}, nil)) }, m.Name)
		_, ok := formulas[m.Name]
		assert.Equal(t, m.Name != metric.Puell, ok, m.Name)
	}
	_, ok := Value("unknown", Window{})
	assert.False(t, ok)
}

type fixedPrice struct{}

func (fixedPrice) BlockPrice(context.Context, int, time.Time) (decimal.Decimal, error) {
	return dec("4000"), nil
}

func node(t *testing.T, answers map[string]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var calls []call
		require.NoError(t, json.NewDecoder(r.Body).Decode(&calls))
		out := make([]string, len(calls))
		for i, c := range calls {
			// Answers can come in any order.
			out[len(calls)-1-i] = fmt.Sprintf(`{"id":%d,"result":%s}`, c.ID, answers[c.Method])
		}
		fmt.Fprint(w, "[")
		for i, o := range out {
			if i > 0 {
				fmt.Fprint(w, ",")
			}
			fmt.Fprint(w, o)
		}
		fmt.Fprint(w, "]")
	}))
}

func TestReader(t *testing.T) {
	rpc := node(t, map[string]string{
		"eth_getBlockByNumber": `{"hash":"0xAB","parentHash":"0xaa","miner":"0xMiner","number":"0x64","timestamp":"0x61c00000",
			"size":"0x10","difficulty":"0x5","gasUsed":"0x5208","gasLimit":"0xa410","baseFeePerGas":"0x3b9aca00","uncles":["0x1"]}`,
		"eth_getUncleByBlockNumberAndIndex": `{"hash":"0x1","miner":"0xUncle","number":"0x63"}`,
		"debug_traceBlockByNumber": `[{"result":{"from":"0xA","to":"0xB","value":"0x0","calls":[
			{"from":"0xB","to":"0xInner","value":"0x5"},{"from":"0xB","to":"0xNothing"}]}}]`,
	})
	defer rpc.Close()
	const tx = `{"txid":"t","vin":[{"addresses":["0xA"],"isAddress":true}],"vout":[{"addresses":["0xB"],"isAddress":true}],
		"value":"1500000000000000000","fees":"21000000000000","tokenTransfers":[{}],"ethereumSpecific":{"status":%d}}`
	bb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v2/block/100", r.URL.Path)
		status := map[string]int{"1": 0, "2": -2}[r.URL.Query().Get("page")]
		fmt.Fprintf(w, `{"totalPages":2,"hash":"0xab","txCount":2,"txs":[`+tx+`]}`, status)
	}))
	defer bb.Close()

	r := Reader{Blockbook: blockbook.NewClient(bb.URL, 4), RPC: NewRPC(rpc.URL), Prices: fixedPrice{}, Trace: true}
	b, err := r.Block(context.Background(), 100)
	require.NoError(t, err)
	assert.Equal(t, []int{99}, b.Uncles)
	assert.Equal(t, int64(21000), b.GasUsed)
	assert.Equal(t, "0.000000001", b.BaseFee.String())
	assert.Equal(t, []string{"0xa", "0xb", "0xinner", "0xminer", "0xuncle"}, b.Touched)
	require.Len(t, b.Txs, 2)
	assert.True(t, b.Txs[0].Failed)
	assert.False(t, b.Txs[1].Failed, "old blocks have no status")
	assert.Equal(t, "1.5", b.Txs[0].Value.String())
	assert.Equal(t, 1, b.Txs[0].TokenTransfers)
}

func TestReaderWaitsForSameFork(t *testing.T) {
	rpc := node(t, map[string]string{"eth_getBlockByNumber": `{"hash":"0x1","uncles":[]}`})
	defer rpc.Close()
	bb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"totalPages":1,"hash":"0x2","txCount":0}`)
	}))
	defer bb.Close()
	r := Reader{Blockbook: blockbook.NewClient(bb.URL, 1), RPC: NewRPC(rpc.URL), Prices: fixedPrice{}}
	_, err := r.Block(context.Background(), 1)
	assert.Error(t, err)
}

func TestRPC(t *testing.T) {
	srv := node(t, map[string]string{"eth_getBalance": `"0xde0b6b3a7640000"`, "eth_getBlockByNumber": "null"})
	defer srv.Close()
	c := NewRPC(srv.URL)
	got, err := c.Balances(context.Background(), make([]string, batchSize+1), 1)
	require.NoError(t, err)
	require.Len(t, got, batchSize+1)
	assert.Equal(t, "1", got[batchSize].String())
	_, err = c.header(context.Background(), 1)
	assert.Error(t, err)

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"id":0,"error":{"code":-32000,"message":"missing trie node"}}`)
	}))
	defer bad.Close()
	_, err = NewRPC(bad.URL).Nonces(context.Background(), []string{"0xa"}, 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing trie node")
}
