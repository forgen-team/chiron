package feedbackdraft

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
)

// Store is what a draft reads (store.SQLiteStore). Only approved evidence is
// read — candidates (evidence_candidates) never are.
type Store interface {
	MemberToken(ctx context.Context, memberID string) (string, error)
	MemberProfile(ctx context.Context, memberID string) ([]store.AxisView, error)
	SensitiveEvidenceIDs(ctx context.Context, memberID string) (map[string]bool, error)
}

// Sender is the single send entry point (aisend.Sender).
type Sender interface {
	Send(ctx context.Context, req aisend.Request) (aisend.Reply, error)
}

// Service makes drafts. Nothing is stored: a draft lives on the screen until
// the owner copies it or puts it into a meeting record (ai_calls keeps the
// pseudonymized send like every other call).
type Service struct {
	Store  Store
	Sender Sender
	// AIReady reports whether the AI backend can be used now (claude CLI or
	// gateway ready; never in the 예시 모드). When it says no, an AI request
	// sends nothing and leaves no ai_calls row: the rule-based draft comes back
	// with Fallback ai_unavailable. Nil means "ask the Sender" (tests).
	AIReady func(ctx context.Context) bool
	// Now is the clock for the period (time.Now when nil).
	Now func() time.Time
}

// SourceKind is ai_calls.source_kind of a draft call.
const SourceKind = "feedback_draft"

// Draft sources and why the rule-based draft was used.
const (
	SourceAI    = "ai"
	SourceRules = "rules"

	FallbackUnavailable   = "ai_unavailable"
	FallbackFailed        = "ai_failed"
	FallbackHeld          = "held"
	FallbackBlocked       = "blocked"
	FallbackUnusableReply = "unusable_reply"
	FallbackNoValidItems  = "no_valid_items"
)

var (
	// ErrBadKind: the kind is not strength or improve.
	ErrBadKind = errors.New("feedbackdraft: unknown kind")
	// ErrUnknownAxis: the axis is not one of the member's 성향.
	ErrUnknownAxis = errors.New("feedbackdraft: unknown axis")
	// ErrBadPeriod: days is negative.
	ErrBadPeriod = errors.New("feedbackdraft: bad period")
)

// Request picks the evidence: kind (strength|improve), one 성향 or all
// (AxisKey ""), the last Days days or all (0), and whether to ask the AI.
type Request struct {
	Kind    string `json:"kind"`
	AxisKey string `json:"axisKey"`
	Days    int    `json:"days"`
	AI      bool   `json:"ai"`
}

// Cite is one approved evidence an item came from (the owner's own text).
type Cite struct {
	EvidenceID string `json:"evidenceId"`
	AxisKey    string `json:"axisKey"`
	AxisLabel  string `json:"axisLabel"`
	ObservedAt string `json:"observedAt"`
	Mode       string `json:"mode"`
	Grade      string `json:"grade"`
	Quote      string `json:"quote"`
}

// DraftItem is one SBI item. Every sentence of it (situation, behaviour,
// impact) comes from Evidence, which is never empty. Impact "" = the owner
// fills it in.
type DraftItem struct {
	Situation string `json:"situation"`
	Behavior  string `json:"behavior"`
	Impact    string `json:"impact"`
	Evidence  []Cite `json:"evidence"`
}

// Draft is the screen's result.
type Draft struct {
	Kind   string `json:"kind"`
	Source string `json:"source"`
	// Fallback is why a rule-based draft was made although AI was asked ("" otherwise).
	Fallback string `json:"fallback"`
	// EvidenceCount is how many approved evidence matched the request.
	EvidenceCount int `json:"evidenceCount"`
	// Dropped counts AI items thrown away (no or wrong evidence, made-up quote, forbidden words).
	Dropped int         `json:"dropped"`
	Items   []DraftItem `json:"items"`
}

// picked is one usable approved evidence with its 성향 label.
type picked struct {
	store.Evidence
	label string
}

