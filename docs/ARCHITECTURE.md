# chiron architecture

This document is for people who want to read, run, change or extend chiron. It describes how the code is organised and which guarantees are enforced by code and tests. It does not describe product decisions or history; for the rules the lead agrees to when using the tool, see [USE-POLICY.md](../USE-POLICY.md), and for setup and commands, see [README.md](../README.md).

Everything below was checked against the source tree. Package paths are relative to the repository root. Where a behaviour is guarded by a test, the test name is given so you can read the exact contract.

Contents

1. [What chiron is](#1-what-chiron-is)
2. [Components](#2-components)
3. [Data flow](#3-data-flow)
4. [Storage](#4-storage)
5. [Principles and how they are enforced](#5-principles-and-how-they-are-enforced)
6. [Optional host app mode (Witems)](#6-optional-host-app-mode-witems)
7. [Extending and testing](#7-extending-and-testing)

---

## 1. What chiron is

chiron is a private notebook for one team lead. The lead records what they hear in 1:1 meetings and what they observe while working together. chiron helps them turn those records into approved evidence, see how well each hypothesis about a teammate is supported, prepare the next 1:1, rehearse a hard conversation against an evidence-only teammate agent, see finish-date ranges per kind of work, and notice when a conversation is due.

Who uses it, and who does not:

- **One user: the lead.** There is no multi-user mode, sharing, or teammate account.
- **Teammates never sign up, log in, or type anything.** chiron sends them nothing and shows them nothing.
- It is not a performance-review, ranking, or scoring tool, and the code has no screen or API for those (see [section 5](#5-principles-and-how-they-are-enforced)).

Shape of the program:

- A single Go binary (`cmd/chiron`). By default it serves an HTTP API plus an embedded web UI on `127.0.0.1:4720` (falling back to a free port when the default is busy and no port was given explicitly).
- State is one SQLite file (pure Go, `modernc.org/sqlite`, no CGO).
- Generative AI is the locally installed, logged-in Claude Code CLI (`claude -p`). There is no API key in chiron.
- The same binary has a second entry point, `chiron collect slack`, which is a separate Slack collector that runs on the lead's Mac (see [section 3.3](#33-slack-collector-flow)).
- The UI text, the prompts sent to the model, the forbidden-word lists and most code comments are in Korean. Contributors who change prompts or word lists should expect to work with Korean strings.

Terminology: the code sometimes says "owner" where this document says "the lead". They are the same single user.

---

## 2. Components

### 2.1 Layout

```
cmd/chiron/            entry point: flags, wiring, the `collect` subcommand, optional fake AI
internal/              all Go packages (grouped below)
migrations/            embedded SQL schema files (NNN_name.sql) + embed.go
web/                   React + TypeScript frontend (Vite)
internal/webui/dist    build output of web/ (embedded into the binary; empty in git)
internal/witems/dist   build output of the Witems remote (embedded; empty in git)
scripts/witems-local/  helper scripts for trying the Witems mode locally
docs/                  documentation
```

`cmd/chiron/main.go` is the only place that builds the dependency graph. It opens the store, applies migrations, builds the AI client, creates `aisend.Sender`, creates the per-feature services, and hands everything to `internal/http`.

Dependencies point downwards. `store` is the lowest layer that talks to SQLite; the pure engines (`persona`, `signals`, `forecast`, `statetrack`, `extract`, `pseudo`) know nothing about storage, the clock or the network; the services (`meetings`, `rehearse`, `slackpull`, `judgecheck`, `cxfeedback`, `feedbackdraft`) combine store and `aisend`; `http` exposes them.

### 2.2 Storage

| Package | Role |
|---|---|
| `internal/store` | The whole SQLite layer (`SQLiteStore`). Opens the file with WAL, foreign keys, a busy timeout and a single connection; applies migrations; owns every table's reads and writes, retention and maintenance (`retention.go`), member deletion and full reset (`data_delete.go`), and JSON/Markdown export (`data_export.go`, `data_markdown*.go`). Timestamps are UTC text (`2006-01-02T15:04:05.000Z`), ids are generated in Go. |
| `migrations/` | `NNN_name.sql` files embedded with `go:embed` (`migrations.Files`). `001_init.sql` holds the base schema and the seed data (the evidence axes). Later files only add tables, columns and indexes. |

### 2.3 AI boundary

Nothing in this group decides what is true about a person. Their job is to make sure that text leaves the machine only after pseudonymization, and that model output is parsed strictly.

| Package | Role |
|---|---|
| `internal/aisend` | **The single entry point to the model.** `Sender.Send` pseudonymizes every input, lets the caller build the prompt from the pseudonymized inputs only, re-checks the final outbound text, sends only if both checks pass, and records every attempt in `ai_calls`. The generation client is passed to `aisend.New` and kept unexported, so no other package can reach it. `boundary_test.go` fails the build if any package other than a short allow-list imports the model-client packages. Declared purposes: `extract`, `scenario_rephrase`, `persona`, `coach`, `hypothesis`, `judge_check`, `cx_link`, `feedback_draft`. |
| `internal/pseudo` | Pure pseudonymization: dictionary substitution (tokens such as `⟦P3⟧`, `⟦ORG1⟧`, `⟦ME⟧`), automatic removal of emails, phone numbers, URLs, handles, id-like numbers and ticket keys, the leak check (`Check`/`Gate`), restoring tokens in the reply (`Restore`) and aligning quotes back to the original text (`Align`). Fails closed. |
| `internal/claudecli` | Runs `claude -p` for every generation: tools disabled, prompt on stdin, each call in an empty temp dir, the whole process group killed on timeout, a lane-based limiter (interactive calls before background ones). Also reports status (CLI missing, not logged in) for the UI banner. |
| `internal/clicore` | Provider-neutral parts of the CLI client: the lane limiter, the optional daily call cap (`Gate`), stable failure codes mapped onto the `llm` sentinels, and the isolated child-process runner. |
| `internal/llm` | Request/result types and error sentinels shared by the services, plus `ClaudeGatewayClient`, the client used instead of the local CLI in the Witems mode ([section 6](#6-optional-host-app-mode-witems)). |
| `internal/llmjson` | Extracts a JSON payload from a model reply that may be wrapped in markdown fences or prose. |

### 2.4 Evidence extraction, judgement and rule engines

Models only propose. These packages validate what comes back and compute everything that is derived from approved data.

| Package | Role |
|---|---|
| `internal/extract` | The evidence-candidate contract `chiron.extract.v1`: builds the system and user prompts and validates the reply on the server. Pure; no model call. A candidate must carry a quote that is an exact part of the text that was sent, a valid axis, a grade/mode pair that agrees (G1 is "did", G2 to G5 are "said"), and a polarity. Candidates that break a rule are dropped with a reason. `forbidden.go` holds the Korean word lists for personality-type labels, diagnosis names and emotion judgements. Also validates *state candidates* (axis + quote, no level unless the text states one). |
| `internal/persona` | Rule-based reasoning about a teammate: the confidence of a hypothesis from approved evidence (grade weights, recency decay with a 180-day half-life, evidence older than 365 days left out, conflict detection), next-scenario selection for 1:1 preparation, and rehearsal-miss axes. Pure functions; the model never rates its own confidence. |
| `internal/judgecheck` | Contract `chiron.judgecheck.v1`. Takes the lead's own judgments about a teammate and finds which approved evidence or Slack quotes support or contradict each one. It only points at quotes; it never creates evidence. A judgment is a hypothesis to test, not evidence. |
| `internal/signals` | Pure rules for "a conversation seems needed" signals (`delay_streak`, `no_meeting`, `conflict_rise`, `stress_new`, `state_drop`, `state_low_streak`, `state_stale`), their thresholds and per-member overrides, and the current-value rules of the state axes. Every signal carries the records it came from as readable basis lines. No score. Output order is member order, then rule order, which is not a priority. |
| `internal/statetrack` | Pure state timeline (trend line, turning points, the linked items within +/-7 days) and the before/after view of interventions. Uses only confirmed, non-excluded checks; never interpolates over gaps. |
| `internal/principles` | No production code. A package of tests that check the running code and the source tree against the product rules ([section 5.3](#53-where-the-rules-are-enforced)). |

### 2.5 Rehearsal

| Package | Role |
|---|---|
| `internal/rehearse` | The rehearsal flow. The persona given to the model is built from approved evidence only. The lead writes a prediction first; the three or four reaction branches are shown only after that. Then speaking practice (several turns, pseudonymized every turn), a short coaching note, the recorded actual result (which feeds new evidence candidates) and the prediction hit-rate. Contracts `chiron.branches.v1`, `chiron.practice.v1`, `chiron.coach.v1`. Every model call goes through `aisend`. |

### 2.6 Work allocation

| Package | Role |
|---|---|
| `internal/forecast` | Pure engine: per work type, a speed distribution from each member's own history partially pooled toward the team, then a calendar-aware Monte Carlo that turns it into 50% and 90% finish dates. No storage, no clock, no global randomness; the same inputs and seed give the same result. It deliberately has no ranking, score or "best person" API. |
| `internal/work` | Turns stored work records into forecast inputs and back into what the allocation screens show: a range and reasons per member, listed in name order. It never exposes an hours figure, a mean or a speed multiplier in the response rows. Only members whose job family is `dev` are allocation candidates. |

### 2.7 1:1 meetings

| Package | Role |
|---|---|
| `internal/meetings` | The meeting-record flow: extraction of evidence candidates from a meeting note through `aisend`, restoring pseudonyms and re-checking every quote against the original note, and the approval decisions (approve, edit, discard, undo) that turn a candidate into evidence. Shared by other candidate sources through the `SourceStore` interface. |

### 2.8 Slack

| Package | Role |
|---|---|
| `internal/collector` | `chiron collect slack`: the collector that runs on the lead's Mac. Reads the lead's Slack user token, calls only an allow-listed set of Slack read methods, drops DMs, group DMs and bot messages, and uploads to chiron with a revocable collector token. Also installs and removes the two launchd jobs, uploads the optional workspace directory and mention counts, and reads CX channels and merged-PR metadata when that feature is on. No AI is involved. |
| `internal/slackpull` | Server side of the collector: tells the collector what to fetch (targets), re-validates and stores the uploaded messages, handles the "fetch now" request state, stores the people directory and mention counts, and runs candidate extraction on new messages through `aisend`. |

Slack allow-list: the collector can call `search.messages`, `users.info`, `users.list`, `auth.test` and `conversations.history`. `conversations.history` is "channel-bound": it can only name a channel the server designated. For CX feedback it can call only two GitHub paths (merged pull-request list, and the commits of one PR to read author logins). Both lists are pinned by tests (`TestSlackMethodAllowlist`, `TestGitHubPathAllowlist` in `internal/collector`).

### 2.9 CX feedback and feedback drafts

Both are optional and off by default.

| Package | Role |
|---|---|
| `internal/cxfeedback` | Contract `chiron.cxlink.v1`. The collector uploads the messages of the CX channels the lead designated and the metadata (title, link, merge time, author logins; no code, no diff, no review text) of merged PRs in the designated repositories. The model proposes, for each message, which feature it concerns and its kind (`praise`, `question`, `complaint`, `bug`, `none`) with a confidence; the lead confirms each one. Only confirmed messages are counted. Evidence links come from the server, never from the model. |
| `internal/feedbackdraft` | Contract `chiron.feedbackdraft.v1`. Writes situation-behaviour-impact drafts for one teammate from that teammate's **approved** evidence only. Every returned item must cite evidence ids that were sent and quote one of them; items that fail, or whose situation or behaviour carry emotion, personality or diagnosis words, are dropped. Without AI it falls back to a rule-based draft built from the evidence's own situation and behaviour. `Service.AIReady` (the status the screens show) is asked first: when the AI backend is not ready (no CLI or gateway, always in `--demo`) an AI request sends nothing and writes no `ai_calls` row — the rule-based draft comes back with fallback `ai_unavailable`. The screen keeps the switch off and disabled then; when ready it starts on. Drafts are not stored. |

### 2.10 Screens and HTTP

| Package / path | Role |
|---|---|
| `internal/http` | Router (`router.go`) and route groups per feature (`routes_*.go`) under `/v1`. Standalone mode wraps the server in `localOnly`: the Host must be loopback, proxy headers are refused, a browser Origin must be loopback, cross-site requests are refused and framing is denied. |
| `internal/http/handlers` | One handler type per feature; error mapping; the list of collector paths (`CollectorPaths`) that a collector token may call. |
| `internal/webui` | Serves the built frontend embedded in the binary. |
| `web/` | React, TypeScript, Vite, Tailwind, TanStack Query. `web/src/pages/` has one directory per screen group (`today`, `members`, `meetings`, `review`, `practice`, `work`, `state`, `prep`, `feedback`, `reflect`, `settings`, `accuracy`); `web/src/app/` is the shell, navigation and the record sheet; `web/src/shared/` holds the API client and shared UI; `web/src/witems/` is the Witems remote ([section 6](#6-optional-host-app-mode-witems)). |
| `internal/config` | Reads `CHIRON_*` environment variables over working defaults. |
| `internal/witems` | The Witems app mode: auth guard, app files, status. Not used in standalone mode. |

---

## 3. Data flow

### 3.1 The main loop: records to evidence to understanding

The lead writes a meeting note or an observation. Nothing the lead writes is used as evidence by itself. The note is pseudonymized, a model proposes candidates, and the lead decides what becomes evidence.

```mermaid
flowchart TD
    A[Lead writes a meeting note,<br/>an observation, or a rehearsal result] --> B[aisend.Send<br/>single entry point]
    B --> C{pseudonymize + leak check<br/>on inputs and on final prompt}
    C -- unregistered name candidate --> H[HOLD: nothing is sent<br/>lead registers the name or marks it as not a name]
    C -- identifier or dictionary left --> X[BLOCK: nothing is sent]
    C -- clean --> D[claude CLI / gateway]
    D --> E[reply is parsed strictly:<br/>extract.Parse]
    E --> F[restore pseudonyms,<br/>re-check each quote against the original text]
    F --> G[evidence_candidates<br/>state = pending]
    G --> I{lead decides}
    I -- approve / edit --> J[evidence]
    I -- discard --> K[discarded: counts nowhere]
    J --> L[persona: hypothesis confidence<br/>per axis]
    J --> M[prep: next 1:1 questions]
    J --> N[rehearse: evidence-only teammate agent]
    J --> O[feedbackdraft: approved evidence only]
    P[state checks the lead confirms] --> Q[statetrack timeline]
    P --> R[signals]
    L --> R
    J --> R
```

Step by step:

1. **Input.** Meeting note, free observation, a rehearsal's actual result, or text from the Slack collector. Inputs are raw text and may contain real names.
2. **`aisend.Send`.** The caller passes raw inputs and a `Build` function. `Send` loads the pseudonym dictionary (fresh for each call, so a name registered from the hold dialog applies on retry), pseudonymizes each input, hands the pseudonymized texts to `Build`, runs the leak check again on the final outbound text, and only then calls the model. If anything is wrong it returns a `HoldError` (an unregistered name candidate remains) or a `BlockedError` (an identifier or a dictionary surface is still in the text, or the dictionary is unusable). In both cases nothing leaves the machine, and the attempt is logged.
3. **Parse.** The reply must match the contract (strict JSON; `internal/llmjson` copes with fences and prose around it). Anything outside the contract is dropped with a recorded reason, not repaired.
4. **Restore and re-check.** Pseudonym tokens in the reply are turned back into names. Each candidate's quote is aligned back to the original text; a quote that is not part of the original is dropped. Unknown or damaged tokens mark the candidate "needs checking".
5. **Candidates.** Stored in `evidence_candidates` with `state = pending`, plus a sensitivity flag list. Content in sensitive categories (health, family, religion, politics, sex life, union, criminal record) is only flagged, and the prompt tells the model not to write a hypothesis statement for it.
6. **Decision.** The lead approves, edits or discards. **Only approved candidates become `evidence` rows**, and only evidence feeds confidence, scenarios, the rehearsal persona, feedback drafts and signals. `TestUnapprovedCandidatesUnused` pins this.
7. **Derived values.** Confidence is recomputed from evidence on every change. Axes are shown as one of `unknown`, `low`, `medium`, `high` or `conflict`; the numeric sums behind them are not shown on screen, so they cannot be read as scores. Hypotheses carry a polarity, `strength` or `caution`, and both are held to the same behaviour-only rule.

State axes (stress, motivation, energy, engagement) follow a different, shorter path. They are not hypotheses and have no confidence. The lead records a level from 1 to 5 together with a one-line observed basis, or confirms a *state candidate* that the model proposed (axis and quote, level empty unless the text itself states one). Unconfirmed candidates, excluded checks and overwritten original values never reach graphs, signals or allocation (`TestUnconfirmedStateUnused`).

### 3.2 Everything that goes to the model

Every feature that calls the model uses the same entry point.

```
meetings ─┐
rehearse ─┤
slackpull ┼──► aisend.Send ──► pseudo (dictionary, auto-removal, leak check)
judgecheck┤         │                         │ hold / block: nothing sent
cxfeedback┤         │                         ▼
feedbackdraft ┘     │                    ai_calls row (what was or was not sent)
                    ▼
        llm.MessagesRequest ──► claudecli.Client (standalone)
                           └──► llm.ClaudeGatewayClient (Witems mode)
```

- The dictionary gives every teammate a fixed token (`⟦P1⟧`, `⟦P2⟧`, numbered in registration order) and registers the display name automatically (for a Korean full name also the given name without the surname; for a Latin name each word). The lead adds other spellings, aliases and initials, and registers organization, team, project, customer and place names and the lead's own name (`⟦ME⟧`). Longer spellings are replaced first. Korean particles after a name are handled and kept after the token.
- Unregistered name-like text (Korean 2 to 3 syllables with an honorific, capitalized English names, `@handles`) causes a hold, not a send.
- Limits are real: pseudonymization removes names and identifiers, not context. Someone may still be recognizable from a description such as "the only iOS developer on the team". Name detection is heuristic. The UI says so; keep this in mind when changing `internal/pseudo`.
- The log row in `ai_calls` stores the pseudonymized text and reply, the kinds of findings and the purpose. It never stores the real names.
- The row of a send is written before the text goes out (`pending`) and updated with the result (`ok` or `failed`). If that write fails, nothing is sent. A `pending` row left by a run that stopped mid-send becomes `interrupted` at the next start and shows as "Result unknown (interrupted)": it may have been sent.

### 3.3 Slack collector flow

```mermaid
sequenceDiagram
    participant S as Slack
    participant C as Collector on the lead's Mac<br/>(chiron collect slack)
    participant H as chiron server<br/>(127.0.0.1 or host app)
    participant P as aisend / pseudo
    participant M as Claude

    Note over C: launchd job 1: hourly collection<br/>launchd job 2: every 5 minutes, asks chiron only<br/>"is a fetch-now request pending?"
    C->>H: GET /v1/collect/slack/targets (Bearer collector token)
    H-->>C: members with a Slack user id, switched on, and due
    C->>S: search.messages, users.info (lead's own token)
    S-->>C: messages
    Note over C: drop DMs, group DMs, bot messages;<br/>split into parts under 900 KB
    C->>H: POST /v1/collect/slack/messages
    Note over H: filters DMs again by channel id,<br/>checks period and shape,<br/>skips (member, channel id, ts) seen before,<br/>stores the text
    H->>P: after the last part, new messages
    P->>M: pseudonymized text only (unregistered name: held, not sent)
    M-->>H: candidates ('said', grade G2 or lower, no state candidates)
    Note over H: evidence_candidates (source slack, pending)<br/>nothing is evidence until the lead approves
```

Properties that the code enforces:

- **The Slack token never leaves the Mac.** It is read from `--slack-token-file PATH` (a file holding only the `xoxp-` user token; refused unless mode `0600`), else `CHIRON_SLACK_TOKEN` (for one-off runs; it is not passed to launchd), else a Slack client configuration file given with `--slack-config`. chiron the server never receives or stores it.
- **Collector token.** Created in the settings screen, shown once, stored only as a SHA-256 hash in `collector_tokens`. A new token revokes the old one. It is accepted only on the paths in `handlers.CollectorPaths` and nowhere else; in the Witems mode the guard enforces the same list (`TestGuardCollectorToken`, `TestCollectorPathsMounted`).
- **Scope.** Only messages written by the designated teammate in channels the lead is in, only for teammates with a Slack user id, only when the lead has switched Slack collection on (default off).
- **No AI reads Slack.** The model sees only pseudonymized text through `aisend`, like every other record. `TestOnlyAisendReachesTheModel` makes `collector` and `slackpull` unable to import the model packages.
- **Fetch now.** The lead can ask for an immediate fetch. The standalone server then starts the collector's short check job; otherwise the five-minute job picks the request up. If there is no request the check does not call Slack.
- **Optional people directory** (separate switch, default off; turning it off deletes what was received). Once a day the collector uploads the workspace member list (no bots, deleted users or guests) and, per person, how often the lead and that person @-mentioned each other in the last 90 days. Only counts are uploaded, never message text. They are used only as suggestions in the add-teammate panel. `slack_people` and `slack_mentions` are a cache replaced on every upload and are not part of exports.
- **CX feedback** (separate, off by default): the same collector reads the designated CX channels with `conversations.history` and the merged-PR metadata of the designated repositories. The GitHub token stays on the Mac too (`CHIRON_GITHUB_TOKEN`, else the file `github-token` in the data folder, else `--github-token-file`). Candidates for feature and kind go through `aisend`; the lead confirms them.
- **Code host lists** (031): when the lead presses Read list on Connections, `GET /v1/collect/activity/targets` carries `catalog` hosts; the collector reads, with that host's token on the Mac, the owners (organizations, groups, workspaces, Data Center projects), repository paths and member accounts (ID, handle, display name) and uploads one host at a time to `POST /v1/collect/activity/catalog` (limits `store.CatalogMax*`, then `truncated`). A failing host uploads only its error code (`<kind>_auth`, `<kind>_rate_limited`, `<kind>_error`) and the server keeps the last list. No e-mails, descriptions, PRs or issues are read.

The standalone server and the collector are on the same Mac; in the Witems mode the collector uploads to the host's address instead. The collector's own settings (server address and collector token) are in `collector.json` (mode `0600`) in the data folder, created by `chiron collect slack --setup`.

### 3.4 What reaches the screens

| Output | Computed by | Notes |
|---|---|---|
| Axis cards, hypotheses | `persona` over approved evidence | Level words only; counts of strengths and cautions are shown side by side. |
| Next 1:1 questions | `persona.SelectScenarios` over the question bank (`scenarios`, seeded by `002_question_bank.sql`) | At most three questions and two observation tasks per meeting, at most one on a sensitive axis; prefers axes that are unknown, in conflict, stale or backed only by things said; recently asked or declined questions are skipped for a while. Each question shows why it was chosen. |
| Today, signals | `signals` fed by `store` (`signals_input*.go`, `state_signals.go`) | Recomputed when data changes and once a day (`RunDaily`). |
| State timeline | `statetrack` | Intervention pages show before and after side by side without causal wording. |
| Allocation | `forecast` through `work` | Dates and reasons per member in name order. |
| Reflection page (`/v1/reflect`) | `store/reflect.go` | A list for the lead about their own management habits; no comparison between people. |

---

## 4. Storage

### 4.1 Data folder

Default location (`config.DefaultDataDir`):

- macOS: `~/Library/Application Support/Chiron`
- elsewhere: `$XDG_DATA_HOME/chiron` when it is an absolute path, else `~/.local/share/chiron`

Override with `--data-dir` or `CHIRON_DATA_DIR`. The folder is created with mode `0700`, and `chiron.db` is set to `0600`.

Contents:

| Path | What |
|---|---|
| `chiron.db` (+ the SQLite `-wal` and `-shm` files) | All application data. |
| `tmp/` | Per-call temp directories for the Claude CLI. |
| `collector.json` | Collector connection settings (`0600`), only if the collector is set up. |
| `github-token` | Optional read-only GitHub token file for CX feedback (`0600` expected). |
| `gitlab-token`, `bitbucket-token` | Optional code host token files for activity (027, `0600` required; else `gh`/`glab` login reuse for GitHub/GitLab). |
| `collector.log` | Written next to `collector.json` by the launchd jobs. |

The database is plain SQLite protected by file permissions only; it is not encrypted. Exports say so in a warning.

### 4.2 Schema and migrations

- `migrations/*.sql` are embedded and applied by `store.Migrate` in name order at startup. Each file runs in its own transaction together with its row in `schema_migrations`, so a failed file leaves no partial state. File numbers have gaps; only the order of names matters.
- A file whose first line is `-- chiron:foreign_keys=off` runs with foreign keys disabled (SQLite's table-rebuild procedure for changing a constraint) and the whole database is checked with `PRAGMA foreign_key_check` afterwards.
- `001_init.sql` creates the base tables and seeds the six trait axes (`intake`, `blocked`, `feedback`, `motivation_drivers`, `stress_signs`, `channel`) and four state axes (`st_stress`, `st_motivation`, `st_energy`, `st_engagement`).
- The seeds (axes, and the question bank of `002_question_bank.sql`) are written in Korean. After the migrations, `store.Migrate` puts every seeded field that still holds the other language's seed text into the current `CHIRON_LANG` (`internal/store/seed_text.go`); a label or question the user edited is left as written (`TestSeedTextFollowsLanguage`).

Table groups:

| Group | Tables |
|---|---|
| People and vocabulary | `members`, `axes`, `scenarios` (question bank and per-member questions), `pseudonym_entries` |
| Evidence | `evidence`, `evidence_candidates`, `hypotheses`, `hypothesis_evidence`, `axis_weights` |
| Meetings and preparation | `meetings`, `meeting_items` |
| Rehearsal | `rehearsals`, `rehearsal_branches`, `rehearsal_turns` |
| Work and allocation | `work_types`, `work_items`, `work_interruptions`, `forecasts`, `estimate_reviews` |
| State and interventions | `state_checks`, `state_candidates`, `interventions` |
| Signals and settings | `signals`, `signal_rules`, `settings`, `tuning_log` |
| AI log | `ai_calls` |
| Slack | `slack_pulls`, `slack_messages`, `slack_people`, `slack_mentions`, `collector_tokens` |
| Judgment check | `judgment_checks`, `judgment_findings` |
| CX feedback | `cx_features`, `cx_prs`, `cx_pr_authors`, `cx_feedback` |

Every table that holds something about a teammate references `members(id)` with `ON DELETE CASCADE`. That is what makes deletion complete, so any new member-scoped table must do the same.

### 4.3 Retention

Constants live in `internal/store/retention.go`.

- **Send log (`ai_calls`): 90 days.** Rows older than 90 days are deleted. The log holds the pseudonymized text that was sent and the reply, never real names.
- **Original meeting text:** the setting `retention.raw_note` is `keep` (the default) or `purge_90d`. With `purge_90d`, the free note of a meeting is removed 90 days after its last approval once no candidate is pending. A meeting with no approved candidate is kept.
- **Slack message text** follows the same setting: with `purge_90d` the text of a fetch is removed 90 days after it started, provided none of its candidates is pending (quotes copied into judgment findings go with it). The row with channel id and timestamp stays so the message is not fetched again.
- **CX channel text** follows the same setting: with `purge_90d` the text is cleared 90 days after the lead confirms it, while the link and the confirmed result remain.
- **Archived teammates:** a teammate can be archived when you no longer work together. chiron asks whether to delete them after 30 days, and again every 30 days. It never deletes by itself.
- **Maintenance runs** at startup and every 24 hours (`RunDaily`), together with the signal refresh. Changing the retention setting applies it immediately and is written to `tuning_log`.

### 4.4 Deleting a teammate

`purgeMember` in `internal/store/data_delete.go` does the following in one transaction:

1. The `members` row is deleted; `ON DELETE CASCADE` removes everything recorded about that teammate (evidence, hypotheses, meetings, rehearsals, work, state checks, interventions, Slack pulls and messages, judgments, and so on).
2. `ai_calls` rows are deleted when they belong to the member, or when their sent text, reply or leak-check data contain any of the teammate's pseudonym tokens. This also catches rows that carry the token without a `member_id`.
3. The member's pseudonym entries are deleted, and `tuning_log` lines that name the member.
4. The member's row in the Slack people directory and mention counts is deleted, and the member's GitHub login is removed from `cx_pr_authors`. Pull requests, features and CX messages are team-level and remain.
5. The "ask again later" setting for archived teammates is cleaned.

Afterwards `PRAGMA secure_delete` is on for that connection and the file is compacted (`wal_checkpoint(TRUNCATE)`, `VACUUM`, `wal_checkpoint(TRUNCATE)`) so deleted text does not linger in free pages or the write-ahead log. `TestDeletedMemberLeavesNoString` creates a teammate, runs records through the system, deletes them and searches the database file for any remaining string.

`ResetAll` (settings, data) drops every table, runs the migrations again and compacts the file.

### 4.5 Export

- JSON, format `chiron.export.v1`: every table except migration bookkeeping and the Slack directory and mention counts, or every row about one member. Member tables are discovered from the schema, so tables added by later migrations are included without changing export code. The pseudonym dictionary and the overwrite history of state checks are included.
- Markdown per teammate: axes, hypotheses, evidence, meetings, rehearsals, work, state, Slack messages.
- Both carry a plain-text warning that the file holds unencrypted notes about a person and must not be used for evaluation, ranking, discipline or pay decisions (`TestExportWarns`).

---

## 5. Principles and how they are enforced

### 5.1 The rules

1. **No ranking, scores or labels for people.** No screen, API field or sort order compares teammates. Lists are in name order or in time order. There is no personality-type label field.
2. **No automatic emotion judgement.** Nothing infers emotion from text, voice or face. State levels are set by the lead. The model may propose an axis and a quote, and the level only when the text itself states one. Emotional assessments the lead wrote in a note ("seems burnt out") are not raised as state candidates; a state candidate comes from the teammate's own words or from facts the lead observed (counts, times, things said).
3. **Strengths and cautions alike are observed behaviour with an evidence grade.** Each trait axis can hold both polarities. Both are written as what was seen or heard ("did not share progress until two days before the deadline, twice"), never as character ("lazy", "diligent"), emotion, or a diagnosis. Such words are removed from model output for both polarities. A teammate's explanation or an external cause ("the deadline moved") is context of that work item and is not stored as a caution. When a behaviour with an explanation next to it in the note is suggested as a caution, the parser attaches that explanation to the candidate's situation (a sensitive one only as "an explanation was given"); work the lead approved or directed is dropped as a caution; a G1 quote that states a habit without a time or count is flagged as the lead's interpretation (`internal/extract/explanation.go`). English model output is rewritten to they/them when it guesses a gender (`i18n.NeutralPronouns`). Hypotheses and judgments that the lead writes themselves are not blocked; only the "is a kind of person" form gets the same warning marker, and what a person writes is that person's responsibility.
4. **The model only proposes.** Candidates are not evidence until approved. Judgments are hypotheses, not evidence. Confidence is computed by rules from approved evidence, never rated by the model.
5. **Everything sent to a model is pseudonymized, and nothing is sent when a recognised name candidate is not in the dictionary.** (Recognised: a Korean or English name with an honorific, or a capitalized first and last name; a single capitalized word is not, so names outside the team go into the dictionary by hand.)
6. **Causes are not read into changes.** The timeline and intervention screens put records side by side and use no wording that implies effect.
7. **Allocation uses ranges, not rankings.** The result is a 50% and a 90% date per member with reasons, in name order. State information only widens a range; it does not move the center.

### 5.2 One narrow exception for a single teammate's page

On the page of one teammate, chiron can show the share of positive and negative confirmed CX feedback on features that person built, and its monthly trend. Every figure comes with its sample size and links to the messages and PRs, and below a minimum sample (default 10, adjustable down to 3) it shows "not enough to judge" instead of a number. There is no table that compares teammates, no sum into a score, and no API that returns several people's results at once. `TestCXPersonalResultScope` pins this scope.

### 5.3 Where the rules are enforced

`internal/principles/checklist_test.go` is a pre-release checklist written as tests. Each test checks the running router, the source tree, or the existence of the guard test that covers the rule (`requireTest` fails if a guard test is deleted).

| Rule | Test |
|---|---|
| No ranking, score, sort or compare routes or keys | `TestNoRankingOrScore` |
| Reflection page: no ranking or comparison | `TestReflectHasNoRankingOrComparison` |
| Mention counts appear only in the suggestion response and panel | `TestSuggestionCountsStayOnSuggestions` |
| No label or emotion output from extraction or the rehearsal agent | `TestNoLabelOrEmotionOutput` |
| Cautions are behaviour only; the teammate's explanations are not cautions | `TestCautionsAreBehaviourOnly` |
| A caution keeps the explanation written next to it; approved or directed work is not a caution | `TestExplanationContextFromCritiqueRecords` |
| Unapproved candidates are not used anywhere | `TestUnapprovedCandidatesUnused` |
| Single send entry point | `TestSingleSendEntryPoint` |
| Deleted teammate leaves no string in the database | `TestDeletedMemberLeavesNoString` |
| The principles text is shown at first run, allocation and rehearsal | `TestPrinciplesTextShown` |
| Unconfirmed state candidates, excluded checks and overwritten values are unused | `TestUnconfirmedStateUnused` |
| Lead's emotional assessment is not a state candidate | `TestEmotionAssessmentNotStateCandidate` |
| A state level exists only if the quote states it | `TestStatedLevelOnlyFromQuote` |
| No causal wording on intervention and timeline screens | `TestNoCausalWording` |
| State link widens sigma only | `TestStateLinkWidensSigmaOnly` |
| Export carries the warning | `TestExportWarns` |
| Only Slack is collected from work systems (plus CX channels and PR metadata when on); off by default | `TestWorkSystemCollectionOnlySlack` |
| CX result scope | `TestCXPersonalResultScope` |
| Every feedback-draft sentence cites approved evidence | `TestFeedbackDraftSentencesCiteApprovedEvidence` |

Other guard tests outside that package:

| Guarantee | Test |
|---|---|
| Only `aisend` (and a short allow-list that does not generate) can import the model-client packages | `TestOnlyAisendReachesTheModel` in `internal/aisend` |
| The collector calls only the allow-listed Slack methods; `conversations.history` needs a designated channel | `TestSlackMethodAllowlist` in `internal/collector` |
| The collector can reach only two GitHub paths | `TestGitHubPathAllowlist` in `internal/collector` |
| The code host list (031) reads only names, paths and member accounts through its own allow-listed paths | `TestCodeHostCatalogAllowlists`, `TestCodeHostCatalog` in `internal/collector` |
| A collector token opens only the collector paths in the Witems mode | `TestGuardCollectorToken` in `internal/witems` |
| The collector routes mounted by the server equal `handlers.CollectorPaths` | `TestCollectorPathsMounted` in `internal/http` |

### 5.4 Relationship to USE-POLICY.md

[USE-POLICY.md](../USE-POLICY.md) is a commitment by the person who uses chiron, not a license term, and it cannot be enforced by code. The code and the policy overlap like this:

- **Enforced by code**: no ranking, scores, labels or personality-type fields; no emotion judgement from text; strengths and cautions limited to observed behaviour in model output; a single, pseudonymizing path to the model; no unapproved candidate used as evidence; the narrow set of collection paths; complete deletion of a teammate; the CX scope above.
- **Not enforceable by code, and left to the user**: not using chiron for performance reviews, discipline, pay, promotion or hiring decisions; not using the records against a teammate or passing them on; checking that reading work chat with your own Slack token is allowed by your employer's information-security policy; deciding what to write in free text (a judgment that the lead writes themselves is not blocked, only marked); deciding whether to tell teammates that notes are kept.

If you extend chiron, treat the second list as the reason the first list must stay strict: the product should make the policy easy to keep and the opposite hard to do by accident.

---

## 6. Optional host app mode (Witems)

chiron can also run as an app inside a host shell called Witems. This mode is **off by default**. It is enabled with `CHIRON_MODE=witems`, and the host shell itself is not part of this repository and is not public. Most contributors never need this mode; it is described so that its code is understandable.

| | Standalone (default) | Witems app mode |
|---|---|---|
| Process | `chiron` binary on `127.0.0.1` | container, listens on `CHIRON_LISTEN` (default `0.0.0.0:8080`) |
| Access control | `localOnly` middleware, no login | `witems.Guard`: the `WITEMS_SESSION` cookie is verified against the host's auth service, and only the configured owner user passes |
| UI | embedded web app (`internal/webui`) | Module Federation remote (`internal/witems/dist`, built from `web/src/witems/`) mounted by the shell |
| AI | local `claude` CLI | the host's Claude gateway (`llm.ClaudeGatewayClient`) |
| Data | `chiron.db` in the data folder | the same SQLite layout in the container volume; not synchronized with a standalone copy |
| Slack collector | uploads to `127.0.0.1` | uploads to the host address with the collector token |

Required settings (`config.Witems.Validate` lists the first missing one): `CHIRON_MODE=witems`, `AUTH_SERVICE_URL`, `CHIRON_OWNER_USER_ID`, `CHIRON_WITEMS_ORIGIN`, `CLAUDE_GATEWAY_URL`, `WITEMS_INTERNAL_TOKEN`. Optional: `CHIRON_LISTEN`, and `WITEMS_APP_NAME` (sent to the gateway to select an account profile).

Notes:

- There is still exactly one user in this mode. The guard does not accept internal tokens from other services, so no other service can write teammate notes into chiron.
- The only token-authenticated, cookie-less requests accepted by the guard are the collector paths. A request carrying a browser `Origin` on those paths is refused.
- `make witems-web` builds the remote and then fails if the build contains stray CSS files or design-token declarations that the host shell owns. `scripts/witems-local/` contains helper scripts to try the mode against a local fake of the host auth service.
- The principles, the pseudonymizing entry point and the deletion behaviour are identical in both modes; there is no code path in the Witems mode that skips `aisend`.

---

## 7. Extending and testing

### 7.1 Running the tests

```bash
make test
```

This runs, in order:

1. `go vet ./...`
2. `go test ./...`
3. in `web/`: `npm run typecheck`, `npm run lint`, `npm test` (Vitest)

The Go suite does not need Node, the frontend build, or a Claude login; it runs with an empty `internal/webui/dist`. The frontend uses the design packages `@forgen-team/*` (versions in `web/package.json`); `npm ci` in `web/` installs them before the frontend half of `make test` and `make build`. `go test ./...` alone is a complete check of the server side. The Go version is given in `go.mod`.

Useful targets: `make build` (universal macOS binary in `dist/`), `make linux`, `make witems-web`, `make run` (`go run ./cmd/chiron`).

### 7.2 Fake AI for end-to-end runs

`cmd/chiron/fakeai_on.go` is compiled only with the build tag `chiron_fakeai` and is used only when `CHIRON_FAKE_AI=1` is also set. It replaces the generation client with a deterministic fake that answers by the contract named in the system prompt (rehearsal branches, practice reply, coach comments, judgment check, feedback draft, and extraction by default). Its extraction answer includes one real quote and one made-up quote, so the server's validation path is exercised. `make build` never includes it (`fakeai_off.go` is the default).

```bash
go build -tags chiron_fakeai -o /tmp/chiron-fake ./cmd/chiron
CHIRON_FAKE_AI=1 CHIRON_DATA_DIR=$(mktemp -d) /tmp/chiron-fake --no-browser
```

The fake sits behind `aisend` like the real client, so pseudonymization and the hold/block logic are still in the path.

### 7.3 Configuration reference

Environment variables read by `internal/config`:

| Variable | Meaning | Default |
|---|---|---|
| `CHIRON_PORT` | port (also `--port`) | 4720, then a free port |
| `CHIRON_DATA_DIR` | data folder (also `--data-dir`) | see 4.1 |
| `CHIRON_OPEN_BROWSER` | `false` disables opening the browser (also `--no-browser`) | `true` |
| `CHIRON_CLAUDE_BIN` | path of the `claude` executable | auto-detect |
| `CHIRON_MODEL` | model for extraction and the persona agent | `sonnet` |
| `CHIRON_FAST_MODEL` | model for short calls | `haiku` |
| `CHIRON_CONCURRENCY` | parallel CLI processes | 2 |
| `CHIRON_DAILY_CALL_LIMIT` | daily cap on CLI calls, 0 = off | 0 |
| `CHIRON_MODE` | `witems` for the host app mode | unset |
| `CHIRON_DEV_FRAME_ANCESTORS` | test harness only: `1` with `--demo` lets pages on localhost frame the app (to measure phone widths); ignored without `--demo`, in the `witems` mode and on a non-loopback bind | unset |

Collector: `CHIRON_SLACK_TOKEN`, `CHIRON_GITHUB_TOKEN`, `CHIRON_GITLAB_TOKEN`, `CHIRON_BITBUCKET_TOKEN`, `CHIRON_JIRA_TOKEN`; flags `--setup`, `--check`, `--install-agent`, `--uninstall-agent`, `--config`, `--slack-token-file`, `--slack-config`, `--github-token-file`, `--gitlab-token-file`, `--bitbucket-token-file`, `--jira-token-file` (run `chiron collect slack` with bad flags to print the usage). Other flag: `--version`.

### 7.4 Where to add things

**A new kind of evidence source** (something like "meeting", "slack", "rehearsal outcome"):

1. Add a source-kind constant next to `SourceMeeting` and `SourceRehearsalOutcome` in `internal/store/candidates.go` (or beside the new flow, as `slackpull` and `judgecheck` do) and store candidates with `ReplaceSourceCandidates`. `evidence.source_kind` and `evidence_candidates.source_kind` are free text without a CHECK constraint.
2. Build the flow as a service with a `Sender` interface that `*aisend.Sender` satisfies. Use `aisend.Send` with an existing `Purpose`, or add one in `internal/aisend/send.go` (the list there is closed on purpose; `Purpose.valid` rejects unknown ones). Reuse `extract.BuildPrompt` and `extract.Parse` if the output is evidence candidates.
3. Restore pseudonyms and re-check quotes against the original text, as `internal/meetings` does. Decide the highest grade the source can honestly claim and restrict it (Slack text is "said", G2 or lower).
4. If the source stores raw text, tie it to the retention setting in `retention.go` and make sure the table references `members(id) ON DELETE CASCADE`.
5. Mount routes in `internal/http` (a `routes_*.go` file and a handler under `internal/http/handlers`), wire the service in `buildDeps` in `cmd/chiron/main.go`, and add a screen in `web/src/pages/`.
6. Add tests, and extend `TestWorkSystemCollectionOnlySlack` or add a principles test if the source reads from a new system. A new collection path from a work system is a change to the product's promises; it needs a matching change to `USE-POLICY.md`.

**A new axis:**

- Trait and state axes are rows of `axes`. Add them with a new migration (`INSERT INTO axes`) rather than editing `001_init.sql`. Keys prefixed `custom_` are meant for axes the lead adds; built-in axes can carry extra example lines for the extraction prompt in `extract.AxisExamples`.
- A trait axis needs question-bank rows in `scenarios` (see the pattern in `002_question_bank.sql`) so that 1:1 preparation can pick questions for it, and labels in `web/src/pages/*/labels.ts`.
- A state axis (`st_*`) has `scale_low`, `scale_high` and `bad_direction`; state rules in `internal/signals` read these axes.
- Keep new axis descriptions to observed behaviour. They are included in prompts, and they are what the forbidden-word checks assume.

**A new signal rule:**

1. Add a `RuleKey` constant and put it in `AllRules` in `internal/signals/signals.go`; add default thresholds and validation in `internal/signals/config.go`.
2. Implement the rule as a pure function over the plain inputs (`rules_work.go`, `rules_trait.go` or `rules_state.go`). It must return the records it came from as basis lines, and must not produce a score or an order that reads as priority. Title, basis lines and next step are `i18n.Msg` values (`screen.signal.*` keys in both catalogs): `signals.basis` stores the keys and args, and the home renders them in the current language (`TestSignalBasisReadsInCurrentLanguage`).
3. Provide any new input from `internal/store` (`signals_input*.go`, `state_signals.go`, `signals_store.go`) and show the rule in the settings screen (`web/src/pages/settings/criteria/rules.ts`, `web/src/pages/prep/labels.ts`).
4. Add rule tests in `internal/signals/rules_test.go`. A per-member override must require a reason.

**A new model contract:**

Define a contract version string (`chiron.<name>.v1`), a system prompt, a strict parser that drops anything that does not match, and server-side checks of every reference the model returns (ids, quotes, enums). The model must only point at things the server sent; links, ids and quotes come from the server. Look at `internal/feedbackdraft`, `internal/judgecheck` and `internal/cxfeedback` for the pattern, and add the new contract to `fakeai_on.go` so end-to-end runs work without a Claude login.

**A new migration:**

Add `migrations/NNN_name.sql` with the next number. Prefer additive changes (tables, columns, indexes). To change a constraint, use the `-- chiron:foreign_keys=off` first-line marker and follow `013_slack_message_key.sql`. Remember the export is schema-driven and deletion relies on `ON DELETE CASCADE`.

**Frontend:**

Screens live in `web/src/pages/<group>/`, API access in `web/src/shared/api/`. Tests sit in `__tests__` directories next to the code. The principles tests also read the frontend sources, so the same banned words and structures apply to UI code.

### 7.5 Checklist before opening a change

- `go vet ./... && go test ./...` passes; if you touched `web/`, the frontend checks pass too.
- Nothing outside `internal/aisend` imports `internal/llm`, `internal/claudecli` or `internal/clicore` (the boundary test will tell you).
- Every new table that holds something about a teammate cascades from `members`.
- No new screen, API field, sort order or export column ranks, scores, labels or compares teammates.
- New model output is validated on the server and never written as evidence without the lead's approval.
