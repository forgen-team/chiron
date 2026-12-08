package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Collector tokens (012): the Mac Slack collector
// authenticates with one. It is shown once when made; only its SHA-256 is
// stored. Making a new token revokes the previous one (one collector).

// CollectorTokenPrefix marks a chiron collector token (easy to recognise in a paste).
const CollectorTokenPrefix = "chc_"

// CollectorToken is the stored state of the active token (never the token itself).
type CollectorToken struct {
	ID         string  `json:"id"`
	CreatedAt  string  `json:"createdAt"`
	LastUsedAt *string `json:"lastUsedAt"`
}

func hashCollectorToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CreateCollectorToken makes a new token, revokes the previous ones and
// returns the token (shown once) with its stored state.
func (s *SQLiteStore) CreateCollectorToken(ctx context.Context) (string, CollectorToken, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", CollectorToken{}, fmt.Errorf("collector token: %w", err)
	}
	token := CollectorTokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	t := CollectorToken{ID: NewID(now), CreatedAt: formatTime(now)}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE collector_tokens SET revoked_at = ? WHERE revoked_at IS NULL`, t.CreatedAt); err != nil {
			return fmt.Errorf("revoke collector tokens: %w", err)
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO collector_tokens (id, token_hash, created_at) VALUES (?, ?, ?)`, t.ID, hashCollectorToken(token), t.CreatedAt)
		return wrapErr("create collector token", err)
	})
	if err != nil {
		return "", CollectorToken{}, err
	}
	return token, t, nil
}

// RevokeCollectorToken revokes the active token (no-op when none).
func (s *SQLiteStore) RevokeCollectorToken(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE collector_tokens SET revoked_at = ? WHERE revoked_at IS NULL`, formatTime(s.now()))
	return wrapErr("revoke collector token", err)
}

// ActiveCollectorToken is the active token's state, nil when there is none.
func (s *SQLiteStore) ActiveCollectorToken(ctx context.Context) (*CollectorToken, error) {
	var t CollectorToken
	err := s.db.QueryRowContext(ctx, `SELECT id, created_at, last_used_at FROM collector_tokens WHERE revoked_at IS NULL
		ORDER BY created_at DESC, id DESC LIMIT 1`).Scan(&t.ID, &t.CreatedAt, &t.LastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("active collector token: %w", err)
	}
	return &t, nil
}

// CheckCollectorToken reports whether token is the active collector token
// and, when it is, records the use.
func (s *SQLiteStore) CheckCollectorToken(ctx context.Context, token string) (bool, error) {
	token = strings.TrimSpace(token)
	if !strings.HasPrefix(token, CollectorTokenPrefix) || len(token) > 200 {
		return false, nil
	}
	var id, stored string
	err := s.db.QueryRowContext(ctx, `SELECT id, token_hash FROM collector_tokens WHERE token_hash = ? AND revoked_at IS NULL`,
		hashCollectorToken(token)).Scan(&id, &stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check collector token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(stored), []byte(hashCollectorToken(token))) != 1 {
		return false, nil
	}
	_, err = s.db.ExecContext(ctx, `UPDATE collector_tokens SET last_used_at = ? WHERE id = ?`, formatTime(s.now()), id)
	return err == nil, wrapErr("collector token use", err)
}

// ErrSlackNotDue: the member was collected within the interval (보안 검토 L2).
var ErrSlackNotDue = errors.New("store: slack collection not due")

// StartCollectorPull starts a collector pull unless the member already has a
// pull within interval — checked and inserted in one transaction, so two
// uploads at once cannot both pass.
func (s *SQLiteStore) StartCollectorPull(ctx context.Context, in NewSlackPull, interval time.Duration) (string, error) {
	now := s.now()
	id := NewID(now)
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM slack_pulls WHERE member_id = ? AND trigger <> ? AND started_at > ?`,
			in.MemberID, TriggerWeek, formatTime(now.Add(-interval))).Scan(&n); err != nil {
			return fmt.Errorf("slack pull due: %w", err)
		}
		if n > 0 {
			return ErrSlackNotDue
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES (?, ?, ?, ?, ?, ?)`,
			id, in.RunID, in.MemberID, in.Trigger, in.Days, formatTime(now))
		return wrapErr("start slack pull", err)
	})
	return id, err
}

// ReserveSlackExtraction counts today's extractions and, under dailyCap,
// marks the pull as calling the model (called = 1); at the cap it records
// daily_cap instead. Count and mark are one transaction (보안 검토 L2).
func (s *SQLiteStore) ReserveSlackExtraction(ctx context.Context, pullID string, since time.Time, dailyCap int) (bool, error) {
	reserved := false
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM slack_pulls WHERE called = 1 AND started_at >= ?`, formatTime(since)).Scan(&n); err != nil {
			return fmt.Errorf("count slack calls: %w", err)
		}
		reserved = n < dailyCap
		q := `UPDATE slack_pulls SET called = 1 WHERE id = ?`
		if !reserved {
			q = `UPDATE slack_pulls SET error_code = 'daily_cap' WHERE id = ?`
		}
		_, err := tx.ExecContext(ctx, q, pullID)
		return wrapErr("reserve slack extraction", err)
	})
	return reserved, err
}
