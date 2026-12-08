package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// EvidenceHandler serves a member's trait-axis cards, manual evidence and
// hypotheses (design S1-3). The AI extraction path (stage 3) adds candidates
// that become evidence through the same store call after approval.
type EvidenceHandler struct {
	Store TeamStore
	// Now is the clock for the "not in the future" check (tests pin it).
	Now func() time.Time
	// OnChange hears that a member's evidence changed (성향 다시 계산); nil = nobody.
	OnChange func(memberID string)
}

func (h *EvidenceHandler) changed(memberID string) {
	if h.OnChange != nil {
		h.OnChange(memberID)
	}
}

// Limits [제안값].
const (
	maxQuoteLen     = 2000
	maxSituationLen = 200
	maxStatementLen = 300
	maxReasonLen    = 200
	maxLinks        = 10
	// futureSlack lets a date typed in a timezone ahead of UTC through.
	futureSlack = 36 * time.Hour
)

// manualSources are the source kinds a hand-written entry may claim (rehearsal
// outcomes come from the rehearsal screen, stage 4).
var manualSources = map[string]bool{"manual": true, "observation": true, "meeting": true}

type linkRequest struct {
	HypothesisID string `json:"hypothesisId"`
	Stance       string `json:"stance"`
}

type newHypothesisRequest struct {
	Statement string  `json:"statement"`
	Situation *string `json:"situation"`
	Stance    string  `json:"stance"`
	// Polarity: "" = 근거의 구분을 따름 | strength | caution.
	Polarity string `json:"polarity"`
}

type addEvidenceRequest struct {
	AxisKey       string                `json:"axisKey"`
	SourceKind    string                `json:"sourceKind"`
	ObservedAt    string                `json:"observedAt"`
	Mode          string                `json:"mode"`
	Grade         string                `json:"grade"`
	Quote         string                `json:"quote"`
	Situation     *string               `json:"situation"`
	Behavior      *string               `json:"behavior"`
	Polarity      string                `json:"polarity"` // "" = strength | strength | caution(주의할 점)
	Links         []linkRequest         `json:"links"`
	NewHypothesis *newHypothesisRequest `json:"newHypothesis"`
}

type addHypothesisRequest struct {
	AxisKey   string  `json:"axisKey"`
	Statement string  `json:"statement"`
	Situation *string `json:"situation"`
	Polarity  string  `json:"polarity"` // "" = strength | strength | caution(주의할 점)
	// EvidenceIDs: 이 가설을 지지하는 기존 근거(같은 성향·제외 안 함). "근거는 있으나 가설 없음"인
	// 축에서 가설 세우기. 비면 근거 없이 가설만 만든다.
	EvidenceIDs []string `json:"evidenceIds"`
}

const maxHypothesisEvidence = 50

type excludeRequest struct {
	Excluded bool    `json:"excluded"`
	Reason   *string `json:"reason"`
}

func (h *EvidenceHandler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Axes is GET /v1/members/{id}/axes: the six trait-axis cards.
func (h *EvidenceHandler) Axes(w http.ResponseWriter, r *http.Request) {
	axes, err := h.Store.MemberProfile(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"axes": axes})
}

func (h *EvidenceHandler) AddHypothesis(w http.ResponseWriter, r *http.Request) {
	var req addHypothesisRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := hypothesisInput(req.Statement, req.Situation, req.Polarity)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	if len(req.EvidenceIDs) > maxHypothesisEvidence {
		badRequest(w, r, fieldError("evidence.too_many"))
		return
	}
	hyp, err := h.Store.AddHypothesisWithEvidence(r.Context(), chi.URLParam(r, "id"), strings.TrimSpace(req.AxisKey), in, req.EvidenceIDs)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, hyp)
}

func (h *EvidenceHandler) AddEvidence(w http.ResponseWriter, r *http.Request) {
	var req addEvidenceRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.validate(h.now())
	if err != nil {
		badRequest(w, r, err)
		return
	}
	in.MemberID = chi.URLParam(r, "id")
	ev, err := h.Store.AddEvidence(r.Context(), in)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	h.changed(in.MemberID)
	writeJSON(w, http.StatusCreated, ev)
}

// SetExcluded is PATCH /v1/members/{id}/evidence/{evidenceId}: exclude (with a reason) or restore.
func (h *EvidenceHandler) SetExcluded(w http.ResponseWriter, r *http.Request) {
	var req excludeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason, err := optionalText(lbl("label.exclude_reason"), req.Reason, maxReasonLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	ev, err := h.Store.SetEvidenceExcluded(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "evidenceId"), req.Excluded, reason)
	if err != nil {
		writeStoreError(w, r, err, "evidence.not_found")
		return
	}
	h.changed(ev.MemberID)
	writeJSON(w, http.StatusOK, ev)
}

