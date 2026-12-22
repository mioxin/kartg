package main

import (
	"context"
	"github.com/mioxin/kartg/internal/metrics"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type recoveryStream struct{ grpc.ServerStream }

func (recoveryStream) Context() context.Context { return context.Background() }

func TestRecoveryWrapsGRPCInterceptors(t *testing.T) {
	unary, stream := grpcInterceptors(&Config{}, nil, metrics.NewMetrics())
	t.Run("unary", func(t *testing.T) {
		require.NotPanics(t, func() {
			_, err := unary[0](context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/test.Service/Check"}, func(context.Context, any) (any, error) { panic("interceptor") })
			require.Equal(t, codes.Internal, status.Code(err))
		})
	})
	t.Run("stream", func(t *testing.T) {
		require.NotPanics(t, func() {
			err := stream[0](nil, recoveryStream{}, &grpc.StreamServerInfo{FullMethod: "/test.Service/Watch"}, func(any, grpc.ServerStream) error { panic("interceptor") })
			require.Equal(t, codes.Internal, status.Code(err))
		})
	})
}
