# Smart Campaign Composer

A marketer writes a campaign brief in natural language. Claude turns it into an audience segment rule and SMS/email content, the marketer reviews and approves it, and the system sends it through a mock provider while a dashboard shows live delivery status.

These rules apply to the main agent and to every subagent. `DECISIONS.md` records why the main choices were made, the alternatives and the trade-offs.

## Status

The whole flow exists end to end, in the web interface and over the API: briefs, audiences, texts, follow-ups and retries in `composer`, approval, sending from `delivery` to the mock provider, live statistics in `tracking`, consent changes, the `Host` and origin check, and metrics. The real Claude API has not been tried yet, only the mock LLM, a simulated API and, for the eval set, DeepSeek (`docs/deepseek-eval-output.txt`). The sections below are requirements; the README describes what is implemented and its limitations. Add each build, run or test command here in the same PR that makes it work, and never document a command or path that does not exist.

## Commands

- Start: `docker compose up` (add `--build` after a code change); runs migrations and seed
- Interface: http://127.0.0.1:8080
- Demo of the interface without a backend, needs Node.js: `npm ci` and `npm run demo` in `frontend/`
- Scale: `docker compose up -d --scale delivery=4`
- Test: `make test`, frontend and backend (never two runs at once on one machine)
- Eval against the real Claude API, costs money and needs `ANTHROPIC_API_KEY`: `docker compose run --rm --build --no-deps composer eval`. Never run it without the user's approval.
- Stop: `docker compose down`
- Reset, deletes all data: `docker compose down -v`
- Metrics of one `delivery` replica: `docker compose exec --index 1 delivery /delivery healthcheck /metrics`

## Layout

- `backend/`: one Go module
  - `services/`: `composer`, `delivery`, `tracking`, `mock-provider`, each with its `Dockerfile`
    - `composer/internal/`: `audience`, `seed`, and for drafts:
      - `masking`: values to tokens and back
      - `llm`: Claude client and mock LLM
      - `drafting`: prompts, schemas and validation of answers
      - `campaign`: storage, background worker, approval, live updates and API
      - `eval`: sample briefs with expected results
    - `delivery/internal/`: `consent`, `sending`
    - `tracking/internal/`: `stats`
    - `mock-provider/provider/`: the provider itself, also used by `delivery`'s tests
    - `composer/migrations/`, `delivery/migrations/`, `tracking/migrations/`: SQL migrations
  - `internal/`: shared packages `config`, `consumer`, `events` (also the status and reason codes), `health`, `localonly` (`Host` and origin check), `metrics`, `migrate`, `outbox`, `rabbitmq`, `service`, `testenv`
- `frontend/`: Vue app, with its `Dockerfile` and nginx configuration
  - `src/api/`: contract with the backend, HTTP client and event streams
  - `src/domain/`: rules and labels, without Vue
  - `src/stores/`, `src/components/`, `src/composables/`: state and interface
  - `src/mock/`: in-memory backend of the demo mode
- `infra/postgres/init.sh`: creates the database and user of each service
- `docker-compose.yml`, `Makefile`, `.env.example`
- `docker-compose.test.yml`: PostgreSQL, RabbitMQ and the test runners for `make test`
- `DECISIONS.md`: why the main choices were made
- `ai-sessions/`: raw logs of the AI sessions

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
- There is no login: `composer` and `tracking` accept only `localhost` and `127.0.0.1` as `Host`, on any port (one shared check), and reject state-changing requests from another origin. Both checks cover everything under `/api`.
- Outbox in `composer` and for `delivery -> tracking`: write the event to the database in the same transaction as the data, then publish it to RabbitMQ and delete it once RabbitMQ has confirmed it, never before. An event may arrive more than once or out of order, and every consumer must handle both. `tracking` accepts a message status only if its version number is newer than the one it has.
- A service consumes events from at most one other service. RabbitMQ and the service's own database do not count.
- No dependency cycles between services. An event round trip (A to B to A) is a cycle.
- One PostgreSQL container, three databases, three users: each service owns one and cannot connect to the others (revoke the default `PUBLIC` `CONNECT` grant).
- If one service goes down, the others keep working.
- No Redis for now. Propose it to the user if dependencies or wait times grow.

## Docker requirements

- `docker compose up` starts everything, including the mock provider, without a `.env` file, and runs migrations and seed automatically.
- The seed adds only missing records and never changes existing ones.
- Each Go service has its own multi-stage Dockerfile. Keep final images small.
- PostgreSQL and RabbitMQ have health checks and volumes. Services start only after both are healthy, and a crashed service restarts on its own.
- Never set `container_name`: `delivery` runs with several replicas.
- The RabbitMQ management UI is reachable only on `127.0.0.1`.

## Product requirements

