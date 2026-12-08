package persona

import (
	"math"
	"testing"
	"time"
)

var now = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

// noDecay isolates the thresholds: an infinite half-life makes r(e) = 1.
func noDecay() Params {
	p := DefaultParams()
	p.HalfLifeDays = math.Inf(1)
	return p
}

// ev builds a link observed daysAgo days before now.
func ev(stance Stance, grade Grade, mode Mode, daysAgo float64, situation string) Link {
	at := now.Add(-time.Duration(daysAgo * 24 * float64(time.Hour)))
	return Link{Stance: stance, Evidence: Evidence{Grade: grade, Mode: mode, ObservedAt: at, Situation: situation}}
}

func sup(g Grade, m Mode, daysAgo float64) Link { return ev(Support, g, m, daysAgo, "") }
func con(g Grade, m Mode, daysAgo float64) Link { return ev(Contradict, g, m, daysAgo, "") }

func TestConfidenceLevels(t *testing.T) {
	cases := []struct {
		name  string
		links []Link
		want  Level
	}{
		{"no evidence", nil, Unknown},
		{"S+ 0.3 (one hearsay)", []Link{sup(G5, Said, 0)}, Unknown},
		{"S+ exactly 0.5 is not unknown", []Link{sup(G4, Said, 0)}, Low},
		{"S+ 1.4 on two days", []Link{sup(G2, Said, 1), sup(G2, Said, 2)}, Low},
		{"S+ 2.0 but one day only", []Link{sup(G1, Did, 1), sup(G1, Did, 1)}, Low},
		{"S+ exactly 1.5 on two days", []Link{sup(G2, Said, 1), sup(G5, Said, 2), sup(G4, Said, 3)}, Medium},
		{"S+ 3.5 without did", []Link{sup(G2, Said, 1), sup(G2, Said, 2), sup(G2, Said, 3), sup(G2, Said, 4), sup(G2, Said, 5)}, Medium},
		{"S+ 2.5 with did", []Link{sup(G1, Did, 1), sup(G1, Did, 2), sup(G3, Said, 3)}, Medium},
		{"S+ exactly 3.0 with did on two days", []Link{sup(G1, Did, 1), sup(G1, Did, 2), sup(G1, Did, 2)}, High},
		{"S- 0.3 is below the conflict floor", []Link{sup(G4, Said, 1), con(G5, Said, 2)}, Low},
		{"S- exactly 0.5 and ≥ 0.4·S+", []Link{sup(G1, Did, 1), con(G4, Said, 2)}, Conflict},
		{"S- exactly 0.4·S+", []Link{sup(G1, Did, 1), sup(G1, Did, 2), sup(G4, Said, 3), con(G1, Did, 4)}, Conflict},
		{"S- just under 0.4·S+", []Link{sup(G1, Did, 1), sup(G1, Did, 2), sup(G4, Said, 3), con(G3, Said, 4), con(G5, Said, 4)}, Medium},
		{"contradiction only", []Link{con(G1, Did, 1)}, Conflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Confidence("", tc.links, now, noDecay()).Level; got != tc.want {
				t.Fatalf("level %s, want %s", got, tc.want)
			}
		})
	}
}

