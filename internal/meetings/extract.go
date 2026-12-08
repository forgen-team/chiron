package meetings

import (
	"context"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
)

// Outcome is what one extraction produced.
type Outcome struct {
	Candidates      int   `json:"candidates"`
	StateCandidates int   `json:"stateCandidates"`
	Notes           Notes `json:"notes"`
}

// extraction is the raw material of one call: the texts that will be
// pseudonymized (note first) and how to rebuild the extract.Input from them.
type extraction struct {
	meeting store.Meeting
	source  string // SourceText: what quotes may come from
	token   string
	axes    []extract.Axis
	hyps    []store.Hypothesis
	items   []store.MeetingItem
	tags    []string
}

// Extract runs on the meeting note: send (pseudonymized, checked) →
// validate (quotes against the sent note) → restore and map quotes back to
// the original note → queue the candidates. A hold (*aisend.HoldError)
// or block sends nothing and keeps the candidates and state; only the notes
// record the hold (Notes.Hold) so the screen can show it after a reload.
func (s *Service) Extract(ctx context.Context, meetingID string) (Outcome, error) {
	x, err := s.load(ctx, meetingID)
	if err != nil {
		return Outcome{}, err
	}
	var in extract.Input
	reply, err := s.Sender.Send(ctx, aisend.Request{
		Purpose: aisend.PurposeExtract, MemberID: x.meeting.MemberID, SourceKind: "meeting", SourceID: meetingID,
		Inputs: x.inputs(),
		Build: func(p []string) (aisend.Prompt, error) {
			in = x.input(p)
			pr, err := extract.BuildPrompt(in, extract.Templates{})
			return aisend.Prompt{System: pr.System, User: pr.User}, err
		},
	})
	if err != nil {
		if h, ok := HoldOf(err); ok {
			s.hold(ctx, x.meeting, h)
		} else {
			s.fail(ctx, meetingID, aisend.ErrorCode(err))
		}
		return Outcome{}, err
	}
	res, err := extract.Parse(reply.Text, reply.Prompt.User, in)
	if err != nil {
		s.fail(ctx, meetingID, "unusable_reply")
		return Outcome{}, fmt.Errorf("%w: %v", ErrUnusableReply, err)
	}
	return s.save(ctx, x, reply, res)
}

func (s *Service) fail(ctx context.Context, meetingID, code string) {
	if err := s.Store.SetMeetingExtraction(ctx, meetingID, store.ExtractionFailed, encodeNotes(Notes{ErrorCode: code})); err != nil {
		logf("meetings: mark extraction failed: %v", err)
	}
}

// hold records a send refusal on the meeting, keeping its extraction state:
// candidates of an earlier extraction stay reviewable.
func (s *Service) hold(ctx context.Context, m store.Meeting, h *Hold) {
	state := deref(m.ExtractionState)
	if state == "" {
		state = store.ExtractionNone
	}
	if err := s.Store.SetMeetingExtraction(ctx, m.ID, state, WithHold(m.ExtractionNotes, h)); err != nil {
		logf("meetings: mark extraction held: %v", err)
	}
}

func (s *Service) load(ctx context.Context, meetingID string) (extraction, error) {
	m, err := s.Store.GetMeeting(ctx, meetingID)
	if err != nil {
		return extraction{}, err
	}
	x := extraction{meeting: m}
	if err := fillMember(ctx, s.Store, m.MemberID, &x); err != nil {
		return x, err
	}
	if x.items, err = s.Store.ListMeetingItems(ctx, meetingID); err != nil {
		return x, err
	}
	if x.source = SourceText(m, x.items); strings.TrimSpace(x.source) == "" {
		return x, ErrEmptyNote
	}
	x.tags, err = s.Store.SituationTags(ctx, m.MemberID)
	return x, err
}

// fillMember reads the member's token, the axes and the active hypotheses.
func fillMember(ctx context.Context, st SourceStore, memberID string, x *extraction) error {
	var err error
	if x.token, err = st.MemberToken(ctx, memberID); err != nil {
		return fmt.Errorf("member token: %w", err)
	}
	axes, err := st.ListAxes(ctx)
	if err != nil {
		return err
	}
	for _, a := range axes {
		x.axes = append(x.axes, extract.Axis{Key: a.Key, Label: a.Label, Description: a.Description, Kind: a.Kind, Sensitive: a.Sensitive})
	}
	x.hyps, err = st.ActiveHypotheses(ctx, memberID)
	return err
}

