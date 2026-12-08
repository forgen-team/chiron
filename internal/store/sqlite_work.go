package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/i18n"
)

// WorkCalcDays [제안값 보존, O5]: 끝난 지 180일 지난 일 기록은 계산(배분 적합·
// 추정 점검 D2·신호 delay_streak)에서 뺀다. 지우지는 않는다. forecast.Fit 의 이력 창과 같은 값.
const WorkCalcDays = forecast.DefaultHistoryWindowDays

// WorkCalcExcluded: the item finished more than WorkCalcDays ago (the same
// fractional-day test as forecast.Fit), so no calculation uses it.
func WorkCalcExcluded(status string, finishedAt *string, now time.Time) bool {
	if status != WorkDone || finishedAt == nil {
		return false
	}
	fin := parseStoredTime(*finishedAt)
	return !fin.IsZero() && now.Sub(fin).Hours()/24 > float64(WorkCalcDays)
}

// WorkType is a kind of work speed is tracked per (work_types).
type WorkType struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Archived bool   `json:"archived"`
}

// Work item statuses (work_items.status).
const (
	WorkPlanned    = "planned"
	WorkInProgress = "in_progress"
	WorkDone       = "done"
	WorkDropped    = "dropped"
)

// WorkItem is one recorded piece of work. Hours are focus time;
// ActualHours leaves interruptions out.
type WorkItem struct {
	ID            string   `json:"id"`
	MemberID      string   `json:"memberId"`
	TypeKey       string   `json:"typeKey"`
	Title         string   `json:"title"`
	EstimateHours float64  `json:"estimateHours"`
	EstimateBy    string   `json:"estimateBy"`
	StartedAt     *string  `json:"startedAt"`
	FinishedAt    *string  `json:"finishedAt"`
	ActualHours   *float64 `json:"actualHours"`
	Status        string   `json:"status"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
	// ExternalRef is the PR/issue link (https only, 화면에 링크만 — 시각은 읽지 않음).
	ExternalRef *string `json:"externalRef"`
	// CalcExcluded: 끝난 지 WorkCalcDays 지나 계산에서 빠짐(화면에 '계산 제외').
	CalcExcluded bool `json:"calcExcluded"`
}

// NewWorkItem is a validated create request.
type NewWorkItem struct {
	MemberID      string
	TypeKey       string
	Title         string
	EstimateHours float64
	EstimateBy    string
	Status        string
	StartedAt     *string
	FinishedAt    *string
	ActualHours   *float64
	ExternalRef   *string
}

// WorkItemPatch changes only the non-nil fields.
type WorkItemPatch struct {
	MemberID      *string
	TypeKey       *string
	Title         *string
	EstimateHours *float64
	EstimateBy    *string
	Status        *string
	StartedAt     *string
	FinishedAt    *string
	ActualHours   *float64
	// ExternalRef: "" clears the link.
	ExternalRef *string
}

// WorkItemFilter narrows ListWorkItems; empty fields match everything.
type WorkItemFilter struct {
	MemberID string
	Statuses []string
}

// ListWorkTypes returns work types by label (archived ones only when asked).
func (s *SQLiteStore) ListWorkTypes(ctx context.Context, withArchived bool) ([]WorkType, error) {
	q := `SELECT key, label, archived FROM work_types`
	if !withArchived {
		q += ` WHERE archived = 0`
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY label, key`)
	if err != nil {
		return nil, fmt.Errorf("list work types: %w", err)
	}
	defer rows.Close()
	out := []WorkType{}
	for rows.Next() {
		var t WorkType
		if err := rows.Scan(&t.Key, &t.Label, &t.Archived); err != nil {
			return nil, fmt.Errorf("scan work type: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CreateWorkType adds a type; the key is generated (labels are free text).
func (s *SQLiteStore) CreateWorkType(ctx context.Context, label string) (WorkType, error) {
	var dup int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM work_types WHERE label = ?`, label).Scan(&dup); err != nil {
		return WorkType{}, fmt.Errorf("check work type: %w", err)
	}
	if dup > 0 {
		return WorkType{}, invalid("work.type_duplicate", i18n.P("label", label))
	}
	t := WorkType{Key: "wt_" + strings.ToLower(NewID(s.now())), Label: label}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO work_types (key, label) VALUES (?, ?)`, t.Key, t.Label); err != nil {
		return WorkType{}, fmt.Errorf("create work type: %w", err)
	}
	return t, nil
}

// UpdateWorkType renames or (un)archives a type. Archived types keep their
// history and stay in the fit; they only leave the pickers.
func (s *SQLiteStore) UpdateWorkType(ctx context.Context, key string, label *string, archived *bool) (WorkType, error) {
	if label != nil {
		if _, err := s.db.ExecContext(ctx, `UPDATE work_types SET label = ? WHERE key = ?`, *label, key); err != nil {
			return WorkType{}, fmt.Errorf("rename work type: %w", err)
		}
	}
	if archived != nil {
		if _, err := s.db.ExecContext(ctx, `UPDATE work_types SET archived = ? WHERE key = ?`, *archived, key); err != nil {
			return WorkType{}, fmt.Errorf("archive work type: %w", err)
		}
	}
	return s.getWorkType(ctx, s.db, key)
}

func (s *SQLiteStore) getWorkType(ctx context.Context, q queryer, key string) (WorkType, error) {
	var t WorkType
	err := q.QueryRowContext(ctx, `SELECT key, label, archived FROM work_types WHERE key = ?`, key).Scan(&t.Key, &t.Label, &t.Archived)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkType{}, ErrNotFound
	}
	if err != nil {
		return WorkType{}, fmt.Errorf("get work type: %w", err)
	}
	return t, nil
}

// activeType checks a type a new or moved work item may use.
func (s *SQLiteStore) activeType(ctx context.Context, q queryer, key string) error {
	t, err := s.getWorkType(ctx, q, key)
	if errors.Is(err, ErrNotFound) {
		return invalid("work.unknown_type", i18n.P("type", key))
	}
	if err != nil {
		return err
	}
	if t.Archived {
		return invalid("work.type_archived", i18n.P("label", t.Label))
	}
	return nil
}

const workItemColumns = `id, member_id, type_key, title, estimate_hours, estimate_by, started_at, finished_at,
	actual_hours, status, external_ref, created_at, updated_at`

func scanWorkItem(row rowScanner) (WorkItem, error) {
	var w WorkItem
	err := row.Scan(&w.ID, &w.MemberID, &w.TypeKey, &w.Title, &w.EstimateHours, &w.EstimateBy, &w.StartedAt, &w.FinishedAt,
		&w.ActualHours, &w.Status, &w.ExternalRef, &w.CreatedAt, &w.UpdatedAt)
	return w, err
}

// ListWorkItems returns work newest first. Order never depends on speed.
func (s *SQLiteStore) ListWorkItems(ctx context.Context, f WorkItemFilter) ([]WorkItem, error) {
	where, args := []string{"1 = 1"}, []any{}
	if f.MemberID != "" {
		where, args = append(where, "member_id = ?"), append(args, f.MemberID)
	}
	if len(f.Statuses) > 0 {
		where = append(where, "status IN (?"+strings.Repeat(", ?", len(f.Statuses)-1)+")")
		for _, st := range f.Statuses {
			args = append(args, st)
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+workItemColumns+` FROM work_items WHERE `+strings.Join(where, " AND ")+
		` ORDER BY created_at DESC, rowid DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("list work items: %w", err)
	}
	defer rows.Close()
	out := []WorkItem{}
	for rows.Next() {
		w, err := scanWorkItem(rows)
		if err != nil {
			return nil, fmt.Errorf("scan work item: %w", err)
		}
		w.CalcExcluded = WorkCalcExcluded(w.Status, w.FinishedAt, s.now())
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) GetWorkItem(ctx context.Context, id string) (WorkItem, error) {
	return getWorkItem(ctx, s.db, id)
}

func getWorkItem(ctx context.Context, q queryer, id string) (WorkItem, error) {
	w, err := scanWorkItem(q.QueryRowContext(ctx, `SELECT `+workItemColumns+` FROM work_items WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return WorkItem{}, ErrNotFound
	}
	if err != nil {
		return WorkItem{}, fmt.Errorf("get work item: %w", err)
	}
	return w, nil
}

func (s *SQLiteStore) CreateWorkItem(ctx context.Context, in NewWorkItem) (WorkItem, error) {
	var out WorkItem
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = s.insertWorkItem(ctx, tx, in)
		return err
	})
	// same rule as the list (a record entered long after it finished is excluded at once)
	out.CalcExcluded = WorkCalcExcluded(out.Status, out.FinishedAt, s.now())
	return out, err
}

