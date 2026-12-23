package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/database"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestLegacyRefillCycle(t *testing.T) {
	ctx := t.Context()
	fixture, err := os.ReadFile("../database/testdata/legacy.sql")
	require.NoError(t, err)
	db, err := database.Open(database.Config{DBPath: filepath.Join(t.TempDir(), "legacy.db")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close(db)) })
	require.NoError(t, db.Exec(string(fixture)).Error)
	require.NoError(t, database.Migrate(ctx, db))
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:clock", func(tx *gorm.DB) {
		if event, ok := tx.Statement.Dest.(*models.Transaction); ok {
			event.Timestamp = time.Date(2025, 1, 1, 10, 30, 0, 0, time.UTC)
		}
	}))
	m := metrics.NewMetrics()
	repo := repository.New(db)
	svc := NewOperationServiceServer(repo, "", "", m)
	c, err := svc.ReceiveFromRefill(ctx, &proto.ReceiveFromRefillRequest{CartridgeId: "A"})
	require.NoError(t, err)
	require.EqualValues(t, 8, c.TotalRefills)
	require.Contains(t, operationSamples(t, m), "refill_duration_seconds_sum 1800\n")
	require.NoError(t, database.Migrate(ctx, db))
	for _, desc := range []bool{false, true} {
		events, err := repo.History(ctx, "A", desc)
		require.NoError(t, err)
		require.Len(t, events, 4)
		for i, id := range []string{"send-1", "z-receive", "a-send"} {
			pos := i
			if desc {
				pos = len(events) - 1 - i
			}
			require.Equal(t, id, events[pos].ID)
		}
	}
}

func TestConcurrentRegistrations(t *testing.T) {
	cfg := database.Config{DBPath: filepath.Join(t.TempDir(), "register.db")}
	db, err := database.Open(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close(db)) })
	require.NoError(t, database.Migrate(t.Context(), db))
	other, err := database.Open(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close(other)) })
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, conn := range []*gorm.DB{db, other} {
		go func() {
			<-start
			_, err := repository.New(conn).Register(t.Context(), "a", "M")
			results <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	require.NoError(t, first)
	require.NoError(t, second)
	var numbers []int64
	require.NoError(t, db.Model(&models.Transaction{}).Order("sequence").Pluck("sequence", &numbers).Error)
	require.Equal(t, []int64{1, 2}, numbers)
	var model models.CartridgeModel
	require.NoError(t, db.First(&model).Error)
	require.Equal(t, 2, model.UsageCount)
}
