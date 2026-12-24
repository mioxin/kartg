package service

import (
	"context"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
)

func TestLoginLimitExpires(t *testing.T) {
	auth := NewAuthServiceServer(AuthConfig{Users: repository.New(setupTestDB(t)), JWTSecret: "test-secret"})
	req := &proto.LoginRequest{Username: "missing"}
	fail := func(code codes.Code, key string) {
		t.Helper()
		response, err := auth.Login(t.Context(), req)
		require.Nil(t, response)
		require.Equal(t, code, status.Code(err))
		require.Equal(t, key, status.Convert(err).Message())
	}
	for range 5 {
		fail(codes.Unauthenticated, "auth.login.error")
	}
	fail(codes.ResourceExhausted, "auth.too_many_attempts")

	// Move the entire block into the past without sleeping or changing global time.
	attempt := auth.loginAttempts[req.Username]
	attempt.lastAttempt = attempt.lastAttempt.Add(-16 * time.Minute)
	attempt.blockedUntil = attempt.blockedUntil.Add(-16 * time.Minute)
	auth.loginAttempts[req.Username] = attempt
	for range 5 {
		fail(codes.Unauthenticated, "auth.login.error")
	}
	fail(codes.ResourceExhausted, "auth.too_many_attempts")
}

func TestExpiredAndRevokedJWT(t *testing.T) {
	users := repository.New(setupTestDB(t))
	auth := NewAuthServiceServer(AuthConfig{Users: users, JWTSecret: "test-secret"})
	user := models.User{Username: "session", Role: models.RoleUser}
	require.NoError(t, users.CreateUser(t.Context(), &user))
	token, err := auth.generateToken(user)
	require.NoError(t, err)
	claims, err := auth.ValidateToken(t.Context(), token)
	require.NoError(t, err)
	claims["exp"] = time.Now().Add(-time.Hour).Unix()
	expired, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(auth.jwtSecret)
	require.NoError(t, err)
	_, err = auth.ValidateToken(t.Context(), expired)
	require.ErrorIs(t, err, jwt.ErrTokenExpired)

	intercept := AuthInterceptor(auth.jwtSecret, users)
	reject := func(invalid string) {
		t.Helper()
		ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("authorization", "Bearer "+invalid))
		info := &grpc.UnaryServerInfo{FullMethod: proto.AuthService_GetCurrentUser_FullMethodName}
		_, err := intercept(ctx, nil, info, func(context.Context, any) (any, error) {
			t.Fatal("invalid JWT reached handler")
			return nil, nil
		})
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		require.Equal(t, "auth.invalid_token", status.Convert(err).Message())
	}
	reject(expired)

	ctx := context.WithValue(t.Context(), userKey, user.ID)
	_, err = auth.Logout(ctx, &emptypb.Empty{})
	require.NoError(t, err)
	_, err = auth.ValidateToken(t.Context(), token)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	require.Equal(t, "auth.token_revoked", status.Convert(err).Message())
	reject(token)
}

func TestAuthPolicyEveryRPC(t *testing.T) {
	const (
		public = iota
		signedIn
		operator
		admin
	)
	policy := map[string]int{
		"HealthService/Check":                     public,
		"AuthService/Login":                       public,
		"AuthService/GetCurrentUser":              signedIn,
		"AuthService/Logout":                      signedIn,
		"AuthService/ChangePassword":              signedIn,
		"AuthService/RegisterUser":                admin,
		"AuthService/ListUsers":                   admin,
		"AuthService/CreateManagedUser":           admin,
		"AuthService/SetUserDisabled":             admin,
		"AuthService/DeleteManagedUser":           admin,
		"ModelService/ListModels":                 signedIn,
		"ModelService/UpsertModel":                admin,
		"CartridgeService/RegisterCartridge":      operator,
		"CartridgeService/GetCartridge":           signedIn,
		"CartridgeService/ListCartridges":         signedIn,
		"OperationService/SendToRefill":           operator,
		"OperationService/ReceiveFromRefill":      operator,
		"OperationService/RetireCartridge":        operator,
		"OperationService/GetCartridgeHistory":    signedIn,
		"OperationService/ExportCartridgeHistory": signedIn,
		"OperationService/GenerateAct":            signedIn,
		"AnalyticsService/GetRefillsStats":        signedIn,
		"AnalyticsService/GetGlobalStats":         signedIn,
		"AnalyticsService/ExportRefillsStats":     signedIn,
	}
	file := protodesc.ToFileDescriptorProto(proto.File_service_proto)
	var methods []string
	for _, svc := range file.Service {
		for _, method := range svc.Method {
			name := svc.GetName() + "/" + method.GetName()
			require.Contains(t, policy, name, "RPC has no explicit access policy")
			methods = append(methods, name)
		}
	}
	require.Len(t, methods, len(policy))

	auth := NewAuthServiceServer(AuthConfig{JWTSecret: "test-secret"})
	for _, role := range []string{"anonymous", models.RoleAnalyst, models.RoleUser, models.RoleAdmin} {
		t.Run(role, func(t *testing.T) {
			user := models.User{ID: 17, Role: role}
			md := metadata.MD{}
			if role != "anonymous" {
				token, err := auth.generateToken(user)
				require.NoError(t, err)
				md = metadata.Pairs("authorization", "Bearer "+token)
			}
			intercept := AuthInterceptor(auth.jwtSecret, stateReaderFunc(func(context.Context, uint) (models.User, error) {
				return user, nil
			}))
			for _, name := range methods {
				t.Run(name, func(t *testing.T) {
					want, key := codes.OK, ""
					switch access := policy[name]; {
					case access != public && role == "anonymous":
						want, key = codes.Unauthenticated, "auth.token_missing"
					case access == admin && role != models.RoleAdmin:
						want, key = codes.PermissionDenied, "auth.permission_denied_admin"
					case access == operator && role == models.RoleAnalyst:
						want, key = codes.PermissionDenied, "auth.permission_denied_analyst"
					}
					info := &grpc.UnaryServerInfo{FullMethod: "/" + file.GetPackage() + "." + name}
					called := false
					_, err := intercept(metadata.NewIncomingContext(t.Context(), md), nil, info, func(context.Context, any) (any, error) {
						called = true
						return nil, nil
					})
					require.Equal(t, want, status.Code(err))
					require.Equal(t, want == codes.OK, called)
					if key != "" {
						require.Equal(t, key, status.Convert(err).Message())
					}
				})
			}
		})
	}
}
