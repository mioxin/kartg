package service

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/models"
	"gorm.io/gorm"
)

// userContextKey типизированный ключ для context
type userContextKey string

const (
	userKey userContextKey = "user_id"
	roleKey userContextKey = "role"
)

// AuthServiceServer реализует сервис авторизации
type AuthServiceServer struct {
	proto.UnimplementedAuthServiceServer
	db            *gorm.DB
	jwtSecret     []byte
	tokenHours    int
	loginMu       sync.Mutex
	loginAttempts map[string]loginAttemptState
}

// AuthConfig содержит конфигурацию для авторизации
type AuthConfig struct {
	DB         *gorm.DB
	JWTSecret  string
	TokenHours int
}

// NewAuthServiceServer создает новый сервис авторизации
func NewAuthServiceServer(cfg AuthConfig) *AuthServiceServer {
	// Если секрет не указан, используем значение по умолчанию
	jwtSecret := []byte(cfg.JWTSecret)
	if len(jwtSecret) == 0 {
		jwtSecret = []byte(os.Getenv("JWT_SECRET"))
	}

	tokenHours := cfg.TokenHours
	if tokenHours <= 0 {
		tokenHours = 24 // Токен действителен 24 часа
	}

	return &AuthServiceServer{
		db:            cfg.DB,
		jwtSecret:     jwtSecret,
		tokenHours:    tokenHours,
		loginAttempts: make(map[string]loginAttemptState),
	}
}

const (
	maxLoginAttempts   = 5
	loginBlockDuration = 15 * time.Minute
	minPasswordLength  = 12
	maxPasswordLength  = 72
)

type loginAttemptState struct {
	failures     int
	blockedUntil time.Time
	lastAttempt  time.Time
}

const maxLoginAttemptEntries = 10000

func ValidatePassword(password string) error {
	if strings.TrimSpace(password) == "" {
		return errors.New("пароль обязателен")
	}
	if len([]rune(password)) < minPasswordLength {
		return errors.New("пароль должен содержать минимум 12 символов")
	}
	if len(password) > maxPasswordLength {
		return errors.New("пароль не должен превышать 72 байта")
	}
	return nil
}

func validatePassword(password string) error {
	return ValidatePassword(password)
}

// LoginRequest запрос на вход
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// LoginResponse ответ на вход
type LoginResponse struct {
	Token     string `json:"token"`
	ExpiresIn int    `json:"expires_in"`
	User      *User  `json:"user"`
}

// User информация о пользователе
type User struct {
	ID       uint   `json:"id"`
	Username string `json:"username"`
	FullName string `json:"full_name"`
	Role     string `json:"role"`
}

func loginAttemptKey(ctx context.Context, username string) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return username
	}
	trusted := md.Get("x-trusted-ingress")
	if len(trusted) == 0 || trusted[0] != "true" {
		return username
	}
	if values := md.Get("x-forwarded-for"); len(values) > 0 {
		if ip := validLoginAttemptIP(values[0]); ip != "" {
			return username + "@" + ip
		}
	}
	if values := md.Get("x-real-ip"); len(values) > 0 {
		if ip := validLoginAttemptIP(values[0]); ip != "" {
			return username + "@" + ip
		}
	}
	return username
}

func validLoginAttemptIP(value string) string {
	if ip := net.ParseIP(strings.TrimSpace(strings.Split(value, ",")[0])); ip != nil {
		return ip.String()
	}
	return ""
}

func (s *AuthServiceServer) recordLoginFailure(username string) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	now := time.Now()
	for key, attempt := range s.loginAttempts {
		if now.Sub(attempt.lastAttempt) > loginBlockDuration {
			delete(s.loginAttempts, key)
		}
	}
	if len(s.loginAttempts) >= maxLoginAttemptEntries {
		var oldestKey string
		var oldestTime time.Time
		for key, attempt := range s.loginAttempts {
			if oldestKey == "" || attempt.lastAttempt.Before(oldestTime) {
				oldestKey = key
				oldestTime = attempt.lastAttempt
			}
		}
		if oldestKey != "" {
			delete(s.loginAttempts, oldestKey)
		}
	}
	attempt := s.loginAttempts[username]
	attempt.failures++
	attempt.lastAttempt = now
	if attempt.failures >= maxLoginAttempts {
		attempt.blockedUntil = time.Now().Add(loginBlockDuration)
	}
	s.loginAttempts[username] = attempt
}

func (s *AuthServiceServer) resetLoginAttempts(username string) {
	s.loginMu.Lock()
	delete(s.loginAttempts, username)
	s.loginMu.Unlock()
}

