package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/stretchr/testify/require"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// // contextKey типизированный ключ для context
// type contextKey string

// const userIDKey contextKey = "user_id"

// TestAuthService_Login тестирует аутентификацию пользователя
func TestLoginAttemptKey(t *testing.T) {
	t.Run("spoofed forwarding metadata is ignored", func(t *testing.T) {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(
			"x-forwarded-for", "198.51.100.1",
			"x-real-ip", "192.0.2.1",
		))
		require.Equal(t, "limited-user", loginAttemptKey(ctx, "limited-user"))
	})

	t.Run("trusted forwarding metadata is used", func(t *testing.T) {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(
			"x-trusted-ingress", "true",
			"x-forwarded-for", "198.51.100.1, 10.0.0.1",
		))
		require.Equal(t, "limited-user@198.51.100.1", loginAttemptKey(ctx, "limited-user"))
	})

	t.Run("invalid trusted IP falls back to username", func(t *testing.T) {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(
			"x-trusted-ingress", "true",
			"x-real-ip", "not-an-ip",
		))
		require.Equal(t, "limited-user", loginAttemptKey(ctx, "limited-user"))
	})
}

func TestAuthSecurityPolicy(t *testing.T) {
	testDB := setupTestDB(t)
	authSvc := NewAuthServiceServer(AuthConfig{Users: repository.New(testDB), JWTSecret: "test-secret-key-longer-than-32-characters", TokenHours: 24})

	t.Run("weak passwords are rejected", func(t *testing.T) {
		require.Error(t, validatePassword("short"))
		require.Error(t, validatePassword("1234567890123456789012345678901234567890123456789012345678901234567890123"))
		require.NoError(t, validatePassword("StrongPassword-123"))
	})

	t.Run("registration ignores requested admin role", func(t *testing.T) {
		admin := models.User{Username: "security-admin", Password: "hashed", Role: "admin"}
		require.NoError(t, testDB.Create(&admin).Error)
		ctx := context.WithValue(context.Background(), userKey, admin.ID)
		response, err := authSvc.RegisterUser(ctx, &proto.RegisterUserRequest{
			Username: "security-user",
			Password: "StrongPassword-123",
			Role:     "admin",
		})
		require.NoError(t, err)
		require.Equal(t, "user", response.Role)
	})

	t.Run("login is rate limited by username", func(t *testing.T) {
		user := models.User{Username: "limited-user", Password: "", Role: "user"}
		require.NoError(t, testDB.Create(&user).Error)
		for range 5 {
			_, err := authSvc.Login(context.Background(), &proto.LoginRequest{Username: user.Username, Password: "wrong-password"})
			require.Equal(t, codes.Unauthenticated, status.Code(err))
		}
		_, err := authSvc.Login(context.Background(), &proto.LoginRequest{Username: user.Username, Password: "wrong-password"})
		require.Equal(t, codes.ResourceExhausted, status.Code(err))
	})
}

func TestLoginRateLimitForwardedIPs(t *testing.T) {
	t.Run("trusted ingress IP is rate limited", func(t *testing.T) {
		testDB := setupTestDB(t)
		authSvc := NewAuthServiceServer(AuthConfig{Users: repository.New(testDB), JWTSecret: "test-secret-key-longer-than-32-characters", TokenHours: 24})
		ctxForAttempt := func() context.Context {
			return metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-forwarded-for", "203.0.113.10", "x-trusted-ingress", "true"))
		}

		for i := 1; i <= 5; i++ {
			_, err := authSvc.Login(ctxForAttempt(), &proto.LoginRequest{Username: "trusted-limited", Password: "wrong-password"})
			require.Equal(t, codes.Unauthenticated, status.Code(err), "attempt %d", i)
		}
		_, err := authSvc.Login(ctxForAttempt(), &proto.LoginRequest{Username: "trusted-limited", Password: "wrong-password"})
		require.Equal(t, codes.ResourceExhausted, status.Code(err))
	})

	t.Run("spoofed forwarded IP is ignored", func(t *testing.T) {
		testDB := setupTestDB(t)
		authSvc := NewAuthServiceServer(AuthConfig{Users: repository.New(testDB), JWTSecret: "test-secret-key-longer-than-32-characters", TokenHours: 24})

		for i := 1; i <= 5; i++ {
			ip := "198.51.100." + string(rune('0'+i))
			ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-forwarded-for", ip))
			_, err := authSvc.Login(ctx, &proto.LoginRequest{Username: "spoof-limited", Password: "wrong-password"})
			require.Equal(t, codes.Unauthenticated, status.Code(err), "attempt %d", i)
		}
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-forwarded-for", "203.0.113.201"))
		_, err := authSvc.Login(ctx, &proto.LoginRequest{Username: "spoof-limited", Password: "wrong-password"})
		require.Equal(t, codes.ResourceExhausted, status.Code(err))
	})
}

