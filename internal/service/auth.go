package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/models"
)

// userContextKey типизированный ключ для context
type userContextKey string

const (
	userKey userContextKey = "user_id"
	roleKey userContextKey = "role"
)

// UserStateReader предоставляет состояние учётной записи для проверки JWT.
type UserStateReader interface {
	UserState(ctx context.Context, id uint) (models.User, error)
}

// UserRepository хранит учётные записи и версии сессий.
type UserRepository interface {
	UserStateReader
	UserByID(ctx context.Context, id uint) (models.User, error)
	UserByName(ctx context.Context, name string) (models.User, error)
	CreateUser(ctx context.Context, user *models.User) error
	ListUsers(ctx context.Context) ([]models.User, error)
	RevokeSessions(ctx context.Context, id uint) error
	ChangePassword(ctx context.Context, user models.User, hash string) error
	SetUserDisabled(ctx context.Context, user models.User, disabled bool) error
	DeleteUser(ctx context.Context, user models.User) error
}

// AuthServiceServer реализует сервис авторизации
type AuthServiceServer struct {
	proto.UnimplementedAuthServiceServer
	users         UserRepository
	jwtSecret     []byte
	tokenHours    int
	loginMu       sync.Mutex
	loginAttempts map[string]loginAttemptState
}

// AuthConfig содержит конфигурацию для авторизации
type AuthConfig struct {
	Users      UserRepository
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
		users:         cfg.Users,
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
		return errors.New("auth.password_required")
	}
	if len([]rune(password)) < minPasswordLength {
		return errors.New("auth.password_too_short")
	}
	if len(password) > maxPasswordLength {
		return errors.New("auth.password_too_long")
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
		return nil, status.Error(codes.ResourceExhausted, "auth.too_many_attempts")
	}
	if !attempt.blockedUntil.IsZero() && time.Now().After(attempt.blockedUntil) {
		attempt.failures = 0
		attempt.blockedUntil = time.Time{}
	}
	s.loginMu.Unlock()

	// Ищем пользователя
	user, err := s.users.UserByName(ctx, req.Username)
	if err != nil {
		if errors.Is(err, models.ErrNotFound) {
			slog.Warn("Пользователь не найден", "username", req.Username)
			s.recordLoginFailure(loginAttemptKey(ctx, req.Username))
			return nil, status.Errorf(codes.Unauthenticated, "auth.login.error")
		}
		slog.Error("Ошибка при поиске пользователя", "error", err)
		return nil, status.Errorf(codes.Internal, "error_internal")
	}

	if req.Password == "" || bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)) != nil {
		s.recordLoginFailure(loginAttemptKey(ctx, req.Username))
		slog.Warn("Неверный пароль", "username", req.Username)
		return nil, status.Errorf(codes.Unauthenticated, "auth.login.error")
	}
	if user.Disabled {
		s.recordLoginFailure(loginAttemptKey(ctx, req.Username))
		return nil, status.Error(codes.Unauthenticated, "auth.login.error")
	}

	s.resetLoginAttempts(loginAttemptKey(ctx, req.Username))

	// Генерируем JWT токен
	token, err := s.generateToken(user)
	if err != nil {
		slog.Error("Ошибка при генерации токена", "error", err)
		return nil, status.Errorf(codes.Internal, "error_internal")
	}

	slog.Info("Успешный вход", "username", req.Username, "user_id", user.ID)

	return &proto.LoginResponse{
		Token:     token,
		ExpiresIn: int32(s.tokenHours * 3600),
		User: &proto.UserInfo{
			Id:                     int32(user.ID),
			Username:               user.Username,
			FullName:               user.FullName,
			Role:                   user.Role,
			Disabled:               user.Disabled,
			PasswordChangeRequired: user.PasswordChangeRequired,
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
		return nil, status.Error(codes.Unauthenticated, "auth.unauthorized")
	}

	if err := s.users.RevokeSessions(ctx, userID); err != nil {
		if errors.Is(err, models.ErrNotFound) {
			return nil, status.Error(codes.Unauthenticated, "auth.unauthorized")
		}
		slog.ErrorContext(ctx, "Ошибка при отзыве сессии", "error", err, "user_id", userID)
		return nil, status.Error(codes.Internal, "error_internal")
	}
	return &emptypb.Empty{}, nil
}

