// Package glassnode loads metric history from the Glassnode API or its CSV files.
package glassnode

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

// Source marks values from Glassnode in the store.
const Source = "glassnode"

// Paths maps our metrics to Glassnode endpoints.
var Paths = map[metric.Asset]map[string]string{
	metric.Bitcoin: {
		"price":                "market/price_usd_close",
		"market_cap":           "market/marketcap_usd",
		"realized_cap":         "market/marketcap_realized_usd",
		"mvrv":                 "market/mvrv",
		"nvt":                  "indicators/nvt",
		"cdd":                  "indicators/cdd",
		"sopr":                 "indicators/sopr",
		"miner_revenue":        "mining/revenue_sum",
		"hash_rate":            "mining/hash_rate_mean",
		"interval_avg":         "blockchain/block_interval_mean",
		"size_sum":             "blockchain/block_size_sum",
		"size_avg":             "blockchain/block_size_mean",
		"minded_coin_count":    "supply/current",
		"tx_count":             "transactions/count",
		"tx_rate":              "transactions/rate",
		"fees_sum":             "fees/volume_sum",
		"active_address_count": "addresses/active_count",
		"vin_address_count":    "addresses/sending_count",
		"vout_address_count":   "addresses/receiving_count",
		"new_address_count":    "addresses/new_non_zero_count",
		"nonezero":             "addresses/non_zero_count",
		"centi":                "addresses/min_point_zero_1_count",
		"deci":                 "addresses/min_point_1_count",
		"one":                  "addresses/min_1_count",
		"deca":                 "addresses/min_10_count",
		"hecto":                "addresses/min_100_count",
		"kilo":                 "addresses/min_1k_count",
		"ten_kilo":             "addresses/min_10k_count",
	},
	metric.Ethereum: {
		"price":                "market/price_usd_close",
		"market_cap":           "market/marketcap_usd",
		"nvt":                  "indicators/nvt",
		"miner_revenue":        "mining/revenue_sum",
		"hash_rate":            "mining/hash_rate_mean",
		"interval_avg":         "blockchain/block_interval_mean",
		"size_sum":             "blockchain/block_size_sum",
		"size_avg":             "blockchain/block_size_mean",
		"supply":               "supply/current",
		"tx_count":             "transactions/count",
		"tx_rate":              "transactions/rate",
		"fees_sum":             "fees/volume_sum",
		"gas_used_sum":         "fees/gas_used_sum",
		"active_address_count": "addresses/active_count",
		"vin_address_count":    "addresses/sending_count",
		"vout_address_count":   "addresses/receiving_count",
		"new_address_count":    "addresses/new_non_zero_count",
		"nonezero":             "addresses/non_zero_count",
		"centi":                "addresses/min_point_zero_1_count",
		"deci":                 "addresses/min_point_1_count",
		"one":                  "addresses/min_1_count",
		"deca":                 "addresses/min_10_count",
		"staker":               "addresses/min_32_count",
		"hecto":                "addresses/min_100_count",
		"kilo":                 "addresses/min_1k_count",
		"ten_kilo":             "addresses/min_10k_count",
	},
}

// Client calls the Glassnode API.
type Client struct {
	Base  string
	Key   string
	Asset metric.Asset
	HTTP  *http.Client
}

// History downloads a metric. A zero until means now.
func (c *Client) History(ctx context.Context, name string, f metric.Frame, since, until time.Time) ([]store.Point, error) {
	path, ok := Paths[c.Asset][name]
	if !ok {
		return nil, fmt.Errorf("glassnode: no endpoint for metric %q", name)
	}
	interval, ok := map[metric.Frame]string{metric.FrameHour: "1h", metric.FrameDay: "24h"}[f]
	if !ok {
		return nil, fmt.Errorf("glassnode: no interval for frame %q", f)
	}
	q := url.Values{"a": {strings.ToUpper(string(c.Asset))}, "i": {interval}, "f": {"JSON"}, "timestamp_format": {"unix"}}
	if !since.IsZero() {
		q.Set("s", strconv.FormatInt(since.Unix(), 10))
	}
	if !until.IsZero() {
		q.Set("u", strconv.FormatInt(until.Unix(), 10))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/v1/metrics/"+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	// The header keeps the key out of URLs and logs.
	req.Header.Set("X-Api-Key", c.Key)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("glassnode: %s: status %d", path, res.StatusCode)
	}
	var items []struct {
		T int64            `json:"t"`
		V *decimal.Decimal `json:"v"`
	}
	if err := json.NewDecoder(res.Body).Decode(&items); err != nil {
		return nil, fmt.Errorf("glassnode: %s: %w", path, err)
	}
	points := make([]store.Point, 0, len(items))
	for _, it := range items {
		if it.V != nil {
			points = append(points, store.Point{Time: time.Unix(it.T, 0).UTC(), Value: *it.V})
		}
	}
	return points, nil
}

// ReadCSV reads the "timestamp,value" files of Glassnode Studio.
func ReadCSV(r io.Reader) ([]store.Point, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = 2
	var points []store.Point
	for line := 1; ; line++ {
		rec, err := cr.Read()
		if err == io.EOF {
			return points, nil
		}
		if err != nil {
			return nil, err
		}
		if line == 1 || rec[1] == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, rec[0])
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		v, err := decimal.NewFromString(rec[1])
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		points = append(points, store.Point{Time: t.UTC(), Value: v})
	}
}
