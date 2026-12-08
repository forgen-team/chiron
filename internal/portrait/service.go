package portrait

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
)

// Store is what the portrait reads and writes (store.SQLiteStore).
type Store interface {
	MemberToken(ctx context.Context, memberID string) (string, error)
	MemberProfile(ctx context.Context, memberID string) ([]store.AxisView, error)
	SensitiveEvidenceIDs(ctx context.Context, memberID string) (map[string]bool, error)
	ListMembers(ctx context.Context) ([]store.Member, error)
	GetPortrait(ctx context.Context, memberID string) (store.PortraitRecord, error)
	ListPortraits(ctx context.Context) (map[string]store.PortraitRecord, error)
	SavePortrait(ctx context.Context, rec store.PortraitRecord) error
	BasisPosts(ctx context.Context, ids []string) (map[string]store.BasisPost, error)
}

// Sender is the single send entry point (aisend.Sender).
type Sender interface {
	Send(ctx context.Context, req aisend.Request) (aisend.Reply, error)
}

// Service reads, edits and drafts portraits.
type Service struct {
	Store  Store
	Sender Sender
	// AIReady reports whether the AI backend can be used now (never in the 예시 모드).
	// When it says no, a draft sends nothing: the rule-based draft is made with
	// Fallback ai_unavailable. Nil means "ask the Sender" (tests).
	AIReady func(ctx context.Context) bool
	// Now is the clock (time.Now when nil).
	Now func() time.Time
	// Busy reports a background re-draft waiting or running for the member
	// (autodraft: 근거가 바뀌어 다시 계산 중). Nil = never.
	Busy func(memberID string) bool
}

// SourceKind is ai_calls.source_kind of a draft call.
const SourceKind = "portrait"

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

// ErrUnknownAxis: an item names an axis that is not one of the member's 성향.
var ErrUnknownAxis = errors.New("portrait: unknown axis")

// ---- view ----

// Cite is one approved evidence an item rests on (still kept, not excluded).
type Cite struct {
	EvidenceID string `json:"evidenceId"`
	SourceKind string `json:"sourceKind"`
	ObservedAt string `json:"observedAt"`
}

// ItemView is a label chip or a 대하는 법 line with its axis' confidence.
type ItemView struct {
	ID        string  `json:"id"`
	AxisKey   string  `json:"axisKey"`
	AxisLabel string  `json:"axisLabel"`
	Text      string  `json:"text"`
	Origin    string  `json:"origin"`
	EditedAt  *string `json:"editedAt"`
	// Confidence and EvidenceCount are the axis' (말 + 행동 근거 수).
	Confidence    persona.Level `json:"confidence"`
	EvidenceCount int           `json:"evidenceCount"`
	Evidence      []Cite        `json:"evidence"`
	// Basis is '왜: <행동> N번' with the originals (대하는 법 항목만; 라벨은 nil).
	Basis *store.Basis `json:"basis"`
}

// TraitView is one trait axis' summary (6축 카드 본문) with its basis.
type TraitView struct {
	AxisKey   string      `json:"axisKey"`
	AxisLabel string      `json:"axisLabel"`
	Text      string      `json:"text"`
	Basis     store.Basis `json:"basis"`
}

// LineView is the behaviour line.
type LineView struct {
	Text     string  `json:"text"`
	Origin   string  `json:"origin"`
	EditedAt *string `json:"editedAt"`
}

// FeedbackView is 피드백 주는 법.
type FeedbackView struct {
	Where    string  `json:"where"`
	How      string  `json:"how"`
	Medium   string  `json:"medium"`
	Note     string  `json:"note"`
	Origin   string  `json:"origin"`
	EditedAt *string `json:"editedAt"`
	Evidence []Cite  `json:"evidence"`
	// Basis is each chosen choice's why and originals, by "where" | "how" | "medium".
	Basis map[string]store.Basis `json:"basis"`
}

// PushView is 밀어줄 방향.
type PushView struct {
	Title    string  `json:"title"`
	Body     string  `json:"body"`
	Origin   string  `json:"origin"`
	EditedAt *string `json:"editedAt"`
	Evidence []Cite  `json:"evidence"`
	// Basis is its why and originals (nil when there is no direction, or the owner wrote it).
	Basis *store.Basis `json:"basis"`
}

