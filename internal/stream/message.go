// Package stream delivers live events from the node to WebSocket clients.
//
// The relay reads the node and publishes to Redis. Every API process reads
// Redis and sends the events to its own clients.
package stream

import (
	"encoding/json"

	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/metric"
)

// Topic is a kind of event. The value is the command name in messages.
type Topic string

// Topics of the socket API.
const (
	Tickers      Topic = "ticker_list"
	Transactions Topic = "transaction_list"
	Blocks       Topic = "block_list"
)

// Feed is one topic of one asset.
type Feed struct {
	Asset metric.Asset
	Topic Topic
}

// channels maps each feed to its Redis channel.
var channels = map[Feed]string{
	{metric.Bitcoin, Tickers}:       "bit.tickers",
	{metric.Bitcoin, Transactions}:  "bit.transactions",
	{metric.Bitcoin, Blocks}:        "bit.blocks",
	{metric.Ethereum, Tickers}:      "eth.tickers",
	{metric.Ethereum, Transactions}: "eth.transactions",
	{metric.Ethereum, Blocks}:       "eth.blocks",
}

// UnknownWallet names an address without a tag.
const UnknownWallet = "Unknown wallet"

// Message is what a client receives.
type Message struct {
	Asset     metric.Asset    `json:"asset"`
	Command   Topic           `json:"command"`
	Status    int             `json:"status_code"`
	Timestamp int64           `json:"timestamp"`
	Data      json.RawMessage `json:"data,omitempty"`
	*Transfer
}

// Transfer is a large or tagged transaction.
type Transfer struct {
	TxID  string          `json:"txid"`
	From  string          `json:"from"`
	To    string          `json:"to"`
	Value decimal.Decimal `json:"value"`
	Time  int64           `json:"time"`
}
