package service

import (
	"context"
	"sync"
	"testing"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type receiptReadBarrier struct {
	OperationRepository
	once      sync.Once
	afterRead func(*models.Cartridge)
}

func (r *receiptReadBarrier) FindByID(ctx context.Context, id string) (*models.Cartridge, error) {
	c, err := r.OperationRepository.FindByID(ctx, id)
	if err == nil {
		r.once.Do(func() { r.afterRead(c) })
	}
	return c, err
}

func TestStaleReceiptAfterNewRefillCycle(t *testing.T) {
	db := setupTestDB(t)
	require.NoError(t, db.Create(&models.Cartridge{ID: "a", Status: models.CartridgeStatusRefilling, TotalRefills: 7}).Error)
	ctx := t.Context()
	repo := repository.New(db)
	b := NewOperationServiceServer(repo, "", "", metrics.NewMetrics())
	// A получит исходный снимок только после того, как B завершит оба перехода.
	barrier := &receiptReadBarrier{OperationRepository: repo, afterRead: func(snapshot *models.Cartridge) {
		require.Equal(t, models.CartridgeStatusRefilling, snapshot.Status)
		require.Equal(t, 7, snapshot.TotalRefills)
		_, err := b.ReceiveFromRefill(ctx, &proto.ReceiveFromRefillRequest{CartridgeId: "a", Comment: "B receive"})
		require.NoError(t, err)
		_, err = b.SendToRefill(ctx, &proto.SendToRefillRequest{CartridgeId: "a", Comment: "B send"})
		require.NoError(t, err)
	}}
	m := metrics.NewMetrics()
	a := NewOperationServiceServer(barrier, "", "", m)
	_, err := a.ReceiveFromRefill(ctx, &proto.ReceiveFromRefillRequest{CartridgeId: "a", Comment: "A receive"})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	assert.NotContains(t, operationSamples(t, m), `status="success"`)

	current, err := repo.FindByID(ctx, "a")
	require.NoError(t, err)
	assert.Equal(t, models.CartridgeStatusRefilling, current.Status)
	assert.Equal(t, 8, current.TotalRefills)
	events, err := repo.History(ctx, "a", false)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, models.OperationTypeReceiveFromRefill, events[0].Type)
	assert.Equal(t, "B receive", events[0].Comment)
	assert.Equal(t, models.OperationTypeSendToRefill, events[1].Type)
	assert.Equal(t, "B send", events[1].Comment)
}
