package telemetry

import (
	"context"
	"crypto/subtle"
	"errors"
	"github.com/hibiken/asynq"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"net/http"
	"os"
	"time"
)

var Events = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "estude_event_operations_total", Help: "Bounded queue operation outcomes."}, []string{"stage", "outcome"})
var Pending = prometheus.NewGauge(prometheus.GaugeOpts{Name: "estude_outbox_pending", Help: "Pending outbox rows seen in the last dispatcher pass."})
var Dead = prometheus.NewGauge(prometheus.GaugeOpts{Name: "estude_outbox_dead_letters", Help: "Dead-letter rows seen in the last dispatcher pass."})

var AIRequests = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "estude_ai_requests_total", Help: "AI provider requests by bounded operation and outcome."}, []string{"operation", "outcome"})
var AITokens = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "estude_ai_tokens_total", Help: "Provider-reported generation token use; embedding units are recorded per operation in PostgreSQL."}, []string{"direction"})
var AILatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "estude_ai_request_duration_seconds", Help: "AI provider call wall time.", Buckets: []float64{0.1, 1, 5, 10, 20, 30}}, []string{"operation"})

type QueueStats interface {
	GetQueueInfo(string) (*asynq.QueueInfo, error)
}

func Register(r *prometheus.Registry, queue QueueStats) {
	r.MustRegister(Events, Pending, Dead, AIRequests, AITokens, AILatency)
	if queue != nil {
		r.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "estude_queue_archived", Help: "Archived events and critical tasks, -1 when unavailable."}, func() float64 {
			total := 0
			for _, name := range []string{"events", "critical"} {
				i, e := queue.GetQueueInfo(name)
				if errors.Is(e, asynq.ErrQueueNotFound) {
					continue
				}
				if e != nil {
					return -1
				}
				total += i.Archived
			}
			return float64(total)
		}))
	}
}
func Protect(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "unauthorized", 401)
			return
		}
		next.ServeHTTP(w, r)
	})
}
func Serve(ctx context.Context, queue QueueStats) func() {
	addr := os.Getenv("METRICS_ADDR")
	if addr == "" {
		return func() {}
	}
	registry := prometheus.NewRegistry()
	registry.MustRegister(prometheus.NewGoCollector())
	Register(registry, queue)
	srv := &http.Server{Addr: addr, Handler: Protect(os.Getenv("METRICS_TOKEN"), promhttp.HandlerFor(registry, promhttp.HandlerOpts{})), ReadHeaderTimeout: 3 * time.Second}
	go func() { _ = srv.ListenAndServe() }()
	return func() {
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}
}
