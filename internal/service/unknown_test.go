package service

import (
	"testing"
	"time"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/metrics"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestUnknownRetirementHasNoSideEffects(t *testing.T) {
	db := setupTestDB(t).WithContext(t.Context())
	c := models.Cartridge{ID: "a", Status: "Unknown", TotalRefills: 7}
	require.NoError(t, db.Create(&c).Error)
	require.NoError(t, db.Create(&models.Transaction{
		ID: "registration", Sequence: 1, CartridgeID: c.ID,
		Type: models.OperationTypeRegistration, Timestamp: time.Unix(100, 0).UTC(),
	}).Error)
	var before, after []models.Transaction
	require.NoError(t, db.Unscoped().Find(&before).Error)
	m := metrics.NewMetrics()
	svc := NewOperationServiceServer(repository.New(db), "", "", m)
	samples := operationSamples(t, m)

	_, err := svc.RetireCartridge(t.Context(), &proto.RetireCartridgeRequest{CartridgeId: c.ID})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))

	var stored models.Cartridge
	require.NoError(t, db.First(&stored).Error)
	assert.Equal(t, c.Status, stored.Status)
	assert.Equal(t, c.RetiredAt, stored.RetiredAt)
	assert.Equal(t, c.TotalRefills, stored.TotalRefills)
	require.NoError(t, db.Unscoped().Find(&after).Error)
	assert.Equal(t, before, after)
	assert.Equal(t, samples, operationSamples(t, m))
}
