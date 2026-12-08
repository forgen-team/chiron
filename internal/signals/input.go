package signals

import (
	"fmt"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// MemberInput is one member's records as plain values. The caller loads only
// approved / confirmed rows: evidence is the approved table, state checks go
// through NewStateCheck, conflicts come from recomputed hypotheses.
type MemberInput struct {
	MemberID           string
	MeetingCadenceDays int       // members.meeting_cadence_days
	StartedWithAt      time.Time // members.started_with_at (no_meeting before any meeting)

	Meetings      []Meeting      // held or recorded meetings only
	Work          []WorkItem     // work_items + the forecast fixed before start
	Interruptions []Interruption // work_interruptions
	Conflicts     []ConflictSpan // hypotheses' 'conflict' periods
	Evidence      []Evidence     // approved evidence; stress_new reads stress_signs
	OwnSigns      []OwnSign      // stress_signs G4 hypotheses ("나의 신호")
	StateChecks   []StateCheck
	Interventions []Intervention
	Acks          []Ack

	// 요즘 변화: activity_daily of the last 9 weeks, the member's first post
	// day, the team's first collected day (the first collection brings the
	// past 8 weeks) and the posts of the last 7 days (evidence rows).
	Activity      []ActivityDay
	FirstActivity string
	CollectedFrom string
	RecentPosts   []ActivityPost
}

// Meeting is one held meeting. AskedAxes are the axes of the questions asked
// (meeting_items with outcome asked), used by conflict_rise's end condition.
type Meeting struct {
	ID        string
	HeldAt    time.Time
	AskedAxes []string
}

// WorkStatus is work_items.status.
type WorkStatus string

const (
	WorkPlanned    WorkStatus = "planned"
	WorkInProgress WorkStatus = "in_progress"
	WorkDone       WorkStatus = "done"
	WorkDropped    WorkStatus = "dropped"
)

// FixedForecast is the forecasts row fixed before the work started.
type FixedForecast struct {
	P05Hours, P95Hours float64
	P90Date            time.Time
}

// WorkItem is one work_items row. Items without a fixed forecast are skipped
// by delay_streak: there is no "시작 전 고정한 P90" to compare with.
type WorkItem struct {
	ID          string
	Title       string
	Status      WorkStatus
	StartedAt   time.Time
	FinishedAt  time.Time
	ActualHours float64
	Forecast    *FixedForecast
}

// overP90 reports a finished item whose actual hours passed the fixed upper
// bound. [추정] forecasts has no p90_hours column; the upper end of the fixed
// 90% interval (p95_hours, the same bound D2 checks) stands for "P90".
func (w WorkItem) overP90() bool {
	return w.Forecast != nil && w.ActualHours > w.Forecast.P95Hours
}

// overdue reports an in-progress item past its fixed 90% date.
func (w WorkItem) overdue(now time.Time) bool {
	return w.Status == WorkInProgress && w.Forecast != nil && !w.Forecast.P90Date.IsZero() &&
		dayOf(now).After(dayOf(w.Forecast.P90Date))
}

// Interruption is one work_interruptions row. EndsOn zero = one day; Hours is
// per covered day (leave takes the whole day).
type Interruption struct {
	ID       string
	Kind     string // incident|review_wait|leave|oncall|other
	StartsOn time.Time
	EndsOn   time.Time
	Hours    float64
	Planned  bool
}

func (in Interruption) end() time.Time {
	if in.EndsOn.IsZero() {
		return dayOf(in.StartsOn)
	}
	return dayOf(in.EndsOn)
}

// ConflictSpan is one period during which a hypothesis' confidence was
// '충돌'. Until zero = still in conflict.
type ConflictSpan struct {
	HypothesisID    string
	AxisKey         string
	Statement       string
	SayDo           bool // support/contradict modes differ: "말-행동 충돌"
	Since           time.Time
	Until           time.Time
	SupportQuote    string
	ContradictQuote string
}

func (c ConflictSpan) activeAt(t time.Time) bool {
	return !c.Since.After(t) && (c.Until.IsZero() || c.Until.After(t))
}

// AxisStressSigns is the trait axis stress_new reads.
const AxisStressSigns = "stress_signs"

// GradeObserved is G1 행동 관찰.
const GradeObserved = "G1"

// Evidence is one approved evidence row. ApprovedAt is evidence.created_at:
// rows enter that table only on approval.
type Evidence struct {
	ID         string
	AxisKey    string
	Grade      string
	Quote      string
	Situation  string
	Behavior   string
	ObservedAt time.Time
	ApprovedAt time.Time
	Excluded   bool
}

// OwnSign is a signal the member said is theirs (stress_signs G4 hypothesis).
type OwnSign struct {
	HypothesisID string
	Statement    string
	Situation    string
	Behavior     string
}

// Intervention is one interventions row. EndedOn zero = still going.
type Intervention struct {
	ID        string
	Summary   string
	StartedOn time.Time
	EndedOn   time.Time
}

func (iv Intervention) openAt(now time.Time) bool {
	return !dayOf(iv.StartedOn).After(dayOf(now)) &&
		(iv.EndedOn.IsZero() || !dayOf(iv.EndedOn).Before(dayOf(now)))
}

// Ack is the user saying a rule's matter was handled: delay_streak "다룸"
// in a meeting record, stress_new "확인함". It ends signals of that
// rule whose condition began before At.
type Ack struct {
	Rule RuleKey
	At   time.Time
}

func (m *MemberInput) acked(rule RuleKey, since time.Time) bool {
	for _, a := range m.Acks {
		if a.Rule == rule && a.At.After(since) {
			return true
		}
	}
	return false
}

func (m *MemberInput) validate() error {
	if m.MemberID == "" {
		return fmt.Errorf("%w: member without id", ErrInvalidInput)
	}
	if m.MeetingCadenceDays <= 0 {
		return fmt.Errorf("%w: member %s: meeting cadence must be > 0", ErrInvalidInput, m.MemberID)
	}
	for _, c := range m.StateChecks {
		if !c.confirmed {
			return fmt.Errorf("%w: member %s: state check %q not built by NewStateCheck", ErrInvalidInput, m.MemberID, c.ID)
		}
		if c.MemberID != m.MemberID {
			return fmt.Errorf("%w: state check %q belongs to %s, not %s", ErrInvalidInput, c.ID, c.MemberID, m.MemberID)
		}
	}
	return nil
}

// interruptionLabel: the kind names, message keys.
var interruptionLabel = map[string]string{
	"incident": "screen.signal.kind.incident", "review_wait": "screen.signal.kind.review_wait",
	"leave": "screen.signal.kind.leave", "oncall": "screen.signal.kind.oncall", "other": "screen.signal.kind.other",
}

func (in Interruption) label() i18n.Msg {
	if key, ok := interruptionLabel[in.Kind]; ok {
		return i18n.M(key)
	}
	return i18n.M("screen.signal.word.plain", i18n.P("text", in.Kind))
}

func (in Interruption) line() i18n.Msg {
	span := i18n.M(i18n.DayKey, i18n.P("day", fmtDay(in.StartsOn)))
	if !in.end().Equal(dayOf(in.StartsOn)) {
		span = i18n.M("screen.signal.word.day_span", day("from", in.StartsOn), day("to", in.end()))
	}
	return i18n.M("screen.signal.line.interruption", i18n.L("kind", in.label()), i18n.L("span", span))
}
