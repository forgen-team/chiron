# Host app mode (optional)

chiron is built to run **standalone** on the team lead's Mac (`chiron`, `127.0.0.1:4720`, no login, data in `~/Library/Application Support/Chiron`). You can ignore this page.

The repository also contains an optional **host app mode** (`CHIRON_MODE=witems`): chiron runs as a container inside a self-hosted *Witems* shell — the author's personal app host — and its UI is a Module Federation remote mounted by that shell. The shell is not part of this repository and is not published; the mode is kept so the code base stays the same as the one in daily use. Expect it to change.

## What it does

- One user only: every request is checked against the shell's auth service and must come from the owner account (`CHIRON_OWNER_USER_ID`); other accounts get 403.
- Data stays in the container volume; there is no multi-user sharing and no internal API for other services.
- The Slack collector on the Mac (`chiron collect slack`) uploads with a revocable collector token that only opens `/v1/collect/…`; the server stores its hash only. The collector reads the Slack user token from `~/.config/chiron/slack.json` (read only).
- Everything sent to the AI goes through the same pseudonymization entry point (`internal/aisend`) as in the standalone app.

## Code

| Where | What |
|---|---|
| `internal/witems/` | host-mode auth guard, status, embedded remote (`dist/`) |
| `web/src/witems/`, `web/vite.witems.config.ts`, `web/witems.html` | the Module Federation remote (`make witems-web`) |
| `Dockerfile` | the container image for this mode (build it yourself; the public repository publishes no image) |

## Configuration

| Variable | Meaning |
|---|---|
| `CHIRON_MODE=witems` | turn the mode on (default: standalone) |
| `CHIRON_LISTEN` | listen address in the container |
| `CHIRON_DATA_DIR` | data folder |
| `CHIRON_OWNER_USER_ID` | the only shell account allowed |
| `CHIRON_WITEMS_ORIGIN` | allowed browser origin of the shell |
| `AUTH_SERVICE_URL` | the shell's auth service |
| `CLAUDE_GATEWAY_URL` | LLM gateway used in the container (instead of a local `claude` CLI) |

The standalone build does not need any of this. Splitting the mode behind a build tag is planned; until then it is compiled in but stays off unless `CHIRON_MODE=witems` is set.