// ConfirmCaution: 해명이 붙어 '사정 있음 — 확인 필요'인 주의할 점을 팀장이 주의할 점으로 올린다(개수에 든다).
func (h *EvidenceHandler) ConfirmCaution(w http.ResponseWriter, r *http.Request) {
	ev, err := h.Store.ConfirmExplainedCaution(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "evidenceId"))
	if err != nil {
		writeStoreError(w, r, err, "evidence.not_found")
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

// UndoConfirmCaution: [주의할 점으로 올리기]의 되돌리기 — 다시 '사정 있음 — 확인 필요'로(개수에서 빠진다).
func (h *EvidenceHandler) UndoConfirmCaution(w http.ResponseWriter, r *http.Request) {
	ev, err := h.Store.UndoConfirmExplainedCaution(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "evidenceId"))
	if err != nil {
		writeStoreError(w, r, err, "evidence.not_found")
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (req addEvidenceRequest) validate(now time.Time) (store.NewEvidence, error) {
	in := store.NewEvidence{AxisKey: strings.TrimSpace(req.AxisKey), SourceKind: req.SourceKind}
	if in.AxisKey == "" {
		return in, fieldError("evidence.axis_required")
	}
	if in.SourceKind == "" {
		in.SourceKind = "manual"
	}
	if !manualSources[in.SourceKind] {
		return in, fieldError("evidence.bad_source")
	}
	var err error
	if in.Grade, in.Mode, err = gradeAndMode(req.Grade, req.Mode); err != nil {
		return in, err
	}
	var at time.Time
	if in.ObservedAt, at, err = parseDay(lbl("label.observed_on"), req.ObservedAt); err != nil {
		return in, err
	}
	if at.After(now.Add(futureSlack)) {
		return in, fieldError("evidence.future_date")
	}
	if in.Quote, err = text(lbl("label.quote"), req.Quote, 1, maxQuoteLen); err != nil {
		return in, err
	}
	if in.Situation, err = optionalText(lbl("label.situation"), req.Situation, maxSituationLen); err != nil {
		return in, err
	}
	if in.Behavior, err = optionalText(lbl("label.behavior"), req.Behavior, maxSituationLen); err != nil {
		return in, err
	}
	if in.Polarity, err = polarity(req.Polarity); err != nil {
		return in, err
	}
	if in.Links, err = links(req.Links); err != nil {
		return in, err
	}
	if req.NewHypothesis != nil {
		if len(in.Links) >= maxLinks {
			return in, fieldError("evidence.too_many_links")
		}
		nh, err := hypothesisInput(req.NewHypothesis.Statement, req.NewHypothesis.Situation, req.NewHypothesis.Polarity)
		if err != nil {
			return in, err
		}
		if in.NewHypothesisStance, err = stance(req.NewHypothesis.Stance); err != nil {
			return in, err
		}
		in.NewHypothesis = &nh
	}
	return in, nil
}

// gradeAndMode checks the grade and fills or checks the mode: G1 is behaviour
// the user saw (did), G2–G4 are what the member said, G5 (hearsay) can be either.
func gradeAndMode(grade, mode string) (string, string, error) {
	g := persona.Grade(grade)
	switch g {
	case persona.G1:
		if mode != "" && mode != string(persona.Did) {
			return "", "", fieldError("evidence.g1_is_did")
		}
		return grade, string(persona.Did), nil
	case persona.G2, persona.G3, persona.G4:
		if mode != "" && mode != string(persona.Said) {
			return "", "", fieldError("evidence.g2_g4_are_said")
		}
		return grade, string(persona.Said), nil
	case persona.G5:
		if mode != string(persona.Said) && mode != string(persona.Did) {
			return "", "", fieldError("evidence.g5_mode_required")
		}
		return grade, mode, nil
	}
	return "", "", fieldError("evidence.bad_grade")
}

func links(reqs []linkRequest) ([]store.EvidenceLink, error) {
	if len(reqs) > maxLinks {
		return nil, fieldError("evidence.too_many_links")
	}
	out := make([]store.EvidenceLink, 0, len(reqs))
	for _, l := range reqs {
		s, err := stance(l.Stance)
		if err != nil {
			return nil, err
		}
		id := strings.TrimSpace(l.HypothesisID)
		if id == "" {
			return nil, fieldError("evidence.hypothesis_required")
		}
		out = append(out, store.EvidenceLink{HypothesisID: id, Stance: s})
	}
	return out, nil
}

func stance(s string) (string, error) {
	if s != string(persona.Support) && s != string(persona.Contradict) {
		return "", fieldError("evidence.relation_required")
	}
	return s, nil
}

// judgingWords are sentence endings that judge the whole person; hypotheses
// say "~할 때 ~한다" instead (가설 문장 규칙).
var judgingWords = []string{"사람이다", "사람임", "성격이다", "타입이다", "유형이다"}

// polarity checks 강점/주의할 점 ("" = 기본값: 근거는 strength, 새 가설은 근거를 따름).
func polarity(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p != "" && !store.ValidPolarity(p) {
		return "", fieldError("evidence.polarity_required")
	}
	return p, nil
}

func hypothesisInput(statement string, situation *string, pol string) (store.NewHypothesis, error) {
	p, err := polarity(pol)
	if err != nil {
		return store.NewHypothesis{}, err
	}
	st, err := text(lbl("label.hypothesis_statement"), statement, 1, maxStatementLen)
	if err != nil {
		return store.NewHypothesis{}, err
	}
	compact := strings.ReplaceAll(st, " ", "")
	for _, word := range judgingWords {
		if strings.Contains(compact, word) {
			return store.NewHypothesis{}, fieldError("evidence.judging_statement")
		}
	}
	sit, err := optionalText(lbl("label.situation"), situation, maxSituationLen)
	if err != nil {
		return store.NewHypothesis{}, err
	}
	return store.NewHypothesis{Statement: st, Situation: sit, Polarity: p}, nil
}