func TestAuthService_Login(t *testing.T) {
	testDB := setupTestDB(t)

	authSvc := NewAuthServiceServer(AuthConfig{
		Users:      repository.New(testDB),
		JWTSecret:  "test-secret-key",
		TokenHours: 24,
	})
	ctx := context.Background()

	// Создаем тестового пользователя
	hashedPassword, _ := bcrypt.GenerateFromPassword([]byte("StrongPassword-123"), bcrypt.DefaultCost)
	testUser := models.User{
		Username: "testuser",
		Password: string(hashedPassword),
		FullName: "Test User",
		Role:     "user",
	}
	require.NoError(t, testDB.Create(&testUser).Error)

	// Создаем пользователя с пустым паролем
	emptyPassUser := models.User{
		Username: "emptypass",
		Password: "",
		FullName: "Empty Pass User",
		Role:     "user",
	}
	require.NoError(t, testDB.Create(&emptyPassUser).Error)

	tests := []struct {
		name     string
		username string
		password string
		wantErr  bool
	}{
		{"Успешный вход", "testuser", "StrongPassword-123", false},
		{"Вход без настроенного пароля запрещён", "emptypass", "", true},
		{"Вход без предоставленного пароля запрещён", "testuser", "", true},
		{"Неверный пароль", "testuser", "wrongpassword", true},
		{"Пользователь не найден", "nonexistent", "StrongPassword-123", true},
		{"Пустой username", "", "StrongPassword-123", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &proto.LoginRequest{
				Username: tt.username,
				Password: tt.password,
			}

			resp, err := authSvc.Login(ctx, req)

			if tt.wantErr {
				require.Equal(t, codes.Unauthenticated, status.Code(err))
				require.Nil(t, resp)
				return
			}

			if err != nil {
				t.Errorf("Не ожидалась ошибка, но получено: %v", err)
				return
			}

			if resp == nil {
				t.Errorf("Ответ не должен быть nil")
				return
			}

			if resp.Token == "" {
				t.Errorf("Токен не должен быть пустым")
			}

			if resp.User == nil {
				t.Errorf("Информация о пользователе не должна быть nil")
				return
			}

			if resp.User.Username != tt.username {
				t.Errorf("Ожидался username %s, получен %s", tt.username, resp.User.Username)
			}
		})
	}
}

