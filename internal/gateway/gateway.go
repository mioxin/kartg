package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/metrics"
)

// Config содержит конфигурацию для gateway
type Config struct {
	GRPCAddress         string
	HTTPAddress         string
	WebRoot             string
	TrustedIngressPeers []string
	ReadinessCheck      func() error
	Metrics             *metrics.Metrics
}

// Gateway представляет HTTP gateway сервер
type Gateway struct {
	mux        *runtime.ServeMux
	clientPool *ClientPool
	logger     *slog.Logger
	config     Config
	handler    http.Handler // Кэшированный handler с middleware
}

// ServeHTTP реализует интерфейс http.Handler
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.handler.ServeHTTP(w, r)
}

// ClientPool содержит пул gRPC клиентов
type ClientPool struct {
	conn            *grpc.ClientConn
	analyticsClient proto.AnalyticsServiceClient
	operationClient proto.OperationServiceClient
	cartridgeClient proto.CartridgeServiceClient
	authClient      proto.AuthServiceClient
}

func clientDialOptions(m *metrics.Metrics) []grpc.DialOption {
	return []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(m.ClientUnaryInterceptor()),
		grpc.WithStreamInterceptor(m.ClientStreamInterceptor()),
	}
}

// NewClientPool создает пул gRPC клиентов
func NewClientPool(ctx context.Context, grpcAddress string, m *metrics.Metrics) (*ClientPool, error) {
	opts := append(clientDialOptions(m), grpc.WithDefaultCallOptions(grpc.WaitForReady(true)))
	// nolint:staticcheck // grpc.DialContext устарел, но будет поддерживаться в 1.x
	conn, err := grpc.DialContext(ctx, grpcAddress, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create gRPC connection: %w", err)
	}

	return &ClientPool{
		conn:            conn,
		analyticsClient: proto.NewAnalyticsServiceClient(conn),
		operationClient: proto.NewOperationServiceClient(conn),
		cartridgeClient: proto.NewCartridgeServiceClient(conn),
		authClient:      proto.NewAuthServiceClient(conn),
	}, nil
}

// Close закрывает подключение
func (p *ClientPool) Close() error {
	if p.conn != nil {
		return p.conn.Close()
	}
	return nil
}

// NewGateway создает новый gateway сервер
func NewGateway(ctx context.Context, cfg Config) (*Gateway, error) {
	logger := slog.Default()

	if cfg.Metrics == nil {
		cfg.Metrics = metrics.NewMetrics()
	}

	pool, err := NewClientPool(ctx, cfg.GRPCAddress, cfg.Metrics)
	if err != nil {
		return nil, fmt.Errorf("failed to create client pool: %w", err)
	}

	g := &Gateway{
		mux: runtime.NewServeMux(runtime.WithMiddlewares(withMetricRoute), runtime.WithMetadata(func(ctx context.Context, r *http.Request) metadata.MD {
			return requestMetadata(r, cfg.TrustedIngressPeers...)
		})),
		clientPool: pool,
		logger:     logger,
		config:     cfg,
	}

	if err := g.registerHandlers(ctx); err != nil {
		if closeErr := pool.Close(); closeErr != nil {
			slog.Warn("ошибка закрытия gRPC connection pool", "error", closeErr)
		}
		return nil, err
	}

	baseHandler := i18n.LanguageMiddleware(withCORS(withCSRFProtection(withLoginCookie(withAuthMetadata(g.mux, g.config.TrustedIngressPeers...), g.config.TrustedIngressPeers...), g.config.TrustedIngressPeers...)))
	baseHandler = withHealthEndpoints(baseHandler, g.config.ReadinessCheck)
	baseHandler = withStaticFiles(baseHandler, g.config.WebRoot)
	baseHandler = cfg.Metrics.InstrumentHandler(baseHandler)
	g.handler = baseHandler

	return g, nil
}

func withMetricRoute(next runtime.HandlerFunc) runtime.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request, params map[string]string) {
		if pattern, ok := runtime.HTTPPattern(r.Context()); ok {
			metrics.SetHTTPRoute(r, strings.ReplaceAll(pattern.String(), "=*}", "}"))
		}
		next(w, r, params)
	}
}

