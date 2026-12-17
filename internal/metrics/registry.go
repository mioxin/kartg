package metrics

import (
	"net/http"

	"gorm.io/gorm"
	gormprometheus "gorm.io/plugin/prometheus"
	grpcprom "github.com/grpc-ecosystem/go-grpc-middleware/providers/prometheus"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc/reflection"
)

type Metrics struct {
	Registry                        *prometheus.Registry
	ServerMetrics                   *grpcprom.ServerMetrics
	ClientMetrics                   *grpcprom.ClientMetrics
	HTTPRequestDuration             *prometheus.HistogramVec
	HTTPRequestsTotal               *prometheus.CounterVec
	HTTPRequestSize                 *prometheus.HistogramVec
	HTTPResponseSize                *prometheus.HistogramVec
	HTTPInFlightRequests            *prometheus.GaugeVec
	CartridgesTotal                 *prometheus.GaugeVec
	CartridgeRefillsTotal           *prometheus.CounterVec
	CartridgeOperationsTotal        *prometheus.CounterVec
	CartridgeStateTransitionsTotal  *prometheus.CounterVec
	CartridgeModelUsage             *prometheus.GaugeVec
	CartridgeRefillDuration         *prometheus.HistogramVec
	GORMPrometheus                  *gormprometheus.Prometheus
}

func NewMetrics() *Metrics {
	return &Metrics{
		Registry:                       Registry,
		ServerMetrics:                  ServerMetrics,
		ClientMetrics:                  ClientMetrics,
		HTTPRequestDuration:            HTTPRequestDuration,
		HTTPRequestsTotal:              HTTPRequestsTotal,
		HTTPRequestSize:                HTTPRequestSize,
		HTTPResponseSize:               HTTPResponseSize,
		HTTPInFlightRequests:           HTTPInFlightRequests,
		CartridgesTotal:                CartridgesTotal,
		CartridgeRefillsTotal:          CartridgeRefillsTotal,
		CartridgeOperationsTotal:       CartridgeOperationsTotal,
		CartridgeStateTransitionsTotal: CartridgeStateTransitionsTotal,
		CartridgeModelUsage:            CartridgeModelUsage,
		CartridgeRefillDuration:        CartridgeRefillDuration,
		GORMPrometheus:                 GORMPrometheus,
	}
}

func (m *Metrics) InitializeGRPCMetrics(server reflection.ServiceInfoProvider) {
	ServerMetrics.InitializeMetrics(server)
}

func (m *Metrics) RegisterGORM(db *gorm.DB) error {
	return db.Use(m.GORMPrometheus)
}

func (m *Metrics) HTTPHandler() http.Handler {
	return promhttp.HandlerFor(Registry, promhttp.HandlerOpts{
		EnableOpenMetrics: true,
	})
}
