package database

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/mioxin/kartg/internal/metrics"
)

func TestPoolMetrics(t *testing.T) {
	m := metrics.NewMetrics()
	db, err := Open(Config{DBPath: filepath.Join(t.TempDir(), "test.db"), Metrics: m})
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

func TestSQLiteConnections(t *testing.T) {
	db, err := Open(Config{DBPath: filepath.Join(t.TempDir(), "connections.db")})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	ctx := t.Context()
	first, err := pool.Conn(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, first.Close()) })
	second, err := pool.Conn(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, second.Close()) })

	for _, conn := range []*sql.Conn{first, second} {
		var journal string
		var timeout int
		require.NoError(t, conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal))
		require.NoError(t, conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&timeout))
		require.Equal(t, "wal", journal)
		require.Equal(t, 5000, timeout)
	}

	// BEGIN IMMEDIATE должен занять единственное место писателя до первого чтения.
	tx, err := first.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	_, err = second.ExecContext(ctx, "PRAGMA busy_timeout = 0")
	require.NoError(t, err)
	other, err := second.BeginTx(ctx, nil)
	if err == nil {
		require.NoError(t, other.Rollback())
		t.Fatal("second writer acquired the same database")
	}
	require.ErrorContains(t, err, "database is locked")
}

func TestUnsupportedDriver(t *testing.T) {
	for _, driver := range []string{"postgres", "invalid"} {
		t.Run(driver, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "missing.db")
			db, err := Open(Config{Driver: driver, DBPath: path})
			require.ErrorContains(t, err, "unsupported database driver")
			require.Nil(t, db)
			require.NoFileExists(t, path)
		})
	}
}

func TestDatabaseLifecycle(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DBPath: filepath.Join(t.TempDir(), "new.db")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, Close(db)) })
	ready := Readiness(t.Context(), db)
	require.NoError(t, ready())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, Migrate(ctx, db), context.Canceled)
	require.ErrorIs(t, Readiness(ctx, db)(), context.Canceled)
	for range 2 {
		require.NoError(t, Migrate(t.Context(), db))
		for _, table := range []string{"users", "cartridges", "cartridge_models", "transactions"} {
			require.True(t, db.Migrator().HasTable(table), table)
		}
	}
	require.NoError(t, Close(db))
	require.Error(t, ready())
}

func TestLogOmitsBoundValues(t *testing.T) {
	db, err := Open(Config{DBPath: ":memory:", LogLevel: "debug"})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, Close(db)) })
	filter, ok := db.Logger.(gorm.ParamsFilter)
	require.True(t, ok)
	query, params := filter.ParamsFilter(t.Context(), "INSERT INTO users (password) VALUES (?)", "synthetic-hash")
	require.NotContains(t, query, "synthetic-hash")
	require.Empty(t, params)
}
