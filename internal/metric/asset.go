package metric

import "fmt"

// Asset is a coin with its own chain and series.
type Asset string

// Supported assets.
const (
	Bitcoin  Asset = "btc"
	Ethereum Asset = "eth"
)

// ParseAsset reads an asset name. Empty means bitcoin.
func ParseAsset(s string) (Asset, error) {
	switch a := Asset(s); a {
	case "":
		return Bitcoin, nil
	case Bitcoin, Ethereum:
		return a, nil
	}
	return "", fmt.Errorf("unknown asset %q, use btc or eth", s)
}
