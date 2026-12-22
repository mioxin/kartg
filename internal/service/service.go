package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	"gorm.io/gorm"
)

// CartridgeStats содержит статистику заправок по картриджу
type CartridgeStats struct {
	CartridgeID     string
	Model           string
	RefillsInPeriod int
	TotalRefills    int
	Retired         bool
}

// CartridgeRepository определяет интерфейс для работы с картриджами
// Это позволяет соблюдать Dependency Inversion Principle и упрощает тестирование
type CartridgeRepository interface {
	// FindByID находит картридж по ID
	FindByID(id string) (*models.Cartridge, error)
	// Register регистрирует новый картридж (создание или обновление)
	Register(id, model string) (*models.Cartridge, error)
	// Update обновляет существующий картридж
	Update(cartridge *models.Cartridge) error
	// UpdateStatus обновляет статус картриджа
	UpdateStatus(id string, status models.CartridgeStatus) error
	// IncrementRefills увеличивает счётчик заправок
	IncrementRefills(id string) error
	// List возвращает список картриджей с пагинацией
	List(search string, page, pageSize int32) ([]models.Cartridge, int64, error)
	// ListWithStatus возвращает список картриджей с пагинацией и фильтром по статусу
	ListWithStatus(search string, status models.CartridgeStatus, page, pageSize int32) ([]models.Cartridge, int64, error)
}

// GORMRepository реализует CartridgeRepository с использованием GORM
type GORMRepository struct {
	db *gorm.DB
}

// NewGORMRepository создаёт новый репозиторий
func NewGORMRepository(db *gorm.DB) *GORMRepository {
	return &GORMRepository{db: db}
}

// WithTransaction возвращает репозиторий в контексте транзакции
func (r *GORMRepository) WithTransaction(tx *gorm.DB) CartridgeRepository {
	return &GORMRepository{db: tx}
}

// FindByID находит картридж по ID
func (r *GORMRepository) FindByID(id string) (*models.Cartridge, error) {
	return getCartridgeByID(r.db, id)
}

// Register регистрирует новый картридж (создание или обновление)
func (r *GORMRepository) Register(id, model string) (*models.Cartridge, error) {
	var cartridge models.Cartridge

	// Транзакция для атомарности
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// Создаём или находим картридж
		result := tx.FirstOrCreate(&cartridge, models.Cartridge{ID: id}, map[string]interface{}{
			"model":         model,
			"status":        models.CartridgeStatusInUse,
			"total_refills": 0,
			"created_at":    time.Now(),
		})

		if result.Error != nil {
			return fmt.Errorf("error.registration_failed: %w", result.Error)
		}

		// Если картридж уже существовал и модель отличается - обновляем
		if result.RowsAffected == 0 && cartridge.Model != model && model != "" {
			slog.Info("Обновление модели картриджа", "id", id, "old_model", cartridge.Model, "new_model", model)
			if err := tx.Model(&cartridge).Update("model", model).Error; err != nil {
				return fmt.Errorf("error.model_update_failed: %w", err)
			}
			cartridge.Model = model
		}

		// Сохраняем модель в справочник
		if model != "" {
			var cartridgeModel models.CartridgeModel
			now := time.Now()

			modelResult := tx.Where("name = ?", model).First(&cartridgeModel)
			if modelResult.Error != nil && !errors.Is(modelResult.Error, gorm.ErrRecordNotFound) {
				return fmt.Errorf("error.model_lookup_failed: %w", modelResult.Error)
			}

			if errors.Is(modelResult.Error, gorm.ErrRecordNotFound) {
				// Создаем новую модель
				cartridgeModel = models.CartridgeModel{
					Name:       model,
					UsageCount: 1,
					LastUsedAt: now,
					CreatedAt:  now,
				}
				if err := tx.Create(&cartridgeModel).Error; err != nil {
					return fmt.Errorf("error.model_creation_failed: %w", err)
				}
				slog.Info("Создана новая модель в справочнике", "name", model)
			} else {
				// Обновляем счетчик использования
				if err := tx.Model(&cartridgeModel).Updates(map[string]interface{}{
					"usage_count":  gorm.Expr("usage_count + 1"),
					"last_used_at": now,
				}).Error; err != nil {
					return fmt.Errorf("error.model_usage_update_failed: %w", err)
				}
			}
		}

		// Создаем транзакцию регистрации
		transaction := models.Transaction{
			ID:          uuid.New().String(),
			CartridgeID: cartridge.ID,
			Type:        models.OperationTypeRegistration,
			Timestamp:   time.Now().UTC(),
			Comment:     "Регистрация картриджа",
		}
		return tx.Create(&transaction).Error
	})

	if err != nil {
		return nil, status.Error(codes.Internal, "error.registration_failed")
	}

	return &cartridge, nil
}

// Update обновляет существующий картридж
func (r *GORMRepository) Update(cartridge *models.Cartridge) error {
	return r.db.Save(cartridge).Error
}

// UpdateStatus обновляет статус картриджа
func (r *GORMRepository) UpdateStatus(id string, status models.CartridgeStatus) error {
	return r.db.Model(&models.Cartridge{}).Where("id = ?", id).Update("status", status).Error
}

// IncrementRefills увеличивает счётчик заправок
func (r *GORMRepository) IncrementRefills(id string) error {
	return r.db.Model(&models.Cartridge{}).Where("id = ?", id).Update("total_refills", gorm.Expr("total_refills + 1")).Error
}

