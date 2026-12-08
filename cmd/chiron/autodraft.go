package main

import (
	"context"
	"log"
	"time"

	"github.com/forgen-team/chiron/internal/autodraft"
	"github.com/forgen-team/chiron/internal/config"
	httpapi "github.com/forgen-team/chiron/internal/http"
	"github.com/forgen-team/chiron/internal/portrait"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
)

// staleEvery is how often members whose evidence is newer than their portrait
// draft are queued (1:1 기록 승인 등 다른 길로 근거가 늘어난 경우) [제안값].
const staleEvery = 2 * time.Minute

// autoDraft is 슬랙 근거 자동 반영 + 성향 다시 계산.
type autoDraft struct {
	queue *autodraft.Queue
	slack *slackpull.Service
	st    *store.SQLiteStore
}

// newAutoDraft wires the queue into the portrait (Busy), Slack (OnEvidence)
// and the evidence API (OnEvidence). The example team keeps its seeded
// portraits: nothing runs in the 예시 모드.
func newAutoDraft(cfg config.Config, st *store.SQLiteStore, portraits *portrait.Service, slack *slackpull.Service, deps *httpapi.RouterDependencies) *autoDraft {
	if cfg.Demo {
		return nil
	}
	q := autodraft.New(func(ctx context.Context, memberID string) error {
		_, err := portraits.Make(ctx, memberID, portrait.DraftRequest{AI: true})
		return err
	})
	portraits.Busy = q.Busy
	mark := func(memberID string) { q.Mark(memberID) }
	slack.Auto, slack.OnEvidence = true, mark
	deps.OnEvidence = mark
	return &autoDraft{queue: q, slack: slack, st: st}
}

// run applies the Slack candidates still waiting from before (배포 전 검토 전 후보),
// then keeps re-drafting stale members until ctx ends.
func (a *autoDraft) run(ctx context.Context) {
	go a.queue.Run(ctx)
	if res, err := a.slack.AutoApply(ctx, ""); err != nil {
		log.Printf("autodraft: apply waiting slack candidates: %v", err)
	} else if n := len(res.Applied); n > 0 {
		log.Printf("autodraft: slack candidates applied for %d member(s), %d left for review", n, res.Held)
	}
	tick := time.NewTicker(staleEvery)
	defer tick.Stop()
	for {
		ids, err := a.st.StalePortraitMembers(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("autodraft: stale portraits: %v", err)
		}
		a.queue.MarkStale(ids...)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
