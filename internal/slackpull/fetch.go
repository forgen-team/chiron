package slackpull

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

// '지금 가져오기'("원할 때 바로"). 슬랙은 맥 수집기만 읽으므로 서버는
// 요청을 기록할 뿐이고, 수집기가 짧은 간격(CheckInterval)으로 그 요청만 묻는다 — 묻는 것은
// chiron 서버뿐이고 요청이 없으면 슬랙을 부르지 않는다. 요청이 있으면 수집기가 그 요청을
// 맡아(Start, 한 번만 성공) 그 요청 id 를 runId 로 한 번 수집하고 결과를 알린다(Finish).
//
// 멱등: 기다리는 요청(pending)은 하나뿐이라 새 요청은 거기에 합쳐진다(범위 합집합). 실행 중
// (running)에 들어온 요청도 pending 에 합쳐져 그 실행이 끝난 뒤 한 번 더 돈다. Start 는
// pending 의 id 가 맞고 실행 중이 없을 때만 성공하므로 같은 요청을 두 번 실행하지 않는다.
// 실행 중이 RunningTimeout 을 넘으면(수집기가 끝을 못 알림) 실패로 닫고 다음 요청을 받는다.

// [제안값] 수집기 확인 간격 5분, 응답 없음 안내 15분, 기다리는 요청 포기 2시간, 실행 중 시간 초과 30분.
const (
	CheckInterval  = 5 * time.Minute
	SilentAfter    = 15 * time.Minute
	PendingTimeout = 2 * time.Hour
	RunningTimeout = 30 * time.Minute
	maxFetchMember = 50
)

// Fetch states for the screen.
const (
	FetchIdle      = "idle"
	FetchRequested = "requested" // 요청함(수집기 대기)
	FetchRunning   = "running"   // 가져오는 중
	FetchDone      = "done"      // 끝남
	FetchFailed    = "failed"    // 실패
)

// CodeCollectorTimeout: a run did not report its end within RunningTimeout.
const CodeCollectorTimeout = "collector_timeout"

// CodeCollectorNoPickup: a request waited PendingTimeout without the collector taking it.
const CodeCollectorNoPickup = "collector_no_pickup"

var (
	// ErrNothingToFetch: every source of the request is switched off (or no member is left).
	ErrNothingToFetch = errors.New("slackpull: nothing switched on to fetch")
	// ErrNoTargets: 팀원 글만 남았는데 슬랙 사용자 ID 가 있는 팀원이 한 명도 없다(ErrNothingToFetch 의 한 경우).
	ErrNoTargets = fmt.Errorf("%w: no member with a Slack user ID", ErrNothingToFetch)
	// ErrNotPending: Start of a request that is not the waiting one, or while another runs.
	ErrNotPending = errors.New("slackpull: not the waiting request")
	// ErrNotRunning: Finish of a request that is not the running one.
	ErrNotRunning = errors.New("slackpull: not the running request")
)

// FetchScope is what one request asks for. All = every member target (and
// the people list when its switch is on).
type FetchScope struct {
	All     bool     `json:"all,omitempty"`
	People  bool     `json:"people,omitempty"`
	Members []string `json:"members,omitempty"`
}

// FetchRequest is one '지금 가져오기' request (what the collector receives).
type FetchRequest struct {
	ID string `json:"id"`
	FetchScope
	RequestedAt string `json:"requestedAt"`
	StartedAt   string `json:"startedAt,omitempty"`
}

// FetchResult is how the last request ended (counts only).
type FetchResult struct {
	ID         string `json:"id"`
	State      string `json:"state"` // done | failed
	FinishedAt string `json:"finishedAt"`
	Messages   int    `json:"messages"`
	People     int    `json:"people"`
	Error      string `json:"error,omitempty"`
}

// FetchFinish is what the collector reports at the end of a request.
type FetchFinish struct {
	ID       string `json:"id"`
	Messages int    `json:"messages"`
	People   int    `json:"people"`
	// Error is a collector error code (CollectorErrors); "" = done.
	Error string `json:"error"`
}

type fetchDoc struct {
	Pending *FetchRequest `json:"pending,omitempty"`
	Running *FetchRequest `json:"running,omitempty"`
	Last    *FetchResult  `json:"last,omitempty"`
}

