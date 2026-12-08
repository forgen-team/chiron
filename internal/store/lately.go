package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
)

// 요즘 변화(v5 ③, 마이그레이션 023): slack_messages → activity_daily 집계,
// 신호 입력(signals.MemberInput.Activity·RecentPosts), 팀원 페이지 GET
// /v1/members/{id}/drift. 숫자만 다루고, 다른 사람과 비교하지 않는다.

// activityRefreshDays: 집계를 다시 계산하는 범위(비교 9주 + 여유) [제안값].
const activityRefreshDays = 70

// activityHistoryDays: 신호·화면이 읽는 범위(최근 7일 + 그 앞 8주).
const activityHistoryDays = signals.LatelyRecentDays + signals.LatelyBaseDays

var emojiCode = regexp.MustCompile(`:[a-z0-9_+\-']+:`)

// expressiveText: 느낌표 또는 이모지(유니코드나 :단축코드:)가 든 글.
func expressiveText(s string) bool {
	if strings.ContainsAny(s, "!！") || emojiCode.MatchString(s) {
		return true
	}
	for _, r := range s {
		if r >= 0x1F300 && r <= 0x1FAFF || r >= 0x2600 && r <= 0x27BF || unicode.Is(unicode.So, r) {
			return true
		}
	}
	return false
}

// slackSeconds reads a Slack ts ("1700000000.000100") as seconds.
func slackSeconds(ts string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(ts), 64)
	return f, err == nil && f > 0
}

// replySeconds: a thread reply (permalink thread_ts ≠ ts) → seconds from the
// thread start to the reply; -1 for a post that is not a reply.
func replySeconds(permalink, ts string) int {
	u, err := url.Parse(permalink)
	if err != nil {
		return -1
	}
	parent := u.Query().Get("thread_ts")
	if parent == "" || parent == ts {
		return -1
	}
	a, ok1 := slackSeconds(parent)
	b, ok2 := slackSeconds(ts)
	if !ok1 || !ok2 || b < a {
		return -1
	}
	return int(math.Round(b - a))
}

type activityMessage struct {
	id, memberID, channel, ts, permalink string
	text                                 *string
	postedAt                             time.Time
}

func (m activityMessage) post() signals.ActivityPost {
	p := signals.ActivityPost{ID: m.id, Channel: m.channel, Text: m.text, PostedAt: m.postedAt, Permalink: m.permalink,
		ReplySecs: replySeconds(m.permalink, m.ts), LateNight: signals.IsLateNight(m.postedAt), Weekend: signals.IsWeekend(m.postedAt)}
	if m.text != nil {
		t := strings.TrimSpace(*m.text)
		p.Chars, p.Expressive = utf8.RuneCountInString(t), expressiveText(t)
	}
	return p
}

