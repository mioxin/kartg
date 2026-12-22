package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/reflection"
	"gorm.io/gorm"

	"github.com/joho/godotenv"
	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/database"
	"github.com/mioxin/kartg/internal/gateway"
	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	"github.com/mioxin/kartg/internal/service"
)

var (
	version   = "dev" // будет переопределено при сборке
	commit    = "none"
	buildDate = "unknown"
)

// Config содержит конфигурацию сервера
type Config struct {
	DBPath              string
	GRPCPort            string
	HTTPPort            string
	MetricsAddr         string
	LogLevel            string
	JWTSecret           string
	AdminPassword       string
	TrustedIngressPeers []string
	Lang                string
	Customer            string
	Supplier            string
	Version             bool
}

// loadConfig загружает конфигурацию из флагов и переменных окружения
func loadConfig() *Config {
	// Получаем язык из переменной окружения или используем русский по умолчанию
	defaultLang := getEnv("LANG_CHOICE", getEnv("LANG", "ru"))
	if len(defaultLang) >= 2 {
		defaultLang = defaultLang[:2]
	}
	if defaultLang != "ru" && defaultLang != "en" {
		defaultLang = "ru"
	}

	// Создаем новый FlagSet для контроля над выводом help
	fs := flag.NewFlagSet(os.Args[0], flag.ExitOnError)

	// Проверяем, указан ли флаг -lang в аргументах командной строки
	cmdLang := defaultLang
	for i, arg := range os.Args[1:] {
		if arg == "-lang" && i+2 < len(os.Args) {
			cmdLang = os.Args[i+2]
		} else if strings.HasPrefix(arg, "-lang=") {
			cmdLang = strings.TrimPrefix(arg, "-lang=")
		}
	}
	if cmdLang != "ru" && cmdLang != "en" {
		cmdLang = defaultLang
	}

	// Определяем все флаги с локализованными описаниями на выбранном языке
	lang := fs.String("lang", defaultLang, i18n.TR(i18n.Language(cmdLang), "cli.flag.lang", nil))
	dbPath := fs.String("db-path", getEnv("DB_PATH", "data/kartg.db"), i18n.TR(i18n.Language(cmdLang), "cli.flag.db_path", nil))
	grpcPort := fs.String("grpc-port", getEnv("GRPC_PORT", "50051"), i18n.TR(i18n.Language(cmdLang), "cli.flag.grpc_port", nil))
	httpPort := fs.String("http-port", getEnv("HTTP_PORT", "8080"), i18n.TR(i18n.Language(cmdLang), "cli.flag.http_port", nil))
	logLevel := fs.String("log-level", getEnv("LOG_LEVEL", "info"), i18n.TR(i18n.Language(cmdLang), "cli.flag.log_level", nil))
	jwtSecret := fs.String("jwt-secret", getEnv("JWT_SECRET", ""), i18n.TR(i18n.Language(cmdLang), "cli.flag.jwt_secret", nil))
	adminPassword := fs.String("admin-password", getEnv("ADMIN_PASSWORD", ""), i18n.TR(i18n.Language(cmdLang), "cli.flag.admin_password", nil))
	customer := fs.String("customer", getEnv("CUSTOMER", `DEFAULT CUSTOMER`), i18n.TR(i18n.Language(cmdLang), "cli.flag.customer", nil))
	supplier := fs.String("supplier", getEnv("SUPPLIER", `DEFAULT SUPPLIER`), i18n.TR(i18n.Language(cmdLang), "cli.flag.supplier", nil))
	version := fs.Bool("version", false, i18n.TR(i18n.Language(cmdLang), "cli.flag.version", nil))

	if err := fs.Parse(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing flags: %v\n", err)
		os.Exit(1)
	}

	// Если язык указан в аргументах, используем его
	actualLang := *lang
	if actualLang != "ru" && actualLang != "en" {
		actualLang = defaultLang
	}

	trustedIngressPeers := make([]string, 0)
	for _, peer := range strings.Split(getEnv("TRUSTED_INGRESS_PEERS", ""), ",") {
		if peer = strings.TrimSpace(peer); peer != "" {
			trustedIngressPeers = append(trustedIngressPeers, peer)
		}
	}

	return &Config{
		DBPath:              *dbPath,
		GRPCPort:            *grpcPort,
		HTTPPort:            *httpPort,
		MetricsAddr:         getEnv("METRICS_ADDR", "127.0.0.1:9090"),
		LogLevel:            *logLevel,
		JWTSecret:           *jwtSecret,
		AdminPassword:       *adminPassword,
		TrustedIngressPeers: trustedIngressPeers,
		Lang:                actualLang,
		Customer:            *customer,
		Supplier:            *supplier,
		Version:             *version,
	}
}

