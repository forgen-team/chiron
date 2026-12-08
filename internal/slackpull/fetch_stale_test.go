package slackpull

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

// 수집기가 방금 서버에 말을 걸었으면(마지막 수집이 최근) 요청이 15분 넘게 기다려도
// "응답하지 않아요"를 내지 않는다. 진짜로 15분 넘게 조용할 때만 낸다.
func TestSilentOnlyWhenTheCollectorIsQuiet(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	token, _, err := f.st.CreateCollectorToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Request(ctx, FetchScope{All: true}); err != nil {
		t.Fatal(err)
	}

	f.at(now.Add(20 * time.Minute))
	if ok, err := f.st.CheckCollectorToken(ctx, token); err != nil || !ok {
		t.Fatalf("collector call: %v %v", ok, err)
	}
	f.at(now.Add(23 * time.Minute)) // 요청은 23분째, 수집기는 3분 전에 말을 걸었다
	v, err := f.svc.FetchStatus(ctx)
	if err != nil || v.State != FetchRequested || v.CollectorSilent {
		t.Fatalf("collector spoke 3 minutes ago: %+v %v", v, err)
	}

	f.at(now.Add(40 * time.Minute)) // 마지막 말 건 지 20분
	if v, _ = f.svc.FetchStatus(ctx); !v.CollectorSilent {
		t.Fatalf("collector quiet for 20 minutes: %+v", v)
	}
}

// 수집기가 한 번도 말을 걸지 않았으면(토큰만 만든 채) 15분 뒤 응답 없음.
func TestSilentWhenTheCollectorNeverSpoke(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	if _, _, err := f.st.CreateCollectorToken(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Request(ctx, FetchScope{All: true}); err != nil {
		t.Fatal(err)
	}
	f.at(now.Add(16 * time.Minute))
	if v, _ := f.svc.FetchStatus(ctx); !v.CollectorSilent {
		t.Fatalf("never spoke: %+v", v)
	}
}

// 수집기가 살아 있어도 요청을 받아 가지 않으면(요청 기능이 없는 옛 수집기 등) 요청이 영원히 남지 않는다:
// PendingTimeout 뒤 실패(collector_no_pickup)로 닫히고, 그 요청은 더 이상 수집기에 주지 않으며 다시 누를 수 있다.
func TestUnclaimedRequestExpires(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	token, _, _ := f.st.CreateCollectorToken(ctx)
	first, err := f.svc.Request(ctx, FetchScope{All: true})
	if err != nil {
		t.Fatal(err)
	}
	f.at(now.Add(PendingTimeout - time.Minute))
	if ok, _ := f.st.CheckCollectorToken(ctx, token); !ok {
		t.Fatal("token refused")
	}
	req, _ := f.svc.Waiting(ctx)
	if req == nil {
		t.Fatal("request given up too early")
	}

	f.at(now.Add(PendingTimeout + time.Minute))
	v, err := f.svc.FetchStatus(ctx)
	if err != nil || v.State != FetchFailed || v.Error != CodeCollectorNoPickup || v.CollectorSilent {
		t.Fatalf("unclaimed request: %+v %v", v, err)
	}
	if got, _ := f.svc.Waiting(ctx); got != nil {
		t.Fatalf("expired request still handed out: %+v", got)
	}
	if _, err := f.svc.Start(ctx, req.ID); !errors.Is(err, ErrNotPending) {
		t.Fatalf("start of an expired request: %v", err)
	}
	// 다시 누르면 새 요청.
	again, err := f.svc.Request(ctx, FetchScope{All: true})
	if err != nil || again.State != FetchRequested || *again.RequestedAt == *first.RequestedAt {
		t.Fatalf("new request after expiry: %+v %v", again, err)
	}
}

// 가져올 팀원이 0명이고 사람 목록도 꺼져 있으면 눌러도 할 일이 없다 — 요청을 남기지 않고 그 사실(ErrNoTargets)을 돌려준다.
// 사람 목록이 켜져 있으면 팀원이 0명이어도 사람 목록은 받으므로 요청은 만들어진다.
func TestNoMembersToFetch(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	empty := ""
	if _, err := f.st.UpdateMember(ctx, f.member.ID, store.MemberPatch{SlackName: &empty}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Request(ctx, FetchScope{All: true}); !errors.Is(err, ErrNoTargets) || !errors.Is(err, ErrNothingToFetch) {
		t.Fatalf("no members, people off: %v", err)
	}
	if req, _ := f.svc.Waiting(ctx); req != nil {
		t.Fatalf("a request was left: %+v", req)
	}
	if err := f.st.SetSlackPeopleEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	v, err := f.svc.Request(ctx, FetchScope{All: true})
	if err != nil || v.State != FetchRequested {
		t.Fatalf("no members, people on: %+v %v", v, err)
	}
	if req, _ := f.svc.Waiting(ctx); req == nil || !req.People {
		t.Fatalf("people request %+v", req)
	}
}
