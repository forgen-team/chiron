package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/forgen-team/chiron/internal/i18n"
)

// Interruption kinds (work_interruptions.kind).
var InterruptionKinds = map[string]bool{"incident": true, "review_wait": true, "leave": true, "oncall": true, "other": true}

// Interruption is a work_interruptions row: time taken out of focus hours.
// Planned ones (leave, on-call) come off the calendar up front.
type Interruption struct {
	ID         string   `json:"id"`
	MemberID   string   `json:"memberId"`
	WorkItemID *string  `json:"workItemId"`
	Kind       string   `json:"kind"`
	StartsOn   string   `json:"startsOn"`
	EndsOn     *string  `json:"endsOn"`
	Hours      *float64 `json:"hours"`
	Planned    bool     `json:"planned"`
	Note       *string  `json:"note"`
	CreatedAt  string   `json:"createdAt"`
}

// NewInterruption is a validated create request.
type NewInterruption struct {
	MemberID   string
	WorkItemID *string
	Kind       string
	StartsOn   string
	EndsOn     *string
	Hours      *float64
	Planned    bool
	Note       *string
}

const interruptionColumns = `id, member_id, work_item_id, kind, starts_on, ends_on, hours, planned, note, created_at`

// ListInterruptions returns a member's (or everyone's, memberID "")
// interruptions that end on or after since (stored layout; "" = all).
func (s *SQLiteStore) ListInterruptions(ctx context.Context, memberID, since string) ([]Interruption, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+interruptionColumns+` FROM work_interruptions
		WHERE (? = '' OR member_id = ?) AND (? = '' OR COALESCE(ends_on, starts_on) >= ?)
		ORDER BY starts_on, id`, memberID, memberID, since, since)
	if err != nil {
		return nil, fmt.Errorf("list interruptions: %w", err)
	}
	defer rows.Close()
	out := []Interruption{}
	for rows.Next() {
		var in Interruption
		if err := rows.Scan(&in.ID, &in.MemberID, &in.WorkItemID, &in.Kind, &in.StartsOn, &in.EndsOn, &in.Hours,
			&in.Planned, &in.Note, &in.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan interruption: %w", err)
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) CreateInterruption(ctx context.Context, in NewInterruption) (Interruption, error) {
	if err := memberExists(ctx, s.db, in.MemberID); err != nil {
		return Interruption{}, err
	}
	if in.WorkItemID != nil {
		w, err := getWorkItem(ctx, s.db, *in.WorkItemID)
		if err != nil || w.MemberID != in.MemberID {
			return Interruption{}, invalid("member.not_their_item")
		}
	}
	now := s.now()
	id := NewID(now)
	_, err := s.db.ExecContext(ctx, `INSERT INTO work_interruptions (`+interruptionColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.MemberID, in.WorkItemID, in.Kind, in.StartsOn, in.EndsOn, in.Hours, in.Planned, in.Note, formatTime(now))
	if err != nil {
		return Interruption{}, fmt.Errorf("create interruption: %w", err)
	}
	list, err := s.ListInterruptions(ctx, in.MemberID, "")
	if err != nil {
		return Interruption{}, err
	}
	for _, it := range list {
		if it.ID == id {
			return it, nil
		}
	}
	return Interruption{}, ErrNotFound
}

func (s *SQLiteStore) DeleteInterruption(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM work_interruptions WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete interruption: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("delete interruption: %w", err)
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Forecast is a fixed prediction (forecasts, D2). ModelDetail is JSON.
type Forecast struct {
	ID          string  `json:"id"`
	WorkItemID  *string `json:"workItemId"`
	MemberID    string  `json:"memberId"`
	MadeAt      string  `json:"madeAt"`
	P05Hours    float64 `json:"p05Hours"`
	P25Hours    float64 `json:"p25Hours"`
	P50Hours    float64 `json:"p50Hours"`
	P75Hours    float64 `json:"p75Hours"`
	P95Hours    float64 `json:"p95Hours"`
	P50Date     string  `json:"p50Date"`
	P90Date     string  `json:"p90Date"`
	ModelDetail string  `json:"modelDetail"`
}

const forecastColumns = `id, work_item_id, member_id, made_at, p05_hours, p25_hours, p50_hours, p75_hours, p95_hours,
	p50_date, p90_date, model_detail`

func scanForecast(row rowScanner) (Forecast, error) {
	var f Forecast
	err := row.Scan(&f.ID, &f.WorkItemID, &f.MemberID, &f.MadeAt, &f.P05Hours, &f.P25Hours, &f.P50Hours, &f.P75Hours,
		&f.P95Hours, &f.P50Date, &f.P90Date, &f.ModelDetail)
	return f, err
}

func (s *SQLiteStore) insertForecast(ctx context.Context, q queryer, f Forecast) (Forecast, error) {
	f.ID = NewID(s.now())
	f.MadeAt = formatTime(s.now())
	_, err := q.ExecContext(ctx, `INSERT INTO forecasts (`+forecastColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.WorkItemID, f.MemberID, f.MadeAt, f.P05Hours, f.P25Hours, f.P50Hours, f.P75Hours, f.P95Hours,
		f.P50Date, f.P90Date, f.ModelDetail)
	if err != nil {
		return Forecast{}, fmt.Errorf("save forecast: %w", err)
	}
	return f, nil
}

// SaveForecast stores a snapshot for an existing work item.
func (s *SQLiteStore) SaveForecast(ctx context.Context, f Forecast) (Forecast, error) {
	return s.insertForecast(ctx, s.db, f)
}

// FixAssignment is "결과 고정": in one transaction it creates the
// work item when the simulation was for a new one (or moves an existing
// planned item to the chosen member) and stores the forecast linked to it.
func (s *SQLiteStore) FixAssignment(ctx context.Context, item *NewWorkItem, existingID string, f Forecast) (WorkItem, Forecast, error) {
	var w WorkItem
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		if item != nil {
			w, err = s.insertWorkItem(ctx, tx, *item)
		} else {
			w, err = s.reassign(ctx, tx, existingID, f.MemberID)
		}
		if err != nil {
			return err
		}
		f.WorkItemID = &w.ID
		f, err = s.insertForecast(ctx, tx, f)
		return err
	})
	return w, f, err
}

