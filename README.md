# Smart Campaign Composer

A marketer writes a campaign brief in natural language, reviews the audience segment and SMS/email content that Claude produces from it, and approves the campaign. The system then sends it through a mock provider and shows the delivery status live.

## Status

The campaign flow described above is not implemented yet. What exists:

- the service skeletons, health endpoints and Docker infrastructure
- a database schema for each service, applied by one-shot migrations
- 3,000 made-up users with cart and purchase history and SMS/email consents
- consent changes that reach `delivery` through an outbox and a dedicated queue
- sending approved messages from `delivery` to the mock provider, with a shared rate limit, retries and consent checks
- results that reach `tracking` through an outbox in `delivery`, counted per campaign and streamed live to the browser
- metrics in the Prometheus text format
- the web interface, which so far shows campaigns only in its [demo mode](#interface)

Sending works, but it cannot be started from the app yet: `composer` has no campaign API, so nothing publishes approved messages. The design decisions are in [`DECISIONS.md`](DECISIONS.md).

## Prerequisites

- Docker with Compose
- `make`, to run the tests
- Internet access for the first image build, and on every test run to download the Go modules

## Setup

Start everything. No `.env` file is needed:

```sh
docker compose up
```

Add `-d` to run in the background, and `--build` to rebuild the images after a code change.

Migrations and the seed run first, in the `composer-migrate`, `composer-seed`, `delivery-migrate` and `tracking-migrate` containers. `docker compose ps -a` shows them as `Exited (0)`, which is normal. The seed adds only missing users and never changes existing ones.

| Service | URL | Endpoints for operations |
| --- | --- | --- |
| frontend | http://127.0.0.1:8080 | |
| composer | http://127.0.0.1:8081 | `/health/live`, `/health/ready`, `/metrics` |
| tracking | http://127.0.0.1:8082 | `/health/live`, `/health/ready`, `/metrics` |

`/health/live` answers 200 while the process runs. `/health/ready` answers 200 only when the service can reach PostgreSQL and RabbitMQ, and 503 otherwise. `delivery` and the mock provider publish no host port; `docker compose ps` shows their health.

`delivery` runs 2 replicas by default. To run a different number, for example 4:

```sh
docker compose up -d --scale delivery=4
```

A later `docker compose up` without `--scale` goes back to 2.

The RabbitMQ management UI is at http://127.0.0.1:15672 (port: `RABBITMQ_UI_PORT`). The default user and password are both `campaign`.

### Interface

Open http://127.0.0.1:8080 (port: `FRONTEND_PORT`). The page loads, but it shows a connection error and cannot create a campaign, because the campaign API of `composer` is not built yet.

The demo mode shows every screen without a backend. Its data is made up and kept in memory, so a reload starts over. Simple text matching writes the drafts, not Claude. With Docker:

```sh
docker build --build-arg VITE_MOCK_API=true -t campaign-demo frontend
docker run --rm -p 127.0.0.1:8090:8080 campaign-demo
```

Then open http://127.0.0.1:8090. Or with Node.js 24, which opens the browser by itself:

```sh
cd frontend
npm ci
npm run demo
```

The buttons under the input fill in briefs for different cases, such as a missing period or an answer that needs retries. "Demo data" at the top right can simulate a lost connection.

For work on the frontend, `npm run dev` serves the page and passes `/api` to `composer` and `tracking` on their default ports.

### Changing a consent

`PUT /api/users/{id}/consents/{channel}` on `composer`, where the channel is `sms` or `email`. For example, withdraw the SMS consent of user 1:

```sh
curl -i -X PUT http://127.0.0.1:8081/api/users/1/consents/sms -d '{"granted": false}'
```

| Status | When | Body |
| --- | --- | --- |
| 200 | The consent now has the requested value | `{"user_id":1,"channel":"sms","granted":false,"version":2}` |
| 400 | Invalid user ID, channel or body | `{"error":"..."}` |
| 404 | No such user | `{"error":"user not found"}` |
| 500 | Internal error | `{"error":"internal error"}` |

`version` grows by 1 with every change. Sending the value the consent already has changes nothing and returns the current version.

Stop and remove the containers, keeping the data:

```sh
docker compose down
```

Reset, which also deletes all PostgreSQL and RabbitMQ data and the keys the mock provider has accepted:

```sh
docker compose down -v
```

## Tests

```sh
make test
```

It first runs the linter, the type check and the unit tests of the frontend, then `go vet` and `go test -race` on the backend. Everything runs in containers, so neither Node.js nor Go has to be installed. The backend tests use their own PostgreSQL and RabbitMQ in Docker (`docker-compose.test.yml`), not the ones of a running app. Do not run two test runs at once on one machine: they share a Compose project, which each run removes when it ends.

## Configuration

`.env` is optional. To override a default, copy `.env.example` to `.env` and edit it: host ports, the development credentials and the settings below.

| Variable | Default | Meaning |
| --- | --- | --- |
| `RETRY_DELAYS` | `1s,10s,1m,5m,10m` | Waits before the retries of a message, one retry per value, each plus up to 10% at random |
| `MOCK_TEMPORARY_ERROR_PERCENT` | `5` | Requests the mock provider fails |
| `MOCK_RATE_LIMIT_PERCENT` | `2` | Requests it answers with 429 |
| `MOCK_DELAY_PERCENT` | `5` | Requests it accepts and answers late |
| `MOCK_DROP_PERCENT` | `1` | Requests it accepts and then drops the connection |
| `MOCK_MAX_DELAY` | `7s` | Longest delay; above 5 s, `delivery` runs into its timeout |

The four percentages may add up to at most 100. `docker-compose.yml` sets `PROVIDER_URL`, the address `delivery` sends to.

- Credentials are stored in the data volumes on the first start. Changing a password later has no effect on an existing volume; it needs `docker compose down -v`, which deletes all data.
- Passwords go into connection URLs, so use only characters that need no URL escaping.

## Architecture

```
composer -> delivery -> tracking        (events over RabbitMQ)
               |
               +-> mock provider        (HTTP, treated as an external system)
```

- Three Go services form a one-way event chain and never call each other directly. A service saves each event in an outbox table, in the same transaction as the change it describes, and publishes it from there. `composer` publishes only consent changes so far. `delivery` consumes them from its own queue, `delivery.consents`, and keeps a local copy, replacing it only with a greater version. It also consumes approved messages (see [Sending](#sending)). `tracking` consumes the results of `delivery` (see [Live statistics](#live-statistics)). **Not built yet:** publishing approved messages from `composer`.
- The frontend is a Vue app. nginx serves it and passes `/api/tracking/` to `tracking` and the rest of `/api/` to `composer`, so the browser has a single origin. The page still loads while a service is down.
- One PostgreSQL container holds three databases, one per service, each with its own user. A service cannot connect to another service's database.
- The mock provider serves `POST /messages` (with an `Idempotency-Key` header), `GET /accepted` and `GET /health/live`. It publishes no host port. It saves accepted keys in `/data/accepted-keys` on the volume `mock-provider-data`; keys that arrive together share one disk sync, and it reports success only after the sync.

## Sending

`delivery` takes approved messages from the queue `delivery.messages` (exchange `composer.events`, routing key `message.approved`). Nothing in `composer` publishes this event yet, so sending cannot be started from the app.

- The `messages` table holds one row per campaign, channel and user, so a repeated event adds nothing. Every attempt for a row uses the same idempotency key.
- The `channels` table is the rate limiter that all replicas share. Each channel stays under 100 messages per second, with evenly spaced send slots.
- A message gets a first attempt and up to 5 retries, within 30 minutes of the first attempt. A request times out after 5 s. Retries go before new messages.
- A 429 pauses the channel for all replicas and does not use up a retry. The pause follows `Retry-After`: 5 s if it is missing or invalid, at most 24 h.
- Consent is checked before every attempt, just before the send slot: normally 10 to 20 ms before the request, at most about 2 s when the database is slow.

| Status | Reason |
| --- | --- |
| `pending` | not finished yet |
| `sent` | the provider accepted it |
| `failed` | `retries_exhausted`: all attempts failed |
| | `permanent_error`: rejected by the provider; the log of `delivery` has the HTTP status |
| | `outcome_unknown`: attempts or time ran out, and the provider may have accepted one |
| | `time_limit_reached`: 30 minutes passed |
| | `invalid_message`: no request could be built |
| `skipped` | `consent_withdrawn`: no consent |
| | `consent_withdrawn_outcome_unknown`: the same, but the provider may have accepted an earlier attempt |
| | `no_consent_record`: none found in 3 checks 5 s apart |

## Live statistics

When a message reaches a final status, `delivery` saves the status and an event in one SQL statement. The event has no recipient, text or user ID. Any replica publishes it to the exchange `delivery.events` (routing key `message.status`), and `tracking` reads it from the queue `tracking.statuses`.

- Each status has a version number, and `tracking` accepts only a greater one than it has, so repeated and late events change nothing.
- `tracking` keeps the count of each status and reason per campaign and channel. Reading them does not depend on the number of messages.
- If RabbitMQ or `tracking` is down, sending continues and the statistics catch up afterwards.

`GET /api/tracking/events` on `tracking` is a stream of server-sent events. To watch it:

```sh
curl -N http://127.0.0.1:8082/api/tracking/events
```

An event is named `stats`, and its data is:

```json
{"campaigns":[{"campaign_id":1,"channels":{
  "sms":{"sent":5,"failed":1,"skipped":0,"failed_reasons":[{"reason":"permanent_error","count":1}],"skipped_reasons":[]},
  "email":{"sent":6,"failed":0,"skipped":0,"failed_reasons":[],"skipped_reasons":[]}}}]}
```

The first event has every campaign with at least one result, or an empty list. After that, at most one event per second has the campaigns that changed, with their full numbers. A quiet stream gets a comment every 15 s. When the database cannot be read, the stream ends, and a new connection gets a 503 until it can.

An approved campaign without a result is not in the list, because `tracking` learns about a campaign from its first result. The number of targeted messages comes from `composer`.

## Metrics

`GET /metrics` on `composer`, `delivery` and `tracking` returns the Prometheus text format. `delivery` publishes no host port, so ask one of its replicas:

```sh
docker compose exec --index 1 delivery /delivery healthcheck /metrics
```

| Service | Metric | Meaning |
| --- | --- | --- |
| tracking | `tracking_messages{channel,status,reason}` | sent, failed and skipped messages of all campaigns |
| delivery | `delivery_requests_total{channel,outcome}` | attempts of this replica: `accepted`, `rejected`, `rate_limited` (429), `temporary_error` or `unknown` |
| delivery | `delivery_retries_total{channel}` | attempts of this replica for messages that had failed attempts before; a 429 is not a failed attempt |
| delivery | `delivery_send_rate{channel}` | attempts of this replica per second, over the last 10 s |
| delivery | `delivery_backlog{channel}` | messages without a final status, in all replicas together |
| composer, delivery | `outbox_backlog` | events that are not published yet, in all replicas together |

The metrics "of this replica" start at 0 when it restarts. Add up the replicas for the total; do not add up the ones "in all replicas together". A metric whose query fails is left out.

## Known limitations

- The campaign flow is not implemented. Sending works, but cannot be started from the app yet.
- The interface shows a connection error, because `composer` has no campaign API yet. Only the demo mode shows campaigns. It knows only a few phrases and five cities, and can misread other briefs.
- `ANTHROPIC_API_KEY` is listed in `.env.example`, but nothing reads it yet.
- A consent withdrawal takes effect in `delivery` only when its event arrives. It comes too late if that is after the last check before a send, or while the send is in progress.
- A person who has consented is skipped if their consent record arrives after the last check.
- If the outcome of an attempt is unknown, the message may have arrived although it is shown as `failed` or `skipped`.
- After a network stall, requests can arrive together: the provider may briefly see slightly more than 100 messages of a channel in one second, although fewer were sent.
- A slow database lowers sending throughput.
- After the provider container stops and returns, sending may resume a few seconds late, because Docker name lookups started during the outage still hang. Messages due in that time use up attempts.
- Events that cannot be processed go to the `delivery.consents.dead`, `delivery.messages.dead` or `tracking.statuses.dead` queue and are not reprocessed.
- Statistics lag behind sending by up to about 2 s, and by more while RabbitMQ or `tracking` is down.
- The statistics do not list an approved campaign until its first message has a final status.
- Every open statistics stream reads all counts once per second. This depends on the number of campaigns and open streams, not on the number of messages.
- `tracking` can run several replicas, but `docker-compose.yml` gives it a fixed host port, so `--scale tracking=2` fails.
- Published outbox rows are not deleted, and neither are the rows of finished messages in `delivery` and `tracking`.
- The seeded history is dated relative to the first seed run and does not move. Conditions on "the last 30 days" of cart additions or purchases match fewer users after a few days and none after about 30. `docker compose down -v` resets this, but deletes all data.
- Amounts are in Turkish lira only.
- PostgreSQL is a single container. If it goes down, all three services are affected.
- The app has no login, so the published ports are bound to 127.0.0.1 only.
- `composer` and `tracking` do not check the `Host` header yet, and `composer` does not check the request origin, so a malicious website could change consents or read statistics and metrics through DNS rebinding.
