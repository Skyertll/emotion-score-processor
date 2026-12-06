# Emotion Score Processor — Checkpoint 3 (Application Integration)

A cumulative **Golang Application Development** project. This version **extends the actual Checkpoint 2 source code** (and keeps CP1 tests and domain logic) with an HTTP API, cancelable waits, deadlines, and coordinated shutdown. No external dependencies, databases, or HTTP framework.

## Run

Requirements: Go **1.27.1** matching the original repository's `go.mod` (the code also passed tests with Go 1.23.2 in a separate compatibility check).

```powershell
go run . -addr :8080 -workers 3 -queue 5
```

Use another terminal to make requests. To stop the program, press **Ctrl+C**. It stops accepting submissions, gracefully stops HTTP, drains tasks, and waits at most 10 seconds. On timeout it logs an error and exits with status 1; a long-running task may not finish in this case.

### HTTP endpoints

`POST /tasks` — create, validate and **enqueue**; respond immediately with `202 Accepted`, never execute `Process` in the HTTP handler.

```powershell
$body = '{"happy":0.65,"sad":0.08,"angry":0.04,"neutral":0.20,"surprise":0.03,"fear":0,"disgust":0}'
Invoke-RestMethod -Uri http://localhost:8080/tasks -Method Post -ContentType application/json -Body $body
```

Response (example):

```json
{"id":1,"status":"Queued"}
```

The HTTP `Location` header is `/tasks/1`. The worker may already have progressed by the time you inspect the task, but the response is the admission snapshot.

`GET /tasks/{id}` — read a snapshot of the task (`200 OK`) without waiting:

```powershell
Invoke-RestMethod http://localhost:8080/tasks/1
```

Example after completion (the result field names are the original Go names):

```json
{
  "id": 1,
  "status": "Completed",
  "result": {
    "DominantEmotion": "Happy",
    "DominantScore": 0.65,
    "ConfidenceGap": 0.45,
    "NonNeutralScore": 0.8,
    "IsAmbiguous": false
  }
}
```

`GET /tasks/{id}?wait_ms=2000` — optional **long poll** that waits up to two seconds for a terminal status, returning `200 OK` with a completed/failed task or `504 Gateway Timeout` when the deadline expires.

```powershell
Invoke-RestMethod http://localhost:8080/tasks/1?wait_ms=2000
```

**The timeout cancels the wait, NOT the background processing.** A canceled request does not cancel a task already accepted into the worker pool. It is a useful context cancellation operation on its own, and prevents a waiting handler from remaining blocked indefinitely.

### HTTP errors

| Condition | Status | Response |
|---|---|---|
| Invalid emotion score / score sum | `400 Bad Request` | JSON `{"error":"..."}` |
| Malformed JSON, unknown field, extra JSON | `400 Bad Request` | JSON error |
| Request body above 1 MiB | `413 Request Entity Too Large` | JSON error |
| Unsupported method | `405 Method Not Allowed` | JSON error + `Allow` |
| Unknown task | `404 Not Found` | JSON error |
| Invalid task ID or `wait_ms` | `400 Bad Request` | JSON error |
| Full queue | `503 Service Unavailable` | JSON error; **no orphan task created** |
| Stopped pool | `503 Service Unavailable` | JSON error |
| Waiting deadline expired | `504 Gateway Timeout` | JSON error |
| Request canceled while waiting | request context canceled; handler returns a `408` response if the connection is still usable | JSON error |

## Architecture

```text
                         net/http
             POST /tasks       GET /tasks/{id}
                   |                |
            validation +          GetTask snapshot
            atomic admission        OR
                   |               WaitTask(ctx, id)
                   v                |
          TaskManager (RWMutex) <---+
           tasks map, IDs, done channels
                   |
       bounded buffered chan int (IDs)
                   |
       Worker 1 / Worker 2 / Worker 3
                   |
          EmotionProcessor.Process
                   |
        Completed / Failed + close done
```

**Preserved from CP1:** `EmotionScores.Validate`, seven emotion classes, deterministic `EmotionProcessor.Process`, `CreateTask`, `GetTask`, `GetResult`, synchronous `ProcessTask`, corresponding tests.

