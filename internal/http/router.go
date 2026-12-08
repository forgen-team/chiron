// Package httpapi wires the /v1 API, the Witems app endpoints and the
// embedded standalone UI.
package httpapi

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type RouterDependencies struct {
	Store handlers.Pinger
	// Team serves members, evidence and hypotheses (nil in tests that only need health).
	Team handlers.TeamStore
	// Work serves work records, allocation simulation and the D2 check (nil in tests that skip it).
	Work handlers.WorkStore
	// Meetings serves the meeting record, approval and pseudonym screens (routes_meetings.go).
	Meetings *MeetingDependencies
	// Data serves the home signals, export, retention and 전체 삭제 (routes_signals.go).
	Data *DataDependencies
	// Rehearsals serves the practice screens (routes_rehearsals.go).
	Rehearsals *RehearsalDependencies
	// Slack serves 슬랙 가져오기 (routes_slack.go) in both modes; nil or without Flow → not mounted (tests).
	Slack *SlackDependencies
	// CX serves CX 피드백 (routes_cx.go); nil or without Flow → not mounted (tests).
	CX *CXDependencies
	// Calendar serves 캘린더 연결 (routes_calendar.go); nil → not mounted (tests).
	Calendar *CalendarDependencies
	// Activity: GitHub·Jira 활동과 되긁기(024); nil = not mounted.
	Activity *ActivityDependencies
	// Judgment serves 내 판단, 판단 점검 and 팀원 요약 (routes_judgment.go; nil in tests that skip it).
	Judgment *JudgmentDependencies
	// FeedbackDrafts serves 피드백 초안 (routes_feedback.go; nil in tests that skip it).
	FeedbackDrafts *FeedbackDraftDependencies
	// Portraits serves 성향 표현 (routes_portrait.go; nil in tests that skip it).
	Portraits *PortraitDependencies
	// Promises serves 약속 (routes_promises.go; nil in tests that skip it).
	Promises *PromiseDependencies
	// Growth serves 성장 기록 (routes_growth.go; nil in tests that skip it).
	Growth *GrowthDependencies
	// Week serves 이번 주 홈 (routes_week.go; nil in tests that skip it).
	Week *WeekDependencies
	// Notify serves 맥 알림 (routes_notify.go; nil = not mounted).
	Notify *NotifyDependencies
	// State serves state checks, interventions and the tuning settings (routes_state.go; nil in tests that skip it).
	State StateStore
	// Claude reports the AI backend status for the UI banner.
	Claude handlers.ClaudeStatusSource
	// OnEvidence hears that a member's evidence changed (추가·빼기·되살리기) — 성향 다시 계산(autodraft). Nil = nobody.
	OnEvidence func(memberID string)
	// Demo: the 예시 모드 (chiron --demo) — the status says so and collection stays closed (handlers.DemoGuard).
	Demo bool
	// UI serves the embedded web app for every non-API path (nil in tests and the Witems app mode).
	UI http.Handler
	// AppVersion and DataDir are shown on the settings screen.
	AppVersion string
	DataDir    string
	// Guard, when set, replaces the loopback check: it wraps only the /v1 API
	// (the Witems app mode admits the Witems owner session).
	Guard func(http.Handler) http.Handler
	// App serves /static/*, /manifest.json and /healthz without a login (the
	// Witems app mode); nil in the standalone app.
	App http.Handler
	// LocalFrames lets pages on this machine (localhost, 127.0.0.1) frame the
	// app — for measuring screen widths in a test harness only. Off by default;
	// cmd/chiron turns it on only for chiron --demo with CHIRON_DEV_FRAME_ANCESTORS=1
	// (throwaway data), never in the Witems app mode (see localFramesAllowed).
	LocalFrames bool
}

func NewRouter(deps RouterDependencies) http.Handler {
	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(middleware.Recoverer)
	if deps.Guard == nil {
		router.Use(localOnly(deps.LocalFrames))
	}
	health := &handlers.HealthHandler{Store: deps.Store}
	status := &handlers.StatusHandler{Claude: deps.Claude, AppVersion: deps.AppVersion, DataDir: deps.DataDir, Demo: deps.Demo}
	router.Route("/v1", func(r chi.Router) {
		if deps.Guard != nil {
			r.Use(deps.Guard)
		}
		if deps.Demo {
			r.Use(handlers.DemoGuard)
		}
		r.Get("/health", health.Health)
		r.Get("/status", status.Status)
		if deps.Team != nil {
			mountTeam(r, deps.Team, slackUserHook(deps.Slack), backfillHook(deps.Activity), deps.OnEvidence)
			mountScenarios(r, deps.Team)
		}
		if deps.Work != nil {
			mountWork(r, deps.Work)
		}
		mountMeetings(r, deps.Meetings)
		mountSignalsData(r, deps.Data)
		mountRehearsals(r, deps.Rehearsals)
		mountSlack(r, deps.Slack)
		mountCX(r, deps.CX)
		mountCalendar(r, deps.Calendar)
		mountActivity(r, deps.Activity)
		mountJudgment(r, deps.Judgment)
		mountFeedbackDrafts(r, deps.FeedbackDrafts)
		mountPortraits(r, deps.Portraits)
		mountPromises(r, deps.Promises)
		mountGrowth(r, deps.Growth)
		mountWeek(r, deps.Week)
		mountNotify(r, deps.Notify)
		if deps.State != nil {
			mountState(r, deps.State)
		}
	})
	if deps.App != nil {
		router.Handle("/static/*", deps.App)
		router.Handle("/manifest.json", deps.App)
		router.Handle("/healthz", deps.App)
	}
	if deps.UI != nil {
		router.NotFound(deps.UI.ServeHTTP)
	}
	return router
}

