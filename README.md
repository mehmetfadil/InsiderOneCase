# Smart Campaign Composer

A marketer writes a campaign brief in natural language, reviews the audience segment and SMS/email content that Claude produces from it, and approves the campaign. The system then sends it through a mock provider and shows the delivery status live.

## Status

Only the service skeletons and the infrastructure exist. The campaign flow described above is not implemented yet.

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

It runs `go vet` and `go test -race` on the backend inside a Go container, so Go does not have to be installed.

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

- Three Go services form a one-way event chain and never call each other directly. **Not built yet:** the events between them and the calls to the mock provider. Today each service only connects to RabbitMQ and its database and serves its health endpoints.
- One PostgreSQL container holds three databases, one per service, each with its own user. A service cannot connect to another service's database.
- The mock provider currently serves only `/health/live`.

## Known limitations

- The campaign flow, database migrations, seed data, metrics and the frontend are not implemented.
- `ANTHROPIC_API_KEY` is listed in `.env.example`, but nothing reads it yet.
- PostgreSQL is a single container. If it goes down, all three services are affected.
- The app has no login, so the published ports are bound to 127.0.0.1 only.
