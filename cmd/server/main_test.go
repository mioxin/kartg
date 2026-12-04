package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateConfigProductionRequiresAdminPassword(t *testing.T) {
	t.Setenv("KARTG_ENV", "production")

	require.Error(t, validateConfig(&Config{
		JWTSecret: "test-secret-key-longer-than-32-characters",
	}))
	require.NoError(t, validateConfig(&Config{
		JWTSecret:     "test-secret-key-longer-than-32-characters",
		AdminPassword: "StrongAdminPassword-123",
	}))
}
