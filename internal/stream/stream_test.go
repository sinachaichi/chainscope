package stream

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/metric"
)

type tagMap map[string]string

func (m tagMap) Tags(_ context.Context, addrs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, a := range addrs {
		if t, ok := m[a]; ok {
			out[a] = t
		}
	}
	return out, nil
}

type published struct {
	feed Feed
	msg  string
}

type memBus struct{ sent []published }

func (b *memBus) Publish(_ context.Context, f Feed, msg []byte) error {
	b.sent = append(b.sent, published{f, string(msg)})
	return nil
}

func tx(value, from, to string) string {
	return `{"id":"1","data":{"txid":"t","value":"` + value + `","blockTime":9,
		"vin":[{"isAddress":true,"addresses":["` + from + `"]}],
		"vout":[{"isAddress":true,"addresses":["change"]},{"isAddress":true,"addresses":["` + to + `"]}]}}`
}

func TestRelayFiltersTransactions(t *testing.T) {
	bus := &memBus{}
	r := Relay{Asset: metric.Bitcoin, Decimals: 8, Tags: tagMap{"b1": "Binance"}, Bus: bus, WhaleMin: decimal.New(1, 0), Log: zap.NewNop()}
	for _, body := range []string{
		`{"id":"1","data":{"subscribed":true}}`,
		`{"id":"ping","data":{}}`,
		tx("99999999", "x", "y"),
		tx("100000000", "x", "y"),
		tx("5", "x", "b1"),
		`{"id":"2","data":{"height":7,"hash":"h"}}`,
	} {
		require.NoError(t, r.handle(context.Background(), []byte(body)))
	}
	require.Len(t, bus.sent, 3)
	var whale, tagged, block map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(bus.sent[0].msg), &whale))
	require.NoError(t, json.Unmarshal([]byte(bus.sent[1].msg), &tagged))
	require.NoError(t, json.Unmarshal([]byte(bus.sent[2].msg), &block))
	assert.Equal(t, "1", whale["value"])
	assert.Equal(t, UnknownWallet, whale["from"])
	assert.Equal(t, "Binance", tagged["to"])
	assert.Equal(t, "block_list", block["command"])
	assert.NotContains(t, block, "from")
	assert.Error(t, r.handle(context.Background(), []byte(`{"id":"1","data":{"error":{"message":"no"}}}`)))
}

func TestRelayReadsWei(t *testing.T) {
	bus := &memBus{}
	r := Relay{Asset: metric.Ethereum, Decimals: 18, Tags: tagMap{}, Bus: bus, WhaleMin: decimal.New(100, 0), Log: zap.NewNop()}
	require.NoError(t, r.handle(context.Background(), []byte(tx("99000000000000000000", "x", "y"))))
	require.NoError(t, r.handle(context.Background(), []byte(tx("250500000000000000000", "x", "y"))))
	require.Len(t, bus.sent, 1)
	assert.Equal(t, Feed{metric.Ethereum, Transactions}, bus.sent[0].feed)
	assert.Contains(t, bus.sent[0].msg, `"value":"250.5"`)
}

func TestBusToClient(t *testing.T) {
	mr, err := miniredis.Run()
	require.NoError(t, err)
	defer mr.Close()
	bus, err := OpenBus("redis://" + mr.Addr() + "/0")
	require.NoError(t, err)
	defer bus.Close()

	hub := NewHub(func(*http.Request) bool { return true })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go bus.Listen(ctx, hub.Broadcast)

	srv := httptest.NewServer(hub)
	defer srv.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.WriteJSON(map[string]string{"method": "subscribeNewBlock"}))

	// Subscriptions are asynchronous, so publish until one arrives.
	go func() {
		for ctx.Err() == nil {
			_ = bus.Publish(ctx, Feed{metric.Ethereum, Blocks}, []byte("eth block"))
			_ = bus.Publish(ctx, Feed{metric.Bitcoin, Blocks}, []byte("block"))
			time.Sleep(10 * time.Millisecond)
		}
	}()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, msg, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, "block", string(msg))
}

func TestSlowClientIsDropped(t *testing.T) {
	hub, feed := NewHub(nil), Feed{metric.Bitcoin, Blocks}
	c := &client{send: make(chan []byte, 1)}
	hub.clients[c] = map[Feed]bool{feed: true}
	hub.Broadcast(feed, nil)
	assert.Len(t, hub.clients, 1)
	hub.Broadcast(feed, nil)
	assert.Empty(t, hub.clients)
}
