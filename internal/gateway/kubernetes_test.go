package gateway

import (
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	"github.com/mioxin/kartg/api/proto"
)

func TestWithHealthEndpoints(t *testing.T) {
	backend := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "backend", http.StatusTeapot)
	})

	t.Run("live returns 200 without database", func(t *testing.T) {
		handler := withHealthEndpoints(backend, func() error {
			return errors.New("database unavailable")
		})
		req := httptest.NewRequest(http.MethodGet, "/livez", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("got status %d, want %d", w.Code, http.StatusOK)
		}
	})

	t.Run("ready returns 503 when database is unavailable", func(t *testing.T) {
		handler := withHealthEndpoints(backend, func() error {
			return errors.New("database unavailable")
		})
		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("got status %d, want %d", w.Code, http.StatusServiceUnavailable)
		}
	})

	t.Run("ready returns 200 when database is available", func(t *testing.T) {
		handler := withHealthEndpoints(backend, func() error { return nil })
		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("got status %d, want %d", w.Code, http.StatusOK)
		}
	})

	t.Run("health remains delegated", func(t *testing.T) {
		handler := withHealthEndpoints(backend, func() error { return nil })
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusTeapot {
			t.Fatalf("got status %d, want %d", w.Code, http.StatusTeapot)
		}
	})
}