// List возвращает список картриджей с пагинацией
func (r *GORMRepository) List(search string, page, pageSize int32) ([]models.Cartridge, int64, error) {
	var cartridges []models.Cartridge
	var total int64

	query := r.db.Model(&models.Cartridge{})

	if search != "" {
		query = query.Where("id LIKE ? OR model LIKE ?", "%"+search+"%", "%"+search+"%")
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset, limit := calculatePagination(page, pageSize)

	result := query.Offset(offset).Limit(limit).Find(&cartridges)
	if result.Error != nil {
		return nil, 0, result.Error
	}

	return cartridges, total, nil
}

// ListWithStatus возвращает список картриджей с пагинацией и фильтром по статусу
func (r *GORMRepository) ListWithStatus(search string, status models.CartridgeStatus, page, pageSize int32) ([]models.Cartridge, int64, error) {
	var cartridges []models.Cartridge
	var total int64

	query := r.db.Model(&models.Cartridge{})

	if search != "" {
		query = query.Where("id LIKE ? OR model LIKE ?", "%"+search+"%", "%"+search+"%")
	}

	if status != "" {
		query = query.Where("status = ?", status)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset, limit := calculatePagination(page, pageSize)

	result := query.Offset(offset).Limit(limit).Find(&cartridges)
	if result.Error != nil {
		return nil, 0, result.Error
	}

	return cartridges, total, nil
}

// getCartridgeByID извлекает картридж по ID с обработкой ошибок
func getCartridgeByID(tx *gorm.DB, id string) (*models.Cartridge, error) {
	var cartridge models.Cartridge
	if err := tx.First(&cartridge, "id = ?", id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, status.Error(codes.NotFound, "cartridge_not_found")
		}
		return nil, status.Error(codes.Internal, "error.internal")
	}
	return &cartridge, nil
}

const maxProtoInt32 = int64(^uint32(0) >> 1)

func safeInt32FromInt64(value int64) (int32, bool) {
	if value < 0 || value > maxProtoInt32 {
		return 0, false
	}
	return int32(value), true
}

func safeInt32FromInt(value int) (int32, bool) {
	return safeInt32FromInt64(int64(value))
}

// writeCSVHeader записывает заголовок CSV
func writeCSVHeader(writer *csv.Writer, columns []string) error {
	return writer.Write(columns)
}

// writeCSVRow записывает строку CSV
func writeCSVRow(writer *csv.Writer, row []string) error {
	return writer.Write(row)
}

// writeTXTHeader записывает заголовок текстового отчета
func writeTXTHeader(buf *bytes.Buffer, title string, underline string) {
	buf.WriteString(title)
	buf.WriteByte('\n')
	buf.WriteString(underline)
	buf.WriteString("\n\n")
}

// writeTXTFooter записывает подвал текстового отчета
func writeTXTFooter(buf *bytes.Buffer, separator string, summary string) {
	buf.WriteByte('\n')
	buf.WriteString(separator)
	buf.WriteByte('\n')
	buf.WriteString(summary)
	buf.WriteByte('\n')
}

// writeTXTTableHeader записывает заголовок таблицы текстового отчета
func writeTXTTableHeader(buf *bytes.Buffer, format string, args ...interface{}) {
	fmt.Fprintf(buf, format, args...)
}

// writeTXTTableRow записывает строку таблицы текстового отчета
func writeTXTTableRow(buf *bytes.Buffer, format string, args ...interface{}) {
	fmt.Fprintf(buf, format, args...)
}

// calculatePagination вычисляет offset и limit для пагинации
func calculatePagination(page, pageSize int32) (offset, limit int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 100 {
		pageSize = 100
	}

	page64 := int64(page)
	pageSize64 := int64(pageSize)
	maxInt64 := int64(^uint64(0) >> 1)
	maxInt := int64(^uint(0) >> 1)

	var offset64 int64
	if page64 > 1 && pageSize64 > maxInt64/(page64-1) {
		offset64 = maxInt64
	} else {
		offset64 = (page64 - 1) * pageSize64
	}
	if offset64 > maxInt {
		offset64 = maxInt
	}
	return int(offset64), int(pageSize64)
}

// CartridgeServiceServer реализует сервис управления картриджами
type CartridgeServiceServer struct {
	proto.UnimplementedCartridgeServiceServer
	repo    CartridgeRepository
	metrics *metrics.Metrics
}

// NewCartridgeServiceServer создает новый сервис картриджей
func NewCartridgeServiceServer(repo CartridgeRepository, m *metrics.Metrics) *CartridgeServiceServer {
	if m == nil {
		m = metrics.NewMetrics()
	}
	return &CartridgeServiceServer{repo: repo, metrics: m}
}

// RegisterCartridge регистрирует новый картридж
func (s *CartridgeServiceServer) RegisterCartridge(ctx context.Context, req *proto.RegisterCartridgeRequest) (*proto.Cartridge, error) {
	slog.Info("Регистрация картриджа", "id", req.Id, "model", req.Model)

	cartridge, err := s.repo.Register(req.Id, req.Model)
	if err != nil {
		return nil, err
	}

	s.metrics.RecordCartridgeRegistration()
	return toProtoCartridge(cartridge), nil
}

// GetCartridge получает информацию о картридже
func (s *CartridgeServiceServer) GetCartridge(ctx context.Context, req *proto.GetCartridgeRequest) (*proto.Cartridge, error) {
	cartridge, err := s.repo.FindByID(req.Id)
	if err != nil {
		return nil, err
	}

	return toProtoCartridge(cartridge), nil
}

// ListCartridges возвращает список картриджей с пагинацией
func (s *CartridgeServiceServer) ListCartridges(ctx context.Context, req *proto.ListCartridgesRequest) (*proto.ListCartridgesResponse, error) {
	// Преобразуем статус из proto в model
	var cartridgeStatus models.CartridgeStatus
	if req.Status != proto.CartridgeStatus_CARTRIDGE_STATUS_UNSPECIFIED {
		cartridgeStatus = fromProtoStatus(req.Status)
	}

	cartridges, total, err := s.repo.ListWithStatus(req.Search, cartridgeStatus, req.Page, req.PageSize)
	if err != nil {
		return nil, status.Error(codes.Internal, "error.internal")
	}

	protoCartridges := make([]*proto.Cartridge, len(cartridges))
	for i, c := range cartridges {
		protoCartridges[i] = toProtoCartridge(&c)
	}

	totalCount, ok := safeInt32FromInt64(total)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}

	return &proto.ListCartridgesResponse{
		Cartridges: protoCartridges,
		TotalCount: totalCount,
	}, nil
}

