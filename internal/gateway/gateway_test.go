package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// BenchmarkParseDate бенчмарк парсинга дат
func BenchmarkParseDate(b *testing.B) {
	dateStr := "2024-01-15"

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := parseDate(dateStr)
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkParseDateInvalid бенчмарк парсинга некорректных дат
func BenchmarkParseDateInvalid(b *testing.B) {
	dateStr := "invalid-date"

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := parseDate(dateStr)
		if err == nil {
			b.Fatal("Expected error for invalid date")
		}
	}
}

// BenchmarkSendFile бенчмарк отправки файлов
func BenchmarkSendFile(b *testing.B) {
	gw := &Gateway{}
	data := make([]byte, 1024*1024)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		gw.sendFile(w, data, "test.csv", "csv")
	}
}

// BenchmarkSendFileSmall бенчмарк отправки маленьких файлов
func BenchmarkSendFileSmall(b *testing.B) {
	gw := &Gateway{}
	data := make([]byte, 1024)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		gw.sendFile(w, data, "test.csv", "csv")
	}
}

// BenchmarkWithCORS бенчмарк CORS middleware
func BenchmarkWithCORS(b *testing.B) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	corsHandler := withCORS(handler)
	req := httptest.NewRequest(http.MethodGet, "http://example.com", nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		corsHandler.ServeHTTP(w, req)
	}
}

// BenchmarkWithCORSOptions бенчмарк CORS preflight запросов
func BenchmarkWithCORSOptions(b *testing.B) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	corsHandler := withCORS(handler)
	req := httptest.NewRequest(http.MethodOptions, "http://example.com", nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		corsHandler.ServeHTTP(w, req)
	}
}
