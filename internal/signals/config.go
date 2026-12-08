package signals

import (
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
)

// [제안값] rule thresholds of the table (preset 보통).
const (
	DefaultDelayCount         = 2   // delay_streak: 연속 2건이 P90 초과
	DefaultNoMeetingFactor    = 1.5 // no_meeting: 경과일 > 면담 주기 × 1.5
	DefaultConflictWindowDays = 30  // conflict_rise: 최근 30일
	DefaultConflictNewCount   = 2   // conflict_rise: 새 충돌 가설 ≥ 2
	DefaultStressWindowDays   = 14  // stress_new: window 14일
	DefaultStressCount        = 1   // stress_new: count 1
	DefaultDropStep           = 2   // state_drop: step 2단계
	DefaultDropMaxGapDays     = 21  // state_drop: 두 체크 간격 ≤ 21일 (변곡점 가)
	DefaultLowStreakN         = 2   // state_low_streak: n 2번 연속
	DefaultStaleDays          = 30  // state_stale: 마지막 체크 > 30일
)

// DefaultStateRecencyDays: a current value older than 21 days is "오래됨" and
// is not used by state_low_streak ([제안값], 설정 › 축 가중치 '상태 최근성').
const DefaultStateRecencyDays = 21

// Params are one rule's thresholds, stored as signal_rules.params JSON.
// Each rule reads only its own fields (see Validate).
type Params struct {
	Count      int     `json:"count,omitempty"`        // delay_streak, conflict_rise, stress_new
	WindowDays int     `json:"window,omitempty"`       // conflict_rise, stress_new
	Factor     float64 `json:"factor,omitempty"`       // no_meeting (무면담 배수)
	Step       int     `json:"step,omitempty"`         // state_drop
	MaxGapDays int     `json:"max_gap_days,omitempty"` // state_drop
	N          int     `json:"n,omitempty"`            // state_low_streak
	Days       int     `json:"days,omitempty"`         // state_stale
	Percent    int     `json:"percent,omitempty"`      // tone_shorter, tone_plainer, posts_drop (줄어든 %)
}

// Rule is one signal_rules row without the member: enabled + params.
type Rule struct {
	Enabled bool
	Params  Params
}

// Override is a per member signal_rules row. Reason is required
// ("팀원별 덮어쓰기는 사유가 필수").
type Override struct {
	Rule
	Reason string
}

// Config is the whole sensitivity setting: the base rules (signal_rules with
// member_id NULL) and per member overrides keyed by member id. A rule
// missing from Base falls back to the 보통 preset.
type Config struct {
	Base             map[RuleKey]Rule
	Members          map[string]map[RuleKey]Override
	StateRecencyDays int // 0 → DefaultStateRecencyDays
}

// Preset is a sensitivity preset.
type Preset string

const (
	PresetSensitive   Preset = "sensitive"   // 민감
	PresetNormal      Preset = "normal"      // 보통
	PresetInsensitive Preset = "insensitive" // 둔감
)

// PresetLabel is the screen name of a preset.
func PresetLabel(p Preset) string {
	switch p {
	case PresetSensitive:
		return i18n.T("screen.signal.preset.sensitive")
	case PresetInsensitive:
		return i18n.T("screen.signal.preset.insensitive")
	default:
		return i18n.T("screen.signal.preset.normal")
	}
}

// presetValues are the [제안값] triples (stress_new count, state_drop
// step, state_low_streak n): 민감(1, 1, 1) / 보통(1, 2, 2) / 둔감(2, 3, 3).
// The other rules keep their 보통 values in every preset (names none).
var presetValues = map[Preset][3]int{
	PresetSensitive:   {1, 1, 1},
	PresetNormal:      {DefaultStressCount, DefaultDropStep, DefaultLowStreakN},
	PresetInsensitive: {2, 3, 3},
}

