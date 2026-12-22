package metrics

import (
	"context"
	"encoding/hex"

	grpcprom "github.com/grpc-ecosystem/go-grpc-middleware/providers/prometheus"
	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

const traceIDLabel = "trace_id"

func (m *Metrics) initGRPC() {
	histogramOpts := []grpcprom.HistogramOption{
		grpcprom.WithHistogramOpts(&prometheus.HistogramOpts{
			NativeHistogramBucketFactor: NativeHistogramBucketFactor,
		}),
	}

	m.ServerMetrics = grpcprom.NewServerMetrics(
		grpcprom.WithServerHandlingTimeHistogram(histogramOpts...),
	)

	m.ClientMetrics = grpcprom.NewClientMetrics(
		grpcprom.WithClientHandlingTimeHistogram(histogramOpts...),
	)

	m.Registry.MustRegister(m.ServerMetrics, m.ClientMetrics)
}

func ExemplarFromContext(ctx context.Context) prometheus.Labels {
	ids := metadata.ValueFromIncomingContext(ctx, traceIDLabel)
	if len(ids) == 0 {
		md, _ := metadata.FromOutgoingContext(ctx)
		ids = md.Get(traceIDLabel)
	}
	// Принимаем только ненулевой 128-битный trace ID в шестнадцатеричной записи.
	if len(ids) != 1 || len(ids[0]) != 32 || ids[0] == "00000000000000000000000000000000" {
		return nil
	}
	if _, err := hex.DecodeString(ids[0]); err != nil {
		return nil
	}
	return prometheus.Labels{traceIDLabel: ids[0]}
}

func (m *Metrics) ServerUnaryInterceptor() grpc.UnaryServerInterceptor {
	return m.ServerMetrics.UnaryServerInterceptor(
		grpcprom.WithExemplarFromContext(ExemplarFromContext),
	)
}

func (m *Metrics) ServerStreamInterceptor() grpc.StreamServerInterceptor {
	return m.ServerMetrics.StreamServerInterceptor(
		grpcprom.WithExemplarFromContext(ExemplarFromContext),
	)
}

func (m *Metrics) ClientUnaryInterceptor() grpc.UnaryClientInterceptor {
	return m.ClientMetrics.UnaryClientInterceptor(
		grpcprom.WithExemplarFromContext(ExemplarFromContext),
	)
}

func (m *Metrics) ClientStreamInterceptor() grpc.StreamClientInterceptor {
	return m.ClientMetrics.StreamClientInterceptor(
		grpcprom.WithExemplarFromContext(ExemplarFromContext),
	)
}
