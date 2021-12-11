package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"

	"github.com/sinachaichi/chainscope/internal/stream"
)

// safeID matches heights, hashes and addresses, but no path or query.
var safeID = regexp.MustCompile(`^[0-9A-Za-z]{1,100}$`)

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	st, err := s.Node.Status(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"block": st.Blockbook, "base": st.Backend})
}

func (s *Server) block(w http.ResponseWriter, r *http.Request) {
	s.proxy(w, r, "id", "/api/v2/block/", page(r))
}

func (s *Server) transaction(w http.ResponseWriter, r *http.Request) {
	s.proxy(w, r, "id", "/api/v2/tx/", nil)
}

func (s *Server) address(w http.ResponseWriter, r *http.Request) {
	q := page(r)
	q.Set("pageSize", bounded(r, "page_size", 50, 1000))
	s.proxy(w, r, "address", "/api/v2/address/", q)
}

func (s *Server) proxy(w http.ResponseWriter, r *http.Request, param, path string, q url.Values) {
	if body, ok := s.fetch(w, r, param, path, q); ok {
		writeJSON(w, http.StatusOK, body)
	}
}

func (s *Server) fetch(w http.ResponseWriter, r *http.Request, param, path string, q url.Values) (json.RawMessage, bool) {
	id := chi.URLParam(r, param)
	if !safeID.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid "+param)
		return nil, false
	}
	body, err := s.Node.Raw(r.Context(), path+id, q)
	if err != nil {
		s.fail(w, r, err)
		return nil, false
	}
	return body, true
}

type balanceItem struct {
	Time     int64           `json:"time"`
	Received decimal.Decimal `json:"received"`
	Sent     decimal.Decimal `json:"sent"`
}

func (s *Server) balance(w http.ResponseWriter, r *http.Request) {
	q := url.Values{"fiatcurrency": {"usd"}, "groupBy": {"1"}}
	body, ok := s.fetch(w, r, "address", "/api/v2/balancehistory/", q)
	if !ok {
		return
	}
	history := []balanceItem{}
	if err := json.Unmarshal(body, &history); err != nil {
		s.fail(w, r, err)
		return
	}
	var received, sent decimal.Decimal
	for _, h := range history {
		received, sent = received.Add(h.Received), sent.Add(h.Sent)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"totalReceived": received, "totalSent": sent, "balance": received.Sub(sent), "history": history,
	})
}

func (s *Server) utxos(w http.ResponseWriter, r *http.Request) {
	body, ok := s.fetch(w, r, "address", "/api/v2/utxo/", url.Values{"confirmed": {"true"}})
	if !ok {
		return
	}
	items := []struct {
		TxID   string          `json:"txid"`
		Vout   int             `json:"vout"`
		Value  decimal.Decimal `json:"value"`
		Height int             `json:"height"`
	}{}
	if err := json.Unmarshal(body, &items); err != nil {
		s.fail(w, r, err)
		return
	}
	var total decimal.Decimal
	for _, it := range items {
		total = total.Add(it.Value)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"balance": total, "history": items})
}

func (s *Server) tickers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	currency := q.Get("currency")
	if currency == "" {
		currency = "usd"
	}
	at := s.Now().Add(-30 * time.Minute)
	if q.Get("date") != "" {
		t, err := parseTime(q, "date")
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		at = t
	}
	body, err := s.Node.Raw(r.Context(), "/api/v2/tickers/",
		url.Values{"currency": {currency}, "timestamp": {strconv.FormatInt(at.Unix(), 10)}})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) wallet(w http.ResponseWriter, r *http.Request) {
	addr := chi.URLParam(r, "address")
	tags, err := s.Store.Tags(r.Context(), []string{addr})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	tag, known := tags[addr]
	if !known {
		tag = stream.UnknownWallet
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"address": addr, "isWhale": known, "tag": tag})
}

func page(r *http.Request) url.Values {
	return url.Values{"page": {bounded(r, "page_number", 1, 1000000)}}
}

func bounded(r *http.Request, key string, def, max int) string {
	n, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || n < 1 {
		n = def
	}
	if n > max {
		n = max
	}
	return strconv.Itoa(n)
}
