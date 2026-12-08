package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/forgen-team/chiron/internal/i18n"
)

type seedAxis struct{ label, description, scaleLow, scaleHigh string }

type seedQuestion struct{ text, source string }

// syncSeedLanguage puts the built-in rows the migrations seed in Korean (the
// axes and the question bank) into the current language. A field changes only
// while it still holds the seed text of the other language, so a label or a
// question the user edited stays as written. It runs after every Migrate, so
// changing CHIRON_LANG changes the built-in text at the next start.
func (s *SQLiteStore) syncSeedLanguage(ctx context.Context) error {
	var tables int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name IN ('axes', 'scenarios')`).Scan(&tables); err != nil {
		return fmt.Errorf("seed language: %w", err)
	}
	if tables < 2 { // a partial migration set (tests)
		return nil
	}
	to, from := 1, 0
	if i18n.Lang() == i18n.KO {
		to, from = 0, 1
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for key, t := range seedAxisText {
			a, b := t[from], t[to]
			for col, v := range map[string][2]string{
				"label": {a.label, b.label}, "description": {a.description, b.description},
				"scale_low": {a.scaleLow, b.scaleLow}, "scale_high": {a.scaleHigh, b.scaleHigh},
			} {
				if err := swapSeed(ctx, tx, `UPDATE axes SET `+col+` = ? WHERE key = ? AND `+col+` = ?`, key, v); err != nil {
					return fmt.Errorf("seed language axes.%s: %w", col, err)
				}
			}
		}
		for id, t := range seedBankText {
			a, b := t[from], t[to]
			for col, v := range map[string][2]string{"text": {a.text, b.text}, "source": {a.source, b.source}} {
				if err := swapSeed(ctx, tx, `UPDATE scenarios SET `+col+` = ? WHERE id = ? AND `+col+` = ?`, id, v); err != nil {
					return fmt.Errorf("seed language scenarios.%s: %w", col, err)
				}
			}
		}
		return nil
	})
}

// swapSeed runs q (new, key, old) unless there is nothing to swap.
func swapSeed(ctx context.Context, tx *sql.Tx, q, key string, oldNew [2]string) error {
	if oldNew[0] == "" || oldNew[0] == oldNew[1] {
		return nil
	}
	_, err := tx.ExecContext(ctx, q, oldNew[1], key, oldNew[0])
	return err
}
