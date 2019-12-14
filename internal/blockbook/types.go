package blockbook

import (
	"fmt"
	"strconv"

	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/chain"
)

// sats decodes the string amounts used by Blockbook.
type sats chain.Sats

func (s *sats) UnmarshalText(b []byte) error {
	if len(b) == 0 {
		*s = 0
		return nil
	}
	n, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil {
		return fmt.Errorf("amount %q: %v", b, err)
	}
	*s = sats(n)
	return nil
}

// Status is the sync state of the node.
type Status struct {
	Blockbook struct {
		Coin       string `json:"coin"`
		BestHeight int    `json:"bestHeight"`
		InSync     bool   `json:"inSync"`
		LastBlock  string `json:"lastBlockTime"`
	} `json:"blockbook"`
	Backend struct {
		Chain         string `json:"chain"`
		Blocks        int    `json:"blocks"`
		Headers       int    `json:"headers"`
		BestBlockHash string `json:"bestBlockHash"`
	} `json:"backend"`
}

type blockPage struct {
	Page         int             `json:"page"`
	TotalPages   int             `json:"totalPages"`
	Hash         string          `json:"hash"`
	PreviousHash string          `json:"previousBlockHash"`
	Height       int             `json:"height"`
	Size         int64           `json:"size"`
	Time         int64           `json:"time"`
	Difficulty   decimal.Decimal `json:"difficulty"`
	TxCount      int             `json:"txCount"`
	Txs          []Tx            `json:"txs"`
}

// Tx is a transaction as returned by Blockbook.
type Tx struct {
	TxID        string `json:"txid"`
	Vin         []Vin  `json:"vin"`
	Vout        []Vout `json:"vout"`
	BlockHeight int    `json:"blockHeight"`
	BlockTime   int64  `json:"blockTime"`
	Value       sats   `json:"value"`
	Fees        sats   `json:"fees"`
}

// Amount is the total output value.
func (t Tx) Amount() chain.Sats { return chain.Sats(t.Value) }

// Vin is a transaction input. TxID is only set by the transaction endpoint.
type Vin struct {
	TxID      string   `json:"txid"`
	Addresses []string `json:"addresses"`
	IsAddress bool     `json:"isAddress"`
	Value     sats     `json:"value"`
}

// Address is the owner, or empty when there is no single one.
func (v Vin) Address() string { return single(v.IsAddress, v.Addresses) }

// Vout is a transaction output.
type Vout struct {
	Addresses []string `json:"addresses"`
	IsAddress bool     `json:"isAddress"`
	Value     sats     `json:"value"`
}

// Address is the owner, or empty when there is no single one.
func (v Vout) Address() string { return single(v.IsAddress, v.Addresses) }

func single(ok bool, addrs []string) string {
	if ok && len(addrs) == 1 {
		return addrs[0]
	}
	return ""
}

type addressInfo struct {
	Balance sats `json:"balance"`
	Txs     int  `json:"txs"`
}

type historyItem struct {
	Txs      int  `json:"txs"`
	Received sats `json:"received"`
	Sent     sats `json:"sent"`
}

type ticker struct {
	Time  int64                      `json:"ts"`
	Rates map[string]decimal.Decimal `json:"rates"`
}