// View is GET /v1/members/{id}/portrait.
type View struct {
	MemberID    string       `json:"memberId"`
	Line        LineView     `json:"line"`
	Labels      []ItemView   `json:"labels"`
	Traits      []TraitView  `json:"traits"`
	Works       []ItemView   `json:"works"`
	Avoid       []ItemView   `json:"avoid"`
	Feedback    FeedbackView `json:"feedback"`
	Push        PushView     `json:"push"`
	DraftedAt   *string      `json:"draftedAt"`
	DraftSource string       `json:"draftSource"`
	// UsableEvidence is how many approved evidence a draft may read (0 → nothing to draft from).
	UsableEvidence int `json:"usableEvidence"`
	// AutoEvidence is how many of those came in without the owner (슬랙 자동 반영, 028).
	AutoEvidence int `json:"autoEvidence"`
	// Redrafting: evidence changed and a re-draft is waiting or running (화면은 다시 읽는다).
	Redrafting bool `json:"redrafting"`
}

// Summary is one member's chips and line for lists (GET /v1/portraits).
type Summary struct {
	MemberID string     `json:"memberId"`
	Line     string     `json:"line"`
	Labels   []ItemView `json:"labels"`
}

// Get reads one member's portrait.
func (s *Service) Get(ctx context.Context, memberID string) (View, error) {
	rec, err := s.Store.GetPortrait(ctx, memberID)
	if err != nil {
		return View{}, err
	}
	axes, err := s.Store.MemberProfile(ctx, memberID)
	if err != nil {
		return View{}, err
	}
	sensitive, err := s.Store.SensitiveEvidenceIDs(ctx, memberID)
	if err != nil {
		return View{}, err
	}
	posts, err := s.Store.BasisPosts(ctx, basisIDs(rec))
	if err != nil {
		return View{}, err
	}
	ev := usable(axes, sensitive)
	v := view(rec, axes, len(ev), posts)
	v.AutoEvidence = autoCount(ev)
	v.Redrafting = s.Busy != nil && s.Busy(memberID)
	return v, nil
}

// basisIDs are the evidence ids every '왜' of rec rests on.
func basisIDs(rec store.PortraitRecord) []string {
	var out []string
	for _, it := range rec.Items {
		if it.Kind != store.PortraitLabel {
			out = append(out, it.EvidenceIDs...)
		}
	}
	for _, t := range rec.Traits {
		out = append(out, t.EvidenceIDs...)
	}
	for _, b := range rec.Feedback.Basis {
		out = append(out, b.EvidenceIDs...)
	}
	return out
}

// autoCount counts the usable evidence that came in by 자동 반영.
func autoCount(ev []picked) int {
	n := 0
	for _, e := range ev {
		if e.AutoAt != nil {
			n++
		}
	}
	return n
}

