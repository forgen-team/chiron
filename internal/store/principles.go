package store

import (
	"context"
	"fmt"
)

// settingPrinciplesAck holds when the user confirmed the principles text
// (R5: shown once at first run instead of on every registration).
const settingPrinciplesAck = "principles_ack_at"

// PrinciplesAck returns when the principles text was confirmed (nil = not yet).
func (s *SQLiteStore) PrinciplesAck(ctx context.Context) (*string, error) {
	v, ok, err := getSetting(ctx, s.db, settingPrinciplesAck)
	if err != nil || !ok {
		return nil, err
	}
	return &v, nil
}

// AckPrinciples records the confirmation; the first time is kept (다시 보기는
// 확인 시각을 바꾸지 않는다).
func (s *SQLiteStore) AckPrinciples(ctx context.Context) (string, error) {
	if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)`,
		settingPrinciplesAck, formatTime(s.now())); err != nil {
		return "", fmt.Errorf("ack principles: %w", err)
	}
	at, err := s.PrinciplesAck(ctx)
	if err != nil {
		return "", err
	}
	if at == nil {
		return "", fmt.Errorf("ack principles: not stored")
	}
	return *at, nil
}