func TestSaidDidConflictNaming(t *testing.T) {
	cases := []struct {
		name  string
		links []Link
		want  bool
	}{
		{"said support vs did contradict", []Link{sup(G4, Said, 1), con(G1, Did, 2)}, true},
		{"did support vs said contradict", []Link{sup(G1, Did, 1), con(G2, Said, 2)}, true},
		{"same mode on both sides", []Link{sup(G1, Did, 1), con(G1, Did, 2)}, false},
		{"not a conflict at all", []Link{sup(G1, Did, 1), sup(G1, Did, 3), con(G5, Said, 2)}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Confidence("", tc.links, now, noDecay()).SaidDidConflict; got != tc.want {
				t.Fatalf("said-did conflict %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRecency(t *testing.T) {
	p := DefaultParams()
	cases := []struct {
		name    string
		daysAgo float64
		want    float64 // contribution of one G1 support
	}{
		{"today", 0, 1},
		{"one half-life", 180, 0.5},
		{"two half-lives", 360, 0.25},
		{"exactly 365 days still counts", 365, math.Pow(0.5, 365.0/180)},
		{"one hour past 365 days is left out", 365 + 1.0/24, 0},
		{"future date counts as today", -3, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Confidence("", []Link{sup(G1, Did, tc.daysAgo)}, now, p).Support
			if math.Abs(got-tc.want) > 1e-12 {
				t.Fatalf("S+ %v, want %v", got, tc.want)
			}
		})
	}
}

// Decay can move a hypothesis down a level: the same evidence is medium today
// and low half a year later.
func TestRecencyLowersTheLevel(t *testing.T) {
	links := []Link{sup(G1, Did, 1), sup(G1, Did, 2)} // S+ ≈ 2.0
	if got := Confidence("", links, now, DefaultParams()).Level; got != Medium {
		t.Fatalf("today %s, want medium", got)
	}
	later := now.Add(200 * 24 * time.Hour) // S+ ≈ 2·0.5^(201/180) ≈ 0.93
	if got := Confidence("", links, later, DefaultParams()).Level; got != Low {
		t.Fatalf("200 days later %s, want low", got)
	}
	if got := Confidence("", links, now.Add(400*24*time.Hour), DefaultParams()).Level; got != Unknown {
		t.Fatalf("400 days later %s, want unknown (all evidence too old)", got)
	}
}

func TestConditionalHypothesis(t *testing.T) {
	const senior = "리뷰어가 선배일 때"
	cases := []struct {
		name      string
		situation string
		links     []Link
		wantS     float64
		wantContr float64
		wantLevel Level
	}{
		{"general hypothesis counts every situation", "",
			[]Link{ev(Support, G1, Did, 1, senior), ev(Support, G1, Did, 2, "마감 직전")}, 2, 0, Medium},
		{"same situation counts fully (case/space-insensitive)", senior,
			[]Link{ev(Support, G1, Did, 1, senior), ev(Support, G1, Did, 2, "  "+senior+" ")}, 2, 0, Medium},
		{"unconditioned support counts half", senior,
			[]Link{ev(Support, G1, Did, 1, ""), ev(Support, G1, Did, 2, "")}, 1, 0, Low},
		{"other situation does not count", senior,
			[]Link{ev(Support, G1, Did, 1, "마감 직전")}, 0, 0, Unknown},
		{"unconditioned contradiction does not count", senior,
			[]Link{ev(Support, G1, Did, 1, senior), ev(Contradict, G1, Did, 2, "")}, 1, 0, Low},
		{"same-situation contradiction counts", senior,
			[]Link{ev(Support, G1, Did, 1, senior), ev(Contradict, G1, Did, 2, senior)}, 1, 1, Conflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := Confidence(tc.situation, tc.links, now, noDecay())
			if math.Abs(r.Support-tc.wantS) > 1e-12 || math.Abs(r.Contra-tc.wantContr) > 1e-12 || r.Level != tc.wantLevel {
				t.Fatalf("S+ %v S- %v %s, want %v %v %s", r.Support, r.Contra, r.Level, tc.wantS, tc.wantContr, tc.wantLevel)
			}
		})
	}
}

func TestExcludedAndCounts(t *testing.T) {
	excluded := sup(G1, Did, 1)
	excluded.Evidence.Excluded = true
	links := []Link{excluded, sup(G2, Said, 3), sup(G1, Did, 5), con(G5, Said, 2)}
	r := Confidence("", links, now, noDecay())
	if r.SupportN != 2 || r.ContraN != 1 || r.SaidN != 2 || r.DidN != 1 || r.Occasions != 2 || !r.HasDid {
		t.Fatalf("counts %+v", r)
	}
	if want := now.Add(-2 * 24 * time.Hour); !r.NewestAt.Equal(want) {
		t.Fatalf("newest %v, want %v (the excluded one must not count)", r.NewestAt, want)
	}
}

func TestGradeWeightOverride(t *testing.T) {
	// Channel axis: G4 weighs 0.8, so two preferences on two days reach 1.6 → medium.
	links := []Link{sup(G4, Said, 1), sup(G4, Said, 2)}
	if got := Confidence("", links, now, noDecay()).Level; got != Low {
		t.Fatalf("default weights %s, want low", got)
	}
	p := noDecay().WithGradeWeights(map[Grade]float64{G4: 0.8})
	if got := Confidence("", links, now, p).Level; got != Medium {
		t.Fatalf("G4 0.8 %s, want medium", got)
	}
	if DefaultGradeWeights()[G4] != 0.5 {
		t.Fatal("WithGradeWeights must not change the defaults")
	}
}

func TestAxisLevel(t *testing.T) {
	cases := []struct {
		levels []Level
		want   Level
	}{
		{nil, Unknown},
		{[]Level{Unknown, Low}, Low},
		{[]Level{Low, High, Medium}, High},
		{[]Level{High, Conflict, Low}, Conflict},
	}
	for _, tc := range cases {
		if got := AxisLevel(tc.levels); got != tc.want {
			t.Fatalf("AxisLevel(%v) = %s, want %s", tc.levels, got, tc.want)
		}
	}
}
