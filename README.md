# Smart Campaign Composer

A marketer writes a campaign brief in natural language, reviews the audience segment and SMS/email content that Claude produces from it, and approves the campaign. The system then sends it through a mock provider and shows the delivery status live.

## Status

The campaign flow described above is only partly implemented. What exists:

- the service skeletons, health endpoints and Docker infrastructure
- database schemas for `composer` and `delivery`, applied by one-shot migrations
- 3,000 made-up users with cart and purchase history and SMS/email consents
- consent changes that reach `delivery` through an outbox and a dedicated queue
- drafts in `composer`: a brief becomes an audience and SMS/email texts, with Claude or with a mock LLM, over an HTTP API with live updates
- sending approved messages from `delivery` to the mock provider, with a shared rate limit, retries and consent checks

Sending works, but it cannot be started from the app yet: approval is not built, so nothing publishes approved messages. Tracking data, metrics and the frontend are not built either. The design decisions are in [`DECISIONS.md`](DECISIONS.md).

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

Migrations and the seed run first, in the `composer-migrate`, `composer-seed` and `delivery-migrate` containers. `docker compose ps -a` shows them as `Exited (0)`, which is normal. The seed adds only missing users and never changes existing ones.

| Service | URL | Health endpoints |
| --- | --- | --- |
| composer | http://127.0.0.1:8081 | `/health/live`, `/health/ready` |
| tracking | http://127.0.0.1:8082 | `/health/live`, `/health/ready` |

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

- Three Go services form a one-way event chain and never call each other directly. The only events published so far are consent changes: `composer` saves each one in an outbox table, in the same transaction as the change, and publishes it from there. `delivery` consumes them from its own queue, `delivery.consents`, and keeps a local copy, replacing it only with a greater version. It also consumes approved messages (see [Sending](#sending)). **Not built yet:** publishing those messages from `composer`, and the events from `delivery` to `tracking`. `tracking` only connects to RabbitMQ and its database and serves its health endpoints.
- One PostgreSQL container holds three databases, one per service, each with its own user. A service cannot connect to another service's database.
- The mock provider serves `POST /messages` (with an `Idempotency-Key` header), `GET /accepted` and `GET /health/live`. It publishes no host port. It saves accepted keys in `/data/accepted-keys` on the volume `mock-provider-data`; keys that arrive together share one disk sync, and it reports success only after the sync.

## Drafts

- **Masking.** Discounts, prices, coupon codes, phone numbers, email addresses, links, national ID and card numbers are replaced by tokens such as `{{discount_1}}` before a call. Claude learns only their type and length. The values stay in `composer`'s database and are filled back in afterwards.
- **Two calls.** The first returns the audience as JSON, never SQL. The backend checks it and builds a parameterized query. The second writes the texts, which are streamed as a draft and checked again when they are complete. A follow-up message is one call that can change only the texts.
- **Checks.** An answer is rejected if, for example, it leaves out a discount, attaches a suffix to a value, invents a number or link, is too long, or does not say clearly who gets the campaign.
- **Problems.** Some briefs stop at once, without a retry: no audience, an unsupported condition, an amount in another currency (found before Claude is called), or no campaign at all.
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
| `failed` | `all attempts failed`, `outcome unknown`, `time limit reached`, `rejected by the provider with HTTP <code>` or `invalid message` |
| `skipped` | `no consent`; `no consent, earlier attempt outcome unknown`; or `no consent record`, after 3 checks 5 s apart |

## Known limitations

- Approval, tracking data, metrics and the frontend are not implemented. Drafts and sending work, but nothing connects them yet.
- The drafts have not been tried with the real Claude API yet, only with the mock LLM and a simulated API.
- The mock LLM knows only common phrases and 14 cities. It can misread other briefs.
- Values are found by rules. Person names, unusual coupon codes and amounts written in words can be missed; they then reach Claude and are not checked.
- The checks cannot find two swapped values, a number from the brief used with another meaning, an offer or a number written in words, or an audience condition that Claude does not report. The marketer has to review the audience and the texts. In a follow-up, Claude itself decides which values stay; a lost value is shown as a warning.
- Some prompt injection may get into a draft. Claude has no access to the database or to sending.
- Briefs, messages and masked values are stored unencrypted.
- "Over 500 TL" includes exactly 500 TL. A cart or purchase condition without a period is reported as unsupported, and so is a number of purchases or a total within a period.
- An audience is counted when the draft is written, and its length checks are done when the draft is written or edited. Both can be out of date later.
- If a worker loses its lease because the database was unreachable, the same call can be made twice. Only one answer is saved.
- A consent withdrawal takes effect in `delivery` only when its event arrives. It comes too late if that is after the last check before a send, or while the send is in progress.
- A person who has consented is skipped if their consent record arrives after the last check.
- If the outcome of an attempt is unknown, the message may have arrived although it is shown as `failed` or `skipped`.
- After a network stall, requests can arrive together: the provider may briefly see slightly more than 100 messages of a channel in one second, although fewer were sent.
- A slow database lowers sending throughput.
- After the provider container stops and returns, sending may resume a few seconds late, because Docker name lookups started during the outage still hang. Messages due in that time use up attempts.
- Events that `delivery` cannot process go to the `delivery.consents.dead` or `delivery.messages.dead` queue and are not reprocessed.
- Published outbox rows are not deleted.
- The seeded history is dated relative to the first seed run and does not move. Conditions on "the last 30 days" of cart additions or purchases match fewer users after a few days and none after about 30. `docker compose down -v` resets this, but deletes all data.
- Amounts are in Turkish lira only.
- PostgreSQL is a single container. If it goes down, all three services are affected.
- The app has no login, so the published ports are bound to 127.0.0.1 only.
- `composer` does not check the `Host` header or the request origin yet, so a malicious website could change consents and campaigns, and read campaigns through DNS rebinding.