// FetchView is the state the screens show.
type FetchView struct {
	State       string  `json:"state"`
	RequestedAt *string `json:"requestedAt"`
	StartedAt   *string `json:"startedAt"`
	FinishedAt  *string `json:"finishedAt"`
	Messages    int     `json:"messages"`
	People      int     `json:"people"`
	Error       string  `json:"error,omitempty"`
	// Collector: a collector token exists (without one nobody picks the request up).
	Collector bool `json:"collector"`
	// CollectorSilent: a request has waited SilentAfter and the collector has not called chiron for SilentAfter either.
	CollectorSilent bool `json:"collectorSilent"`
}

func parseFetch(raw string) fetchDoc {
	var d fetchDoc
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &d) // a broken value starts over
	}
	return d
}

func (d fetchDoc) encode() (string, error) {
	b, err := json.Marshal(d)
	return string(b), err
}

// expire closes what has been open too long: a run that has not reported
// within RunningTimeout, and a request that no collector took within
// PendingTimeout (a collector that is alive but never asks for requests would
// otherwise leave it — and the disabled button — forever).
func (d *fetchDoc) expire(now time.Time) {
	if d.Running != nil {
		started, err := time.Parse(store.TimeLayout, d.Running.StartedAt)
		if err != nil || now.Sub(started) >= RunningTimeout {
			d.Last = &FetchResult{ID: d.Running.ID, State: FetchFailed, FinishedAt: stamp(now), Error: CodeCollectorTimeout}
			d.Running = nil
		}
	}
	if d.Pending != nil {
		asked, err := time.Parse(store.TimeLayout, d.Pending.RequestedAt)
		if err != nil || now.Sub(asked) >= PendingTimeout {
			d.Last = &FetchResult{ID: d.Pending.ID, State: FetchFailed, FinishedAt: stamp(now), Error: CodeCollectorNoPickup}
			d.Pending = nil
		}
	}
}

func (sc FetchScope) empty() bool { return !sc.All && !sc.People && len(sc.Members) == 0 }

// covers: the scope asks for this member.
func (sc FetchScope) covers(memberID string) bool {
	return sc.All || slices.Contains(sc.Members, memberID)
}

// Request records a '지금 가져오기' (merged into the waiting one) and wakes
// the collector when it can (Kick, standalone). Parts whose switch is off are
// dropped: members need 팀원 글 가져오기, people need 슬랙 사람 목록·호출 횟수.
func (s *Service) Request(ctx context.Context, sc FetchScope) (FetchView, error) {
	set, err := s.Store.SlackSettings(ctx)
	if err != nil {
		return FetchView{}, err
	}
	people, err := s.Store.SlackPeopleEnabled(ctx)
	if err != nil {
		return FetchView{}, err
	}
	if sc.All {
		sc.People = true
	}
	if !set.Enabled {
		sc.All, sc.Members = false, nil
	}
	if !people {
		sc.People = false
	}
	if len(sc.Members) > maxFetchMember {
		sc.Members = sc.Members[:maxFetchMember]
	}
	if sc.empty() {
		return FetchView{}, ErrNothingToFetch
	}
	if sc.All && !sc.People {
		// 팀원 글만 남았는데 가져올 팀원이 없으면 요청을 남기지 않는다(수집기가 할 일이 없다).
		if n, err := s.targetCount(ctx); err != nil {
			return FetchView{}, err
		} else if n == 0 {
			return FetchView{}, ErrNoTargets
		}
	}
	now := s.now()
	_, err = s.Store.UpdateSlackFetch(ctx, func(cur string) (string, error) {
		d := parseFetch(cur)
		d.expire(now)
		if d.Pending == nil {
			d.Pending = &FetchRequest{ID: "f" + store.NewID(now), RequestedAt: stamp(now)}
		}
		p := &d.Pending.FetchScope
		p.All = p.All || sc.All
		p.People = p.People || sc.People
		for _, m := range sc.Members {
			if !slices.Contains(p.Members, m) {
				p.Members = append(p.Members, m)
			}
		}
		if p.All {
			p.Members = nil
		}
		return d.encode()
	})
	if err != nil {
		return FetchView{}, err
	}
	if s.Kick != nil {
		s.Kick()
	}
	return s.FetchStatus(ctx)
}

