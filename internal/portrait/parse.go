package portrait

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/forgen-team/chiron/internal/llmjson"
)

// Errors that make the whole reply unusable (the draft falls back to the rule-based one).
var (
	ErrNotJSON  = errors.New("portrait: reply is not JSON")
	ErrContract = errors.New("portrait: reply does not match " + ContractVersion)
)

// Pick is one label, trait summary or 대하는 법 line as the model wrote it
// (still pseudonymized). Why is the observed behaviour ("" when not given).
type Pick struct {
	Axis string
	Text string
	Why  string
	Refs []string
}

// Choice is one 피드백 주는 법 choice with its why and evidence ("" = 모름).
type Choice struct {
	Value string
	Why   string
	Refs  []string
}

// Feedback is 피드백 주는 법 as the model wrote it. Refs are the note's.
type Feedback struct {
	Where, How, Medium Choice
	Note               string
	Refs               []string
}

// Push is 밀어줄 방향 as the model wrote it.
type Push struct {
	Title, Body string
	// Why is the observed behaviour the direction rests on ("" when not given).
	Why  string
	Refs []string
}

// Result is a reply checked for shape, axes, refs and choices. Texts are not
// yet restored or checked against the boundary (the service does that).
type Result struct {
	Labels   []Pick
	Line     string
	Traits   []Pick
	Works    []Pick
	Avoid    []Pick
	Feedback *Feedback
	Push     *Push
	// Dropped counts parts thrown away (bad shape, unknown axis or ref, no evidence, too many).
	Dropped int
}

type rawPick struct {
	Axis     string   `json:"axis"`
	Text     string   `json:"text"`
	Why      *string  `json:"why"`
	Evidence []string `json:"evidence"`
}

type rawChoice struct {
	Value    *string  `json:"value"`
	Why      *string  `json:"why"`
	Evidence []string `json:"evidence"`
}

type rawFeedback struct {
	Where    json.RawMessage `json:"where"`
	How      json.RawMessage `json:"how"`
	Medium   json.RawMessage `json:"medium"`
	Note     *string         `json:"note"`
	Evidence []string        `json:"evidence"`
}

type rawPush struct {
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	Why      *string  `json:"why"`
	Evidence []string `json:"evidence"`
}

type rawReply struct {
	Labels   []json.RawMessage `json:"labels"`
	Line     *string           `json:"line"`
	Traits   []json.RawMessage `json:"traits"`
	Works    []json.RawMessage `json:"works"`
	Avoid    []json.RawMessage `json:"avoid"`
	Feedback json.RawMessage   `json:"feedback"`
	Push     json.RawMessage   `json:"push"`
}

// Parse reads the reply against the input that was sent. A reply that is not
// one JSON object of the contract is an error; a bad part is dropped and counted.
func Parse(reply string, in Input) (Result, error) {
	span, err := llmjson.TryParseJSON[json.RawMessage](reply)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrNotJSON, err)
	}
	var raw rawReply
	if err := decodeStrict(span, &raw); err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrContract, err)
	}
	v := newValidator(in)
	res := Result{Labels: []Pick{}, Traits: []Pick{}, Works: []Pick{}, Avoid: []Pick{}}
	labelAxes := map[string]bool{}
	for _, r := range raw.Labels {
		p, ok := v.pick(r, false, MaxRefs)
		if !ok || labelAxes[p.Axis] || !v.hasEvidence[p.Axis] || len(res.Labels) >= MaxLabels {
			res.Dropped++
			continue
		}
		labelAxes[p.Axis] = true
		res.Labels = append(res.Labels, p)
	}
	if raw.Line != nil {
		res.Line = strings.TrimSpace(*raw.Line)
	}
	traitAxes := map[string]bool{}
	for _, r := range raw.Traits {
		p, ok := v.pick(r, true, MaxWhyRefs)
		if !ok || traitAxes[p.Axis] || !v.sameAxis(p) {
			res.Dropped++
			continue
		}
		traitAxes[p.Axis] = true
		res.Traits = append(res.Traits, p)
	}
	res.Works, res.Dropped = v.picks(raw.Works, MaxWorks, res.Dropped)
	res.Avoid, res.Dropped = v.picks(raw.Avoid, MaxAvoid, res.Dropped)
	if fb, ok, present := v.feedback(raw.Feedback); ok {
		res.Feedback = &fb
	} else if present {
		res.Dropped++
	}
	if p, ok, present := v.push(raw.Push); ok {
		res.Push = &p
	} else if present {
		res.Dropped++
	}
	return res, nil
}

// Empty reports a result with nothing usable.
func (r Result) Empty() bool {
	return len(r.Labels) == 0 && r.Line == "" && len(r.Traits) == 0 && len(r.Works) == 0 && len(r.Avoid) == 0 && r.Feedback == nil && r.Push == nil
}

type validator struct {
	axes        map[string]bool
	refs        map[string]bool
	refAxis     map[string]string
	hasEvidence map[string]bool
}

