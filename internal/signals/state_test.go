package signals

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

const testMember = "m1"

func ago(days int) time.Time { return testNow.AddDate(0, 0, -days) }

func rec(id string, axis StateAxis, level Level, ageDays int) StateCheckRecord {
	return StateCheckRecord{
		ID: id, MemberID: testMember, Axis: axis, ObservedAt: ago(ageDays), Level: level,
		BasisNote: "근거 " + id, BasisMode: ModeDid, CreatedAt: ago(ageDays),
	}
}

func mustCheck(t *testing.T, r StateCheckRecord) StateCheck {
	t.Helper()
	c, err := NewStateCheck(r)
	if err != nil {
		t.Fatalf("NewStateCheck(%s): %v", r.ID, err)
	}
	return c
}

func chk(t *testing.T, id string, axis StateAxis, level Level, ageDays int) StateCheck {
	t.Helper()
	return mustCheck(t, rec(id, axis, level, ageDays))
}

func ids(cs []StateCheck) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.ID)
	}
	return out
}

func TestNewStateCheckValidation(t *testing.T) {
	tests := []struct {
		name   string
		edit   func(*StateCheckRecord)
		wantOK bool
	}{
		{"ok", func(*StateCheckRecord) {}, true},
		{"unknown level is a value", func(r *StateCheckRecord) { r.Level = LevelUnknown }, true},
		{"level 6", func(r *StateCheckRecord) { r.Level = 6 }, false},
		{"level -1", func(r *StateCheckRecord) { r.Level = -1 }, false},
		{"empty basis note", func(r *StateCheckRecord) { r.BasisNote = "  " }, false},
		{"bad mode", func(r *StateCheckRecord) { r.BasisMode = "guess" }, false},
		{"trait axis", func(r *StateCheckRecord) { r.Axis = "stress_signs" }, false},
		{"no observed_at", func(r *StateCheckRecord) { r.ObservedAt = time.Time{} }, false},
		{"override without reason", func(r *StateCheckRecord) { r.SupersedesID = "old" }, false},
		{"override with reason", func(r *StateCheckRecord) { r.SupersedesID, r.OverrideReason = "old", "잘못 봄" }, true},
		{"supersedes itself", func(r *StateCheckRecord) { r.SupersedesID, r.OverrideReason = r.ID, "x" }, false},
		{"no member", func(r *StateCheckRecord) { r.MemberID = "" }, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := rec("c1", AxisStress, 3, 1)
			tc.edit(&r)
			_, err := NewStateCheck(r)
			if (err == nil) != tc.wantOK {
				t.Fatalf("err = %v, want ok = %v", err, tc.wantOK)
			}
			if err != nil && !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("err = %v, want ErrInvalidInput", err)
			}
		})
	}
}

func TestEffective(t *testing.T) {
	excluded := rec("x", AxisStress, 5, 3)
	excluded.Excluded = true
	fix := rec("fix", AxisStress, 2, 5)
	fix.SupersedesID, fix.OverrideReason = "orig", "단계 잘못 누름"
	badFix := rec("badfix", AxisEnergy, 1, 2)
	badFix.SupersedesID, badFix.OverrideReason, badFix.Excluded = "e1", "x", true

	checks := []StateCheck{
		chk(t, "late", AxisStress, 3, 1),
		mustCheck(t, excluded),
		chk(t, "orig", AxisStress, 4, 5),
		mustCheck(t, fix),
		chk(t, "e1", AxisEnergy, 3, 2),
		mustCheck(t, badFix),
		chk(t, "early", AxisMotivation, 3, 10),
	}
	got := ids(Effective(checks))
	// excluded, the superseded original and the excluded fix are gone; the
	// original of an excluded fix stays superseded.
	want := []string{"early", "fix", "late"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Effective = %v, want %v", got, want)
	}
}

func TestEffectiveSameDayOrder(t *testing.T) {
	a := rec("b-first", AxisStress, 2, 1)
	b := rec("a-second", AxisStress, 4, 1)
	b.CreatedAt = a.CreatedAt.Add(time.Hour)
	got := ids(Effective([]StateCheck{mustCheck(t, b), mustCheck(t, a)}))
	if want := []string{"b-first", "a-second"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v, want %v (created_at breaks same-day ties)", got, want)
	}
}

