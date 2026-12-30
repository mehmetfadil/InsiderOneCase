# Smart Campaign Composer

A marketer writes a campaign brief in natural language, reviews the audience segment and SMS/email content that Claude produces from it, and approves the campaign. The system then sends it through a mock provider and shows the delivery status live.

## Status

The campaign flow described above is only partly implemented. What exists:

- the service skeletons, health endpoints and Docker infrastructure
- a database schema for each service, applied by one-shot migrations
- 3,000 made-up users with cart and purchase history and SMS/email consents
- consent changes that reach `delivery` through an outbox and a dedicated queue
- drafts in `composer`: a brief becomes an audience and SMS/email texts, with Claude or with a mock LLM, over an HTTP API with live updates
- sending approved messages from `delivery` to the mock provider, with a shared rate limit, retries and consent checks
- results that reach `tracking` through an outbox in `delivery`, counted per campaign and streamed live to the browser
- metrics in the Prometheus text format

Sending works, but it cannot be started from the app yet: approval is not built, so nothing publishes approved messages. The frontend is not built either. The design decisions are in [`DECISIONS.md`](DECISIONS.md).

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
| composer | http://127.0.0.1:8081 | `/health/live`, `/health/ready`, `/metrics` |
| tracking | http://127.0.0.1:8082 | `/health/live`, `/health/ready`, `/metrics` |

`/health/live` answers 200 while the process runs. `/health/ready` answers 200 only when the service can reach PostgreSQL and RabbitMQ, and 503 otherwise. `delivery` and the mock provider publish no host port; `docker compose ps` shows their health.

`delivery` runs 2 replicas by default. To run a different number, for example 4:

```sh
docker compose up -d --scale delivery=4
```

A later `docker compose up` without `--scale` goes back to 2.

The RabbitMQ management UI is at http://127.0.0.1:15672 (port: `RABBITMQ_UI_PORT`). The default user and password are both `campaign`.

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

### Creating a draft

There is no interface yet, but the API works without one. Start a draft and look at it a few seconds later:

```sh
curl -X POST http://127.0.0.1:8081/api/campaigns -d '{"brief": "Remind people in Ankara about 20% off."}'
curl http://127.0.0.1:8081/api/campaigns/1
```

Without `ANTHROPIC_API_KEY`, a mock LLM writes the drafts. It recognizes common briefs in Turkish and English by keywords and is not a language model. With a key, only Claude is used; the mock never replaces it when the API fails.

| Request | Body | Does |
| --- | --- | --- |
| `GET /api/campaigns/events?campaign_id=1` | | Streams the campaign list and, with the optional `campaign_id`, one campaign (server-sent events) |
| `POST /api/campaigns` | `brief` | Creates a campaign and starts its draft |
| `GET /api/campaigns/{id}` | | Returns a campaign |
| `POST /api/campaigns/{id}/messages` | `version`, `message` | Asks for a change of the texts. The audience cannot be changed this way |
| `POST /api/campaigns/{id}/regenerate` | `version`, `brief` | Starts again with a changed brief |
| `POST /api/campaigns/{id}/retry` | | Skips the wait before a retry, or tries again after an error |
| `POST /api/campaigns/{id}/cancel` | `version` | Cancels a requested change |
| `PUT /api/campaigns/{id}/content` | `version`, `sms`, `email_subject`, `email_body` | Saves the marketer's own texts |

Every action returns the campaign. `version` is the version the marketer saw. Errors have the form `{"error": "...", "code": "..."}`:

| Status | Code | When |
| --- | --- | --- |
| 400 | `invalid_request` | The body is not valid, a brief or message is empty or longer than 4,000 characters, or there is nothing to change or cancel |
| 404 | `not_found` | No such campaign |
| 409 | `stale_version` | The campaign changed in the meantime, or a draft is being written |
| 409 | `locked` | The campaign is approved |
| 500, 503 | `internal` | Internal error, or live updates are not available |

## Tests

```sh
make test
```

It runs `go vet` and `go test -race` on the backend inside a Go container, so Go does not have to be installed. The tests use their own PostgreSQL and RabbitMQ in Docker (`docker-compose.test.yml`), not the ones of a running app. Do not run two test runs at once on one machine: they share a Compose project, which each run removes when it ends.

### Eval set

`backend/services/composer/internal/eval/cases.go` holds sample briefs with the expected audience, values and outcome, including prompt injection, unsupported conditions and briefs without an audience. `make test` runs them against the mock LLM. That tests the masking, the checks and the mock, not the quality of Claude's answers.

To run them once against the real Claude API, set `ANTHROPIC_API_KEY` in `.env` or the environment. This costs money, and it does not need a running app:

```sh
docker compose run --rm --build --no-deps composer eval
```

It prints each case with its SMS and subject, and exits non-zero if a case fails. A single run says little about a rare mistake.

## Configuration

`.env` is optional. To override a default, copy `.env.example` to `.env` and edit it: host ports, the development credentials and the settings below.

