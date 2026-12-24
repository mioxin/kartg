package gorm

import (
	"context"
	"time"

	"github.com/mioxin/kartg/internal/models"
	"gorm.io/gorm"
)

func (r *Repository) ApplyOperation(ctx context.Context, expected, next models.CartridgeStatus, expectedRefills int, event models.Transaction) (time.Duration, error) {
	updates := map[string]any{"status": next}
	switch event.Type {
	case models.OperationTypeReceiveFromRefill:
		updates["total_refills"] = gorm.Expr("COALESCE(total_refills, 0) + 1")
	case models.OperationTypeRetirement:
		updates["retired_at"] = event.Timestamp
	}

	var duration time.Duration
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.Cartridge{}).
			Where("id = ? AND status = ? AND COALESCE(total_refills, 0) = ?", event.CartridgeID, expected, expectedRefills).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return models.ErrConflict
		}
		if err := appendEvent(tx, &event); err != nil {
			return err
		}
		if event.Type == models.OperationTypeReceiveFromRefill {
			duration = refillDuration(tx, event)
		}
		return nil
	})
	if err != nil {
		return 0, translateError(err)
	}
	return duration, nil
}

// Длительность нужна только для метрик. Если последним был приём или
// прочитать историю не удалось, новую длительность не учитываем.
func refillDuration(tx *gorm.DB, event models.Transaction) time.Duration {
	var previous models.Transaction
	err := tx.Where("cartridge_id = ? AND id <> ? AND type IN ?", event.CartridgeID, event.ID,
		[]models.OperationType{models.OperationTypeSendToRefill, models.OperationTypeReceiveFromRefill}).
		Order("timestamp DESC, sequence DESC").Take(&previous).Error
	if err != nil || previous.Type != models.OperationTypeSendToRefill {
		return 0
	}
	return event.Timestamp.Sub(previous.Timestamp)
}

func (r *Repository) History(ctx context.Context, id string, newestFirst bool) ([]models.Transaction, error) {
	order := "timestamp ASC, sequence ASC"
	if newestFirst {
		order = "timestamp DESC, sequence DESC"
	}
	var events []models.Transaction
	err := r.db.WithContext(ctx).Where("cartridge_id = ?", id).Order(order).Find(&events).Error
	return events, translateError(err)
}

func (r *Repository) CartridgesByID(ctx context.Context, ids []string) ([]models.Cartridge, error) {
	var cartridges []models.Cartridge
	err := r.db.WithContext(ctx).Where("id IN ?", ids).Find(&cartridges).Error
	return cartridges, translateError(err)
}

func (r *Repository) RefillingCartridges(ctx context.Context) ([]models.Cartridge, error) {
	var cartridges []models.Cartridge
	err := r.db.WithContext(ctx).Where("status = ?", models.CartridgeStatusRefilling).Find(&cartridges).Error
	return cartridges, translateError(err)
}

func (r *Repository) LatestSend(ctx context.Context, ids []string) (time.Time, error) {
	var event models.Transaction
	err := r.db.WithContext(ctx).Where("cartridge_id IN ? AND type = ?", ids, models.OperationTypeSendToRefill).
		Order("timestamp DESC, cartridge_id ASC, sequence DESC").Take(&event).Error
	return event.Timestamp, translateError(err)
}
