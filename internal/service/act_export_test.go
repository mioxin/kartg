package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestGenerateActSelectionErrors(t *testing.T) {
	db := setupTestDB(t)
	require.NoError(t, db.Create(&[]models.Cartridge{{ID: "A"}, {ID: "B"}}).Error)
	svc := NewOperationServiceServer(repository.New(db), testCustomer, testSupplier, nil)
	for _, tc := range []struct {
		name string
		ids  []string
		key  string
	}{
		{"none refilling", nil, "error.act_not_found"},
		{"missing", []string{"missing"}, "error.act_not_all_found"},
		{"duplicate", []string{"A", "A"}, "error.act_not_all_found"},
		{"partial match", []string{"A", "missing"}, "error.act_not_all_found"},
		{"no sends", []string{"A", "B"}, "error.act_no_send_records"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := svc.GenerateAct(t.Context(), &proto.GenerateActRequest{CartridgeIds: tc.ids})
			require.Nil(t, resp)
			require.Equal(t, codes.NotFound, status.Code(err))
			require.Equal(t, tc.key, status.Convert(err).Message())
		})
	}
}

func TestGenerateActHTML(t *testing.T) {
	db := setupTestDB(t)
	const model = `Модель <X> & "Y"`
	require.NoError(t, db.Create(&[]models.Cartridge{
		{ID: "A<&>", Model: model, Status: models.CartridgeStatusRefilling},
		{ID: "B", Model: model, Status: models.CartridgeStatusRefilling},
		{ID: "other", Model: "Excluded"},
	}).Error)
	day := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	require.NoError(t, db.Create(&[]models.Transaction{
		{ID: "send-a", CartridgeID: "A<&>", Type: models.OperationTypeSendToRefill, Timestamp: day},
		{ID: "send-b", CartridgeID: "B", Type: models.OperationTypeSendToRefill, Timestamp: day.AddDate(0, 0, 1)},
		{ID: "receive", CartridgeID: "B", Sequence: 1, Type: models.OperationTypeReceiveFromRefill, Timestamp: day.AddDate(0, 0, 2)},
		{ID: "unrelated", CartridgeID: "other", Type: models.OperationTypeSendToRefill, Timestamp: day.AddDate(0, 0, 3)},
	}).Error)
	svc := NewOperationServiceServer(repository.New(db), "<customer>", "A & B", nil)
	t.Run("only selected cartridges", func(t *testing.T) {
		resp, err := svc.GenerateAct(t.Context(), &proto.GenerateActRequest{CartridgeIds: []string{"A<&>"}})
		require.NoError(t, err)
		body := string(resp.Value)
		require.Contains(t, body, "</b> 01.01.2025</p>")
		require.NotContains(t, body, "<td>B</td>")
		require.Equal(t, 1, strings.Count(body, "<tr><td>"))
	})
	for _, tc := range []struct {
		lang                    i18n.Language
		ids                     []string
		title, total, breakdown string
	}{
		{i18n.RU, nil, "Акт выдачи картриджей на заправку", "Итого выдано 2 картриджей", "картриджей типа Модель &lt;X&gt; &amp; &#34;Y&#34; - 2 шт."},
		{i18n.EN, []string{"B", "A<&>"}, "Act of Issuance of Cartridges for Refill", "Total issued 2 cartridges", "cartridges of type Модель &lt;X&gt; &amp; &#34;Y&#34; - 2 pcs."},
	} {
		t.Run(string(tc.lang), func(t *testing.T) {
			ctx := context.WithValue(t.Context(), i18n.LanguageKey, tc.lang)
			resp, err := svc.GenerateAct(ctx, &proto.GenerateActRequest{CartridgeIds: tc.ids})
			require.NoError(t, err)
			body := string(resp.Value)
			require.Contains(t, body, `<html lang="`+string(tc.lang)+`">`)
			require.Contains(t, body, "<h1>"+tc.title+"</h1>")
			require.Contains(t, body, tc.total)
			require.Contains(t, body, "</b> 02.01.2025</p>")
			require.NotContains(t, body, "Excluded")
			require.Equal(t, 2, strings.Count(body, "<tr><td>"))
			require.Contains(t, body, "&lt;customer&gt;")
			require.Contains(t, body, "A &amp; B")
			require.Contains(t, body, "<td>A&lt;&amp;&gt;</td>")
			require.Contains(t, body, "<td>B</td>")
			require.Equal(t, 2, strings.Count(body, "<td>Модель &lt;X&gt; &amp; &#34;Y&#34;</td>"))
			require.Contains(t, body, tc.breakdown)
			require.NotContains(t, body, model)
		})
	}
}