func TestWithStaticFiles(t *testing.T) {
	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("spa"), 0o600); err != nil {
		t.Fatal(err)
	}
	assetsDir := filepath.Join(webDir, "assets")
	if err := os.MkdirAll(assetsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "app.js"), []byte("js"), 0o600); err != nil {
		t.Fatal(err)
	}

	backendCalled := false
	backend := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backendCalled = true
		w.WriteHeader(http.StatusNotFound)
	})
	handler := withStaticFiles(backend, webDir)

	t.Run("serves assets", func(t *testing.T) {
		backendCalled = false
		req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.String() != "js" {
			t.Fatalf("got status=%d body=%q", w.Code, w.Body.String())
		}
		if backendCalled {
			t.Fatal("backend must not handle existing static assets")
		}
	})

	t.Run("SPA route falls back to index", func(t *testing.T) {
		backendCalled = false
		req := httptest.NewRequest(http.MethodGet, "/analytics", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.String() != "spa" {
			t.Fatalf("got status=%d body=%q", w.Code, w.Body.String())
		}
		if backendCalled {
			t.Fatal("backend must not handle SPA fallback")
		}
	})

	t.Run("API routes remain on backend", func(t *testing.T) {
		backendCalled = false
		req := httptest.NewRequest(http.MethodGet, proto.APIPrefix+"/cartridges", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if !backendCalled {
			t.Fatal("API route must be handled by backend")
		}
	})

	t.Run("rejects traversal outside web root", func(t *testing.T) {
		backendCalled = false
		req := httptest.NewRequest(http.MethodGet, "/../../etc/passwd", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("got status %d, want %d", w.Code, http.StatusNotFound)
		}
		if backendCalled {
			t.Fatal("traversal request must not reach backend")
		}
	})
}

func TestSecurityMiddleware(t *testing.T) {
	t.Run("login sets hardened session cookie", func(t *testing.T) {
		tests := []struct {
			name           string
			url            string
			forwardedProto string
			wantSecure     bool
		}{
			{name: "plain HTTP", url: "http://kartg.local" + proto.APIPrefix + "/auth/login", wantSecure: false},
			{name: "TLS", url: "https://kartg.local" + proto.APIPrefix + "/auth/login", wantSecure: true},
			{name: "trusted-looking forwarded HTTPS", url: "http://kartg.local" + proto.APIPrefix + "/auth/login", forwardedProto: "https", wantSecure: true},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(`{"token":"secret-token"}`))
				})
				handler := withLoginCookie(next, "127.0.0.0/8")
				req := httptest.NewRequest(http.MethodPost, tt.url, nil)
				if tt.forwardedProto != "" {
					req.RemoteAddr = "127.0.0.1:1234"
					req.Header.Set("X-Forwarded-Proto", tt.forwardedProto)
				}
				if tt.url[:5] == "https" {
					req.TLS = &tls.ConnectionState{}
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)
				cookies := w.Result().Cookies()
				require.Len(t, cookies, 1)
				require.Equal(t, "kartg_session", cookies[0].Name)
				require.True(t, cookies[0].HttpOnly)
				require.True(t, cookies[0].Secure == tt.wantSecure)
				require.Equal(t, http.SameSiteStrictMode, cookies[0].SameSite)
			})
		}
	})

	t.Run("cross-origin state change is rejected", func(t *testing.T) {
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
		handler := withCSRFProtection(next)
		req := httptest.NewRequest(http.MethodPost, "http://kartg.local"+proto.APIPrefix+"/auth/logout", nil)
		req.Header.Set("Origin", "https://evil.example")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("state change with missing Origin is rejected", func(t *testing.T) {
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
		handler := withCSRFProtection(next)
		req := httptest.NewRequest(http.MethodPost, "http://kartg.local"+proto.APIPrefix+"/auth/logout", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("same-origin state change is accepted", func(t *testing.T) {
		nextCalled := false
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			nextCalled = true
			w.WriteHeader(http.StatusNoContent)
		})
		handler := withCSRFProtection(next)
		req := httptest.NewRequest(http.MethodPost, "http://kartg.local"+proto.APIPrefix+"/auth/logout", nil)
		req.Header.Set("Origin", "http://kartg.local")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		require.True(t, nextCalled)
		require.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("malformed Origin is rejected", func(t *testing.T) {
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
		handler := withCSRFProtection(next)
		req := httptest.NewRequest(http.MethodPost, "http://kartg.local"+proto.APIPrefix+"/auth/logout", nil)
		req.Header.Set("Origin", "http://kartg.local/path?bad=true")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("untrusted forwarding headers are not forwarded", func(t *testing.T) {
		var got metadata.MD
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got, _ = metadata.FromOutgoingContext(r.Context())
			w.WriteHeader(http.StatusNoContent)
		})
		handler := withAuthMetadata(next)
		req := httptest.NewRequest(http.MethodPost, "http://kartg.local"+proto.APIPrefix+"/auth/login", nil)
		req.RemoteAddr = "203.0.113.50:1234"
		req.Header.Set("X-Forwarded-For", "198.51.100.1")
		req.Header.Set("X-Real-IP", "192.0.2.1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		require.Empty(t, got.Get("x-forwarded-for"))
		require.Empty(t, got.Get("x-real-ip"))
		require.Empty(t, got.Get("x-trusted-ingress"))
	})

	t.Run("spoofed forwarding header is ignored when peer is untrusted", func(t *testing.T) {
		var got metadata.MD
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got, _ = metadata.FromOutgoingContext(r.Context())
			w.WriteHeader(http.StatusNoContent)
		})
		handler := withAuthMetadata(next, "10.0.0.0/8")
		req := httptest.NewRequest(http.MethodPost, "http://kartg.local"+proto.APIPrefix+"/auth/login", nil)
		req.RemoteAddr = "203.0.113.50:1234"
		req.Header.Set("X-Forwarded-For", "198.51.100.1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		require.Empty(t, got.Get("x-forwarded-for"))
		require.Empty(t, got.Get("x-trusted-ingress"))
	})

	t.Run("trusted ingress peer forwarding is accepted", func(t *testing.T) {
		var got metadata.MD
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got, _ = metadata.FromOutgoingContext(r.Context())
			w.WriteHeader(http.StatusNoContent)
		})
		handler := withAuthMetadata(next, "10.0.0.0/8")
		req := httptest.NewRequest(http.MethodPost, "http://kartg.local"+proto.APIPrefix+"/auth/login", nil)
		req.RemoteAddr = "10.1.2.3:1234"
		req.Header.Set("X-Forwarded-For", "198.51.100.1, 10.1.2.3")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		require.Equal(t, []string{"198.51.100.1"}, got.Get("x-forwarded-for"))
		require.Equal(t, []string{"true"}, got.Get("x-trusted-ingress"))
	})

	t.Run("missing Origin on cookie-mutating requests is rejected", func(t *testing.T) {
		methods := []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
		for _, method := range methods {
			t.Run(method, func(t *testing.T) {
				backendCalled := false
				next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					backendCalled = true
					w.WriteHeader(http.StatusNoContent)
				})
				handler := withCSRFProtection(next)
				req := httptest.NewRequest(method, "http://kartg.local"+proto.APIPrefix+"/auth/change-password", nil)
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)
				require.Equal(t, http.StatusForbidden, w.Code)
				require.False(t, backendCalled)
			})
		}
	})

	t.Run("trusted ingress forwards client IP but spoofed headers are ignored", func(t *testing.T) {
		tests := []struct {
			name         string
			remoteAddr   string
			trustedPeers []string
			forwardedFor string
			wantMetadata bool
			wantClientIP string
		}{
			{name: "trusted ingress", remoteAddr: "10.42.0.8:1234", trustedPeers: []string{"10.42.0.0/16"}, forwardedFor: "203.0.113.20, 10.42.0.8", wantMetadata: true, wantClientIP: "203.0.113.20"},
			{name: "spoofed direct client", remoteAddr: "203.0.113.50:1234", trustedPeers: []string{"10.42.0.0/16"}, forwardedFor: "198.51.100.99", wantMetadata: false},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					md, ok := metadata.FromOutgoingContext(r.Context())
					if tt.wantMetadata {
						require.True(t, ok)
						require.Equal(t, []string{tt.wantClientIP}, md.Get("x-forwarded-for"))
						require.Equal(t, []string{"true"}, md.Get("x-trusted-ingress"))
					} else {
						require.False(t, ok)
					}
					w.WriteHeader(http.StatusOK)
				})
				handler := withAuthMetadata(next, tt.trustedPeers...)
				req := httptest.NewRequest(http.MethodPost, "http://kartg.local"+proto.APIPrefix+"/auth/login", nil)
				req.RemoteAddr = tt.remoteAddr
				req.Header.Set("X-Forwarded-For", tt.forwardedFor)
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)
				require.Equal(t, http.StatusOK, w.Code)
			})
		}
	})

	t.Run("security headers are set", func(t *testing.T) {
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
		handler := withCORS(next, "127.0.0.0/8")
		req := httptest.NewRequest(http.MethodGet, "http://kartg.local/", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		require.Equal(t, "DENY", w.Header().Get("X-Frame-Options"))
		require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
		require.NotEmpty(t, w.Header().Get("Content-Security-Policy"))
	})
}

