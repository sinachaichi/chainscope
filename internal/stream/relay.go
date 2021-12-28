package stream

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/gorilla/websocket"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/blockbook"
	"github.com/sinachaichi/chainscope/internal/metric"
)

const (
	pingEvery   = 20 * time.Second
	readTimeout = 60 * time.Second
	writeWait   = 10 * time.Second
	maxBackoff  = 30 * time.Second
)

// Request ids tell which subscription an upstream message belongs to.
var subscriptions = []struct {
	id, method string
	topic      Topic
	params     interface{}
}{
	{"0", "subscribeFiatRates", Tickers, map[string]string{"currency": "usd"}},
	{"1", "subscribeNewTransaction", Transactions, struct{}{}},
	{"2", "subscribeNewBlock", Blocks, struct{}{}},
}

// Tagger finds the tags of known wallets.
type Tagger interface {
	Tags(ctx context.Context, addrs []string) (map[string]string, error)
}

// Publisher sends a message to every API process.
type Publisher interface {
	Publish(ctx context.Context, feed Feed, msg []byte) error
}

// Relay copies events from the node to the bus.
type Relay struct {
	Asset    metric.Asset
	Decimals int32 // of the smallest unit
	URL      string
	Tags     Tagger
	Bus      Publisher
	WhaleMin decimal.Decimal // in whole coins
	Log      *zap.Logger
}

// Run reconnects until ctx ends.
func (r *Relay) Run(ctx context.Context) error {
	backoff := time.Second
	for {
		start := time.Now()
		err := r.session(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if time.Since(start) > maxBackoff {
			backoff = time.Second
		}
		r.Log.Warn("node socket closed", zap.Error(err), zap.Duration("retry_in", backoff))
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		if backoff *= 2; backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

type request struct {
	ID     string      `json:"id"`
	Method string      `json:"method"`
	Params interface{} `json:"params"`
}

func (r *Relay) session(ctx context.Context) error {
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, r.URL, nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	for _, s := range subscriptions {
		_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
		if err := conn.WriteJSON(request{s.id, s.method, s.params}); err != nil {
			return err
		}
	}
	r.Log.Info("node socket open")

	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(pingEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				conn.Close()
				return
			case <-done:
				return
			case <-t.C:
				_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
				_ = conn.WriteJSON(request{"ping", "ping", struct{}{}})
			}
		}
	}()

	for {
		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		_, body, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		if err := r.handle(ctx, body); err != nil {
			r.Log.Error("event dropped", zap.Error(err))
		}
	}
}

func (r *Relay) handle(ctx context.Context, body []byte) error {
	var in struct {
		ID   string          `json:"id"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return err
	}
	var topic Topic
	for _, s := range subscriptions {
		if s.id == in.ID {
			topic = s.topic
		}
	}
	var ack struct {
		Subscribed *bool           `json:"subscribed"`
		Error      json.RawMessage `json:"error"`
	}
	_ = json.Unmarshal(in.Data, &ack)
	if len(ack.Error) > 0 {
		return fmt.Errorf("node refused %q: %s", topic, ack.Error)
	}
	if topic == "" || ack.Subscribed != nil {
		return nil
	}

	msg := Message{Asset: r.Asset, Command: topic, Status: 200, Timestamp: time.Now().Unix()}
	if topic == Transactions {
		tr, err := r.transfer(ctx, in.Data)
		if err != nil || tr == nil {
			return err
		}
		msg.Transfer = tr
	} else {
		msg.Data = in.Data
	}
	out, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return r.Bus.Publish(ctx, Feed{r.Asset, topic}, out)
}

// transfer keeps transactions that are large or touch a tagged wallet.
func (r *Relay) transfer(ctx context.Context, data []byte) (*Transfer, error) {
	var tx blockbook.LiveTx
	if err := json.Unmarshal(data, &tx); err != nil {
		return nil, err
	}
	var from, to []string
	for _, in := range tx.Vin {
		if a := in.Address(); a != "" {
			from = append(from, metric.CanonicalAddress(a))
		}
	}
	for _, out := range tx.Vout {
		if a := out.Address(); a != "" {
			to = append(to, metric.CanonicalAddress(a))
		}
	}
	tags, err := r.Tags.Tags(ctx, append(append([]string{}, from...), to...))
	if err != nil {
		return nil, err
	}
	value := tx.Value.Shift(-r.Decimals)
	if len(tags) == 0 && value.LessThan(r.WhaleMin) {
		return nil, nil
	}
	return &Transfer{TxID: tx.TxID, From: firstTag(tags, from), To: firstTag(tags, to),
		Value: value, Time: tx.BlockTime}, nil
}

func firstTag(tags map[string]string, addrs []string) string {
	for _, a := range addrs {
		if t := tags[a]; t != "" {
			return t
		}
	}
	return UnknownWallet
}
