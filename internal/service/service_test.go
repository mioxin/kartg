package service

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/database"
	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"
)

var (
	testCustomer = `Test Customer`
	testSupplier = `Test Supplier`
)

// setupTestDB создает изолированную тестовую базу данных и закрывает ее в cleanup.
func setupTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := database.Open(database.Config{
		DBPath:   ":memory:",
		LogLevel: "error",
	})
	if err != nil {
		t.Fatalf("Не удалось создать тестовую БД: %v", err)
	}

	t.Cleanup(func() {
		if err := database.Close(db); err != nil {
			t.Errorf("Ошибка закрытия тестовой БД: %v", err)
		}
	})

	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatalf("Ошибка миграции: %v", err)
	}

	return db
}

// TestCartridgeService_RegisterCartridge тестирует регистрацию картриджа
func TestCartridgeService_RegisterCartridge(t *testing.T) {
	testDB := setupTestDB(t)

	repo := repository.New(testDB)
	svc := NewCartridgeServiceServer(repo, nil)
	ctx := context.Background()

	tests := []struct {
		name        string
		id          string
		model       string
		wantErr     bool
		errContains string
	}{
		{
			name:    "Успешная регистрация",
			id:      "CART-001",
			model:   "HP 12A",
			wantErr: false,
		},
		{
			name:    "Регистрация с пустой моделью",
			id:      "CART-002",
			model:   "",
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &proto.RegisterCartridgeRequest{
				Id:    tt.id,
				Model: tt.model,
			}

			resp, err := svc.RegisterCartridge(ctx, req)

			if tt.wantErr {
				if err == nil {
					t.Errorf("Ожидалась ошибка, но получено nil")
				}
				return
			}

			if err != nil {
				t.Errorf("Не ожидалась ошибка, но получено: %v", err)
				return
			}

			if resp == nil {
				t.Errorf("Ответ не должен быть nil")
				return
			}

			if resp.Id != tt.id {
				t.Errorf("Ожидался ID %s, получен %s", tt.id, resp.Id)
			}
		})
	}
}

func TestOperationService_SendToRefill(t *testing.T) {
	const id = "CART-001"
	for _, tt := range []struct {
		name    string
		initial models.CartridgeStatus
		code    codes.Code
		key     string
	}{
		{"Успешная отправка на заправку", models.CartridgeStatusInUse, codes.OK, ""},
		{"Повторная отправка (уже на заправке)", models.CartridgeStatusRefilling, codes.FailedPrecondition, "cartridge_already_refilling"},
		{"Отправка несуществующего картриджа", "", codes.NotFound, "cartridge_not_found"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db := setupTestDB(t).WithContext(t.Context())
			if tt.initial != "" {
				require.NoError(t, db.Create(&models.Cartridge{ID: id, Status: tt.initial, TotalRefills: 7}).Error)
			}
			svc := NewOperationServiceServer(repository.New(db), testCustomer, testSupplier, nil)
			resp, err := svc.SendToRefill(t.Context(), &proto.SendToRefillRequest{
				CartridgeId: id,
				Comment:     "Тестовая заправка",
			})
			require.Equal(t, tt.code, status.Code(err))
			var events []models.Transaction
			require.NoError(t, db.Unscoped().Find(&events).Error)
			if tt.code != codes.OK {
				require.Equal(t, tt.key, status.Convert(err).Message())
				require.Empty(t, events)
				return
			}
			require.NotNil(t, resp)
			require.Equal(t, proto.CartridgeStatus_CARTRIDGE_STATUS_REFILLING, resp.Status)
			require.EqualValues(t, 7, resp.TotalRefills)
			require.Len(t, events, 1)
			require.Equal(t, models.OperationTypeSendToRefill, events[0].Type)
		})
	}
}