// inputs lists every free text that goes into the prompt, so all of it is
// pseudonymized: note, hypothesis statements and situations, question texts, tags.
func (x extraction) inputs() []string {
	out := []string{x.source}
	for _, h := range x.hyps {
		out = append(out, h.Statement, deref(h.Situation))
	}
	for _, it := range x.items {
		out = append(out, it.Text)
	}
	return append(out, x.tags...)
}

// input rebuilds the extract.Input from the pseudonymized texts (same order as inputs).
func (x extraction) input(p []string) extract.Input {
	in := extract.Input{Member: x.token, Axes: x.axes, Note: p[0], AskedItems: []extract.AskedItem{}, ActiveHypotheses: []extract.Hypothesis{}}
	i := 1
	for _, h := range x.hyps {
		eh := extract.Hypothesis{ID: h.ID, AxisKey: h.AxisKey, Statement: p[i], Polarity: h.Polarity}
		if h.Situation != nil {
			sit := p[i+1]
			eh.Situation = &sit
		}
		in.ActiveHypotheses = append(in.ActiveHypotheses, eh)
		i += 2
	}
	for _, it := range x.items {
		in.AskedItems = append(in.AskedItems, extract.AskedItem{ScenarioID: it.ScenarioID, Kind: it.Kind, AxisKey: it.AxisKey, Text: p[i], Outcome: deref(it.Outcome)})
		i++
	}
	in.SituationTags = append([]string{}, p[i:]...)
	return in
}

func (s *Service) save(ctx context.Context, x extraction, reply aisend.Reply, res extract.Result) (Outcome, error) {
	r := newRestorer(x, reply)
	cands := make([]store.NewCandidate, 0, len(res.Candidates))
	for _, c := range res.Candidates {
		nc, err := r.candidate(c)
		if err != nil {
			return Outcome{}, err
		}
		cands = append(cands, nc)
	}
	states := make([]store.NewStateCandidate, 0, len(res.StateCandidates))
	for _, c := range res.StateCandidates {
		if sc, ok := r.state(c); ok {
			states = append(states, sc)
		}
	}
	notes := Notes{CallID: reply.CallID, Joined: joined(reply), Rejected: map[string]int{}, UnansweredAxes: res.UnansweredAxes}
	for _, rj := range res.Rejected {
		notes.Rejected[string(rj.Reason)]++
	}
	if err := s.Store.ReplaceMeetingCandidates(ctx, x.meeting.MemberID, x.meeting.ID, cands, states); err != nil {
		return Outcome{}, err
	}
	if err := s.Store.SetMeetingExtraction(ctx, x.meeting.ID, store.ExtractionDone, encodeNotes(notes)); err != nil {
		return Outcome{}, err
	}
	return Outcome{Candidates: len(cands), StateCandidates: len(states), Notes: notes}, nil
}

func joined(reply aisend.Reply) []Joined {
	out := []Joined{}
	seen := map[string]bool{}
	for _, f := range reply.Joined {
		if seen[f.Text+f.Token] {
			continue
		}
		seen[f.Text+f.Token] = true
		out = append(out, Joined{Text: f.Text, Token: f.Token, Display: reply.Table[f.Token]})
	}
	return out
}

// answersHeader separates the free note from the per-question answer notes.
const answersHeader = "[준비한 질문의 답 요지]"

// SourceText is the text extraction reads and quotes come from: the free
// note, then one line per prepared item with an answer note
// (위험 표 "질문별 한 줄 입력칸(물었음 → 답 요지)").
// [추정] 질문 문장도 줄에 넣어 모델이 어느 질문의 답인지(scenario_id) 알게 한다.
func SourceText(m store.Meeting, items []store.MeetingItem) string {
	note := strings.TrimSpace(deref(m.RawNote))
	var lines []string
	for _, it := range items {
		if a := strings.TrimSpace(deref(it.AnswerNote)); a != "" {
			lines = append(lines, fmt.Sprintf("- 질문 「%s」의 답 요지: %s", it.Text, a))
		}
	}
	if len(lines) == 0 {
		return note
	}
	return strings.TrimSpace(note + "\n\n" + answersHeader + "\n" + strings.Join(lines, "\n"))
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// restoreText turns tokens back into names and lists what needs a check.
func restoreText(s string, t pseudo.Table, issues *[]string) string {
	if s == "" {
		return ""
	}
	r := pseudo.Restore(s, t)
	for _, is := range r.Issues {
		if is.Kind != pseudo.IssueRepaired {
			*issues = append(*issues, is.Text)
		}
	}
	return r.Text
}
