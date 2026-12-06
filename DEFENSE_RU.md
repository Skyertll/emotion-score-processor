# Checkpoint 3 — подробная подготовка к защите

## 1. Что изменилось с CP1 и CP2

Checkpoint 1: `CreateTask` проверяет семь значений эмоций, сохраняет задачу и `ProcessTask` синхронно вычисляет `EmotionResult` (dominant emotion, dominant score, confidence gap, non-neutral score, ambiguity).

Checkpoint 2: добавили `TaskManager` с `sync.RWMutex`, `chan int` фиксированной ёмкости и несколькими постоянными workers. `SubmitTask` отправляет ID без ожидания вычисления. `Shutdown` закрывает очередь и дожидается workers. Старые методы и тесты сохранены.

Checkpoint 3: добавили `net/http`, `context.Context` для **отменяемого ожидания результата** и дедлайн для нормального завершения HTTP-сервера и workers. Обработка по-прежнему осуществляется через тот же worker pool — HTTP-обработчики не вызывают `Processor.Process`.

## 2. Полный путь запроса POST /tasks

1. `http.Server` принимает подключение и направляет запрос в `HTTPAPI.tasks`.
2. Проверяем, что метод POST. Ограничиваем тело одним МиБ (`http.MaxBytesReader`).
3. `json.Decoder` читает JSON в `EmotionScores`. Включён `DisallowUnknownFields`, проверяется отсутствие второго JSON-объекта.
4. `CreateAndSubmitAccepted(r.Context(), scores)` вызывает `Validate`: каждое число в [0,1], не NaN/Inf, сумма ~1.
5. Под `m.mu.Lock()` проверяется отмена запроса, состояние пула и доступность буфера.
6. Успешный `select { case m.queue <- id: ...; default: ... }` отправляет ID, создаёт запись `Task{StatusQueued}`, канал завершения `taskDone[id]`, увеличивает `nextID`.
7. Метод возвращает `202 Accepted` и `Location: /tasks/{id}`, а HTTP-handler уже заканчивает работу.
8. Worker получает ID из `range m.queue`, под mutex переводит задачу в Processing, копирует input, отпускает mutex.
9. `EmotionProcessor.Process` вычисляет результат без блокировки общей map.
10. Worker снова берёт mutex, сохраняет результат + статус Completed либо Failed + текст ошибки, закрывает `taskDone[id]`, отпускает mutex.
11. Клиент может получить состояние через GET — порядок завершения задач не гарантируется.

Важный нюанс: ID добавляется в очередь перед созданием записи в `tasks` внутри **одной критической секции**. Worker обязан взять тот же mutex до доступа к map и поэтому не может увидеть частично созданную запись. Если очередь заполнена, `503` возвращается без создания невидимой Pending-задачи.

## 3. GET /tasks/{id} и таймаут

Без query: `GetTask(id)` берёт `RLock`, создаёт копию `Task` и отдельную копию `Result`. Поэтому клиент не получает доступа к внутренней памяти.

С `?wait_ms=2000`: создаётся `context.WithTimeout(r.Context(), 2*time.Second)`, затем вызывается `WaitTask(ctx, id)`.

Важный код:

```go
select {
case <-done: return m.GetTask(id)
case <-ctx.Done(): return Task{}, ctx.Err()
}
```

`done` закрывается только после записи Completed/Failed, то есть при получении сигнала результат согласован. При истечении срока WaitTask возвращает `context.DeadlineExceeded`, GET отвечает 504. При отмене ожидания WaitTask возвращает `context.Canceled`. Никакая новая goroutine для ожидания не создаётся, так что утечки от отменённых ожиданий нет.

**Почему нельзя напрямую передать `r.Context()` в долгую фоновую обработку?** Запрос POST может завершиться сразу после принятия ID, и его контекст отменится. Тогда выполнение уже принятой задачи ошибочно прервётся. Здесь HTTP context контролирует **admission / wait**, а не `EmotionProcessor.Process`.

## 4. Shutdown — порядок операций

Сигналы Ctrl+C, SIGTERM обрабатывает `signal.NotifyContext` в `main.go`.

`Application.Shutdown(ctx)`:

1. `Manager.BeginShutdown()` под одним mutex со SubmitTask запрещает приём новых задач и закрывает очередь ровно один раз.
2. `Server.Shutdown(ctx)` мягко останавливает HTTP-сервер: закрывает слушатель, ждёт обычных активных HTTP-запросов.
3. `Manager.WaitShutdown(ctx)` ждёт закрытия `workersDone`, за которым стоит один `sync.WaitGroup` всех workers.
4. Время на операции ограничено **одним** 10-секундным timeout из `main.go`.
5. Когда deadline истёк, возвращается ошибка, main пишет её в лог и выходит с кодом 1. **Нельзя утверждать, что все задачи завершились после deadline**.

