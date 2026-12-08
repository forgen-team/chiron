// Package autodraft re-drafts a member's portrait (성향·대하는 법·피드백 방식)
// in the background when their evidence changed: 슬랙 근거 자동 반영 뒤, 근거를
// '빼기'·되살리기 뒤, 서버 시작 때 초안보다 새 근거가 있으면. One member at a
// time; a member marked again while queued is drafted once. The draft itself
// (portrait.Service.Make) is the only place that sends, through aisend.
package autodraft

import (
	"context"
	"log"
	"sync"
)

// Queue holds the members waiting for a re-draft.
type Queue struct {
	// Draft re-drafts one member's portrait (AI when ready, else rules).
	Draft func(ctx context.Context, memberID string) error

	mu      sync.Mutex
	order   []string
	queued  map[string]bool
	running string
	wake    chan struct{}
}

// New makes a queue that drafts with draft.
func New(draft func(ctx context.Context, memberID string) error) *Queue {
	return &Queue{Draft: draft, queued: map[string]bool{}, wake: make(chan struct{}, 1)}
}

// Mark queues members for a re-draft (already queued ones keep their place).
// A member being drafted now is queued again: the change may have come after
// the draft read the evidence.
func (q *Queue) Mark(memberIDs ...string) { q.mark(memberIDs, false) }

// MarkStale is Mark for the periodic check, which skips the member being
// drafted now (its draft is about to land and would read as stale until then).
func (q *Queue) MarkStale(memberIDs ...string) { q.mark(memberIDs, true) }

func (q *Queue) mark(memberIDs []string, skipRunning bool) {
	q.mu.Lock()
	for _, id := range memberIDs {
		if skipRunning && id == q.running {
			continue
		}
		if id != "" && !q.queued[id] {
			q.queued[id] = true
			q.order = append(q.order, id)
		}
	}
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Busy reports whether the member's portrait is waiting for or in a re-draft.
func (q *Queue) Busy(memberID string) bool {
	if q == nil {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.running == memberID || q.queued[memberID]
}

// Run drafts queued members until ctx ends.
func (q *Queue) Run(ctx context.Context) {
	for {
		id, ok := q.next()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-q.wake:
				continue
			}
		}
		if err := q.Draft(ctx, id); err != nil && ctx.Err() == nil {
			log.Printf("autodraft: %s: %v", id, err)
		}
		q.mu.Lock()
		q.running = ""
		q.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
	}
}

// next takes the first queued member and marks it running.
func (q *Queue) next() (string, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.order) == 0 {
		return "", false
	}
	id := q.order[0]
	q.order = q.order[1:]
	delete(q.queued, id)
	q.running = id
	return id, true
}
