package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/blockbook"
	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

var now = time.Date(2021, 12, 1, 0, 0, 0, 0, time.UTC)

type fakeStore struct {
	frame metric.Frame
	name  string
	query store.Query
	err   error
}

func (f *fakeStore) Ping(context.Context) error                         { return f.err }
func (f *fakeStore) ValidKey(_ context.Context, k string) (bool, error) { return k == "good", nil }

func (f *fakeStore) Series(_ context.Context, fr metric.Frame, n string, q store.Query) ([]store.Point, error) {
	f.frame, f.name, f.query = fr, n, q
	return []store.Point{{Time: now, Value: decimal.RequireFromString("1.5")}}, f.err
}

func (f *fakeStore) BlockSeries(_ context.Context, name string, q store.Query) ([]store.Point, error) {
	f.frame, f.name, f.query = metric.FrameBlock, name, q
	return []store.Point{}, nil
}

func (f *fakeStore) Tags(context.Context, []string) (map[string]string, error) {
	return map[string]string{"b1": "Binance"}, nil
}

type fakeNode struct{ path string }

func (f *fakeNode) Status(context.Context) (blockbook.Status, error) { return blockbook.Status{}, nil }

func (f *fakeNode) Raw(_ context.Context, path string, _ url.Values) (json.RawMessage, error) {
	f.path = path
	switch path {
	case "/api/v2/tx/none":
		return nil, blockbook.ErrNotFound
	case "/api/v2/balancehistory/a1":
		return json.RawMessage(`[{"time":1,"received":"500","sent":"0"},{"time":2,"received":"0","sent":"200"}]`), nil
	}
	return json.RawMessage(`{}`), nil
}

func setup() (*fakeStore, *fakeNode, http.Handler) {
	st, node := &fakeStore{}, &fakeNode{}
	s := &Server{Store: st, Assets: []Asset{
		{Path: "bitcoin", Title: "Bitcoin", Metrics: metric.All(), Series: st, Node: node, UTXO: true},
		{Path: "ethereum", Title: "Ethereum", Metrics: ethereum.Metrics(), Series: st, Node: node}},
		Socket: http.NotFoundHandler(), Origins: Origins{"https://app.test"},
		Log: zap.NewNop(), Now: func() time.Time { return now }}
	return st, node, s.Handler()
}

func get(h http.Handler, path, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if key != "" {
		r.Header.Set("Authorization", "Api-Key "+key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestKeys(t *testing.T) {
	_, _, h := setup()
	assert.Equal(t, http.StatusUnauthorized, get(h, "/bitcoin/api/price", "").Code)
	assert.Equal(t, http.StatusForbidden, get(h, "/bitcoin/api/price", "bad").Code)
	assert.Equal(t, http.StatusOK, get(h, "/bitcoin/api/price", "good").Code)
	assert.Equal(t, http.StatusOK, get(h, "/bitcoin/api/metrics", "").Code)
}

func TestAssetsHaveTheirOwnRoutes(t *testing.T) {
	st, _, h := setup()
	assert.Equal(t, http.StatusOK, get(h, "/ethereum/api/gas_used_sum", "good").Code)
	assert.Equal(t, "gas_used_sum", st.name)
	assert.Equal(t, http.StatusNotFound, get(h, "/bitcoin/api/gas_used_sum", "good").Code)
	assert.Equal(t, http.StatusNotFound, get(h, "/ethereum/api/sopr", "good").Code)
	assert.NotEqual(t, http.StatusNotFound, get(h, "/bitcoin/api/utxos/a1", "good").Code)
	assert.Equal(t, http.StatusNotFound, get(h, "/ethereum/api/utxos/a1", "good").Code)
}

func TestSeries(t *testing.T) {
	st, _, h := setup()
	w := get(h, "/bitcoin/api/mvrv?time_frame=hour&time_after=2012-04-20&time_before=2012-04-22T10:00:00Z&ordering=-time&limit=5", "good")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `[{"time":"2021-12-01T00:00:00Z","value":"1.5"}]`, w.Body.String())
	assert.Equal(t, metric.FrameHour, st.frame)
	assert.Equal(t, "mvrv", st.name)
	assert.Equal(t, store.Query{After: time.Date(2012, 4, 20, 0, 0, 0, 0, time.UTC),
		Before: time.Date(2012, 4, 22, 10, 0, 0, 0, time.UTC), Desc: true, Limit: 5}, st.query)

	get(h, "/bitcoin/api/size?time_frame=10min", "good")
	assert.Equal(t, metric.FrameBlock, st.frame)

	w = get(h, "/bitcoin/api/price?format=csv", "good")
	assert.Equal(t, "timestamp,value\n2021-12-01T00:00:00Z,1.5\n", w.Body.String())
}

func TestSeriesErrors(t *testing.T) {
	st, _, h := setup()
	for path, code := range map[string]int{
		"nothing":                        http.StatusNotFound,
		"price?time_frame=week":          http.StatusBadRequest,
		"price?time_after=now":           http.StatusBadRequest,
		"price?limit=0":                  http.StatusBadRequest,
		"price?ordering=value":           http.StatusBadRequest,
		"puell_multiple?time_frame=hour": http.StatusBadRequest,
	} {
		assert.Equal(t, code, get(h, "/bitcoin/api/"+path, "good").Code, path)
	}
	st.err = errors.New("password=secret")
	w := get(h, "/bitcoin/api/price", "good")
	assert.Equal(t, http.StatusBadGateway, w.Code)
	assert.NotContains(t, w.Body.String(), "secret")
}

func TestFreeTier(t *testing.T) {
	st, _, h := setup()
	edge := now.AddDate(-1, 0, 0)
	require.Equal(t, http.StatusOK, get(h, "/bitcoin/api_test/price", "").Code)
	assert.Equal(t, edge, st.query.Before)
	get(h, "/bitcoin/api_test/price?time_before=2021-11-01", "")
	assert.Equal(t, edge, st.query.Before)
	get(h, "/bitcoin/api_test/price?time_before=2015-01-01", "")
	assert.Equal(t, 2015, st.query.Before.Year())
	assert.Equal(t, http.StatusBadRequest, get(h, "/bitcoin/api_test/price?time_frame=hour", "").Code)
}

func TestCORS(t *testing.T) {
	_, _, h := setup()
	for origin, want := range map[string]string{"https://app.test": "https://app.test", "https://evil.test": ""} {
		r := httptest.NewRequest(http.MethodOptions, "/bitcoin/api/price", nil)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		assert.Equal(t, want, w.Header().Get("Access-Control-Allow-Origin"))
	}
}