func newValidator(in Input) *validator {
	v := &validator{axes: map[string]bool{}, refs: map[string]bool{}, refAxis: map[string]string{}, hasEvidence: map[string]bool{}}
	for _, a := range in.Axes {
		v.axes[a.Key] = true
	}
	for _, e := range in.Evidence {
		v.refs[e.Ref] = true
		v.refAxis[e.Ref] = e.Axis
		v.hasEvidence[e.Axis] = true
	}
	return v
}

// sameAxis: a trait summary rests on its own axis' evidence only.
func (v *validator) sameAxis(p Pick) bool {
	for _, r := range p.Refs {
		if v.refAxis[r] != p.Axis {
			return false
		}
	}
	return true
}

func (v *validator) picks(raw []json.RawMessage, max, dropped int) ([]Pick, int) {
	out := []Pick{}
	for _, r := range raw {
		p, ok := v.pick(r, true, MaxWhyRefs)
		if !ok || len(out) >= max {
			dropped++
			continue
		}
		out = append(out, p)
	}
	return out, dropped
}

// pick checks one label (needRefs false: a label's evidence is its axis'),
// trait summary or 대하는 법 line.
func (v *validator) pick(raw json.RawMessage, needRefs bool, maxRefs int) (Pick, bool) {
	var rp rawPick
	if err := decodeStrict(raw, &rp); err != nil {
		return Pick{}, false
	}
	p := Pick{Axis: strings.TrimSpace(rp.Axis), Text: strings.TrimSpace(rp.Text), Why: str(rp.Why)}
	if !v.axes[p.Axis] || p.Text == "" {
		return Pick{}, false
	}
	refs, ok := v.refList(rp.Evidence, maxRefs)
	if !ok || (needRefs && len(refs) == 0) {
		return Pick{}, false
	}
	p.Refs = refs
	return p, true
}

// refList keeps the refs in order without repeats; any unknown ref or more
// than max makes the part unusable.
func (v *validator) refList(in []string, max int) ([]string, bool) {
	out, seen := []string{}, map[string]bool{}
	for _, r := range in {
		r = strings.TrimSpace(r)
		if !v.refs[r] {
			return nil, false
		}
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out, len(out) <= max
}

// choice reads one feedback choice: null / absent = 모름; a bad one makes the
// whole feedback unusable (ok false).
func (v *validator) choice(raw json.RawMessage, field string) (Choice, bool) {
	if isNull(raw) {
		return Choice{}, true
	}
	var rc rawChoice
	if err := decodeStrict(raw, &rc); err != nil {
		return Choice{}, false
	}
	c := Choice{Value: str(rc.Value), Why: str(rc.Why)}
	if c.Value == "" {
		return Choice{}, true
	}
	if !ValidChoice(field, c.Value) {
		return Choice{}, false
	}
	refs, ok := v.refList(rc.Evidence, MaxWhyRefs)
	if !ok || len(refs) == 0 {
		return Choice{}, false
	}
	c.Refs = refs
	return c, true
}

// feedback returns the checked part, whether it is usable and whether the reply had one at all.
func (v *validator) feedback(raw json.RawMessage) (Feedback, bool, bool) {
	if isNull(raw) {
		return Feedback{}, false, false
	}
	var rf rawFeedback
	if err := decodeStrict(raw, &rf); err != nil {
		return Feedback{}, false, true
	}
	var fb Feedback
	var ok1, ok2, ok3 bool
	fb.Where, ok1 = v.choice(rf.Where, "where")
	fb.How, ok2 = v.choice(rf.How, "how")
	fb.Medium, ok3 = v.choice(rf.Medium, "medium")
	if !ok1 || !ok2 || !ok3 {
		return Feedback{}, false, true
	}
	fb.Note = str(rf.Note)
	refs, ok := v.refList(rf.Evidence, MaxRefs)
	if !ok || (fb.Note != "" && len(refs) == 0) || (fb.Where.Value == "" && fb.How.Value == "" && fb.Medium.Value == "" && fb.Note == "") {
		return Feedback{}, false, true
	}
	fb.Refs = refs
	return fb, true, true
}

func (v *validator) push(raw json.RawMessage) (Push, bool, bool) {
	if isNull(raw) {
		return Push{}, false, false
	}
	var rp rawPush
	if err := decodeStrict(raw, &rp); err != nil {
		return Push{}, false, true
	}
	p := Push{Title: strings.TrimSpace(rp.Title), Body: strings.TrimSpace(rp.Body), Why: str(rp.Why)}
	refs, ok := v.refList(rp.Evidence, MaxWhyRefs)
	if !ok || len(refs) == 0 || p.Title == "" {
		return Push{}, false, true
	}
	p.Refs = refs
	return p, true, true
}

func isNull(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) == 0 || bytes.Equal(t, []byte("null"))
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func decodeStrict(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("trailing data after JSON value")
	}
	return nil
}
