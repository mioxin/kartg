package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnknownCannotRetire(t *testing.T) {
	c := Cartridge{Status: "Unknown"}
	assert.Error(t, IsValidTransition(c.Status, CartridgeStatusRetired))
	assert.Error(t, c.CanRetire())
}
