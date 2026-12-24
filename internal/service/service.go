package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
)

// CartridgeStats содержит статистику заправок по картриджу
type CartridgeStats struct {
	CartridgeID     string
	Model           string
	RefillsInPeriod int
	TotalRefills    int
	Retired         bool
}

func cartridgeError(err error) error {
	if errors.Is(err, models.ErrNotFound) {
		return status.Error(codes.NotFound, "cartridge_not_found")
	}
	return status.Error(codes.Internal, "error.internal")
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

	cartridge, err := s.repo.Register(ctx, req.Id, req.Model)
	if err != nil {
		return nil, status.Error(codes.Internal, "error.registration_failed")
	}
	s.metrics.RecordCartridgeRegistration()
	return toProtoCartridge(cartridge), nil
}

// GetCartridge получает информацию о картридже
func (s *CartridgeServiceServer) GetCartridge(ctx context.Context, req *proto.GetCartridgeRequest) (*proto.Cartridge, error) {
	cartridge, err := s.repo.FindByID(ctx, req.Id)
	if err != nil {
		return nil, cartridgeError(err)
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

	offset, limit := calculatePagination(req.Page, req.PageSize)
	sortField := models.CartridgeSortFieldCreatedAt
	switch req.SortField {
	case proto.CartridgeSortField_CARTRIDGE_SORT_FIELD_UNSPECIFIED,
		proto.CartridgeSortField_CARTRIDGE_SORT_FIELD_CREATED_AT:
	case proto.CartridgeSortField_CARTRIDGE_SORT_FIELD_ID:
		sortField = models.CartridgeSortFieldID
	case proto.CartridgeSortField_CARTRIDGE_SORT_FIELD_MODEL:
		sortField = models.CartridgeSortFieldModel
	case proto.CartridgeSortField_CARTRIDGE_SORT_FIELD_STATUS:
		sortField = models.CartridgeSortFieldStatus
	case proto.CartridgeSortField_CARTRIDGE_SORT_FIELD_TOTAL_REFILLS:
		sortField = models.CartridgeSortFieldTotalRefills
	default:
		return nil, status.Error(codes.InvalidArgument, "error.invalid_argument")
	}

	sortDesc := true
	switch req.SortDirection {
	case proto.CartridgeSortDirection_CARTRIDGE_SORT_DIRECTION_UNSPECIFIED,
		proto.CartridgeSortDirection_CARTRIDGE_SORT_DIRECTION_DESCENDING:
	case proto.CartridgeSortDirection_CARTRIDGE_SORT_DIRECTION_ASCENDING:
		sortDesc = false
	default:
		return nil, status.Error(codes.InvalidArgument, "error.invalid_argument")
	}

	cartridges, total, err := s.repo.List(ctx, req.Search, cartridgeStatus, offset, limit, sortField, sortDesc)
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
	repo     OperationRepository
	customer string
	supplier string
	metrics  *metrics.Metrics
}

// NewOperationServiceServer создает новый сервис операций
func NewOperationServiceServer(repo OperationRepository, customer, supplier string, m *metrics.Metrics) *OperationServiceServer {
	if m == nil {
		m = metrics.NewMetrics()
	}
	return &OperationServiceServer{repo: repo, customer: customer, supplier: supplier, metrics: m}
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

	cartridge, err := s.repo.FindByID(ctx, req.CartridgeId)
	if err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationSendToRefill, metrics.OpStatusFailed)
		return nil, cartridgeError(err)
	}

	// Проверяем валидность перехода
	if err := cartridge.CanSendToRefill(); err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationSendToRefill, metrics.OpStatusFailed)
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}

	now := time.Now().UTC()
	_, err = s.repo.ApplyOperation(ctx, models.CartridgeStatusInUse, models.CartridgeStatusRefilling, cartridge.TotalRefills, models.Transaction{
		CartridgeID: cartridge.ID, Type: models.OperationTypeSendToRefill, Timestamp: now, Comment: req.Comment,
	})
	if errors.Is(err, models.ErrConflict) {
		return nil, status.Error(codes.FailedPrecondition, "error.state_changed")
	}
	if err != nil {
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

	cartridge, err := s.repo.FindByID(ctx, req.CartridgeId)
	if err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationReceiveFromRefill, metrics.OpStatusFailed)
		return nil, cartridgeError(err)
	}

	// Проверяем валидность перехода
	if err := cartridge.CanReceiveFromRefill(); err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationReceiveFromRefill, metrics.OpStatusFailed)
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}

	now := time.Now().UTC()
	duration, err := s.repo.ApplyOperation(ctx, cartridge.Status, models.CartridgeStatusInUse, cartridge.TotalRefills, models.Transaction{
		CartridgeID: cartridge.ID, Type: models.OperationTypeReceiveFromRefill, Timestamp: now, Comment: req.Comment,
	})
	if errors.Is(err, models.ErrConflict) {
		return nil, status.Error(codes.FailedPrecondition, "error.state_changed")
	}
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
	updated, err := s.repo.FindByID(ctx, req.CartridgeId)
	if err != nil {
		return nil, status.Error(codes.Internal, "error.internal")
	}
	return toProtoCartridge(updated), nil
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

	cartridge, err := s.repo.FindByID(ctx, req.CartridgeId)
	if err != nil {
		s.metrics.RecordCartridgeOperation(metrics.OperationRetirement, metrics.OpStatusFailed)
		return nil, cartridgeError(err)
	}

	oldStatus := metrics.StatusInUse
	if cartridge.Status == models.CartridgeStatusRefilling {
		oldStatus = metrics.StatusRefilling
	}

	// Проверяем валидность перехода
	if err := cartridge.CanRetire(); err != nil {
		if cartridge.Status == models.CartridgeStatusRetired {
			s.metrics.RecordCartridgeOperation(metrics.OperationRetirement, metrics.OpStatusFailed)
		}
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}

	now := time.Now().UTC()
	_, err = s.repo.ApplyOperation(ctx, cartridge.Status, models.CartridgeStatusRetired, cartridge.TotalRefills, models.Transaction{
		CartridgeID: cartridge.ID, Type: models.OperationTypeRetirement, Timestamp: now, Comment: req.Comment,
	})
	if errors.Is(err, models.ErrConflict) {
		return nil, status.Error(codes.FailedPrecondition, "error.state_changed")
	}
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
	transactions, err := s.repo.History(ctx, req.CartridgeId, true)
	if err != nil {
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
	var err error
	var ids []string

	if len(req.CartridgeIds) == 0 {
		// Генерируем акт для всех картриджей, которые сейчас находятся на заправке
		if cartridges, err = s.repo.RefillingCartridges(ctx); err != nil {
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
		if cartridges, err = s.repo.CartridgesByID(ctx, ids); err != nil {
			return nil, status.Error(codes.Internal, "error.internal")
		}
		if len(cartridges) != len(ids) {
			return nil, status.Error(codes.NotFound, "error.act_not_all_found")
		}
	}

	slog.Info("Генерация акта выдачи", "cartridge_count", len(ids))

	latestSend, err := s.repo.LatestSend(ctx, ids)
	if err != nil {
		if errors.Is(err, models.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "error.act_no_send_records")
		}
		return nil, status.Error(codes.Internal, "error.act_date_failed")
	}

	lang := i18n.GetLanguageFromContext(ctx)
	content := generateActHTML(cartridges, latestSend.Format("02.01.2006"), s.customer, s.supplier, lang)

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
	repo AnalyticsRepository
}