// toProtoCartridge конвертирует модель в proto сообщение
func toProtoCartridge(c *models.Cartridge) *proto.Cartridge {
	totalRefills, ok := safeInt32FromInt(c.TotalRefills)
	if !ok {
		totalRefills = int32(maxProtoInt32)
	}

	pc := &proto.Cartridge{
		Id:           c.ID,
		Model:        c.Model,
		Status:       toProtoStatus(c.Status),
		TotalRefills: totalRefills,
		CreatedAt:    timestamppb.New(c.CreatedAt),
	}
	if c.RetiredAt != nil {
		pc.RetiredAt = timestamppb.New(*c.RetiredAt)
	}
	return pc
}

// toProtoStatus конвертирует статус модели в proto статус
func toProtoStatus(s models.CartridgeStatus) proto.CartridgeStatus {
	switch s {
	case models.CartridgeStatusInUse:
		return proto.CartridgeStatus_CARTRIDGE_STATUS_IN_USE
	case models.CartridgeStatusRefilling:
		return proto.CartridgeStatus_CARTRIDGE_STATUS_REFILLING
	case models.CartridgeStatusRetired:
		return proto.CartridgeStatus_CARTRIDGE_STATUS_RETIRED
	default:
		return proto.CartridgeStatus_CARTRIDGE_STATUS_UNSPECIFIED
	}
}

// fromProtoStatus конвертирует proto статус в статус модели
func fromProtoStatus(s proto.CartridgeStatus) models.CartridgeStatus {
	switch s {
	case proto.CartridgeStatus_CARTRIDGE_STATUS_IN_USE:
		return models.CartridgeStatusInUse
	case proto.CartridgeStatus_CARTRIDGE_STATUS_REFILLING:
		return models.CartridgeStatusRefilling
	case proto.CartridgeStatus_CARTRIDGE_STATUS_RETIRED:
		return models.CartridgeStatusRetired
	default:
		return models.CartridgeStatusInUse
	}
}

// OperationServiceServer реализует сервис операций
type OperationServiceServer struct {
	proto.UnimplementedOperationServiceServer
	db       *gorm.DB
	customer string
	supplier string
	metrics  *metrics.Metrics
}

// NewOperationServiceServer создает новый сервис операций
func NewOperationServiceServer(db *gorm.DB, customer, supplier string, m *metrics.Metrics) *OperationServiceServer {
	if m == nil {
		m = metrics.NewMetrics()
	}
	return &OperationServiceServer{db: db, customer: customer, supplier: supplier, metrics: m}
}

// SendToRefill отправляет картридж на заправку
func (s *OperationServiceServer) SendToRefill(ctx context.Context, req *proto.SendToRefillRequest) (*proto.Cartridge, error) {
	slog.Info("Отправка на заправку", "cartridge_id", req.CartridgeId, "comment", req.Comment)

	// Проверяем отмену контекста
	if err := ctx.Err(); err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationSendToRefill, metrics.OpStatusFailed)
		return nil, status.Error(codes.DeadlineExceeded, "запрос отменён")
	}

	// Валидация комментария
	if len(req.Comment) > 500 {
		s.metrics.RecordCartridgeOperation(metrics.OperationSendToRefill, metrics.OpStatusFailed)
		return nil, status.Error(codes.InvalidArgument, "error.comment_too_long")
	}

	cartridge, err := getCartridgeByID(s.db, req.CartridgeId)
	if err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationSendToRefill, metrics.OpStatusFailed)
		return nil, err
	}

	// Проверяем валидность перехода
	if err := cartridge.CanSendToRefill(); err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationSendToRefill, metrics.OpStatusFailed)
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}

	// Compare-and-set keeps simultaneous send requests from both succeeding.
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.Cartridge{}).
			Where("id = ? AND status = ?", cartridge.ID, models.CartridgeStatusInUse).
			Update("status", models.CartridgeStatusRefilling)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return status.Error(codes.FailedPrecondition, "error.state_changed")
		}

		// Создаем транзакцию операции
		transaction := models.Transaction{
			ID:          uuid.New().String(),
			CartridgeID: cartridge.ID,
			Type:        models.OperationTypeSendToRefill,
			Timestamp:   time.Now().UTC(),
			Comment:     req.Comment,
		}
		return tx.Create(&transaction).Error
	})

	if err != nil {
		if grpcStatus, ok := status.FromError(err); ok && grpcStatus.Code() == codes.FailedPrecondition {
			return nil, err
		}
		return nil, status.Error(codes.Internal, "error.send_failed")
	}

	cartridge.Status = models.CartridgeStatusRefilling
	s.metrics.RecordCartridgeOperation(metrics.OperationSendToRefill, metrics.OpStatusSuccess)
	s.metrics.RecordCartridgeStateTransition(metrics.StatusInUse, metrics.StatusRefilling)
	return toProtoCartridge(cartridge), nil
}

