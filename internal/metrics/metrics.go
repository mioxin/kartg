package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

const (
	Namespace = "kartg"
	Subsystem = "server"
)

const NativeHistogramBucketFactor = 1.1

var Registry = prometheus.NewRegistry()

func init() {
	Registry.MustRegister(collectors.NewGoCollector())
	Registry.MustRegister(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
}

func NewNativeHistogramOpts(name, help string, buckets []float64) prometheus.HistogramOpts {
	opts := prometheus.HistogramOpts{
		Namespace: Namespace,
		Subsystem: Subsystem,
		Name:      name,
		Help:      help,
		Buckets:   buckets,
		NativeHistogramBucketFactor: NativeHistogramBucketFactor,
	}
	if len(buckets) == 0 {
		opts.Buckets = prometheus.DefBuckets
	}
	return opts
}

func NewCounterOpts(name, help string) prometheus.CounterOpts {
	return prometheus.CounterOpts{
		Namespace: Namespace,
		Subsystem: Subsystem,
		Name:      name,
		Help:      help,
	}
}

func NewGaugeOpts(name, help string) prometheus.GaugeOpts {
	return prometheus.GaugeOpts{
		Namespace: Namespace,
		Subsystem: Subsystem,
		Name:      name,
		Help:      help,
	}
}

func Register(c prometheus.Collector) error {
	return Registry.Register(c)
}

func MustRegister(cs ...prometheus.Collector) {
	Registry.MustRegister(cs...)
}
