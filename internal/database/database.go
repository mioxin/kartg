package database

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Config содержит настройки подключения к БД.
type Config struct {
	Driver   string
	DBPath   string
	LogLevel string
	Metrics  *metrics.Metrics
}

// Open проверяет драйвер до открытия файла и настраивает пул подключений.
func Open(cfg Config) (*gorm.DB, error) {
	if cfg.Driver != "" && cfg.Driver != "sqlite" {
		return nil, fmt.Errorf("unsupported database driver (expected sqlite)")
	}
	var logLevel logger.LogLevel
	switch cfg.LogLevel {
	case "debug":
		logLevel = logger.Info
	case "info":
		logLevel = logger.Warn
	default:
		logLevel = logger.Error
	}

	// BEGIN IMMEDIATE получает блокировку записи до чтения внутри транзакции.
	// Иначе переход от чтения к записи может завершиться SQLITE_BUSY_SNAPSHOT.
	dsn := cfg.DBPath + "?_journal_mode=WAL&_busy_timeout=5000&_txlock=immediate"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.New(log.New(os.Stdout, "", log.LstdFlags), logger.Config{
			LogLevel:             logLevel,
			SlowThreshold:        200 * time.Millisecond,
			ParameterizedQueries: true,
		}),
		TranslateError: true,
	})
	if err != nil {
		if db != nil {
			_ = Close(db)
		}
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	pool, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get connection pool: %w", err)
	}
	pool.SetMaxIdleConns(10)
	pool.SetMaxOpenConns(100)
	if cfg.DBPath == ":memory:" {
		// Каждое соединение с :memory: получило бы собственную пустую БД.
		pool.SetMaxOpenConns(1)
	}
	if cfg.Metrics != nil {
		if err := cfg.Metrics.RegisterDatabase(pool, repository.New(db)); err != nil {
			_ = pool.Close()
			return nil, fmt.Errorf("register database metrics: %w", err)
		}
	}
	return db, nil
}

// Migrate обновляет все таблицы приложения в одной транзакции.
func Migrate(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&models.Cartridge{}, &models.Transaction{}, &models.User{}, &models.CartridgeModel{}); err != nil {
			return err
		}
		return migrateSQLiteHistory(tx)
	})
}

// Readiness возвращает проверку соединения для HTTP-шлюза.
func Readiness(ctx context.Context, db *gorm.DB) func() error {
	return func() error {
		pool, err := db.DB()
		if err != nil {
			return err
		}
		return pool.PingContext(ctx)
	}
}

// Close закрывает пул подключений.
func Close(db *gorm.DB) error {
	pool, err := db.DB()
	if err != nil {
		return err
	}
	return pool.Close()
}
