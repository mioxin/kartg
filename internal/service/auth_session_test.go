package service

import (
	"context"
	"testing"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestChangePasswordRejectsTemporaryPasswordAndRevokesOldSession(t *testing.T) {
	db := setupTestDB(t)
	service := NewAuthServiceServer(AuthConfig{Users: repository.New(db), JWTSecret: "test-secret"})
	hash, err := bcrypt.GenerateFromPassword([]byte("temporary-password"), bcrypt.DefaultCost)
	require.NoError(t, err)
	user := models.User{Username: "temp-user", Password: string(hash), Role: "user", PasswordChangeRequired: true}
	require.NoError(t, db.Create(&user).Error)
	oldToken, err := service.generateToken(user)
	require.NoError(t, err)
	ctx := context.WithValue(context.Background(), userKey, user.ID)

	_, err = service.ChangePassword(ctx, &proto.ChangePasswordRequest{
		OldPassword: "temporary-password",
		NewPassword: "temporary-password",
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	var unchanged models.User
	require.NoError(t, db.First(&unchanged, user.ID).Error)
	require.True(t, unchanged.PasswordChangeRequired)
	require.EqualValues(t, 0, unchanged.PasswordVersion)

	response, err := service.ChangePassword(ctx, &proto.ChangePasswordRequest{
		OldPassword: "temporary-password",
		NewPassword: "permanent-password",
	})
	require.NoError(t, err)
	require.NotEmpty(t, response.Token)
	require.NotNil(t, response.User)
	require.False(t, response.User.PasswordChangeRequired)
	require.EqualValues(t, 1, response.User.Id)

	interceptor := AuthInterceptor(service.jwtSecret, repository.New(db))
	call := func(token string) error {
		requestCtx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
		_, callErr := interceptor(requestCtx, nil, &grpc.UnaryServerInfo{FullMethod: "/kartg.api.AuthService/GetCurrentUser"}, func(context.Context, any) (any, error) {
			return "ok", nil
		})
		return callErr
	}
	require.Equal(t, codes.Unauthenticated, status.Code(call(oldToken)))
	require.NoError(t, call(response.Token))
}

func TestAdminUserManagementProtectsAdminAccountsAndRevokesSessions(t *testing.T) {
	db := setupTestDB(t)
	service := NewAuthServiceServer(AuthConfig{Users: repository.New(db), JWTSecret: "test-secret"})
	admin := models.User{Username: "admin", Role: "admin"}
	otherAdmin := models.User{Username: "other-admin", Role: "admin"}
	user := models.User{Username: "managed", Role: "user", Password: "hash"}
	require.NoError(t, db.Create(&admin).Error)
	require.NoError(t, db.Create(&otherAdmin).Error)
	require.NoError(t, db.Create(&user).Error)
	adminCtx := context.WithValue(context.Background(), userKey, admin.ID)

	_, err := service.SetUserDisabled(adminCtx, &proto.SetUserDisabledRequest{Id: int32(otherAdmin.ID), Disabled: true})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	_, err = service.DeleteManagedUser(adminCtx, &proto.DeleteManagedUserRequest{Id: int32(otherAdmin.ID)})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))

	oldToken, err := service.generateToken(user)
	require.NoError(t, err)
	_, err = service.SetUserDisabled(adminCtx, &proto.SetUserDisabledRequest{Id: int32(user.ID), Disabled: true})
	require.NoError(t, err)
	var blocked models.User
	require.NoError(t, db.First(&blocked, user.ID).Error)
	blockedVersion := blocked.PasswordVersion
	_, err = service.SetUserDisabled(adminCtx, &proto.SetUserDisabledRequest{Id: int32(user.ID), Disabled: true})
	require.NoError(t, err)
	require.NoError(t, db.First(&blocked, user.ID).Error)
	require.Equal(t, blockedVersion, blocked.PasswordVersion)
	_, err = service.SetUserDisabled(adminCtx, &proto.SetUserDisabledRequest{Id: int32(user.ID), Disabled: false})
	require.NoError(t, err)

	interceptor := AuthInterceptor(service.jwtSecret, repository.New(db))
	requestCtx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+oldToken))
	_, err = interceptor(requestCtx, nil, &grpc.UnaryServerInfo{FullMethod: "/kartg.api.AuthService/GetCurrentUser"}, func(context.Context, any) (any, error) {
		return "ok", nil
	})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestTemporaryPasswordSessionAllowsOnlyPasswordChangeAndCurrentUser(t *testing.T) {
	db := setupTestDB(t)
	service := NewAuthServiceServer(AuthConfig{Users: repository.New(db), JWTSecret: "test-secret"})
	hash, err := bcrypt.GenerateFromPassword([]byte("temporary-password"), bcrypt.DefaultCost)
	require.NoError(t, err)
	user := models.User{Username: "first-login", Password: string(hash), Role: "user", PasswordChangeRequired: true}
	require.NoError(t, db.Create(&user).Error)
	token, err := service.generateToken(user)
	require.NoError(t, err)
	interceptor := AuthInterceptor(service.jwtSecret, repository.New(db))

	call := func(method string) error {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
		_, callErr := interceptor(ctx, nil, &grpc.UnaryServerInfo{FullMethod: method}, func(context.Context, any) (any, error) {
			return "ok", nil
		})
		return callErr
	}
	require.NoError(t, call("/kartg.api.AuthService/GetCurrentUser"))
	require.NoError(t, call("/kartg.api.AuthService/ChangePassword"))
	require.Equal(t, codes.FailedPrecondition, status.Code(call("/kartg.api.CartridgeService/ListCartridges")))
}

