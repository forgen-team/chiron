# Changelog

All notable changes to chiron are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the `v*` tags. chiron is pre-1.0: anything may change between minor versions.

## 0.4.6 — 2026-12-08

### Fixed
- When a row leaves a list (archive, delete, skip, remove or clear), keyboard focus moves to the next row, then the previous row, then the list heading, instead of falling to the page body. When the row stays and only its ⋯ menu goes away, focus moves to the row's remaining control.

## 0.4.5 — 2026-12-08

### Fixed
- Pseudonymization no longer links a name that was matched across two words (the space between them was ignored), and no longer reads a word + 하다 (for example 추산하는) as a family name plus a given name. When a match sits in the middle of a word, it is held for review instead of being linked.
- Joins saved before 0.4.4 that are really a word + particle (or that span two words) no longer show the "same person" banner and no longer hold back approval.

## 0.4.4 — 2026-12-08

### Fixed
- Pseudonymization no longer reads a word followed by a particle (for example 전송 + 이) as a family name plus a registered given name, so such words are no longer replaced or flagged as the same person. A title or a name-only particle after the name still links it as before.

## 0.4.3 — 2026-12-08

### Fixed
- In a partial outage (only some requests failing), each recovery no longer refetches the data, so requests stop repeating without end.
- Teammate activity says "Can't see" instead of "Not read" for what chiron cannot see.

## 0.4.2 — 2026-12-07

