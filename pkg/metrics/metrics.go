// Package metrics is a small in-process counter/gauge/histogram registry.
// It can render Prometheus text format and publish via expvar without extra deps.
package metrics

import (
	"expvar"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Registry holds named series. Zero value is ready.
type Registry struct {
	mu      sync.Mutex
	series  map[string]*series
	expvarP *expvar.Map
}

type kind int

const (
	kindCounter kind = iota
	kindGauge
	kindHistogram
)

type series struct {
	kind   kind
	help   string
	points map[string]*point // encoded labels
}

type point struct {
	labels string // prometheus label set, e.g. {channel="telegram"}
	n      atomic.Int64
	sumNS  atomic.Int64
}

func labelsKey(pairs []string) (enc, key string) {
	if len(pairs) == 0 {
		return "", ""
	}
	if len(pairs)%2 != 0 {
		pairs = append(pairs, "")
	}
	type kv struct{ k, v string }
	kvs := make([]kv, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		kvs = append(kvs, kv{sanitize(pairs[i]), sanitize(pairs[i+1])})
	}
	sort.Slice(kvs, func(i, j int) bool { return kvs[i].k < kvs[j].k })
	var b, kb strings.Builder
	b.WriteByte('{')
	for i, p := range kvs {
		if i > 0 {
			b.WriteByte(',')
			kb.WriteByte(',')
		}
		fmt.Fprintf(&b, `%s="%s"`, p.k, p.v)
		kb.WriteString(p.k)
		kb.WriteByte('=')
		kb.WriteString(p.v)
	}
	b.WriteByte('}')
	return b.String(), kb.String()
}

func sanitize(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func (r *Registry) get(name string, k kind, help string, pairs []string) *point {
	enc, key := labelsKey(pairs)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.series == nil {
		r.series = make(map[string]*series)
	}
	s := r.series[name]
	if s == nil {
		s = &series{kind: k, help: help, points: make(map[string]*point)}
		r.series[name] = s
	}
	p := s.points[key]
	if p == nil {
		p = &point{labels: enc}
		s.points[key] = p
	}
	return p
}

// Inc adds 1 to a counter.
func (r *Registry) Inc(name string, pairs ...string) {
	r.Add(name, 1, pairs...)
}

// Add adds n to a counter.
func (r *Registry) Add(name string, n int64, pairs ...string) {
	r.get(name, kindCounter, "", pairs).n.Add(n)
}

// Set sets a gauge.
func (r *Registry) Set(name string, n int64, pairs ...string) {
	r.get(name, kindGauge, "", pairs).n.Store(n)
}

// Observe records a duration sample.
func (r *Registry) Observe(name string, d time.Duration, pairs ...string) {
	p := r.get(name, kindHistogram, "", pairs)
	p.n.Add(1)
	p.sumNS.Add(int64(d))
}

// Get returns the current value of a counter or gauge.
func (r *Registry) Get(name string, pairs ...string) int64 {
	_, key := labelsKey(pairs)
	r.mu.Lock()
	s := r.series[name]
	r.mu.Unlock()
	if s == nil {
		return 0
	}
	p := s.points[key]
	if p == nil {
		return 0
	}
	return p.n.Load()
}

// WritePrometheus writes text exposition format to w.
func (r *Registry) WritePrometheus(w io.Writer) {
	r.mu.Lock()
	names := make([]string, 0, len(r.series))
	for n := range r.series {
		names = append(names, n)
	}
	sort.Strings(names)
	type snap struct {
		name string
		s    *series
		pts  []struct {
			labels string
			n, sum int64
		}
	}
	snaps := make([]snap, 0, len(names))
	for _, name := range names {
		s := r.series[name]
		item := snap{name: name, s: s}
		keys := make([]string, 0, len(s.points))
		for k := range s.points {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			p := s.points[k]
			item.pts = append(item.pts, struct {
				labels string
				n, sum int64
			}{p.labels, p.n.Load(), p.sumNS.Load()})
		}
		snaps = append(snaps, item)
	}
	r.mu.Unlock()

	for _, item := range snaps {
		typ := "counter"
		switch item.s.kind {
		case kindGauge:
			typ = "gauge"
		case kindHistogram:
			typ = "summary"
		}
		fmt.Fprintf(w, "# TYPE %s %s\n", item.name, typ)
		for _, p := range item.pts {
			switch item.s.kind {
			case kindHistogram:
				fmt.Fprintf(w, "%s_count%s %d\n", item.name, p.labels, p.n)
				fmt.Fprintf(w, "%s_sum%s %f\n", item.name, p.labels, float64(p.sum)/1e9)
			default:
				fmt.Fprintf(w, "%s%s %d\n", item.name, p.labels, p.n)
			}
		}
	}
}

// ServeHTTP writes the Prometheus text exposition.
func (r *Registry) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	r.WritePrometheus(w)
}

// PublishExpvar publishes a map named "bot" (or name) once.
func (r *Registry) PublishExpvar(name string) {
	if name == "" {
		name = "bot"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.expvarP != nil {
		return
	}
	m := expvar.NewMap(name)
	r.expvarP = m
	m.Init()
}
