package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/persona"
)

// Markdown export (팀원별 Markdown — 축·가설·근거·면담·연습·일,
// 상태 체크는 덮어쓰기 이력까지, 가명 사전 포함). Words only, no score.
// The words are in i18n.Lang() when the file is made (mdWriter.lang).

func modeWord(lang, mode string) string {
	switch mode {
	case "said":
		return i18n.TIn(lang, "screen.md.mode_said")
	case "did":
		return i18n.TIn(lang, "screen.md.mode_did")
	}
	return ""
}

func stateModeWord(lang, mode string) string {
	switch mode {
	case "said":
		return i18n.TIn(lang, "screen.md.state_mode_said")
	case "did":
		return i18n.TIn(lang, "screen.md.state_mode_did")
	}
	return ""
}

type mdWriter struct {
	b    strings.Builder
	lang string
}

func (w *mdWriter) line(format string, args ...any) { fmt.Fprintf(&w.b, format+"\n", args...) }

// text writes one line from a message key.
func (w *mdWriter) text(key string, args ...any) {
	w.b.WriteString(i18n.TIn(w.lang, key, args...) + "\n")
}

// word is a message key's text in the file language.
func (w *mdWriter) word(key string, args ...any) string { return i18n.TIn(w.lang, key, args...) }

// quote writes text as a Markdown block quote, line by line.
func (w *mdWriter) quote(text string) {
	for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		w.line("> %s", l)
	}
}

// ExportMarkdown writes one member's file, or (memberID "") every member by
// name followed by the whole pseudonym dictionary.
func (s *SQLiteStore) ExportMarkdown(ctx context.Context, memberID string) (string, error) {
	w := &mdWriter{lang: i18n.Lang()}
	w.text("screen.md.title")
	w.line("")
	w.quote(w.word("screen.md.caution", ExportWarning()))
	w.line("")
	w.text("screen.md.exported_at", formatTime(s.now()))
	ids := []string{memberID}
	if memberID == "" {
		members, err := s.ListMembers(ctx)
		if err != nil {
			return "", err
		}
		ids = ids[:0]
		for _, m := range members {
			ids = append(ids, m.ID)
		}
	}
	for _, id := range ids {
		if err := s.memberMarkdown(ctx, w, id); err != nil {
			return "", err
		}
	}
	if memberID == "" {
		if err := s.pseudonymsMarkdown(ctx, w, "", w.word("screen.md.pseudonyms_all")); err != nil {
			return "", err
		}
	}
	return w.b.String(), nil
}

