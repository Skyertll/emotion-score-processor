package main

import "fmt"

type TaskManager struct {
	tasks     map[int]*Task
	nextID    int
	processor Processor
}

func NewTaskManager(processor Processor) *TaskManager {
	return &TaskManager{
		tasks:     make(map[int]*Task),
		nextID:    1,
		processor: processor,
	}
}

func (m *TaskManager) CreateTask(input EmotionScores) (int, error) {
	if err := input.Validate(); err != nil {
		return 0, err
	}
	id := m.nextID
	m.nextID++
	m.tasks[id] = &Task{ID: id, Input: input, Status: StatusPending}
	return id, nil
}

func (m *TaskManager) GetTask(id int) (Task, error) {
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

func (m *TaskManager) ProcessTask(id int) error {
	task, ok := m.tasks[id]
	if !ok {
		return fmt.Errorf("%w: id %d", ErrTaskNotFound, id)
	}
	if task.Status != StatusPending {
		return fmt.Errorf("%w: task %d is %s", ErrInvalidState, id, task.Status)
	}
	task.Status = StatusProcessing
	result, err := m.processor.Process(task.Input)
	if err != nil {
		task.Status = StatusPending
		return err
	}
	task.Result = &result
	task.Status = StatusCompleted
	return nil
}

func (m *TaskManager) GetResult(id int) (EmotionResult, error) {
	task, err := m.GetTask(id)
	if err != nil {
		return EmotionResult{}, err
	}
	if task.Status != StatusCompleted || task.Result == nil {
		return EmotionResult{}, fmt.Errorf("%w: id %d", ErrResultNotReady, id)
	}
	return *task.Result, nil
}
