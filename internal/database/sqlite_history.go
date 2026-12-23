package database

import "gorm.io/gorm"

// migrateSQLiteHistory восстанавливает исходный порядок один раз, пока доступен
// SQLite rowid. В нумерации участвуют и мягко удалённые строки, и уже заполненные
// позиции. Обновляются только пропуски, чтобы сохранить назначенные номера.
func migrateSQLiteHistory(tx *gorm.DB) error {
	var pending bool
	if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM transactions WHERE sequence = 0)").Scan(&pending).Error; err != nil {
		return err
	}
	if pending {
		if err := tx.Exec(`WITH ranked AS (
			SELECT rowid AS rid, ROW_NUMBER() OVER (
				PARTITION BY cartridge_id ORDER BY timestamp, rowid
			) AS position FROM transactions
		)
		UPDATE transactions SET sequence = ranked.position
		FROM ranked WHERE transactions.rowid = ranked.rid AND transactions.sequence = 0`).Error; err != nil {
			return err
		}
	}
	// Индекс нельзя создать через AutoMigrate до заполнения старых строк.
	return tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_transactions_cartridge_sequence
		ON transactions (cartridge_id, sequence)`).Error
}
