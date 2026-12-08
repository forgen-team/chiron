package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
)

// SignalRuleRow is one signal_rules row as the sensitivity screen shows it.
type SignalRuleRow struct {
	RuleKey    string         `json:"ruleKey"`
	MemberID   *string        `json:"memberId"`
	MemberName *string        `json:"memberName"`
	Enabled    bool           `json:"enabled"`
	Params     signals.Params `json:"params"`
	Reason     *string        `json:"reason"`
	UpdatedAt  *string        `json:"updatedAt"`
}

// StateLinkSetting is the allocation link: widen σ when the state is
// recently bad. SigmaFactor [제안값] 1.3.
type StateLinkSetting struct {
	Enabled     bool    `json:"enabled"`
	SigmaFactor float64 `json:"sigmaFactor"`
}

// SignalSettings is the whole 신호 민감도 screen.
type SignalSettings struct {
	Preset    string           `json:"preset"`
	Base      []SignalRuleRow  `json:"base"`
	Overrides []SignalRuleRow  `json:"overrides"`
	StateLink StateLinkSetting `json:"stateLink"`
}

// Preset "custom": a base rule was changed by hand.
const PresetCustom = "custom"

// MaxStateSigmaFactor [제안값]: beyond ×3 the range stops meaning anything.
const MaxStateSigmaFactor = 3.0

type ruleRow struct {
	key     string
	member  sql.NullString
	name    sql.NullString
	enabled bool
	params  string
	reason  sql.NullString
	updated string
}

func loadRuleRows(ctx context.Context, q queryer) ([]ruleRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.rule_key, r.member_id, m.display_name, r.enabled, r.params, r.reason, r.updated_at
		FROM signal_rules r LEFT JOIN members m ON m.id = r.member_id ORDER BY m.display_name, r.rule_key`)
	if err != nil {
		return nil, fmt.Errorf("load signal rules: %w", err)
	}
	defer rows.Close()
	var out []ruleRow
	for rows.Next() {
		var r ruleRow
		if err := rows.Scan(&r.key, &r.member, &r.name, &r.enabled, &r.params, &r.reason, &r.updated); err != nil {
			return nil, fmt.Errorf("scan signal rule: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (r ruleRow) rule() (signals.Rule, error) {
	var p signals.Params
	if err := json.Unmarshal([]byte(r.params), &p); err != nil {
		return signals.Rule{}, fmt.Errorf("signal rule %s params: %w", r.key, err)
	}
	return signals.Rule{Enabled: r.enabled, Params: p}, nil
}

// SignalSettings returns the sensitivity screen content: every rule's base
// value (보통 when no row), the overrides and the allocation link.
func (s *SQLiteStore) SignalSettings(ctx context.Context) (SignalSettings, error) {
	cfg, err := s.LoadSignalConfig(ctx)
	if err != nil {
		return SignalSettings{}, err
	}
	rows, err := loadRuleRows(ctx, s.db)
	if err != nil {
		return SignalSettings{}, err
	}
	out := SignalSettings{Base: []SignalRuleRow{}, Overrides: []SignalRuleRow{}}
	if out.Preset, err = s.signalPreset(ctx); err != nil {
		return SignalSettings{}, err
	}
	for _, k := range signals.AllRules {
		r, err := cfg.RuleFor("", k)
		if err != nil {
			return SignalSettings{}, err
		}
		out.Base = append(out.Base, SignalRuleRow{RuleKey: string(k), Enabled: r.Enabled, Params: r.Params, UpdatedAt: baseUpdated(rows, k)})
	}
	for _, r := range rows {
		if r.member.Valid {
			out.Overrides = append(out.Overrides, overrideRow(r, cfg))
		}
	}
	out.StateLink, err = s.StateLink(ctx)
	return out, err
}

func baseUpdated(rows []ruleRow, k signals.RuleKey) *string {
	for _, r := range rows {
		if r.key == string(k) && !r.member.Valid {
			u := r.updated
			return &u
		}
	}
	return nil
}

func overrideRow(r ruleRow, cfg signals.Config) SignalRuleRow {
	o := cfg.Members[r.member.String][signals.RuleKey(r.key)]
	id, name, reason, updated := r.member.String, r.name.String, o.Reason, r.updated
	return SignalRuleRow{RuleKey: r.key, MemberID: &id, MemberName: &name, Enabled: o.Enabled, Params: o.Params, Reason: &reason, UpdatedAt: &updated}
}

func (s *SQLiteStore) signalPreset(ctx context.Context) (string, error) {
	v, ok, err := getSetting(ctx, s.db, SettingSignalPreset)
	if err != nil || !ok {
		return string(signals.PresetNormal), err
	}
	return v, nil
}

// ApplySignalPreset rewrites every base rule from the preset (overrides stay).
func (s *SQLiteStore) ApplySignalPreset(ctx context.Context, preset signals.Preset, reason string) (SignalSettings, error) {
	rules, err := signals.PresetRules(preset)
	if err != nil {
		return SignalSettings{}, invalid("signal.bad_preset")
	}
	before, err := s.signalPreset(ctx)
	if err != nil {
		return SignalSettings{}, err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		for _, k := range signals.AllRules {
			if err := s.writeRule(ctx, tx, k, "", rules[k], ""); err != nil {
				return err
			}
		}
		if err := putSetting(ctx, tx, SettingSignalPreset, string(preset)); err != nil {
			return err
		}
		return s.logTuning(ctx, tx, "signal_preset", before, string(preset), reason)
	})
	if err != nil {
		return SignalSettings{}, err
	}
	return s.SignalSettings(ctx)
}

// writeRule replaces one row. Base rows have member_id NULL, which SQLite
// treats as distinct in the primary key, so it deletes before inserting.
func (s *SQLiteStore) writeRule(ctx context.Context, q queryer, k signals.RuleKey, memberID string, r signals.Rule, reason string) error {
	raw, err := json.Marshal(r.Params)
	if err != nil {
		return fmt.Errorf("rule params: %w", err)
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM signal_rules WHERE rule_key = ? AND member_id IS ?`, string(k), nullIfEmpty(memberID)); err != nil {
		return fmt.Errorf("replace signal rule: %w", err)
	}
	_, err = q.ExecContext(ctx, `INSERT INTO signal_rules (rule_key, member_id, enabled, params, reason, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		string(k), nullIfEmpty(memberID), r.Enabled, string(raw), nullIfEmpty(strings.TrimSpace(reason)), formatTime(s.now()))
	return wrapErr("write signal rule", err)
}

// SetSignalRule changes one rule for everyone (memberID "") or one member
// (reason required). A base change makes the preset "custom".
func (s *SQLiteStore) SetSignalRule(ctx context.Context, k signals.RuleKey, memberID string, r signals.Rule, reason string) (SignalSettings, error) {
	if err := validateOneRule(k, memberID, r, reason); err != nil {
		return SignalSettings{}, err
	}
	cfg, err := s.LoadSignalConfig(ctx)
	if err != nil {
		return SignalSettings{}, err
	}
	before, err := cfg.RuleFor(memberID, k)
	if err != nil {
		return SignalSettings{}, err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if memberID != "" {
			if err := memberExists(ctx, tx, memberID); err != nil {
				return err
			}
		} else if err := putSetting(ctx, tx, SettingSignalPreset, PresetCustom); err != nil {
			return err
		}
		if err := s.writeRule(ctx, tx, k, memberID, r, reason); err != nil {
			return err
		}
		return s.logTuning(ctx, tx, ruleTarget(k, memberID), before, r, reason)
	})
	if err != nil {
		return SignalSettings{}, err
	}
	return s.SignalSettings(ctx)
}

func validateOneRule(k signals.RuleKey, memberID string, r signals.Rule, reason string) error {
	cfg := signals.Config{Base: map[signals.RuleKey]signals.Rule{k: r}}
	if memberID != "" {
		if strings.TrimSpace(reason) == "" {
			return invalid("signal.override_reason_required")
		}
		cfg = signals.Config{Members: map[string]map[signals.RuleKey]signals.Override{memberID: {k: {Rule: r, Reason: reason}}}}
	}
	if err := cfg.Validate(); err != nil {
		return invalid("signal.bad_rule", i18n.P("detail", strings.TrimPrefix(err.Error(), signals.ErrInvalidInput.Error()+": ")))
	}
	return nil
}

func ruleTarget(k signals.RuleKey, memberID string) string {
	if memberID == "" {
		return "signal_rules:" + string(k)
	}
	return "signal_rules:" + string(k) + ":" + memberID
}

// DeleteSignalOverride removes a member's override (back to the base rule).
func (s *SQLiteStore) DeleteSignalOverride(ctx context.Context, k signals.RuleKey, memberID, reason string) (SignalSettings, error) {
	cfg, err := s.LoadSignalConfig(ctx)
	if err != nil {
		return SignalSettings{}, err
	}
	o, ok := cfg.Members[memberID][k]
	if !ok {
		return SignalSettings{}, ErrNotFound
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM signal_rules WHERE rule_key = ? AND member_id = ?`, string(k), memberID); err != nil {
			return fmt.Errorf("delete override: %w", err)
		}
		return s.logTuning(ctx, tx, ruleTarget(k, memberID), o.Rule, nil, reason)
	})
	if err != nil {
		return SignalSettings{}, err
	}
	return s.SignalSettings(ctx)
}