func TestOperationService_ReceiveFromRefill(t *testing.T) {
	const id = "CART-002"
	for _, tt := range []struct {
		name    string
		initial models.CartridgeStatus
		code    codes.Code
		key     string
	}{
		{"Успешный прием с заправки", models.CartridgeStatusRefilling, codes.OK, ""},
		{"Прием картриджа не с заправки", models.CartridgeStatusInUse, codes.FailedPrecondition, "cartridge_not_in_refilling"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db := setupTestDB(t).WithContext(t.Context())
			require.NoError(t, db.Create(&models.Cartridge{ID: id, Status: tt.initial, TotalRefills: 7}).Error)
			svc := NewOperationServiceServer(repository.New(db), testCustomer, testSupplier, nil)
			resp, err := svc.ReceiveFromRefill(t.Context(), &proto.ReceiveFromRefillRequest{
				CartridgeId: id,
				Comment:     "Принят после заправки",
			})
			require.Equal(t, tt.code, status.Code(err))
			var events []models.Transaction
			require.NoError(t, db.Unscoped().Find(&events).Error)
			if tt.code != codes.OK {
				require.Equal(t, tt.key, status.Convert(err).Message())
				require.Empty(t, events)
				return
			}
			require.NotNil(t, resp)
			require.Equal(t, proto.CartridgeStatus_CARTRIDGE_STATUS_IN_USE, resp.Status)
			require.EqualValues(t, 8, resp.TotalRefills)
			require.Len(t, events, 1)
			require.Equal(t, models.OperationTypeReceiveFromRefill, events[0].Type)
		})
	}
}

func TestOperationService_RetireCartridge(t *testing.T) {
	const id = "CART-003"
	for _, tt := range []struct {
		name    string
		initial models.CartridgeStatus
		code    codes.Code
		key     string
	}{
		{"Успешная утилизация", models.CartridgeStatusInUse, codes.OK, ""},
		{"Повторная утилизация", models.CartridgeStatusRetired, codes.FailedPrecondition, "cartridge_already_retired"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db := setupTestDB(t).WithContext(t.Context())
			require.NoError(t, db.Create(&models.Cartridge{ID: id, Status: tt.initial, TotalRefills: 7}).Error)
			svc := NewOperationServiceServer(repository.New(db), testCustomer, testSupplier, nil)
			resp, err := svc.RetireCartridge(t.Context(), &proto.RetireCartridgeRequest{
				CartridgeId: id,
				Comment:     "Списан по причине износа",
			})
			require.Equal(t, tt.code, status.Code(err))
			var events []models.Transaction
			require.NoError(t, db.Unscoped().Find(&events).Error)
			if tt.code != codes.OK {
				require.Equal(t, tt.key, status.Convert(err).Message())
				require.Empty(t, events)
				return
			}
			require.NotNil(t, resp)
			require.Equal(t, proto.CartridgeStatus_CARTRIDGE_STATUS_RETIRED, resp.Status)
			require.EqualValues(t, 7, resp.TotalRefills)
			require.NotNil(t, resp.RetiredAt)
			require.Len(t, events, 1)
			require.Equal(t, models.OperationTypeRetirement, events[0].Type)
		})
	}
}

// TestAnalyticsService_GetGlobalStats тестирует получение общей статистики
func TestAnalyticsService_GetGlobalStats(t *testing.T) {
	testDB := setupTestDB(t)

	cartridgeRepo := repository.New(testDB)
	cartridgeSvc := NewCartridgeServiceServer(cartridgeRepo, nil)
	analyticsSvc := NewAnalyticsServiceServer(repository.New(testDB), nil)
	ctx := context.Background()

	// Создаем несколько картриджей
	testData := []struct {
		id     string
		model  string
		status models.CartridgeStatus
	}{
		{"CART-001", "HP 12A", models.CartridgeStatusInUse},
		{"CART-002", "Canon 725", models.CartridgeStatusRefilling},
		{"CART-003", "HP 13A", models.CartridgeStatusRetired},
	}

	for _, td := range testData {
		_, err := cartridgeSvc.RegisterCartridge(ctx, &proto.RegisterCartridgeRequest{
			Id:    td.id,
			Model: td.model,
		})
		if err != nil {
			t.Fatalf("Не удалось создать картридж: %v", err)
		}

		// Обновляем статус если нужно
		if td.status != models.CartridgeStatusInUse {
			require.NoError(t, testDB.Model(&models.Cartridge{}).Where("id = ?", td.id).Update("status", td.status).Error)
		}
	}

	// Получаем статистику
	resp, err := analyticsSvc.GetGlobalStats(ctx, &proto.GlobalStatsRequest{})
	if err != nil {
		t.Fatalf("Не удалось получить статистику: %v", err)
	}

	if resp.TotalCartridges != 3 {
		t.Errorf("Ожидалось 3 картриджа, получено %d", resp.TotalCartridges)
	}

	if resp.InUse != 1 {
		t.Errorf("Ожидался 1 картридж в использовании, получено %d", resp.InUse)
	}

	if resp.Refilling != 1 {
		t.Errorf("Ожидался 1 картридж на заправке, получено %d", resp.Refilling)
	}

	if resp.Retired != 1 {
		t.Errorf("Ожидался 1 утилизированный картридж, получено %d", resp.Retired)
	}
}

