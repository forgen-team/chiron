package persona

import (
	"reflect"
	"testing"
	"time"
)

func sampleLinks() []Link {
	at := func(d int) time.Time { return selNow.AddDate(0, 0, -d) }
	return []Link{
		{Evidence: Evidence{ID: "a", Grade: G4, Mode: Said, ObservedAt: at(3)}, Stance: Support},
		{Evidence: Evidence{ID: "b", Grade: G1, Mode: Did, ObservedAt: at(9)}, Stance: Support},
		{Evidence: Evidence{ID: "c", Grade: G2, Mode: Said, ObservedAt: at(20)}, Stance: Contradict},
	}
}

// S6.5-4: a weight row holding the defaults gives exactly the old results.
func TestDefaultWeightsKeepResults(t *testing.T) {
	one := 1.0
	defaults := AxisWeight{Importance: &one, GradeWeights: DefaultGradeWeights()}
	for _, w := range []AxisWeight{{}, defaults} {
		if err := w.Validate(); err != nil {
			t.Fatal(err)
		}
		got := Confidence("", sampleLinks(), selNow, w.Params(DefaultParams()))
		want := Confidence("", sampleLinks(), selNow, DefaultParams())
		if got != want {
			t.Fatalf("weights %+v: %+v, want %+v", w, got, want)
		}
		in := baseInput()
		for i := range in.Axes {
			in.Axes[i].Importance = w.ImportanceOr(in.Axes[i].Importance)
		}
		if a, b := SelectScenarios(in), SelectScenarios(baseInput()); !reflect.DeepEqual(a, b) {
			t.Fatalf("selection changed with default weights:\n%+v\n%+v", a, b)
		}
	}
}

func TestWeightsReachConfidenceAndSelection(t *testing.T) {
	heavy := AxisWeight{GradeWeights: map[Grade]float64{G4: 2, G1: 2}}
	if a, b := Confidence("", sampleLinks(), selNow, heavy.Params(DefaultParams())), Confidence("", sampleLinks(), selNow, DefaultParams()); a.Support <= b.Support {
		t.Fatalf("heavier grade weights must raise S⁺: %v vs %v", a.Support, b.Support)
	}
	three := 3.0
	in := withAxis(baseInput(), "channel", func(a *AxisState) { a.Importance = AxisWeight{Importance: &three}.ImportanceOr(1) })
	if first := axesOf(SelectScenarios(in).Questions)[0]; first != "channel" {
		t.Fatalf("importance 3 on channel: first question axis %s, want channel", first)
	}
}

func TestAxisWeightValidate(t *testing.T) {
	neg, big := -0.1, 3.1
	for _, w := range []AxisWeight{{Importance: &neg}, {Importance: &big}, {GradeWeights: map[Grade]float64{"G6": 1}}, {GradeWeights: map[Grade]float64{G1: 2.5}}} {
		if w.Validate() == nil {
			t.Fatalf("%+v should be rejected", w)
		}
	}
}