// PresetRules returns every rule, enabled, at the preset's thresholds.
func PresetRules(p Preset) (map[RuleKey]Rule, error) {
	v, ok := presetValues[p]
	if !ok {
		return nil, fmt.Errorf("%w: unknown preset %q", ErrInvalidInput, p)
	}
	on := func(ps Params) Rule { return Rule{Enabled: true, Params: ps} }
	return map[RuleKey]Rule{
		RuleDelayStreak:    on(Params{Count: DefaultDelayCount}),
		RuleNoMeeting:      on(Params{Factor: DefaultNoMeetingFactor}),
		RuleConflictRise:   on(Params{Count: DefaultConflictNewCount, WindowDays: DefaultConflictWindowDays}),
		RuleStressNew:      on(Params{Count: v[0], WindowDays: DefaultStressWindowDays}),
		RuleStateDrop:      on(Params{Step: v[1], MaxGapDays: DefaultDropMaxGapDays}),
		RuleStateLowStreak: on(Params{N: v[2]}),
		RuleStateStale:     on(Params{Days: DefaultStaleDays}),
		RuleToneShorter:    on(Params{Percent: DefaultToneShorterPercent}),
		RuleTonePlainer:    on(Params{Percent: DefaultTonePlainerPercent}),
		RulePostsDrop:      on(Params{Percent: DefaultPostsDropPercent}),
		RuleReplySlower:    on(Params{Factor: DefaultReplySlowerFactor}),
		RuleLateNight:      on(Params{}), // 고정 기준: 켜고 끄기만
		RuleWeekend:        on(Params{}),
	}, nil
}

// ConfigFromPreset is a Config whose base is the preset, with no overrides.
func ConfigFromPreset(p Preset) (Config, error) {
	base, err := PresetRules(p)
	if err != nil {
		return Config{}, err
	}
	return Config{Base: base}, nil
}

// DefaultConfig is the 보통 preset.
func DefaultConfig() Config {
	c, err := ConfigFromPreset(PresetNormal)
	if err != nil {
		panic(err) // PresetNormal is always in presetValues
	}
	return c
}

// RuleFor resolves one rule for one member: override, then base, then 보통.
func (c Config) RuleFor(memberID string, k RuleKey) (Rule, error) {
	if o, ok := c.Members[memberID][k]; ok {
		return o.Rule, nil
	}
	if r, ok := c.Base[k]; ok {
		return r, nil
	}
	def, err := PresetRules(PresetNormal)
	if err != nil {
		return Rule{}, err
	}
	r, ok := def[k]
	if !ok {
		return Rule{}, fmt.Errorf("%w: unknown rule %q", ErrInvalidInput, k)
	}
	return r, nil
}

func (c Config) recencyDays() int {
	if c.StateRecencyDays > 0 {
		return c.StateRecencyDays
	}
	return DefaultStateRecencyDays
}

// Validate checks every base rule and override, and override reasons.
func (c Config) Validate() error {
	if c.StateRecencyDays < 0 {
		return fmt.Errorf("%w: state recency days must be ≥ 0", ErrInvalidInput)
	}
	for k, r := range c.Base {
		if err := validateRule(k, r); err != nil {
			return err
		}
	}
	for member, rules := range c.Members {
		if strings.TrimSpace(member) == "" {
			return fmt.Errorf("%w: override without member id", ErrInvalidInput)
		}
		for k, o := range rules {
			if strings.TrimSpace(o.Reason) == "" {
				return fmt.Errorf("%w: override %s for member %s needs a reason", ErrInvalidInput, k, member)
			}
			if err := validateRule(k, o.Rule); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRule(k RuleKey, r Rule) error {
	if _, ok := ruleFuncs[k]; !ok {
		return fmt.Errorf("%w: unknown rule %q", ErrInvalidInput, k)
	}
	if !r.Enabled {
		return nil // a switched-off rule keeps whatever params it had
	}
	p := r.Params
	bad := func(msg string) error { return fmt.Errorf("%w: %s: %s", ErrInvalidInput, k, msg) }
	switch k {
	case RuleDelayStreak:
		if p.Count < 1 {
			return bad("count must be ≥ 1")
		}
	case RuleNoMeeting:
		if p.Factor <= 0 {
			return bad("factor must be > 0")
		}
	case RuleConflictRise, RuleStressNew:
		if p.Count < 1 || p.WindowDays < 1 {
			return bad("count and window must be ≥ 1")
		}
	case RuleStateDrop:
		// Levels are 1..5, so a change is at most 4 steps.
		if p.Step < 1 || p.Step > 4 || p.MaxGapDays < 1 {
			return bad("step must be 1..4 and max_gap_days ≥ 1")
		}
	case RuleStateLowStreak:
		if p.N < 1 {
			return bad("n must be ≥ 1")
		}
	case RuleStateStale:
		if p.Days < 1 {
			return bad("days must be ≥ 1")
		}
	case RuleToneShorter, RuleTonePlainer, RulePostsDrop:
		if p.Percent < 1 || p.Percent > 100 {
			return bad("percent must be 1..100")
		}
	case RuleReplySlower:
		if p.Factor < 1 {
			return bad("factor must be ≥ 1")
		}
	}
	return nil
}
