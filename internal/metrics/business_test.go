package metrics_test

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/database"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/mioxin/kartg/internal/service"
	"github.com/stretchr/testify/require"
)

func TestStockAtScrape(t *testing.T) {
	m := metrics.NewMetrics()
	cfg := database.Config{DBPath: filepath.Join(t.TempDir(), "stock.db")}
	db, err := database.Open(cfg)
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)

	require.NoError(t, database.Migrate(t.Context(), db))
	for i := range 100 {
		id := fmt.Sprint(i)
		require.NoError(t, db.Create(&models.Cartridge{ID: id, Model: "secret-" + id}).Error)
	}
	require.NoError(t, pool.Close())
	cfg.Metrics = m
	db, err = database.Open(cfg)
	require.NoError(t, err)
	pool, err = db.DB()
	require.NoError(t, err)
	defer func() { _ = pool.Close() }()
	check := func(inUse, refilling int) {
		w := httptest.NewRecorder()
		m.HTTPHandler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
		body := w.Body.String()
		for status, n := range map[string]int{"in_use": inUse, "refilling": refilling, "retired": 0} {
			sample := fmt.Sprintf("kartg_cartridge_total{status=%q} %d\n", status, n)
			if !strings.Contains(body, sample) {
				t.Errorf("missing %s", sample)
			}
		}
		if strings.Contains(body, "secret-") || strings.Contains(body, "kartg_cartridge_model_usage") {
			t.Error("unbounded model labels")
		}
	}
	check(100, 0)
	svc := service.NewOperationServiceServer(repository.New(db), "", "", m)
	for i := range 100 {
		_, err := svc.SendToRefill(t.Context(), &proto.SendToRefillRequest{CartridgeId: fmt.Sprint(i)})
		require.NoError(t, err)
	}
	check(0, 100)
	for i := range 100 {
		_, err := svc.ReceiveFromRefill(t.Context(), &proto.ReceiveFromRefillRequest{CartridgeId: fmt.Sprint(i)})
		require.NoError(t, err)
	}
	check(100, 0)
	w := httptest.NewRecorder()
	m.HTTPHandler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	require.Contains(t, w.Body.String(), "\nkartg_cartridge_refill_duration_seconds_count 100\n")
	require.NoError(t, pool.Close())
	check(100, 0)
}