// NewAnalyticsServiceServer создает новый сервис аналитики
func NewAnalyticsServiceServer(repo AnalyticsRepository, _ *metrics.Metrics) *AnalyticsServiceServer {
	return &AnalyticsServiceServer{repo: repo}
}

// GetRefillsStats возвращает статистику заправок за период
func (s *AnalyticsServiceServer) GetRefillsStats(ctx context.Context, req *proto.RefillsStatsRequest) (*proto.RefillsStatsResponse, error) {
	startTime := req.PeriodStart.AsTime().UTC()
	endTime := req.PeriodEnd.AsTime().UTC()

	count, uniqueCartridges, err := s.repo.RefillCounts(ctx, startTime, endTime)
	if err != nil {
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
	stats, err := s.repo.GlobalStats(ctx)
	if err != nil {
		return nil, status.Error(codes.Internal, "error.stats_failed")
	}
	totalRefillsAllTime, ok := safeInt32FromInt64(stats.Refills)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}
	totalCartridges32, ok := safeInt32FromInt64(stats.Total)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}
	inUse32, ok := safeInt32FromInt64(stats.InUse)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}
	refilling32, ok := safeInt32FromInt64(stats.Refilling)
	if !ok {
		return nil, status.Error(codes.OutOfRange, "error.out_of_range")
	}
	retired32, ok := safeInt32FromInt64(stats.Retired)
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
	transactions, err := s.repo.Refills(ctx, startTime, endTime)
	if err != nil {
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
	slices.Sort(ids)
	cartridges, err := s.repo.CartridgesByID(ctx, ids)
	if err != nil {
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
	for _, id := range ids {
		statsSlice = append(statsSlice, *cartridgeRefills[id])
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
		if err := writeCSVRow(writer, []string{fmt.Sprintf("%s %s - %s", i18n.T(ctx, "export.header.for_period", nil), startTime.Format("2006-01-02"), endTime.Format("2006-01-02")), noData}); err != nil {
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
		fmt.Fprintf(&buf, "%s: %s - %s\n\n", i18n.T(ctx, "export.header.period", nil),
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
	transactions, err := s.repo.History(ctx, req.CartridgeId, false)
	if err != nil {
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
		if chars := []rune(comment); len(chars) > 25 {
			comment = string(chars[:25]) + "..."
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
	repo ModelRepository
}

// NewModelServiceServer создает новый сервис управления моделями
func NewModelServiceServer(repo ModelRepository) *ModelServiceServer {
	return &ModelServiceServer{repo: repo}
}

// ListModels возвращает список моделей картриджей
func (s *ModelServiceServer) ListModels(ctx context.Context, req *proto.ListModelsRequest) (*proto.ListModelsResponse, error) {
	offset, limit := calculatePagination(req.Page, req.PageSize)
	cartridgeModels, total, err := s.repo.ListModels(ctx, req.Search, offset, limit)
	if err != nil {
		return nil, status.Error(codes.Internal, "ошибка при получении списка моделей")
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

	model, err := s.repo.UpsertModel(ctx, name)
	if err != nil {
		return nil, status.Error(codes.Internal, "ошибка при создании модели")
	}
	return toProtoModelItem(model), nil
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
