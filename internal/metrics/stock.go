package metrics

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/mioxin/kartg/internal/models"
	"github.com/prometheus/client_golang/prometheus"
)

type StockReader interface {
	Stock(context.Context) (map[models.CartridgeStatus]float64, error)
}

// stockCollector publishes only complete snapshots, including on concurrent scrapes.
type stockCollector struct {
	reader StockReader
	desc   *prometheus.Desc
	mu     sync.Mutex
	last   map[models.CartridgeStatus]float64
}

func (s *stockCollector) Describe(ch chan<- *prometheus.Desc) { ch <- s.desc }

func (s *stockCollector) Collect(ch chan<- prometheus.Metric) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	counts, err := s.reader.Stock(ctx)
	if err != nil {
		slog.Warn("Не удалось обновить остатки картриджей", "error", err)
	} else {
		s.last = counts
	}
	if s.last == nil {
		return
	}
	for status, label := range map[models.CartridgeStatus]string{
		models.CartridgeStatusInUse:     StatusInUse,
		models.CartridgeStatusRefilling: StatusRefilling,
		models.CartridgeStatusRetired:   StatusRetired,
	} {
		ch <- prometheus.MustNewConstMetric(s.desc, prometheus.GaugeValue, s.last[status], label)
	}
}
