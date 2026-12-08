package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// CX 피드백(016): 지정한 CX 채널 글, AI 후보(기능·종류·확신도·까닭)와 사람 확정.
// 확정(approved·edited)한 것만 센다. 후보는 확정 전 어디에도 쓰이지 않는다.

// Feedback kinds (cx_feedback.kind). CXNone is a candidate only: "피드백이 아닌 글".
const (
	CXPraise    = "praise"
	CXQuestion  = "question"
	CXComplaint = "complaint"
	CXBug       = "bug"
	CXNone      = "none"
)

// Feedback states.
const (
	CXPending   = "pending"
	CXApproved  = "approved"
	CXEdited    = "edited"
	CXDiscarded = "discarded"
)

// ValidCXKind: one of the four confirmable kinds.
func ValidCXKind(k string) bool {
	return k == CXPraise || k == CXQuestion || k == CXComplaint || k == CXBug
}

// NewCXFeedback is one checked CX channel message.
type NewCXFeedback struct {
	ChannelID string
	TS        string
	Permalink string
	Text      string
	PostedAt  string // TimeLayout
}

// SaveCXFeedback stores new messages; a message seen before (channel, ts) is skipped.
func (s *SQLiteStore) SaveCXFeedback(ctx context.Context, msgs []NewCXFeedback) (fresh int, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		now := s.now()
		for _, m := range msgs {
			res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO cx_feedback (id, channel_id, ts, permalink, text, posted_at, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)`, NewID(now), m.ChannelID, m.TS, m.Permalink, m.Text, m.PostedAt, formatTime(now))
			if err != nil {
				return fmt.Errorf("insert cx feedback: %w", err)
			}
			if n, _ := res.RowsAffected(); n > 0 {
				fresh++
			}
		}
		return nil
	})
	return fresh, err
}

// CXSuggestion is the AI candidate of one message (server-checked).
type CXSuggestion struct {
	FeedbackID string
	FeatureID  *string
	Kind       string // praise|question|complaint|bug|none
	Confidence float64
	Reason     *string
}

// CXSuggestionView is the stored candidate with its evidence links: the
// message's Slack link is on the feedback; PRLinks are the PRs of the
// suggested feature (its root group).
type CXSuggestionView struct {
	FeatureID    *string  `json:"featureId"`
	FeatureTitle *string  `json:"featureTitle"`
	PRLinks      []string `json:"prLinks"`
	Kind         *string  `json:"kind"`
	Confidence   *float64 `json:"confidence"`
	Reason       *string  `json:"reason"`
	SuggestedAt  string   `json:"suggestedAt"`
}

// CXFeedback is one message with its candidate and decision.
type CXFeedback struct {
	ID           string            `json:"id"`
	ChannelID    string            `json:"channelId"`
	TS           string            `json:"ts"`
	Permalink    string            `json:"permalink"`
	Text         *string           `json:"text"` // nil = 보존 정책으로 지움
	PostedAt     string            `json:"postedAt"`
	Suggestion   *CXSuggestionView `json:"suggestion"`
	State        string            `json:"state"`
	FeatureID    *string           `json:"featureId"` // root feature of the decision
	FeatureTitle *string           `json:"featureTitle"`
	PRLinks      []string          `json:"prLinks"`
	Kind         *string           `json:"kind"`
	DecidedAt    *string           `json:"decidedAt"`
}

// CXFeedbackFilter selects the list: State "pending" | "decided" | "" (all);
// FeatureID = confirmed to that feature's group; MemberID = confirmed to a
// feature the member made (author or co-author by GitHub login).
type CXFeedbackFilter struct {
	State     string
	FeatureID string
	MemberID  string
	Limit     int
}

const cxFeedbackColumns = `f.id, f.channel_id, f.ts, f.permalink, f.text, f.posted_at,
	f.suggested_feature_id, f.suggested_kind, f.confidence, f.reason, f.suggested_at,
	f.state, f.feature_id, f.kind, f.decided_at`

// ListCXFeedback lists messages, newest first.
func (s *SQLiteStore) ListCXFeedback(ctx context.Context, filter CXFeedbackFilter) ([]CXFeedback, error) {
	where, args := []string{"1 = 1"}, []any{}
	switch filter.State {
	case "":
	case CXPending:
		where = append(where, "f.state = 'pending'")
	case "decided":
		where = append(where, "f.state != 'pending'")
	default:
		return nil, invalid("cx.unknown_state", i18n.P("state", filter.State))
	}
	if filter.FeatureID != "" {
		root, err := s.cxRoot(ctx, s.db, filter.FeatureID)
		if err != nil {
			return nil, err
		}
		where = append(where, "f.state IN ('approved', 'edited') AND f.feature_id IN (SELECT id FROM cx_features WHERE id = ? OR merged_into = ?)")
		args = append(args, root, root)
	}
	if filter.MemberID != "" {
		where = append(where, `f.state IN ('approved', 'edited') AND f.feature_id IN (`+memberFeatureIDs+`)`)
		args = append(args, filter.MemberID)
	}
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+cxFeedbackColumns+` FROM cx_feedback f WHERE `+strings.Join(where, " AND ")+`
		ORDER BY f.posted_at DESC, f.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("list cx feedback: %w", err)
	}
	out := []CXFeedback{}
	for rows.Next() {
		fb, err := scanCXFeedback(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, fb)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, s.fillCXLinks(ctx, out)
}

// memberFeatureIDs: every feature id (parts included) of a group in which
// the member's GitHub login authored or co-authored a PR.
const memberFeatureIDs = `SELECT g.id FROM cx_features g WHERE COALESCE(g.merged_into, g.id) IN (
	SELECT COALESCE(ff.merged_into, ff.id) FROM cx_features ff JOIN cx_prs p ON p.feature_id = ff.id
	JOIN cx_pr_authors a ON a.pr_id = p.id JOIN members m ON m.github_login = a.login WHERE m.id = ?)`

// GetCXFeedback is one message.
func (s *SQLiteStore) GetCXFeedback(ctx context.Context, id string) (CXFeedback, error) {
	fb, err := scanCXFeedback(s.db.QueryRowContext(ctx, `SELECT `+cxFeedbackColumns+` FROM cx_feedback f WHERE f.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return CXFeedback{}, ErrNotFound
	}
	if err != nil {
		return CXFeedback{}, err
	}
	list := []CXFeedback{fb}
	if err := s.fillCXLinks(ctx, list); err != nil {
		return CXFeedback{}, err
	}
	return list[0], nil
}

func scanCXFeedback(row rowScanner) (CXFeedback, error) {
	var fb CXFeedback
	var sugFeature, sugKind, reason, sugAt sql.NullString
	var conf sql.NullFloat64
	err := row.Scan(&fb.ID, &fb.ChannelID, &fb.TS, &fb.Permalink, &fb.Text, &fb.PostedAt,
		&sugFeature, &sugKind, &conf, &reason, &sugAt, &fb.State, &fb.FeatureID, &fb.Kind, &fb.DecidedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fb, err
		}
		return fb, fmt.Errorf("scan cx feedback: %w", err)
	}
	fb.PRLinks = []string{}
	if sugAt.Valid {
		v := &CXSuggestionView{SuggestedAt: sugAt.String, PRLinks: []string{}}
		if sugFeature.Valid {
			v.FeatureID = &sugFeature.String
		}
		if sugKind.Valid {
			v.Kind = &sugKind.String
		}
		if conf.Valid {
			v.Confidence = &conf.Float64
		}
		if reason.Valid {
			v.Reason = &reason.String
		}
		fb.Suggestion = v
	}
	return fb, nil
}

// fillCXLinks resolves feature ids to their root group and adds the group's
// title and PR links (the evidence links next to the Slack link).
func (s *SQLiteStore) fillCXLinks(ctx context.Context, list []CXFeedback) error {
	if len(list) == 0 {
		return nil
	}
	type group struct {
		root, title string
		links       []string
	}
	groups := map[string]*group{} // any feature id → its group
	rows, err := s.db.QueryContext(ctx, `SELECT f.id, COALESCE(f.merged_into, f.id), r.title FROM cx_features f
		JOIN cx_features r ON r.id = COALESCE(f.merged_into, f.id)`)
	if err != nil {
		return fmt.Errorf("cx feature groups: %w", err)
	}
	byRoot := map[string]*group{}
	for rows.Next() {
		var id, root, title string
		if err := rows.Scan(&id, &root, &title); err != nil {
			rows.Close()
			return fmt.Errorf("scan cx group: %w", err)
		}
		g := byRoot[root]
		if g == nil {
			g = &group{root: root, title: title, links: []string{}}
			byRoot[root] = g
		}
		groups[id] = g
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	prs, err := s.db.QueryContext(ctx, `SELECT feature_id, url FROM cx_prs ORDER BY merged_at, repo, number`)
	if err != nil {
		return fmt.Errorf("cx pr links: %w", err)
	}
	for prs.Next() {
		var fid, url string
		if err := prs.Scan(&fid, &url); err != nil {
			prs.Close()
			return fmt.Errorf("scan cx pr link: %w", err)
		}
		if g := groups[fid]; g != nil {
			g.links = append(g.links, url)
		}
	}
	prs.Close()
	if err := prs.Err(); err != nil {
		return err
	}
	resolve := func(id *string) (*string, *string, []string) {
		if id == nil {
			return nil, nil, []string{}
		}
		g := groups[*id]
		if g == nil {
			return nil, nil, []string{}
		}
		root, title := g.root, g.title
		return &root, &title, append([]string{}, g.links...)
	}
	for i := range list {
		fb := &list[i]
		fb.FeatureID, fb.FeatureTitle, fb.PRLinks = resolve(fb.FeatureID)
		if sg := fb.Suggestion; sg != nil {
			sg.FeatureID, sg.FeatureTitle, sg.PRLinks = resolve(sg.FeatureID)
		}
	}
	return nil
}

// CXFeedbackText is a message to send for candidates.
type CXFeedbackText struct {
	ID       string
	Text     string
	PostedAt string
}

// CXFeatureBrief is a root feature to offer as a candidate.
type CXFeatureBrief struct {
	ID         string
	Title      string
	ReleasedAt string
	PRTitles   []string
}

// CXSuggestMaterial is one candidate batch.
type CXSuggestMaterial struct {
	Feedback  []CXFeedbackText
	Features  []CXFeatureBrief
	Remaining int // messages still without a candidate after this batch
}

// CXSuggestMaterial picks the oldest pending messages without a candidate
// (with text) and the root features released within featureDays before the
// newest of them, newest first, at most maxFeatures.
func (s *SQLiteStore) CXSuggestMaterial(ctx context.Context, batch, maxFeatures, featureDays int) (CXSuggestMaterial, error) {
	var m CXSuggestMaterial
	rows, err := s.db.QueryContext(ctx, `SELECT id, text, posted_at FROM cx_feedback
		WHERE state = 'pending' AND suggested_at IS NULL AND text IS NOT NULL ORDER BY posted_at, id LIMIT ?`, batch)
	if err != nil {
		return m, fmt.Errorf("cx suggest feedback: %w", err)
	}
	for rows.Next() {
		var t CXFeedbackText
		if err := rows.Scan(&t.ID, &t.Text, &t.PostedAt); err != nil {
			rows.Close()
			return m, fmt.Errorf("scan cx suggest feedback: %w", err)
		}
		m.Feedback = append(m.Feedback, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return m, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM cx_feedback WHERE state = 'pending' AND suggested_at IS NULL AND text IS NOT NULL`).
		Scan(&m.Remaining); err != nil {
		return m, fmt.Errorf("count cx suggest: %w", err)
	}
	m.Remaining = max(m.Remaining-len(m.Feedback), 0)
	if len(m.Feedback) == 0 {
		return m, nil
	}
	newest := parseStoredTime(m.Feedback[len(m.Feedback)-1].PostedAt)
	from := formatTime(newest.Add(-time.Duration(featureDays) * 24 * time.Hour))
	all, err := s.ListCXFeatures(ctx)
	if err != nil {
		return m, err
	}
	for _, f := range all { // newest release first
		if f.ReleasedAt < from || f.ReleasedAt > formatTime(newest) {
			continue
		}
		b := CXFeatureBrief{ID: f.ID, Title: f.Title, ReleasedAt: f.ReleasedAt}
		for _, pr := range f.PRs {
			b.PRTitles = append(b.PRTitles, pr.Title)
		}
		m.Features = append(m.Features, b)
		if len(m.Features) >= maxFeatures {
			break
		}
	}
	return m, nil
}

// SaveCXSuggestions stores the candidates of one call. Every message of the
// batch is marked as sent (suggested_at), also those the model left out —
// they wait for the owner without a candidate instead of being resent.
func (s *SQLiteStore) SaveCXSuggestions(ctx context.Context, callID string, batch []string, sugg []CXSuggestion) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		ts := formatTime(s.now())
		for _, id := range batch {
			if _, err := tx.ExecContext(ctx, `UPDATE cx_feedback SET suggested_at = ?, suggest_call_id = ?, suggested_feature_id = NULL,
				suggested_kind = NULL, confidence = NULL, reason = NULL WHERE id = ? AND state = 'pending'`, ts, nullIfEmpty(callID), id); err != nil {
				return fmt.Errorf("mark cx suggested: %w", err)
			}
		}
		for _, sg := range sugg {
			if _, err := tx.ExecContext(ctx, `UPDATE cx_feedback SET suggested_feature_id = ?, suggested_kind = ?, confidence = ?, reason = ?
				WHERE id = ? AND state = 'pending'`, sg.FeatureID, sg.Kind, sg.Confidence, sg.Reason, sg.FeedbackID); err != nil {
				return fmt.Errorf("save cx suggestion: %w", err)
			}
		}
		return nil
	})
}