// Summaries lists the chips and line of every active member that has a portrait.
func (s *Service) Summaries(ctx context.Context) ([]Summary, error) {
	members, err := s.Store.ListMembers(ctx)
	if err != nil {
		return nil, err
	}
	all, err := s.Store.ListPortraits(ctx)
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, m := range members {
		rec, ok := all[m.ID]
		if !ok || m.ArchivedAt != nil {
			continue
		}
		axes, err := s.Store.MemberProfile(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		v := view(rec, axes, 0, nil)
		out = append(out, Summary{MemberID: m.ID, Line: v.Line.Text, Labels: v.Labels})
	}
	return out, nil
}

// view builds the screen view; posts (nil for lists) gives every '왜' its originals.
func view(rec store.PortraitRecord, axes []store.AxisView, usableCount int, posts map[string]store.BasisPost) View {
	byAxis := map[string]store.AxisView{}
	ev := map[string]store.Evidence{}
	for _, a := range axes {
		byAxis[a.Key] = a
		for _, e := range a.Evidence {
			ev[e.ID] = e
		}
	}
	cites := func(ids []string) []Cite {
		out := []Cite{}
		for _, id := range ids {
			if e, ok := ev[id]; ok && e.ExcludedAt == nil {
				out = append(out, Cite{EvidenceID: e.ID, SourceKind: e.SourceKind, ObservedAt: e.ObservedAt})
			}
		}
		return out
	}
	v := View{MemberID: rec.MemberID, Line: LineView{Text: rec.Line, Origin: rec.LineField.Origin, EditedAt: rec.LineField.EditedAt},
		Labels: []ItemView{}, Traits: []TraitView{}, Works: []ItemView{}, Avoid: []ItemView{},
		Feedback: FeedbackView{Where: rec.Feedback.Where, How: rec.Feedback.How, Medium: rec.Feedback.Medium, Note: rec.Feedback.Note,
			Origin: rec.Feedback.Origin, EditedAt: rec.Feedback.EditedAt, Evidence: cites(rec.Feedback.EvidenceIDs), Basis: map[string]store.Basis{}},
		Push:      PushView{Title: rec.Push.Title, Body: rec.Push.Body, Origin: rec.Push.Origin, EditedAt: rec.Push.EditedAt, Evidence: cites(rec.Push.EvidenceIDs)},
		DraftedAt: rec.DraftedAt, DraftSource: rec.DraftSource, UsableEvidence: usableCount}
	for _, it := range rec.Items {
		a, ok := byAxis[it.AxisKey]
		if !ok {
			continue // 지운 사용자 정의 성향
		}
		iv := ItemView{ID: it.ID, AxisKey: it.AxisKey, AxisLabel: a.Label, Text: it.Text, Origin: it.Origin, EditedAt: it.EditedAt,
			Confidence: a.Confidence, EvidenceCount: a.SaidCount + a.DidCount, Evidence: cites(it.EvidenceIDs)}
		if it.Kind != store.PortraitLabel && posts != nil {
			b := store.NewBasis(it.Why, it.EvidenceIDs, posts)
			iv.Basis = &b
		}
		switch it.Kind {
		case store.PortraitLabel:
			v.Labels = append(v.Labels, iv)
		case store.PortraitWorks:
			v.Works = append(v.Works, iv)
		case store.PortraitAvoid:
			v.Avoid = append(v.Avoid, iv)
		}
	}
	if posts == nil {
		return v
	}
	for _, t := range rec.Traits {
		if a, ok := byAxis[t.AxisKey]; ok {
			v.Traits = append(v.Traits, TraitView{AxisKey: t.AxisKey, AxisLabel: a.Label, Text: t.Text, Basis: store.NewBasis(t.Why, t.EvidenceIDs, posts)})
		}
	}
	if rec.Push.Title != "" && (rec.Push.Origin != store.OriginLead || rec.Push.Why != "") {
		b := store.NewBasis(rec.Push.Why, rec.Push.EvidenceIDs, posts)
		v.Push.Basis = &b
	}
	chosen := map[string]string{"where": rec.Feedback.Where, "how": rec.Feedback.How, "medium": rec.Feedback.Medium}
	for k, b := range rec.Feedback.Basis {
		if chosen[k] != "" {
			v.Feedback.Basis[k] = store.NewBasis(b.Why, b.EvidenceIDs, posts)
		}
	}
	return v
}

// ---- edit ----

// EditItem is one item as the owner left it (ID "" = new).
type EditItem struct {
	ID      string `json:"id"`
	AxisKey string `json:"axisKey"`
	Text    string `json:"text"`
}

// Edit is PUT /v1/members/{id}/portrait: the whole portrait as the owner left
// it. Parts that differ from what is stored become origin lead.
type Edit struct {
	Line     string     `json:"line"`
	Labels   []EditItem `json:"labels"`
	Works    []EditItem `json:"works"`
	Avoid    []EditItem `json:"avoid"`
	Feedback struct {
		Where  string `json:"where"`
		How    string `json:"how"`
		Medium string `json:"medium"`
		Note   string `json:"note"`
	} `json:"feedback"`
	Push struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	} `json:"push"`
}

// Save stores the owner's edit (texts and choices already checked by the handler).
func (s *Service) Save(ctx context.Context, memberID string, e Edit) (View, error) {
	rec, err := s.Store.GetPortrait(ctx, memberID)
	if err != nil {
		return View{}, err
	}
	axes, err := s.Store.MemberProfile(ctx, memberID)
	if err != nil {
		return View{}, err
	}
	known := map[string]bool{}
	for _, a := range axes {
		known[a.Key] = true
	}
	for _, list := range [][]EditItem{e.Labels, e.Works, e.Avoid} {
		for _, it := range list {
			if !known[strings.TrimSpace(it.AxisKey)] {
				return View{}, ErrUnknownAxis
			}
		}
	}
	rec = ApplyEdit(rec, e, s.stamp())
	if err := s.Store.SavePortrait(ctx, rec); err != nil {
		return View{}, err
	}
	return s.Get(ctx, memberID)
}