func activityMessages(ctx context.Context, q queryer, memberID string, since time.Time) ([]activityMessage, error) {
	query := `SELECT id, member_id, channel, ts, permalink, text, posted_at FROM slack_messages WHERE posted_at >= ?`
	args := []any{formatTime(since)}
	if memberID != "" {
		query += ` AND member_id = ?`
		args = append(args, memberID)
	}
	rows, err := q.QueryContext(ctx, query+` ORDER BY member_id, posted_at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("activity messages: %w", err)
	}
	defer rows.Close()
	var out []activityMessage
	for rows.Next() {
		var m activityMessage
		var posted string
		if err := rows.Scan(&m.id, &m.memberID, &m.channel, &m.ts, &m.permalink, &m.text, &posted); err != nil {
			return nil, fmt.Errorf("scan activity message: %w", err)
		}
		if m.postedAt = parseStoredTime(posted); m.postedAt.IsZero() {
			continue
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// RefreshActivity recomputes activity_daily from slack_messages for the last
// 70 days (memberID "" = everyone). A day whose texts were already removed
// keeps its stored row: the counts made while the texts were there win.
func (s *SQLiteStore) RefreshActivity(ctx context.Context, memberID string) error {
	now := s.now()
	return s.inTx(ctx, func(tx *sql.Tx) error { return refreshActivity(ctx, tx, memberID, now) })
}

func refreshActivity(ctx context.Context, tx *sql.Tx, memberID string, now time.Time) error {
	msgs, err := activityMessages(ctx, tx, memberID, now.AddDate(0, 0, -activityRefreshDays))
	if err != nil {
		return err
	}
	type key struct{ member, day string }
	days := map[key]*signals.ActivityDay{}
	purged := map[key]bool{}
	var order []key
	for _, m := range msgs {
		k := key{m.memberID, signals.ActivityDayOf(m.postedAt)}
		d := days[k]
		if d == nil {
			d = &signals.ActivityDay{Day: k.day, ReplySecs: []int{}}
			days[k] = d
			order = append(order, k)
		}
		p := m.post()
		d.Posts++
		if m.text == nil {
			purged[k] = true
		} else {
			d.Measured++
			d.Chars += p.Chars
			if p.Expressive {
				d.Expressive++
			}
		}
		if p.ReplySecs >= 0 {
			d.ReplySecs = append(d.ReplySecs, p.ReplySecs)
		}
		if p.LateNight {
			d.LateNight++
		}
		if p.Weekend {
			d.Weekend++
		}
	}
	ts := formatTime(now)
	for _, k := range order {
		d := days[k]
		if purged[k] {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_daily WHERE member_id = ? AND day = ?`, k.member, k.day).Scan(&n); err != nil {
				return fmt.Errorf("activity day: %w", err)
			}
			if n > 0 {
				continue
			}
		}
		replies, err := json.Marshal(d.ReplySecs)
		if err != nil {
			return fmt.Errorf("activity replies: %w", err)
		}
		bySource, err := json.Marshal(map[string]int{"s": d.Posts})
		if err != nil {
			return fmt.Errorf("activity sources: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO activity_daily (member_id, day, posts, measured, chars_total, expressive, reply_secs, late_night, weekend, by_source, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (member_id, day) DO UPDATE SET posts = excluded.posts, measured = excluded.measured, chars_total = excluded.chars_total,
			  expressive = excluded.expressive, reply_secs = excluded.reply_secs, late_night = excluded.late_night, weekend = excluded.weekend,
			  by_source = excluded.by_source, updated_at = excluded.updated_at`,
			k.member, k.day, d.Posts, d.Measured, d.Chars, d.Expressive, string(replies), d.LateNight, d.Weekend, string(bySource), ts); err != nil {
			return fmt.Errorf("save activity day: %w", err)
		}
	}
	return nil
}

// latelyInputs fills the 요즘 변화 part of a member's signal input: the
// activity days of the last 9 weeks, the first day collected and the posts
// of the last 7 days.
func latelyInputs(ctx context.Context, q queryer, memberID string, now time.Time, in *signals.MemberInput) error {
	from := signals.ActivityDayOf(now.AddDate(0, 0, -activityHistoryDays))
	rows, err := q.QueryContext(ctx, `SELECT day, posts, measured, chars_total, expressive, reply_secs, late_night, weekend
		FROM activity_daily WHERE member_id = ? AND day >= ? ORDER BY day`, memberID, from)
	if err != nil {
		return fmt.Errorf("activity days: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var d signals.ActivityDay
		var replies string
		if err := rows.Scan(&d.Day, &d.Posts, &d.Measured, &d.Chars, &d.Expressive, &replies, &d.LateNight, &d.Weekend); err != nil {
			return fmt.Errorf("scan activity day: %w", err)
		}
		if err := json.Unmarshal([]byte(replies), &d.ReplySecs); err != nil {
			return fmt.Errorf("activity day %s replies: %w", d.Day, err)
		}
		in.Activity = append(in.Activity, d)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	var first sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT MIN(day) FROM activity_daily WHERE member_id = ? AND posts > 0`, memberID).Scan(&first); err != nil {
		return fmt.Errorf("first activity: %w", err)
	}
	in.FirstActivity = first.String
	// 팀의 첫 수집일: 첫 수집이 과거 8주를 가져오므로, 그날부터 '평소'로 센다(글이 없던 날도 포함).
	var collected sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT MIN(day) FROM activity_daily WHERE posts > 0`).Scan(&collected); err != nil {
		return fmt.Errorf("first collected day: %w", err)
	}
	in.CollectedFrom = collected.String
	today := now.In(signals.ActivityZone)
	recentFrom := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, signals.ActivityZone).AddDate(0, 0, -(signals.LatelyRecentDays - 1))
	msgs, err := activityMessages(ctx, q, memberID, recentFrom)
	if err != nil {
		return err
	}
	for _, m := range msgs {
		in.RecentPosts = append(in.RecentPosts, m.post())
	}
	return nil
}

// DriftPost is one evidence post of a change; Text nil = removed by the
// retention policy.
type DriftPost struct {
	ID        string  `json:"id"`
	Channel   string  `json:"channel"`
	Text      *string `json:"text"`
	PostedAt  string  `json:"postedAt"`
	Permalink string  `json:"permalink"`
}

// DriftChange is one thing different from the member's usual (or past the
// 22시 이후·주말 line), as one sentence with the two values, and the recent
// posts behind it. The text is in i18n.Lang().
type DriftChange struct {
	Key   string      `json:"key"`
	Rule  string      `json:"rule"`
	Text  string      `json:"text"`
	Posts []DriftPost `json:"posts"`
	// Basis is '왜: <행동> N번 (날짜·날짜)' over the posts.
	Basis Basis `json:"basis"`
}

// Drift states: none = nothing to say yet (no Slack posts, or too little past
// to compare and no 22시 이후·주말 line hit), same = compared and nothing
// different, changed = at least one change.
const (
	DriftNone    = "none"
	DriftSame    = "same"
	DriftChanged = "changed"
)

// Drift is GET /v1/members/{id}/drift.
type Drift struct {
	State   string        `json:"state"`
	Changes []DriftChange `json:"changes"`
	// Note names the changes for the 1:1 topic ("" = none).
	Note string `json:"-"`
}

var driftSpecs = []struct {
	key, label, why string
	rule            signals.RuleKey
}{
	{key: "posts", label: "screen.lately.label.posts", why: "screen.lately.why.posts", rule: signals.RulePostsDrop},
	{key: "reply_length", label: "screen.lately.label.reply_length", why: "screen.lately.why.reply_length", rule: signals.RuleToneShorter},
	{key: "expressive", label: "screen.lately.label.expressive", why: "screen.lately.why.expressive", rule: signals.RuleTonePlainer},
	{key: "reply_time", label: "screen.lately.label.reply_time", why: "screen.lately.why.reply_time", rule: signals.RuleReplySlower},
	{key: "late_night", label: "screen.lately.label.late_night", why: "screen.lately.why.late_night", rule: signals.RuleLateNight},
	{key: "weekend", label: "screen.lately.label.weekend", why: "screen.lately.why.weekend", rule: signals.RuleWeekend},
}

// MemberDrift is the member page's 요즘 변화: only what differs from the
// member's own usual (with the saved rule settings), each as one sentence
// with the recent posts behind it.
func (s *SQLiteStore) MemberDrift(ctx context.Context, memberID string) (Drift, error) {
	now := s.now()
	var in signals.MemberInput
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := memberExists(ctx, tx, memberID); err != nil {
			return err
		}
		if err := refreshActivity(ctx, tx, memberID, now); err != nil {
			return err
		}
		in.MemberID = memberID
		return latelyInputs(ctx, tx, memberID, now, &in)
	})
	if err != nil {
		return Drift{}, err
	}
	cfg, err := s.LoadSignalConfig(ctx)
	if err != nil {
		return Drift{}, err
	}
	names, err := mentionNames(ctx, s.db)
	if err != nil {
		return Drift{}, err
	}
	return buildDrift(&in, now, cfg, names)
}

// buildDrift lists the flagged changes with their posts; names shows the
// mentions in the posts as @name.
func buildDrift(in *signals.MemberInput, now time.Time, cfg signals.Config, names map[string]string) (Drift, error) {
	l := signals.LatelyOf(in, now)
	out := Drift{State: DriftNone, Changes: []DriftChange{}}
	if !l.HasData {
		return out, nil
	}
	var labels []string
	for _, sp := range driftSpecs {
		r, err := cfg.RuleFor(in.MemberID, sp.rule)
		if err != nil {
			return Drift{}, err
		}
		if !r.Enabled || !l.Flagged(sp.rule, r.Params) {
			continue
		}
		c := DriftChange{Key: sp.key, Rule: string(sp.rule), Text: signals.LatelyChange(l, sp.rule).Text(), Posts: []DriftPost{}}
		for _, p := range signals.LatelyPosts(in, sp.rule) {
			c.Posts = append(c.Posts, DriftPost{ID: p.ID, Channel: p.Channel, Text: renderTextPtr(p.Text, names), PostedAt: p.PostedAt.UTC().Format(time.RFC3339), Permalink: p.Permalink})
		}
		c.Basis = driftBasis(i18n.T(sp.why), sp.rule, c.Posts)
		out.Changes = append(out.Changes, c)
		labels = append(labels, i18n.T(sp.label))
	}
	switch {
	case len(out.Changes) > 0:
		out.State = DriftChanged
		out.Note = i18n.T("screen.lately.note.flagged", strings.Join(labels, " · "))
	case l.Ready:
		out.State = DriftSame
	}
	return out, nil
}

// driftBasis is the why line of one change over its posts. A drop in posts
// has few posts by nature, so it is never weak.
func driftBasis(why string, rule signals.RuleKey, posts []DriftPost) Basis {
	ids := make([]string, 0, len(posts))
	byID := map[string]BasisPost{}
	for _, p := range posts {
		bp := BasisPost{EvidenceID: p.ID, SourceKind: SourceSlack, At: p.PostedAt}
		if p.Channel != "" {
			ch := p.Channel
			bp.Place = &ch
		}
		if p.Text != nil {
			bp.Text = *p.Text
		}
		if p.Permalink != "" {
			link := p.Permalink
			bp.Permalink = &link
		}
		ids = append(ids, p.ID)
		byID[p.ID] = bp
	}
	b := NewBasis(why, ids, byID)
	if rule == signals.RulePostsDrop {
		b.Weak = false
		b.Confidence = basisConfidence(b)
	}
	return b
}

// SaveActivityDay writes one activity_daily row as given (the example team:
// day counts without Slack messages behind them).
func (s *SQLiteStore) SaveActivityDay(ctx context.Context, memberID string, d signals.ActivityDay) error {
	replies, err := json.Marshal(append([]int{}, d.ReplySecs...))
	if err != nil {
		return fmt.Errorf("activity replies: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT OR REPLACE INTO activity_daily (member_id, day, posts, measured, chars_total, expressive, reply_secs, late_night, weekend, by_source, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, memberID, d.Day, d.Posts, d.Measured, d.Chars, d.Expressive, string(replies), d.LateNight, d.Weekend,
		fmt.Sprintf(`{"s":%d}`, d.Posts), formatTime(s.now()))
	return wrapErr("save activity day", err)
}