func (s *SQLiteStore) insertWorkItem(ctx context.Context, tx *sql.Tx, in NewWorkItem) (WorkItem, error) {
	if err := devMember(ctx, tx, in.MemberID); err != nil {
		return WorkItem{}, err
	}
	if err := s.activeType(ctx, tx, in.TypeKey); err != nil {
		return WorkItem{}, err
	}
	now := s.now()
	ts := formatTime(now)
	w := WorkItem{Status: in.Status, StartedAt: in.StartedAt, FinishedAt: in.FinishedAt, ActualHours: in.ActualHours}
	if err := s.applyStatusRules(&w); err != nil {
		return WorkItem{}, err
	}
	id := NewID(now)
	_, err := tx.ExecContext(ctx, `INSERT INTO work_items (`+workItemColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.MemberID, in.TypeKey, in.Title, in.EstimateHours, in.EstimateBy, w.StartedAt, w.FinishedAt,
		w.ActualHours, w.Status, in.ExternalRef, ts, ts)
	if err != nil {
		return WorkItem{}, fmt.Errorf("create work item: %w", err)
	}
	return getWorkItem(ctx, tx, id)
}

// applyStatusRules fills the timestamps a status implies: in progress gets
// a start, done needs actual focus hours and gets a finish.
func (s *SQLiteStore) applyStatusRules(w *WorkItem) error {
	now := formatTime(s.now())
	switch w.Status {
	case WorkInProgress:
		if w.StartedAt == nil {
			w.StartedAt = &now
		}
	case WorkDone:
		if w.ActualHours == nil || *w.ActualHours <= 0 {
			return invalid("work.actual_required")
		}
		if w.FinishedAt == nil {
			w.FinishedAt = &now
		}
	case WorkPlanned, WorkDropped:
	default:
		return invalid("work.unknown_status_value", i18n.P("status", w.Status))
	}
	return nil
}