func (s *SQLiteStore) memberMarkdown(ctx context.Context, w *mdWriter, id string) error {
	m, err := s.GetMember(ctx, id)
	if err != nil {
		return err
	}
	w.line("")
	w.line("## %s", m.DisplayName)
	w.text("screen.md.role", orDash(deref(m.Role)))
	w.text("screen.md.started_with", orDash(dayPart(deref(m.StartedWithAt))))
	w.text(i18n.Plural(m.MeetingCadenceDays, "screen.md.cadence_one", "screen.md.cadence"), m.MeetingCadenceDays)
	if m.SlackName != nil {
		w.text("screen.md.slack_name", *m.SlackName)
	}
	if m.ArchivedAt != nil {
		w.text("screen.md.archived", dayPart(*m.ArchivedAt))
	}
	sections := []func(context.Context, *mdWriter, string) error{
		s.axesMarkdown, s.stateChecksMarkdown, s.interventionsMarkdown, s.meetingsMarkdown, s.candidatesMarkdown,
		s.rehearsalsMarkdown, s.workMarkdown, s.estimatesMarkdown, s.signalsMarkdown, s.slackMarkdown, s.judgeChecksMarkdown,
	}
	for _, section := range sections {
		if err := section(ctx, w, id); err != nil {
			return err
		}
	}
	return s.pseudonymsMarkdown(ctx, w, id, w.word("screen.md.pseudonyms"))
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func (s *SQLiteStore) axesMarkdown(ctx context.Context, w *mdWriter, id string) error {
	axes, err := s.MemberProfile(ctx, id)
	if err != nil {
		return err
	}
	w.line("")
	w.text("screen.md.axes")
	for _, a := range axes {
		w.line("")
		w.text("screen.md.axis", a.Label, persona.LevelWord(w.lang, a.Confidence))
		for _, h := range a.Hypotheses {
			w.text("screen.md.hypothesis", originWord(w, h.Origin), h.Statement, h.SupportCount, h.ContraCount,
				h.SaidCount, h.DidCount, persona.LevelWord(w.lang, h.Confidence))
		}
		for _, e := range a.Evidence {
			excluded := ""
			if e.ExcludedAt != nil {
				excluded = w.word("screen.md.excluded", orDash(deref(e.ExcludeReason)))
			}
			w.text("screen.md.evidence", dayPart(e.ObservedAt), modeWord(w.lang, e.Mode), e.Grade, e.Quote, excluded)
		}
	}
	return nil
}

func (s *SQLiteStore) stateChecksMarkdown(ctx context.Context, w *mdWriter, id string) error {
	rows, err := dumpTable(ctx, s.db, "state_checks", "member_id = ?", "observed_at, created_at, id", id)
	if err != nil {
		return err
	}
	w.line("")
	w.text("screen.md.state_checks")
	superseded := map[string]bool{}
	for _, r := range rows {
		superseded[str(r["supersedes_id"])] = true
	}
	for _, r := range rows {
		level := str(r["level"])
		if level == "" {
			level = persona.LevelWord(w.lang, persona.Unknown)
		}
		notes := ""
		if superseded[str(r["id"])] {
			notes += w.word("screen.md.overwritten")
		}
		if v := str(r["supersedes_id"]); v != "" {
			notes += w.word("screen.md.corrects", v, str(r["override_reason"]))
		}
		if str(r["excluded_at"]) != "" {
			notes += w.word("screen.md.excluded", orDash(str(r["exclude_reason"])))
		}
		w.line("- %s %s %s (%s): %s%s (id %s)", dayPart(r["observed_at"]), str(r["axis_key"]), level,
			stateModeWord(w.lang, str(r["basis_mode"])), str(r["basis_note"]), notes, str(r["id"]))
	}
	return nil
}

func (s *SQLiteStore) interventionsMarkdown(ctx context.Context, w *mdWriter, id string) error {
	rows, err := dumpTable(ctx, s.db, "interventions", "member_id = ?", "started_on, id", id)
	if err != nil {
		return err
	}
	w.line("")
	w.text("screen.md.actions")
	for _, r := range rows {
		w.text("screen.md.action", dayPart(r["started_on"]), dayPart(r["ended_on"]), str(r["summary"]),
			str(r["kind"]), orDash(str(r["reason"])), orDash(str(r["reflection"])))
	}
	return nil
}

func (s *SQLiteStore) meetingsMarkdown(ctx context.Context, w *mdWriter, id string) error {
	rows, err := dumpTable(ctx, s.db, "meetings", "member_id = ?", "COALESCE(held_at, created_at), id", id)
	if err != nil {
		return err
	}
	w.line("")
	w.text("screen.md.meetings")
	for _, r := range rows {
		w.line("")
		w.line("#### %s (%s)", orDash(dayPart(r["held_at"])), str(r["status"]))
		if note := str(r["raw_note"]); note != "" {
			w.quote(note)
		}
		items, err := s.ListMeetingItems(ctx, str(r["id"]))
		if err != nil {
			return err
		}
		for _, it := range items {
			w.text("screen.md.question", it.Text, orDash(deref(it.Outcome)), deref(it.AnswerNote))
		}
	}
	return nil
}

func (s *SQLiteStore) rehearsalsMarkdown(ctx context.Context, w *mdWriter, id string) error {
	rows, err := dumpTable(ctx, s.db, "rehearsals", "member_id = ?", "created_at, id", id)
	if err != nil {
		return err
	}
	branches, err := dumpTable(ctx, s.db, "rehearsal_branches", "rehearsal_id IN (SELECT id FROM rehearsals WHERE member_id = ?)", "rehearsal_id, rank", id)
	if err != nil {
		return err
	}
	w.line("")
	w.text("screen.md.practice")
	for _, r := range rows {
		w.text("screen.md.rehearsal", dayPart(r["created_at"]), str(r["situation"]),
			str(r["my_prediction"]), orDash(str(r["actual_reaction"])))
		for _, b := range branches {
			if str(b["rehearsal_id"]) != str(r["id"]) {
				continue
			}
			mark := ""
			if str(b["id"]) == str(r["actual_branch_id"]) {
				mark = w.word("screen.md.matched")
			}
			w.text("screen.md.branch", str(b["rank"]), str(b["summary"]), mark)
		}
	}
	return nil
}

func (s *SQLiteStore) workMarkdown(ctx context.Context, w *mdWriter, id string) error {
	rows, err := dumpTable(ctx, s.db, "work_items", "member_id = ?", "created_at, id", id)
	if err != nil {
		return err
	}
	w.line("")
	w.text("screen.md.work")
	for _, r := range rows {
		w.text("screen.md.work_item", str(r["title"]), str(r["type_key"]), str(r["status"]),
			str(r["estimate_hours"]), orDash(str(r["actual_hours"])), orDash(dayPart(r["started_at"])), orDash(dayPart(r["finished_at"])))
	}
	ints, err := dumpTable(ctx, s.db, "work_interruptions", "member_id = ?", "starts_on, id", id)
	if err != nil {
		return err
	}
	for _, r := range ints {
		w.text("screen.md.interruption", str(r["kind"]), dayPart(r["starts_on"]), dayPart(r["ends_on"]),
			orDash(str(r["hours"])), str(r["note"]))
	}
	return nil
}

func (s *SQLiteStore) signalsMarkdown(ctx context.Context, w *mdWriter, id string) error {
	rows, err := dumpTable(ctx, s.db, "signals", "member_id = ?", "created_at, id", id)
	if err != nil {
		return err
	}
	w.line("")
	w.text("screen.md.signals")
	for _, r := range rows {
		w.line("- %s %s (%s) %s", dayPart(r["created_at"]), str(r["rule_key"]), str(r["state"]), str(r["dismiss_reason"]))
	}
	return nil
}

func (s *SQLiteStore) pseudonymsMarkdown(ctx context.Context, w *mdWriter, id, heading string) error {
	where, args := "token IN (SELECT token FROM pseudonym_entries WHERE member_id = ?)", []any{id}
	if id == "" {
		where, args = "", nil
	}
	rows, err := dumpTable(ctx, s.db, "pseudonym_entries", where, "token, surface", args...)
	if err != nil {
		return err
	}
	w.line("")
	w.line("%s", heading)
	for _, r := range rows {
		w.line("- %s → %s (%s)", str(r["surface"]), str(r["token"]), str(r["kind"]))
	}
	return nil
}
