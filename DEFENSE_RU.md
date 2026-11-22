# Checkpoint 2 — объяснение для защиты

## 1. Что осталось от Checkpoint 1

Домен проекта тот же: `EmotionScores` содержит семь вероятностных оценок эмоций, `EmotionProcessor` проверяет диапазон и сумму, определяет максимальную оценку, разрыв с предпоследней по величине, долю ненейтрального состояния и флаг неоднозначности. Сохранены `CreateTask`, `GetTask`, `ProcessTask`, `GetResult`, отдельные ID и прежние проверки. Добавлена только инфраструктура конкурентности.

## 2. Какие новые компоненты

В `TaskManager` есть `queue chan int`, `mu sync.RWMutex`, `workers sync.WaitGroup`, `started`, `stopped`. Очередь хранит ID, а не указатели на Task. Worker читает ID, под блокировкой берёт `Input` и переводит `Queued -> Processing`, освобождает блокировку и обрабатывает результат. Затем захватывает блокировку и записывает `Completed`/`Failed`.

## 3. Почему именно worker pool, а не go process() на каждую задачу

Создаются фиксированные 3 goroutine, каждая обслуживает много задач. Это ограничивает максимальную одновременно выполняемую обработку. Запускать goroutine для каждой задачи — не worker pool, поскольку количество goroutine может бесконтрольно увеличиваться.

## 4. Что значит bounded queue и backpressure

`make(chan int, 5)` — канал с буфером максимум 5 *ожидающих* ID. Если все 5 мест заняты, `SubmitTask` выбирает ветку `default` в `select` и немедленно возвращает `ErrQueueFull`. Задача остаётся `Pending` и позже может быть отправлена ещё раз. Это стратегия **reject** из спецификации.

Пример:

```go
select {
case m.queue <- id:
    task.Status = StatusQueued
    return nil
default:
    return ErrQueueFull
}
```

## 5. Почему нет data race

`sync.RWMutex` защищает map, счётчик ID, статусы, результаты и состояние pool. `Lock` используется при изменении, `RLock` — при чтении. Значения `Input` передаются локальной копией, а `GetTask` возвращает копию задачи и результата. `EmotionProcessor` не имеет изменяемого состояния и допускает параллельные вызовы.

Нельзя одновременно безопасно писать в обычную `map`, даже если goroutine меняют разные ключи. Кроме того, защита `map` без защиты полей `*Task` была бы недостаточна.

## 6. Почему не держим mutex во время Process

Вычисление может быть долгим. Если держать mutex, все другие workers и `GetTask` будут вынуждены ждать, и конкурентная обработка потеряет смысл. Поэтому lock держится только для коротких переходов состояния и записи результата.

## 7. Защита от двойной обработки

`SubmitTask` проверяет, что задача `Pending`, а потом **в той же критической секции** помещает ID в канал и устанавливает `Queued`. Второй Submit уже увидит другое состояние и вернёт `ErrInvalidState`. `ProcessTask` также проверяет `Pending`, поэтому не может параллельно начать обработку задачи, которая уже отправлена в пул.

## 8. Почему безопасно закрываем очередь

Наивный `close(queue)` параллельно с `queue <- id` привёл бы к panic `send on closed channel`. Здесь и `SubmitTask`, и `Shutdown` используют **один mutex**. Закрытие никогда не пересекается с отправкой. `Shutdown` устанавливает `stopped`, закрывает очередь один раз, снимает блокировку и вызывает `Wait()`. Уже принятые ID остаются в канале, и `range` у workers дочитывает их до конца.

Если бы `Wait()` выполнялся под mutex, workers не могли бы записать результат, что вызвало бы deadlock.

## 9. Что означает завершение в разном порядке

Worker 2 может завершить Task 2 раньше, чем Worker 1 завершит Task 1. Результат привязывается к ID конкретной задачи, поэтому порядок не влияет на корректность. Тесты сравнивают значения по ID, а не очередность вывода.

## 10. Как доказали, что задачи реально выполняются одновременно

В `TestActualConcurrentProcessingAndQueueFull` специальный процессор посылает сигнал в `entered` и блокируется на `release`. Тест получает **два сигнала до освобождения процессора** — значит два workers действительно вошли в Process одновременно. Затем один ID занимает буфер из 1 места, ещё один Submit получает `ErrQueueFull`, после `close(release)` проверяется результат каждой принятой задачи. Нет зависимости от `Sleep` или порядка планирования.

## 11. Что проверяет go test -race

Race detector обнаруживает несовместимые конкурентные обращения к одной памяти без правильной синхронизации. Но даже если гонок нет, остаются возможны логические проблемы: deadlock, потеря задач, double close, неверные статусы. Поэтому тесты отдельно проверяют shutdown, очередь, результаты, дубликаты и синхронизацию.

## 12. Возможные вопросы преподавателя

**Q: Why channels?** — Workers wait for task IDs in a shared, bounded queue. A buffered channel makes producer/consumer coordination simple.

**Q: Why RWMutex?** — Many goroutines can read task snapshots concurrently, but writes to the map and task states must be exclusive.

**Q: Why WaitGroup?** — Shutdown needs to know when every long-lived worker has exited after draining the channel.

**Q: What happens when the queue is full?** — Submit returns `ErrQueueFull` immediately and leaves the task Pending.

**Q: What happens when Shutdown is called twice?** — The second call does not close the channel again; it only waits for already-running workers.

**Q: What happens if Submit and Shutdown run together?** — They acquire the same mutex. Either Submit is accepted before close and will finish, or it sees `stopped` and is rejected.

**Q: Why no Mutex while processing?** — It would serialize all worker computation and prevent timely `GetTask` calls.

**Q: What is a critical section?** — A piece of code that accesses shared mutable state and must not overlap with another incompatible operation.

**Q: Why not one goroutine per task?** — That can create unbounded concurrency, violating the pool requirement.

**Q: What if the processor fails?** — The asynchronous task becomes Failed, keeps an error message and has no successful result. Normal errors are returned/stored, not panics.

## 13. Короткий текст защиты (~2 минуты, английский)

> My project is Emotion Score Processor. It keeps the domain logic from Checkpoint 1: the application validates seven emotion scores and calculates the dominant emotion, confidence gap and ambiguity flag.
>
> In Checkpoint 2, I added concurrent processing using a worker pool. The demo starts three workers and a bounded channel queue with capacity five. I submit existing task IDs using SubmitTask. The call returns as soon as the ID is accepted into the queue; it does not wait for processing.
>
> Each worker repeatedly receives an ID, changes the task from Queued to Processing, runs the original emotion processor, and stores the result in the correct task. The tasks are stored in a map protected by an RWMutex. I release the lock before the actual calculation so several workers can process different tasks in parallel.
>
> If the queue is full, SubmitTask returns ErrQueueFull without changing the task from Pending. Re-submitting a Queued or Completed task is rejected.
>
> Shutdown stops new submissions, closes the task channel, and uses a WaitGroup to wait until every accepted task has been processed. Submitting and closing use the same mutex, so a send-on-closed-channel panic cannot happen.
>
> I added tests for real overlapping processing, correct results, full queues, duplicate submissions, concurrent access, and shutdown. The tests also pass with the Go race detector.

## 14. Команды для проверки и сдачи

```powershell
go run .
gofmt -l .
go vet ./...
go test ./...
go test -race ./...

git add .
git commit -m "Implement concurrent worker pool for checkpoint 2"
git push origin main
git tag checkpoint-2
git push origin checkpoint-2
```

Все команды Git выполняй **в существующей папке репозитория**, чтобы сохранить историю CP1. Не удаляй `.git`.
