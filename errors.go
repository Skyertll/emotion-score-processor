package main

import "errors"

var (
	ErrInvalidScore    = errors.New("emotion score must be between 0 and 1")
	ErrInvalidScoreSum = errors.New("emotion scores must sum to 1")
	ErrTaskNotFound    = errors.New("task not found")
	ErrInvalidState    = errors.New("invalid task state")
	ErrResultNotReady  = errors.New("task result is not ready")
)
