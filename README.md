# Smart Campaign Composer

A marketer writes a campaign brief in natural language, reviews the audience segment and SMS/email content that Claude produces from it, and approves the campaign. The system then sends it through a mock provider and shows the delivery status live.

## Status

The campaign flow described above is not implemented yet. What exists:

- the service skeletons, health endpoints and Docker infrastructure
- database schemas for `composer` and `delivery`, applied by one-shot migrations
- 3,000 made-up users with cart and purchase history and SMS/email consents
- consent changes that reach `delivery` through an outbox and a dedicated queue

Sending, tracking data, metrics and the frontend are not built. The design decisions are in [`DECISIONS.md`](DECISIONS.md).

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

Reset, which also deletes all PostgreSQL and RabbitMQ data:

```sh
docker compose down -v
```

## Tests

```sh
make test
```

It runs `go vet` and `go test -race` on the backend inside a Go container, so Go does not have to be installed. The tests use their own PostgreSQL and RabbitMQ in Docker (`docker-compose.test.yml`), not the ones of a running app. Do not run two test runs at once on one machine: they share a Compose project, which each run removes when it ends.

## Configuration

`.env` is optional. To override a default, copy `.env.example` to `.env` and edit it: host ports and the development credentials.

- Credentials are stored in the data volumes on the first start. Changing a password later has no effect on an existing volume; it needs `docker compose down -v`, which deletes all data.
- Passwords go into connection URLs, so use only characters that need no URL escaping.

## Architecture

```
composer -> delivery -> tracking        (events over RabbitMQ)
               |
               +-> mock provider        (HTTP, treated as an external system)
```

- Three Go services form a one-way event chain and never call each other directly. The only events so far are consent changes: `composer` saves each one in an outbox table, in the same transaction as the change, and publishes it from there. `delivery` consumes them from its own queue, `delivery.consents`, and keeps a local copy, replacing it only with a greater version. **Not built yet:** the campaign events, the events from `delivery` to `tracking` and the calls to the mock provider. `tracking` only connects to RabbitMQ and its database and serves its health endpoints.
- One PostgreSQL container holds three databases, one per service, each with its own user. A service cannot connect to another service's database.
- The mock provider currently serves only `/health/live`.

## Known limitations

- The campaign flow, sending, tracking data, metrics and the frontend are not implemented.
- `ANTHROPIC_API_KEY` is listed in `.env.example`, but nothing reads it yet.
- A consent withdrawal takes effect in `delivery` only when its event arrives.
- Messages that `delivery` cannot process go to the `delivery.consents.dead` queue and are not reprocessed.
- Published outbox rows are not deleted.
- The seeded history is dated relative to the first seed run and does not move. Conditions on "the last 30 days" of cart additions or purchases match fewer users after a few days and none after about 30. `docker compose down -v` resets this, but deletes all data.
- Amounts are in Turkish lira only.
- PostgreSQL is a single container. If it goes down, all three services are affected.
- The app has no login, so the published ports are bound to 127.0.0.1 only.
- `composer` does not check the `Host` header or the request origin yet, so a malicious website could change consents through DNS rebinding.
