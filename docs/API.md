# REST API

Все `/api/v1/*` требуют `Authorization: Bearer <APP_BEARER_TOKEN>` и возвращают JSON, кроме успешного DELETE. `GET /health` публичный. Ошибки имеют вид `{"error":"..."}`. Все времена — UTC RFC3339. Тела ответов запрещены для кэширования.

## POST /api/v1/tasks

Тело: `{"mode":"fast|deep","question":"...","conversation_id":"необязательно"}`. Вопрос до 4000 символов. Ответ `202 Accepted`: объект задачи со статусом `pending`, `Location: /api/v1/tasks/{id}`. Новый `conversation_id` создаётся автоматически, если отсутствует.

## GET /api/v1/tasks/{id}

Ответ `200`: объект задачи. `404`, если ID неизвестен. Поля: `id`, `conversation_id`, `mode`, `model`, `question`, `answer` (после готовности), `status` (`pending`, `processing`, `completed`, `failed`), `error` (при сбое), `attempts`, `input_tokens`, `output_tokens`, `cost_usd`, `created_at`, `updated_at`.

## GET /api/v1/tasks/latest

Последняя задача, `200`; если задач нет, `404`. Не фильтруется по диалогу.

## GET /api/v1/history

Ответ `200`: `{"tasks":[...],"limit":50,"offset":0}`. Параметры `limit` 1–100 и `offset` ≥0, по умолчанию 50 и 0. От новых к старым.

## DELETE /api/v1/history

Удаляет все задачи и ответы, возвращает `204 No Content`. Удаление необратимо без резервной копии SQLite.

## GET /health

Ответ `200 {"status":"ok"}` при доступной БД, иначе `503`.

Статусы HTTP: `400` некорректный ввод, `401` неверный токен, `404` не найдено, `429` превышен лимит, `500` внутренняя ошибка. Лимит задаётся `RATE_PER_MINUTE` для IP, обнаруженного сервером. За reverse proxy все запросы могут иметь один IP, поэтому подбирайте лимит с учётом этого.
