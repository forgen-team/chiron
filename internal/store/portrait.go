package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// Portrait origins (022): ai = 초안(다시 만들기가 바꿈), lead = 팀장이 쓰거나 고침(다시 만들기가 두고 감).
const (
	OriginAI   = "ai"
	OriginLead = "lead"
)

// Portrait item kinds (portrait_items.kind).
const (
	PortraitLabel = "label" // 라벨 칩
	PortraitWorks = "works" // 잘 맞는 것
	PortraitAvoid = "avoid" // 피할 것
)

// PortraitField is one free-text part of the portrait with where it came from.
// Origin "" = nothing written yet.
type PortraitField struct {
	Origin   string  `json:"origin"`
	EditedAt *string `json:"editedAt"`
}

// PortraitFeedback is 피드백 주는 법: three either/or choices ("" = 모름) and a note.
type PortraitFeedback struct {
	Where       string   `json:"where"`  // public | private | ""
	How         string   `json:"how"`    // direct | question | ""
	Medium      string   `json:"medium"` // written | spoken | ""
	Note        string   `json:"note"`
	EvidenceIDs []string `json:"evidenceIds"`
	// Basis is each choice's why and evidence (032), by "where" | "how" | "medium".
	Basis map[string]PortraitWhy `json:"basis"`
	PortraitField
}

// PortraitWhy is the observed behaviour a judgment rests on and its evidence (032).
type PortraitWhy struct {
	Why         string   `json:"why"`
	EvidenceIDs []string `json:"evidenceIds"`
}

// PortraitTrait is one trait axis' summary written from all of its evidence (032).
type PortraitTrait struct {
	AxisKey     string   `json:"axisKey"`
	Text        string   `json:"text"`
	Why         string   `json:"why"`
	EvidenceIDs []string `json:"evidenceIds"`
}

// PortraitContract is the draft contract whose AI drafts carry why lines and
// trait summaries; an AI draft made with an older one is made again once.
const PortraitContract = "chiron.portrait.v2"

// PortraitPush is 밀어줄 방향.
type PortraitPush struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// Why is the observed behaviour the direction rests on (032; "" = 옛 초안·팀장이 고침).
	Why         string   `json:"why"`
	EvidenceIDs []string `json:"evidenceIds"`
	PortraitField
}

// PortraitItem is a label chip or a 대하는 법 line, on one trait axis.
type PortraitItem struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	AxisKey     string   `json:"axisKey"`
	Text        string   `json:"text"`
	Why         string   `json:"why"` // 관찰된 행동 한 구절(032)
	EvidenceIDs []string `json:"evidenceIds"`
	Origin      string   `json:"origin"`
	EditedAt    *string  `json:"editedAt"`
	CreatedAt   string   `json:"createdAt"`
}

// PortraitRecord is one member's stored portrait. A member without one reads
// as an empty record (Exists false).
type PortraitRecord struct {
	MemberID    string
	Exists      bool
	Line        string
	LineField   PortraitField
	Feedback    PortraitFeedback
	Push        PortraitPush
	Items       []PortraitItem // label, works, avoid — each in position order
	Traits      []PortraitTrait
	DraftedAt   *string
	DraftSource string
	// Contract is the draft contract of the last draft ("" before 032 or for a rule-based one).
	Contract  string
	UpdatedAt string
}

// GetPortrait reads one member's portrait (ErrNotFound when the member does not exist).
func (s *SQLiteStore) GetPortrait(ctx context.Context, memberID string) (PortraitRecord, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return PortraitRecord{}, err
	}
	all, err := s.portraits(ctx, `WHERE member_id = ?`, memberID)
	if err != nil {
		return PortraitRecord{}, err
	}
	if rec, ok := all[memberID]; ok {
		return rec, nil
	}
	return PortraitRecord{MemberID: memberID, Items: []PortraitItem{}, Traits: []PortraitTrait{},
		Feedback: PortraitFeedback{EvidenceIDs: []string{}, Basis: map[string]PortraitWhy{}}, Push: PortraitPush{EvidenceIDs: []string{}}}, nil
}