// CXDecision is the owner's decision on one message.
type CXDecision struct {
	Action    string  // approve | edit | discard | undo
	FeatureID *string // edit: the feature (nil = no particular feature)
	Kind      *string // edit: the kind
}

// DecideCXFeedback applies a decision: approve takes the candidate as is,
// edit takes the owner's feature and kind, discard marks the message as not
// feedback, undo returns any decision to pending. Only pending messages can
// be approved, edited or discarded.
func (s *SQLiteStore) DecideCXFeedback(ctx context.Context, id string, d CXDecision) (CXFeedback, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		fb, err := scanCXFeedback(tx.QueryRowContext(ctx, `SELECT `+cxFeedbackColumns+` FROM cx_feedback f WHERE f.id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		ts := formatTime(s.now())
		if d.Action == "undo" {
			if fb.State == CXPending {
				return invalid("cx.feedback_not_decided")
			}
			_, err := tx.ExecContext(ctx, `UPDATE cx_feedback SET state = 'pending', feature_id = NULL, kind = NULL, decided_at = NULL WHERE id = ?`, id)
			return wrapErr("undo cx feedback", err)
		}
		if fb.State != CXPending {
			return invalid("cx.feedback_decided")
		}
		state, feature, kind, err := s.cxDecisionValues(ctx, tx, fb, d)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE cx_feedback SET state = ?, feature_id = ?, kind = ?, decided_at = ? WHERE id = ?`, state, feature, kind, ts, id)
		return wrapErr("decide cx feedback", err)
	})
	if err != nil {
		return CXFeedback{}, err
	}
	return s.GetCXFeedback(ctx, id)
}

