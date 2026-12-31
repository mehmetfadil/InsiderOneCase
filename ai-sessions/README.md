# AI sessions

Raw Claude Code logs (`.jsonl`) of the work on this project, one file per session. The logs of a session's subagents are in `<session>/subagents/`.

| Session | Content |
| --- | --- |
| `ed3f3d49-…` | First start: analysis of the case for `CLAUDE.md` and `settings.json` |
| `e603fc8a-…` | Second start with the same request, stopped early |
| `f57231db-…` | Main session: decisions, all features, reviews, merges and delivery |
| `other-folders/first-look/2dd32633-…` | First analysis of the case in another folder, later questions about the progress of the work. It also has an unrelated talk about disk space, which is masked |

Most messages of the project owner are in Turkish. Code, commits and documents are in English.

## What is masked

A script replaced these values and changed nothing else. Every file has the same number of lines as the original.

| Marker | Stands for |
| --- | --- |
| `[MASKED_EMAIL]` | real email addresses |
| `[MASKED_NAME]` | names of the people in the email with the case |
| `[MASKED_ACCOUNT_ID]` | account and organization IDs |
| `[MASKED_PASSWORD]` | a test password of another project |
| `[MASKED_PATH]` | file paths on the owner's computer; the part inside the project folders is kept |
| `[MASKED_USER]` | the owner's Windows user name |
| `[MASKED_UNRELATED]` | long texts of the talk about disk space |
| `[MASKED_SECRET]` | API keys and access tokens |

Not masked, because they are made up: the seeded users, the sample phone, ID and card numbers of the tests, and the default development passwords of `docker-compose.yml`. The embedded screenshots show only the application with such data.

## What is left out

- One session, in which Claude Code checked a downloaded copy of the project and its setup, because its log contains a private access key. It changed no code.
- The other files in the session folders, such as `tool-results/*.txt` (long command outputs stored separately) and `*.meta.json`. They are not session logs.
- The memory folder of Claude Code. It is not a session.
- The end of the main session: the logs stop shortly before the last commit that updates them. They cover every code change; after them, only that commit is merged.

## Other AI tools

Before the case arrived, the project owner had a general chat with Claude. It is not part of these logs.

DeepSeek was used once, as the model under test for the eval set. It wrote no code. Its output is in [`docs/deepseek-eval-output.txt`](../docs/deepseek-eval-output.txt).
