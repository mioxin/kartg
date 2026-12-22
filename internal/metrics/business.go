package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
)

func (m *Metrics) initBusiness() {
	m.CartridgeRefillsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: Namespace,
			Subsystem: "cartridge",
			Name:      "refills_total",
			Help:      "Total number of cartridge refills",
		},
		[]string{},
	)

	m.CartridgeOperationsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: Namespace,
			Subsystem: "cartridge",
			Name:      "operations_total",
			Help:      "Total number of cartridge operations by type and status",
		},
		[]string{"operation_type", "status"},
	)

	m.CartridgeStateTransitionsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: Namespace,
			Subsystem: "cartridge",
			Name:      "state_transitions_total",
			Help:      "Total number of cartridge state transitions",
		},
		[]string{"from_status", "to_status"},
	)

	m.CartridgeRefillDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace:                   Namespace,
			Subsystem:                   "cartridge",
			Name:                        "refill_duration_seconds",
			Help:                        "Duration of cartridge refill operations in seconds",
			Buckets:                     []float64{1, 5, 15, 30, 60, 300, 600, 1800, 3600, 86400, 604800},
			NativeHistogramBucketFactor: NativeHistogramBucketFactor,
		},
		nil,
	)
	m.Registry.MustRegister(
		m.CartridgeRefillsTotal,
		m.CartridgeOperationsTotal,
		m.CartridgeStateTransitionsTotal,
		m.CartridgeRefillDuration,
	)
}

const (
	StatusInUse     = "in_use"
	StatusRefilling = "refilling"
	StatusRetired   = "retired"
)

const (
	OperationRegistration      = "registration"
	OperationSendToRefill      = "send_to_refill"
	OperationReceiveFromRefill = "receive_from_refill"
	OperationRetirement        = "retirement"
)

const (
	OpStatusSuccess = "success"
	OpStatusFailed  = "failed"
)

func (m *Metrics) RecordCartridgeRegistration() {
	m.CartridgeOperationsTotal.WithLabelValues(OperationRegistration, OpStatusSuccess).Inc()
}

func (m *Metrics) RecordCartridgeRefill() {
	m.CartridgeRefillsTotal.WithLabelValues().Inc()
}

func (m *Metrics) RecordCartridgeOperation(operationType, status string) {
	m.CartridgeOperationsTotal.WithLabelValues(operationType, status).Inc()
}

func (m *Metrics) RecordCartridgeStateTransition(fromStatus, toStatus string) {
	m.CartridgeStateTransitionsTotal.WithLabelValues(fromStatus, toStatus).Inc()
}

func (m *Metrics) RecordCartridgeRefillDuration(durationSeconds float64) {
	m.CartridgeRefillDuration.WithLabelValues().Observe(durationSeconds)
}
