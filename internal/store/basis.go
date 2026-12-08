package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/signals"
)

// WeakBasisMax: a judgment resting on this many evidence or fewer is weak and
// goes to '더 지켜볼 것' instead of the body.
const WeakBasisMax = 2

// BasisPost is one original a judgment rests on: the Slack message the
// evidence came from (mentions shown as @name), or the evidence quote when
// there is no message or its text is gone.
type BasisPost struct {
	EvidenceID string  `json:"evidenceId"`
	SourceKind string  `json:"sourceKind"`
	At         string  `json:"at"`
	Place      *string `json:"place"`
	Text       string  `json:"text"`
	Permalink  *string `json:"permalink"`
}

// SpreadDays: a judgment seen on this many different days or more is 높음.
const SpreadDays = 5

// Basis is '왜: <why> N번 (날짜·날짜)' under a judgment with the originals behind
// it. Count is the number of evidence (or posts), Days the distinct Seoul days
// newest first, Weak when Count is WeakBasisMax or fewer. Confidence is read
// from the same two numbers (the 6축 카드 머리 shows it next to 'N번'):
// low when weak, high when seen on SpreadDays days or more, else medium.
type Basis struct {
	Why        string      `json:"why"`
	Count      int         `json:"count"`
	Days       []string    `json:"days"`
	Weak       bool        `json:"weak"`
	Confidence string      `json:"confidence"`
	Posts      []BasisPost `json:"posts"`
}

// NewBasis builds the basis of why from the posts of ids (unknown or
// unreadable ids are skipped), newest first.
func NewBasis(why string, ids []string, posts map[string]BasisPost) Basis {
	b := Basis{Why: strings.TrimSpace(why), Days: []string{}, Posts: []BasisPost{}}
	seen := map[string]bool{}
	for _, id := range ids {
		if p, ok := posts[id]; ok && !seen[id] {
			seen[id] = true
			b.Posts = append(b.Posts, p)
		}
	}
	sort.SliceStable(b.Posts, func(i, j int) bool { return b.Posts[i].At > b.Posts[j].At })
	b.Count = len(b.Posts)
	b.Days = basisDays(b.Posts)
	b.Weak = b.Count <= WeakBasisMax
	b.Confidence = basisConfidence(b)
	return b
}

func basisConfidence(b Basis) string {
	switch {
	case b.Weak:
		return "low"
	case len(b.Days) >= SpreadDays:
		return "high"
	default:
		return "medium"
	}
}