// registerHandlers регистрирует все HTTP handlers
func (g *Gateway) registerHandlers(ctx context.Context) error {
	// Регистрируем handlers для gRPC сервисов
	handlers := []struct {
		name     string
		register func(context.Context, *runtime.ServeMux, string, []grpc.DialOption) error
	}{
		{"CartridgeService", proto.RegisterCartridgeServiceHandlerFromEndpoint},
		{"OperationService", proto.RegisterOperationServiceHandlerFromEndpoint},
		{"AnalyticsService", proto.RegisterAnalyticsServiceHandlerFromEndpoint},
		{"HealthService", proto.RegisterHealthServiceHandlerFromEndpoint},
		{"AuthService", proto.RegisterAuthServiceHandlerFromEndpoint},
		{"ModelService", proto.RegisterModelServiceHandlerFromEndpoint},
	}

	for _, h := range handlers {
		if err := h.register(ctx, g.mux, g.config.GRPCAddress, clientDialOptions(g.config.Metrics)); err != nil {
			return fmt.Errorf("failed to register %s: %w", h.name, err)
		}
	}

	// Регистрируем handlers для экспорта
	if err := g.mux.HandlePath("GET", proto.APIPrefix+"/export/refills", g.handleExportRefills()); err != nil {
		return fmt.Errorf("register export refills handler: %w", err)
	}
	if err := g.mux.HandlePath("GET", proto.APIPrefix+"/export/cartridge/{cartridge_id}/history", g.handleExportCartridgeHistory()); err != nil {
		return fmt.Errorf("register export cartridge history handler: %w", err)
	}
	// Handler для генерации акта выдачи
	if err := g.mux.HandlePath("POST", proto.APIPrefix+"/operations/generate-act", g.handleGenerateAct()); err != nil {
		return fmt.Errorf("register generate act handler: %w", err)
	}

	// Health check endpoints (legacy HTTP aliases)
	if err := g.mux.HandlePath("GET", "/healthz", g.handleHealthCheck); err != nil {
		return fmt.Errorf("register healthz handler: %w", err)
	}
	if err := g.mux.HandlePath("GET", proto.APIPrefix+"/health", g.handleHealthCheck); err != nil {
		return fmt.Errorf("register api health handler: %w", err)
	}

	return nil
}

// Start запускает HTTP сервер
func (g *Gateway) Start() error {
	handler := g.handler

	g.logger.Info("HTTP Gateway started",
		"address", g.config.HTTPAddress,
		"grpc_address", g.config.GRPCAddress)

	return http.ListenAndServe(g.config.HTTPAddress, handler)
}

// Close закрывает gateway
func (g *Gateway) Close() error {
	return g.clientPool.Close()
}

// Run запускает HTTP gateway сервер (обратная совместимость)
func Run(ctx context.Context, cfg Config) error {
	gw, err := NewGateway(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() {
		if err := gw.Close(); err != nil {
			gw.logger.Error("ошибка закрытия gateway", "error", err)
		}
	}()

	return gw.Start()
}

// handleExportRefills обрабатывает запросы на экспорт статистики заправок
func (g *Gateway) handleExportRefills() func(http.ResponseWriter, *http.Request, map[string]string) {
	return func(w http.ResponseWriter, r *http.Request, pathParams map[string]string) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()

		// Получаем параметры
		format := r.URL.Query().Get("format")
		if format == "" {
			format = "csv"
		}

		periodStart, err := parseDate(r.URL.Query().Get("period_start"))
		if err != nil {
			g.sendError(w, r, "error.invalid_request", http.StatusBadRequest)
			return
		}

		periodEnd, err := parseDate(r.URL.Query().Get("period_end"))
		if err != nil {
			g.sendError(w, r, "error.invalid_request", http.StatusBadRequest)
			return
		}

		// Если период не указан, используем текущий месяц
		if periodStart == nil {
			now := time.Now()
			t := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
			periodStart = &t
		}
		if periodEnd == nil {
			now := time.Now()
			periodEnd = &now
		} else {
			endOfDay := time.Date(periodEnd.Year(), periodEnd.Month(), periodEnd.Day(), 23, 59, 59, int(999*time.Millisecond), periodEnd.Location())
			periodEnd = &endOfDay
		}

		// Запрос к gRPC сервису
		resp, err := g.clientPool.analyticsClient.ExportRefillsStats(ctx, &proto.ExportRefillsStatsRequest{
			PeriodStart: timestamppb.New(*periodStart),
			PeriodEnd:   timestamppb.New(*periodEnd),
			Format:      format,
		})
		if err != nil {
			g.logger.Error("Export refills stats failed",
				"error", err,
				"format", format,
				"period_start", periodStart.Format("2006-01-02"),
				"period_end", periodEnd.Format("2006-01-02"))
			g.sendError(w, r, "export.error", http.StatusInternalServerError)
			return
		}

		// Отправляем файл
		filename := fmt.Sprintf("refills_stats_%s_%s.%s",
			periodStart.Format("20060102"),
			periodEnd.Format("20060102"),
			format,
		)
		g.sendFile(w, resp.Value, filename, format)
	}
}

