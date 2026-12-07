package service

import (
	"context"
	"log/slog"
	"math"
	"runtime/debug"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/models"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

// publicMethods список методов, не требующих аутентификации
var publicMethods = map[string]bool{
	"/kartg.api.HealthService/Check": true,
	"/kartg.api.AuthService/Login":   true,
}

var adminMethods = map[string]bool{
	"/kartg.api.AuthService/RegisterUser":      true,
	"/kartg.api.AuthService/ListUsers":         true,
	"/kartg.api.AuthService/CreateManagedUser": true,
	"/kartg.api.AuthService/SetUserDisabled":   true,
	"/kartg.api.AuthService/DeleteManagedUser": true,
	"/kartg.api.ModelService/UpsertModel":      true,
}

var analystAllowedMethods = map[string]bool{
	proto.CartridgeService_GetCartridge_FullMethodName:           true,
	proto.CartridgeService_ListCartridges_FullMethodName:         true,
	proto.OperationService_GetCartridgeHistory_FullMethodName:    true,
	proto.OperationService_ExportCartridgeHistory_FullMethodName: true,
	proto.OperationService_GenerateAct_FullMethodName:            true,
	proto.AnalyticsService_GetRefillsStats_FullMethodName:        true,
	proto.AnalyticsService_GetGlobalStats_FullMethodName:         true,
	proto.AnalyticsService_ExportRefillsStats_FullMethodName:     true,
	proto.AuthService_GetCurrentUser_FullMethodName:              true,
	proto.AuthService_Logout_FullMethodName:                      true,
	proto.AuthService_ChangePassword_FullMethodName:              true,
	proto.ModelService_ListModels_FullMethodName:                 true,
}

// LoggingInterceptor логирует каждый gRPC вызов
func LoggingInterceptor(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	start := time.Now()

	// Вызываем handler
	resp, err := handler(ctx, req)

	// Логируем результат
	duration := time.Since(start)
	code := status.Code(err)

	logLevel := slog.LevelInfo
	if code == codes.Internal || code == codes.Unknown {
		logLevel = slog.LevelError
	}

	slog.Log(ctx, logLevel, "gRPC call",
		"method", info.FullMethod,
		"code", code.String(),
		"duration", duration.String(),
	)

	return resp, err
}

// AuthInterceptor проверяет JWT токен из metadata
func AuthInterceptor(jwtSecret []byte, db *gorm.DB) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		// Проверяем, является ли метод публичным
		if publicMethods[info.FullMethod] {
			return handler(ctx, req)
		}

		// Получаем metadata
		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			return nil, status.Errorf(codes.Unauthenticated, "отсутствует metadata")
		}

		// Ищем токен в Authorization header
		tokenValues := md.Get("authorization")
		if len(tokenValues) == 0 {
			// Попробуем lowercase
			tokenValues = md.Get("Authorization")
			if len(tokenValues) == 0 {
				return nil, status.Errorf(codes.Unauthenticated, "отсутствует токен авторизации")
			}
		}

		tokenString := strings.TrimPrefix(tokenValues[0], "Bearer ")
		if tokenString == tokenValues[0] {
			return nil, status.Errorf(codes.Unauthenticated, "неверный формат токена, ожидается 'Bearer <token>'")
		}

		// Валидируем токен
		claims, err := validateToken(tokenString, jwtSecret, db)
		if err != nil {
			return nil, status.Errorf(codes.Unauthenticated, "недействительный токен: %v", err)
		}

		// Добавляем user_id в контекст
		userID, ok := claims["user_id"].(float64)
		if !ok || math.Trunc(userID) != userID || userID < 1 || userID > float64(^uint(0)>>1) {
			return nil, status.Errorf(codes.Unauthenticated, "неверный claims токена")
		}
		var user models.User
		if err := db.WithContext(ctx).First(&user, uint(userID)).Error; err != nil || user.Disabled {
			return nil, status.Error(codes.Unauthenticated, "учетная запись недоступна")
		}
		if user.PasswordChangeRequired && info.FullMethod != "/kartg.api.AuthService/ChangePassword" && info.FullMethod != "/kartg.api.AuthService/Logout" && info.FullMethod != "/kartg.api.AuthService/GetCurrentUser" {
			return nil, status.Error(codes.FailedPrecondition, "необходимо сменить временный пароль")
		}

		// Сохраняем авторизационные claims в контексте.
		ctx = context.WithValue(ctx, userKey, uint(userID))
		role, _ := claims["role"].(string)
		ctx = context.WithValue(ctx, roleKey, role)

		if adminMethods[info.FullMethod] && role != "admin" {
			return nil, status.Error(codes.PermissionDenied, "требуется роль administrator")
		}
		if role == models.RoleAnalyst && !analystAllowedMethods[info.FullMethod] {
			return nil, status.Error(codes.PermissionDenied, "метод недоступен роли аналитика")
		}

		return handler(ctx, req)
	}
}

// validateToken проверяет JWT токен и возвращает claims
func validateToken(tokenString string, jwtSecret []byte, db *gorm.DB) (jwt.MapClaims, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, status.Errorf(codes.Unauthenticated, "неверный метод подписи токена")
		}
		return jwtSecret, nil
	})

	if err != nil {
		return nil, err
	}

	if claims, ok := token.Claims.(jwt.MapClaims); ok && token.Valid {
		userID, ok := claims["user_id"].(float64)
		if !ok || math.Trunc(userID) != userID || userID < 1 || userID > float64(^uint(0)>>1) {
			return nil, status.Errorf(codes.Unauthenticated, "неверный claims токена")
		}
		var user models.User
		if err := db.WithContext(context.Background()).First(&user, uint(userID)).Error; err != nil {
			return nil, status.Errorf(codes.Unauthenticated, "пользователь недоступен")
		}
		tokenVersion, ok := claims["password_version"].(float64)
		if !ok || tokenVersion != float64(user.PasswordVersion) {
			return nil, status.Errorf(codes.Unauthenticated, "токен отозван")
		}
		tokenRole, ok := claims["role"].(string)
		if !ok || tokenRole != user.Role {
			return nil, status.Errorf(codes.Unauthenticated, "роль пользователя изменена")
		}
		return claims, nil
	}

	return nil, status.Errorf(codes.Unauthenticated, "недействительный токен")
}

// RecoveryInterceptor восстанавливает сервер после panic
func RecoveryInterceptor(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "Panic recovered in gRPC handler",
				"method", info.FullMethod,
				"panic", r,
				"stack", string(debug.Stack()),
			)
			err = status.Errorf(codes.Internal, "внутренняя ошибка сервера")
		}
	}()

	return handler(ctx, req)
}
