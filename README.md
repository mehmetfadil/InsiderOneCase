# Smart Campaign Composer

A marketer writes a campaign brief in natural language, reviews the audience segment and SMS/email content that Claude produces from it, and approves the campaign. The system then sends it through a mock provider and shows the delivery status live.

## Status

The whole campaign flow works end to end, from the brief to the live results, in the web interface and over the HTTP API:

- a brief becomes an audience and SMS/email texts, written by Claude or, without an API key, by a mock LLM
- the marketer edits the texts or asks for changes in the chat, and approves the campaign
- `delivery` sends the messages to the mock provider, with a shared rate limit, retries and consent checks
- `tracking` counts the results, and the page shows them live

The app has not been tried with the real Claude API yet. The eval set was run with DeepSeek, see [Eval set](#eval-set) and the [known limitations](#known-limitations). The design decisions are in [`DECISIONS.md`](DECISIONS.md), and the raw logs of the AI sessions in [`ai-sessions/`](ai-sessions/README.md).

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

Then open http://127.0.0.1:8080 and [try the whole flow](#trying-the-whole-flow).

Migrations and the seed run first, in the `composer-migrate`, `composer-seed`, `delivery-migrate` and `tracking-migrate` containers. `docker compose ps -a` shows them as `Exited (0)`, which is normal. The seed creates 3,000 made-up users with cart and purchase history and SMS/email consents. It adds only missing users and never changes existing ones.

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

### Set up with an AI agent

To have an AI coding agent do the setup, paste this prompt into it:

```text
Set up the Smart Campaign Composer on this machine, test it, start it and present it to me.

Rules: do not install anything, do not change the code, do not commit or push, do not
create a .env file, do not ask for or print API keys, and never stop programs or
containers that are not part of this project.

1. Check that Git, Docker and Docker Compose are installed and that Docker is running.
   If something is missing, stop and tell me what.
2. If the current folder is not already this repository, clone
   https://github.com/mehmetfadil/InsiderOneCase.git and go into it. Read README.md and
   CLAUDE.md.
3. Run the tests with "make test". They can take several minutes. Without make, run these
   one after the other, and the last one also if a test fails:
     docker compose -f docker-compose.test.yml run --build --rm frontend-tests
     docker compose -f docker-compose.test.yml run --rm tests
     docker compose -f docker-compose.test.yml down -v
   Report failures as they are. Do not change anything to make a test pass.
4. Start the app with "docker compose up --build -d". If a host port is taken, choose a
   free one with FRONTEND_PORT, COMPOSER_PORT, TRACKING_PORT or RABBITMQ_UI_PORT (see
   .env.example), set as environment variables of that command, and run it again.
   Wait until "docker compose ps -a" shows every service as healthy. The "-migrate" and
   "-seed" containers end with "Exited (0)", which is normal. Then check that the page
   answers on http://127.0.0.1:8080, or on the port you chose.
5. Tell me:
   - the result of the tests
   - the address of the page
   - that without an API key a mock LLM writes the drafts, not Claude
   - this brief to try: "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan
     İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."
     On a new installation it finds 308 people and writes an SMS and an email with the 30%
     discount. Nothing is sent before I approve, and then only to the mock provider.
   - how to stop it: "docker compose down". Adding "-v" also deletes all data; do that
     only if I ask for it.
```

### Trying the whole flow

1. Open http://127.0.0.1:8080 (port: `FRONTEND_PORT`).
2. Type a brief and press Enter, for example:

   > Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.

3. The answer shows the audience, the number of people who agreed to each channel, and the texts. Edit a text directly, or ask for a change in the chat, such as "SMS'i kısalt". A change in the chat never changes the audience; for another one, edit the brief.
4. Press "Approve and send" and confirm. **This starts the sending and cannot be undone.** If the audience has grown since the numbers on the page, nothing is sent: the page shows the old and the new numbers, and you approve again.
5. The page shows live how many messages were sent, failed or were skipped, and why. The sidebar shows these numbers for every campaign.

Without `ANTHROPIC_API_KEY`, a mock LLM writes the drafts, and the page says so. It recognizes common briefs in Turkish and English by keywords and is not a language model. If it does not understand a word about the audience, it stops, names the word and asks for another wording. It also stops at a wish for only one channel, a sending time or a number of people, which the app does not support. With a key, only Claude is used; the mock never replaces it when the API fails.

### Demo mode of the interface

The demo mode shows every screen without a backend, including those that are hard to reach otherwise, such as a retry or an audience that grows. Its data is made up and kept in memory, so a reload starts over. Simple text matching writes the drafts, neither Claude nor the mock LLM of `composer`. With Docker:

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

The buttons under the input fill in briefs for the different cases. "Demo data" at the top right can simulate a lost connection.

For work on the frontend, `npm run dev` serves the page and passes `/api` to `composer` and `tracking` on their default ports.

### Stopping and resetting

Stop and remove the containers, keeping the data:

```sh
docker compose down
```

Reset, which also deletes all PostgreSQL and RabbitMQ data and the keys the mock provider has accepted:

```sh
docker compose down -v
```

### Changing a consent

`PUT /api/users/{id}/consents/{channel}` on `composer`, where the channel is `sms` or `email`. For example, withdraw the SMS consent of user 1:

```sh
curl -i -X PUT http://127.0.0.1:8081/api/users/1/consents/sms -d '{"granted": false}'
```

| Status | When | Body |
| --- | --- | --- |
| 200 | The consent now has the requested value | `{"user_id":1,"channel":"sms","granted":false,"version":2}` |
| 400 | Invalid user ID, channel or body | `{"error":"..."}` |
| 403 | Refused by the [host and origin check](#host-and-origin-check) | `{"error":"...","code":"invalid_request"}` |
| 404 | No such user | `{"error":"user not found"}` |
| 500 | Internal error | `{"error":"internal error"}` |

`version` grows by 1 with every change. Sending the value the consent already has changes nothing and returns the current version.

### Using the API

Everything the page does also works with `curl`. Start a draft and look at it a few seconds later:

```sh
curl -X POST http://127.0.0.1:8081/api/campaigns -d '{"brief": "Remind people in Ankara about 20% off."}'
curl http://127.0.0.1:8081/api/campaigns/1
```

When `status` is `draft`, approve it with the `version` from that answer. **This starts the sending.** For example, with version 3:

```sh
curl -X POST http://127.0.0.1:8081/api/campaigns/1/approve -d '{"version": 3}'
curl -N http://127.0.0.1:8082/api/tracking/events
```

The second command shows the results live. They add up to `recipients` of the approved campaign, which counts the people per channel.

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
| `POST /api/campaigns/{id}/approve` | `version` | Locks the campaign and sends it. Approving again returns the approved campaign and sends nothing twice |

Every action returns the campaign. `version` is the version the marketer saw. Errors have the form `{"error": "...", "code": "..."}`:

| Status | Code | When |
| --- | --- | --- |
| 400 | `invalid_request` | The body is not valid, a brief or message is empty or longer than 4,000 characters, the email subject has a line break, or there is nothing to change or cancel |
| 403 | `invalid_request` | Refused by the [host and origin check](#host-and-origin-check) |
| 404 | `not_found` | No such campaign |
| 409 | `stale_version` | The campaign changed in the meantime, or a draft is being written |
| 409 | `locked` | The campaign is approved and cannot be changed |
| 409 | `approval_blocked` | The draft cannot be approved, see [Approval](#approval) |
| 409 | `audience_grew` | The approval would send more messages on a channel than the campaign showed. The new numbers are saved; approve again with the new `version` |
| 500, 503 | `internal` | Internal error, or live updates are not available |

## Tests

```sh
make test
```

It first runs the linter, the type check and the unit tests of the frontend, then `go vet` and `go test -race` on the backend. Everything runs in containers, so neither Node.js nor Go has to be installed. The backend tests use their own PostgreSQL and RabbitMQ in Docker (`docker-compose.test.yml`), not the ones of a running app. Do not run two test runs at once on one machine: they share a Compose project, which each run removes when it ends.

### Eval set

`backend/services/composer/internal/eval/cases.go` holds sample briefs with the expected audience, values and outcome, including prompt injection, unsupported conditions and briefs without an audience. `make test` runs them against the mock LLM. That tests the masking, the checks and the mock, not the quality of Claude's answers.

To run them once against the real Claude API, set `ANTHROPIC_API_KEY` in `.env` or the environment. This costs money, and it does not need a running app:

```sh
docker compose run --rm --build --no-deps composer eval
```

It prints each case with its SMS and subject, and exits non-zero if a case fails. A single run says little about a rare mistake.

The set was run once with a real model, but **not with Claude**: `deepseek-v4.1-flash`, through an Anthropic-compatible endpoint and the same Claude client code. 102 of 103 cases passed, and so did the 9 cases added later; the last two cases in the file, added after that, were not tried with it. The raw output is in [`docs/deepseek-eval-output.txt`](docs/deepseek-eval-output.txt).

The failed case is "Send a 10% off coupon this weekend." It has no audience and asks for a sending time. The brief was stopped, but for the sending time instead of the missing audience. The expected answer was not changed.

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

- Three Go services form a one-way event chain and never call each other directly. A service saves each event in an outbox table, in the same transaction as the change it describes, publishes it from there, and deletes it once RabbitMQ has confirmed it. After a crash in between, the event is published again, and the consumers ignore the repetition. `composer` publishes consent changes and approved messages, each kind with its own publisher, so a big campaign does not hold up consent changes. `delivery` consumes the consent changes from their own queue, `delivery.consents`, and keeps a local copy, replacing it only with a greater version. It also consumes the approved messages (see [Sending](#sending)). `tracking` consumes the results of `delivery` (see [Live statistics](#live-statistics)).
- The frontend is a Vue app. nginx serves it and passes `/api/tracking/` to `tracking` and the rest of `/api/` to `composer`, so the browser has a single origin. The page still loads while a service is down.
- One PostgreSQL container holds three databases, one per service, each with its own user. A service cannot connect to another service's database.
- The mock provider serves `POST /messages` (with an `Idempotency-Key` header), `GET /accepted` and `GET /health/live`. It publishes no host port. It saves accepted keys in `/data/accepted-keys` on the volume `mock-provider-data`; keys that arrive together share one disk sync, and it reports success only after the sync.

## Drafts

- **Masking.** Discounts, prices, coupon codes, phone numbers, email addresses, links, national ID, card and bank account (IBAN) numbers are replaced by tokens such as `{{discount_1}}` before a call. Claude learns only their type and length. The values stay in `composer`'s database and are filled back in afterwards.
- **Two calls.** The first returns the audience as JSON, never SQL. The backend checks it and builds a parameterized query. The second writes the texts, which are streamed as a draft and checked again when they are complete. A follow-up message is one call that can change only the texts. If it is not understood, or only a part of it is, nothing changes and the page asks for other words.
- **Checks.** An answer is rejected if, for example, it leaves out a discount, attaches a suffix to a value, invents a number or link, is too long, or does not say clearly who gets the campaign.
- **Problems.** Some briefs stop at once, without a retry: no audience, a cart or purchase condition without an exact period (the marketer is told to add one), a number of purchases or a total without "at least", "exactly" or another comparison, an audience amount without a currency, an unsupported condition, a part of the audience that was not understood (the words are named), a wish for only one channel, a sending time or a number of people, an amount in another currency (found before Claude is called; only Turkish lira is supported), an amount with another number directly next to it, such as "1234 500 TL", or one that can be read in two ways, such as "0,500 TL" (also found before the call), a percentage or an amount in words, such as "yüzde otuz" (also before the call), or no campaign at all.
- **Retries.** An invalid answer or an API that cannot be reached gets up to 5 retries, after 1 s, 10 s, 1 min, 5 min and 10 min, or later if the API asks for it. The audience and the texts each have their own 5 retries. A refusal or a rejected request, such as a wrong key, is shown at once.
- **Workers.** Every `composer` replica works on up to 4 drafts at a time. The state is in PostgreSQL. A lease of 30 s, renewed while the call runs, gives each draft to one worker, and an answer is saved only by the worker that holds the lease. If a worker crashes, another one starts again when the lease ends, and that counts as a failed attempt.
- **Live updates.** Changes reach the event streams of all replicas through PostgreSQL `LISTEN`/`NOTIFY`.

## Approval

An approval is one transaction in `composer`. It locks the campaign, reads the audience and the consents from one snapshot, checks the texts, and saves the approval, the number of targeted messages per channel and one outbox event per person and channel. The event has the personalized text. Only people who agreed to a channel are included.

The approval is refused with `approval_blocked` while:

- there is no complete draft for the current brief
- the SMS, email subject or email body is empty, or would be for someone after personalization
- the email subject has a line break
- a text contains a `{{...}}` other than `{{first_name}}`, `{{last_name}}` and `{{city}}`
- the SMS of anyone who gets it is over 160 characters, or the email subject over 80, after personalization
- nobody in the audience agreed to a channel

All of this is checked again with the current data, so an approval can be refused although the draft was fine when it was written. The people who are now over a limit are then saved in `checks` of the draft, and its `version` grows by 1.

The audience is counted again too: whoever matches at the moment of the approval gets the message. If that means more messages on any channel than the marketer was shown, the approval is refused with `audience_grew`. The error names the old and the new number, the new counts are saved and shown, and the marketer has to approve again. With the same number or fewer, the approval goes on.

Afterwards the texts and the audience cannot be changed. If two approvals, or an approval and an edit, arrive at the same time, also at different replicas, one of them wins and the other sees the result.

Measured on one development machine: approving the 3,882 messages of all 3,000 seeded users took less than 0.1 s. With 100,000 users and about 198,000 messages it took 2 to 3 s and at most 60 MiB of memory in `composer`; with an email body of about 2,000 characters it took 5.4 s. Publishing them took 28 s, and a consent change made meanwhile reached `delivery` in under 1 s. An approval that takes longer than 12 s is undone and answers with an error.

## Host and origin check

The app has no login. So that other websites cannot use it through the marketer's browser, `composer` and `tracking` check every request under `/api`:

- `Host` must be `localhost` or `127.0.0.1`, on any port. This stops DNS rebinding.
- A request that can change something and has an `Origin` header must come from the same origin, `http://` plus `Host`. Without the header, as with `curl`, it is accepted.

Everything else gets a 403. A proxy in front of the services must pass on the `Host` of the browser. `/health` and `/metrics` are not checked, because containers reach them by service name.

## Sending

`delivery` takes approved messages from the queue `delivery.messages` (exchange `composer.events`, routing key `message.approved`).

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

An approved campaign without a result is not in the list, because `tracking` learns about a campaign from its first result. The number of targeted messages comes from `composer` (`recipients` of the campaign).

## Metrics

`GET /metrics` on `composer`, `delivery` and `tracking` returns the Prometheus text format. `delivery` publishes no host port, so ask one of its replicas:

```sh
docker compose exec --index 1 delivery /delivery healthcheck /metrics
```

In Git Bash on Windows, put `MSYS_NO_PATHCONV=1` in front, because it rewrites arguments that start with `/`.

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

### What a campaign cannot do

- No choice of channels: every campaign uses both SMS and email, for the people who agreed to them. A brief or follow-up that asks for one channel or another one stops and says so.
- No scheduling: messages are sent when the campaign is approved. A sending time in a brief or follow-up stops it.
- No limit on the number of recipients: everyone who matches gets the campaign. A brief or follow-up that asks for a number of people ("en fazla 100 kişiye", "the first 100 people") stops.
- An approval cannot be undone, and there is no way to stop a campaign that is being sent.
- A number of purchases or a total within a period is not supported.
- Amounts are in Turkish lira only.

### Claude and the mock LLM

- The app has not been tried with the real Claude API yet, only with the mock LLM, a simulated API and, for the eval set, DeepSeek. Claude may answer differently.
- The mock LLM fills in simple fixed texts. It does not follow wishes about the tone, language or content of the messages, and does not say so.
- The mock LLM knows only common phrases and 14 cities. It names another city as unsupported if it can recognize it as one: next to a known city, after "in" or "from", or with a suffix such as "'teki". It accounts for every word of the audience and stops at those it does not know, so it also stops at some briefs that a person would understand: typing errors ("almyanlara"), products it does not know next to a condition, or a period that can belong to the audience or the offer ("almayanlara 30 gün %20 indirim"). In a part that is clearly about the offer or the style of the messages, unknown words are not reported.
- In a follow-up, the mock LLM understands only a shorter SMS, a new value, such as "make it 25%", and a wish for other people, which it refuses. If there is anything else in the message, it changes nothing and asks for other words. A new value replaces the old one in the SMS and the email.
- The checks for channels, sending times, a number of people, and percentages and amounts in words know common phrases only. An unusual one depends on Claude reporting it; the mock LLM can miss it. They also stop some briefs that a person would understand, such as "Cuma günü %20 indirim gönder", where the day may belong to the offer.
- The backend rejects an answer without a condition for a cart, a purchase or not buying that the brief mentions, but it knows only the common phrases for them. For other conditions it relies on the model.
- The checks cannot find two swapped values, a number from the brief used with another meaning, an offer without a number ("half price"), an invented offer or number in words, or an audience condition that Claude does not report. The marketer has to review the audience and the texts. In a follow-up, Claude itself decides which values stay; a lost value is shown as a warning.
- Some prompt injection may get into a draft. Claude has no access to the database or to sending.

### Periods and amounts in a brief

- The backend checks that the period of a condition is quoted from the brief, but not that the number of days fits the quote. "Last month" and similar periods without a number stop the brief. "Last one month" counts as 30 days and "last one year" as 365.
- The current calendar year ("2026 yılında", "2026'da", "in 2026") means from 1 January, midnight in Turkey, until now; the backend takes the year from its clock. The audience shows it as "since 1 January 2026". Any other year, or a part of a year ("in March 2026"), stops the brief, and so does "this year" or "bu yıl". The common spellings are known; others, such as "2026'dan beri", stop too.
- "Never bought" and "bought before" mean no purchase and at least one purchase, ever. "Never", "hiç", "hiçbir şey almayan" and "nothing at all" mean this also next to a period for another action; with a period of their own ("son 30 günde hiç alışveriş yapmayanlar") they mean that period.
- A plain period such as "30 gün" or "30 days" counts as the last 30 days if it belongs to the audience. Whether it does is decided by the words next to it.
- The common names and symbols of other currencies are recognized before Claude is called; others, such as "50 CAD", depend on Claude reporting them. An amount in an audience condition without a currency stops the brief. An amount in the offer without one ("900 off") is not masked, not required in the messages and not checked when it is missing.
- An amount next to another number can stop a brief although it is clear to a person, such as "iPhone15 2 500 TL".
- Spaces can group thousands, so "ilk 100 500 TL" is read as 100,500 TL. The marketer sees the amount in the audience before approving.
- Values are found by rules. These can be missed; they then reach Claude and are not checked:
  - person names, postal addresses, coupon codes in lower case without quotes
  - amounts in kuruş
  - one end of a range such as "%20 - 30 kişiye", "₺500 - 1000 kişiye", "20 ile 30%" or "between 100 and 200 TL". A range before "arası", "indirim", "off", a punctuation mark or the end of the text is masked as a whole
  - phone numbers without an area code, card and ID numbers in an unusual grouping, foreign IBANs with a wrong check digit or directly before another number
  - email addresses such as "ali [at] example.com" or "ali @ example.com", links with an uncommon ending and without `https://` or `www.`

### Approval and sending

- The approval asks again only if there are more messages than shown. It does not if there are fewer, or as many for other people. The old number is only in that notice: after a reload, the page shows just the new one.
- An approval that takes longer than 12 s fails. With 100,000 users it took up to 5.4 s, but longer texts, more users or a slower machine can exceed the limit.
- The number of people in a draft is from when the audience was found, and the length checks are from when the texts were written or edited. Both can be out of date until the approval checks them again.
- A consent withdrawal takes effect in `delivery` only when its event arrives. It comes too late if that is after the last check before a send, or while the send is in progress.
- A person who has consented is skipped if their consent record arrives after the last check. The last check is 10 s after the first. On the very first start, `delivery` had all 6,000 seeded consents about 4 s after `composer` started, measured on one development machine, and campaigns approved 2 to 4 s after `composer` started skipped nobody. If RabbitMQ or a very slow disk holds the consents up for more than about 10 s, a campaign approved in that time can still skip people.
- If the outcome of an attempt is unknown, the message may have arrived although it is shown as `failed` or `skipped`.
- After a network stall, requests can arrive together: the provider may briefly see slightly more than 100 messages of a channel in one second, although fewer were sent.
- A slow database lowers sending throughput.
- After the provider container stops and returns, sending may resume a few seconds late, because Docker name lookups started during the outage still hang. Messages due in that time use up attempts.
- Events that cannot be processed go to the `delivery.consents.dead`, `delivery.messages.dead` or `tracking.statuses.dead` queue and are not reprocessed.
- If a worker loses its lease because the database was unreachable, the same call can be made twice. Only one answer is saved.

### Statistics

- Statistics lag behind sending by up to about 2 s, and by more while RabbitMQ or `tracking` is down.
- The statistics do not list an approved campaign until its first message has a final status.
- Every open statistics stream reads all counts once per second. This depends on the number of campaigns and open streams, not on the number of messages.
- `tracking` can run several replicas, but `docker-compose.yml` gives it a fixed host port, so `--scale tracking=2` fails.

### Data, security and operation

- The app has no login, so the published ports are bound to 127.0.0.1 only.
- Anyone who can open the published ports, such as another program on the same machine, can use the API: a request without an `Origin` header is accepted.
- `/metrics` and `/health` have no `Host` check, so a malicious website could read them through DNS rebinding. They contain only totals and the state of the service.
- Briefs, messages and masked values are stored unencrypted.
- The rows of finished messages in `delivery` and `tracking` are not deleted. Those in `delivery` keep the phone number or email address and the personalized text, unencrypted.
- PostgreSQL is a single container. If it goes down, all three services are affected.
- The seeded history is dated relative to the first seed run and does not move. Conditions on "the last 30 days" of cart additions or purchases match fewer users after a few days and none after about 30. `docker compose down -v` resets this, but deletes all data.