AI:
- Claude returns only JSON that follows a schema (Claude API structured outputs), never SQL, and its output is never executed as SQL. The backend validates it (stop reason, schema, string lengths) and builds parameterized SQL itself.
- Two calls: the segment first, validated, then the content, streamed. Content is a draft, with approval disabled, until fully validated. Never show a partly received token.
- Model: `claude-sonnet-5-6`, changeable through an environment variable.
- Invalid answer, including one cut off by the token limit: up to 5 retries after the first request, waiting 1 s, 10 s, 1 min, 5 min and 10 min. Then show a clear error and a "try again" button. Retries run in the background and continue after the page is closed or the service restarts; the sidebar shows the campaign as being retried, and a "try now" button skips the wait.
- A failed call is retried or shown at once depending on its cause (`DECISIONS.md` 14). A refusal gets no "try again" button. Never fall back silently to the mock LLM while a key is set.
- Never show a rejected answer's text: show only the reason and that it is being retried, and remove a partly streamed draft.
- The backend is a bridge: show a valid answer without cutting, summarizing or changing it (only fill in masked values), and always show what Claude reports (unsupported condition, ignored part of the brief, refusal).
- A brief and a follow-up message have at most 4,000 characters each; a longer one is refused before anything is saved.
- Treat the brief as untrusted input (prompt injection): pass it as clearly separated data and use only its campaign part.
- Campaign mixed with other instructions: process the campaign, ignore the rest and tell the marketer part of the brief was ignored. Entirely unrelated brief: say it is not supported, without retrying.
- Segment conditions, combined with AND: city (one or several), added to cart in the last X days, purchased or not purchased in the last X days, number of purchases, total spend. A cart or purchase period can also be the current calendar year ("in 2026"), from 1 January until now; any other year stops. "Over 500 TL" excludes exactly 500 and "at least 500 TL" includes it, likewise for "under" and "at most" and for the number of purchases. Amounts are in Turkish lira only. On any other condition, or an amount in another currency, stop and name it; never drop or convert it or read it as lira. Report an unsupported condition at once, even if a required token is then missing.
- A cart or purchase condition without an exact period ("last month" is not one) stops with its own problem, which tells the marketer to add one. Claude never fills in anything the brief does not say, and quotes the period from the brief; the backend rejects a quote that is not there. "Never bought anything" is 0 purchases and "bought before" at least 1, over all time; they need no period.
- A plain "30 gün" or "30 days" that belongs to the audience means the last 30 days, wherever it stands. A period of the offer ("3 gün geçerli", "valid for 30 days") is never the audience's; if it can be either, stop and ask.
- A wish for only one channel, a sending time or a number of people stops the brief or follow-up and is named. Every campaign uses both channels, is sent on approval and goes to everyone who matches.
- Nothing about the audience is dropped silently. What was not understood stops the brief with its own problem, which names the words. The mock LLM accounts for every word of the audience, and the backend rejects an answer that has no condition for a cart, a purchase or not buying that the brief clearly mentions.
- A number of purchases or a total without a comparison ("3 purchases") also stops with its own problem, which asks for "at least" or "exactly", and so does an audience amount without a currency ("over 900"), which asks for the amount in TL. Several such problems in one brief are reported together.
- The backend finds an amount in another currency before the Claude call, and Claude is not called. This is a problem of its own kind, with the message that only Turkish lira is supported.
- A follow-up message changes only the texts, never the audience, and is masked like the brief. If it is not understood, nothing changes and the marketer is asked for other words. If it fails or is cancelled, the previous draft stays valid. If a changed brief fails, older drafts cannot be approved.
- "Everyone" needs a brief that clearly says so and Claude reporting it explicitly; reject an empty rule without that report. Before approval the marketer sees "everyone" and the number of people. A brief without an audience is not retried: ask the marketer for one.
- Read the key from `ANTHROPIC_API_KEY`. Without a key, the app runs end to end on a mock LLM.

Masking:
- Before a Claude call, replace discount rates and amounts, prices, coupon codes, phone numbers, emails, links, national ID (TC kimlik), card and bank account (IBAN) numbers with numbered tokens such as `{{discount_1}}`, including amounts in audience conditions. Token names are in English. Do not mask days, dates, cities or counts.
- The backend stores the values in `composer`'s database and fills them back in; the marketer sees only real text. Claude is told a value's type and length, never a detected value.
- Claude marks every token in the segment answer as "audience", "offer" or "ignored" (in an ignored part of the brief; national ID, card and bank account numbers always); reject an answer with an unmarked token. Each occurrence in the brief gets its own token. Every token in the segment rule is marked audience, and every audience token is used in the rule. Audience and ignored tokens (not their values) must not appear in the messages.
- Required tokens: offer discounts, coupons and prices in both SMS and email; offer links, phone numbers and email addresses in the email body (the subject may repeat one but does not replace it), optional in the SMS.
- Reject and retry an answer that misses a required token, attaches a suffix to a token, contains an unknown token or variable, puts a percent sign or currency next to a token that already includes it, or, in message texts, contains a number, link or coupon that is not in the brief.
- Approval is blocked while a text contains an unknown `{{...}}`.
- Never log the original brief or the masked values.
- A marketer's edit that makes a value differ from the brief is allowed with a warning.

