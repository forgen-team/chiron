// Package meetings runs the meeting-record flow: extraction of evidence
// candidates from a meeting note through the
// single send entry point (internal/aisend), the restore and re-check
// against the original note, and the approval decisions that turn candidates
// into evidence under the stage-1 confidence rules.
package meetings

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
)

// Store is the persistence the flow needs (store.SQLiteStore).
type Store interface {
	GetMeeting(ctx context.Context, id string) (store.Meeting, error)
	MemberToken(ctx context.Context, memberID string) (string, error)
	ListAxes(ctx context.Context) ([]store.Axis, error)
	ActiveHypotheses(ctx context.Context, memberID string) ([]store.Hypothesis, error)
	ListMeetingItems(ctx context.Context, meetingID string) ([]store.MeetingItem, error)
	SituationTags(ctx context.Context, memberID string) ([]string, error)
	ReplaceMeetingCandidates(ctx context.Context, memberID, meetingID string, cands []store.NewCandidate, states []store.NewStateCandidate) error
	SetMeetingExtraction(ctx context.Context, id, state string, notes []byte) error
	GetCandidate(ctx context.Context, id string) (store.Candidate, error)
	ApproveCandidate(ctx context.Context, candidateID string, in store.ApproveInput) (store.Candidate, error)
	DiscardCandidate(ctx context.Context, id string) (store.Candidate, error)
	UndoCandidate(ctx context.Context, id string) (store.Candidate, error)
}

// Sender is the single send entry point (aisend.Sender).
type Sender interface {
	Send(ctx context.Context, req aisend.Request) (aisend.Reply, error)
}

// Service is the meeting-record flow.
type Service struct {
	Store  Store
	Sender Sender
}

var (
	// ErrEmptyNote: there is nothing to extract from.
	ErrEmptyNote = errors.New("meetings: the note is empty")
	// ErrUnusableReply: the model answered but the reply breaks the contract (실패).
	ErrUnusableReply = errors.New("meetings: unusable model reply")
	// ErrJoinsUnconfirmed: surname-joined spellings must be confirmed before approving.
	ErrJoinsUnconfirmed = errors.New("meetings: surname joins not confirmed")
	// ErrQuoteNotInNote: the quote to store is not part of the current note.
	ErrQuoteNotInNote = errors.New("meetings: quote is not in the note")
	// ErrNotMeetingCandidate: the candidate does not belong to this meeting.
	ErrNotMeetingCandidate = errors.New("meetings: candidate of another meeting")
)

// Notes is meetings.extraction_notes: local only (it can hold real spellings).
type Notes struct {
	CallID string `json:"callId,omitempty"`
	// Joined: spellings the pseudonymizer took as surname + a registered given
	// name ("박지은" → ⟦P1⟧). Another person may share the token, so the owner
	// confirms them on the approval screen (pseudo FindingSurnameJoined).
	Joined         []Joined       `json:"joined"`
	JoinedAck      bool           `json:"joinedAck"`
	Rejected       map[string]int `json:"rejected"` // dropped items by reason ("버리고 이유를 로그")
	UnansweredAxes []string       `json:"unansweredAxes"`
	ErrorCode      string         `json:"errorCode,omitempty"`
	// Hold: the last extraction stopped before sending (보류·중단) — kept so
	// the screen still says why after a reload. The findings are real text, so
	// like Joined they stay local. A finished or failed extraction replaces the
	// notes and drops it.
	Hold *Hold `json:"hold,omitempty"`
}

// Hold codes (Notes.Hold.Code): the same split as the API refusal
// (409 PSEUDONYM_HOLD / 422 PSEUDONYM_BLOCKED).
const (
	HoldUnregistered = "pseudonym_hold"    // name candidates not in the dictionary — register or except, then retry
	HoldBlocked      = "pseudonym_blocked" // an identifier was left — fix the dictionary
)

// Hold is why nothing was sent, with what the check found.
type Hold struct {
	Code     string           `json:"code"`
	Findings []pseudo.Finding `json:"findings"`
}

// HoldOf reads a send refusal (*aisend.HoldError / *aisend.BlockedError);
// ok is false for every other error.
func HoldOf(err error) (*Hold, bool) {
	var hold *aisend.HoldError
	var blocked *aisend.BlockedError
	switch {
	case errors.As(err, &hold):
		return &Hold{Code: HoldUnregistered, Findings: nonNilFindings(hold.Candidates)}, true
	case errors.As(err, &blocked):
		return &Hold{Code: HoldBlocked, Findings: nonNilFindings(blocked.Findings)}, true
	}
	return nil, false
}

