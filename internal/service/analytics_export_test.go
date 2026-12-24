package service

import (
	"context"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const refillModel = "Лазер, \"А\";\n<Б> & C"

func refillReportFixture(t *testing.T) (*AnalyticsServiceServer, time.Time, time.Time) {
	t.Helper()
	db := setupTestDB(t)
	start := time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(48 * time.Hour)
	require.NoError(t, db.Create(&[]models.Cartridge{
		{ID: "B", Model: "HP", TotalRefills: 4, Status: models.CartridgeStatusRetired},
		{ID: "A", Model: refillModel, TotalRefills: 7},
		{ID: "C", Model: "Deleted"},
		{ID: "D", Model: "Outside"},
	}).Error)

	receive := models.OperationTypeReceiveFromRefill
	events := []models.Transaction{
		{ID: "b1", CartridgeID: "B", Type: receive, Timestamp: start, Sequence: 1},
		{ID: "a1", CartridgeID: "A", Type: receive, Timestamp: start.Add(time.Hour), Sequence: 1},
		{ID: "send", CartridgeID: "A", Type: models.OperationTypeSendToRefill, Timestamp: start.Add(2 * time.Hour), Sequence: 2},
		{ID: "a2", CartridgeID: "A", Type: receive, Timestamp: end, Sequence: 3},
		{ID: "d1", CartridgeID: "D", Type: receive, Timestamp: start.Add(-time.Second), Sequence: 1},
		{ID: "d2", CartridgeID: "D", Type: receive, Timestamp: end.Add(time.Second), Sequence: 2},
		{ID: "c1", CartridgeID: "C", Type: receive, Timestamp: start, Sequence: 1},
	}
	require.NoError(t, db.Create(&events).Error)
	require.NoError(t, db.Delete(&models.Transaction{ID: "c1"}).Error)
	return NewAnalyticsServiceServer(repository.New(db), nil), start, end
}

func TestDistinctRefills(t *testing.T) {
	svc, start, end := refillReportFixture(t)
	stats, err := svc.GetRefillsStats(t.Context(), &proto.RefillsStatsRequest{
		PeriodStart: timestamppb.New(start), PeriodEnd: timestamppb.New(end),
	})
	require.NoError(t, err)
	require.Equal(t, int32(3), stats.TotalRefills)
	require.Equal(t, int32(2), stats.UniqueCartridges, "unique cartridges")
}

func TestRefillReports(t *testing.T) {
	svc, start, end := refillReportFixture(t)
	for _, tc := range []struct {
		lang                           i18n.Language
		header                         []string
		yes, total, title, summary     string
		period, status, prefix, noData string
	}{
		{
			lang:   i18n.RU,
			header: []string{"№ п/п", "ID картриджа", "Тип картриджа", "Заправок за период", "Заправок с начала регистрации", "Утилизирован"},
			yes:    "Да", total: "Итого", title: "Экспорт статистики заправок выполнен успешно",
			summary: "Итого: 2, Заправок за период: 3, Заправок с начала регистрации: 11, Утилизирован: 1",
			period:  "Период", status: "Статус", prefix: "за период", noData: "данных нет",
		},
		{
			lang:   i18n.EN,
			header: []string{"No.", "Cartridge ID", "Cartridge type", "Refills in period", "Total refills since registration", "Retired"},
			yes:    "Yes", total: "Total", title: "Export of refill statistics completed successfully",
			summary: "Total: 2, Refills in period: 3, Total refills since registration: 11, Retired: 1",
			period:  "Period", status: "Status", prefix: "for period", noData: "no data",
		},
	} {
		t.Run(string(tc.lang), func(t *testing.T) {
			ctx := context.WithValue(t.Context(), i18n.LanguageKey, tc.lang)
			export := func(t *testing.T, format string, from, to time.Time) string {
				t.Helper()
				report, err := svc.ExportRefillsStats(ctx, &proto.ExportRefillsStatsRequest{
					PeriodStart: timestamppb.New(from), PeriodEnd: timestamppb.New(to), Format: format,
				})
				require.NoError(t, err)
				return string(report.Value)
			}
			t.Run("CSV", func(t *testing.T) {
				require.Equal(t, [][]string{
					tc.header,
					{"1", "A", refillModel, "2", "7", ""},
					{"2", "B", "HP", "1", "4", tc.yes},
					{"", "", tc.total, "", "", "1"},
				}, refillCSVRows(t, export(t, "csv", start, end)))
			})
			t.Run("TXT", func(t *testing.T) {
				report := export(t, "txt", start, end)
				require.Contains(t, report, refillModel)
				require.Equal(t, strings.Fields(tc.title+" "+tc.period+": 2025-02-01 - 2025-02-03 "+
					strings.Join(tc.header, " ")+" 1 A "+refillModel+" 2 7 2 B HP 1 4 "+tc.yes+" "+tc.summary),
					refillTextFields(report))
			})
			from, to := end.Add(24*time.Hour), end.Add(48*time.Hour)
			t.Run("empty_CSV", func(t *testing.T) {
				require.Equal(t, [][]string{
					{tc.period, tc.status},
					{tc.prefix + " 2025-02-04 - 2025-02-05", tc.noData},
				}, refillCSVRows(t, export(t, "csv", from, to)))
			})
			t.Run("empty_TXT", func(t *testing.T) {
				require.Equal(t, strings.Fields(tc.title+" 2025-02-04 - 2025-02-05 "+tc.noData),
					refillTextFields(export(t, "txt", from, to)))
			})
		})
	}
}

func refillCSVRows(t *testing.T, report string) [][]string {
	t.Helper()
	reader := csv.NewReader(strings.NewReader(report))
	reader.Comma = ';'
	rows, err := reader.ReadAll()
	require.NoError(t, err)
	return rows
}

func refillTextFields(report string) []string {
	var fields []string
	for _, line := range strings.Split(report, "\n") {
		if strings.Trim(line, "=-") != "" {
			fields = append(fields, strings.Fields(line)...)
		}
	}
	return fields
}