**Preserved from CP2:** configurable pool size (at least 2), bounded `chan int` queue, `SubmitTask` with `ErrQueueFull`, `Pending → Queued → Processing → Completed/Failed`, synchronized `map`, snapshots, worker drain, old `Shutdown()` API, CP2 concurrency tests.

**New in CP3:** `HTTPAPI`, `Application`, atomic HTTP admission (`CreateAndSubmitAccepted`), cancellable `WaitTask`, `WaitShutdown(ctx)`, `ShutdownContext(ctx)`, signal-handling HTTP server, HTTP and timeout tests.

**Why the HTTP create path is atomic:** `CreateAndSubmitAccepted` checks the request context and capacity under the same `RWMutex` that protects task storage and shutdown. The ID is enqueued before the task record is stored, but the worker needs that mutex before reading it, so it can never observe a missing task. If the queue is full, the method rejects without leaving a hidden Pending task in memory. After a successful admission, request cancellation does not affect the accepted background task.

**State transitions:** `Pending → Queued → Processing → Completed | Failed`. In the HTTP path admission returns `Queued`. CP1's `ProcessTask` is still available and retains its original synchronous retry behavior. Both workers and synchronous calls signal task completion by closing a per-task channel only on a terminal state.

**Synchronization:** one `sync.RWMutex` guards the mutable task map and fields, `nextID`, and pool lifecycle. Worker processing runs **outside** this lock. `GetTask` returns a detached task/result copy. The worker pool uses `sync.WaitGroup` plus a `workersDone` notification channel to make bounded shutdown waits possible without spawning a new waiter for every call.

**Shutdown:** `Application.Shutdown(ctx)` closes admission (`BeginShutdown`), calls `http.Server.Shutdown(ctx)` so active HTTP requests can finish, then calls `WaitShutdown(ctx)` to drain accepted work. All stages share the same deadline. An expired deadline returns a meaningful error, rather than falsely reporting successful shutdown. Accepted tasks are preserved during normal shutdown; once a deadline expires this is **not guaranteed** and the current process can exit. A context cannot forcibly interrupt a non-cooperative CP2 Processor, which is an intentional trade-off described in the specification.

### Why `WaitTask` uses a completion channel

Each created task gets a `taskDone[id] chan struct{}`. The processing worker closes it after it saves the terminal state. `WaitTask(ctx, id)` uses `select` on that signal and `ctx.Done()`. No polling loops, sleeps or new goroutines are needed per waiter; canceled waiters return immediately. Since the task execution is independent of HTTP context, cancellation cannot accidentally turn a completed task into a failed one.

## Verification

```powershell
gofmt -l .
go vet ./...
go test ./...
go test -race ./...
go test -count=20 ./...
```

`gofmt -l .` should print nothing. The test suite includes **all CP1 + CP2 tests** and new HTTP, cancellation, timeout, concurrent request, queue-full, and shutdown tests.

## Files

- `main.go`: executable server, flags, SIGINT/SIGTERM, 10-second termination deadline.
- `task.go`, `processor.go`, `errors.go`: domain logic from CP1.
- `manager.go`: CP2 worker pool + context-aware CP3 operations.
- `http.go`: strict JSON parsing, request validation and HTTP endpoints.
- `application.go`: coordinated HTTP/server worker shutdown.
- `manager_test.go`, `processor_test.go`, `concurrency_test.go`: preserved CP1/CP2 tests.
- `http_test.go`: CP3 integration tests.
- `DEFENSE_RU.md`: detailed Russian explanations and spoken defense answers.

## Submission

Copy these files over the corresponding files in your **existing** `emotion-score-processor` repository, preserving `.git`. Then execute the verification commands and commit/tag the finished version:

```powershell
git add .
git commit -m "Implement HTTP integration and graceful shutdown for checkpoint 3"
git push origin main
git tag checkpoint-3
git push origin checkpoint-3
```

Submit the repository and the commit/tag URL through Microsoft Teams. The ZIP does not contain `.git` and has not been pushed to your account.
