package signals

import (
	"errors"
	"testing"
)

func TestPresetValues(t *testing.T) {
	tests := []struct {
		preset                  Preset
		label                   string
		stressCount, step, lowN int
	}{
		{PresetSensitive, "민감", 1, 1, 1},
		{PresetNormal, "보통", 1, 2, 2},
		{PresetInsensitive, "둔감", 2, 3, 3},
	}
	for _, tc := range tests {
		t.Run(string(tc.preset), func(t *testing.T) {
			rules, err := PresetRules(tc.preset)
			if err != nil {
				t.Fatal(err)
			}
			if got := PresetLabel(tc.preset); got != tc.label {
				t.Errorf("label = %q, want %q", got, tc.label)
			}
			if rules[RuleStressNew].Params.Count != tc.stressCount ||
				rules[RuleStateDrop].Params.Step != tc.step ||
				rules[RuleStateLowStreak].Params.N != tc.lowN {
				t.Errorf("preset = (%d, %d, %d), want (%d, %d, %d)",
					rules[RuleStressNew].Params.Count, rules[RuleStateDrop].Params.Step,
					rules[RuleStateLowStreak].Params.N, tc.stressCount, tc.step, tc.lowN)
			}
			if len(rules) != len(AllRules) {
				t.Errorf("preset has %d rules, want %d", len(rules), len(AllRules))
			}
			for k, r := range rules {
				if !r.Enabled {
					t.Errorf("%s disabled in preset", k)
				}
			}
			if err := (Config{Base: rules}).Validate(); err != nil {
				t.Errorf("preset invalid: %v", err)
			}
		})
	}
	if _, err := PresetRules("loud"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("unknown preset err = %v", err)
	}
}

func TestConfigValidate(t *testing.T) {
	off := Override{Rule: Rule{Enabled: false}, Reason: "본인이 원함"}
	tests := []struct {
		name string
		cfg  Config
		ok   bool
	}{
		{"default", DefaultConfig(), true},
		{"empty falls back", Config{}, true},
		{"override with reason", Config{Members: map[string]map[RuleKey]Override{"m": {RuleStateDrop: off}}}, true},
		{"override without reason", Config{Members: map[string]map[RuleKey]Override{"m": {RuleStateDrop: {Rule: off.Rule}}}}, false},
		{"override without member", Config{Members: map[string]map[RuleKey]Override{"": {RuleStateDrop: off}}}, false},
		{"unknown rule", Config{Base: map[RuleKey]Rule{"vibes": {Enabled: true}}}, false},
		{"step 0", Config{Base: map[RuleKey]Rule{RuleStateDrop: {Enabled: true, Params: Params{Step: 0, MaxGapDays: 21}}}}, false},
		{"step 5", Config{Base: map[RuleKey]Rule{RuleStateDrop: {Enabled: true, Params: Params{Step: 5, MaxGapDays: 21}}}}, false},
		{"disabled keeps any params", Config{Base: map[RuleKey]Rule{RuleStateDrop: {Enabled: false}}}, true},
		{"factor 0", Config{Base: map[RuleKey]Rule{RuleNoMeeting: {Enabled: true}}}, false},
		{"negative recency", Config{StateRecencyDays: -1}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if (err == nil) != tc.ok {
				t.Fatalf("Validate = %v, want ok %v", err, tc.ok)
			}
		})
	}
}

func TestRuleForOverrideOnlyForThatMember(t *testing.T) {
	cfg, err := ConfigFromPreset(PresetNormal)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Members = map[string]map[RuleKey]Override{
		"m2": {RuleStateDrop: {Rule: Rule{Enabled: true, Params: Params{Step: 3, MaxGapDays: 21}}, Reason: "원래 기복이 큼, 본인 말"}},
	}
	tests := []struct {
		member   string
		wantStep int
	}{{"m1", DefaultDropStep}, {"m2", 3}}
	for _, tc := range tests {
		r, err := cfg.RuleFor(tc.member, RuleStateDrop)
		if err != nil {
			t.Fatal(err)
		}
		if r.Params.Step != tc.wantStep {
			t.Errorf("%s step = %d, want %d", tc.member, r.Params.Step, tc.wantStep)
		}
	}
	empty := Config{}
	r, err := empty.RuleFor("m1", RuleStateLowStreak)
	if err != nil || !r.Enabled || r.Params.N != DefaultLowStreakN {
		t.Fatalf("fallback = %+v, %v; want 보통 preset", r, err)
	}
}
