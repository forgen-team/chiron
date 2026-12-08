package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// Retention defaults (O6) [제안값].
const (
	RawNotePurgeDays    = 90 // "근거 승인 후 90일 뒤 원문 삭제" 옵션 (O5)
	AICallRetentionDays = 90 // ai_calls 는 90일 뒤 자동 삭제
	ArchivedNoticeDays  = 30 // 함께 일하지 않게 된 팀원: 30일 뒤 안내, 이후 30일마다 다시 (O6)
)

// Raw note policies (settings 'retention.raw_note').
const (
	RawNoteKeep  = "keep"      // 계속 보관 (O5 기본)
	RawNotePurge = "purge_90d" // 근거 승인 후 90일 뒤 원문 삭제
)

const (
	settingRawNote       = "retention.raw_note"
	settingArchivedLater = "archived_notice_later" // JSON {member_id: 다시 안내할 시각}
)

// Retention is the 설정 › 데이터 state.
type Retention struct {
	RawNote          string `json:"rawNote"`
	RawNotePurgeDays int    `json:"rawNotePurgeDays"`
	ScheduledPurges  int    `json:"scheduledPurges"` // 원문 삭제 예정인 면담 기록 수
	AICallDays       int    `json:"aiCallDays"`
}

func getSetting(ctx context.Context, q queryer, key string) (string, bool, error) {
	var v string
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read setting %s: %w", key, err)
	}
	return v, true, nil
}

func putSetting(ctx context.Context, q queryer, key, value string) error {
	if _, err := q.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		return fmt.Errorf("write setting %s: %w", key, err)
	}
	return nil
}

// GetRetention reads the retention settings.
func (s *SQLiteStore) GetRetention(ctx context.Context) (Retention, error) {
	r := Retention{RawNote: RawNoteKeep, RawNotePurgeDays: RawNotePurgeDays, AICallDays: AICallRetentionDays}
	v, ok, err := getSetting(ctx, s.db, settingRawNote)
	if err != nil {
		return r, err
	}
	if ok {
		r.RawNote = v
	}
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM meetings WHERE raw_note IS NOT NULL AND raw_note_purge_at IS NOT NULL`).Scan(&r.ScheduledPurges)
	if err != nil {
		return r, fmt.Errorf("count scheduled purges: %w", err)
	}
	return r, nil
}

// SetRawNotePolicy changes the O5 option, logs it in tuning_log and applies
// it at once (purge dates are set or cleared).
func (s *SQLiteStore) SetRawNotePolicy(ctx context.Context, policy string) (Retention, error) {
	if policy != RawNoteKeep && policy != RawNotePurge {
		return Retention{}, invalid("settings.unknown_retention", i18n.P("policy", policy))
	}
	before, err := s.GetRetention(ctx)
	if err != nil {
		return Retention{}, err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := putSetting(ctx, tx, settingRawNote, policy); err != nil {
			return err
		}
		now := s.now()
		_, err := tx.ExecContext(ctx, `INSERT INTO tuning_log (id, target, before, after, reason, created_at) VALUES (?, ?, ?, ?, NULL, ?)`,
			NewID(now), settingRawNote, before.RawNote, policy, formatTime(now))
		return wrapErr("tuning log", err)
	})
	if err != nil {
		return Retention{}, err
	}
	if _, err := s.RunMaintenance(ctx); err != nil {
		return Retention{}, err
	}
	return s.GetRetention(ctx)
}

// MaintenanceReport says what one maintenance run removed.
type MaintenanceReport struct {
	AICallsDeleted int64 `json:"aiCallsDeleted"`
	RawNotesPurged int64 `json:"rawNotesPurged"`
}

// RunMaintenance applies the retention rules (run at start and daily):
// send records older than AICallRetentionDays go, and with the purge option
// a meeting's free note goes RawNotePurgeDays after its last approval once
// no candidate is pending ([추정] "승인 후" = the last approve/edit decision;
// a note with no approved candidate is kept). Answer notes go with it —
// they are part of the original text sent for extraction.
func (s *SQLiteStore) RunMaintenance(ctx context.Context) (MaintenanceReport, error) {
	var rep MaintenanceReport
	now := s.now()
	ts := formatTime(now)
	policy, _, err := getSetting(ctx, s.db, settingRawNote)
	if err != nil {
		return rep, err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM ai_calls WHERE created_at < ?`, formatTime(now.AddDate(0, 0, -AICallRetentionDays)))
		if err != nil {
			return fmt.Errorf("purge ai calls: %w", err)
		}
		rep.AICallsDeleted, _ = res.RowsAffected()
		if policy != RawNotePurge {
			_, err := tx.ExecContext(ctx, `UPDATE meetings SET raw_note_purge_at = NULL WHERE raw_note IS NOT NULL`)
			return wrapErr("clear purge dates", err)
		}
		// 요즘 변화 집계는 원문을 지우기 전에(글 길이·표현은 원문으로만 잰다).
		if err := refreshActivity(ctx, tx, "", now); err != nil {
			return err
		}
		if err := purgeSlackTexts(ctx, tx, now); err != nil {
			return err
		}
		if err := purgeCXTexts(ctx, tx, now); err != nil {
			return err
		}
		rep.RawNotesPurged, err = purgeRawNotes(ctx, tx, ts)
		return err
	})
	return rep, err
}