// TestAuthService_RegisterUser тестирует регистрацию пользователя
func TestAuthService_RegisterUser(t *testing.T) {
	testDB := setupTestDB(t)

	authSvc := NewAuthServiceServer(AuthConfig{
		Users:      repository.New(testDB),
		JWTSecret:  "test-secret-key",
		TokenHours: 24,
	})
	ctx := context.Background()
	admin := models.User{Username: "owner", Role: "admin"}
	regular := models.User{Username: "regular", Role: "user"}
	require.NoError(t, testDB.Create(&admin).Error)
	require.NoError(t, testDB.Create(&regular).Error)
	adminContext := context.WithValue(ctx, userKey, admin.ID)

	t.Run("Только администратор может создавать пользователей", func(t *testing.T) {
		request := &proto.RegisterUserRequest{Username: "new-account", Password: "StrongPassword-123"}
		_, err := authSvc.RegisterUser(ctx, request)
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		_, err = authSvc.RegisterUser(context.WithValue(ctx, userKey, regular.ID), request)
		require.Equal(t, codes.PermissionDenied, status.Code(err))
	})

	tests := []struct {
		name     string
		username string
		password string
		fullName string
		role     string
		wantErr  bool
	}{
		{"Успешная регистрация", "newuser", "StrongPassword-123", "New User", "user", false},
		{"Регистрация с пустой ролью", "admin2", "StrongPassword-123", "Admin Two", "", false},
		{"Дубликат username", "existinguser", "StrongPassword-123", "Existing User", "user", true},
	}

	// Создаем существующего пользователя
	existingUser := models.User{
		Username: "existinguser",
		Password: "hashedpassword",
		FullName: "Existing User",
		Role:     "user",
	}
	require.NoError(t, testDB.Create(&existingUser).Error)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &proto.RegisterUserRequest{
				Username: tt.username,
				Password: tt.password,
				FullName: tt.fullName,
				Role:     tt.role,
			}

			resp, err := authSvc.RegisterUser(adminContext, req)

			if tt.wantErr {
				if err == nil {
					t.Errorf("Ожидалась ошибка, но получено nil")
				}
				return
			}

			if err != nil {
				t.Errorf("Не ожидалась ошибка, но получено: %v", err)
				return
			}

			if resp == nil {
				t.Errorf("Ответ не должен быть nil")
				return
			}

			if resp.Username != tt.username {
				t.Errorf("Ожидался username %s, получен %s", tt.username, resp.Username)
			}
		})
	}
}

// TestAuthService_ValidateToken тестирует валидацию JWT токена
func TestAuthService_ValidateToken(t *testing.T) {
	testDB := setupTestDB(t)

	authSvc := NewAuthServiceServer(AuthConfig{
		Users:      repository.New(testDB),
		JWTSecret:  "test-secret-key",
		TokenHours: 24,
	})

	// Создаем тестового пользователя
	user := models.User{
		Username: "tokenuser",
		Password: "hashedpassword",
		FullName: "Token User",
		Role:     "user",
	}
	require.NoError(t, testDB.Create(&user).Error)

	// Генерируем токен
	token, err := authSvc.generateToken(user)
	if err != nil {
		t.Fatalf("Не удалось сгенерировать токен: %v", err)
	}

	tests := []struct {
		name    string
		token   string
		wantErr bool
	}{
		{"Валидный токен", token, false},
		{"Пустой токен", "", true},
		{"Невалидный токен", "invalid.token.here", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claims, err := authSvc.ValidateToken(t.Context(), tt.token)

			if tt.wantErr {
				if err == nil {
					t.Errorf("Ожидалась ошибка, но получено nil")
				}
				return
			}

			if err != nil {
				t.Errorf("Не ожидалась ошибка, но получено: %v", err)
				return
			}

			if claims == nil {
				t.Errorf("Claims не должны быть nil")
				return
			}

			if claims["username"] != "tokenuser" {
				t.Errorf("Ожидался username 'tokenuser', получен '%s'", claims["username"])
			}
		})
	}
}

func TestAuthTokenRevocationAndAlgorithm(t *testing.T) {
	testDB := setupTestDB(t)
	authSvc := NewAuthServiceServer(AuthConfig{Users: repository.New(testDB), JWTSecret: "test-secret-key-longer-than-32-characters", TokenHours: 24})
	user := models.User{Username: "revoked-user", Password: "hashed", Role: "user", PasswordVersion: 0}
	require.NoError(t, testDB.Create(&user).Error)

	token, err := authSvc.generateToken(user)
	require.NoError(t, err)
	_, err = authSvc.ValidateToken(t.Context(), token)
	require.NoError(t, err)

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte("NewStrongPassword-123"), bcrypt.DefaultCost)
	require.NoError(t, err)
	require.NoError(t, testDB.Model(&user).Updates(map[string]interface{}{
		"password":         hashedPassword,
		"password_version": 1,
	}).Error)

	_, err = authSvc.ValidateToken(t.Context(), token)
	require.Error(t, err)

	hs512Token := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.MapClaims{"user_id": float64(user.ID), "password_version": float64(1), "exp": 4102444800})
	hs512TokenString, err := hs512Token.SignedString([]byte("test-secret-key-longer-than-32-characters"))
	require.NoError(t, err)
	_, _, err = validateToken(t.Context(), hs512TokenString, []byte("test-secret-key-longer-than-32-characters"), repository.New(testDB))
	require.Error(t, err)

	t.Run("malformed user_id is rejected", func(t *testing.T) {
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"user_id": 1.5, "password_version": float64(1), "exp": 4102444800})
		tokenString, err := token.SignedString([]byte("test-secret-key-longer-than-32-characters"))
		require.NoError(t, err)
		_, _, err = validateToken(t.Context(), tokenString, []byte("test-secret-key-longer-than-32-characters"), repository.New(testDB))
		require.Error(t, err)
	})
}

