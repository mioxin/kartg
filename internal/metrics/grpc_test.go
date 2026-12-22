package metrics

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func TestGRPCTraceExemplars(t *testing.T) {
	const method = "/test.Tracing/Check"
	for name, wrap := range map[string]func(context.Context, metadata.MD) context.Context{"server": metadata.NewIncomingContext, "client": metadata.NewOutgoingContext} {
		t.Run(name, func(t *testing.T) {
			m := NewMetrics()
			call := func(ctx context.Context) {
				called := false
				if name == "server" {
					_, err := m.ServerUnaryInterceptor()(ctx, nil, &grpc.UnaryServerInfo{FullMethod: method}, func(context.Context, any) (any, error) { called = true; return nil, nil })
					require.NoError(t, err)
				} else {
					err := m.ClientUnaryInterceptor()(ctx, method, nil, nil, nil, func(context.Context, string, any, any, *grpc.ClientConn, ...grpc.CallOption) error {
						called = true
						return nil
					})
					require.NoError(t, err)
				}
				require.True(t, called)
			}
			for _, id := range []string{"", "short", strings.Repeat("z", 32), strings.Repeat("0", 32), strings.Repeat("a", 1024)} {
				ctx := context.Background()
				if id != "" {
					ctx = wrap(ctx, metadata.Pairs(traceIDLabel, id))
				}
				if ExemplarFromContext(ctx) != nil {
					t.Errorf("accepted invalid trace ID of length %d", len(id))
				}
				assert.NotPanics(t, func() { call(ctx) })
			}
			var last string
			for i := 1; i <= 50; i++ {
				last = fmt.Sprintf("%032x", i)
				call(wrap(context.Background(), metadata.Pairs(traceIDLabel, last)))
			}
			families, err := m.Registry.Gather()
			require.NoError(t, err)
			found := false
			for _, f := range families {
				if !strings.HasPrefix(f.GetName(), "grpc_"+name+"_") {
					continue
				}
				require.Len(t, f.Metric, 1, f.GetName())
				for _, label := range f.Metric[0].Label {
					require.NotEqual(t, traceIDLabel, label.GetName())
				}
				if f.GetName() == "grpc_"+name+"_started_total" {
					found = true
					labels := f.Metric[0].GetCounter().GetExemplar().GetLabel()
					require.Len(t, labels, 1)
					require.Equal(t, traceIDLabel, labels[0].GetName())
					require.Equal(t, last, labels[0].GetValue())
				}
			}
			require.True(t, found)
		})
	}
}
