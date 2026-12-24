package models

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

// CartridgeStatus представляет статус картриджа
type CartridgeStatus string

const (
	CartridgeStatusInUse     CartridgeStatus = "InUse"
	CartridgeStatusRefilling CartridgeStatus = "Refilling"
	CartridgeStatusRetired   CartridgeStatus = "Retired"
)

type CartridgeSortField string

const (
	CartridgeSortFieldID           CartridgeSortField = "id"
	CartridgeSortFieldModel        CartridgeSortField = "model"
	CartridgeSortFieldStatus       CartridgeSortField = "status"
	CartridgeSortFieldTotalRefills CartridgeSortField = "total_refills"
	CartridgeSortFieldCreatedAt    CartridgeSortField = "created_at"
)

// Cartridge представляет картридж для лазерного принтера
type Cartridge struct {
	ID           string          `gorm:"primaryKey;size:100" json:"id"`
	Model        string          `gorm:"size:200;not null" json:"model"`
	Status       CartridgeStatus `gorm:"type:varchar(20);not null;default:'InUse'" json:"status"`
	TotalRefills int             `gorm:"default:0" json:"total_refills"`
	CreatedAt    time.Time       `json:"created_at"`
	RetiredAt    *time.Time      `json:"retired_at,omitempty"`
}

// TableName указывает имя таблицы для модели
func (Cartridge) TableName() string {
	return "cartridges"
}

// OperationType представляет тип операции
type OperationType string

const (
	OperationTypeRegistration      OperationType = "Registration"
	OperationTypeSendToRefill      OperationType = "SendToRefill"
	OperationTypeReceiveFromRefill OperationType = "ReceiveFromRefill"
	OperationTypeRetirement        OperationType = "Retirement"
)

// Transaction представляет операцию с картриджем
type Transaction struct {
	ID          string         `gorm:"primaryKey;size:36" json:"id"` // UUID
	CartridgeID string         `gorm:"size:100;not null;index" json:"cartridge_id"`
	Sequence    int64          `gorm:"not null;default:0" json:"-"`
	Type        OperationType  `gorm:"type:varchar(50);not null" json:"type"`
	Timestamp   time.Time      `gorm:"not null" json:"timestamp"`
	Comment     string         `gorm:"size:500" json:"comment"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName указывает имя таблицы для модели
func (Transaction) TableName() string {
	return "transactions"
}

// IsValidTransition проверяет, является ли переход статуса допустимым
// и возвращает ошибку с описанием, если переход недопустим
func IsValidTransition(from CartridgeStatus, to CartridgeStatus) error {
	transitions := map[CartridgeStatus][]CartridgeStatus{
		CartridgeStatusInUse:     {CartridgeStatusRefilling, CartridgeStatusRetired},
		CartridgeStatusRefilling: {CartridgeStatusInUse, CartridgeStatusRetired},
		CartridgeStatusRetired:   {}, // Утилизированный картридж не может менять статус
	}

	allowed, exists := transitions[from]
	if !exists {
		return fmt.Errorf("cartridge_unknown_status")
	}

	for _, status := range allowed {
		if status == to {
			return nil
		}
	}

	return fmt.Errorf("cartridge_invalid_transition")
}

// CanSendToRefill проверяет, можно ли отправить картридж на заправку
func (c *Cartridge) CanSendToRefill() error {
	if c.Status == CartridgeStatusRetired {
		return fmt.Errorf("cartridge_cannot_send_retired")
	}
	if c.Status == CartridgeStatusRefilling {
		return fmt.Errorf("cartridge_already_refilling")
	}
	return nil
}

// CanReceiveFromRefill проверяет, можно ли принять картридж с заправки
func (c *Cartridge) CanReceiveFromRefill() error {
	if c.Status != CartridgeStatusRefilling {
		return fmt.Errorf("cartridge_not_in_refilling")
	}
	return nil
}

// CanRetire проверяет, можно ли утилизировать картридж
func (c *Cartridge) CanRetire() error {
	if c.Status == CartridgeStatusRetired {
		return fmt.Errorf("cartridge_already_retired")
	}
	return IsValidTransition(c.Status, CartridgeStatusRetired)
}

// CartridgeModel представляет модель картриджа в справочнике
type CartridgeModel struct {
	ID         uint           `gorm:"primaryKey" json:"id"`
	Name       string         `gorm:"size:200;uniqueIndex;not null" json:"name"`
	UsageCount int            `gorm:"default:0" json:"usage_count"` // Количество картриджей этой модели
	LastUsedAt time.Time      `json:"last_used_at"`
	CreatedAt  time.Time      `json:"created_at"`
	DeletedAt  gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName указывает имя таблицы для модели
func (CartridgeModel) TableName() string {
	return "cartridge_models"
}

// GlobalStats содержит агрегаты для общей статистики.
type GlobalStats struct {
	Total, InUse, Refilling, Retired, Refills int64
}