// ValidateToken проверяет JWT токен и возвращает claims
func (s *AuthServiceServer) ValidateToken(ctx context.Context, tokenString string) (jwt.MapClaims, error) {
	claims, _, err := validateToken(ctx, tokenString, s.jwtSecret, s.users)
	return claims, err
}

// RegisterUser регистрирует нового пользователя (только для администраторов)
func (s *AuthServiceServer) RegisterUser(ctx context.Context, req *proto.RegisterUserRequest) (*proto.UserInfo, error) {
	if _, err := s.adminActor(ctx); err != nil {
		return nil, err
	}
	slog.Info("Регистрация пользователя", "username", req.Username)

	// Проверяем, существует ли пользователь
	if _, err := s.users.UserByName(ctx, req.Username); err == nil {
		return nil, status.Error(codes.AlreadyExists, "error.already_exists")
	} else if !errors.Is(err, models.ErrNotFound) {
		return nil, status.Error(codes.Internal, "error_internal")
	}

	if err := validatePassword(req.Password); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%s", err.Error())
	}

	// Хешируем пароль
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		slog.Error("Ошибка при хешировании пароля", "error", err)
		return nil, status.Errorf(codes.Internal, "error_internal")
	}

	// Создаем пользователя
	user := models.User{
		Username:               req.Username,
		Password:               string(hashedPassword),
		FullName:               req.FullName,
		Role:                   "user", // По умолчанию роль user
		PasswordChangeRequired: true,
	}

	if err := s.users.CreateUser(ctx, &user); err != nil {
		slog.Error("Ошибка при создании пользователя", "error", err)
		return nil, status.Error(codes.Internal, "error.registration_failed")
	}

	slog.Info("Пользователь зарегистрирован", "user_id", user.ID, "username", user.Username)

	return &proto.UserInfo{
		Id:                     int32(user.ID),
		Username:               user.Username,
		FullName:               user.FullName,
		Role:                   user.Role,
		Disabled:               user.Disabled,
		PasswordChangeRequired: user.PasswordChangeRequired,
	}, nil
}

// GetCurrentUser возвращает информацию о текущем пользователе
func (s *AuthServiceServer) GetCurrentUser(ctx context.Context, req *proto.GetCurrentUserRequest) (*proto.UserInfo, error) {
	// Получаем user_id из контекста (должен быть добавлен middleware)
	userID, ok := ctx.Value(userKey).(uint)
	if !ok {
		return nil, status.Errorf(codes.Unauthenticated, "auth.unauthorized")
	}

	user, err := s.users.UserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, models.ErrNotFound) {
			return nil, status.Errorf(codes.NotFound, "auth.user_not_found")
		}
		return nil, status.Errorf(codes.Internal, "error_internal")
	}

	return &proto.UserInfo{
		Id:                     int32(user.ID),
		Username:               user.Username,
		FullName:               user.FullName,
		Role:                   user.Role,
		Disabled:               user.Disabled,
		PasswordChangeRequired: user.PasswordChangeRequired,
	}, nil
}

