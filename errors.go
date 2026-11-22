package main

import "errors"

var (
	ErrInvalidScore      = errors.New("emotion score must be between 0 and 1")
	ErrInvalidScoreSum   = errors.New("emotion scores must sum to 1")
	ErrTaskNotFound      = errors.New("task not found")
	ErrInvalidState      = errors.New("invalid task state")
	ErrResultNotReady    = errors.New("task result is not ready")
	ErrQueueFull         = errors.New("task queue is full")
	ErrPoolNotStarted    = errors.New("worker pool has not been started")
	ErrPoolStopped       = errors.New("worker pool has stopped")
	ErrInvalidPoolConfig = errors.New("workers must be >= 2 and queue capacity must be >= 1")
)
