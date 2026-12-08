# TripGo — репозиторий для лабораторных работ

Заготовка курса «Разработка микросервисов на Go». Здесь вы делаете все пять
работ: каждая следующая продолжает предыдущую, переписывать сервис с нуля не
нужно.

## Что делать сразу

1. **Fork** этого репозитория к себе. Форк нужен, чтобы преподаватели видели
   список всех работ курса одной страницей.
2. Заведите модуль:

```bash
git clone git@github.com:<ваш-логин>/<ваш-репозиторий>.git
cd <ваш-репозиторий>
go mod init github.com/<ваш-логин>/<ваш-репозиторий>
```

Путь модуля потом не меняется — иначе придётся править все импорты. Проще всего
взять адрес своего репозитория, каким бы он ни был.

Дальше — [`homework/docs/getting-started.md`](https://github.com/course-go-autumn-2026/course/blob/main/homework/docs/getting-started.md)
в репозитории курса: инструменты, окружение, миграции, вид сданной работы.

## Где что лежит

| Что | Где |
|---|---|
| Задания, документация, контракты | [`course-go-autumn-2026/course`](https://github.com/course-go-autumn-2026/course) |
| Слайды и записи лекций | [`lections/`](https://github.com/course-go-autumn-2026/course/tree/main/lections) |
| Как оценивают, дедлайны, порядок сдачи | [`homework/docs/grading.md`](https://github.com/course-go-autumn-2026/course/blob/main/homework/docs/grading.md) |
| Локальное окружение и утилита `tripgoctl` | [`course-go-autumn-2026/course-infra`](https://github.com/course-go-autumn-2026/course-infra) |

Задания появляются по мере курса, каждое — после своей пары лекций.

## Как сдавать

Ветка `homework/NN` от `main`, pull request в `main` своего форка, ССЫЛКУ НИКУДА СКИДЫВАТЬ НЕ НУЖНО, ревьюер сам найдет ее внутри вашего форка. Подробно — в `grading.md` репозитория курса.

## Чужие работы

Форки видны всем, включая ваши. Смотреть чужие решения, пока идёт курс, —
плохая идея: одинаковый код виден сразу, а разбираться на защите придётся
самому.

---

## Лабораторная работа 1. HTTP API и PostgreSQL

В этой работе реализован простой сервис для управления поездками на Go.

Сервис позволяет:
- создавать поездки;
- получать информацию о поездке по ID;
- завершать поездки;
- проверять состояние сервера и подключение к базе данных.

Данные хранятся в PostgreSQL.

### Используемые технологии

- Go
- PostgreSQL
- pgxpool
- Squirrel
- Chi
- Goose
- oapi-codegen

### Запуск проекта

Для работы нужны Go, Docker и tripgoctl.

Сначала запускаем окружение:

```bash
tripgoctl cluster start
tripgoctl environment start
```

После запуска окружения применяем миграции:

```bash
make migrate
```

Запускаем сервер:

```bash
make run
```

По умолчанию сервер доступен на порту 8080.

### Основные команды

```bash
make migrate
make run
make generate
make test
```

- `migrate` — применение миграций базы данных.
- `run` — запуск сервиса.
- `generate` — генерация Go-кода из OpenAPI.
- `test` — запуск тестов.

### Переменные окружения

Настройки берутся из файла `.env`, который создаётся через tripgoctl.

Основные переменные:

- `HTTP_ADDR` — адрес HTTP-сервера.
- `LOG_LEVEL` — уровень логирования.
- `SHUTDOWN_TIMEOUT` — время на остановку сервера.
- `DATABASE_URL` — подключение к PostgreSQL.
- `DATABASE_MAX_CONNS` — максимальное количество соединений.
- `DATABASE_MIN_CONNS` — минимальное количество соединений.
- `DATABASE_MAX_CONN_LIFETIME` — время жизни соединения.
- `DATABASE_CONNECT_TIMEOUT` — таймаут подключения.
- `DATABASE_QUERY_TIMEOUT` — таймаут SQL-запросов.

Также предусмотрены настройки HTTP-таймаутов:

- `HTTP_READ_TIMEOUT`
- `HTTP_READ_HEADER_TIMEOUT`
- `HTTP_WRITE_TIMEOUT`
- `HTTP_IDLE_TIMEOUT`

Пример настроек находится в `.env.example`.

### HTTP API

Реализованы следующие запросы:

| Метод | Путь | Назначение |
|---|---|---|
| POST | /api/v1/trips | Создание поездки |
| GET | /api/v1/trips/{tripId} | Получение поездки |
| POST | /api/v1/trips/{tripId}/finish | Завершение поездки |
| GET | /health | Проверка работы сервера |
| GET | /ready | Проверка подключения к БД |

### Решения

#### Транзакции

Для управления транзакциями реализован TxManager.

Транзакция открывается через Do() и передаётся через context.Context.

Если операция прошла успешно, выполняется COMMIT. Если произошла ошибка или паника, выполняется ROLLBACK.

Если транзакция уже существует, повторный вызов Do() использует её, а не открывает новую.

Для транзакций выбран уровень изоляции Read Committed. Его достаточно для этой работы, потому что основные ограничения дополнительно обеспечиваются PostgreSQL.

#### Создание поездки

При создании поездки данные записываются в таблицы trips и trip_status_history.

Обе операции выполняются в одной транзакции. Если одна из них завершится ошибкой, изменения откатываются.

#### Защита от двух активных поездок

Для таблицы trips создан частичный уникальный индекс по driver_id для поездок со статусом active.

Он не позволяет одному водителю иметь две активные поездки одновременно.

При нарушении ограничения сервис возвращает ошибку 409 driver_busy.

#### Завершение поездки

При завершении статус меняется с active на completed.

Изменение выполняется через UPDATE с проверкой текущего статуса. Это защищает от повторного завершения поездки.

Если поездка уже завершена, возвращается ошибка 409 trip_completed.

#### Проверка состояния

/health проверяет, что HTTP-сервер работает.

/ready дополнительно проверяет доступность PostgreSQL.

Если база недоступна, /ready возвращает 503 Service Unavailable.

---

## Лабораторная работа 2. Архитектура, качество кода и observability

Во второй лабораторной внешний HTTP API остался прежним, но реализация
разделена на слои, добавлены тесты, линтер и наблюдаемость через OpenTelemetry.
Новые HTTP-ручки и миграции для этой работы не добавлялись.

### Архитектура

```text
HTTP-клиент
    |
    v
internal/http/trip/{create,get,finish}
    |
    v
internal/usecase/trip/{create,get,finish}
    |                         \
    v                          v
internal/domain/trip     интерфейсы зависимостей
                               |
                               v
                      internal/repository/trip
                               |
                               v
                       internal/infra/postgres
                               |
                               v
                           PostgreSQL
```

- `cmd/trip-service/main.go` загружает конфигурацию, запускает сервер и
  обеспечивает корректную остановку по сигналам.
- `internal/container` создаёт конкретные зависимости и соединяет их.
- `internal/domain/trip` содержит модель поездки, статусы, переход `Finish`,
  ошибки и тип ошибки валидации; не зависит от HTTP и БД.
- `internal/usecase/trip/{create,get,finish}` реализует сценарии приложения.
  Сценарии не знают о реализации PostgreSQL и HTTP.
- `internal/http/trip/{create,get,finish}` разбирает запросы и возвращает
  ответы по OpenAPI-контракту. `internal/http/domainerror` централизованно
  преобразует доменные ошибки в HTTP Problem по RFC 9457.
- `internal/repository/trip` реализует сохранение и чтение поездок в БД;
  `internal/infra/postgres` управляет пулом соединений и транзакциями.
- `internal/infra/telemetry` настраивает OpenTelemetry, JSON-логи `slog`
  и метрики. `internal/http/middleware` обрабатывает входящие запросы.

Зависимости направлены от внешних слоёв к внутренним. Узкие интерфейсы
объявлены в `contract.go` на стороне **потребителя** (usecase или обработчика),
а не в реализации репозитория. Это позволяет подменять зависимости моками
через `gomock` и добавлять другие транспорты без изменения домена.

### Принятые решения

- Создание поездки и запись первого статуса выполняются в одной транзакции.
  При ошибке обе операции откатываются.
- Уникальный частичный индекс PostgreSQL запрещает две активные поездки
  у одного водителя. Ошибка преобразуется в `409 driver_busy`.
- Завершение поездки — доменный переход `active` → `completed` с условным
  `UPDATE` и записью истории внутри транзакции. Повторная попытка даёт
  `409 trip_completed`.
- Ошибки валидации преобразуются в `400 invalid_request`, отсутствие поездки
  — в `404 trip_not_found`, неожиданные ошибки — в `500 internal_error` без
  раскрытия внутреннего текста исключения.
- Для HTTP используется цепочка middleware
  `Recover → Tracing → Logging → Metrics → router`.
- Каждый HTTP-запрос логируется один раз после ответа, бизнес-события
  создания и завершения поездки записываются отдельно.

### Запуск лабораторной работы 2

Требуются Go, Docker, `tripgoctl` и `golangci-lint` версии 2.

```bash
tripgoctl cluster start
tripgoctl environment start
tripgoctl connect
make migrate
make run
```

`tripgoctl connect` создаёт локальный `.env` с адресами PostgreSQL и
OTLP-коллектора. Секреты в репозиторий не добавляются. Перечень переменных
находится в `.env.example`. Для OpenTelemetry используются
`OTEL_SERVICE_NAME`, `OTEL_EXPORTER_OTLP_ENDPOINT`,
`OTEL_EXPORTER_OTLP_PROTOCOL`, `OTEL_RESOURCE_ATTRIBUTES` и
`OTEL_TRACES_SAMPLER`.

### Генерация кода и проверка

```bash
make generate
make lint
make test
make test-integration
```

- `make generate` обновляет OpenAPI-код и тестовые моки из `contract.go`.
  Сгенерированные моки хранятся рядом с тестами.
- `make lint` запускает `golangci-lint` с `.golangci.yml` преподавателя.
- `make test` запускает unit-тесты с `-race` и печатает покрытие.
- `make test-integration` дополнительно запускает тесты PostgreSQL,
  помеченные `//go:build integration`; нужен запущенный PostgreSQL и `.env`.
- В домене и во всех трёх usecase покрытие превышает требуемые 50%.

### Наблюдаемость

Сервис отправляет трейсы и метрики через OTLP-коллектор. Трейсы просматриваются
в Jaeger, метрики — в Prometheus/Grafana; актуальные адреса выдаёт
`tripgoctl connect`.

В каждом логе запроса присутствуют `trace_id` и `span_id`, позволяющие найти
соответствующий трейс в Jaeger. HTTP-спаны содержат вложенные операции
PostgreSQL (`BEGIN`, `INSERT`, `SELECT`, `UPDATE`, `COMMIT`). Метки маршрутов
содержат шаблон (`/api/v1/trips/{tripId}`), а не конкретный UUID.

Обязательные метрики лабораторной работы 2:

| Метрика | Назначение |
|---|---|
| `http.server.request.duration` | Гистограмма времени HTTP-ответов |
| `http.server.active_requests` | Количество текущих HTTP-запросов |
| `db.client.operation.duration` | Гистограмма длительности запросов к PostgreSQL |
| `tripgo.trips.created` | Счётчик созданных поездок |
| `tripgo.trips.completed` | Счётчик завершённых поездок |

Скриншоты трассы HTTP + PostgreSQL из Jaeger и метрик из Grafana
прикладываются **в описание Pull Request** `homework/02` → `main` своего форка.


---

## Лабораторная работа 3. Координаты, очередь и worker pool

В этой работе сервис принимает координаты активных поездок, возвращает маршрут
и автоматически запрашивает свежую координату через Push Service, если водитель
давно не отправлял данные.

### Архитектура опроса устаревших поездок

```text
PostgreSQL (trips, trip_positions)
           |
           v
Scanner: time.Ticker -> FindStaleTripsBatch()
           |
           v
Дедупликация по trip_id (map + sync.Mutex)
           |
           v
Ограниченная приоритетная очередь (container/heap)
           |
           v
Worker Pool: фиксированное число воркеров
           |
           v
Push Gateway (HTTP, таймаут на запрос)
           |
           v
Push Service: REQUEST_POSITION
```

Один сканер по тикеру выбирает **активные** поездки, для которых
`COALESCE(last_position_at, started_at)` старше порога `POSITION_STALE_AFTER`.
Фильтрация по времени и сортировка самых старых поездок выполняются в SQL.
Под выборку создан частичный индекс `trips_active_stale_idx`.
Дополнительная оптимизация: сканер читает записи батчами по
`POSITION_SCAN_BATCH_SIZE` (по умолчанию 100). SQL использует `LIMIT` и
keyset-пагинацию по `(COALESCE(last_position_at, started_at), id)`;
`OFFSET` не применяется, поэтому поездки с одинаковым временем не теряются.
При первом `dropped` сканер заканчивает текущий тик и не делает следующий
SQL-запрос. Следующий тик снова начинается с самых старых поездок.
Число прочитанных за тик строк измеряется гистограммой
`tripgo.stale_checks.rows_read`.

Задачи ставятся в ограниченную приоритетную очередь на базе
`container/heap`, без ожидания свободного воркера. Старейшая по времени
последней активности поездка извлекается первой; одинаковое время разрешается
по UUID. Если поездка уже в очереди или обрабатывается, получаем `duplicate`.
При заполнении очереди более старая поездка вытесняет самую свежую, а более
свежая отбрасывается сама. Оба случая учитываются как `dropped` и пишутся
в лог `Warn`. После первого `dropped` сканер прекращает текущий тик.
На следующем тике поездка снова попадёт в SQL-выборку, если её координаты
так и не обновились. Если устройство не отвечает, повторная
команда может уйти только на следующем тике; отдельное время последнего пуша
в БД в этой работе не сохраняется.

Когда приходит новая координата, INSERT точки и обновление `last_position_at`
выполняются **в одной транзакции** через `TxManager`. Используется сравнение
в SQL, поэтому запоздавшая координата не уменьшает `last_position_at`.
После успешного коммита `Cancel(tripID)` отменяет ожидающую или выполняющуюся
задачу. Ожидающая задача физически удаляется из heap через `heap.Remove`;
уже выполняющаяся отменяется через `context.CancelFunc`. Воркеры ожидают
задачи на `sync.Cond`, без активного ожидания и без `time.Sleep`.

### HTTP API координат

| Метод | Путь | Назначение |
|---|---|---|
| `POST` | `/api/v1/trips/{tripId}/positions` | Сохранить координату, ответ `201` |
| `GET` | `/api/v1/trips/{tripId}/positions` | Вернуть все координаты по `recorded_at`, затем `id` |

Ошибки POST: `400 invalid_request` для некорректных координат или времени,
`404 trip_not_found` для неизвестной поездки, `409 trip_completed` для
завершённой поездки.

### Конфигурация

| Переменная | Значение по умолчанию | Назначение |
|---|---|---|
| `POSITION_CHECK_INTERVAL` | `30s` | Интервал сканирования |
| `POSITION_STALE_AFTER` | `60s` | Порог устаревания координаты |
| `POSITION_WORKERS` | `4` | Число одновременно работающих воркеров |
| `POSITION_QUEUE_SIZE` | `100` | Максимальный буфер очереди |
| `POSITION_SCAN_BATCH_SIZE` | `100` | Размер SQL-порции при сканировании |
| `PUSH_HTTP_URL` | из `.env` от `tripgoctl` | Адрес Push Service |
| `PUSH_REQUEST_TIMEOUT` | `1s` | Таймаут одного HTTP-запроса |

Параметр `SHUTDOWN_TIMEOUT` задаёт общий лимит завершения сервиса.
При остановке сначала прекращается приём HTTP-запросов, затем останавливается
сканер, после чего воркеры обрабатывают оставшиеся задачи в пределах лимита.
В завершение закрываются HTTP-клиент Push Service и пул PostgreSQL.

### Телеметрия и проверка

OpenTelemetry экспортирует метрики `tripgo.positions.saved`,
`tripgo.stale_checks{result}`, `tripgo.position_requests.queue.size`,
`tripgo.position_requests.workers.active`, `tripgo.position_requests{result}`
и `tripgo.position_requests.duration`. Вызов Push Service имеет отдельный
спан; спан воркера связан с породившим его сканированием через span link.
Таймаут Push Service и паника при обработке задачи учитываются как `error`;
`cancelled` относится только к отмене после поступления координаты.
Переполнение очереди учитывается как `dropped` только в `tripgo.stale_checks`.
Паника отдельной задачи перехватывается через `recover`: логируется стек,
запись удаляется из `pending`, воркер продолжает обработку.

Для локальной проверки:

```bash
tripgoctl environment start
tripgoctl connect
make migrate
make run
# В отдельном терминале:
tripgoctl environment logs push-service --follow
```

```bash
make lint
make test
make test-integration
```

Тесты Worker Pool используют подменяемый тикер, проверяют переполнение,
дедупликацию, отмену и фиксированное число воркеров. Гонки проверяются через
`go test -race`, утечки горутин — через `goleak.VerifyTestMain`.

Оба дополнительных задания выполнены: выборка батчами через keyset
пагинацию и приоритетная очередь на `container/heap`. Сознательное упрощение:
время последнего пуша отдельно в БД не записывается (повтор на следующем тике).

---

## Лабораторная работа 4. gRPC и события

HTTP API сохраняется. К сервису добавлены gRPC, обмен JSON-сообщениями через
Kafka (Redpanda), идемпотентное создание поездок по командам и DLQ.

### gRPC API

Сервис `tripgo.trip.v1.TripService` описан в
`contracts/proto/trip/v1/trip_service.proto`. Временные метки представлены
`google.protobuf.Timestamp`, статус — enum, цена — `int64`.

| Метод | Назначение |
|---|---|
| `CreateTrip` | Создать поездку |
| `GetTrip` | Получить поездку по ID |
| `FinishTrip` | Завершить поездку |
| `AddPosition` | Сохранить координату |
| `ListPositions` | Получить координаты поездки |
| `WatchTripPositions` | Получать новые координаты через server-streaming (звёздочка) |

HTTP и gRPC используют общие usecase. Преобразование protobuf-типов выполняется
в `internal/grpc/trip/convert`, доменные ошибки преобразуются централизованно
в `internal/grpc/domainerror`.

| Доменная ошибка | gRPC | HTTP |
|---|---|---|
| Ошибка валидации | `INVALID_ARGUMENT` | 400 |
| `ErrTripNotFound` | `NOT_FOUND` | 404 |
| `ErrTripCompleted` | `FAILED_PRECONDITION` | 409 |
| `ErrDriverBusy` | `ALREADY_EXISTS` | 409 |
| Прочие ошибки | `INTERNAL` | 500 |

Для unary и streaming RPC подключены interceptor'ы восстановления после
паники, логирования, трассировки и метрик. Включены gRPC health check и
reflection. HTTP и gRPC запускаются параллельно; при общем shutdown
закрываются подписки, gRPC-сервер останавливается через `GracefulStop`,
при исчерпании общего таймаута применяется принудительный `Stop`.

### Push Service

По умолчанию используется `PUSH_TRANSPORT=grpc`. HTTP-реализация из ЛР3
сохранена и может быть выбрана через `PUSH_TRANSPORT=http`.
Гейтвей создаётся в `internal/container` один раз при запуске. gRPC-соединение
переиспользуется, таймаут `PUSH_REQUEST_TIMEOUT` применяется через
`context.WithTimeout` на каждый вызов. Коды `UNAVAILABLE`, `DEADLINE_EXCEEDED`
и `RESOURCE_EXHAUSTED` сохраняются в ошибке и различаются в метрике
`rpc.client.duration` по `rpc.grpc.status_code`.
Интерфейс гейтвея и логика worker pool при смене транспорта не меняются.
Изменения usecase в ЛР4 относятся к публикации событий, обработке команд,
общей валидации и подпискам, а не к смене транспорта Push Service.

### Kafka: топики и формат сообщений

Используется клиент `franz-go`. Рабочие топики создаёт окружение `tripgoctl`.

| Топик | Сообщение | Ключ |
|---|---|---|
| `trip.events.v1` | `TripCompletedEvent` | `trip_id` |
| `trip.commands.v1` | `CreateTripCommand` | `driver_id` |
| `trip.commands.v1.dlq` | Исходное необработанное сообщение | Исходный ключ |

Формат сообщений — JSON. Для `TripCompletedEvent` UUID `event_id` создаётся
один раз; заголовки `event_type=trip.completed`, `event_id` и
`content-type=application/json` передаются вместе с сообщением.
Ключ `trip_id` объединяет события одной поездки, а `driver_id` направляет
команды одного водителя в одну партицию для последовательной обработки.

#### Producer и возможная потеря события

После успешного коммита транзакции завершения поездки usecase вызывает
`PublishCompleted`. При ошибке отправки поездка остаётся завершённой,
HTTP-клиент получает успешный ответ, ошибка логируется на уровне `Error`
и учитывается в `tripgo.events.published{result="error"}`.

Событие может потеряться между коммитом PostgreSQL и отправкой в Kafka,
например, при падении процесса или недоступности брокера. Запись поездки
и публикация не атомарны, transactional outbox в ЛР4 не реализован.

#### Consumer, идемпотентность и DLQ

Consumer группы `trip-service` читает команды с отключённым автокоммитом.
Полученная порция сообщений группируется по партициям: разные партиции
обрабатываются параллельно, внутри каждой сохраняется порядок. Размер порции
ограничен `CONSUMER_BATCH_SIZE`.

```text
Получить сообщение -> декодировать и проверить команду
    | валидная
    v
TxManager: Claim(command_id) -> создание поездки -> история статуса -> COMMIT
    | успех или дубликат                         | ошибка обработки/валидации
    v                                            v
Ручной коммит offset                       Отправка исходного сообщения в DLQ
                                                 | успешно -> коммит offset
                                                 | ошибка -> offset не коммитится
```

Миграция `00005_add_processed_commands.sql` добавляет таблицу inbox
`processed_commands`. Вставка `command_id`, создание поездки и запись истории
выполняются в одной транзакции. При повторном `command_id` новая поездка не
создаётся, обработка считается успешной с результатом `duplicate`. Если ID
команды новый, но водитель занят, это конфликт, а не дубликат.

Гарантия доставки — at-least-once: сбой после коммита БД, но до коммита
оффсета может привести к повторной доставке. Коммит до обработки мог бы
привести к потере команды. Поэтому оффсет коммитится только после обработки
или успешной отправки в DLQ. При ошибке DLQ консьюмер не продвигает оффсет за
необработанное сообщение и возобновляет сессию. При shutdown прекращается
получение новых сообщений, текущая обработка и коммит завершаются в пределах
общего таймаута. После сбоя брокера consumer восстанавливает сессию.

При отправке в DLQ сохраняются исходные ключ, тело и заголовки, добавляются:

| Заголовок | Назначение |
|---|---|
| `dlq.reason` | Категория ошибки (`invalid_command`, `driver_busy`, `processing_error`) |
| `dlq.error` | Текст ошибки |
| `dlq.original_topic` | Исходный топик |
| `dlq.original_partition` | Исходная партиция |
| `dlq.original_offset` | Исходный оффсет |
| `dlq.occurred_at` | Время отправки в DLQ (UTC) |

Повторных попыток бизнес-обработки перед отправкой в DLQ нет. Даже временная
ошибка БД может привести к отправке валидной команды в DLQ. Такие сообщения
можно разобрать и при необходимости повторно отправить после устранения причины.

### Наблюдаемость

| Метрика | Назначение |
|---|---|
| `rpc.server.duration` | Длительность gRPC-вызовов по методу и коду ответа |
| `rpc.client.duration` | Длительность исходящих gRPC-вызовов Push Service |
| `messaging.publish.duration` | Длительность публикации в Kafka по топику |
| `tripgo.events.published` | События по `event_type` и результату `ok` / `error` |
| `tripgo.commands.consumed` | Команды по результату `ok` / `duplicate` / `dlq` |
| `tripgo.consumer.lag` | Суммарный лаг группы по партициям топика команд |

### Дополнительные задания

#### Сквозная трассировка

OpenTelemetry использует W3C TraceContext: входящий gRPC-контекст извлекается
из metadata, исходящий Push gRPC-клиент передаёт контекст через metadata.
При публикации события producer создаёт спан `publish` с атрибутом
`messaging.destination.name` и передаёт контекст в заголовках Kafka.
Consumer извлекает его и продолжает трейс в спане `trip.commands consume`.
SQL-операции становятся дочерними спанами.

`TestTraceContextPropagation` проверяет передачу контекста в gRPC.
Интеграционный `TestKafkaCommandIntegration` публикует команду с контекстом
трассировки в отдельный тестовый топик, запускает реальный consumer и проверяет
создание поездки в PostgreSQL. Тест использует отдельную группу и очищает
созданные тестовые ресурсы. Он выводит `JAEGER_TRACE_ID` для просмотра цепочки
`trip.commands publish -> trip.commands consume -> BEGIN/INSERT/COMMIT`.

#### Server-streaming WatchTripPositions

`internal/usecase/trip/positions/watch` содержит hub подписок по `trip_id`.
У каждой подписки свой буфер на 32 координаты. После успешного коммита новой
координаты usecase передаёт её всем подписчикам поездки без блокирующей записи
в их буферы. При переполнении медленная подписка отменяется с
`RESOURCE_EXHAUSTED`, остальные продолжают получать координаты.

При завершении поездки поток закрывается успешно, при отмене запроса клиентом
подписка удаляется, при shutdown поток завершается с `UNAVAILABLE`.
Подписка на уже завершённую поездку возвращает `FAILED_PRECONDITION`.
История координат доступна через `ListPositions`; поток передаёт новые точки,
не заменяя запрос истории и не гарантируя доставку после отключения клиента.
Тесты проверяют нескольких подписчиков, завершение поездки, отмену, shutdown,
медленного клиента и отсутствие утечек горутин (`goleak`).

### Конфигурация ЛР4

| Переменная | Значение по умолчанию / источник |
|---|---|
| `GRPC_ADDR` | `:9091` |
| `PUSH_TRANSPORT` | `grpc` |
| `PUSH_GRPC_ADDR` | из `.env` от `tripgoctl` |
| `PUSH_REQUEST_TIMEOUT` | `1s` |
| `BROKER_BROKERS` | из `.env` от `tripgoctl` |
| `BROKER_REQUEST_TIMEOUT` | `3s` |
| `TRIP_EVENTS_TOPIC` | `trip.events.v1` |
| `TRIP_COMMANDS_TOPIC` | `trip.commands.v1` |
| `TRIP_COMMANDS_DLQ_TOPIC` | `trip.commands.v1.dlq` |
| `CONSUMER_GROUP` | `trip-service` |
| `CONSUMER_BATCH_SIZE` | `3` (максимум 32) |
| `CONSUMER_LAG_INTERVAL` | `5s` |

### Запуск и проверка ЛР4

Для генерации protobuf требуется установленный `protoc`. Плагины
`protoc-gen-go` и `protoc-gen-go-grpc` зафиксированы в Go-модуле; Makefile
собирает их во временную директорию. `make generate` обновляет protobuf,
OpenAPI и моки. Сгенерированный код входит в репозиторий.

```bash
tripgoctl environment start
tripgoctl connect
make migrate
make generate
make lint
make test
make test-integration
go build ./...
make run
```

В другом терминале можно проверить reflection и health check:

```bash
grpcurl -plaintext localhost:9091 list
grpcurl -plaintext -d '{"service":"tripgo.trip.v1.TripService"}' \
  localhost:9091 grpc.health.v1.Health/Check
```

Для ручной проверки в Redpanda Console отправляется валидная команда в
`trip.commands.v1`, затем её повтор с тем же `command_id` и битое JSON-сообщение.
Первая команда создаёт поездку, повтор не создаёт вторую, битая команда
попадает в DLQ. Лаг проверяется командой:

```bash
set -a
source .env
set +a
rpk group describe trip-service --brokers "$BROKER_BROKERS"
```

Проверка дополнительных заданий (с поднятым окружением и миграциями):

```bash
set -a
source .env
set +a
go test -tags=integration -race -count=1 -v \
  ./internal/infra/kafka/ -run '^TestKafkaCommandIntegration$'
go test -race -count=1 -v \
  ./internal/grpc/trip/watchpositions/ \
  ./internal/usecase/trip/positions/watch/
```

Скриншоты DLQ из Redpanda Console, сквозной трассировки из Jaeger и тестов
WatchTripPositions прикладываются в описание PR `homework/04` -> `main`.