// ChangePassword меняет пароль текущего пользователя
func (s *AuthServiceServer) ChangePassword(ctx context.Context, req *proto.ChangePasswordRequest) (*proto.ChangePasswordResponse, error) {
	// Получаем user_id из контекста
	userID, ok := ctx.Value(userKey).(uint)
	if !ok {
		return nil, status.Errorf(codes.Unauthenticated, "auth.unauthorized")
	}

	slog.Info("Смена пароля", "user_id", userID)

	user, err := s.users.UserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, models.ErrNotFound) {
			return nil, status.Errorf(codes.NotFound, "auth.user_not_found")
		}
		return nil, status.Errorf(codes.Internal, "error_internal")
	}
	if user.Disabled {
		return nil, status.Error(codes.Unauthenticated, "auth.account_disabled")
	}

	// Проверяем старый пароль (если он установлен)
	if user.Password != "" {
		if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.OldPassword)); err != nil {
			slog.Warn("Неверный старый пароль", "user_id", userID)
			return nil, status.Error(codes.InvalidArgument, "auth.invalid_current_password")
		}
		if bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.NewPassword)) == nil {
			return nil, status.Error(codes.InvalidArgument, "auth.password_must_differ")
		}
	}

	if err := validatePassword(req.NewPassword); err != nil {
		return &proto.ChangePasswordResponse{Success: false, Message: err.Error()}, nil
	}

	// Хешируем новый пароль
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		slog.Error("Ошибка при хешировании нового пароля", "error", err)
		return nil, status.Errorf(codes.Internal, "error_internal")
	}

	if err := s.users.ChangePassword(ctx, user, string(hashedPassword)); err != nil {
		return nil, accountWriteError(err)
	}
	user.Password = string(hashedPassword)
	user.PasswordChangeRequired = false
	user.PasswordVersion++
	newToken, err := s.generateToken(user)
	if err != nil {
		return nil, status.Error(codes.Internal, "error_internal")
	}

	slog.Info("Пароль успешно изменен", "user_id", userID, "username", user.Username)

	return &proto.ChangePasswordResponse{
		Success:   true,
		Message:   "auth.password_changed",
		Token:     newToken,
		ExpiresIn: int32(s.tokenHours * 3600),
		User:      userInfo(user),
	}, nil
}

func (s *AuthServiceServer) adminActor(ctx context.Context) (models.User, error) {
	userID, ok := ctx.Value(userKey).(uint)
	if !ok {
		return models.User{}, status.Error(codes.Unauthenticated, "auth.unauthorized")
	}
	actor, err := s.users.UserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, models.ErrNotFound) {
			return models.User{}, status.Error(codes.Unauthenticated, "auth.unauthorized")
		}
		return models.User{}, status.Error(codes.Internal, "error_internal")
	}
	if actor.Disabled || actor.Role != "admin" {
		return models.User{}, status.Error(codes.PermissionDenied, "auth.permission_denied_admin")
	}
	return actor, nil
}

func userInfo(user models.User) *proto.UserInfo {
	return &proto.UserInfo{
		Id:                     int32(user.ID),
		Username:               user.Username,
		FullName:               user.FullName,
		Role:                   user.Role,
		Disabled:               user.Disabled,
		PasswordChangeRequired: user.PasswordChangeRequired,
	}
}

// ListUsers returns every non-deleted account to administrators.
func (s *AuthServiceServer) ListUsers(ctx context.Context, _ *proto.ListUsersRequest) (*proto.ListUsersResponse, error) {
	if _, err := s.adminActor(ctx); err != nil {
		return nil, err
	}
	users, err := s.users.ListUsers(ctx)
	if err != nil {
		return nil, status.Error(codes.Internal, "error_internal")
	}
	response := &proto.ListUsersResponse{Users: make([]*proto.UserInfo, 0, len(users))}
	for _, user := range users {
		response.Users = append(response.Users, userInfo(user))
	}
	return response, nil
}