func TestLogoutRevokesCurrentTokenAndDirectPasswordVersionChanges(t *testing.T) {
	testDB := setupTestDB(t)
	secret := []byte("test-secret-key-longer-than-32-characters")
	authSvc := NewAuthServiceServer(AuthConfig{Users: repository.New(testDB), JWTSecret: string(secret), TokenHours: 24})
	user := models.User{Username: "logout-user", Password: "hashed", Role: "user", PasswordVersion: 0}
	require.NoError(t, testDB.Create(&user).Error)

	token, err := authSvc.generateToken(user)
	require.NoError(t, err)
	ctx := context.WithValue(context.Background(), userKey, user.ID)

	_, err = authSvc.Logout(ctx, &emptypb.Empty{})
	require.NoError(t, err)
	_, err = authSvc.ValidateToken(t.Context(), token)
	require.Error(t, err)

	interceptorCtx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
	_, err = AuthInterceptor(secret, repository.New(testDB))(interceptorCtx, nil, &grpc.UnaryServerInfo{FullMethod: "/kartg.api.AuthService/GetCurrentUser"}, func(context.Context, any) (any, error) {
		return "ok", nil
	})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	var updated models.User
	require.NoError(t, testDB.First(&updated, user.ID).Error)
	directToken, err := authSvc.generateToken(updated)
	require.NoError(t, err)
	require.NoError(t, testDB.Model(&updated).UpdateColumn("password_version", updated.PasswordVersion+1).Error)
	_, err = authSvc.ValidateToken(t.Context(), directToken)
	require.Error(t, err)

	directInterceptorCtx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+directToken))
	_, err = AuthInterceptor(secret, repository.New(testDB))(directInterceptorCtx, nil, &grpc.UnaryServerInfo{FullMethod: "/kartg.api.AuthService/GetCurrentUser"}, func(context.Context, any) (any, error) {
		return "ok", nil
	})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestChangePasswordRevokesTokensAndRoleClaimMatchesDB(t *testing.T) {
	testDB := setupTestDB(t)
	authSvc := NewAuthServiceServer(AuthConfig{Users: repository.New(testDB), JWTSecret: "test-secret-key-longer-than-32-characters", TokenHours: 24})
	hashedOld, err := bcrypt.GenerateFromPassword([]byte("OldStrongPassword-123"), bcrypt.DefaultCost)
	require.NoError(t, err)
	user := models.User{Username: "password-change-user", Password: string(hashedOld), Role: "user", PasswordVersion: 0}
	require.NoError(t, testDB.Create(&user).Error)

	token, err := authSvc.generateToken(user)
	require.NoError(t, err)
	ctx := context.WithValue(context.Background(), userKey, user.ID)
	response, err := authSvc.ChangePassword(ctx, &proto.ChangePasswordRequest{OldPassword: "OldStrongPassword-123", NewPassword: "NewStrongPassword-123"})
	require.NoError(t, err)
	require.True(t, response.Success)

	var updated models.User
	require.NoError(t, testDB.First(&updated, user.ID).Error)
	require.Equal(t, 1, updated.PasswordVersion)
	_, err = authSvc.ValidateToken(t.Context(), token)
	require.Error(t, err)

	t.Run("database role mismatch is rejected", func(t *testing.T) {
		updated.Role = "admin"
		require.NoError(t, testDB.Save(&updated).Error)
		tokenWithOldRole, err := authSvc.generateToken(updated)
		require.NoError(t, err)
		claims, err := authSvc.ValidateToken(t.Context(), tokenWithOldRole)
		require.NoError(t, err)
		_ = claims

		tokenWithUserRole := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"user_id": float64(updated.ID), "role": "user", "password_version": float64(updated.PasswordVersion), "exp": 4102444800,
		})
		tokenString, err := tokenWithUserRole.SignedString([]byte("test-secret-key-longer-than-32-characters"))
		require.NoError(t, err)
		_, err = authSvc.ValidateToken(t.Context(), tokenString)
		require.Error(t, err)
	})
}

