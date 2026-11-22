# Emotion Score Processor — Checkpoint 2

Individual SIS project for **Golang Application Development**. This is the **concurrent continuation of Checkpoint 1**, not an unrelated application. The Go module name and original domain model have been retained.

## What it does

Each task contains scores for seven emotion classes: Happy, Sad, Angry, Neutral, Surprise, Fear, Disgust. These are **model-generated scores**, not verified human emotions.

The existing `EmotionProcessor` validates that every score is finite and in `[0, 1]`, and that scores total 1 within `1e-6`. It calculates:

- `DominantEmotion`: highest score (first in class order wins a tie);
- `DominantScore`: largest score;
- `ConfidenceGap`: largest minus second largest;
- `NonNeutralScore`: `1 - Neutral`;
- `IsAmbiguous`: whether the confidence gap is below `0.10`.

This is the original Checkpoint 1 processing logic.

## Concurrency architecture

```text
                 CreateTask (validate, store Pending)
                              |
                         SubmitTask
                              |
                 bounded chan int (capacity 5)
                              |
            +-----------------+-----------------+
            |                 |                 |
         Worker 1          Worker 2          Worker 3
            |                 |                 |
            +-----------------+-----------------+
                              |
                EmotionProcessor.Process
                              |
             TaskManager's synchronized map
                  (state, result or error)
```

- `StartWorkers(3, 5)` creates exactly **3 long-lived workers** and a shared buffered channel of capacity **5** in the executable example.
- Workers repeatedly receive **task IDs**, not copies of mutable task records. Each worker claims a queued task under the manager lock and then processes the immutable `EmotionScores` value **outside the lock**.
- `sync.RWMutex` protects the task map, task fields, task ID counter and pool state. `GetTask` returns a detached copy, including a copy of `EmotionResult`.
- `SubmitTask` is **non-blocking**: it attempts to enqueue a task under the same lock used for state updates and shutdown. If the channel buffer is full, it returns `ErrQueueFull` and leaves that task **Pending**. There is no one-goroutine-per-task workaround.
- At most 3 tasks are processing concurrently in this example; the other accepted tasks wait in the bounded channel. Completion order is not guaranteed.
- `Shutdown()` stops accepting tasks, closes the queue under the lock, then waits for its workers via `sync.WaitGroup` **without holding the lock**. Workers finish accepted work before exiting. Calling `Shutdown` repeatedly (including concurrently) is safe. A stopped pool cannot be restarted.
- The original synchronous `ProcessTask(id)` remains available for Checkpoint 1 compatibility. Its processing is also outside the lock. A task already queued or processing cannot be claimed by it.

### State lifecycle

```text
                       CreateTask
                           |
                        Pending
                           |
               SubmitTask (when accepted)
                           |
                         Queued
                           |
                   Worker receives ID
                           |
                       Processing
                        /      \
                   success    error
                      |         |
                  Completed   Failed
```

- Invalid creation is rejected before a task ID is allocated.
- Duplicate submission of `Queued`, `Processing`, `Completed`, or `Failed` tasks returns `ErrInvalidState`.
- On `ErrQueueFull`, the task stays `Pending`; the caller can retry submitting the same ID later.
- A worker processing error moves the task to `Failed` and stores the error message (`Task.Error`); it is **not** marked as completed and is not auto-retried.
- For backwards compatibility, the original synchronous `ProcessTask` restores `Pending` after a processor error, as in CP1.
- When all accepted work has completed, `GetResult` returns the correct corresponding `EmotionResult`; otherwise it returns `ErrResultNotReady`.

### Why Shutdown/Submit cannot race

Both operations acquire `TaskManager.mu`. Submit checks `stopped`, checks the task state and attempts the non-blocking send **while holding the lock**. Shutdown sets `stopped` and closes the queue while holding that same lock. Consequently the queue is never closed concurrently with a send, and an accepted task is always marked `Queued` before a worker can read its state (workers must acquire the lock before transitioning to `Processing`). Shutdown releases the lock before calling `Wait`, so workers can update results and exit without a deadlock.

### Limitations (not required in Checkpoint 2)

- No database, HTTP API, forced interruption, timeouts or context cancellation.
- In-memory data is lost when the process exits.
- The `Processor` passed to multiple workers must itself be safe for concurrent invocation. The provided `EmotionProcessor` is stateless and safe.

## Run in VS Code (PowerShell)

Install Go 1.27.1 (the version declared in `go.mod` by the Checkpoint 1 repository). In VS Code open the **project folder**, then run:

```powershell
go version
go run .
gofmt -l .
go vet ./...
go test ./...
go test -race ./...
go test -v ./...
```

`gofmt -l .` must print nothing. `go test -race` needs a supported Go toolchain with race detector enabled. The supplied source was additionally tested in a Go 1.23.2 compatibility environment; run the official checks on your installed Go 1.27.1 before submission.

### How to push Checkpoint 2 to your existing repository

**Do not create another GitHub repository.** Copy the files from this archive into your already-cloned `emotion-score-processor` folder, replacing files with the same names and adding `concurrency_test.go` and `DEFENSE_RU.md`. Keep the existing `.git` folder and history.

```powershell
cd C:\VScode_programs\Golang\emotion-score-processor

gofmt -w *.go
go vet ./...
go test ./...
go test -race ./...

git status
git add .
git commit -m "Implement concurrent worker pool for checkpoint 2"
git push origin main
git tag checkpoint-2
git push origin checkpoint-2
```

If your repository folder is elsewhere, use that path instead. To get the commit link, run `git rev-parse HEAD` and open `https://github.com/Skyertll/emotion-score-processor/commit/<HASH>` (replace `<HASH>` with the actual output). Submit the repo link and this commit/tag on Teams.

## Tests

- CP1 regression: score validation, dominance calculations, synchronous task lifecycle, independent tasks, snapshots.
- CP2: startup/config, asynchronous submission, **actual simultaneous worker execution** using a gated processor (no sleeps), exact per-task result assignment, full queue and pending preservation, invalid/duplicate task attempts, shared-map reads alongside writes, concurrent submissions and shutdown, idempotent shutdown, post-shutdown rejection, and asynchronous processing failure.
- Test synchronization uses channels and `sync.WaitGroup`, not assumed completion order or arbitrary delays. The only test time limit acts as a hang guard.

## Files

- `task.go`: original model + `Queued`/`Failed` states and `Task.Error`.
- `processor.go`: original domain-specific calculation.
- `errors.go`: CP1 sentinel errors + pool error values.
- `manager.go`: synchronized task manager, pool, submission and shutdown.
- `main.go`: asynchronous example with three workers.
- `processor_test.go`, `manager_test.go`: CP1 regression behavior.
- `concurrency_test.go`: checkpoint 2 correctness and race tests.
- `DEFENSE_RU.md`: annotated explanations and a two-minute defense script.
