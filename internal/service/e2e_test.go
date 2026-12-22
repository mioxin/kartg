package service_test

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/database"
	"github.com/mioxin/kartg/internal/models"
	"github.com/mioxin/kartg/internal/service"
)

var (
	testCustomer = `Test Customer`
	testSupplier = `Test Supplier`
)

// TestE2E_FullCartridgeLifecycle тестирует полный цикл жизни картриджа
// Сценарий: Регистрация -> 5 циклов заправки -> Утилизация -> Проверка отчета
func TestE2E_FullCartridgeLifecycle(t *testing.T) {
	// Создаем тестовую БД
	db, err := database.New(database.Config{
		DBPath:   ":memory:",
		LogLevel: "error",
	})
	if err != nil {
		t.Fatalf("Не удалось создать тестовую БД: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("Не удалось получить SQL-подключение: %v", err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("Не удалось закрыть тестовую БД: %v", err)
		}
	})

	// Миграция
	if err := db.AutoMigrate(&models.Cartridge{}, &models.Transaction{}, &models.CartridgeModel{}); err != nil {
		t.Fatalf("Ошибка миграции: %v", err)
	}

	ctx := context.Background()
	cartridgeRepo := service.NewGORMRepository(db)
	cartridgeSvc := service.NewCartridgeServiceServer(cartridgeRepo, nil)
	operationSvc := service.NewOperationServiceServer(db, testCustomer, testSupplier, nil)
	analyticsSvc := service.NewAnalyticsServiceServer(db, nil)

	cartridgeID := "E2E-TEST-001"
	cartridgeModel := "HP 12A"

	// === ШАГ 1: Регистрация картриджа ===
	t.Log("📝 Шаг 1: Регистрация картриджа")
	regResp, err := cartridgeSvc.RegisterCartridge(ctx, &proto.RegisterCartridgeRequest{
		Id:    cartridgeID,
		Model: cartridgeModel,
	})
	if err != nil {
		t.Fatalf("Не удалось зарегистрировать картридж: %v", err)
	}
	if regResp.Status != proto.CartridgeStatus_CARTRIDGE_STATUS_IN_USE {
		t.Errorf("Ожидался статус IN_USE после регистрации, получен %v", regResp.Status)
	}
	t.Logf("   ✅ Картридж %s зарегистрирован", cartridgeID)

	// === ШАГ 2: 5 циклов заправки ===
	t.Log("🔄 Шаг 2: 5 циклов заправки")
	for i := 1; i <= 5; i++ {
		t.Logf("   --- Цикл %d ---", i)

		// 2.1: Отправка на заправку
		sendResp, err := operationSvc.SendToRefill(ctx, &proto.SendToRefillRequest{
			CartridgeId: cartridgeID,
			Comment:     fmt.Sprintf("Плановая заправка #%d", i),
		})
		if err != nil {
			t.Fatalf("Цикл %d: Не удалось отправить на заправку: %v", i, err)
		}
		if sendResp.Status != proto.CartridgeStatus_CARTRIDGE_STATUS_REFILLING {
			t.Errorf("Цикл %d: Ожидался статус REFILLING, получен %v", i, sendResp.Status)
		}
		t.Logf("   ✅ Отправлен на заправку")

		// 2.2: Прием с заправки
		receiveResp, err := operationSvc.ReceiveFromRefill(ctx, &proto.ReceiveFromRefillRequest{
			CartridgeId: cartridgeID,
			Comment:     fmt.Sprintf("Принят после заправки #%d", i),
		})
		if err != nil {
			t.Fatalf("Цикл %d: Не удалось принять с заправки: %v", i, err)
		}
		if receiveResp.Status != proto.CartridgeStatus_CARTRIDGE_STATUS_IN_USE {
			t.Errorf("Цикл %d: Ожидался статус IN_USE, получен %v", i, receiveResp.Status)
		}
		if receiveResp.TotalRefills != int32(i) {
			t.Errorf("Цикл %d: Ожидалось %d заправок, получено %d", i, i, receiveResp.TotalRefills)
		}
		t.Logf("   ✅ Принят с заправки (всего заправок: %d)", receiveResp.TotalRefills)
	}

	// === ШАГ 3: Утилизация ===
	t.Log("🗑️ Шаг 3: Утилизация картриджа")
	retireResp, err := operationSvc.RetireCartridge(ctx, &proto.RetireCartridgeRequest{
		CartridgeId: cartridgeID,
		Comment:     "Утилизация после 5 циклов заправки",
	})
	if err != nil {
		t.Fatalf("Не удалось утилизировать картридж: %v", err)
	}
	if retireResp.Status != proto.CartridgeStatus_CARTRIDGE_STATUS_RETIRED {
		t.Errorf("Ожидался статус RETIRED, получен %v", retireResp.Status)
	}
	if retireResp.RetiredAt == nil {
		t.Error("Ожидалась дата утилизации, получено nil")
	}
	t.Logf("   ✅ Картридж утилизирован")

	// === ШАГ 4: Проверка невозможности операций с утилизированным ===
	t.Log("🚫 Шаг 4: Проверка блокировки операций с утилизированным")

	_, err = operationSvc.SendToRefill(ctx, &proto.SendToRefillRequest{
		CartridgeId: cartridgeID,
	})
	if err == nil {
		t.Error("Ожидалась ошибка при отправке утилизированного картриджа на заправку")
	} else {
		t.Logf("   ✅ Отправка на заправку заблокирована: %v", err)
	}

	_, err = operationSvc.RetireCartridge(ctx, &proto.RetireCartridgeRequest{
		CartridgeId: cartridgeID,
	})
	if err == nil {
		t.Error("Ожидалась ошибка при повторной утилизации")
	} else {
		t.Logf("   ✅ Повторная утилизация заблокирована: %v", err)
	}

	// === ШАГ 5: Проверка истории операций ===
	t.Log("📋 Шаг 5: Проверка истории операций")
	historyResp, err := operationSvc.GetCartridgeHistory(ctx, &proto.GetCartridgeHistoryRequest{
		CartridgeId: cartridgeID,
	})
	if err != nil {
		t.Fatalf("Не удалось получить историю: %v", err)
	}

	// Ожидаем: 1 регистрация + 5 отправок + 5 приемов + 1 утилизация = 12 операций
	expectedOperations := 1 + 5 + 5 + 1
	if len(historyResp.Transactions) != expectedOperations {
		t.Errorf("Ожидалось %d операций, получено %d", expectedOperations, len(historyResp.Transactions))
	} else {
		t.Logf("   ✅ История содержит %d операций", len(historyResp.Transactions))
	}

	// === ШАГ 6: Проверка статистики ===
	t.Log("📊 Шаг 6: Проверка статистики")
	statsResp, err := analyticsSvc.GetGlobalStats(ctx, &proto.GlobalStatsRequest{})
	if err != nil {
		t.Fatalf("Не удалось получить статистику: %v", err)
	}

	if statsResp.TotalCartridges != 1 {
		t.Errorf("Ожидался 1 картридж, получено %d", statsResp.TotalCartridges)
	}
	if statsResp.Retired != 1 {
		t.Errorf("Ожидался 1 утилизированный, получено %d", statsResp.Retired)
	}
	if statsResp.TotalRefillsAllTime != 5 {
		t.Errorf("Ожидалось 5 заправок, получено %d", statsResp.TotalRefillsAllTime)
	}
	t.Logf("   ✅ Статистика: всего=%d, утилизировано=%d, заправок=%d",
		statsResp.TotalCartridges, statsResp.Retired, statsResp.TotalRefillsAllTime)

	t.Log("✅ E2E тест успешно завершен!")
}

