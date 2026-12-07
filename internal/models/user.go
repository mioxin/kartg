package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	RoleAdmin   = "admin"
	RoleUser    = "user"
	RoleAnalyst = "analyst"
)

// User представляет пользователя системы
type User struct {
	ID                     uint           `gorm:"primaryKey" json:"id"`
	Username               string         `gorm:"size:50;uniqueIndex;not null" json:"username"`
	Password               string         `gorm:"size:255;not null" json:"-"` // Хэш пароля
	FullName               string         `gorm:"size:100" json:"full_name"`
	Role                   string         `gorm:"size:20;default:'user'" json:"role"`
	Disabled               bool           `gorm:"not null;default:false" json:"disabled"`
	PasswordChangeRequired bool           `gorm:"not null;default:false" json:"password_change_required"`
	PasswordVersion        int            `gorm:"not null;default:0" json:"-"`
	CreatedAt              time.Time      `json:"created_at"`
	DeletedAt              gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName указывает имя таблицы для модели
func (User) TableName() string {
	return "users"
}
