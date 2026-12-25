# Blogger

## Product

- Single-reader Slack bot in Go that reads followed blogs, stores state in SQLite, and posts article digests to one Slack channel over Socket Mode.
- Uses official local LLM CLIs (`claude`, `codex`, optional `codex-oss` via Ollama) with repo skills under `agent/` rather than direct LLM API keys.
- Learns reader preferences from 👍 and 👎 votes by article themes, never by promoting or pausing a blog.
- Only the configured Slack owner (`SLACK_OWNER_USER_ID`) can run commands, vote, or trigger interactive actions.
- The on-demand digest slash command is `/blogger-show`, never `/show`: Blogger shares the Slack workspace with Jobseeker (owner decision in TECH-177).

## Platform and deployment

- Targets local runs (`make run-local`) and `linux/arm64` Docker images (for example Jetson or arm64 boards).
- Secrets stay outside the repository (`~/.config/blogger/` locally, `~/blogger/.env` and `~/blogger/codex/` on the host) and are never printed or committed.
- Browser rendering runs as its own unprivileged user (`BLOGGER_BROWSER_USER`) and reaches only public addresses.
