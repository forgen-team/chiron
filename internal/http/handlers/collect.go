package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/forgen-team/chiron/internal/slackpull"
)

// /v1/collect/slack: the Mac Slack collector's calls (channels, people and
// mentions). They need the collector
// token (Authorization: Bearer chc_…) in both modes; in Witems the Guard admits
// that token on these paths only.

// CollectorPaths are the only API paths (full path → method) a collector
// token opens, all under /v1/collect/ (Witems nginx forwards Authorization
// there only, without cookies). witems.Guard admits the token on exactly
// these; every other path keeps needing the owner session.
var CollectorPaths = map[string]string{
	"/v1/collect/slack/targets":  http.MethodGet,
	"/v1/collect/slack/messages": http.MethodPost,
	"/v1/collect/slack/people":   http.MethodPost,
	"/v1/collect/slack/mentions": http.MethodPost,
	// '지금 가져오기': 수집기가 짧은 간격으로 요청만 묻고, 맡고, 끝을 알린다.
	"/v1/collect/slack/request":        http.MethodGet,
	"/v1/collect/slack/request/start":  http.MethodPost,
	"/v1/collect/slack/request/finish": http.MethodPost,
	// CX 피드백(016): 지정 채널 글과 지정 저장소의 머지된 PR 메타데이터.
	"/v1/collect/cx/targets":  http.MethodGet,
	"/v1/collect/cx/feedback": http.MethodPost,
	"/v1/collect/cx/prs":      http.MethodPost,
	// 캘린더 연결(019): 대상(기간·팀원 이메일)과 1:1 일정 메타데이터(id·시작·끝·상대 팀원)만.
	"/v1/collect/calendar/targets": http.MethodGet,
	"/v1/collect/calendar/events":  http.MethodPost,
	// GitHub·Jira 활동(024): 대상(읽는 범위·팀원 계정·기간)과 PR·리뷰·이슈 메타데이터만.
	"/v1/collect/activity/targets": http.MethodGet,
	"/v1/collect/activity/events":  http.MethodPost,
	// 코드 호스트 목록(031): 토큰으로 볼 수 있는 조직·저장소 경로와 구성원 계정·표시 이름만.
	"/v1/collect/activity/catalog": http.MethodPost,
	// 맥 알림(v5 ⑦): 하루 요약의 수만(챙길 사람·오늘 1:1·바뀐 약속), 이름 없음.
	"/v1/collect/daily-summary": http.MethodGet,
}

// ErrorBadPart: a continuation part that does not fit an open pull.
const ErrorBadPart ErrorCode = "BAD_PART"

// ErrorNotDue: the member was collected within the interval.
const ErrorNotDue ErrorCode = "NOT_DUE"

// ErrorCollectorToken: the collector token is missing, wrong or revoked.
const ErrorCollectorToken ErrorCode = "COLLECTOR_TOKEN"

// maxCollectBodyBytes caps one upload part — the same 1MB as Witems nginx on
// /v1/collect/ (the collector sends parts of ≤ 900KB).
const maxCollectBodyBytes = slackpull.MaxUploadBytes

// CollectorTokens checks a collector token (store.SQLiteStore).
type CollectorTokens interface {
	CheckCollectorToken(ctx context.Context, token string) (bool, error)
}

// Request headers of the collector (every call): which launchd job runs (hourly | check), and from an
// hourly run whether the 5-minute check job is installed and loaded (ok | missing).
const (
	HeaderCollectorRun = "X-Chiron-Collector-Run"
	HeaderCheckAgent   = "X-Chiron-Check-Agent"
)

// CollectorRunNoter records those headers (store.SQLiteStore); a Tokens without it ignores them.
type CollectorRunNoter interface {
	NoteCollectorRun(ctx context.Context, run, checkAgent string) error
}

// CollectHandler serves the collector API.
type CollectHandler struct {
	Tokens CollectorTokens
	Flow   *slackpull.Service
}

// BearerToken is the token of an "Authorization: Bearer …" header ("" if none).
func BearerToken(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// RequireCollector lets only requests with the active collector token through.
func (h *CollectHandler) RequireCollector(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, err := h.Tokens.CheckCollectorToken(r.Context(), BearerToken(r))
		if err != nil {
			log.Printf("collector token check: %v", err)
			writeError(w, r, http.StatusInternalServerError, ErrorInternal, "collect.token_check_failed")
			return
		}
		if !ok {
			writeError(w, r, http.StatusUnauthorized, ErrorCollectorToken, "collect.token_invalid")
			return
		}
		if n, ok := h.Tokens.(CollectorRunNoter); ok {
			// 어느 작업이 불렀는지(1시간 · 5분 확인)와 5분 확인 작업이 설치됐는지 — 화면 안내용, 실패해도 요청은 그대로.
			if err := n.NoteCollectorRun(r.Context(), r.Header.Get(HeaderCollectorRun), r.Header.Get(HeaderCheckAgent)); err != nil {
				log.Printf("collector run note: %v", err)
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// Targets is GET /v1/collect/slack/targets: {targets: [{memberId, slackUser,
// since}], people: {due, days}} — people tells whether to refresh the Slack
// directory and mention counts now (an older collector ignores it).
func (h *CollectHandler) Targets(w http.ResponseWriter, r *http.Request) {
	// ?request=: the collector's run of the running '지금 가져오기' request (its members even within the interval).
	requestID := r.URL.Query().Get("request")
	targets, err := h.Flow.Targets(r.Context(), requestID)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	people, err := h.Flow.PeopleDue(r.Context(), requestID)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"targets": targets, "people": people})
}

// decodeCollect reads one JSON object of at most maxCollectBodyBytes with no
// unknown fields (an upload cannot carry anything the contract has no field for).
func decodeCollect(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCollectBodyBytes))
	dec.DisallowUnknownFields()
	err := dec.Decode(dst)
	if err == nil && dec.Decode(&struct{}{}) != io.EOF {
		err = errors.New("one JSON object only")
	}
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeError(w, r, http.StatusRequestEntityTooLarge, ErrorPayloadTooLarge, "collect.body_too_large")
		return false
	case err != nil:
		writeError(w, r, http.StatusBadRequest, ErrorBadRequest, "collect.body_unreadable")
		return false
	}
	return true
}