// StateLink reads the allocation link setting (default on, ×1.3).
func (s *SQLiteStore) StateLink(ctx context.Context) (StateLinkSetting, error) {
	out := StateLinkSetting{Enabled: true, SigmaFactor: forecast.DefaultStateSigmaFactor}
	if v, ok, err := getSetting(ctx, s.db, SettingStateLinkEnabled); err != nil {
		return out, err
	} else if ok {
		out.Enabled = v == "1"
	}
	v, ok, err := getSetting(ctx, s.db, SettingStateSigmaFactor)
	if err != nil || !ok {
		return out, err
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 1 || f > MaxStateSigmaFactor {
		return out, fmt.Errorf("setting %s: bad value %q", SettingStateSigmaFactor, v)
	}
	out.SigmaFactor = f
	return out, nil
}

// SetStateLink changes the allocation link.
func (s *SQLiteStore) SetStateLink(ctx context.Context, in StateLinkSetting, reason string) (StateLinkSetting, error) {
	if !(in.SigmaFactor >= 1) || in.SigmaFactor > MaxStateSigmaFactor {
		return StateLinkSetting{}, invalid("settings.bad_sigma_factor", i18n.P("max", MaxStateSigmaFactor))
	}
	before, err := s.StateLink(ctx)
	if err != nil {
		return StateLinkSetting{}, err
	}
	enabled := "0"
	if in.Enabled {
		enabled = "1"
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := putSetting(ctx, tx, SettingStateLinkEnabled, enabled); err != nil {
			return err
		}
		if err := putSetting(ctx, tx, SettingStateSigmaFactor, strconv.FormatFloat(in.SigmaFactor, 'f', -1, 64)); err != nil {
			return err
		}
		return s.logTuning(ctx, tx, "state_link", before, in, reason)
	})
	if err != nil {
		return StateLinkSetting{}, err
	}
	return s.StateLink(ctx)
}