// CreateManagedUser creates a regular user with a one-time password.
func (s *AuthServiceServer) CreateManagedUser(ctx context.Context, req *proto.CreateManagedUserRequest) (*proto.CreateManagedUserResponse, error) {
	if _, err := s.adminActor(ctx); err != nil {
		return nil, err
	}
	username := strings.TrimSpace(req.Username)
	if len(username) < 3 || len(username) > 50 {
		return nil, status.Error(codes.InvalidArgument, "auth.username_length")
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.FullName)) > 100 {
		return nil, status.Error(codes.InvalidArgument, "auth.fullname_length")
	}
	role := req.Role
	if role == "" {
		role = models.RoleUser
	}
	if role != models.RoleUser && role != models.RoleAnalyst {
		return nil, status.Error(codes.InvalidArgument, "auth.invalid_role")
	}
	for _, r := range username {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' {
			return nil, status.Error(codes.InvalidArgument, "auth.invalid_username_chars")
		}
	}

	if _, err := s.users.UserByName(ctx, username); err == nil {
		return nil, status.Error(codes.AlreadyExists, "error.already_exists")
	} else if !errors.Is(err, models.ErrNotFound) {
		return nil, status.Error(codes.Internal, "error_internal")
	}

	randomPassword := make([]byte, 24)
	if _, err := rand.Read(randomPassword); err != nil {
		return nil, status.Error(codes.Internal, "error_internal")
	}
	temporaryPassword := base64.RawURLEncoding.EncodeToString(randomPassword)
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(temporaryPassword), bcrypt.DefaultCost)
	if err != nil {
		return nil, status.Error(codes.Internal, "error_internal")
	}
	user := models.User{
		Username:               username,
		FullName:               strings.TrimSpace(req.FullName),
		Role:                   role,
		Password:               string(hashedPassword),
		PasswordChangeRequired: true,
	}
	if err := s.users.CreateUser(ctx, &user); err != nil {
		if errors.Is(err, models.ErrDuplicate) {
			return nil, status.Error(codes.AlreadyExists, "error.already_exists")
		}
		return nil, status.Error(codes.Internal, "error_internal")
	}
	slog.InfoContext(ctx, "Создан пользователь с временным паролем", "user_id", user.ID, "username", user.Username)
	return &proto.CreateManagedUserResponse{User: userInfo(user), TemporaryPassword: temporaryPassword}, nil
}

func (s *AuthServiceServer) SetUserDisabled(ctx context.Context, req *proto.SetUserDisabledRequest) (*proto.UserInfo, error) {
	actor, err := s.adminActor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Id <= 0 || uint(req.Id) == actor.ID {
		return nil, status.Error(codes.InvalidArgument, "auth.cannot_disable_self")
	}
	user, err := s.users.UserByID(ctx, uint(req.Id))
	if err != nil {
		if errors.Is(err, models.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "auth.user_not_found")
		}
		return nil, status.Error(codes.Internal, "error_internal")
	}
	if user.Role == "admin" {
		return nil, status.Error(codes.FailedPrecondition, "auth.cannot_disable_admin")
	}
	if user.Disabled == req.Disabled {
		return userInfo(user), nil
	}
	if err := s.users.SetUserDisabled(ctx, user, req.Disabled); err != nil {
		return nil, accountWriteError(err)
	}
	user.Disabled = req.Disabled
	user.PasswordVersion++
	return userInfo(user), nil
}

func (s *AuthServiceServer) DeleteManagedUser(ctx context.Context, req *proto.DeleteManagedUserRequest) (*proto.DeleteManagedUserResponse, error) {
	actor, err := s.adminActor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Id <= 0 || uint(req.Id) == actor.ID {
		return nil, status.Error(codes.InvalidArgument, "auth.cannot_delete_self")
	}
	user, err := s.users.UserByID(ctx, uint(req.Id))
	if err != nil {
		if errors.Is(err, models.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "auth.user_not_found")
		}
		return nil, status.Error(codes.Internal, "error_internal")
	}
	if user.Role == "admin" {
		return nil, status.Error(codes.FailedPrecondition, "auth.cannot_delete_admin")
	}
	if err := s.users.DeleteUser(ctx, user); err != nil {
		return nil, accountWriteError(err)
	}
	return &proto.DeleteManagedUserResponse{Success: true}, nil
}

func accountWriteError(err error) error {
	if errors.Is(err, models.ErrConflict) {
		return status.Error(codes.Aborted, "auth.account_changed")
	}
	return status.Error(codes.Internal, "error_internal")
}
