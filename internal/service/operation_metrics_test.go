package service

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

func operationSamples(t *testing.T, m *metrics.Metrics) string {
	t.Helper()
	w := httptest.NewRecorder()
	m.HTTPHandler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	require.Equal(t, 200, w.Code)
	var samples []string
	for line := range strings.Lines(w.Body.String()) {
		if strings.HasPrefix(line, "kartg_cartridge_") {
			samples = append(samples, line)
		}
	}
	return strings.Join(samples, "")
}

func TestReceiveMetricsCommit(t *testing.T) {
	for _, mode := range []string{"rollback", "reread", "missing", "read-error", "already-received", "registered"} {
		t.Run(mode, func(t *testing.T) {
			db := setupTestDB(t)
			m := metrics.NewMetrics()
			svc := NewOperationServiceServer(repository.New(db), "", "", m)
			require.NoError(t, db.Create(&models.Cartridge{ID: "a", Status: models.CartridgeStatusRefilling, TotalRefills: 7}).Error)
			if mode != "missing" {
				require.NoError(t, db.Create(&models.Transaction{ID: "send", Sequence: 1, CartridgeID: "a", Type: models.OperationTypeSendToRefill, Timestamp: time.Now().Add(-time.Hour)}).Error)
			}
			if mode == "already-received" {
				require.NoError(t, db.Create(&models.Transaction{ID: "old", Sequence: 2, CartridgeID: "a", Type: models.OperationTypeReceiveFromRefill, Timestamp: time.Now().Add(-time.Minute)}).Error)
			}
			if mode == "registered" {
				require.NoError(t, db.Create(&models.Transaction{ID: "registration", Sequence: 2, CartridgeID: "a", Type: models.OperationTypeRegistration, Timestamp: time.Now().Add(-time.Minute)}).Error)
			}
			var reads int
			injected := false
			require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:read", func(tx *gorm.DB) {
				if tx.Statement.Table == "cartridges" {
					reads++
				}
				if (mode == "reread" && reads == 2) || (mode == "read-error" && tx.Statement.Table == "transactions") {
					injected = true
					_ = tx.AddError(errors.New("read failed"))
				}
			}))
			if mode == "rollback" {
				require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:rollback", func(tx *gorm.DB) { _ = tx.AddError(errors.New("rollback")) }))
			}
			_, err := svc.ReceiveFromRefill(t.Context(), &proto.ReceiveFromRefillRequest{CartridgeId: "a"})
			samples := operationSamples(t, m)
			var c models.Cartridge
			require.NoError(t, db.First(&c).Error)
			if mode == "rollback" {
				require.Error(t, err)
				require.Equal(t, 7, c.TotalRefills)
				require.Equal(t, models.CartridgeStatusRefilling, c.Status)
				var events []models.Transaction
				require.NoError(t, db.Find(&events).Error)
				require.Len(t, events, 1)
				require.Equal(t, "send", events[0].ID)
				require.Empty(t, samples)
			} else {
				if mode == "reread" {
					require.Error(t, err)
				} else {
					require.NoError(t, err)
				}
				if mode == "reread" || mode == "read-error" {
					require.True(t, injected)
				}
				require.Equal(t, 8, c.TotalRefills)
				require.Contains(t, samples, "kartg_cartridge_refills_total 1\n")
				require.Contains(t, samples, "kartg_cartridge_operations_total{operation_type=\"receive_from_refill\",status=\"success\"} 1\n")
				require.NotContains(t, samples, "status=\"failed\"")
				require.Contains(t, samples, "kartg_cartridge_state_transitions_total{from_status=\"refilling\",to_status=\"in_use\"} 1\n")
			}
			if mode == "reread" || mode == "registered" {
				require.Contains(t, samples, "refill_duration_seconds_count 1\n")
			} else {
				require.NotContains(t, samples, "refill_duration_seconds_count 1\n")
			}
		})
	}
}