// Login выполняет аутентификацию пользователя
func (s *AuthServiceServer) Login(ctx context.Context, req *proto.LoginRequest) (*proto.LoginResponse, error) {
	slog.Info("Попытка входа", "username", req.Username)

	attemptKey := loginAttemptKey(ctx, req.Username)
	s.loginMu.Lock()
	attempt := s.loginAttempts[attemptKey]
	if !attempt.lastAttempt.IsZero() && time.Since(attempt.lastAttempt) > loginBlockDuration {
		attempt.failures = 0
		attempt.blockedUntil = time.Time{}
		s.loginAttempts[attemptKey] = loginAttemptState{}
	}
	if time.Now().Before(attempt.blockedUntil) {
		s.loginMu.Unlock()
		return nil, status.Error(codes.ResourceExhausted, "слишком много попыток входа")
	}
	if !attempt.blockedUntil.IsZero() && time.Now().After(attempt.blockedUntil) {
		attempt.failures = 0
		attempt.blockedUntil = time.Time{}
	}
	s.loginMu.Unlock()

	// Ищем пользователя
	var user models.User
	result := s.db.Where("username = ?", req.Username).First(&user)

	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			slog.Warn("Пользователь не найден", "username", req.Username)
			s.recordLoginFailure(loginAttemptKey(ctx, req.Username))
			return nil, status.Errorf(codes.Unauthenticated, "неверное имя пользователя или пароль")
		}
		slog.Error("Ошибка при поиске пользователя", "error", result.Error)
		return nil, status.Errorf(codes.Internal, "ошибка при входе: %v", result.Error)
	}

	if req.Password == "" || bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)) != nil {
		s.recordLoginFailure(loginAttemptKey(ctx, req.Username))
		slog.Warn("Неверный пароль", "username", req.Username)
		return nil, status.Errorf(codes.Unauthenticated, "неверное имя пользователя или пароль")
	}

	s.resetLoginAttempts(loginAttemptKey(ctx, req.Username))

	// Генерируем JWT токен
	token, err := s.generateToken(user)
	if err != nil {
		slog.Error("Ошибка при генерации токена", "error", err)
		return nil, status.Errorf(codes.Internal, "ошибка при генерации токена")
	}

	slog.Info("Успешный вход", "username", req.Username, "user_id", user.ID)

	return &proto.LoginResponse{
		Token:     token,
		ExpiresIn: int32(s.tokenHours * 3600),
		User: &proto.UserInfo{
			Id:       int32(user.ID),
			Username: user.Username,
			FullName: user.FullName,
			Role:     user.Role,
		},
	}, nil
}

// generateToken генерирует JWT токен для пользователя
func (s *AuthServiceServer) generateToken(user models.User) (string, error) {
	now := time.Now()
	expiresAt := now.Add(time.Duration(s.tokenHours) * time.Hour)

	claims := jwt.MapClaims{
		"user_id":          user.ID,
		"username":         user.Username,
		"role":             user.Role,
		"password_version": user.PasswordVersion,
		"exp":              expiresAt.Unix(),
		"iat":              now.Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.jwtSecret)
}

// Logout отзывает текущую сессию пользователя, атомарно увеличивая ее версию.
func (s *AuthServiceServer) Logout(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	userID, ok := ctx.Value(userKey).(uint)
	if !ok || userID == 0 {
		return nil, status.Error(codes.Unauthenticated, "пользователь не аутентифицирован")
	}

	result := s.db.WithContext(ctx).Model(&models.User{}).
		Where("id = ?", userID).
		UpdateColumn("password_version", gorm.Expr("password_version + ?", 1))
	if result.Error != nil {
		slog.ErrorContext(ctx, "Ошибка при отзыве сессии", "error", result.Error, "user_id", userID)
		return nil, status.Error(codes.Internal, "ошибка при выходе")
	}
	if result.RowsAffected == 0 {
		return nil, status.Error(codes.Unauthenticated, "пользователь не аутентифицирован")
	}

	return &emptypb.Empty{}, nil
}

// ValidateToken проверяет JWT токен и возвращает claims
func (s *AuthServiceServer) ValidateToken(tokenString string) (jwt.MapClaims, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("неверный метод подписи токена")
		}
		return s.jwtSecret, nil
	})

	if err != nil {
		return nil, err
	}

	if claims, ok := token.Claims.(jwt.MapClaims); ok && token.Valid {
		userID, ok := claims["user_id"].(float64)
		if !ok || math.Trunc(userID) != userID || userID < 1 {
			return nil, errors.New("неверный user_id в токене")
		}
		var user models.User
		if err := s.db.WithContext(context.Background()).First(&user, uint(userID)).Error; err != nil {
			return nil, errors.New("пользователь не найден")
		}
		tokenVersion, ok := claims["password_version"].(float64)
		if !ok || tokenVersion != float64(user.PasswordVersion) {
			return nil, errors.New("токен отозван")
		}
		tokenRole, ok := claims["role"].(string)
		if !ok || tokenRole != user.Role {
			return nil, errors.New("роль пользователя изменена")
		}
		return claims, nil
	}

	return nil, errors.New("неверный токен")
}