// targetCount: members the collector could read — an active member whose 슬랙 칸 is a Slack user ID.
func (s *Service) targetCount(ctx context.Context) (int, error) {
	targets, err := s.Store.SlackTargets(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range targets {
		if ValidUserID(t.SlackName) {
			n++
		}
	}
	return n, nil
}

// Waiting is the request the collector should run now: the pending one, when
// nothing runs (GET /v1/collect/slack/request). nil = nothing to do.
func (s *Service) Waiting(ctx context.Context) (*FetchRequest, error) {
	raw, err := s.Store.SlackFetch(ctx)
	if err != nil {
		return nil, err
	}
	d := parseFetch(raw)
	d.expire(s.now())
	if d.Running != nil {
		return nil, nil
	}
	return d.Pending, nil
}

// Start lets the collector take the waiting request id — once: a second Start
// (or one while another runs) is ErrNotPending.
func (s *Service) Start(ctx context.Context, id string) (FetchRequest, error) {
	now := s.now()
	var got FetchRequest
	_, err := s.Store.UpdateSlackFetch(ctx, func(cur string) (string, error) {
		d := parseFetch(cur)
		d.expire(now)
		if d.Pending == nil || d.Pending.ID != id || d.Running != nil {
			return "", ErrNotPending
		}
		d.Running, d.Pending = d.Pending, nil
		d.Running.StartedAt = stamp(now)
		got = *d.Running
		return d.encode()
	})
	return got, err
}

// Finish records how the running request ended.
func (s *Service) Finish(ctx context.Context, f FetchFinish) error {
	now := s.now()
	_, err := s.Store.UpdateSlackFetch(ctx, func(cur string) (string, error) {
		d := parseFetch(cur)
		if d.Running == nil || d.Running.ID != f.ID {
			return "", ErrNotRunning
		}
		r := &FetchResult{ID: f.ID, State: FetchDone, FinishedAt: stamp(now), Messages: max(f.Messages, 0), People: max(f.People, 0)}
		if f.Error != "" {
			r.State, r.Error = FetchFailed, f.Error
			if !CollectorErrors[f.Error] {
				r.Error = "collector_error"
			}
		}
		d.Last, d.Running = r, nil
		return d.encode()
	})
	return err
}

// running is the run of requestID when it is the running request (nil otherwise).
func (s *Service) running(ctx context.Context, requestID string) *FetchRequest {
	if requestID == "" {
		return nil
	}
	raw, err := s.Store.SlackFetch(ctx)
	if err != nil {
		return nil
	}
	d := parseFetch(raw)
	d.expire(s.now())
	if d.Running == nil || d.Running.ID != requestID {
		return nil
	}
	return d.Running
}

// FetchStatus is the screen state: running > requested > last result > idle.
func (s *Service) FetchStatus(ctx context.Context) (FetchView, error) {
	raw, err := s.Store.SlackFetch(ctx)
	if err != nil {
		return FetchView{}, err
	}
	tok, err := s.Store.ActiveCollectorToken(ctx)
	if err != nil {
		return FetchView{}, err
	}
	now := s.now()
	d := parseFetch(raw)
	d.expire(now)
	v := FetchView{State: FetchIdle, Collector: tok != nil}
	switch {
	case d.Running != nil:
		v.State, v.RequestedAt, v.StartedAt = FetchRunning, &d.Running.RequestedAt, &d.Running.StartedAt
	case d.Pending != nil:
		v.State, v.RequestedAt = FetchRequested, &d.Pending.RequestedAt
		if at, err := time.Parse(store.TimeLayout, d.Pending.RequestedAt); err == nil && now.Sub(at) >= SilentAfter {
			v.CollectorSilent = collectorQuiet(tok, now)
		}
	case d.Last != nil:
		v.State, v.FinishedAt, v.Messages, v.People, v.Error = d.Last.State, &d.Last.FinishedAt, d.Last.Messages, d.Last.People, d.Last.Error
	}
	return v, nil
}

// collectorQuiet: the collector has not called chiron for SilentAfter (or never).
// Any call counts — the token's last use — so a collector that is alive but
// has not taken the request yet is not called silent.
func collectorQuiet(tok *store.CollectorToken, now time.Time) bool {
	if tok == nil || tok.LastUsedAt == nil {
		return true
	}
	at, err := time.Parse(store.TimeLayout, *tok.LastUsedAt)
	return err != nil || now.Sub(at) >= SilentAfter
}

func stamp(t time.Time) string { return t.UTC().Format(store.TimeLayout) }