Content:
- SMS is at most 160 characters and an email subject at most 80, without a line break.
- Messages are in the language of the brief; the interface and system notices are in English. Email bodies are plain text.
- Personalization variables are `{{first_name}}`, `{{last_name}}` and `{{city}}`, also when typed in a brief. Before a Claude call, remove the braces from any other typed `{{...}}`; the stored brief stays unchanged. Character limits apply after personalization.
- While anyone is over a limit, block approval in the UI and the backend. The approval screen lists those people with their filled-in messages; only people who consented to that channel are listed. Check again when the text is shortened. Never skip them or cut the text.
- Regenerating from the brief replaces manual message edits only after the marketer confirms a warning.
- Approval counts the audience again. If a channel would get more messages than the marketer was shown, refuse once, save and show the new numbers next to the old ones, and have the marketer approve again.
- Approval locks the audience and texts: no editing or regeneration afterwards.

Sending:
- Never message a user on a channel they have not consented to. Handle consent withdrawn after approval.
- Consent events use their own queue. Each person + channel consent has a version number, +1 per change, and `delivery` accepts only a greater one. It checks its local copy immediately before every attempt.
- Seeded users' consents reach `delivery` through the same consent queue. No record means no message: check 3 times, 5 seconds apart, then record it as skipped.
- At most 100 messages per second per channel, in total across all workers. Space them evenly, slightly more than 10 ms apart per channel (`slotInterval` in `delivery/internal/sending`, see `DECISIONS.md` 5); retries count towards the limit.
- Same message = campaign + channel + person, with a unique constraint on the record. Every attempt, from any replica, uses the same idempotency key. A person is a user record: a phone number is unique per user, like the email, and stored as `+90` and 10 digits.
- Never send the same message to the same person twice, including on double approval, with several workers, or when the provider accepts a message but the connection drops before it responds.
- At approval `composer` publishes one event per person and channel with the personalized text, so `delivery` needs no user data from `composer`. Never log the name, phone number or email address in it.
- Temporary errors (5xx, timeout, connection error): the first attempt plus 5 retries after 1 s, 10 s, 1 min, 5 min and 10 min, each plus a small random extra; configurable, short in tests; then failed. Permanent errors (such as an invalid number) fail at once. The provider timeout is 5 s.
- On a 429, obey `Retry-After` in both formats, seconds and HTTP date: the whole channel waits, and no retry is used up.
- A message is tried for at most 30 minutes from its first attempt. If it fails and it is unknown whether the provider accepted it, the reason is "outcome unknown".
- Mock provider rates, changeable through environment variables and fixed in tests: 5% temporary errors, 2% 429, 5% delays that sometimes exceed 5 s, 1% accepted with a dropped connection.
- The mock provider saves the idempotency key to a file on a volume before it reports success. Saving the key is what counts as accepting the message.

UI:
- Resemble the Claude app, with colours close to Claude's and the Source Serif 4 and Inter fonts. Do not use Claude's logo or name in the interface branding.
- A left sidebar lists past campaigns, each with its targeted, sent, failed and skipped counts, and has a way to create a new campaign. Targeted counts messages per channel, not people.
- "New campaign" and the totals of all campaigns are at the top of the sidebar, then the campaigns, newest first.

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

## Review every third PR

To save tokens, a reviewer subagent (Opus 5.6) reviews once for every three PRs: before the third is opened, it reviews the changes of all three together, and its findings are resolved first. PRs that were not reviewed say so in their description. This does not replace the user's review. It checks:
- Is this the shortest and cleanest way to do it?
- Does it open a security hole?
- What does it affect in features that already work?
- With several replicas, can it exceed the configured limits or process anything twice?

## Subagents

- The main agent only orchestrates. All code is written by subagents.
- To save tokens, start a new subagent for each new feature instead of continuing an old one, and keep tasks and reports short.
- Code: Opus 5.6 (`claude-opus-5-6`). Documentation and mock data: Sonnet 5.6 (`claude-sonnet-5-6`).
- Tell every subagent to read `CLAUDE.md`, `DECISIONS.md` and `.claude/settings.json` before it starts.
- After the user approves a merge, an Opus 5.6 subagent performs it and looks specifically for silent errors the merge could introduce, such as changes that merge without a conflict but break behaviour. It first tries the merged result in a separate place; if it finds a problem, it does not merge and reports instead.

## AI session logs

- `ai-sessions/` holds the raw `.jsonl` logs of the sessions, subagents included. Its `README.md` says what is masked and what is left out.
- Before committing a log, mask API keys, passwords and personal data. Do not edit or summarize anything else. Do not read the logs for normal work: they are large and describe older states of the code.
