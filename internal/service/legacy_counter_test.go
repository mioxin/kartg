package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/database"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/require"
)

func TestReceiveFromRefillWithNullLegacyCounter(t *testing.T) {
	ctx := t.Context()
	fixture, err := os.ReadFile("../database/testdata/legacy.sql")
	require.NoError(t, err)
	db, err := database.Open(database.Config{DBPath: filepath.Join(t.TempDir(), "legacy.db")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close(db)) })
	require.NoError(t, db.Exec(string(fixture)).Error)
	require.NoError(t, db.Exec("UPDATE cartridges SET total_refills = NULL WHERE id = ?", "A").Error)
	require.NoError(t, database.Migrate(ctx, db))

	repo := repository.New(db)
	svc := NewOperationServiceServer(repo, "", "", metrics.NewMetrics())
	result, err := svc.ReceiveFromRefill(ctx, &proto.ReceiveFromRefillRequest{CartridgeId: "A"})
	require.NoError(t, err)
	require.EqualValues(t, 1, result.TotalRefills)

	stored, err := repo.FindByID(ctx, "A")
	require.NoError(t, err)
	require.Equal(t, 1, stored.TotalRefills)
	require.Equal(t, models.CartridgeStatusInUse, stored.Status)
}