// slackUserHook: a member who gets a Slack user id is fetched once right away
// (팀원 글 가져오기가 꺼져 있으면 아무것도 하지 않음). nil without the Slack flow.
func slackUserHook(d *SlackDependencies) func(ctx context.Context, memberID string) {
	if d == nil || d.Flow == nil {
		return nil
	}
	return func(ctx context.Context, memberID string) {
		if _, err := d.Flow.Request(ctx, slackpull.FetchScope{Members: []string{memberID}}); err != nil && !errors.Is(err, slackpull.ErrNothingToFetch) {
			log.Printf("slack fetch request for a member: %v", err)
		}
	}
}

// mountTeam registers /v1/members and the per-member evidence API (design S1-1, S1-3).
func mountTeam(r chi.Router, team handlers.TeamStore, onSlackUser, onAdded func(ctx context.Context, memberID string), onEvidence func(memberID string)) {
	members := &handlers.MembersHandler{Store: team, OnSlackUser: onSlackUser, OnAdded: onAdded}
	evidence := &handlers.EvidenceHandler{Store: team, OnChange: onEvidence}
	r.Route("/members", func(r chi.Router) {
		r.Get("/", members.List)
		r.Post("/", members.Create)
		r.Route("/{id}", func(r chi.Router) {
			r.Get("/", members.Get)
			r.Patch("/", members.Update)
			r.Delete("/", members.Delete)
			r.Get("/axes", evidence.Axes)
			r.Post("/hypotheses", evidence.AddHypothesis)
			r.Post("/evidence", evidence.AddEvidence)
			r.Patch("/evidence/{evidenceId}", evidence.SetExcluded)
			r.Post("/evidence/{evidenceId}/confirm-caution", evidence.ConfirmCaution)
			r.Delete("/evidence/{evidenceId}/confirm-caution", evidence.UndoConfirmCaution)
			r.Patch("/hypotheses/{hid}", evidence.SetRetired)
		})
	})
	r.Get("/principles", members.Principles)
	r.Put("/principles", members.AckPrinciples)
}

// localOnly rejects anything that is not this machine's own browser talking
// to 127.0.0.1. The server always binds loopback and has no login, so the
// check fails closed: the Host must be loopback (blocks DNS rebinding), no
// proxy headers may be present (a proxied client picks its own Host), and a
// browser Origin must be loopback too (blocks other web pages calling the API).
// Teammate notes live only on this machine, so there is no phone or
// Tailscale path.
//
// Requests without an Origin (another page's <img>, <iframe>, navigation)
// still carry Sec-Fetch-Site in browsers: the API refuses cross-site ones,
// and no page may frame the app (clickjacking).
//
// allowLocalFrames (test harness only, RouterDependencies.LocalFrames) lets
// pages served from this machine frame the app; every other check stays.
func localOnly(allowLocalFrames bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if allowLocalFrames {
				w.Header().Set("Content-Security-Policy", localFrameAncestors)
			} else {
				w.Header().Set("X-Frame-Options", "DENY")
				w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
			}
			if reason := refuseReason(r); reason != "" {
				http.Error(w, reason, http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// localFrameAncestors: only this app and pages on this machine may frame it.
const localFrameAncestors = "frame-ancestors 'self' http://localhost:* http://127.0.0.1:*"

func refuseReason(r *http.Request) string {
	if !isLoopbackHost(r.Host) || looksProxied(r.Header) {
		return "forbidden host"
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !isLoopbackHost(u.Host) {
			return "forbidden origin"
		}
	}
	if (r.URL.Path == "/v1" || strings.HasPrefix(r.URL.Path, "/v1/")) && r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return "forbidden: cross-site request"
	}
	return ""
}

func looksProxied(h http.Header) bool {
	for name := range h {
		if strings.HasPrefix(name, "Tailscale-") || strings.HasPrefix(name, "X-Forwarded-") {
			return true
		}
	}
	return h.Get("Forwarded") != "" || h.Get("X-Real-Ip") != "" || h.Get("Via") != ""
}

func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
