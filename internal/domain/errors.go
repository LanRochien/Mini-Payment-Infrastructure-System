package domain

import "errors"

var (
	ErrInvalidArgument     = errors.New("INVALID_ARGUMENT")
	ErrInsufficientBalance = errors.New("INSUFFICIENT_BALANCE")
	ErrIdempotencyConflict = errors.New("IDEMPOTENCY_CONFLICT")
	ErrOrderStatusConflict = errors.New("ORDER_STATUS_CONFLICT")
	ErrRateLimited         = errors.New("RATE_LIMITED")
	ErrNotFound            = errors.New("NOT_FOUND")
	ErrNotSupported        = errors.New("NOT_SUPPORTED")
)
