package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// 약속(v5 ⑥, 마이그레이션 026). 누구 몫: 팀장(lead) / 팀원(member).
const (
	PromiseLead   = "lead"
	PromiseMember = "member"
)

// Stored statuses (promises.status). 기한 지남·완료 후보는 저장하지 않고 읽을 때 State 로 정한다.
const (
	PromiseTodo  = "todo"
	PromiseDoing = "doing"
	PromiseDone  = "done"
)

// Read states (Promise.State): the four groups of the 약속 screen.
const (
	PromiseStateCandidate = "candidate" // 완료 후보 · 확인 필요
	PromiseStateLate      = "late"      // 기한 지남
	PromiseStateOpen      = "open"      // 진행 중
	PromiseStateDone      = "done"      // 끝남
)

// Link sources: j = Jira 이슈, g = GitHub PR.
const (
	LinkJira   = "j"
	LinkGitHub = "g"
)

// Promise is one promise as the screens read it.
type Promise struct {
	ID         string  `json:"id"`
	MemberID   string  `json:"memberId"`
	MemberName string  `json:"memberName"`
	Owner      string  `json:"owner"`
	Text       string  `json:"text"`
	DueOn      *string `json:"dueOn"`
	Link       *Link   `json:"link"`
	Status     string  `json:"status"`
	// State: candidate | late | open | done (오늘 기준).
	State       string  `json:"state"`
	MeetingID   *string `json:"meetingId"`
	CandidateAt *string `json:"candidateAt"`
	CarriedAt   *string `json:"carriedAt"`
	DoneAt      *string `json:"doneAt"`
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   string  `json:"updatedAt"`
}

// Link is the Jira issue or PR a promise follows.
type Link struct {
	Source    string  `json:"source"`
	Key       string  `json:"key"`
	State     *string `json:"state"`
	PrevState *string `json:"prevState"`
	CheckedAt *string `json:"checkedAt"`
}

// NewPromise is what POST /v1/members/{id}/promises stores. MeetingID is the
// 1:1 it was made in (1:1 진행 단계가 넘긴다), "" outside a 1:1.
type NewPromise struct {
	Owner      string
	Text       string
	DueOn      string
	LinkSource string
	LinkKey    string
	MeetingID  string
}

// PromisePatch is PATCH /v1/promises/{id}: only the fields given change.
// Status clears a pending 완료 후보 (확정 = done, 아직 = todo|doing).
// LinkKey "" (with LinkSource "") takes the link off; DueOn "" clears the date.
type PromisePatch struct {
	Text       *string
	Owner      *string
	DueOn      *string
	LinkSource *string
	LinkKey    *string
	Status     *string
}

// LinkUpdate is one state the collector saw for an issue or PR (④ activity
// events → ApplyLinkStates). State: todo|wip|review|done for Jira,
// open|merged|closed for GitHub. MemberID scopes it to that member's
// promises: a GitHub key "#N" repeats across repositories, so another
// member's PR #12 must not move this member's "#12".
type LinkUpdate struct {
	MemberID string
	Source   string
	// Repo: GitHub only, 'owner/repo' of the PR. A promise keyed 'owner/repo#N' follows only that
	// repository; an older bare '#N' key follows any.
	Repo  string
	Key   string
	State string
}

const promiseCols = `p.id, p.member_id, m.display_name, p.owner, p.text, p.due_on, p.link_source, p.link_key, p.link_state, p.link_prev_state,
	p.link_checked_at, p.status, p.meeting_id, p.candidate_at, p.carried_at, p.done_at, p.created_at, p.updated_at`