Почему workers не теряют задания при обычной остановке? Закрытие buffered channel не выбрасывает накопленные ID; worker дочитывают буфер до конца. Новый SubmitTask и BeginShutdown используют одну блокировку, что исключает `send on closed channel`.

Почему не ждать под mutex? Workers должны взять mutex, чтобы записать результаты. Если shutdown удержит lock при Wait(), произойдёт deadlock.

## 5. Какими инструментами мы пользуемся и почему

- **`net/http`**: минимальный HTTP API без сторонних фреймворков.
- **`context.Context`**: сигнал отмены, который распространяется в WaitTask, и дедлайн у HTTP-запроса и Shutdown.
- **`context.WithTimeout`**: конкретные ограничения ожидания `?wait_ms` и времени завершения программы.
- **`chan int`**: ограниченная FIFO-очередь ID задач, используется workers; создаётся один раз.
- **`sync.RWMutex`**: защищает map, счётчик ID, статусы и результаты, состояние очереди и pool.
- **`sync.WaitGroup`**: фиксирует число workers; ждать прекращения работы можно через `workersDone` и `ctx`.
- **`select/default`**: не блокировать HTTP при полной очереди — ответ 503.
- **`errors.Is`**: стабильные проверки причин ошибок для выбора HTTP-кодов.
- **`httptest`**: проверка HTTP без запуска постоянного сетевого сервера.

## 6. Соответствие требованиям спецификации

| Требование | Реализация | Тест |
|---|---|---|
| Сохранение CP1/CP2 | `processor.go`, `manager.go`, старые методы | Старые `*_test.go` |
| POST /tasks JSON + validation | `HTTPAPI.tasks` | `TestHTTPCreateGetAndStatusCodes` |
| Создание ID и асинхронный submit | `CreateAndSubmitAccepted` | `TestHTTPCreateGetAndStatusCodes` |
| GET /tasks/{id} + результат | `HTTPAPI.taskByID` | `TestHTTPCreateGetAndStatusCodes` |
| Ошибки и malformed JSON | strict decoder, `apiFail` | `TestHTTPCreateGetAndStatusCodes` |
| Queue full | `select/default`, HTTP 503 | `TestHTTPFullQueueAndNoOrphans` |
| Конкурентные HTTP-запросы | `RWMutex`, bounded queue | `TestHTTPConcurrentRequests` |
| Context cancellation | `WaitTask(ctx,id)` | `TestWaitTaskCanceledAndTimeoutBackgroundUnchanged` |
| Deadline | `WithTimeout` GET wait, shutdown | тот же + `TestAppGracefulShutdownAndTimeout` |
| Cancellation without loss | HTTP ctx stops waiting, not worker | `TestWaitTaskCanceledAndTimeoutBackgroundUnchanged` |
| Graceful shutdown | `BeginShutdown`, `Server.Shutdown`, `WaitShutdown` | `TestAppGracefulShutdownAndTimeout` |
| Reject after shutdown | `stopped`, HTTP 503 | `TestHTTPCreateGetAndStatusCodes` |
| Race detector | one RWMutex + channel handoff | `go test -race ./...` |

## 7. Возможные вопросы преподавателя — ответы по-английски

**Q: How does POST /tasks work?**

A: The HTTP handler decodes and validates JSON, atomically creates and submits a task ID to the bounded queue, and returns HTTP 202. A background worker performs the emotion calculation. The handler does not process the task itself.

**Q: How is GET different from POST?**

A: GET returns a safe snapshot of the current task state and its result, if available. It can optionally wait using a context timeout. POST only accepts a task for asynchronous processing.

**Q: What is context.Context?**

A: Context carries cancellation signals and deadlines across function calls. It lets an operation stop waiting when the caller cancels it or a timeout expires.

**Q: Where is context used in your project?**

A: POST checks the request context before admitting work. GET with wait_ms uses context.WithTimeout and WaitTask. Application.Shutdown also receives a context with a ten-second deadline.

**Q: Does canceling a GET stop the worker?**

A: No. It only stops waiting for the result. The task continues in the worker pool. This prevents an HTTP request from accidentally canceling accepted background work.

**Q: What happens when a task is not done before wait_ms?**

