// Package demo seeds the 예시 팀 of `chiron --demo`: made-up teammates with their
// 1:1 notes, approved evidence, state checks, one practice and a few work
// records, so a first-time user can look around before typing anything real.
//
// The team speaks the server language (i18n.Lang()): Korean names and notes
// with CHIRON_LANG=ko, English ones otherwise (seed_data_ko.go, seed_data_en.go).
//
// The seed goes through the store API only (the same validation the screens use)
// and writes only into the empty database it is given — Seed refuses a database
// that already has members, so example data is never mixed into real data. The
// content is fixed: every run seeds the same team, dated relative to now.
package demo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/rehearse"
	"github.com/forgen-team/chiron/internal/signals"
	"github.com/forgen-team/chiron/internal/store"
)

// ErrNotEmpty: the database already has members — the example team is only
// seeded into a fresh, throwaway data folder.
var ErrNotEmpty = errors.New("demo: the database already has members; the example team is seeded into an empty one only")

// Seed fills an empty, migrated database with the example team. now is the
// real time; the example dates are relative to its UTC day.
func Seed(ctx context.Context, st *store.SQLiteStore, now time.Time) error {
	existing, err := st.ListMembers(ctx)
	if err != nil {
		return fmt.Errorf("demo: list members: %w", err)
	}
	if len(existing) > 0 {
		return ErrNotEmpty
	}
	s := &seeder{ctx: ctx, st: st, now: now.UTC(), data: datasetFor(i18n.Lang()), hyps: map[string]string{}, ids: map[string]*memberIDs{}}
	// A ticking clock keeps created_at (and the ids' time part) in write order while every
	// row still looks "just entered"; observed/held days carry the story.
	st.SetClock(s.clock)
	defer st.SetClock(time.Now)
	for _, step := range []func() error{s.team, s.history, s.meetingsAndPrep, s.stateChecks, s.practice, s.work, s.portraits, s.lately, s.activity, s.promises, s.growth} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

const (
	strength = store.PolarityStrength
	caution  = store.PolarityCaution
)

// dataset is one language's example team.
type dataset struct {
	members    []memberSpec
	past, open []meetingSpec
	checks     []checkSpec
	workTypes  []string // the first is the type of most items
	work       []workSpec
	practice   practiceSpec
}

// datasetFor is the example team in lang (English unless Korean).
func datasetFor(lang string) dataset {
	if lang == i18n.KO {
		return datasetKO
	}
	return datasetEN
}

type seeder struct {
	ctx  context.Context
	st   *store.SQLiteStore
	now  time.Time
	data dataset
	tick int64
	// hyps: member|statement → hypothesis id (to link later evidence and candidates).
	hyps map[string]string
	ids  map[string]*memberIDs
}

// memberIDs is what later steps need about one member.
type memberIDs struct {
	id         string
	meetings   map[string]string // label → meeting id
	hypotheses []string
	evidence   []string
}

func (s *seeder) clock() time.Time {
	s.tick++
	return s.now.Add(time.Duration(s.tick) * time.Millisecond)
}

// day is the stored day (UTC midnight) n days from today.
func (s *seeder) day(n int) string {
	d := time.Date(s.now.Year(), s.now.Month(), s.now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, n)
	return d.Format(store.TimeLayout)
}

func ptr[T any](v T) *T { return &v }

// ---- 팀원 ----

type memberSpec struct {
	key, name, role, job string
	cadence              int
	focus                float64
}

func (s *seeder) team() error {
	for _, m := range s.data.members {
		created, err := s.st.CreateMember(s.ctx, store.NewMember{DisplayName: m.name, Role: ptr(m.role), StartedWithAt: ptr(s.day(-200)),
			MeetingCadenceDays: m.cadence, FocusHoursPerDay: m.focus, JobFamily: ptr(m.job)})
		if err != nil {
			return fmt.Errorf("demo: member %s: %w", m.name, err)
		}
		s.ids[m.key] = &memberIDs{id: created.ID, meetings: map[string]string{}}
	}
	return nil
}

// ---- 면담 ----

// evSpec is one candidate of a meeting. hyp makes a new hypothesis sentence;
// joins supports an earlier hypothesis of the same member (by its sentence).
type evSpec struct {
	axis, polarity, mode, grade string
	quote, situation, behavior  string
	hyp, joins                  string
}

type stateCandSpec struct{ axis, quote, kind string }

// meetingSpec is one 1:1: the free note and what came of it. approve are
// approved evidence, pending still wait for the user; extracted marks the
// candidate step as done; recorded closes the record.
type meetingSpec struct {
	member, label string
	daysAgo       int
	note          string
	approve       []evSpec
	pending       []evSpec
	states        []stateCandSpec
	extracted     bool
	recorded      bool
}

func (s *seeder) history() error {
	for _, m := range s.data.past {
		if err := s.meeting(m); err != nil {
			return err
		}
	}
	return nil
}

// meetingsAndPrep: the three open stages — 후보 확인(민수), 기록(지훈), 준비(서연).
func (s *seeder) meetingsAndPrep() error {
	for _, m := range s.data.open {
		if err := s.meeting(m); err != nil {
			return err
		}
	}
	m := s.ids["seoyeon"]
	if _, err := s.st.ReselectPrep(s.ctx, m.id, persona.Purpose{}); err != nil {
		return fmt.Errorf("demo: prep: %w", err)
	}
	if _, err := s.st.SetPrepSchedule(s.ctx, m.id, ptr(s.day(2))); err != nil {
		return fmt.Errorf("demo: prep schedule: %w", err)
	}
	// 이번 주 '오늘 1:1': 유나의 1:1 을 서울 날짜로 오늘에 잡아 둔다.
	today := s.now.In(signals.ActivityZone).Format(time.DateOnly) + "T00:00:00.000Z"
	if _, err := s.st.SetPrepSchedule(s.ctx, s.ids["yuna"].id, ptr(today)); err != nil {
		return fmt.Errorf("demo: today 1:1: %w", err)
	}
	return nil
}

func (s *seeder) meeting(spec meetingSpec) error {
	member := s.ids[spec.member]
	held := s.day(-spec.daysAgo)
	m, err := s.st.CreateMeetingRecord(s.ctx, member.id, held, spec.note)
	if err != nil {
		return fmt.Errorf("demo: meeting %s/%s: %w", spec.member, spec.label, err)
	}
	member.meetings[spec.label] = m.ID
	if spec.extracted {
		if err := s.candidates(member, m, spec, held); err != nil {
			return err
		}
	}
	if spec.recorded {
		if _, err := s.st.UpdateMeetingRecord(s.ctx, m.ID, store.MeetingPatch{Status: ptr(store.MeetingRecorded)}); err != nil {
			return fmt.Errorf("demo: close meeting %s/%s: %w", spec.member, spec.label, err)
		}
	}
	return nil
}

// candidates queues the meeting's candidates as the AI step would have, then
// approves the ones the example user already approved.
func (s *seeder) candidates(member *memberIDs, m store.Meeting, spec meetingSpec, held string) error {
	all := append(append([]evSpec{}, spec.approve...), spec.pending...)
	cands := make([]store.NewCandidate, 0, len(all))
	for _, e := range all {
		p, err := s.payload(member, spec, e)
		if err != nil {
			return err
		}
		cands = append(cands, store.NewCandidate{Payload: p, SensitiveFlags: []string{}})
	}
	states := make([]store.NewStateCandidate, 0, len(spec.states))
	for _, c := range spec.states {
		if !strings.Contains(spec.note, c.quote) {
			return fmt.Errorf("demo: state quote of %s/%s is not in its note: %q", spec.member, spec.label, c.quote)
		}
		states = append(states, store.NewStateCandidate{AxisKey: c.axis, Quote: c.quote, QuoteKind: c.kind})
	}
	if err := s.st.ReplaceMeetingCandidates(s.ctx, member.id, m.ID, cands, states); err != nil {
		return fmt.Errorf("demo: candidates %s/%s: %w", spec.member, spec.label, err)
	}
	stored, err := s.st.ListMeetingCandidates(s.ctx, m.ID)
	if err != nil {
		return fmt.Errorf("demo: list candidates: %w", err)
	}
	for i, e := range spec.approve {
		if err := s.approve(member, m.ID, stored[i].ID, e, held); err != nil {
			return err
		}
	}
	notes, err := json.Marshal(meetings.Notes{Joined: []meetings.Joined{}, Rejected: map[string]int{}, UnansweredAxes: []string{}})
	if err != nil {
		return fmt.Errorf("demo: encode notes: %w", err)
	}
	return s.st.SetMeetingExtraction(s.ctx, m.ID, store.ExtractionDone, notes)
}

func (s *seeder) payload(member *memberIDs, spec meetingSpec, e evSpec) ([]byte, error) {
	at := strings.Index(spec.note, e.quote)
	if at < 0 {
		return nil, fmt.Errorf("demo: quote of %s/%s is not in its note: %q", spec.member, spec.label, e.quote)
	}
	p := meetings.Payload{AxisKey: e.axis, Mode: e.mode, Grade: e.grade, Quote: e.quote, QuoteVerified: true,
		QuoteStart: at, QuoteEnd: at + len(e.quote), Situation: e.situation, Behavior: e.behavior, Polarity: e.polarity,
		SensitiveFlags: []string{}, Adjusted: []extract.Adjustment{}, NeedsCheck: []string{}}
	switch {
	case e.joins != "":
		p.Relation, p.HypothesisID, p.HypothesisStatement = "support", s.hyps[member.id+"|"+e.joins], e.joins
		if p.HypothesisID == "" {
			return nil, fmt.Errorf("demo: no hypothesis %q for %s", e.joins, spec.member)
		}
	default:
		p.Relation, p.ProposedStatement = "new", e.hyp
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("demo: encode candidate: %w", err)
	}
	return b, nil
}

func (s *seeder) approve(member *memberIDs, meetingID, candidateID string, e evSpec, held string) error {
	ev := store.NewEvidence{AxisKey: e.axis, SourceKind: store.SourceMeeting, ObservedAt: held, Mode: e.mode, Grade: e.grade, Quote: e.quote,
		Polarity: e.polarity, NewHypothesisStance: "support"}
	if e.situation != "" {
		ev.Situation = ptr(e.situation)
	}
	if e.behavior != "" {
		ev.Behavior = ptr(e.behavior)
	}
	if e.joins != "" {
		ev.Links = []store.EvidenceLink{{HypothesisID: s.hyps[member.id+"|"+e.joins], Stance: "support"}}
	} else {
		ev.NewHypothesis = &store.NewHypothesis{Statement: e.hyp}
	}
	c, err := s.st.ApproveCandidate(s.ctx, candidateID, store.ApproveInput{SourceID: meetingID, Evidence: ev})
	if err != nil {
		return fmt.Errorf("demo: approve %q: %w", e.quote, err)
	}
	member.evidence = append(member.evidence, c.Decision.EvidenceID)
	if c.Decision.HypothesisID != "" {
		s.hyps[member.id+"|"+e.hyp] = c.Decision.HypothesisID
		member.hypotheses = append(member.hypotheses, c.Decision.HypothesisID)
	}
	return nil
}

// ---- 상태 체크 ----

type checkSpec struct {
	member, meeting, axis, note, mode string
	level, daysAgo                    int
}

func (s *seeder) stateChecks() error {
	for _, c := range s.data.checks {
		member := s.ids[c.member]
		in := store.NewStateCheck{AxisKey: c.axis, ObservedAt: s.day(-c.daysAgo), Level: ptr(c.level), BasisNote: c.note, BasisMode: c.mode, SourceKind: "manual"}
		if c.meeting != "" {
			in.SourceKind, in.SourceID = "meeting", ptr(member.meetings[c.meeting])
		}
		if _, err := s.st.CreateStateChecks(s.ctx, member.id, []store.NewStateCheck{in}); err != nil {
			return fmt.Errorf("demo: state check %s/%s: %w", c.member, c.axis, err)
		}
	}
	return nil
}

// ---- 연습 ----

// practiceSpec is one finished rehearsal: the situation, the locked
// prediction, the reactions (a branch with a statement rests on that
// hypothesis, one without comes from what is not known) and the result,
// matched to the first branch.
type practiceSpec struct {
	situation, prediction, outcome string
	branches                       []branchSpec
}

type branchSpec struct{ summary, reply, axis, statement string }

// practice: one finished rehearsal of a tough message to seoyeon (prediction locked
// before the reactions, one result recorded).
func (s *seeder) practice() error {
	m := s.ids["seoyeon"]
	spec := s.data.practice
	r, err := s.st.CreateRehearsal(s.ctx, m.id, spec.situation)
	if err != nil {
		return fmt.Errorf("demo: rehearsal: %w", err)
	}
	if _, err := s.st.LockPrediction(s.ctx, r.ID, spec.prediction); err != nil {
		return fmt.Errorf("demo: lock prediction: %w", err)
	}
	snapshot, err := json.Marshal(rehearse.Snapshot{HypothesisIDs: nonNil(m.hypotheses), EvidenceIDs: nonNil(m.evidence)})
	if err != nil {
		return fmt.Errorf("demo: encode snapshot: %w", err)
	}
	basis := func(axis, statement string) []byte {
		b, _ := json.Marshal([]rehearse.Basis{{AxisKey: axis, HypothesisID: s.hyps[m.id+"|"+statement], EvidenceIDs: []string{}}})
		return b
	}
	none, _ := json.Marshal([]rehearse.Basis{})
	branches := make([]store.NewBranch, 0, len(spec.branches))
	for i, b := range spec.branches {
		branch := store.NewBranch{Rank: i + 1, Summary: b.summary, SampleReply: b.reply, Basis: none, FromUnknown: true}
		if b.statement != "" {
			if s.hyps[m.id+"|"+b.statement] == "" {
				return fmt.Errorf("demo: practice branch %d rests on no hypothesis %q", i+1, b.statement)
			}
			branch.Basis, branch.FromUnknown = basis(b.axis, b.statement), false
		}
		branches = append(branches, branch)
	}
	if err := s.st.SaveBranches(s.ctx, r.ID, snapshot, branches); err != nil {
		return fmt.Errorf("demo: save branches: %w", err)
	}
	stored, err := s.st.ListBranches(s.ctx, r.ID)
	if err != nil || len(stored) == 0 {
		return fmt.Errorf("demo: list branches: %v", err)
	}
	if _, err := s.st.SaveOutcome(s.ctx, r.ID, spec.outcome, &stored[0].ID, rehearse.HitPartial); err != nil {
		return fmt.Errorf("demo: save outcome: %w", err)
	}
	return nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// ---- 일 기록 ----

type workSpec struct {
	member, typ, title, status string
	estimate                   float64
	by                         string
	startedAgo, finishedAgo    int
	actual                     float64
}

func (s *seeder) work() error {
	types := map[string]string{}
	for _, label := range s.data.workTypes {
		t, err := s.st.CreateWorkType(s.ctx, label)
		if err != nil {
			return fmt.Errorf("demo: work type %s: %w", label, err)
		}
		types[label] = t.Key
	}
	for _, w := range s.data.work {
		in := store.NewWorkItem{MemberID: s.ids[w.member].id, TypeKey: types[w.typ], Title: w.title, EstimateHours: w.estimate, EstimateBy: w.by, Status: w.status}
		if w.startedAgo > 0 {
			in.StartedAt = ptr(s.day(-w.startedAgo))
		}
		if w.status == store.WorkDone {
			in.FinishedAt, in.ActualHours = ptr(s.day(-w.finishedAgo)), ptr(w.actual)
		}
		if _, err := s.st.CreateWorkItem(s.ctx, in); err != nil {
			return fmt.Errorf("demo: work item %q: %w", w.title, err)
		}
	}
	return nil
}
