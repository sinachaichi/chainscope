package api

import (
	"fmt"
	"net/http"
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
func (s *Server) openAPI(w http.ResponseWriter, _ *http.Request) {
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

	paths := object{}
	for _, a := range s.Assets {
		base := "/" + a.Path + "/api/"
		paths[base+"metrics"] = object{"get": object{"tags": []string{a.Title + " catalog"},
			"summary": "All metrics with units", "responses": ok(object{"type": "array"})}}
		paths[base+"status"] = object{"get": object{"tags": []string{a.Title + " catalog"},
			"summary": "Node status", "responses": ok(object{"type": "object"})}}
		for _, m := range a.Metrics {
			paths[base+m.Name] = object{"get": object{
				"tags": []string{a.Title + " " + m.Group}, "summary": m.Description, "description": "Unit: " + m.Unit,
				"operationId": a.Path + "_" + m.Name, "parameters": params, "security": key, "responses": series}}
		}
		lookups := [][3]string{
			{"blocks", "id", "Block by height or hash"},
			{"transactions", "id", "Transaction by id"},
			{"addresses", "address", "Address with its transactions"},
			{"balances", "address", "Balance history of an address"},
			{"wallets", "address", "Tag of a known wallet"},
		}
		if a.UTXO {
			lookups = append(lookups, [3]string{"utxos", "address", "Unspent outputs of an address"})
		}
		for _, e := range lookups {
			paths[base+e[0]+"/{"+e[1]+"}"] = object{"get": object{
				"tags": []string{a.Title + " explorer"}, "summary": e[2], "security": key,
				"parameters": []object{{"name": e[1], "in": "path", "required": true, "schema": text}},
				"responses":  ok(object{"type": "object"})}}
		}
		paths[base+"tickers"] = object{"get": object{
			"tags": []string{a.Title + " explorer"}, "summary": "Exchange rate at a date", "security": key,
			"parameters": []object{param("currency", "Fiat currency, usd by default", text), param("date", "Date", text)},
			"responses":  ok(object{"type": "object"})}}
	}

	writeJSON(w, http.StatusOK, object{
		"openapi": "3.0.3",
		"info":    object{"title": "Chainscope API", "version": "1.0.0", "description": "On-chain analytics"},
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
