package meetings

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/store"
)

// RestoreCandidates is the restore of Extract for another source text
// (a rehearsal's actual reaction, 보정 행동 1): source must be inputs[0]
// of the sent request. State candidates are not kept for such sources.
func RestoreCandidates(source string, hyps []store.Hypothesis, reply aisend.Reply, res extract.Result) ([]store.NewCandidate, error) {
	r := newRestorer(extraction{source: source, hyps: hyps}, reply)
	out := make([]store.NewCandidate, 0, len(res.Candidates))
	for _, c := range res.Candidates {
		nc, err := r.candidate(c)
		if err != nil {
			return nil, err
		}
		out = append(out, nc)
	}
	return out, nil
}

// JoinedOf lists the surname-joined spellings of a reply (to confirm before approving).
func JoinedOf(reply aisend.Reply) []Joined { return joined(reply) }

// EncodeNotes renders extraction notes (empty lists as []).
func EncodeNotes(n Notes) []byte { return encodeNotes(n) }

// DecodePayload reads a candidate's payload.
func DecodePayload(c store.Candidate) (Payload, error) {
	var p Payload
	err := json.Unmarshal(c.Payload, &p)
	return p, err
}

// SourceStore is what PrepareSource reads about the member.
type SourceStore interface {
	MemberToken(ctx context.Context, memberID string) (string, error)
	ListAxes(ctx context.Context) ([]store.Axis, error)
	ActiveHypotheses(ctx context.Context, memberID string) ([]store.Hypothesis, error)
	SituationTags(ctx context.Context, memberID string) ([]string, error)
}

// Prepared is the extraction input for another source text (Slack
// messages): the same texts as a meeting without asked items, so every free
// text that goes into the prompt is pseudonymized by aisend.Send.
type Prepared struct{ x extraction }

// PrepareSource reads the member's axes, hypotheses and tags for source.
func PrepareSource(ctx context.Context, st SourceStore, memberID, source string) (Prepared, error) {
	x := extraction{source: source}
	if strings.TrimSpace(source) == "" {
		return Prepared{}, ErrEmptyNote
	}
	if err := fillMember(ctx, st, memberID, &x); err != nil {
		return Prepared{}, err
	}
	var err error
	x.tags, err = st.SituationTags(ctx, memberID)
	return Prepared{x: x}, err
}

// Inputs are the raw texts to send (source first).
func (p Prepared) Inputs() []string { return p.x.inputs() }

// Input rebuilds the extract.Input from the pseudonymized Inputs.
func (p Prepared) Input(pseudonymized []string) extract.Input { return p.x.input(pseudonymized) }

// Hypotheses are the active hypotheses sent (for RestoreCandidates).
func (p Prepared) Hypotheses() []store.Hypothesis { return p.x.hyps }
