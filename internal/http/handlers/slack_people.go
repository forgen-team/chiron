package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
)

// 팀원 추가의 슬랙 사용자 검색과 기본 추천(014).
// 검색은 이름순(횟수 없음). 추천만 최근 90일 서로 부른 횟수를 함께 낸다 —
// 후보 목록이지 팀원 비교·순위가 아니어서, 이 숫자는 이 응답 말고는 어디에도 내지 않는다.

// SlackPeopleStore reads the Slack directory (store.SQLiteStore).
type SlackPeopleStore interface {
	SearchSlackPeople(ctx context.Context, q string, limit int) ([]store.SlackPersonView, error)
	SuggestedSlackPeople(ctx context.Context, limit int) ([]store.SlackSuggestion, error)
	SlackPeopleSyncedAt(ctx context.Context) (*string, error)
	CountSlackPeople(ctx context.Context) (int, error)
	SlackPeopleEnabled(ctx context.Context) (bool, error)
	SetSlackPeopleEnabled(ctx context.Context, on bool) error
}

// peopleState is the switch and the last sync, on every people response (the
// screen offers to switch it on while it is off).
func (h *SlackHandler) peopleState(ctx context.Context) (bool, *string, error) {
	on, err := h.Store.SlackPeopleEnabled(ctx)
	if err != nil {
		return false, nil, err
	}
	synced, err := h.Store.SlackPeopleSyncedAt(ctx)
	return on, synced, err
}

type slackPeopleSettingsRequest struct {
	Enabled bool `json:"enabled"`
}

// PutPeopleSettings is PUT /v1/slack/people/settings: the switch "슬랙 사람 목록·호출 횟수".
// Off removes the directory and the counts.
func (h *SlackHandler) PutPeopleSettings(w http.ResponseWriter, r *http.Request) {
	var req slackPeopleSettingsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	before, err := h.Store.SlackPeopleEnabled(r.Context())
	if err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	if err := h.Store.SetSlackPeopleEnabled(r.Context(), req.Enabled); err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	// 꺼짐 → 켜짐: 하루를 기다리지 않고 바로 한 번 받는다.
	if req.Enabled && !before {
		if _, err := h.Flow.Request(r.Context(), slackpull.FetchScope{People: true}); err != nil && !errors.Is(err, slackpull.ErrNothingToFetch) {
			writeStoreError(w, r, err, slackPullNotFound)
			return
		}
	}
	on, synced, err := h.peopleState(r.Context())
	if err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": on, "syncedAt": synced})
}

// FetchStatus is GET /v1/slack/fetch: 요청함 / 가져오는 중 / 끝남 / 실패.
func (h *SlackHandler) FetchStatus(w http.ResponseWriter, r *http.Request) {
	v, err := h.Flow.FetchStatus(r.Context())
	if err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// Fetch is POST /v1/slack/fetch: '지금 가져오기' — everything switched on
// (팀원 글 and 슬랙 사람 목록). 409 when both are off.
func (h *SlackHandler) Fetch(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !decodeJSON(w, r, &req) {
		return
	}
	v, err := h.Flow.Request(r.Context(), slackpull.FetchScope{All: true})
	switch {
	case errors.Is(err, slackpull.ErrNoTargets):
		writeError(w, r, http.StatusConflict, ErrorConflict, "slack.no_targets")
	case errors.Is(err, slackpull.ErrNothingToFetch):
		writeError(w, r, http.StatusConflict, ErrorConflict, "slack.no_flow")
	case err != nil:
		writeStoreError(w, r, err, slackPullNotFound)
	default:
		writeJSON(w, http.StatusAccepted, v)
	}
}

// [제안값] 검색 결과 20명, 추천 10명.
const (
	slackSearchLimit  = 20
	slackSuggestLimit = 10
	maxSlackQueryLen  = 60
)

// People is GET /v1/slack/people?q=: people whose name, display name or
// e-mail contains q (by name), with the member who already has the id.
func (h *SlackHandler) People(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) > maxSlackQueryLen {
		badRequest(w, r, fieldError("slack.query_too_long"))
		return
	}
	on, synced, err := h.peopleState(r.Context())
	people := []store.SlackPersonView{}
	if err == nil && q != "" {
		people, err = h.Store.SearchSlackPeople(r.Context(), q, slackSearchLimit)
	}
	if err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"people": people, "enabled": on, "syncedAt": synced})
}

// SuggestedPeople is GET /v1/slack/people/suggested: people the owner and
// they called each other most in the last 90 days, without current members.
func (h *SlackHandler) SuggestedPeople(w http.ResponseWriter, r *http.Request) {
	on, synced, err := h.peopleState(r.Context())
	people := []store.SlackSuggestion{}
	if err == nil {
		people, err = h.Store.SuggestedSlackPeople(r.Context(), slackSuggestLimit)
	}
	if err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"people": people, "enabled": on, "syncedAt": synced})
}

// CollectorStatusReader reads what the screens know about the Mac collector's jobs (store.SQLiteStore).
type CollectorStatusReader interface {
	CollectorStatus(ctx context.Context) (store.CollectorStatus, error)
}

// CollectorStatus is GET /v1/slack/collector: the collector's last calls and whether its 5-minute check job is installed.
func (h *SlackHandler) CollectorStatus(w http.ResponseWriter, r *http.Request) {
	reader, ok := h.Store.(CollectorStatusReader)
	if !ok {
		writeJSON(w, http.StatusOK, store.CollectorStatus{})
		return
	}
	v, err := reader.CollectorStatus(r.Context())
	if err != nil {
		writeStoreError(w, r, err, slackPullNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