// ApplyEdit merges the owner's edit into rec: unchanged parts keep their
// origin, changed or new parts become lead (edited at now), emptied parts
// have no origin (a later draft may fill them).
func ApplyEdit(rec store.PortraitRecord, e Edit, now string) store.PortraitRecord {
	if line := strings.TrimSpace(e.Line); line != rec.Line {
		rec.Line, rec.LineField = line, leadField(line != "", now)
	}
	old := map[string]store.PortraitItem{}
	for _, it := range rec.Items {
		old[it.ID] = it
	}
	items := []store.PortraitItem{}
	for _, part := range []struct {
		kind string
		list []EditItem
	}{{store.PortraitLabel, e.Labels}, {store.PortraitWorks, e.Works}, {store.PortraitAvoid, e.Avoid}} {
		for _, it := range part.list {
			text, axis := strings.TrimSpace(it.Text), strings.TrimSpace(it.AxisKey)
			if text == "" {
				continue
			}
			prev, ok := old[it.ID]
			switch {
			case ok && prev.Kind == part.kind && prev.Text == text && prev.AxisKey == axis:
				items = append(items, prev)
			case ok && prev.Kind == part.kind:
				items = append(items, store.PortraitItem{ID: prev.ID, Kind: part.kind, AxisKey: axis, Text: text, EvidenceIDs: prev.EvidenceIDs,
					Origin: store.OriginLead, EditedAt: &now, CreatedAt: prev.CreatedAt})
			default:
				items = append(items, store.PortraitItem{Kind: part.kind, AxisKey: axis, Text: text, EvidenceIDs: []string{}, Origin: store.OriginLead, EditedAt: &now})
			}
		}
	}
	rec.Items = items
	fb := rec.Feedback
	where, how, medium, note := e.Feedback.Where, e.Feedback.How, e.Feedback.Medium, strings.TrimSpace(e.Feedback.Note)
	if where != fb.Where || how != fb.How || medium != fb.Medium || note != fb.Note {
		filled := where != "" || how != "" || medium != "" || note != ""
		// 팀장이 바꾼 칩은 옛 왜·근거를 버린다(바꾸지 않은 칩은 둔다).
		basis := map[string]store.PortraitWhy{}
		for k, v := range map[string][2]string{"where": {fb.Where, where}, "how": {fb.How, how}, "medium": {fb.Medium, medium}} {
			if b, ok := fb.Basis[k]; ok && v[0] == v[1] && v[1] != "" {
				basis[k] = b
			}
		}
		rec.Feedback = store.PortraitFeedback{Where: where, How: how, Medium: medium, Note: note, EvidenceIDs: keepIDs(fb.EvidenceIDs, filled),
			Basis: basis, PortraitField: leadField(filled, now)}
	}
	title, body := strings.TrimSpace(e.Push.Title), strings.TrimSpace(e.Push.Body)
	if title != rec.Push.Title || body != rec.Push.Body {
		filled := title != "" || body != ""
		// 팀장이 고친 방향은 팀장의 판단이라 옛 왜를 버린다(근거는 둔다).
		rec.Push = store.PortraitPush{Title: title, Body: body, EvidenceIDs: keepIDs(rec.Push.EvidenceIDs, filled), PortraitField: leadField(filled, now)}
	}
	return rec
}

func leadField(filled bool, now string) store.PortraitField {
	if !filled {
		return store.PortraitField{}
	}
	return store.PortraitField{Origin: store.OriginLead, EditedAt: &now}
}

func keepIDs(ids []string, keep bool) []string {
	if !keep || ids == nil {
		return []string{}
	}
	return ids
}

// ---- draft ----

// DraftRequest is POST /v1/members/{id}/portrait/draft.
type DraftRequest struct {
	AI bool `json:"ai"`
}

// DraftResult is the draft's outcome with the portrait after it.
type DraftResult struct {
	Portrait View   `json:"portrait"`
	Source   string `json:"source"`
	// Fallback is why the rule-based draft was made although AI was asked ("" otherwise).
	Fallback      string `json:"fallback"`
	EvidenceCount int    `json:"evidenceCount"`
	// Dropped counts AI parts thrown away (no or wrong evidence, unknown axis, forbidden words).
	Dropped int `json:"dropped"`
}

// Draft is what a draft writes. Nil / absent parts are left as they are.
type Draft struct {
	Line     *string
	Items    map[string][]store.PortraitItem // by kind; a present kind replaces that kind's ai items
	Traits   *[]store.PortraitTrait          // 6축 요약(모두 초안 — 팀장이 고치는 길은 없다)
	Feedback *store.PortraitFeedback
	Push     *store.PortraitPush
}

