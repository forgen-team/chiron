package work

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// Row is one member's range. It carries dates and reasons only: no hours,
// μ or multiplier, so the screen cannot turn it into a speed comparison.
type Row struct {
	MemberID   string      `json:"memberId"`
	Name       string      `json:"name"`
	P50Date    string      `json:"p50Date"`
	P90Date    string      `json:"p90Date"`
	Reasons    []string    `json:"reasons"`
	History    History     `json:"history"`
	MemberView *MemberView `json:"memberView"`
	StateLink  string      `json:"stateLink"`
	State      *StateNote  `json:"state"`
}

// History says how much the range leans on the member's own record.
type History struct {
	Basis       string `json:"basis"`
	Count       int    `json:"count"`
	LowHistory  bool   `json:"lowHistory"`
	TeamAverage bool   `json:"teamAverage"`
	Text        string `json:"text"`
}

// MemberView is the latest thing the member said about this kind of work
// (shown beside the range, never applied automatically).
type MemberView struct {
	Text           string   `json:"text"`
	CorrectedRatio *float64 `json:"correctedRatio"`
	ReviewedAt     string   `json:"reviewedAt"`
}

// TeamAverageText is the cold-start label the stage-5 check looks for.
func TeamAverageText() string { return i18n.T("screen.work.team_average") }

func (p *Planner) screen(d *memberData, model *forecast.Model, cands []store.Member, res forecast.Result, task TaskInfo, start time.Time) Plan {
	plan := Plan{
		Seed: res.Seed, Runs: res.Runs, Start: start.Format(DayLayout), Task: task,
		FlowWarnings: p.flowWarnings(d, cands), Rows: []Row{}, NeedsCheck: needsCheck(d, model), Notice: Notice(),
	}
	for i, mf := range res.Members {
		m := cands[i]
		last := mf.Tasks[len(mf.Tasks)-1]
		row := Row{
			MemberID: m.ID, Name: m.DisplayName,
			P50Date: last.P50Date.Format(DayLayout), P90Date: last.P90Date.Format(DayLayout),
			Reasons:    reasons(d, m, start, last.P90Date, skipOf(task)),
			History:    history(last.Estimate),
			MemberView: memberView(d.reviews, m.ID, task.TypeKey),
			StateLink:  string(last.Detail.StateLink),
			State:      d.state.note(m.ID, last.Detail.StateLink),
		}
		plan.Rows = append(plan.Rows, row)
	}
	return plan
}

func history(e forecast.Estimate) History {
	h := History{Basis: string(e.Basis), Count: e.CountPK, LowHistory: e.LowHistory, TeamAverage: e.StartsFromTeamAverage()}
	switch {
	case h.TeamAverage:
		h.Text = TeamAverageText()
	case e.Basis == forecast.BasisOwnOverall:
		h.Text = i18n.T("screen.work.history_none_type")
	case e.LowHistory:
		h.Text = i18n.T("screen.work.history_low", e.CountPK)
	default:
		h.Text = i18n.T("screen.work.history", e.CountPK)
	}
	return h
}

// reasons come first on the row: work ahead, then planned
// absences that fall before the 90% date.
func reasons(d *memberData, m store.Member, start, p90 time.Time, skip ...string) []string {
	out := []string{}
	q := d.queue(m.ID, skip...)
	if len(q) == 0 {
		out = append(out, i18n.T("screen.work.queue_empty"))
	} else {
		var hours float64
		for _, w := range q {
			hours += w.EstimateHours
		}
		out = append(out, i18n.T("screen.work.queue", len(q), trimHours(hours)))
	}
	for _, in := range d.interrupt[m.ID] {
		if text, ok := plannedText(in, start, p90); ok {
			out = append(out, text)
		}
	}
	return out
}

func skipOf(t TaskInfo) string {
	if t.WorkItemID == nil {
		return ""
	}
	return *t.WorkItemID
}

var kindKeys = map[string]string{
	"incident": "screen.work.kind_incident", "review_wait": "screen.work.kind_review_wait", "leave": "screen.work.kind_leave",
	"oncall": "screen.work.kind_oncall", "other": "screen.work.kind_other",
}

// kindLabel is the screen word of an interruption kind.
func kindLabel(kind string) string {
	if key, ok := kindKeys[kind]; ok {
		return i18n.T(key)
	}
	return kind
}

func plannedText(in store.Interruption, start, until time.Time) (string, bool) {
	if !in.Planned {
		return "", false
	}
	from, err := parseStored(in.StartsOn)
	if err != nil {
		return "", false
	}
	to := from
	if in.EndsOn != nil {
		if t, err := parseStored(*in.EndsOn); err == nil {
			to = t
		}
	}
	if to.Before(start) || from.After(until) {
		return "", false
	}
	when := shortDay(from)
	if !to.Equal(from) {
		when += "~" + shortDay(to)
	}
	return when + " " + kindLabel(in.Kind), true
}

func shortDay(t time.Time) string { return fmt.Sprintf("%d/%d", int(t.Month()), t.Day()) }

// trimHours prints 18 as "18" and 7.5 as "7.5".
func trimHours(h float64) string {
	r := math.Round(h*10) / 10
	return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.1f", r), "0"), ".")
}

func memberView(reviews []store.EstimateReview, memberID, typeKey string) *MemberView {
	for _, r := range reviews { // newest first
		if r.MemberID == memberID && r.TypeKey == typeKey {
			return &MemberView{Text: r.MemberView, CorrectedRatio: r.CorrectedRatio, ReviewedAt: r.ReviewedAt}
		}
	}
	return nil
}

func needsCheck(d *memberData, model *forecast.Model) []NeedsCheck {
	out := []NeedsCheck{}
	for _, ex := range model.Excluded() {
		w, ok := d.item(ex.ID)
		if !ok {
			continue
		}
		reason := i18n.T("screen.work.excluded_outlier")
		if ex.Reason == forecast.ExcludeInvalid {
			reason = i18n.T("screen.work.excluded_invalid")
		}
		out = append(out, NeedsCheck{WorkItemID: w.ID, Title: w.Title, Reason: reason})
	}
	return out
}
