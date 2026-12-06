package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func cp3Manager(t *testing.T, p Processor, workers, capacity int) *TaskManager {
	t.Helper()
	m := NewTaskManager(p)
	if err := m.StartWorkers(workers, capacity); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	return m
}
func httpCall(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}
func TestHTTPCreateGetAndStatusCodes(t *testing.T) {
	m := cp3Manager(t, EmotionProcessor{}, 3, 8)
	h := (&HTTPAPI{Manager: m}).Handler()
	r := httpCall(h, "POST", "/tasks", `{"happy":0.7,"neutral":0.3}`)
	if r.Code != 202 || r.Header().Get("Location") != "/tasks/1" {
		t.Fatalf("post: %d %s", r.Code, r.Body)
	}
	var posted taskView
	if err := json.Unmarshal(r.Body.Bytes(), &posted); err != nil {
		t.Fatal(err)
	}
	if posted.ID != 1 || posted.Status != StatusQueued {
		t.Fatalf("post state %+v", posted)
	}
	m.Shutdown()
	r = httpCall(h, "GET", "/tasks/1", "")
	if r.Code != 200 {
		t.Fatalf("get: %d %s", r.Code, r.Body)
	}
	var got taskView
	if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusCompleted || got.Result == nil || got.Result.DominantEmotion != "Happy" {
		t.Fatalf("result: %+v", got)
	}
	for _, tc := range []struct {
		method, path, body string
		code               int
	}{
		{"POST", "/tasks", `{"happy":0.2}`, 400},
		{"POST", "/tasks", `{"happy":`, 400},
		{"POST", "/tasks", `{"happy":1,"unexpected":3}`, 400},
		{"POST", "/tasks", `{"happy":1} {"sad":1}`, 400},
		{"POST", "/tasks", `[]`, 400},
		{"POST", "/tasks", `{"happy":1}`, 503},
		{"GET", "/tasks/999", "", 404},
		{"GET", "/tasks/nope", "", 400},
		{"GET", "/tasks/-1", "", 400},
		{"GET", "/tasks/1?wait_ms=wat", "", 400},
		{"PUT", "/tasks", "", 405},
		{"POST", "/tasks/1", "", 405},
	} {
		r = httpCall(h, tc.method, tc.path, tc.body)
		if r.Code != tc.code {
			t.Errorf("%s %s got %d want %d: %s", tc.method, tc.path, r.Code, tc.code, r.Body)
		}
		if r.Header().Get("Content-Type") == "" {
			t.Errorf("missing content-type %s", tc.path)
		}
	}
}
func TestHTTPFullQueueAndNoOrphans(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	m := cp3Manager(t, gatedProcessor{entered: entered, release: release}, 2, 1)
	h := (&HTTPAPI{Manager: m}).Handler()
	t.Cleanup(func() { close(release) })
	if got := httpCall(h, "POST", "/tasks", `{"happy":1}`); got.Code != 202 {
		t.Fatal(got.Code)
	}
	awaitSignal(t, entered)
	if got := httpCall(h, "POST", "/tasks", `{"sad":1}`); got.Code != 202 {
		t.Fatal(got.Code)
	}
	awaitSignal(t, entered)
	if got := httpCall(h, "POST", "/tasks", `{"fear":1}`); got.Code != 202 {
		t.Fatal(got.Code)
	}
	if got := httpCall(h, "POST", "/tasks", `{"disgust":1}`); got.Code != 503 {
		t.Fatalf("queue full got %d %s", got.Code, got.Body)
	}
	m.mu.RLock()
	count := len(m.tasks)
	m.mu.RUnlock()
	if count != 3 {
		t.Fatalf("rejected POST created orphan task: %d", count)
	}
}
func TestWaitTaskCanceledAndTimeoutBackgroundUnchanged(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	m := cp3Manager(t, gatedProcessor{entered: entered, release: release}, 2, 2)
	id := mustCreate(t, m, EmotionScores{Happy: 1})
	if err := m.SubmitTask(id); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, entered)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.WaitTask(ctx, id); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel2()
	if _, err := m.WaitTask(ctx2, id); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline: %v", err)
	}
	h := (&HTTPAPI{Manager: m}).Handler()
	rr := httpCall(h, "GET", fmt.Sprintf("/tasks/%d?wait_ms=1", id), "")
	if rr.Code != 504 {
		t.Fatalf("expected 504 got %d %s", rr.Code, rr.Body)
	}
	task, err := m.GetTask(id)
	if err != nil || task.Status != StatusProcessing {
		t.Fatalf("background task was canceled: %+v %v", task, err)
	}
	closeSignal := make(chan struct{})
	go func() { m.Shutdown(); close(closeSignal) }()
	close(release) // release gated worker before deadline
	select {
	case <-closeSignal:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown blocked")
	}
	done, err := m.WaitTask(context.Background(), id)
	if err != nil || done.Status != StatusCompleted {
		t.Fatalf("task not completed: %+v %v", done, err)
	}
}
func TestHTTPConcurrentRequests(t *testing.T) {
	m := cp3Manager(t, EmotionProcessor{}, 4, 1024)
	h := (&HTTPAPI{Manager: m}).Handler()
	const n = 180
	ids := make(chan int, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httpCall(h, "POST", "/tasks", `{"happy":1}`)
			if r.Code != 202 {
				t.Errorf("POST %d %s", r.Code, r.Body)
				return
			}
			var task taskView
			if err := json.Unmarshal(r.Body.Bytes(), &task); err != nil {
				t.Error(err)
				return
			}
			ids <- task.ID
			if read := httpCall(h, "GET", fmt.Sprintf("/tasks/%d", task.ID), ""); read.Code != 200 {
				t.Errorf("GET %d", read.Code)
			}
		}()
	}
	wg.Wait()
	close(ids)
	m.Shutdown()
	seen := map[int]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate ID %d", id)
		}
		seen[id] = true
		r := httpCall(h, "GET", fmt.Sprintf("/tasks/%d", id), "")
		var task taskView
		if err := json.Unmarshal(r.Body.Bytes(), &task); err != nil {
			t.Fatal(err)
		}
		if task.Status != StatusCompleted || task.Result == nil {
			t.Fatalf("task %d: %+v", id, task)
		}
	}
	if len(seen) != n {
		t.Fatalf("processed %d/%d", len(seen), n)
	}
}
func TestAppGracefulShutdownAndTimeout(t *testing.T) {
	t.Run("graceful", func(t *testing.T) {
		entered := make(chan struct{}, 2)
		release := make(chan struct{})
		m := cp3Manager(t, gatedProcessor{entered: entered, release: release}, 2, 2)
		app := NewApplication(m, ":0")
		id := mustCreate(t, m, EmotionScores{Happy: 1})
		if err := m.SubmitTask(id); err != nil {
			t.Fatal(err)
		}
		awaitSignal(t, entered)
		finished := make(chan error, 1)
		go func() { finished <- app.Shutdown(context.Background()) }()
		// Admission closure is synchronized, not based on wall-clock delays.
		select {
		case <-finished:
			t.Fatal("shutdown returned before worker finished")
		default:
		}
		close(release)
		select {
		case err := <-finished:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("shutdown deadlock")
		}
		if err := m.SubmitTask(mustCreate(t, m, EmotionScores{Sad: 1})); !errors.Is(err, ErrPoolStopped) {
			t.Fatalf("after shutdown: %v", err)
		}
		task, _ := m.GetTask(id)
		if task.Status != StatusCompleted {
			t.Fatalf("lost accepted task: %+v", task)
		}
		if err := app.Shutdown(context.Background()); err != nil {
			t.Fatalf("idempotent shutdown: %v", err)
		}
	})
	t.Run("deadline", func(t *testing.T) {
		entered := make(chan struct{}, 2)
		release := make(chan struct{})
		m := cp3Manager(t, gatedProcessor{entered: entered, release: release}, 2, 2)
		defer close(release)
		id := mustCreate(t, m, EmotionScores{Happy: 1})
		if err := m.SubmitTask(id); err != nil {
			t.Fatal(err)
		}
		awaitSignal(t, entered)
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
		defer cancel()
		if err := NewApplication(m, ":0").Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected shutdown timeout, got %v", err)
		}
		if err := m.SubmitTask(mustCreate(t, m, EmotionScores{Sad: 1})); !errors.Is(err, ErrPoolStopped) {
			t.Fatalf("still accepts tasks: %v", err)
		}
	})
}
