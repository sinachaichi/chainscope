package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExplorer(t *testing.T) {
	_, node, h := setup()
	assert.Equal(t, http.StatusOK, get(h, "/bitcoin/api/blocks/700000", "good").Code)
	assert.Equal(t, "/api/v2/block/700000", node.path)
	assert.Equal(t, http.StatusNotFound, get(h, "/bitcoin/api/transactions/none", "good").Code)
	assert.Equal(t, http.StatusBadRequest, get(h, "/bitcoin/api/addresses/a%3Fb", "good").Code)

	var b struct{ Balance, TotalSent string }
	require.NoError(t, json.Unmarshal(get(h, "/bitcoin/api/balances/a1", "good").Body.Bytes(), &b))
	assert.Equal(t, "300", b.Balance)
	assert.Equal(t, "200", b.TotalSent)
	assert.JSONEq(t, `{"address":"b1","isWhale":true,"tag":"Binance"}`, get(h, "/bitcoin/api/wallets/b1", "good").Body.String())
	assert.Contains(t, get(h, "/bitcoin/api/wallets/zz", "good").Body.String(), "Unknown wallet")
}
