// Package telemetry sets up logs and Prometheus metrics.
package telemetry

import (
	"fmt"
	"os"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Metrics of the running process.
var (
	HTTPSeconds = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "chainscope_http_request_duration_seconds",
		Help: "Request latency by route and status.",
	}, []string{"route", "status"})
	StoredHeight = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "chainscope_stored_height",
		Help: "Height of the last stored block.",
	}, []string{"asset"})
	SocketClients = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "chainscope_socket_clients",
		Help: "Connected WebSocket clients.",
	})
)

// NewLogger writes JSON logs to stderr.
func NewLogger(level string) (*zap.Logger, error) {
	var l zapcore.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("log level %q: %w", level, err)
	}
	enc := zap.NewProductionEncoderConfig()
	enc.EncodeTime = zapcore.ISO8601TimeEncoder
	enc.EncodeDuration = zapcore.StringDurationEncoder
	return zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(enc), zapcore.Lock(os.Stderr), l)), nil
}