// FixItem is one task of a fixed 배분안: a new item (New) or a recorded
// planned one moved to the forecast's member (ExistingID), and its forecast.
type FixItem struct {
	New        *NewWorkItem
	ExistingID string
	Forecast   Forecast
}

// FixBundle is "결과 고정" for a 배분안 (여러 일을 묶은 배분안): every
// item and its forecast in one transaction, so a chosen option is stored
// whole or not at all.
func (s *SQLiteStore) FixBundle(ctx context.Context, items []FixItem) ([]WorkItem, []Forecast, error) {
	ws := make([]WorkItem, 0, len(items))
	out := make([]Forecast, 0, len(items))
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		for _, it := range items {
			var w WorkItem
			var err error
			if it.New != nil {
				w, err = s.insertWorkItem(ctx, tx, *it.New)
			} else {
				w, err = s.reassign(ctx, tx, it.ExistingID, it.Forecast.MemberID)
			}
			if err != nil {
				return err
			}
			f := it.Forecast
			f.WorkItemID = &w.ID
			if f, err = s.insertForecast(ctx, tx, f); err != nil {
				return err
			}
			ws, out = append(ws, w), append(out, f)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return ws, out, nil
}

func (s *SQLiteStore) reassign(ctx context.Context, tx *sql.Tx, id, memberID string) (WorkItem, error) {
	w, err := getWorkItem(ctx, tx, id)
	if err != nil {
		return WorkItem{}, err
	}
	if w.Status != WorkPlanned {
		return WorkItem{}, invalid("work.pin_planned_only")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET member_id = ?, updated_at = ? WHERE id = ?`,
		memberID, formatTime(s.now()), id); err != nil {
		return WorkItem{}, fmt.Errorf("assign work item: %w", err)
	}
	return getWorkItem(ctx, tx, id)
}

// ListForecasts returns snapshots for one work item ("" = all), oldest first.
func (s *SQLiteStore) ListForecasts(ctx context.Context, workItemID string) ([]Forecast, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+forecastColumns+` FROM forecasts
		WHERE (? = '' OR work_item_id = ?) ORDER BY made_at, id`, workItemID, workItemID)
	if err != nil {
		return nil, fmt.Errorf("list forecasts: %w", err)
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

// CheckedForecast pairs a finished item's first fixed forecast with what
// actually happened (D2). [추정] The first snapshot is the one made before
// the work went on (fix or start), so later re-fixes cannot chase the result.
type CheckedForecast struct {
	Forecast
	TypeKey     string  `json:"typeKey"`
	ActualHours float64 `json:"actualHours"`
	FinishedAt  *string `json:"finishedAt"`
}

// ListCheckedForecasts returns, for every done item with a forecast, its
// earliest forecast and the actual hours. Only items of dev members count
// (배분·속도는 개발 직군만): other members' records stay, out of D2.
func (s *SQLiteStore) ListCheckedForecasts(ctx context.Context) ([]CheckedForecast, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT f.id, f.work_item_id, f.member_id, f.made_at, f.p05_hours, f.p25_hours,
		f.p50_hours, f.p75_hours, f.p95_hours, f.p50_date, f.p90_date, f.model_detail, w.type_key, w.actual_hours, w.finished_at
		FROM forecasts f JOIN work_items w ON w.id = f.work_item_id
		JOIN members m ON m.id = w.member_id AND m.job_family = 'dev'
		WHERE w.status = 'done' AND w.actual_hours IS NOT NULL
		  AND f.id = (SELECT f2.id FROM forecasts f2 WHERE f2.work_item_id = w.id ORDER BY f2.made_at, f2.id LIMIT 1)
		ORDER BY w.finished_at, w.id`)
	if err != nil {
		return nil, fmt.Errorf("list checked forecasts: %w", err)
	}
	defer rows.Close()
	out := []CheckedForecast{}
	for rows.Next() {
		var c CheckedForecast
		f := &c.Forecast
		if err := rows.Scan(&f.ID, &f.WorkItemID, &f.MemberID, &f.MadeAt, &f.P05Hours, &f.P25Hours, &f.P50Hours,
			&f.P75Hours, &f.P95Hours, &f.P50Date, &f.P90Date, &f.ModelDetail, &c.TypeKey, &c.ActualHours, &c.FinishedAt); err != nil {
			return nil, fmt.Errorf("scan checked forecast: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// EstimateReview is what a member said in a 1:1 about "this kind of work
// usually takes this long" (estimate_reviews).
type EstimateReview struct {
	ID             string   `json:"id"`
	MemberID       string   `json:"memberId"`
	TypeKey        string   `json:"typeKey"`
	ShownRatio     float64  `json:"shownRatio"`
	MemberView     string   `json:"memberView"`
	CorrectedRatio *float64 `json:"correctedRatio"`
	ReviewedAt     string   `json:"reviewedAt"`
}

func (s *SQLiteStore) CreateEstimateReview(ctx context.Context, in EstimateReview) (EstimateReview, error) {
	if err := devMember(ctx, s.db, in.MemberID); err != nil { // 추정 확인도 속도: 개발 직군만
		return EstimateReview{}, err
	}
	if _, err := s.getWorkType(ctx, s.db, in.TypeKey); err != nil {
		return EstimateReview{}, invalid("work.unknown_type", i18n.P("type", in.TypeKey))
	}
	in.ID = NewID(s.now())
	_, err := s.db.ExecContext(ctx, `INSERT INTO estimate_reviews (id, member_id, type_key, shown_ratio, member_view,
		corrected_ratio, reviewed_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		in.ID, in.MemberID, in.TypeKey, in.ShownRatio, in.MemberView, in.CorrectedRatio, in.ReviewedAt)
	if err != nil {
		return EstimateReview{}, fmt.Errorf("create estimate review: %w", err)
	}
	return in, nil
}

// ListEstimateReviews returns reviews newest first ("" = every member).
func (s *SQLiteStore) ListEstimateReviews(ctx context.Context, memberID string) ([]EstimateReview, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, member_id, type_key, shown_ratio, member_view, corrected_ratio, reviewed_at
		FROM estimate_reviews WHERE (? = '' OR member_id = ?) ORDER BY reviewed_at DESC, id DESC`, memberID, memberID)
	if err != nil {
		return nil, fmt.Errorf("list estimate reviews: %w", err)
	}
	defer rows.Close()
	out := []EstimateReview{}
	for rows.Next() {
		var e EstimateReview
		if err := rows.Scan(&e.ID, &e.MemberID, &e.TypeKey, &e.ShownRatio, &e.MemberView, &e.CorrectedRatio, &e.ReviewedAt); err != nil {
			return nil, fmt.Errorf("scan estimate review: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
