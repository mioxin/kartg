package gateway

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type metricsCartridgeServer struct {
	proto.UnimplementedCartridgeServiceServer
}

func (metricsCartridgeServer) GetCartridge(_ context.Context, req *proto.GetCartridgeRequest) (*proto.Cartridge, error) {
	return &proto.Cartridge{Id: req.GetId()}, nil
}

func TestGRPCClientMetrics(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	proto.RegisterCartridgeServiceServer(server, metricsCartridgeServer{})
	defer server.Stop()
	go func() {
		if err := server.Serve(listener); err != nil {
			t.Error(err)
		}
	}()

	for _, path := range []string{"generated", "pool"} {
		t.Run(path, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			m := metrics.NewMetrics()
			gw, err := NewGateway(ctx, Config{GRPCAddress: listener.Addr().String(), Metrics: m})
			require.NoError(t, err)
			defer func() { require.NoError(t, gw.Close()) }()
			if path == "generated" {
				w := httptest.NewRecorder()
				gw.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, proto.APIPrefix+"/cartridges/example", nil))
				require.Equal(t, http.StatusOK, w.Code)
				require.Contains(t, w.Body.String(), "example")
			} else {
				cartridge, err := gw.clientPool.cartridgeClient.GetCartridge(ctx, &proto.GetCartridgeRequest{Id: "example"})
				require.NoError(t, err)
				require.Equal(t, "example", cartridge.GetId())
			}
			families, err := m.Registry.Gather()
			require.NoError(t, err)
			counts := map[string]float64{}
			for _, f := range families {
				if f.GetName() != "grpc_client_started_total" && f.GetName() != "grpc_client_handled_total" {
					continue
				}
				require.Len(t, f.Metric, 1)
				metric := f.Metric[0]
				labels := map[string]string{}
				for _, l := range metric.Label {
					labels[l.GetName()] = l.GetValue()
				}
				require.Equal(t, "GetCartridge", labels["grpc_method"])
				require.Equal(t, "kartg.api.CartridgeService", labels["grpc_service"])
				counts[f.GetName()] = metric.GetCounter().GetValue()
			}
			require.Equal(t, map[string]float64{"grpc_client_started_total": 1, "grpc_client_handled_total": 1}, counts)
		})
	}
}
