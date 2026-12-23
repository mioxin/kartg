package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/database"
	"github.com/mioxin/kartg/internal/gateway"
	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/metrics"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/mioxin/kartg/internal/service"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestTransportCartridgeLifecycle(t *testing.T) {
	require.NoError(t, i18n.InitLocalizer())
	cfg := &Config{DBPath: filepath.Join(t.TempDir(), "transport.db"), JWTSecret: strings.Repeat("x", 32)}
	m := metrics.NewMetrics()
	db, err := initDatabase(cfg, m)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close(db)) })
	repo := repository.New(db)
	const password = "Synthetic-Test-123!"
	require.NoError(t, initDefaultUsers(t.Context(), repo, password))

	unary, stream := grpcInterceptors(cfg, repo, m)
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(unary...), grpc.ChainStreamInterceptor(stream...))
	proto.RegisterAuthServiceServer(server, service.NewAuthServiceServer(service.AuthConfig{Users: repo, JWTSecret: cfg.JWTSecret, TokenHours: 1}))
	proto.RegisterCartridgeServiceServer(server, service.NewCartridgeServiceServer(repo, m))
	proto.RegisterOperationServiceServer(server, service.NewOperationServiceServer(repo, "", "", m))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() { server.Stop(); require.NoError(t, <-done) })

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	addr := listener.Addr().String()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	gw, err := gateway.NewGateway(ctx, gateway.Config{GRPCAddress: addr, Metrics: m, ReadinessCheck: database.Readiness(ctx, db)})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, gw.Close()) })
	httpServer := httptest.NewServer(gw)
	t.Cleanup(httpServer.Close)

	var token string
	rest := func(method, path, body string, want int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, httpServer.URL+proto.APIPrefix+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", httpServer.URL)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := httpServer.Client().Do(req)
		require.NoError(t, err)
		defer func() { require.NoError(t, resp.Body.Close()) }()
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, want, resp.StatusCode, "%s %s: %s", method, path, data)
		return data
	}

	carts := proto.NewCartridgeServiceClient(conn)
	get := &proto.GetCartridgeRequest{Id: "A"}
	_, err = carts.GetCartridge(ctx, get)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	rest(http.MethodGet, "/cartridges/A", "", http.StatusUnauthorized)
	var login struct{ Token string }
	require.NoError(t, json.Unmarshal(rest(http.MethodPost, "/auth/login", `{"username":"admin","password":"`+password+`"}`, http.StatusOK), &login))
	require.NotEmpty(t, login.Token)
	token = login.Token
	auth := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
	rest(http.MethodPost, "/cartridges", `{"id":"A","model":"HP"}`, http.StatusOK)
	cart, err := carts.GetCartridge(auth, get)
	require.NoError(t, err)
	require.Equal(t, "HP", cart.Model)
	require.Equal(t, proto.CartridgeStatus_CARTRIDGE_STATUS_IN_USE, cart.Status)

	ops := proto.NewOperationServiceClient(conn)
	send := &proto.SendToRefillRequest{CartridgeId: "A"}
	_, err = ops.SendToRefill(auth, send)
	require.NoError(t, err)
	var stored struct{ ID, Status string }
	require.NoError(t, json.Unmarshal(rest(http.MethodGet, "/cartridges/A", "", http.StatusOK), &stored))
	require.Equal(t, "A", stored.ID)
	require.Equal(t, proto.CartridgeStatus_CARTRIDGE_STATUS_REFILLING.String(), stored.Status)
	_, err = ops.SendToRefill(auth, send)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	rest(http.MethodPost, "/operations/send-to-refill", `{"cartridgeId":"A"}`, http.StatusBadRequest)
	rest(http.MethodPost, "/operations/receive-from-refill", `{"cartridgeId":"A"}`, http.StatusOK)
	cart, err = carts.GetCartridge(auth, get)
	require.NoError(t, err)
	require.Equal(t, proto.CartridgeStatus_CARTRIDGE_STATUS_IN_USE, cart.Status)
	require.EqualValues(t, 1, cart.TotalRefills)
	history, err := ops.GetCartridgeHistory(auth, &proto.GetCartridgeHistoryRequest{CartridgeId: "A"})
	require.NoError(t, err)
	require.Len(t, history.Transactions, 3)
}
