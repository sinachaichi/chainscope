// Package chain holds the Bitcoin domain rules. It does no I/O.
package chain

import "github.com/shopspring/decimal"

const satsPerBTC = 100000000

// Sats is an amount in satoshi.
type Sats int64

// BTC converts to a decimal bitcoin amount.
func (s Sats) BTC() decimal.Decimal { return decimal.New(int64(s), -8) }

// USD values the amount at a price per bitcoin.
func (s Sats) USD(price decimal.Decimal) decimal.Decimal { return s.BTC().Mul(price) }