func TestAuthInterceptorRoleProtection(t *testing.T) {
	testDB := setupTestDB(t)
	secret := []byte("test-secret-key-longer-than-32-characters")
	admin := models.User{Username: "interceptor-admin", Password: "hashed", Role: "admin"}
	regular := models.User{Username: "interceptor-user", Password: "hashed", Role: "user"}
	analyst := models.User{Username: "interceptor-analyst", Password: "hashed", Role: models.RoleAnalyst}
	require.NoError(t, testDB.Create(&admin).Error)
	require.NoError(t, testDB.Create(&regular).Error)
	require.NoError(t, testDB.Create(&analyst).Error)
	authSvc := NewAuthServiceServer(AuthConfig{Users: repository.New(testDB), JWTSecret: string(secret), TokenHours: 24})
	interceptor := AuthInterceptor(secret, repository.New(testDB))

	handler := func(ctx context.Context, req any) (any, error) { return "ok", nil }
	info := &grpc.UnaryServerInfo{FullMethod: "/kartg.api.AuthService/RegisterUser"}

	t.Run("missing bearer is rejected", func(t *testing.T) {
		_, err := interceptor(context.Background(), nil, info, handler)
		require.Equal(t, codes.Unauthenticated, status.Code(err))
	})

	t.Run("regular user is denied", func(t *testing.T) {
		token, err := authSvc.generateToken(regular)
		require.NoError(t, err)
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
		_, err = interceptor(ctx, nil, info, handler)
		require.Equal(t, codes.PermissionDenied, status.Code(err))
	})

	t.Run("admin is allowed", func(t *testing.T) {
		token, err := authSvc.generateToken(admin)
		require.NoError(t, err)
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
		response, err := interceptor(ctx, nil, info, handler)
		require.NoError(t, err)
		require.Equal(t, "ok", response)
	})

	t.Run("analyst cannot call mutation methods", func(t *testing.T) {
		token, err := authSvc.generateToken(analyst)
		require.NoError(t, err)
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))

		mutationMethods := []string{
			proto.CartridgeService_RegisterCartridge_FullMethodName,
			proto.OperationService_SendToRefill_FullMethodName,
			proto.OperationService_ReceiveFromRefill_FullMethodName,
			proto.OperationService_RetireCartridge_FullMethodName,
			proto.ModelService_UpsertModel_FullMethodName,
		}
		for _, method := range mutationMethods {
			t.Run(method, func(t *testing.T) {
				handlerCalled := false
				methodInfo := &grpc.UnaryServerInfo{FullMethod: method}
				_, err := interceptor(ctx, nil, methodInfo, func(ctx context.Context, req any) (any, error) {
					handlerCalled = true
					return "ok", nil
				})
				require.Equal(t, codes.PermissionDenied, status.Code(err))
				require.False(t, handlerCalled)
			})
		}
	})

	t.Run("analyst is denied unrecognized methods by default", func(t *testing.T) {
		token, err := authSvc.generateToken(analyst)
		require.NoError(t, err)
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
		methodInfo := &grpc.UnaryServerInfo{FullMethod: "/kartg.api.FutureService/ExecuteOperation"}
		handlerCalled := false
		_, err = interceptor(ctx, nil, methodInfo, func(ctx context.Context, req any) (any, error) {
			handlerCalled = true
			return "ok", nil
		})
		require.Equal(t, codes.PermissionDenied, status.Code(err))
		require.False(t, handlerCalled)
	})

	t.Run("analyst can read data and generate reports", func(t *testing.T) {
		token, err := authSvc.generateToken(analyst)
		require.NoError(t, err)
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
		readMethods := []string{
			proto.CartridgeService_ListCartridges_FullMethodName,
			proto.OperationService_GetCartridgeHistory_FullMethodName,
			proto.OperationService_GenerateAct_FullMethodName,
			proto.AnalyticsService_GetGlobalStats_FullMethodName,
			proto.ModelService_ListModels_FullMethodName,
			proto.AuthService_ChangePassword_FullMethodName,
		}

		for _, method := range readMethods {
			t.Run(method, func(t *testing.T) {
				methodInfo := &grpc.UnaryServerInfo{FullMethod: method}
				response, err := interceptor(ctx, nil, methodInfo, handler)
				require.NoError(t, err)
				require.Equal(t, "ok", response)
			})
		}
	})

	t.Run("regular user retains cartridge registration access", func(t *testing.T) {
		token, err := authSvc.generateToken(regular)
		require.NoError(t, err)
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
		methodInfo := &grpc.UnaryServerInfo{FullMethod: "/kartg.api.CartridgeService/RegisterCartridge"}
		response, err := interceptor(ctx, nil, methodInfo, handler)
		require.NoError(t, err)
		require.Equal(t, "ok", response)
	})
}

