package metrics

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

func (m *Metrics) initHTTP() {
	m.HTTPRequestDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace:                   Namespace,
			Subsystem:                   "http",
			Name:                        "request_duration_seconds",
			Help:                        "Duration of HTTP requests in seconds",
			Buckets:                     []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
			NativeHistogramBucketFactor: NativeHistogramBucketFactor,
		},
		[]string{"method", "path", "status"},
	)

	m.HTTPRequestsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: Namespace,
			Subsystem: "http",
			Name:      "requests_total",
			Help:      "Total number of HTTP requests",
		},
		[]string{"method", "path", "status"},
	)

	m.HTTPRequestSize = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace:                   Namespace,
			Subsystem:                   "http",
			Name:                        "request_size_bytes",
			Help:                        "Size of HTTP request bodies in bytes",
			Buckets:                     []float64{100, 1000, 10000, 100000, 1000000},
			NativeHistogramBucketFactor: NativeHistogramBucketFactor,
		},
		[]string{"method", "path"},
	)

	m.HTTPResponseSize = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace:                   Namespace,
			Subsystem:                   "http",
			Name:                        "response_size_bytes",
			Help:                        "Size of HTTP response bodies in bytes",
			Buckets:                     []float64{100, 1000, 10000, 100000, 1000000},
			NativeHistogramBucketFactor: NativeHistogramBucketFactor,
		},
		[]string{"method", "path"},
	)

	m.HTTPInFlightRequests = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: Namespace,
			Subsystem: "http",
			Name:      "in_flight_requests",
			Help:      "Number of HTTP requests currently being processed",
		},
		[]string{"method", "path"},
	)
	m.Registry.MustRegister(
		m.HTTPRequestDuration,
		m.HTTPRequestsTotal,
		m.HTTPRequestSize,
		m.HTTPResponseSize,
		m.HTTPInFlightRequests,
	)
}

type responseWriter struct {
	http.ResponseWriter
	statusCode int
	size       int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(data []byte) (int, error) {
	n, err := rw.ResponseWriter.Write(data)
	rw.size += n
	return n, err
}

type routeKey struct{}

// SetHTTPRoute records a registered route template or fixed group, never a raw URL.
// The router may receive a derived request, so share the label through its context.
func SetHTTPRoute(r *http.Request, pattern string) {
	if route, ok := r.Context().Value(routeKey{}).(*string); ok {
		*route = pattern
	}
}

func normalizeMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	default:
		return "OTHER"
	}
}

func (m *Metrics) InstrumentHandler(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		method := normalizeMethod(r.Method)
		// Routing hasn't happened yet. Changing this label later would leak gauges.
		inFlight := m.HTTPInFlightRequests.WithLabelValues(method, "all")
		inFlight.Inc()
		defer inFlight.Dec()

		path := "unknown"
		r = r.WithContext(context.WithValue(r.Context(), routeKey{}, &path))
		rw := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}

		requestSize := r.ContentLength
		handler.ServeHTTP(rw, r)
		duration := time.Since(start).Seconds()
		if requestSize > 0 {
			m.HTTPRequestSize.WithLabelValues(method, path).Observe(float64(requestSize))
		}

		status := strconv.Itoa(rw.statusCode)

		m.HTTPRequestDuration.WithLabelValues(method, path, status).Observe(duration)
		m.HTTPRequestsTotal.WithLabelValues(method, path, status).Inc()

		if rw.size > 0 {
			m.HTTPResponseSize.WithLabelValues(method, path).Observe(float64(rw.size))
		}
	})
}
