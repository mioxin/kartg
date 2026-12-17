package metrics

import (
	"context"

	grpcprom "github.com/grpc-ecosystem/go-grpc-middleware/providers/prometheus"
	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
)

var (
	ServerMetrics *grpcprom.ServerMetrics
	ClientMetrics *grpcprom.ClientMetrics
)

const traceIDLabel = "trace_id"

func init() {
	histogramOpts := []grpcprom.HistogramOption{
		grpcprom.WithHistogramOpts(&prometheus.HistogramOpts{
			NativeHistogramBucketFactor: NativeHistogramBucketFactor,
		}),
	}

	ServerMetrics = grpcprom.NewServerMetrics(
		grpcprom.WithServerHandlingTimeHistogram(histogramOpts...),
		grpcprom.WithContextLabels(traceIDLabel),
	)

	ClientMetrics = grpcprom.NewClientMetrics(
		grpcprom.WithClientHandlingTimeHistogram(histogramOpts...),
		grpcprom.WithClientContextLabels(traceIDLabel),
	)

	MustRegister(ServerMetrics, ClientMetrics)
}

func ExemplarFromContext(ctx context.Context) prometheus.Labels {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if traceIDs := md.Get("trace_id"); len(traceIDs) > 0 {
			return prometheus.Labels{traceIDLabel: traceIDs[0]}
		}
	}
	if md, ok := metadata.FromOutgoingContext(ctx); ok {
		if traceIDs := md.Get("trace_id"); len(traceIDs) > 0 {
			return prometheus.Labels{traceIDLabel: traceIDs[0]}
		}
	}
	return nil
}

func LabelsFromContext(ctx context.Context) prometheus.Labels {
	labels := prometheus.Labels{}
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if traceIDs := md.Get("trace_id"); len(traceIDs) > 0 {
			labels[traceIDLabel] = traceIDs[0]
		}
	}
	if md, ok := metadata.FromOutgoingContext(ctx); ok {
		if traceIDs := md.Get("trace_id"); len(traceIDs) > 0 {
			labels[traceIDLabel] = traceIDs[0]
		}
	}
	return labels
}

func ServerUnaryInterceptor() grpc.UnaryServerInterceptor {
	return ServerMetrics.UnaryServerInterceptor(
		grpcprom.WithExemplarFromContext(ExemplarFromContext),
		grpcprom.WithLabelsFromContext(LabelsFromContext),
	)
}

func ServerStreamInterceptor() grpc.StreamServerInterceptor {
	return ServerMetrics.StreamServerInterceptor(
		grpcprom.WithExemplarFromContext(ExemplarFromContext),
		grpcprom.WithLabelsFromContext(LabelsFromContext),
	)
}

func ClientUnaryInterceptor() grpc.UnaryClientInterceptor {
	return ClientMetrics.UnaryClientInterceptor(
		grpcprom.WithExemplarFromContext(ExemplarFromContext),
		grpcprom.WithLabelsFromContext(LabelsFromContext),
	)
}

func ClientStreamInterceptor() grpc.StreamClientInterceptor {
	return ClientMetrics.StreamClientInterceptor(
		grpcprom.WithExemplarFromContext(ExemplarFromContext),
		grpcprom.WithLabelsFromContext(LabelsFromContext),
	)
}

func InitializeMetrics(server reflection.ServiceInfoProvider) {
	ServerMetrics.InitializeMetrics(server)
}