// Make drafts the portrait again and stores it. Parts the owner wrote stay.
// With no usable evidence nothing is sent and nothing changes.
func (s *Service) Make(ctx context.Context, memberID string, req DraftRequest) (DraftResult, error) {
	rec, err := s.Store.GetPortrait(ctx, memberID)
	if err != nil {
		return DraftResult{}, err
	}
	axes, err := s.Store.MemberProfile(ctx, memberID)
	if err != nil {
		return DraftResult{}, err
	}
	sensitive, err := s.Store.SensitiveEvidenceIDs(ctx, memberID)
	if err != nil {
		return DraftResult{}, err
	}
	ev := usable(axes, sensitive)
	res := DraftResult{Source: SourceRules, EvidenceCount: len(ev)}
	if len(ev) == 0 {
		if rec.DraftedAt == nil {
			res.Portrait = view(rec, axes, 0, map[string]store.BasisPost{})
			return res, nil
		}
		// 근거를 모두 뺐다: 초안(ai) 부분은 근거가 없으니 비우고, 팀장이 쓴 부분은 둔다. 보내는 것은 없다.
		empty := ""
		rec = ApplyDraft(rec, Draft{Line: &empty, Items: map[string][]store.PortraitItem{store.PortraitLabel: {}, store.PortraitWorks: {}, store.PortraitAvoid: {}},
			Traits: &[]store.PortraitTrait{}, Feedback: &store.PortraitFeedback{}, Push: &store.PortraitPush{}}, s.stamp(), SourceRules)
		if err := s.Store.SavePortrait(ctx, rec); err != nil {
			return DraftResult{}, err
		}
		res.Portrait = view(rec, axes, 0, map[string]store.BasisPost{})
		return res, nil
	}
	if req.AI && s.AIReady != nil && !s.AIReady(ctx) {
		res.Fallback, req.AI = FallbackUnavailable, false
	}
	var d Draft
	if req.AI {
		ai, dropped, fallback, err := s.ai(ctx, memberID, axes, ev)
		if err != nil {
			return DraftResult{}, err
		}
		res.Dropped = dropped
		if fallback == "" {
			d, res.Source = ai, SourceAI
		} else {
			res.Fallback = fallback
		}
	}
	if res.Source == SourceRules {
		d = Rules(axes, sensitive)
	}
	rec = ApplyDraft(rec, d, s.stamp(), res.Source)
	if err := s.Store.SavePortrait(ctx, rec); err != nil {
		return DraftResult{}, err
	}
	// 새 항목의 id 는 저장하면서 생긴다 — 다시 읽어 돌려준다.
	if rec, err = s.Store.GetPortrait(ctx, memberID); err != nil {
		return DraftResult{}, err
	}
	posts, err := s.Store.BasisPosts(ctx, basisIDs(rec))
	if err != nil {
		return DraftResult{}, err
	}
	res.Portrait = view(rec, axes, len(ev), posts)
	res.Portrait.AutoEvidence = autoCount(ev)
	return res, nil
}

// ApplyDraft writes d over the parts that are not the owner's. Lead items stay
// first; draft labels on an axis the owner already labelled are skipped, and
// labels stop at MaxLabels.
func ApplyDraft(rec store.PortraitRecord, d Draft, now, source string) store.PortraitRecord {
	if d.Line != nil && rec.LineField.Origin != store.OriginLead {
		rec.Line = *d.Line
		rec.LineField = store.PortraitField{}
		if rec.Line != "" {
			rec.LineField.Origin = store.OriginAI
		}
	}
	items := []store.PortraitItem{}
	for _, kind := range []string{store.PortraitLabel, store.PortraitWorks, store.PortraitAvoid} {
		fresh, replace := d.Items[kind]
		axes := map[string]bool{}
		for _, it := range rec.Items {
			if it.Kind == kind && (!replace || it.Origin == store.OriginLead) {
				items = append(items, it)
				axes[it.AxisKey] = true
			}
		}
		count := len(axes)
		for _, it := range fresh {
			if kind == store.PortraitLabel && (axes[it.AxisKey] || count >= MaxLabels) {
				continue
			}
			it.Kind, it.Origin, it.EditedAt = kind, store.OriginAI, nil
			items = append(items, it)
			axes[it.AxisKey] = true
			count++
		}
	}
	rec.Items = items
	if d.Traits != nil {
		rec.Traits = *d.Traits
	}
	if d.Feedback != nil && rec.Feedback.Origin != store.OriginLead {
		rec.Feedback = *d.Feedback
		rec.Feedback.PortraitField = aiField(rec.Feedback.Where != "" || rec.Feedback.How != "" || rec.Feedback.Medium != "" || rec.Feedback.Note != "")
	}
	if d.Push != nil && rec.Push.Origin != store.OriginLead {
		rec.Push = *d.Push
		rec.Push.PortraitField = aiField(rec.Push.Title != "")
	}
	rec.DraftedAt, rec.DraftSource, rec.Contract = &now, source, ""
	if source == SourceAI {
		rec.Contract = ContractVersion
	}
	return rec
}