func TestAnalyticsService_GetRefillsStats(t *testing.T) {
	testDB := setupTestDB(t)

	cartridgeRepo := repository.New(testDB)
	cartridgeSvc := NewCartridgeServiceServer(cartridgeRepo, nil)
	operationSvc := NewOperationServiceServer(repository.New(testDB), testCustomer, testSupplier, nil)
	analyticsSvc := NewAnalyticsServiceServer(repository.New(testDB), nil)
	ctx := context.Background()

	// Регистрация и цикл заправки
	_, err := cartridgeSvc.RegisterCartridge(ctx, &proto.RegisterCartridgeRequest{Id: "CART-A", Model: "HP 12A"})
	if err != nil {
		t.Fatalf("Не удалось зарегистрировать картридж: %v", err)
	}

	_, err = operationSvc.SendToRefill(ctx, &proto.SendToRefillRequest{CartridgeId: "CART-A"})
	if err != nil {
		t.Fatalf("Не удалось отправить на заправку: %v", err)
	}

	_, err = operationSvc.ReceiveFromRefill(ctx, &proto.ReceiveFromRefillRequest{CartridgeId: "CART-A"})
	if err != nil {
		t.Fatalf("Не удалось принять с заправки: %v", err)
	}

	now := time.Now()
	resp, err := analyticsSvc.GetRefillsStats(ctx, &proto.RefillsStatsRequest{
		PeriodStart: timestamppb.New(now.Add(-time.Hour)),
		PeriodEnd:   timestamppb.New(now.Add(time.Hour)),
	})
	if err != nil {
		t.Fatalf("Не удалось получить статистику заправок: %v", err)
	}

	if resp.TotalRefills != 1 {
		t.Errorf("Ожидалось 1 заправку, получено %d", resp.TotalRefills)
	}
	if resp.UniqueCartridges != 1 {
		t.Errorf("Ожидалось 1 уникальный картридж, получено %d", resp.UniqueCartridges)
	}
}

func TestOperationService_GenerateAct(t *testing.T) {
	testDB := setupTestDB(t)

	cartridgeRepo := repository.New(testDB)
	cartridgeSvc := NewCartridgeServiceServer(cartridgeRepo, nil)
	operationSvc := NewOperationServiceServer(repository.New(testDB), testCustomer, testSupplier, nil)
	ctx := context.Background()

	ids := []string{"ACT-001", "ACT-002"}
	for _, id := range ids {
		_, err := cartridgeSvc.RegisterCartridge(ctx, &proto.RegisterCartridgeRequest{Id: id, Model: "HP 12A"})
		if err != nil {
			t.Fatalf("Не удалось зарегистрировать картридж %s: %v", id, err)
		}
		_, err = operationSvc.SendToRefill(ctx, &proto.SendToRefillRequest{CartridgeId: id, Comment: "test"})
		if err != nil {
			t.Fatalf("Не удалось отправить картридж %s на заправку: %v", id, err)
		}
	}

	resp, err := operationSvc.GenerateAct(ctx, &proto.GenerateActRequest{})
	if err != nil {
		t.Fatalf("Не удалось сгенерировать акт: %v", err)
	}

	content := string(resp.Value)
	if !contains(content, "Акт выдачи картриджей") {
		t.Errorf("Ожидался HTML акт, получено: %s", content)
	}
	for _, id := range ids {
		if !contains(content, id) {
			t.Errorf("Ожидался акт содержащий ID %s", id)
		}
	}

	var latestSend models.Transaction
	if err := testDB.Where("cartridge_id IN ? AND type = ?", ids, models.OperationTypeSendToRefill).
		Order("timestamp DESC").First(&latestSend).Error; err != nil {
		t.Fatalf("Не удалось получить дату отправки из БД: %v", err)
	}

	if !contains(content, latestSend.Timestamp.Format("02.01.2006")) {
		t.Errorf("Ожидался акт с датой последней отправки из БД, получено: %s", content)
	}
}

