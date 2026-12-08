package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// AICall is one ai_calls row: what left this machine.
// SentText and ResponseText are pseudonymized as sent/received; LeakCheck
// holds finding kinds and tokens only, never the matched real text.
type AICall struct {
	ID           string  `json:"id"`
	Purpose      string  `json:"purpose"`
	MemberID     *string `json:"memberId"`
	SourceKind   *string `json:"sourceKind"`
	SourceID     *string `json:"sourceId"`
	SentText     string  `json:"sentText"`
	LeakCheck    string  `json:"leakCheck"`
	ResponseText *string `json:"responseText"`
	Model        *string `json:"model"`
	LatencyMs    *int64  `json:"latencyMs"`
	Status       string  `json:"status"`
	ErrorCode    *string `json:"errorCode"`
	CreatedAt    string  `json:"createdAt"`
}

// AI call statuses.
const (
	AICallOK      = "ok"      // sent and answered
	AICallFailed  = "failed"  // sent (or attempted) and the model call failed
	AICallHeld    = "held"    // not sent: unregistered name candidates
	AICallBlocked = "blocked" // not sent: an identifier was left or the dictionary is unusable
	// AICallPending is written before the text goes out and replaced by ok/failed
	// when the call returns (기록 먼저): a send is never without a row.
	AICallPending = "pending"
	// AICallInterrupted is a pending row the server left behind (killed or
	// stopped mid-send), found on the next start: it may have been sent, the result is unknown.
	AICallInterrupted = "interrupted"
)

// RecordAICall stores one call and returns its id.
func (s *SQLiteStore) RecordAICall(ctx context.Context, c AICall) (string, error) {
	now := s.now()
	c.ID = NewID(now)
	_, err := s.db.ExecContext(ctx, `INSERT INTO ai_calls
		(id, purpose, member_id, source_kind, source_id, sent_text, leak_check, response_text, model, latency_ms, status, error_code, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Purpose, c.MemberID, c.SourceKind, c.SourceID, c.SentText, c.LeakCheck, c.ResponseText, c.Model, c.LatencyMs,
		c.Status, c.ErrorCode, formatTime(now))
	if err != nil {
		return "", fmt.Errorf("insert ai call: %w", err)
	}
	return c.ID, nil
}

// FinishAICall stores the result of a pending call: status (ok or failed),
// reply, model, latency and error code. Only a pending row is updated.
func (s *SQLiteStore) FinishAICall(ctx context.Context, id string, c AICall) error {
	res, err := s.db.ExecContext(ctx, `UPDATE ai_calls SET response_text = ?, model = ?, latency_ms = ?, status = ?, error_code = ?
		WHERE id = ? AND status = ?`, c.ResponseText, c.Model, c.LatencyMs, c.Status, c.ErrorCode, id, AICallPending)
	if err != nil {
		return fmt.Errorf("finish ai call: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return ErrNotFound
	}
	return nil
}

// InterruptPendingAICalls marks the pending rows a previous run left behind as
// interrupted (run once at startup, before any new send). Returns how many.
func (s *SQLiteStore) InterruptPendingAICalls(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE ai_calls SET status = ? WHERE status = ? AND created_at <= ?`,
		AICallInterrupted, AICallPending, formatTime(s.now()))
	if err != nil {
		return 0, fmt.Errorf("interrupt pending ai calls: %w", err)
	}
	return res.RowsAffected()
}

const aiCallColumns = `id, purpose, member_id, source_kind, source_id, sent_text, leak_check, response_text, model, latency_ms, status, error_code, created_at`

func scanAICall(row rowScanner) (AICall, error) {
	var c AICall
	err := row.Scan(&c.ID, &c.Purpose, &c.MemberID, &c.SourceKind, &c.SourceID, &c.SentText, &c.LeakCheck, &c.ResponseText,
		&c.Model, &c.LatencyMs, &c.Status, &c.ErrorCode, &c.CreatedAt)
	return c, err
}

// ListAICalls returns the newest calls first.
func (s *SQLiteStore) ListAICalls(ctx context.Context, limit int) ([]AICall, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+aiCallColumns+` FROM ai_calls ORDER BY created_at DESC, rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list ai calls: %w", err)
	}
	defer rows.Close()
	out := []AICall{}
	for rows.Next() {
		c, err := scanAICall(rows)
		if err != nil {
			return nil, fmt.Errorf("scan ai call: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetAICall returns one call.
func (s *SQLiteStore) GetAICall(ctx context.Context, id string) (AICall, error) {
	c, err := scanAICall(s.db.QueryRowContext(ctx, `SELECT `+aiCallColumns+` FROM ai_calls WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("get ai call: %w", err)
	}
	return c, nil
}
