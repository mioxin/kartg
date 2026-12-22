package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mioxin/kartg/internal/gateway"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/stretchr/testify/require"
)

func TestMetricsAccess(t *testing.T) {
	m := metrics.NewMetrics()
	gw, err := gateway.NewGateway(t.Context(), gateway.Config{GRPCAddress: "localhost:1", Metrics: m})
	require.NoError(t, err)
	defer func() { require.NoError(t, gw.Close()) }()
	w := httptest.NewRecorder()
	gw.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	require.Equal(t, http.StatusNotFound, w.Code)
	require.NotContains(t, w.Body.String(), "go_goroutines")
}

func TestInternalMetricsListener(t *testing.T) {
	errs := make(chan error, 1)
	m := metrics.NewMetrics()
	disabled, err := startMetrics("", m, errs)
	require.NoError(t, err)
	require.Nil(t, disabled)
	srv, err := startMetrics("127.0.0.1:0", m, errs)
	require.NoError(t, err)
	defer func() { _ = srv.Close() }()
	client := http.Client{Timeout: 3 * time.Second}
	url := "http://" + srv.Addr + "/metrics"
	resp, err := client.Get(url)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Contains(t, string(body), "go_goroutines")
	_, err = startMetrics(srv.Addr, m, errs)
	require.Error(t, err)
	require.NoError(t, srv.Shutdown(context.Background()))
	require.Empty(t, errs)
}
