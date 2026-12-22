package metrics

import (
	"database/sql"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

func (m *Metrics) RegisterDatabase(db *sql.DB) error {
	if err := m.Registry.Register(collectors.NewDBStatsCollector(db, "kartg")); err != nil {
		return err
	}
	return m.Registry.Register(&stockCollector{db: db, desc: prometheus.NewDesc(Namespace+"_cartridge_total", "Total number of cartridges by status", []string{"status"}, nil)})
}