func TestRefillCycleMetrics(t *testing.T) {
	db := setupTestDB(t)
	m := metrics.NewMetrics()
	svc := NewOperationServiceServer(repository.New(db), "", "", m)
	require.NoError(t, db.Create(&models.Cartridge{ID: "a"}).Error)
	times := []int64{100, 120, 130, 200}
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:clock", func(tx *gorm.DB) {
		if event, ok := tx.Statement.Dest.(*models.Transaction); ok && len(times) > 0 {
			event.Timestamp = time.Unix(times[0], 0).UTC()
			times = times[1:]
		}
	}))
	for range 2 {
		_, err := svc.SendToRefill(t.Context(), &proto.SendToRefillRequest{CartridgeId: "a"})
		require.NoError(t, err)
		_, err = svc.ReceiveFromRefill(t.Context(), &proto.ReceiveFromRefillRequest{CartridgeId: "a"})
		require.NoError(t, err)
	}
	_, err := svc.RetireCartridge(t.Context(), &proto.RetireCartridgeRequest{CartridgeId: "a"})
	require.NoError(t, err)
	samples := operationSamples(t, m)
	require.Contains(t, samples, "refill_duration_seconds_sum 90\n")
	require.Contains(t, samples, "refill_duration_seconds_count 2\n")
	require.Contains(t, samples, "operation_type=\"send_to_refill\",status=\"success\"} 2\n")
	require.Contains(t, samples, "operation_type=\"retirement\",status=\"success\"} 1\n")
	require.Contains(t, samples, "from_status=\"in_use\",to_status=\"retired\"} 1\n")
	require.Contains(t, samples, "from_status=\"in_use\",to_status=\"refilling\"} 2\n")
}

func TestOperationRollbackMetrics(t *testing.T) {
	db := setupTestDB(t)
	m := metrics.NewMetrics()
	svc := NewOperationServiceServer(repository.New(db), "", "", m)
	require.NoError(t, db.Create(&models.Cartridge{ID: "a"}).Error)
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:rollback", func(tx *gorm.DB) { _ = tx.AddError(errors.New("rollback")) }))
	_, err := svc.SendToRefill(t.Context(), &proto.SendToRefillRequest{CartridgeId: "a"})
	require.Error(t, err)
	_, err = svc.RetireCartridge(t.Context(), &proto.RetireCartridgeRequest{CartridgeId: "a"})
	require.Error(t, err)
	_, err = NewCartridgeServiceServer(repository.New(db), m).RegisterCartridge(t.Context(), &proto.RegisterCartridgeRequest{Id: "b"})
	require.Error(t, err)
	require.Empty(t, operationSamples(t, m))
}

func TestSendRequiresInUse(t *testing.T) {
	db := setupTestDB(t)
	require.NoError(t, db.Create(&models.Cartridge{ID: "a", Status: "Unknown"}).Error)
	m := metrics.NewMetrics()
	svc := NewOperationServiceServer(repository.New(db), "", "", m)
	_, err := svc.SendToRefill(t.Context(), &proto.SendToRefillRequest{CartridgeId: "a"})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	require.Equal(t, "error.state_changed", status.Convert(err).Message())
	require.NotContains(t, operationSamples(t, m), "success")
}

func TestReceiveRequiresCommittedEvent(t *testing.T) {
	for _, mode := range []string{"ignore", "commit"} {
		t.Run(mode, func(t *testing.T) {
			db := setupTestDB(t)
			require.NoError(t, db.Create(&models.Cartridge{ID: "a", Status: models.CartridgeStatusRefilling, TotalRefills: 7}).Error)
			if mode == "ignore" {
				require.NoError(t, db.Exec("CREATE TRIGGER skip_event BEFORE INSERT ON transactions BEGIN SELECT RAISE(IGNORE); END").Error)
			} else {
				// Отложенное ограничение нарушается только при COMMIT.
				require.NoError(t, db.Exec("PRAGMA foreign_keys = ON").Error)
				require.NoError(t, db.Exec("CREATE TABLE check_commit (id TEXT REFERENCES cartridges(id) DEFERRABLE INITIALLY DEFERRED)").Error)
				require.NoError(t, db.Exec("CREATE TRIGGER fail_commit AFTER INSERT ON transactions BEGIN INSERT INTO check_commit VALUES ('missing'); END").Error)
			}
			m := metrics.NewMetrics()
			svc := NewOperationServiceServer(repository.New(db), "", "", m)
			_, err := svc.ReceiveFromRefill(t.Context(), &proto.ReceiveFromRefillRequest{CartridgeId: "a"})
			require.Equal(t, codes.Internal, status.Code(err))
			require.Empty(t, operationSamples(t, m))
			var cartridge models.Cartridge
			require.NoError(t, db.First(&cartridge).Error)
			require.Equal(t, models.CartridgeStatusRefilling, cartridge.Status)
			require.Equal(t, 7, cartridge.TotalRefills)
			var events []models.Transaction
			require.NoError(t, db.Find(&events).Error)
			require.Empty(t, events)
		})
	}
}
