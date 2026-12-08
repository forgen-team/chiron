package work

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/store"
)

func (f *fixture) stateCheck(t *testing.T, memberID, axis string, level, daysAgo int) store.StateCheck {
	t.Helper()
	cs, err := f.st.CreateStateChecks(f.ctx, memberID, []store.NewStateCheck{{AxisKey: axis, Level: &level,
		ObservedAt: testNow.AddDate(0, 0, -daysAgo).Truncate(24 * time.Hour).Format(store.TimeLayout),
		BasisNote:  "장애 당번이 겹쳤다고 함", BasisMode: "said", SourceKind: "observation"}})
	if err != nil {
		t.Fatal(err)
	}
	return cs[0]
}

func fixedDetailOf(t *testing.T, fx Fixed) fixedDetail {
	t.Helper()
	var d fixedDetail
	if err := json.Unmarshal([]byte(fx.Forecast.ModelDetail), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// 단계 6.5 검증: a member with a recent bad state gets only a wider 90%
// range; the median stays put because μ is not moved.
func TestStateLinkWidensOnlyTheRange(t *testing.T) {
	f := newFixture(t)
	f.p.State = f.st
	before, err := f.p.Fix(f.ctx, f.request(11, f.minsu.ID), f.minsu.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.stateCheck(t, f.minsu.ID, "st_stress", 4, 2)
	after, err := f.p.Fix(f.ctx, f.request(11, f.minsu.ID), f.minsu.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, a := before.Forecast, after.Forecast
	if d := fixedDetailOf(t, after); d.StateLink != forecast.StateWidened || d.Mu != fixedDetailOf(t, before).Mu {
		t.Fatalf("detail %+v: want widened with the same μ", d.ModelDetail)
	}
	if !(a.P05Hours < b.P05Hours && a.P95Hours > b.P95Hours) {
		t.Fatalf("90%% range not wider: before %.2f~%.2f after %.2f~%.2f", b.P05Hours, b.P95Hours, a.P05Hours, a.P95Hours)
	}
	if rel := math.Abs(a.P50Hours-b.P50Hours) / b.P50Hours; rel > 0.05 {
		t.Fatalf("P50 moved %.1f%% (%.2f → %.2f): μ must stay fixed", rel*100, b.P50Hours, a.P50Hours)
	}
	if after.Plan.Rows[0].P90Date < before.Plan.Rows[0].P90Date {
		t.Fatalf("P90 date earlier after widening: %s < %s", after.Plan.Rows[0].P90Date, before.Plan.Rows[0].P90Date)
	}
	note := after.Plan.Rows[0].State
	if note == nil || note.Kind != "bad" || !note.CanTurnOff || !strings.Contains(note.Text, "스트레스 4/5") {
		t.Fatalf("state note %+v", note)
	}
}

// "이번엔 끄기": same numbers as no link, and the fixed forecast says so.
func TestStateLinkTurnOffIsRecorded(t *testing.T) {
	f := newFixture(t)
	f.p.State = f.st
	f.stateCheck(t, f.minsu.ID, "st_energy", 2, 1)
	req := f.request(5, f.minsu.ID)
	req.StateOff = []string{f.minsu.ID}
	off, err := f.p.Fix(f.ctx, req, f.minsu.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d := fixedDetailOf(t, off); d.StateLink != forecast.StateDisabled || d.SigmaFactor != 1 {
		t.Fatalf("detail %+v, want disabled with factor 1", d.ModelDetail)
	}
	if n := off.Plan.Rows[0].State; n == nil || !n.Off {
		t.Fatalf("note %+v, want off", n)
	}
}

// Old checks (> 21 days), excluded checks and unconfirmed candidates never widen.
func TestStateLinkIgnoresStaleAndExcluded(t *testing.T) {
	f := newFixture(t)
	f.p.State = f.st
	f.stateCheck(t, f.minsu.ID, "st_stress", 5, 30)
	gone := f.stateCheck(t, f.haneul.ID, "st_stress", 5, 1)
	if _, err := f.st.SetStateCheckExcluded(f.ctx, gone.ID, true, "다른 팀원과 헷갈림"); err != nil {
		t.Fatal(err)
	}
	plan, err := f.p.Simulate(f.ctx, f.request(3, f.minsu.ID, f.haneul.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range plan.Rows {
		if r.StateLink != string(forecast.StateNone) {
			t.Fatalf("%s: link %s, want none", r.Name, r.StateLink)
		}
	}
	if n := plan.Rows[0].State; n == nil || n.Kind != "stale" {
		t.Fatalf("민수 note %+v, want stale only", n)
	}
	if plan.Rows[1].State != nil {
		t.Fatalf("하늘 note %+v, want none (only an excluded check)", plan.Rows[1].State)
	}
}