func TestHistoryExportContent(t *testing.T) {
	db := setupTestDB(t)
	require.NoError(t, db.Create(&[]models.Cartridge{{ID: "H<&>"}, {ID: "other"}}).Error)
	day := time.Date(2025, 2, 3, 4, 5, 6, 0, time.UTC)
	const comment = "Тест, \"X\";\n<&>"
	long := strings.Repeat("Я", 26)
	require.NoError(t, db.Create(&[]models.Transaction{
		{ID: "second", CartridgeID: "H<&>", Sequence: 2, Type: models.OperationTypeReceiveFromRefill, Timestamp: day.Add(time.Hour), Comment: long},
		{ID: "first", CartridgeID: "H<&>", Sequence: 1, Type: models.OperationTypeSendToRefill, Timestamp: day, Comment: comment},
		{ID: "excluded", CartridgeID: "other", Type: models.OperationTypeRegistration, Timestamp: day},
	}).Error)
	svc := NewOperationServiceServer(repository.New(db), testCustomer, testSupplier, nil)
	for _, tc := range []struct {
		lang             i18n.Language
		header           []string
		title, id, total string
	}{
		{i18n.RU, []string{"ID транзакции", "Тип операции", "Дата", "Комментарий"}, "История операций картриджа", "ID картриджа", "Итого"},
		{i18n.EN, []string{"Transaction ID", "Operation type", "Date", "Comment"}, "History of cartridge operations", "Cartridge ID", "Total"},
	} {
		t.Run(string(tc.lang), func(t *testing.T) {
			ctx := context.WithValue(t.Context(), i18n.LanguageKey, tc.lang)
			resp, err := svc.ExportCartridgeHistory(ctx, &proto.ExportCartridgeHistoryRequest{CartridgeId: "H<&>", Format: "csv"})
			require.NoError(t, err)
			reader := csv.NewReader(bytes.NewReader(resp.Value))
			reader.Comma = ';'
			rows, err := reader.ReadAll()
			require.NoError(t, err)
			require.Equal(t, [][]string{
				tc.header,
				{"first", "SendToRefill", "2025-02-03 04:05:06", comment},
				{"second", "ReceiveFromRefill", "2025-02-03 05:05:06", long},
			}, rows)

			resp, err = svc.ExportCartridgeHistory(ctx, &proto.ExportCartridgeHistoryRequest{CartridgeId: "H<&>", Format: "txt"})
			require.NoError(t, err)
			require.True(t, utf8.Valid(resp.Value), "TXT must preserve UTF-8")
			body := string(resp.Value)
			require.Contains(t, body, tc.title)
			require.Contains(t, body, tc.id+": H<&>")
			require.Contains(t, body, tc.total+": 2")
			require.NotContains(t, body, "excluded")
			first, second, found := strings.Cut(body, "second")
			require.True(t, found)
			for _, field := range []string{"first", "SendToRefill", "2025-02-03 04:05:06", comment} {
				require.Contains(t, first, field)
			}
			for _, field := range []string{"ReceiveFromRefill", "2025-02-03 05:05:06", strings.Repeat("Я", 25) + "..."} {
				require.Contains(t, second, field)
			}
		})
	}
}