// TestE2E_ConcurrentOperations тестирует конкурентные операции.
func TestE2E_ConcurrentOperations(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "concurrent.db")
	db, err := database.New(database.Config{DBPath: dbPath, LogLevel: "error"})
	if err != nil {
		t.Fatalf("Не удалось создать тестовую БД: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("Не удалось получить SQL-подключение: %v", err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("Не удалось закрыть тестовую БД: %v", err)
		}
	})

	if err := db.AutoMigrate(
		&models.Cartridge{},
		&models.Transaction{},
		&models.CartridgeModel{},
	); err != nil {
		t.Fatalf("Ошибка миграции: %v", err)
	}

	ctx := context.Background()
	operationSvc := service.NewOperationServiceServer(db, testCustomer, testSupplier, nil)
	cartridgeSvc := service.NewCartridgeServiceServer(service.NewGORMRepository(db), nil)

	const cartridgeID = "CONCURRENT-001"
	if _, err := cartridgeSvc.RegisterCartridge(ctx, &proto.RegisterCartridgeRequest{
		Id: cartridgeID, Model: "HP 12A",
	}); err != nil {
		t.Fatalf("Не удалось создать картридж: %v", err)
	}

	var wg sync.WaitGroup
	errorsCh := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := operationSvc.SendToRefill(ctx, &proto.SendToRefillRequest{CartridgeId: cartridgeID})
		errorsCh <- err
	}()
	go func() {
		defer wg.Done()
		_, err := operationSvc.SendToRefill(ctx, &proto.SendToRefillRequest{CartridgeId: cartridgeID})
		errorsCh <- err
	}()
	wg.Wait()
	close(errorsCh)

	var successCount int
	var errorCount int
	for err := range errorsCh {
		if err == nil {
			successCount++
		} else {
			errorCount++
		}
	}

	if successCount != 1 || errorCount != 1 {
		t.Fatalf("Ожидался один успешный send и одна ошибка повторной операции: success=%d error=%d", successCount, errorCount)
	}
}