// handleExportCartridgeHistory обрабатывает запросы на экспорт истории картриджа
func (g *Gateway) handleExportCartridgeHistory() func(http.ResponseWriter, *http.Request, map[string]string) {
	return func(w http.ResponseWriter, r *http.Request, pathParams map[string]string) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()

		cartridgeID := pathParams["cartridge_id"]
		if cartridgeID == "" {
			g.sendError(w, r, "error.invalid_request", http.StatusBadRequest)
			return
		}

		format := r.URL.Query().Get("format")
		if format == "" {
			format = "csv"
		}

		// Запрос к gRPC сервису
		resp, err := g.clientPool.operationClient.ExportCartridgeHistory(ctx, &proto.ExportCartridgeHistoryRequest{
			CartridgeId: cartridgeID,
			Format:      format,
		})
		if err != nil {
			g.logger.Error("Export cartridge history failed",
				"error", err,
				"cartridge_id", cartridgeID,
				"format", format)
			g.sendError(w, r, "export.error", http.StatusInternalServerError)
			return
		}

		// Отправляем файл
		filename := fmt.Sprintf("cartridge_%s_history.%s", cartridgeID, format)
		g.sendFile(w, resp.Value, filename, format)
	}
}

// handleGenerateAct обрабатывает запросы на генерацию акта выдачи
func (g *Gateway) handleGenerateAct() func(http.ResponseWriter, *http.Request, map[string]string) {
	return func(w http.ResponseWriter, r *http.Request, pathParams map[string]string) {
		if r.Method != http.MethodPost {
			g.sendError(w, r, "error.method_not_allowed", http.StatusMethodNotAllowed)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()

		// Читаем тело запроса
		body, err := io.ReadAll(r.Body)
		if err != nil {
			g.sendError(w, r, "error.invalid_request", http.StatusBadRequest)
			return
		}
		defer func() {
			if err := r.Body.Close(); err != nil {
				g.logger.Warn("ошибка закрытия request body", "error", err)
			}
		}()

		var req proto.GenerateActRequest
		if err := json.Unmarshal(body, &req); err != nil {
			g.sendError(w, r, "error.invalid_request", http.StatusBadRequest)
			return
		}

		// Запрос к gRPC сервису
		resp, err := g.clientPool.operationClient.GenerateAct(ctx, &req)
		if err != nil {
			g.logger.Error("Generate act failed", "error", err)
			st, _ := status.FromError(err)
			switch st.Code() {
			case codes.InvalidArgument:
				g.sendError(w, r, st.Message(), http.StatusBadRequest)
			case codes.NotFound:
				g.sendError(w, r, st.Message(), http.StatusNotFound)
			case codes.FailedPrecondition:
				g.sendError(w, r, st.Message(), http.StatusConflict)
			default:
				g.sendError(w, r, st.Message(), http.StatusInternalServerError)
			}
			return
		}

		// Отправляем HTML напрямую
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(resp.Value)))
		if _, err := w.Write(resp.Value); err != nil {
			g.logger.Error("Failed to write response", "error", err)
		}
	}
}

// handleHealthCheck обрабатывает запросы на проверку работоспособности
func (g *Gateway) handleHealthCheck(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	// Простой ответ 200 OK для проверки работоспособности
	w.WriteHeader(http.StatusOK)
	if _, err := io.WriteString(w, "OK"); err != nil {
		g.logger.Warn("ошибка записи health response", "error", err)
	}
}