// UpdateWorkItem applies the patch and returns the item before and after.
func (s *SQLiteStore) UpdateWorkItem(ctx context.Context, id string, p WorkItemPatch) (before, after WorkItem, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if before, err = getWorkItem(ctx, tx, id); err != nil {
			return err
		}
		w, err := s.patched(ctx, tx, before, p)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE work_items SET member_id = ?, type_key = ?, title = ?, estimate_hours = ?,
			estimate_by = ?, started_at = ?, finished_at = ?, actual_hours = ?, status = ?, external_ref = ?, updated_at = ? WHERE id = ?`,
			w.MemberID, w.TypeKey, w.Title, w.EstimateHours, w.EstimateBy, w.StartedAt, w.FinishedAt, w.ActualHours,
			w.Status, w.ExternalRef, formatTime(s.now()), id)
		if err != nil {
			return fmt.Errorf("update work item: %w", err)
		}
		after, err = getWorkItem(ctx, tx, id)
		return err
	})
	after.CalcExcluded = WorkCalcExcluded(after.Status, after.FinishedAt, s.now())
	return before, after, err
}

func (s *SQLiteStore) patched(ctx context.Context, tx *sql.Tx, w WorkItem, p WorkItemPatch) (WorkItem, error) {
	if p.MemberID != nil && *p.MemberID != w.MemberID {
		if err := devMember(ctx, tx, *p.MemberID); errors.Is(err, ErrNotFound) {
			return w, invalid("work.assignee_not_found")
		} else if err != nil {
			return w, err
		}
		w.MemberID = *p.MemberID
	}
	if p.TypeKey != nil && *p.TypeKey != w.TypeKey {
		if err := s.activeType(ctx, tx, *p.TypeKey); err != nil {
			return w, err
		}
		w.TypeKey = *p.TypeKey
	}
	setIf(&w.Title, p.Title)
	setIf(&w.EstimateHours, p.EstimateHours)
	setIf(&w.EstimateBy, p.EstimateBy)
	setIf(&w.Status, p.Status)
	if p.StartedAt != nil {
		w.StartedAt = p.StartedAt
	}
	if p.FinishedAt != nil {
		w.FinishedAt = p.FinishedAt
	}
	if p.ActualHours != nil {
		w.ActualHours = p.ActualHours
	}
	if p.ExternalRef != nil {
		w.ExternalRef = nil
		if *p.ExternalRef != "" {
			w.ExternalRef = p.ExternalRef
		}
	}
	return w, s.applyStatusRules(&w)
}

func setIf[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// WorkItemRestore is everything a deleted work item took with it, handed back
// to the caller at delete time so "되돌리기" can put it back whole: the row, its
// fixed forecasts (추정 점검 기록) and the ids of the interruptions / interventions
// that pointed at it. The server keeps no copy — a deleted record leaves no
// trace here (설계 삭제·보존), the undo token lives only in the caller.
type WorkItemRestore struct {
	Item            WorkItem   `json:"item"`
	Forecasts       []Forecast `json:"forecasts"`
	InterruptionIDs []string   `json:"interruptionIds"`
	InterventionIDs []string   `json:"interventionIds"`
}

// DeleteWorkItem removes the item (its forecasts go with it, interruptions and
// interventions keep their rows with the link cleared) and returns what is
// needed to RestoreWorkItem.
func (s *SQLiteStore) DeleteWorkItem(ctx context.Context, id string) (WorkItemRestore, error) {
	var out WorkItemRestore
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		w, err := getWorkItem(ctx, tx, id)
		if err != nil {
			return err
		}
		out = WorkItemRestore{Item: w, Forecasts: []Forecast{}, InterruptionIDs: []string{}, InterventionIDs: []string{}}
		if out.Forecasts, err = forecastsOf(ctx, tx, id); err != nil {
			return err
		}
		if out.InterruptionIDs, err = idsLinked(ctx, tx, `SELECT id FROM work_interruptions WHERE work_item_id = ?`, id); err != nil {
			return err
		}
		if out.InterventionIDs, err = idsLinked(ctx, tx, `SELECT id FROM interventions WHERE related_work_item_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM work_items WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete work item: %w", err)
		}
		return nil
	})
	return out, err
}

