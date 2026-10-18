package main

import (
	"errors"
	"testing"
)

func TestTaskLifecycle(t *testing.T) {
	m := NewTaskManager(EmotionProcessor{})
	input := EmotionScores{Happy: 0.65, Sad: 0.08, Angry: 0.04, Neutral: 0.20, Surprise: 0.03}
	id, err := m.CreateTask(input)
	if err != nil {
		t.Fatal(err)
	}
	if id != 1 {
		t.Fatalf("expected ID 1, got %d", id)
	}
	before, err := m.GetTask(id)
	if err != nil {
		t.Fatal(err)
	}
	if before.Status != StatusPending || before.Result != nil {
		t.Fatalf("incorrect pending task: %+v", before)
	}
	if _, err := m.GetResult(id); !errors.Is(err, ErrResultNotReady) {
		t.Fatalf("expected ErrResultNotReady, got %v", err)
	}
	if err := m.ProcessTask(id); err != nil {
		t.Fatal(err)
	}
	after, err := m.GetTask(id)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != StatusCompleted || after.Result == nil {
		t.Fatalf("incorrect completed task: %+v", after)
	}
	result, err := m.GetResult(id)
	if err != nil || result.DominantEmotion != "Happy" {
		t.Fatalf("unexpected result: %+v, err: %v", result, err)
	}
	if err := m.ProcessTask(id); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState, got %v", err)
	}
}

func TestInvalidTaskOperations(t *testing.T) {
	m := NewTaskManager(EmotionProcessor{})
	if _, err := m.CreateTask(EmotionScores{}); !errors.Is(err, ErrInvalidScoreSum) {
		t.Fatalf("expected invalid sum, got %v", err)
	}
	if _, err := m.GetTask(999); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("expected task not found, got %v", err)
	}
	if err := m.ProcessTask(999); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("expected task not found, got %v", err)
	}
}

func TestIndependentTasksAndCopies(t *testing.T) {
	m := NewTaskManager(EmotionProcessor{})
	a, err := m.CreateTask(EmotionScores{Happy: 1})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.CreateTask(EmotionScores{Sad: 1})
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("duplicate task IDs")
	}
	if err := m.ProcessTask(a); err != nil {
		t.Fatal(err)
	}
	taskA, err := m.GetTask(a)
	if err != nil {
		t.Fatal(err)
	}
	taskB, err := m.GetTask(b)
	if err != nil {
		t.Fatal(err)
	}
	if taskA.Result.DominantEmotion != "Happy" || taskB.Status != StatusPending || taskB.Result != nil {
		t.Fatal("tasks interfere")
	}
	taskA.Result.DominantEmotion = "Modified"
	unchanged, err := m.GetResult(a)
	if err != nil || unchanged.DominantEmotion != "Happy" {
		t.Fatal("external mutation affected stored result")
	}
	if err := m.ProcessTask(b); err != nil {
		t.Fatal(err)
	}
	resultB, err := m.GetResult(b)
	if err != nil || resultB.DominantEmotion != "Sad" {
		t.Fatal("incorrect second result")
	}
}