func TestCurrent(t *testing.T) {
	over := rec("new", AxisStress, 2, 3)
	over.SupersedesID, over.OverrideReason = "old", "다시 물어봄"
	exc := rec("exc", AxisStress, 5, 1)
	exc.Excluded = true
	tests := []struct {
		name      string
		checks    []StateCheck
		wantID    string
		wantFound bool
		wantStale bool
	}{
		{"none", nil, "", false, false},
		{"latest wins", []StateCheck{chk(t, "a", AxisStress, 2, 9), chk(t, "b", AxisStress, 4, 2)}, "b", true, false},
		{"override replaces", []StateCheck{chk(t, "old", AxisStress, 5, 3), mustCheck(t, over)}, "new", true, false},
		{"excluded skipped", []StateCheck{chk(t, "a", AxisStress, 3, 4), mustCheck(t, exc)}, "a", true, false},
		{"other axis ignored", []StateCheck{chk(t, "e", AxisEnergy, 3, 1)}, "", false, false},
		{"unknown is current", []StateCheck{chk(t, "a", AxisStress, 4, 5), chk(t, "u", AxisStress, LevelUnknown, 1)}, "u", true, false},
		{"21 days not stale", []StateCheck{chk(t, "a", AxisStress, 3, 21)}, "a", true, false},
		{"22 days stale", []StateCheck{chk(t, "a", AxisStress, 3, 22)}, "a", true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cv := Current(tc.checks, AxisStress, testNow, 0)
			if cv.Found != tc.wantFound || cv.Stale != tc.wantStale || (cv.Found && cv.Check.ID != tc.wantID) {
				t.Fatalf("Current = {id %s found %v stale %v}, want {%s %v %v}",
					cv.Check.ID, cv.Found, cv.Stale, tc.wantID, tc.wantFound, tc.wantStale)
			}
		})
	}
}

// AI candidates (state_candidates) must not reach the rules
// ("AI 후보는 확정 전 어디에도 안 쓰임"). The input has no candidate
// type, and a StateCheck not built by NewStateCheck is rejected.
func TestCandidatesCannotEnterInput(t *testing.T) {
	mt := reflect.TypeOf(MemberInput{})
	for i := 0; i < mt.NumField(); i++ {
		f := mt.Field(i)
		if strings.Contains(strings.ToLower(f.Name+f.Type.String()), "candidate") {
			t.Errorf("MemberInput.%s (%s) would let candidates in", f.Name, f.Type)
		}
	}
	if f, ok := reflect.TypeOf(StateCheck{}).FieldByName("confirmed"); !ok || f.IsExported() {
		t.Fatal("StateCheck needs an unexported confirmation field")
	}
	forged := StateCheck{StateCheckRecord: rec("forged", AxisStress, 5, 1)}
	in := Input{Now: testNow, Config: DefaultConfig(), Members: []MemberInput{
		{MemberID: testMember, MeetingCadenceDays: 14, StateChecks: []StateCheck{forged}},
	}}
	if _, err := Evaluate(in); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Evaluate with a hand-made check: err = %v, want ErrInvalidInput", err)
	}
	if got := Effective([]StateCheck{forged}); len(got) != 0 {
		t.Fatalf("Effective kept a hand-made check: %v", ids(got))
	}
}

func TestQuietNotice(t *testing.T) {
	tests := []struct {
		name   string
		checks []StateCheck
		want   bool
	}{
		{"21 days quiet", []StateCheck{chk(t, "a", AxisEnergy, 3, 21)}, false},
		{"22 days shows", []StateCheck{chk(t, "a", AxisEnergy, 3, 22)}, true},
		{"no checks shows", nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := evalOne(t, DefaultConfig(), MemberInput{StateChecks: tc.checks})
			if got := len(res.Quiet) == 1; got != tc.want {
				t.Fatalf("quiet = %v, want %v (%+v)", got, tc.want, res.Quiet)
			}
		})
	}
}
