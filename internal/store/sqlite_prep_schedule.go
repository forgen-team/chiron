package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// SetPrepSchedule sets (day = "…T00:00:00.000Z") or clears (nil) the planned
// 1:1's scheduled day (R2, meetings.scheduled_at). Setting a day before the
// first selection creates the planned meeting; clearing without one is a
// no-op. A past day stays as entered — the screen marks it '지남' and no
// signal is made from it.
func (s *SQLiteStore) SetPrepSchedule(ctx context.Context, memberID string, day *string) (PrepResult, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return PrepResult{}, err
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		meetingID, err := plannedMeeting(ctx, tx, memberID)
		if errors.Is(err, ErrNotFound) && day == nil {
			return nil
		}
		if errors.Is(err, ErrNotFound) {
			meetingID, err = s.ensurePlanned(ctx, tx, memberID)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE meetings SET scheduled_at = ?, updated_at = ? WHERE id = ?`,
			day, formatTime(s.now()), meetingID); err != nil {
			return fmt.Errorf("set scheduled day: %w", err)
		}
		return nil
	})
	if err != nil {
		return PrepResult{}, err
	}
	return s.GetPrep(ctx, memberID)
}
