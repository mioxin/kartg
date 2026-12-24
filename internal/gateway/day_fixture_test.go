package gateway

import (
	"context"
	"encoding/csv"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/database"
	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/mioxin/kartg/internal/service"
)

var initGatewayTestLocalizer = sync.OnceValue(i18n.InitLocalizer)

func newRefillsDayFixture(t *testing.T, events map[string]time.Time) func(t *testing.T, day string) [][]string {
	t.Helper()
	require.NoError(t, initGatewayTestLocalizer())

	db, err := database.Open(database.Config{DBPath: filepath.Join(t.TempDir(), "refills.db")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close(db)) })
	require.NoError(t, database.Migrate(t.Context(), db))

	for id, timestamp := range events {
		cartridge := models.Cartridge{
			ID:           id,
			Model:        "Test cartridge",
			Status:       models.CartridgeStatusInUse,
			TotalRefills: 1,
			CreatedAt:    timestamp,
		}
		require.NoError(t, db.WithContext(t.Context()).Create(&cartridge).Error)
		event := models.Transaction{
			ID:          "refill-" + id,
			CartridgeID: id,
			Sequence:    1,
			Type:        models.OperationTypeReceiveFromRefill,
			Timestamp:   timestamp,
		}
		require.NoError(t, db.WithContext(t.Context()).Create(&event).Error)
	}

	server := grpc.NewServer()
	proto.RegisterAnalyticsServiceServer(server, service.NewAnalyticsServiceServer(repository.New(db), nil))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		if err := <-done; err != grpc.ErrServerStopped {
			require.NoError(t, err)
		}
	})

	gw, err := NewGateway(t.Context(), Config{GRPCAddress: listener.Addr().String()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, gw.Close()) })

	return func(t *testing.T, day string) [][]string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		query := url.Values{"period_start": {day}, "period_end": {day}}
		path := proto.APIPrefix + "/export/refills?" + query.Encode()
		recorder := httptest.NewRecorder()
		gw.ServeHTTP(recorder, httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, recorder.Code, "%s", recorder.Body.String())

		reader := csv.NewReader(recorder.Body)
		reader.Comma = ';'
		rows, err := reader.ReadAll()
		require.NoError(t, err)
		return rows
	}
}
