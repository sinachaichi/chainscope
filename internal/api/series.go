package api

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
)

const (
	defaultLimit = 10000
	maxLimit     = 100000
	freeDelay    = 365 * 24 * time.Hour
)

func (c *coin) series(free bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := c.find(chi.URLParam(r, "metric"))
		if !ok {
			writeError(w, http.StatusNotFound, "unknown metric, see /"+c.Path+"/api/metrics")
			return
		}
		q := r.URL.Query()
		frame, err := metric.ParseFrame(q.Get("time_frame"))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if frame != metric.FrameDay && (free || m.DailyOnly) {
			writeError(w, http.StatusBadRequest, "only the day time frame is available here")
			return
		}
		sel, err := parseQuery(q)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if free {
			if edge := c.Now().Add(-freeDelay); sel.Before.IsZero() || sel.Before.After(edge) {
				sel.Before = edge
			}
		}

		var points []store.Point
		if frame == metric.FrameBlock {
			points, err = c.Asset.Series.BlockSeries(r.Context(), m.Name, sel)
		} else {
			points, err = c.Asset.Series.Series(r.Context(), frame, m.Name, sel)
		}
		if err != nil {
			c.fail(w, r, err)
			return
		}
		if q.Get("format") == "csv" {
			writeCSV(w, m.Name, points)
			return
		}
		writeJSON(w, http.StatusOK, points)
	}
}

func (a Asset) find(name string) (metric.Metric, bool) {
	for _, m := range a.Metrics {
		if m.Name == name {
			return m, true
		}
	}
	return metric.Metric{}, false
}

func parseQuery(q url.Values) (store.Query, error) {
	out := store.Query{Limit: defaultLimit}
	var err error
	if out.After, err = parseTime(q, "time_after"); err != nil {
		return out, err
	}
	if out.Before, err = parseTime(q, "time_before"); err != nil {
		return out, err
	}
	switch q.Get("ordering") {
	case "", "time":
	case "-time":
		out.Desc = true
	default:
		return out, fmt.Errorf("ordering must be time or -time")
	}
	if v := q.Get("limit"); v != "" {
		if out.Limit, err = strconv.Atoi(v); err != nil || out.Limit < 1 || out.Limit > maxLimit {
			return out, fmt.Errorf("limit must be from 1 to %d", maxLimit)
		}
	}
	return out, nil
}

func parseTime(q url.Values, key string) (time.Time, error) {
	v := q.Get(key)
	if v == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%s must look like 2021-10-18 or 2021-10-18T14:15:22Z", key)
}

func writeCSV(w http.ResponseWriter, name string, points []store.Point) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"timestamp", "value"})
	for _, p := range points {
		_ = cw.Write([]string{p.Time.Format(time.RFC3339), p.Value.String()})
	}
	cw.Flush()
}