func TestAuthServiceServer_CreateManagedUserRole(t *testing.T) {
	testDB := setupTestDB(t)
	admin := models.User{Username: "managed-user-admin", Password: "hashed", Role: models.RoleAdmin}
	require.NoError(t, testDB.Create(&admin).Error)
	authSvc := NewAuthServiceServer(AuthConfig{Users: repository.New(testDB), JWTSecret: "test-secret-key-longer-than-32-characters", TokenHours: 24})
	ctx := context.WithValue(context.Background(), userKey, admin.ID)

	tests := []struct {
		name        string
		role        string
		wantRole    string
		wantErrCode codes.Code
	}{
		{name: "default user role", wantRole: models.RoleUser},
		{name: "analyst role", role: models.RoleAnalyst, wantRole: models.RoleAnalyst},
		{name: "admin role is rejected", role: models.RoleAdmin, wantErrCode: codes.InvalidArgument},
		{name: "unknown role is rejected", role: "auditor", wantErrCode: codes.InvalidArgument},
	}

	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response, err := authSvc.CreateManagedUser(ctx, &proto.CreateManagedUserRequest{
				Username: fmt.Sprintf("analystrole%d", i),
				Role:     tt.role,
			})
			if tt.wantErrCode != codes.OK {
				require.Equal(t, tt.wantErrCode, status.Code(err))
				return
			}

			require.NoError(t, err)
			require.Equal(t, tt.wantRole, response.User.Role)
			require.NotEmpty(t, response.TemporaryPassword)
			require.True(t, response.User.PasswordChangeRequired)

			var stored models.User
			require.NoError(t, testDB.Where("username = ?", response.User.Username).First(&stored).Error)
			require.Equal(t, tt.wantRole, stored.Role)
		})
	}
}

// TestAuthService_GetCurrentUser тестирует получение текущего пользователя
func TestAuthService_GetCurrentUser(t *testing.T) {
	testDB := setupTestDB(t)

	authSvc := NewAuthServiceServer(AuthConfig{
		Users:      repository.New(testDB),
		JWTSecret:  "test-secret-key",
		TokenHours: 24,
	})

	// Создаем тестового пользователя
	user := models.User{
		Username: "currentuser",
		Password: "hashedpassword",
		FullName: "Current User",
		Role:     "admin",
	}
	require.NoError(t, testDB.Create(&user).Error)

	tests := []struct {
		name          string
		contextUserID interface{}
		wantErr       bool
	}{
		{"Успешное получение", uint(user.ID), false},
		{"Неаутентифицирован", nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctxWithUser := context.Background()
			if tt.contextUserID != nil {
				ctxWithUser = context.WithValue(ctxWithUser, userKey, tt.contextUserID)
			}

			req := &proto.GetCurrentUserRequest{}
			resp, err := authSvc.GetCurrentUser(ctxWithUser, req)

			if tt.wantErr {
				if err == nil {
					t.Errorf("Ожидалась ошибка, но получено nil")
				}
				return
			}

			if err != nil {
				t.Errorf("Не ожидалась ошибка, но получено: %v", err)
				return
			}

			if resp == nil {
				t.Errorf("Ответ не должен быть nil")
				return
			}

			if resp.Username != user.Username {
				t.Errorf("Ожидался username %s, получен %s", user.Username, resp.Username)
			}
		})
	}
}
