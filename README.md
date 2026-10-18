# Emotion Score Processor

Individual SIS project for Golang Application Development — Checkpoint 1.

The application accepts scores for seven emotion classes (Happy, Sad, Angry, Neutral, Surprise, Fear, Disgust), validates them, and computes the dominant class, its score, the difference from the second-highest score, the non-neutral score, and an ambiguity flag. These are properties of model scores, not verified human emotions.

## Requirements

Go 1.27 (as required by the course specification).

## Run

```bash
go run .
```

## Validate

```bash
gofmt -l .
go vet ./...
go test ./...
```

## Task lifecycle

- `Pending`: created with validated input; no result yet.
- `Processing`: the synchronous processor is executing.
- `Completed`: result stored and available.

Allowed transitions: `Pending -> Processing -> Completed`. Reprocessing a completed task is rejected. If the processor returns an error, the task returns to `Pending` with no result, allowing retry. Invalid input is rejected before creating a task.

## Rules

- Each score must be finite and in `[0, 1]`.
- Score sum must equal 1 within a tolerance of `1e-6`.
- The first class in fixed order wins a tie for the maximum score.
- `ConfidenceGap = largest - second largest`.
- `NonNeutralScore = 1 - Neutral`.
- `IsAmbiguous = ConfidenceGap < 0.10` (project-specific threshold).

## Design

- `Task` holds ID, input, state, and an optional result.
- `TaskManager` stores independent tasks in `map[int]*Task` and uses a `Processor` interface.
- `EmotionProcessor` is a deterministic implementation of that interface.
- `GetTask` returns a copy, preventing callers from mutating stored results.
- The implementation is synchronous and in-memory. Concurrency and HTTP are reserved for later checkpoints.
