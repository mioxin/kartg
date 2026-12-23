package gorm

import (
	"context"
	"time"

	"github.com/mioxin/kartg/internal/models"
	"gorm.io/gorm"
)

func (r *Repository) ListModels(ctx context.Context, search string, offset, limit int) ([]models.CartridgeModel, int64, error) {
	query := r.db.WithContext(ctx).Model(&models.CartridgeModel{})
	if search != "" {
		query = query.Where("name LIKE ?", "%"+search+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, translateError(err)
	}
	var items []models.CartridgeModel
	if err := query.Order("usage_count DESC, name ASC").Offset(offset).Limit(limit).Find(&items).Error; err != nil {
		return nil, 0, translateError(err)
	}
	return items, total, nil
}

func (r *Repository) UpsertModel(ctx context.Context, name string) (*models.CartridgeModel, error) {
	var model models.CartridgeModel
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return findOrCreateModel(tx, name, &model, false)
	})
	if err != nil {
		return nil, translateError(err)
	}
	return &model, nil
}

func findOrCreateModel(tx *gorm.DB, name string, model *models.CartridgeModel, recordUsage bool) error {
	result := tx.Where("name = ?", name).Limit(1).Find(model)
	if result.Error != nil {
		return result.Error
	}
	now := time.Now()
	if result.RowsAffected == 0 {
		model.Name = name
		model.LastUsedAt = now
		if recordUsage {
			model.UsageCount = 1
		}
		return requireOne(tx.Create(model))
	}
	if !recordUsage {
		return nil
	}
	return requireOne(tx.Model(model).Updates(map[string]any{
		"usage_count":  gorm.Expr("usage_count + 1"),
		"last_used_at": now,
	}))
}
