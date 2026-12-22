package metrics

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

func TestIndependentRegistries(t *testing.T) {
	a, b := NewMetrics(), NewMetrics()
	a.RecordCartridgeRegistration()
	a.HTTPRequestsTotal.WithLabelValues("GET", "/health", "200").Inc()
	a.InitializeGRPCMetrics(testServiceInfo{})
	for _, tc := range []struct {
		m      *Metrics
		active bool
	}{{a, true}, {b, false}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/metrics", nil)
		req.Header.Set("Accept", "application/openmetrics-text")
		tc.m.HTTPHandler().ServeHTTP(w, req)
		body := w.Body.String()
		require.Contains(t, body, "# EOF")
		require.Contains(t, body, "go_goroutines")
		require.Contains(t, body, "process_cpu_seconds")
		for _, name := range []string{"kartg_cartridge_operations_total{", "kartg_http_requests_total{", "grpc_server_started_total{"} {
			require.Equal(t, tc.active, strings.Contains(body, name), name)
		}
	}
	require.NotSame(t, a.Registry, b.Registry)
	require.NotSame(t, a.ClientMetrics, b.ClientMetrics)
}

type testServiceInfo struct{}

func (testServiceInfo) GetServiceInfo() map[string]grpc.ServiceInfo {
	return map[string]grpc.ServiceInfo{"test": {Methods: []grpc.MethodInfo{{Name: "Check"}}}}
}