// setupLogging настраивает логирование
func setupLogging(level string) {
	var logLevel slog.Level
	switch level {
	case "debug":
		logLevel = slog.LevelDebug
	case "info":
		logLevel = slog.LevelInfo
	case "warn":
		logLevel = slog.LevelWarn
	case "error":
		logLevel = slog.LevelError
	default:
		logLevel = slog.LevelInfo
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel})))
}

// validateConfig проверяет конфигурацию
func validateConfig(cfg *Config) error {
	// JWT_SECRET обязателен для production
	if cfg.JWTSecret == "" {
		return fmt.Errorf("JWT_SECRET environment variable is required. Generate one with: openssl rand -base64 32")
	}

	// Минимальная длина JWT_SECRET
	if len(cfg.JWTSecret) < 32 {
		return fmt.Errorf("JWT_SECRET must be at least 32 characters long for security")
	}

	if getEnv("KARTG_ENV", "") == "production" && cfg.AdminPassword == "" {
		return fmt.Errorf("ADMIN_PASSWORD is required in production")
	}

	return nil
}

// createDefaultAdmin создает пользователя admin с паролем из CLI (если указан)
func createDefaultAdmin(db *gorm.DB, adminPassword string) error {
	var admin models.User
	result := db.Unscoped().Where("username = ?", "admin").First(&admin)
	if result.Error != nil && result.Error != gorm.ErrRecordNotFound {
		return fmt.Errorf("failed to find admin user: %w", result.Error)
	}
	if result.Error == gorm.ErrRecordNotFound {
		if adminPassword == "" {
			return fmt.Errorf("ADMIN_PASSWORD is required to create the admin account")
		}
		if err := service.ValidatePassword(adminPassword); err != nil {
			return fmt.Errorf("invalid admin password: %w", err)
		}
		hashedPassword, err := bcrypt.GenerateFromPassword([]byte(adminPassword), bcrypt.DefaultCost)
		if err != nil {
			return fmt.Errorf("failed to hash admin password: %w", err)
		}
		admin = models.User{Username: "admin", Password: string(hashedPassword), FullName: "Administrator", Role: "admin"}
		if err := db.Create(&admin).Error; err != nil {
			return fmt.Errorf("failed to create admin user: %w", err)
		}
		slog.Info("✅ Создан пользователь admin с начальным паролем")
		return nil
	}
	if admin.DeletedAt.Valid {
		return fmt.Errorf("admin account is deleted and cannot be initialized")
	}
	if admin.Password != "" {
		return nil
	}
	if adminPassword == "" {
		return fmt.Errorf("ADMIN_PASSWORD is required to initialize the admin account")
	}
	if err := service.ValidatePassword(adminPassword); err != nil {
		return fmt.Errorf("invalid admin password: %w", err)
	}
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(adminPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("failed to hash admin password: %w", err)
	}
	result = db.Model(&models.User{}).Where("id = ? AND password = ?", admin.ID, "").Updates(map[string]interface{}{
		"password":         string(hashedPassword),
		"password_version": gorm.Expr("password_version + 1"),
	})
	if result.Error != nil {
		return fmt.Errorf("failed to initialize admin password: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		var initialized models.User
		if err := db.First(&initialized, admin.ID).Error; err != nil {
			return fmt.Errorf("failed to verify admin initialization: %w", err)
		}
		if initialized.Password == "" {
			return fmt.Errorf("admin account was not initialized")
		}
		return nil
	}
	slog.Info("✅ Установлен начальный пароль для admin")

	return nil
}

// createDefaultUser создает пользователя user с пустым паролем
func createDefaultUser(db *gorm.DB) error {
	if getEnv("KARTG_ENV", "") == "production" {
		return nil
	}

	var count int64
	if err := db.Unscoped().Model(&models.User{}).Where("username = ?", "user").Count(&count).Error; err != nil {
		return fmt.Errorf("failed to check legacy user: %w", err)
	}
	if count > 0 {
		return nil
	}
	user := models.User{
		Username: "user",
		Password: "",
		FullName: "User",
		Role:     "user",
	}
	if err := db.Create(&user).Error; err != nil {
		return fmt.Errorf("failed to create user user: %w", err)
	}
	slog.Info("✅ Создан пользователь user (без пароля)")
	return nil
}

// initDatabase инициализирует подключение к базе данных и выполняет миграцию
func initDatabase(cfg *Config, m *metrics.Metrics) (*gorm.DB, error) {
	db, err := database.New(database.Config{
		DBPath:   cfg.DBPath,
		LogLevel: cfg.LogLevel,
		Metrics:  m,
	})
	if err != nil {
		return nil, err
	}

	// Выполняем миграцию моделей
	if err := db.AutoMigrate(&models.Cartridge{}, &models.Transaction{}, &models.User{}, &models.CartridgeModel{}); err != nil {
		return nil, fmt.Errorf("ошибка миграции моделей: %w", err)
	}

	return db, nil
}

// initDefaultUsers создает пользователей по умолчанию
func initDefaultUsers(db *gorm.DB, adminPassword string) error {
	// Создаем пользователя admin по умолчанию (с паролем из CLI если указан)
	if err := createDefaultAdmin(db, adminPassword); err != nil {
		return fmt.Errorf("ошибка создания пользователя admin: %w", err)
	}

	// Создаем пользователя user по умолчанию
	if err := createDefaultUser(db); err != nil {
		return fmt.Errorf("ошибка создания пользователя user: %w", err)
	}

	return nil
}

func streamRecoveryInterceptor(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	_, err := service.RecoveryInterceptor(stream.Context(), nil, &grpc.UnaryServerInfo{FullMethod: info.FullMethod}, func(context.Context, any) (any, error) {
		return nil, handler(srv, stream)
	})
	return err
}

func grpcInterceptors(cfg *Config, db *gorm.DB, m *metrics.Metrics) ([]grpc.UnaryServerInterceptor, []grpc.StreamServerInterceptor) {
	return []grpc.UnaryServerInterceptor{
		service.RecoveryInterceptor,
		m.ServerUnaryInterceptor(),
		service.LoggingInterceptor,
		service.AuthInterceptor([]byte(cfg.JWTSecret), db),
		// Внутренний recovery позволяет метрикам учесть панику обработчика как Internal.
		service.RecoveryInterceptor,
	}, []grpc.StreamServerInterceptor{
		streamRecoveryInterceptor,
		m.ServerStreamInterceptor(),
	}
}

func startMetrics(addr string, m *metrics.Metrics, errs chan<- error) (*http.Server, error) {
	if addr == "" {
		return nil, nil
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("metrics listener: %w", err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", m.HTTPHandler())
	server := &http.Server{Addr: listener.Addr().String(), Handler: mux, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			errs <- fmt.Errorf("metrics: %w", err)
		}
	}()
	return server, nil
}

// runServers запускает gRPC и HTTP серверы
func runServers(ctx context.Context, cfg *Config, db *gorm.DB, m *metrics.Metrics) (<-chan error, <-chan error, func(), error) {
	// Создаем сервис авторизации с безопасным JWT secret
	authService := service.NewAuthServiceServer(service.AuthConfig{
		DB:         db,
		JWTSecret:  cfg.JWTSecret,
		TokenHours: 24,
	})

	// Создаем репозиторий для соблюдения DIP
	cartridgeRepo := service.NewGORMRepository(db)

	// Создаем gRPC сервер с interceptors и keepalive
	unary, stream := grpcInterceptors(cfg, db, m)
	grpcServer := grpc.NewServer(
		grpc.ChainUnaryInterceptor(unary...),
		grpc.ChainStreamInterceptor(stream...),
		grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:    30 * time.Second, // Ping interval for idle connections
			Timeout: 10 * time.Second, // Ping ack timeout
		}),
	)

	// Регистрируем сервисы
	proto.RegisterCartridgeServiceServer(grpcServer, service.NewCartridgeServiceServer(cartridgeRepo, m))
	proto.RegisterOperationServiceServer(grpcServer, service.NewOperationServiceServer(db, cfg.Customer, cfg.Supplier, m))
	proto.RegisterAnalyticsServiceServer(grpcServer, service.NewAnalyticsServiceServer(db, m))
	proto.RegisterHealthServiceServer(grpcServer, service.NewHealthServiceServer())
	proto.RegisterAuthServiceServer(grpcServer, authService)
	proto.RegisterModelServiceServer(grpcServer, service.NewModelServiceServer(db))

	m.InitializeGRPCMetrics(grpcServer)

	// Включаем reflection только для отладки (не в production)
	if os.Getenv("KARTG_ENV") != "production" {
		reflection.Register(grpcServer)
		slog.Info("gRPC reflection enabled (development mode)")
	} else {
		slog.Info("gRPC reflection disabled (production mode)")
	}

	// Запускаем gRPC сервер
	grpcAddr := ":" + cfg.GRPCPort
	grpcListener, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("не удалось создать listener: %w", err)
	}

	httpErr := make(chan error, 2)
	metricsServer, err := startMetrics(cfg.MetricsAddr, m, httpErr)
	if err != nil {
		_ = grpcListener.Close()
		return nil, nil, nil, err
	}

	// Канал для ошибок gRPC сервера
	grpcErr := make(chan error, 1)
	go func() {
		slog.Info("gRPC сервер запущен", "address", grpcAddr)
		if err := grpcServer.Serve(grpcListener); err != nil {
			slog.Error("Ошибка gRPC сервера", "error", err)
			grpcErr <- err
		}
	}()

	// Создаем HTTP сервер с правильным shutdown
	httpAddr := ":" + cfg.HTTPPort
	httpServer := &http.Server{
		Addr:         httpAddr,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		slog.Info("HTTP Gateway запущен", "address", httpAddr)

		// Создаем gateway с правильным контекстом
		webRoot := os.Getenv("WEB_ROOT")
		if webRoot == "" {
			webRoot = "web"
		}
		if _, err := os.Stat(filepath.Join(webRoot, "index.html")); err != nil {
			webRoot = ""
		}
		gw, err := gateway.NewGateway(ctx, gateway.Config{
			Metrics:             m,
			GRPCAddress:         "localhost" + grpcAddr,
			HTTPAddress:         httpAddr,
			WebRoot:             webRoot,
			TrustedIngressPeers: cfg.TrustedIngressPeers,
			ReadinessCheck: func() error {
				sqlDB, err := db.DB()
				if err != nil {
					return err
				}
				return sqlDB.PingContext(ctx)
			},
		})
		if err != nil {
			slog.Error("Ошибка создания gateway", "error", err)
			httpErr <- err
			return
		}
		defer func() {
			if err := gw.Close(); err != nil {
				slog.Warn("ошибка закрытия gateway", "error", err)
			}
		}()

		httpServer.Handler = gw
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("Ошибка HTTP Gateway", "error", err)
			httpErr <- err
		}
	}()

	// Функция остановки серверов
	shutdown := func() {
		slog.Info("Остановка сервера...")

		// Graceful shutdown
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()

		if metricsServer != nil {
			if err := metricsServer.Shutdown(shutdownCtx); err != nil {
				slog.Error("Ошибка остановки сервера метрик", "error", err)
			}
		}

		// Останавливаем gRPC сервер
		gracefulStop := make(chan struct{})
		go func() {
			grpcServer.GracefulStop()
			close(gracefulStop)
		}()

		select {
		case <-gracefulStop:
			slog.Info("gRPC сервер остановлен")
		case <-shutdownCtx.Done():
			slog.Warn("Принудительная остановка gRPC сервера")
			grpcServer.Stop()
		}

		// Останавливаем HTTP сервер с shutdown
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			slog.Error("Ошибка при остановке HTTP сервера", "error", err)
		} else {
			slog.Info("HTTP сервер остановлен")
		}

		slog.Info("Сервер остановлен")
	}

	return grpcErr, httpErr, shutdown, nil
}

