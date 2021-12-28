package glassnode

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/metric"
)

func TestPathsAreKnownMetrics(t *testing.T) {
	for name := range Paths[metric.Bitcoin] {
		_, ok := metric.Find(name)
		assert.True(t, ok, name)
	}
	for name := range Paths[metric.Ethereum] {
		_, ok := ethereum.Find(name)
		assert.True(t, ok, name)
	}
}

func TestHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "secret", r.Header.Get("X-Api-Key"))
		assert.NotContains(t, r.URL.String(), "secret")
		assert.Equal(t, "/v1/metrics/market/price_usd_close", r.URL.Path)
		assert.Equal(t, "ETH", r.URL.Query().Get("a"))
		assert.Equal(t, "24h", r.URL.Query().Get("i"))
		fmt.Fprint(w, `[{"t":1600000000,"v":1.75},{"t":1600086400,"v":null}]`)
	}))
	defer srv.Close()
	c := Client{Base: srv.URL, Key: "secret", Asset: metric.Ethereum, HTTP: srv.Client()}
	ps, err := c.History(context.Background(), "price", metric.FrameDay, time.Unix(1, 0), time.Time{})
	require.NoError(t, err)
	require.Len(t, ps, 1)
	assert.Equal(t, "1.75", ps[0].Value.String())
	_, err = c.History(context.Background(), "unknown", metric.FrameDay, time.Time{}, time.Time{})
	assert.Error(t, err)
}

func TestReadCSV(t *testing.T) {
	ps, err := ReadCSV(strings.NewReader("timestamp,value\n2010-07-17T23:00:00Z,0.0495\n2010-07-18T00:00:00Z,\n"))
	require.NoError(t, err)
	require.Len(t, ps, 1)
	assert.Equal(t, 23, ps[0].Time.Hour())
	_, err = ReadCSV(strings.NewReader("timestamp,value\nyesterday,1\n"))
	assert.Error(t, err)
}