func forecastsOf(ctx context.Context, q queryer, itemID string) ([]Forecast, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+forecastColumns+` FROM forecasts WHERE work_item_id = ? ORDER BY made_at, id`, itemID)
	if err != nil {
		return nil, fmt.Errorf("list item forecasts: %w", err)
	}
	defer rows.Close()
	out := []Forecast{}
	for rows.Next() {
		f, err := scanForecast(rows)
		if err != nil {
			return nil, fmt.Errorf("scan forecast: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func idsLinked(ctx context.Context, q queryer, query, itemID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, itemID)
	if err != nil {
		return nil, fmt.Errorf("list linked rows: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan linked row: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// RestoreWorkItem puts a deleted item back from the snapshot DeleteWorkItem
// returned: same id and times, its forecasts, and the interruption /
// intervention links that are still free (a row someone linked elsewhere in
// the meantime, or that was deleted, is left alone). All or nothing.
func (s *SQLiteStore) RestoreWorkItem(ctx context.Context, r WorkItemRestore) (WorkItem, error) {
	w := r.Item
	var out WorkItem
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if w.ID == "" {
			return invalid("work.restore_empty")
		}
		if _, err := getWorkItem(ctx, tx, w.ID); err == nil {
			return invalid("work.restore_exists")
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		if err := memberExists(ctx, tx, w.MemberID); errors.Is(err, ErrNotFound) {
			return invalid("work.restore_no_member")
		} else if err != nil {
			return err
		}
		// 보관한 일 종류에도 되살릴 수 있다(원래 있던 기록이므로 activeType 은 보지 않는다).
		if _, err := s.getWorkType(ctx, tx, w.TypeKey); errors.Is(err, ErrNotFound) {
			return invalid("work.unknown_type", i18n.P("type", w.TypeKey))
		} else if err != nil {
			return err
		}
		if err := s.applyStatusRules(&w); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO work_items (`+workItemColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			w.ID, w.MemberID, w.TypeKey, w.Title, w.EstimateHours, w.EstimateBy, w.StartedAt, w.FinishedAt,
			w.ActualHours, w.Status, w.ExternalRef, w.CreatedAt, w.UpdatedAt); err != nil {
			return fmt.Errorf("restore work item: %w", err)
		}
		for _, f := range r.Forecasts {
			if err := memberExists(ctx, tx, f.MemberID); err != nil {
				return invalid("work.forecast_member_missing")
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO forecasts (`+forecastColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				f.ID, w.ID, f.MemberID, f.MadeAt, f.P05Hours, f.P25Hours, f.P50Hours, f.P75Hours, f.P95Hours,
				f.P50Date, f.P90Date, f.ModelDetail); err != nil {
				return fmt.Errorf("restore forecast: %w", err)
			}
		}
		for _, id := range r.InterruptionIDs {
			if _, err := tx.ExecContext(ctx, `UPDATE work_interruptions SET work_item_id = ?
				WHERE id = ? AND work_item_id IS NULL AND member_id = ?`, w.ID, id, w.MemberID); err != nil {
				return fmt.Errorf("relink interruption: %w", err)
			}
		}
		for _, id := range r.InterventionIDs {
			if _, err := tx.ExecContext(ctx, `UPDATE interventions SET related_work_item_id = ?
				WHERE id = ? AND related_work_item_id IS NULL AND member_id = ?`, w.ID, id, w.MemberID); err != nil {
				return fmt.Errorf("relink intervention: %w", err)
			}
		}
		var err error
		out, err = getWorkItem(ctx, tx, w.ID)
		return err
	})
	out.CalcExcluded = WorkCalcExcluded(out.Status, out.FinishedAt, s.now())
	return out, err
}