func (s *SQLiteStore) cxDecisionValues(ctx context.Context, tx *sql.Tx, fb CXFeedback, d CXDecision) (string, *string, *string, error) {
	switch d.Action {
	case "discard":
		return CXDiscarded, nil, nil, nil
	case "approve":
		sg := fb.Suggestion
		if sg == nil || sg.Kind == nil || !ValidCXKind(*sg.Kind) {
			return "", nil, nil, invalid("cx.no_suggestion")
		}
		if sg.FeatureID != nil {
			if err := s.cxFeatureFits(ctx, tx, *sg.FeatureID, fb.PostedAt); err != nil {
				return "", nil, nil, err
			}
		}
		return CXApproved, sg.FeatureID, sg.Kind, nil
	case "edit":
		if d.Kind == nil || !ValidCXKind(*d.Kind) {
			return "", nil, nil, invalid("cx.bad_kind")
		}
		if d.FeatureID != nil && *d.FeatureID != "" {
			if err := s.cxFeatureFits(ctx, tx, *d.FeatureID, fb.PostedAt); err != nil {
				return "", nil, nil, err
			}
			return CXEdited, d.FeatureID, d.Kind, nil
		}
		return CXEdited, nil, d.Kind, nil
	}
	return "", nil, nil, invalid("cx.unknown_decision", i18n.P("action", d.Action))
}

