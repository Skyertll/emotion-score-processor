package main

import (
	"fmt"
	"sync"
)

// TaskManager owns the task map and the channel. mu protects all task fields,
// nextID and pool lifecycle. The processor runs OUTSIDE the critical section.
// SubmitTask uses a nonblocking send while mu is held: Shutdown cannot close
// the channel concurrently with that send (no send-on-closed-channel panic).
type TaskManager struct {
	mu        sync.RWMutex
	tasks     map[int]*Task
	nextID    int
	processor Processor

	queue   chan int
	started bool
	stopped bool
	workers sync.WaitGroup
}

func NewTaskManager(processor Processor) *TaskManager {
	return &TaskManager{tasks: make(map[int]*Task), nextID: 1, processor: processor}
}

func (m *TaskManager) CreateTask(input EmotionScores) (int, error) {
	if err := input.Validate(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	id := m.nextID
	m.nextID++
	m.tasks[id] = &Task{ID: id, Input: input, Status: StatusPending}
	return id, nil
}

// GetTask returns a snapshot; callers cannot modify the internal task/result.
func (m *TaskManager) GetTask(id int) (Task, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	task, ok := m.tasks[id]
	if !ok {
		return Task{}, fmt.Errorf("%w: id %d", ErrTaskNotFound, id)
	}
	copyTask := *task
	if task.Result != nil {
		resultCopy := *task.Result
		copyTask.Result = &resultCopy
	}
	return copyTask, nil
}

func (m *TaskManager) GetResult(id int) (EmotionResult, error) {
	task, err := m.GetTask(id)
	if err != nil {
		return EmotionResult{}, err
	}
	if task.Status != StatusCompleted || task.Result == nil {
		return EmotionResult{}, fmt.Errorf("%w: id %d (state %s)", ErrResultNotReady, id, task.Status)
	}
	return *task.Result, nil
}

// ProcessTask preserves CP1's synchronous API. It may also be called while
// workers are active, but a task can only be claimed once.
func (m *TaskManager) ProcessTask(id int) error {
	m.mu.Lock()
	task, exists := m.tasks[id]
	if !exists {
		m.mu.Unlock()
		return fmt.Errorf("%w: id %d", ErrTaskNotFound, id)
	}
	if task.Status != StatusPending {
		state := task.Status
		m.mu.Unlock()
		return fmt.Errorf("%w: task %d is %s", ErrInvalidState, id, state)
	}
	task.Status = StatusProcessing
	input := task.Input
	m.mu.Unlock()

	result, err := m.processor.Process(input)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		// Keep Checkpoint 1 behavior: synchronous errors can be retried.
		task.Status = StatusPending
		task.Result = nil
		return err
	}
	task.Result = &result
	task.Status = StatusCompleted
	return nil
}

// StartWorkers creates exactly n reusable goroutines and a bounded queue.
// Only one start is permitted, and a stopped pool cannot be restarted.
func (m *TaskManager) StartWorkers(n, capacity int) error {
	if n < 2 || capacity < 1 {
		return ErrInvalidPoolConfig
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return ErrPoolStopped
	}
	if m.started {
		return fmt.Errorf("%w: worker pool already started", ErrInvalidState)
	}
	m.queue = make(chan int, capacity)
	m.started = true
	m.workers.Add(n)
	for i := 0; i < n; i++ {
		go m.worker()
	}
	return nil
}

// SubmitTask returns immediately. A full queue is rejected with ErrQueueFull
// and leaves the task Pending. This is the documented backpressure policy.
func (m *TaskManager) SubmitTask(id int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return ErrPoolStopped
	}
	if !m.started {
		return ErrPoolNotStarted
	}
	task, ok := m.tasks[id]
	if !ok {
		return fmt.Errorf("%w: id %d", ErrTaskNotFound, id)
	}
	if task.Status != StatusPending {
		return fmt.Errorf("%w: task %d is %s", ErrInvalidState, id, task.Status)
	}
	select {
	case m.queue <- id:
		task.Status = StatusQueued
		return nil
	default:
		return ErrQueueFull
	}
}

// CreateAndSubmit is a convenience operation; if the queue is full the
// created task remains Pending and can be submitted later using its ID.
func (m *TaskManager) CreateAndSubmit(input EmotionScores) (int, error) {
	id, err := m.CreateTask(input)
	if err != nil {
		return 0, err
	}
	return id, m.SubmitTask(id)
}

func (m *TaskManager) worker() {
	defer m.workers.Done()
	for id := range m.queue {
		m.mu.Lock()
		task := m.tasks[id]
		task.Status = StatusProcessing
		input := task.Input
		m.mu.Unlock()

		result, err := m.processor.Process(input)

		m.mu.Lock()
		if err != nil {
			task.Status = StatusFailed
			task.Error = err.Error()
			task.Result = nil
		} else {
			task.Result = &result
			task.Status = StatusCompleted
		}
		m.mu.Unlock()
	}
}

// Shutdown is idempotent. It closes the queue under the SAME lock used by
// SubmitTask, then waits OUTSIDE the lock for workers to drain accepted jobs.
// Concurrent calls to Shutdown may each wait, safely, for the same workers.
func (m *TaskManager) Shutdown() {
	m.mu.Lock()
	if !m.stopped {
		m.stopped = true
		if m.started {
			close(m.queue)
		}
	}
	m.mu.Unlock()
	m.workers.Wait()
}
