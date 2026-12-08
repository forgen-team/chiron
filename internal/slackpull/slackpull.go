// Package slackpull takes a member's Slack messages in as evidence
// candidates. Scope: only messages
// the member wrote in channels the owner is in (no DMs, no group DMs, no bot
// messages), only for members with a Slack name, only when the owner
// switched it on.
//
// The Mac collector (`chiron collect slack`, internal/collector) reads Slack
// with the owner's own Slack token and the read API only (search.messages,
// users.info) — no AI touches Slack — and uploads here:
//  1. Targets: who to collect and since when (GET /v1/collect/slack/targets).
//  2. Receive: the messages are checked again (DMs dropped by channel id,
//     period, shape), messages seen before (channel+ts) are skipped, the new
//     ones are stored (POST /v1/collect/slack/messages).
//  3. Extract: the new messages go through the usual extraction path
//     (aisend.Send pseudonymizes → extract.Parse → evidence_candidates, source_kind 'slack'),
//     as '말'(said) G2 이하 only; nothing is evidence until the owner approves it.
//
// Slack text reaches the model only pseudonymized, like every other record
// (the earlier exception for the AI-tool read is gone).
package slackpull

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/store"
)

// Sender is the single send entry point (aisend.Sender).
type Sender interface {
	Send(ctx context.Context, req aisend.Request) (aisend.Reply, error)
}

// Store is the persistence the flow needs (store.SQLiteStore).
type Store interface {
	meetings.SourceStore
	SlackSettings(ctx context.Context) (store.SlackSettings, error)
	SlackTargets(ctx context.Context) ([]store.SlackTarget, error)
	StartCollectorPull(ctx context.Context, in store.NewSlackPull, interval time.Duration) (string, error)
	ReserveSlackExtraction(ctx context.Context, pullID string, since time.Time, dailyCap int) (bool, error)
	SaveSlackMessages(ctx context.Context, pullID, memberID string, msgs []store.SlackMessage) ([]store.SlackMessage, error)
	AddSlackPullCounts(ctx context.Context, pullID string, r store.SlackPullResult, final bool) error
	SetSlackPullExtraction(ctx context.Context, pullID, state string, notes []byte) error
	GetSlackPull(ctx context.Context, id string) (store.SlackPull, error)
	SlackPullMessages(ctx context.Context, pullID string) ([]store.SlackMessage, error)
	ReplaceSourceCandidates(ctx context.Context, memberID, sourceKind, sourceID string, cands []store.NewCandidate) error
	GetCandidate(ctx context.Context, id string) (store.Candidate, error)
	ApproveCandidate(ctx context.Context, candidateID string, in store.ApproveInput) (store.Candidate, error)
	DiscardCandidate(ctx context.Context, id string) (store.Candidate, error)
	UndoCandidate(ctx context.Context, id string) (store.Candidate, error)
	// 슬랙 사용자 목록과 서로 부른 횟수(014, people.go)
	SlackPeopleSyncedAt(ctx context.Context) (*string, error)
	SlackPeopleEnabled(ctx context.Context) (bool, error)
	// '지금 가져오기' 요청 상태(fetch.go)
	SlackFetch(ctx context.Context) (string, error)
	UpdateSlackFetch(ctx context.Context, fn func(cur string) (string, error)) (string, error)
	ActiveCollectorToken(ctx context.Context) (*store.CollectorToken, error)
	SaveSlackPeople(ctx context.Context, runID string, people []store.SlackPerson, final bool) error
	ReplaceSlackMentions(ctx context.Context, since, until string, counts []store.SlackMention) error
	// 이어 받기(028): 되긁기(56일)·상한·실패로 남은 범위를 다음 실행이 이어 읽는다.
	SlackResumeOf(ctx context.Context, memberID string) (*store.SlackResume, error)
	OpenSlackResume(ctx context.Context, memberID, reason string, days int, readBefore *string, beforeTS string) error
	AdvanceSlackResume(ctx context.Context, memberID, readBefore, beforeTS string) error
	CloseSlackResume(ctx context.Context, memberID string) error
	// 되긁기 글의 주 단위 뽑기(결정 18, week.go)
	DeferSlackPull(ctx context.Context, pullID string) error
	LastSlackBackfill(ctx context.Context, memberID string) (*store.SlackResume, *string, error)
	MakeSlackWeek(ctx context.Context, memberID, runID string, from, to time.Time, maxParts int) ([]string, error)
	SlackCallsSince(ctx context.Context, t time.Time) (int, error)
}

var (
	// ErrDisabled: the owner has not switched Slack collection on.
	ErrDisabled = errors.New("slackpull: switched off")
	// ErrNotTarget: the upload is for a member who is not collected (no Slack user id, archived, unknown).
	ErrNotTarget = errors.New("slackpull: not a collection target")
	// ErrNotDue: the member was collected within the interval.
	ErrNotDue = errors.New("slackpull: collected within the interval")
	// ErrBadPart: a continuation part (pullId) that does not fit an open pull of this member and run.
	ErrBadPart = errors.New("slackpull: not an open pull of this member and run")
	// ErrNotPullCandidate: the candidate is not from this pull.
	ErrNotPullCandidate = errors.New("slackpull: candidate of another source")
	// ErrSaidOnly: Slack evidence is '말'(said) G2 이하 only.
	ErrSaidOnly = errors.New("slackpull: slack evidence is said, G2 or lower")
	// ErrNoText: the pull's message texts are gone (retention) or empty.
	ErrNoText = errors.New("slackpull: no message text")
)

// Service receives collector uploads and runs the approval of their candidates.
type Service struct {
	Store  Store
	Sender Sender
	// Base bounds background extractions (the server's lifetime); nil = Background.
	Base context.Context
	// Now is the clock (tests); nil = time.Now.
	Now func() time.Time
	// Kick wakes the collector's short check right away after a request
	// (standalone Mac: launchctl kickstart); nil = wait for the next check.
	Kick func()
	// Auto: after an extraction, eligible candidates become evidence without the
	// owner (자동 반영, 설계 결정 2026-12-03). Off = they wait for 승인 (tests, 예시 모드).
	Auto bool
	// OnEvidence hears that a member's evidence grew (자동 반영 뒤 → 성향 다시 계산); nil = nobody.
	OnEvidence func(memberID string)

	wg sync.WaitGroup
}

var logf = log.Printf

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Wait blocks until the background extractions started by Receive have finished.
func (s *Service) Wait() { s.wg.Wait() }