func TestAnalyticsService_ExportRefillsStats(t *testing.T) {
	testDB := setupTestDB(t)

	cartridgeRepo := repository.New(testDB)
	cartridgeSvc := NewCartridgeServiceServer(cartridgeRepo, nil)
	operationSvc := NewOperationServiceServer(repository.New(testDB), testCustomer, testSupplier, nil)
	analyticsSvc := NewAnalyticsServiceServer(repository.New(testDB), nil)
	ctx := context.Background()

	_, err := cartridgeSvc.RegisterCartridge(ctx, &proto.RegisterCartridgeRequest{Id: "STAT-001", Model: "HP 12A"})
	if err != nil {
		t.Fatalf("Не удалось зарегистрировать картридж: %v", err)
	}

	_, err = operationSvc.SendToRefill(ctx, &proto.SendToRefillRequest{CartridgeId: "STAT-001"})
	if err != nil {
		t.Fatalf("Не удалось отправить на заправку: %v", err)
	}

	_, err = operationSvc.ReceiveFromRefill(ctx, &proto.ReceiveFromRefillRequest{CartridgeId: "STAT-001"})
	if err != nil {
		t.Fatalf("Не удалось принять с заправки: %v", err)
	}

	now := time.Now()

	for _, format := range []string{"csv", "txt"} {
		resp, err := analyticsSvc.ExportRefillsStats(ctx, &proto.ExportRefillsStatsRequest{
			PeriodStart: timestamppb.New(now.Add(-time.Hour)),
			PeriodEnd:   timestamppb.New(now.Add(time.Hour)),
			Format:      format,
		})
		if err != nil {
			t.Fatalf("Не удалось экспортировать статистику в %s: %v", format, err)
		}
		content := string(resp.Value)
		if !contains(content, "ID картриджа") {
			t.Fatalf("Ожидался отчет в формате %s, получено: %s", format, content)
		}
	}
}

func TestAnalyticsService_ExportRefillsStats_EmptyPeriodShowsNoDataMessage(t *testing.T) {
	testDB := setupTestDB(t)

	cartridgeRepo := repository.New(testDB)
	cartridgeSvc := NewCartridgeServiceServer(cartridgeRepo, nil)
	ctx := context.Background()

	_, err := cartridgeSvc.RegisterCartridge(ctx, &proto.RegisterCartridgeRequest{Id: "EMPTY-EXPORT-001", Model: "HP 85A"})
	if err != nil {
		t.Fatalf("Не удалось зарегистрировать картридж: %v", err)
	}

	start := time.Now().AddDate(1, 0, 0)
	end := time.Now().AddDate(1, 0, 1)

	resp, err := NewAnalyticsServiceServer(repository.New(testDB), nil).ExportRefillsStats(ctx, &proto.ExportRefillsStatsRequest{
		PeriodStart: timestamppb.New(start),
		PeriodEnd:   timestamppb.New(end),
		Format:      "csv",
	})
	if err != nil {
		t.Fatalf("Не удалось экспортировать статистику: %v", err)
	}

	content := string(resp.Value)
	if !contains(content, "за период") || !contains(content, "данных нет") {
		t.Fatalf("Ожидалось сообщение про отсутствие данных за период, получено: %s", content)
	}
	if contains(content, "EMPTY-EXPORT-001") {
		t.Fatalf("Не ожидалось, что пустой период покажет картриджи, получено: %s", content)
	}
}

