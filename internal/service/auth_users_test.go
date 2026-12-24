package service

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func requireAccountError(t *testing.T, err error, code codes.Code, key string) {
	t.Helper()
	require.Equal(t, code, status.Code(err))
	require.Equal(t, key, status.Convert(err).Message())
	localizer, err := i18n.NewLocalizer()
	require.NoError(t, err)
	ru := localizer.Localize(i18n.RU, key, nil)
	en := localizer.Localize(i18n.EN, key, nil)
	require.NotEmpty(t, ru, key)
	require.NotEmpty(t, en, key)
	require.NotEqual(t, "translation_not_available", ru, key)
	require.NotEqual(t, ru, en, key)
}

func TestAccountWriteError(t *testing.T) {
	db := setupTestDB(t)
	users := repository.New(db)
	user := models.User{Username: "stale", Role: models.RoleUser}
	require.NoError(t, users.CreateUser(t.Context(), &user))
	require.NoError(t, users.RevokeSessions(t.Context(), user.ID))
	err := users.DeleteUser(t.Context(), user)
	require.ErrorIs(t, err, models.ErrConflict)
	requireAccountError(t, accountWriteError(fmt.Errorf("delete: %w", err)), codes.Aborted, "auth.account_changed")
	requireAccountError(t, accountWriteError(errors.New("storage failed")), codes.Internal, "error_internal")
}

type unavailableUserList struct{ UserRepository }

func (unavailableUserList) ListUsers(context.Context) ([]models.User, error) {
	return nil, errors.New("storage failed")
}

func TestListUsers(t *testing.T) {
	db := setupTestDB(t)
	users := repository.New(db)
	service := NewAuthServiceServer(AuthConfig{Users: users, JWTSecret: "test-secret"})
	admin := models.User{Username: "admin", Role: models.RoleAdmin, Password: "private-hash"}
	user := models.User{Username: "user", Role: models.RoleUser, FullName: "Test User", Password: "private-password", PasswordChangeRequired: true}
	analyst := models.User{Username: "analyst", Role: models.RoleAnalyst}
	blocked := models.User{Username: "blocked", Role: models.RoleAdmin, Disabled: true}
	deleted := models.User{Username: "deleted", Role: models.RoleAdmin}
	for _, account := range []*models.User{&admin, &user, &analyst, &blocked, &deleted} {
		require.NoError(t, users.CreateUser(t.Context(), account))
	}
	require.NoError(t, users.DeleteUser(t.Context(), deleted))
	ctx := context.WithValue(t.Context(), userKey, admin.ID)
	response, err := service.ListUsers(ctx, &proto.ListUsersRequest{})
	require.NoError(t, err)
	require.Equal(t, []*proto.UserInfo{
		{Id: int32(admin.ID), Username: "admin", Role: "admin"},
		{Id: int32(user.ID), Username: "user", FullName: "Test User", Role: "user", PasswordChangeRequired: true},
		{Id: int32(analyst.ID), Username: "analyst", Role: "analyst"},
		{Id: int32(blocked.ID), Username: "blocked", Role: "admin", Disabled: true},
	}, response.Users)
	require.NotContains(t, response.String(), admin.Password)
	require.NotContains(t, response.String(), user.Password)
	for _, actor := range []models.User{user, analyst, blocked, deleted} {
		t.Run(actor.Username, func(t *testing.T) {
			got, err := service.ListUsers(context.WithValue(t.Context(), userKey, actor.ID), &proto.ListUsersRequest{})
			require.Nil(t, got)
			if actor.ID == deleted.ID {
				requireAccountError(t, err, codes.Unauthenticated, "auth.unauthorized")
				return
			}
			requireAccountError(t, err, codes.PermissionDenied, "auth.permission_denied_admin")
		})
	}
	got, err := service.ListUsers(t.Context(), &proto.ListUsersRequest{})
	require.Nil(t, got)
	requireAccountError(t, err, codes.Unauthenticated, "auth.unauthorized")
	unavailable := NewAuthServiceServer(AuthConfig{Users: unavailableUserList{users}, JWTSecret: "test-secret"})
	got, err = unavailable.ListUsers(ctx, &proto.ListUsersRequest{})
	require.Nil(t, got)
	requireAccountError(t, err, codes.Internal, "error_internal")
}
