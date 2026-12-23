package gorm

import (
	"context"
	"time"

	"github.com/mioxin/kartg/internal/models"
	"gorm.io/gorm"
)

func (r *Repository) FindByID(ctx context.Context, id string) (*models.Cartridge, error) {
	var cartridge models.Cartridge
	if err := r.db.WithContext(ctx).First(&cartridge, "id = ?", id).Error; err != nil {
		return nil, translateError(err)
	}
	return &cartridge, nil
}

func (r *Repository) Register(ctx context.Context, id, model string) (*models.Cartridge, error) {
	var cartridge models.Cartridge
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// При повторной регистрации ищем только по ID, сохраняя статус и счётчик.
		result := tx.Where("id = ?", id).Limit(1).Find(&cartridge)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			cartridge = models.Cartridge{ID: id, Model: model, Status: models.CartridgeStatusInUse}
			if err := requireOne(tx.Create(&cartridge)); err != nil {
				return err
			}
		}
		if model != "" {
			if cartridge.Model != model {
				if err := requireOne(tx.Model(&models.Cartridge{}).Where("id = ?", id).Update("model", model)); err != nil {
					return err
				}
				cartridge.Model = model
			}
			if err := findOrCreateModel(tx, model, &models.CartridgeModel{}, true); err != nil {
				return err
			}
		}
		return appendEvent(tx, &models.Transaction{
			CartridgeID: id,
			Type:        models.OperationTypeRegistration,
			Timestamp:   time.Now().UTC(),
			Comment:     "Регистрация картриджа",
		})
	})
	if err != nil {
		return nil, translateError(err)
	}
	return &cartridge, nil
}

func (r *Repository) List(ctx context.Context, search string, status models.CartridgeStatus, offset, limit int) ([]models.Cartridge, int64, error) {
	query := r.db.WithContext(ctx).Model(&models.Cartridge{})
	if search != "" {
		pattern := "%" + search + "%"
		query = query.Where("(id LIKE ? OR model LIKE ?)", pattern, pattern)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, translateError(err)
	}
	var cartridges []models.Cartridge
	if err := query.Order("id ASC").Offset(offset).Limit(limit).Find(&cartridges).Error; err != nil {
		return nil, 0, translateError(err)
	}
	return cartridges, total, nil
}
