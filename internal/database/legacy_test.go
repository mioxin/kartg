package database

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mioxin/kartg/internal/models"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// legacyDB loads a frozen SQLite schema without running the current migration.
func legacyDB(t *testing.T) *gorm.DB {
	t.Helper()
	schema, err := os.ReadFile("testdata/legacy.sql")
	require.NoError(t, err)
	db, err := Open(Config{DBPath: filepath.Join(t.TempDir(), "legacy.db")})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, db.Exec(string(schema)).Error)
	return db
}

func TestLegacyFixture(t *testing.T) {
	db := legacyDB(t)
	var ids []string
	require.NoError(t, db.Model(&models.Transaction{}).Where("cartridge_id = ?", "A").Order("timestamp, rowid").Pluck("id", &ids).Error)
	require.Equal(t, []string{"send-1", "z-receive", "a-send"}, ids)
	require.NoError(t, db.Unscoped().Model(&models.Transaction{}).Where("cartridge_id = ?", "A").Order("timestamp, rowid").Pluck("id", &ids).Error)
	require.Equal(t, []string{"deleted", "send-1", "z-receive", "a-send"}, ids)
}

func TestMigrateLegacy(t *testing.T) {
	db := legacyDB(t)
	for range 2 {
		require.NoError(t, Migrate(t.Context(), db))
		var c models.Cartridge
		require.NoError(t, db.First(&c, "id = ?", "A").Error)
		require.Equal(t, 7, c.TotalRefills)
		require.Equal(t, models.CartridgeStatusRefilling, c.Status)
		var user models.User
		require.NoError(t, db.First(&user, 3).Error)
		require.True(t, user.Disabled)
		require.Equal(t, 4, user.PasswordVersion)
		require.Equal(t, models.RoleAnalyst, user.Role)
		require.ErrorIs(t, db.First(&models.User{}, 8).Error, gorm.ErrRecordNotFound)
		require.NoError(t, db.Unscoped().First(&models.User{}, 8).Error)
		require.ErrorIs(t, db.First(&models.CartridgeModel{}, 7).Error, gorm.ErrRecordNotFound)
		require.NoError(t, db.Unscoped().First(&models.CartridgeModel{}, 7).Error)
		var events []models.Transaction
		require.NoError(t, db.Unscoped().Find(&events).Error)
		require.Len(t, events, 5)
	}
}

func TestLegacySequence(t *testing.T) {
	db := legacyDB(t)
	for range 2 {
		require.NoError(t, Migrate(t.Context(), db))
		var ids []string
		require.NoError(t, db.Unscoped().Model(&models.Transaction{}).Where("cartridge_id = ?", "A").
			Order("sequence").Pluck("id", &ids).Error)
		require.Equal(t, []string{"deleted", "send-1", "z-receive", "a-send"}, ids)
		var seq []int64
		require.NoError(t, db.Unscoped().Model(&models.Transaction{}).Order("cartridge_id, sequence").Pluck("sequence", &seq).Error)
		require.Equal(t, []int64{1, 2, 3, 4, 1}, seq)
		// Номер удалённого события остаётся зарезервированным.
		require.ErrorIs(t, db.Exec("UPDATE transactions SET sequence = 1 WHERE id = 'send-1'").Error, gorm.ErrDuplicatedKey)
	}
}

func TestResumeLegacySequence(t *testing.T) {
	db := legacyDB(t)
	require.NoError(t, db.Exec("ALTER TABLE transactions ADD COLUMN sequence integer NOT NULL DEFAULT 0").Error)
	require.NoError(t, db.Exec("UPDATE transactions SET sequence = 3 WHERE id = 'z-receive'").Error)
	require.NoError(t, db.Exec("UPDATE transactions SET sequence = 9 WHERE id = 'other'").Error)
	for range 2 {
		require.NoError(t, Migrate(t.Context(), db))
		var seq []int64
		require.NoError(t, db.Unscoped().Model(&models.Transaction{}).
			Order("cartridge_id, timestamp, rowid").Pluck("sequence", &seq).Error)
		require.Equal(t, []int64{1, 2, 3, 4, 9}, seq)
	}
}

func TestInterruptedLegacySequence(t *testing.T) {
	db := legacyDB(t)
	require.NoError(t, db.Exec(`CREATE TRIGGER interrupt BEFORE UPDATE ON transactions
		WHEN OLD.id = 'a-send' BEGIN SELECT RAISE(ABORT, 'interrupted'); END`).Error)
	require.ErrorContains(t, Migrate(t.Context(), db), "interrupted")
	require.False(t, db.Migrator().HasColumn(&models.Transaction{}, "sequence"))
	require.NoError(t, db.Exec("DROP TRIGGER interrupt").Error)
	require.NoError(t, Migrate(t.Context(), db))
	var seq []int64
	require.NoError(t, db.Unscoped().Model(&models.Transaction{}).Order("cartridge_id, sequence").Pluck("sequence", &seq).Error)
	require.Equal(t, []int64{1, 2, 3, 4, 1}, seq)
}