// ReceiveFromRefill принимает картридж с заправки
func (s *OperationServiceServer) ReceiveFromRefill(ctx context.Context, req *proto.ReceiveFromRefillRequest) (*proto.Cartridge, error) {
	slog.Info("Прием с заправки", "cartridge_id", req.CartridgeId, "comment", req.Comment)

	// Проверяем отмену контекста
	if err := ctx.Err(); err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationReceiveFromRefill, metrics.OpStatusFailed)
		return nil, status.Error(codes.DeadlineExceeded, "запрос отменён")
	}

	// Валидация комментария
	if len(req.Comment) > 500 {
		s.metrics.RecordCartridgeOperation(metrics.OperationReceiveFromRefill, metrics.OpStatusFailed)
		return nil, status.Error(codes.InvalidArgument, "error.comment_too_long")
	}

	cartridge, err := getCartridgeByID(s.db, req.CartridgeId)
	if err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationReceiveFromRefill, metrics.OpStatusFailed)
		return nil, err
	}

	// Проверяем валидность перехода
	if err := cartridge.CanReceiveFromRefill(); err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationReceiveFromRefill, metrics.OpStatusFailed)
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}

	var duration time.Duration
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Обновляем статус и инкрементируем счетчик заправок
		updates := map[string]interface{}{
			"status":        models.CartridgeStatusInUse,
			"total_refills": gorm.Expr("total_refills + 1"),
		}
		if err := tx.Model(&cartridge).Updates(updates).Error; err != nil {
			return err
		}

		// Создаем транзакцию операции
		transaction := models.Transaction{
			ID:          uuid.New().String(),
			CartridgeID: cartridge.ID,
			Type:        models.OperationTypeReceiveFromRefill,
			Timestamp:   time.Now().UTC(),
			Comment:     req.Comment,
		}
		if err := tx.Create(&transaction).Error; err != nil {
			return err
		}
		// После записи SQLite удерживает блокировку до commit. Следующий цикл
		// ещё не начался, а предыдущий приём исключает повторный учёт отправки.
		var previous models.Transaction
		if err := tx.Where("cartridge_id = ? AND id <> ? AND type IN ?", cartridge.ID, transaction.ID,
			[]models.OperationType{models.OperationTypeSendToRefill, models.OperationTypeReceiveFromRefill}).
			Order("timestamp DESC, rowid DESC").Take(&previous).Error; err == nil && previous.Type == models.OperationTypeSendToRefill {
			duration = transaction.Timestamp.Sub(previous.Timestamp)
		}
		return nil
	})

	if err != nil {
		return nil, status.Error(codes.Internal, "error.receive_failed")
	}

	s.metrics.RecordCartridgeRefill()
	s.metrics.RecordCartridgeOperation(metrics.OperationReceiveFromRefill, metrics.OpStatusSuccess)
	s.metrics.RecordCartridgeStateTransition(metrics.StatusRefilling, metrics.StatusInUse)
	if duration > 0 {
		s.metrics.RecordCartridgeRefillDuration(duration.Seconds())
	}

	// Перечитываем картридж для получения актуального счетчика
	var updatedCartridge models.Cartridge
	if err := s.db.WithContext(ctx).First(&updatedCartridge, "id = ?", req.CartridgeId).Error; err != nil {
		return nil, status.Error(codes.Internal, "error.internal")
	}

	return toProtoCartridge(&updatedCartridge), nil
}

// RetireCartridge утилизирует картридж
func (s *OperationServiceServer) RetireCartridge(ctx context.Context, req *proto.RetireCartridgeRequest) (*proto.Cartridge, error) {
	slog.Info("Утилизация картриджа", "cartridge_id", req.CartridgeId, "comment", req.Comment)

	// Проверяем отмену контекста
	if err := ctx.Err(); err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationRetirement, metrics.OpStatusFailed)
		return nil, status.Error(codes.DeadlineExceeded, "запрос отменён")
	}

	// Валидация комментария
	if len(req.Comment) > 500 {
		s.metrics.RecordCartridgeOperation(metrics.OperationRetirement, metrics.OpStatusFailed)
		return nil, status.Error(codes.InvalidArgument, "error.comment_too_long")
	}

	cartridge, err := getCartridgeByID(s.db, req.CartridgeId)
	if err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationRetirement, metrics.OpStatusFailed)
		return nil, err
	}

	oldStatus := metrics.StatusInUse
	if cartridge.Status == models.CartridgeStatusRefilling {
		oldStatus = metrics.StatusRefilling
	}

	// Проверяем валидность перехода
	if err := cartridge.CanRetire(); err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationRetirement, metrics.OpStatusFailed)
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}

	now := time.Now()

	// Транзакция БД
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Обновляем статус и дату утилизации
		updates := map[string]interface{}{
			"status":     models.CartridgeStatusRetired,
			"retired_at": now,
		}
		if err := tx.Model(&cartridge).Updates(updates).Error; err != nil {
			return err
		}

		// Создаем транзакцию операции
		transaction := models.Transaction{
			ID:          uuid.New().String(),
			CartridgeID: cartridge.ID,
			Type:        models.OperationTypeRetirement,
			Timestamp:   now,
			Comment:     req.Comment,
		}
		return tx.Create(&transaction).Error
	})

	if err != nil {
		return nil, status.Error(codes.Internal, "error.retire_failed")
	}

	cartridge.Status = models.CartridgeStatusRetired
	cartridge.RetiredAt = &now
	s.metrics.RecordCartridgeOperation(metrics.OperationRetirement, metrics.OpStatusSuccess)
	s.metrics.RecordCartridgeStateTransition(oldStatus, metrics.StatusRetired)
	return toProtoCartridge(cartridge), nil
}

// GetCartridgeHistory возвращает историю операций картриджа
func (s *OperationServiceServer) GetCartridgeHistory(ctx context.Context, req *proto.GetCartridgeHistoryRequest) (*proto.GetCartridgeHistoryResponse, error) {
	var transactions []models.Transaction
	result := s.db.WithContext(ctx).Where("cartridge_id = ?", req.CartridgeId).Order("timestamp DESC").Find(&transactions)

	if result.Error != nil {
		return nil, status.Error(codes.Internal, "error.history_failed")
	}

	protoTransactions := make([]*proto.Transaction, len(transactions))
	for i, t := range transactions {
		protoTransactions[i] = toProtoTransaction(&t)
	}

	return &proto.GetCartridgeHistoryResponse{
		Transactions: protoTransactions,
	}, nil
}