func basisDays(posts []BasisPost) []string {
	out, seen := []string{}, map[string]bool{}
	for _, p := range posts {
		if d := basisDay(p.At); !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// basisDay is the Seoul day of a stored time (a bare day stays as it is).
func basisDay(at string) string {
	if t, err := time.Parse(TimeLayout, at); err == nil {
		return signals.ActivityDayOf(t)
	}
	if t, err := time.Parse(time.RFC3339, at); err == nil {
		return signals.ActivityDayOf(t)
	}
	if len(at) >= 10 {
		return at[:10]
	}
	return at
}

// BasisPosts reads the originals of the given evidence, by evidence id.
// Excluded evidence is left out. A Slack evidence without its message yet is
// matched to the message of its pull that holds the quote, and the match is
// kept (slack_message_id).
func (s *SQLiteStore) BasisPosts(ctx context.Context, ids []string) (map[string]BasisPost, error) {
	out := map[string]BasisPost{}
	if len(ids) == 0 {
		return out, nil
	}
	if err := s.linkEvidenceMessages(ctx, ids); err != nil {
		return nil, err
	}
	names, err := mentionNames(ctx, s.db)
	if err != nil {
		return nil, err
	}
	for start := 0; start < len(ids); start += 400 {
		part := ids[start:min(start+400, len(ids))]
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		rows, err := s.db.QueryContext(ctx, `SELECT e.id, e.source_kind, e.observed_at, e.quote, m.channel, m.text, m.permalink, m.posted_at
			FROM evidence e LEFT JOIN slack_messages m ON m.id = e.slack_message_id
			WHERE e.excluded_at IS NULL AND e.id IN (`+placeholders(len(part))+`)`, args...)
		if err != nil {
			return nil, fmt.Errorf("basis posts: %w", err)
		}
		for rows.Next() {
			var p BasisPost
			var quote string
			var channel, text, link, posted sql.NullString
			if err := rows.Scan(&p.EvidenceID, &p.SourceKind, &p.At, &quote, &channel, &text, &link, &posted); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan basis post: %w", err)
			}
			p.Text = renderMentions(quote, names)
			if text.Valid && strings.TrimSpace(text.String) != "" {
				p.Text = renderMentions(text.String, names)
			}
			if posted.Valid {
				p.At = posted.String
			}
			p.Place, p.Permalink = nullable(channel), nullable(link)
			out[p.EvidenceID] = p
		}
		if err := rows.Close(); err != nil {
			return nil, fmt.Errorf("basis posts: %w", err)
		}
	}
	return out, nil
}

// linkEvidenceMessages fills slack_message_id for the Slack evidence among ids
// that has none: the message of the pull whose text (as stored, or with the
// mentions shown as names) holds the quote. Evidence whose quote spans
// messages or whose texts are gone stays unlinked (its quote is shown).
func (s *SQLiteStore) linkEvidenceMessages(ctx context.Context, ids []string) error {
	type open struct{ id, pull, quote string }
	var todo []open
	for start := 0; start < len(ids); start += 400 {
		part := ids[start:min(start+400, len(ids))]
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		rows, err := s.db.QueryContext(ctx, `SELECT id, source_id, quote FROM evidence
			WHERE source_kind = ? AND slack_message_id IS NULL AND source_id IS NOT NULL AND id IN (`+placeholders(len(part))+`)`,
			append([]any{SourceSlack}, args...)...)
		if err != nil {
			return fmt.Errorf("unlinked slack evidence: %w", err)
		}
		for rows.Next() {
			var o open
			if err := rows.Scan(&o.id, &o.pull, &o.quote); err != nil {
				_ = rows.Close()
				return fmt.Errorf("scan unlinked slack evidence: %w", err)
			}
			todo = append(todo, o)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("unlinked slack evidence: %w", err)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	names, err := mentionNames(ctx, s.db)
	if err != nil {
		return err
	}
	msgs := map[string][]SlackMessage{}
	for _, o := range todo {
		quote := strings.TrimSpace(o.quote)
		if quote == "" {
			continue
		}
		list, ok := msgs[o.pull]
		if !ok {
			if list, err = s.rawPullMessages(ctx, o.pull); err != nil {
				return err
			}
			msgs[o.pull] = list
		}
		for _, m := range list {
			if m.Text == nil {
				continue
			}
			if strings.Contains(*m.Text, quote) || strings.Contains(renderMentions(*m.Text, names), quote) {
				if _, err := s.db.ExecContext(ctx, `UPDATE evidence SET slack_message_id = ? WHERE id = ? AND slack_message_id IS NULL`, m.ID, o.id); err != nil {
					return fmt.Errorf("link evidence message: %w", err)
				}
				break
			}
		}
	}
	return nil
}

// rawPullMessages are a pull's messages as stored (ids and texts only).
func (s *SQLiteStore) rawPullMessages(ctx context.Context, pullID string) ([]SlackMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, text FROM slack_messages WHERE pull_id = ? ORDER BY posted_at, ts`, pullID)
	if err != nil {
		return nil, fmt.Errorf("pull messages: %w", err)
	}
	defer rows.Close()
	out := []SlackMessage{}
	for rows.Next() {
		var m SlackMessage
		if err := rows.Scan(&m.ID, &m.Text); err != nil {
			return nil, fmt.Errorf("scan pull message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// placeholders is "?, ?, …" for n arguments.
func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat("?, ", n-1) + "?"
}