// RegisterUser регистрирует нового пользователя (только для администраторов)
func (s *AuthServiceServer) RegisterUser(ctx context.Context, req *proto.RegisterUserRequest) (*proto.UserInfo, error) {
	userID, ok := ctx.Value(userKey).(uint)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "пользователь не аутентифицирован")
	}

	var actor models.User
	if err := s.db.WithContext(ctx).First(&actor, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, status.Error(codes.Unauthenticated, "пользователь не аутентифицирован")
		}
		slog.ErrorContext(ctx, "Ошибка при поиске администратора", "error", err)
		return nil, status.Error(codes.Internal, "ошибка при регистрации")
	}
	if actor.Role != "admin" {
		return nil, status.Error(codes.PermissionDenied, "регистрация доступна только администраторам")
	}

	slog.Info("Регистрация пользователя", "username", req.Username)

	// Проверяем, существует ли пользователь
	var existingUser models.User
	result := s.db.Where("username = ?", req.Username).First(&existingUser)
	if result.Error == nil {
		return nil, status.Errorf(codes.AlreadyExists, "пользователь с таким именем уже существует")
	}

	if err := validatePassword(req.Password); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%s", err.Error())
	}

	// Хешируем пароль
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		slog.Error("Ошибка при хешировании пароля", "error", err)
		return nil, status.Errorf(codes.Internal, "ошибка при регистрации")
	}

	// Создаем пользователя
	user := models.User{
		Username: req.Username,
		Password: string(hashedPassword),
		FullName: req.FullName,
		Role:     "user", // По умолчанию роль user
	}

	if err := s.db.Create(&user).Error; err != nil {
		slog.Error("Ошибка при создании пользователя", "error", err)
		return nil, status.Errorf(codes.Internal, "ошибка при регистрации: %v", err)
	}

	slog.Info("Пользователь зарегистрирован", "user_id", user.ID, "username", user.Username)

	return &proto.UserInfo{
		Id:       int32(user.ID),
		Username: user.Username,
		FullName: user.FullName,
		Role:     user.Role,
	}, nil
}

// GetCurrentUser возвращает информацию о текущем пользователе
func (s *AuthServiceServer) GetCurrentUser(ctx context.Context, req *proto.GetCurrentUserRequest) (*proto.UserInfo, error) {
	// Получаем user_id из контекста (должен быть добавлен middleware)
	userID, ok := ctx.Value(userKey).(uint)
	if !ok {
		return nil, status.Errorf(codes.Unauthenticated, "пользователь не аутентифицирован")
	}

	var user models.User
	result := s.db.First(&user, userID)
	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			return nil, status.Errorf(codes.NotFound, "пользователь не найден")
		}
		return nil, status.Errorf(codes.Internal, "ошибка при получении пользователя: %v", result.Error)
	}

	return &proto.UserInfo{
		Id:       int32(user.ID),
		Username: user.Username,
		FullName: user.FullName,
		Role:     user.Role,
	}, nil
}

// ChangePassword меняет пароль текущего пользователя
func (s *AuthServiceServer) ChangePassword(ctx context.Context, req *proto.ChangePasswordRequest) (*proto.ChangePasswordResponse, error) {
	// Получаем user_id из контекста
	userID, ok := ctx.Value(userKey).(uint)
	if !ok {
		return nil, status.Errorf(codes.Unauthenticated, "пользователь не аутентифицирован")
	}

	slog.Info("Смена пароля", "user_id", userID)

	var user models.User
	result := s.db.First(&user, userID)
	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			return nil, status.Errorf(codes.NotFound, "пользователь не найден")
		}
		return nil, status.Errorf(codes.Internal, "ошибка при получении пользователя: %v", result.Error)
	}

	// Проверяем старый пароль (если он установлен)
	if user.Password != "" {
		if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.OldPassword)); err != nil {
			slog.Warn("Неверный старый пароль", "user_id", userID)
			return &proto.ChangePasswordResponse{
				Success: false,
				Message: "Неверный старый пароль",
			}, nil
		}
	}

	if err := validatePassword(req.NewPassword); err != nil {
		return &proto.ChangePasswordResponse{Success: false, Message: err.Error()}, nil
	}

	// Хешируем новый пароль
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		slog.Error("Ошибка при хешировании нового пароля", "error", err)
		return nil, status.Errorf(codes.Internal, "ошибка при смене пароля")
	}

	// Обновляем пароль
	if err := s.db.Model(&user).Updates(map[string]interface{}{"password": string(hashedPassword), "password_version": user.PasswordVersion + 1}).Error; err != nil {
		slog.Error("Ошибка при обновлении пароля", "error", err)
		return nil, status.Errorf(codes.Internal, "ошибка при смене пароля: %v", err)
	}

	slog.Info("Пароль успешно изменен", "user_id", userID, "username", user.Username)

	return &proto.ChangePasswordResponse{
		Success: true,
		Message: "Пароль успешно изменен",
	}, nil
}