| Variable | Default | Meaning |
| --- | --- | --- |
| `ANTHROPIC_API_KEY` | empty | Claude API key, passed only to `composer`. Empty means the mock LLM |
| `ANTHROPIC_MODEL` | `claude-sonnet-5-6` | Claude model |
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
- One PostgreSQL container holds three databases, one per service, each with its own user. A service cannot connect to another service's database.
- The mock provider serves `POST /messages` (with an `Idempotency-Key` header), `GET /accepted` and `GET /health/live`. It publishes no host port. It saves accepted keys in `/data/accepted-keys` on the volume `mock-provider-data`; keys that arrive together share one disk sync, and it reports success only after the sync.

## Drafts

- **Masking.** Discounts, prices, coupon codes, phone numbers, email addresses, links, national ID, card and bank account (IBAN) numbers are replaced by tokens such as `{{discount_1}}` before a call. Claude learns only their type and length. The values stay in `composer`'s database and are filled back in afterwards.
- **Two calls.** The first returns the audience as JSON, never SQL. The backend checks it and builds a parameterized query. The second writes the texts, which are streamed as a draft and checked again when they are complete. A follow-up message is one call that can change only the texts.
- **Checks.** An answer is rejected if, for example, it leaves out a discount, attaches a suffix to a value, invents a number or link, is too long, or does not say clearly who gets the campaign.
- **Problems.** Some briefs stop at once, without a retry: no audience, a cart or purchase condition without an exact period (the marketer is told to add one), a number of purchases or a total without "at least", "exactly" or another comparison, an audience amount without a currency, an unsupported condition, an amount in another currency (found before Claude is called; only Turkish lira is supported), an amount with another number directly next to it, such as "1234 500 TL", or one that can be read in two ways, such as "0,500 TL" (also found before the call), or no campaign at all.
- **Retries.** An invalid answer or an API that cannot be reached gets up to 5 retries, after 1 s, 10 s, 1 min, 5 min and 10 min, or later if the API asks for it. The audience and the texts each have their own 5 retries. A refusal or a rejected request, such as a wrong key, is shown at once.
- **Workers.** Every `composer` replica works on up to 4 drafts at a time. The state is in PostgreSQL. A lease of 30 s, renewed while the call runs, gives each draft to one worker, and an answer is saved only by the worker that holds the lease. If a worker crashes, another one starts again when the lease ends, and that counts as a failed attempt.
- **Live updates.** Changes reach the event streams of all replicas through PostgreSQL `LISTEN`/`NOTIFY`.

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

- Approval and the frontend are not implemented. Drafts, sending and statistics work, but nothing connects the drafts to the sending yet.
- The drafts have not been tried with the real Claude API yet, only with the mock LLM and a simulated API.
- The mock LLM knows only common phrases and 14 cities. It names another city as unsupported if it can recognize it as one: next to a known city, after "in" or "from", or with a suffix such as "'teki". It can misread other briefs.
- Values are found by rules. These can be missed; they then reach Claude and are not checked:
  - person names, postal addresses, coupon codes in lower case without quotes
  - amounts and percentages in words ("beş yüz TL", "yüzde otuz"), amounts in kuruş, and "500 (beş yüz) TL"
  - one end of a range such as "%20 - 30 kişiye", "₺500 - 1000 kişiye", "20 ile 30%" or "between 100 and 200 TL". A range before "arası", "indirim", "off", a punctuation mark or the end of the text is masked as a whole
  - phone numbers without an area code, card and ID numbers in an unusual grouping, foreign IBANs with a wrong check digit or directly before another number
  - email addresses such as "ali [at] example.com" or "ali @ example.com", links with an uncommon ending and without `https://` or `www.`
- Spaces can group thousands, so "ilk 100 500 TL" is read as 100,500 TL. The marketer sees the amount in the audience before approving.
- The checks cannot find two swapped values, a number from the brief used with another meaning, an offer or a number written in words, or an audience condition that Claude does not report. The marketer has to review the audience and the texts. In a follow-up, Claude itself decides which values stay; a lost value is shown as a warning.
- Some prompt injection may get into a draft. Claude has no access to the database or to sending.
- Briefs, messages and masked values are stored unencrypted.
- The backend checks that the period of a condition is quoted from the brief, but not that the number of days fits the quote. "Last month" and similar periods without a number stop the brief. "Last one month" counts as 30 days and "last one year" as 365. "Never bought" and "bought before" mean no purchase and at least one purchase, ever. "Never", "hiç", "hiçbir şey almayan" and "nothing at all" mean this also next to a period for another action; with a period of their own ("son 30 günde hiç alışveriş yapmayanlar") they mean that period.
- A number of purchases or a total within a period is not supported.
- An audience is counted when the draft is written, and its length checks are done when the draft is written or edited. Both can be out of date later.
- If a worker loses its lease because the database was unreachable, the same call can be made twice. Only one answer is saved.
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
- Amounts are in Turkish lira only. The common names and symbols of other currencies are recognized before Claude is called; others, such as "50 CAD", depend on Claude reporting them. An amount in an audience condition without a currency stops the brief. An amount in the offer without one ("900 off") is not masked, not required in the messages and not checked when it is missing.
- PostgreSQL is a single container. If it goes down, all three services are affected.
- The app has no login, so the published ports are bound to 127.0.0.1 only.
- `composer` and `tracking` do not check the `Host` header yet, and `composer` does not check the request origin, so a malicious website could change consents and campaigns, or read campaigns, statistics and metrics through DNS rebinding.