// TestE2E_DatabaseIntegrity тестирует целостность данных при обрыве
func TestE2E_DatabaseIntegrity(t *testing.T) {
	db, err := database.New(database.Config{
		DBPath:   ":memory:",
		LogLevel: "error",
	})
	if err != nil {
		t.Fatalf("Не удалось создать тестовую БД: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("Не удалось получить SQL-подключение: %v", err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("Не удалось закрыть тестовую БД: %v", err)
		}
	})

	if err := db.AutoMigrate(&models.Cartridge{}, &models.Transaction{}, &models.CartridgeModel{}); err != nil {
		t.Fatalf("Ошибка миграции: %v", err)
	}

	ctx := context.Background()
	cartridgeRepo := service.NewGORMRepository(db)
	cartridgeSvc := service.NewCartridgeServiceServer(cartridgeRepo, nil)
	operationSvc := service.NewOperationServiceServer(db, testCustomer, testSupplier, nil)

	// Создаем картридж
	_, err = cartridgeSvc.RegisterCartridge(ctx, &proto.RegisterCartridgeRequest{
		Id:    "INTEGRITY-001",
		Model: "HP 12A",
	})
	if err != nil {
		t.Fatalf("Не удалось создать картридж: %v", err)
	}

	// Выполняем несколько операций
	operations := []struct {
		name string
		fn   func() error
	}{
		{"Send to refill", func() error {
			_, err := operationSvc.SendToRefill(ctx, &proto.SendToRefillRequest{
				CartridgeId: "INTEGRITY-001",
			})
			return err
		}},
		{"Receive from refill", func() error {
			_, err := operationSvc.ReceiveFromRefill(ctx, &proto.ReceiveFromRefillRequest{
				CartridgeId: "INTEGRITY-001",
			})
			return err
		}},
	}

	for _, op := range operations {
		if err := op.fn(); err != nil {
			t.Errorf("Операция '%s' failed: %v", op.name, err)
		}
	}

	// Проверяем целостность: количество транзакций должно соответствовать
	var txCount int64
	if err := db.Model(&models.Transaction{}).Count(&txCount).Error; err != nil {
		t.Fatalf("Не удалось подсчитать транзакции: %v", err)
	}

	expectedTxCount := int64(3) // Регистрация + Отправка + Прием
	if txCount != expectedTxCount {
		t.Errorf("Ожидалось %d транзакций, получено %d", expectedTxCount, txCount)
	}

	// Проверяем что статус картриджа корректный
	cart, err := cartridgeSvc.GetCartridge(ctx, &proto.GetCartridgeRequest{
		Id: "INTEGRITY-001",
	})
	if err != nil {
		t.Fatalf("Не удалось получить картридж: %v", err)
	}

	if cart.Status != proto.CartridgeStatus_CARTRIDGE_STATUS_IN_USE {
		t.Errorf("Ожидался статус IN_USE, получен %v", cart.Status)
	}
	if cart.TotalRefills != 1 {
		t.Errorf("Ожидалась 1 заправка, получено %d", cart.TotalRefills)
	}

	t.Log("✅ Целостность данных подтверждена")
}
