# chiron

A private notebook for a team lead. It builds up evidence about each teammate from 1:1s and from what they ship, helps you prepare the next 1:1, and tells you when a conversation is due. You can also rehearse a hard conversation with an evidence-only teammate agent and see delivery ranges per kind of work.

Used by the lead alone — teammates never sign up or type anything.

![This week: who needs a conversation, with the evidence and a next step](docs/screenshots/this-week.png)

![A teammate's Person tab: traits with confidence, and what changed lately — each with why and the original messages](docs/screenshots/person.png)

(The screenshots show the built-in demo team, `chiron --demo`: made-up people, no real data.)

Korean documentation (with more detail): **[README.ko.md](README.ko.md)** · Use policy: [USE-POLICY.md](USE-POLICY.md) · Architecture: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) · Host app mode (optional): [docs/HOST-MODE.md](docs/HOST-MODE.md)

## Install

On macOS (Apple silicon or Intel):

```bash
brew install forgen-team/tap/chiron
chiron --demo     # look around with a made-up team first
```

Without Homebrew, download `chiron-v<version>-darwin-arm64.tar.gz` (Apple silicon) or `chiron-v<version>-darwin-amd64.tar.gz` (Intel) from [Releases](https://github.com/forgen-team/chiron/releases), unpack it and put `chiron` in a folder on your PATH. The requirements and quick start below build it from source instead.

The binaries are not signed or notarized by Apple. The Homebrew cask removes the macOS quarantine flag when it installs (and says so in its install message), so `chiron` runs right away. Only a tarball downloaded in a browser is blocked on first run; allow it once, in either of two ways: run `xattr -d com.apple.quarantine ./chiron` on the unpacked file, or run it once, open System Settings → Privacy & Security, click **Open Anyway** next to the `chiron` message under Security, and run it again.

## Requirements

| What | Version | Needed for |
|---|---|---|
| Go | 1.26+ (`go.mod`) | building the server |
| Node.js + npm | 22 (same as CI) | building the web UI |
| macOS | standalone target; `make build` makes a universal binary (`make linux` for Linux) | running chiron on your own computer |
| Claude Code CLI (`claude`) | run `claude` once in a terminal and log in | only the AI steps: evidence candidates from notes, practice, feedback drafts. Everything else — and `chiron --demo` — works without it |
| Design packages `@forgen-team/*` | vendored in `web/vendor/` | the web build — no registry token is needed |

## Quick start

```bash
# 1. Get it
git clone https://github.com/forgen-team/chiron.git && cd chiron

# 2. Build (web UI + server -> dist/chiron)
make build

# 3. Look around with a made-up team (temporary data, no AI, no Slack/GitHub collection, gone when you quit)
dist/chiron --demo
```

`--demo` opens a team of four invented people — a 1:1 being prepared, one recorded and one with candidates waiting for your approval, approved evidence (strengths and cautions across all six traits), state checks, one practice and a few work records. It runs from a temporary data folder, so your real data is never read or changed; it makes no AI calls and collects nothing. Quit with Ctrl+C and it disappears.

To use it for real, log in to Claude Code once (`claude`), then run `dist/chiron` (add `--no-browser` to skip opening the browser). Add a teammate, then after a 1:1 write a free note: chiron pseudonymizes it, the AI proposes evidence candidates, and only the ones you approve become evidence. Your data stays in `~/Library/Application Support/Chiron/chiron.db` (SQLite, mode 0600) and never leaves your computer except the pseudonymized text sent to Claude — read the AI provider notice in [USE-POLICY.md](USE-POLICY.md) before using the AI steps.

```bash
chiron --demo           # example team (temporary folder, port 4721 or a free one)
chiron --no-browser     # do not open the browser
chiron --port 4730      # port (0 = 4720, a free one if busy)
chiron --data-dir DIR   # data folder
chiron --version
```

After a source build the program is `dist/chiron`, which is not on your PATH. Commands in this README that start with `chiron` (including `chiron collect slack ...` below) then mean `./dist/chiron`; or copy it onto your PATH once, e.g. `mkdir -p ~/.local/bin && cp dist/chiron ~/.local/bin/` (and add `~/.local/bin` to `PATH`). Run `--install-agent` from the copy you want to keep: launchd records the executable's absolute path.

## What is in it

| Where | What it does |
|---|---|
| This week | who needs a conversation, each with its evidence and a next step; 1:1s not yet written up; promises that need you |
| 1:1 | each teammate's next 1:1; open one to prepare it (questions and observation tasks chosen to fill the gaps, with reasons), run it and record it |
| Promises | what you and your teammates agreed in 1:1s; ones linked to a Jira issue or PR follow its status on their own |
| Connections | turn on Slack, Google Calendar, code hosts (GitHub, GitLab, Bitbucket) and Jira, make the collector token, choose what each may read — see [Connections](#connections-optional) |
| A teammate (from the Members list) | five tabs: **Person** (six traits with evidence and confidence — no labels or scores — plus how to work with them and what to try next), **1:1**, **Activity** (the last 30 days, read from your connections), **Promises**, **Growth record** (this quarter's goal and the evidence behind it; copy as Markdown) |
| Record | free note -> pseudonymize -> AI candidates -> only approved ones become evidence |
| Practice | rehearse with an evidence-only teammate agent (your prediction first), results and hit rate |
| Allocation | dev teammates only: work records, 50%/90% ranges for a plan, estimate check — no rankings |

## Details

- Standalone: a single macOS binary serving `127.0.0.1:4720` with the UI embedded; data in `~/Library/Application Support/Chiron/chiron.db` (SQLite, 0600).
- Language: English or Korean. The web UI, the CLI, the text the server builds (signals, summaries, the built-in traits and question bank) and API error messages follow `CHIRON_LANG`, else your locale (`LC_ALL` → `LC_MESSAGES` → `LANG`), else English; a value starting with `ko` gives Korean. The language the AI writes in follows `CHIRON_AI_LANG`, else the same choice; quotes from your notes are never translated. `--install-agent` decides it once with the same rule and writes it into the launchd jobs (launchd does not inherit your shell's `LANG`). API errors also carry a stable `key` — see [docs/API-ERRORS.md](docs/API-ERRORS.md).
- AI: the locally installed Claude Code CLI. Every outgoing text goes through one entry point that pseudonymizes it and **refuses to send** when it finds a name candidate that is not in the dictionary. Teammate names (and the aliases you enter) go into the pseudonym dictionary automatically. The hold catches name candidates it can recognise — a Korean name with an honorific (민수 님, 민수 씨), an English name with one, or a capitalized first and last name (Jane Doe). A single capitalized word such as "Morgan" is not treated as a name, so add people outside your team to the pseudonym dictionary yourself. The AI only proposes candidates; only approved ones become evidence. No labels, scores, rankings or automatic emotion inference.
- Witems: builds with `-tags witems` also run as a Module Federation app inside the Witems shell (`CHIRON_MODE=witems`); the public build refuses that mode at start-up.

## Connections (optional)

Slack, Google Calendar, code hosts (GitHub, GitLab, Bitbucket) and Jira are all off until you turn them on under **Connections** (the fourth tab). One small helper, the *collector*, runs on your Mac with your own tokens and uploads only what is listed in [What leaves your computer](#what-leaves-your-computer) to your own chiron, using a revocable collector token. Your tokens stay on the Mac; chiron never receives or stores them. Each source runs on its own token, so you can use just one.

### Slack

- Reads a teammate's messages from the channels you are in (public and private, the last 8 weeks when you add them), with your own Slack user token. It calls only `search.messages`, `users.info`, `users.list` and `auth.test` (plus `conversations.history` for the CX channels you designate, see the table below). DMs, group DMs and bot messages are dropped in code.
- Uploads to chiron (standalone `127.0.0.1` or Witems) with the collector token. chiron pseudonymizes the text before any AI call. No AI reads Slack.
- Runs from launchd every hour, plus a 5-minute check that asks chiron — never Slack — for a "fetch now" request (the standalone app wakes it at once).
- A separate switch, "Slack people & mention counts" (off by default; turning it off deletes what was received), makes it also upload once a day the workspace directory (no bots, deleted users or guests) and how often you and each person @-mentioned each other in the last 90 days — counts only, never text. It feeds "search Slack users" and the suggestions on the add-teammate panel.

**Make the Slack user token** (`xoxp-…`), once, in Slack's own app settings:

1. Open [api.slack.com/apps](https://api.slack.com/apps) and choose **Create New App** → **From scratch**. Name it (say `chiron`) and pick your workspace.
2. Go to **OAuth & Permissions** → **Scopes** → **User Token Scopes** (not Bot Token Scopes) → **Add an OAuth Scope**: `search:read` and `users:read`, plus `users:read.email` if you want to search people by e-mail.
3. On the same page, under **OAuth Tokens**, choose **Install to** your workspace and allow it. If your workspace asks for approval, ask an admin.
4. Copy the **User OAuth Token** (it starts with `xoxp-`). It acts as you in Slack, so keep it to yourself: put it alone in a file such as `~/.chiron-slack-token` and run `chmod 600` on it.

The token stays on the Mac and is never sent to or stored by chiron. The collector reads `--slack-token-file PATH` (a file holding only the `xoxp-…` user token; refused unless `chmod 600`), else `CHIRON_SLACK_TOKEN` (one-off runs; not passed to launchd). Scopes: `search:read`, `users:read` (`users:read.email` to search by e-mail).

Then connect the collector to your chiron with the commands under [Commands](#commands) below.

### Google Calendar

The same collector reads the lead's Google Calendar with the single read-only scope `calendar.events.readonly` (one path, `events.list`, with a `fields` mask) and uploads only 1:1s — exactly two people, the lead and one teammate matched by e-mail — as event id, start, end and teammate. Titles, descriptions and places are never fetched or stored; other events never leave the Mac. It works without Slack: each source runs only with its own token, so with no Slack token the collector skips Slack (and the CX channels) and reads only the calendar (match teammates by their calendar e-mail). The refresh token comes from a one-time loopback + PKCE consent with the lead's own "Desktop app" OAuth client and stays in a 0600 file on the Mac. chiron fills the teammate's planned 1:1 with that day (a day a person set wins and is only flagged), shows it under "upcoming" from the day before, and asks for the record once it has ended.

### Code hosts and Jira

- Code hosts (GitHub, GitLab, Bitbucket) are read for a teammate's pull and merge requests, the reviews they gave and the review requests they received; Jira for their assigned issues and status changes. Only numbers, titles, states, times, links and project or repository names — never code, diffs, comments, descriptions or attachments. Each calls only the paths listed in [What leaves your computer](#what-leaves-your-computer), limited to the reading scope you choose on Connections.
- Each uses a read-only token that stays on your Mac: `CHIRON_GITHUB_TOKEN`, `CHIRON_GITLAB_TOKEN`, `CHIRON_BITBUCKET_TOKEN` or `CHIRON_JIRA_TOKEN`, else the matching file (`github-token`, `gitlab-token`, `bitbucket-token`, `jira-token`, mode 0600) in the data folder, else an existing `gh` or `glab` login. Jira (and Bitbucket Cloud, unless you use an access token) takes one line, `email:API token`.

### Commands

```bash
chiron collect slack --calendar-setup --google-client-file ~/Downloads/client_secret.json   # Google consent once (Connections › Calendar)
chiron collect slack --setup                                   # chiron address + collector token (from Connections › Slack import)
chiron collect slack --install-agent --slack-token-file ~/.chiron-slack-token   # launchd: hourly collection + 5-minute "fetch now" check
chiron collect slack                                           # run once
```

## What leaves your computer

Every network call in the code is listed here (`grep` for `http.NewRequest` and `exec.Command`). Everything except the first row is off until you turn it on. There is no telemetry and no update check.

| Destination | Calls | What goes out / comes in | When |
|---|---|---|---|
| Anthropic, through your local Claude Code CLI (`claude`) | the CLI chiron starts | **only pseudonymized text** (a 1:1 note, practice turns, a feedback draft); sending is refused while a recognised name candidate is not in the dictionary (see above), and every send is logged first | an AI step you start |
| Slack Web API (`slack.com/api/`) | `search.messages`, `users.info`, `users.list`, `auth.test`; `conversations.history` only for the CX channels you designate | your own user token goes out in the header; teammates' channel messages (no DMs, group DMs or bots), the people list and mention counts come in | Connections › Slack import is on (collector on your Mac) |
| Google OAuth (`accounts.google.com`, `oauth2.googleapis.com`) and Calendar API (`www.googleapis.com`) | consent once (loopback + PKCE), token refresh, `GET calendar/v3/calendars/primary/events` with a `fields` mask | id, start, end and attendee e-mails of your events come in; only 1:1s with a teammate are uploaded to chiron | Connections › Calendar is on |
| GitHub REST API (`api.github.com`) | `GET repos/{owner}/{repo}/pulls` and `GET repos/{owner}/{repo}/pulls/{n}/commits`, for the repositories you designate only | number, title, link, merge time and author login of merged PRs, and the logins of the people who made commits in them (no bots or AI tools); never code, diffs, reviews or PR text. The read-only token comes from `CHIRON_GITHUB_TOKEN` or the `github-token` file (0600) in the data folder on your Mac, never from chiron | CX feedback is on |
| Code hosts — GitHub (`api.github.com`, or `https://<host>/api/v3/` for GitHub Enterprise Server) | `GET search/issues` (every query bound to the reading scope's `org:`/`repo:`) and `GET search/users` (a public e-mail → login) | number, title, state, times, link and repository of members' PRs, reviews and review requests; never code, diffs, comments or PR text | Connections › GitHub has a reading scope |
| Code hosts — GitLab (`gitlab.com/api/v4/`, or `https://<host>/api/v4/` self-managed) | for each reading-scope entry `GET projects/{path}/merge_requests` (not a project: `GET groups/{path}/merge_requests`) with `author_username` or `reviewer_username`; `GET users?search=` (a public e-mail → username) | iid, title, state, times, link and project path of members' MRs and of MRs they are reviewers of; never descriptions, diffs or notes | Connections › GitLab has a reading scope |
| Code hosts — Bitbucket Cloud (`api.bitbucket.org/2.0/`) or Data Center (`https://<host>/rest/api/1.0/`) | Cloud: `GET workspaces/{ws}/pullrequests/{account}`, `GET repositories/{ws}/{repo}/pullrequests` (reviewer filter, `fields` mask), `GET repositories/{ws}` (a workspace scope's 20 most recently updated repositories); Data Center: `GET projects/{KEY}/repos/{repo}/pull-requests` (author or reviewer filter), `GET projects/{KEY}/repos`, `GET users?filter=` (an e-mail → user) | id, title, state, times, link and repository of PRs, their author and reviewers (approved or not); never descriptions, diffs or comments | Connections › Bitbucket has a reading scope |
| Code host lists — the same GitHub, GitLab and Bitbucket hosts | GitHub: `GET user`, `GET user/orgs`, `GET user/repos` (`affiliation=owner,collaborator,organization_member`), `GET orgs/{org}/members`, `GET users/{login}` (display names, first 200 accounts); GitLab: `GET groups` (`min_access_level=10`), `GET projects` (`membership=true`), `GET groups/{id}/members/all`; Bitbucket Cloud: `GET user/permissions/workspaces`, `GET repositories/{ws}` (`role=member`), `GET workspaces/{ws}/members`; Data Center: `GET projects`, `GET repos`, `GET users` | names and paths of organizations, groups, workspaces and projects, repository paths, and members' account ID, handle and display name (per host at most 500 owners, 3000 repositories, 3000 accounts); never e-mails, descriptions, PRs, issues or text | you press Read list on Connections (then once a day while that host is on) |
| Your chiron server | `POST /v1/collect/…` | what the collector read (above), with a revocable collector token; on every call the headers `X-Chiron-Collector-Run` (`hourly`/`check`) and, from the hourly job on a Mac, `X-Chiron-Check-Agent` (`ok`/`missing` — whether the 5-minute check job is installed and loaded, so Connections can say "reinstall the Mac collector jobs") | after each collector run |
| Host mode only (build tag `witems`, not in the default build) | the host's auth service `/v1/auth/me`; the host's Claude gateway `/health`, `/v1/complete`, `/v1/stream` | the session cookie; the same pseudonymized text as the first row | when run inside the host |

Feedback drafts: when Claude is connected, **Write with AI is on by default**, so pressing Make draft sends that teammate's approved evidence, pseudonymized, to Claude. Turn the switch off to make the draft locally from the basic template. When Claude is not connected (and always in `chiron --demo`) the switch is off and cannot be turned on; nothing is sent and no send-log row is written.

Local only: opening your browser (`open`/`xdg-open`), `launchctl` for the collector schedule, `osascript` for the 09:00 Mac notification (Connections › Daily summary, off by default; counts only, never names — the collector asks your chiron server `GET /v1/collect/daily-summary`), and — only when no token is set and the CLI is on PATH — `gh auth token --hostname <host>` / `glab config get token --host <host>` to reuse a code host login (fixed arguments, 5-second limit). Code host tokens stay on your Mac and are never sent to chiron: `CHIRON_GITHUB_TOKEN`·`CHIRON_GITLAB_TOKEN`·`CHIRON_BITBUCKET_TOKEN`, else the `github-token`·`gitlab-token`·`bitbucket-token` file (0600) in the data folder, else an existing CLI login (`gh auth token --hostname <host>`, `glab config get token --host <host>`).

## Tell your teammates first

chiron is for preparing better conversations, so let the people you meet know you use it. For example:

> From now on I'll keep notes from our 1:1s in a notebook tool called chiron. The notes stay on my computer, are never used for reviews, pay or rankings, and are only there to help me prepare better conversations. If you want to see what I've written or have something removed, just tell me.

More in [USE-POLICY.md](USE-POLICY.md) (what it is not used for, what it collects).

## Development

```bash
make test           # Go vet/test (without tags and with -tags witems) + web typecheck/lint/vitest
make build          # dist/chiron (universal macOS) — the public build, no build tags
make check-public   # the public build still passes without the Witems-only files (build/witems-files.txt)
```

Build tags for the host-mode build: `witems` (Witems app mode, `internal/witems`). Host-mode build: `make witems-web build-internal` (= `GO_TAGS=witems`; the Witems image's Dockerfile builds with it).

A test-only fake AI exists behind `go build -tags chiron_fakeai` + `CHIRON_FAKE_AI=1`; `--demo` does not use it (it makes no AI calls at all).

[MIT](LICENSE), together with [USE-POLICY.md](USE-POLICY.md): not for performance reviews, discipline, pay or hiring decisions.

Changes: [CHANGELOG.md](CHANGELOG.md) · Contributing: [CONTRIBUTING.md](CONTRIBUTING.md) · Security: [SECURITY.md](SECURITY.md) · Code of conduct: [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)
