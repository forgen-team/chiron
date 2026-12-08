package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// More Markdown sections (내보내기 범위): AI 후보, 일 예측 고정본, 추정 확인.
// Words and stored numbers only; no score or ranking.

var candidateStateKey = map[string]string{
	"pending": "screen.md.cand_pending", "approved": "screen.md.cand_approved", "edited": "screen.md.cand_edited",
	"confirmed": "screen.md.cand_confirmed", "discarded": "screen.md.cand_discarded",
}

// candidatesMarkdown lists the AI candidates as stored, every state. [추정]
// 대기(pending) 후보도 넣는다: 내보내기는 저장된 것을 빠짐없이 돌려주는 것이고,
// 상태 글자로 '확정 전'임을 밝혀 확정 기록과 섞이지 않게 한다.
func (s *SQLiteStore) candidatesMarkdown(ctx context.Context, w *mdWriter, id string) error {
	states, err := dumpTable(ctx, s.db, "state_candidates", "member_id = ?", "created_at, id", id)
	if err != nil {
		return err
	}
	evidence, err := dumpTable(ctx, s.db, "evidence_candidates", "member_id = ?", "created_at, id", id)
	if err != nil {
		return err
	}
	w.line("")
	w.text("screen.md.candidates")
	for _, r := range states {
		level := orDash(str(r["stated_level"]))
		w.text("screen.md.state_candidate", dayPart(r["created_at"]), str(r["axis_key"]), str(r["quote"]),
			str(r["quote_kind"]), level, candidateWord(w, str(r["state"])))
	}
	for _, r := range evidence {
		var p struct {
			AxisKey string `json:"axis_key"`
			Grade   string `json:"grade"`
			Quote   string `json:"quote"`
		}
		if err := json.Unmarshal([]byte(str(r["payload"])), &p); err != nil {
			return fmt.Errorf("evidence candidate %s payload: %w", str(r["id"]), err)
		}
		w.text("screen.md.evidence_candidate", dayPart(r["created_at"]), p.AxisKey, p.Grade, p.Quote, candidateWord(w, str(r["state"])))
	}
	return nil
}

func candidateWord(w *mdWriter, state string) string {
	if key, ok := candidateStateKey[state]; ok {
		return w.word(key)
	}
	return state
}

// estimatesMarkdown: fixed forecasts (D2 snapshots) and what the member said
// about the estimates in a 1:1.
func (s *SQLiteStore) estimatesMarkdown(ctx context.Context, w *mdWriter, id string) error {
	forecasts, err := dumpTable(ctx, s.db, "forecasts", "member_id = ?", "made_at, id", id)
	if err != nil {
		return err
	}
	reviews, err := dumpTable(ctx, s.db, "estimate_reviews", "member_id = ?", "reviewed_at, id", id)
	if err != nil {
		return err
	}
	w.line("")
	w.text("screen.md.estimates")
	for _, r := range forecasts {
		w.text("screen.md.forecast", dayPart(r["made_at"]), orDash(str(r["work_item_id"])),
			str(r["p25_hours"]), str(r["p75_hours"]), str(r["p05_hours"]), str(r["p95_hours"]), orDash(dayPart(r["p50_date"])), orDash(dayPart(r["p90_date"])))
	}
	for _, r := range reviews {
		w.text("screen.md.estimate_review", dayPart(r["reviewed_at"]), str(r["type_key"]),
			str(r["shown_ratio"]), str(r["member_view"]), orDash(str(r["corrected_ratio"])))
	}
	return nil
}

// slackMarkdown lists the Slack messages pulled for the member (009): day,
// channel, text (or that the retention rule removed it) and the link.
func (s *SQLiteStore) slackMarkdown(ctx context.Context, w *mdWriter, id string) error {
	msgs, err := dumpTable(ctx, s.db, "slack_messages", "member_id = ?", "posted_at, ts", id)
	if err != nil || len(msgs) == 0 {
		return err
	}
	w.line("")
	w.text("screen.md.slack")
	for _, r := range msgs {
		text := str(r["text"])
		if text == "" {
			text = w.word("screen.md.text_removed")
		}
		w.line("- %s #%s 「%s」 %s", dayPart(r["posted_at"]), str(r["channel"]), text, str(r["permalink"]))
	}
	return nil
}

// originWord marks a 내 판단 hypothesis in the Markdown export (010): the
// judgment is a hypothesis to check, never evidence.
func originWord(w *mdWriter, origin string) string {
	if origin == OriginJudgment {
		return w.word("screen.md.from_judgment")
	}
	return ""
}

func verdictWord(w *mdWriter, verdict string) string {
	switch verdict {
	case VerdictSupports:
		return w.word("screen.md.supports")
	case VerdictContradicts:
		return w.word("screen.md.contradicts")
	}
	return verdict
}

// judgeChecksMarkdown lists the member's judge checks (010): when, how many
// sources were looked at, and each quote with its verdict.
func (s *SQLiteStore) judgeChecksMarkdown(ctx context.Context, w *mdWriter, id string) error {
	checks, err := s.ListJudgeChecks(ctx, id)
	if err != nil || len(checks) == 0 {
		return err
	}
	w.line("")
	w.text("screen.md.judge_checks")
	for _, c := range checks {
		full, err := s.GetJudgeCheck(ctx, id, c.ID)
		if err != nil {
			return err
		}
		w.text("screen.md.judge_check", dayPart(c.CreatedAt), c.State, len(c.Scope.EvidenceIDs), len(c.Scope.SlackMessageIDs))
		for _, f := range full.Findings {
			quote := f.Quote
			if quote == "" {
				quote = w.word("screen.md.text_removed")
			}
			w.text("screen.md.finding", verdictWord(w, f.Verdict), sourceWordOf(w, f.SourceKind), quote, f.HypothesisID)
		}
	}
	return nil
}

func sourceWordOf(w *mdWriter, kind string) string {
	if kind == FindingSourceSlack {
		return w.word("screen.md.source_slack")
	}
	return w.word("screen.md.source_evidence")
}
