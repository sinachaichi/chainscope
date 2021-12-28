package api

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sinachaichi/chainscope/internal/ethereum"
	"github.com/sinachaichi/chainscope/internal/metric"
)

func TestOpenAPIListsEveryMetric(t *testing.T) {
	_, _, h := setup()
	var doc struct{ Paths map[string]interface{} }
	require.NoError(t, json.Unmarshal(get(h, "/openapi.json", "").Body.Bytes(), &doc))
	for _, m := range metric.All() {
		assert.Contains(t, doc.Paths, "/bitcoin/api/"+m.Name)
	}
	for _, m := range ethereum.Metrics() {
		assert.Contains(t, doc.Paths, "/ethereum/api/"+m.Name)
	}
}
