package store

import (
	"context"

	"github.com/forgen-team/chiron/internal/signals"
)

// stateRules are the state rules this stage owns. The other rules are
// assembled by the home screen (stage 6).
var stateRules = map[signals.RuleKey]bool{
	signals.RuleStateDrop: true, signals.RuleStateLowStreak: true, signals.RuleStateStale: true,
}

// StateSignalPreview evaluates only the state rules for one member with the
// saved sensitivity, straight from the stored confirmed checks. Nothing is
// written: the 신호 민감도 screen uses it to show what the setting would raise.
func (s *SQLiteStore) StateSignalPreview(ctx context.Context, memberID string) ([]signals.Signal, error) {
	cfg, err := s.LoadSignalConfig(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.loadStateRecords(ctx, memberID)
	if err != nil {
		return nil, err
	}
	in, err := r.signalInput()
	if err != nil {
		return nil, err
	}
	res, err := signals.Evaluate(signals.Input{Now: s.now(), Members: []signals.MemberInput{in}, Config: stateOnly(cfg)})
	if err != nil {
		return nil, err
	}
	if res.Signals == nil {
		return []signals.Signal{}, nil
	}
	return res.Signals, nil
}

// stateOnly switches the non-state rules off in a copy of cfg.
func stateOnly(cfg signals.Config) signals.Config {
	out := signals.Config{Base: map[signals.RuleKey]signals.Rule{}, Members: map[string]map[signals.RuleKey]signals.Override{},
		StateRecencyDays: cfg.StateRecencyDays}
	for _, k := range signals.AllRules {
		r, err := cfg.RuleFor("", k)
		if err != nil || !stateRules[k] {
			r = signals.Rule{Enabled: false}
		}
		out.Base[k] = r
	}
	for member, rules := range cfg.Members {
		out.Members[member] = map[signals.RuleKey]signals.Override{}
		for k, o := range rules {
			if stateRules[k] {
				out.Members[member][k] = o
			}
		}
	}
	return out
}

func (r *stateRecords) signalInput() (signals.MemberInput, error) {
	in := signals.MemberInput{MemberID: r.member.ID, MeetingCadenceDays: r.member.MeetingCadenceDays, StateChecks: r.checks}
	for _, m := range r.meetings {
		if m.HeldAt == nil || m.Status == MeetingPlanned {
			continue
		}
		at, err := parseStateTime(*m.HeldAt)
		if err != nil {
			return in, err
		}
		in.Meetings = append(in.Meetings, signals.Meeting{ID: m.ID, HeldAt: at})
	}
	for _, iv := range r.interventions {
		x, err := signalIntervention(iv)
		if err != nil {
			return in, err
		}
		in.Interventions = append(in.Interventions, x)
	}
	return in, r.signalWork(&in)
}

func signalIntervention(iv Intervention) (signals.Intervention, error) {
	start, err := parseStateTime(iv.StartedOn)
	if err != nil {
		return signals.Intervention{}, err
	}
	out := signals.Intervention{ID: iv.ID, Summary: iv.Summary, StartedOn: start}
	if iv.EndedOn != nil {
		out.EndedOn, err = parseStateTime(*iv.EndedOn)
	}
	return out, err
}

func (r *stateRecords) signalWork(in *signals.MemberInput) error {
	for _, x := range r.interruptions {
		start, err := parseStateTime(x.StartsOn)
		if err != nil {
			return err
		}
		si := signals.Interruption{ID: x.ID, Kind: x.Kind, StartsOn: start, Planned: x.Planned}
		if x.EndsOn != nil {
			if si.EndsOn, err = parseStateTime(*x.EndsOn); err != nil {
				return err
			}
		}
		if x.Hours != nil {
			si.Hours = *x.Hours
		}
		in.Interruptions = append(in.Interruptions, si)
	}
	for _, w := range r.work {
		sw := signals.WorkItem{ID: w.ID, Title: w.Title, Status: signals.WorkStatus(w.Status)}
		if w.FinishedAt != nil {
			at, err := parseStateTime(*w.FinishedAt)
			if err != nil {
				return err
			}
			sw.FinishedAt = at
		}
		if w.ActualHours != nil {
			sw.ActualHours = *w.ActualHours
		}
		if f, ok := r.firstForecast[w.ID]; ok {
			sw.Forecast = &signals.FixedForecast{P05Hours: f.P05Hours, P95Hours: f.P95Hours}
		}
		in.Work = append(in.Work, sw)
	}
	return nil
}

// StateChecksByMember returns every member's stored checks for the
// allocation's state link.
func (s *SQLiteStore) StateChecksByMember(ctx context.Context) (map[string][]signals.StateCheck, error) {
	rows, err := listStateChecks(ctx, s.db, ``)
	if err != nil {
		return nil, err
	}
	checks, err := SignalChecks(rows)
	if err != nil {
		return nil, err
	}
	out := map[string][]signals.StateCheck{}
	for _, c := range checks {
		out[c.MemberID] = append(out[c.MemberID], c)
	}
	return out, nil
}
