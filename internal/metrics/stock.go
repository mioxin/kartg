package metrics

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"time"

	"github.com/mioxin/kartg/internal/models"
	"github.com/prometheus/client_golang/prometheus"
)

// stockCollector publishes only complete snapshots, including on concurrent scrapes.
type stockCollector struct {
	db   *sql.DB
	desc *prometheus.Desc
	mu   sync.Mutex
	last map[models.CartridgeStatus]float64
}

func (s *stockCollector) Describe(ch chan<- *prometheus.Desc) { ch <- s.desc }

func (s *stockCollector) Collect(ch chan<- prometheus.Metric) {
	s.mu.Lock()
	defer s.mu.Unlock()
	counts, err := s.read()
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

func (s *stockCollector) read() (map[models.CartridgeStatus]float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, "SELECT status, COUNT(*) FROM cartridges GROUP BY status")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	counts := make(map[models.CartridgeStatus]float64)
	for rows.Next() {
		var status models.CartridgeStatus
		var n float64
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		counts[status] = n
	}
	return counts, rows.Err()
}