// People is POST /v1/collect/slack/people: one part of the Slack directory.
func (h *CollectHandler) People(w http.ResponseWriter, r *http.Request) {
	var up slackpull.PeopleUpload
	if !decodeCollect(w, r, &up) {
		return
	}
	receipt, err := h.Flow.ReceivePeople(r.Context(), up)
	h.writeReceipt(w, r, receipt, err)
}

// Mentions is POST /v1/collect/slack/mentions: the counts of the run (no text).
func (h *CollectHandler) Mentions(w http.ResponseWriter, r *http.Request) {
	var up slackpull.MentionsUpload
	if !decodeCollect(w, r, &up) {
		return
	}
	receipt, err := h.Flow.ReceiveMentions(r.Context(), up)
	h.writeReceipt(w, r, receipt, err)
}

func (h *CollectHandler) writeReceipt(w http.ResponseWriter, r *http.Request, receipt slackpull.PeopleReceipt, err error) {
	switch {
	case errors.Is(err, slackpull.ErrDisabled):
		writeError(w, r, http.StatusConflict, ErrorConflict, "slack.off")
	case errors.Is(err, slackpull.ErrBadPart):
		writeError(w, r, http.StatusBadRequest, ErrorBadRequest, "collect.bad_upload")
	case err != nil:
		writeStoreError(w, r, err, memberNotFound)
	default:
		writeJSON(w, http.StatusOK, receipt)
	}
}

// Messages is POST /v1/collect/slack/messages: one member's messages (or the
// collector's error for that member). Candidate extraction runs afterwards.
func (h *CollectHandler) Messages(w http.ResponseWriter, r *http.Request) {
	var up slackpull.Upload
	if !decodeCollect(w, r, &up) {
		return
	}
	receipt, err := h.Flow.Receive(r.Context(), up)
	switch {
	case errors.Is(err, slackpull.ErrDisabled):
		writeError(w, r, http.StatusConflict, ErrorConflict, "slack.off")
	case errors.Is(err, slackpull.ErrNotTarget):
		writeError(w, r, http.StatusNotFound, ErrorNotFound, "collect.not_target")
	case errors.Is(err, slackpull.ErrBadPart):
		writeError(w, r, http.StatusBadRequest, ErrorBadPart, "collect.bad_part")
	case errors.Is(err, slackpull.ErrNotDue):
		writeError(w, r, http.StatusTooManyRequests, ErrorNotDue, "collect.not_due")
	case err != nil:
		writeStoreError(w, r, err, memberNotFound)
	default:
		writeJSON(w, http.StatusOK, receipt)
	}
}

// Request is GET /v1/collect/slack/request: the waiting '지금 가져오기' request
// ({request: null} when none) — the collector's short check asks only this.
func (h *CollectHandler) Request(w http.ResponseWriter, r *http.Request) {
	req, err := h.Flow.Waiting(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"request": req})
}

type fetchStartRequest struct {
	ID string `json:"id"`
}

// StartRequest is POST /v1/collect/slack/request/start {id}: the collector
// takes the waiting request. Only once — otherwise 409.
func (h *CollectHandler) StartRequest(w http.ResponseWriter, r *http.Request) {
	var in fetchStartRequest
	if !decodeCollect(w, r, &in) {
		return
	}
	req, err := h.Flow.Start(r.Context(), in.ID)
	switch {
	case errors.Is(err, slackpull.ErrNotPending):
		writeError(w, r, http.StatusConflict, ErrorConflict, "collect.request_not_waiting")
	case err != nil:
		writeStoreError(w, r, err, memberNotFound)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"request": req})
	}
}

// FinishRequest is POST /v1/collect/slack/request/finish: how the run ended (counts or an error code).
func (h *CollectHandler) FinishRequest(w http.ResponseWriter, r *http.Request) {
	var in slackpull.FetchFinish
	if !decodeCollect(w, r, &in) {
		return
	}
	err := h.Flow.Finish(r.Context(), in)
	switch {
	case errors.Is(err, slackpull.ErrNotRunning):
		writeError(w, r, http.StatusConflict, ErrorConflict, "collect.request_not_running")
	case err != nil:
		writeStoreError(w, r, err, memberNotFound)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}