// Make builds a draft. With no matching evidence it sends nothing and returns
// no items. With AI asked it sends the evidence once (pseudonymized); a held
// or blocked send, an unavailable or failing model, an unusable reply or a
// reply with no valid item falls back to the rule-based draft (Fallback says why).
func (s *Service) Make(ctx context.Context, memberID string, req Request) (Draft, error) {
	if !ValidKind(req.Kind) {
		return Draft{}, ErrBadKind
	}
	if req.Days < 0 {
		return Draft{}, ErrBadPeriod
	}
	ev, err := s.material(ctx, memberID, req)
	if err != nil {
		return Draft{}, err
	}
	d := Draft{Kind: req.Kind, Source: SourceRules, EvidenceCount: len(ev), Items: []DraftItem{}}
	if len(ev) == 0 {
		return d, nil
	}
	if req.AI && s.AIReady != nil && !s.AIReady(ctx) {
		d.Fallback = FallbackUnavailable
		req.AI = false
	}
	if req.AI {
		ai, fallback, err := s.ai(ctx, memberID, req.Kind, ev)
		if err != nil {
			return Draft{}, err
		}
		if fallback == "" {
			return ai, nil
		}
		d.Fallback, d.Dropped = fallback, ai.Dropped
	}
	d.Items = rules(ev)
	return d, nil
}

// PolarityOf is the evidence polarity a kind reads.
func PolarityOf(kind string) string {
	if kind == KindImprove {
		return store.PolarityCaution
	}
	return store.PolarityStrength
}

