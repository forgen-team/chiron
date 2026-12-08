package work

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
	"github.com/forgen-team/chiron/internal/store"
)

// StateSource is what the state link reads. A nil Planner.State runs
// every plan unwidened (tests that do not care, old wiring).
type StateSource interface {
	StateChecksByMember(ctx context.Context) (map[string][]signals.StateCheck, error)
	StateLink(ctx context.Context) (store.StateLinkSetting, error)
	StateRecencyDays(ctx context.Context) (int, error)
}

// StateNote is the row's state line: a recent bad check widens
// the range (σ only, μ fixed —); old checks show only "오래됨".
type StateNote struct {
	Kind       string `json:"kind"` // bad | stale
	Text       string `json:"text"`
	CanTurnOff bool   `json:"canTurnOff"`
	Off        bool   `json:"off"`
}

// stateView is the state link for one request.
type stateView struct {
	enabled bool
	factor  float64
	recent  map[string]signals.RecentState
}

func (p *Planner) loadState(ctx context.Context) (*stateView, error) {
	if p.State == nil {
		return nil, nil
	}
	setting, err := p.State.StateLink(ctx)
	if err != nil {
		return nil, err
	}
	days, err := p.State.StateRecencyDays(ctx)
	if err != nil {
		return nil, err
	}
	byMember, err := p.State.StateChecksByMember(ctx)
	if err != nil {
		return nil, err
	}
	sv := &stateView{enabled: setting.Enabled, factor: setting.SigmaFactor, recent: map[string]signals.RecentState{}}
	for id, checks := range byMember {
		sv.recent[id] = signals.Recent(checks, p.now(), days)
	}
	return sv, nil
}

// link is the forecast option for one member: widened when a recent check
// is bad, disabled when the user chose "이번엔 끄기" for this run.
func (sv *stateView) link(memberID string, off []string) forecast.StateLink {
	if sv == nil || !sv.enabled || len(sv.recent[memberID].Bad) == 0 {
		return forecast.StateNone
	}
	for _, id := range off {
		if id == memberID {
			return forecast.StateDisabled
		}
	}
	return forecast.StateWidened
}

// params applies the saved sigma factor ("설정에서 조절").
func (sv *stateView) params(base forecast.Params) forecast.Params {
	if sv != nil && sv.factor >= 1 {
		base.StateSigmaFactor = sv.factor
	}
	return base
}

func (sv *stateView) note(memberID string, link forecast.StateLink) *StateNote {
	if sv == nil {
		return nil
	}
	r := sv.recent[memberID]
	if len(r.Bad) == 0 {
		if r.Stale {
			return &StateNote{Kind: "stale", Text: i18n.T("screen.work.state_stale")}
		}
		return nil
	}
	head := i18n.T("screen.work.state_head", badText(r.Bad))
	switch {
	case !sv.enabled:
		return &StateNote{Kind: "bad", Text: i18n.T("screen.work.state_link_off", head)}
	case link == forecast.StateDisabled:
		return &StateNote{Kind: "bad", Text: i18n.T("screen.work.state_not_widened", head), CanTurnOff: true, Off: true}
	default:
		return &StateNote{Kind: "bad", Text: i18n.T("screen.work.state_widened", head), CanTurnOff: true}
	}
}

// badText: "11/24 스트레스 4/5 · 11/20 에너지 2/5".
func badText(bad []signals.CurrentValue) string {
	parts := make([]string, 0, len(bad))
	for _, cv := range bad {
		parts = append(parts, fmt.Sprintf("%s %s %d/5", shortDay(cv.Check.ObservedAt.In(time.UTC)), cv.Check.Axis.Label(), cv.Check.Level))
	}
	return strings.Join(parts, " · ")
}
