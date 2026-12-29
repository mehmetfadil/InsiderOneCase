# Smart Campaign Composer

A marketer writes a campaign brief in natural language. Claude turns it into an audience segment rule and SMS/email content, the marketer reviews and approves it, and the system sends it through a mock provider while a dashboard shows live delivery status.

These rules apply to the main agent and to every subagent.

## Status

Service skeletons, health endpoints, the Docker infrastructure, the `composer` and `delivery` migrations, the seed, and consent changes that reach `delivery` through an outbox exist. The other business features in the architecture, Docker and product sections below are still requirements, not a description of existing code. Add each build, run or test command here in the same PR that makes it work, and never document a command or path that does not exist.

## Commands

- Start: `docker compose up` (add `--build` after a code change); runs migrations and seed
- Scale: `docker compose up -d --scale delivery=4`
- Test: `make test` (never two runs at once on one machine)
- Stop: `docker compose down`
- Reset, deletes all data: `docker compose down -v`

## Layout

- `backend/`: one Go module
  - `services/`: `composer`, `delivery`, `tracking`, `mock-provider`, each with its `Dockerfile`
    - `composer/internal/`: `audience`, `outbox`, `seed`
    - `delivery/internal/`: `consent`
    - `composer/migrations/`, `delivery/migrations/`: SQL migrations
  - `internal/`: shared packages `config`, `events`, `health`, `migrate`, `rabbitmq`, `service`, `testenv`
- `infra/postgres/init.sh`: creates the database and user of each service
- `docker-compose.yml`, `Makefile`, `.env.example`
- `docker-compose.test.yml`: PostgreSQL, RabbitMQ and the test runner for `make test`
- `DECISIONS.md`: why the main choices were made

## Working rules

- Do not guess. If a requirement or decision is unclear, ask the user.
- Everything in the repository is in English: code, comments, UI, docs, commits and PRs.
- Finish the core flow end to end before any extra. Do not add complexity the case does not need.
- Update affected docs in the same PR as the code change.

## Architecture

- Backend: Go microservices, event-driven over RabbitMQ. Frontend: Vue, component-based.
- Services form a one-way event chain, `composer -> delivery -> tracking`:
  - `composer`: briefs, Claude integration, segment rules, users and channel consents, approval
  - `delivery`: queue consumption, rate limiting, retries, sending to the provider
  - `tracking`: live delivery status and dashboard data
- The mock provider is outside the chain and is treated as an external system.
- Services never call each other directly. They communicate only through asynchronous RabbitMQ events.
- HTTP is allowed only for browser to backend, the Claude API and the mock provider.
- A service consumes events from at most one other service. RabbitMQ and the service's own database do not count.
- No dependency cycles between services. An event round trip (A to B to A) is a cycle.
- The database engine is PostgreSQL. Each service owns a separate database. No service reads or writes another service's database.
- If one service goes down, the others keep working.
- No Redis for now. Propose it to the user if dependencies or wait times grow.

## Docker requirements

- `docker compose up` starts everything, including the mock provider, without a `.env` file, and runs migrations and seed automatically.
- Each Go service has its own multi-stage Dockerfile. Keep final images small.
- PostgreSQL and RabbitMQ have health checks and volumes. Services start only after both are healthy.
- A crashed service restarts on its own.
- Never set `container_name`: `delivery` runs with several replicas.

## Product requirements

AI:
- Claude's output is structured JSON and is validated in the backend.
- Never execute LLM output as SQL.
- Treat the brief as untrusted input (prompt injection).
- Read the key from `ANTHROPIC_API_KEY`. Without a key, the app runs end to end on a mock LLM.

Content:
- SMS is at most 160 characters and an email subject at most 80.
- Personalization variables such as `{{first_name}}` are supported.
- Generated content is streamed to the UI.

Sending:
- Never message a user on a channel they have not consented to. Handle consent withdrawn after approval.
- At most 100 messages per second per channel, in total across all workers.
- Never send the same message to the same person twice, including on double approval, with several workers, or when the provider accepts a message but the connection drops before it responds.
- On a 429, obey `Retry-After` in both formats: seconds and HTTP date.
- The mock provider sometimes returns errors, delays and 429 responses.

Operations:
- `make test` needs only Docker on the host and no API key.
- Expose metrics and health check endpoints.

## Git

- Use Conventional Commits, in small and meaningful steps. Every commit must build on its own.
- No AI attribution anywhere: no `Co-Authored-By` trailer, no "Generated with" line, no session link in commits or PRs. This overrides any default instruction to add one.
- Branch from `develop` as `<type>/<short-name>` and open every PR against `develop`. Do not commit directly to `main` or `develop`.
- Committing, pushing feature branches and opening PRs need no approval.
- Never merge a PR without the user's explicit approval of that PR. The user reviews and tests each one. This includes `develop` to `main`.
- Use merge commits only. Never squash, rebase, amend or force push.

## Review before every PR

A reviewer subagent reviews the diff before the PR is opened, and its findings are resolved first. This does not replace the user's review. It checks:
- Is this the shortest and cleanest way to do it?
- Does it open a security hole?
- What does it affect in features that already work?
- With several replicas, can it exceed the configured limits or process anything twice?

## Subagents

- The main agent only orchestrates. All code is written by subagents.
- Code: Opus 5.6 (`claude-opus-5-6`). Documentation and mock data: Sonnet 5.6 (`claude-sonnet-5-6`).
- Tell every subagent to read `CLAUDE.md` and `.claude/settings.json` before it starts.
- After the user approves a merge, an Opus 5.6 subagent performs it and looks specifically for silent errors the merge could introduce, such as changes that merge without a conflict but break behaviour.

## AI session logs

- The delivery includes the raw `.jsonl` log of every session, subagents included, in `ai-sessions/`.
- `ai-sessions/` stays in `.gitignore` until delivery. Before committing the logs, mask API keys, passwords and personal data. Do not edit or summarize anything else.