// WithHold keeps the current notes (joined spellings and the last call of the
// previous extraction) and records the hold. Unreadable old notes start over.
func WithHold(raw json.RawMessage, h *Hold) []byte {
	n, err := DecodeNotes(raw)
	if err != nil {
		n = Notes{}
	}
	n.Hold = h
	return encodeNotes(n)
}

func nonNilFindings(fs []pseudo.Finding) []pseudo.Finding {
	if fs == nil {
		return []pseudo.Finding{}
	}
	return fs
}

// Joined is one surname-joined spelling.
type Joined struct {
	Text    string `json:"text"`
	Token   string `json:"token"`
	Display string `json:"display"`
}

// JoinsToConfirm is the surname-joined spellings the owner still has to check
// before approving: none once acknowledged, and never a spelling the current
// rule reads as a word + particle ("전송이", pseudo.JoinedIsWord) — notes saved
// before that rule may hold such joins, and the banner no longer shows them.
func (n Notes) JoinsToConfirm() []Joined {
	if n.JoinedAck {
		return nil
	}
	var out []Joined
	for _, j := range n.Joined {
		if !pseudo.JoinedIsWord(j.Text) {
			out = append(out, j)
		}
	}
	return out
}

// DecodeNotes reads a meeting's notes. Lists and maps are never nil — a record
// that was never extracted (empty raw) or old JSON without a field still answers
// joined/rejected/unansweredAxes as []/{} rather than null, which screens index.
func DecodeNotes(raw json.RawMessage) (Notes, error) {
	n := Notes{}
	var err error
	if len(raw) > 0 {
		err = json.Unmarshal(raw, &n)
	}
	return n.withEmpty(), err
}

// withEmpty fills nil lists and maps so JSON carries [] / {} instead of null.
func (n Notes) withEmpty() Notes {
	if n.Joined == nil {
		n.Joined = []Joined{}
	}
	if n.Rejected == nil {
		n.Rejected = map[string]int{}
	}
	if n.UnansweredAxes == nil {
		n.UnansweredAxes = []string{}
	}
	return n
}

func encodeNotes(n Notes) []byte {
	n = n.withEmpty()
	b, err := json.Marshal(n)
	if err != nil {
		return nil
	}
	return b
}

// Payload is evidence_candidates.payload: the validated candidate
// after restore. Quote is the original note's own text when
// QuoteVerified; otherwise it is the restored model quote and must be edited
// to a part of the note before it can be approved.
type Payload struct {
	AxisKey       string `json:"axisKey"`
	Mode          string `json:"mode"`
	Grade         string `json:"grade"`
	Quote         string `json:"quote"`
	QuoteVerified bool   `json:"quoteVerified"`
	QuoteStart    int    `json:"quoteStart"` // byte offsets in SourceText; -1 when not verified
	QuoteEnd      int    `json:"quoteEnd"`
	Situation     string `json:"situation,omitempty"`
	SituationNew  bool   `json:"situationNew,omitempty"`
	Behavior      string `json:"behavior,omitempty"`
	Relation      string `json:"relation"`
	// Polarity: strength | caution(주의할 점). 015 이전 후보는 비어 있고 strength 로 본다.
	Polarity            string `json:"polarity,omitempty"`
	HypothesisID        string `json:"hypothesisId,omitempty"`
	HypothesisStatement string `json:"hypothesisStatement,omitempty"`
	ProposedStatement   string `json:"proposedStatement,omitempty"`
	UserInterpretation  bool   `json:"userInterpretation"`
	// Explained: 기록에 본인 해명이 함께 적힌 주의할 점 — 승인하면 '사정 있음 — 확인 필요'(021).
	Explained      bool                 `json:"explained,omitempty"`
	SensitiveFlags []string             `json:"sensitiveFlags"`
	SensitiveAxis  bool                 `json:"sensitiveAxis"`
	DefaultDiscard bool                 `json:"defaultDiscard"`
	ScenarioID     string               `json:"scenarioId,omitempty"`
	Adjusted       []extract.Adjustment `json:"adjusted"`
	// NeedsCheck: tokens Restore could not turn back cleanly ("확인 필요").
	NeedsCheck []string `json:"needsCheck"`
	// FromCheck: the judge-check finding this Slack candidate was made from
	// ('근거 후보로 넣기', 010). Such candidates survive '다시 뽑기'.
	FromCheck string `json:"fromCheck,omitempty"`
}
