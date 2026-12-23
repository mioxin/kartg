package gorm

import (
	"context"
	"time"

	"github.com/mioxin/kartg/internal/models"
	"gorm.io/gorm"
)

// Статистика и экспорт используют одинаковые включительные границы периода.
func (r *Repository) refillsInPeriod(ctx context.Context, start, end time.Time) *gorm.DB {
	return r.db.WithContext(ctx).Model(&models.Transaction{}).
		Where("type = ? AND timestamp BETWEEN ? AND ?", models.OperationTypeReceiveFromRefill, start.UTC(), end.UTC())
}

func (r *Repository) RefillCounts(ctx context.Context, start, end time.Time) (int64, int64, error) {
	var counts struct{ Total, Cartridges int64 }
	err := r.refillsInPeriod(ctx, start, end).
		Select("COUNT(*) AS total, COUNT(DISTINCT cartridge_id) AS cartridges").
		Scan(&counts).Error
	return counts.Total, counts.Cartridges, translateError(err)
}

func (r *Repository) GlobalStats(ctx context.Context) (models.GlobalStats, error) {
	var stats models.GlobalStats
	err := r.db.WithContext(ctx).Model(&models.Cartridge{}).
		Select(`COUNT(*) AS total,
			COUNT(CASE WHEN status = ? THEN 1 END) AS in_use,
			COUNT(CASE WHEN status = ? THEN 1 END) AS refilling,
			COUNT(CASE WHEN status = ? THEN 1 END) AS retired,
			COALESCE(SUM(total_refills), 0) AS refills`,
			models.CartridgeStatusInUse, models.CartridgeStatusRefilling, models.CartridgeStatusRetired).
		Scan(&stats).Error
	return stats, translateError(err)
}

func (r *Repository) Refills(ctx context.Context, start, end time.Time) ([]models.Transaction, error) {
	var events []models.Transaction
	err := r.refillsInPeriod(ctx, start, end).
		Order("timestamp ASC, cartridge_id ASC, sequence ASC").
		Find(&events).Error
	return events, translateError(err)
}

// Stock возвращает полный снимок остатков для сбора метрик.
func (r *Repository) Stock(ctx context.Context) (map[models.CartridgeStatus]float64, error) {
	var rows []struct {
		Status models.CartridgeStatus
		Count  int64
	}
	err := r.db.WithContext(ctx).Model(&models.Cartridge{}).Select("status, COUNT(*) AS count").Group("status").Scan(&rows).Error
	if err != nil {
		return nil, translateError(err)
	}
	counts := make(map[models.CartridgeStatus]float64, len(rows))
	for _, row := range rows {
		counts[row.Status] = float64(row.Count)
	}
	return counts, nil
}
