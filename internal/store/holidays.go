package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// SettingWorkHolidays holds the 공휴일 list ("주말·공휴일(설정) 0") as a
// JSON array in the settings table — no migration needed. [추정] The user
// types the days in; no national calendar is bundled, so nothing depends on
// outside data that could go stale.
const SettingWorkHolidays = "work_holidays"

// Holiday is one non-working day for every member.
type Holiday struct {
	Date string `json:"date"` // "2026-12-25"
	Name string `json:"name"` // may be empty
}

// [제안값] limits: a few years of holidays, a short label.
const (
	MaxHolidays       = 200
	MaxHolidayNameLen = 40
)

// Holidays lists the days in date order.
func (s *SQLiteStore) Holidays(ctx context.Context) ([]Holiday, error) {
	return readHolidays(ctx, s.db)
}

func readHolidays(ctx context.Context, q queryer) ([]Holiday, error) {
	out := []Holiday{}
	v, ok, err := getSetting(ctx, q, SettingWorkHolidays)
	if err != nil || !ok {
		return out, err
	}
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		return nil, fmt.Errorf("setting %s: %w", SettingWorkHolidays, err)
	}
	return out, nil
}

// AddHoliday adds a day (or renames it when the date is already listed).
func (s *SQLiteStore) AddHoliday(ctx context.Context, h Holiday) ([]Holiday, error) {
	if _, err := time.Parse("2006-01-02", h.Date); err != nil {
		return nil, invalid("holiday.bad_date")
	}
	h.Name = strings.TrimSpace(h.Name)
	if len([]rune(h.Name)) > MaxHolidayNameLen {
		return nil, invalid("holiday.name_too_long", i18n.P("max", MaxHolidayNameLen))
	}
	return s.editHolidays(ctx, func(list []Holiday) ([]Holiday, error) {
		list = slices.DeleteFunc(list, func(x Holiday) bool { return x.Date == h.Date })
		if len(list) >= MaxHolidays {
			return nil, invalid("holiday.too_many", i18n.P("max", MaxHolidays))
		}
		return append(list, h), nil
	})
}

// DeleteHoliday removes one day; ErrNotFound when it is not listed.
func (s *SQLiteStore) DeleteHoliday(ctx context.Context, date string) ([]Holiday, error) {
	return s.editHolidays(ctx, func(list []Holiday) ([]Holiday, error) {
		n := len(list)
		list = slices.DeleteFunc(list, func(x Holiday) bool { return x.Date == date })
		if len(list) == n {
			return nil, ErrNotFound
		}
		return list, nil
	})
}

func (s *SQLiteStore) editHolidays(ctx context.Context, edit func([]Holiday) ([]Holiday, error)) ([]Holiday, error) {
	var out []Holiday
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		list, err := readHolidays(ctx, tx)
		if err != nil {
			return err
		}
		if out, err = edit(list); err != nil {
			return err
		}
		slices.SortFunc(out, func(a, b Holiday) int { return strings.Compare(a.Date, b.Date) })
		raw, err := json.Marshal(out)
		if err != nil {
			return fmt.Errorf("encode holidays: %w", err)
		}
		return putSetting(ctx, tx, SettingWorkHolidays, string(raw))
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
