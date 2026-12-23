// Package gorm implements the application repositories over a shared connection pool.
package gorm

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/mioxin/kartg/internal/models"
	"gorm.io/gorm"
)

type Repository struct{ db *gorm.DB }

func New(db *gorm.DB) *Repository { return &Repository{db: db} }

func translateError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, gorm.ErrRecordNotFound):
		return models.ErrNotFound
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return models.ErrDuplicate
	case errors.Is(err, models.ErrConflict):
		return models.ErrConflict
	default:
		return models.ErrStorage
	}
}

// SQLite-триггер может пропустить запись без ошибки (RAISE(IGNORE)).
func requireOne(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return models.ErrStorage
	}
	return nil
}

func appendEvent(tx *gorm.DB, event *models.Transaction) error {
	// Все вызывающие уже находятся в транзакции записи. Удалённые
	// события сохраняют номера и не должны участвовать в их повторной выдаче.
	var last int64
	if err := tx.Unscoped().Model(&models.Transaction{}).Where("cartridge_id = ?", event.CartridgeID).
		Select("COALESCE(MAX(sequence), 0)").Scan(&last).Error; err != nil {
		return err
	}
	event.Sequence = last + 1
	event.ID = uuid.NewString()
	return requireOne(tx.Create(event))
}