func aiField(filled bool) store.PortraitField {
	if !filled {
		return store.PortraitField{}
	}
	return store.PortraitField{Origin: store.OriginAI}
}

// picked is one usable approved evidence.
type picked struct {
	store.Evidence
	axisLabel string
}

// usable lists the approved evidence a draft may read, newest first, at most
// MaxEvidence: not excluded, not flagged sensitive, not a caution waiting for
// its explanation to be checked.
func usable(axes []store.AxisView, sensitive map[string]bool) []picked {
	out := []picked{}
	for _, a := range axes {
		for _, e := range a.Evidence {
			if e.ExcludedAt != nil || sensitive[e.ID] || e.ExplanationPendingCheck() {
				continue
			}
			out = append(out, picked{Evidence: e, axisLabel: a.Label})
		}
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
	return out
}

var rank = map[persona.Level]int{persona.Unknown: 0, persona.Low: 1, persona.Medium: 2, persona.High: 3, persona.Conflict: 1}

// Rules is the draft without AI: 잘 맞는 것 = strength hypotheses, 피할 것 =
// caution hypotheses (each with its supporting usable evidence; a hypothesis
// without any is skipped), the line = the best-known strength hypothesis. Labels, feedback and push need the model and are left as they are.
func Rules(axes []store.AxisView, sensitive map[string]bool) Draft {
	type cand struct {
		axis store.AxisView
		hyp  store.HypothesisView
		ids  []string
	}
	var works, avoid []cand
	for _, a := range axes {
		for _, h := range a.Hypotheses {
			if h.Origin == store.OriginJudgment || h.Judging {
				continue
			}
			ids := supportIDs(a, h.ID, sensitive)
			if len(ids) == 0 {
				continue
			}
			c := cand{axis: a, hyp: h, ids: ids}
			if h.Polarity == store.PolarityCaution {
				avoid = append(avoid, c)
			} else {
				works = append(works, c)
			}
		}
	}
	order := func(cs []cand) {
		sort.SliceStable(cs, func(i, j int) bool {
			if rank[cs[i].hyp.Confidence] != rank[cs[j].hyp.Confidence] {
				return rank[cs[i].hyp.Confidence] > rank[cs[j].hyp.Confidence]
			}
			return cs[i].hyp.SupportCount > cs[j].hyp.SupportCount
		})
	}
	order(works)
	order(avoid)
	toItems := func(cs []cand, max int) []store.PortraitItem {
		out := []store.PortraitItem{}
		for _, c := range cs {
			if len(out) >= max {
				break
			}
			out = append(out, store.PortraitItem{AxisKey: c.axis.Key, Text: c.hyp.Statement, EvidenceIDs: c.ids})
		}
		return out
	}
	// 6축 요약(AI 없이): 축마다 받치는 근거가 가장 많은 가설과 그 근거.
	traits := []store.PortraitTrait{}
	for _, a := range axes {
		var best *cand
		for _, c := range append(append([]cand{}, works...), avoid...) {
			if c.axis.Key == a.Key && (best == nil || len(c.ids) > len(best.ids)) {
				c := c
				best = &c
			}
		}
		if best != nil {
			traits = append(traits, store.PortraitTrait{AxisKey: a.Key, Text: best.hyp.Statement, EvidenceIDs: best.ids})
		}
	}
	// 한 줄: 가장 확실한 강점 가설 하나(짧게 — 목록 행·머리에 한 줄로 들어간다). 없으면 비운다.
	line := ""
	for _, c := range works {
		if c.hyp.Confidence != persona.Unknown {
			line = c.hyp.Statement
			break
		}
	}
	return Draft{Line: &line, Traits: &traits, Items: map[string][]store.PortraitItem{
		store.PortraitWorks: toItems(works, MaxWorks),
		store.PortraitAvoid: toItems(avoid, MaxAvoid),
	}}
}

// supportIDs are the usable evidence of axis a that support hypothesis id.
func supportIDs(a store.AxisView, hypID string, sensitive map[string]bool) []string {
	out := []string{}
	for _, e := range a.Evidence {
		if e.ExcludedAt != nil || sensitive[e.ID] || e.ExplanationPendingCheck() {
			continue
		}
		for _, l := range e.Links {
			if l.HypothesisID == hypID && l.Stance == "support" {
				out = append(out, e.ID)
				break
			}
		}
	}
	return out
}

func ref(i int) string { return fmt.Sprintf("e%d", i+1) }

// inputs are the raw texts sent (pseudonymized by aisend): per evidence its
// situation, behaviour and quote, then every hypothesis statement in axis order.
func inputs(axes []store.AxisView, ev []picked) []string {
	out := make([]string, 0, 3*len(ev))
	for _, e := range ev {
		out = append(out, deref(e.Situation), deref(e.Behavior), e.Quote)
	}
	for _, a := range axes {
		for _, h := range activeHyps(a) {
			out = append(out, h.Statement)
		}
	}
	return out
}

func activeHyps(a store.AxisView) []store.HypothesisView {
	out := []store.HypothesisView{}
	for _, h := range a.Hypotheses {
		if h.Origin != store.OriginJudgment && !h.Judging {
			out = append(out, h)
		}
	}
	return out
}

func buildInput(token string, axes []store.AxisView, ev []picked, p []string) Input {
	in := Input{Member: token, Axes: []AxisIn{}, Evidence: []EvidenceIn{}}
	for i, e := range ev {
		in.Evidence = append(in.Evidence, EvidenceIn{Ref: ref(i), Axis: e.AxisKey, Mode: e.Mode, Grade: e.Grade, Polarity: e.Polarity,
			ObservedOn: day(e.ObservedAt), Situation: p[3*i], Behavior: p[3*i+1], Quote: p[3*i+2]})
	}
	k := 3 * len(ev)
	for _, a := range axes {
		ai := AxisIn{Key: a.Key, Label: a.Label, Confidence: string(a.Confidence), Strengths: []string{}, Cautions: []string{}}
		for _, h := range activeHyps(a) {
			if h.Polarity == store.PolarityCaution {
				ai.Cautions = append(ai.Cautions, p[k])
			} else {
				ai.Strengths = append(ai.Strengths, p[k])
			}
			k++
		}
		in.Axes = append(in.Axes, ai)
	}
	return in
}

// ai asks the model. It returns the draft and how many parts were dropped, or
// a fallback reason when the rule-based draft must be used; err only for a bug
// or a storage failure.
func (s *Service) ai(ctx context.Context, memberID string, axes []store.AxisView, ev []picked) (Draft, int, string, error) {
	if s.Sender == nil {
		return Draft{}, 0, FallbackUnavailable, nil
	}
	token, err := s.Store.MemberToken(ctx, memberID)
	if err != nil {
		return Draft{}, 0, "", fmt.Errorf("member token: %w", err)
	}
	var in Input
	reply, err := s.Sender.Send(ctx, aisend.Request{
		Purpose: aisend.PurposePortrait, MemberID: memberID, SourceKind: SourceKind, Inputs: inputs(axes, ev),
		// 자동 초안이 근거 인용 속 모르는 이름 때문에 규칙 초안으로 떨어지지 않게 가려서 보낸다.
		MaskUnknown: true,
		Build: func(p []string) (aisend.Prompt, error) {
			in = buildInput(token, axes, ev, p)
			pr, err := BuildPrompt(in)
			return aisend.Prompt{System: pr.System, User: pr.User}, err
		},
	})
	if err != nil {
		if fb := fallbackOf(err); fb != "" {
			return Draft{}, 0, fb, nil
		}
		return Draft{}, 0, "", err
	}
	res, err := Parse(reply.Text, in)
	if err != nil {
		return Draft{}, 0, FallbackUnusableReply, nil
	}
	d, dropped := restore(res, ev, reply.Table)
	dropped += res.Dropped
	if d.empty() {
		return Draft{}, dropped, FallbackNoValidItems, nil
	}
	return d, dropped, "", nil
}

func (d Draft) empty() bool {
	if d.Line != nil && *d.Line != "" || d.Feedback != nil || d.Push != nil {
		return false
	}
	for _, list := range d.Items {
		if len(list) > 0 {
			return false
		}
	}
	return true
}

// restore turns pseudonym tokens back into the owner's words, maps refs to
// evidence ids and drops any text that breaks the boundary or is too long.
func restore(res Result, ev []picked, table pseudo.Table) (Draft, int) {
	dropped := 0
	text := func(s string, max int) (string, bool) {
		t := strings.TrimSpace(pseudo.Restore(s, table).Text)
		if t == "" || Violation(t) != "" || overLength(t, max) {
			return "", false
		}
		return t, true
	}
	ids := func(refs []string) []string {
		out := []string{}
		for _, r := range refs {
			var i int
			if _, err := fmt.Sscanf(r, "e%d", &i); err == nil && i >= 1 && i <= len(ev) {
				out = append(out, ev[i-1].ID)
			}
		}
		return out
	}
	// why: 경계를 넘거나 긴 왜는 버리고 판단은 둔다(화면은 '근거 N개'로 보인다).
	why := func(s string) string {
		if t, ok := text(s, MaxWhyRunes); ok {
			return t
		}
		return ""
	}
	picks := func(list []Pick, max int) []store.PortraitItem {
		out := []store.PortraitItem{}
		for _, p := range list {
			t, ok := text(p.Text, max)
			if !ok {
				dropped++
				continue
			}
			out = append(out, store.PortraitItem{AxisKey: p.Axis, Text: t, Why: why(p.Why), EvidenceIDs: ids(p.Refs)})
		}
		return out
	}
	d := Draft{Items: map[string][]store.PortraitItem{
		store.PortraitLabel: picks(res.Labels, MaxLabelRunes),
		store.PortraitWorks: picks(res.Works, MaxItemRunes),
		store.PortraitAvoid: picks(res.Avoid, MaxItemRunes),
	}}
	traits := []store.PortraitTrait{}
	for _, it := range picks(res.Traits, MaxTraitRunes) {
		traits = append(traits, store.PortraitTrait{AxisKey: it.AxisKey, Text: it.Text, Why: it.Why, EvidenceIDs: it.EvidenceIDs})
	}
	d.Traits = &traits
	line := ""
	if res.Line != "" {
		if t, ok := text(res.Line, MaxLineRunes); ok {
			line = t
		} else {
			dropped++
		}
	}
	d.Line = &line
	if fb := res.Feedback; fb != nil {
		note := ""
		if fb.Note != "" {
			if t, ok := text(fb.Note, MaxNoteRunes); ok {
				note = t
			} else {
				dropped++
			}
		}
		d.Feedback = &store.PortraitFeedback{EvidenceIDs: []string{}, Basis: map[string]store.PortraitWhy{}}
		if fb.Where.Value != "" || fb.How.Value != "" || fb.Medium.Value != "" || note != "" {
			basis := map[string]store.PortraitWhy{}
			all := ids(fb.Refs)
			for k, c := range map[string]Choice{"where": fb.Where, "how": fb.How, "medium": fb.Medium} {
				if c.Value != "" {
					basis[k] = store.PortraitWhy{Why: why(c.Why), EvidenceIDs: ids(c.Refs)}
					all = append(all, ids(c.Refs)...)
				}
			}
			d.Feedback = &store.PortraitFeedback{Where: fb.Where.Value, How: fb.How.Value, Medium: fb.Medium.Value, Note: note,
				EvidenceIDs: uniq(all), Basis: basis}
		}
	} else {
		d.Feedback = &store.PortraitFeedback{EvidenceIDs: []string{}, Basis: map[string]store.PortraitWhy{}}
	}
	if p := res.Push; p != nil {
		title, ok1 := text(p.Title, MaxTitleRunes)
		body := ""
		if p.Body != "" {
			if t, ok := text(p.Body, MaxBodyRunes); ok {
				body = t
			}
		}
		d.Push = &store.PortraitPush{EvidenceIDs: []string{}}
		if ok1 {
			d.Push = &store.PortraitPush{Title: title, Body: body, Why: why(p.Why), EvidenceIDs: ids(p.Refs)}
		} else {
			dropped++
		}
	} else {
		d.Push = &store.PortraitPush{EvidenceIDs: []string{}}
	}
	return d, dropped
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

func (s *Service) stamp() string {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	return now().UTC().Format(store.TimeLayout)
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

// uniq keeps the first of each id.
func uniq(ids []string) []string {
	out, seen := []string{}, map[string]bool{}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
