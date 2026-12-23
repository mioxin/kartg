package service

import (
	"testing"
	"time"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestRegistrationRepeatsAndChangesModel(t *testing.T) {
	db := setupTestDB(t)
	svc := NewCartridgeServiceServer(repository.New(db), nil)
	ops := NewOperationServiceServer(repository.New(db), testCustomer, testSupplier, nil)
	ctx := t.Context()
	first, err := svc.RegisterCartridge(ctx, &proto.RegisterCartridgeRequest{Id: "A", Model: "Alpha"})
	require.NoError(t, err)
	require.NoError(t, db.Model(&models.Cartridge{}).Where("id = ?", "A").Update("total_refills", 7).Error)
	_, err = ops.SendToRefill(ctx, &proto.SendToRefillRequest{CartridgeId: "A"})
	require.NoError(t, err)
	for _, model := range []string{"Alpha", "Beta", ""} {
		got, err := svc.RegisterCartridge(ctx, &proto.RegisterCartridgeRequest{Id: "A", Model: model})
		require.NoError(t, err)
		require.Equal(t, proto.CartridgeStatus_CARTRIDGE_STATUS_REFILLING, got.Status)
		require.Equal(t, first.CreatedAt.AsTime(), got.CreatedAt.AsTime())
		require.EqualValues(t, 7, got.TotalRefills)
	}
	stored, err := svc.GetCartridge(ctx, &proto.GetCartridgeRequest{Id: "A"})
	require.NoError(t, err)
	require.Equal(t, "Beta", stored.Model)
	var catalog []models.CartridgeModel
	require.NoError(t, db.Order("name").Find(&catalog).Error)
	require.Len(t, catalog, 2)
	require.Equal(t, "Alpha", catalog[0].Name)
	require.Equal(t, 2, catalog[0].UsageCount)
	require.Equal(t, "Beta", catalog[1].Name)
	require.Equal(t, 1, catalog[1].UsageCount)
	history, err := ops.GetCartridgeHistory(ctx, &proto.GetCartridgeHistoryRequest{CartridgeId: "A"})
	require.NoError(t, err)
	require.Len(t, history.Transactions, 5)
	for i, event := range history.Transactions {
		want := proto.OperationType_OPERATION_TYPE_REGISTRATION
		if i == 3 {
			want = proto.OperationType_OPERATION_TYPE_SEND_TO_REFILL
		}
		require.Equal(t, want, event.Type)
	}
}

func TestRegistrationHistoryFailureRollsBackCatalog(t *testing.T) {
	db := setupTestDB(t)
	svc := NewCartridgeServiceServer(repository.New(db), nil)
	require.NoError(t, db.Exec("CREATE TRIGGER reject_event BEFORE INSERT ON transactions BEGIN SELECT RAISE(ABORT, 'history failed'); END").Error)
	_, err := svc.RegisterCartridge(t.Context(), &proto.RegisterCartridgeRequest{Id: "A", Model: "Alpha"})
	require.Equal(t, codes.Internal, status.Code(err))
	require.Equal(t, "error.registration_failed", status.Convert(err).Message())
	for _, model := range []any{&models.Cartridge{}, &models.CartridgeModel{}, &models.Transaction{}} {
		var count int64
		require.NoError(t, db.Unscoped().Model(model).Count(&count).Error)
		require.Zero(t, count)
	}
}

func TestCartridgeSearchAndPagination(t *testing.T) {
	db := setupTestDB(t)
	svc := NewCartridgeServiceServer(repository.New(db), nil)
	at := time.Unix(100, 0).UTC()
	require.NoError(t, db.Create(&[]models.Cartridge{
		{ID: "A2", Model: "Принтер", CreatedAt: at},
		{ID: "A1", Model: "HP 12", CreatedAt: at},
		{ID: "A3", Model: "HP12", CreatedAt: at, Status: models.CartridgeStatusRetired},
	}).Error)
	for _, tt := range []struct {
		name, search string
		want         int32
	}{
		{"Latin", "hp", 2}, {"Cyrillic", "Принтер", 1}, {"Cyrillic lowercase", "принтер", 0},
		{"space", " ", 1}, {"percent", "H%2", 2}, {"underscore", "HP_2", 1}, {"ID", "a1", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := svc.ListCartridges(t.Context(), &proto.ListCartridgesRequest{Search: tt.search})
			require.NoError(t, err)
			require.Equal(t, tt.want, got.TotalCount)
			require.Len(t, got.Cartridges, int(tt.want))
		})
	}
	for page := int32(1); page <= 3; page++ {
		got, err := svc.ListCartridges(t.Context(), &proto.ListCartridgesRequest{Page: page, PageSize: 1, Search: "A", Status: proto.CartridgeStatus_CARTRIDGE_STATUS_IN_USE})
		require.NoError(t, err)
		require.EqualValues(t, 2, got.TotalCount)
		if page == 3 {
			require.Empty(t, got.Cartridges)
			continue
		}
		require.Len(t, got.Cartridges, 1)
		require.Equal(t, []string{"A1", "A2"}[page-1], got.Cartridges[0].Id)
	}
}

func TestRefillPeriodIncludesBothNanosecondBoundaries(t *testing.T) {
	db := setupTestDB(t)
	svc := NewAnalyticsServiceServer(repository.New(db), nil)
	start := time.Date(2025, 1, 2, 0, 0, 0, 123456789, time.FixedZone("UTC+5", 5*3600))
	end := start.Add(time.Second)
	for id, at := range map[string]time.Time{"before": start.Add(-time.Nanosecond), "start": start, "end": end, "after": end.Add(time.Nanosecond)} {
		require.NoError(t, db.Create(&models.Transaction{ID: id, Sequence: 1, CartridgeID: id, Type: models.OperationTypeReceiveFromRefill, Timestamp: at.UTC()}).Error)
	}
	got, err := svc.GetRefillsStats(t.Context(), &proto.RefillsStatsRequest{PeriodStart: timestamppb.New(start), PeriodEnd: timestamppb.New(end)})
	require.NoError(t, err)
	require.EqualValues(t, 2, got.TotalRefills)
	require.EqualValues(t, 2, got.UniqueCartridges)
}

func TestRegistrationRequiresAllWrites(t *testing.T) {
	for _, table := range []string{"cartridges", "cartridge_models", "transactions"} {
		t.Run(table, func(t *testing.T) {
			db := setupTestDB(t)
			require.NoError(t, db.Exec("CREATE TRIGGER skip_write BEFORE INSERT ON "+table+" BEGIN SELECT RAISE(IGNORE); END").Error)
			svc := NewCartridgeServiceServer(repository.New(db), nil)
			_, err := svc.RegisterCartridge(t.Context(), &proto.RegisterCartridgeRequest{Id: "A", Model: "M"})
			require.Equal(t, codes.Internal, status.Code(err))
			for _, model := range []any{&models.Cartridge{}, &models.CartridgeModel{}, &models.Transaction{}} {
				var count int64
				require.NoError(t, db.Model(model).Count(&count).Error)
				require.Zero(t, count)
			}
		})
	}
}