func TestHSTS(t *testing.T) {
	tests := []struct {
		name       string
		url        string
		tls        bool
		wantHeader bool
	}{
		{name: "HTTPS with TLS", url: "https://kartg.example.com/", tls: true, wantHeader: true},
		{name: "HTTPS forwarded by proxy", url: "http://kartg.example.com/", wantHeader: true},
		{name: "plain HTTP", url: "http://kartg.example.com/", wantHeader: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
			handler := withCORS(next, "127.0.0.0/8")
			req := httptest.NewRequest(http.MethodGet, tt.url, nil)
			if tt.tls {
				req.TLS = &tls.ConnectionState{}
			}
			if tt.name == "HTTPS forwarded by proxy" {
				req.RemoteAddr = "127.0.0.1:1234"
				req.Header.Set("X-Forwarded-Proto", "https")
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if tt.wantHeader {
				require.Contains(t, w.Header().Get("Strict-Transport-Security"), "max-age=31536000")
				require.Contains(t, w.Header().Get("Strict-Transport-Security"), "includeSubDomains")
			} else {
				require.Empty(t, w.Header().Get("Strict-Transport-Security"))
			}
		})
	}
}

func TestRequestMetadataForSessionCookie(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://kartg.local"+proto.APIPrefix+"/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: "kartg_session", Value: "session-token"})

	md := requestMetadata(req)
	require.Equal(t, []string{"Bearer session-token"}, md.Get("authorization"))

	req.Header.Set("Authorization", "Bearer header-token")
	md = requestMetadata(req)
	require.Equal(t, []string{"Bearer header-token"}, md.Get("authorization"))
}

func TestLogoutCookie(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusNoContent} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) })
			handler := withLoginCookie(next, "127.0.0.0/8")
			req := httptest.NewRequest(http.MethodPost, proto.APIPrefix+"/auth/logout", nil)
			req.RemoteAddr = "127.0.0.1:1234"
			req.Header.Set("X-Forwarded-Proto", "https")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			cookies := w.Result().Cookies()
			require.Len(t, cookies, 1)
			require.Equal(t, "kartg_session", cookies[0].Name)
			require.Equal(t, -1, cookies[0].MaxAge)
			require.True(t, cookies[0].HttpOnly)
			require.True(t, cookies[0].Secure)
		})
	}
}

func TestVersionedHealthAlias(t *testing.T) {
	gw, err := NewGateway(t.Context(), Config{GRPCAddress: "127.0.0.1:1"})
	require.NoError(t, err)
	defer func() { require.NoError(t, gw.Close()) }()

	for _, path := range []string{proto.APIPrefix + "/health", "/healthz", "/livez"} {
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, w.Code, path)
	}
}
