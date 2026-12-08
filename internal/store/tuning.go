package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// TuningEntry is one tuning_log row (언제·무엇을·왜).
type TuningEntry struct {
	ID        string  `json:"id"`
	Target    string  `json:"target"`
	Before    *string `json:"before"`
	After     *string `json:"after"`
	Reason    *string `json:"reason"`
	CreatedAt string  `json:"createdAt"`
}

// Settings keys written by the tuning screens (S6.5-3, S6.5-4).
const (
	SettingSignalPreset     = "signal_preset"      // sensitive|normal|insensitive|custom
	SettingStateRecencyDays = "state_recency_days" // 상태 최근성
	SettingStateLinkEnabled = "state_link_enabled" // 배분 연결 켬("1")/끔("0")
	SettingStateSigmaFactor = "state_sigma_factor" // 넓히는 정도
)

// logTuning appends a tuning_log row; before/after are JSON (nil = none).
func (s *SQLiteStore) logTuning(ctx context.Context, q queryer, target string, before, after any, reason string) error {
	enc := func(v any) (any, error) {
		if v == nil {
			return nil, nil
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("tuning value: %w", err)
		}
		return string(raw), nil
	}
	b, err := enc(before)
	if err != nil {
		return err
	}
	a, err := enc(after)
	if err != nil {
		return err
	}
	now := s.now()
	_, err = q.ExecContext(ctx, `INSERT INTO tuning_log (id, target, before, after, reason, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		NewID(now), target, b, a, nullIfEmpty(strings.TrimSpace(reason)), formatTime(now))
	return wrapErr("tuning log", err)
}

// ListTuningLog returns the newest entries first (limit ≤ 0 → 200).
func (s *SQLiteStore) ListTuningLog(ctx context.Context, limit int) ([]TuningEntry, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, target, before, after, reason, created_at FROM tuning_log
		ORDER BY created_at DESC, rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list tuning log: %w", err)
	}
	defer rows.Close()
	out := []TuningEntry{}
	for rows.Next() {
		var e TuningEntry
		if err := rows.Scan(&e.ID, &e.Target, &e.Before, &e.After, &e.Reason, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan tuning log: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func needReason(reason string) error {
	if strings.TrimSpace(reason) == "" {
		return invalid("tuning.reason_required")
	}
	return nil
}