// ListPromises lists one member's promises (memberID != "") or every promise
// of the members you still work with (""). Order: 기한 가까운 순, 기한 없는 것은 뒤에.
func (s *SQLiteStore) ListPromises(ctx context.Context, memberID string) ([]Promise, error) {
	where, args := `WHERE m.archived_at IS NULL`, []any{}
	if memberID != "" {
		if err := memberExists(ctx, s.db, memberID); err != nil {
			return nil, err
		}
		where, args = `WHERE p.member_id = ?`, []any{memberID}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+promiseCols+` FROM promises p JOIN members m ON m.id = p.member_id `+where+`
		ORDER BY p.due_on IS NULL, p.due_on, p.created_at`, args...)
	if err != nil {
		return nil, fmt.Errorf("list promises: %w", err)
	}
	defer rows.Close()
	today := s.now().Format(time.DateOnly)
	out := []Promise{}
	for rows.Next() {
		p, err := scanPromise(rows, today)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPromise reads one promise (ErrNotFound when there is none).
func (s *SQLiteStore) GetPromise(ctx context.Context, id string) (Promise, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+promiseCols+` FROM promises p JOIN members m ON m.id = p.member_id WHERE p.id = ?`, id)
	p, err := scanPromise(row, s.now().Format(time.DateOnly))
	if errors.Is(err, sql.ErrNoRows) {
		return Promise{}, ErrNotFound
	}
	return p, err
}

// AddPromise stores a new promise (status todo).
func (s *SQLiteStore) AddPromise(ctx context.Context, memberID string, in NewPromise) (Promise, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return Promise{}, err
	}
	if err := checkPromiseOwner(in.Owner); err != nil {
		return Promise{}, err
	}
	if in.MeetingID != "" {
		var owner string
		err := s.db.QueryRowContext(ctx, `SELECT member_id FROM meetings WHERE id = ?`, in.MeetingID).Scan(&owner)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != memberID) {
			return Promise{}, invalid("promise.bad_meeting")
		}
		if err != nil {
			return Promise{}, fmt.Errorf("check meeting: %w", err)
		}
	}
	if in.LinkSource == LinkGitHub {
		key, err := resolvePRKey(ctx, s.db, memberID, in.LinkKey)
		if err != nil {
			return Promise{}, err
		}
		in.LinkKey = key
	}
	now := s.now()
	id, at := NewID(now), formatTime(now)
	_, err := s.db.ExecContext(ctx, `INSERT INTO promises (id, member_id, owner, text, due_on, link_source, link_key, status, meeting_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'todo', ?, ?, ?)`,
		id, memberID, in.Owner, in.Text, nullIfEmpty(in.DueOn), nullIfEmpty(in.LinkSource), nullIfEmpty(in.LinkKey), nullIfEmpty(in.MeetingID), at, at)
	if err != nil {
		return Promise{}, fmt.Errorf("add promise: %w", err)
	}
	return s.GetPromise(ctx, id)
}

