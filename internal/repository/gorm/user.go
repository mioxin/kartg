package gorm

import (
	"context"

	"github.com/mioxin/kartg/internal/models"
	"gorm.io/gorm"
)

// UserState reads only the fields needed to authorize a request.
func (r *Repository) UserState(ctx context.Context, id uint) (models.User, error) {
	var user models.User
	err := r.db.WithContext(ctx).Select("id", "role", "disabled", "password_change_required", "password_version").First(&user, id).Error
	return user, translateError(err)
}

func (r *Repository) UserByID(ctx context.Context, id uint) (models.User, error) {
	var user models.User
	err := r.db.WithContext(ctx).First(&user, id).Error
	return user, translateError(err)
}

func (r *Repository) UserByName(ctx context.Context, name string) (models.User, error) {
	var user models.User
	err := r.db.WithContext(ctx).Where("username = ?", name).First(&user).Error
	return user, translateError(err)
}

// LookupIncludingDeleted reserves deleted account names during bootstrap.
func (r *Repository) LookupIncludingDeleted(ctx context.Context, name string) (*models.User, error) {
	var user models.User
	if err := r.db.WithContext(ctx).Unscoped().Where("username = ?", name).First(&user).Error; err != nil {
		return nil, translateError(err)
	}
	return &user, nil
}

func (r *Repository) CreateUser(ctx context.Context, user *models.User) error {
	return translateError(requireOne(r.db.WithContext(ctx).Create(user)))
}

func (r *Repository) ListUsers(ctx context.Context) ([]models.User, error) {
	var users []models.User
	err := r.db.WithContext(ctx).Order("id ASC").Find(&users).Error
	return users, translateError(err)
}

func (r *Repository) InitializePassword(ctx context.Context, id uint, hash string) error {
	result := r.db.WithContext(ctx).Model(&models.User{}).Where("id = ? AND password = ?", id, "").
		Updates(map[string]any{"password": hash, "password_version": gorm.Expr("password_version + 1")})
	if result.Error != nil || result.RowsAffected == 1 {
		return translateError(result.Error)
	}
	// Another instance may have already initialized the same account.
	user, err := r.UserByID(ctx, id)
	if err != nil {
		return err
	}
	if user.Password == "" {
		return models.ErrConflict
	}
	return nil
}

func (r *Repository) RevokeSessions(ctx context.Context, id uint) error {
	result := r.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", id).
		UpdateColumn("password_version", gorm.Expr("password_version + 1"))
	if result.Error != nil {
		return translateError(result.Error)
	}
	if result.RowsAffected == 0 {
		return models.ErrNotFound
	}
	return nil
}

func (r *Repository) ChangePassword(ctx context.Context, user models.User, hash string) error {
	result := r.db.WithContext(ctx).Model(&models.User{}).
		Where("id = ? AND password = ? AND password_version = ? AND disabled = ?", user.ID, user.Password, user.PasswordVersion, false).
		Updates(map[string]any{
			"password":                 hash,
			"password_change_required": false,
			"password_version":         gorm.Expr("password_version + 1"),
		})
	return userWriteError(result)
}

func (r *Repository) SetUserDisabled(ctx context.Context, user models.User, disabled bool) error {
	result := r.db.WithContext(ctx).Model(&models.User{}).
		Where("id = ? AND role = ? AND disabled = ? AND password_version = ?", user.ID, user.Role, user.Disabled, user.PasswordVersion).
		Updates(map[string]any{"disabled": disabled, "password_version": gorm.Expr("password_version + 1")})
	return userWriteError(result)
}

func (r *Repository) DeleteUser(ctx context.Context, user models.User) error {
	result := r.db.WithContext(ctx).Where("id = ? AND role = ? AND password_version = ?", user.ID, user.Role, user.PasswordVersion).Delete(&models.User{})
	return userWriteError(result)
}

func userWriteError(result *gorm.DB) error {
	if result.Error != nil {
		return translateError(result.Error)
	}
	if result.RowsAffected != 1 {
		return models.ErrConflict
	}
	return nil
}