func TestOperationService_ExportCartridgeHistory(t *testing.T) {
	testDB := setupTestDB(t)

	cartridgeRepo := repository.New(testDB)
	cartridgeSvc := NewCartridgeServiceServer(cartridgeRepo, nil)
	operationSvc := NewOperationServiceServer(repository.New(testDB), `Филиал АО "Kaspi Bank" в г. Петропавловск`, `ТОО "Петроком Центр"`, nil)
	ctx := context.Background()

	_, err := cartridgeSvc.RegisterCartridge(ctx, &proto.RegisterCartridgeRequest{Id: "HIST-001", Model: "HP 12A"})
	if err != nil {
		t.Fatalf("Не удалось зарегистрировать картридж: %v", err)
	}

	_, err = operationSvc.SendToRefill(ctx, &proto.SendToRefillRequest{CartridgeId: "HIST-001"})
	if err != nil {
		t.Fatalf("Не удалось отправить на заправку: %v", err)
	}

	_, err = operationSvc.ReceiveFromRefill(ctx, &proto.ReceiveFromRefillRequest{CartridgeId: "HIST-001"})
	if err != nil {
		t.Fatalf("Не удалось принять с заправки: %v", err)
	}

	for _, format := range []string{"csv", "txt"} {
		resp, err := operationSvc.ExportCartridgeHistory(ctx, &proto.ExportCartridgeHistoryRequest{CartridgeId: "HIST-001", Format: format})
		if err != nil {
			t.Fatalf("Не удалось экспортировать историю в %s: %v", format, err)
		}
		content := string(resp.Value)
		if !contains(content, "ID транзакции") {
			t.Fatalf("Ожидался отчет об истории в формате %s, получено: %s", format, content)
		}
	}
}

func TestModelService_ListModelsAndUpsertModel(t *testing.T) {
	testDB := setupTestDB(t)

	modelSvc := NewModelServiceServer(repository.New(testDB))
	ctx := context.Background()

	resp, err := modelSvc.UpsertModel(ctx, &proto.UpsertModelRequest{Name: "HP 12A"})
	if err != nil {
		t.Fatalf("Не удалось создать модель: %v", err)
	}
	if resp.Name != "HP 12A" {
		t.Errorf("Ожидалось имя модели HP 12A, получено %s", resp.Name)
	}

	listResp, err := modelSvc.ListModels(ctx, &proto.ListModelsRequest{Search: "HP", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("Не удалось получить список моделей: %v", err)
	}
	if len(listResp.Models) == 0 {
		t.Fatalf("Ожидалось хотя бы одну модель, получено %d", len(listResp.Models))
	}
	if listResp.Models[0].Name != "HP 12A" {
		t.Errorf("Ожидалось модель HP 12A, получено %s", listResp.Models[0].Name)
	}
}

func TestCalculatePagination(t *testing.T) {
	tests := []struct {
		name       string
		page       int32
		pageSize   int32
		wantOffset int
		wantLimit  int
	}{
		{name: "defaults for invalid values", page: 0, pageSize: 0, wantOffset: 0, wantLimit: 50},
		{name: "page size is capped", page: 1, pageSize: 500, wantOffset: 0, wantLimit: 100},
		{name: "offset is calculated", page: 3, pageSize: 25, wantOffset: 50, wantLimit: 25},
		{name: "maximum page does not overflow", page: 2147483647, pageSize: 100, wantLimit: 100},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			offset, limit := calculatePagination(tt.page, tt.pageSize)
			if limit != tt.wantLimit {
				t.Errorf("limit: got %d, want %d", limit, tt.wantLimit)
			}
			if tt.wantOffset != 0 && offset != tt.wantOffset {
				t.Errorf("offset: got %d, want %d", offset, tt.wantOffset)
			}
			if tt.name == "maximum page does not overflow" && offset < 0 {
				t.Errorf("offset must not be negative: %d", offset)
			}
		})
	}
}

// contains проверяет, содержит ли строка подстроку
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > len(substr) && findSubstring(s, substr))
}

func findSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// TestMain запускается перед всеми тестами
func TestMain(m *testing.M) {
	if err := i18n.InitLocalizer(); err != nil {
		panic(err)
	}

	previousLogLevel, hadLogLevel := os.LookupEnv("LOG_LEVEL")
	if err := os.Setenv("LOG_LEVEL", "error"); err != nil {
		panic(err)
	}

	code := m.Run()

	if hadLogLevel {
		if err := os.Setenv("LOG_LEVEL", previousLogLevel); err != nil {
			panic(err)
		}
	} else if err := os.Unsetenv("LOG_LEVEL"); err != nil {
		panic(err)
	}

	os.Exit(code)
}
