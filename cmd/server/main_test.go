package main

import (
	"testing"

	"github.com/mioxin/kartg/internal/models"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newAdminTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.User{}))
	return db
}

func TestValidateConfigProductionRequiresAdminPassword(t *testing.T) {
	t.Setenv("KARTG_ENV", "production")

	require.Error(t, validateConfig(&Config{
		JWTSecret: "test-secret-key-longer-than-32-characters",
	}))
	require.NoError(t, validateConfig(&Config{
		JWTSecret:     "test-secret-key-longer-than-32-characters",
		AdminPassword: "StrongAdminPassword-123",
	}))
}

func TestCreateDefaultAdminKeepsExistingPasswordAcrossRestarts(t *testing.T) {
	db := newAdminTestDB(t)
	initialPassword := "StrongAdminPassword-123"
	rotatedEnvironmentPassword := "DifferentAdminPassword-456"

	require.NoError(t, createDefaultAdmin(db, initialPassword))
	require.NoError(t, createDefaultAdmin(db, rotatedEnvironmentPassword))

	var admin models.User
	require.NoError(t, db.Where("username = ?", "admin").First(&admin).Error)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(admin.Password), []byte(initialPassword)))
	require.Error(t, bcrypt.CompareHashAndPassword([]byte(admin.Password), []byte(rotatedEnvironmentPassword)))
}

func TestCreateDefaultAdminCanInitializeEmptyLegacyPasswordOnce(t *testing.T) {
	db := newAdminTestDB(t)
	admin := models.User{Username: "admin", FullName: "Administrator", Role: "admin"}
	require.NoError(t, db.Create(&admin).Error)
	require.Error(t, createDefaultAdmin(db, ""))

	initialPassword := "StrongAdminPassword-123"
	require.NoError(t, createDefaultAdmin(db, initialPassword))
	require.NoError(t, createDefaultAdmin(db, "DifferentAdminPassword-456"))

	var stored models.User
	require.NoError(t, db.First(&stored, admin.ID).Error)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(stored.Password), []byte(initialPassword)))
	require.Equal(t, 1, stored.PasswordVersion)
}

func TestCreateDefaultAdminRequiresPasswordForNewAccount(t *testing.T) {
	db := newAdminTestDB(t)
	require.Error(t, createDefaultAdmin(db, ""))
	var count int64
	require.NoError(t, db.Model(&models.User{}).Where("username = ?", "admin").Count(&count).Error)
	require.Zero(t, count)
}

func TestCreateDefaultUserDoesNotRecreateSoftDeletedAccount(t *testing.T) {
	t.Setenv("KARTG_ENV", "development")
	db := newAdminTestDB(t)
	require.NoError(t, createDefaultUser(db))

	var user models.User
	require.NoError(t, db.Where("username = ?", "user").First(&user).Error)
	require.NoError(t, db.Delete(&user).Error)
	require.NoError(t, createDefaultUser(db))

	var count int64
	require.NoError(t, db.Unscoped().Model(&models.User{}).Where("username = ?", "user").Count(&count).Error)
	require.EqualValues(t, 1, count)
}