// GenerateAct генерирует акт выдачи картриджей на заправку
func (s *OperationServiceServer) GenerateAct(ctx context.Context, req *proto.GenerateActRequest) (*wrapperspb.BytesValue, error) {
	var cartridges []models.Cartridge
	var ids []string

	if len(req.CartridgeIds) == 0 {
		// Генерируем акт для всех картриджей, которые сейчас находятся на заправке
		if err := s.db.WithContext(ctx).Where("status = ?", models.CartridgeStatusRefilling).Find(&cartridges).Error; err != nil {
			return nil, status.Error(codes.Internal, "error.internal")
		}
		if len(cartridges) == 0 {
			return nil, status.Error(codes.NotFound, "error.act_not_found")
		}
		ids = make([]string, len(cartridges))
		for i, c := range cartridges {
			ids[i] = c.ID
		}
	} else {
		ids = req.CartridgeIds
		if err := s.db.WithContext(ctx).Where("id IN ?", ids).Find(&cartridges).Error; err != nil {
			return nil, status.Error(codes.Internal, "error.internal")
		}
		if len(cartridges) != len(ids) {
			return nil, status.Error(codes.NotFound, "error.act_not_all_found")
		}
	}

	slog.Info("Генерация акта выдачи", "cartridge_count", len(ids))

	var latestSend models.Transaction
	if err := s.db.WithContext(ctx).Where("cartridge_id IN ? AND type = ?", ids, models.OperationTypeSendToRefill).
		Order("timestamp DESC").First(&latestSend).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, status.Error(codes.NotFound, "error.act_no_send_records")
		}
		return nil, status.Error(codes.Internal, "error.act_date_failed")
	}

	lang := i18n.GetLanguageFromContext(ctx)
	content := generateActHTML(cartridges, latestSend.Timestamp.Format("02.01.2006"), s.customer, s.supplier, lang)

	return &wrapperspb.BytesValue{Value: []byte(content)}, nil
}

// toProtoTransaction конвертирует модель транзакции в proto сообщение
func toProtoTransaction(t *models.Transaction) *proto.Transaction {
	return &proto.Transaction{
		Id:          t.ID,
		CartridgeId: t.CartridgeID,
		Type:        toProtoOperationType(t.Type),
		Timestamp:   timestamppb.New(t.Timestamp),
		Comment:     t.Comment,
	}
}

// toProtoOperationType конвертирует тип операции модели в proto тип
func toProtoOperationType(t models.OperationType) proto.OperationType {
	switch t {
	case models.OperationTypeRegistration:
		return proto.OperationType_OPERATION_TYPE_REGISTRATION
	case models.OperationTypeSendToRefill:
		return proto.OperationType_OPERATION_TYPE_SEND_TO_REFILL
	case models.OperationTypeReceiveFromRefill:
		return proto.OperationType_OPERATION_TYPE_RECEIVE_FROM_REFILL
	case models.OperationTypeRetirement:
		return proto.OperationType_OPERATION_TYPE_RETIREMENT
	default:
		return proto.OperationType_OPERATION_TYPE_UNSPECIFIED
	}
}

// AnalyticsServiceServer реализует сервис аналитики
type AnalyticsServiceServer struct {
	proto.UnimplementedAnalyticsServiceServer
	db *gorm.DB
}

// NewAnalyticsServiceServer создает новый сервис аналитики
func NewAnalyticsServiceServer(db *gorm.DB, _ *metrics.Metrics) *AnalyticsServiceServer {
	return &AnalyticsServiceServer{db: db}
}

// GetRefillsStats возвращает статистику заправок за период
func (s *AnalyticsServiceServer) GetRefillsStats(ctx context.Context, req *proto.RefillsStatsRequest) (*proto.RefillsStatsResponse, error) {
	var count int64
	var uniqueCartridges int64

	startTime := req.PeriodStart.AsTime().UTC()
	endTime := req.PeriodEnd.AsTime().UTC()

	// Считаем количество операций приема с заправки
	countQuery := s.db.WithContext(ctx).Model(&models.Transaction{}).
		Where("type = ? AND timestamp BETWEEN ? AND ?",
			models.OperationTypeReceiveFromRefill, startTime, endTime)
	if err := countQuery.Count(&count).Error; err != nil {
		return nil, status.Error(codes.Internal, "error.stats_failed")
	}

	// Считаем уникальные картриджи
	distinctQuery := s.db.WithContext(ctx).Model(&models.Transaction{}).
		Distinct("cartridge_id").
		Where("type = ? AND timestamp BETWEEN ? AND ?",
			models.OperationTypeReceiveFromRefill, startTime, endTime)
	if err := distinctQuery.Count(&uniqueCartridges).Error; err != nil {
		return nil, status.Error(codes.Internal, "error.stats_failed")
	}

	slog.Info("Получение статистики заправок",
		"total_refills", count,
		"unique_cartridges", uniqueCartridges,
		"period_start", startTime,
		"period_end", endTime)

	totalRefills, ok := safeInt32FromInt64(count)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}
	uniqueCount, ok := safeInt32FromInt64(uniqueCartridges)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}

	return &proto.RefillsStatsResponse{
		TotalRefills:     totalRefills,
		UniqueCartridges: uniqueCount,
	}, nil
}