func purgeRawNotes(ctx context.Context, tx *sql.Tx, ts string) (int64, error) {
	if _, err := tx.ExecContext(ctx, `UPDATE meetings SET raw_note_purge_at = (
			SELECT strftime('%Y-%m-%dT%H:%M:%fZ', MAX(c.decided_at), ?) FROM evidence_candidates c
			WHERE c.source_kind = 'meeting' AND c.source_id = meetings.id AND c.state IN ('approved', 'edited'))
		WHERE raw_note IS NOT NULL AND NOT EXISTS (SELECT 1 FROM evidence_candidates p
			WHERE p.source_kind = 'meeting' AND p.source_id = meetings.id AND p.state = 'pending')`,
		fmt.Sprintf("+%d days", RawNotePurgeDays)); err != nil {
		return 0, fmt.Errorf("set purge dates: %w", err)
	}
	due := `SELECT id FROM meetings WHERE raw_note IS NOT NULL AND raw_note_purge_at IS NOT NULL AND raw_note_purge_at <= ?`
	if _, err := tx.ExecContext(ctx, `UPDATE meeting_items SET answer_note = NULL WHERE meeting_id IN (`+due+`)`, ts); err != nil {
		return 0, fmt.Errorf("purge answer notes: %w", err)
	}
	res, err := tx.ExecContext(ctx, `UPDATE meetings SET raw_note = NULL, private_note = NULL, updated_at = ? WHERE id IN (`+due+`)`, ts, ts)
	if err != nil {
		return 0, fmt.Errorf("purge raw notes: %w", err)
	}
	n, err := res.RowsAffected()
	return n, wrapErr("purge raw notes", err)
}

// ArchivedNotice is the O6 "삭제할까요?" line for a member who stopped
// working with the user ArchivedNoticeDays or more ago. It repeats every
// ArchivedNoticeDays after "나중에"; nothing is deleted automatically.
type ArchivedNotice struct {
	MemberID   string `json:"memberId"`
	MemberName string `json:"memberName"`
	ArchivedAt string `json:"archivedAt"`
	Days       int    `json:"days"`
}

func (s *SQLiteStore) archivedLater(ctx context.Context, q queryer) (map[string]string, error) {
	later := map[string]string{}
	raw, ok, err := getSetting(ctx, q, settingArchivedLater)
	if err != nil || !ok {
		return later, err
	}
	if err := json.Unmarshal([]byte(raw), &later); err != nil {
		return nil, fmt.Errorf("setting %s: %w", settingArchivedLater, err)
	}
	return later, nil
}

// ArchivedNotices lists the members due for the delete notice, by name.
func (s *SQLiteStore) ArchivedNotices(ctx context.Context) ([]ArchivedNotice, error) {
	now := s.now()
	later, err := s.archivedLater(ctx, s.db)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, display_name, archived_at FROM members
		WHERE archived_at IS NOT NULL AND archived_at <= ? ORDER BY display_name, id`, formatTime(now.AddDate(0, 0, -ArchivedNoticeDays)))
	if err != nil {
		return nil, fmt.Errorf("list archived members: %w", err)
	}
	defer rows.Close()
	out := []ArchivedNotice{}
	for rows.Next() {
		var n ArchivedNotice
		if err := rows.Scan(&n.MemberID, &n.MemberName, &n.ArchivedAt); err != nil {
			return nil, fmt.Errorf("scan archived member: %w", err)
		}
		if until, ok := later[n.MemberID]; ok && until > formatTime(now) {
			continue
		}
		n.Days = int(now.Sub(parseStoredTime(n.ArchivedAt)).Hours() / 24)
		out = append(out, n)
	}
	return out, rows.Err()
}

// LaterArchivedNotice hides one member's notice for ArchivedNoticeDays.
func (s *SQLiteStore) LaterArchivedNotice(ctx context.Context, memberID string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := memberExists(ctx, tx, memberID); err != nil {
			return err
		}
		later, err := s.archivedLater(ctx, tx)
		if err != nil {
			return err
		}
		later[memberID] = formatTime(s.now().AddDate(0, 0, ArchivedNoticeDays))
		b, err := json.Marshal(later)
		if err != nil {
			return fmt.Errorf("setting %s: %w", settingArchivedLater, err)
		}
		return putSetting(ctx, tx, settingArchivedLater, string(b))
	})
}

// RunDaily runs maintenance now and then every 24 hours until ctx ends
// ("하루 한 번 스케줄러" for signals, retention). Errors are
// logged by report and the loop goes on.
func (s *SQLiteStore) RunDaily(ctx context.Context, report func(error)) {
	tick := time.NewTicker(24 * time.Hour)
	defer tick.Stop()
	for {
		if _, err := s.RunMaintenance(ctx); err != nil {
			report(fmt.Errorf("maintenance: %w", err))
		}
		if _, err := s.RefreshSignals(ctx); err != nil {
			report(fmt.Errorf("signals: %w", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
