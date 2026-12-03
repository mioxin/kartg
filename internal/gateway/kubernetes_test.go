package gateway

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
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
		req := httptest.NewRequest(http.MethodGet, "/api/v1/cartridges", nil)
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
