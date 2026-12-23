package models

import "errors"

var (
	ErrNotFound  = errors.New("record not found")
	ErrDuplicate = errors.New("duplicate record")
	ErrConflict  = errors.New("state changed")
	ErrStorage   = errors.New("storage failure")
)
