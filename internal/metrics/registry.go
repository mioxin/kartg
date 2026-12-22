package metrics

import (
	"net/http"

	grpcprom "github.com/grpc-ecosystem/go-grpc-middleware/providers/prometheus"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc/reflection"
)

type Metrics struct {
	Registry                       *prometheus.Registry
	ServerMetrics                  *grpcprom.ServerMetrics
	ClientMetrics                  *grpcprom.ClientMetrics
	HTTPRequestDuration            *prometheus.HistogramVec
	HTTPRequestsTotal              *prometheus.CounterVec
	HTTPRequestSize                *prometheus.HistogramVec
	HTTPResponseSize               *prometheus.HistogramVec
	HTTPInFlightRequests           *prometheus.GaugeVec
	CartridgeRefillsTotal          *prometheus.CounterVec
	CartridgeOperationsTotal       *prometheus.CounterVec
	CartridgeStateTransitionsTotal *prometheus.CounterVec
	CartridgeRefillDuration        *prometheus.HistogramVec
}

func NewMetrics() *Metrics {
	m := &Metrics{Registry: prometheus.NewRegistry()}
	m.Registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	m.initHTTP()
	m.initGRPC()
	m.initBusiness()
	return m
}

func (m *Metrics) InitializeGRPCMetrics(server reflection.ServiceInfoProvider) {
	m.ServerMetrics.InitializeMetrics(server)
}

func (m *Metrics) HTTPHandler() http.Handler {
	return promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{
		EnableOpenMetrics: true,
	})
}