// GetGlobalStats возвращает общую статистику
func (s *AnalyticsServiceServer) GetGlobalStats(ctx context.Context, req *proto.GlobalStatsRequest) (*proto.GlobalStatsResponse, error) {
	var totalCartridges, inUse, refilling, retired int64
	var totalRefillsAllTime int32

	if err := s.db.WithContext(ctx).Model(&models.Cartridge{}).Count(&totalCartridges).Error; err != nil {
		return nil, status.Error(codes.Internal, "error.stats_failed")
	}
	if err := s.db.WithContext(ctx).Model(&models.Cartridge{}).Where("status = ?", models.CartridgeStatusInUse).Count(&inUse).Error; err != nil {
		return nil, status.Error(codes.Internal, "error.stats_failed")
	}
	if err := s.db.WithContext(ctx).Model(&models.Cartridge{}).Where("status = ?", models.CartridgeStatusRefilling).Count(&refilling).Error; err != nil {
		return nil, status.Error(codes.Internal, "error.stats_failed")
	}
	if err := s.db.WithContext(ctx).Model(&models.Cartridge{}).Where("status = ?", models.CartridgeStatusRetired).Count(&retired).Error; err != nil {
		return nil, status.Error(codes.Internal, "error.stats_failed")
	}

	var totalRefills int64
	if err := s.db.WithContext(ctx).Model(&models.Cartridge{}).Select("COALESCE(SUM(total_refills), 0)").Scan(&totalRefills).Error; err != nil {
		return nil, status.Error(codes.Internal, "error.stats_failed")
	}
	if totalRefills > int64(^uint32(0)>>1) || totalRefills < 0 {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}
	totalRefillsAllTime = int32(totalRefills)

	totalCartridges32, ok := safeInt32FromInt64(totalCartridges)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}
	inUse32, ok := safeInt32FromInt64(inUse)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}
	refilling32, ok := safeInt32FromInt64(refilling)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}
	retired32, ok := safeInt32FromInt64(retired)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}

	return &proto.GlobalStatsResponse{
		TotalCartridges:     totalCartridges32,
		InUse:               inUse32,
		Refilling:           refilling32,
		Retired:             retired32,
		TotalRefillsAllTime: totalRefillsAllTime,
	}, nil
}

// ExportRefillsStats экспортирует статистику заправок в CSV или TXT формате
func (s *AnalyticsServiceServer) ExportRefillsStats(ctx context.Context, req *proto.ExportRefillsStatsRequest) (*wrapperspb.BytesValue, error) {
	startTime := req.PeriodStart.AsTime().UTC()
	endTime := req.PeriodEnd.AsTime().UTC()
	format := strings.ToLower(req.Format)
	if format == "" {
		format = "csv"
	}

	slog.Info("Экспорт статистики заправок", "format", format, "period_start", startTime, "period_end", endTime)

	// Получаем транзакции заправок за период
	var transactions []models.Transaction
	query := s.db.WithContext(ctx).Where("type = ? AND timestamp BETWEEN ? AND ?",
		models.OperationTypeReceiveFromRefill, startTime, endTime).
		Order("timestamp ASC").
		Find(&transactions)

	if query.Error != nil {
		return nil, status.Error(codes.Internal, "error.export_failed")
	}

	// Агрегируем данные по картриджам
	// Считаем заправки за период по каждому картриджу
	cartridgeRefills := make(map[string]*CartridgeStats)
	for _, t := range transactions {
		if _, exists := cartridgeRefills[t.CartridgeID]; !exists {
			cartridgeRefills[t.CartridgeID] = &CartridgeStats{
				CartridgeID: t.CartridgeID,
			}
		}
		cartridgeRefills[t.CartridgeID].RefillsInPeriod++
	}

	// Получаем модели и общее количество заправок одним запросом.
	ids := make([]string, 0, len(cartridgeRefills))
	for id := range cartridgeRefills {
		ids = append(ids, id)
	}
	var cartridges []models.Cartridge
	if err := s.db.WithContext(ctx).Where("id IN ?", ids).Find(&cartridges).Error; err != nil {
		return nil, status.Error(codes.Internal, "error.internal")
	}
	cartridgeByID := make(map[string]models.Cartridge, len(cartridges))
	for _, cartridge := range cartridges {
		cartridgeByID[cartridge.ID] = cartridge
	}
	for id, stats := range cartridgeRefills {
		if cartridge, ok := cartridgeByID[id]; ok {
			stats.Model = cartridge.Model
			stats.TotalRefills = cartridge.TotalRefills
			stats.Retired = cartridge.Status == models.CartridgeStatusRetired
		}
	}

	statsSlice := make([]CartridgeStats, 0, len(cartridgeRefills))
	for _, stats := range cartridgeRefills {
		statsSlice = append(statsSlice, *stats)
	}

	// Генерируем контент в зависимости от формата
	var content []byte
	if format == "csv" {
		content = s.exportRefillsCSV(ctx, transactions, statsSlice, startTime, endTime)
	} else {
		content = s.exportRefillsTXT(ctx, transactions, statsSlice, startTime, endTime)
	}

	return &wrapperspb.BytesValue{Value: content}, nil
}

// exportRefillsCSV экспортирует данные в CSV формате
func (s *AnalyticsServiceServer) exportRefillsCSV(ctx context.Context, _ []models.Transaction, statsSlice []CartridgeStats, startTime, endTime time.Time) []byte {
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	writer.Comma = ';' // Используем точку с запятой для совместимости с Excel

	period := i18n.T(ctx, "export.header.period", nil)
	status := i18n.T(ctx, "export.header.status", nil)
	noData := i18n.T(ctx, "export.header.no_data", nil)

	if len(statsSlice) == 0 {
		if err := writeCSVHeader(writer, []string{period, status}); err != nil {
			return []byte{}
		}
		if err := writeCSVRow(writer, []string{fmt.Sprintf("за период %s - %s", startTime.Format("2006-01-02"), endTime.Format("2006-01-02")), noData}); err != nil {
			return []byte{}
		}
		writer.Flush()
		return buf.Bytes()
	}

	// === Таблица: Статистика по картриджам ===
	no := i18n.T(ctx, "export.header.no", nil)
	cartridgeID := i18n.T(ctx, "export.header.cartridge_id", nil)
	model := i18n.T(ctx, "export.header.model", nil)
	refillsPeriod := i18n.T(ctx, "export.header.refills_period", nil)
	refillsTotal := i18n.T(ctx, "export.header.refills_total", nil)
	retired := i18n.T(ctx, "export.header.retired", nil)
	total := i18n.T(ctx, "export.header.total", nil)

	if err := writeCSVHeader(writer, []string{no, cartridgeID, model, refillsPeriod, refillsTotal, retired}); err != nil {
		return []byte{}
	}

	retiredCount := 0
	for i, stats := range statsSlice {
		retiredValue := ""
		if stats.Retired {
			retiredValue = i18n.T(ctx, "export.header.yes", nil)
			retiredCount++
		}

		if err := writeCSVRow(writer, []string{
			fmt.Sprintf("%d", i+1),
			stats.CartridgeID,
			stats.Model,
			fmt.Sprintf("%d", stats.RefillsInPeriod),
			fmt.Sprintf("%d", stats.TotalRefills),
			retiredValue,
		}); err != nil {
			return []byte{}
		}
	}

	if err := writeCSVRow(writer, []string{"", "", total, "", "", fmt.Sprintf("%d", retiredCount)}); err != nil {
		return []byte{}
	}

	writer.Flush()
	return buf.Bytes()
}

