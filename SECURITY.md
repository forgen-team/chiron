# Security policy

chiron stores notes about real people. Treat a privacy leak (a name or note that reaches the AI or a file without pseudonymization, data that survives deletion) as a security issue.

## Reporting a vulnerability

Please report security and privacy problems **privately** through GitHub: open the repository's **Security** tab → **Report a vulnerability** (<https://github.com/forgen-team/chiron/security/advisories/new>). Do not open a public issue.

- Never attach real notes, names, Slack messages or tokens. Reproduce with made-up teammates and fake values.
- Include the version or commit, the steps to reproduce, and the impact.
- We aim to acknowledge a report within 7 days and to agree on a fix and disclosure date with you.

## Supported versions

Until 1.0 only the latest release (and `main`) gets fixes.

## What chiron guarantees (summary)

- **Local data**: the standalone app listens on `127.0.0.1`; data lives in one SQLite file (folder 0700, file 0600).
- **One way out to the AI**: every outgoing text passes one entry point (`internal/aisend`) that pseudonymizes it with your dictionary plus automatic removal of emails, phones and handles, checks the final body, and **refuses to send** while an unregistered name candidate remains. Only the pseudonymized text is logged; the send log is deleted after 90 days.
- **The AI only proposes**: candidates become evidence only when you approve them. No automatic emotion inference, no scores, labels or rankings.
- **Slack (off by default)**: the collector on your Mac reads the Slack user token from `--slack-token-file` (a file that must be `chmod 600`) or `CHIRON_SLACK_TOKEN`, never copies, sends or logs it, and calls only allowlisted read methods: `search.messages`, `users.info`, `users.list`, `auth.test`, and `conversations.history` for the CX channels you configure. DMs, group DMs and bot messages are dropped on the Mac and again by the server. It uploads with a revocable collector token whose hash only is stored.
- **Calendar (off by default)**: the same collector reads Google Calendar with the single read-only scope `calendar.events.readonly` and uploads only 1:1 events (you and one teammate): event id, start, end and teammate — never titles, descriptions or places. The refresh token stays in a 0600 file on the Mac.
- **GitHub (off by default, CX feedback)**: the same collector calls only two read-only GitHub REST paths for the repositories you designate — `GET repos/{owner}/{repo}/pulls` and `GET repos/{owner}/{repo}/pulls/{n}/commits` — and uploads merged PRs' number, title, link, merge time and author login plus the logins of the people who made commits (no bots or AI tools). Code, diffs, reviews and PR text are never read. The read-only token comes from `CHIRON_GITHUB_TOKEN` or a 0600 `github-token` file on the Mac and is never sent to chiron.
- **Nothing else**: no telemetry and no update check. The full list of network calls is in the README under "What leaves your computer".
- **Deletion**: deleting a teammate removes all their records, including send logs that contain their pseudonym token, and compacts the database.

See also the use policy: [USE-POLICY.md](USE-POLICY.md).
