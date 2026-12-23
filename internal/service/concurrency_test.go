package service

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/database"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

func TestConcurrentOperations(t *testing.T) {
	for _, tc := range []struct {
		name     string
		from, to models.CartridgeStatus
		count    int
	}{
		{"receive", models.CartridgeStatusRefilling, models.CartridgeStatusInUse, 8},
		{"send", models.CartridgeStatusInUse, models.CartridgeStatusRefilling, 7},
		{"retire", models.CartridgeStatusRefilling, models.CartridgeStatusRetired, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := database.Config{DBPath: filepath.Join(t.TempDir(), "race.db")}
			open := func() *gorm.DB {
				db, err := database.Open(cfg)
				require.NoError(t, err)
				pool, err := db.DB()
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, pool.Close()) })
				return db
			}
			db := open()
			require.NoError(t, database.Migrate(t.Context(), db))
			require.NoError(t, db.Create(&models.Cartridge{ID: "a", Status: tc.from, TotalRefills: 7}).Error)
			// Обе операции должны прочитать один и тот же исходный статус.
			ready := make(chan struct{}, 2)
			release := make(chan struct{})
			results := make(chan codes.Code, 2)
			for _, conn := range []*gorm.DB{db, open()} {
				var once sync.Once
				require.NoError(t, conn.Callback().Query().After("gorm:query").Register("test:barrier", func(tx *gorm.DB) {
					if tx.Statement.Table == "cartridges" {
						once.Do(func() { ready <- struct{}{}; <-release })
					}
				}))
				svc := NewOperationServiceServer(repository.New(conn), "", "", metrics.NewMetrics())
				go func() {
					var err error
					switch tc.name {
					case "send":
						_, err = svc.SendToRefill(t.Context(), &proto.SendToRefillRequest{CartridgeId: "a"})
					case "receive":
						_, err = svc.ReceiveFromRefill(t.Context(), &proto.ReceiveFromRefillRequest{CartridgeId: "a"})
					case "retire":
						_, err = svc.RetireCartridge(t.Context(), &proto.RetireCartridgeRequest{CartridgeId: "a"})
					}
					results <- status.Code(err)
				}()
			}
			for range 2 {
				select {
				case <-ready:
				case <-time.After(5 * time.Second):
					close(release)
					t.Fatal("read barrier timeout")
				}
			}
			close(release)
			require.ElementsMatch(t, []codes.Code{codes.OK, codes.FailedPrecondition}, []codes.Code{<-results, <-results})
			var c models.Cartridge
			require.NoError(t, db.First(&c).Error)
			require.Equal(t, tc.to, c.Status)
			require.Equal(t, tc.count, c.TotalRefills)
			require.Equal(t, tc.name == "retire", c.RetiredAt != nil)
			var events []models.Transaction
			require.NoError(t, db.Find(&events).Error)
			require.Len(t, events, 1)
		})
	}
}