type stateReaderFunc func(context.Context, uint) (models.User, error)

func (read stateReaderFunc) UserState(ctx context.Context, id uint) (models.User, error) {
	return read(ctx, id)
}

func TestAuthInterceptorUsesRequestContextAndSingleSnapshot(t *testing.T) {
	auth := NewAuthServiceServer(AuthConfig{JWTSecret: "test-secret"})
	user := models.User{ID: 17, Role: models.RoleUser, PasswordVersion: 3}
	token, err := auth.generateToken(user)
	require.NoError(t, err)
	ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("authorization", "Bearer "+token))
	reads := 0
	users := stateReaderFunc(func(got context.Context, id uint) (models.User, error) {
		reads++
		require.Equal(t, ctx, got)
		require.Equal(t, user.ID, id)
		return user, nil
	})
	intercept := AuthInterceptor(auth.jwtSecret, users)
	info := &grpc.UnaryServerInfo{FullMethod: proto.AuthService_GetCurrentUser_FullMethodName}
	handler := func(ctx context.Context, _ any) (any, error) {
		return ctx.Value(userKey), nil
	}
	got, err := intercept(ctx, nil, info, handler)
	require.NoError(t, err)
	require.Equal(t, user.ID, got)
	require.Equal(t, 1, reads)
	user.Disabled = true
	_, err = intercept(ctx, nil, info, handler)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	require.Equal(t, "auth.account_unavailable", status.Convert(err).Message())
}

func TestUserRepositoryRejectsStaleWritesAndPreservesDeletedNames(t *testing.T) {
	ctx := t.Context()
	users := repository.New(setupTestDB(t))
	user := models.User{Username: "reserved", Role: models.RoleUser, Password: "synthetic"}
	require.NoError(t, users.CreateUser(ctx, &user))
	require.NoError(t, users.RevokeSessions(ctx, user.ID))
	require.ErrorIs(t, users.ChangePassword(ctx, user, "new"), models.ErrConflict)
	require.ErrorIs(t, users.SetUserDisabled(ctx, user, true), models.ErrConflict)
	require.ErrorIs(t, users.DeleteUser(ctx, user), models.ErrConflict)
	state, err := users.UserState(ctx, user.ID)
	require.NoError(t, err)
	require.Empty(t, state.Password)
	require.Equal(t, 1, state.PasswordVersion)
	require.NoError(t, users.DeleteUser(ctx, state))
	_, err = users.UserState(ctx, user.ID)
	require.ErrorIs(t, err, models.ErrNotFound)
	deleted, err := users.LookupIncludingDeleted(ctx, user.Username)
	require.NoError(t, err)
	require.True(t, deleted.DeletedAt.Valid)
	require.ErrorIs(t, users.CreateUser(ctx, &models.User{Username: user.Username}), models.ErrDuplicate)
}

func TestRegisterUserReservedName(t *testing.T) {
	db := setupTestDB(t)
	repo := repository.New(db)
	auth := NewAuthServiceServer(AuthConfig{Users: repo, JWTSecret: "test-secret"})
	admin := models.User{Username: "admin", Role: models.RoleAdmin}
	user := models.User{Username: "reserved", Role: models.RoleUser}
	require.NoError(t, repo.CreateUser(t.Context(), &admin))
	require.NoError(t, repo.CreateUser(t.Context(), &user))
	ctx := context.WithValue(t.Context(), userKey, admin.ID)
	req := &proto.RegisterUserRequest{Username: user.Username, Password: "Synthetic-Test-123!"}
	_, err := auth.RegisterUser(ctx, req)
	require.Equal(t, codes.AlreadyExists, status.Code(err))
	require.NoError(t, repo.DeleteUser(ctx, user))
	_, err = auth.RegisterUser(ctx, req)
	require.Equal(t, codes.Internal, status.Code(err))
	require.Equal(t, "error.registration_failed", status.Convert(err).Message())
}
