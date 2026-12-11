package metrics

import (
	"net/http"
	"sync/atomic"
)

// Health serves /healthz and /readyz.
type Health struct {
	ready atomic.Bool
	check func() error
}

func NewHealth() *Health {
	h := &Health{}
	h.ready.Store(true)
	return h
}

func (h *Health) SetReady(v bool) { h.ready.Store(v) }

func (h *Health) SetCheck(fn func() error) { h.check = fn }

func (h *Health) Healthz(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

func (h *Health) Readyz(w http.ResponseWriter, _ *http.Request) {
	if !h.ready.Load() {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}
	if h.check != nil {
		if err := h.check(); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

func (h *Health) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.Healthz)
	mux.HandleFunc("GET /readyz", h.Readyz)
	return mux
}