// ListPortraits reads every stored portrait, by member id.
func (s *SQLiteStore) ListPortraits(ctx context.Context) (map[string]PortraitRecord, error) {
	return s.portraits(ctx, "")
}

func (s *SQLiteStore) portraits(ctx context.Context, where string, args ...any) (map[string]PortraitRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT member_id, line, line_origin, line_edited_at,
		fb_where, fb_how, fb_medium, fb_note, fb_evidence_ids, fb_origin, fb_edited_at,
		push_title, push_body, push_evidence_ids, push_origin, push_edited_at, drafted_at, draft_source, updated_at,
		fb_basis, traits, COALESCE(contract, ''), push_why
		FROM member_portraits `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list portraits: %w", err)
	}
	out := map[string]PortraitRecord{}
	for rows.Next() {
		var r PortraitRecord
		var lineOrigin, fbOrigin, pushOrigin, source sql.NullString
		var fbIDs, pushIDs, fbBasis, traits string
		if err := rows.Scan(&r.MemberID, &r.Line, &lineOrigin, &r.LineField.EditedAt,
			&r.Feedback.Where, &r.Feedback.How, &r.Feedback.Medium, &r.Feedback.Note, &fbIDs, &fbOrigin, &r.Feedback.EditedAt,
			&r.Push.Title, &r.Push.Body, &pushIDs, &pushOrigin, &r.Push.EditedAt, &r.DraftedAt, &source, &r.UpdatedAt,
			&fbBasis, &traits, &r.Contract, &r.Push.Why); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan portrait: %w", err)
		}
		r.Exists = true
		r.LineField.Origin, r.Feedback.Origin, r.Push.Origin, r.DraftSource = lineOrigin.String, fbOrigin.String, pushOrigin.String, source.String
		r.Feedback.EvidenceIDs, r.Push.EvidenceIDs = idList(fbIDs), idList(pushIDs)
		r.Feedback.Basis, r.Traits = whyMap(fbBasis), traitList(traits)
		r.Items = []PortraitItem{}
		out[r.MemberID] = r
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("list portraits: %w", err)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list portraits: %w", err)
	}
	items, err := s.db.QueryContext(ctx, `SELECT id, member_id, kind, axis_key, text, why, evidence_ids, origin, edited_at, created_at
		FROM portrait_items `+where+` ORDER BY member_id, kind, position`, args...)
	if err != nil {
		return nil, fmt.Errorf("list portrait items: %w", err)
	}
	defer items.Close()
	for items.Next() {
		var it PortraitItem
		var member, ids string
		if err := items.Scan(&it.ID, &member, &it.Kind, &it.AxisKey, &it.Text, &it.Why, &ids, &it.Origin, &it.EditedAt, &it.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan portrait item: %w", err)
		}
		it.EvidenceIDs = idList(ids)
		if r, ok := out[member]; ok {
			r.Items = append(r.Items, it)
			out[member] = r
		}
	}
	return out, items.Err()
}

// SavePortrait replaces one member's portrait (row and items) as given.
// Items without an id get one; created_at is kept for ids already stored.
func (s *SQLiteStore) SavePortrait(ctx context.Context, rec PortraitRecord) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := memberExists(ctx, tx, rec.MemberID); err != nil {
			return err
		}
		now := formatTime(s.now())
		if _, err := tx.ExecContext(ctx, `INSERT INTO member_portraits (member_id, line, line_origin, line_edited_at,
			fb_where, fb_how, fb_medium, fb_note, fb_evidence_ids, fb_origin, fb_edited_at,
			push_title, push_body, push_evidence_ids, push_origin, push_edited_at, drafted_at, draft_source, updated_at,
			fb_basis, traits, contract, push_why)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(member_id) DO UPDATE SET line = excluded.line, line_origin = excluded.line_origin, line_edited_at = excluded.line_edited_at,
			fb_where = excluded.fb_where, fb_how = excluded.fb_how, fb_medium = excluded.fb_medium, fb_note = excluded.fb_note,
			fb_evidence_ids = excluded.fb_evidence_ids, fb_origin = excluded.fb_origin, fb_edited_at = excluded.fb_edited_at,
			push_title = excluded.push_title, push_body = excluded.push_body, push_evidence_ids = excluded.push_evidence_ids,
			push_origin = excluded.push_origin, push_edited_at = excluded.push_edited_at,
			drafted_at = excluded.drafted_at, draft_source = excluded.draft_source, updated_at = excluded.updated_at,
			fb_basis = excluded.fb_basis, traits = excluded.traits, contract = excluded.contract, push_why = excluded.push_why`,
			rec.MemberID, rec.Line, nullIfEmpty(rec.LineField.Origin), rec.LineField.EditedAt,
			rec.Feedback.Where, rec.Feedback.How, rec.Feedback.Medium, rec.Feedback.Note, idJSON(rec.Feedback.EvidenceIDs), nullIfEmpty(rec.Feedback.Origin), rec.Feedback.EditedAt,
			rec.Push.Title, rec.Push.Body, idJSON(rec.Push.EvidenceIDs), nullIfEmpty(rec.Push.Origin), rec.Push.EditedAt,
			rec.DraftedAt, nullIfEmpty(rec.DraftSource), now,
			jsonOr(rec.Feedback.Basis, "{}"), jsonOr(rec.Traits, "[]"), nullIfEmpty(rec.Contract), rec.Push.Why); err != nil {
			return fmt.Errorf("save portrait: %w", err)
		}
		created := map[string]string{}
		rows, err := tx.QueryContext(ctx, `SELECT id, created_at FROM portrait_items WHERE member_id = ?`, rec.MemberID)
		if err != nil {
			return fmt.Errorf("read portrait items: %w", err)
		}
		for rows.Next() {
			var id, at string
			if err := rows.Scan(&id, &at); err != nil {
				_ = rows.Close()
				return fmt.Errorf("scan portrait item: %w", err)
			}
			created[id] = at
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("read portrait items: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM portrait_items WHERE member_id = ?`, rec.MemberID); err != nil {
			return fmt.Errorf("clear portrait items: %w", err)
		}
		pos := map[string]int{}
		for _, it := range rec.Items {
			at, ok := created[it.ID]
			if it.ID == "" || !ok {
				it.ID, at = NewID(s.now()), now
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO portrait_items (id, member_id, kind, axis_key, text, why, evidence_ids, position, origin, edited_at, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, it.ID, rec.MemberID, it.Kind, it.AxisKey, it.Text, it.Why, idJSON(it.EvidenceIDs), pos[it.Kind], it.Origin, it.EditedAt, at); err != nil {
				return fmt.Errorf("save portrait item: %w", err)
			}
			pos[it.Kind]++
		}
		return nil
	})
}

func idList(s string) []string {
	out := []string{}
	if err := json.Unmarshal([]byte(s), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func idJSON(ids []string) string {
	if len(ids) == 0 {
		return "[]"
	}
	b, err := json.Marshal(ids)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func whyMap(s string) map[string]PortraitWhy {
	out := map[string]PortraitWhy{}
	if err := json.Unmarshal([]byte(s), &out); err != nil || out == nil {
		return map[string]PortraitWhy{}
	}
	return out
}

func traitList(s string) []PortraitTrait {
	out := []PortraitTrait{}
	if err := json.Unmarshal([]byte(s), &out); err != nil || out == nil {
		return []PortraitTrait{}
	}
	return out
}

// jsonOr is v as JSON, or empty when v is nil or cannot be encoded.
func jsonOr(v any, empty string) string {
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return empty
	}
	return string(b)
}