// exportRefillsTXT экспортирует данные в текстовом формате
func (s *AnalyticsServiceServer) exportRefillsTXT(ctx context.Context, transactions []models.Transaction, statsSlice []CartridgeStats, startTime, endTime time.Time) []byte {
	var buf bytes.Buffer

	title := i18n.T(ctx, "export.refills.success", nil)
	writeTXTHeader(&buf, title, "==============================")

	noData := i18n.T(ctx, "export.header.no_data", nil)
	if len(statsSlice) == 0 {
		periodStart := startTime.Format("2006-01-02")
		periodEnd := endTime.Format("2006-01-02")
		fmt.Fprintf(&buf, "%s - %s %s\n\n", periodStart, periodEnd, noData)
		return buf.Bytes()
	}

	if len(transactions) > 0 {
		fmt.Fprintf(&buf, "Период: %s - %s\n\n",
			transactions[0].Timestamp.Format("2006-01-02"),
			transactions[len(transactions)-1].Timestamp.Format("2006-01-02"))
	}

	buf.WriteString("\n")

	// === Таблица: Статистика по картриджам ===
	no := i18n.T(ctx, "export.header.no", nil)
	cartridgeID := i18n.T(ctx, "export.header.cartridge_id", nil)
	model := i18n.T(ctx, "export.header.model", nil)
	refillsPeriod := i18n.T(ctx, "export.header.refills_period", nil)
	refillsTotal := i18n.T(ctx, "export.header.refills_total", nil)
	retired := i18n.T(ctx, "export.header.retired", nil)

	fmt.Fprintf(&buf, "%-6s %-25s %-20s %-20s %-15s %s\n", no, cartridgeID, model, refillsPeriod, refillsTotal, retired)
	buf.WriteString(strings.Repeat("-", 110))
	buf.WriteByte('\n')

	totalPeriod := 0
	totalAll := 0
	retiredCount := 0

	for i, stats := range statsSlice {
		retiredValue := ""
		if stats.Retired {
			retiredValue = i18n.T(ctx, "export.header.yes", nil)
			retiredCount++
		}

		writeTXTTableRow(&buf, "%-6d %-25s %-20s %-20d %-15d %s\n",
			i+1,
			stats.CartridgeID,
			stats.Model,
			stats.RefillsInPeriod,
			stats.TotalRefills,
			retiredValue)
		totalPeriod += stats.RefillsInPeriod
		totalAll += stats.TotalRefills
	}

	buf.WriteString(strings.Repeat("-", 110))
	buf.WriteByte('\n')
	totalLabel := i18n.T(ctx, "export.header.total", nil)
	writeTXTFooter(&buf, "==============================", fmt.Sprintf("%s: %d, %s: %d, %s: %d, %s: %d",
		totalLabel, len(statsSlice),
		i18n.T(ctx, "export.header.refills_period", nil), totalPeriod,
		i18n.T(ctx, "export.header.refills_total", nil), totalAll,
		i18n.T(ctx, "export.header.retired", nil), retiredCount))

	return buf.Bytes()
}

// ExportCartridgeHistory экспортирует историю картриджа в CSV или TXT формате
func (s *OperationServiceServer) ExportCartridgeHistory(ctx context.Context, req *proto.ExportCartridgeHistoryRequest) (*wrapperspb.BytesValue, error) {
	format := strings.ToLower(req.Format)
	if format == "" {
		format = "csv"
	}

	slog.Info("Экспорт истории картриджа", "cartridge_id", req.CartridgeId, "format", format)

	// Получаем историю
	var transactions []models.Transaction
	result := s.db.WithContext(ctx).Where("cartridge_id = ?", req.CartridgeId).Order("timestamp ASC").Find(&transactions)

	if result.Error != nil {
		return nil, status.Error(codes.Internal, "error.history_failed")
	}

	// Генерируем контент
	var content []byte
	if format == "csv" {
		content = s.exportHistoryCSV(ctx, transactions)
	} else {
		content = s.exportHistoryTXT(ctx, transactions, req.CartridgeId)
	}

	return &wrapperspb.BytesValue{Value: content}, nil
}

// exportHistoryCSV экспортирует историю в CSV формате
func (s *OperationServiceServer) exportHistoryCSV(ctx context.Context, transactions []models.Transaction) []byte {
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	writer.Comma = ';'

	txID := i18n.T(ctx, "export.history.transaction_id", nil)
	opType := i18n.T(ctx, "export.history.operation_type", nil)
	date := i18n.T(ctx, "export.history.date", nil)
	comment := i18n.T(ctx, "export.history.comment", nil)

	if err := writeCSVHeader(writer, []string{txID, opType, date, comment}); err != nil {
		return []byte{}
	}

	for _, t := range transactions {
		if err := writeCSVRow(writer, []string{
			t.ID,
			string(t.Type),
			t.Timestamp.Format("2006-01-02 15:04:05"),
			t.Comment,
		}); err != nil {
			return []byte{}
		}
	}

	writer.Flush()
	return buf.Bytes()
}