func main() {
	// Инициализация локализатора (должна быть до loadConfig)
	if err := i18n.InitLocalizer(); err != nil {
		log.Fatalf("Ошибка инициализации локализатора: %v", err)
	}

	// Попытка загрузить переменные из .env (не фейлим при отсутствии)
	cwd, err := os.Getwd()
	if err != nil {
		slog.Warn("Не удалось определить рабочую директорию", "error", err)
	} else {
		dotenvPath := filepath.Join(cwd, ".env")
		if err := godotenv.Load(dotenvPath); err == nil {
			slog.Info("Loaded .env file", "path", dotenvPath)
		} else {
			slog.Info("No .env file loaded", "path", dotenvPath, "error", err)
		}
	}

	// Загрузка конфигурации
	cfg := loadConfig()

	if cfg.Version {
		fmt.Printf("kartg version: %s, \ncommit: %s, \nbuilt: %s\n", version, commit, buildDate)
		return
	}

	// Настройка логирования
	setupLogging(cfg.LogLevel)

	// Валидация конфигурации
	if err := validateConfig(cfg); err != nil {
		log.Fatalf("Ошибка конфигурации: %v", err)
	}

	slog.Info(fmt.Sprintf("Запуск сервера kartg \nversion: %s\ncommit: %s\nbuilt: %s\n", version, commit, buildDate),
		"db_path", cfg.DBPath,
		"grpc_port", cfg.GRPCPort,
		"http_port", cfg.HTTPPort,
		"log_level", cfg.LogLevel)

	// Создаем метрики до инициализации БД
	m := metrics.NewMetrics()

	// Инициализация базы данных
	db, err := initDatabase(cfg, m)
	if err != nil {
		log.Fatalf("Не удалось подключиться к базе данных: %v", err)
	}

	// Создание пользователей по умолчанию
	if err := initDefaultUsers(db, cfg.AdminPassword); err != nil {
		log.Fatalf("Ошибка создания пользователей: %v", err)
	}

	// Контекст для graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Запуск серверов
	grpcErr, httpErr, shutdown, err := runServers(ctx, cfg, db, m)
	if err != nil {
		log.Fatalf("Ошибка запуска серверов: %v", err)
	}

	// Обработка сигналов завершения
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	// Ждем сигнала или ошибки
	select {
	case sig := <-quit:
		slog.Info("Получен сигнал завершения", "signal", sig.String())
	case err := <-grpcErr:
		if err != nil {
			slog.Error("gRPC сервер завершился с ошибкой", "error", err)
		}
	case err := <-httpErr:
		if err != nil {
			slog.Error("HTTP сервер завершился с ошибкой", "error", err)
		}
	}

	shutdown()
}

// getEnv возвращает значение переменной окружения или значение по умолчанию
func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultValue
}
