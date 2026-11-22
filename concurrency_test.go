package main

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

type gatedProcessor struct {
	entered chan struct{}
	release <-chan struct{}
}

func (p gatedProcessor) Process(s EmotionScores) (EmotionResult, error) {
	p.entered <- struct{}{}
	<-p.release
	return (EmotionProcessor{}).Process(s)
}

type errorProcessor struct{}

func (errorProcessor) Process(EmotionScores) (EmotionResult, error) {
	return EmotionResult{}, errors.New("model unavailable")
}

func mustCreate(t *testing.T, m *TaskManager, input EmotionScores) int {
	t.Helper()
	id, err := m.CreateTask(input)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
func awaitSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not start processing")
	}
}

func TestStartConfigurationAndSubmissionBeforeStart(t *testing.T) {
	m := NewTaskManager(EmotionProcessor{})
	id := mustCreate(t, m, EmotionScores{Happy: 1})
	if err := m.SubmitTask(id); !errors.Is(err, ErrPoolNotStarted) {
		t.Fatalf("want ErrPoolNotStarted: %v", err)
	}
	if err := m.StartWorkers(1, 1); !errors.Is(err, ErrInvalidPoolConfig) {
		t.Fatalf("want invalid config: %v", err)
	}
	if err := m.StartWorkers(2, 0); !errors.Is(err, ErrInvalidPoolConfig) {
		t.Fatalf("want invalid capacity: %v", err)
	}
	if err := m.StartWorkers(2, 2); err != nil {
		t.Fatal(err)
	}
	if err := m.StartWorkers(2, 2); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("duplicate start: %v", err)
	}
	if err := m.SubmitTask(id); err != nil {
		t.Fatal(err)
	}
	m.Shutdown()
	task, err := m.GetTask(id)
	if err != nil || task.Status != StatusCompleted {
		t.Fatalf("not completed: %+v %v", task, err)
	}
	if err := m.StartWorkers(2, 2); !errors.Is(err, ErrPoolStopped) {
		t.Fatalf("restart should fail: %v", err)
	}
}

func TestActualConcurrentProcessingAndQueueFull(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	m := NewTaskManager(gatedProcessor{entered: entered, release: release})
	if err := m.StartWorkers(2, 1); err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	// Workers block inside Process until release closes. This proves overlap
	// without measuring clock time or relying on arbitrary sleeps.
	first := mustCreate(t, m, EmotionScores{Happy: 1})
	second := mustCreate(t, m, EmotionScores{Sad: 1})
	if err := m.SubmitTask(first); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, entered)
	if err := m.SubmitTask(second); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, entered)
	third := mustCreate(t, m, EmotionScores{Fear: 1})
	if err := m.SubmitTask(third); err != nil {
		t.Fatal(err)
	} // occupies the only queue slot
	fourth := mustCreate(t, m, EmotionScores{Disgust: 1})
	if err := m.SubmitTask(fourth); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("want full queue: %v", err)
	}
	task, err := m.GetTask(fourth)
	if err != nil || task.Status != StatusPending {
		t.Fatalf("rejected task changed state: %+v %v", task, err)
	}
	if err := m.SubmitTask(first); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("duplicate processing accepted: %v", err)
	}
	if err := m.ProcessTask(third); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("sync processing queued task accepted: %v", err)
	}
	close(release)
	m.Shutdown()
	for id, want := range map[int]string{first: "Happy", second: "Sad", third: "Fear"} {
		task, err := m.GetTask(id)
		if err != nil || task.Status != StatusCompleted || task.Result == nil || task.Result.DominantEmotion != want {
			t.Fatalf("task %d: %+v, error %v", id, task, err)
		}
	}
	if err := m.SubmitTask(fourth); !errors.Is(err, ErrPoolStopped) {
		t.Fatalf("submit after stop: %v", err)
	}
}