// exportHistoryTXT экспортирует историю в текстовом формате
func (s *OperationServiceServer) exportHistoryTXT(ctx context.Context, transactions []models.Transaction, cartridgeID string) []byte {
	var buf bytes.Buffer

	title := i18n.T(ctx, "export.history.title", nil)
	writeTXTHeader(&buf, title, "===========================")
	cartridgeIDLabel := i18n.T(ctx, "export.history.cartridge_id_label", nil)
	fmt.Fprintf(&buf, "%s: %s\n\n", cartridgeIDLabel, cartridgeID)

	txID := i18n.T(ctx, "export.history.transaction_id", nil)
	opType := i18n.T(ctx, "export.history.operation_type", nil)
	date := i18n.T(ctx, "export.history.date", nil)
	comment := i18n.T(ctx, "export.history.comment", nil)

	writeTXTTableHeader(&buf, "%-40s %-25s %-25s %s\n", txID, opType, date, comment)
	buf.WriteString(strings.Repeat("-", 110))
	buf.WriteByte('\n')

	for _, t := range transactions {
		comment := t.Comment
		if len(comment) > 25 {
			comment = comment[:25] + "..."
		}
		writeTXTTableRow(&buf, "%-40s %-25s %-25s %s\n", t.ID, string(t.Type), t.Timestamp.Format("2006-01-02 15:04:05"), comment)
	}

	totalLabel := i18n.T(ctx, "export.header.total", nil)
	writeTXTFooter(&buf, "===========================", fmt.Sprintf("%s: %d", totalLabel, len(transactions)))

	return buf.Bytes()
}

// HealthServiceServer реализует сервис health check
type HealthServiceServer struct {
	proto.UnimplementedHealthServiceServer
}

// NewHealthServiceServer создает новый сервис health check
func NewHealthServiceServer() *HealthServiceServer {
	return &HealthServiceServer{}
}

// Check выполняет проверку здоровья сервиса
func (s *HealthServiceServer) Check(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	slog.Debug("Health check passed")
	return &emptypb.Empty{}, nil
}

// ModelServiceServer реализует сервис управления моделями картриджей
type ModelServiceServer struct {
	proto.UnimplementedModelServiceServer
	db *gorm.DB
}

// NewModelServiceServer создает новый сервис управления моделями
func NewModelServiceServer(db *gorm.DB) *ModelServiceServer {
	return &ModelServiceServer{db: db}
}

// ListModels возвращает список моделей картриджей
func (s *ModelServiceServer) ListModels(ctx context.Context, req *proto.ListModelsRequest) (*proto.ListModelsResponse, error) {
	var cartridgeModels []models.CartridgeModel
	var total int64

	query := s.db.WithContext(ctx).Model(&models.CartridgeModel{})

	// Поиск по названию
	if req.Search != "" {
		query = query.Where("name LIKE ?", "%"+req.Search+"%")
	}

	// Общее количество
	if err := query.Count(&total).Error; err != nil {
		return nil, status.Errorf(codes.Internal, "ошибка при подсчете моделей: %v", err)
	}

	// Пагинация
	offset, limit := calculatePagination(req.Page, req.PageSize)

	// Сортировка по популярности
	result := query.Order("usage_count DESC, name ASC").Offset(offset).Limit(limit).Find(&cartridgeModels)
	if result.Error != nil {
		return nil, status.Errorf(codes.Internal, "ошибка при получении списка моделей: %v", result.Error)
	}

	protoModels := make([]*proto.ModelItem, len(cartridgeModels))
	for i, m := range cartridgeModels {
		protoModels[i] = toProtoModelItem(&m)
	}

	totalCount, ok := safeInt32FromInt64(total)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}

	return &proto.ListModelsResponse{
		Models:     protoModels,
		TotalCount: totalCount,
	}, nil
}

// UpsertModel создает или обновляет модель картриджа
func (s *ModelServiceServer) UpsertModel(ctx context.Context, req *proto.UpsertModelRequest) (*proto.ModelItem, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, status.Errorf(codes.InvalidArgument, "название модели обязательно")
	}

	slog.Info("Upsert модели картриджа", "name", name)

	var model models.CartridgeModel

	// Пытаемся найти существующую модель
	result := s.db.WithContext(ctx).Where("name = ?", name).First(&model)

	if result.Error == gorm.ErrRecordNotFound {
		// Создаем новую модель
		now := time.Now()
		model = models.CartridgeModel{
			Name:       name,
			UsageCount: 0,
			LastUsedAt: now,
			CreatedAt:  now,
		}

		if err := s.db.WithContext(ctx).Create(&model).Error; err != nil {
			return nil, status.Errorf(codes.Internal, "ошибка при создании модели: %v", err)
		}

		slog.Info("Создана новая модель картриджа", "id", model.ID, "name", name)
	} else if result.Error != nil {
		return nil, status.Errorf(codes.Internal, "ошибка при поиске модели: %v", result.Error)
	}
	// Если модель найдена - возвращаем существующую

	return toProtoModelItem(&model), nil
}

// toProtoModelItem конвертирует модель БД в proto сообщение
func toProtoModelItem(m *models.CartridgeModel) *proto.ModelItem {
	usageCount, ok := safeInt32FromInt(m.UsageCount)
	if !ok {
		usageCount = int32(maxProtoInt32)
	}

	modelID := uint32(0)
	if m.ID <= uint(^uint32(0)) {
		modelID = uint32(m.ID)
	}

	return &proto.ModelItem{
		Id:         modelID,
		Name:       m.Name,
		UsageCount: usageCount,
		LastUsedAt: timestamppb.New(m.LastUsedAt),
		CreatedAt:  timestamppb.New(m.CreatedAt),
	}
}
