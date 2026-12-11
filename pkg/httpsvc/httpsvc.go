// Package httpsvc mounts health, metrics, inbound send, and SSE on one mux.
package httpsvc

import (
	"expvar"
	"net/http"

	"github.com/fastygo/bot/pkg/delivery"
	"github.com/fastygo/bot/pkg/metrics"
	"github.com/fastygo/bot/pkg/sendapi"
)

// Options is opt-in HTTP surface. Nil fields are omitted.
type Options struct {
	Health  *metrics.Health
	Metrics *metrics.Registry
	Send    sendapi.Config
	SSE     *delivery.SSEHub
	Expvar  bool
}

// New returns a mux with the enabled health, metrics, send and SSE endpoints.
func New(opts Options) http.Handler {
	mux := http.NewServeMux()
	h := opts.Health
	if h == nil {
		h = metrics.NewHealth()
	}
	mux.HandleFunc("GET /healthz", h.Healthz)
	mux.HandleFunc("GET /readyz", h.Readyz)
	if opts.Metrics != nil {
		mux.Handle("GET /metrics", opts.Metrics)
	}
	if opts.Expvar {
		mux.Handle("GET /debug/vars", expvar.Handler())
	}
	if opts.Send.Sender != nil || len(opts.Send.HMACSecret) > 0 || opts.Send.BearerToken != "" {
		mux.Handle("POST /v1/send", sendapi.Handler(opts.Send))
	}
	if opts.SSE != nil {
		mux.Handle("GET /v1/events", opts.SSE)
	}
	return mux
}