// UpdatePromise changes what the patch gives. A status change settles a 완료
// 후보: done stamps done_at, anything else clears it.
func (s *SQLiteStore) UpdatePromise(ctx context.Context, id string, in PromisePatch) (Promise, error) {
	set, args := []string{}, []any{}
	add := func(col string, v any) { set = append(set, col+" = ?"); args = append(args, v) }
	if in.Text != nil {
		add("text", *in.Text)
	}
	if in.Owner != nil {
		if err := checkPromiseOwner(*in.Owner); err != nil {
			return Promise{}, err
		}
		add("owner", *in.Owner)
	}
	if in.DueOn != nil {
		add("due_on", nullIfEmpty(*in.DueOn))
	}
	if in.LinkKey != nil {
		src, key := "", *in.LinkKey
		if in.LinkSource != nil {
			src = *in.LinkSource
		}
		if src == LinkGitHub {
			var memberID string
			err := s.db.QueryRowContext(ctx, `SELECT member_id FROM promises WHERE id = ?`, id).Scan(&memberID)
			if errors.Is(err, sql.ErrNoRows) {
				return Promise{}, ErrNotFound
			}
			if err != nil {
				return Promise{}, fmt.Errorf("promise member: %w", err)
			}
			if key, err = resolvePRKey(ctx, s.db, memberID, key); err != nil {
				return Promise{}, err
			}
		}
		add("link_source", nullIfEmpty(src))
		add("link_key", nullIfEmpty(key))
		set = append(set, "link_state = NULL", "link_prev_state = NULL", "link_checked_at = NULL")
	}
	now := formatTime(s.now())
	if in.Status != nil {
		switch *in.Status {
		case PromiseDone:
			add("status", PromiseDone)
			set = append(set, "done_at = COALESCE(done_at, ?)", "candidate_at = NULL")
			args = append(args, now)
		case PromiseTodo, PromiseDoing:
			add("status", *in.Status)
			set = append(set, "done_at = NULL", "candidate_at = NULL")
		default:
			return Promise{}, invalid("promise.bad_status")
		}
	}
	if len(set) == 0 {
		return s.GetPromise(ctx, id)
	}
	add("updated_at", now)
	args = append(args, id)
	res, err := s.db.ExecContext(ctx, `UPDATE promises SET `+strings.Join(set, ", ")+` WHERE id = ?`, args...)
	if err != nil {
		return Promise{}, fmt.Errorf("update promise: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Promise{}, ErrNotFound
	}
	return s.GetPromise(ctx, id)
}

// CarryPromise marks a promise for the next 1:1 (다음 1:1 로 넘김). Again is a no-op.
func (s *SQLiteStore) CarryPromise(ctx context.Context, id string) (Promise, error) {
	now := formatTime(s.now())
	res, err := s.db.ExecContext(ctx, `UPDATE promises SET carried_at = COALESCE(carried_at, ?), updated_at = ? WHERE id = ?`, now, now, id)
	if err != nil {
		return Promise{}, fmt.Errorf("carry promise: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Promise{}, ErrNotFound
	}
	return s.GetPromise(ctx, id)
}

// DeletePromise removes a promise written by mistake.
func (s *SQLiteStore) DeletePromise(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM promises WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete promise: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ApplyLinkStates follows linked issues and PRs (④ 수집기 활동 → 약속). For each
// unfinished promise of that member on that key whose state changed: the
// state moves (이전 상태는 prev 로), work started moves todo → doing, and
// done/merged makes it a 완료 후보 — 끝남은 팀장이 확정한다. Returns how many
// promises changed.
func (s *SQLiteStore) ApplyLinkStates(ctx context.Context, updates []LinkUpdate) (int, error) {
	changed := 0
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		n, err := applyLinkStates(ctx, tx, updates, s.now())
		changed = n
		return err
	})
	return changed, err
}

func applyLinkStates(ctx context.Context, q queryer, updates []LinkUpdate, at time.Time) (int, error) {
	now := formatTime(at)
	changed := 0
	for _, u := range updates {
		if u.MemberID == "" {
			return changed, fmt.Errorf("apply link state %s: no member", u.Key)
		}
		finished := u.State == "done" || u.State == "merged"
		started := u.State == "wip" || u.State == "review" || u.State == "open"
		res, err := q.ExecContext(ctx, `UPDATE promises SET
			link_prev_state = link_state, link_state = ?, link_checked_at = ?,
			status = CASE WHEN ? AND status = 'todo' THEN 'doing' ELSE status END,
			candidate_at = CASE WHEN ? THEN COALESCE(candidate_at, ?) ELSE NULL END,
			updated_at = ?
			WHERE member_id = ? AND link_source = ? AND link_key IN (?, ?) AND status != 'done' AND (link_state IS NULL OR link_state != ?)`,
			u.State, now, started, finished, now, now, u.MemberID, u.Source, u.Key, u.Repo+u.Key, u.State)
		if err != nil {
			return changed, fmt.Errorf("apply link state %s: %w", u.Key, err)
		}
		n, _ := res.RowsAffected()
		changed += int(n)
	}
	return changed, nil
}

func checkPromiseOwner(owner string) error {
	if owner != PromiseLead && owner != PromiseMember {
		return invalid("promise.bad_owner")
	}
	return nil
}

func scanPromise(r rowScanner, today string) (Promise, error) {
	var p Promise
	var src, key sql.NullString
	var lstate, lprev, lchecked sql.NullString
	if err := r.Scan(&p.ID, &p.MemberID, &p.MemberName, &p.Owner, &p.Text, &p.DueOn, &src, &key, &lstate, &lprev,
		&lchecked, &p.Status, &p.MeetingID, &p.CandidateAt, &p.CarriedAt, &p.DoneAt, &p.CreatedAt, &p.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return p, err
		}
		return p, fmt.Errorf("scan promise: %w", err)
	}
	if key.Valid && src.Valid {
		p.Link = &Link{Source: src.String, Key: key.String, State: nullStrPtr(lstate), PrevState: nullStrPtr(lprev), CheckedAt: nullStrPtr(lchecked)}
	}
	p.State = promiseState(p, today)
	return p, nil
}

func promiseState(p Promise, today string) string {
	switch {
	case p.Status == PromiseDone:
		return PromiseStateDone
	case p.CandidateAt != nil:
		return PromiseStateCandidate
	case p.DueOn != nil && *p.DueOn < today:
		return PromiseStateLate
	default:
		return PromiseStateOpen
	}
}

func nullStrPtr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}
