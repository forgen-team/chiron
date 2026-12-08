package store

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/forgen-team/chiron/internal/i18n"
)

// Slack pull settings. Off by default;
// the first switch-on needs the owner's confirmation of the notice (AckAt).
const (
	settingSlackEnabled  = "slack_pull_enabled"
	settingSlackInterval = "slack_pull_interval_hours"
	settingSlackDays     = "slack_pull_days"
	settingSlackDailyCap = "slack_pull_daily_cap"
	settingSlackAckAt    = "slack_pull_ack_at"
	// TuningSlackPull is the tuning_log target of every settings change.
	TuningSlackPull = "slack_pull"
)

// [제안값,] 하루 한 번(팀원별 수집 주기), 최근 7일, 하루 후보 뽑기 호출 20번(팀원 5명 × 하루 1번 + 다시 뽑기 여유).
const (
	SlackDefaultIntervalHours = 24
	SlackDefaultDays          = 7
	SlackDefaultDailyCap      = 20
	SlackMinIntervalHours     = 6
	SlackMaxIntervalHours     = 24 * 7
	SlackMaxDays              = 30
	SlackMaxDailyCap          = 100
)

// SlackSettings is 설정 › 슬랙 가져오기.
type SlackSettings struct {
	Enabled       bool    `json:"enabled"`
	IntervalHours int     `json:"intervalHours"`
	Days          int     `json:"days"`
	DailyCap      int     `json:"dailyCap"`
	AckAt         *string `json:"ackAt"`
}

// SlackSettings reads the settings (defaults when unset).
func (s *SQLiteStore) SlackSettings(ctx context.Context) (SlackSettings, error) {
	return readSlackSettings(ctx, s.db)
}

func readSlackSettings(ctx context.Context, q queryer) (SlackSettings, error) {
	out := SlackSettings{IntervalHours: SlackDefaultIntervalHours, Days: SlackDefaultDays, DailyCap: SlackDefaultDailyCap}
	ints := []struct {
		key string
		dst *int
	}{{settingSlackInterval, &out.IntervalHours}, {settingSlackDays, &out.Days}, {settingSlackDailyCap, &out.DailyCap}}
	for _, it := range ints {
		v, ok, err := getSetting(ctx, q, it.key)
		if err != nil {
			return out, err
		}
		if n, perr := strconv.Atoi(v); ok && perr == nil {
			*it.dst = n
		}
	}
	v, _, err := getSetting(ctx, q, settingSlackEnabled)
	if err != nil {
		return out, err
	}
	out.Enabled = v == "1"
	ack, ok, err := getSetting(ctx, q, settingSlackAckAt)
	if ok {
		out.AckAt = &ack
	}
	return out, err
}

// SetSlackSettings validates and stores next, and logs the change in
// tuning_log. Switching on needs the notice confirmed (ack) unless it was
// confirmed before; the confirmation time is kept.
func (s *SQLiteStore) SetSlackSettings(ctx context.Context, next SlackSettings, ack bool) (SlackSettings, error) {
	if err := validSlackSettings(next); err != nil {
		return SlackSettings{}, err
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		before, err := readSlackSettings(ctx, tx)
		if err != nil {
			return err
		}
		if next.Enabled && before.AckAt == nil && !ack {
			return invalid("slack.ack_required")
		}
		if next.Enabled && before.AckAt == nil {
			if err := putSetting(ctx, tx, settingSlackAckAt, formatTime(s.now())); err != nil {
				return err
			}
		}
		for key, v := range map[string]string{settingSlackEnabled: boolText(next.Enabled), settingSlackInterval: strconv.Itoa(next.IntervalHours),
			settingSlackDays: strconv.Itoa(next.Days), settingSlackDailyCap: strconv.Itoa(next.DailyCap)} {
			if err := putSetting(ctx, tx, key, v); err != nil {
				return err
			}
		}
		next.AckAt, before.AckAt = nil, nil // the log holds the settings; the confirmation time is its own key
		return s.logTuning(ctx, tx, TuningSlackPull, before, next, "")
	})
	if err != nil {
		return SlackSettings{}, err
	}
	return s.SlackSettings(ctx)
}

func validSlackSettings(v SlackSettings) error {
	switch {
	case v.IntervalHours < SlackMinIntervalHours || v.IntervalHours > SlackMaxIntervalHours:
		return invalid("slack.bad_interval", i18n.P("min", SlackMinIntervalHours), i18n.P("max", SlackMaxIntervalHours))
	case v.Days < 1 || v.Days > SlackMaxDays:
		return invalid("settings.bad_days", i18n.P("max", SlackMaxDays))
	case v.DailyCap < 1 || v.DailyCap > SlackMaxDailyCap:
		return invalid("slack.bad_daily_cap", i18n.P("max", SlackMaxDailyCap))
	}
	return nil
}

func boolText(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
