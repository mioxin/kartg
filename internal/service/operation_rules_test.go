package service

import (
	"context"
	"testing"
	"time"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type operationStub struct {
	OperationRepository
	state   models.CartridgeStatus
	writes  int
	failure error
}

func (r *operationStub) FindByID(_ context.Context, id string) (*models.Cartridge, error) {
	return &models.Cartridge{ID: id, Status: r.state}, nil
}

func (r *operationStub) ApplyOperation(context.Context, models.CartridgeStatus, models.CartridgeStatus, int, models.Transaction) (time.Duration, error) {
	r.writes++
	return time.Hour, r.failure
}

func TestReceiveRulesWithoutDatabase(t *testing.T) {
	for _, tc := range []struct {
		state   models.CartridgeStatus
		failure error
		writes  int
		code    codes.Code
		key     string
	}{
		{models.CartridgeStatusRetired, nil, 0, codes.FailedPrecondition, "cartridge_not_in_refilling"},
		{models.CartridgeStatusRefilling, models.ErrConflict, 1, codes.FailedPrecondition, "error.state_changed"},
		{models.CartridgeStatusRefilling, models.ErrStorage, 1, codes.Internal, "error.receive_failed"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			repo := &operationStub{state: tc.state, failure: tc.failure}
			m := metrics.NewMetrics()
			svc := NewOperationServiceServer(repo, "", "", m)
			_, err := svc.ReceiveFromRefill(t.Context(), &proto.ReceiveFromRefillRequest{CartridgeId: "A"})
			require.Equal(t, tc.code, status.Code(err))
			require.Equal(t, tc.key, status.Convert(err).Message())
			require.Equal(t, tc.writes, repo.writes)
			require.NotContains(t, operationSamples(t, m), "success")
			require.NotContains(t, operationSamples(t, m), "refill_duration_seconds")
		})
	}
}