// parseDate парсит дату из строки
func parseDate(dateStr string) (*time.Time, error) {
	if dateStr == "" {
		return nil, nil
	}
	t, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// sendFile отправляет файл с правильными заголовками
func (g *Gateway) sendFile(w http.ResponseWriter, data []byte, filename string, format string) {
	contentType := "text/csv; charset=utf-8"
	if format != "csv" {
		contentType = "text/plain; charset=utf-8"
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))

	// Используем буферизированную запись для эффективности
	buf := &bytes.Buffer{}
	buf.Write(data)
	if _, err := w.Write(buf.Bytes()); err != nil {
		g.logger.Error("Failed to write response", "error", err)
	}
}

// sendError отправляет ошибку с локализацией
func (g *Gateway) sendError(w http.ResponseWriter, r *http.Request, message string, statusCode int) {
	// Для простых ошибок используем plain text с локализацией
	translated := i18n.T(r.Context(), message, nil)
	http.Error(w, translated, statusCode)
}

// withCORS добавляет ограниченные CORS-заголовки.
func withCORS(handler http.Handler, trustedIngressPeers ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		isTLS := r.TLS != nil
		if ingressPeerTrusted(r.RemoteAddr, trustedIngressPeers) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			isTLS = true
		}
		if isTLS {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		if origin := r.Header.Get("Origin"); origin != "" && sameOrigin(origin, r.Host, isTLS) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		handler.ServeHTTP(w, r)
	})
}

// withAuthMetadata добавляет bearer или HttpOnly cookie в gRPC metadata.
func withAuthMetadata(handler http.Handler, trustedIngressPeers ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		md := requestMetadata(r, trustedIngressPeers...)
		if len(md) > 0 {
			r = r.WithContext(metadata.NewOutgoingContext(r.Context(), md))
		}
		handler.ServeHTTP(w, r)
	})
}

func requestMetadata(r *http.Request, trustedIngressPeers ...string) metadata.MD {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		if cookie, err := r.Cookie("kartg_session"); err == nil {
			authHeader = "Bearer " + cookie.Value
		}
	}
	pairs := make([]string, 0, 8)
	if authHeader != "" {
		pairs = append(pairs, "authorization", authHeader)
	}
	// Передаем локаль в gRPC metadata
	if lang := r.Header.Get("Accept-Language"); lang != "" {
		pairs = append(pairs, "accept-language", lang)
	}
	if lang := r.URL.Query().Get("lang"); lang != "" {
		pairs = append(pairs, "lang", lang)
	}
	if ingressPeerTrusted(r.RemoteAddr, trustedIngressPeers) {
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			if clientIP := firstValidForwardedIP(forwarded); clientIP != "" {
				pairs = append(pairs, "x-forwarded-for", clientIP, "x-trusted-ingress", "true")
			}
		} else if realIP := r.Header.Get("X-Real-IP"); realIP != "" {
			if clientIP := validIP(realIP); clientIP != "" {
				pairs = append(pairs, "x-real-ip", clientIP, "x-trusted-ingress", "true")
			}
		}
	}
	return metadata.Pairs(pairs...)
}

func ingressPeerTrusted(remoteAddr string, trustedPeers []string) bool {
	if len(trustedPeers) == 0 {
		return false
	}
	host := remoteAddr
	if parsedHost, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = parsedHost
	}
	peerIP := net.ParseIP(strings.Trim(host, "[]"))
	if peerIP == nil {
		return false
	}
	for _, trusted := range trustedPeers {
		trusted = strings.TrimSpace(trusted)
		if trusted == "" {
			continue
		}
		if _, network, err := net.ParseCIDR(trusted); err == nil {
			if network.Contains(peerIP) {
				return true
			}
			continue
		}
		if trustedIP := net.ParseIP(trusted); trustedIP != nil && trustedIP.Equal(peerIP) {
			return true
		}
	}
	return false
}

func firstValidForwardedIP(value string) string {
	for _, candidate := range strings.Split(value, ",") {
		if ip := validIP(candidate); ip != "" {
			return ip
		}
	}
	return ""
}

func validIP(value string) string {
	value = strings.TrimSpace(value)
	if ip := net.ParseIP(value); ip != nil {
		return ip.String()
	}
	return ""
}

type loginResponseCapture struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (w *loginResponseCapture) Header() http.Header { return w.header }
func (w *loginResponseCapture) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *loginResponseCapture) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(data)
}

