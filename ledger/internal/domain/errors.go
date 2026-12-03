package domain

import "errors"

var (
	ErrInvalidAmount   = errors.New("amount must be positive")
	ErrInvalidLimit    = errors.New("limit must be positive")
	ErrEmptyCategory   = errors.New("category must not be empty")
	ErrEmptyDate       = errors.New("date must be set")
	ErrDateInTheFuture = errors.New("date must not be in the future")

	ErrBudgetExceeded = errors.New("budget exceeded")
	ErrInvalidPeriod  = errors.New("invalid period")
	ErrInvalidCSV     = errors.New("invalid csv")
)