A: WaitTask returns context.DeadlineExceeded and the API returns HTTP 504. The task remains in its actual queued or processing state.

**Q: Why is it incorrect to return HTTP 200 only after processing in POST?**

A: The spec requires asynchronous processing. POST must acknowledge the accepted task promptly and return its ID, not wait for the worker to finish.

**Q: Why are you using HTTP 202?**

A: 202 Accepted means that the request was accepted for processing but the background result may not be ready yet.

**Q: How do you handle a full queue?**

A: A non-blocking select rejects new submissions with ErrQueueFull and HTTP 503. This is backpressure. It avoids unbounded memory or unlimited goroutines.

**Q: Why is the server concurrency-safe?**

A: Multiple HTTP handlers and worker goroutines access the manager. All mutable task data and pool state are protected by RWMutex. Workers release the mutex during calculations, and GetTask returns copies.

**Q: How do you avoid send on closed channel?**

A: Both task admission and shutdown hold the same mutex while sending or closing. A submission is either accepted before the close or rejected after the stopped flag is set.

**Q: How does graceful shutdown work?**

A: First we stop accepting new work. Then http.Server.Shutdown waits for HTTP requests. Workers drain buffered tasks, and WaitShutdown waits for them. We use one context deadline to avoid waiting forever.

**Q: What happens if the shutdown timeout expires?**

A: The application reports the timeout. Accepted tasks might still be running and are not guaranteed to finish before the process exits. We do not claim a successful graceful shutdown.

**Q: Why do you use WaitGroup and a done channel?**

A: WaitGroup tracks when the fixed worker goroutines exit. A single done channel closes after WaitGroup reaches zero, allowing context-aware waiting without leaking a goroutine per shutdown call.

**Q: What if you remove the mutex around admission and close?**

A: SubmitTask and Shutdown could race. A sender might attempt to send into a closed channel, causing a panic. Task state transitions might also become inconsistent.

**Q: What if you use the HTTP context for the background worker?**

A: The request context is canceled when the request finishes. A successfully queued task might then be canceled unexpectedly, violating the asynchronous processing contract.

**Q: What would you improve later?**

A: I could add persistent storage, authentication, metrics, per-task cancellation with a separate task context, and more detailed application observability.

## 8. Короткий скрипт защиты на английском (~2 минуты)

> My project is Emotion Score Processor. Checkpoint 1 implemented synchronous emotion score analysis, and Checkpoint 2 added a bounded queue and a reusable worker pool. Checkpoint 3 integrates the same application with an HTTP API using the Go standard library.
>
> POST /tasks accepts JSON with seven emotion scores. The handler validates the input, creates and enqueues a task atomically, and immediately returns HTTP 202 with the task ID. The handler does not calculate emotions itself. Our existing workers receive IDs from a bounded channel, compute results, and save the final state in the manager.
>
> GET /tasks/{id} returns a snapshot of the current state and result. I also added an optional wait_ms parameter. It uses context.WithTimeout to wait for the task to finish, and returns a timeout error if necessary. If the client cancels the request, it stops waiting but the already accepted background task continues.
>
> The shared task map and state transitions are protected by sync.RWMutex. Processing runs outside the critical section. When the queue is full, POST returns 503 instead of creating unlimited work.
>
> For graceful shutdown, the application first stops admitting new tasks, then gracefully shuts down the HTTP server, and waits for the workers to finish buffered tasks. A ten-second context deadline prevents infinite waiting. All previous checkpoint tests still pass, and I added HTTP, cancellation, timeout and shutdown tests, including the Go race detector.

## 9. Как показать код на защите

1. `main.go`: создание пула, сервер, сигнал, 10-секундный timeout.
2. `http.go`: POST, GET, ошибки 400/404/503/504.
3. `manager.go`: `CreateAndSubmitAccepted`, `WaitTask`, `BeginShutdown`, `WaitShutdown`.
4. `application.go`: порядок завершения.
5. `http_test.go`: доказательства корректности, отсутствие race, полный буфер, cancellation.

Команды: `go run .`, `go test ./...`, `go test -race ./...`, `go vet ./...`.

### Честные ограничения

- In-memory хранилище теряется при завершении процесса — база данных не требуется.
- Контекст отменяет **ожидание**, а не выполняющуюся CPU-bound обработку эмоций: этого достаточно для требования о meaningful cancellation одной операции.
- Если процессор никогда не вернёт управление, Shutdown завершится по deadline с ошибкой; после выхода процесса работа может быть потеряна.
- При чрезвычайной загрузке очередь отклоняет запросы (503), не создавая скрытых Pending задач.
