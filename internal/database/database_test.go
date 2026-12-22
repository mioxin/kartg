package database

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mioxin/kartg/internal/metrics"
)

func TestPoolMetrics(t *testing.T) {
	m := metrics.NewMetrics()
	db, err := New(Config{DBPath: filepath.Join(t.TempDir(), "test.db"), Metrics: m})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	var result int
	require.NoError(t, db.Raw("SELECT 1").Scan(&result).Error)
	require.Equal(t, 1, result)

	w := httptest.NewRecorder()
	m.HTTPHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	require.Equal(t, http.StatusOK, w.Code)
	for _, suffix := range []string{"max_open_connections", "open_connections", "idle_connections", "in_use_connections", "wait_count_total", "wait_duration_seconds_total", "max_idle_closed_total", "max_idle_time_closed_total", "max_lifetime_closed_total"} {
		sample := "go_sql_" + suffix + `{db_name="kartg"} `
		if !strings.Contains(w.Body.String(), sample) {
			t.Errorf("missing %s", sample)
		}
	}
	require.Contains(t, w.Body.String(), `go_sql_max_open_connections{db_name="kartg"} 100`)
	require.Contains(t, w.Body.String(), `go_sql_open_connections{db_name="kartg"} 1`)
}
