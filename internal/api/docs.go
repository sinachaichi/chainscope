package api

import (
	"fmt"
	"net/http"

	"github.com/sinachaichi/chainscope/internal/metric"
)

type object map[string]interface{}

const redoc = `<!DOCTYPE html>
<html><head><title>Chainscope API</title><meta charset="utf-8"></head>
<body style="margin:0"><redoc spec-url="/openapi.json"></redoc>
<script src="https://cdn.jsdelivr.net/npm/redoc@2.0.0-rc.59/bundles/redoc.standalone.js"></script>
</body></html>`

func docsPage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, redoc)
}

// openAPI builds the document from the catalog, so it never gets old.
func openAPI(w http.ResponseWriter, _ *http.Request) {
	param := func(name, desc string, schema object) object {
		return object{"name": name, "in": "query", "description": desc, "schema": schema}
	}
	text := object{"type": "string"}
	params := []object{
		param("time_frame", "Resolution, day by default",
			object{"type": "string", "enum": []string{"10min", "hour", "4hour", "day"}, "default": "day"}),
		param("time_after", "First time, such as 2021-10-18 or 2021-10-18T14:15:22Z", text),
		param("time_before", "Last time", text),
		param("ordering", "Sort order", object{"type": "string", "enum": []string{"time", "-time"}}),
		param("limit", "Maximum number of points",
			object{"type": "integer", "default": defaultLimit, "maximum": maxLimit}),
		param("format", "Response format", object{"type": "string", "enum": []string{"json", "csv"}}),
	}
	ok := func(schema object) object {
		return object{"200": object{"description": "OK",
			"content": object{"application/json": object{"schema": schema}}}}
	}
	series := ok(object{"type": "array", "items": object{"$ref": "#/components/schemas/Point"}})
	key := []object{{"ApiKey": []string{}}}

	paths := object{
		"/bitcoin/api/metrics": object{"get": object{"tags": []string{"catalog"},
			"summary": "All metrics with units", "responses": ok(object{"type": "array"})}},
		"/bitcoin/api/status": object{"get": object{"tags": []string{"catalog"},
			"summary": "Node status", "responses": ok(object{"type": "object"})}},
	}
	for _, m := range metric.All() {
		paths["/bitcoin/api/"+m.Name] = object{"get": object{
			"tags": []string{m.Group}, "summary": m.Description, "description": "Unit: " + m.Unit,
			"operationId": m.Name, "parameters": params, "security": key, "responses": series}}
	}
	for _, e := range [][3]string{
		{"blocks", "id", "Block by height or hash"},
		{"transactions", "id", "Transaction by id"},
		{"addresses", "address", "Address with its transactions"},
		{"balances", "address", "Balance history of an address"},
		{"utxos", "address", "Unspent outputs of an address"},
		{"wallets", "address", "Tag of a known wallet"},
	} {
		paths["/bitcoin/api/"+e[0]+"/{"+e[1]+"}"] = object{"get": object{
			"tags": []string{"explorer"}, "summary": e[2], "security": key,
			"parameters": []object{{"name": e[1], "in": "path", "required": true, "schema": text}},
			"responses":  ok(object{"type": "object"})}}
	}
	paths["/bitcoin/api/tickers"] = object{"get": object{
		"tags": []string{"explorer"}, "summary": "Exchange rate at a date", "security": key,
		"parameters": []object{param("currency", "Fiat currency, usd by default", text), param("date", "Date", text)},
		"responses":  ok(object{"type": "object"})}}

	writeJSON(w, http.StatusOK, object{
		"openapi": "3.0.3",
		"info":    object{"title": "Chainscope API", "version": "1.0.0", "description": "On-chain Bitcoin analytics"},
		"paths":   paths,
		"components": object{
			"securitySchemes": object{"ApiKey": object{"type": "apiKey", "in": "header", "name": "Authorization",
				"description": "Api-Key <key>"}},
			"schemas": object{"Point": object{"type": "object", "properties": object{
				"time":  object{"type": "string", "format": "date-time"},
				"value": object{"type": "string", "description": "Decimal number as text"}}}},
		},
	})
}