// cxFeatureFits: the feature exists and its group was released (merged) no
// later than the message — a message from before the release cannot be about it.
func (s *SQLiteStore) cxFeatureFits(ctx context.Context, tx *sql.Tx, featureID, postedAt string) error {
	root, err := s.cxRoot(ctx, tx, featureID)
	if errors.Is(err, ErrNotFound) {
		return invalid("cx.feature_missing")
	}
	if err != nil {
		return err
	}
	var released string
	if err := tx.QueryRowContext(ctx, `SELECT MIN(released_at) FROM cx_features WHERE id = ? OR merged_into = ?`, root, root).Scan(&released); err != nil {
		return fmt.Errorf("cx feature release: %w", err)
	}
	if released > postedAt {
		return invalid("cx.before_release")
	}
	return nil
}

// CXStatus is the count line of 설정 › CX 피드백.
type CXStatus struct {
	Features     int     `json:"features"`
	PRs          int     `json:"prs"`
	Feedback     int     `json:"feedback"`
	Pending      int     `json:"pending"`
	Unsuggested  int     `json:"unsuggested"`
	LastFeedback *string `json:"lastFeedbackAt"`
}

// CXStatus counts what was collected.
func (s *SQLiteStore) CXStatus(ctx context.Context) (CXStatus, error) {
	var st CXStatus
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM cx_features WHERE merged_into IS NULL),
		(SELECT COUNT(*) FROM cx_prs),
		(SELECT COUNT(*) FROM cx_feedback),
		(SELECT COUNT(*) FROM cx_feedback WHERE state = 'pending'),
		(SELECT COUNT(*) FROM cx_feedback WHERE state = 'pending' AND suggested_at IS NULL AND text IS NOT NULL),
		(SELECT MAX(created_at) FROM cx_feedback)`).Scan(&st.Features, &st.PRs, &st.Feedback, &st.Pending, &st.Unsuggested, &st.LastFeedback)
	return st, wrapErr("cx status", err)
}

// purgeCXTexts applies the raw-note rule to CX messages: the text of a
// decided message goes RawNotePurgeDays after the decision (the link and the
// decision stay). Pending messages keep their text.
func purgeCXTexts(ctx context.Context, tx *sql.Tx, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE cx_feedback SET text = NULL, reason = NULL WHERE text IS NOT NULL AND state != 'pending'
		AND decided_at IS NOT NULL AND decided_at <= ?`, formatTime(now.AddDate(0, 0, -RawNotePurgeDays)))
	return wrapErr("purge cx texts", err)
}
