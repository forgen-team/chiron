package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// 연결 › 슬랙 가져오기와 슬랙 근거 후보.
// 슬랙은 맥 수집기(`chiron collect slack`)가 읽어 /v1/collect/slack 으로 올린다(collect.go).
// 여기는 사용자 화면: 설정, 수집기 연결 토큰, 마지막 수집 결과, 후보.

const slackPullNotFound = "slack.pull_not_found"

// SlackStore is what the Slack screens read and write (store.SQLiteStore).
type SlackStore interface {
	SlackSettings(ctx context.Context) (store.SlackSettings, error)
	SetSlackSettings(ctx context.Context, next store.SlackSettings, ack bool) (store.SlackSettings, error)
	SlackTargets(ctx context.Context) ([]store.SlackTarget, error)
	SlackCallsSince(ctx context.Context, t time.Time) (int, error)
	LastSlackRun(ctx context.Context) ([]store.SlackPull, error)
	GetMember(ctx context.Context, id string) (store.Member, error)
	MemberSlackPulls(ctx context.Context, memberID string) ([]store.SlackPull, error)
	SlackPullMessages(ctx context.Context, pullID string) ([]store.SlackMessage, error)
	ListSourceCandidates(ctx context.Context, sourceKind, sourceID string) ([]store.Candidate, error)
	CreateCollectorToken(ctx context.Context) (string, store.CollectorToken, error)
	RevokeCollectorToken(ctx context.Context) error
	ActiveCollectorToken(ctx context.Context) (*store.CollectorToken, error)
	SlackPeopleStore
}

// SlackHandler serves /v1/slack in both modes.
type SlackHandler struct {
	Store SlackStore
	Flow  *slackpull.Service
}

type slackStatus struct {
	Settings store.SlackSettings `json:"settings"`
	// Collector is the active collector token's state (never the token), null when none.
	Collector  *store.CollectorToken `json:"collector"`
	TodayCalls int                   `json:"todayCalls"`
	Targets    []slackTargetView     `json:"targets"`
	LastRun    []store.SlackPull     `json:"lastRun"`
	// People is the Slack directory for 팀원 추가 (014): when it last came and how many people.
	People slackPeopleStatus `json:"people"`
	// Fetch is the '지금 가져오기' state.
	Fetch slackpull.FetchView `json:"fetch"`
}

type slackPeopleStatus struct {
	// Enabled is the switch "슬랙 사람 목록·호출 횟수" (off by default).
	Enabled  bool    `json:"enabled"`
	SyncedAt *string `json:"syncedAt"`
	Count    int     `json:"count"`
}

type slackTargetView struct {
	MemberID    string `json:"memberId"`
	DisplayName string `json:"displayName"`
	SlackName   string `json:"slackName"`
	// NeedsUserID: the 슬랙 칸 holds an old display name, not a Slack user id — not collected until fixed.
	NeedsUserID bool `json:"needsUserId"`
}

// Status is GET /v1/slack: settings, the members to pull (by name) and the last run.
func (h *SlackHandler) Status(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := slackStatus{Targets: []slackTargetView{}}
	var err error
	if out.Settings, err = h.Store.SlackSettings(ctx); err == nil {
		out.LastRun, err = h.Store.LastSlackRun(ctx)
	}
	if err == nil {
		out.Collector, err = h.Store.ActiveCollectorToken(ctx)
	}
	if err == nil {
		y, m, d := time.Now().Date()
		out.TodayCalls, err = h.Store.SlackCallsSince(ctx, time.Date(y, m, d, 0, 0, 0, 0, time.Local))
	}
	if err == nil {
		out.People.Enabled, out.People.SyncedAt, err = h.peopleState(ctx)
	}
	if err == nil {
		out.Fetch, err = h.Flow.FetchStatus(ctx)
	}
	if err == nil {
		out.People.Count, err = h.Store.CountSlackPeople(ctx)
	}
	var targets []store.SlackTarget
	if err == nil {
		targets, err = h.Store.SlackTargets(ctx)
	}
	if err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	for _, t := range targets {
		out.Targets = append(out.Targets, slackTargetView{MemberID: t.MemberID, DisplayName: t.DisplayName, SlackName: t.SlackName,
			NeedsUserID: !slackpull.ValidUserID(t.SlackName)})
	}
	writeJSON(w, http.StatusOK, out)
}

type slackSettingsRequest struct {
	Enabled       bool `json:"enabled"`
	IntervalHours int  `json:"intervalHours"`
	Days          int  `json:"days"`
	DailyCap      int  `json:"dailyCap"`
	// Ack: the owner confirmed the notice (needed the first time it is switched on).
	Ack bool `json:"ack"`
}

// PutSettings is PUT /v1/slack/settings (tuning_log 에 기록).
func (h *SlackHandler) PutSettings(w http.ResponseWriter, r *http.Request) {
	var req slackSettingsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	set, err := h.Store.SetSlackSettings(r.Context(), store.SlackSettings{Enabled: req.Enabled, IntervalHours: req.IntervalHours,
		Days: req.Days, DailyCap: req.DailyCap}, req.Ack)
	if err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

// CreateCollectorToken is POST /v1/slack/collector-token: a new collector
// token, shown this once (the previous one stops working).
func (h *SlackHandler) CreateCollectorToken(w http.ResponseWriter, r *http.Request) {
	token, t, err := h.Store.CreateCollectorToken(r.Context())
	if err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "collector": t})
}

// RevokeCollectorToken is DELETE /v1/slack/collector-token.
func (h *SlackHandler) RevokeCollectorToken(w http.ResponseWriter, r *http.Request) {
	if err := h.Store.RevokeCollectorToken(r.Context()); err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type slackCandidateView struct {
	store.Candidate
	Origin *slackpull.Origin `json:"origin"`
}

type slackPullView struct {
	Pull       store.SlackPull      `json:"pull"`
	Notes      meetings.Notes       `json:"notes"`
	Candidates []slackCandidateView `json:"candidates"`
}

// Member is GET /v1/slack/members/{id}: the member's pulls with new messages
// and their candidates, each with '슬랙 #채널 · 날짜 · 원문 링크'.
func (h *SlackHandler) Member(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	m, err := h.Store.GetMember(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	pulls, err := h.Store.MemberSlackPulls(ctx, m.ID)
	if err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	views := []slackPullView{}
	for _, p := range pulls {
		v, err := h.pullView(ctx, p)
		if err != nil {
			writeStoreError(w, r, err, slackPullNotFound)
			return
		}
		views = append(views, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"member": m, "pulls": views})
}

func (h *SlackHandler) pullView(ctx context.Context, p store.SlackPull) (slackPullView, error) {
	notes, err := meetings.DecodeNotes(p.ExtractionNotes)
	if err != nil {
		return slackPullView{}, err
	}
	msgs, err := h.Store.SlackPullMessages(ctx, p.ID)
	if err != nil {
		return slackPullView{}, err
	}
	cands, err := h.Store.ListSourceCandidates(ctx, store.SourceSlack, p.ID)
	if err != nil {
		return slackPullView{}, err
	}
	v := slackPullView{Pull: p, Notes: notes, Candidates: []slackCandidateView{}}
	for _, c := range cands {
		payload, err := meetings.DecodePayload(c)
		if err != nil {
			return v, err
		}
		v.Candidates = append(v.Candidates, slackCandidateView{Candidate: c, Origin: slackpull.OriginOf(msgs, payload.Quote)})
	}
	return v, nil
}
