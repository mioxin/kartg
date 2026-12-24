package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/mioxin/kartg/api/proto"
)

type downloadClient struct {
	proto.AnalyticsServiceClient
	proto.OperationServiceClient
	refills *proto.ExportRefillsStatsRequest
	history *proto.ExportCartridgeHistoryRequest
	act     *proto.GenerateActRequest
	err     error
}

func (c *downloadClient) ExportRefillsStats(_ context.Context, req *proto.ExportRefillsStatsRequest, _ ...grpc.CallOption) (*wrapperspb.BytesValue, error) {
	c.refills = req
	return wrapperspb.Bytes([]byte("A;заправка\n")), c.err
}

func (c *downloadClient) ExportCartridgeHistory(_ context.Context, req *proto.ExportCartridgeHistoryRequest, _ ...grpc.CallOption) (*wrapperspb.BytesValue, error) {
	c.history = req
	return wrapperspb.Bytes([]byte("B;история\n")), c.err
}

func (c *downloadClient) GenerateAct(_ context.Context, req *proto.GenerateActRequest, _ ...grpc.CallOption) (*wrapperspb.BytesValue, error) {
	c.act = req
	return wrapperspb.Bytes([]byte("<p>Акт</p>")), c.err
}

func TestDownloadRoutes(t *testing.T) {
	require.NoError(t, initGatewayTestLocalizer())
	gw, err := NewGateway(t.Context(), Config{GRPCAddress: "127.0.0.1:1"})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, gw.Close()) })

	const (
		refills = proto.APIPrefix + "/export/refills"
		history = proto.APIPrefix + "/export/cartridge/B/history"
		act     = proto.APIPrefix + "/operations/generate-act"
		csv     = "text/csv; charset=utf-8"
		plain   = "text/plain; charset=utf-8"
	)
	call := func(t *testing.T, client *downloadClient, path, body, lang string) *httptest.ResponseRecorder {
		t.Helper()
		gw.clientPool.analyticsClient, gw.clientPool.operationClient = client, client
		method := http.MethodGet
		if path == act {
			method = http.MethodPost
		}
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		req.Header.Set("Accept-Language", lang)
		req.Header.Set("Origin", "http://"+req.Host)
		rec := httptest.NewRecorder()
		gw.ServeHTTP(rec, req)
		return rec
	}

	for _, tc := range []struct {
		name, path, body, format, contentType, filename, want, start string
	}{
		{"leap day", refills + "?period_start=2024-02-01&period_end=2024-02-29", "", "csv", csv, "refills_stats_20240201_20240229.csv", "A;заправка\n", "2024-02-01"},
		{"reverse range forwarded", refills + "?period_start=2024-03-01&period_end=2024-02-29&format=txt", "", "txt", plain, "refills_stats_20240301_20240229.txt", "A;заправка\n", "2024-03-01"},
		{"history", history, "", "csv", csv, "cartridge_B_history.csv", "B;история\n", ""},
		{"history explicit format", history + "?format=txt", "", "txt", plain, "cartridge_B_history.txt", "B;история\n", ""},
		{"act", act, `{"cartridge_ids":["A","B"]}`, "", "text/html; charset=utf-8", "", "<p>Акт</p>", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &downloadClient{}
			rec := call(t, client, tc.path, tc.body, "ru")
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, tc.contentType, rec.Header().Get("Content-Type"))
			require.Equal(t, strconv.Itoa(len(tc.want)), rec.Header().Get("Content-Length"))
			require.Equal(t, tc.want, rec.Body.String())
			if tc.filename == "" {
				require.Empty(t, rec.Header().Get("Content-Disposition"))
				require.Equal(t, []string{"A", "B"}, client.act.GetCartridgeIds())
				return
			}
			require.Equal(t, `attachment; filename="`+tc.filename+`"`, rec.Header().Get("Content-Disposition"))
			if strings.HasPrefix(tc.path, history) {
				require.Equal(t, "B", client.history.GetCartridgeId())
				require.Equal(t, tc.format, client.history.GetFormat())
				return
			}
			require.Equal(t, tc.format, client.refills.GetFormat())
			require.Equal(t, tc.start+"T00:00:00Z", client.refills.PeriodStart.AsTime().Format(time.RFC3339Nano))
			require.Equal(t, time.Date(2024, time.March, 1, 0, 0, 0, 0, time.UTC).Add(-time.Nanosecond), client.refills.PeriodEnd.AsTime())
		})
	}

	t.Run("empty range defaults to month through now", func(t *testing.T) {
		client := &downloadClient{}
		before := time.Now()
		rec := call(t, client, refills+"?period_start=&period_end=", "", "en")
		after := time.Now()
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "csv", client.refills.GetFormat())
		require.WithinRange(t, client.refills.PeriodEnd.AsTime(), before, after)
		month := func(now time.Time) time.Time {
			return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local).UTC()
		}
		require.Contains(t, []time.Time{month(before), month(after)}, client.refills.PeriodStart.AsTime())
	})

	for _, tc := range []struct {
		name, path, body, lang string
		err                    error
		code                   int
		want                   string
	}{
		{"invalid start", refills + "?period_start=2023-02-29", "", "ru", nil, 400, "Неверный запрос"},
		{"invalid end", refills + "?period_end=29-02-2024", "", "en", nil, 400, "Invalid request"},
		{"invalid JSON", act, "{", "en", nil, 400, "Invalid request"},
		{"refills failure", refills, "", "ru", status.Error(codes.Internal, "private"), 500, "Ошибка при экспорте"},
		{"history failure", history, "", "en", status.Error(codes.NotFound, "private"), 500, "Error during export"},
		{"invalid act", act, "{}", "ru", status.Error(codes.InvalidArgument, "error.invalid_request"), 400, "Неверный запрос"},
		{"missing act", act, "{}", "en", status.Error(codes.NotFound, "error.act_not_found"), 404, "No cartridges on refill for act generation"},
		{"conflict", act, "{}", "ru", status.Error(codes.FailedPrecondition, "error.invalid_request"), 409, "Неверный запрос"},
		{"internal", act, "{}", "en", status.Error(codes.Internal, "error.internal"), 500, "Internal server error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &downloadClient{err: tc.err}
			rec := call(t, client, tc.path, tc.body, tc.lang)
			require.Equal(t, tc.code, rec.Code)
			require.Equal(t, plain, rec.Header().Get("Content-Type"))
			require.Empty(t, rec.Header().Get("Content-Disposition"))
			require.Equal(t, tc.want+"\n", rec.Body.String())
			if tc.err == nil {
				require.Nil(t, client.refills)
				require.Nil(t, client.act)
			}
		})
	}
	for _, path := range []string{"/healthz", proto.APIPrefix + "/health"} {
		t.Run(path, func(t *testing.T) {
			rec := call(t, &downloadClient{}, path, "", "en")
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, "OK", rec.Body.String())
		})
	}
}