func withLoginCookie(next http.Handler, trustedIngressPeers ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capture := &loginResponseCapture{header: make(http.Header)}
		next.ServeHTTP(capture, r)
		for key, values := range capture.header {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		if r.URL.Path == proto.APIPrefix+"/auth/logout" && (capture.status == http.StatusOK || capture.status == http.StatusNoContent) {
			secure := r.TLS != nil
			if ingressPeerTrusted(r.RemoteAddr, trustedIngressPeers) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
				secure = true
			}
			http.SetCookie(w, &http.Cookie{Name: "kartg_session", Value: "", Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: -1, Expires: time.Unix(1, 0)})
		}
		if (r.URL.Path == proto.APIPrefix+"/auth/login" || r.URL.Path == proto.APIPrefix+"/auth/change-password") && capture.status == http.StatusOK {
			var response struct {
				Token string `json:"token"`
			}
			if json.Unmarshal(capture.body.Bytes(), &response) == nil && response.Token != "" {
				secure := r.TLS != nil
				if ingressPeerTrusted(r.RemoteAddr, trustedIngressPeers) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
					secure = true
				}
				http.SetCookie(w, &http.Cookie{Name: "kartg_session", Value: response.Token, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
			}
		}
		status := capture.status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		_, _ = w.Write(capture.body.Bytes())
	})
}

func withCSRFProtection(next http.Handler, trustedIngressPeers ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			origin := r.Header.Get("Origin")
			isTLS := r.TLS != nil
			if ingressPeerTrusted(r.RemoteAddr, trustedIngressPeers) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
				isTLS = true
			}
			if !sameOrigin(origin, r.Host, isTLS) {
				http.Error(w, "cross-origin request rejected", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func sameOrigin(origin, requestHost string, isTLS bool) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if (u.Scheme == "https") != isTLS {
		return false
	}
	originHost := normalizeOriginHost(u.Host, u.Scheme)
	return strings.EqualFold(originHost, normalizeOriginHost(requestHost, u.Scheme))
}

func normalizeOriginHost(host, scheme string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	if parsedHost, port, err := net.SplitHostPort(host); err == nil {
		if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
			return parsedHost
		}
		return parsedHost + ":" + port
	}
	return strings.Trim(host, "[]")
}

func withHealthEndpoints(next http.Handler, readinessCheck func() error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/livez":
			metrics.SetHTTPRoute(r, "/livez")
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
			return
		case "/readyz":
			metrics.SetHTTPRoute(r, "/readyz")
			if readinessCheck == nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if err := readinessCheck(); err != nil {
				slog.Warn("readiness check failed", "error", err)
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ready"))
			return
		default:
			next.ServeHTTP(w, r)
		}
	})
}

func withStaticFiles(next http.Handler, webRoot string) http.Handler {
	if strings.TrimSpace(webRoot) == "" {
		return next
	}
	indexPath := filepath.Join(webRoot, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		return next
	}

	absoluteWebRoot, err := filepath.Abs(webRoot)
	if err != nil {
		return next
	}
	fileServer := http.FileServer(http.Dir(absoluteWebRoot))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pathValue := r.URL.Path
		if strings.HasPrefix(pathValue, "/api/") || strings.HasPrefix(pathValue, "/"+proto.APIVersion+"/") || strings.HasPrefix(pathValue, "/swagger") || pathValue == "/health" || pathValue == "/livez" || pathValue == "/readyz" || pathValue == "/metrics" || strings.HasPrefix(pathValue, "/kartg.") {
			next.ServeHTTP(w, r)
			return
		}

		if strings.Contains(pathValue, "\\") || strings.ContainsRune(pathValue, '\x00') {
			http.NotFound(w, r)
			return
		}
		for _, segment := range strings.Split(pathValue, "/") {
			if segment == ".." {
				http.NotFound(w, r)
				return
			}
		}
		cleanPath := path.Clean(pathValue)

		requested := filepath.Join(absoluteWebRoot, filepath.FromSlash(strings.TrimPrefix(cleanPath, "/")))
		requestedAbs, err := filepath.Abs(requested)
		if err != nil || (requestedAbs != absoluteWebRoot && !strings.HasPrefix(requestedAbs, absoluteWebRoot+string(os.PathSeparator))) {
			http.NotFound(w, r)
			return
		}

		if pathValue != "/" {
			if info, err := os.Stat(requested); err == nil && !info.IsDir() {
				metrics.SetHTTPRoute(r, "static")
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		metrics.SetHTTPRoute(r, "static")
		http.ServeFile(w, r, indexPath)
	})
}