// material lists the member's usable approved evidence for the request,
// newest observation first, at most MaxEvidence: not excluded, not flagged
// sensitive, of the kind's polarity, on the 성향 (or all), in the period.
func (s *Service) material(ctx context.Context, memberID string, req Request) ([]picked, error) {
	axes, err := s.Store.MemberProfile(ctx, memberID)
	if err != nil {
		return nil, err
	}
	sensitive, err := s.Store.SensitiveEvidenceIDs(ctx, memberID)
	if err != nil {
		return nil, err
	}
	since := ""
	if req.Days > 0 {
		since = s.now().AddDate(0, 0, -req.Days).UTC().Format("2006-01-02")
	}
	polarity, found := PolarityOf(req.Kind), req.AxisKey == ""
	out := []picked{}
	for _, a := range axes {
		if req.AxisKey != "" && a.Key != req.AxisKey {
			continue
		}
		found = true
		for _, e := range a.Evidence {
			// 해명이 붙어 확인을 기다리는 주의할 점은 개선 피드백 재료가 아니다(팀장이 올리면 재료가 된다).
			if e.ExcludedAt != nil || sensitive[e.ID] || e.Polarity != polarity || e.ExplanationPendingCheck() || e.ObservedAt < since {
				continue
			}
			out = append(out, picked{Evidence: e, label: a.Label})
		}
	}
	if !found {
		return nil, ErrUnknownAxis
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ObservedAt != out[j].ObservedAt {
			return out[i].ObservedAt > out[j].ObservedAt
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > MaxEvidence {
		out = out[:MaxEvidence]
	}
	return out, nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func ref(i int) string { return fmt.Sprintf("e%d", i+1) }

// inputs are the raw texts sent (pseudonymized by aisend): per evidence its
// situation, behaviour and quote. Refs are short names so no database id is sent.
func inputs(ev []picked) []string {
	out := make([]string, 0, 3*len(ev))
	for _, e := range ev {
		out = append(out, deref(e.Situation), deref(e.Behavior), e.Quote)
	}
	return out
}

func buildInput(token, kind string, ev []picked, p []string) Input {
	in := Input{Member: token, Kind: kind, Evidence: []Evidence{}}
	for i, e := range ev {
		in.Evidence = append(in.Evidence, Evidence{Ref: ref(i), AxisLabel: e.label, Mode: e.Mode, Grade: e.Grade,
			ObservedOn: day(e.ObservedAt), Situation: p[3*i], Behavior: p[3*i+1], Quote: p[3*i+2]})
	}
	return in
}

// ai asks the model. It returns the draft, or a fallback reason when the
// rule-based draft must be used; err only for a bug or a storage failure.
func (s *Service) ai(ctx context.Context, memberID, kind string, ev []picked) (Draft, string, error) {
	if s.Sender == nil {
		return Draft{}, FallbackUnavailable, nil
	}
	token, err := s.Store.MemberToken(ctx, memberID)
	if err != nil {
		return Draft{}, "", fmt.Errorf("member token: %w", err)
	}
	var in Input
	reply, err := s.Sender.Send(ctx, aisend.Request{
		Purpose: aisend.PurposeFeedbackDraft, MemberID: memberID, SourceKind: SourceKind, Inputs: inputs(ev),
		Build: func(p []string) (aisend.Prompt, error) {
			in = buildInput(token, kind, ev, p)
			pr, err := BuildPrompt(in)
			return aisend.Prompt{System: pr.System, User: pr.User}, err
		},
	})
	if err != nil {
		if fb := fallbackOf(err); fb != "" {
			return Draft{}, fb, nil
		}
		return Draft{}, "", err
	}
	res, err := Parse(reply.Text, reply.Prompt.User, in)
	if err != nil {
		if errors.Is(err, ErrInvalidInput) {
			return Draft{}, "", err
		}
		return Draft{}, FallbackUnusableReply, nil
	}
	d := Draft{Kind: kind, Source: SourceAI, EvidenceCount: len(ev), Dropped: len(res.Rejected), Items: []DraftItem{}}
	for _, it := range res.Items {
		item, ok := restore(it, ev, reply.Table)
		if !ok {
			d.Dropped++
			continue
		}
		d.Items = append(d.Items, item)
	}
	if len(d.Items) == 0 {
		return d, FallbackNoValidItems, nil
	}
	return d, "", nil
}

// fallbackOf names the send failures that fall back to the rule-based draft.
func fallbackOf(err error) string {
	var hold *aisend.HoldError
	var blocked *aisend.BlockedError
	switch {
	case errors.As(err, &hold):
		return FallbackHeld
	case errors.As(err, &blocked):
		return FallbackBlocked
	case aisend.IsUnavailable(err):
		return FallbackUnavailable
	case aisend.IsModelError(err) || errors.Is(err, context.DeadlineExceeded):
		return FallbackFailed
	}
	return ""
}

// restore turns pseudonym tokens back into the owner's words and maps the refs
// to the approved evidence. An item whose restored text breaks the boundary,
// or whose refs do not map, is dropped (ok false).
func restore(it Item, ev []picked, table pseudo.Table) (DraftItem, bool) {
	out := DraftItem{Evidence: []Cite{}}
	for _, r := range it.Refs {
		var i int
		if _, err := fmt.Sscanf(r, "e%d", &i); err != nil || i < 1 || i > len(ev) {
			return DraftItem{}, false
		}
		out.Evidence = append(out.Evidence, cite(ev[i-1]))
	}
	texts := []*string{&out.Situation, &out.Behavior, &out.Impact}
	for k, src := range []string{it.Situation, it.Behavior, it.Impact} {
		t := strings.TrimSpace(pseudo.Restore(src, table).Text)
		if Violation(t) != "" {
			if k == 2 {
				continue // 영향만 비운다
			}
			return DraftItem{}, false
		}
		*texts[k] = t
	}
	return out, len(out.Evidence) > 0
}

// rules is the draft without AI: per evidence (newest first) S = its situation,
// B = its behaviour (or the quote when there is none or it is a judging
// sentence), I blank for the owner. Evidence whose quote holds a label or
// diagnosis is skipped.
func rules(ev []picked) []DraftItem {
	out := []DraftItem{}
	for _, e := range ev {
		if len(out) >= MaxItems {
			break
		}
		behavior := strings.TrimSpace(deref(e.Behavior))
		if behavior != "" && Violation(behavior) != "" {
			behavior = ""
		}
		if behavior == "" {
			q := strings.TrimSpace(e.Quote)
			if q == "" || extract.HasLabelOrDiagnosis(q) {
				continue
			}
			behavior = q
		}
		situation := strings.TrimSpace(deref(e.Situation))
		if situation != "" && Violation(situation) != "" {
			situation = ""
		}
		out = append(out, DraftItem{Situation: situation, Behavior: behavior, Evidence: []Cite{cite(e)}})
	}
	return out
}

func cite(e picked) Cite {
	return Cite{EvidenceID: e.ID, AxisKey: e.AxisKey, AxisLabel: e.label, ObservedAt: e.ObservedAt, Mode: e.Mode, Grade: e.Grade, Quote: e.Quote}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// day is the YYYY-MM-DD part of a stored time.
func day(t string) string {
	if len(t) >= 10 {
		return t[:10]
	}
	return t
}
