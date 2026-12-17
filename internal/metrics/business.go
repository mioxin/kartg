package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
)

var (
	CartridgesTotal = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: Namespace,
			Subsystem: "cartridge",
			Name:      "total",
			Help:      "Total number of cartridges by status",
		},
		[]string{"status"},
	)

	CartridgeRefillsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: Namespace,
			Subsystem: "cartridge",
			Name:      "refills_total",
			Help:      "Total number of cartridge refills",
		},
		[]string{},
	)

	CartridgeOperationsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: Namespace,
			Subsystem: "cartridge",
			Name:      "operations_total",
			Help:      "Total number of cartridge operations by type and status",
		},
		[]string{"operation_type", "status"},
	)

	CartridgeStateTransitionsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: Namespace,
			Subsystem: "cartridge",
			Name:      "state_transitions_total",
			Help:      "Total number of cartridge state transitions",
		},
		[]string{"from_status", "to_status"},
	)

	CartridgeModelUsage = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: Namespace,
			Subsystem: "cartridge",
			Name:      "model_usage",
			Help:      "Number of cartridges per model",
		},
		[]string{"model"},
	)

	CartridgeRefillDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace:                   Namespace,
			Subsystem:                   "cartridge",
			Name:                        "refill_duration_seconds",
			Help:                        "Duration of cartridge refill operations in seconds",
			Buckets:                     []float64{1, 5, 15, 30, 60, 300, 600, 1800, 3600, 86400, 604800},
			NativeHistogramBucketFactor: NativeHistogramBucketFactor,
		},
		[]string{"model"},
	)
)

func init() {
	MustRegister(
		CartridgesTotal,
		CartridgeRefillsTotal,
		CartridgeOperationsTotal,
		CartridgeStateTransitionsTotal,
		CartridgeModelUsage,
		CartridgeRefillDuration,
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

func RecordCartridgeStatus(status string, count float64) {
	CartridgesTotal.WithLabelValues(status).Set(count)
}

func RecordCartridgeRegistration() {
	RecordCartridgeOperation(OperationRegistration, OpStatusSuccess)
}

func RecordCartridgeRefill() {
	CartridgeRefillsTotal.WithLabelValues().Inc()
}

func RecordCartridgeOperation(operationType, status string) {
	CartridgeOperationsTotal.WithLabelValues(operationType, status).Inc()
}

func RecordCartridgeStateTransition(fromStatus, toStatus string) {
	CartridgeStateTransitionsTotal.WithLabelValues(fromStatus, toStatus).Inc()
}

func RecordCartridgeModelUsage(model string, count float64) {
	CartridgeModelUsage.WithLabelValues(model).Set(count)
}

func RecordCartridgeRefillDuration(model string, durationSeconds float64) {
	CartridgeRefillDuration.WithLabelValues(model).Observe(durationSeconds)
}

func (m *Metrics) RecordCartridgeRegistration() {
	if m != nil && m.CartridgeOperationsTotal != nil {
		m.CartridgeOperationsTotal.WithLabelValues(OperationRegistration, OpStatusSuccess).Inc()
		return
	}
	RecordCartridgeRegistration()
}

func (m *Metrics) RecordCartridgeRefill() {
	if m != nil && m.CartridgeRefillsTotal != nil {
		m.CartridgeRefillsTotal.WithLabelValues().Inc()
		return
	}
	RecordCartridgeRefill()
}

func (m *Metrics) RecordCartridgeOperation(operationType, status string) {
	if m != nil && m.CartridgeOperationsTotal != nil {
		m.CartridgeOperationsTotal.WithLabelValues(operationType, status).Inc()
		return
	}
	RecordCartridgeOperation(operationType, status)
}

func (m *Metrics) RecordCartridgeStateTransition(fromStatus, toStatus string) {
	if m != nil && m.CartridgeStateTransitionsTotal != nil {
		m.CartridgeStateTransitionsTotal.WithLabelValues(fromStatus, toStatus).Inc()
		return
	}
	RecordCartridgeStateTransition(fromStatus, toStatus)
}

func (m *Metrics) RecordCartridgeStatus(status string, count float64) {
	if m != nil && m.CartridgesTotal != nil {
		m.CartridgesTotal.WithLabelValues(status).Set(count)
		return
	}
	RecordCartridgeStatus(status, count)
}

func (m *Metrics) RecordCartridgeModelUsage(model string, count float64) {
	if m != nil && m.CartridgeModelUsage != nil {
		m.CartridgeModelUsage.WithLabelValues(model).Set(count)
		return
	}
	RecordCartridgeModelUsage(model, count)
}

func (m *Metrics) RecordCartridgeRefillDuration(model string, durationSeconds float64) {
	if m != nil && m.CartridgeRefillDuration != nil {
		m.CartridgeRefillDuration.WithLabelValues(model).Observe(durationSeconds)
		return
	}
	RecordCartridgeRefillDuration(model, durationSeconds)
}
