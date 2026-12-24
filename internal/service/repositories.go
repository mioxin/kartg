package service

import (
	"context"
	"time"

	"github.com/mioxin/kartg/internal/models"
)

type CartridgeRepository interface {
	FindByID(context.Context, string) (*models.Cartridge, error)
	Register(context.Context, string, string) (*models.Cartridge, error)
	List(context.Context, string, models.CartridgeStatus, int, int, models.CartridgeSortField, bool) ([]models.Cartridge, int64, error)
}

type ModelRepository interface {
	ListModels(context.Context, string, int, int) ([]models.CartridgeModel, int64, error)
	UpsertModel(context.Context, string) (*models.CartridgeModel, error)
}

type AnalyticsRepository interface {
	RefillCounts(context.Context, time.Time, time.Time) (int64, int64, error)
	GlobalStats(context.Context) (models.GlobalStats, error)
	Refills(context.Context, time.Time, time.Time) ([]models.Transaction, error)
	CartridgesByID(context.Context, []string) ([]models.Cartridge, error)
}

type OperationRepository interface {
	FindByID(context.Context, string) (*models.Cartridge, error)
	ApplyOperation(ctx context.Context, expected, next models.CartridgeStatus, expectedRefills int, event models.Transaction) (time.Duration, error)
	History(ctx context.Context, id string, newestFirst bool) ([]models.Transaction, error)
	CartridgesByID(context.Context, []string) ([]models.Cartridge, error)
	RefillingCartridges(context.Context) ([]models.Cartridge, error)
	LatestSend(context.Context, []string) (time.Time, error)
}