### Fixed
- Connections: a failed read no longer erases "Last read". The badge says "Couldn't read" and shows the last good read time (migration 033 keeps each source's last read time).
- Failed rows show the reason and the next step for each error code (token file, rate limit, scope not visible, host error, collector error).
- Out-of-scope lines read "Never read: …", so they no longer look like the "Not read yet" status.
- Jumping to a scope field keeps the title clear of the sticky header and focuses the first input.
- While the server is unreachable, every source row shows "Unknown" instead of cached state.
- Code host marks are GH · GL · BB.
- The collector reports every failed code host, not only the first. It sends this only to servers that accept it.

## 0.4.1 — 2026-12-07

- Moved to forgen-team; install with `brew install forgen-team/tap/chiron`.

## 0.4.0 — 2026-12-07

### Added
- Demo team: `chiron --demo` and a quick start in the README.
- How to make the Slack user token (`xoxp-…`) step by step — in the README, the Connections › Slack import setup guide and `chiron collect slack --help`.
- Screenshots of the demo team in the README.
- Calendar link (read-only): 1:1 events from Google Calendar prompt you to prepare and to write notes.
- "Reflect on my management": a page for the lead about their own management, a one-line summary on Today, and hypothesis criteria in settings.
- Feedback writing helper: SBI drafts (strengths and improvements) built only from approved evidence.
- CX feedback board and, on a teammate's page, "feedback on features they built" — with sample sizes, links to the original feedback, and "not enough data" instead of a number when the sample is small.
- Strengths and points to watch for every trait, written only from observed behaviour and evidence.
- Add teammates by searching Slack users, with suggestions from who you talk to most.
- Slack "fetch now": a request, a five-minute check by the collector, immediate wake-up in the standalone app, and progress.
- Start dates per item in allocation plans.
- Accept "unknown" as a state candidate, and undo it.
- Undo toasts for deleting work records, pseudonym entries and 1:1 questions.
- English and Korean: the CLI, API errors, server-rendered text and every screen are in English by default (`CHIRON_LANG=ko` for Korean), from one web text dictionary in both languages.
- AI output language setting; English banned-word lists and principle tests (both languages are always checked); pseudonymization tests with English names.
- Architecture overview: `docs/ARCHITECTURE.md`.

### Changed
- Information architecture redesigned around people and channels: four top tabs (This week, 1:1, Promises, Connections), a team list on the left, and five tabs on a teammate's page (Person, 1:1, Activity, Promises, Growth record). You prepare, run and record a 1:1 from the teammate's 1:1 tab, and Back returns to the screen you came from.
- Connections is one screen for Slack, Google Calendar, code hosts (GitHub, GitLab, Bitbucket) and Jira: what each reads, its status, and the collector token. A small mark shows where each item came from (Slack, Jira, GitHub), and a "Why" line lists its originals (date, channel and a link to the Slack message).
- Evidence extraction quality: the closest trait is chosen, "no hypothesis" is told apart, emotional judgements and the teammate's own explanations are left out, strengths and points to watch are balanced.
- Deleting a teammate is easier: from the list row menu, a plain confirmation and undo; pending deletions are hidden in every tab.
- The UI moved to the shared design packages (tokens, Tailwind preset, components, app frame, command palette).
- The default build has no build tags: the optional host app mode and an internal-only Slack token source are compiled only with tags. The public collector reads the Slack token from `--slack-token-file` or `CHIRON_SLACK_TOKEN`.
- API: the `ai.call_failed` error (`LLM_FAILED`, 502) no longer carries `params.code`, and its text no longer ends with the internal code (`claude_error` …); the code is written to the server log only.
- `chiron --help` lists the `collect slack` subcommand, and `chiron help` shows the same help with exit code 0 (so does `chiron collect slack --help`).
- A build without a release tag reports `dev+<commit>` from `--version` instead of a bare commit hash.
- The start-up log prints one line for applied database migrations instead of one line per file.
- The use policy is split by language: `USE-POLICY.md` (English) and `USE-POLICY.ko.md` (Korean).
- The `collect slack --setup` prompt no longer mentions a host app address; it shows the standalone address only.

### Fixed
- The pseudonymization hold notice also appears while reviewing candidates, and the hold survives a reload.
- Adding a teammate stores the person, aliases and Slack ID in one transaction.
- "Days since" counts local calendar days.
- Leaving a 1:1 with unsaved answers asks first, including in-app navigation.
- Short English names in the pseudonym dictionary are also matched in lower case and included in the missing-name check.
- Feedback drafts no longer create a 1:1 on their own when there is none; inserting into a new 1:1 prep is a separate action.

## 0.3.1 — 2026-11-27

### Changed
- Pages share common UI components instead of page-specific copies.

## 0.3.0 — 2026-11-27

### Changed
- All pages (Today, Members, 1:1 prep and notes, rehearsal, allocation, state and settings) moved to the shared design system.

## 0.2.0 — 2026-11-26

### Added
- Slack collector on the lead's Mac: reads a teammate's messages from channels the lead is in, with the lead's own token, and uploads them with a revocable collector token. No AI reads Slack; text is pseudonymized before any AI call.

## 0.1.4 — 2026-11-26

### Added
- "My judgement" records and judgement checks, and a teammate summary.
- Allocation and speed ranges are limited to the engineering job family; job family on teammates; pull request links on work records.

### Fixed
- Header actions show at most two buttons; the rest go under "more".

## 0.1.3 — 2026-11-26

### Added
- First version of automatic Slack evidence candidates (standalone only).

### Fixed
- Records with the same timestamp keep their insertion order.

## 0.1.2 — 2026-11-26

### Added
- Allocation plans that group several items, plan comparison, and public holidays.
- 1:1 due dates, saved rehearsal checks, an archive filter for teammates, retiring hypotheses, and a one-time principles walkthrough.

## 0.1.1 — 2026-11-26

### Changed
- Menu icon update.

## 0.1.0 — 2026-11-26

First version.

### Added
- Go + SQLite standalone app with an embedded web UI, local-only access.
- Data model for teammates, hypotheses, evidence grades and confidence.
- Pseudonymization with a dictionary: replacement, missing-name checks and reverse mapping. One entry point for everything sent to the AI, which refuses to send while an unregistered name remains.
- 1:1 notes and AI evidence candidates that become evidence only when approved; quote checks against the pseudonymized text that was sent.
- Question bank, scenario selection and 1:1 preparation.
- Work records, interruptions and availability; speed per kind of work (Monte Carlo with partial pooling) and allocation ranges at 50% and 90%; estimate checks.
- Rehearsal with an evidence-only teammate agent: lock your prediction first, then compare; prediction hit rate.
- State checks (stress, motivation, energy, engagement) with timelines, actions, sensitivity and weights; "a conversation is due" signals on Today.
- Export, deletion, retention settings and a principles checklist.
- Optional host app mode (see `docs/HOST-MODE.md`).
