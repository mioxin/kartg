package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/database"
	"github.com/mioxin/kartg/internal/gateway"
	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/mioxin/kartg/internal/service"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type transportUsers struct {
	service.UserRepository
	failList atomic.Bool
}

const listFailure = "synthetic storage detail"

func (r *transportUsers) ListUsers(ctx context.Context) ([]models.User, error) {
	if r.failList.Load() {
		return nil, errors.New(listFailure)
	}
	return r.UserRepository.ListUsers(ctx)
}

// Revoke sessions between the service read and delete to force a stale version.
func (r *transportUsers) DeleteUser(ctx context.Context, user models.User) error {
	if err := r.RevokeSessions(ctx, user.ID); err != nil {
		return err
	}
	return r.UserRepository.DeleteUser(ctx, user)
}

func TestTransport(t *testing.T) {
	t.Setenv("KARTG_ENV", "production")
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
	authRepo := &transportUsers{UserRepository: repo}
	proto.RegisterAuthServiceServer(server, service.NewAuthServiceServer(service.AuthConfig{Users: authRepo, JWTSecret: cfg.JWTSecret, TokenHours: 1}))
	proto.RegisterAnalyticsServiceServer(server, service.NewAnalyticsServiceServer(repo, m))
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

	request := func(t *testing.T, token, method, path, body string, want int) []byte {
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
	request(t, "", http.MethodGet, "/cartridges/A", "", http.StatusUnauthorized)
	var login struct{ Token string }
	require.NoError(t, json.Unmarshal(request(t, "", http.MethodPost, "/auth/login", `{"username":"admin","password":"`+password+`"}`, http.StatusOK), &login))
	require.NotEmpty(t, login.Token)
	token := login.Token
	auth := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
	t.Run("Users", func(t *testing.T) {
		client := proto.NewAuthServiceClient(conn)
		admin, err := repo.UserByName(ctx, "admin")
		require.NoError(t, err)
		const path = "/admin/users"
		checkError := func(err error, code codes.Code, key string, data []byte) {
			t.Helper()
			require.Equal(t, code, status.Code(err))
			require.Equal(t, key, status.Convert(err).Message())
			var body struct {
				Code    int32
				Message string
			}
			require.NoError(t, json.Unmarshal(data, &body))
			require.Equal(t, int32(code), body.Code)
			require.Equal(t, key, body.Message)
		}
		_, err = client.ListUsers(ctx, &proto.ListUsersRequest{})
		checkError(err, codes.Unauthenticated, "auth.token_missing", request(t, "", http.MethodGet, path, "", http.StatusUnauthorized))
		for _, role := range []string{models.RoleUser, models.RoleAnalyst} {
			user := models.User{Username: "test_" + role, Role: role, Password: admin.Password}
			require.NoError(t, repo.CreateUser(ctx, &user))
			session, err := client.Login(ctx, &proto.LoginRequest{Username: user.Username, Password: password})
			require.NoError(t, err)
			actor := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+session.Token)
			_, err = client.ListUsers(actor, &proto.ListUsersRequest{})
			checkError(err, codes.PermissionDenied, "auth.permission_denied_admin", request(t, session.Token, http.MethodGet, path, "", http.StatusForbidden))
			if role == models.RoleUser {
				require.NoError(t, repo.SetUserDisabled(ctx, user, true))
			} else {
				require.NoError(t, repo.DeleteUser(ctx, user))
			}
			_, err = client.ListUsers(actor, &proto.ListUsersRequest{})
			checkError(err, codes.Unauthenticated, "auth.invalid_token", request(t, session.Token, http.MethodGet, path, "", http.StatusUnauthorized))
		}
		list, err := client.ListUsers(auth, &proto.ListUsersRequest{})
		require.NoError(t, err)
		require.Len(t, list.Users, 2)
		require.Equal(t, "admin", list.Users[0].Username)
		target := list.Users[1]
		require.Equal(t, "test_user", target.Username)
		require.True(t, target.Disabled)
		data := request(t, token, http.MethodGet, path, "", http.StatusOK)
		var users struct {
			Users []struct {
				Username string
				Disabled bool
			}
		}
		require.NoError(t, json.Unmarshal(data, &users))
		require.Len(t, users.Users, 2)
		require.Equal(t, "admin", users.Users[0].Username)
		require.Equal(t, target.Username, users.Users[1].Username)
		require.True(t, users.Users[1].Disabled)
		for _, secret := range []string{password, admin.Password} {
			require.NotContains(t, string(data), secret)
			require.NotContains(t, list.String(), secret)
		}
		_, err = client.DeleteManagedUser(auth, &proto.DeleteManagedUserRequest{Id: target.Id})
		checkError(err, codes.Aborted, "auth.account_changed", request(t, token, http.MethodDelete, fmt.Sprintf("%s/%d", path, target.Id), "", http.StatusConflict))

		authRepo.failList.Store(true)
		defer authRepo.failList.Store(false)
		_, err = client.ListUsers(auth, &proto.ListUsersRequest{})
		data = request(t, token, http.MethodGet, path, "", http.StatusInternalServerError)
		checkError(err, codes.Internal, "error_internal", data)
		require.NotContains(t, status.Convert(err).Proto().String(), listFailure)
		require.NotContains(t, string(data), listFailure)
	})

	t.Run("EndOfDay", func(t *testing.T) {
		midnight := time.Date(2024, time.March, 1, 0, 0, 0, 0, time.UTC)
		for id, at := range map[string]time.Time{"last-refill": midnight.Add(-time.Nanosecond), "next-refill": midnight} {
			require.NoError(t, db.WithContext(ctx).Create(&models.Cartridge{ID: id, Model: "HP", Status: models.CartridgeStatusInUse, TotalRefills: 1, CreatedAt: at}).Error)
			require.NoError(t, db.WithContext(ctx).Create(&models.Transaction{ID: id, CartridgeID: id, Sequence: 1, Type: models.OperationTypeReceiveFromRefill, Timestamp: at}).Error)
		}
		data := request(t, token, http.MethodGet, "/export/refills?period_start=2024-02-29&period_end=2024-02-29", "", http.StatusOK)
		require.Contains(t, string(data), "last-refill")
		require.NotContains(t, string(data), "next-refill")

		data = request(t, token, http.MethodGet, "/export/refills?period_start=2024-03-01&period_end=2024-02-29", "", http.StatusOK)
		require.Equal(t, "Период;Статус\nза период 2024-03-01 - 2024-02-29;данных нет\n", string(data))
	})

	t.Run("CartridgeLifecycle", func(t *testing.T) {
		rest := func(method, path, body string, want int) []byte {
			t.Helper()
			return request(t, token, method, path, body, want)
		}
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
	})
}