func TestManyTasksConcurrentReadsAndShutdown(t *testing.T) {
	m := NewTaskManager(EmotionProcessor{})
	if err := m.StartWorkers(4, 500); err != nil {
		t.Fatal(err)
	}
	const n = 300
	ids := make([]int, n)
	var created sync.WaitGroup
	for i := 0; i < n; i++ {
		created.Add(1)
		go func(i int) {
			defer created.Done()
			s := EmotionScores{Happy: 1}
			if i%2 == 1 {
				s = EmotionScores{Sad: 1}
			}
			id, err := m.CreateTask(s)
			if err != nil {
				t.Error(err)
				return
			}
			ids[i] = id // unique slice element for each goroutine
			if err := m.SubmitTask(id); err != nil {
				t.Error(err)
			}
		}(i)
	}
	created.Wait()
	var readers sync.WaitGroup
	for r := 0; r < 8; r++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for _, id := range ids {
				if id == 0 {
					continue
				}
				if _, err := m.GetTask(id); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	var shutdowns sync.WaitGroup
	for i := 0; i < 5; i++ {
		shutdowns.Add(1)
		go func() { defer shutdowns.Done(); m.Shutdown() }()
	}
	readers.Wait()
	shutdowns.Wait()
	seen := make(map[int]bool)
	for _, id := range ids {
		if id == 0 || seen[id] {
			t.Fatalf("missing/duplicate ID %d", id)
		}
		seen[id] = true
		task, err := m.GetTask(id)
		if err != nil || task.Status != StatusCompleted || task.Result == nil {
			t.Fatalf("task %d lost: %+v %v", id, task, err)
		}
		if task.Result.DominantEmotion != "Happy" && task.Result.DominantEmotion != "Sad" {
			t.Fatalf("unexpected result: %+v", task.Result)
		}
	}
	if err := m.SubmitTask(ids[0]); !errors.Is(err, ErrPoolStopped) {
		t.Fatalf("accepted after shutdown: %v", err)
	}
}

func TestSubmitRacingShutdown(t *testing.T) {
	// SubmitTask and Shutdown compete for the SAME lock; send-on-closed
	// must never occur, including when repeated under the race detector.
	for run := 0; run < 100; run++ {
		m := NewTaskManager(EmotionProcessor{})
		if err := m.StartWorkers(3, 8); err != nil {
			t.Fatal(err)
		}
		ids := make([]int, 30)
		for i := range ids {
			ids[i] = mustCreate(t, m, EmotionScores{Happy: 1})
		}
		var wg sync.WaitGroup
		for _, id := range ids {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				err := m.SubmitTask(id)
				if err != nil && !errors.Is(err, ErrPoolStopped) && !errors.Is(err, ErrQueueFull) {
					t.Errorf("unexpected: %v", err)
				}
			}(id)
		}
		wg.Add(1)
		go func() { defer wg.Done(); m.Shutdown() }()
		wg.Wait()
		for _, id := range ids {
			task, err := m.GetTask(id)
			if err != nil {
				t.Fatal(err)
			}
			if task.Status != StatusCompleted && task.Status != StatusPending {
				t.Fatalf("run %d: task %d stuck in %s", run, id, task.Status)
			}
		}
	}
}

func TestAsyncFailedAndSynchronousRetry(t *testing.T) {
	m := NewTaskManager(errorProcessor{})
	id := mustCreate(t, m, EmotionScores{Happy: 1})
	if err := m.ProcessTask(id); err == nil {
		t.Fatal("expected synchronous error")
	}
	task, _ := m.GetTask(id)
	if task.Status != StatusPending {
		t.Fatalf("CP1 retry behavior changed: %s", task.Status)
	}
	if err := m.StartWorkers(2, 2); err != nil {
		t.Fatal(err)
	}
	if err := m.SubmitTask(id); err != nil {
		t.Fatal(err)
	}
	m.Shutdown()
	task, _ = m.GetTask(id)
	if task.Status != StatusFailed || task.Error == "" || task.Result != nil {
		t.Fatalf("failure state missing: %+v", task)
	}
	if _, err := m.GetResult(id); !errors.Is(err, ErrResultNotReady) {
		t.Fatalf("expected result unavailable: %v", err)
	}
	if err := m.ProcessTask(id); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("failed task should not retry automatically: %v", err)
	}
}

func TestNotFoundAndInvalidStateWithPool(t *testing.T) {
	m := NewTaskManager(EmotionProcessor{})
	if err := m.StartWorkers(2, 2); err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	if err := m.SubmitTask(444); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	id := mustCreate(t, m, EmotionScores{Neutral: 1})
	if err := m.ProcessTask(id); err != nil {
		t.Fatal(err)
	}
	if err := m.SubmitTask(id); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("completed task accepted: %v", err)
	}
}

// Example illustrating deterministic result assignment independent of completion order.
func ExampleTaskManager_SubmitTask() {
	m := NewTaskManager(EmotionProcessor{})
	_ = m.StartWorkers(2, 4)
	id, _ := m.CreateAndSubmit(EmotionScores{Happy: 1})
	m.Shutdown()
	task, _ := m.GetTask(id)
	fmt.Println(task.Status, task.Result.DominantEmotion)
	// Output: Completed Happy
}
