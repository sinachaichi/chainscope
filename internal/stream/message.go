// Package stream delivers live events from the node to WebSocket clients.
//
// The relay reads the node and publishes to Redis. Every API process reads
// Redis and sends the events to its own clients.
package stream

import (
	"encoding/json"

	"github.com/shopspring/decimal"
)

// Topic is a kind of event. The value is the command name in messages.
type Topic string

// Topics of the socket API.
const (
	Tickers      Topic = "ticker_list"
	Transactions Topic = "transaction_list"
	Blocks       Topic = "block_list"
)

const channelPattern = "bit.*"

var channels = map[Topic]string{
	Tickers:      "bit.tickers",
	Transactions: "bit.transactions",
	Blocks:       "bit.blocks",
}

// UnknownWallet names an address without a tag.
const UnknownWallet = "Unknown wallet"

// Message is what a client receives.
type Message struct {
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
